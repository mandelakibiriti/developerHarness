package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// AnthropicVersion is the Messages API version sent with every call.
const AnthropicVersion = "2023-06-01"

// chatAnthropic calls an Anthropic Messages endpoint: POST {base}/messages
// with x-api-key, the system turns joined into "system", streamed.
func (c *Client) chatAnthropic(ctx context.Context, base string, messages []Message, maxTokens int) (string, Usage, error) {
	var system []string
	var turns []Message
	for _, m := range messages {
		if m.Role == "system" {
			system = append(system, m.Content)
			continue
		}
		turns = append(turns, m)
	}
	body := map[string]any{"model": c.cfg.Model, "max_tokens": maxTokens, "messages": anthropicTurns(turns), "stream": true}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/messages", bytes.NewReader(b))
	if err != nil {
		return "", Usage{}, err
	}
	setAnthropicHeaders(req, c.cfg.APIKey)
	setClientHeaders(req, c.cfg.Session)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", Usage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readAnthropicStream(resp.Body)
	}
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			In  int `json:"input_tokens"`
			Out int `json:"output_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", Usage{}, fmt.Errorf("provider returned non-JSON (HTTP %d) from POST %s: %s%s", resp.StatusCode, req.URL, truncate(raw, 120), hint(resp.StatusCode, req.URL.String()))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return "", Usage{}, fmt.Errorf("provider error (%d): %s%s", resp.StatusCode, msg, hint(resp.StatusCode, req.URL.String()))
	}
	var text strings.Builder
	for _, p := range out.Content {
		if p.Type == "text" {
			text.WriteString(p.Text)
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		return "", Usage{}, fmt.Errorf("provider returned an empty message")
	}
	return text.String(), Usage{PromptTokens: out.Usage.In, CompletionTokens: out.Usage.Out}, nil
}

func setAnthropicHeaders(req *http.Request, key string) {
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", AnthropicVersion)
}

// readAnthropicStream joins text deltas; a stream that ends before
// message_stop is an error, never a partial answer.
func readAnthropicStream(r io.Reader) (string, Usage, error) {
	var text strings.Builder
	var u Usage
	done := false
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Usage struct {
					In int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
			Usage struct {
				Out int `json:"output_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "message_start":
			u.PromptTokens = ev.Message.Usage.In
		case "content_block_delta":
			if ev.Delta.Type == "text_delta" {
				text.WriteString(ev.Delta.Text)
			}
		case "message_delta":
			u.CompletionTokens = ev.Usage.Out
		case "message_stop":
			done = true
		case "error":
			if ev.Error != nil {
				return "", Usage{}, fmt.Errorf("provider error: %s", ev.Error.Message)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", Usage{}, fmt.Errorf("the reply was cut off: %w", err)
	}
	if !done {
		return "", Usage{}, fmt.Errorf("the reply was cut off before it finished")
	}
	if strings.TrimSpace(text.String()) == "" {
		return "", Usage{}, fmt.Errorf("provider returned an empty message")
	}
	return text.String(), u, nil
}

// hint explains the usual cause of a status, naming the URL that failed.
func hint(status int, url string) string {
	switch status {
	case http.StatusMethodNotAllowed, http.StatusNotFound:
		return " (" + url + " is not an API endpoint: check the base URL, which usually ends in /v1, and the protocol)"
	case http.StatusUnauthorized, http.StatusForbidden:
		return " (the key was refused: check it, and that it belongs to this provider)"
	}
	return ""
}

// anthropicTurns writes turns in the Messages form: a string, or image blocks
// then the text.
func anthropicTurns(turns []Message) []any {
	out := make([]any, 0, len(turns))
	for _, m := range turns {
		if len(m.Images) == 0 {
			out = append(out, map[string]string{"role": m.Role, "content": m.Content})
			continue
		}
		var blocks []map[string]any
		for _, img := range m.Images {
			blocks = append(blocks, map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString(img)}})
		}
		blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
		out = append(out, map[string]any{"role": m.Role, "content": blocks})
	}
	return out
}
