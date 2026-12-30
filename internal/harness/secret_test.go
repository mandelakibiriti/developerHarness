package harness

import (
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/localdb"
)

func TestSecretAPI(t *testing.T) {
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(t.TempDir(), "secret"))
	t.Setenv("HARNESS_BACKUP_KEY_FILE", filepath.Join(t.TempDir(), "backup.key"))
	t.Setenv("HARNESS_STORE_TOKEN", "")
	rt := &Runtime{cfg: &config.Config{Store: &config.Store{URL: "https://s.example", Project: "p"}}}
	call := func(method, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		rt.handleSecret(w, httptest.NewRequest(method, "/api/secret", strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if _, out := call("GET", ""); out["has"] != false {
		t.Fatalf("none yet: %v", out)
	}
	code, out := call("POST", `{"action":"new"}`)
	sec, _ := out["value"].(string)
	if code != 200 || !strings.HasPrefix(sec, "hs1_") || out["storeFromSecret"] != true {
		t.Fatalf("new: %d %v", code, out)
	}
	if code, _ := call("POST", `{"action":"new"}`); code != 400 {
		t.Fatal("a second secret would strand backups")
	}
	if _, out := call("GET", ""); out["value"] != nil || out["has"] != true || out["fileFromEnv"] != true {
		t.Fatalf("GET never carries a value, and says HARNESS_SECRET_FILE chose the file: %v", out)
	}
	b, _ := localdb.ParseSecret(sec)
	if _, out := call("POST", `{"action":"show","what":"store-hash"}`); out["value"] != localdb.StoreTokenHash(b) {
		t.Fatalf("store hash: %v", out)
	}
	if _, out := call("POST", `{"action":"show","what":"sessions-key"}`); out["value"] != "hsk1_"+hex.EncodeToString(localdb.SessionsKey(b)) {
		t.Fatalf("sessions key: %v", out)
	}
	if code, _ := call("POST", `{"action":"show","what":"nope"}`); code != 400 {
		t.Fatal("unknown value")
	}
	rt.cfg.Store.Token = "saved"
	if _, out := call("GET", ""); out["storeFromSecret"] != false {
		t.Fatal("a saved token wins over the secret")
	}
}
