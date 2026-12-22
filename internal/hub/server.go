package hub

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"

	"github.com/devex/harness/internal/scaffold"
)

//go:embed ui
var ui embed.FS

type projectStatus struct {
	Path    string `json:"path"`
	Port    int    `json:"port"`
	Running bool   `json:"running"`
}

type response struct {
	Tools    []ToolStatus    `json:"tools"`
	Projects []projectStatus `json:"projects"`
	Hidden   int             `json:"hidden"` // known tools that are not installed
	Error    string          `json:"error,omitempty"`
}

// Handler serves the page and /api/hub. It only answers reads, and only when
// addressed by a loopback name, so a website cannot reach it through DNS
// rebinding. The registry is re-read per request: an edit shows on refresh.
func Handler(path, port string) http.Handler {
	return handler(path, port, localSystem(), scaffold.Projects)
}

func handler(path, port string, sys system, projects func() ([]scaffold.Project, error)) http.Handler {
	static, err := fs.Sub(ui, "ui")
	if err != nil {
		panic(err) // the folder is embedded at build time
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(static)))
	mux.HandleFunc("/api/hub", func(w http.ResponseWriter, r *http.Request) {
		resp := response{Tools: []ToolStatus{}, Projects: []projectStatus{}}
		c, err := loadAll(path, sys.catalog)
		if err != nil {
			resp.Error = err.Error()
		}
		if c != nil {
			all := statuses(r.Context(), sys, c.Tools)
			sortStatuses(all)
			for _, t := range all {
				if t.State == Missing {
					resp.Hidden++
				} else {
					resp.Tools = append(resp.Tools, t)
				}
			}
		}
		list, err := projects()
		if err != nil && resp.Error == "" {
			resp.Error = err.Error()
		}
		for _, p := range list {
			resp.Projects = append(resp.Projects, projectStatus{p.Path, p.Port, p.Running()})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp) // the client went away; nothing to do
	})

	allowed := map[string]bool{}
	for _, h := range []string{"127.0.0.1", "localhost", "::1", "hub.localhost"} {
		allowed[net.JoinHostPort(h, port)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}
