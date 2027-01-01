package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
	"github.com/devex/harness/internal/qe"
)

// --- /api/qe: the quality view. Proposed tests (standards/tests/), the last test
// run, and how coverage and pass counts moved over the runs in the event log. ---

const qeSeries = 60 // runs drawn in the progress chart

type qePoint struct {
	T        string  `json:"t"`
	Total    int     `json:"total"`
	Passed   int     `json:"passed"`
	Failed   int     `json:"failed"`
	Coverage float64 `json:"coverage"`
}

type qeReport struct {
	Running   bool           `json:"running"`
	Latest    *qe.Result     `json:"latest"`
	Rows      []qe.Row       `json:"proposals"`
	Unplanned []qe.Test      `json:"unplanned"`
	Series    []qePoint      `json:"series"`
	Problems  []string       `json:"problems"`
	Tests     []qe.Test      `json:"tests"`
	Counts    map[string]int `json:"counts"`
	RunError  *qeRunError    `json:"run_error"` // the last run could not start or finish; nil once a later run succeeds
}

type qeRunError struct {
	T     string `json:"t"`
	Error string `json:"error"`
}

func (rt *Runtime) qeReport() qeReport {
	rep := qeReport{Rows: []qe.Row{}, Unplanned: []qe.Test{}, Series: []qePoint{}, Problems: []string{},
		Tests: []qe.Test{}, Counts: map[string]int{}, Running: rt.qeRunning.Load()}
	props, err := qe.LoadProposals(rt.root)
	if err != nil {
		rep.Problems = append(rep.Problems, err.Error())
	}
	var latest qe.Result
	if r, ok := qe.ReadLatest(rt.root); ok {
		latest = r
		rep.Latest = &r
		rep.Tests = r.Tests
	}
	rep.Rows, rep.Unplanned = qe.Join(props, latest)
	for _, r := range rep.Rows {
		rep.Counts[r.Status]++
	}
	evs, err := events.ReadAll(rt.log.Path())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		rep.Problems = append(rep.Problems, err.Error())
	}
	for _, ev := range evs {
		if ev.Ev == "qe-error" {
			msg, _ := ev.Data["error"].(string)
			rep.RunError = &qeRunError{T: ev.T, Error: msg}
			continue
		}
		if ev.Ev != "qe-run" {
			continue
		}
		rep.RunError = nil
		cov, _ := ev.Data["coverage"].(float64)
		rep.Series = append(rep.Series, qePoint{T: ev.T, Total: num(ev.Data["total"]), Passed: num(ev.Data["passed"]),
			Failed: num(ev.Data["failed"]), Coverage: cov})
	}
	if len(rep.Series) > qeSeries {
		rep.Series = rep.Series[len(rep.Series)-qeSeries:]
	}
	return rep
}

func (rt *Runtime) handleQE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rt.qeReport())
}

// handleQERun starts a test run in the background and returns at once; the page polls.
func (rt *Runtime) handleQERun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !rt.qeRunning.CompareAndSwap(false, true) {
		http.Error(w, "a test run is already in progress", http.StatusConflict)
		return
	}
	go func() {
		defer rt.qeRunning.Store(false)
		res, err := qe.Run(context.Background(), rt.root)
		if err != nil {
			rt.log.Append(events.Event{Ev: "qe-error", Data: map[string]any{"error": err.Error()}})
			return
		}
		if err := qe.WriteLatest(rt.root, res); err != nil {
			rt.log.Append(events.Event{Ev: "qe-error", Data: map[string]any{"error": err.Error()}})
			return
		}
		rt.log.Append(events.Event{Ev: "qe-run", Data: res.Point()})
	}()
	w.WriteHeader(http.StatusAccepted)
}

type qeProposed struct {
	Tests []qe.Proposal `json:"tests"`
}

// handleQEPropose asks the model for the tests the docs call for. Existing
// proposals are never replaced, so it can be run again as the docs grow.
func (rt *Runtime) handleQEPropose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Level    string `json:"level"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
		http.Error(w, "no API key configured", http.StatusBadRequest)
		return
	}
	ctxDocs := rt.docsContext()
	if ctxDocs == "" {
		http.Error(w, "no documents in docs/ to propose tests from: write the spec first", http.StatusBadRequest)
		return
	}
	have, _ := qe.LoadProposals(rt.root)
	ids := make([]string, 0, len(have))
	for _, p := range have {
		ids = append(ids, p.ID)
	}
	reply, err := rt.chat(r.Context(), "qe-propose", req.Provider, req.Model,
		compiler.Request{Mode: "architect", Level: req.Level}, []llm.Message{{Role: "user", Content: qePrompt(ids)}})
	if err != nil {
		http.Error(w, "propose failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	raw, err := extractJSON(reply)
	var out qeProposed
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		http.Error(w, "could not parse model output as JSON", http.StatusBadGateway)
		return
	}
	added, skipped := 0, []string{}
	for _, p := range out.Tests {
		switch err := qe.Save(rt.root, p); {
		case err == nil:
			added++
		case errors.Is(err, os.ErrExist):
			skipped = append(skipped, p.ID)
		default:
			skipped = append(skipped, p.ID+" ("+err.Error()+")")
		}
	}
	rt.log.Append(events.Event{Ev: "qe-proposed", Data: map[string]any{"added": added, "skipped": len(skipped)}})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"added": added, "skipped": skipped})
}

func qePrompt(have []string) string {
	var b strings.Builder
	b.WriteString("Propose the tests this project needs, from the documents in docs/, BEFORE the code is written. ")
	b.WriteString("Cover each outcome with the smallest test that would prove it; include failure and boundary cases, not only the happy path. ")
	if len(have) > 0 {
		b.WriteString("These test ids already exist; do not repeat or rename them: " + strings.Join(have, ", ") + ". ")
	}
	b.WriteString("Respond with ONLY a JSON object: " +
		`{"tests":[{"id":"TestCheckoutRefusesExpiredCard","what":"one or two plain sentences saying what the test proves","covers":"docs/file.md section or outcome","kind":"unit|integration|e2e"}]}. ` +
		"Each id is the Go test function name it will have: starts with Test, letters, digits and _ only. At most 25 tests.")
	return b.String()
}
