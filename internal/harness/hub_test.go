package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/hub"
)

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "127.0.0.1:4400"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// The hub is served from the shell's own address, and a tool whose command is
// not installed is reported as such, not as a failure.
func TestShellServesHubAndFlagsMissingToolsAsNotInstalled(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no personal registry: the built-in list alone
	home := t.TempDir()
	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cfg := &config.Config{Schema: config.SchemaVersion, Profile: "core", Listen: "127.0.0.1:4400",
		Tools: []config.Tool{{ID: "gone", Tab: "Gone", Profile: "core", Command: []string{"no-such-agent-zz"}, Health: "http://127.0.0.1:1/"}}}
	rt := New(cfg, "core", home, log)
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	h := rt.Handler()

	if rec := get(h, "/hub/"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Harness Hub") {
		t.Errorf("/hub/ = %d", rec.Code)
	}
	if rec := get(h, "/hub"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/hub/" {
		t.Errorf("/hub = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec := get(h, "/hub/api/hub")
	var d struct {
		Tools []struct{ ID string } `json:"tools"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &d) != nil {
		t.Fatalf("/hub/api/hub = %d %s", rec.Code, rec.Body.String())
	}
	if req := httptest.NewRequest(http.MethodPost, "/hub/api/hub", nil); true {
		req.Host = "127.0.0.1:4400"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code == 200 {
			t.Errorf("POST to the hub was accepted")
		}
	}

	var st statusResp
	if err := json.Unmarshal(get(h, "/api/status").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	for _, tool := range st.Tools {
		if tool.ID == "gone" && (tool.Status != "not-installed" || tool.Error != "") {
			t.Errorf("missing command: status %q error %q", tool.Status, tool.Error)
		}
	}
}

// The hub must list at least what the Overview's "Tools on your machine" does,
// found the same way. This fails when a tool is added to one list only.
func TestHubCatalogCoversTheOverviewList(t *testing.T) {
	cat, err := hub.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]hub.Tool{}
	for _, tool := range cat {
		byID[tool.ID] = tool
	}
	has := func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	}
	for _, a := range appCatalog {
		tool, ok := byID[a.id]
		if !ok {
			t.Errorf("%s is in the Overview list but not in the hub catalog", a.id)
			continue
		}
		d := tool.Detect
		if a.bin != "" && !has(d.Bins, a.bin) {
			t.Errorf("%s: hub does not look for the command %q", a.id, a.bin)
		}
		if a.app != "" && !has(d.Apps, a.app) {
			t.Errorf("%s: hub does not look for the app %q", a.id, a.app)
		}
		if a.dir != "" && !has(d.Dirs, "${HARNESS_TOOLS}/"+a.dir) && !strings.HasSuffix(strings.Join(d.Dirs, " "), a.dir) {
			t.Errorf("%s: hub does not look in the tools folder %q", a.id, a.dir)
		}
	}
}
