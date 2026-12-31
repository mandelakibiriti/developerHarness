package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/localdb"
)

// Settings › Remotes saves to the local file, applies at once, and never sends a token back.
func TestRemotesAPI(t *testing.T) {
	t.Setenv("HARNESS_LOCAL_CONFIG", filepath.Join(t.TempDir(), "remotes.json"))
	t.Setenv("HARNESS_STORE_TOKEN", "")
	root := t.TempDir()
	cfgPath := filepath.Join(root, "harness.json")
	body := `{"$schema":"harness@1","tools":[],"store":{"url":"https://public.example","project":"shared"}}`
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{cfg: cfg}
	rt.SetProject(root, cfgPath)
	call := func(method, path, in string) (int, string) {
		w := httptest.NewRecorder()
		rt.handleRemotes(w, httptest.NewRequest(method, path, strings.NewReader(in)))
		return w.Code, w.Body.String()
	}
	if code, out := call("GET", "/api/remotes", ""); code != 200 || !strings.Contains(out, `"inRepo":true`) || !strings.Contains(out, `"source":"harness.json"`) {
		t.Fatalf("GET: %d %s", code, out)
	}
	code, out := call("PUT", "/api/remotes", `{"kind":"store","url":"https://private.example","project":"mine","token":"s3cret","bypass":"byp"}`)
	if code != 200 || strings.Contains(out, "s3cret") || strings.Contains(out, "byp\"") {
		t.Fatalf("PUT must not echo secrets: %d %s", code, out)
	}
	var got struct {
		Store struct {
			URL, Source   string
			Token, Bypass bool
		}
	}
	json.Unmarshal([]byte(out), &got)
	if got.Store.URL != "https://private.example" || got.Store.Source != "local" || !got.Store.Token || !got.Store.Bypass {
		t.Fatalf("the change applies now: %+v", got.Store)
	}
	// a blank token keeps the saved one
	call("PUT", "/api/remotes", `{"kind":"store","url":"https://private.example","project":"renamed"}`)
	if rt.cfg.Store.Token != "s3cret" || rt.cfg.Store.Project != "renamed" {
		t.Fatalf("blank token kept: %+v", rt.cfg.Store)
	}
	// empty address and project keep the saved ones (the form starts empty)
	call("PUT", "/api/remotes", `{"kind":"store","url":"","project":"","every":"6h"}`)
	if s := rt.cfg.Store; s.URL != "https://private.example" || s.Project != "renamed" || s.Token != "s3cret" || s.Every != "6h" {
		t.Fatalf("empty fields keep the saved ones: %+v", s)
	}
	// with nothing saved, an address is needed
	if code, out := call("PUT", "/api/remotes", `{"kind":"planner","project":"p","token":"hsu_x"}`); code != http.StatusBadRequest || !strings.Contains(out, "add the address") {
		t.Fatalf("a new remote needs an address: %d %s", code, out)
	}
	if b, _ := os.ReadFile(cfgPath); string(b) != body {
		t.Fatal("harness.json was changed")
	}
	// a value meant for somewhere else is refused before it is saved, and never echoed
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(t.TempDir(), "secret"))
	s, err := localdb.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := localdb.ParseSecret(s)
	for _, c := range []struct{ kind, tok, want string }{
		{"store", localdb.StoreTokenHash(sec), "store hash"},
		{"planner", localdb.StoreTokenHash(sec), "store hash"},
		{"store", "hsu_abc", "planner sync token"},
		{"planner", "hs1_abc", "your secret itself"},
		{"planner", "hsk1_abc", "sessions key"},
	} {
		code, out := call("PUT", "/api/remotes", `{"kind":"`+c.kind+`","url":"https://private.example","project":"p","token":"`+c.tok+`"}`)
		if code == 200 || !strings.Contains(out, c.want) || strings.Contains(out, c.tok) {
			t.Errorf("%s %s…: %d %s", c.kind, c.tok[:4], code, out)
		}
	}
	if rt.cfg.Store.Token != "s3cret" {
		t.Fatal("a refused token replaced the saved one")
	}
	if code, _ := call("PUT", "/api/remotes", `{"kind":"store","url":"http://plain.example","project":"x"}`); code != http.StatusBadRequest {
		t.Fatal("plain http to another host is refused")
	}
	call("DELETE", "/api/remotes?kind=store", "")
	if rt.cfg.Store == nil || rt.cfg.Store.Source != "harness.json" {
		t.Fatalf("removing the local store falls back to harness.json's: %+v", rt.cfg.Store)
	}
}
