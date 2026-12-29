package harness

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMapDomainKeepsTheSiteAndPutsTheDomainFirst(t *testing.T) {
	site := []byte(`{
  "cleanUrls": true,
  "rewrites": [{ "source": "/(.*)", "destination": "/index.html" }],
  "headers": []
}`)
	out, changed, now, err := mapDomain(site, "ml", "ml-notes.vercel.app")
	if err != nil || !changed || now != "" {
		t.Fatal(err, changed, now)
	}
	keys, vals, _ := orderedObject(out)
	if strings.Join(keys, ",") != "cleanUrls,rewrites,headers,redirects" {
		t.Errorf("keys: %v", keys)
	}
	var rew, red []vercelRoute
	json.Unmarshal(vals["rewrites"], &rew)
	json.Unmarshal(vals["redirects"], &red)
	if len(rew) != 3 || rew[0].Source != "/ml/" || rew[1].Destination != "https://ml-notes.vercel.app/:path*" || rew[2].Source != "/(.*)" {
		t.Errorf("rewrites: %+v (the catch-all must stay last)", rew)
	}
	if len(red) != 1 || red[0].Destination != "/ml/" || red[0].Permanent == nil || *red[0].Permanent {
		t.Errorf("redirects: %+v", red)
	}
	// once per domain: the same again changes nothing
	if again, changed, now, _ := mapDomain(out, "ml", "ml-notes.vercel.app"); changed || string(again) != string(out) || now != "ml-notes.vercel.app" {
		t.Errorf("not idempotent: %v %q", changed, now)
	}
	// a new address replaces the old entries, it does not add more
	moved, changed, now, _ := mapDomain(out, "ml", "ml-v2.vercel.app")
	json.Unmarshal(moved, &struct{ Rewrites *[]vercelRoute }{&rew})
	if !changed || now != "ml-notes.vercel.app" || len(rew) != 3 || !strings.Contains(string(moved), "ml-v2") || strings.Contains(string(moved), "ml-notes") {
		t.Errorf("moved: %s", moved)
	}
	// an empty site gets a vercel.json; a broken one is refused
	if b, changed, _, err := mapDomain(nil, "ml", "x.vercel.app"); err != nil || !changed || !strings.Contains(string(b), `"redirects"`) {
		t.Errorf("empty: %s %v", b, err)
	}
	if _, _, _, err := mapDomain([]byte(`[1]`), "ml", "x.vercel.app"); err == nil {
		t.Error("a list was taken for vercel.json")
	}
}

func TestRepoAddressesAreHTTPSOrSSHOnly(t *testing.T) {
	for _, ok := range []string{"https://github.com/me/site.git", "git@github.com:me/site.git", "ssh://git@github.com/me/site"} {
		if !repoURLRE.MatchString(ok) {
			t.Errorf("refused %s", ok)
		}
	}
	for _, bad := range []string{"/tmp/site", "file:///tmp/site", "--upload-pack=x", "https://tok@github.com/me/site", "ext::sh -c x", "https://github.com/me/site;rm"} {
		if repoURLRE.MatchString(bad) {
			t.Errorf("accepted %s", bad)
		}
	}
}

// Step 1 to 3 against a local "GitHub": test the connection, map the domain
// (preview, then push), the status says mapped; pushing the domain empties
// its to-push count.
func TestPublishConnectsMapsAndPushesOncePerDomain(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	do, root := craftRuntime(t) // HOME is a temp folder here
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	remotes := t.TempDir()
	origin := filepath.Join(remotes, "site.git")
	os.MkdirAll(origin, 0o755)
	git(origin, "init", "-q", "--bare", "-b", "main")
	seed := filepath.Join(remotes, "seed")
	git(remotes, "clone", "-q", origin, seed)
	os.WriteFile(filepath.Join(seed, "vercel.json"), []byte(`{"rewrites":[{"source":"/(.*)","destination":"/"}]}`), 0o644)
	git(seed, "add", ".")
	git(seed, "commit", "-q", "-m", "site")
	git(seed, "push", "-q", "origin", "HEAD:main")
	old := allowRepo
	allowRepo = func(string) bool { return true }
	defer func() { allowRepo = old }()

	if rec := do("POST", "/api/craft", `{"domain":"ml","title":"ML"}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	// step 1
	rec := do("POST", "/api/craft/site", `{"repo":"`+filepath.ToSlash(origin)+`"}`)
	if !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), `"branch":"main"`) {
		t.Fatalf("test: %s", rec.Body)
	}
	if rec := do("POST", "/api/craft/site", `{"repo":"`+filepath.ToSlash(filepath.Join(remotes, "nope.git"))+`"}`); !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Errorf("a missing repo passed: %s", rec.Body)
	}
	do("POST", "/api/craft/site", `{"repo":"`+filepath.ToSlash(origin)+`"}`)
	// step 3, preview then apply
	rec = do("POST", "/api/craft/site/map", `{"domain":"ml","host":"https://ml-notes.vercel.app/"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"changed":true`) || strings.Contains(rec.Body.String(), `"pushed"`) {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	if got := git(seed, "ls-remote", "origin", "main"); got == "" {
		t.Fatal("no remote")
	}
	rec = do("POST", "/api/craft/site/map", `{"domain":"ml","host":"ml-notes.vercel.app","apply":true}`)
	if !strings.Contains(rec.Body.String(), `"pushed":true`) {
		t.Fatalf("apply: %s", rec.Body)
	}
	git(seed, "pull", "-q", "origin", "main")
	b, _ := os.ReadFile(filepath.Join(seed, "vercel.json"))
	if !strings.Contains(string(b), `"source": "/ml/:path*"`) || strings.Index(string(b), "/ml/") > strings.Index(string(b), "/(.*)") {
		t.Errorf("pushed vercel.json:\n%s", b)
	}
	if rec := do("POST", "/api/craft/site/map", `{"domain":"ml","host":"ml-notes.vercel.app","apply":true}`); !strings.Contains(rec.Body.String(), `"changed":false`) {
		t.Errorf("mapped twice: %s", rec.Body)
	}
	// status, and the domain's own push
	dom := filepath.Join(root, "ml")
	dorigin := filepath.Join(remotes, "ml.git")
	os.MkdirAll(dorigin, 0o755)
	git(dorigin, "init", "-q", "--bare", "-b", "main")
	git(dom, "init", "-q", "-b", "main")
	git(dom, "remote", "add", "origin", dorigin)
	st := do("GET", "/api/craft/site/status?domain=ml&host=ml-notes.vercel.app", "").Body.String()
	if !strings.Contains(st, `"mapped":true`) || !strings.Contains(st, `"ahead":-1`) || strings.Contains(st, `"changes":0`) {
		t.Errorf("status before push: %s", st)
	}
	if rec := do("POST", "/api/craft/site/push", `{"domain":"ml"}`); !strings.Contains(rec.Body.String(), `"pushed":true`) {
		t.Fatalf("push: %s", rec.Body)
	}
	st = do("GET", "/api/craft/site/status?domain=ml&host=ml-notes.vercel.app", "").Body.String()
	if !strings.Contains(st, `"changes":0`) || !strings.Contains(st, `"ahead":0`) {
		t.Errorf("status after push: %s", st)
	}
	if rec := do("POST", "/api/craft/site/map", `{"domain":"ml","host":"not a host"}`); rec.Code != 400 {
		t.Errorf("bad host: %d", rec.Code)
	}
}
