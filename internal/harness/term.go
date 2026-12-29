package harness

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/devex/harness/internal/events"
)

// In-browser terminals: a shell in the working folder, or an agent
// session's tmux attached, on a pseudo-terminal this harness holds. The page
// draws it with xterm.js at the bottom of the window. Output streams as
// server-sent events; keys and size come back as POSTs (same origin only).
// Each terminal has a random id, so only the page that opened it can read
// it. Closing the overlay closes the shell; an agent session's tmux lives on.

type term struct {
	id      string
	title   string
	cmd     *exec.Cmd
	pty     ptyFile
	mu      sync.Mutex
	backlog []byte // the last output, for a page that reconnects
	subs    map[chan []byte]bool
	done    chan struct{}
}

const termBacklog = 64 << 10

type ptyFile interface {
	io.ReadWriteCloser
	resize(cols, rows int) error
}

// startPTY runs cmd on a new pseudo-terminal; it is nil where there is none.
var startPTY func(cmd *exec.Cmd, cols, rows int) (ptyFile, error)

type terms struct {
	mu sync.Mutex
	m  map[string]*term
}

func newTermID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (t *term) pump() {
	buf := make([]byte, 32<<10)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			t.mu.Lock()
			t.backlog = append(t.backlog, chunk...)
			if len(t.backlog) > termBacklog {
				t.backlog = t.backlog[len(t.backlog)-termBacklog:]
			}
			for c := range t.subs {
				select {
				case c <- chunk:
				default: // a slow page drops output rather than stall the shell
				}
			}
			t.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	_ = t.cmd.Wait()
	close(t.done)
}

func (rt *Runtime) termGet(id string) *term {
	rt.terms.mu.Lock()
	defer rt.terms.mu.Unlock()
	return rt.terms.m[id]
}

func (rt *Runtime) termClose(id string) {
	rt.terms.mu.Lock()
	t := rt.terms.m[id]
	delete(rt.terms.m, id)
	rt.terms.mu.Unlock()
	if t != nil {
		_ = t.pty.Close()
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Kill()
		}
	}
}

// closeTerms closes every terminal, when the harness stops.
func (rt *Runtime) closeTerms() {
	rt.terms.mu.Lock()
	ids := make([]string, 0, len(rt.terms.m))
	for id := range rt.terms.m {
		ids = append(ids, id)
	}
	rt.terms.mu.Unlock()
	for _, id := range ids {
		rt.termClose(id)
	}
}

func userShell() string {
	if runtime.GOOS == "windows" {
		return "cmd.exe"
	}
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/sh"
}

// POST /api/term {kind: "shell"|"session", session, cols, rows} opens one;
// GET /api/term?id= streams it; POST /api/term/input {id, data},
// /api/term/resize {id, cols, rows}, /api/term/close {id}.
func (rt *Runtime) handleTerm(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/term" && r.Method == http.MethodGet {
		rt.termStream(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Kind, Session, ID, Data string
		Cols, Rows               int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.URL.Path {
	case "/api/term":
		if startPTY == nil {
			http.Error(w, "terminals in the browser need macOS or Linux: use Open in the Terminal app", http.StatusNotImplemented)
			return
		}
		dir, title := rt.workDir(), "Terminal · "+homeRel(rt.workDir())
		var cmd *exec.Cmd
		switch req.Kind {
		case "shell":
			cmd = exec.Command(userShell(), "-l")
		case "session":
			s, ok := rt.sessions.find(req.Session)
			if !ok {
				http.Error(w, "no such session", http.StatusNotFound)
				return
			}
			tmux := tmuxPath()
			if tmux == "" {
				http.Error(w, "tmux is not installed (brew install tmux)", http.StatusNotImplemented)
				return
			}
			cmd = exec.Command(tmux, "attach", "-t", "="+tmuxName(s.ID))
			title = "Agent · " + orDefault(s.Name, s.ID)
		default:
			http.Error(w, "kind is shell or session", http.StatusBadRequest)
			return
		}
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
		p, err := startPTY(cmd, clampInt(req.Cols, 20, 400, 100), clampInt(req.Rows, 5, 200, 24))
		if err != nil {
			http.Error(w, "could not start it: "+err.Error(), http.StatusInternalServerError)
			return
		}
		t := &term{id: newTermID(), title: title, cmd: cmd, pty: p, subs: map[chan []byte]bool{}, done: make(chan struct{})}
		rt.terms.mu.Lock()
		if rt.terms.m == nil {
			rt.terms.m = map[string]*term{}
		}
		rt.terms.m[t.id] = t
		rt.terms.mu.Unlock()
		go t.pump()
		go func() { <-t.done; time.Sleep(time.Second); rt.termClose(t.id) }()
		rt.log.Append(events.Event{Ev: "terminal", Data: map[string]any{"dir": homeRel(dir), "kind": req.Kind, "where": "browser"}})
		reply(map[string]string{"id": t.id, "title": title})
	case "/api/term/input":
		t := rt.termGet(req.ID)
		if t == nil {
			http.Error(w, "the terminal has closed", http.StatusGone)
			return
		}
		if _, err := t.pty.Write([]byte(req.Data)); err != nil {
			http.Error(w, err.Error(), http.StatusGone)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "/api/term/resize":
		if t := rt.termGet(req.ID); t != nil {
			_ = t.pty.resize(clampInt(req.Cols, 20, 400, 100), clampInt(req.Rows, 5, 200, 24))
		}
		w.WriteHeader(http.StatusNoContent)
	case "/api/term/close":
		rt.termClose(req.ID)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func clampInt(v, lo, hi, def int) int {
	if v == 0 {
		return def
	}
	return max(lo, min(hi, v))
}

func (rt *Runtime) termStream(w http.ResponseWriter, r *http.Request) {
	t := rt.termGet(r.URL.Query().Get("id"))
	fl, ok := w.(http.Flusher)
	if t == nil || !ok {
		http.Error(w, "no such terminal", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c := make(chan []byte, 256)
	t.mu.Lock()
	first := append([]byte(nil), t.backlog...)
	t.subs[c] = true
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.subs, c); t.mu.Unlock() }()
	send := func(b []byte) error {
		_, err := io.WriteString(w, "data: "+base64.StdEncoding.EncodeToString(b)+"\n\n")
		fl.Flush()
		return err
	}
	if len(first) > 0 && send(first) != nil {
		return
	}
	fl.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			if send(b) != nil {
				return
			}
		case <-t.done:
			io.WriteString(w, "event: exit\ndata: \n\n")
			fl.Flush()
			return
		case <-ping.C:
			io.WriteString(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

