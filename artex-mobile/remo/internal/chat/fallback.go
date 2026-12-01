package chat

import (
	"context"
	"strings"
)

// Fallback tries each provider in order. It moves to the next one only when
// the current one failed before streaming anything and the failure looks like
// a quota, rate-limit, server or network problem. Image requests skip
// providers that cannot read images.
type Fallback struct {
	Providers []LLM
	Names     []string
	Logf      func(format string, args ...any)
}

func retriable(err error) bool {
	s := strings.ToLower(err.Error())
	for _, k := range []string{"429", "neurons", "quota", "rate limit", " 500", " 502", " 503", " 504", "timeout", "deadline", "eof", "connection", "no such host"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func hasImages(msgs []Message) bool {
	for _, m := range msgs {
		if len(m.Images) > 0 {
			return true
		}
	}
	return false
}

func (f *Fallback) Complete(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	var lastErr error
	imgs := hasImages(msgs)
	for i, p := range f.Providers {
		if imgs && i > 0 {
			if o, ok := p.(*OpenAI); !ok || !o.Vision {
				continue
			}
		}
		started := false
		out, err := p.Complete(ctx, msgs, func(d string) {
			started = true
			if onDelta != nil {
				onDelta(d)
			}
		})
		if err == nil {
			if i > 0 && f.Logf != nil {
				f.Logf("fallback: رد من المزود %s", f.name(i))
			}
			return out, nil
		}
		lastErr = err
		if started || !retriable(err) || ctx.Err() != nil {
			return out, err
		}
		if f.Logf != nil {
			f.Logf("مزود %s فشل (%v)، بجرب اللي بعده", f.name(i), short(err.Error(), 120))
		}
	}
	if lastErr == nil {
		lastErr = context.DeadlineExceeded
	}
	return "", lastErr
}

func (f *Fallback) name(i int) string {
	if i < len(f.Names) {
		return f.Names[i]
	}
	return "?"
}