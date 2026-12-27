package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// --- Reusable figures: drawn once by Claude, used by any model ---
//
// A reusable figure is a folder figures/<name>/ holding
//
//	figure.json  name, title, what it explains, the kinds of topic it fits,
//	             its props as a JSON Schema, and an example
//	figure.mjs   model(props) the numbers, render(props, kit) one offline page
//	LICENSE      MIT, like the harness
//
// The harness ships general ones (explainkit/figures); a domain adds its own
// in <domain>/figures/, which win over the harness's by name. In Components
// mode the model places one with Figure(name, caption, props): the compiler
// checks the props against the schema and draws it, so a model that cannot
// draw still gets a figure that was built and tested to be right.

type reusableFigure struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Fits        string          `json:"fits"`
	Kinds       []string        `json:"kinds"`
	Props       json.RawMessage `json:"props"`
	Example     json.RawMessage `json:"example"`
	Dir         string          `json:"-"`
	From        string          `json:"from"` // harness | domain
}

var figureNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)

// readFigures lists the figures in one figures folder.
func readFigures(root, from string) []reusableFigure {
	dirs, _ := filepath.Glob(filepath.Join(root, "*", "figure.json"))
	var out []reusableFigure
	for _, p := range dirs {
		dir := filepath.Dir(p)
		var f reusableFigure
		if json.Unmarshal([]byte(readCapped(p, 64<<10)), &f) != nil || f.Name != filepath.Base(dir) || !figureNameRE.MatchString(f.Name) || len(f.Props) == 0 {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "figure.mjs")); err != nil {
			continue
		}
		f.Dir, f.From = dir, from
		out = append(out, f)
	}
	return out
}

// reusableFigures lists the harness's figures and the domain's, the domain's
// winning by name; with a kind, only those that fit it.
func reusableFigures(domainDir, kind string) []reusableFigure {
	byName := map[string]reusableFigure{}
	if kd, err := kitDir(); err == nil {
		for _, f := range readFigures(filepath.Join(kd, "figures"), "harness") {
			byName[f.Name] = f
		}
	}
	if domainDir != "" {
		for _, f := range readFigures(filepath.Join(domainDir, "figures"), "domain") {
			byName[f.Name] = f
		}
	}
	var out []reusableFigure
	for _, f := range byName {
		if kind == "" || len(f.Kinds) == 0 || containsStr(f.Kinds, kind) {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// reusablePrompt is the REUSABLE FIGURES part of the Components prompt.
func reusablePrompt(figs []reusableFigure) string {
	if len(figs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## REUSABLE FIGURES (built and tested; you give the numbers)\n\n" +
		"Each of these is a finished, interactive figure. If one fits the idea, make it the page's main figure with " +
		"Figure(name, caption, props): props is an object of the values its schema lists, taken from the worked example in the notes, " +
		"so the figure shows exactly the page's numbers. It then replaces the isometric Diagram and its parts Table. " +
		"Say in the Prose what each part stands for and what to try. Use one only if it fits; otherwise build the Diagram as above.\n")
	for _, f := range figs {
		fmt.Fprintf(&b, "\n### %s: %s\n%s\nFits: %s\nprops schema: %s\n", f.Name, f.Title, f.Description, f.Fits, compactJSON(f.Props))
		if len(f.Example) > 0 {
			fmt.Fprintf(&b, "Example: fig = Figure(%q, \"<caption>\", %s)\n", f.Name, compactJSON(f.Example))
		}
	}
	return b.String()
}

func compactJSON(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// reusableForCompile is what compile.mjs needs of each figure.
func reusableForCompile(figs []reusableFigure) map[string]any {
	out := map[string]any{}
	for _, f := range figs {
		out[f.Name] = map[string]any{"dir": f.Dir, "props": f.Props}
	}
	return out
}

// kitFiles are the harness's figure kit, copied into a domain's figures/
// folder so a figure made there runs and tests on its own.
var figureKitFiles = []string{"kit.mjs", "expr.mjs", "props.mjs", "LICENSE"}

const kitNote = "// Copied by the harness from its figure kit; it is replaced when you make a figure. Do not edit.\n"

// handleFigures serves
//
//	GET  /api/craft/figures?domain=              the figures a page can use
//	GET  /api/craft/figures/preview?domain=&name= one drawn from its example
//	POST /api/craft/figures/kit {domain}          the kit into <domain>/figures/
func (rt *Runtime) handleFigures(w http.ResponseWriter, r *http.Request) {
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	domain := r.URL.Query().Get("domain")
	if r.Method == http.MethodPost {
		var req struct{ Domain string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		domain = req.Domain
	}
	ddir := ""
	if domain != "" {
		if !slugRE.MatchString(domain) {
			http.Error(w, "bad domain", http.StatusBadRequest)
			return
		}
		ddir = filepath.Join(root, domain)
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/craft/figures":
		figs := reusableFigures(ddir, "")
		if figs == nil {
			figs = []reusableFigure{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"figures": figs})
	case r.Method == http.MethodGet && r.URL.Path == "/api/craft/figures/preview":
		name := r.URL.Query().Get("name")
		var fig *reusableFigure
		for _, f := range reusableFigures(ddir, "") {
			if f.Name == name {
				fig = &f
				break
			}
		}
		if fig == nil {
			http.Error(w, "no such figure", http.StatusNotFound)
			return
		}
		page, err := previewFigure(r.Context(), fig.Dir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		// drawn from the figure's own code: shown only in a sandboxed frame
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	case r.Method == http.MethodPost && r.URL.Path == "/api/craft/figures/kit":
		if ddir == "" {
			http.Error(w, "domain is required", http.StatusBadRequest)
			return
		}
		if _, err := os.Stat(filepath.Join(ddir, "curriculum.json")); err != nil {
			http.Error(w, "no such domain", http.StatusNotFound)
			return
		}
		kd, err := kitDir()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		dst := filepath.Join(ddir, "figures")
		if err := os.MkdirAll(dst, 0o755); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for _, f := range figureKitFiles {
			b, err := os.ReadFile(filepath.Join(kd, "figures", f))
			if err == nil {
				if strings.HasSuffix(f, ".mjs") {
					b = append([]byte(kitNote), b...)
				}
				err = os.WriteFile(filepath.Join(dst, f), b, 0o644)
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"dir": dst, "files": figureKitFiles})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func previewFigure(ctx context.Context, dir string) (string, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return "", errNoNode
	}
	kd, err := kitDir()
	if err != nil {
		return "", err
	}
	in, _ := json.Marshal(map[string]any{"dir": dir})
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, filepath.Join(kd, "figures", "preview.mjs"))
	cmd.Stdin = bytes.NewReader(in)
	cmd.Env = append(os.Environ(), "NODE_NO_WARNINGS=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("the figure could not be drawn: %s", clip(strings.TrimSpace(errb.String()), 400))
	}
	return out.String(), nil
}
