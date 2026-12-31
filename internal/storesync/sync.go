// Package storesync publishes a project's standards and gate verdicts to the
// remote store, and brings another project's standards back as proposals.
//
// The event log is the queue: a failed or offline sync loses nothing, the next one
// resumes from the cursor. What is sent: approved gate files, the configured rule
// packs, and per verdict the gate name, result, key, seconds and time. Never source
// code, command output, file paths or error text.
package storesync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/gate"
	"github.com/devex/harness/internal/improve"
	"github.com/devex/harness/internal/localdb"
	pb "github.com/devex/harness/store/storev1"
	"github.com/devex/harness/store/storev1/storev1connect"
)

const (
	batch   = 1000
	timeout = 20 * time.Second

	// TokenEnv names the variable that holds the store token.
	TokenEnv = "HARNESS_STORE_TOKEN"
)

// State is the result of the last sync, kept in .harness/store.json.
type State struct {
	At       string `json:"at"`
	Error    string `json:"error,omitempty"`
	Revision string `json:"revision,omitempty"`
	Cursor   int    `json:"cursor"` // events already sent
	Target   string `json:"target"` // url and project the cursor belongs to
}

func statePath(root string) string { return filepath.Join(root, ".harness", "store.json") }

// ReadState returns the last sync's result, or a zero State.
func ReadState(root string) State {
	var s State
	if b, err := os.ReadFile(statePath(root)); err == nil {
		_ = json.Unmarshal(b, &s) // unreadable state only means resending, which the store ignores
	}
	return s
}

// BypassEnv holds Vercel's "Protection Bypass for Automation" secret, for a
// store on a protected preview deployment. Optional.
const BypassEnv = "HARNESS_STORE_BYPASS"

