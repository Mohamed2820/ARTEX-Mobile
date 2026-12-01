// ريمو (Remo) — the remote agent of ARTEX-Mobile.
//
// It pulls tasks from Supabase, runs them on this machine (a GitHub Codespace
// by default), streams output back, checkpoints every step, and resumes the
// same task after the environment stops and starts again.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/agent"
	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/chat"
	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/runner"
	"github.com/Mohamed2820/ARTEX-Mobile/artex-mobile/remo/internal/store"
)

func main() {
	log.SetFlags(log.LstdFlags)

	baseURL := os.Getenv("SUPABASE_URL")
	key := firstEnv("SUPABASE_SERVICE_ROLE_KEY", "SUPABASE_SERVICE_KEY")
	if baseURL == "" || key == "" {
		log.Fatal("لازم SUPABASE_URL و SUPABASE_SERVICE_ROLE_KEY — راجع artex-mobile/README.md")
	}

	if len(splitList(os.Getenv("REMO_ALLOWED_USERS"))) == 0 {
		log.Print("تحذير: REMO_ALLOWED_USERS فاضي، ومفيش مهمة هتتنفذ لحد ما تحط id بتاعك")
	}

	id := os.Getenv("REMO_ID")
	if id == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "remo"
		}
		id = "remo-" + host
	}

	pg := store.New(baseURL, key)
	a := &agent.Agent{
		Store:        pg,
		Runner:       runner.Shell{DefaultTimeout: durationEnv("REMO_STEP_TIMEOUT_SECONDS", 30*time.Minute)},
		ID:           id,
		Lease:        durationEnv("REMO_LEASE_SECONDS", 2*time.Minute),
		Poll:         durationEnv("REMO_POLL_SECONDS", 3*time.Second),
		Runners:      splitList(os.Getenv("REMO_RUNNERS")),
		AllowedUsers: splitList(os.Getenv("REMO_ALLOWED_USERS")),
		Connectors:   pg,
		Log:          func(format string, args ...any) { log.Printf(format, args...) },
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var llm chat.LLM
	if u, m := os.Getenv("LLM_BASE_URL"), os.Getenv("LLM_MODEL"); u != "" && m != "" {
		o := chat.NewOpenAI(u, os.Getenv("LLM_API_KEY"), m)
		o.Vision = os.Getenv("LLM_VISION") == "1"
		o.VisionModel = os.Getenv("LLM_VISION_MODEL")
		llm = o
		log.Printf("شات: النموذج %s", m)
		provs, names := []chat.LLM{o}, []string{"primary"}
		for _, p := range []string{"LLM2", "LLM3", "LLM4"} {
			if u2, m2 := os.Getenv(p+"_BASE_URL"), os.Getenv(p+"_MODEL"); u2 != "" && m2 != "" && os.Getenv(p+"_API_KEY") != "" {
				provs = append(provs, chat.NewOpenAI(u2, os.Getenv(p+"_API_KEY"), m2))
				names = append(names, p+":"+m2)
				log.Printf("شات: مزود احتياطي %s", m2)
			}
		}
		if len(provs) > 1 {
			llm = &chat.Fallback{Providers: provs, Names: names, Logf: func(f string, a ...any) { log.Printf(f, a...) }}
		}
	} else {
		log.Print("شات: LLM_BASE_URL/LLM_MODEL مش متظبطين، الرد هيبقى رسالة توضيح")
	}
	cw := &chat.Worker{
		Store: store.ChatStore{P: pg}, LLM: llm, AgentID: id,
		AllowedUsers: a.AllowedUsers, Poll: a.Poll,
		RepoDir: repoDir(),
		Log:     func(format string, args ...any) { log.Printf(format, args...) },
	}

	log.Printf("ريمو شغال · id=%s · runners=%v", a.ID, a.Runners)

	if os.Getenv("REMO_ONCE") == "1" {
		handled, err := a.RunOnce(ctx)
		if err != nil {
			log.Fatalf("خطأ: %v", err)
		}
		fmt.Printf("handled=%v\n", handled)
		return
	}

	go cw.Loop(ctx)

	if err := a.Loop(ctx); err != nil {
		log.Fatalf("خطأ: %v", err)
	}
	log.Print("ريمو وقف")
}

// repoDir is the checkout ARTEX works in: the planner reads it for context and
// steps run from its root.
func repoDir() string {
	if d := os.Getenv("REMO_REPO_DIR"); d != "" {
		return d
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}

func firstEnv(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

func durationEnv(name string, def time.Duration) time.Duration {
	raw := os.Getenv(name)
	if raw == "" {
		return def
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		return time.Duration(secs) * time.Second
	}
	if d, err := time.ParseDuration(raw); err == nil {
		return d
	}
	return def
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}