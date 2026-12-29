package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/proc"
)

// Harness sessions: New session starts another harness of the same project
// on the next free port after the main one (4401, 4402, …). Every session
// shares the project's .harness folder, so the history database (one
// Postgres, reused by whoever opens it next) and the encrypted backup are
// one. A session starts no tools and runs no update checks: the main
// harness does. Each one writes .harness/instances/<port>.pid.

// maxSessions is how many ports past the main one are tried.
const maxSessions = 99

// SetSession marks this harness as an extra session of a project whose
// main harness answers on mainPort.
func (rt *Runtime) SetSession(mainPort int) { rt.session, rt.mainPort = true, mainPort }

// IsSession reports whether this harness is an extra session.
func (rt *Runtime) IsSession() bool { return rt.session }

// InstancesDir holds a pid file and a log per extra session.
func InstancesDir(home string) string { return filepath.Join(home, "instances") }

type instance struct {
	Port int    `json:"port"`
	PID  int    `json:"pid"`
	URL  string `json:"url"`
	Main bool   `json:"main,omitempty"`
	Self bool   `json:"self,omitempty"`
}

func listenPort(addr string) int {
	_, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	return n
}

// liveInstances are the sessions whose process is alive; stale pid files go.
func liveInstances(home string) []instance {
	var out []instance
	ents, _ := os.ReadDir(InstancesDir(home))
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".pid")
		port, err := strconv.Atoi(name)
		if !ok || err != nil {
			continue
		}
		p := filepath.Join(InstancesDir(home), e.Name())
		b, _ := os.ReadFile(p)
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || !proc.Alive(pid) {
			_ = os.Remove(p)
			continue
		}
		out = append(out, instance{Port: port, PID: pid, URL: fmt.Sprintf("http://127.0.0.1:%d/", port)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

// othersAlive says whether another harness of this project still runs: then
// the shared database stays up.
func (rt *Runtime) othersAlive() bool {
	self := listenPort(rt.cfg.Listen)
	for _, in := range liveInstances(rt.home) {
		if in.Port != self {
			return true
		}
	}
	if rt.session { // and the main harness, for a session
		b, _ := os.ReadFile(filepath.Join(rt.home, "harness.pid"))
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid != os.Getpid() && proc.Alive(pid) {
			return true
		}
	}
	return false
}

// portFree is true when nothing listens on the port.
var portFree = func(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

// spawnSession starts a session; tests replace it.
var spawnSession = func(exe string, args []string, dir, logPath string) (int, error) {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, f, f
	proc.Group(cmd) // its own process group: it outlives the page and this harness
	if err := cmd.Start(); err != nil {
		f.Close()
		return 0, err
	}
	go func() { _ = cmd.Wait(); f.Close() }()
	return cmd.Process.Pid, nil
}

// answers waits for a session to answer on its port.
var answers = func(ctx context.Context, url string) bool {
	c := &http.Client{Timeout: 2 * time.Second}
	for ctx.Err() == nil {
		if resp, err := c.Get(url); err == nil {
			resp.Body.Close()
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

// GET /api/instances: this project's harnesses. POST {action:"new"} starts
// one on the next free port; {action:"stop", port} stops a session.
func (rt *Runtime) handleInstances(w http.ResponseWriter, r *http.Request) {
	self := listenPort(rt.cfg.Listen)
	mainPort := self
	if rt.session {
		mainPort = rt.mainPort
	}
	list := func() []instance {
		out := []instance{{Port: mainPort, URL: fmt.Sprintf("http://127.0.0.1:%d/", mainPort), Main: true, Self: mainPort == self}}
		for _, in := range liveInstances(rt.home) {
			if in.Port != mainPort {
				in.Self = in.Port == self
				out = append(out, in)
			}
		}
		return out
	}
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	if r.Method == http.MethodGet {
		reply(map[string]any{"instances": list(), "self": self})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action string `json:"action"`
		Port   int    `json:"port"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	switch req.Action {
	case "new":
		port, err := rt.newSession(r.Context(), mainPort)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		reply(map[string]any{"port": port, "url": fmt.Sprintf("http://127.0.0.1:%d/", port), "instances": list()})
	case "stop":
		for _, in := range liveInstances(rt.home) {
			if in.Port == req.Port && in.Port != mainPort {
				if err := proc.Signal(in.PID); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				rt.log.Append(events.Event{Ev: "session-stop", Data: map[string]any{"port": in.Port}})
				reply(map[string]any{"stopped": in.Port})
				return
			}
		}
		http.Error(w, "no session on that port (the main harness stops with harness down)", http.StatusNotFound)
	default:
		http.Error(w, "action is new or stop", http.StatusBadRequest)
	}
}

func (rt *Runtime) newSession(ctx context.Context, mainPort int) (int, error) {
	rt.instMu.Lock()
	defer rt.instMu.Unlock()
	taken := map[int]bool{}
	for _, in := range liveInstances(rt.home) {
		taken[in.Port] = true
	}
	port := 0
	for p := mainPort + 1; p <= mainPort+maxSessions; p++ {
		if !taken[p] && portFree(p) {
			port = p
			break
		}
	}
	if port == 0 {
		return 0, fmt.Errorf("no free port from %d to %d", mainPort+1, mainPort+maxSessions)
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	cfgPath := rt.configPath
	if cfgPath == "" {
		cfgPath = filepath.Join(rt.root, "harness.json")
	}
	if abs, err := filepath.Abs(cfgPath); err == nil {
		cfgPath = abs
	}
	if err := os.MkdirAll(InstancesDir(rt.home), 0o700); err != nil {
		return 0, err
	}
	args := []string{"up", "--config", cfgPath, "--listen", fmt.Sprintf("127.0.0.1:%d", port), "--session", "--main", strconv.Itoa(mainPort)}
	if rt.profile != "" {
		args = append(args, "--profile", rt.profile)
	}
	pid, err := spawnSession(exe, args, rt.root, filepath.Join(InstancesDir(rt.home), strconv.Itoa(port)+".log"))
	if err != nil {
		return 0, err
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if !answers(wctx, fmt.Sprintf("http://127.0.0.1:%d/", port)) {
		_ = proc.Signal(pid)
		b, _ := os.ReadFile(filepath.Join(InstancesDir(rt.home), strconv.Itoa(port)+".log"))
		return 0, errors.New("the new session did not start: " + clip(strings.TrimSpace(string(b)), 400))
	}
	rt.log.Append(events.Event{Ev: "session-new", Data: map[string]any{"port": port}})
	return port, nil
}
