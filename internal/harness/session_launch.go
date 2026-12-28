package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devex/harness/internal/llm"
)

// What a new session runs with. A source is a coding agent on its own
// sign-in (Claude Code, OpenCode, ...), an API key saved in Settings, or a
// model server running on this machine. Keys and local models run in Claude
// Code when the key is Anthropic's, otherwise in OpenCode, which is given the
// endpoint as an OpenAI-compatible provider.

type sessionSource struct {
	ID        string `json:"id"`   // claude, opencode, key:<provider>, local:<server>
	Kind      string `json:"kind"` // agent, key or local
	Label     string `json:"label"`
	Agent     string `json:"agent"` // the agent that runs it
	AgentName string `json:"agent_name"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"` // why it is not available
	Hint      string `json:"hint,omitempty"`
	Tokens    bool   `json:"tokens"` // reports tokens to the harness
}

type modelOption struct {
	ID    string `json:"id"` // "" runs the agent's own default
	Label string `json:"label"`
}

// providerKey is a provider with a key saved in Settings. Key never reaches the page.
type providerKey struct {
	ID, Label, BaseURL, Key, Model string
	Catalog                        []string
}

// localServer is an OpenAI-compatible model server on this machine.
type localServer struct {
	ID, Label, BaseURL string
}

var localServers = []localServer{
	{ID: "ollama", Label: "Ollama", BaseURL: "http://127.0.0.1:11434/v1"},
	{ID: "lmstudio", Label: "LM Studio", BaseURL: "http://127.0.0.1:1234/v1"},
	{ID: "llamacpp", Label: "llama.cpp server", BaseURL: "http://127.0.0.1:8080/v1"},
	{ID: "magnitude", Label: "Magnitude", BaseURL: "http://127.0.0.1:10100/inference/v1"},
}

// claudeModels are Claude Code's aliases for the latest models.
var claudeModels = []modelOption{
	{ID: "", Label: "Default (Claude Code's setting)"},
	{ID: "fable", Label: "Fable (latest)"},
	{ID: "opus", Label: "Opus (latest)"},
	{ID: "sonnet", Label: "Sonnet (latest)"},
	{ID: "haiku", Label: "Haiku (latest)"},
}

// launchSpec is what session-exec runs: the agent and its extra environment.
type launchSpec struct {
	Argv []string `json:"argv"`
	Env  []string `json:"env"`
}

var modelRE = regexp.MustCompile(`^[A-Za-z0-9._:/@#+][A-Za-z0-9._:/@#+-]{0,199}$`)

func (s *sessionStore) agentInstalled(id string) (sessionAgent, string, bool) {
	a, ok := agentByID(id)
	if !ok {
		return a, "", false
	}
	bin := s.lookPath(a.Bin)
	return a, bin, bin != ""
}

// runnerFor picks the agent that runs a key or a local model.
func (s *sessionStore) runnerFor(provider string) (sessionAgent, bool) {
	if provider == "claude" {
		if a, _, ok := s.agentInstalled("claude"); ok {
			return a, true
		}
	}
	a, _, ok := s.agentInstalled("opencode")
	return a, ok
}

// localModels lists the models a running local server offers.
func (s *sessionStore) localModels(ctx context.Context, l localServer) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, l.BaseURL+"/models", nil)
	resp, err := s.httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out) != nil || len(out.Data) == 0 {
		return nil, errors.New("not an OpenAI-compatible model server")
	}
	ids := make([]string, 0, len(out.Data))
	for _, d := range out.Data {
		ids = append(ids, d.ID)
	}
	return ids, nil
}

func (s *sessionStore) sources(ctx context.Context) []sessionSource {
	var out []sessionSource
	for _, a := range sessionAgents {
		if _, _, ok := s.agentInstalled(a.ID); ok {
			out = append(out, sessionSource{ID: a.ID, Kind: "agent", Label: a.Name, Agent: a.ID, AgentName: a.Name, Available: true,
				Tokens: a.Telemetry, Hint: "Uses " + a.Name + "'s own sign-in and models."})
		}
	}
	for _, k := range s.keys() {
		src := sessionSource{ID: "key:" + k.ID, Kind: "key", Label: k.Label + " key from Settings"}
		if a, ok := s.runnerFor(k.ID); ok {
			src.Agent, src.AgentName, src.Available, src.Tokens = a.ID, a.Name, true, a.Telemetry
			src.Hint = "Runs in " + a.Name + " with the " + k.Label + " key saved in Settings. The key reaches the agent through a private file, never a command line."
		} else {
			src.Reason = "needs OpenCode installed"
		}
		out = append(out, src)
	}
	var wg sync.WaitGroup
	running := make([]bool, len(s.locals))
	for i, l := range s.locals {
		wg.Add(1)
		go func(i int, l localServer) {
			defer wg.Done()
			_, err := s.localModels(ctx, l)
			running[i] = err == nil
		}(i, l)
	}
	wg.Wait()
	any := false
	for i, l := range s.locals {
		if !running[i] {
			continue
		}
		any = true
		src := sessionSource{ID: "local:" + l.ID, Kind: "local", Label: l.Label + " on this machine"}
		if a, ok := s.runnerFor(""); ok {
			src.Agent, src.AgentName, src.Available = a.ID, a.Name, true
			src.Hint = "Runs in OpenCode against " + l.BaseURL + ". Nothing leaves this machine."
		} else {
			src.Reason = "needs OpenCode installed"
		}
		out = append(out, src)
	}
	if !any {
		var names []string
		for _, l := range s.locals {
			names = append(names, l.Label+" ("+strings.TrimSuffix(strings.TrimPrefix(l.BaseURL, "http://127.0.0.1:"), "/v1")+")")
		}
		out = append(out, sessionSource{ID: "local", Kind: "local", Label: "Local model",
			Reason: "no local model server is running: " + strings.Join(names, ", ")})
	}
	return out
}

