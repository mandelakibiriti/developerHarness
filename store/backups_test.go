package store

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// Backups are opaque bytes per owner: the admin and an account each see only
// their own, and a sync token may reach its backups but nothing else new.
func TestBackupsAreKeptPerOwner(t *testing.T) {
	_, srv := start(t)
	ana := signUp(t, srv, "ana")
	_, anaTok := ana.syncToken(t, "laptop")
	call := func(token, method, path string, body []byte) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b
	}
	if code, b := call(tok, "PUT", "/api/backups/shop", []byte("admin-cipher")); code != 200 {
		t.Fatalf("admin put: %d %s", code, b)
	}
	if code, b := call(anaTok, "PUT", "/api/backups/shop", []byte("ana-cipher")); code != 200 {
		t.Fatalf("ana put: %d %s", code, b)
	}
	var list []struct{ ID int64 }
	_, b := call(anaTok, "GET", "/api/backups/shop", nil)
	json.Unmarshal(b, &list)
	if len(list) != 1 {
		t.Fatalf("ana sees %d backups: %s", len(list), b)
	}
	if code, b := call(anaTok, "GET", "/api/backups/shop/"+jsonNum(list[0].ID), nil); code != 200 || string(b) != "ana-cipher" {
		t.Errorf("ana get: %d %q", code, b)
	}
	_, b = call(tok, "GET", "/api/backups/shop", nil)
	var admin []struct{ ID int64 }
	json.Unmarshal(b, &admin)
	if len(admin) != 1 || admin[0].ID == list[0].ID {
		t.Errorf("admin list %s", b)
	}
	if code, _ := call(tok, "GET", "/api/backups/shop/"+jsonNum(list[0].ID), nil); code != 404 {
		t.Errorf("the admin reached ana's backup: %d", code)
	}
}

func jsonNum(n int64) string { b, _ := json.Marshal(n); return string(b) }
