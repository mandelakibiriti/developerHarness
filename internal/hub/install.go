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
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Install is a recipe: a package manager and a package. The command lines are
// built here from these few values, never taken from the browser.
type Install struct {
	Manager string `json:"manager"` // brew, npm, pipx or skill
	Package string `json:"package"` // for skill: owner/repo on GitHub
	Version string `json:"version,omitempty"`
}

var (
	pkgRE  = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	verRE  = regexp.MustCompile(`^[0-9][0-9A-Za-z.+-]*$`)
	repoRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	shaRE  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	idRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// steps is the list of commands the recipe runs, in order. id names the tool
// (and, for a skill, the skill inside the repository).
// agents (skill only) are the skills CLI names of the coding agents to
// install for; empty means Claude Code.
func (i Install) steps(id string, agents []string) ([][]string, error) {
	if i.Manager == "skill" {
		return i.skillSteps(id, agents)
	}
	if !pkgRE.MatchString(i.Package) {
		return nil, fmt.Errorf("package name %q is not allowed", i.Package)
	}
	if i.Version != "" && !verRE.MatchString(i.Version) {
		return nil, fmt.Errorf("version %q is not allowed", i.Version)
	}
	switch i.Manager {
	case "brew":
		return [][]string{{"brew", "install", i.Package}}, nil
	case "npm":
		if i.Version == "" {
			return nil, errors.New("npm recipes must pin a version")
		}
		return [][]string{{"npm", "install", "-g", i.Package + "@" + i.Version}}, nil
	case "pipx":
		if i.Version == "" {
			return nil, errors.New("pipx recipes must pin a version")
		}
		return [][]string{{"pipx", "install", i.Package + "==" + i.Version}}, nil
	}
	return nil, fmt.Errorf("package manager %q is not supported", i.Manager)
}

// SkillsCLI is the skills installer (github.com/vercel-labs/skills, MIT),
// pinned so a new release cannot change what runs.
const SkillsCLI = "skills@1.12.2"

// skillAgent maps a catalog id to the skills CLI's name for that agent
// (github.com/vercel-labs/skills, docs/agents.md).
var skillAgent = map[string]string{
	"claude": "claude-code", "codex": "codex", "opencode": "opencode", "gemini": "gemini-cli",
	"goose": "goose", "cursor": "cursor", "hermes": "hermes-agent",
}

var agentRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// skillAgents lists the coding agents installed (launchable) on this machine, in a fixed
// order, so one skill install reaches all of them. Claude Code when none is.
func skillAgents(tools []Tool, dirs []string) []string {
	var out []string
	for _, t := range tools {
		if a, ok := skillAgent[t.ID]; ok {
			if _, runs := find(t, dirs); runs { // files left behind do not count
				out = append(out, a)
			}
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return []string{"claude-code"}
	}
	return out
}

// skillSteps installs a skill with the skills CLI at one exact commit,
// user-wide, for each agent. Telemetry and its security-audit requests are off.
func (i Install) skillSteps(id string, agents []string) ([][]string, error) {
	if len(agents) == 0 {
		agents = []string{"claude-code"}
	}
	for _, a := range agents {
		if !agentRE.MatchString(a) {
			return nil, fmt.Errorf("agent name %q is not allowed", a)
		}
	}
	switch {
	case !idRE.MatchString(id):
		return nil, fmt.Errorf("skill name %q is not allowed", id)
	case !repoRE.MatchString(i.Package):
		return nil, fmt.Errorf("repository %q is not allowed", i.Package)
	case !shaRE.MatchString(i.Version):
		return nil, errors.New("a skill must be pinned to a full 40-character commit")
	}
	cmd := []string{"env", "DISABLE_TELEMETRY=1", "npx", "-y", SkillsCLI, "add", i.Package + "@" + i.Version, "--skill", id, "-g", "-a"}
	return [][]string{append(append(cmd, agents...), "-y")}, nil
}

// installCommand is the text the user approves (one command per line). The
// server runs exactly these commands, each as the file it found in dirs.
func installCommand(t Tool, dirs, agents []string) (text string, steps [][]string, blocked string) {
	if t.Install == nil {
		return "", nil, "no installer for this tool yet"
	}
	if runtime.GOOS == "windows" {
		return "", nil, "installs run on macOS and Linux only"
	}
	raw, err := t.Install.steps(t.ID, agents)
	if err != nil {
		return "", nil, err.Error()
	}
	lines := make([]string, len(raw))
	for n, step := range raw {
		lines[n] = strings.Join(step, " ")
	}
	text = strings.Join(lines, "\n")
	for _, step := range raw {
		abs := resolveBin(step[0], dirs) // run the very file that was found, not whatever PATH says
		if abs == "" {
			return text, nil, step[0] + " is not installed, so this cannot run here"
		}
		if step[0] == "env" { // env VAR=value cmd ...: cmd must be here too
			for _, a := range step[1:] {
				if !strings.Contains(a, "=") {
					if resolveBin(a, dirs) == "" {
						return text, nil, a + " is not installed, so this cannot run here"
					}
					break
				}
			}
		}
		steps = append(steps, append([]string{abs}, step[1:]...))
	}
	return text, steps, ""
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

func (in *installer) start(id, text string, steps [][]string) error {
	in.mu.Lock()
	if in.busy {
		in.mu.Unlock()
		return errBusy
	}
	in.busy = true
	job := &InstallJob{ID: id, State: "running", Command: text}
	in.jobs[id] = job
	in.mu.Unlock()
	go in.run(job, steps)
	return nil
}

func (in *installer) run(job *InstallJob, steps [][]string) {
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
	fmt.Fprintf(logf, "\n# %s\n", job.ID)

	ctx, cancel := context.WithTimeout(context.Background(), in.timeout)
	defer cancel()
	for _, argv := range steps {
		fmt.Fprintf(logf, "$ %s\n", strings.Join(argv, " "))
		if err := in.runStep(ctx, job, logf, argv); err != nil {
			if ctx.Err() != nil {
				err = fmt.Errorf("stopped after %s", in.timeout)
			}
			finish(err)
			return
		}
	}
	finish(nil)
}

func (in *installer) runStep(ctx context.Context, job *InstallJob, logf *os.File, argv []string) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "PATH="+strings.Join(in.dirs, string(filepath.ListSeparator)), "HOMEBREW_NO_AUTO_UPDATE=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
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
	return cmd.Wait()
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
