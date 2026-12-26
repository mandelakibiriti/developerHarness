package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// --- /api/craft/explain and /api/craft/page: make a topic's explainer with
// the model chosen in the harness, then show it ---

// explainerCSP lets the page run its own inline script, in an opaque origin
// that cannot reach the harness API, and load nothing from the network.
const explainerCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; " +
	"style-src 'unsafe-inline'; img-src data:; font-src data:"

// topicDir is the topic's folder, built from names only.
func topicDir(domain, topic string) (string, bool) {
	root, err := knowledgeRoot()
	if err != nil || !slugRE.MatchString(domain) || !slugRE.MatchString(topic) {
		return "", false
	}
	return filepath.Join(root, domain, "topics", topic), true
}

// readCapped reads at most max bytes of a file; a missing file is "".
func readCapped(path string, max int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(b) > max {
		b = b[:max]
	}
	return string(b)
}

// htmlPage cuts the HTML document out of a model reply, or "" if there is none.
func htmlPage(reply string) string {
	low := strings.ToLower(reply)
	start := strings.Index(low, "<!doctype html")
	if start < 0 {
		start = strings.Index(low, "<html")
	}
	end := strings.LastIndex(low, "</html>")
	if start < 0 || end < start {
		return ""
	}
	return reply[start : end+len("</html>")]
}

func (rt *Runtime) handleCraftExplain(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Domain, Topic, Prompt, Provider, Model string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	dir, ok := topicDir(req.Domain, req.Topic)
	if !ok || strings.TrimSpace(req.Prompt) == "" {
		http.Error(w, "domain, topic and prompt are required", http.StatusBadRequest)
		return
	}
	notes := readCapped(filepath.Join(dir, "notes.md"), 64<<10)
	if strings.TrimSpace(notes) == "" {
		http.Error(w, "no notes.md for this topic yet: research it first", http.StatusBadRequest)
		return
	}
	if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
		http.Error(w, "no API key configured: add one in Settings", http.StatusBadRequest)
		return
	}
	msg := req.Prompt + "\n\nYou cannot run skills or open files here: everything you need is below. " +
		"Reply with only the complete HTML document, from <!DOCTYPE html> to </html>. " +
		"Inline all CSS and JavaScript; load nothing from the network.\n\n" +
		"=== notes.md ===\n" + notes + "\n\n=== sources.json ===\n" + readCapped(filepath.Join(dir, "sources.json"), 32<<10)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	reply, err := rt.chat(ctx, "explainer", req.Provider, req.Model, compiler.Request{}, []llm.Message{{Role: "user", Content: msg}})
	if err != nil {
		http.Error(w, "the model call failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	page := htmlPage(reply)
	if page == "" {
		http.Error(w, "the model did not reply with an HTML page; nothing was written", http.StatusBadGateway)
		return
	}
	dst := filepath.Join(dir, "explainer.html")
	if _, err := os.Stat(dst); err == nil {
		_ = os.Rename(dst, filepath.Join(dir, "explainer.prev.html")) // one step back, never more
	}
	if err := os.WriteFile(dst, []byte(page), 0o644); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rt.log.Append(events.Event{Ev: "explainer-written", Tool: "learn", Data: map[string]any{"domain": req.Domain, "topic": req.Topic, "bytes": len(page)}})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"bytes": len(page)})
}

// handleCraftPage serves a topic's explainer.html for the Learn tab's preview.
func (rt *Runtime) handleCraftPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir, ok := topicDir(r.URL.Query().Get("domain"), r.URL.Query().Get("topic"))
	if !ok {
		http.Error(w, "bad domain or topic", http.StatusBadRequest)
		return
	}
	b, err := os.ReadFile(filepath.Join(dir, "explainer.html"))
	if err != nil {
		http.Error(w, "no explainer.html yet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", explainerCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}
