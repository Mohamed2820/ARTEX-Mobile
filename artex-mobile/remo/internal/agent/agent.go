// Package agent is ريمو's work loop: claim a task, resume from the newest
// checkpoint, run the remaining steps, checkpoint after each one, and close
// the task out. If the Codespace stops mid-task the lease expires and the
// next worker picks the same task up from the last checkpoint.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/store"
)

// Runner executes a single step and streams its output.
type Runner interface {
	Run(ctx context.Context, step store.Step, sink func(kind, text string)) (int, error)
}

// Agent is one ريمو worker.
type Agent struct {
	Store   store.Store
	Runner  Runner
	ID      string
	Lease   time.Duration
	Poll    time.Duration
	Runners []string
	// AllowedUsers lists auth user ids whose tasks may run. Empty means
	// nothing runs (fail closed): anyone can sign up on Supabase, and a task is
	// shell execution on this machine.
	AllowedUsers []string
	// Connectors enables vault connectors. Nil means steps that name a
	// connector fail.
	Connectors store.ConnectorStore
	// ApprovalWait bounds how long a step waits for the owner (default 10m).
	ApprovalWait time.Duration
	ApprovalPoll time.Duration
	Log          func(format string, args ...any)
}

func (a *Agent) logf(format string, args ...any) {
	if a.Log != nil {
		a.Log(format, args...)
	}
}

// Loop keeps claiming work until ctx is cancelled.
func (a *Agent) Loop(ctx context.Context) error {
	poll := a.Poll
	if poll <= 0 {
		poll = 3 * time.Second
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		handled, err := a.RunOnce(ctx)
		if err != nil {
			a.logf("دورة فاشلة: %v", err)
		}
		if handled {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
	}
}

// RunOnce claims and runs at most one task. It reports whether it did work.
func (a *Agent) RunOnce(ctx context.Context) (bool, error) {
	lease := a.Lease
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	task, err := a.Store.Claim(ctx, a.ID, lease, a.Runners)
	if err != nil {
		return false, err
	}
	if task == nil {
		return false, nil
	}
	a.logf("استلمت مهمة %s (%s)", task.Title, task.ID)
	if err := a.Execute(ctx, task); err != nil {
		return true, err
	}
	return true, nil
}

// Execute runs the task's remaining steps.
func (a *Agent) Execute(ctx context.Context, task *store.Task) error {
	if !a.allowed(task.CreatedBy) {
		return a.fail(ctx, task, "صاحب المهمة مش مسموح له بالتنفيذ على ARTEX")
	}
	var payload store.Payload
	if len(task.Payload) > 0 {
		if err := json.Unmarshal(task.Payload, &payload); err != nil {
			return a.fail(ctx, task, fmt.Sprintf("payload غير صالح: %v", err))
		}
	}
	if len(payload.Steps) == 0 {
		return a.fail(ctx, task, "المهمة ملهاش خطوات قابلة للتنفيذ (تخطيط ARTEX لسه مش متوصل)")
	}

	if task.ThreadID != "" {
		_ = a.Store.PostToThread(context.WithoutCancel(ctx), task.ThreadID,
			fmt.Sprintf("بدأت تنفيذ: %s (%d خطوة).", task.Title, len(payload.Steps)))
	}

	state, err := a.Store.ResumeState(ctx, task.ID)
	if err != nil {
		return fmt.Errorf("resume_state: %w", err)
	}
	start := state.StepNo
	if start < 0 {
		start = 0
	}
	if start > 0 {
		_ = a.Store.AppendEvent(ctx, task.ID, "status",
			fmt.Sprintf("استكمال من الخطوة %d من %d", start+1, len(payload.Steps)), nil)
	}

	// Keep the lease alive while long steps run; stop when the task ends.
	hbCtx, stopHB := context.WithCancel(ctx)
	defer stopHB()
	go a.heartbeat(hbCtx, task.ID)

	started := time.Now()
	done := make([]stepOutcome, 0, len(payload.Steps))
	for i := start; i < len(payload.Steps); i++ {
		step := payload.Steps[i]
		if why := guardStep(step.Run); why != "" {
			msg := fmt.Sprintf("وقفت قبل التنفيذ: الخطوة %d فيها أمر ممنوع على ARTEX (%s).\nالأمر: %s", i+1, why, shortCmd(step.Run))
			_ = a.Store.AppendEvent(context.WithoutCancel(ctx), task.ID, "status", msg, nil)
			a.postThread(ctx, task, msg)
			return a.fail(ctx, task, "خطوة ممنوعة: "+why)
		}
		_ = a.Store.AppendEvent(ctx, task.ID, "log",
			fmt.Sprintf("خطوة %d/%d: %s", i+1, len(payload.Steps), step.Run), nil)

		if step.Connector != "" {
			injected, cerr := a.connectorSecret(ctx, task, step)
			if cerr != nil {
				// Denied, expired or misconfigured: do not retry and re-ask.
				return a.fail(ctx, task, cerr.Error())
			}
			step.Injected = injected
		}

		var tail outputTail
		code, runErr := a.Runner.Run(ctx, step, func(kind, text string) {
			_ = a.Store.AppendEvent(context.WithoutCancel(ctx), task.ID, kind, text, nil)
			tail.add(text)
		})
		if runErr != nil {
			reason := runErr.Error()
			if code != 0 {
				reason = fmt.Sprintf("%s (exit %d)", reason, code)
			}
			outcome, ferr := a.Store.RetryOrFail(context.WithoutCancel(ctx), task.ID, reason)
			if ferr != nil {
				return fmt.Errorf("retry_or_fail: %w", ferr)
			}
			a.logf("مهمة %s: %s (%s)", task.ID, outcome, reason)
			a.postThread(ctx, task, failureReply(task.Title, i+1, len(payload.Steps), step.Run, reason, tail.text(), outcome))
			return nil
		}
		done = append(done, stepOutcome{Index: i + 1, Cmd: step.Run, Code: code, Out: tail.text()})

		if err := a.Store.SaveCheckpoint(context.WithoutCancel(ctx), task.ID, i+1,
			map[string]any{"last_step": i, "command": step.Run}); err != nil {
			return fmt.Errorf("save_checkpoint: %w", err)
		}
	}

	_, err = a.Store.Complete(context.WithoutCancel(ctx), task.ID, a.ID, "succeeded", map[string]any{
		"steps":      len(payload.Steps),
		"duration_s": int(time.Since(started).Seconds()),
	})
	if err != nil {
		return fmt.Errorf("complete: %w", err)
	}
	a.postThread(ctx, task, resultReply(task.Title, done, int(time.Since(started).Seconds())))
	a.logf("خلصت مهمة %s", task.ID)
	return nil
}

func (a *Agent) fail(ctx context.Context, task *store.Task, reason string) error {
	_, err := a.Store.Complete(context.WithoutCancel(ctx), task.ID, a.ID, "failed",
		map[string]any{"error": reason})
	if err != nil {
		return fmt.Errorf("complete(failed): %w", err)
	}
	_ = a.Store.AppendEvent(context.WithoutCancel(ctx), task.ID, "status", "فشلت: "+reason, nil)
	return nil
}

func (a *Agent) heartbeat(ctx context.Context, taskID string) {
	lease := a.Lease
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	every := lease / 3
	if every < time.Second {
		every = time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := a.Store.Heartbeat(ctx, taskID, a.ID, lease); err != nil && !errors.Is(err, context.Canceled) {
				a.logf("heartbeat فشل: %v", err)
			}
		}
	}
}

