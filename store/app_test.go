package store

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
)

func key() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func salt() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

type browser struct {
	t   *testing.T
	srv *httptest.Server
	c   *http.Client
}

func newBrowser(t *testing.T, srv *httptest.Server) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t, srv, &http.Client{Jar: jar}}
}

// do sends JSON as the planner page does and decodes the reply.
func (b *browser) do(method, path string, body any, hdr ...string) (int, map[string]any) {
	b.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, b.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

const admin = "Authorization"

func bearerHdr() []string { return []string{admin, "Bearer " + tok} }

type account struct {
	name, auth, recAuth string
	b                   *browser
}

// signUp invites a name as the admin and registers it as the invitee.
func signUp(t *testing.T, srv *httptest.Server, name string) *account {
	t.Helper()
	adm := newBrowser(t, srv)
	code, inv := adm.do("POST", "/api/admin/invite", map[string]string{"username": name}, bearerHdr()...)
	if code != 200 {
		t.Fatalf("invite: %d %v", code, inv)
	}
	a := &account{name: name, auth: key(), recAuth: key(), b: newBrowser(t, srv)}
	code, out := a.b.do("POST", "/api/app/register", map[string]any{
		"token": inv["token"], "kdf_salt": salt(), "kdf_iter": 600000, "auth_key": a.auth, "wrapped_key": salt() + "." + key(),
		"rec_salt": salt(), "rec_auth_key": a.recAuth, "rec_wrapped_key": salt() + "." + key(),
	})
	if code != 200 || out["username"] != name {
		t.Fatalf("register: %d %v", code, out)
	}
	// An invite works once.
	if code, _ := newBrowser(t, srv).do("POST", "/api/app/invite", map[string]any{"token": inv["token"]}); code != 404 {
		t.Fatalf("a used invite answered %d", code)
	}
	return a
}

func TestAccountsSignInAndKeepTheirPlannersApart(t *testing.T) {
	_, srv := start(t)
	ana, bob := signUp(t, srv, "ana"), signUp(t, srv, "bob")

	// Each saves a vault; each reads back only their own.
	if code, out := ana.b.do("PUT", "/api/app/vault", map[string]any{"version": 0, "iv": salt(), "data": "ana-ciphertext"}); code != 200 || out["version"] != 1.0 {
		t.Fatalf("ana save: %d %v", code, out)
	}
	if code, _ := bob.b.do("PUT", "/api/app/vault", map[string]any{"version": 0, "iv": salt(), "data": "bob-ciphertext"}); code != 200 {
		t.Fatal("bob save")
	}
	if _, out := bob.b.do("GET", "/api/app/vault", nil); out["data"] != "bob-ciphertext" {
		t.Fatalf("bob read %v", out)
	}
	// A stale version is refused with the current copy, so the page can merge.
	code, out := ana.b.do("PUT", "/api/app/vault", map[string]any{"version": 0, "iv": salt(), "data": "stale"})
	if code != 409 || out["current"].(map[string]any)["data"] != "ana-ciphertext" {
		t.Fatalf("stale save: %d %v", code, out)
	}

	// Signing in again from a new browser, with the right key only.
	fresh := newBrowser(t, srv)
	if code, _ := fresh.do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": key()}); code != 401 {
		t.Fatalf("wrong key: %d", code)
	}
	if code, out := fresh.do("POST", "/api/app/login", map[string]any{"username": "ANA ", "auth_key": ana.auth}); code != 200 || out["wrapped_key"] == "" {
		t.Fatalf("login: %d %v", code, out)
	}
	if _, out := fresh.do("GET", "/api/app/vault", nil); out["data"] != "ana-ciphertext" {
		t.Fatalf("ana read %v", out)
	}
	// Signed out, the vault is closed.
	fresh.do("POST", "/api/app/logout", map[string]any{})
	if code, _ := fresh.do("GET", "/api/app/vault", nil); code != 401 {
		t.Fatalf("after logout: %d", code)
	}
}

func TestSignInDoesNotRevealWhoHasAnAccount(t *testing.T) {
	_, srv := start(t)
	signUp(t, srv, "ana")
	b := newBrowser(t, srv)
	_, real := b.do("POST", "/api/app/prelogin", map[string]any{"username": "ana"})
	_, fake1 := b.do("POST", "/api/app/prelogin", map[string]any{"username": "nobody"})
	_, fake2 := b.do("POST", "/api/app/prelogin", map[string]any{"username": "nobody"})
	if fake1["kdf_salt"] != fake2["kdf_salt"] || len(fake1["kdf_salt"].(string)) != len(real["kdf_salt"].(string)) || fake1["kdf_iter"] != real["kdf_iter"] {
		t.Fatalf("an unknown name looks different: %v vs %v", real, fake1)
	}
	c1, e1 := b.do("POST", "/api/app/login", map[string]any{"username": "nobody", "auth_key": key()})
	c2, e2 := b.do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": key()})
	if c1 != c2 || e1["error"] != e2["error"] {
		t.Fatalf("unknown %d %v, wrong key %d %v", c1, e1, c2, e2)
	}
}

func TestRepeatedFailuresLockTheAccount(t *testing.T) {
	_, srv := start(t)
	ana := signUp(t, srv, "ana")
	b := newBrowser(t, srv)
	for range lockAfter {
		b.do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": key()})
	}
	if code, _ := b.do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": ana.auth}); code != 429 {
		t.Fatalf("the right key during a lockout answered %d", code)
	}
}

