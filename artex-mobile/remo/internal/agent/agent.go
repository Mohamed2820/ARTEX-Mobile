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
	for i := start; i < len(payload.Steps); i++ {
		step := payload.Steps[i]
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

		code, runErr := a.Runner.Run(ctx, step, func(kind, text string) {
			_ = a.Store.AppendEvent(context.WithoutCancel(ctx), task.ID, kind, text, nil)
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
			return nil
		}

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
	if task.ThreadID != "" {
		_ = a.Store.PostToThread(context.WithoutCancel(ctx), task.ThreadID,
			fmt.Sprintf("خلصت: %s — %d خطوة في %d ثانية. التفاصيل في سجل المهمة.",
				task.Title, len(payload.Steps), int(time.Since(started).Seconds())))
	}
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
