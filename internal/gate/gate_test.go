package gate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/devex/harness/internal/events"
)

func repo(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	for _, c := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		if out, err := exec.Command("git", append([]string{"-C", d}, c...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("one"), 0o644)
	return d
}

func TestTreeHashTracksContentNotTime(t *testing.T) {
	d := repo(t)
	h1, err := TreeHash(d)
	if err != nil || h1 == "" {
		t.Fatalf("hash: %q %v", h1, err)
	}
	os.Chtimes(filepath.Join(d, "a.txt"), time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	if h2, _ := TreeHash(d); h2 != h1 {
		t.Fatal("touching a file changed the hash")
	}
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("two"), 0o644)
	if h3, _ := TreeHash(d); h3 == h1 {
		t.Fatal("editing a file did not change the hash")
	}
	h4, _ := TreeHash(d)
	os.WriteFile(filepath.Join(d, "new.go"), []byte("x"), 0o644) // untracked files count
	if h5, _ := TreeHash(d); h5 == h4 {
		t.Fatal("an untracked file did not change the hash")
	}
}

func TestTreeHashIgnoresHarnessState(t *testing.T) {
	d := repo(t)
	h1, _ := TreeHash(d)
	os.MkdirAll(filepath.Join(d, ".harness"), 0o755)
	os.WriteFile(filepath.Join(d, ".harness", "events.jsonl"), []byte("{}"), 0o644)
	if h2, _ := TreeHash(d); h2 != h1 {
		t.Fatal("the event log is part of the tree hash, so every gate record would bust its own cache")
	}
}

func TestTreeHashNeedsGit(t *testing.T) {
	if h, err := TreeHash(t.TempDir()); err == nil || h != "" {
		t.Fatalf("a non-repo must not get a hash: %q %v", h, err)
	}
}

func TestVerdicts(t *testing.T) {
	d := t.TempDir()
	cases := []struct {
		argv []string
		want Verdict
	}{
		{[]string{"true"}, Pass},
		{[]string{"sh", "-c", "exit 1"}, Fail},
		{[]string{"sh", "-c", "exit 3"}, Fail},
		{[]string{"no-such-binary-xyz"}, Unknown},
		{[]string{"sh", "-c", "exit 127"}, Unknown},
		{[]string{"sh", "-c", "kill -9 $$"}, Unknown},
	}
	for _, c := range cases {
		if r := Run(context.Background(), d, c.argv); r.Verdict != c.want {
			t.Errorf("%v: %s, want %s (%s)", c.argv, r.Verdict, c.want, r.Err)
		}
	}
}

func TestTimeoutIsUnknownNotFail(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if r := Run(ctx, t.TempDir(), []string{"sleep", "5"}); r.Verdict != Unknown {
		t.Fatalf("a timed-out gate says nothing about the code: %s", r.Verdict)
	}
}

func ev(key, verdict string) events.Event {
	return events.Event{Ev: "gate", Data: map[string]any{"key": key, "result": verdict}}
}

func TestLookupReusesOnlyDefiniteVerdicts(t *testing.T) {
	log := []events.Event{ev("k1", "pass"), ev("k2", "unknown"), ev("k3", "fail"), ev("k3", "unknown")}
	if v, ok := Lookup(log, "k1"); !ok || v != Pass {
		t.Fatal("k1 pass should hit")
	}
	if _, ok := Lookup(log, "k2"); ok {
		t.Fatal("an unknown verdict must never be served from cache")
	}
	if v, ok := Lookup(log, "k3"); !ok || v != Fail {
		t.Fatal("a later unknown must not hide an earlier definite verdict for the same key")
	}
	if _, ok := Lookup(log, "other"); ok {
		t.Fatal("hit for an unseen key")
	}
}

func TestKeyExpiresOnInputsDefinitionAndToolchain(t *testing.T) {
	d := repo(t)
	def := Def{ID: "go-test", Command: "go test ./...", Inputs: []string{"**/*.go"}, Toolchain: "cat .harness/tool", Cache: true}
	os.MkdirAll(filepath.Join(d, ".harness"), 0o755)
	write := func(rel, s string) { os.WriteFile(filepath.Join(d, rel), []byte(s), 0o644) }
	write(".harness/tool", "go1")
	write("a.go", "package a")
	key := func(x Def) string {
		k, err := Key(d, x)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	base := key(def)
	write("README.md", "unrelated")
	if key(def) != base {
		t.Error("a file outside inputs expired the verdict")
	}
	weaker := def
	weaker.Command = "go test -run XXX ./..."
	if key(weaker) == base {
		t.Error("key ignores the command")
	}
	write(".harness/tool", "go2")
	if key(def) == base {
		t.Error("key ignores the toolchain")
	}
	write(".harness/tool", "go1")
	write("a.go", "package b")
	if key(def) == base {
		t.Error("key ignores an input file")
	}
}

func TestKeyIsRefusedWhenItWouldBeMeaningless(t *testing.T) {
	d := repo(t)
	for name, def := range map[string]Def{
		"uncacheable":     {ID: "x", Command: "true"},
		"no input match":  {ID: "x", Command: "true", Cache: true, Inputs: []string{"**/*.zig"}},
		"toolchain fails": {ID: "x", Command: "true", Cache: true, Toolchain: "no-such-cmd-xyz"},
	} {
		if k, err := Key(d, def); err == nil {
			t.Errorf("%s: got key %s", name, k)
		}
	}
}

func TestTimeoutKillsWhatTheShellStarted(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	r := Run(ctx, t.TempDir(), []string{"sh", "-c", "sleep 20; true"})
	if r.Verdict != Unknown || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("%s after %s", r.Verdict, time.Since(start))
	}
}

func TestTreeHashWorksWhenHarnessStateIsGitignored(t *testing.T) {
	d := repo(t)
	os.WriteFile(filepath.Join(d, ".gitignore"), []byte(".harness/\n"), 0o644)
	os.MkdirAll(filepath.Join(d, ".harness"), 0o755)
	os.WriteFile(filepath.Join(d, ".harness", "events.jsonl"), []byte("{}"), 0o644)
	h1, err := TreeHash(d)
	if err != nil || h1 == "" {
		t.Fatalf("init writes this .gitignore, so this must work: %v", err)
	}
	os.WriteFile(filepath.Join(d, ".harness", "events.jsonl"), []byte("{}{}"), 0o644)
	if h2, _ := TreeHash(d); h2 != h1 {
		t.Fatal("event log changed the hash")
	}
}
