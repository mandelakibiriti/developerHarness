package hub

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// UpdateReport is the last update check, kept on disk so a restart does not
// lose it and the weekly check knows when it last ran.
type UpdateReport struct {
	CheckedAt time.Time `json:"checked_at"`
	Updates   []Update  `json:"updates"`
	Available int       `json:"available"` // how many have a newer version
	Running   bool      `json:"running"`
	Error     string    `json:"error,omitempty"`
	// Remind holds when you pressed Remind me later, per tool; Reminders are
	// the ones due now: set before this harness started, still not updated.
	Remind    map[string]time.Time `json:"remind,omitempty"`
	Reminders []string             `json:"reminders,omitempty"`
	// Jobs are this run's Update now jobs, by tool (not saved).
	Jobs map[string]ApplyJob `json:"jobs,omitempty"`
}

// Weekly is how old the last check may get before the hub checks again.
const Weekly = 7 * 24 * time.Hour

type checkFunc func(ctx context.Context, tools []Tool) []Update

type updateStore struct {
	mu    sync.Mutex
	path  string
	check checkFunc
	rep   UpdateReport
	once  sync.Once
	// started is when this harness started: a reminder set before it is due.
	started time.Time
	git     func(ctx context.Context, dir string, args ...string) (string, error)
	jobs    map[string]ApplyJob
	seen    time.Time // last local recount of the checkouts
	// local is what this machine has now of a skill, npm package or brew
	// formula that had an update (the commit or version), "" if unknown.
	local    func(ctx context.Context, u Update) string
	seenSlow time.Time // last recount of those; npm and brew are slow
}

// localNow is installedNow; tests replace it so they never ask this Mac.
var localNow = installedNow

// installedNow asks the skills lock file, npm or Homebrew.
func installedNow(ctx context.Context, u Update) string {
	switch {
	case u.What == "skill commit":
		return short(defaultUpstream().installedSkillAny(u.ID))
	case u.What == "npm version" && u.Package != "":
		return npmGlobal(ctx, u.Package)
	case u.What == "Homebrew" && u.Package != "":
		return brewLocal(ctx, u.Package)
	}
	return ""
}

func newUpdateStore(dir string, check checkFunc) *updateStore {
	s := &updateStore{path: filepath.Join(dir, "updates.json"), check: check, started: time.Now(), git: runGit, local: localNow, jobs: map[string]ApplyJob{}}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.rep) // a broken file means: never checked
	}
	s.rep.Running = false
	return s
}

func (s *updateStore) report() UpdateReport {
	s.recount(false)
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.rep
	r.Updates = append([]Update(nil), s.rep.Updates...)
	r.Jobs = map[string]ApplyJob{}
	for k, v := range s.jobs {
		r.Jobs[k] = v
	}
	r.Reminders = nil
	for _, u := range r.Updates {
		if at, ok := r.Remind[u.ID]; ok && u.newer() && at.Before(s.started) {
			r.Reminders = append(r.Reminders, u.ID)
		}
	}
	sort.Strings(r.Reminders)
	return r
}

// byID returns the update for each tool that has a newer version.
func (s *updateStore) byID() map[string]Update {
	out := map[string]Update{}
	for _, u := range s.report().Updates {
		if u.newer() {
			out[u.ID] = u
		}
	}
	return out
}

var errChecking = errors.New("an update check is already running")

// run checks now. Only one check runs at a time.
func (s *updateStore) run(ctx context.Context, tools []Tool) (UpdateReport, error) {
	s.mu.Lock()
	if s.rep.Running {
		s.mu.Unlock()
		return s.report(), errChecking
	}
	s.rep.Running = true
	s.mu.Unlock()

	list := s.check(ctx, tools)
	rep := UpdateReport{CheckedAt: time.Now().UTC(), Updates: list}
	s.mu.Lock()
	rep.Remind = s.rep.Remind // a new check keeps the reminders
	s.mu.Unlock()
	for _, u := range list {
		if u.newer() {
			rep.Available++
		}
	}
	if err := ctx.Err(); err != nil {
		rep.Error = err.Error()
	}
	s.mu.Lock()
	s.rep = rep
	s.saveLocked()
	s.mu.Unlock()
	return s.report(), nil
}

// saveLocked writes the report; the caller holds s.mu.
func (s *updateStore) saveLocked() {
	r := s.rep
	r.Jobs, r.Reminders = nil, nil
	if b, err := json.MarshalIndent(r, "", "  "); err == nil {
		if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err == nil {
			_ = os.WriteFile(s.path, b, 0o600) // the report still answers from memory
		}
	}
}

// due says whether the last check is older than a week (or never ran), or
// was made by an older harness that did not record what a recount needs: a
// checkout's folder, a package's name. Such updates would never clear.
func (s *updateStore) due(now time.Time) bool {
	r := s.report()
	if r.Running {
		return false
	}
	for _, u := range r.Updates {
		if u.newer() && ((u.What == "git checkout" && u.Dir == "") || ((u.What == "npm version" || u.What == "Homebrew") && u.Package == "") || u.ID == "skills-cli") {
			return true
		}
	}
	return now.Sub(r.CheckedAt) >= Weekly
}

// weekly checks once a week for as long as the process runs: at start if the
// last check is a week old, then whenever it becomes so. tools is re-read
// each time so registry edits count.
func (s *updateStore) weekly(tools func() []Tool) {
	s.once.Do(func() {
		go func() {
			for {
				if s.due(time.Now()) {
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
					_, _ = s.run(ctx, tools())
					cancel()
				}
				time.Sleep(6 * time.Hour)
			}
		}()
	})
}

// newer: upstream has a version the pin (or the installed tool) does not.
func (u Update) newer() bool { return !u.Current && !u.Info && u.Latest != "" && u.Latest != u.Pinned }
