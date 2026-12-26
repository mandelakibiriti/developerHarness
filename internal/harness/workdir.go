package harness

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/devex/harness/internal/events"
)

// --- /api/workdir: the folder the Build tabs (Architect, Map, Explorer,
// Graph) and the Explorer sidebar work in ---
//
// It starts as the project root. The harness's own state (sessions, evals,
// gates, the event log) stays with the project whatever folder is chosen.

func (rt *Runtime) workDir() string {
	rt.workMu.Lock()
	defer rt.workMu.Unlock()
	if rt.work != "" {
		return rt.work
	}
	return rt.root
}

// resolveWorkdir turns what the user typed ("cd ~/code/app", "../app", an
// absolute path) into a clean absolute folder. Relative paths are taken from
// the current folder, like cd. Only the project root or a folder inside the
// home folder with no hidden part (no ~/.ssh, no .git) is allowed.
func resolveWorkdir(input, from, project string) (string, error) {
	p := strings.TrimSpace(input)
	if f := strings.Fields(p); len(f) > 1 && f[0] == "cd" {
		p = strings.TrimSpace(strings.TrimPrefix(p, "cd"))
	}
	p = strings.Trim(p, `"'`)
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch {
	case p == "" || p == "~":
		return "", errors.New("name a folder")
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	case !filepath.IsAbs(p):
		p = filepath.Join(from, p)
	}
	p, err = filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return "", errors.New("no such folder")
	}
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		return "", errors.New("not a folder")
	}
	if proj, err := filepath.EvalSymlinks(project); err == nil && p == proj {
		return p, nil
	}
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}
	rel, err := filepath.Rel(home, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("choose a folder inside your home folder")
	}
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(seg, ".") {
			return "", errors.New("hidden folders are not allowed")
		}
	}
	return p, nil
}

func (rt *Runtime) handleWorkdir(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		dir, err := resolveWorkdir(req.Path, rt.workDir(), rt.root)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rt.workMu.Lock()
		rt.work = dir
		rt.workMu.Unlock()
		rt.log.Append(events.Event{Ev: "workdir", Data: map[string]any{"dir": homeRel(dir)}})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir := rt.workDir()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"dir": homeRel(dir), "project": homeRel(rt.root), "is_project": dir == rt.root})
}
