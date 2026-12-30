package storesync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/localdb"
	pb "github.com/devex/harness/store/storev1"
)

// --- Sealed session summaries ---
//
// With a secret, agent sessions go to the store as one summary sealed with a key made from it
// (localdb.SessionsKey): the store keeps the newest and cannot read it. Only something holding the
// secret opens it: this harness (ReadSealed), or a planner's browser vault later. Without a secret,
// sessions go as before, in the clear.

const sessionsMagic = "HSS1"

// Summary is what one sealed send carries.
type Summary struct {
	Project  string             `json:"project"`
	Made     time.Time          `json:"made"`
	Totals   Totals             `json:"totals"`
	Days     []Day              `json:"days"`     // the last 30 days with sessions, oldest first
	Sessions []*pb.AgentSession `json:"sessions"` // the newest 200
}

type Totals struct {
	Sessions    int     `json:"sessions"`
	TokensIn    int64   `json:"tokensIn"`
	TokensOut   int64   `json:"tokensOut"`
	CostUSD     float64 `json:"costUsd"`
	Evals       int32   `json:"evals"`
	EvalsPassed int32   `json:"evalsPassed"`
}

type Day struct {
	Day      string  `json:"day"`
	Sessions int     `json:"sessions"`
	Tokens   int64   `json:"tokens"`
	CostUSD  float64 `json:"costUsd"`
}

// SealedState is the last send and the newest summary read back, in .harness/sealed.json.
type SealedState struct {
	At       string `json:"at,omitempty"`
	Seq      uint64 `json:"seq,omitempty"`
	Sessions int    `json:"sessions,omitempty"`
	Error    string `json:"error,omitempty"`
	Seen     uint64 `json:"seen,omitempty"` // newest seq read back: an older one is refused
	BackupFP string `json:"backupFp,omitempty"`
	BackupAt string `json:"backupAt,omitempty"`
}

func sealedPath(root string) string { return filepath.Join(root, ".harness", "sealed.json") }

