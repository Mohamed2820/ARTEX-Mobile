package store

import (
	"strings"
	"os"
	"fmt"
	"context"

	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/chat"
)

// ChatStore adapts PostgREST to chat.Store (RPCs from 0006_chat.sql).
type ChatStore struct{ P *PostgREST }

func (c ChatStore) ClaimChat(ctx context.Context, agentID string) (*chat.UserMessage, error) {
	var rows []chat.UserMessage
	if err := c.P.rpc(ctx, "claim_chat", map[string]any{"p_agent_id": agentID}, &rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (c ChatStore) ChatContext(ctx context.Context, threadID string, limit int) (chat.Context, error) {
	var out chat.Context
	err := c.P.rpc(ctx, "chat_context", map[string]any{"p_thread": threadID, "p_limit": limit}, &out)
	return out, err
}

func (c ChatStore) PostAssistant(ctx context.Context, threadID, content string) (string, error) {
	var id string
	err := c.P.rpc(ctx, "post_assistant_message", map[string]any{"p_thread": threadID, "p_content": content}, &id)
	return id, err
}

func (c ChatStore) UpdateAssistant(ctx context.Context, id, content string) error {
	return c.P.rpc(ctx, "update_assistant_message", map[string]any{"p_id": id, "p_content": content}, nil)
}

func (c ChatStore) FinishChat(ctx context.Context, userMsgID, status string) error {
	return c.P.rpc(ctx, "finish_chat", map[string]any{"p_user_message": userMsgID, "p_status": status}, nil)
}

func (c ChatStore) UpsertMemory(ctx context.Context, projectID, key string, value map[string]any) error {
	return c.P.rpc(ctx, "upsert_memory", map[string]any{"p_project": projectID, "p_key": key, "p_value": value, "p_kind": "chat"}, nil)
}

// StepCwd is where chat-created task steps run.
func StepCwd() string {
	if v := strings.TrimSpace(os.Getenv("REMO_STEP_CWD")); v != "" {
		return v
	}
	return "/workspaces/ARTEX-Mobile"
}

// MaxChatSteps caps how many shell steps one chat request may queue.
const MaxChatSteps = 6

// CreateTask queues a real task for the agent worker, linked to the chat
// thread it came from, so the result can be posted back into that thread.
func (c ChatStore) CreateTask(ctx context.Context, threadID, projectID, createdBy, title, goal string, steps []string) (string, error) {
	clean := make([]string, 0, len(steps))
	for _, s := range steps {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		clean = append(clean, s)
		if len(clean) == MaxChatSteps {
			break
		}
	}
	if len(clean) == 0 {
		return "", fmt.Errorf("create_task: no steps")
	}
	if len(title) > 120 {
		title = title[:120]
	}
	cwd := StepCwd()
	plan := make([]Step, 0, len(clean))
	for _, s := range clean {
		plan = append(plan, Step{Run: s, Cwd: cwd, TimeoutSeconds: 600})
	}
	row := map[string]any{
		"thread_id":  threadID,
		"project_id": projectID,
		"title":      title,
		"goal":       goal,
		"runner":     "cloud",
		"status":     "queued",
		"payload":    map[string]any{"steps": plan},
	}
	if createdBy != "" {
		row["created_by"] = createdBy
	}
	var out []struct {
		ID string `json:"id"`
	}
	if err := c.P.insert(ctx, "tasks", row, &out); err != nil {
		return "", err
	}
	if len(out) == 0 {
		return "", fmt.Errorf("create_task: empty response")
	}
	return out[0].ID, nil
}

// PostToThread reports into a chat thread.
func (c ChatStore) PostToThread(ctx context.Context, threadID, content string) error {
	_, err := c.PostAssistant(ctx, threadID, content)
	return err
}
