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
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/gate"
	pb "github.com/devex/harness/internal/store/storev1"
	"github.com/devex/harness/internal/store/storev1/storev1connect"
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

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func client(s *config.Store) (storev1connect.StandardsServiceClient, error) {
	if s == nil {
		return nil, errors.New("no store in harness.json: set store.url and store.project")
	}
	tok := os.Getenv(TokenEnv)
	if tok == "" {
		return nil, errors.New(TokenEnv + " is not set")
	}
	hc := &http.Client{Transport: bearer{tok}, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }} // never carry the token elsewhere
	return storev1connect.NewStandardsServiceClient(hc, strings.TrimRight(s.URL, "/")), nil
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
	return nil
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
