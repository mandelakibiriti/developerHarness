package hub

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// a checkout one commit behind its remote, with what the check found
func behindCheckout(t *testing.T) (work, other string) {
	root := t.TempDir()
	origin, work, other := filepath.Join(root, "origin.git"), filepath.Join(root, "work"), filepath.Join(root, "other")
	os.MkdirAll(origin, 0o755)
	gitT(t, origin, "init", "--bare", "-b", "main")
	gitT(t, root, "clone", "-q", origin, work)
	os.WriteFile(filepath.Join(work, "a"), []byte("1"), 0o644)
	gitT(t, work, "add", "a")
	gitT(t, work, "commit", "-qm", "one")
	gitT(t, work, "push", "-q", "origin", "HEAD:main")
	gitT(t, work, "branch", "-q", "--set-upstream-to=origin/main")
	gitT(t, root, "clone", "-q", origin, other)
	os.WriteFile(filepath.Join(other, "b"), []byte("2"), 0o644)
	gitT(t, other, "add", "b")
	gitT(t, other, "commit", "-qm", "two")
	gitT(t, other, "push", "-q", "origin", "HEAD:main")
	return work, other
}

func TestUpdateNowPullsACheckoutAndAManualPullClearsIt(t *testing.T) {
	work, _ := behindCheckout(t)
	u := defaultUpstream()
	check := func(ctx context.Context, _ []Tool) []Update { return []Update{u.checkout(ctx, "tt", work)} }
	s := newUpdateStore(t.TempDir(), check)
	rep, _ := s.run(context.Background(), nil)
	if rep.Available != 1 || rep.Updates[0].Behind != 1 || len(rep.Updates[0].Run) != 1 {
		t.Fatalf("check: %+v", rep)
	}

	// Update now: git pull in the background, then the update is gone
	if err := s.apply("tt"); err != nil {
		t.Fatal(err)
	}
	var j ApplyJob
	for i := 0; i < 100; i++ {
		if j = s.report().Jobs["tt"]; j.State != "running" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if j.State != "done" {
		t.Fatalf("job: %+v", j)
	}
	if r := s.report(); r.Available != 0 || !r.Updates[0].Current {
		t.Errorf("after Update now: %+v", r.Updates)
	}
	if err := s.apply("tt"); err == nil {
		t.Error("nothing left to update, but apply started")
	}
}

func TestAPullMadeElsewhereClearsTheUpdate(t *testing.T) {
	work, _ := behindCheckout(t)
	u := defaultUpstream()
	s := newUpdateStore(t.TempDir(), func(ctx context.Context, _ []Tool) []Update { return []Update{u.checkout(ctx, "tt", work)} })
	s.run(context.Background(), nil)
	gitT(t, work, "pull", "-q", "--ff-only") // you, in a terminal
	s.seen = time.Time{}
	if r := s.report(); r.Available != 0 || !r.Updates[0].Current || r.Updates[0].Command != "" {
		t.Errorf("a pulled checkout still shows an update: %+v", r.Updates)
	}
}

func TestRemindMeLaterShowsOnTheNextStart(t *testing.T) {
	dir := t.TempDir()
	check := func(context.Context, []Tool) []Update {
		return []Update{{ID: "x", Pinned: "1", Latest: "2", Command: "npm i -g x@2"}}
	}
	s := newUpdateStore(dir, check)
	s.run(context.Background(), nil)
	if err := s.remind("x", false); err != nil {
		t.Fatal(err)
	}
	if r := s.report(); len(r.Reminders) != 0 || r.Remind["x"].IsZero() {
		t.Errorf("due in the same run: %+v", r)
	}
	time.Sleep(10 * time.Millisecond)
	next := newUpdateStore(dir, check) // the harness starts again
	if r := next.report(); len(r.Reminders) != 1 || r.Reminders[0] != "x" {
		t.Errorf("not reminded on the next start: %+v", r.Reminders)
	}
	next.run(context.Background(), nil) // a new check keeps it
	if r := next.report(); len(r.Reminders) != 1 {
		t.Errorf("a new check dropped the reminder")
	}
	next.remind("x", true)
	if r := next.report(); len(r.Reminders) != 0 {
		t.Errorf("dismissed, still due")
	}
}
