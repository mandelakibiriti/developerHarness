// API handlers for the native harness views: LLM settings + chat, architecture
// docs, floorplan blueprint, knowledge graph, plannotator review, and the
// skill-level toggle. Everything writes into the project (docs/, floorplan/,
// graphify-out/) rather than redirecting to another app.
package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
	"github.com/devex/harness/internal/track"
)

func (rt *Runtime) llmConfigPath() string { return filepath.Join(rt.home, "llm.json") }
func (rt *Runtime) docsDir() string       { return filepath.Join(rt.workDir(), "docs") }
func (rt *Runtime) floorplanDir() string  { return filepath.Join(rt.workDir(), "floorplan") }
func (rt *Runtime) graphFile() string {
	return filepath.Join(rt.workDir(), "graphify-out", "graph.json")
}

// readLLMFromDisk loads the active config and per-provider keys. A file from
// before per-provider keys has only api_key; it becomes the active provider's key.
func (rt *Runtime) readLLMFromDisk() (*llm.Config, map[string]string) {
	cfg, keys := llm.ReadSaved(rt.llmConfigPath())
	var f llmFile
	if b, err := os.ReadFile(rt.llmConfigPath()); err == nil && json.Unmarshal(b, &f) == nil {
		llm.SetConnections(f.Connections)
	}
	return &cfg, keys
}

func (rt *Runtime) currentLLM() *llm.Config {
	rt.llmMu.Lock()
	defer rt.llmMu.Unlock()
	if rt.llmCfg == nil {
		rt.llmCfg = &llm.Config{}
	}
	return rt.llmCfg
}

// --- /api/llm ---

type llmStatus struct {
	Providers []llm.Provider `json:"providers"`
	Provider  string         `json:"provider"`
	Model     string         `json:"model"`
	BaseURL   string         `json:"base_url"`
	HasKey    bool           `json:"has_key"`
	// Configured lists provider ids with a saved key (keys are never echoed).
	Configured []string `json:"configured"`
}

