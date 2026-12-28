package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Components mode: a model that cannot run skills still gets the skills'
// figures. It writes the page in OpenUI Lang from a fixed set of components;
// explainkit/compile.mjs parses it and draws every Diagram with the installed
// seecode skill, and its problems go back to the model for a few rounds.
//
//go:embed explainkit/compile.mjs explainkit/draw.mjs explainkit/figures explainkit/figure.mjs explainkit/figure.md explainkit/library.schema.json explainkit/prompt.txt explainkit/vendor/openui-parser.mjs
var explainKit embed.FS

// seecodeTypes are the seecode types the prompt teaches when the kind of
// topic is unknown, read from the installed skill so the prompt matches the
// renderer that will draw them.
var seecodeTypes = []string{"loop", "flowchart", "process", "line", "bar", "tree", "sequence"}

// kitKind is what one kind of topic asks of the page in components mode: the
// seecode types it teaches (and their docs), its rules, and the diagram types
// the page must contain (each group is any-of). The kinds match Learn's.
type kitKind struct {
	Types   []string
	Docs    []string // more seecode references, e.g. the isometric part grammar
	Rules   []string
	Require [][]string
	Figure  bool // teach curve, on, tangent and drop (explainkit/figure.md)
	Mapping bool // every labelled part of an object figure needs a Table row: what it stands for, the value it shows
}

var kitKinds = map[string]kitKind{
	// anatomy's idea: explain an idea by building it as a working object. Here
	// seecode draws the object, so it can never leave its frame.
	"concept": {
		Types: []string{"isometric", "line", "loop", "flowchart", "process"},
		Docs:  []string{"isometric.md"},
		Rules: []string{
			"Explain the idea as a working instrument made of straight and round parts (a bench, a gauge, a rail with a rider, a ruler with pins) whose motion maps one to one onto the idea. Say in Prose which part stands for what and what its motion means.",
			"If the idea has a function, it is the instrument's curve, and every part that shows a value (where it stands now, the slope, the steps taken, the next stop) is placed with on, tangent or drop at the worked example's numbers: see \"Placing parts by the numbers\". Never draw a sphere, bowl, hill or surface: they cannot be drawn.",
			"Right after the object Diagram, a parts Table with columns Part, Stands for, Value shown: one row per labelled part, its first cell the part's exact label. The caption says which step of the worked example the figure shows.",
			"Every part you mention in the caption or the Prose is labelled and visible, not hidden inside another part.",
			"Show the quantity that changes as a line Diagram of the real values from the worked example.",
		},
		Require: [][]string{{"isometric"}},
		Mapping: true,
		Figure:  true,
	},
	"system": {
		Types: []string{"architecture", "data-flow", "sequence", "layers", "flowchart"},
		Rules: []string{
			"Draw the parts and how data or control moves between them as an architecture or data-flow Diagram: at most 9 nodes, the main path primary, the part the reader must understand focal.",
			"Follow one request end to end as a sequence Diagram.",
		},
		Require: [][]string{{"architecture", "data-flow", "layers"}},
	},
	// seecode's own strength: how a process works.
	"process": {
		Types: []string{"flowchart", "process", "loop", "state", "sequence", "line"},
		Rules: []string{
			"Find the shape of the process first, then pick the type: ordered steps → process; decisions → flowchart; a repeated cycle → loop; actors exchanging messages → sequence; resting states → state; a value changing over the steps → line.",
			"One Diagram per question the reader has (what happens in one step; how it changes over time), 2 to 4 in all.",
			"Mark the one step to remember focal and the main path primary; use trace or step motion so it plays one step at a time.",
			"Put the worked example in a Table next to the Diagram of the same steps.",
		},
		Require: [][]string{{"flowchart", "process", "loop", "state", "sequence"}},
	},
	// teardown's idea: a device and its parts.
	"machine": {
		Types: []string{"isometric", "exploded", "flowchart", "data-flow", "process"},
		Docs:  []string{"isometric.md"},
		Rules: []string{
			"Name the real object and its 2 to 6 main parts, listed bottom to top, each with one line on what it does (its sub).",
			"Diagram 1: an isometric of the assembled object, 5 to 25 solids, 3 to 7 labelled, the working part focal.",
			"Diagram 2: an exploded view of the same parts lifted apart, the same part focal.",
			"Diagram 3: a flowchart or data-flow of how the parts pass energy, signal or material along.",
			"A Table of each part, its job, and one real number from the notes (a size, rate or rating).",
		},
		Require: [][]string{{"isometric"}, {"exploded"}},
		Mapping: true,
	},
	"biology": {
		Types: []string{"process", "sequence", "state", "tree", "isometric"},
		Docs:  []string{"isometric.md"},
		Rules: []string{
			"Show the mechanism step by step as a process or sequence Diagram, and the structure (organ, cell, molecule) as a tree or isometric Diagram.",
			"Add a Callout of kind note saying the page is for education and is not medical advice.",
		},
		Require: [][]string{{"process", "sequence", "state"}},
	},
	"flow": {
		Types: []string{"data-flow", "process", "bar", "line"},
		Rules: []string{
			"Draw the stations and queues as a data-flow or process Diagram, queue lengths as a bar Diagram and throughput over time as a line Diagram, all with real numbers from the notes.",
		},
		Require: [][]string{{"data-flow", "process"}, {"bar", "line"}},
	},
}

