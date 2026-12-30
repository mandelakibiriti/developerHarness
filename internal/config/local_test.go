package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeLocalCfg(t *testing.T, dir, extra string) string {
	t.Helper()
	p := filepath.Join(dir, "harness.json")
	body := `{"$schema":"harness@1","tools":[]` + extra + `}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The local remotes file is per project folder, private to the user, and wins over harness.json,
// which is never written to.
func TestLocalRemotesOverlayHarnessJSON(t *testing.T) {
	t.Setenv("HARNESS_LOCAL_CONFIG", filepath.Join(t.TempDir(), "remotes.json"))
	a, b := t.TempDir(), t.TempDir()
	pa := writeLocalCfg(t, a, `,"store":{"url":"https://public.example","project":"shared"}`)
	pb := writeLocalCfg(t, b, ``)
	before, _ := os.ReadFile(pa)

	c, err := Load(pa)
	if err != nil {
		t.Fatal(err)
	}
	if c.Store.URL != "https://public.example" || c.Store.Source != "harness.json" {
		t.Fatalf("without a local file harness.json's store is used: %+v %v", c.Store, err)
	}
	if err := SaveLocal(pa, LocalProject{Store: &Remote{URL: "https://private.example", Project: "mine", Token: "s3cret"},
		Planner: &Remote{URL: "https://planner.example", Project: "laptop", Token: "hsu_x"}}); err != nil {
		t.Fatal(err)
	}
	c, err = Load(pa)
	if err != nil || c.Store.URL != "https://private.example" || c.Store.Project != "mine" || c.Store.Token != "s3cret" || c.Store.Source != "local" {
		t.Fatalf("the local store wins: %+v %v", c.Store, err)
	}
	if c.Planner == nil || c.Planner.Token != "hsu_x" {
		t.Fatalf("the local planner is added: %+v", c.Planner)
	}
	if after, _ := os.ReadFile(pa); string(after) != string(before) {
		t.Fatal("harness.json was changed")
	}
	if c, _ := Load(pb); c.Store != nil || c.Planner != nil {
		t.Fatal("another project folder does not get these remotes")
	}
	fi, err := os.Stat(LocalPath())
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("the local file is only the user's: %v %v", fi.Mode(), err)
	}
	// found from a relative path too
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(a)
	if c, _ := Load("harness.json"); c.Store == nil || c.Store.Source != "local" {
		t.Fatal("a relative harness.json path finds the same project")
	}
	if err := SaveLocal(pa, LocalProject{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(LocalPath()); strings.Contains(string(b), "s3cret") {
		t.Fatal("an emptied project is removed with its token")
	}
}

func TestSaveLocalRejectsBadRemotes(t *testing.T) {
	t.Setenv("HARNESS_LOCAL_CONFIG", filepath.Join(t.TempDir(), "remotes.json"))
	p := writeLocalCfg(t, t.TempDir(), ``)
	for _, r := range []Remote{
		{URL: "http://store.example", Project: "x"}, // the token would go in the clear
		{URL: "https://store.example", Project: ""},
		{URL: "https://store.example", Project: "a/b"},
		{URL: "https://store.example", Project: "x", Token: "hsu_planner"}, // a planner token
		{URL: "https://store.example", Project: "x", Token: "hs1_" + "ab"}, // the secret
	} {
		if err := SaveLocal(p, LocalProject{Store: &r}); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
}

func TestMissingConfigSaysWhatToDo(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "harness.json")); err == nil || !strings.Contains(err.Error(), "harness init") {
		t.Fatalf("no file: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "harness.example.json"), []byte("{}"), 0o644)
	if _, err := Load(filepath.Join(dir, "harness.json")); err == nil || !strings.Contains(err.Error(), "cp harness.example.json harness.json") {
		t.Fatalf("a clone of the harness: %v", err)
	}
}

func TestStoreURLFromTheEnvironment(t *testing.T) {
	t.Setenv("HARNESS_LOCAL_CONFIG", filepath.Join(t.TempDir(), "remotes.json"))
	p := writeLocalCfg(t, t.TempDir(), `,"store":{"url":"https://prod.example","project":"mine"}`)
	t.Setenv("HARNESS_STORE_URL", "https://preview.example")
	c, err := Load(p)
	if err != nil || c.Store.URL != "https://preview.example" || c.Store.Project != "mine" {
		t.Fatalf("%+v %v", c.Store, err)
	}
	t.Setenv("HARNESS_STORE_URL", "http://preview.example")
	if _, err := Load(p); err == nil {
		t.Fatal("plain http to another host is refused")
	}
}
