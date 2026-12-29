// Additional API handlers: LLM test + model listing, per-request model
// selection, a project file tree, native-terminal launch, LearnHarness access,
// and token/cost visibility (TokenTelemetry + Agent Trail + the in-harness
// budget).
package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	harnessctx "github.com/devex/harness/context"
	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// clientFor builds a client for an optional per-request provider/model override,
// reusing the saved API key. The override picks the base URL from the provider
// defaults; switching a provider's key is done in Settings.
// effectiveLLM applies a per-request provider/model override to the saved
// config. Saved prices are kept only when the model is unchanged, so an
// override is never priced at another model's rate.
func (rt *Runtime) effectiveLLM(provider, model string) llm.Config {
	cfg := rt.currentLLM()
	eff := *cfg
	if id, ok := strings.CutPrefix(provider, "local:"); ok {
		// a model server on this machine: no key, nothing leaves the Mac
		for _, l := range localServers {
			if l.ID == id {
				return llm.Config{Provider: provider, BaseURL: l.BaseURL, APIKey: "local", Model: model}
			}
		}
	}
	if provider != "" && provider != cfg.Provider {
		if p, ok := llm.Lookup(provider); ok {
			eff.Provider = provider
			eff.BaseURL = p.BaseURL
			eff.APIKey = rt.keyFor(provider) // never send one provider's key to another
		}
	}
	if model != "" {
		eff.Model = model
	}
	if eff.Provider != cfg.Provider || eff.Model != cfg.Model {
		eff.USDPerMTokIn, eff.USDPerMTokOut = 0, 0
	}
	return eff
}

// compile builds the context bundle for one model call. Level defaults to the
// harness level.
func (rt *Runtime) compile(req compiler.Request) (compiler.Bundle, error) {
	if req.Level == "" {
		req.Level = rt.cfg.Level
	}
	c := &compiler.Compiler{Root: rt.root, Cfg: rt.cfg, Defaults: harnessctx.FS}
	return c.Compile(req)
}

// chat is the one path every harness model call takes: compile the context,
// call the model, then record token usage (and cost, when prices are set) on
// the shared log stamped with the context version, so Spend and the judge see
// this agent too.
func (rt *Runtime) chat(ctx context.Context, purpose, provider, model string, creq compiler.Request, msgs []llm.Message) (string, error) {
	reply, _, err := rt.chatCall(ctx, purpose, provider, model, creq, msgs)
	return reply, err
}

// callMeta names the model call that produced a reply, so what it wrote
// can say which model wrote it.
type callMeta struct{ Call, Provider, Model string }

