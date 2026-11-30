package store

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClaimParsesTaskAndSendsServiceHeaders(t *testing.T) {
	var gotPath, gotKey, gotAuth string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("apikey")
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[{"id":"t-1","project_id":"p-1","title":"بناء","runner":"cloud","status":"running","attempts":1,"max_attempts":3,"payload":{"steps":[{"run":"echo hi"}]}}]`)
	}))
	defer srv.Close()

	c := New(srv.URL+"/", "service-key")
	task, err := c.Claim(context.Background(), "remo-1", 120*time.Second, []string{"cloud"})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if gotPath != "/rest/v1/rpc/claim_task" {
		t.Fatalf("path = %s", gotPath)
	}
	if gotKey != "service-key" || gotAuth != "Bearer service-key" {
		t.Fatalf("headers apikey=%q auth=%q", gotKey, gotAuth)
	}
	if gotBody["p_agent_id"] != "remo-1" || gotBody["p_lease_seconds"].(float64) != 120 {
		t.Fatalf("body = %#v", gotBody)
	}
	if task == nil || task.ID != "t-1" || task.Attempts != 1 {
		t.Fatalf("task = %#v", task)
	}
	var p Payload
	if err := json.Unmarshal(task.Payload, &p); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if len(p.Steps) != 1 || p.Steps[0].Run != "echo hi" {
		t.Fatalf("steps = %#v", p.Steps)
	}
}

func TestClaimEmptyQueueReturnsNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[]`)
	}))
	defer srv.Close()

	task, err := New(srv.URL, "k").Claim(context.Background(), "remo-1", time.Minute, nil)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if task != nil {
		t.Fatalf("expected nil task, got %#v", task)
	}
}

func TestRPCSurfacesServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"message":"bad key"}`)
	}))
	defer srv.Close()

	_, err := New(srv.URL, "k").Heartbeat(context.Background(), "t-1", "remo-1", time.Minute)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
}

func TestSaveCheckpointSendsStepAndState(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	err := New(srv.URL, "k").SaveCheckpoint(context.Background(), "t-1", 2, map[string]any{"last": "ok"})
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if body["p_task_id"] != "t-1" || body["p_step_no"].(float64) != 2 {
		t.Fatalf("body = %#v", body)
	}
}
