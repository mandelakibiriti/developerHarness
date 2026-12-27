package harness

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// cleanBase checks a base URL the user typed and trims a pasted endpoint
// (…/chat/completions, …/messages) back to its base. https only, except for
// a model server on this machine.
func cleanBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("the base URL must look like https://host/v1")
	}
	if u.Scheme == "http" {
		h := u.Hostname()
		if ip := net.ParseIP(h); h != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", errors.New("use https: a key sent over plain http can be read on the way (http is allowed only for localhost)")
		}
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the base URL takes no user name, query or fragment: put the key in the API key field")
	}
	p := strings.TrimRight(u.Path, "/")
	for _, end := range []string{"/chat/completions", "/messages", "/models", "/completions"} {
		p = strings.TrimSuffix(p, end)
	}
	u.Path = p
	return strings.TrimRight(u.String(), "/"), nil
}

var connIDRE = regexp.MustCompile(`[^a-z0-9]+`)

// handleConnections adds or updates (POST) and removes (DELETE ?id=) the
// user's own endpoints. The key goes to the per-provider keys and is never
// echoed back.
func (rt *Runtime) handleConnections(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req struct {
			ID       string   `json:"id"`
			Label    string   `json:"label"`
			BaseURL  string   `json:"base_url"`
			Protocol string   `json:"protocol"`
			APIKey   string   `json:"api_key"`
			Models   []string `json:"models"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		req.Label = strings.TrimSpace(req.Label)
		if req.Label == "" || len(req.Label) > 60 {
			http.Error(w, "give the connection a name (up to 60 characters)", http.StatusBadRequest)
			return
		}
		if req.Protocol == "" {
			req.Protocol = "openai"
		}
		if req.Protocol != "openai" && req.Protocol != "anthropic" {
			http.Error(w, "protocol is openai or anthropic", http.StatusBadRequest)
			return
		}
		base, err := cleanBase(req.BaseURL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		id := req.ID
		if id == "" {
			id = "c-" + strings.Trim(connIDRE.ReplaceAllString(strings.ToLower(req.Label), "-"), "-")
		}
		for _, p := range llm.Providers {
			if p.ID == id {
				http.Error(w, "that name is taken by a built-in provider", http.StatusConflict)
				return
			}
		}
		models := []string{}
		for _, m := range req.Models {
			if m = strings.TrimSpace(m); m != "" && len(models) < 50 {
				models = append(models, m)
			}
		}
		conn := llm.Provider{ID: id, Label: req.Label, BaseURL: base, Protocol: req.Protocol, Models: models}
		list := []llm.Provider{}
		for _, c := range llm.Connections() {
			if c.ID != id {
				list = append(list, c)
			}
		}
		rt.saveConnections(append(list, conn), id, req.APIKey)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"connection": conn, "has_key": rt.keyFor(id) != ""})
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		list, found := []llm.Provider{}, false
		for _, c := range llm.Connections() {
			if c.ID == id {
				found = true
				continue
			}
			list = append(list, c)
		}
		if !found {
			http.Error(w, "no such connection", http.StatusNotFound)
			return
		}
		rt.saveConnections(list, id, "")
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// saveConnections writes the list and, for id, a new key ("" keeps it; a
// removed connection loses its key).
func (rt *Runtime) saveConnections(list []llm.Provider, id, key string) {
	llm.SetConnections(list)
	rt.llmMu.Lock()
	keys := map[string]string{}
	for k, v := range rt.llmKeys {
		keys[k] = v
	}
	removed := true
	for _, c := range list {
		if c.ID == id {
			removed = false
		}
	}
	if removed {
		delete(keys, id)
	} else if key != "" {
		keys[id] = key
	}
	cfg := llm.Config{}
	if rt.llmCfg != nil {
		cfg = *rt.llmCfg
	}
	if removed && cfg.Provider == id {
		cfg = llm.Config{} // the active connection was removed
	}
	rt.llmKeys = keys
	rt.llmCfg = &cfg
	delete(rt.llmAvail, id)
	b, _ := json.MarshalIndent(llmFile{Config: cfg, Keys: keys, Connections: llm.Connections()}, "", "  ")
	rt.llmMu.Unlock()
	_ = os.WriteFile(rt.llmConfigPath(), b, 0o600)
	rt.log.Append(events.Event{Ev: "llm-connection", Tool: "llm", Data: map[string]any{"id": id, "removed": removed}})
}
