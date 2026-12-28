package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Any model draws Map diagrams through seecode: it is taught the type, what
// seecode rejects goes back once, and the drawn pages are kept and served.
func TestMapDrawsAProcessFlowAndASequenceWithSeecode(t *testing.T) {
	h, _, asked := explainRuntime(t,
		`{"type":"flowchart","title":"Order flow","nodes":[{"id":"a","label":"Cart"}],"edges":[]}`,
		`{"type":"sequence","title":"Checkout","participants":[{"id":"u","label":"Browser"}]}`,
		`{"type":"sequence","title":"Checkout","participants":[{"id":"u","label":"Browser"},{"id":"api","label":"API"}],"messages":[["u","api","POST /order"]]}`)
	rec := serveJSON(h, http.MethodPost, "/api/map/diagrams", `{"goal":"a shop","kinds":["flow","sequence"]}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	calls := asked()
	if len(calls) != 3 {
		t.Fatalf("%d calls", len(calls))
	}
	if !strings.Contains(calls[0], "flowchart (stand-in)") || !strings.Contains(calls[1], "sequence (stand-in)") {
		t.Error("the prompt did not teach the seecode type")
	}
	if !strings.Contains(calls[2], "[E_EMPTY]") {
		t.Errorf("the repair did not carry seecode's problem:\n%s", calls[2])
	}
	list := serveJSON(h, http.MethodGet, "/api/map/diagrams", "").Body.String()
	if !strings.Contains(list, `"title":"Order flow"`) || !strings.Contains(list, `"title":"Checkout"`) {
		t.Errorf("list: %s", list)
	}
	page := serveJSON(h, http.MethodGet, "/api/map/diagrams/sequence", "")
	if !strings.Contains(page.Body.String(), `data-type="sequence"`) || !strings.Contains(page.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("page: %s %v", page.Body, page.Header())
	}
	if rec := serveJSON(h, http.MethodGet, "/api/map/diagrams/..%2fplan", ""); rec.Code != 404 {
		t.Errorf("a path outside the kinds: %d", rec.Code)
	}
}

func TestMapDiagramsNeedSeecode(t *testing.T) {
	h, _, _ := explainRuntime(t)
	t.Setenv("HARNESS_SEECODE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("HOME", t.TempDir())
	os.Unsetenv("USERPROFILE")
	if rec := serveJSON(h, http.MethodPost, "/api/map/diagrams", `{"kinds":["flow"]}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "seecode") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
