//go:build !windows

package harness

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// New session starts another harness of the same project on the next free
// port after the main one, lists it, and stops it by its own pid file; the
// shared database stays up while another harness of the project runs.
func TestNewSessionTakesTheNextFreePortAndSharesTheProject(t *testing.T) {
	do, _ := craftRuntime(t)
	home := ""
	oldFree, oldSpawn, oldAns := portFree, spawnSession, answers
	defer func() { portFree, spawnSession, answers = oldFree, oldSpawn, oldAns }()
	portFree = func(p int) bool { return p != 4401 } // something else has 4401
	answers = func(context.Context, string) bool { return true }
	var got []string
	var child *exec.Cmd
	spawnSession = func(exe string, args []string, dir, logPath string) (int, error) {
		got = args
		home = filepath.Dir(filepath.Dir(logPath))
		child = exec.Command("sleep", "30")
		if err := child.Start(); err != nil {
			return 0, err
		}
		port := args[4][strings.LastIndex(args[4], ":")+1:]
		os.WriteFile(filepath.Join(filepath.Dir(logPath), port+".pid"), []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		return child.Process.Pid, nil
	}
	t.Cleanup(func() {
		if child != nil && child.Process != nil {
			child.Process.Kill()
			child.Wait()
		}
	})
	rec := do("POST", "/api/instances", `{"action":"new"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"port":4402`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if a := strings.Join(got, " "); !strings.Contains(a, "up --config ") || !strings.Contains(a, "--listen 127.0.0.1:4402 --session --main 4400") {
		t.Errorf("args: %s", a)
	}
	var list struct{ Instances []instance }
	json.Unmarshal(do("GET", "/api/instances", "").Body.Bytes(), &list)
	if len(list.Instances) != 2 || !list.Instances[0].Main || !list.Instances[0].Self || list.Instances[1].Port != 4402 {
		t.Errorf("list: %+v", list.Instances)
	}
	rt := lastRuntime
	if home != rt.home {
		t.Errorf("the session writes to %s, not the project's %s", home, rt.home)
	}
	if !rt.othersAlive() {
		t.Error("a live session does not keep the shared database up")
	}
	if rec := do("POST", "/api/instances", `{"action":"stop","port":4400}`); rec.Code != 404 {
		t.Errorf("the main harness was stopped from the page: %d", rec.Code)
	}
	if rec := do("POST", "/api/instances", `{"action":"stop","port":4402}`); rec.Code != 200 {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body)
	}
	child.Wait()
	if rt.othersAlive() {
		t.Error("a stopped session still counts")
	}
}

// A terminal in the browser: a real shell on a pseudo-terminal, keys in by
// POST, output out as server-sent events.
func TestABrowserTerminalRunsAShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	_, _ = craftRuntime(t)
	rt := lastRuntime
	srv := httptest.NewServer(rt.Handler())
	defer srv.Close()
	post := func(path, body string) *http.Response {
		r, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := post("/api/term", `{"kind":"shell","cols":80,"rows":24}`)
	var o struct{ ID, Title string }
	json.NewDecoder(r.Body).Decode(&o)
	r.Body.Close()
	if len(o.ID) != 32 {
		t.Fatalf("no terminal: %d %+v", r.StatusCode, o)
	}
	if r, _ := http.Get(srv.URL + "/api/term?id=guess"); r.StatusCode != 404 {
		t.Errorf("a guessed id streams: %d", r.StatusCode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/term?id="+o.ID, nil)
	stream, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	post("/api/term/input", `{"id":"`+o.ID+`","data":"echo hi-$((40+2))\n"}`).Body.Close()
	post("/api/term/resize", `{"id":"`+o.ID+`","cols":100,"rows":30}`).Body.Close()
	var out strings.Builder
	sc := bufio.NewScanner(stream.Body)
	for sc.Scan() && !strings.Contains(out.String(), "hi-42") {
		if b, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			d, _ := base64.StdEncoding.DecodeString(b)
			out.Write(d)
		}
	}
	if !strings.Contains(out.String(), "hi-42") {
		t.Fatalf("no output: %q", out.String())
	}
	post("/api/term/close", `{"id":"`+o.ID+`"}`).Body.Close()
	if r := post("/api/term/input", `{"id":"`+o.ID+`","data":"x"}`); r.StatusCode != http.StatusGone {
		t.Errorf("a closed terminal took keys: %d", r.StatusCode)
	}
}
