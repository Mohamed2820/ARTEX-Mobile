package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

// OpenAI talks to any OpenAI-compatible /chat/completions endpoint
// (Groq, OpenRouter, Together, Ollama, ...). The caller picks the provider.
type OpenAI struct {
	BaseURL     string // e.g. https://api.example.com/v1
	APIKey      string
	Model       string
	Client      *http.Client
	Vision      bool   // model accepts image_url parts (LLM_VISION=1)
	VisionModel string // optional separate model for image requests (LLM_VISION_MODEL)
}

type wirePart struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	ImageURL map[string]any `json:"image_url,omitempty"`
}

type wireMsg struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// toWire converts messages to the OpenAI wire format. Images become image_url
// parts when the model supports vision; otherwise a short note replaces them.
func toWire(msgs []Message, vision bool) []wireMsg {
	out := make([]wireMsg, 0, len(msgs))
	for _, m := range msgs {
		if len(m.Images) == 0 {
			out = append(out, wireMsg{Role: m.Role, Content: m.Content})
			continue
		}
		if !vision {
			out = append(out, wireMsg{Role: m.Role, Content: m.Content + "\n[المستخدم أرفق صورة، والنموذج الحالي مش بيدعم الرؤية]"})
			continue
		}
		parts := []wirePart{{Type: "text", Text: m.Content}}
		for _, u := range m.Images {
			parts = append(parts, wirePart{Type: "image_url", ImageURL: map[string]any{"url": u}})
		}
		out = append(out, wireMsg{Role: m.Role, Content: parts})
	}
	return out
}

func NewOpenAI(baseURL, key, model string) *OpenAI {
	return &OpenAI{
		BaseURL: strings.TrimRight(baseURL, "/"), APIKey: key, Model: model,
		Client: &http.Client{Timeout: 3 * time.Minute},
	}
}

type cheapKey struct{}

// cheapCtx marks a call as a small helper task (planning, search decision,
// memory extraction) that should use the cheaper model to save free-tier quota.
func cheapCtx(ctx context.Context) context.Context { return context.WithValue(ctx, cheapKey{}, true) }

const cfCheapModel = "@cf/meta/llama-3.1-8b-instruct-fp8-fast"

