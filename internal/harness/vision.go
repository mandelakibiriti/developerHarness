package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// --- The image check: a model that can see looks at each figure ---
//
// A model that writes a page cannot see its figures. When you choose a vision
// model (Settings › Check figures), each figure of a compiled explainer is
// opened in a headless browser, photographed, and shown to that model with
// its caption and labels: "what is missing, hidden, cut off or wrong?". What
// it finds joins the repair round like any compiler problem. Off until you
// choose a model; skipped when no Chrome, Edge or Chromium is installed.
//
//	GET /api/llm/vision   {provider, model, browser}
//	PUT /api/llm/vision   {provider, model}   an empty model turns it off

type visionChoice struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (rt *Runtime) visionPath() string { return filepath.Join(rt.home, "vision.json") }

// visionFallback is Claude, where there is a key that reaches it: Claude
// direct, else OpenCode Go's Claude Haiku (on the subscription).
func (rt *Runtime) visionFallback(v visionChoice) (provider, model string) {
	for _, c := range []visionChoice{{"claude", "claude-haiku-5-5"}, {"opencode-go", "claude-haiku-5-5"}} {
		if c != v && rt.keyFor(c.Provider) != "" {
			return c.Provider, c.Model
		}
	}
	return "", ""
}

func (rt *Runtime) vision() visionChoice {
	var v visionChoice
	_ = json.Unmarshal([]byte(readCapped(rt.visionPath(), 4<<10)), &v)
	return v
}

func (rt *Runtime) handleVision(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var v visionChoice
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&v) != nil || len(v.Model) > 200 {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		v.Model = strings.TrimSpace(v.Model)
		if v.Model != "" {
			if _, ok := llm.Lookup(v.Provider); !ok {
				http.Error(w, "unknown provider", http.StatusBadRequest)
				return
			}
			if rt.keyFor(v.Provider) == "" {
				http.Error(w, "add a key for "+v.Provider+" first", http.StatusBadRequest)
				return
			}
		} else {
			v = visionChoice{}
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		if err := os.MkdirAll(rt.home, 0o755); err == nil {
			err = os.WriteFile(rt.visionPath(), append(b, '\n'), 0o644)
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	v := rt.vision()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"provider": v.Provider, "model": v.Model, "browser": homeRel(findBrowser())})
}

var browserOnce struct {
	sync.Once
	path string
}

