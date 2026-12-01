package chat

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	footQRe   = regexp.MustCompile(`نتيجة|ماتش|مباراة|مباراه|هزم|فاز`)
	footTeams = []string{"الأهلي", "الاهلي", "الزمالك", "بيراميدز", "المصري", "الإسماعيلي", "سموحة", "الاتحاد السكندري", "إنبي", "مودرن سبورت", "الجونة", "المنتخب"}
	scoreRe   = regexp.MustCompile(`([0-9]{1,2})\s*[-–:]\s*([0-9]{1,2})`)
	arMonths  = []string{"", "يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو", "يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر"}
)

var saudiRe = regexp.MustCompile(`السعودي|روشن|جدة|الجدة`)

type footSrc struct{ host, link, line, date, score string }

// footballReply answers a match-result question from fetched pages only: it quotes
// the sentence containing the score, with page date and clean link. It says
// "غير مؤكد" unless two different sites show the same score and the wanted date.
func (w *Worker) footballReply(ctx context.Context, userText string) (string, bool) {
	if !footQRe.MatchString(userText) {
		return "", false
	}
	team := ""
	for _, t := range footTeams {
		if strings.Contains(userText, t) {
			team = t
			break
		}
	}
	if team == "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	loc, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		loc = time.UTC
	}
	day := time.Now().In(loc)
	if strings.Contains(userText, "أمس") || strings.Contains(userText, "امبارح") {
		day = day.AddDate(0, 0, -1)
	}
	want := fmt.Sprintf("%d %s %d", day.Day(), arMonths[int(day.Month())], day.Year())
	qteam := team
	if team == "الأهلي" || team == "الاهلي" {
		qteam = "الأهلي المصري"
	}
	q := "نتيجة مباراة " + qteam + " " + want
	hits, serr := webSearch(ctx, q)
	if serr != nil || len(hits) == 0 {
		hits, serr = bingSearch(ctx, q)
	}
	log.Printf("football: search hits=%d err=%v want=%s", len(hits), serr, want)
	var got []footSrc
	seen := map[string]bool{}
	for i := 0; serr == nil && i < len(hits) && i < 8 && len(got) < 3; i++ {
		u, e := url.Parse(hits[i].URL)
		if e != nil || seen[u.Host] {
			continue
		}
		txt, e := webGet(ctx, hits[i].URL)
		if e != nil {
			log.Printf("football: fetch %s: %v", u.Host, e)
			continue
		}
		txt = arDigits.Replace(txt)
		if !strings.Contains(txt, want) {
			continue // page does not mention the wanted match date
		}
		rs := []rune(txt)
		line, score := "", ""
		for _, m := range scoreRe.FindAllStringSubmatchIndex(string(rs), -1) {
			s := string(rs)
			if (m[0] > 0 && s[m[0]-1] >= '0' && s[m[0]-1] <= '9') || (m[1] < len(s) && s[m[1]] >= '0' && s[m[1]] <= '9') {
				continue // part of a longer number such as a year or season
			}
			if (m[0] > 0 && s[m[0]-1] == '-') || (m[1] < len(s) && s[m[1]] == '-') {
				continue // formation like 4-3-3
			}
			a, b := m[0]-90, m[1]+90
			if a < 0 {
				a = 0
			}
			if b > len(s) {
				b = len(s)
			}
			win := strings.Join(strings.Fields(strings.ToValidUTF8(s[a:b], "")), " ")
			if strings.Contains(win, team) && !saudiRe.MatchString(win) && strings.Count(win, "-") < 6 {
				line, score = win, s[m[0]:m[1]]
				break
			}
		}
		if line == "" {
			continue
		}
		d := "غير موجود في الصفحة"
		if dm := pageDate.FindString(txt); dm != "" {
			d = dm
		}
		seen[u.Host] = true
		got = append(got, footSrc{host: strings.TrimPrefix(u.Host, "www."), link: prettyFull(hits[i].URL), line: line, date: d, score: strings.Join(strings.Fields(score), "")})
	}
	if len(got) == 0 {
		return "غير مؤكد: ما لقيتش نتيجة مباراة " + team + " بتاريخ " + want + " مكتوبة في صفحة قدرت أقرأها.", true
	}
	var sb strings.Builder
	sb.WriteString("نتيجة مباراة " + team + " (التاريخ المطلوب: " + want + "):\n")
	for i, g := range got {
		fmt.Fprintf(&sb, "%d) %s، تاريخ الصفحة: %s\nالمكتوب في الصفحة: «%s»\n%s\n", i+1, g.host, g.date, g.line, g.link)
	}
	same := 0
	dateOK := 0
	for _, g := range got {
		if g.score == got[0].score {
			same++
		}
		if g.date == want {
			dateOK++
		}
	}
	switch {
	case same >= 2 && dateOK >= 2:
		sb.WriteString("مؤكد: " + fmt.Sprint(same) + " مصادر بتقول " + got[0].score + " وتاريخ صفحتها " + want + ".")
	default:
		sb.WriteString("غير مؤكد: لازم مصدرين مختلفين على نفس النتيجة ونفس تاريخ المباراة (" + want + "). اقرأ الجمل أعلاه بنفسك قبل ما تعتمد على النتيجة.")
	}
	return sb.String(), true
}