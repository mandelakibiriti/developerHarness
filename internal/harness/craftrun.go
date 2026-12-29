package harness

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// --- /api/craft/explain and /api/craft/page: make a topic's explainer with
// the model chosen in the harness, then show it ---

// explainerCSP lets the page run its own inline script, in an opaque origin
// that cannot reach the harness API, and load nothing from the network.
const explainerCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; " +
	"style-src 'unsafe-inline'; img-src data:; font-src data:"

// explainerRE names a topic's explainer pages: explainer.html, the one that
// is published, and explainer-2.html, explainer-3.html ... written after it.
var explainerRE = regexp.MustCompile(`^explainer(-[0-9]{1,4})?\.html$`)

// figureFileRE names a skill-drawn figure in a topic's figures folder.
var figureFileRE = regexp.MustCompile(`^figures/[a-z0-9][a-z0-9._-]{0,60}\.html$`)

// explainerVersions lists a topic's pages oldest first: explainer.html, explainer-2.html, ...
// publish.sh orders them the same way, so "version N" means the same page everywhere.
func explainerVersions(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var nums []int
	out := []string{}
	for _, e := range entries {
		m := explainerRE.FindStringSubmatch(e.Name())
		switch {
		case m == nil || e.IsDir():
		case m[1] == "":
			out = append(out, e.Name())
		default:
			n, _ := strconv.Atoi(m[1][1:])
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	for _, n := range nums {
		out = append(out, "explainer-"+strconv.Itoa(n)+".html")
	}
	return out
}

// nextExplainer is the first free name: explainer.html, then explainer-2.html ...
// A page once written is never replaced (append only).
func nextExplainer(dir string) string {
	for n := 1; n < 10000; n++ {
		name := "explainer.html"
		if n > 1 {
			name = "explainer-" + strconv.Itoa(n) + ".html"
		}
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			return name
		}
	}
	return ""
}

// topicDir is the topic's folder, built from names only.
func topicDir(domain, topic string) (string, bool) {
	root, err := knowledgeRoot()
	if err != nil || !slugRE.MatchString(domain) || !slugRE.MatchString(topic) {
		return "", false
	}
	return filepath.Join(root, domain, "topics", topic), true
}

// readCapped reads at most max bytes of a file; a missing file is "".
func readCapped(path string, max int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(b) > max {
		b = b[:max]
	}
	return string(b)
}

// htmlPage cuts the HTML document out of a model reply, or "" if there is none.
func htmlPage(reply string) string {
	low := strings.ToLower(reply)
	start := strings.Index(low, "<!doctype html")
	if start < 0 {
		start = strings.Index(low, "<html")
	}
	end := strings.LastIndex(low, "</html>")
	if start < 0 || end < start {
		return ""
	}
	return reply[start : end+len("</html>")]
}

// hasFigure: an explainer must show the idea, not only tell it.
func hasFigure(page string) bool {
	low := strings.ToLower(page)
	return strings.Contains(low, "<svg") || strings.Contains(low, "<canvas")
}

func (rt *Runtime) handleCraftExplain(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Domain, Topic, Prompt, Provider, Model string
		Mode, Kind, Level                      string // Mode "components": OpenUI Lang + seecode; else free HTML
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	dir, ok := topicDir(req.Domain, req.Topic)
	if !ok || (req.Mode != "components" && strings.TrimSpace(req.Prompt) == "") {
		http.Error(w, "domain, topic and prompt are required", http.StatusBadRequest)
		return
	}
	notes := readCapped(filepath.Join(dir, "notes.md"), 64<<10)
	if strings.TrimSpace(notes) == "" {
		http.Error(w, "no notes.md for this topic yet: research it first", http.StatusBadRequest)
		return
	}
	if g := graphDigest(dir, req.Topic); g != "" {
		notes += "\n\n" + g
	}
	if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
		http.Error(w, "no API key configured: add one in Settings", http.StatusBadRequest)
		return
	}
	if req.Mode == "components" {
		rt.explainWithComponents(w, r, req.Domain, req.Topic, req.Kind, req.Level, req.Provider, req.Model, dir, notes)
		return
	}
	msg := req.Prompt + "\n\nYou cannot run skills or open files here: everything you need is below. " +
		"Reply with only the complete HTML document, from <!DOCTYPE html> to </html>. " +
		"Inline all CSS and JavaScript; load nothing from the network.\n\n" +
		"=== notes.md ===\n" + notes + "\n\n=== sources.json ===\n" + readCapped(filepath.Join(dir, "sources.json"), 32<<10)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	reply, meta, err := rt.chatCall(ctx, "explainer", req.Provider, req.Model, compiler.Request{}, []llm.Message{{Role: "user", Content: msg}})
	if err != nil {
		http.Error(w, "the model call failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	page := htmlPage(reply)
	if page == "" {
		http.Error(w, "the model did not reply with an HTML page; nothing was written", http.StatusBadGateway)
		return
	}
	if !hasFigure(page) {
		http.Error(w, "the model wrote a text-only page (no SVG or canvas figure); nothing was written. Try Run with Claude Code, which uses the skill, or a larger model", http.StatusBadGateway)
		return
	}
	rt.writeExplainer(w, req.Domain, req.Topic, dir, page, meta, nil)
}

// saveExplainer stamps the page with the model that wrote it and adds it as
// the next version; it never replaces a page. It returns the file name and
// what the event and the reply carry.
func (rt *Runtime) saveExplainer(domain, topic, dir, page string, meta callMeta, extra map[string]any) (string, map[string]any, int, error) {
	page = stampPage(page, meta, time.Now())
	name := nextExplainer(dir)
	if name == "" {
		return "", nil, http.StatusConflict, errors.New("too many explainer versions")
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // never over an existing page
	if err != nil {
		return "", nil, http.StatusConflict, err
	}
	_, err = f.Write([]byte(page))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", nil, http.StatusInternalServerError, err
	}
	data := map[string]any{"domain": domain, "topic": topic, "file": name, "bytes": len(page),
		"call": meta.Call, "provider": meta.Provider, "model": meta.Model}
	resp := map[string]any{"file": name, "bytes": len(page), "model": meta.Model}
	for k, v := range extra {
		data[k], resp[k] = v, v
	}
	rt.log.Append(events.Event{Ev: "explainer-written", Tool: "learn", Data: data})
	return name, resp, 0, nil
}

func (rt *Runtime) writeExplainer(w http.ResponseWriter, domain, topic, dir, page string, meta callMeta, extra map[string]any) {
	_, resp, code, err := rt.saveExplainer(domain, topic, dir, page, meta, extra)
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// explainerRounds caps the repair rounds after the first draft.
const explainerRounds = 3

// explainWithComponents asks the model for the page in OpenUI Lang, compiles
// it with the seecode skill, and sends the problems back until it is clean.
func (rt *Runtime) explainWithComponents(w http.ResponseWriter, r *http.Request, domain, topic, kind, level, provider, model, dir, notes string) {
	resp, code, err := rt.componentsExplainer(r.Context(), domain, topic, kind, level, provider, model, dir, notes, "")
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// componentsExplainer writes one explainer version in Components mode and
// returns what writeExplainer would reply, or an error with its HTTP status.
// comment is a reviewer's request for this version, if any.
func (rt *Runtime) componentsExplainer(ctx context.Context, domain, topic, kind, level, provider, model, dir, notes, comment string) (map[string]any, int, error) {
	seecode := findSeecode(filepath.Dir(filepath.Dir(dir)))
	if seecode == "" {
		return nil, http.StatusBadRequest, errors.New("components mode draws figures with the seecode skill, which is not installed: install it from Learn > Explainer skills")
	}
	if _, err := exec.LookPath("node"); err != nil {
		return nil, http.StatusBadRequest, errNoNode
	}
	if level == "" {
		level = "beginner"
	}
	sources := kitSources(readCapped(filepath.Join(dir, "sources.json"), 32<<10))
	meta := map[string]string{"domain": domain, "topic": topic, "level": level, "kind": kind, "date": time.Now().Format("2006-01-02")}
	require, mapping := kitKinds[kind].Require, kitKinds[kind].Mapping
	figures := topicFigures(dir)
	reuse := reusableFigures(filepath.Dir(filepath.Dir(dir)), kind)
	if len(figures) > 0 { // Claude drew the object; the model writes the page around it
		require, mapping = nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	prompt := componentsPrompt(seecode, kind, domain, topic, level, notes, sources, figures, reuse)
	if strings.TrimSpace(comment) != "" {
		prompt += "\n\n## The reviewer asked for these changes to the last version\n\n" + comment
	}
	msgs := []llm.Message{{Role: "user", Content: prompt}}
	source, call, err := rt.chatCall(ctx, "explainer", provider, model, compiler.Request{}, msgs)
	if err != nil {
		return nil, http.StatusBadGateway, errors.New("the model call failed: " + err.Error())
	}
	res, err := compileExplainer(ctx, source, seecode, meta, sources, require, mapping, figures, reuse)
	rounds := 0
	for err == nil && rounds < explainerRounds && (len(res.Problems) > 0 || !res.Rubric.OK) {
		rounds++
		msgs = append(msgs, llm.Message{Role: "assistant", Content: source}, llm.Message{Role: "user", Content: repairPrompt(res)})
		patch, _, perr := rt.chatCall(ctx, "explainer-repair", provider, model, compiler.Request{}, msgs)
		if perr != nil {
			break // keep the best page so far
		}
		source += "\n" + strings.TrimSpace(stripFence(patch))
		msgs[len(msgs)-2].Content = source
		res, err = compileExplainer(ctx, source, seecode, meta, sources, require, mapping, figures, reuse)
	}
	// A model that can see looks at the figures of a clean page; what it
	// finds gets one repair round, kept only if the page stays clean.
	var seen map[string]any
	if err == nil && res.Rubric.OK && len(res.Problems) == 0 && res.Page != "" {
		var found []kitProblem
		found, seen = rt.checkFigures(ctx, res)
		if len(found) > 0 {
			ask := res
			ask.Problems = found
			msgs = append(msgs, llm.Message{Role: "assistant", Content: source}, llm.Message{Role: "user", Content: repairPrompt(ask)})
			if patch, _, perr := rt.chatCall(ctx, "explainer-repair", provider, model, compiler.Request{}, msgs); perr == nil {
				next := source + "\n" + strings.TrimSpace(stripFence(patch))
				if r2, e2 := compileExplainer(ctx, next, seecode, meta, sources, require, mapping, figures, reuse); e2 == nil && r2.Rubric.OK && len(r2.Problems) == 0 && r2.Page != "" {
					res, source = r2, next
					seen["repaired"] = true
				}
			}
			if seen["repaired"] == nil {
				seen["repaired"] = false
				seen["found"] = found // kept the page; say what was seen
			}
		}
	}
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	if !res.Rubric.OK || res.Page == "" {
		return nil, http.StatusBadGateway, errors.New("after " + strconv.Itoa(rounds) + " repair rounds the page still lacks " + strings.Join(res.Rubric.Missing, ", ") + "; nothing was written")
	}
	_, resp, code, err := rt.saveExplainer(domain, topic, dir, res.Page, call, map[string]any{
		"mode": "components", "kind": kind, "rounds": rounds, "problems_left": len(res.Problems), "rubric": res.Rubric, "figures": len(figures), "reused": res.Stats.Reused, "image_check": seen,
	})
	return resp, code, err
}

var fenceRE = regexp.MustCompile("(?m)^```[\\w-]*\\s*$")

// stripFence drops markdown code fences some models put around code.
func stripFence(s string) string { return fenceRE.ReplaceAllString(s, "") }

// handleCraftPage serves a topic's explainer.html for the Learn tab's preview.
func (rt *Runtime) handleCraftPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir, ok := topicDir(r.URL.Query().Get("domain"), r.URL.Query().Get("topic"))
	if !ok {
		http.Error(w, "bad domain or topic", http.StatusBadRequest)
		return
	}
	name := r.URL.Query().Get("file")
	if name == "" {
		name = "explainer.html"
	}
	if !explainerRE.MatchString(name) && !figureFileRE.MatchString(name) {
		http.Error(w, "bad file name", http.StatusBadRequest)
		return
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		http.Error(w, "no "+name+" yet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", explainerCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

var headRE = regexp.MustCompile(`(?i)<head[^>]*>`)

// stampPage records in the page which model wrote it and in which call,
// because a model's own "model:" line is whatever it chose to write.
func stampPage(page string, m callMeta, at time.Time) string {
	tag := `<meta name="harness-generated-by" content="` + html.EscapeString(m.Provider+"/"+m.Model+" · harness Explain · call "+m.Call+" · "+at.UTC().Format(time.RFC3339)) + `">`
	if loc := headRE.FindStringIndex(page); loc != nil {
		return page[:loc[1]] + "\n" + tag + page[loc[1]:]
	}
	return tag + "\n" + page
}