func ReadSealedState(root string) SealedState {
	var s SealedState
	if b, err := os.ReadFile(sealedPath(root)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func WriteSealedState(root string, s SealedState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(sealedPath(root)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(sealedPath(root), b, 0o644)
}

// BuildSummary sums this machine's agent sessions.
func BuildSummary(root, project string, now time.Time) (Summary, error) {
	evs, err := events.ReadAll(filepath.Join(root, ".harness", "events.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Summary{}, err
	}
	xs, err := sessionList(root, evs)
	if err != nil {
		return Summary{}, err
	}
	sm := Summary{Project: project, Made: now.UTC(), Days: []Day{}}
	days := map[string]*Day{}
	from := now.UTC().AddDate(0, 0, -30).Format("2006-01-02")
	for _, x := range xs {
		t := &sm.Totals
		t.Sessions++
		t.TokensIn += x.TokensIn
		t.TokensOut += x.TokensOut
		t.CostUSD += x.CostUsd
		t.Evals += x.Evals
		t.EvalsPassed += x.EvalsPassed
		if d := x.StartedAt[:10]; d >= from {
			if days[d] == nil {
				days[d] = &Day{Day: d}
			}
			days[d].Sessions++
			days[d].Tokens += x.TokensIn + x.TokensOut
			days[d].CostUSD += x.CostUsd
		}
	}
	for _, d := range days {
		sm.Days = append(sm.Days, *d)
	}
	sort.Slice(sm.Days, func(i, j int) bool { return sm.Days[i].Day < sm.Days[j].Day })
	sort.Slice(xs, func(i, j int) bool { return xs[i].StartedAt > xs[j].StartedAt })
	sm.Sessions = xs[:min(200, len(xs))]
	return sm, nil
}

func sessionsKey() ([]byte, error) {
	s, err := localdb.ReadSecret()
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errors.New("sealed sessions need a secret: Settings › Secret, or `harness secret new`")
	}
	return localdb.SessionsKey(s), nil
}

// SendSealed seals this machine's session summary and sends it to the store, and records the result.
func SendSealed(ctx context.Context, root string, cfg *config.Config) (SealedState, error) {
	st := ReadSealedState(root)
	err := sendSealed(ctx, root, cfg, &st)
	st.At, st.Error = time.Now().UTC().Format(time.RFC3339), ""
	if err != nil {
		st.Error = err.Error()
	}
	if werr := WriteSealedState(root, st); werr != nil && err == nil {
		err = werr
	}
	return st, err
}

func sendSealed(ctx context.Context, root string, cfg *config.Config, st *SealedState) error {
	hc, base, err := HTTP(cfg.Store, timeout)
	if err != nil {
		return err
	}
	seq, n, err := sealAndPut(ctx, hc, base, root, cfg.Store.Project, "store", st.Seq, func() string { return StoreTokenSource(cfg.Store) })
	if err != nil {
		return err
	}
	st.Seq, st.Sessions = seq, n
	return nil
}

// sealAndPut seals this project's summary and PUTs it to a receiver of Remote API v1 (the store or
// a planner), returning the seq it went with and how many sessions it holds. who names the
// receiver in errors; from says where its token came from.
func sealAndPut(ctx context.Context, hc *http.Client, base, root, project, who string, last uint64, from func() string) (uint64, int, error) {
	key, err := sessionsKey()
	if err != nil {
		return 0, 0, err
	}
	now := time.Now()
	sm, err := BuildSummary(root, project, now)
	if err != nil {
		return 0, 0, err
	}
	plain, err := json.Marshal(sm)
	if err != nil {
		return 0, 0, err
	}
	// milliseconds since 1970: newer on every send, and across machines sharing a project
	seq := max(uint64(now.UnixMilli()), last+1)
	b, err := localdb.SealBlob(key, sessionsMagic, project, seq, plain)
	if err != nil {
		return 0, 0, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, base+"/v1/sealed/"+project+"/sessions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := hc.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		return seq, sm.Totals.Sessions, nil
	case http.StatusNotFound:
		return 0, 0, errors.New("this " + who + " is older and has no /v1/sealed: redeploy it")
	case http.StatusUnauthorized:
		return 0, 0, errors.New("the " + who + " answered 401: it does not accept the token from " + from())
	}
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	return 0, 0, fmt.Errorf("the %s answered %s: %s", who, res.Status, bytes.TrimSpace(msg))
}

// ReadSealed fetches the store's summary and opens it here. A summary older than one already read is
// refused, so a store cannot hand back stale figures as new.
func ReadSealed(ctx context.Context, root string, cfg *config.Config) (Summary, uint64, error) {
	var sm Summary
	key, err := sessionsKey()
	if err != nil {
		return sm, 0, err
	}
	hc, base, err := HTTP(cfg.Store, timeout)
	if err != nil {
		return sm, 0, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/sealed/"+cfg.Store.Project+"/sessions", nil)
	res, err := hc.Do(req)
	if err != nil {
		return sm, 0, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return sm, 0, err
	}
	if res.StatusCode != http.StatusOK {
		return sm, 0, fmt.Errorf("the store answered %s: %s", res.Status, bytes.TrimSpace(body))
	}
	seq, plain, err := localdb.OpenBlob(key, sessionsMagic, cfg.Store.Project, body)
	if err != nil {
		return sm, 0, err
	}
	st := ReadSealedState(root)
	if seq < st.Seen {
		return sm, seq, fmt.Errorf("the store sent an older summary (%d) than one already read (%d)", seq, st.Seen)
	}
	if err := json.Unmarshal(plain, &sm); err != nil {
		return sm, seq, err
	}
	st.Seen = seq
	return sm, seq, WriteSealedState(root, st)
}

// SendsSealed reports whether sessions go to the store sealed (a secret exists) rather than in the clear.
func SendsSealed() bool {
	s, err := localdb.ReadSecret()
	return err == nil && s != nil
}
