// Package runner executes a task's steps on the machine ريمو runs on
// (a GitHub Codespace, or any Linux box the user points it at).
package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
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
	// Never inherit the worker's own environment: it holds the service_role
	// key. Steps get a small allowlist plus BaseEnv plus vetted step.Env.
	cmd.Env = buildEnv(s.BaseEnv, step.Env)
	redact := secretValues(os.Environ())
	for k, v := range step.Injected {
		cmd.Env = append(cmd.Env, k+"="+v)
		if len(v) >= 4 {
			redact = append(redact, v)
		}
	}

	out := &collector{sink: sink, redact: redact, budget: maxOutputBytes}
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

const (
	maxOutputBytes = 1 << 20 // per step, all streams together
	maxLineBytes   = 4000
)

var safeInherit = []string{"PATH", "HOME", "LANG", "LC_ALL", "TERM", "TZ", "USER", "TMPDIR"}

// blockedEnvKey reports names a task must not set: dynamic-linker hooks and
// the worker's own credentials.
func blockedEnvKey(k string) bool {
	u := strings.ToUpper(k)
	if strings.HasPrefix(u, "LD_") || strings.HasPrefix(u, "DYLD_") ||
		strings.HasPrefix(u, "SUPABASE_") || strings.HasPrefix(u, "REMO_") ||
		strings.HasPrefix(u, "GITHUB_") || u == "PATH" || u == "SHELL" || u == "BASH_ENV" || u == "ENV" {
		return true
	}
	return strings.ContainsAny(k, "=\x00")
}

func buildEnv(base []string, stepEnv map[string]string) []string {
	env := make([]string, 0, len(safeInherit)+len(base)+len(stepEnv))
	for _, k := range safeInherit {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	env = append(env, base...)
	for k, v := range stepEnv {
		if blockedEnvKey(k) {
			continue
		}
		env = append(env, k+"="+v)
	}
	return env
}

// secretValues collects values of sensitive-looking variables so they can be
// scrubbed from streamed output (defense in depth, not the primary control).
func secretValues(environ []string) []string {
	var out []string
	for _, kv := range environ {
		i := strings.IndexByte(kv, '=')
		if i < 0 {
			continue
		}
		k, v := strings.ToUpper(kv[:i]), kv[i+1:]
		if len(v) < 8 {
			continue
		}
		if strings.Contains(k, "KEY") || strings.Contains(k, "TOKEN") || strings.Contains(k, "SECRET") || strings.Contains(k, "PASSWORD") {
			out = append(out, v)
		}
	}
	return out
}

// collector buffers output and forwards whole lines to the sink, so the web
// app can show progress while a long step is still running.
type collector struct {
	mu      sync.Mutex
	sink    Sink
	pending map[string]*bytes.Buffer
	redact  []string
	budget  int
	capped  bool
}

// emit applies redaction, line cap and the per-step output budget.
// Caller holds c.mu.
func (c *collector) emit(kind, line string) {
	if c.sink == nil || c.capped {
		return
	}
	for _, sec := range c.redact {
		line = strings.ReplaceAll(line, sec, "[REDACTED]")
	}
	if len(line) > maxLineBytes {
		line = line[:maxLineBytes] + "…[مقطوع]"
	}
	if c.budget > 0 && len(line) > c.budget {
		c.capped = true
		c.sink("log", "تم قطع المخرجات: تعدت الحد الأقصى للخطوة")
		return
	}
	c.budget -= len(line)
	c.sink(kind, line)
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
		if buf.Len() > 0 {
			c.emit(kind, buf.String())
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
		if strings.TrimSpace(line) != "" {
			w.c.emit(w.kind, line)
		}
	}
	// A stream with no newlines must not grow without bound.
	if buf.Len() > maxLineBytes*4 {
		w.c.emit(w.kind, buf.String())
		buf.Reset()
	}
	return len(p), nil
}