func (a *Agent) allowed(user string) bool {
	if user == "" {
		return false
	}
	for _, u := range a.AllowedUsers {
		if u == user {
			return true
		}
	}
	return false
}

// connectorSecret asks the owner to approve this exact step, waits, and on
// approval returns CONNECTOR_SECRET for this step only. The secret value is
// read from ريمو's own environment by the approved secret_ref.
func (a *Agent) connectorSecret(ctx context.Context, task *store.Task, step store.Step) (map[string]string, error) {
	if a.Connectors == nil {
		return nil, errors.New("الـ connectors مش متفعلة على ARTEX")
	}
	action := "تشغيل الأمر: " + step.Run
	id, err := a.Connectors.RequestConnectorUse(ctx, task.ID, step.Connector, action)
	if err != nil {
		return nil, fmt.Errorf("طلب الموافقة فشل: %w", err)
	}
	_ = a.Store.AppendEvent(ctx, task.ID, "status",
		fmt.Sprintf("مستني موافقتك على استخدام «%s»", step.Connector), nil)

	wait, poll := a.ApprovalWait, a.ApprovalPoll
	if wait <= 0 {
		wait = 10 * time.Minute
	}
	if poll <= 0 {
		poll = 2 * time.Second
	}
	deadline := time.Now().Add(wait)
	for {
		st, err := a.Connectors.ConnectorRequestStatus(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("حالة الطلب: %w", err)
		}
		switch st {
		case "approved":
			ref, err := a.Connectors.ConsumeConnectorRequest(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("استهلاك الموافقة: %w", err)
			}
			if !strings.HasPrefix(ref, "CONNECTOR_") {
				return nil, errors.New("الموافقة اتستهلكت أو اتلغت")
			}
			val := os.Getenv(ref)
			if val == "" {
				return nil, fmt.Errorf("السر %s مش موجود في Codespaces secrets", ref)
			}
			return map[string]string{"CONNECTOR_SECRET": val}, nil
		case "denied":
			return nil, errors.New("رفضت استخدام الـ connector")
		case "expired", "used":
			return nil, errors.New("طلب الموافقة انتهى")
		}
		if time.Now().After(deadline) {
			return nil, errors.New("انتهت مهلة انتظار موافقتك")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(poll):
		}
	}
}

