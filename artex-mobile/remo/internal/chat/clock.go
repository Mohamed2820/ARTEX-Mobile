package chat

import (
	"net/http"
	"sync"
	"time"

	_ "time/tzdata" // Cairo zone must work even where the OS has no zoneinfo
)

var (
	clockMu   sync.Mutex
	clockSkew time.Duration
	clockAt   time.Time
)

// trueNow returns the current time. The Codespace clock can drift, so it is
// checked against the HTTP Date header of a public site at most every 30 min;
// if that check fails the system clock is used as is.
func trueNow() time.Time {
	clockMu.Lock()
	defer clockMu.Unlock()
	if time.Since(clockAt) > 30*time.Minute {
		clockAt = time.Now()
		c := http.Client{Timeout: 4 * time.Second}
		if resp, err := c.Head("https://www.cloudflare.com/"); err == nil {
			resp.Body.Close()
			if t, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
				clockSkew = time.Until(t)
			}
		}
	}
	return time.Now().Add(clockSkew)
}

var arDays = []string{"الأحد", "الاثنين", "الثلاثاء", "الأربعاء", "الخميس", "الجمعة", "السبت"}

// nowLine is the "current date and time" line injected into every chat.
func nowLine() string {
	loc, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		return ""
	}
	t := trueNow().In(loc)
	return "\n\nالتاريخ والوقت دلوقتي (القاهرة): " + arDays[t.Weekday()] + " " + t.Format("2006-01-02") + " الساعة " + t.Format("15:04") + ". استخدمه لما يسأل عن النهاردة أو الوقت، ومتخمنش تاريخ تاني."
}
