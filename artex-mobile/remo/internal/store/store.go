// Package store is ريمو's contract with the control plane (Supabase).
// The web app never talks to these functions: they are service-role only.
package store

import (
	"context"
	"encoding/json"
	"time"
)

// Task mirrors a row of public.tasks.
type Task struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"project_id"`
	Title       string          `json:"title"`
	Goal        string          `json:"goal"`
	Runner      string          `json:"runner"`
	Status      string          `json:"status"`
	Priority    int             `json:"priority"`
	Payload     json.RawMessage `json:"payload"`
	ThreadID    string          `json:"thread_id,omitempty"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	CreatedBy   string          `json:"created_by,omitempty"`
}

// Step is one unit of work inside a task payload. A checkpoint is written
// after every step, so a restarted worker resumes at the first unfinished one.
type Step struct {
	Run            string            `json:"run"`
	Cwd            string            `json:"cwd,omitempty"`
	TimeoutSeconds int               `json:"timeout_seconds,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	// Connector names a vault connector this step needs. The step only runs
	// after the owner approves THIS use; the secret is exposed to this step
	// as $CONNECTOR_SECRET and nowhere else.
	Connector string `json:"connector,omitempty"`
	// Injected is set by ريمو after approval, never read from the payload.
	Injected map[string]string `json:"-"`
}

// Payload is the shape ريمو understands in tasks.payload.
type Payload struct {
	Steps []Step `json:"steps"`
}

// ResumeState is the newest checkpoint of a task.
type ResumeState struct {
	StepNo int            `json:"step_no"`
	State  map[string]any `json:"state"`
}

// Store is the worker-side API.
type Store interface {
	Claim(ctx context.Context, agentID string, lease time.Duration, runners []string) (*Task, error)
	Heartbeat(ctx context.Context, taskID, agentID string, lease time.Duration) (bool, error)
	AppendEvent(ctx context.Context, taskID, kind, content string, data map[string]any) error
	SaveCheckpoint(ctx context.Context, taskID string, stepNo int, state map[string]any) error
	ResumeState(ctx context.Context, taskID string) (ResumeState, error)
	Complete(ctx context.Context, taskID, agentID, status string, result map[string]any) (bool, error)
	RetryOrFail(ctx context.Context, taskID, reason string) (string, error)
	PostToThread(ctx context.Context, threadID, content string) error
}

// ConnectorStore is the approval flow behind the connector vault.
type ConnectorStore interface {
	RequestConnectorUse(ctx context.Context, taskID, connector, action string) (string, error)
	ConnectorRequestStatus(ctx context.Context, requestID string) (string, error)
	ConsumeConnectorRequest(ctx context.Context, requestID string) (string, error)
}
