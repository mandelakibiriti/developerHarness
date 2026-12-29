package hub

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ApplyJob is one Update now: the steps of an update run in the background,
// with the end of their output for the page.
type ApplyJob struct {
	State   string    `json:"state"` // running, done, failed
	Output  string    `json:"output"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitempty"`
}

const applyOutputMax = 8 << 10

// recount asks each git checkout that was behind how far behind it is now,
// locally (no fetch), so a pull made outside the hub clears its update. It
// runs at most every few seconds unless forced.
func (s *updateStore) recount(force bool) {
	s.mu.Lock()
	if s.git == nil || (!force && time.Since(s.seen) < 5*time.Second) {
		s.mu.Unlock()
		return
	}
	s.seen = time.Now()
	var dirs []Update
	for _, u := range s.rep.Updates {
		if u.Dir != "" && u.newer() {
			dirs = append(dirs, u)
		}
	}
	s.mu.Unlock()
	if len(dirs) == 0 {
		return
	}
	changed := map[string]Update{}
	for _, u := range dirs {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		head, err := s.git(ctx, u.Dir, "rev-parse", "HEAD")
		if err == nil && short(head) != u.Pinned {
			n, err := s.git(ctx, u.Dir, "rev-list", "--count", "HEAD..@{u}")
			if err == nil {
				behind := 0
				fmt.Sscan(n, &behind)
				u.Pinned, u.Behind = short(head), behind
				if behind == 0 {
					u.Current, u.Command, u.Run, u.Review = true, "", nil, ""
				}
				changed[u.ID] = u
			}
		}
		cancel()
	}
	if len(changed) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rep.Available = 0
	for i, u := range s.rep.Updates {
		if c, ok := changed[u.ID]; ok {
			s.rep.Updates[i] = c
			if c.Current {
				delete(s.rep.Remind, u.ID)
			}
		}
		if s.rep.Updates[i].newer() {
			s.rep.Available++
		}
	}
	s.saveLocked()
}

var errNoUpdate = errors.New("no update to run for this tool: check for updates again")

// apply starts Update now for one tool: its steps run one after another in
// the background, in its checkout for a git checkout, and the page follows
// the output. One job per tool at a time.
func (s *updateStore) apply(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.jobs[id]; ok && j.State == "running" {
		return errChecking
	}
	var up *Update
	for i := range s.rep.Updates {
		if s.rep.Updates[i].ID == id && s.rep.Updates[i].newer() && len(s.rep.Updates[i].Run) > 0 {
			up = &s.rep.Updates[i]
		}
	}
	if up == nil {
		return errNoUpdate
	}
	u := *up
	s.jobs[id] = ApplyJob{State: "running", Started: time.Now().UTC()}
	go s.runJob(u)
	return nil
}

func (s *updateStore) runJob(u Update) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var out bytes.Buffer
	state := "done"
	for _, step := range u.Run {
		if len(step) == 0 {
			continue
		}
		fmt.Fprintf(&out, "$ %s\n", strings.Join(step, " "))
		cmd := exec.CommandContext(ctx, step[0], step[1:]...)
		cmd.Dir = u.Dir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "CI=1")
		cmd.Stdout, cmd.Stderr = &out, &out
		s.progress(u.ID, out.String())
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(&out, "\n✗ %v\n", err)
			state = "failed"
			break
		}
	}
	if state == "done" {
		out.WriteString("\n✓ updated")
		if u.Dir != "" {
			out.WriteString(": restart it (Stop, then Launch) to run the new version")
		}
	}
	if state == "done" && u.Dir != "" {
		// recount before saying done, so whoever sees "done" sees the
		// checkout current too (git is slow enough on Windows to tell)
		s.recount(true)
	}
	s.mu.Lock()
	j := s.jobs[u.ID]
	j.State, j.Output, j.Ended = state, tail(out.String()), time.Now().UTC()
	s.jobs[u.ID] = j
	if state == "done" {
		delete(s.rep.Remind, u.ID)
		if u.Dir == "" { // a checkout is recounted below instead
			for i := range s.rep.Updates {
				if s.rep.Updates[i].ID == u.ID {
					x := &s.rep.Updates[i]
					x.Pinned, x.Current, x.Command, x.Run, x.Behind = x.Latest, true, "", nil, 0
				}
			}
			s.rep.Available = 0
			for _, x := range s.rep.Updates {
				if x.newer() {
					s.rep.Available++
				}
			}
		}
		s.saveLocked()
	}
	s.mu.Unlock()
}

func (s *updateStore) progress(id, out string) {
	s.mu.Lock()
	j := s.jobs[id]
	j.Output = tail(out)
	s.jobs[id] = j
	s.mu.Unlock()
}

func tail(s string) string {
	if len(s) > applyOutputMax {
		return "…" + s[len(s)-applyOutputMax:]
	}
	return s
}

// remind sets (or, with clear, drops) a reminder for one tool's update: it
// shows when the harness next starts, and goes once the tool is updated.
func (s *updateStore) remind(id string, clear bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for _, u := range s.rep.Updates {
		found = found || u.ID == id
	}
	if !found {
		return errNoUpdate
	}
	if clear {
		delete(s.rep.Remind, id)
	} else {
		if s.rep.Remind == nil {
			s.rep.Remind = map[string]time.Time{}
		}
		s.rep.Remind[id] = time.Now().UTC()
	}
	s.saveLocked()
	return nil
}
