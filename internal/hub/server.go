package hub

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"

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
	Token    string          `json:"token"`  // send as X-Hub-Token with start and stop
	Hidden   int             `json:"hidden"` // known tools that are not installed
	Error    string          `json:"error,omitempty"`
}

// Handler serves the page and /api/hub. It only answers reads, and only when
// addressed by a loopback name, so a website cannot reach it through DNS
// rebinding. The registry is re-read per request: an edit shows on refresh.
func Handler(path, port string) http.Handler {
	return handler(path, port, localSystem(), scaffold.Projects, defaultLauncher)
}

func handler(path, port string, sys system, projects func() ([]scaffold.Project, error), l *launcher) http.Handler {
	static, err := fs.Sub(ui, "ui")
	if err != nil {
		panic(err) // the folder is embedded at build time
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(static)))
	mux.HandleFunc("/api/hub", func(w http.ResponseWriter, r *http.Request) {
		resp := response{Tools: []ToolStatus{}, Projects: []projectStatus{}, Token: l.token}
		c, err := loadAll(path, sys.catalog)
		if err != nil {
			resp.Error = err.Error()
		}
		if c != nil {
			all := statuses(r.Context(), sys, c.Tools)
			for i := range all {
				all[i].CanStart = l.canStart(c.Tools[i], all[i].State)
				all[i].CanStop = l.canStop(c.Tools[i], all[i].State)
			}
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

	mux.HandleFunc("/api/start", func(w http.ResponseWriter, r *http.Request) { act(w, r, path, sys, l, true) })
	mux.HandleFunc("/api/stop", func(w http.ResponseWriter, r *http.Request) { act(w, r, path, sys, l, false) })

	allowed := map[string]bool{}
	for _, h := range []string{"127.0.0.1", "localhost", "::1", "hub.localhost"} {
		allowed[net.JoinHostPort(h, port)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		write := r.Method == http.MethodPost && (r.URL.Path == "/api/start" || r.URL.Path == "/api/stop")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !write {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		if write && !sameOrigin(r, allowed) {
			http.Error(w, "cross-origin request refused", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// sameOrigin: a browser always sends Origin on a POST; it must be this page.
func sameOrigin(r *http.Request, allowed map[string]bool) bool {
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Scheme == "http" && allowed[u.Host] &&
		strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
}

// act starts or stops one tool by id. The command comes from the registry or
// catalog, never from the request.
func act(w http.ResponseWriter, r *http.Request, path string, sys system, l *launcher, start bool) {
	if !l.tokenOK(r.Header.Get("X-Hub-Token")) {
		http.Error(w, "missing or wrong token: reload the page", http.StatusForbidden)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	c, err := loadAll(path, sys.catalog)
	if c == nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for _, t := range c.Tools {
		if t.ID != req.ID {
			continue
		}
		st := statuses(r.Context(), sys, []Tool{t})[0]
		switch {
		case start && st.State == Running:
			http.Error(w, t.Name+" is already running", http.StatusConflict)
			return
		case start && !l.canStart(t, st.State):
			http.Error(w, errCannotStart.Error(), http.StatusBadRequest)
			return
		case start:
			err = l.start(t)
		default:
			err = l.stop(t)
		}
		if err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, errNotMine) || errors.Is(err, errCannotStart) {
				code = http.StatusConflict
			}
			http.Error(w, err.Error(), code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}
	http.Error(w, "unknown tool", http.StatusNotFound)
}