func (s *sessionStore) keyByID(id string) (providerKey, bool) {
	for _, k := range s.keys() {
		if k.ID == id {
			return k, true
		}
	}
	return providerKey{}, false
}

func (s *sessionStore) localByID(id string) (localServer, bool) {
	for _, l := range s.locals {
		if l.ID == id {
			return l, true
		}
	}
	return localServer{}, false
}

func options(ids []string) []modelOption {
	out := make([]modelOption, 0, len(ids))
	for _, id := range ids {
		out = append(out, modelOption{ID: id, Label: id})
	}
	return out
}

// models lists the models a source offers. note explains a fallback.
func (s *sessionStore) models(ctx context.Context, source string) (list []modelOption, note string, err error) {
	kind, id, _ := strings.Cut(source, ":")
	switch kind {
	case "claude":
		return claudeModels, "", nil
	case "opencode":
		ids, err := s.ocModels(ctx)
		if err != nil {
			return []modelOption{{ID: "", Label: "Default (OpenCode's setting)"}}, "could not list OpenCode's models: " + err.Error(), nil
		}
		return append([]modelOption{{ID: "", Label: "Default (OpenCode's setting)"}}, options(ids)...), "", nil
	case "key":
		k, ok := s.keyByID(id)
		if !ok {
			return nil, "", fmt.Errorf("no key saved for %q", id)
		}
		c, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		ids, err := llm.New(llm.Config{Provider: k.ID, BaseURL: k.BaseURL, APIKey: k.Key}).Models(c)
		if err != nil || len(ids) == 0 {
			ids, note = k.Catalog, "showing the harness's list: the provider's own list did not load"
		}
		sort.Strings(ids)
		if k.Model != "" { // the model chosen in Settings first
			ids = append([]string{k.Model}, without(ids, k.Model)...)
		}
		return options(ids), note, nil
	case "local":
		l, ok := s.localByID(id)
		if !ok {
			return nil, "", fmt.Errorf("unknown local server %q", id)
		}
		ids, err := s.localModels(ctx, l)
		if err != nil {
			return nil, "", fmt.Errorf("%s is not running", l.Label)
		}
		return options(ids), "", nil
	}
	if _, _, ok := s.agentInstalled(kind); ok {
		return []modelOption{{ID: "", Label: "Default (the agent's setting)"}}, "", nil
	}
	return nil, "", fmt.Errorf("unknown source %q", source)
}

func without(list []string, x string) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// opencodeProvider is OpenCode's inline config for an OpenAI-compatible endpoint.
func opencodeProvider(label, base, model string) string {
	cfg := map[string]any{
		"model": "harness/" + model,
		"provider": map[string]any{"harness": map[string]any{
			"npm":     "@ai-sdk/openai-compatible",
			"name":    label,
			"options": map[string]any{"baseURL": base, "apiKey": "{env:HARNESS_PROVIDER_KEY}"},
			"models":  map[string]any{model: map[string]any{"name": model}},
		}},
	}
	b, _ := json.Marshal(cfg)
	return string(b)
}