func TestRecoveryCodeResetsThePassphraseAndSignsOutOtherDevices(t *testing.T) {
	_, srv := start(t)
	ana := signUp(t, srv, "ana")
	b := newBrowser(t, srv)
	if code, _ := b.do("POST", "/api/app/recover/key", map[string]any{"username": "ana", "rec_auth_key": key()}); code != 401 {
		t.Fatal("a wrong recovery key worked")
	}
	if code, out := b.do("POST", "/api/app/recover/key", map[string]any{"username": "ana", "rec_auth_key": ana.recAuth}); code != 200 || out["rec_wrapped_key"] == "" {
		t.Fatalf("recover key: %d %v", code, out)
	}
	newAuth := key()
	if code, out := b.do("POST", "/api/app/recover/finish", map[string]any{"username": "ana", "rec_auth_key": ana.recAuth,
		"kdf_salt": salt(), "kdf_iter": 600000, "auth_key": newAuth, "wrapped_key": salt() + "." + key()}); code != 200 {
		t.Fatalf("recover finish: %d %v", code, out)
	}
	if code, _ := ana.b.do("GET", "/api/app/me", nil); code != 401 {
		t.Fatal("the old device is still signed in")
	}
	if code, _ := newBrowser(t, srv).do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": ana.auth}); code != 401 {
		t.Fatal("the old passphrase still works")
	}
	if code, _ := newBrowser(t, srv).do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": newAuth}); code != 200 {
		t.Fatal("the new passphrase does not work")
	}
}

func TestAdminControlsNeedTheTokenAndCannotBeForged(t *testing.T) {
	_, srv := start(t)
	ana := signUp(t, srv, "ana")
	b := newBrowser(t, srv)
	// A planner session is not admin.
	if code, _ := ana.b.do("GET", "/api/admin/users", nil); code != 401 {
		t.Fatalf("a planner user reached admin: %d", code)
	}
	// The browser's saved password may write only with the page's own header, from this origin.
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("x:"+tok))
	if code, _ := b.do("POST", "/api/admin/invite", map[string]string{"username": "eve"}, admin, basic); code != 401 {
		t.Fatalf("basic auth without the header wrote: %d", code)
	}
	if code, _ := b.do("POST", "/api/admin/invite", map[string]string{"username": "eve"}, admin, basic, "X-Harness-Admin", "1", "Origin", "https://evil.example"); code != 401 {
		t.Fatalf("a cross-origin write passed: %d", code)
	}
	if code, _ := b.do("POST", "/api/admin/invite", map[string]string{"username": "eve"}, admin, basic, "X-Harness-Admin", "1", "Origin", srv.URL); code != 200 {
		t.Fatalf("the admin page could not write: %d", code)
	}
	_, list := b.do("GET", "/api/admin/users", nil, bearerHdr()...)
	users := list["users"].([]any)
	if len(users) != 1 || list["invites"].([]any)[0].(map[string]any)["username"] != "eve" {
		t.Fatalf("list: %v", list)
	}
	id := users[0].(map[string]any)["id"].(string)
	// The admin sees no key material.
	j, _ := json.Marshal(list)
	if strings.Contains(string(j), "wrapped") || strings.Contains(string(j), "hash") || strings.Contains(string(j), "salt") {
		t.Fatalf("admin list leaks key material: %s", j)
	}
	// Disable signs the user out and keeps them out.
	b.do("POST", "/api/admin/user", map[string]any{"id": id, "action": "disable"}, bearerHdr()...)
	if code, _ := ana.b.do("GET", "/api/app/vault", nil); code != 401 {
		t.Fatal("a disabled user kept their session")
	}
	if code, _ := newBrowser(t, srv).do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": ana.auth}); code != 401 {
		t.Fatal("a disabled user signed in")
	}
	// Delete needs the name typed.
	if code, _ := b.do("POST", "/api/admin/user", map[string]any{"id": id, "action": "delete"}, bearerHdr()...); code != 400 {
		t.Fatal("delete without the name worked")
	}
	if code, _ := b.do("POST", "/api/admin/user", map[string]any{"id": id, "action": "delete", "username": "ana"}, bearerHdr()...); code != 200 {
		t.Fatal("delete failed")
	}
	if _, list := b.do("GET", "/api/admin/users", nil, bearerHdr()...); len(list["users"].([]any)) != 0 {
		t.Fatal("the user is still there")
	}
}

func TestPlannerRefusesCrossSiteWrites(t *testing.T) {
	_, srv := start(t)
	ana := signUp(t, srv, "ana")
	// Another site's form can send only form encodings, and a script would send its own Origin.
	req, _ := http.NewRequest("PUT", srv.URL+"/api/app/vault", strings.NewReader(`{"version":1,"iv":"AAAAAAAAAAAAAAAA","data":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	if res, _ := ana.b.c.Do(req); res.StatusCode != 403 {
		t.Fatalf("a text/plain write answered %d", res.StatusCode)
	}
	if code, _ := ana.b.do("PUT", "/api/app/vault", map[string]any{"version": 0, "iv": salt(), "data": "x"}, "Origin", "https://evil.example"); code != 403 {
		t.Fatalf("a cross-origin write answered %d", code)
	}
	res, _ := http.Get(srv.URL + "/planner")
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("planner page: %d %q", res.StatusCode, res.Header.Get("Content-Security-Policy"))
	}
}
