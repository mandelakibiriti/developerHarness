package store

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	pb "github.com/devex/harness/store/storev1"
	"github.com/devex/harness/store/storev1/storev1connect"
)

type tokenAuth string

func (t tokenAuth) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(t))
	return http.DefaultTransport.RoundTrip(r)
}

func syncClient(url, token string) storev1connect.StandardsServiceClient {
	return storev1connect.NewStandardsServiceClient(&http.Client{Transport: tokenAuth(token)}, url)
}

func (a *account) syncToken(t *testing.T, label string) (id, token string) {
	t.Helper()
	code, out := a.b.do("POST", "/api/app/tokens", map[string]string{"label": label})
	if code != 200 || !strings.HasPrefix(out["token"].(string), SyncTokenPrefix) {
		t.Fatalf("new token: %d %v", code, out)
	}
	return out["id"].(string), out["token"].(string)
}

func TestSyncTokensKeepEachAccountsSessionsToItself(t *testing.T) {
	admin, srv := start(t)
	ctx := context.Background()
	ana, bob := signUp(t, srv, "ana"), signUp(t, srv, "bob")
	_, anaTok := ana.syncToken(t, "Ana's laptop")
	bobID, bobTok := bob.syncToken(t, "Bob's desktop")
	today := time.Now().UTC().Format(time.RFC3339)
	send := func(c storev1connect.StandardsServiceClient, model string) {
		t.Helper()
		// The same project and session id from different owners must not collide.
		if _, err := c.RecordSessions(ctx, connect.NewRequest(&pb.RecordSessionsRequest{Project: "shop", Sessions: []*pb.AgentSession{
			{Id: "s1", Agent: "claude", Via: "own sign-in", Model: model, StartedAt: today, TokensIn: 100, TokensReported: true}}})); err != nil {
			t.Fatal(err)
		}
	}
	send(admin, "admin-model")
	send(syncClient(srv.URL, anaTok), "ana-model")
	send(syncClient(srv.URL, bobTok), "bob-model")

	models := func(c storev1connect.StandardsServiceClient) []string {
		t.Helper()
		r, err := c.ListSessions(ctx, connect.NewRequest(&pb.ListSessionsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range r.Msg.Sessions {
			out = append(out, s.Session.Model)
		}
		return out
	}
	if got := models(admin); len(got) != 1 || got[0] != "admin-model" {
		t.Fatalf("the admin sees %v", got)
	}
	if got := models(syncClient(srv.URL, anaTok)); len(got) != 1 || got[0] != "ana-model" {
		t.Fatalf("ana sees %v", got)
	}
	// The planner's command center shows the signed-in account's own.
	if _, out := bob.b.do("GET", "/api/app/agents?days=7", nil); len(out["sessions"].([]any)) != 1 || out["sessions"].([]any)[0].(map[string]any)["model"] != "bob-model" {
		t.Fatalf("bob's agents: %v", out)
	}
	// The admin's page shows only the admin's own.
	req, _ := http.NewRequest("GET", srv.URL+"/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	res, _ := http.DefaultClient.Do(req)
	body := readAll(res)
	if strings.Contains(body, "ana-model") || strings.Contains(body, "bob-model") || !strings.Contains(body, "admin-model") {
		t.Fatal("the command center page shows other accounts' sessions")
	}
	// A sync token reaches nothing else.
	if _, err := syncClient(srv.URL, anaTok).ListProjects(ctx, connect.NewRequest(&pb.ListProjectsRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a sync token listed projects: %v", err)
	}
	// Revoked, it stops working; another account cannot revoke it.
	if code, _ := ana.b.do("POST", "/api/app/tokens/revoke", map[string]string{"id": bobID}); code != 404 {
		t.Fatalf("ana revoked bob's token: %d", code)
	}
	bob.b.do("POST", "/api/app/tokens/revoke", map[string]string{"id": bobID})
	if _, err := syncClient(srv.URL, bobTok).ListSessions(ctx, connect.NewRequest(&pb.ListSessionsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("a revoked token still works: %v", err)
	}
}

func readAll(res *http.Response) string {
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String()
		}
	}
}

func TestAuthenticatorCodeIsAskedForAfterThePassphraseAndWithRecovery(t *testing.T) {
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	clock = func() time.Time { return at }
	t.Cleanup(func() { clock = time.Now })
	_, srv := start(t)
	ana := signUp(t, srv, "ana")

	code, out := ana.b.do("POST", "/api/app/2fa/setup", map[string]any{})
	if code != 200 {
		t.Fatalf("setup: %d %v", code, out)
	}
	u, _ := url.Parse(out["uri"].(string))
	if u.Scheme != "otpauth" || u.Query().Get("issuer") == "" || !strings.Contains(u.Path, "ana") {
		t.Fatalf("uri %v", u)
	}
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(out["secret"].(string))
	codeAt := func(when time.Time) string { return totpCode(secret, when.Unix()/totpPeriod) }
	if c, _ := ana.b.do("POST", "/api/app/2fa/enable", map[string]string{"code": "000000"}); c != 400 {
		t.Fatal("a wrong code turned it on")
	}
	if c, _ := ana.b.do("POST", "/api/app/2fa/enable", map[string]string{"code": codeAt(at)}); c != 200 {
		t.Fatal("enable failed")
	}

	// Signing in: the passphrase alone gives no key, only a challenge.
	at = at.Add(time.Minute)
	b := newBrowser(t, srv)
	c, out := b.do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": ana.auth})
	if c != 200 || out["needs_code"] != true || out["wrapped_key"] != nil {
		t.Fatalf("login with 2FA: %d %v", c, out)
	}
	if c, _ := b.do("GET", "/api/app/vault", nil); c != 401 {
		t.Fatal("signed in before the code")
	}
	c, out = b.do("POST", "/api/app/login/code", map[string]any{"challenge": out["challenge"], "code": "123456"})
	if c != 401 || out["challenge"] == "" {
		t.Fatalf("wrong code: %d %v", c, out)
	}
	c, out = b.do("POST", "/api/app/login/code", map[string]any{"challenge": out["challenge"], "code": codeAt(at)})
	if c != 200 || out["wrapped_key"] == "" {
		t.Fatalf("right code: %d %v", c, out)
	}
	// The same code does not work twice.
	b2 := newBrowser(t, srv)
	_, out = b2.do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": ana.auth})
	if c, _ := b2.do("POST", "/api/app/login/code", map[string]any{"challenge": out["challenge"], "code": codeAt(at)}); c != 401 {
		t.Fatal("a code was replayed")
	}

	// Recovery needs the recovery code and the authenticator.
	at = at.Add(time.Minute)
	r := newBrowser(t, srv)
	if c, _ := r.do("POST", "/api/app/recover/key", map[string]any{"username": "ana", "rec_auth_key": ana.recAuth}); c != 401 {
		t.Fatal("recovery without the authenticator")
	}
	at = at.Add(time.Minute)
	c, out = r.do("POST", "/api/app/recover/key", map[string]any{"username": "ana", "rec_auth_key": ana.recAuth, "code": codeAt(at)})
	if c != 200 || out["challenge"] == "" {
		t.Fatalf("recovery key: %d %v", c, out)
	}
	newAuth := key()
	if c, _ := r.do("POST", "/api/app/recover/finish", map[string]any{"username": "ana", "rec_auth_key": ana.recAuth, "challenge": "nope",
		"kdf_salt": salt(), "kdf_iter": 600000, "auth_key": newAuth, "wrapped_key": salt() + "." + key()}); c != 401 {
		t.Fatal("finished recovery without the challenge")
	}
	if c, out := r.do("POST", "/api/app/recover/finish", map[string]any{"username": "ana", "rec_auth_key": ana.recAuth, "challenge": out["challenge"],
		"kdf_salt": salt(), "kdf_iter": 600000, "auth_key": newAuth, "wrapped_key": salt() + "." + key()}); c != 200 {
		t.Fatalf("recovery finish: %d %v", c, out)
	}

	// The admin can reset a lost authenticator; the passphrase is still needed.
	adm := newBrowser(t, srv)
	_, list := adm.do("GET", "/api/admin/users", nil, bearerHdr()...)
	user := list["users"].([]any)[0].(map[string]any)
	if user["two_factor"] != true {
		t.Fatalf("admin list: %v", user)
	}
	adm.do("POST", "/api/admin/user", map[string]any{"id": user["id"], "action": "reset-2fa"}, bearerHdr()...)
	if c, out := newBrowser(t, srv).do("POST", "/api/app/login", map[string]any{"username": "ana", "auth_key": newAuth}); c != 200 || out["wrapped_key"] == "" {
		t.Fatalf("after reset: %d %v", c, out)
	}
}

func TestTOTPMatchesTheRFCVectors(t *testing.T) {
	secret := []byte("12345678901234567890") // RFC 6238, appendix B, SHA-1
	for _, c := range []struct {
		unix int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1234567890, "005924"}, {2000000000, "279037"}} {
		if got := totpCode(secret, c.unix/30); got != c.want {
			t.Errorf("at %d: %s, want %s", c.unix, got, c.want)
		}
	}
}

func TestPlannerPageAllowsOnlyItsOwnInlineScripts(t *testing.T) {
	_, srv := start(t)
	res, err := http.Get(srv.URL + "/planner/")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(res)
	csp := res.Header.Get("Content-Security-Policy")
	if res.StatusCode != 200 || !strings.Contains(body, "<html") {
		t.Fatalf("planner page: %d", res.StatusCode)
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("policy: %s", csp)
	}
	for _, m := range inlineScript.FindAllStringSubmatch(body, -1) {
		if strings.Contains(m[1], "src=") || m[2] == "" {
			continue
		}
		sum := sha256.Sum256([]byte(m[2]))
		if !strings.Contains(csp, base64.StdEncoding.EncodeToString(sum[:])) {
			t.Fatal("an inline script is missing from the policy")
		}
	}
	if r, _ := http.Get(srv.URL + "/planner/nope/"); r.StatusCode != 404 {
		t.Fatalf("missing page: %d", r.StatusCode)
	}
}