// plan works out the agent, its arguments and environment for a session.
func (s *sessionStore) plan(x *Session) (launchSpec, sessionAgent, string, error) {
	if x.Model != "" && !modelRE.MatchString(x.Model) {
		return launchSpec{}, sessionAgent{}, "", fmt.Errorf("model %q is not a model id", x.Model)
	}
	kind, id, _ := strings.Cut(x.Source, ":")
	var (
		a     sessionAgent
		env   []string
		label string
		key   providerKey
		local localServer
	)
	switch kind {
	case "key":
		var ok bool
		if key, ok = s.keyByID(id); !ok {
			return launchSpec{}, a, "", fmt.Errorf("no key saved for %q", id)
		}
		if a, ok = s.runnerFor(key.ID); !ok {
			return launchSpec{}, a, "", errors.New("OpenCode is not installed")
		}
		if x.Model == "" {
			return launchSpec{}, a, "", errors.New("choose a model")
		}
		label = key.Label + " key"
	case "local":
		var ok bool
		if local, ok = s.localByID(id); !ok {
			return launchSpec{}, a, "", fmt.Errorf("unknown local server %q", id)
		}
		if a, ok = s.runnerFor(""); !ok {
			return launchSpec{}, a, "", errors.New("OpenCode is not installed")
		}
		if x.Model == "" {
			return launchSpec{}, a, "", errors.New("choose a model")
		}
		label = local.Label
	default:
		var ok bool
		if a, _, ok = s.agentInstalled(kind); !ok || id != "" {
			return launchSpec{}, a, "", fmt.Errorf("unknown source %q", x.Source)
		}
		label = a.Name
	}
	bin := s.lookPath(a.Bin)
	argv := []string{bin}
	env = append(env, "HARNESS_SESSION="+x.ID)
	switch a.ID {
	case "claude":
		if x.Model != "" {
			argv = append(argv, "--model", x.Model)
		}
		if kind == "key" {
			env = append(env, "ANTHROPIC_API_KEY="+key.Key)
		}
		if x.Task != "" {
			argv = append(argv, x.Task)
		}
	case "opencode":
		// OpenCode's full screen starts on the model used last, so a chosen
		// model runs in its minimal screen, which takes --model. --standalone
		// gives the session its own server, which reads the inline config.
		model := x.Model
		switch kind {
		case "key":
			env = append(env, "OPENCODE_CONFIG_CONTENT="+opencodeProvider(key.Label+" (Settings key)", key.BaseURL, x.Model), "HARNESS_PROVIDER_KEY="+key.Key)
			model = "harness/" + x.Model
		case "local":
			env = append(env, "OPENCODE_CONFIG_CONTENT="+opencodeProvider(local.Label, local.BaseURL, x.Model), "HARNESS_PROVIDER_KEY=local")
			model = "harness/" + x.Model
		}
		if model != "" {
			argv = append(argv, "mini", "--standalone", "--model", model)
		} else {
			argv = append(argv, "--standalone")
		}
		if x.Task != "" {
			argv = append(argv, "--prompt", x.Task)
		}
	default:
		if x.Model != "" {
			return launchSpec{}, a, "", fmt.Errorf("%s runs with its own model setting", a.Name)
		}
		if a.Prompt && x.Task != "" {
			argv = append(argv, x.Task)
		}
	}
	if a.Telemetry {
		env = append(env,
			"CLAUDE_CODE_ENABLE_TELEMETRY=1",
			"OTEL_METRICS_EXPORTER=otlp",
			"OTEL_LOGS_EXPORTER=otlp", // one record per prompt, API request, tool result and error
			"OTEL_LOGS_EXPORT_INTERVAL=5000",
			"OTEL_EXPORTER_OTLP_PROTOCOL=http/json",
			"OTEL_EXPORTER_OTLP_ENDPOINT="+s.endpoint,
			"OTEL_EXPORTER_OTLP_HEADERS=x-harness-key="+x.Key,
			"OTEL_METRIC_EXPORT_INTERVAL=10000",
			"OTEL_RESOURCE_ATTRIBUTES=harness.session="+x.ID)
	}
	return launchSpec{Argv: argv, Env: env}, a, label, nil
}

// writeLaunch stores the spec where only this user can read it; session-exec
// reads and deletes it before starting the agent.
func (s *sessionStore) writeLaunch(id string, spec launchSpec) (string, error) {
	dir := filepath.Join(filepath.Dir(s.path), "launch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	b, _ := json.Marshal(spec)
	p := filepath.Join(dir, id+".json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return "", err
	}
	return p, nil
}

// opencodeModels runs `opencode models`, cached for ten minutes.
type ocCache struct {
	mu   sync.Mutex
	at   time.Time
	list []string
}

func (c *ocCache) get(ctx context.Context, bin string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.list != nil && time.Since(c.at) < 10*time.Minute {
		return c.list, nil
	}
	if bin == "" {
		return nil, errors.New("OpenCode is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "models").Output()
	if err != nil {
		return nil, err
	}
	var list []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); modelRE.MatchString(line) && strings.Contains(line, "/") {
			list = append(list, line)
		}
	}
	c.list, c.at = list, time.Now()
	return list, nil
}

// LaunchSession is `harness session-exec <file>`: read the launch file the
// harness wrote, delete it, and replace this process with the agent.
func LaunchSession(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || filepath.Base(filepath.Dir(path)) != "launch" {
		return errors.New("not a harness launch file")
	}
	b, err := os.ReadFile(path)
	_ = os.Remove(path) // one use: the key does not stay on disk
	if err != nil {
		return err
	}
	var spec launchSpec
	if err := json.Unmarshal(b, &spec); err != nil || len(spec.Argv) == 0 || !filepath.IsAbs(spec.Argv[0]) {
		return errors.New("bad launch file")
	}
	return execAgent(spec.Argv, append(os.Environ(), spec.Env...))
}
