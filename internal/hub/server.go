package hub

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/devex/harness/internal/scaffold"
	"github.com/devex/harness/internal/uikit"
)

//go:embed ui
var ui embed.FS

type projectStatus struct {
	Path    string `json:"path"`
	Port    int    `json:"port"`
	Running bool   `json:"running"`
}

type response struct {
	Tools []ToolStatus `json:"tools"`
	// Recommended: not installed, with a recipe the Install button can run.
	Recommended []ToolStatus `json:"recommended"`
	// Skills are listed whatever their state, for the Learn tab.
	Skills   []ToolStatus    `json:"skills"`
	Projects []projectStatus `json:"projects"`
	Token    string          `json:"token"`  // send as X-Hub-Token with start and stop
	Hidden   int             `json:"hidden"` // known tools that are not installed
	// UpdateCheck is when updates were last checked and how many were found;
	// each tool's own update is in its Update field.
	UpdateCheck UpdateReport `json:"update_check"`
	// SkillAgents are the coding agents a skill command installs for: the
	// ones installed on this machine, worked out on every request.
	SkillAgents []string `json:"skill_agents"`
	Error       string   `json:"error,omitempty"`
}

// Handler serves the page and /api/hub. It only answers reads, and only when
// addressed by a loopback name, so a website cannot reach it through DNS
// rebinding. The registry is re-read per request: an edit shows on refresh.
func Handler(path, port string, root func() string) http.Handler {
	defaultLauncher.root = root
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
		resp := response{Tools: []ToolStatus{}, Recommended: []ToolStatus{}, Skills: []ToolStatus{}, Projects: []projectStatus{}, Token: l.token}
		c, err := loadAll(path, sys.catalog)
		if err != nil {
			resp.Error = err.Error()
		}
		if c != nil {
			all := statuses(r.Context(), sys, c.Tools)
			for i := range all {
				if ok, secs := l.starting(c.Tools[i], all[i]); ok {
					all[i].State = Starting
					all[i].StartingFor = secs
				}
				all[i].CanStart = l.canStart(c.Tools[i], all[i].State)
				all[i].CanStop = l.canStop(c.Tools[i], all[i].State)
			}
			sortStatuses(all)
			agents := skillAgents(c.Tools, sys.dirs)
			resp.SkillAgents = agents
			ups := l.upd.byID()
			for i := range all {
				if u, ok := ups[all[i].ID]; ok {
					all[i].Update = &u
				}
			}
			byID := map[string]Tool{}
			for _, t := range c.Tools {
				byID[t.ID] = t
			}
			for _, t := range all {
				if t.Kind == "skill" {
					if t.State == Missing {
						t.InstallCmd, t.InstallErr = "", ""
						if byID[t.ID].Install != nil {
							_, _, t.InstallErr = installCommand(byID[t.ID], sys.dirs, agents)
							t.InstallCmd, _, _ = installCommand(byID[t.ID], sys.dirs, agents)
						}
					}
					resp.Skills = append(resp.Skills, t)
					continue
				}
				if t.State == Missing {
					if text, _, blocked := installCommand(byID[t.ID], sys.dirs, agents); byID[t.ID].Install != nil {
						t.InstallCmd, t.InstallErr = text, blocked
						resp.Recommended = append(resp.Recommended, t)
					} else {
						resp.Hidden++
					}
				} else {
					resp.Tools = append(resp.Tools, t)
				}
			}
		}
		resp.UpdateCheck = l.upd.report()
		resp.UpdateCheck.Updates = nil // per tool, above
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

	mux.Handle("/uikit/", uikit.Handler())
	mux.HandleFunc("/api/updates", func(w http.ResponseWriter, r *http.Request) { updates(w, r, path, sys, l) })
	mux.HandleFunc("/api/updates/apply", func(w http.ResponseWriter, r *http.Request) { updateAction(w, r, l, false) })
	mux.HandleFunc("/api/updates/remind", func(w http.ResponseWriter, r *http.Request) { updateAction(w, r, l, true) })
	mux.HandleFunc("/api/install", func(w http.ResponseWriter, r *http.Request) { install(w, r, path, sys, l) })
	mux.HandleFunc("/api/skills/", func(w http.ResponseWriter, r *http.Request) { skills(w, r, path, sys, l) })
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
		write := r.Method == http.MethodPost && (r.URL.Path == "/api/start" || r.URL.Path == "/api/stop" || r.URL.Path == "/api/install" || r.URL.Path == "/api/updates" || r.URL.Path == "/api/updates/apply" || r.URL.Path == "/api/updates/remind" ||
			r.URL.Path == "/api/skills/check" || r.URL.Path == "/api/skills/add")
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
			if errors.Is(err, errNotMine) || errors.Is(err, errCannotStart) || errors.Is(err, errStarting) {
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

// install runs an install recipe after the user approved its exact command.
// GET /api/install?id=x reports progress.
func install(w http.ResponseWriter, r *http.Request, path string, sys system, l *launcher) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		j, ok := l.inst.job(r.URL.Query().Get("id"))
		if !ok {
			http.Error(w, "no install for that tool", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(j)
		return
	}
	if !l.tokenOK(r.Header.Get("X-Hub-Token")) {
		http.Error(w, "missing or wrong token: reload the page", http.StatusForbidden)
		return
	}
	var req struct {
		ID      string `json:"id"`
		Command string `json:"command"` // what the user approved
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
		if st := statuses(r.Context(), sys, []Tool{t})[0]; st.State != Missing {
			http.Error(w, t.Name+" is already installed", http.StatusConflict)
			return
		}
		text, steps, blocked := installCommand(t, sys.dirs, skillAgents(c.Tools, sys.dirs))
		switch {
		case blocked != "":
			http.Error(w, blocked, http.StatusBadRequest)
			return
		case req.Command != text:
			http.Error(w, "the command changed since you approved it: reload the page", http.StatusConflict)
			return
		}
		if err := l.inst.start(t.ID, text, steps); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "started"})
		return
	}
	http.Error(w, "unknown tool", http.StatusNotFound)
}

