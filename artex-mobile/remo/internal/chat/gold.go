package chat

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var goldRe = regexp.MustCompile(`(ذهب|الذهب|دهب).*(عيار|جرام|سعر)|عيار\s*21`)

var (
	goldNumRe = regexp.MustCompile(`عيار\s*21[^0-9٠-٩]{0,80}?([0-9٠-٩][0-9٠-٩,٬\.]{2,7})`)
	pageDate  = regexp.MustCompile(`([0-9٠-٩]{1,2})\s*(ديسمبر|نوفمبر|أكتوبر|اكتوبر|سبتمبر)\s*(20[0-9٠-٩]{2})`)
	arDigits  = strings.NewReplacer("٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9", "٬", ",")
)

type goldSrc struct {
	host, link, date string
	price            int
}

// goldReply answers gold-price questions from real pages with a fixed format:
// two prices from two different sites, each with source name, link and page date.
// It returns ok=false when the question is not about gold.
func (w *Worker) goldReply(ctx context.Context, userText string) (string, bool) {
	if !goldRe.MatchString(userText) || strings.Contains(userText, "عالمي") {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	hits, err := webSearch(ctx, "سعر الذهب اليوم في مصر عيار 21 "+dayStamp())
	if err != nil {
		hits, err = bingSearch(ctx, "سعر الذهب اليوم في مصر عيار 21 "+dayStamp())
	}
	log.Printf("gold: search hits=%d err=%v", len(hits), err)
	var got []goldSrc
	seen := map[string]bool{}
	for i := 0; err == nil && i < len(hits) && i < 8 && len(got) < 2; i++ {
		u, e := url.Parse(hits[i].URL)
		if e != nil || seen[u.Host] {
			continue
		}
		txt, e := webGet(ctx, hits[i].URL)
		if e != nil {
			log.Printf("gold: fetch %s: %v", u.Host, e)
			continue
		}
		txt = arDigits.Replace(txt)
		m := goldNumRe.FindStringSubmatch(txt)
		if m == nil {
			log.Printf("gold: no price on %s", u.Host)
			continue
		}
		p, e := strconv.Atoi(strings.Split(strings.ReplaceAll(m[1], ",", ""), ".")[0])
		if e != nil || p < 2000 || p > 20000 {
			continue
		}
		d := "غير موجود في الصفحة"
		if dm := pageDate.FindString(txt); dm != "" {
			d = dm
		}
		seen[u.Host] = true
		got = append(got, goldSrc{host: strings.TrimPrefix(u.Host, "www."), link: prettyFull(hits[i].URL), date: d, price: p})
	}
	var sb strings.Builder
	if len(got) == 0 {
		return "غير مؤكد: ما قدرتش أقرأ سعر عيار 21 من أي صفحة دلوقتي.", true
	}
	sb.WriteString("سعر جرام الذهب عيار 21 في مصر (اليوم " + dayStamp() + "):\n")
	for i, g := range got {
		fmt.Fprintf(&sb, "%d) %s: %d جنيه، تاريخ الصفحة: %s\n%s\n", i+1, g.host, g.price, g.date, g.link)
	}
	switch {
	case len(got) < 2:
		sb.WriteString("غير مؤكد: لقيت مصدر واحد بس، والسعر ممكن يتغير خلال اليوم.")
	default:
		a, b := float64(got[0].price), float64(got[1].price)
		if d := (a - b) / b; d < 0.015 && d > -0.015 {
			sb.WriteString("المصدرين متقاربين. الأسعار بتتغير خلال اليوم.")
		} else {
			sb.WriteString("غير مؤكد: المصدرين مختلفين، وماقدرش أحدد أيهما أدق.")
		}
	}
	return sb.String(), true
}

// prettyFull returns host + decoded path + decoded query: a clean, full, clickable link.
func prettyFull(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	p := u.Path
	if d, e := url.PathUnescape(p); e == nil {
		p = d
	}
	return "https://" + u.Host + p
}

// newsReply lists up to 8 headlines from a known official feed, one per entry:
// title, full link, publish date. ok=false when the question is not a feed news question.
func (w *Worker) newsReply(ctx context.Context, userText string) (string, bool) {
	if !strings.Contains(userText, "خبر") && !strings.Contains(userText, "أخبار") && !strings.Contains(userText, "اخبار") {
		return "", false
	}
	for kw, feed := range knownFeeds {
		if !strings.Contains(userText, kw) {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		txt, err := webFeed(cctx, feed)
		if err != nil {
			return "", false
		}
		var sb strings.Builder
		sb.WriteString("آخر أخبار " + kw + " (من الـRSS الرسمي):\n")
		n := 0
		for _, ln := range strings.Split(txt, "\n") {
			parts := strings.Split(strings.TrimPrefix(ln, "- "), " | ")
			if len(parts) < 3 || n >= 8 {
				continue
			}
			n++
			fmt.Fprintf(&sb, "%d) %s\n%s\n%s\n", n, parts[0], prettyFull(parts[1]), parts[2])
		}
		return sb.String(), n > 0
	}
	return "", false
}