type bearer struct{ token, bypass, bypassEnv string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	if b.bypass != "" {
		r.Header.Set("x-vercel-protection-bypass", b.bypass)
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && resp.StatusCode >= 300 && resp.StatusCode < 400 {
		resp.Body.Close()
		hint := ""
		if loc := resp.Header.Get("Location"); strings.Contains(loc, "vercel.com/sso") || strings.Contains(loc, "vercel.com/login") {
			hint = redirectHint(b.bypass != "", b.bypassEnv)
		}
		return nil, fmt.Errorf("the store redirected (%d), and the token is never sent on%s", resp.StatusCode, hint)
	}
	return resp, err
}

// redirectHint explains a Vercel sign-in redirect. A secret that was sent and refused is a different
// problem from one that never reached this process, which is the usual case: the harness reads its
// environment once, when it starts.
func redirectHint(sent bool, env string) string {
	if sent {
		return ": this Vercel deployment is behind Deployment Protection and refused the secret in " + env + " (wrong, regenerated, or from another project; copy it again from the project's Deployment Protection settings, and restart the harness after changing it)"
	}
	return ": this Vercel deployment is behind Deployment Protection; " + env + " is not set in this process. Export it in the terminal that starts the harness (`harness up`) and restart it, or turn protection off for the deployment"
}

func client(s *config.Store) (storev1connect.StandardsServiceClient, error) {
	hc, base, err := HTTP(s, timeout)
	if err != nil {
		return nil, err
	}
	return storev1connect.NewStandardsServiceClient(hc, base), nil
}

// HTTP returns a client that sends the store token, and never on to another
// host, with the store's base URL.
func HTTP(s *config.Store, wait time.Duration) (*http.Client, string, error) {
	if s == nil {
		return nil, "", errors.New("no store in harness.json: set store.url and store.project")
	}
	tok := StoreToken(s)
	if err := checkStoreToken(tok, StoreTokenSource(s)); err != nil {
		return nil, "", err
	}
	if tok == "" {
		return nil, "", errors.New("no store token: import your secret (Settings › Secret, or `harness secret import`), add a token under Settings › Remotes, or set " + TokenEnv)
	}
	return noRedirect(tok, or(os.Getenv(BypassEnv), s.Bypass), BypassEnv, wait), strings.TrimRight(s.URL, "/"), nil
}

// StoreToken is the store token: HARNESS_STORE_TOKEN, else the local remotes file's, else the one
// made from this machine's secret (localdb.StoreToken).
func StoreToken(s *config.Store) string {
	t := os.Getenv(TokenEnv)
	if t == "" && s != nil {
		t = s.Token
	}
	if t == "" {
		if sec, err := localdb.ReadSecret(); err == nil && sec != nil {
			t = localdb.StoreToken(sec)
		}
	}
	return t
}

// StoreTokenSource says where StoreToken came from, for errors: never the token itself.
func StoreTokenSource(s *config.Store) string {
	switch {
	case os.Getenv(TokenEnv) != "":
		return TokenEnv + ", exported in the terminal that started the harness"
	case s != nil && s.Token != "":
		return "the store token saved under Settings › Remotes"
	}
	return "your secret (" + localdb.SecretPath() + ")"
}

// checkStoreToken refuses the two tokens that are easy to paste in by mistake: a planner sync token,
// which the store never accepts, and the secret itself, which must never leave this machine.
func checkStoreToken(tok, from string) error {
	switch {
	case strings.HasPrefix(tok, "hsu_"):
		return errors.New("the store token (from " + from + ") is a planner sync token (hsu_…), which the store does not accept: remove it, and the token is made from your secret")
	case strings.HasPrefix(tok, "hs1_"):
		return errors.New("the store token (from " + from + ") is your secret itself, which is never sent: remove it, and the token is made from the secret file")
	}
	return nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// noRedirect is a client that sends the token and never follows a redirect, so it never reaches another host.
func noRedirect(token, bypass, bypassEnv string, wait time.Duration) *http.Client {
	return &http.Client{Transport: bearer{token, bypass, bypassEnv}, Timeout: wait,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Sync sends what the store does not have yet and records the outcome.
func Sync(ctx context.Context, root string, cfg *config.Config) (State, error) {
	st := ReadState(root)
	err := sync(ctx, root, cfg, &st)
	st.At, st.Error = time.Now().UTC().Format(time.RFC3339), ""
	if err != nil {
		st.Error = err.Error()
	}
	b, merr := json.Marshal(st)
	if merr != nil {
		return st, merr
	}
	return st, errors.Join(err, os.WriteFile(statePath(root), b, 0o600))
}

func sync(ctx context.Context, root string, cfg *config.Config, st *State) error {
	c, err := client(cfg.Store)
	if err != nil {
		return err
	}
	if target := cfg.Store.URL + " " + cfg.Store.Project; st.Target != target {
		*st = State{Target: target}
	}
	items, err := items(root, cfg)
	if err != nil {
		return err
	}
	if len(items) > 0 {
		r, err := c.Publish(ctx, connect.NewRequest(&pb.PublishRequest{Project: cfg.Store.Project, Items: items}))
		if err != nil {
			return err
		}
		st.Revision = r.Msg.Revision
	}
	evs, err := events.ReadAll(filepath.Join(root, ".harness", "events.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if st.Cursor > len(evs) { // the log was reset
		st.Cursor = 0
	}
	for st.Cursor < len(evs) {
		end := min(st.Cursor+batch, len(evs))
		var vs []*pb.Verdict
		for i := st.Cursor; i < end; i++ {
			if v := verdict(i, evs[i]); v != nil {
				vs = append(vs, v)
			}
		}
		if len(vs) > 0 {
			if _, err := c.RecordVerdicts(ctx, connect.NewRequest(&pb.RecordVerdictsRequest{Project: cfg.Store.Project, Verdicts: vs})); err != nil {
				return err
			}
		}
		st.Cursor = end
	}
	if err := sendRuns(ctx, c, cfg, evs); err != nil {
		return err
	}
	if SendsSealed() { // with a secret, sessions go only sealed (SendSealed), never in the clear
		return nil
	}
	_, err = sendSessions(ctx, c, root, cfg.Store.Project, evs)
	return err
}

// localSession is the part of .harness/sessions.json that is sent. The task,
// the chip label and the telemetry key stay on this machine.
type localSession struct {
	ID      string    `json:"id"`
	Agent   string    `json:"agent"`
	Via     string    `json:"via"`
	Model   string    `json:"model"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
	Tokens  struct {
		In, Out    int64
		CacheRead  int64   `json:"cache_read"`
		CacheWrite int64   `json:"cache_write"`
		CostUSD    float64 `json:"cost_usd"`
		Reported   bool    `json:"reported"`
	} `json:"tokens"`
}

// sendSessions sends every agent session's latest totals, with the gate
// checks that ran in the project while it was open. The store keeps the
// latest copy of each, so sending again is how a running session grows.
func sendSessions(ctx context.Context, c storev1connect.StandardsServiceClient, root, project string, evs []events.Event) (int, error) {
	xs, err := sessionList(root, evs)
	if err != nil || len(xs) == 0 {
		return 0, err
	}
	total := len(xs)
	for len(xs) > 0 {
		n := min(maxSessions, len(xs))
		if _, err := c.RecordSessions(ctx, connect.NewRequest(&pb.RecordSessionsRequest{Project: project, Sessions: xs[:n]})); err != nil {
			return 0, err
		}
		xs = xs[n:]
	}
	return total, nil
}

// sessionList is every agent session on this machine (the newest maxSessions), with the gate checks
// that ran during each, from .harness/sessions.json.
func sessionList(root string, evs []events.Event) ([]*pb.AgentSession, error) {
	var local []localSession
	b, err := os.ReadFile(filepath.Join(root, ".harness", "sessions.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(b, &local); err != nil {
			return nil, fmt.Errorf("read sessions: %w", err)
		}
	}
	if len(local) > maxSessions {
		local = local[len(local)-maxSessions:] // the newest
	}
	now := time.Now().UTC()
	xs := make([]*pb.AgentSession, 0, len(local))
	for _, l := range local {
		if l.ID == "" || l.Started.IsZero() {
			continue
		}
		x := &pb.AgentSession{Id: l.ID, Agent: l.Agent, Via: l.Via, Model: l.Model, StartedAt: l.Started.UTC().Format(time.RFC3339),
			TokensIn: l.Tokens.In, TokensOut: l.Tokens.Out, CacheRead: l.Tokens.CacheRead, CacheWrite: l.Tokens.CacheWrite,
			CostUsd: l.Tokens.CostUSD, TokensReported: l.Tokens.Reported}
		end := now
		if !l.Ended.IsZero() {
			end = l.Ended.UTC()
			x.EndedAt = end.Format(time.RFC3339)
		}
		x.Evals, x.EvalsPassed = evalsBetween(evs, l.Started.UTC(), end)
		xs = append(xs, x)
	}
	// sessions.json lists only the sessions still on the Sessions list; Trail also shows those
	// forgotten since, and the harness's own model runs. Send what Trail counts.
	if TrailSessions != nil {
		have := map[string]bool{}
		for _, x := range xs {
			have[x.Id] = true
		}
		for _, x := range TrailSessions(evs) {
			if have[x.Id] || x.StartedAt == "" {
				continue
			}
			from, _ := time.Parse(time.RFC3339, x.StartedAt)
			end := now
			if t, err := time.Parse(time.RFC3339, x.EndedAt); err == nil {
				end = t
			}
			x.Evals, x.EvalsPassed = evalsBetween(evs, from.UTC(), end.UTC())
			xs = append(xs, x)
		}
	}
	if len(xs) > maxSessions {
		sort.Slice(xs, func(i, j int) bool { return xs[i].StartedAt < xs[j].StartedAt })
		xs = xs[len(xs)-maxSessions:] // the newest
	}
	return xs, nil
}

// TrailSessions, set by the harness, lists the sessions its Trail shows (agent sessions and the
// harness's own model runs) from the event log, with their tokens and cost.
var TrailSessions func(evs []events.Event) []*pb.AgentSession

// maxSessions is the most sessions one sync sends: the store's per-request cap.
const maxSessions = 500

// evalsBetween counts the gate checks (run or remembered) logged between two times.
func evalsBetween(evs []events.Event, from, to time.Time) (ran, passed int32) {
	for _, ev := range evs {
		if ev.Ev != "gate" && ev.Ev != "gate-cache" {
			continue
		}
		t, err := time.Parse(time.RFC3339, ev.T)
		if err != nil || t.Before(from) || t.After(to) {
			continue
		}
		ran++
		if r, _ := ev.Data["result"].(string); r == "pass" {
			passed++
		}
	}
	return ran, passed
}

// sendRuns publishes the judged eval runs: which harness version, how it scored.
// Runs are judged from the whole log each time and the store ignores repeats.
func sendRuns(ctx context.Context, c storev1connect.StandardsServiceClient, cfg *config.Config, evs []events.Event) error {
	var rs []*pb.Run
	for _, r := range improve.Judge(evs, cfg.Budgets.PerFeatureUSD) {
		if !r.Scored {
			continue
		}
		rs = append(rs, &pb.Run{Id: r.Run, Task: r.Task, HarnessVersion: r.Version, Pass: r.Pass, Score: r.Score, Seconds: r.Seconds,
			TokensIn: int32(r.TokensIn), TokensOut: int32(r.TokensOut), Tampered: r.Tampered, GuardBlocks: int32(r.GuardBlocks), At: runTime(evs, r.Run)})
	}
	for len(rs) > 0 {
		n := min(batch, len(rs))
		if _, err := c.RecordRuns(ctx, connect.NewRequest(&pb.RecordRunsRequest{Project: cfg.Store.Project, Runs: rs[:n]})); err != nil {
			return err
		}
		rs = rs[n:]
	}
	return nil
}

// runTime is when the run ended.
func runTime(evs []events.Event, run string) string {
	for i := len(evs) - 1; i >= 0; i-- {
		if r, _ := evs[i].Data["run"].(string); r == run && evs[i].Ev == "eval-end" && evs[i].T != "" {
			return evs[i].T
		}
	}
	return time.Now().UTC().Format(time.RFC3339)
}

// verdict maps a log event to what is sent, or nil for anything but a gate the
// harness ran itself (a recorded claim has no key or seconds and stays local).
func verdict(i int, ev events.Event) *pb.Verdict {
	if ev.Ev != "gate" && ev.Ev != "gate-cache" {
		return nil
	}
	str := func(k string) string { s, _ := ev.Data[k].(string); return s }
	secs, ran := ev.Data["seconds"].(float64)
	if !gate.ValidID(str("name")) || (ev.Ev == "gate" && !ran) {
		return nil
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(append([]byte(fmt.Sprint(i, " ")), b...))
	return &pb.Verdict{Id: hex.EncodeToString(sum[:16]), Gate: str("name"), Result: str("result"), Key: str("key"),
		Seconds: secs, At: ev.T, Remembered: ev.Ev == "gate-cache"}
}

func items(root string, cfg *config.Config) ([]*pb.Item, error) {
	defs, err := gate.List(root, false)
	if err != nil {
		return nil, err
	}
	var out []*pb.Item
	for _, d := range defs {
		out = append(out, &pb.Item{Kind: pb.Kind_KIND_GATE, Id: d.ID, Markdown: d.Markdown()})
	}
	for _, rel := range cfg.Rules {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, fmt.Errorf("rule pack %s: %w", rel, err)
		}
		id := strings.TrimSuffix(filepath.Base(rel), ".md")
		if rel == ProjectRules {
			id = "project"
		}
		out = append(out, &pb.Item{Kind: pb.Kind_KIND_RULES, Id: id, Markdown: string(b)})
	}
	return out, nil
}

// ProjectRules is the project's own rule pack, next to its gates.
const ProjectRules = "standards/rules.md"

// Pull fetches another project's gates as proposals. A gate is a shell command, so
// nothing from the store ever runs before a human here approves it.
func Pull(ctx context.Context, root string, cfg *config.Config, from string) ([]string, error) {
	c, err := client(cfg.Store)
	if err != nil {
		return nil, err
	}
	r, err := c.GetStandards(ctx, connect.NewRequest(&pb.GetStandardsRequest{Project: from}))
	if err != nil {
		return nil, err
	}
	var got []string
	for _, it := range r.Msg.Items {
		if it.Kind != pb.Kind_KIND_GATE {
			continue
		}
		d, err := gate.Parse(it.Id, it.Markdown) // also checks the id before it becomes a file name
		if err != nil {
			return got, err
		}
		changed, err := gate.Propose(root, d)
		if err != nil {
			return got, err
		}
		if changed {
			got = append(got, d.ID)
		}
	}
	return got, nil
}

// Insights fetches what every project's gates and runs say, pooled.
func Insights(ctx context.Context, cfg *config.Config) (*pb.GetInsightsResponse, error) {
	c, err := client(cfg.Store)
	if err != nil {
		return nil, err
	}
	r, err := c.GetInsights(ctx, connect.NewRequest(&pb.GetInsightsRequest{}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

// Delete removes a project and everything it contributed from the store.
func Delete(ctx context.Context, cfg *config.Config, project string) (*pb.DeleteProjectResponse, error) {
	c, err := client(cfg.Store)
	if err != nil {
		return nil, err
	}
	r, err := c.DeleteProject(ctx, connect.NewRequest(&pb.DeleteProjectRequest{Project: project}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

// Projects lists what the store holds, so a stale one can be found.
func Projects(ctx context.Context, cfg *config.Config) ([]*pb.Project, error) {
	c, err := client(cfg.Store)
	if err != nil {
		return nil, err
	}
	r, err := c.ListProjects(ctx, connect.NewRequest(&pb.ListProjectsRequest{}))
	if err != nil {
		return nil, err
	}
	return r.Msg.Projects, nil
}

// Allow lets a deleted project publish again.
func Allow(ctx context.Context, cfg *config.Config, project string) error {
	c, err := client(cfg.Store)
	if err != nil {
		return err
	}
	_, err = c.AllowProject(ctx, connect.NewRequest(&pb.AllowProjectRequest{Project: project}))
	return err
}

// CheckSavedToken refuses, before it is saved, a token pasted into the wrong place: the secret, the
// sessions key or the store hash (each meant for somewhere else) in either remote, and a planner
// sync token in the store. Nothing it compares is ever printed.
func CheckSavedToken(kind, tok string) error {
	name := map[string]string{"store": "store token", "planner": "planner sync token"}[kind]
	switch {
	case tok == "":
		return nil
	case strings.HasPrefix(tok, "hs1_"):
		return errors.New("that is your secret itself, which never leaves this computer: leave the " + name + " blank" + map[string]string{"store": " and the store signs in with the secret", "planner": " and paste the hsu_… token from the planner's Settings"}[kind])
	case strings.HasPrefix(tok, "hsk1_"):
		return errors.New("that is the sessions key: it goes in the planner's Settings › Harness sessions key, not here")
	case kind == "store" && strings.HasPrefix(tok, "hsu_"):
		return errors.New("that is a planner sync token (hsu_…), which the store does not accept: leave the store token blank and the store signs in with your secret")
	}
	if sec, err := localdb.ReadSecret(); err == nil && sec != nil && tok == localdb.StoreTokenHash(sec) {
		return errors.New("that is the store hash: it goes on the store's server as HARNESS_STORE_TOKEN_SHA256, never in the harness. " + map[string]string{"store": "Leave the store token blank and the store signs in with your secret", "planner": "Paste the hsu_… token from the planner's Settings"}[kind])
	}
	return nil
}