func (rt *Runtime) chatCall(ctx context.Context, purpose, provider, model string, creq compiler.Request, msgs []llm.Message) (string, callMeta, error) {
	b, err := rt.compile(creq)
	if err != nil {
		return "", callMeta{}, fmt.Errorf("compile context: %w", err)
	}
	eff := rt.effectiveLLM(provider, model)
	eff.Session = sessionID(rt.root, purpose, msgs)
	eff.MaxTokens = maxTokensFor[purpose]
	if eff.MaxTokens == 0 {
		eff.MaxTokens = llm.DefaultMaxTokens
	}
	sys := strings.TrimSpace(b.System() + "\n\n" + rt.projectContext(creq.Mode, msgs))
	all := append([]llm.Message{{Role: "system", Content: sys}}, msgs...)
	call := newCallID()
	// Every model call leaves llm-request then llm-usage or llm-error in the
	// timeline, so the project log shows what the LLM was asked to do and how it went.
	rt.log.Append(events.Event{Ev: "llm-request", Tool: "llm", Data: map[string]any{
		"purpose": purpose, "provider": eff.Provider, "model": eff.Model, "messages": len(msgs),
		"prompt_chars": promptChars(all), "max_tokens": eff.MaxTokens, "preview": lastUserPreview(msgs),
		"call": call,
	}})
	start := time.Now()
	reply, usage, err := llm.New(eff).Chat(ctx, all)
	if errors.Is(err, llm.ErrReasoningBudget) && ctx.Err() == nil {
		// it thought until the budget ran out: ask once more, without thinking
		rt.log.Append(events.Event{Ev: "llm-retry", Tool: "llm", Data: map[string]any{
			"purpose": purpose, "provider": eff.Provider, "model": eff.Model, "call": call,
			"reason": "used its whole budget reasoning; asking again with thinking off", "duration_ms": time.Since(start).Milliseconds()}})
		eff.NoThink = true
		reply, usage, err = llm.New(eff).Chat(ctx, all)
	}
	ms := time.Since(start).Milliseconds()
	span := llmSpan{Call: call, Purpose: purpose, Provider: eff.Provider, Model: eff.Model, Start: start, End: time.Now(),
		MaxTokens: eff.MaxTokens, In: usage.PromptTokens, Out: usage.CompletionTokens}
	if err != nil {
		span.Err = err.Error()
	}
	exportSpan(span)
	if err != nil {
		rt.log.Append(events.Event{Ev: "llm-error", Tool: "llm", Data: map[string]any{
			"purpose": purpose, "provider": eff.Provider, "model": eff.Model, "duration_ms": ms,
			"cancelled": errors.Is(ctx.Err(), context.Canceled), "error": err.Error(),
			"call": call,
		}})
		return "", callMeta{call, eff.Provider, eff.Model}, err
	}
	rt.log.Append(events.Event{Ev: "llm-usage", Tool: "llm", Data: map[string]any{
		"purpose": purpose, "provider": eff.Provider, "model": eff.Model,
		"prompt_tokens": usage.PromptTokens, "completion_tokens": usage.CompletionTokens,
		"duration_ms": ms, "reply_chars": len(reply),
		"harness_version": b.Version,
		"call":            call,
	}})
	if usd, ok := eff.CostUSD(usage); ok {
		rt.log.Append(events.Event{Ev: "cost", Tool: "llm", Data: map[string]any{
			"amount": usd, "currency": "USD", "feature": purpose, "harness_version": b.Version,
		}})
	}
	// Persist the full request/response so the Trail can expand a call into the
	// whole conversation. Best-effort: a full disk must not fail the chat.
	_ = rt.saveTranscript(transcriptRecord{
		Call: call, T: time.Now().UTC().Format(time.RFC3339),
		Purpose: purpose, Provider: eff.Provider, Model: eff.Model, Mode: creq.Mode,
		Messages: msgs, Reply: reply,
	})
	return reply, callMeta{call, eff.Provider, eff.Model}, nil
}

func promptChars(msgs []llm.Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content)
	}
	return n
}

// lastUserPreview is a short, single-line hint of what was asked (not the full prompt).
func lastUserPreview(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			s := strings.Join(strings.Fields(msgs[i].Content), " ")
			if r := []rune(s); len(r) > 120 {
				s = string(r[:120]) + "…"
			}
			return s
		}
	}
	return ""
}

// maxTokensFor gives whole-document generations room; reasoning models spend
// much of the budget thinking before they answer. Unlisted purposes use the default.
var maxTokensFor = map[string]int{
	"research-plan":      4096,
	"docs-generate":      16384,
	"map-diagram":        8192,
	"figure-check":       8192,
	"floorplan-generate": 16384,
	"code-generate":      16384,
	"qe-propose":         16384,
	"explainer":          32768,
	"explainer-repair":   8192,
}

// --- /api/llm/test ---

func (rt *Runtime) handleLLMTest(w http.ResponseWriter, r *http.Request) {
	var err0 error
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		BaseURL  string `json:"base_url"`
		APIKey   string `json:"api_key"`
		Protocol string `json:"protocol"` // for a connection not saved yet
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if req.BaseURL != "" {
		if req.BaseURL, err0 = cleanBase(req.BaseURL); err0 != nil {
			http.Error(w, err0.Error(), http.StatusBadRequest)
			return
		}
	}
	key := req.APIKey
	if key == "" {
		key = rt.keyFor(req.Provider)
	}
	if key == "" {
		http.Error(w, "no API key", http.StatusBadRequest)
		return
	}
	base := req.BaseURL
	if base == "" {
		if p, ok := llm.Lookup(req.Provider); ok {
			base = rt.baseFor(p)
		}
	}
	if base == "" {
		http.Error(w, "unknown provider and no base_url", http.StatusBadRequest)
		return
	}
	model := req.Model
	if model == "" {
		if p, ok := llm.Lookup(req.Provider); ok && len(p.Models) > 0 {
			model = p.Models[0]
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	client := llm.New(llm.Config{Provider: req.Provider, Model: model, BaseURL: base, APIKey: key, Protocol: req.Protocol})
	start := time.Now()
	models, err := client.Test(ctx)
	rt.logKeyCheck(req.Provider, len(models), time.Since(start), err)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "models": models})
}

