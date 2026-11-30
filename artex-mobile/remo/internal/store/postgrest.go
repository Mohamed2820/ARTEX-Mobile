package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// PostgREST talks to Supabase over its REST API using the service-role key.
// Every call is an RPC from 0002_rpc.sql.
type PostgREST struct {
	BaseURL string
	APIKey  string
	Client  *http.Client
}

// New returns a client for https://<project>.supabase.co.
func New(baseURL, apiKey string) *PostgREST {
	return &PostgREST{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		Client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (p *PostgREST) rpc(ctx context.Context, fn string, body map[string]any, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/rest/v1/rpc/"+fn, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", p.APIKey)
	req.Header.Set("Authorization", "Bearer "+p.APIKey)

	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("rpc %s: %s: %s", fn, resp.Status, strings.TrimSpace(string(data)))
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (p *PostgREST) Claim(ctx context.Context, agentID string, lease time.Duration, runners []string) (*Task, error) {
	body := map[string]any{
		"p_agent_id":      agentID,
		"p_lease_seconds": int(lease.Seconds()),
	}
	if len(runners) > 0 {
		body["p_runners"] = runners
	}
	var rows []Task
	if err := p.rpc(ctx, "claim_task", body, &rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (p *PostgREST) Heartbeat(ctx context.Context, taskID, agentID string, lease time.Duration) (bool, error) {
	var ok bool
	err := p.rpc(ctx, "heartbeat_task", map[string]any{
		"p_task_id":       taskID,
		"p_agent_id":      agentID,
		"p_lease_seconds": int(lease.Seconds()),
	}, &ok)
	return ok, err
}

func (p *PostgREST) AppendEvent(ctx context.Context, taskID, kind, content string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	return p.rpc(ctx, "append_event", map[string]any{
		"p_task_id": taskID,
		"p_kind":    kind,
		"p_content": content,
		"p_data":    data,
	}, nil)
}

func (p *PostgREST) SaveCheckpoint(ctx context.Context, taskID string, stepNo int, state map[string]any) error {
	if state == nil {
		state = map[string]any{}
	}
	return p.rpc(ctx, "save_checkpoint", map[string]any{
		"p_task_id": taskID,
		"p_step_no": stepNo,
		"p_state":   state,
	}, nil)
}

func (p *PostgREST) ResumeState(ctx context.Context, taskID string) (ResumeState, error) {
	var out ResumeState
	err := p.rpc(ctx, "resume_state", map[string]any{"p_task_id": taskID}, &out)
	if err != nil {
		return ResumeState{}, err
	}
	if out.State == nil {
		out.State = map[string]any{}
	}
	return out, nil
}

func (p *PostgREST) Complete(ctx context.Context, taskID, agentID, status string, result map[string]any) (bool, error) {
	if result == nil {
		result = map[string]any{}
	}
	var ok bool
	err := p.rpc(ctx, "complete_task", map[string]any{
		"p_task_id":  taskID,
		"p_agent_id": agentID,
		"p_status":   status,
		"p_result":   result,
	}, &ok)
	return ok, err
}

func (p *PostgREST) RetryOrFail(ctx context.Context, taskID, reason string) (string, error) {
	var out string
	err := p.rpc(ctx, "retry_or_fail", map[string]any{
		"p_task_id": taskID,
		"p_reason":  reason,
	}, &out)
	return out, err
}

func (p *PostgREST) RequestConnectorUse(ctx context.Context, taskID, connector, action string) (string, error) {
	var id string
	err := p.rpc(ctx, "request_connector_use", map[string]any{
		"p_task": taskID, "p_connector_name": connector, "p_action": action,
	}, &id)
	return id, err
}

func (p *PostgREST) ConnectorRequestStatus(ctx context.Context, requestID string) (string, error) {
	var st string
	err := p.rpc(ctx, "connector_request_status", map[string]any{"p_id": requestID}, &st)
	return st, err
}

// ConsumeConnectorRequest returns the secret_ref (env var name) exactly once,
// or "" when the request is not approved/unexpired.
func (p *PostgREST) ConsumeConnectorRequest(ctx context.Context, requestID string) (string, error) {
	var ref *string
	if err := p.rpc(ctx, "consume_connector_request", map[string]any{"p_id": requestID}, &ref); err != nil {
		return "", err
	}
	if ref == nil {
		return "", nil
	}
	return *ref, nil
}

// insert POSTs one row to a PostgREST table and decodes the representation.
func (p *PostgREST) insert(ctx context.Context, table string, row map[string]any, out any) error {
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/rest/v1/"+table, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", p.APIKey)
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	req.Header.Set("Prefer", "return=representation")
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("insert %s: %s: %s", table, resp.Status, strings.TrimSpace(string(data)))
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

// PostToThread writes one assistant message into a chat thread: this is how
// ARTEX reports task results back into the conversation they came from.
func (p *PostgREST) PostToThread(ctx context.Context, threadID, content string) error {
	if threadID == "" {
		return nil
	}
	var id string
	return p.rpc(ctx, "post_assistant_message", map[string]any{"p_thread": threadID, "p_content": content}, &id)
}
