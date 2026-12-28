// Package llm is the harness's model layer: a registry of hosted providers
// (Anthropic, NVIDIA NIM, DeepSeek, Gemini, OpenCode) behind one OpenAI-
// compatible chat client. System prompts are compiled from context/ by
// internal/compiler, not written here.
//
// Keys live in .harness/llm.json (git-ignored), never in code or logs. The
// client fails loudly: an empty or missing content field is an error, so a
// reasoning model that burned its budget on thinking never looks like a
// successful empty answer.
package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Provider is one hosted model endpoint. All are OpenAI-compatible
// (POST {base}/chat/completions with Authorization: Bearer).
type Provider struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	BaseURL string   `json:"base_url"`
	Models  []string `json:"models"`
	// EmbedModel is the provider's embedding model for code-graph search
	// (POST {base}/embeddings); "" when the provider has no embeddings API.
	EmbedModel string `json:"embed_model,omitempty"`
	// EmbedInputType marks APIs (NVIDIA NIM) that need input_type query|passage.
	EmbedInputType bool `json:"-"`
	// Protocol is "openai" (POST {base}/chat/completions, Bearer key; the
	// default) or "anthropic" (POST {base}/messages, x-api-key).
	Protocol string `json:"protocol,omitempty"`
	// SharesKey names another provider whose saved key this one uses when it
	// has none of its own (one OpenCode key works on Zen and on Go).
	SharesKey string `json:"shares_key,omitempty"`
	// Custom marks a connection the user added in Settings.
	Custom bool `json:"custom,omitempty"`
}

