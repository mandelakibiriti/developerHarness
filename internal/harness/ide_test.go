package harness

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Explorer lists only the IDEs on this machine and opens the folder the
// code was generated in (inside the project, never outside it).
func TestTheProjectOpensInAnInstalledIDE(t *testing.T) {
	h, root, _ := capturingRuntime(t)
	os.MkdirAll(filepath.Join(root, "app"), 0o755)
	home := t.TempDir()
	oldHome, oldLook, oldOpen := ideHome, lookIDE, openIDE
	t.Cleanup(func() { ideHome, lookIDE, openIDE = oldHome, oldLook, oldOpen })
	ideHome = func() string { return home }
	lookIDE = func(bin string) (string, error) {
		if bin == "zed" {
			return "/usr/local/bin/zed", nil
		}
		return "", errors.New("not found")
	}
	var opened []string
	openIDE = func(name string, args ...string) error { opened = append([]string{name}, args...); return nil }

	rec := serveJSON(h, http.MethodGet, "/api/ide", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"zed"`) || strings.Contains(rec.Body.String(), "cursor") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := serveJSON(h, http.MethodPost, "/api/ide", `{"id":"zed","dir":"app"}`); rec.Code != 200 {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	if len(opened) == 0 || opened[len(opened)-1] != filepath.Join(root, "app") {
		t.Errorf("opened %v", opened)
	}
	if rec := serveJSON(h, http.MethodPost, "/api/ide", `{"id":"zed"}`); rec.Code != 200 || opened[len(opened)-1] != root {
		t.Errorf("project root: %d %v", rec.Code, opened)
	}
	for _, bad := range []string{`{"id":"zed","dir":"../x"}`, `{"id":"zed","dir":"/etc"}`, `{"id":"zed","dir":".git"}`} {
		if rec := serveJSON(h, http.MethodPost, "/api/ide", bad); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	if rec := serveJSON(h, http.MethodPost, "/api/ide", `{"id":"cursor"}`); rec.Code != 404 {
		t.Errorf("not installed: %d", rec.Code)
	}
}
