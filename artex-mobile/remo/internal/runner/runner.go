// Package runner executes a task's steps on the machine ريمو runs on
// (a GitHub Codespace, or any Linux box the user points it at).
package runner

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/store"
)

// Sink receives streamed output while a step runs.
type Sink = func(kind, text string)

// Shell runs steps with `sh -c` inside the task's working directory.
type Shell struct {
	DefaultTimeout time.Duration
	BaseEnv        []string
}

// Run executes one step. It returns the process exit code; a non-zero code
// also comes back as an error so the caller can requeue or fail the task.
func (s Shell) Run(ctx context.Context, step store.Step, sink Sink) (int, error) {
	if strings.TrimSpace(step.Run) == "" {
		return 0, fmt.Errorf("empty step")
	}

	timeout := s.DefaultTimeout
	if step.TimeoutSeconds > 0 {
		timeout = time.Duration(step.TimeoutSeconds) * time.Second
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, "sh", "-c", step.Run)
	// Run the step in its own process group so a timeout kills the whole
	// tree (sh -c "sleep 5" would otherwise outlive the shell).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
	if step.Cwd != "" {
		cmd.Dir = step.Cwd
	}
	env := append([]string{}, s.BaseEnv...)
	for k, v := range step.Env {
		env = append(env, k+"="+v)
	}
	if len(env) > 0 {
		cmd.Env = env
	}

	out := &collector{sink: sink}
	cmd.Stdout = out.stream("stdout")
	cmd.Stderr = out.stream("stderr")

	err := cmd.Run()
	out.flush()
	code := cmd.ProcessState.ExitCode()

	if ctx.Err() == context.DeadlineExceeded {
		return code, fmt.Errorf("step timed out after %s", timeout)
	}
	if err != nil {
		return code, fmt.Errorf("step failed: %w", err)
	}
	return code, nil
}

// collector buffers output and forwards whole lines to the sink, so the web
// app can show progress while a long step is still running.
type collector struct {
	mu      sync.Mutex
	sink    Sink
	pending map[string]*bytes.Buffer
}

func (c *collector) stream(kind string) *kindWriter {
	if c.pending == nil {
		c.pending = map[string]*bytes.Buffer{}
	}
	if c.pending[kind] == nil {
		c.pending[kind] = &bytes.Buffer{}
	}
	return &kindWriter{c: c, kind: kind}
}

func (c *collector) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for kind, buf := range c.pending {
		if buf.Len() > 0 && c.sink != nil {
			c.sink(kind, buf.String())
		}
		buf.Reset()
	}
}

type kindWriter struct {
	c    *collector
	kind string
}

func (w *kindWriter) Write(p []byte) (int, error) {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	buf := w.c.pending[w.kind]
	buf.Write(p)
	for {
		idx := bytes.IndexByte(buf.Bytes(), '\n')
		if idx < 0 {
			break
		}
		line := string(buf.Bytes()[:idx])
		buf.Next(idx + 1)
		if w.c.sink != nil && strings.TrimSpace(line) != "" {
			w.c.sink(w.kind, line)
		}
	}
	return len(p), nil
}