// Providers is the catalog. Base URLs and model names are defaults; both are
// overridable in the saved config. NVIDIA NIM base is integrate.api.nvidia.com/v1.
var Providers = []Provider{
	{ID: "claude", Label: "Claude (Anthropic)", BaseURL: "https://api.anthropic.com/v1",
		Models: []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2"}},
	{ID: "nvidia", Label: "NVIDIA NIM", BaseURL: "https://integrate.api.nvidia.com/v1",
		Models:     []string{"deepseek-ai/deepseek-r1", "meta/llama-3.3-70b-instruct", "nvidia/llama-3.1-nemotron-70b-instruct"},
		EmbedModel: "nvidia/nemotron-3.5-embed-1b", EmbedInputType: true},
	{ID: "deepseek", Label: "DeepSeek", BaseURL: "https://api.deepseek.com/v1",
		Models: []string{"deepseek-chat", "deepseek-reasoner"}},
	{ID: "gemini", Label: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai",
		Models:     []string{"gemini-2.5-flash", "gemini-2.5-pro"},
		EmbedModel: "gemini-embedding-001"},
	// OpenCode Zen: its API is under /zen/v1 (opencode.ai/v1 answers 405).
	{ID: "opencode", Label: "OpenCode Zen", BaseURL: "https://opencode.ai/zen/v1",
		Models: []string{"big-pickle"}},
	// OpenCode Go: the subscription's models, billed to the plan rather than
	// the Zen balance; same key, its own endpoint.
	{ID: "opencode-go", Label: "OpenCode Go", BaseURL: "https://opencode.ai/inference/go/v1",
		Models: []string{"muse-ember-1.1", "kimi-k3", "qwen3.8-flash"}, SharesKey: "opencode"},
}

var (
	connMu      sync.RWMutex
	connections []Provider
)

// SetConnections replaces the user's custom connections (from llm.json).
func SetConnections(list []Provider) {
	connMu.Lock()
	defer connMu.Unlock()
	connections = append([]Provider(nil), list...)
	for i := range connections {
		connections[i].Custom = true
	}
}

// Connections returns the user's custom connections.
func Connections() []Provider {
	connMu.RLock()
	defer connMu.RUnlock()
	return append([]Provider(nil), connections...)
}

// All is the catalog followed by the custom connections.
func All() []Provider { return append(append([]Provider(nil), Providers...), Connections()...) }

// ReadSaved loads .harness/llm.json: the active config and one API key per
// provider. A missing file is an empty config. A file from before per-provider
// keys has only api_key; it becomes the active provider's key.
func ReadSaved(path string) (Config, map[string]string) {
	var f struct {
		Config
		Keys map[string]string `json:"keys,omitempty"`
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if f.Keys == nil {
		f.Keys = map[string]string{}
	}
	if f.APIKey != "" && f.Keys[f.Provider] == "" {
		f.Keys[f.Provider] = f.APIKey
	}
	return f.Config, f.Keys
}

// Lookup returns a provider or custom connection by id.
func Lookup(id string) (Provider, bool) {
	for _, p := range All() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Config is the saved model selection and key.
type Config struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"base_url,omitempty"` // override the provider default
	APIKey   string `json:"api_key,omitempty"`  // never echoed back in responses
	// Protocol overrides the provider's ("openai" or "anthropic"); per call, not saved.
	Protocol string `json:"-"`
	// Optional prices (USD per million tokens). When set, each call also emits
	// a cost event so the budget sees this agent's spend; unset means tokens only.
	USDPerMTokIn  float64 `json:"usd_per_mtok_in,omitempty"`
	USDPerMTokOut float64 `json:"usd_per_mtok_out,omitempty"`
	// MaxTokens caps the reply (reasoning tokens included on reasoning models).
	// Per call, not saved; 0 means DefaultMaxTokens.
	MaxTokens int `json:"-"`
	// NoThink asks a reasoning model to answer without thinking first
	// (chat_template_kwargs enable_thinking: false). Per call, not saved.
	NoThink bool `json:"-"`
	// Session is a stable id for one conversation, sent as x-opencode-session
	// (OpenCode Go routes and caches by it). Per call, not saved.
	Session string `json:"-"`
}

// UserAgent names the harness to providers, as OpenCode Go asks of clients.
const UserAgent = "devex-harness/1.0"

// A call without a session (a key test, a one-off) is its own conversation.
func setClientHeaders(req *http.Request, session string) {
	req.Header.Set("User-Agent", UserAgent)
	if !strings.HasSuffix(req.URL.Hostname(), "opencode.ai") {
		return
	}
	if session == "" {
		var b [12]byte
		rand.Read(b[:])
		session = "harness-" + hex.EncodeToString(b[:])
	}
	req.Header.Set("x-opencode-session", session)
}

const DefaultMaxTokens = 4096

// Usage is the provider-reported token count for one call.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// CostUSD prices u with cfg's rates; ok is false when no rate is configured.
func (cfg Config) CostUSD(u Usage) (usd float64, ok bool) {
	if cfg.USDPerMTokIn == 0 && cfg.USDPerMTokOut == 0 {
		return 0, false
	}
	return (float64(u.PromptTokens)*cfg.USDPerMTokIn + float64(u.CompletionTokens)*cfg.USDPerMTokOut) / 1e6, true
}

// Message is one chat turn. Images (PNG bytes) go with the text to a model
// that can see: as image_url parts on OpenAI-compatible APIs, as image blocks
// on Anthropic's. A message without images is sent as plain text.
type Message struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  [][]byte `json:"-"`
}

type contentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

// MarshalJSON writes the OpenAI form: a string, or text and image parts.
func (m Message) MarshalJSON() ([]byte, error) {
	if len(m.Images) == 0 {
		return json.Marshal(struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}{m.Role, m.Content})
	}
	parts := []contentPart{{Type: "text", Text: m.Content}}
	for _, img := range m.Images {
		p := contentPart{Type: "image_url", ImageURL: &struct {
			URL string `json:"url"`
		}{"data:image/png;base64," + base64.StdEncoding.EncodeToString(img)}}
		parts = append(parts, p)
	}
	return json.Marshal(struct {
		Role    string        `json:"role"`
		Content []contentPart `json:"content"`
	}{m.Role, parts})
}

// Client calls one provider's OpenAI-compatible endpoint.
type Client struct {
	cfg  Config
	http *http.Client
}

// New builds a client for cfg.
func New(cfg Config) *Client {
	// Long generations on reasoning models can run for minutes; callers bound
	// each call with their context (the UI's Stop button cancels it).
	if cfg.Protocol == "" {
		if p, ok := Lookup(cfg.Provider); ok {
			cfg.Protocol = p.Protocol
		}
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: 15 * time.Minute}}
}

type chatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Temperature float64   `json:"temperature,omitempty"`
	// Stream keeps bytes flowing on long generations: without it a gateway
	// can drop a reply that takes minutes (NVIDIA's does after about 5).
	Stream        bool           `json:"stream"`
	StreamOptions *streamOptions `json:"stream_options,omitempty"`
	// ChatTemplateKwargs reaches the model's chat template on vLLM-style
	// servers (NVIDIA's included): enable_thinking false turns reasoning off.
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
	// ReasoningEffort is the OpenAI-style knob, sent only to OpenCode (Go
	// models accept it; NVIDIA's servers use the template kwargs instead).
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

// ErrReasoningBudget is a reply that spent its whole budget thinking.
var ErrReasoningBudget = errors.New("the model used its whole token budget reasoning and returned no answer")

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// streamChunk is one server-sent event of a streamed reply.
type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			// Reasoning and ReasoningDetails are how OpenCode (and OpenRouter)
			// send it; the details may be encrypted, but they are still thinking.
			Reasoning        string          `json:"reasoning"`
			ReasoningDetails json.RawMessage `json:"reasoning_details"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *Usage `json:"usage"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Chat sends messages and returns the assistant reply and token usage. An
// empty content field is an error (fail loud), including when a reasoning
// model returned only reasoning_content.
func (c *Client) Chat(ctx context.Context, messages []Message) (string, Usage, error) {
	if c.cfg.APIKey == "" {
		return "", Usage{}, fmt.Errorf("no API key set for provider %q", c.cfg.Provider)
	}
	base := strings.TrimRight(c.cfg.BaseURL, "/")
	maxTokens := c.cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	if c.cfg.Protocol == "anthropic" {
		return c.chatAnthropic(ctx, base, messages, maxTokens)
	}
	body := chatRequest{Model: c.cfg.Model, Messages: messages, MaxTokens: maxTokens, Temperature: 0.7,
		Stream: true, StreamOptions: &streamOptions{IncludeUsage: true}}
	if c.cfg.NoThink {
		body.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
		if strings.Contains(base, "opencode.ai") {
			body.ReasoningEffort = "low"
		}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", Usage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", Usage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	setClientHeaders(req, c.cfg.Session)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", Usage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readStream(resp.Body, maxTokens)
	}
	// A provider that ignores stream, and every error, answers with plain JSON.
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", Usage{}, err
	}
	var out chatResponse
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
	if len(out.Choices) == 0 {
		return "", Usage{}, fmt.Errorf("provider returned no choices")
	}
	content := stripThink(out.Choices[0].Message.Content)
	if strings.TrimSpace(content) == "" {
		if out.Choices[0].Message.ReasoningContent != "" {
			return "", Usage{}, fmt.Errorf("%w (%d tokens); try again or pick a non-reasoning model", ErrReasoningBudget, maxTokens)
		}
		return "", Usage{}, fmt.Errorf("provider returned an empty message")
	}
	return content, out.Usage, nil
}

// readStream joins a streamed reply's deltas. A cut connection mid-reply is
// an error, never a partial answer.
func readStream(r io.Reader, maxTokens int) (string, Usage, error) {
	var content, reasoning strings.Builder
	var usage Usage
	done := false
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			done = true
			break
		}
		var ch streamChunk
		if json.Unmarshal([]byte(data), &ch) != nil {
			continue
		}
		for _, c := range ch.Choices {
			content.WriteString(c.Delta.Content)
			reasoning.WriteString(c.Delta.ReasoningContent)
			reasoning.WriteString(c.Delta.Reasoning)
			if len(c.Delta.ReasoningDetails) > 2 {
				reasoning.WriteString("…")
			}
		}
		if ch.Usage != nil {
			usage = *ch.Usage
		}
	}
	if err := sc.Err(); err != nil {
		return "", Usage{}, fmt.Errorf("the reply was cut off: %w", err)
	}
	if !done {
		return "", Usage{}, fmt.Errorf("the reply was cut off before it finished")
	}
	out := stripThink(content.String())
	if strings.TrimSpace(out) == "" {
		if reasoning.Len() > 0 {
			return "", Usage{}, fmt.Errorf("%w (%d tokens); try again or pick a non-reasoning model", ErrReasoningBudget, maxTokens)
		}
		return "", Usage{}, fmt.Errorf("provider returned an empty message")
	}
	return out, usage, nil
}

// stripThink drops an inline <think>…</think> block that some reasoning models
// (e.g. DeepSeek-R1 on NIM) put in content instead of reasoning_content.
func stripThink(s string) string {
	if i := strings.LastIndex(s, "</think>"); i >= 0 {
		return strings.TrimSpace(s[i+len("</think>"):])
	}
	return s
}

func truncate(b []byte, n int) string {
	s := string(b)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