// updates answers the last update check (GET), or checks now (POST: token
// and same origin, like every other write).
func updates(w http.ResponseWriter, r *http.Request, path string, sys system, l *launcher) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		if !l.tokenOK(r.Header.Get("X-Hub-Token")) {
			http.Error(w, "missing or wrong token: reload the page", http.StatusForbidden)
			return
		}
		c, err := loadAll(path, sys.catalog)
		if c == nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		rep, err := l.upd.run(ctx, c.Tools)
		if errors.Is(err, errChecking) {
			w.WriteHeader(http.StatusConflict)
		}
		_ = json.NewEncoder(w).Encode(rep)
		return
	}
	_ = json.NewEncoder(w).Encode(l.upd.report())
}

// updateAction runs Update now (POST /api/updates/apply {id}) or sets a
// reminder (POST /api/updates/remind {id, clear}), with the hub token.
func updateAction(w http.ResponseWriter, r *http.Request, l *launcher, remind bool) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if !l.tokenOK(r.Header.Get("X-Hub-Token")) {
		http.Error(w, "missing or wrong token: reload the page", http.StatusForbidden)
		return
	}
	var req struct {
		ID    string `json:"id"`
		Clear bool   `json:"clear"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req) != nil || req.ID == "" {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	var err error
	if remind {
		err = l.upd.remind(req.ID, req.Clear)
	} else {
		err = l.upd.apply(req.ID)
	}
	switch {
	case errors.Is(err, errChecking):
		http.Error(w, "an update for this tool is already running", http.StatusConflict)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(l.upd.report())
}

// CheckUpdatesWeekly starts the weekly update check for as long as the
// process runs (once per process). Only the harness and hub commands call it,
// so tests never reach the network.
func CheckUpdatesWeekly(path string) {
	defaultLauncher.upd.weekly(func() []Tool {
		c, _ := loadAll(path, Catalog)
		if c == nil {
			return nil
		}
		return c.Tools
	})
}

// skills proposes skills for a Learn step (GET /api/skills/propose), checks
// one (POST /api/skills/check) and adds a checked one to the catalog (POST
// /api/skills/add), answering with what the Install button needs.
func skills(w http.ResponseWriter, r *http.Request, path string, sys system, l *launcher) {
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, err error) { http.Error(w, err.Error(), code) }
	if r.Method == http.MethodGet && r.URL.Path == "/api/skills/propose" {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		q := r.URL.Query()
		list, problems := l.scout.propose(ctx, q.Get("purpose"), q.Get("q"))
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": list, "problems": problems})
		return
	}
	if r.Method != http.MethodPost {
		fail(http.StatusMethodNotAllowed, errors.New("use POST"))
		return
	}
	if !l.tokenOK(r.Header.Get("X-Hub-Token")) {
		fail(http.StatusForbidden, errors.New("missing or wrong token: reload the page"))
		return
	}
	c, err := loadAll(path, sys.catalog)
	if c == nil {
		fail(http.StatusInternalServerError, err)
		return
	}
	switch r.URL.Path {
	case "/api/skills/check":
		var cand Candidate
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&cand); err != nil {
			fail(http.StatusBadRequest, errors.New("bad json"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		rep, err := l.scout.check(ctx, cand)
		if err != nil {
			fail(http.StatusBadGateway, err)
			return
		}
		for _, t := range c.Tools {
			if t.ID == rep.Skill && t.Kind == "skill" {
				rep.Findings = append([]Finding{{Level: "info", What: "a skill named " + rep.Skill + " is already in the catalog: that one is used"}}, rep.Findings...)
			}
		}
		_ = json.NewEncoder(w).Encode(rep)
	case "/api/skills/add":
		var req struct{ Repo, SHA, Skill, Name, Purpose string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			fail(http.StatusBadRequest, errors.New("bad json"))
			return
		}
		builtin, err := sys.catalog()
		if err != nil {
			fail(http.StatusInternalServerError, err)
			return
		}
		added, err := l.scout.addChecked(path, builtin, req.Repo, req.SHA, req.Skill, req.Name, req.Purpose)
		if err != nil {
			fail(http.StatusConflict, err)
			return
		}
		if c, _ = loadAll(path, sys.catalog); c == nil {
			fail(http.StatusInternalServerError, errors.New("could not read the catalog"))
			return
		}
		for _, t := range c.Tools {
			if t.ID == added.ID {
				st := statuses(r.Context(), sys, []Tool{t})[0]
				st.InstallCmd, _, st.InstallErr = installCommand(t, sys.dirs, skillAgents(c.Tools, sys.dirs))
				_ = json.NewEncoder(w).Encode(st)
				return
			}
		}
		fail(http.StatusInternalServerError, errors.New("added, but not found in the catalog"))
	default:
		fail(http.StatusNotFound, errors.New("unknown"))
	}
}