// --- /api/llm/models (live model list for a provider) ---

func (rt *Runtime) handleLLMModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	provider := r.URL.Query().Get("provider")
	cfg := rt.currentLLM()
	eff := *cfg
	if provider != "" && provider != cfg.Provider {
		if p, ok := llm.Lookup(provider); ok {
			eff.Provider = provider
			eff.BaseURL = p.BaseURL
			eff.APIKey = rt.keyFor(provider)
		}
	}
	if eff.APIKey == "" {
		http.Error(w, "no API key configured", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	models, err := llm.New(eff).Models(ctx)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"models": nil, "error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"models": models})
}

// --- /api/files (project file tree) ---

func (rt *Runtime) handleFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	relPath := r.URL.Query().Get("path")
	mode := r.URL.Query().Get("mode")
	root := rt.workDir()
	abs := root
	if relPath != "" {
		abs = filepath.Join(root, relPath)
		if rel, err := filepath.Rel(root, abs); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			http.Error(w, "path outside project", http.StatusBadRequest)
			return
		}
	}
	if mode == "read" {
		fi, err := os.Stat(abs)
		if err != nil || fi.IsDir() {
			http.Error(w, "not a file", http.StatusNotFound)
			return
		}
		if fi.Size() > 512*1024 {
			http.Error(w, "file too large", http.StatusBadRequest)
			return
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"path": relPath, "content": string(b)})
		return
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	type entry struct {
		Name  string `json:"name"`
		IsDir bool   `json:"is_dir"`
		Size  int64  `json:"size"`
	}
	out := make([]entry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue // hide dotfiles/.harness/.git
		}
		if e.IsDir() {
			out = append(out, entry{Name: name, IsDir: true})
		} else if fi, err := e.Info(); err == nil {
			out = append(out, entry{Name: name, Size: fi.Size()})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"path": relPath, "root": root, "entries": out})
}

// --- /api/terminal (open the OS terminal at the project root) ---

func (rt *Runtime) handleTerminal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir := rt.workDir()
	cmd := exec.Command("open", "-a", "Terminal", dir)
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "start", "cmd") // the new window inherits Dir
		cmd.Dir = dir
	}
	if err := cmd.Run(); err != nil {
		http.Error(w, "failed to open terminal: "+err.Error(), http.StatusInternalServerError)
		return
	}
	rt.log.Append(events.Event{Ev: "terminal", Data: map[string]any{"dir": dir}})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "opened", "dir": dir})
}

type probeResult struct {
	available bool
	status    int
}

func probe(url string) probeResult {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return probeResult{}
	}
	resp.Body.Close()
	return probeResult{available: resp.StatusCode < 500, status: resp.StatusCode}
}

// projectContext is the project text a call is grounded in. Files the user
// @-referenced in the latest message win; otherwise architect-mode calls (chat,
// spec, blueprint) get the project's docs/ so nothing is invented.
func (rt *Runtime) projectContext(mode string, msgs []llm.Message) string {
	last := ""
	for _, m := range msgs {
		if m.Role == "user" {
			last = m.Content
		}
	}
	if refs := rt.mentionedPaths(last); len(refs) > 0 {
		return rt.mentionContext(refs)
	}
	if mode == "architect" {
		return rt.docsContext()
	}
	return ""
}

// sessionID is stable for one conversation: the project, the purpose and its
// first message. Follow-ups and repair rounds share it, so a provider that
// caches by session (OpenCode Go) reuses the prompt.
func sessionID(root, purpose string, msgs []llm.Message) string {
	first := ""
	if len(msgs) > 0 {
		first = msgs[0].Content
	}
	sum := sha256.Sum256([]byte(root + "\x00" + purpose + "\x00" + first))
	return "harness-" + hex.EncodeToString(sum[:12])
}
