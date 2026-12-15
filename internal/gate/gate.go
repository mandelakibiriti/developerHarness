// Package gate runs a check itself and remembers the verdict per git tree, so an
// unchanged tree is never re-tested and an agent cannot just claim a pass.
//
// A verdict is three-valued: pass and fail are facts about the code; unknown means
// the check could not say (no such command, killed, timed out). Unknown is never
// green and never cached.
package gate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/proc"
)

type Verdict string

const (
	Pass    Verdict = "pass"
	Fail    Verdict = "fail"
	Unknown Verdict = "unknown"
)

// TreeHash fingerprints the files a verdict depends on, as they are now: tracked,
// modified and untracked-but-not-ignored, without touching the real index. inputs
// are git globs relative to dir; none means every file. .harness/ is left out,
// because the event log changes with every gate record.
func TreeHash(dir string, inputs ...string) (string, error) {
	idx, err := os.CreateTemp("", "harness-index-*")
	if err != nil {
		return "", err
	}
	idx.Close()
	defer os.Remove(idx.Name())
	os.Remove(idx.Name()) // git wants to create it
	git := func(args ...string) (string, error) {
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_INDEX_FILE="+idx.Name())
		out, err := c.Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := git("rev-parse", "--show-toplevel"); err != nil {
		return "", errors.New("not a git repository: cannot key a gate to a tree")
	}
	if _, err := git("add", "-A"); err != nil {
		return "", fmt.Errorf("git add: %w", err)
	}
	// not an exclude pathspec on add: git refuses one that .gitignore already covers
	if _, err := git("rm", "-r", "-q", "--cached", "--ignore-unmatch", ".harness"); err != nil {
		return "", fmt.Errorf("git rm: %w", err)
	}
	if len(inputs) == 0 {
		h, err := git("write-tree")
		if err != nil {
			return "", fmt.Errorf("git write-tree: %w", err)
		}
		return h, nil
	}
	args := []string{"ls-files", "-s", "--"}
	for _, in := range inputs {
		args = append(args, ":(glob)"+in)
	}
	files, err := git(args...)
	if err != nil {
		return "", fmt.Errorf("git ls-files: %w", err)
	}
	if files == "" {
		return "", fmt.Errorf("inputs %s match no file", strings.Join(inputs, ", "))
	}
	sum := sha256.Sum256([]byte(files))
	return hex.EncodeToString(sum[:20]), nil
}

// Key identifies what d would say about the tree: the fingerprint of its inputs,
// its definition, and the toolchain it runs on. Any of them changing is how a
// remembered verdict expires. An error means "do not remember", not "do not run".
func Key(root string, d Def) (string, error) {
	if !d.Cache {
		return "", errors.New("cache: false")
	}
	tree, err := TreeHash(root, d.Inputs...)
	if err != nil {
		return "", err
	}
	tool := ""
	if d.Toolchain != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r := Run(ctx, root, []string{"sh", "-c", d.Toolchain})
		if r.Verdict != Pass {
			return "", fmt.Errorf("toolchain %q did not run", d.Toolchain)
		}
		tool = r.Output
	}
	sum := sha256.Sum256([]byte(d.Sum() + "\x00" + tool))
	return tree + ":" + d.ID + ":" + hex.EncodeToString(sum[:8]), nil
}

// Lookup returns the latest definite verdict recorded for key. Unknown records are skipped.
func Lookup(log []events.Event, key string) (Verdict, bool) {
	for i := len(log) - 1; i >= 0; i-- {
		d := log[i].Data
		if log[i].Ev != "gate" || d["key"] != key {
			continue
		}
		if r, _ := d["result"].(string); r == string(Pass) || r == string(Fail) {
			return Verdict(r), true
		}
	}
	return "", false
}

// Result is one execution.
type Result struct {
	Verdict  Verdict
	ExitCode int
	Output   string
	Err      string
}

// Run executes argv in dir. Exit 0 is pass and 1..125 is fail; 126/127 (cannot
// execute, not found), death by signal, a start failure and a cancelled context
// are unknown.
func Run(ctx context.Context, dir string, argv []string) Result {
	if len(argv) == 0 {
		return Result{Verdict: Unknown, Err: "no command"}
	}
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Dir = dir
	proc.Group(c) // a timeout must stop what the shell started, not just the shell
	c.Cancel = func() error { return proc.Kill(c.Process.Pid) }
	c.WaitDelay = 2 * time.Second
	out, err := c.CombinedOutput()
	r := Result{Output: string(out)}
	var ee *exec.ExitError
	switch {
	case err == nil:
		r.Verdict = Pass
	case ctx.Err() != nil:
		r.Verdict, r.Err = Unknown, "gate timed out or was cancelled"
	case errors.As(err, &ee):
		r.ExitCode = ee.ExitCode()
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			r.Verdict, r.Err = Unknown, "killed by signal "+ws.Signal().String()
		} else if r.ExitCode >= 126 {
			r.Verdict, r.Err = Unknown, fmt.Sprintf("exit %d: command could not run", r.ExitCode)
		} else {
			r.Verdict = Fail
		}
	default:
		r.Verdict, r.Err = Unknown, err.Error()
	}
	return r
}

// LogPath is where a gate's full output is kept, so the agent sees a summary.
func LogPath(root, key string) string {
	return filepath.Join(root, ".harness", "gates", strings.ReplaceAll(key, ":", "_")+".log")
}