// findSeecode returns the seecode skill folder the domain's agents would use:
// the domain's own install first, then the user's.
func findSeecode(domainDir string) string {
	cands := []string{os.Getenv("HARNESS_SEECODE")}
	if domainDir != "" {
		cands = append(cands, filepath.Join(domainDir, ".claude", "skills", "seecode"), filepath.Join(domainDir, ".agents", "skills", "seecode"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		cands = append(cands, filepath.Join(home, ".claude", "skills", "seecode"), filepath.Join(home, ".agents", "skills", "seecode"))
	}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, "scripts", "lib", "render.mjs")); err == nil {
			if r, err := filepath.EvalSymlinks(c); err == nil {
				return r
			}
			return c
		}
	}
	return ""
}

// kitDir writes the embedded kit to a cache folder named by its content, so
// node can load it, and reuses it on later runs.
func kitDir() (string, error) {
	h := sha256.New()
	var files []string
	_ = walkEmbed(explainKit, "explainkit", func(p string, b []byte) { files = append(files, p); h.Write([]byte(p)); h.Write(b) })
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "devex-harness", "explainkit-"+hex.EncodeToString(h.Sum(nil))[:12])
	if _, err := os.Stat(filepath.Join(dir, "compile.mjs")); err == nil {
		return dir, nil
	}
	tmp := dir + ".tmp" + fmt.Sprint(time.Now().UnixNano())
	for _, p := range files {
		b, _ := explainKit.ReadFile(p)
		out := filepath.Join(tmp, filepath.FromSlash(strings.TrimPrefix(p, "explainkit/")))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		os.RemoveAll(tmp)
		if _, serr := os.Stat(filepath.Join(dir, "compile.mjs")); serr != nil { // not another run's copy
			return "", err
		}
	}
	return dir, nil
}

func walkEmbed(fsys embed.FS, dir string, fn func(string, []byte)) error {
	ents, err := fsys.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		p := dir + "/" + e.Name()
		if e.IsDir() {
			if err := walkEmbed(fsys, p, fn); err != nil {
				return err
			}
			continue
		}
		b, _ := fsys.ReadFile(p)
		fn(p, b)
	}
	return nil
}

type kitSource struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	Publisher string `json:"publisher"`
	Date      string `json:"date"`
}

type kitProblem struct {
	Statement string `json:"statement"`
	Code      string `json:"code"`
	Msg       string `json:"msg"`
	Fix       string `json:"fix"`
	Fatal     bool   `json:"fatal,omitempty"`
}

type kitRubric struct {
	OK          bool     `json:"ok"`
	Missing     []string `json:"missing"`
	Sections    int      `json:"sections"`
	Diagrams    int      `json:"diagrams"`
	Interactive int      `json:"interactive"`
	Quiz        int      `json:"quiz"`
	Sources     int      `json:"sources"`
	Types       []string `json:"types"`
}

type kitShot struct {
	Statement string   `json:"statement"`
	N         int      `json:"n"`
	Caption   string   `json:"caption"`
	Kind      string   `json:"kind"`
	Labels    []string `json:"labels"`
	HTML      string   `json:"html"`
}

type kitResult struct {
	Page     string       `json:"page"`
	Problems []kitProblem `json:"problems"`
	Rubric   kitRubric    `json:"rubric"`
	Shots    []kitShot    `json:"shots"` // each figure's own page, for the image check
	Rows     [][]any      `json:"rows"`
	Stats    struct {
		Reused []string `json:"reused"` // reusable figures drawn on the page
	} `json:"stats"`
}

// kitSources numbers sources.json as s1, s2 ... so the model can cite them
// by id and never writes a URL itself.
func kitSources(raw string) []kitSource {
	var in []kitSource
	_ = json.Unmarshal([]byte(raw), &in)
	for i := range in {
		in[i].ID = fmt.Sprintf("s%d", i+1)
	}
	return in
}

// componentsPrompt is the OpenUI Lang prompt, the seecode types from the
// installed skill, and the topic's notes and sources.
// kitFigure is a figure Claude Code drew with a skill, saved as
// topics/<t>/figures/<name>.html; a chat model places it with Figure(file, caption).
type kitFigure struct {
	File  string // figures/<name>.html
	Title string
	HTML  string
}

var titleRE = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// topicFigures reads the topic's skill-drawn figures: at most 4, 3 MB each.
func topicFigures(dir string) []kitFigure {
	paths, _ := filepath.Glob(filepath.Join(dir, "figures", "*.html"))
	sort.Strings(paths)
	var out []kitFigure
	for _, p := range paths {
		if len(out) == 4 {
			break
		}
		fi, err := os.Stat(p)
		if err != nil || fi.Size() > 3<<20 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		f := kitFigure{File: "figures/" + filepath.Base(p), HTML: string(b)}
		if m := titleRE.FindStringSubmatch(f.HTML); m != nil {
			f.Title = strings.TrimSpace(m[1])
		}
		out = append(out, f)
	}
	return out
}

