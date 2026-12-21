package hub

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// States a tool can be in.
const (
	Running   = "running"
	Stopped   = "stopped"   // has a web address that does not answer
	Installed = "installed" // a command-line tool; nothing to probe
	Missing   = "missing"
)

// ToolStatus is what the page shows. It deliberately has no command or folder.
type ToolStatus struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Note      string   `json:"note,omitempty"`
	URL       string   `json:"url,omitempty"`
	State     string   `json:"state"`
	MemoryMB  int      `json:"memory_mb,omitempty"`
	Models    []string `json:"models,omitempty"`
	Data      string   `json:"data,omitempty"`
	Autostart bool     `json:"autostart"`
}

type process struct {
	pid, ppid, rssKB int
	command          string
}

// system is what the hub reads from the machine; tests replace it.
type system struct {
	processes func(context.Context) []process
	listeners func(context.Context) map[string][]int // port -> pids
	up        func(context.Context, string) bool
}

func localSystem() system {
	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		// a local service must not be able to send the check elsewhere
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return system{
		processes: func(ctx context.Context) []process {
			out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,rss=,command=").Output()
			if err != nil {
				return nil // no memory figures; states still work
			}
			return parsePS(string(out))
		},
		listeners: func(ctx context.Context) map[string][]int {
			out, err := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpn").Output()
			if err != nil {
				return nil
			}
			return parseLsof(string(out))
		},
		up: func(ctx context.Context, u string) bool {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return false
			}
			resp, err := client.Do(req)
			if err != nil {
				return false
			}
			resp.Body.Close()
			return resp.StatusCode < http.StatusInternalServerError
		},
	}
}

func parsePS(out string) []process {
	var ps []process
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		rss, e3 := strconv.Atoi(f[2])
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		ps = append(ps, process{pid, ppid, rss, strings.Join(f[3:], " ")})
	}
	return ps
}

// parseLsof reads `lsof -Fpn` output: a p<pid> line, then n<addr:port> lines.
func parseLsof(out string) map[string][]int {
	m := map[string][]int{}
	pid := 0
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:]) // 0 is skipped below
		case 'n':
			if i := strings.LastIndex(line, ":"); i >= 0 && pid > 0 {
				port := line[i+1:]
				m[port] = append(m[port], pid)
			}
		}
	}
	return m
}

// statuses probes every tool at once.
func statuses(ctx context.Context, sys system, tools []Tool) []ToolStatus {
	ps, ports := sys.processes(ctx), sys.listeners(ctx)
	out := make([]ToolStatus, len(tools))
	var wg sync.WaitGroup
	for i, t := range tools {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = status(ctx, sys, t, ps, ports)
		}()
	}
	wg.Wait()
	return out
}

func status(ctx context.Context, sys system, t Tool, ps []process, ports map[string][]int) ToolStatus {
	st := ToolStatus{ID: t.ID, Name: t.Name, Role: t.Role, Note: t.Note, URL: t.URL,
		Models: t.Models, Data: t.Data, Autostart: t.Autostart}

	roots := map[int]bool{}
	for _, p := range ps {
		if p.pid == os.Getpid() {
			continue
		}
		for _, frag := range t.Process {
			if frag != "" && strings.Contains(p.command, frag) {
				roots[p.pid] = true
			}
		}
	}
	matched := len(roots) > 0

	healthy := t.Health != "" && sys.up(ctx, t.Health)
	if healthy {
		if u, err := url.Parse(t.Health); err == nil {
			for _, pid := range ports[u.Port()] {
				roots[pid] = true
			}
		}
	}

	switch {
	case healthy || matched:
		st.State = Running
		st.MemoryMB = treeRSS(ps, roots) / 1024
	case !installed(t):
		st.State = Missing
	case t.Health != "":
		st.State = Stopped
	default:
		st.State = Installed
	}
	return st
}

func installed(t Tool) bool {
	if len(t.Command) == 0 {
		return t.Health != "" || len(t.Process) > 0 // nothing to look for
	}
	name := t.Command[0]
	if t.Cwd != "" && strings.ContainsRune(name, filepath.Separator) && !filepath.IsAbs(name) {
		name = filepath.Join(t.Cwd, name)
	}
	_, err := exec.LookPath(name)
	return err == nil
}

// treeRSS sums resident memory of roots and their descendants, each once.
func treeRSS(ps []process, roots map[int]bool) int {
	children := map[int][]int{}
	rss := map[int]int{}
	for _, p := range ps {
		children[p.ppid] = append(children[p.ppid], p.pid)
		rss[p.pid] = p.rssKB
	}
	seen := map[int]bool{}
	total := 0
	var add func(int)
	add = func(pid int) {
		if seen[pid] {
			return
		}
		seen[pid] = true
		total += rss[pid]
		for _, c := range children[pid] {
			add(c)
		}
	}
	for pid := range roots {
		add(pid)
	}
	return total
}
