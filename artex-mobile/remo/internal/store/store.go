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
}