func (rt *Runtime) handleLLM(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := rt.currentLLM()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(llmStatus{
			Providers:  llm.All(),
			Provider:   cfg.Provider,
			Model:      cfg.Model,
			BaseURL:    cfg.BaseURL,
			HasKey:     cfg.APIKey != "",
			Configured: rt.configuredProviders(),
		})
	case http.MethodPut:
		var req struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
			BaseURL  string `json:"base_url"`
			APIKey   string `json:"api_key"`
			// Optional USD per million tokens; enables cost events for this agent.
			USDPerMTokIn  float64 `json:"usd_per_mtok_in"`
			USDPerMTokOut float64 `json:"usd_per_mtok_out"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		p, ok := llm.Lookup(req.Provider)
		if !ok && req.BaseURL == "" {
			http.Error(w, "unknown provider and no base_url override", http.StatusBadRequest)
			return
		}
		base := req.BaseURL
		if base == "" {
			base = p.BaseURL
			if cur := rt.currentLLM(); cur.Provider == req.Provider && cur.BaseURL != "" {
				base = cur.BaseURL // keep a saved override when re-saving the same provider
			}
		}
		model := req.Model
		if model == "" && ok && len(p.Models) > 0 {
			model = p.Models[0]
		}
		// An empty api_key keeps the provider's saved key, so switching model never wipes it.
		key := req.APIKey
		if key == "" {
			key = rt.keyFor(req.Provider)
		}
		cfg := &llm.Config{Provider: req.Provider, Model: model, BaseURL: base, APIKey: key,
			USDPerMTokIn: req.USDPerMTokIn, USDPerMTokOut: req.USDPerMTokOut}
		rt.llmMu.Lock()
		keys := make(map[string]string, len(rt.llmKeys)+1)
		for k, v := range rt.llmKeys {
			keys[k] = v
		}
		rt.llmMu.Unlock()
		if key != "" {
			keys[req.Provider] = key
		}
		b, _ := json.MarshalIndent(llmFile{Config: *cfg, Keys: keys, Connections: llm.Connections()}, "", "  ")
		if err := os.WriteFile(rt.llmConfigPath(), b, 0o600); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		rt.llmMu.Lock()
		rt.llmCfg = cfg
		rt.llmKeys = keys
		delete(rt.llmAvail, req.Provider) // re-check this provider on next /available
		rt.llmMu.Unlock()
		rt.log.Append(events.Event{Ev: "llm-configured", Data: map[string]any{"provider": cfg.Provider, "model": cfg.Model}})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(llmStatus{Providers: llm.All(), Provider: cfg.Provider, Model: cfg.Model, BaseURL: cfg.BaseURL,
			HasKey: cfg.APIKey != "", Configured: rt.configuredProviders()})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// --- /api/chat ---

type chatRequest struct {
	Messages []llm.Message `json:"messages"`
	Mode     string        `json:"mode"`
	Level    string        `json:"level"`
	Provider string        `json:"provider"`
	Model    string        `json:"model"`
	Domain   string        `json:"domain"` // lessons domain, e.g. "go"; "" = general
}

func (rt *Runtime) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
		http.Error(w, "no API key configured — add one in Settings", http.StatusBadRequest)
		return
	}
	level := req.Level
	if level == "" {
		level = rt.cfg.Level
	}
	// not the page's context: a reply still being written when the page
	// reloads is finished and saved, and Earlier chats can bring it back
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
	defer cancel()
	reply, err := rt.chat(ctx, "chat", req.Provider, req.Model,
		compiler.Request{Mode: req.Mode, Level: level, Domain: req.Domain}, req.Messages)
	if err != nil {
		http.Error(w, "chat failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	rt.log.Append(events.Event{Ev: "chat", Data: map[string]any{"mode": req.Mode, "level": level, "chars": len(reply)}})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"reply": reply})
}

// --- /api/docs ---

type docEntry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (rt *Runtime) handleDocs(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name != "" {
		c, ok := cleanDocName(name)
		if !ok {
			http.Error(w, "name must be a .md file in docs/", http.StatusBadRequest)
			return
		}
		name = filepath.FromSlash(c)
	}
	switch {
	case r.Method == http.MethodGet && name == "":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"files": rt.listDocs(), "dir": rt.docsDir()})
	case r.Method == http.MethodGet:
		b, err := os.ReadFile(filepath.Join(rt.docsDir(), name))
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"name": name, "content": string(b)})
	case r.Method == http.MethodPut:
		var req struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		dst := filepath.Join(rt.docsDir(), name)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.WriteFile(dst, []byte(req.Content), 0o644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		rt.log.Append(events.Event{Ev: "doc-write", Data: map[string]any{"name": name}})
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// --- /api/docs/generate ---

func (rt *Runtime) handleDocsGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Goal     string `json:"goal"`
		Level    string `json:"level"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
		http.Error(w, "no API key configured", http.StatusBadRequest)
		return
	}
	prompt := "Write the technical specification for this goal: " + req.Goal + ".\n" +
		"Respond with ONLY a JSON object (no markdown fences, no prose) of the form " +
		`{"files":[{"name":"architecture.md","content":"..."},{"name":"functional-requirements.md","content":"..."}]}. ` +
		"Split it into at least these files: architecture.md (components, boundaries, data flow, trust/security), " +
		"functional-requirements.md (user stories and acceptance criteria), and api-contract.md (endpoints, request/response, " +
		"versioning). Keep each file focused Markdown. Write the JSON object once, escaping newlines as \\n, and stop: " +
		"do not check, explain or rewrite it afterwards."
	reply, err := rt.chat(r.Context(), "docs-generate", req.Provider, req.Model,
		compiler.Request{Mode: "architect", Level: req.Level}, []llm.Message{{Role: "user", Content: prompt}})
	if err != nil {
		http.Error(w, "generate failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	var parsed struct {
		Files []struct {
			Name    string `json:"name"`
			Content string `json:"content"`
		} `json:"files"`
	}
	raw, err := extractJSON(reply)
	if err == nil {
		err = json.Unmarshal(raw, &parsed)
	}
	if err != nil || len(parsed.Files) == 0 {
		http.Error(w, "the model's reply ("+strconv.Itoa(len(reply))+" characters) has no complete {\"files\": [...]} object, so nothing was written. "+
			"It may have run out of tokens: try again, or pick another model in the top bar", http.StatusBadGateway)
		return
	}
	if err := os.MkdirAll(rt.docsDir(), 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var written []string
	for _, f := range parsed.Files {
		name := filepath.Base(f.Name)
		if !strings.HasSuffix(name, ".md") {
			name += ".md"
		}
		if err := os.WriteFile(filepath.Join(rt.docsDir(), name), []byte(f.Content), 0o644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		written = append(written, name)
	}
	rt.log.Append(events.Event{Ev: "spec-generated", Data: map[string]any{"goal": req.Goal, "files": written}})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"files": written, "dir": rt.docsDir()})
}

func extractJSON(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	// Take the largest complete JSON object in the reply. Reasoning models
	// may write the answer, then second-guess it in prose and write it
	// again, or run out of tokens part way through a later copy: the text
	// from the first { to the last } is then not JSON, but each complete
	// copy is.
	var best []byte
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '{')
		if j < 0 {
			break
		}
		i += j
		dec := json.NewDecoder(strings.NewReader(s[i:]))
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			i++ // not an object that closes here; try the next {
			continue
		}
		if len(raw) > len(best) {
			best = raw
		}
		i += int(dec.InputOffset())
	}
	if best == nil {
		return nil, fmt.Errorf("no complete JSON object in output")
	}
	return best, nil
}

// --- /api/level ---

