package chat

import (
	"context"
	"fmt"
	"testing"
)

type stubLLM struct {
	err   error
	out   string
	calls int
}

func (s *stubLLM) Complete(ctx context.Context, m []Message, on func(string)) (string, error) {
	s.calls++
	if s.err != nil {
		return "", s.err
	}
	on(s.out)
	return s.out, nil
}

func TestFallbackMovesOnQuotaError(t *testing.T) {
	a := &stubLLM{err: fmt.Errorf("model API 429 Too Many Requests: neurons")}
	b := &stubLLM{out: "ok"}
	f := &Fallback{Providers: []LLM{a, b}, Names: []string{"a", "b"}}
	got, err := f.Complete(context.Background(), []Message{{Role: "user", Content: "hi"}}, func(string) {})
	if err != nil || got != "ok" || a.calls != 1 || b.calls != 1 {
		t.Fatalf("got=%q err=%v a=%d b=%d", got, err, a.calls, b.calls)
	}
}

func TestFallbackDoesNotHideRealErrors(t *testing.T) {
	a := &stubLLM{err: fmt.Errorf("model API 400 Bad Request")}
	b := &stubLLM{out: "ok"}
	f := &Fallback{Providers: []LLM{a, b}}
	if _, err := f.Complete(context.Background(), nil, func(string) {}); err == nil || b.calls != 0 {
		t.Fatalf("err=%v b=%d", err, b.calls)
	}
}