// postThread writes an assistant message into the task's chat thread. It is
// how results get back to the user in the app instead of only into the task
// log, and it never fails a task.
func (a *Agent) postThread(ctx context.Context, task *store.Task, msg string) {
	if task == nil || task.ThreadID == "" || strings.TrimSpace(msg) == "" {
		return
	}
	_ = a.Store.PostToThread(context.WithoutCancel(ctx), task.ThreadID, msg)
}

// stepOutcome is what one finished step produced, kept for the chat result.
type stepOutcome struct {
	Index int
	Cmd   string
	Code  int
	Out   string
}

const (
	// chatTailPerStep bounds one step's output inside the chat message.
	chatTailPerStep = 700
	// chatTailTotal bounds the whole result message: the app renders messages,
	// not logs, and a wall of text is not a result.
	chatTailTotal = 2600
	// tailLines is how many trailing output lines a step keeps.
	tailLines = 12
)

// outputTail keeps the last few lines of a step's output, bounded, so the
// chat message can show what actually happened without a megabyte of build
// noise.
type outputTail struct {
	lines []string
}

func (t *outputTail) add(text string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line) > 400 {
			line = line[:400] + "…"
		}
		t.lines = append(t.lines, line)
		if len(t.lines) > tailLines {
			t.lines = t.lines[len(t.lines)-tailLines:]
		}
	}
}

func (t *outputTail) text() string {
	s := strings.Join(t.lines, "\n")
	if len(s) > chatTailPerStep {
		s = "…" + s[len(s)-chatTailPerStep:]
	}
	return strings.TrimSpace(s)
}

func shortCmd(cmd string) string {
	cmd = strings.Join(strings.Fields(cmd), " ")
	if len(cmd) > 160 {
		return cmd[:160] + "…"
	}
	return cmd
}

// resultReply is the message the user gets when a task finishes: the real
// output of each step, not just a step count.
func resultReply(title string, done []stepOutcome, secs int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "خلصت: %s — %d خطوة في %d ثانية.\n", title, len(done), secs)
	for _, d := range done {
		fmt.Fprintf(&b, "\n▸ %s (exit %d)\n", shortCmd(d.Cmd), d.Code)
		out := strings.TrimSpace(d.Out)
		if out == "" {
			out = "(مفيش مخرجات)"
		}
		b.WriteString(out)
		b.WriteString("\n")
		if b.Len() > chatTailTotal {
			b.WriteString("\n…(باقي المخرجات في سجل المهمة)\n")
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// failureReply tells the user which step broke, why, and what it printed.
func failureReply(title string, idx, total int, cmd, reason, out, outcome string) string {
	var b strings.Builder
	if outcome == "requeued" {
		fmt.Fprintf(&b, "خطوة %d من %d فشلت في «%s»، وهعيد المحاولة.\n", idx, total, title)
	} else {
		fmt.Fprintf(&b, "وقفت: «%s» فشلت عند الخطوة %d من %d.\n", title, idx, total)
	}
	fmt.Fprintf(&b, "الأمر: %s\nالسبب: %s\n", shortCmd(cmd), reason)
	if strings.TrimSpace(out) != "" {
		b.WriteString("\nآخر المخرجات:\n")
		b.WriteString(strings.TrimSpace(out))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// blockedFragments are commands ARTEX must never run from a chat request.
// The planner is told not to produce them; this enforces it, because a small
// model does not reliably obey a prompt.
var blockedFragments = []struct{ frag, why string }{
	{"rm -rf ~", "مسح بيت المستخدم"},
	{"rm -rf .", "مسح المشروع"},
	{"mkfs", "تهيئة قرص"},
	{"dd if=", "كتابة خام على قرص"},
	{"shutdown", "إيقاف الجهاز"},
	{"reboot", "إعادة تشغيل الجهاز"},
	{"sudo ", "صلاحيات أعلى"},
	{"git push", "دفع كود لمستودع"},
	{"git reset --hard", "ضياع تغييرات"},
	{"git clean -", "مسح ملفات غير متتبعة"},
	{"chmod -r 777", "فتح صلاحيات"},
	{"curl -f ", "رفع بيانات"},
	{"curl -t ", "رفع بيانات"},
	{"curl --data", "رفع بيانات"},
	{"curl -d ", "رفع بيانات"},
	{"wget --post", "رفع بيانات"},
	{"nc -l", "فتح منفذ"},
}

// rootDelete matches deleting the filesystem root, but not /tmp or /home/... .
var rootDelete = regexp.MustCompile(`rm\s+-[a-z]*\s+/(\s|$|\*)`)

// guardStep returns why a step must not run, or "" when it is allowed.
func guardStep(cmd string) string {
	low := strings.ToLower(cmd)
	for _, b := range blockedFragments {
		if strings.Contains(low, b.frag) {
			return b.why
		}
	}
	if rootDelete.MatchString(low) {
		return "مسح جذري"
	}
	return ""
}