func (o *OpenAI) Complete(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	model := o.Model
	maxTok := 1200
	if ctx.Value(cheapKey{}) != nil && strings.HasSuffix(o.BaseURL, "/ai/v1") {
		model = cfCheapModel
		maxTok = 400
	}
	if o.Vision && o.VisionModel != "" {
		for _, m := range msgs {
			if len(m.Images) > 0 {
				if strings.HasSuffix(o.BaseURL, "/ai/v1") {
					return o.completeCFVision(ctx, msgs, onDelta)
				}
				model = o.VisionModel
				break
			}
		}
	}
	body, _ := json.Marshal(map[string]any{"model": model, "messages": toWire(msgs, o.Vision), "stream": true, "max_tokens": maxTok})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.APIKey)
	}
	resp, err := o.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return "", fmt.Errorf("model API %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}

	var full strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					// Some backends stream a numeric token as a bare JSON number,
					// which a string field silently drops.
					Content json.RawMessage `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		if d := stripForeign(rawText(chunk.Choices[0].Delta.Content)); d != "" {
			full.WriteString(d)
			if onDelta != nil {
				onDelta(d)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return full.String(), err
	}
	return full.String(), nil
}

// degenerate reports whether a model reply is a runaway loop: a wall of
// symbols, or the same line over and over. Small vision models do this when
// the prompt is a long flattened transcript.
func degenerate(s string) bool {
	t := strings.TrimSpace(s)
	r := []rune(t)
	if len(r) < 30 {
		return false
	}
	letters, solid := 0, 0
	for _, c := range r {
		if c == ' ' || c == '\n' || c == '\t' {
			continue
		}
		solid++
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			letters++
		}
	}
	if solid > 0 && float64(letters)/float64(solid) < 0.3 {
		return true
	}
	lines := strings.Split(t, "\n")
	if len(lines) >= 4 {
		seen := map[string]bool{}
		for _, l := range lines {
			seen[strings.TrimSpace(l)] = true
		}
		if len(seen)*3 <= len(lines) {
			return true
		}
	}
	return false
}

const visionFailReply = "مش قادر أقرا الصورة دي بشكل موثوق دلوقتي، نموذج الصور رجّع كلام مكرر. جرّب تبعتها تاني أو تقصّها على الجزء المهم، أو قولي إيه اللي فيها وأنا أكمل معاك."

// completeCFVision uses Cloudflare Workers AI's native endpoint for image
// requests: the OpenAI-compatible route rejects image parts for the Llama
// vision model ("Unable to add image..."), while /ai/run takes prompt + image
// (raw base64) and works. Non-streaming; the whole reply goes out as one delta.
//
// The prompt is only a short instruction plus the user's latest question. A
// flattened transcript of the whole chat made the model echo the question or
// print a wall of asterisks, so a looping reply is retried once with a plainer
// prompt and a stronger repetition penalty, and never returned as an answer.
func (o *OpenAI) completeCFVision(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	img, q := "", ""
	for _, m := range msgs {
		if m.Role != "user" {
			continue
		}
		q = m.Content
		if len(m.Images) > 0 {
			u := m.Images[len(m.Images)-1]
			if i := strings.Index(u, "base64,"); i >= 0 {
				u = u[i+len("base64,"):]
			}
			img = u
		}
	}
	q = strings.TrimSpace(q)
	if len([]rune(q)) > 1500 {
		q = string([]rune(q)[:1500])
	}
	attempts := []struct {
		prompt  string
		temp    float64
		penalty float64
	}{
		{"أنت ARTEX، مساعد ودود. بص على الصورة وجاوب على السؤال بالعربي المصري في جمل قصيرة وواضحة، من غير ما تكرر السؤال.\n\nالسؤال: " + q, 0.4, 1.3},
		{"Look carefully at the image and answer the question in Egyptian Arabic, in two or three short sentences. Do not repeat the question.\n\nQuestion: " + q, 0.6, 1.5},
	}
	for _, a := range attempts {
		text, err := o.cfRun(ctx, a.prompt, img, a.temp, a.penalty)
		if err != nil {
			return "", err
		}
		if degenerate(text) {
			continue
		}
		if onDelta != nil {
			onDelta(text)
		}
		return text, nil
	}
	if onDelta != nil {
		onDelta(visionFailReply)
	}
	return visionFailReply, nil
}

func (o *OpenAI) cfRun(ctx context.Context, prompt, img string, temp, penalty float64) (string, error) {
	native := strings.TrimSuffix(o.BaseURL, "/v1") + "/run/" + o.VisionModel
	body, _ := json.Marshal(map[string]any{
		"prompt": prompt, "image": img, "max_tokens": 500,
		"temperature": temp, "repetition_penalty": penalty,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, native, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.APIKey)
	}
	resp, err := o.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("vision API %s: %s", resp.Status, strings.TrimSpace(string(raw[:min(len(raw), 2048)])))
	}
	var out struct {
		Result struct {
			Response string `json:"response"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	text := strings.TrimSpace(out.Result.Response)
	if text == "" {
		return "", fmt.Errorf("vision API: empty reply")
	}
	return text, nil
}

// rawText turns a streamed content value into text: a JSON string is decoded,
// a bare number or other literal is kept as written, null is empty.
func rawText(r json.RawMessage) string {
	t := strings.TrimSpace(string(r))
	if t == "" || t == "null" {
		return ""
	}
	if strings.HasPrefix(t, "\"") {
		var s string
		if json.Unmarshal(r, &s) == nil {
			return s
		}
	}
	return t
}

// stripForeign drops CJK, Hangul and Cyrillic characters the model sometimes
// leaks into Arabic replies.
func stripForeign(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) ||
			unicode.Is(unicode.Hangul, r) || unicode.Is(unicode.Cyrillic, r) {
			return -1
		}
		return r
	}, s)
}