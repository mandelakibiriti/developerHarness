package hub

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Install is a recipe: a package manager and a package. The command line is
// built here from those two or three values, never taken from the browser.
type Install struct {
	Manager string `json:"manager"` // brew, npm or pipx
	Package string `json:"package"`
	Version string `json:"version,omitempty"` // required for npm and pipx
}

var (
	pkgRE = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	verRE = regexp.MustCompile(`^[0-9][0-9A-Za-z.+-]*$`)
)

// argv is the command the recipe runs, or an error if the recipe is not safe.
func (i Install) argv() ([]string, error) {
	if !pkgRE.MatchString(i.Package) {
		return nil, fmt.Errorf("package name %q is not allowed", i.Package)
	}
	if i.Version != "" && !verRE.MatchString(i.Version) {
		return nil, fmt.Errorf("version %q is not allowed", i.Version)
	}
	switch i.Manager {
	case "brew":
		return []string{"brew", "install", i.Package}, nil
	case "npm":
		if i.Version == "" {
			return nil, errors.New("npm recipes must pin a version")
		}
		return []string{"npm", "install", "-g", i.Package + "@" + i.Version}, nil
	case "pipx":
		if i.Version == "" {
			return nil, errors.New("pipx recipes must pin a version")
		}
		return []string{"pipx", "install", i.Package + "==" + i.Version}, nil
	}
	return nil, fmt.Errorf("package manager %q is not supported", i.Manager)
}

// installCommand is the text the user approves. The server runs exactly this.
func installCommand(t Tool, dirs []string) (text string, argv []string, blocked string) {
	if t.Install == nil {
		return "", nil, "no installer for this tool yet"
	}
	argv, err := t.Install.argv()
	if err != nil {
		return "", nil, err.Error()
	}
	text = strings.Join(argv, " ")
	// run the very file that was found, not whatever the process PATH says
	abs := resolveBin(argv[0], dirs)
	if abs == "" {
		return text, nil, argv[0] + " is not installed, so this cannot run here"
	}
	return text, append([]string{abs}, argv[1:]...), ""
}

// InstallJob is what the page polls.
type InstallJob struct {
	ID      string   `json:"id"`
	State   string   `json:"state"` // running, done, failed
	Command string   `json:"command"`
	Tail    []string `json:"tail,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// installer runs one install at a time and remembers the last result per tool.
type installer struct {
	logDir  string
	timeout time.Duration
	dirs    []string

	mu   sync.Mutex
	busy bool
	jobs map[string]*InstallJob
}

func newInstaller(logDir string, dirs []string) *installer {
	return &installer{logDir: logDir, timeout: 10 * time.Minute, dirs: dirs, jobs: map[string]*InstallJob{}}
}

var errBusy = errors.New("another install is still running")

func (in *installer) start(id, text string, argv []string) error {
	in.mu.Lock()
	if in.busy {
		in.mu.Unlock()
		return errBusy
	}
	in.busy = true
	job := &InstallJob{ID: id, State: "running", Command: text}
	in.jobs[id] = job
	in.mu.Unlock()
	go in.run(job, argv)
	return nil
}

func (in *installer) run(job *InstallJob, argv []string) {
	finish := func(err error) {
		in.mu.Lock()
		defer in.mu.Unlock()
		in.busy = false
		if err != nil {
			job.State, job.Error = "failed", err.Error()
		} else {
			job.State = "done"
		}
	}
	if err := os.MkdirAll(in.logDir, 0o700); err != nil {
		finish(err)
		return
	}
	logf, err := os.OpenFile(filepath.Join(in.logDir, "install-"+job.ID+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		finish(err)
		return
	}
	defer logf.Close()
	fmt.Fprintf(logf, "\n$ %s\n", job.Command)

	ctx, cancel := context.WithTimeout(context.Background(), in.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "PATH="+strings.Join(in.dirs, string(filepath.ListSeparator)), "HOMEBREW_NO_AUTO_UPDATE=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		finish(err)
		return
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		finish(err)
		return
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		line := sc.Text()
		fmt.Fprintln(logf, line)
		in.mu.Lock()
		job.Tail = append(job.Tail, line)
		if len(job.Tail) > 12 {
			job.Tail = job.Tail[len(job.Tail)-12:]
		}
		in.mu.Unlock()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		err = fmt.Errorf("stopped after %s", in.timeout)
	}
	finish(err)
}

func (in *installer) job(id string) (InstallJob, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	j, ok := in.jobs[id]
	if !ok {
		return InstallJob{}, false
	}
	c := *j
	c.Tail = append([]string(nil), j.Tail...)
	return c, true
}