func (rt *Runtime) handleLevel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Level string `json:"level"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	tr, err := track.Load(filepath.Join(rt.root, "tracks", req.Level+".json"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rt.SetTrack(tr)
	rt.cfg.Level = req.Level
	rt.cfg.Profile = tr.Profile
	if rt.configPath != "" {
		if b, err := os.ReadFile(rt.configPath); err == nil {
			var m map[string]any
			if json.Unmarshal(b, &m) == nil {
				m["level"] = req.Level
				m["profile"] = tr.Profile
				if out, err := json.MarshalIndent(m, "", "  "); err == nil {
					_ = os.WriteFile(rt.configPath, out, 0o644)
				}
			}
		}
	}
	rt.log.Append(events.Event{Ev: "level", Data: map[string]any{"level": req.Level, "profile": tr.Profile, "agent_mode": tr.AgentMode}})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"level": req.Level, "profile": tr.Profile, "agent_mode": tr.AgentMode})
}

// --- /api/floorplan ---

func (rt *Runtime) handleFloorplan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parent := r.URL.Query().Get("parent")
	path, err := rt.planFile(parent)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	plan, ok := readPlan(path)
	if !ok {
		hint := "Generate a blueprint from the spec, or write floorplan/plan.json."
		if parent != "" {
			hint = "No sub-blueprint for " + parent + " yet. Generate one."
		}
		json.NewEncoder(w).Encode(map[string]any{"exists": false, "hint": hint})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"exists": true, "plan": plan, "subs": rt.subPlans(parent, plan)})
}

func (rt *Runtime) handleFloorplanGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Goal     string `json:"goal"`
		Parent   string `json:"parent"` // component path whose sub-blueprint to grow ("" = top level)
		Level    string `json:"level"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	path, err := rt.planFile(req.Parent)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
		http.Error(w, "no API key configured", http.StatusBadRequest)
		return
	}
	old, _ := readPlan(path)
	reply, err := rt.chat(r.Context(), "floorplan-generate", req.Provider, req.Model,
		compiler.Request{Mode: "architect", Level: req.Level}, []llm.Message{{Role: "user", Content: rt.blueprintPrompt(req.Goal, req.Parent, old)}})
	if err != nil {
		http.Error(w, "generate failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	raw, err := extractJSON(reply)
	if err != nil {
		http.Error(w, "could not parse model output as JSON", http.StatusBadGateway)
		return
	}
	var add map[string]any
	if err := json.Unmarshal(raw, &add); err != nil {
		http.Error(w, "could not parse model output as JSON", http.StatusBadGateway)
		return
	}
	merged, err := json.MarshalIndent(mergePlan(old, add), "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(path, merged, 0o644)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rt.log.Append(events.Event{Ev: "floorplan-generated", Data: map[string]any{"goal": req.Goal, "parent": req.Parent}})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"written": path})
}

// blueprintPrompt asks for additions only, so earlier work is kept. For a
// sub-blueprint it names the component being broken down.
func (rt *Runtime) blueprintPrompt(goal, parent string, old map[string]any) string {
	var b strings.Builder
	if parent == "" {
		b.WriteString("Produce a Floorplan blueprint (plan.json) for: " + goal + ".\n")
	} else {
		id := parent[strings.LastIndex(parent, "/")+1:]
		b.WriteString("Produce a sub-blueprint that breaks the component \"" + id + "\" into its own inner components")
		if d := rt.componentDescription(parent); d != "" {
			b.WriteString(" (" + d + ")")
		}
		b.WriteString(". Focus: " + goal + ".\n")
	}
	if ids := idsOf(old); len(ids) > 0 {
		b.WriteString("A blueprint already exists with these component ids: " + strings.Join(ids, ", ") +
			". Return ONLY new components, endpoints and screens to add; never repeat or rename existing ids. New components may depend on existing ids.\n")
	}
	b.WriteString("Respond with ONLY a JSON object: " +
		`{"goal":"...","components":[{"id":"...","name":"...","description":"...","depends_on":["..."]}],"endpoints":[{"method":"GET","path":"/v1/...","purpose":"..."}],"screens":[{"id":"...","name":"...","calls":["..."]}],"build_order":["component id first to build first..."]}. ` +
		"Ids use letters, digits, '-' or '_' only. Base it on the docs/ specification if present. Prefer a modular monolith; production-grade and secure-by-design.")
	return b.String()
}

func idsOf(plan map[string]any) []string {
	var ids []string
	for _, c := range list(plan, "components") {
		ids = append(ids, fieldStr(c, "id"))
	}
	return ids
}

// componentDescription finds the description of the component at path in its parent plan.
func (rt *Runtime) componentDescription(path string) string {
	i := strings.LastIndex(path, "/")
	pf, err := rt.planFile(path[:max(i, 0)])
	if err != nil {
		return ""
	}
	plan, _ := readPlan(pf)
	for _, c := range list(plan, "components") {
		if fieldStr(c, "id") == path[i+1:] {
			return fieldStr(c, "description")
		}
	}
	return ""
}

// --- /api/graph ---

func (rt *Runtime) handleGraph(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	b, err := os.ReadFile(rt.graphFile())
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"exists": false, "hint": "No knowledge graph yet. Build one by running /graphify in Claude Code (or point graphify-out/graph.json at this project), then traverse it here."})
		return
	}
	var v any
	_ = json.Unmarshal(b, &v)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"exists": true, "graph": v})
}

func (rt *Runtime) handleGraphQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Question string `json:"question"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(rt.graphFile()); err != nil {
		http.Error(w, "no graph built yet", http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "graphify", "query", req.Question, "--graph", rt.graphFile()).CombinedOutput()
	if err != nil {
		http.Error(w, "query failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"answer": string(out)})
}
