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

func (o *OpenAI) Complete(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	model := o.Model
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
	body, _ := json.Marshal(map[string]any{"model": model, "messages": toWire(msgs, o.Vision), "stream": true})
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
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		if d := chunk.Choices[0].Delta.Content; d != "" {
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

// completeCFVision uses Cloudflare Workers AI's native endpoint for image
// requests: the OpenAI-compatible route rejects image parts for the Llama
// vision model ("Unable to add image..."), while /ai/run takes prompt + image
// (raw base64) and works. Non-streaming; the whole reply goes out as one delta.
func (o *OpenAI) completeCFVision(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	var prompt strings.Builder
	img := ""
	for _, m := range msgs {
		switch m.Role {
		case "system":
			prompt.WriteString(m.Content + "\n\n")
		case "assistant":
			prompt.WriteString("المساعد: " + m.Content + "\n")
		default:
			prompt.WriteString("المستخدم: " + m.Content + "\n")
		}
		if len(m.Images) > 0 {
			u := m.Images[len(m.Images)-1]
			if i := strings.Index(u, "base64,"); i >= 0 {
				u = u[i+len("base64,"):]
			}
			img = u
		}
	}
	prompt.WriteString("المساعد:")
	native := strings.TrimSuffix(o.BaseURL, "/v1") + "/run/" + o.VisionModel
	body, _ := json.Marshal(map[string]any{"prompt": prompt.String(), "image": img, "max_tokens": 1024})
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
	if onDelta != nil {
		onDelta(text)
	}
	return text, nil
}
