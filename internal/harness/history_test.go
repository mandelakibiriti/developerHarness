package harness

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/localdb"
	"github.com/devex/harness/store"
	"github.com/devex/harness/store/storetest"
)

func historyRuntime(t *testing.T, storeURL string) (http.Handler, *Runtime) {
	t.Helper()
	home, root := t.TempDir(), t.TempDir()
	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	cfg := &config.Config{Schema: config.SchemaVersion, Profile: "core", Level: "beginner", Project: config.Project{Root: root}}
	if storeURL != "" {
		cfg.Store = &config.Store{URL: storeURL, Project: "shop"}
	}
	rt := New(cfg, "core", home, log)
	rt.SetProject(root, filepath.Join(root, "harness.json"))
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Stop)
	return rt.Handler(), rt
}

const aChat = `{"call":"c1","t":"2026-12-28T10:00:00Z","purpose":"chat","provider":"nvidia","model":"m","mode":"architect","messages":[{"role":"user","content":"How do I shard the todo database?"}],"reply":"By user id."}` + "\n"

// A backup leaves sealed, and brings the chats back on a machine that lost them.
func TestChatsAreBackedUpEncryptedAndRestored(t *testing.T) {
	const token = "test-store-token-0123456789abcdef"
	s, err := store.New(storetest.DSN(t), token)
	if err != nil {
		t.Fatal(err)
	}
	var sent []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			rec := httptest.NewRecorder()
			sent, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(sent))
			s.ServeHTTP(rec, r)
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			w.Write(rec.Body.Bytes())
			return
		}
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { srv.Close(); s.Close() })
	t.Setenv("HARNESS_STORE_TOKEN", token)
	t.Setenv("HARNESS_BACKUP_KEY_FILE", filepath.Join(t.TempDir(), "backup.key"))

	h, rt := historyRuntime(t, srv.URL)
	os.WriteFile(rt.transcriptsPath(), []byte(aChat), 0o644)
	rec := serveJSON(h, http.MethodPost, "/api/history/backup", `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"chats":1`) {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}
	if len(sent) == 0 || strings.Contains(string(sent), "shard") {
		t.Fatal("the store saw the chat in the clear")
	}
	os.Remove(rt.transcriptsPath()) // the machine lost it
	var list []struct{ ID int64 }
	json.Unmarshal(serveJSON(h, http.MethodGet, "/api/history/backups", "").Body.Bytes(), &list)
	if len(list) != 1 {
		t.Fatalf("backups: %v", list)
	}
	if rec := serveJSON(h, http.MethodPost, "/api/history/restore", `{"id":`+jsonNum64(list[0].ID)+`}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"chats_added":1`) {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if rec := serveJSON(h, http.MethodPost, "/api/history/restore", `{"id":`+jsonNum64(list[0].ID)+`}`); !strings.Contains(rec.Body.String(), `"chats_added":0`) {
		t.Errorf("a second restore added chats again: %s", rec.Body)
	}
	got := serveJSON(h, http.MethodGet, "/api/history/chats?q=SHARD", "").Body.String()
	if !strings.Contains(got, `"call":"c1"`) || !strings.Contains(got, `"from":"files"`) {
		t.Errorf("search after restore: %s", got)
	}
}

// Turned on, the history runs in its own Postgres and answers from there.
func TestTheHistoryDatabaseAnswersSearches(t *testing.T) {
	if localdb.Bin() == "" {
		t.Skip("no Postgres installed")
	}
	h, rt := historyRuntime(t, "")
	os.WriteFile(rt.transcriptsPath(), []byte(aChat), 0o644)
	if rec := serveJSON(h, http.MethodPut, "/api/history", `{"enabled":true}`); !strings.Contains(rec.Body.String(), `"running":true`) {
		t.Fatalf("on: %s", rec.Body)
	}
	got := serveJSON(h, http.MethodGet, "/api/history/chats?q=shard", "").Body.String()
	if !strings.Contains(got, `"from":"database"`) || !strings.Contains(got, "How do I shard") {
		t.Errorf("search: %s", got)
	}
	if rec := serveJSON(h, http.MethodPut, "/api/history", `{"enabled":false}`); !strings.Contains(rec.Body.String(), `"running":false`) {
		t.Errorf("off: %s", rec.Body)
	}
}

func jsonNum64(n int64) string { b, _ := json.Marshal(n); return string(b) }
