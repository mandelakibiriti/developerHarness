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