func componentsPrompt(seecode, kind, domain, topic, level string, notes string, sources []kitSource, figures []kitFigure, reuse []reusableFigure) string {
	k, known := kitKinds[kind]
	if len(figures) > 0 { // the object is drawn already: no need to teach how to build one
		k.Docs, k.Figure = nil, false
	}
	types := seecodeTypes
	if known {
		types = k.Types
	}
	base, _ := explainKit.ReadFile("explainkit/prompt.txt")
	var b strings.Builder
	b.Write(base)
	b.WriteString("\n## seecode Diagram specs\n\nThe spec object of a Diagram is a seecode spec. Its shared fields:\n\n")
	b.WriteString(readCapped(filepath.Join(seecode, "references", "spec.md"), 6<<10))
	for _, t := range types {
		if s := readCapped(filepath.Join(seecode, "references", "types", t+".md"), 4<<10); s != "" {
			b.WriteString("\n\n" + s)
		}
	}
	for _, d := range k.Docs {
		if s := readCapped(filepath.Join(seecode, "references", d), 8<<10); s != "" {
			b.WriteString("\n\n" + s)
		}
	}
	if k.Figure {
		fig, _ := explainKit.ReadFile("explainkit/figure.md")
		b.WriteString("\n\n" + string(fig))
	}
	fmt.Fprintf(&b, "\n\n## Your task\n\nWrite the explainer for the topic %q in the domain %q, for a %s learner. Reply with only OpenUI Lang, starting with root = Page(...).\n", topic, domain, level)
	if known {
		b.WriteString("\nFor this kind of topic:\n")
		for _, r := range k.Rules {
			b.WriteString("- " + r + "\n")
		}
	}
	if len(figures) > 0 {
		b.WriteString("\n## FIGURES (already drawn by Claude Code with a skill)\n\nThe main figure is finished. Place each one once with Figure(file, caption) in the Section it explains, and write the Prose around it: what each part stands for and what to try. Do not redraw it as an isometric Diagram, and leave out the parts Table rule above. Add seecode Diagrams only for what the figure does not show.\n\n")
		for _, f := range figures {
			fmt.Fprintf(&b, "- %s: %s\n", f.File, f.Title)
		}
	}
	b.WriteString(reusablePrompt(reuse))
	b.WriteString("\n## SOURCES (cite by id)\n\n")
	for _, s := range sources {
		fmt.Fprintf(&b, "- %s: %s (%s, %s)\n", s.ID, s.Title, s.Publisher, s.Date)
	}
	b.WriteString("\n## NOTES\n\n" + notes)
	return b.String()
}

// repairPrompt turns the compiler's problems into a request for patches: in
// OpenUI Lang the last definition of a name wins, so the fix is appended.
func repairPrompt(r kitResult) string {
	var b strings.Builder
	b.WriteString("The page did not compile cleanly. Fix only what is listed below.\n\n")
	for _, p := range r.Problems {
		at := p.Statement
		if at == "" {
			at = "(page)"
		}
		fmt.Fprintf(&b, "- %s [%s]: %s", at, p.Code, p.Msg)
		if p.Fix != "" {
			b.WriteString(". Fix: " + p.Fix)
		}
		b.WriteString("\n")
	}
	for _, m := range r.Rubric.Missing {
		b.WriteString("- the page needs " + m + "\n")
	}
	b.WriteString("\nReply with only the corrected or new statements, as complete lines (`name = ...`), keeping the names of the statements you fix. If you add a statement, also restate the statement that references it. Do not repeat statements that are fine.")
	return b.String()
}

var errNoNode = errors.New("components mode needs Node.js 20 or newer on PATH")

// compileExplainer runs compile.mjs on the model's OpenUI Lang.
func compileExplainer(ctx context.Context, source, seecode string, meta map[string]string, sources []kitSource, require [][]string, mapping bool, figures []kitFigure, reuse []reusableFigure) (kitResult, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return kitResult{}, errNoNode
	}
	dir, err := kitDir()
	if err != nil {
		return kitResult{}, err
	}
	figs := map[string]string{}
	for _, f := range figures {
		figs[f.File] = f.HTML
	}
	in, _ := json.Marshal(map[string]any{"source": source, "seecode": seecode, "meta": meta, "sources": sources, "require": require, "mapping": mapping, "figures": figs, "reusable": reusableForCompile(reuse)})
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, filepath.Join(dir, "compile.mjs"))
	cmd.Stdin = bytes.NewReader(in)
	cmd.Env = append(os.Environ(), "OPENUI_TELEMETRY_DISABLED=1", "DO_NOT_TRACK=1", "NODE_NO_WARNINGS=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return kitResult{}, fmt.Errorf("the page compiler failed: %v: %s", err, clip(errb.String(), 400))
	}
	var r kitResult
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		return kitResult{}, fmt.Errorf("the page compiler printed no result: %s", clip(errb.String(), 400))
	}
	return r, nil
}
