package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// --- Map: process flows and sequence diagrams, drawn by seecode ---
//
// Any model can draw them: it writes a seecode spec (taught by the type's own
// reference from the installed skill), seecode renders it, and what seecode
// rejects goes back once for repair. The blueprint and docs/ are the context.
//
//	POST /api/map/diagrams           {goal, kinds: ["flow","sequence"], provider, model}
//	GET  /api/map/diagrams           [{kind, title, file, at}]
//	GET  /api/map/diagrams/<kind>    the drawn page (sandboxed)

type diagramKind struct {
	Type, Name, Ask string
	Refs            []string // the seecode type references that teach it
}

var diagramKinds = map[string]diagramKind{
	"flow": {Type: "flowchart", Name: "process flow", Refs: []string{"flowchart.md", "architecture.md"},
		Ask: "the process flow of the whole system: how a request or job moves through its components, with each decision as a diamond and the main path marked primary"},
	"sequence": {Type: "sequence", Name: "sequence diagram", Refs: []string{"sequence.md"},
		Ask: "a low-level sequence diagram of the most important request: who calls whom, in order, with replies dashed (at most 16 messages and 6 participants)"},
}

func (rt *Runtime) diagramsDir() string { return filepath.Join(rt.floorplanDir(), "diagrams") }

func (rt *Runtime) handleMapDiagrams(w http.ResponseWriter, r *http.Request) {
	if kind := strings.TrimPrefix(r.URL.Path, "/api/map/diagrams/"); kind != r.URL.Path && kind != "" {
		if _, ok := diagramKinds[kind]; !ok || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(filepath.Join(rt.diagramsDir(), kind+".html"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// a drawn page runs its own scripts, never with the hub's origin
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
		return
	}
	switch r.Method {
	case http.MethodGet:
		type entry struct {
			Kind  string    `json:"kind"`
			Name  string    `json:"name"`
			Title string    `json:"title"`
			At    time.Time `json:"at"`
		}
		out := []entry{}
		for _, k := range []string{"flow", "sequence"} {
			st, err := os.Stat(filepath.Join(rt.diagramsDir(), k+".html"))
			if err != nil {
				continue
			}
			var spec struct{ Title string }
			_ = json.Unmarshal([]byte(readCapped(filepath.Join(rt.diagramsDir(), k+".json"), 1<<20)), &spec)
			out = append(out, entry{Kind: k, Name: diagramKinds[k].Name, Title: spec.Title, At: st.ModTime()})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	case http.MethodPost:
		var req struct {
			Goal, Level, Provider, Model string
			Kinds                        []string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req) != nil || len(req.Kinds) == 0 {
			http.Error(w, "bad json: give kinds, flow and/or sequence", http.StatusBadRequest)
			return
		}
		seecode := findSeecode(rt.workDir())
		if seecode == "" {
			http.Error(w, "the seecode skill is not installed: install it from Learn > Explainer skills", http.StatusBadRequest)
			return
		}
		if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
			http.Error(w, "no API key configured", http.StatusBadRequest)
			return
		}
		drawn := []map[string]any{}
		for _, k := range req.Kinds {
			dk, ok := diagramKinds[k]
			if !ok {
				http.Error(w, "unknown kind "+k, http.StatusBadRequest)
				return
			}
			res, err := rt.drawDiagram(r.Context(), seecode, k, dk, req.Goal, req.Level, req.Provider, req.Model)
			if err != nil {
				http.Error(w, "the "+dk.Name+": "+err.Error(), http.StatusBadGateway)
				return
			}
			drawn = append(drawn, res)
		}
		rt.log.Append(events.Event{Ev: "map-diagrams", Tool: "map", Data: map[string]any{"kinds": req.Kinds, "goal": clip(req.Goal, 200)}})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"drawn": drawn})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// diagramPrompt teaches one seecode type and gives the project as context.
func (rt *Runtime) diagramPrompt(seecode string, dk diagramKind, goal string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Draw %s of %s as one seecode spec of type %q.\n\n", dk.Ask, orDefault(strings.TrimSpace(goal), "this project"), dk.Type)
	b.WriteString("How seecode specs of this type are written:\n\n")
	for _, ref := range dk.Refs {
		b.WriteString(readCapped(filepath.Join(seecode, "references", "types", ref), 8<<10) + "\n\n")
	}
	if plan := readCapped(filepath.Join(rt.floorplanDir(), "plan.json"), 12<<10); plan != "" {
		b.WriteString("The project's blueprint (floorplan/plan.json): use its components and names.\n```json\n" + plan + "\n```\n\n")
	}
	if docs := rt.docsContext(); docs != "" {
		b.WriteString(clip(docs, 16<<10) + "\n\n")
	}
	fmt.Fprintf(&b, "Reply with only the JSON spec (\"type\": %q, a short \"title\"), no fences and no prose. Use the project's real component names; do not invent a different system.", dk.Type)
	return b.String()
}

// drawDiagram asks for the spec, draws it, and sends what seecode rejects back once.
func (rt *Runtime) drawDiagram(ctx context.Context, seecode, kind string, dk diagramKind, goal, level, provider, model string) (map[string]any, error) {
	msgs := []llm.Message{{Role: "user", Content: rt.diagramPrompt(seecode, dk, goal)}}
	var last drawResult
	for round := 0; round < 2; round++ {
		reply, _, err := rt.chatCall(ctx, "map-diagram", provider, model, compiler.Request{Mode: "architect", Level: level}, msgs)
		if err != nil {
			return nil, err
		}
		raw, err := extractJSON(reply)
		var spec map[string]any
		if err == nil {
			err = json.Unmarshal(raw, &spec)
		}
		if err != nil {
			last = drawResult{Problems: []drawProblem{{Code: "E_JSON", Msg: "the reply has no JSON spec"}}}
		} else {
			spec["type"] = dk.Type
			if last, err = drawSpec(ctx, seecode, spec); err != nil {
				return nil, err
			}
			if last.OK {
				if err := os.MkdirAll(rt.diagramsDir(), 0o755); err != nil {
					return nil, err
				}
				pretty, _ := json.MarshalIndent(spec, "", "  ")
				if err := os.WriteFile(filepath.Join(rt.diagramsDir(), kind+".json"), append(pretty, '\n'), 0o644); err != nil {
					return nil, err
				}
				if err := os.WriteFile(filepath.Join(rt.diagramsDir(), kind+".html"), []byte(last.HTML), 0o644); err != nil {
					return nil, err
				}
				title, _ := spec["title"].(string)
				return map[string]any{"kind": kind, "title": title, "rounds": round, "file": homeRel(filepath.Join(rt.diagramsDir(), kind+".html"))}, nil
			}
		}
		var fix strings.Builder
		fix.WriteString("seecode could not draw that spec:\n")
		for _, p := range last.Problems {
			fmt.Fprintf(&fix, "- [%s] %s %s\n", p.Code, p.Msg, p.Fix)
		}
		fix.WriteString("Reply with the whole corrected JSON spec only.")
		msgs = append(msgs, llm.Message{Role: "assistant", Content: reply}, llm.Message{Role: "user", Content: fix.String()})
	}
	var why []string
	for _, p := range last.Problems {
		why = append(why, p.Msg)
	}
	return nil, errors.New("seecode could not draw it after a repair round: " + clip(strings.Join(why, "; "), 400))
}

type drawProblem struct{ Code, Msg, Fix string }
type drawResult struct {
	OK       bool
	HTML     string
	Problems []drawProblem
}

func drawSpec(ctx context.Context, seecode string, spec map[string]any) (drawResult, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return drawResult{}, errNoNode
	}
	dir, err := kitDir()
	if err != nil {
		return drawResult{}, err
	}
	in, _ := json.Marshal(map[string]any{"seecode": seecode, "spec": spec})
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, filepath.Join(dir, "draw.mjs"))
	cmd.Stdin = bytes.NewReader(in)
	cmd.Env = append(os.Environ(), "NODE_NO_WARNINGS=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return drawResult{}, fmt.Errorf("seecode failed: %v: %s", err, clip(errb.String(), 300))
	}
	var r drawResult
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		return drawResult{}, fmt.Errorf("seecode printed no result: %s", clip(errb.String(), 300))
	}
	return r, nil
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
