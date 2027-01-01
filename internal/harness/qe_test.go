package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/qe"
)

func qeRuntime(t *testing.T) (http.Handler, string) {
	t.Helper()
	root, home := t.TempDir(), t.TempDir()
	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	cfg := &config.Config{Schema: config.SchemaVersion, Profile: "core", Level: "beginner",
		Listen: "127.0.0.1:4400", Project: config.Project{Root: root}}
	rt := New(cfg, "core", home, log)
	rt.SetProject(root, filepath.Join(root, "harness.json"))
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	return rt.Handler(), root
}

func getQE(t *testing.T, h http.Handler) qeReport {
	t.Helper()
	var rep qeReport
	rec := serveJSON(h, http.MethodGet, "/api/qe", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	return rep
}

func TestQEShowsProposalsBeforeAnyCodeExists(t *testing.T) {
	h, root := qeRuntime(t)
	if err := qe.Save(root, qe.Proposal{ID: "TestPay", What: "A customer can pay."}); err != nil {
		t.Fatal(err)
	}
	rep := getQE(t, h)
	if rep.Latest != nil || len(rep.Rows) != 1 || rep.Rows[0].Status != "proposed" || rep.Counts["proposed"] != 1 {
		t.Fatalf("%+v", rep)
	}
}

func TestQERunRecordsResultsAndProgress(t *testing.T) {
	h, root := qeRuntime(t)
	os.WriteFile(filepath.Join(root, "go.mod"), []byte("module m\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(root, "a.go"), []byte("package m\n\nfunc F() int { return 1 }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "a_test.go"), []byte("package m\n\nimport \"testing\"\n\n// TestPay pays.\nfunc TestPay(t *testing.T) { if F() != 1 { t.Fatal() } }\n"), 0o644)
	qe.Save(root, qe.Proposal{ID: "TestPay", What: "A customer can pay."})

	if rec := serveJSON(h, http.MethodPost, "/api/qe/run", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var rep qeReport
	for i := 0; i < 300; i++ {
		rep = getQE(t, h)
		if !rep.Running && len(rep.Series) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if rep.Latest == nil || rep.Latest.Passed != 1 || rep.Rows[0].Status != "pass" || len(rep.Series) != 1 || rep.Series[0].Coverage <= 0 || rep.RunError != nil {
		t.Fatalf("%+v", rep)
	}
	if rec := serveJSON(h, http.MethodGet, "/api/qe/run", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatal(rec.Code)
	}
}

// A run that could not start must say why on the tab, not only in the event log.
func TestQERunThatCannotStartIsReported(t *testing.T) {
	h, _ := qeRuntime(t)
	if rec := serveJSON(h, http.MethodPost, "/api/qe/run", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var rep qeReport
	for i := 0; i < 100; i++ {
		if rep = getQE(t, h); !rep.Running && rep.RunError != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if rep.RunError == nil || !strings.Contains(rep.RunError.Error, "no Go module") || rep.RunError.T == "" {
		t.Fatalf("%+v", rep.RunError)
	}
}

func TestQEProposeNeedsAKeyAndDocs(t *testing.T) {
	h, _ := qeRuntime(t)
	if rec := serveJSON(h, http.MethodPost, "/api/qe/propose", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// A reasoning model spends the default budget thinking and returns nothing, so
// every whole-document generation must be listed with room to answer.
func TestGenerationsHaveRoomToAnswer(t *testing.T) {
	for _, purpose := range []string{"docs-generate", "floorplan-generate", "qe-propose"} {
		if maxTokensFor[purpose] < 16384 {
			t.Errorf("%s gets %d tokens", purpose, maxTokensFor[purpose])
		}
	}
}
