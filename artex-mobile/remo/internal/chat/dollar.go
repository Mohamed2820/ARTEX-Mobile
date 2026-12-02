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

var dollarRe = regexp.MustCompile(`دولار|الدولار|USD`)

var (
	usdCtxRe = regexp.MustCompile(`الدولار|دولار|الشراء|شراء|البيع|بيع`)
	usdNumRe = regexp.MustCompile(`([0-9٠-٩]{2}[.,][0-9٠-٩]{1,2})`)
)

// hosts known to publish the Egyptian pound rate every day
var usdPreferred = []string{"youm7.com", "almasryalyoum.com", "masrawy.com", "elwatannews.com", "alborsaanews.com", "al-ain.com", "shorouknews.com", "cbe.org.eg"}

type usdSrc struct {
	host, link, date string
	buy, sell        float64
	hasPair          bool
	price            float64
}

func usdVal(raw string) (float64, bool) {
	s := strings.ReplaceAll(strings.ReplaceAll(raw, ",", "."), "٬", ".")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 20 || v > 200 {
		return 0, false
	}
	return v, true
}

// usdPage pulls the pound-per-dollar figures a page states next to a dollar word.
// It returns the most repeated value, plus buy and sell when both appear.
func usdPage(txt string) (buy, sell float64, hasPair bool, price float64, ok bool) {
	kindVals := map[string][]float64{}
	all := map[float64]int{}
	for _, loc := range usdCtxRe.FindAllStringIndex(txt, -1) {
		end := loc[1] + 120
		if end > len(txt) {
			end = len(txt)
		}
		m := usdNumRe.FindStringSubmatch(txt[loc[1]:end])
		if m == nil {
			continue
		}
		v, good := usdVal(m[1])
		if !good {
			continue
		}
		kind := txt[loc[0]:loc[1]]
		kindVals[kind] = append(kindVals[kind], v)
		all[v]++
	}
	if len(all) == 0 {
		return 0, 0, false, 0, false
	}
	best, bestN := 0.0, 0
	for v, n := range all {
		if n > bestN || (n == bestN && v > best) {
			best, bestN = v, n
		}
	}
	mode := func(kinds []string) (float64, bool) {
		c := map[float64]int{}
		for _, k := range kinds {
			for _, v := range kindVals[k] {
				c[v]++
			}
		}
		bv, bn := 0.0, 0
		for v, n := range c {
			if n > bn {
				bv, bn = v, n
			}
		}
		return bv, bn > 0
	}
	b, okB := mode([]string{"الشراء", "شراء"})
	s, okS := mode([]string{"البيع", "بيع"})
	if okB && okS && b < s && s-b < 1.0 {
		return b, s, true, best, true
	}
	return 0, 0, false, best, true
}

func usdRank(host string) int {
	for i, h := range usdPreferred {
		if host == h || strings.HasSuffix(host, "."+h) {
			return i
		}
	}
	return len(usdPreferred) + 1
}

// dollarReply answers dollar-price questions from real pages with a fixed format:
// two different sites, each with its own figure, page date and link.
// It returns ok=false when the question is not about the dollar.
func (w *Worker) dollarReply(ctx context.Context, userText string) (string, bool) {
	if !dollarRe.MatchString(userText) {
		return "", false
	}
	if strings.Contains(userText, "ذهب") || strings.Contains(userText, "دهب") {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	hits, err := webSearch(ctx, "سعر الدولار اليوم في مصر "+dayStamp())
	if err != nil {
		hits, err = bingSearch(ctx, "سعر الدولار اليوم في مصر "+dayStamp())
	}
	log.Printf("dollar: search hits=%d err=%v", len(hits), err)
	var cand []usdSrc
	seen := map[string]bool{}
	for i := 0; err == nil && i < len(hits) && i < 10; i++ {
		u, e := url.Parse(hits[i].URL)
		if e != nil || u.Host == "" || seen[u.Host] {
			continue
		}
		seen[u.Host] = true
		txt, e := webGet(ctx, hits[i].URL)
		if e != nil {
			log.Printf("dollar: fetch %s: %v", u.Host, e)
			continue
		}
		txt = arDigits.Replace(txt)
		dm := pageDate.FindString(txt)
		if dm == "" {
			log.Printf("dollar: no page date on %s", u.Host)
			continue
		}
		buy, sell, pair, price, ok := usdPage(txt)
		if !ok {
			log.Printf("dollar: no price on %s", u.Host)
			continue
		}
		cand = append(cand, usdSrc{host: strings.TrimPrefix(u.Host, "www."), link: prettyFull(hits[i].URL), date: dm, buy: buy, sell: sell, hasPair: pair, price: price})
	}
	// preferred news sources first, then the rest, keeping page order within a rank
	for i := 1; i < len(cand); i++ {
		for j := i; j > 0 && usdRank(cand[j].host) < usdRank(cand[j-1].host); j-- {
			cand[j], cand[j-1] = cand[j-1], cand[j]
		}
	}
	got := cand
	if len(got) > 2 {
		got = got[:2]
	}
	var sb strings.Builder
	if len(got) == 0 {
		return "غير مؤكد: ما قدرتش أقرأ سعر الدولار من أي صفحة عليها تاريخ النهاردة.", true
	}
	sb.WriteString("سعر الدولار في مصر (اليوم " + dayStamp() + "):\n")
	for i, g := range got {
		if g.hasPair {
			fmt.Fprintf(&sb, "%d) %s: شراء %.2f، بيع %.2f جنيه، تاريخ الصفحة: %s\n%s\n", i+1, g.host, g.buy, g.sell, g.date, g.link)
			continue
		}
		fmt.Fprintf(&sb, "%d) %s: %.2f جنيه، تاريخ الصفحة: %s\n%s\n", i+1, g.host, g.price, g.date, g.link)
	}
	switch {
	case len(got) < 2:
		sb.WriteString("غير مؤكد: لقيت مصدر واحد بس، والسعر ممكن يتغير خلال اليوم.")
	default:
		a, b := got[0].price, got[1].price
		if d := (a - b) / b; d < 0.015 && d > -0.015 {
			sb.WriteString("المصدرين متقاربين. الأسعار بتتغير خلال اليوم.")
		} else {
			sb.WriteString("غير مؤكد: المصدرين مختلفين، وماقدرش أحدد أيهما أدق.")
		}
	}
	return sb.String(), true
}