// findBrowser finds a Chromium-based browser to take screenshots with:
// HARNESS_BROWSER, else Chrome, Chromium, Edge or Brave where they install.
func findBrowser() string {
	if p := os.Getenv("HARNESS_BROWSER"); p != "" {
		return p
	}
	browserOnce.Do(func() {
		var cands []string
		switch runtime.GOOS {
		case "darwin":
			for _, a := range []string{"Google Chrome", "Chromium", "Microsoft Edge", "Brave Browser"} {
				cands = append(cands, "/Applications/"+a+".app/Contents/MacOS/"+a)
			}
		case "windows":
			for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
				if base != "" {
					cands = append(cands, filepath.Join(base, `Google\Chrome\Application\chrome.exe`), filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`))
				}
			}
		}
		for _, c := range cands {
			if _, err := os.Stat(c); err == nil {
				browserOnce.path = c
				return
			}
		}
		for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"} {
			if p, err := exec.LookPath(n); err == nil {
				browserOnce.path = p
				return
			}
		}
	})
	return browserOnce.path
}

// screenshot opens one figure page in a headless browser, offline, and
// returns it as a PNG.
func screenshot(ctx context.Context, browser, html string, width, height int) ([]byte, error) {
	dir, err := os.MkdirTemp("", "harness-shot-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	page, png := filepath.Join(dir, "figure.html"), filepath.Join(dir, "figure.png")
	if err := os.WriteFile(page, []byte(html), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--host-resolver-rules=MAP * ~NOTFOUND", // a figure loads nothing
		"--user-data-dir="+filepath.Join(dir, "profile"), "--virtual-time-budget=2500",
		fmt.Sprintf("--window-size=%d,%d", width, height), "--screenshot="+png, "file://"+filepath.ToSlash(page)+"#theme=light")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("the browser could not take the picture: %v: %s", err, clip(strings.TrimSpace(string(out)), 200))
	}
	b, err := os.ReadFile(png)
	if err != nil || len(b) < 100 {
		return nil, errors.New("the browser took no picture")
	}
	return b, nil
}

// visionPrompt asks about one figure.
func visionPrompt(s kitShot, rows [][]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This picture is Fig %d of an explainer page for learners. Its caption: %q.\n", s.N, s.Caption)
	if len(s.Labels) > 0 {
		fmt.Fprintf(&b, "It should show these labelled parts: %s.\n", strings.Join(s.Labels, "; "))
	}
	if len(rows) > 0 {
		b.WriteString("The page's tables say:\n")
		for _, r := range rows {
			cells := make([]string, len(r))
			for i, c := range r {
				cells[i] = fmt.Sprint(c)
			}
			b.WriteString("- " + strings.Join(cells, " | ") + "\n")
		}
	}
	b.WriteString("\nLook at the picture. List only problems a reader would notice: a part the caption or labels name that is missing, hidden behind another or cut off at an edge; text that overlaps or cannot be read; a value or position that disagrees with the caption or the tables. " +
		"Do not comment on style. Reply with only JSON: {\"problems\": [\"...\"]}, an empty list if the figure looks right.")
	return b.String()
}

// checkFigures photographs each figure and asks the vision model about it.
// It returns the problems found and what it did, for the reply and the log.
func (rt *Runtime) checkFigures(ctx context.Context, res kitResult) ([]kitProblem, map[string]any) {
	v := rt.vision()
	if v.Model == "" || len(res.Shots) == 0 {
		return nil, nil
	}
	info := map[string]any{"model": v.Model}
	browser := findBrowser()
	if browser == "" {
		info["skipped"] = "no Chrome, Edge or Chromium to take pictures with"
		return nil, info
	}
	var problems []kitProblem
	checked := 0
	for _, s := range res.Shots {
		if checked == 4 { // a bound on cost: the main figures come first
			break
		}
		png, err := screenshot(ctx, browser, s.HTML, 760, 900)
		if err != nil {
			info["error"] = err.Error()
			break
		}
		checked++
		msgs := []llm.Message{{Role: "user", Content: visionPrompt(s, res.Rows), Images: [][]byte{png}}}
		reply, _, err := rt.chatCall(ctx, "figure-check", v.Provider, v.Model, compiler.Request{}, msgs)
		if err != nil && ctx.Err() == nil {
			// the chosen model failed (an outage, a limit): Claude looks instead
			if fp, fm := rt.visionFallback(v); fm != "" {
				rt.log.Append(events.Event{Ev: "figure-check-fallback", Tool: "llm", Data: map[string]any{"from": v.Model, "to": fm, "error": clip(err.Error(), 200)}})
				info["fallback"] = fm
				v = visionChoice{Provider: fp, Model: fm}
				reply, _, err = rt.chatCall(ctx, "figure-check", fp, fm, compiler.Request{}, msgs)
			}
		}
		if err != nil {
			info["error"] = err.Error()
			break
		}
		var out struct{ Problems []string }
		if raw, err := extractJSON(reply); err == nil {
			_ = json.Unmarshal(raw, &out)
		}
		for _, p := range out.Problems {
			if p = strings.TrimSpace(p); p != "" && len(problems) < 8 {
				problems = append(problems, kitProblem{Statement: s.Statement, Code: "image-check",
					Msg: fmt.Sprintf("Fig %d, seen by %s: %s", s.N, v.Model, clip(p, 300)), Fix: "change the figure's spec or props so every part is visible and agrees with the caption and tables"})
			}
		}
	}
	info["figures"], info["problems"] = checked, len(problems)
	return problems, info
}
