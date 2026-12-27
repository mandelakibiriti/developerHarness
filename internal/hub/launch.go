package hub

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/supervisor"
)

// launcher starts the tools the registry says can be started and stops only
// the ones it started itself. The browser sends an id and nothing else, so it
// cannot choose what runs.
type launcher struct {
	upd    *updateStore // the last update check
	logDir string
	open   string // macOS "open"; replaced in tests
	token  string
	root   func() string // the open project's folder, for editors; may be nil
	inst   *installer
	scout  *scout // proposes, checks and adds skills

	mu      sync.Mutex
	procs   map[string]*supervisor.Process
	started map[string]bool
	since   map[string]time.Time // when the hub started each tool
}

func newLauncher(logDir string) *launcher {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // no randomness: refuse to run rather than use a guessable token
	}
	return &launcher{logDir: logDir, open: "open", token: hex.EncodeToString(b), inst: newInstaller(logDir, installDirs()), scout: newScout(),
		upd:   newUpdateStore(logDir, Updates),
		procs: map[string]*supervisor.Process{}, started: map[string]bool{}, since: map[string]time.Time{}}
}

func defaultLogDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "harness", "hub-logs")
}

var defaultLauncher = newLauncher(defaultLogDir())

// StopAll ends every process the hub started that is still running. Programs
// that were already running are never touched.
func StopAll() { defaultLauncher.stopAll() }

func (l *launcher) tokenOK(got string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(l.token)) == 1
}

// startable: a service with its own start command, or an installed app.
func startable(t Tool) bool {
	if len(t.Start) > 0 {
		return true
	}
	for _, a := range t.Detect.Apps {
		if appBundle(a) {
			return true
		}
	}
	return false
}

// canStart and canStop tell the page which buttons to offer.
func (l *launcher) canStart(t Tool, state string) bool {
	return state == Ready && startable(t)
}

func (l *launcher) canStop(t Tool, state string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return (state == Running || state == Starting) && l.started[t.ID]
}

// starting reports a tool that is on its way up but whose page does not
// answer yet, and for how long the hub has waited (0 when the hub did not
// start it). Two cases: the hub started it and its process is alive, or a
// slow tool's processes (BootSecs, matched by Process) run while Health is silent. A slow
// service (DeerFlow takes minutes) then shows a loader, not Launch.
func (l *launcher) starting(t Tool, st ToolStatus) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t.Health == "" || st.answering {
		return false, 0
	}
	p := l.procs[t.ID]
	mine := p != nil && p.Running()
	// started elsewhere: only a tool known to boot slowly, so an app whose
	// server is simply off is not shown as starting for ever
	if !mine && (st.State != Running || t.BootSecs == 0) {
		return false, 0
	}
	secs := 0
	if at, ok := l.since[t.ID]; ok && mine {
		secs = int(time.Since(at).Seconds())
	}
	return true, secs
}

var (
	errCannotStart = errors.New("this tool cannot be started from the hub")
	errNotMine     = errors.New("the hub did not start this tool, so it will not stop it")
	errStarting    = errors.New("it is still starting: give it a minute")
)

func (l *launcher) start(t Tool) error {
	if !startable(t) {
		return errCannotStart
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if p := l.procs[t.ID]; p != nil && p.Running() {
		return errStarting // a second copy would fight over its ports
	}
	if len(t.Start) > 0 {
		p, err := supervisor.Start(config.Tool{ID: t.ID, Command: t.Start, Cwd: t.Cwd, Stop: t.Stop}, l.logDir)
		if err != nil {
			return err
		}
		l.procs[t.ID] = p
		l.since[t.ID] = time.Now()
	} else {
		for _, a := range t.Detect.Apps {
			if path := appBundlePath(a); path != "" {
				args := []string{path}
				if t.OpenProject && l.root != nil && l.root() != "" {
					args = []string{"-a", path, l.root()}
				}
				if err := exec.Command(l.open, args...).Run(); err != nil {
					return fmt.Errorf("open %s: %w", a, err)
				}
				break
			}
		}
	}
	l.started[t.ID] = true
	return nil
}

func (l *launcher) stop(t Tool) error {
	l.mu.Lock()
	p, mine := l.procs[t.ID], l.started[t.ID]
	l.mu.Unlock()
	if !mine || p == nil {
		return errNotMine
	}
	var errs []error
	if p.Running() {
		if err := p.Stop(5 * time.Second); err != nil {
			errs = append(errs, err)
		}
	}
	if err := p.RunStop(30 * time.Second); err != nil {
		errs = append(errs, err)
	}
	l.mu.Lock()
	delete(l.procs, t.ID)
	delete(l.started, t.ID)
	l.mu.Unlock()
	return errors.Join(errs...)
}

func (l *launcher) stopAll() {
	l.mu.Lock()
	procs := l.procs
	l.procs, l.started = map[string]*supervisor.Process{}, map[string]bool{}
	l.mu.Unlock()
	for _, p := range procs {
		if p.Running() {
			_ = p.Stop(3 * time.Second) // exiting either way
		}
	}
}
