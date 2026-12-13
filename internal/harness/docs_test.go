package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanDocName(t *testing.T) {
	for name, ok := range map[string]bool{
		"a.md": true, "spec/api.md": true, "a/b/c.md": true,
		"../x.md": false, "/etc/a.md": false, "a/../../x.md": false, ".h.md": false,
		"d/.h/x.md": false, "x.txt": false, "a\\b.md": false, "": false,
	} {
		if _, got := cleanDocName(name); got != ok {
			t.Errorf("cleanDocName(%q) ok=%v, want %v", name, got, ok)
		}
	}
}

func TestDocsRecursiveListReadWriteAndContext(t *testing.T) {
	h, _ := newTestRuntime(t, t.TempDir())
	var dir struct {
		Dir string `json:"dir"`
	}
	json.Unmarshal(serveJSON(h, http.MethodGet, "/api/docs", "").Body.Bytes(), &dir)
	root := filepath.Dir(dir.Dir) // the runtime's project root
	for rel, body := range map[string]string{
		"README.md":              "top overview",
		"spec/ledger.md":         "LEDGER-SPEC-MARKER",
		"design/auth/session.md": "SESSION-DESIGN-MARKER",
		"node_modules/x/skip.md": "SKIP",
		".hidden/secret.md":      "SECRET",
	} {
		p := filepath.Join(root, "docs", filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	rec := serveJSON(h, http.MethodGet, "/api/docs", "")
	b := rec.Body.String()
	for _, want := range []string{"README.md", "spec/ledger.md", "design/auth/session.md"} {
		if !strings.Contains(b, want) {
			t.Errorf("list missing %s: %s", want, b)
		}
	}
	if strings.Contains(b, "skip.md") || strings.Contains(b, "secret.md") {
		t.Errorf("list leaked skipped dirs: %s", b)
	}
	if rec := serveJSON(h, http.MethodGet, "/api/docs?name=spec/ledger.md", ""); !strings.Contains(rec.Body.String(), "LEDGER-SPEC-MARKER") {
		t.Errorf("nested read failed: %s", rec.Body.String())
	}
	if rec := serveJSON(h, http.MethodPut, "/api/docs?name=new/dir/x.md", `{"content":"hi"}`); rec.Code != http.StatusNoContent {
		t.Errorf("nested write = %d", rec.Code)
	}

	rt := &Runtime{root: root}
	ctx := rt.docsContext()
	for _, want := range []string{"LEDGER-SPEC-MARKER", "SESSION-DESIGN-MARKER", "docs/design/auth/session.md"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("docsContext missing %q", want)
		}
	}
	if strings.Contains(ctx, "SECRET") || strings.Contains(ctx, "SKIP") {
		t.Error("docsContext included hidden/skipped files")
	}
	if (&Runtime{root: t.TempDir()}).docsContext() != "" {
		t.Error("empty docs/ should give empty context")
	}
}
