package harness

import (
	"embed"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/devex/harness/internal/events"
)

// The reader kit: the page every domain is read through. Contents on the
// left come from the domain (its curriculum, published.json and the headings
// of the page open); the tutor chat on the right is the same code in every
// domain and shares its settings with the other books on the site.
//
//go:embed sitekit
var siteKit embed.FS

// kitFiles maps each file the harness owns in a domain to its kit source.
// These are rewritten on every update; the domain's own work never is.
var kitFiles = map[string]string{
	"index.html":     "sitekit/index.html",
	"kit/reader.js":  "sitekit/reader.js",
	"kit/reader.css": "sitekit/reader.css",
	"api/nvidia.js":  "sitekit/nvidia.js",
}

// writeKit writes the reader kit and the publish script into a domain folder.
func writeKit(dir, title string) error {
	for rel, src := range kitFiles {
		b, err := siteKit.ReadFile(src)
		if err != nil {
			return err
		}
		body := string(b)
		if rel == "index.html" {
			body = strings.ReplaceAll(body, "{{title}}", htmlEscape(title))
		}
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "publish.sh"), []byte(craftPublish), 0o755)
}

// handleCraftKit puts the newest reader kit into an existing domain.
func (rt *Runtime) handleCraftKit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil || !slugRE.MatchString(req.Domain) {
		http.Error(w, "name a domain", http.StatusBadRequest)
		return
	}
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	dir := filepath.Join(root, req.Domain)
	b, err := os.ReadFile(filepath.Join(dir, "curriculum.json"))
	if err != nil {
		http.Error(w, "no such domain", http.StatusNotFound)
		return
	}
	var cur curriculum
	_ = json.Unmarshal(b, &cur)
	title := cur.Title
	if title == "" {
		title = req.Domain
	}
	if err := writeKit(dir, title); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	files := make([]string, 0, len(kitFiles)+1)
	for rel := range kitFiles {
		files = append(files, rel)
	}
	files = append(files, "publish.sh")
	rt.log.Append(events.Event{Ev: "craft-kit", Tool: "learn", Data: map[string]any{"domain": req.Domain}})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
}
