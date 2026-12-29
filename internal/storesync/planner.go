package storesync

import (
	"context"
	"encoding/json"
	"errors"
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

// PlannerURL is where sessions go: the environment's address, else harness.json's. Empty when not linked.
func PlannerURL(p *config.Planner) string {
	if u := os.Getenv(PlannerURLEnv); u != "" {
		return strings.TrimRight(u, "/")
	}
	if p != nil {
		return strings.TrimRight(p.URL, "/")
	}
	return ""
}

// PlannerState is the result of the last send, kept in .harness/planner.json.
type PlannerState struct {
	At    string `json:"at"`
	Error string `json:"error,omitempty"`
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
	st := PlannerState{At: time.Now().UTC().Format(time.RFC3339)}
	err := syncPlanner(ctx, root, cfg)
	if err != nil {
		st.Error = err.Error()
	}
	b, merr := json.Marshal(st)
	if merr != nil {
		return st, merr
	}
	return st, errors.Join(err, os.WriteFile(plannerStatePath(root), b, 0o600))
}

func syncPlanner(ctx context.Context, root string, cfg *config.Config) error {
	base := PlannerURL(cfg.Planner)
	if cfg.Planner == nil || base == "" {
		return errors.New("no planner in harness.json: set planner.url and planner.project")
	}
	if err := config.CheckURL(PlannerURLEnv, base); err != nil {
		return err
	}
	tok := os.Getenv(PlannerTokenEnv)
	if !strings.HasPrefix(tok, "hsu_") {
		return errors.New(PlannerTokenEnv + " must be a sync token from the planner's Settings (it starts with hsu_)")
	}
	evs, err := events.ReadAll(filepath.Join(root, ".harness", "events.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	hc := noRedirect(tok, os.Getenv(PlannerBypassEnv), PlannerBypassEnv, timeout)
	return sendSessions(ctx, storev1connect.NewStandardsServiceClient(hc, base), root, cfg.Planner.Project, evs)
}
