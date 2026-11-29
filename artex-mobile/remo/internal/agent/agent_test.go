package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/store"
)

type fakeStore struct {
	mu          sync.Mutex
	task        *store.Task
	resume      store.ResumeState
	events      []string
	checkpoints []int
	completed   string
	result      map[string]any
	retried     string
	heartbeats  int
}

func (f *fakeStore) Claim(ctx context.Context, agentID string, lease time.Duration, runners []string) (*store.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.task == nil {
		return nil, nil
	}
	t := f.task
	f.task = nil
	return t, nil
}

func (f *fakeStore) Heartbeat(ctx context.Context, taskID, agentID string, lease time.Duration) (bool, error) {
	f.mu.Lock()
	f.heartbeats++
	f.mu.Unlock()
	return true, nil
}

func (f *fakeStore) AppendEvent(ctx context.Context, taskID, kind, content string, data map[string]any) error {
	f.mu.Lock()
	f.events = append(f.events, kind+":"+content)
	f.mu.Unlock()
	return nil
}

func (f *fakeStore) SaveCheckpoint(ctx context.Context, taskID string, stepNo int, state map[string]any) error {
	f.mu.Lock()
	f.checkpoints = append(f.checkpoints, stepNo)
	f.mu.Unlock()
	return nil
}

func (f *fakeStore) ResumeState(ctx context.Context, taskID string) (store.ResumeState, error) {
	return f.resume, nil
}

func (f *fakeStore) Complete(ctx context.Context, taskID, agentID, status string, result map[string]any) (bool, error) {
	f.mu.Lock()
	f.completed = status
	f.result = result
	f.mu.Unlock()
	return true, nil
}

func (f *fakeStore) RetryOrFail(ctx context.Context, taskID, reason string) (string, error) {
	f.mu.Lock()
	f.retried = reason
	f.mu.Unlock()
	return "queued", nil
}

type fakeRunner struct {
	mu   sync.Mutex
	ran  []string
	fail string
}

func (r *fakeRunner) Run(ctx context.Context, step store.Step, sink func(kind, text string)) (int, error) {
	r.mu.Lock()
	r.ran = append(r.ran, step.Run)
	r.mu.Unlock()
	if sink != nil {
		sink("stdout", "output of "+step.Run)
	}
	if r.fail != "" && step.Run == r.fail {
		return 1, context.DeadlineExceeded
	}
	return 0, nil
}

func taskWithSteps(t *testing.T, steps ...string) *store.Task {
	t.Helper()
	payload := store.Payload{}
	for _, s := range steps {
		payload.Steps = append(payload.Steps, store.Step{Run: s})
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &store.Task{ID: "t-1", Title: "اختبار", Payload: raw, MaxAttempts: 3, Attempts: 1, CreatedBy: "u-owner"}
}

func TestExecuteRunsEveryStepAndCompletes(t *testing.T) {
	st := &fakeStore{}
	r := &fakeRunner{}
	a := &Agent{Store: st, Runner: r, ID: "remo-1", Lease: time.Minute, AllowedUsers: []string{"u-owner"}}

	if err := a.Execute(context.Background(), taskWithSteps(t, "one", "two", "three")); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if strings.Join(r.ran, ",") != "one,two,three" {
		t.Fatalf("ran = %v", r.ran)
	}
	if len(st.checkpoints) != 3 || st.checkpoints[2] != 3 {
		t.Fatalf("checkpoints = %v", st.checkpoints)
	}
	if st.completed != "succeeded" {
		t.Fatalf("completed = %q", st.completed)
	}
	if st.result["steps"].(int) != 3 {
		t.Fatalf("result = %#v", st.result)
	}
}

func TestExecuteResumesFromCheckpoint(t *testing.T) {
	st := &fakeStore{resume: store.ResumeState{StepNo: 2, State: map[string]any{}}}
	r := &fakeRunner{}
	a := &Agent{Store: st, Runner: r, ID: "remo-1", Lease: time.Minute, AllowedUsers: []string{"u-owner"}}

	if err := a.Execute(context.Background(), taskWithSteps(t, "one", "two", "three", "four")); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if strings.Join(r.ran, ",") != "three,four" {
		t.Fatalf("ran = %v (should skip the two checkpointed steps)", r.ran)
	}
	if st.completed != "succeeded" {
		t.Fatalf("completed = %q", st.completed)
	}
}

func TestExecuteRequeuesOnStepFailure(t *testing.T) {
	st := &fakeStore{}
	r := &fakeRunner{fail: "two"}
	a := &Agent{Store: st, Runner: r, ID: "remo-1", Lease: time.Minute, AllowedUsers: []string{"u-owner"}}

	if err := a.Execute(context.Background(), taskWithSteps(t, "one", "two", "three")); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if st.retried == "" {
		t.Fatal("expected retry_or_fail to be called")
	}
	if st.completed != "" {
		t.Fatalf("task must not complete on failure, got %q", st.completed)
	}
	if len(st.checkpoints) != 1 {
		t.Fatalf("checkpoints = %v, want only the step that succeeded", st.checkpoints)
	}
}

func TestExecuteFailsWhenTaskHasNoSteps(t *testing.T) {
	st := &fakeStore{}
	a := &Agent{Store: st, Runner: &fakeRunner{}, ID: "remo-1", AllowedUsers: []string{"u-owner"}}
	if err := a.Execute(context.Background(), taskWithSteps(t)); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if st.completed != "failed" {
		t.Fatalf("completed = %q, want failed", st.completed)
	}
}

func TestRunOnceReportsNoWork(t *testing.T) {
	a := &Agent{Store: &fakeStore{}, Runner: &fakeRunner{}, ID: "remo-1", AllowedUsers: []string{"u-owner"}}
	handled, err := a.RunOnce(context.Background())
	if err != nil || handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
}

func TestExecuteRefusesUnlistedOrAnonymousCreators(t *testing.T) {
	for name, allowed := range map[string][]string{"empty allowlist": nil, "other user": {"u-someone-else"}} {
		t.Run(name, func(t *testing.T) {
			st := &fakeStore{}
			r := &fakeRunner{}
			a := &Agent{Store: st, Runner: r, ID: "remo-1", AllowedUsers: allowed}
			if err := a.Execute(context.Background(), taskWithSteps(t, "echo hi")); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if st.completed != "failed" {
				t.Fatalf("completed = %q, want failed", st.completed)
			}
			if len(r.ran) != 0 {
				t.Fatalf("ran steps for a refused task: %v", r.ran)
			}
		})
	}
	t.Run("no creator", func(t *testing.T) {
		st := &fakeStore{}
		a := &Agent{Store: st, Runner: &fakeRunner{}, ID: "remo-1", AllowedUsers: []string{"u-owner"}}
		task := taskWithSteps(t, "echo hi")
		task.CreatedBy = ""
		_ = a.Execute(context.Background(), task)
		if st.completed != "failed" {
			t.Fatalf("completed = %q", st.completed)
		}
	})
}
