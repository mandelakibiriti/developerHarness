package storesync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/store/storev1/storev1connect"
)

// The planner is a separate service (portal_planner). A linked harness sends it this machine's agent
// sessions with an account's sync token, and nothing else: no standards, verdicts or runs.
const (
	PlannerTokenEnv  = "HARNESS_PLANNER_TOKEN"  // a sync token (hsu_…) made in the planner's Settings
	PlannerURLEnv    = "HARNESS_PLANNER_URL"    // replaces planner.url: preview or production
	PlannerBypassEnv = "HARNESS_PLANNER_BYPASS" // Vercel's Protection Bypass for Automation secret, for a protected preview
)

// PlannerHTTP returns a client that sends the planner sync token, never on to another host, with the
// planner's base URL.
func PlannerHTTP(p *config.Planner, wait time.Duration) (*http.Client, string, error) {
	base := PlannerURL(p)
	if p == nil || base == "" {
		return nil, "", errors.New("no planner linked: add one in Settings › Remotes")
	}
	if err := config.CheckURL(PlannerURLEnv, base); err != nil {
		return nil, "", err
	}
	tok := PlannerToken(p)
	if !strings.HasPrefix(tok, "hsu_") {
		return nil, "", errors.New("the planner token must be a sync token from the planner's Settings (it starts with hsu_): add it in Settings › Remotes, or set " + PlannerTokenEnv)
	}
	return noRedirect(tok, or(os.Getenv(PlannerBypassEnv), p.Bypass), PlannerBypassEnv, wait), base, nil
}

// PlannerToken is the planner sync token: HARNESS_PLANNER_TOKEN, else the local remotes file's.
func PlannerToken(p *config.Planner) string {
	if p == nil {
		return os.Getenv(PlannerTokenEnv)
	}
	return or(os.Getenv(PlannerTokenEnv), p.Token)
}

// PlannerURL is where sessions go: the environment's address, else the local file's or harness.json's. Empty when not linked.
func PlannerURL(p *config.Planner) string {
	u := os.Getenv(PlannerURLEnv)
	if u == "" && p != nil {
		u = p.URL
	}
	// the address is the origin: a pasted ".../planner/" page address would put the API under /planner
	return strings.TrimSuffix(strings.TrimRight(u, "/"), "/planner")
}

// PlannerState is the result of the last send, kept in .harness/planner.json.
type PlannerState struct {
	At    string `json:"at"`
	Error string `json:"error,omitempty"`
	Sent  int    `json:"sent"` // sessions sent: 0 means there was nothing to send, and no request was made
	// With a secret the planner gets one sealed summary instead (Remote API v1), which only the
	// sessions key in the planner's vault opens. Seq is the last one it accepted.
	Sealed bool   `json:"sealed,omitempty"`
	Seq    uint64 `json:"seq,omitempty"`
}

func plannerStatePath(root string) string { return filepath.Join(root, ".harness", "planner.json") }

// ReadPlannerState returns the last send's result, or a zero state.
func ReadPlannerState(root string) PlannerState {
	var s PlannerState
	if b, err := os.ReadFile(plannerStatePath(root)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// SyncPlanner sends every agent session's latest totals to the planner and records the outcome.
func SyncPlanner(ctx context.Context, root string, cfg *config.Config) (PlannerState, error) {
	last := ReadPlannerState(root)
	st := PlannerState{At: time.Now().UTC().Format(time.RFC3339), Seq: last.Seq}
	err := syncPlanner(ctx, root, cfg, &st)
	if err != nil {
		st.Error = err.Error()
	}
	b, merr := json.Marshal(st)
	if merr != nil {
		return st, merr
	}
	return st, errors.Join(err, os.WriteFile(plannerStatePath(root), b, 0o600))
}

func syncPlanner(ctx context.Context, root string, cfg *config.Config, st *PlannerState) error {
	hc, base, err := PlannerHTTP(cfg.Planner, timeout)
	if err != nil {
		return err
	}
	if SendsSealed() {
		st.Sealed = true
		seq, n, err := sealAndPut(ctx, hc, base, root, cfg.Planner.Project, "planner", st.Seq, func() string { return "the planner sync token (hsu_…)" })
		if err == nil {
			st.Seq, st.Sent = seq, n
		}
		return err
	}
	evs, err := events.ReadAll(filepath.Join(root, ".harness", "events.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	st.Sent, err = sendSessions(ctx, storev1connect.NewStandardsServiceClient(hc, base), root, cfg.Planner.Project, evs)
	return err
}
