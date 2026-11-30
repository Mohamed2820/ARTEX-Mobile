package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/store"
)

func collect() (Sink, *[]string) {
	var lines []string
	return func(kind, text string) { lines = append(lines, kind+":"+text) }, &lines
}

func TestRunCapturesOutput(t *testing.T) {
	sink, lines := collect()
	code, err := Shell{DefaultTimeout: 10 * time.Second}.Run(
		context.Background(), store.Step{Run: "printf 'hello\\nworld\\n'"}, sink)
	if err != nil || code != 0 {
		t.Fatalf("run: code=%d err=%v", code, err)
	}
	got := strings.Join(*lines, "|")
	if !strings.Contains(got, "stdout:hello") || !strings.Contains(got, "stdout:world") {
		t.Fatalf("streamed lines = %q", got)
	}
}

func TestRunReportsFailure(t *testing.T) {
	sink, _ := collect()
	code, err := Shell{DefaultTimeout: 10 * time.Second}.Run(
		context.Background(), store.Step{Run: "echo boom >&2; exit 3"}, sink)
	if err == nil {
		t.Fatal("expected an error for a failing step")
	}
	if code != 3 {
		t.Fatalf("exit code = %d, want 3", code)
	}
}

func TestRunHonoursTimeout(t *testing.T) {
	sink, _ := collect()
	start := time.Now()
	_, err := Shell{}.Run(context.Background(), store.Step{Run: "sleep 5", TimeoutSeconds: 1}, sink)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatalf("timeout did not stop the step: %s", time.Since(start))
	}
}

func TestRunUsesWorkingDirAndEnv(t *testing.T) {
	dir := t.TempDir()
	sink, lines := collect()
	_, err := Shell{DefaultTimeout: 10 * time.Second}.Run(context.Background(),
		store.Step{Run: "pwd; echo $ARTEX_TEST", Cwd: dir, Env: map[string]string{"ARTEX_TEST": "ok"}}, sink)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := strings.Join(*lines, "|")
	if !strings.Contains(got, dir) || !strings.Contains(got, "stdout:ok") {
		t.Fatalf("lines = %q", got)
	}
}

func TestStepDoesNotInheritWorkerSecrets(t *testing.T) {
	t.Setenv("SUPABASE_SERVICE_ROLE_KEY", "super-secret-service-role-value")
	t.Setenv("SOME_API_TOKEN", "another-secret-token-value")
	sink, lines := collect()
	_, err := Shell{DefaultTimeout: 10 * time.Second}.Run(
		context.Background(), store.Step{Run: "env"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(*lines, "|")
	if strings.Contains(got, "super-secret") || strings.Contains(got, "another-secret") ||
		strings.Contains(got, "SUPABASE_SERVICE_ROLE_KEY") {
		t.Fatalf("worker secret leaked into step env/output: %q", got)
	}
}

func TestStepEnvBlocksDangerousKeys(t *testing.T) {
	sink, lines := collect()
	_, err := Shell{DefaultTimeout: 10 * time.Second}.Run(context.Background(),
		store.Step{Run: "echo ld=$LD_PRELOAD sb=$SUPABASE_URL ok=$MY_VAR",
			Env: map[string]string{"LD_PRELOAD": "/tmp/x.so", "SUPABASE_URL": "x", "MY_VAR": "fine"}}, sink)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(*lines, "|")
	if !strings.Contains(got, "ld= sb= ok=fine") {
		t.Fatalf("env filtering wrong: %q", got)
	}
}

func TestOutputIsRedactedAndCapped(t *testing.T) {
	c := &collector{redact: []string{"topsecretvalue123"}, budget: 50}
	var got []string
	c.sink = func(k, s string) { got = append(got, s) }
	w := c.stream("stdout")
	_, _ = w.Write([]byte("key=topsecretvalue123\n"))
	if len(got) != 1 || strings.Contains(got[0], "topsecret") {
		t.Fatalf("not redacted: %v", got)
	}
	for i := 0; i < 20; i++ {
		_, _ = w.Write([]byte("0123456789012345678901234567890\n"))
	}
	if len(got) > 5 {
		t.Fatalf("budget not enforced, %d lines", len(got))
	}
}

func TestInjectedSecretReachesOnlyThisStepAndIsRedacted(t *testing.T) {
	sink, lines := collect()
	_, err := Shell{DefaultTimeout: 10 * time.Second}.Run(context.Background(),
		store.Step{Run: "echo token=$CONNECTOR_SECRET", Injected: map[string]string{"CONNECTOR_SECRET": "abcd-1234-secret"}}, sink)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(*lines, "|")
	if strings.Contains(got, "abcd-1234-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("secret not redacted: %q", got)
	}
	sink2, lines2 := collect()
	_, _ = Shell{DefaultTimeout: 10 * time.Second}.Run(context.Background(), store.Step{Run: "echo [$CONNECTOR_SECRET]"}, sink2)
	if !strings.Contains(strings.Join(*lines2, "|"), "[]") {
		t.Fatalf("secret leaked into a later step: %v", *lines2)
	}
}
