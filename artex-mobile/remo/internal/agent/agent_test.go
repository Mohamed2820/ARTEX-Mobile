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
	thread      []string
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

type fakeConnectors struct {
	statuses []string // returned in order, last one repeats
	ref      string
	consumed int
	asked    string
}

func (f *fakeConnectors) RequestConnectorUse(_ context.Context, _, name, action string) (string, error) {
	f.asked = name + "|" + action
	return "req-1", nil
}
func (f *fakeConnectors) ConnectorRequestStatus(context.Context, string) (string, error) {
	s := f.statuses[0]
	if len(f.statuses) > 1 {
		f.statuses = f.statuses[1:]
	}
	return s, nil
}
func (f *fakeConnectors) ConsumeConnectorRequest(context.Context, string) (string, error) {
	f.consumed++
	return f.ref, nil
}

func connectorTask(t *testing.T) *store.Task {
	t.Helper()
	raw, _ := json.Marshal(store.Payload{Steps: []store.Step{{Run: "gh api user", Connector: "github-main"}}})
	return &store.Task{ID: "t-9", Payload: raw, MaxAttempts: 3, Attempts: 1, CreatedBy: "u-owner"}
}

type injectRunner struct{ got map[string]string }

func (r *injectRunner) Run(_ context.Context, s store.Step, _ func(string, string)) (int, error) {
	r.got = s.Injected
	return 0, nil
}

func TestConnectorStepWaitsForApprovalThenGetsSecretOnce(t *testing.T) {
	t.Setenv("CONNECTOR_GITHUB_MAIN", "ghp_example_secret_value")
	st := &fakeStore{}
	cs := &fakeConnectors{statuses: []string{"pending", "pending", "approved"}, ref: "CONNECTOR_GITHUB_MAIN"}
	r := &injectRunner{}
	a := &Agent{Store: st, Runner: r, ID: "remo-1", AllowedUsers: []string{"u-owner"},
		Connectors: cs, ApprovalPoll: time.Millisecond, ApprovalWait: time.Second}
	if err := a.Execute(context.Background(), connectorTask(t)); err != nil {
		t.Fatal(err)
	}
	if st.completed != "succeeded" || r.got["CONNECTOR_SECRET"] != "ghp_example_secret_value" || cs.consumed != 1 {
		t.Fatalf("completed=%s injected=%v consumed=%d", st.completed, r.got, cs.consumed)
	}
	if !strings.Contains(cs.asked, "github-main|") || !strings.Contains(cs.asked, "gh api user") {
		t.Fatalf("approval request must show the exact command, got %q", cs.asked)
	}
}

func TestConnectorStepDeniedExpiredOrUnconfiguredNeverRuns(t *testing.T) {
	for name, tc := range map[string]*fakeConnectors{
		"denied":  {statuses: []string{"denied"}},
		"expired": {statuses: []string{"expired"}},
		"timeout": {statuses: []string{"pending"}},
		"bad ref": {statuses: []string{"approved"}, ref: "SUPABASE_SERVICE_ROLE_KEY"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SUPABASE_SERVICE_ROLE_KEY", "must-never-be-injected")
			st := &fakeStore{}
			r := &injectRunner{}
			a := &Agent{Store: st, Runner: r, ID: "remo-1", AllowedUsers: []string{"u-owner"},
				Connectors: tc, ApprovalPoll: time.Millisecond, ApprovalWait: 20 * time.Millisecond}
			_ = a.Execute(context.Background(), connectorTask(t))
			if st.completed != "failed" || r.got != nil {
				t.Fatalf("completed=%s injected=%v", st.completed, r.got)
			}
		})
	}
	st := &fakeStore{}
	a := &Agent{Store: st, Runner: &injectRunner{}, ID: "remo-1", AllowedUsers: []string{"u-owner"}}
	_ = a.Execute(context.Background(), connectorTask(t))
	if st.completed != "failed" {
		t.Fatalf("no connector store: completed=%s", st.completed)
	}
}
func (f *fakeStore) PostToThread(ctx context.Context, threadID, content string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.thread = append(f.thread, content)
	return nil
}

// The user must see the real result in the chat, not a step count.
func TestExecutePostsRealOutputToThread(t *testing.T) {
	st := &fakeStore{}
	r := &fakeRunner{}
	a := &Agent{Store: st, Runner: r, ID: "remo-1", Lease: time.Minute, AllowedUsers: []string{"u-owner"}}
	task := taskWithSteps(t, "echo hi")
	task.ThreadID = "th-1"

	if err := a.Execute(context.Background(), task); err != nil {
		t.Fatalf("execute: %v", err)
	}
	joined := strings.Join(st.thread, "\n---\n")
	if !strings.Contains(joined, "خلصت") {
		t.Fatalf("no completion message: %q", joined)
	}
	if !strings.Contains(joined, "output of echo hi") {
		t.Fatalf("result message must carry the step output: %q", joined)
	}
	if !strings.Contains(joined, "exit 0") {
		t.Fatalf("result message must carry the exit code: %q", joined)
	}
}

// A chat request must never delete the filesystem, even if the planner says so.
func TestGuardBlocksDangerousStepBeforeItRuns(t *testing.T) {
	for _, cmd := range []string{"rm -rf /", "sudo apt-get install x", "git push origin main", "git reset --hard HEAD~1"} {
		t.Run(cmd, func(t *testing.T) {
			st := &fakeStore{}
			r := &fakeRunner{}
			a := &Agent{Store: st, Runner: r, ID: "remo-1", AllowedUsers: []string{"u-owner"}}
			task := taskWithSteps(t, cmd)
			task.ThreadID = "th-1"
			if err := a.Execute(context.Background(), task); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if len(r.ran) != 0 {
				t.Fatalf("blocked command ran: %v", r.ran)
			}
			if st.completed != "failed" {
				t.Fatalf("completed = %q, want failed", st.completed)
			}
			if joined := strings.Join(st.thread, "\n"); !strings.Contains(joined, "ممنوع") {
				t.Fatalf("user must be told why it stopped: %q", joined)
			}
		})
	}
}

// Ordinary cleanup commands must still run.
func TestGuardAllowsNormalCommands(t *testing.T) {
	for _, cmd := range []string{"rm -rf /tmp/pentest", "ls -1 | wc -l", "go test ./...", "curl -fsSL https://example.com"} {
		if why := guardStep(cmd); why != "" {
			t.Fatalf("%q was blocked: %s", cmd, why)
		}
	}
}
