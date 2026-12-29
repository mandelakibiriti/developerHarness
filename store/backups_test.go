package store

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"
)

// Backups are opaque bytes the store token's owner can put, list and fetch. A planner account's
// sync token no longer works here: the planner is its own service, and rows its accounts wrote
// earlier are left alone and not reachable.
func TestBackupsBelongToTheStoreToken(t *testing.T) {
	_, srv := start(t)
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
	if code, b := call(tok, "PUT", "/api/backups/shop", []byte("cipher")); code != 200 {
		t.Fatalf("put: %d %s", code, b)
	}
	var list []struct{ ID int64 }
	_, b := call(tok, "GET", "/api/backups/shop", nil)
	if err := json.Unmarshal(b, &list); err != nil || len(list) != 1 {
		t.Fatalf("list %s: %v", b, err)
	}
	if code, b := call(tok, "GET", "/api/backups/shop/"+strconv.FormatInt(list[0].ID, 10), nil); code != 200 || string(b) != "cipher" {
		t.Errorf("get: %d %q", code, b)
	}
	if code, _ := call(SyncTokenPrefixForTest+"abc", "PUT", "/api/backups/shop", []byte("x")); code != http.StatusUnauthorized {
		t.Errorf("an account sync token should no longer be accepted, got %d", code)
	}
}

// SyncTokenPrefixForTest is the prefix planner sync tokens carry.
const SyncTokenPrefixForTest = "hsu_"

// The planner moved out: its addresses answer 404 with a pointer, without asking for a sign-in.
func TestOldPlannerAddressesPointToTheNewOne(t *testing.T) {
	_, srv := start(t)
	t.Setenv("HARNESS_PLANNER_URL", "https://planner.example")
	for _, p := range []string{"/planner/", "/planner", "/api/app/me"} {
		res, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound || !bytes.Contains(b, []byte("https://planner.example")) {
			t.Errorf("%s: %d %q", p, res.StatusCode, b)
		}
	}
	// the people page and its API are gone too, and still sit behind the store token
	for _, p := range []string{"/admin", "/api/admin/users"} {
		res, _ := http.Get(srv.URL + p)
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d", p, res.StatusCode)
		}
	}
}

func get(t *testing.T, url, token string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if token != "" {
		req.SetBasicAuth("any", token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

// The Backups page and its project list sit behind the store token, and list only what was backed up.
func TestBackupsPageListsProjectsBehindTheToken(t *testing.T) {
	_, srv := start(t)
	for _, p := range []string{"/admin", "/admin.js", "/backup.js", "/api/backups"} {
		if code, _ := get(t, srv.URL+p, ""); code != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d", p, code)
		}
	}
	code, page := get(t, srv.URL+"/admin", tok)
	if code != 200 || !bytes.Contains(page, []byte("Backups")) || bytes.Contains(page, []byte("<script>")) {
		t.Errorf("page: %d, inline script or missing title", code)
	}
	for _, p := range []string{"shop", "shop", "blog"} {
		req, _ := http.NewRequest("PUT", srv.URL+"/api/backups/"+p, bytes.NewReader([]byte("cipher")))
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	_, b := get(t, srv.URL+"/api/backups", tok)
	var ps []struct {
		Project string
		Count   int
		Bytes   int64
	}
	if err := json.Unmarshal(b, &ps); err != nil || len(ps) != 2 {
		t.Fatalf("projects %s: %v", b, err)
	}
	for _, p := range ps {
		if p.Project == "shop" && (p.Count != 2 || p.Bytes != 12) {
			t.Errorf("shop: %+v", p)
		}
	}
}
