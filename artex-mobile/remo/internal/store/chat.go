package store

import (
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
