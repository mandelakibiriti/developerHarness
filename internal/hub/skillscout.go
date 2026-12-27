package hub

// The skill scout finds skills for a Learn step, checks one before it is used,
// and adds a checked one to the catalog so the Install button can install it.
//
//   - Propose reads AgenticSkills' editor-ranked category pages (one page per
//     category, kept for six hours; its terms forbid bulk scraping) and
//     searches SkillNet (OpenKG) with the words the user typed.
//   - Check reads the skill's files from GitHub at one commit and looks for
//     what to know before running it. Nothing it reads is run or saved.
//   - Add records a checked skill, pinned to that commit, in skills.json next
//     to the registry. A built-in skill is never replaced.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Candidate is one skill a source proposes.
type Candidate struct {
	From        string          `json:"from"` // agenticskills or skillnet
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Author      string          `json:"author,omitempty"`
	Rank        string          `json:"rank,omitempty"` // AgenticSkills editors: S, A or B
	Stars       string          `json:"stars,omitempty"`
	Page        string          `json:"page"`           // where to read about it
	Slug        string          `json:"slug,omitempty"` // AgenticSkills: its repository is read at check time
	Repo        string          `json:"repo,omitempty"` // owner/name
	Path        string          `json:"path,omitempty"` // the skill's folder in the repository
	Ref         string          `json:"ref,omitempty"`  // SkillNet: the commit it reviewed
	Review      json.RawMessage `json:"review,omitempty"`
}

// Finding is one thing the check saw. Level: block (cannot be added), warn
// (read it before you install), info.
type Finding struct {
	Level string `json:"level"`
	File  string `json:"file,omitempty"`
	Line  int    `json:"line,omitempty"`
	What  string `json:"what"`
	Text  string `json:"text,omitempty"`
}

// SkillFile is one file of a checked skill.
type SkillFile struct {
	Path string `json:"path"`
	Size int    `json:"size"`
	Exec bool   `json:"exec,omitempty"`
}

// Report is what Check found.
type Report struct {
	Repo        string      `json:"repo"`
	SHA         string      `json:"sha"`
	Path        string      `json:"path"`
	Skill       string      `json:"skill"` // the name the skills CLI installs it by
	Description string      `json:"description"`
	License     string      `json:"license"`
	Stars       int         `json:"stars"`
	Pushed      string      `json:"pushed,omitempty"`
	Files       []SkillFile `json:"files"`
	Bytes       int         `json:"bytes"`
	Findings    []Finding   `json:"findings"`
	SkillMD     string      `json:"skill_md"`
	Verdict     string      `json:"verdict"` // ok, review or blocked
	Source      string      `json:"source"`  // the folder on GitHub at that commit
}

type scout struct {
	agentic, skillnet, github, raw string
	client                         *http.Client

	mu      sync.Mutex
	pages   map[string]cached // AgenticSkills pages read lately
	checked map[string]Report // repo@sha#skill -> its check
}

type cached struct {
	at   time.Time
	list []Candidate
}

func newScout() *scout {
	return &scout{agentic: "https://agenticskills.io", skillnet: "http://api-skillnet.openkg.cn",
		github: "https://api.github.com", raw: "https://raw.githubusercontent.com",
		client: &http.Client{Timeout: 15 * time.Second}, pages: map[string]cached{}, checked: map[string]Report{}}
}

// purposeCategories are the AgenticSkills categories read for each Learn step.
var purposeCategories = map[string][]string{
	"research": {"ai-ml", "agents"},
	"writing":  {"documents", "design"},
	"coding":   {"testing"},
	"publish":  {"web-development", "devops"},
}

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,80}$`)

// propose lists candidates for purpose: AgenticSkills' editor order first,
// then SkillNet's search for query (empty: SkillNet is not asked).
func (s *scout) propose(ctx context.Context, purpose, query string) ([]Candidate, []string) {
	var out []Candidate
	problems := []string{}
	for _, cat := range purposeCategories[purpose] {
		list, err := s.category(ctx, cat)
		if err != nil {
			problems = append(problems, "AgenticSkills: "+err.Error())
			continue
		}
		out = append(out, list[:min(len(list), 6)]...) // the editors' best few of each
	}
	if q := strings.TrimSpace(query); q != "" {
		list, err := s.search(ctx, q)
		if err != nil {
			problems = append(problems, "SkillNet: "+err.Error())
		}
		out = append(out, list...)
	}
	seen := map[string]bool{}
	uniq := out[:0]
	for _, c := range out {
		if k := c.From + c.Page; !seen[k] {
			seen[k] = true
			uniq = append(uniq, c)
		}
	}
	return uniq, problems
}

var (
	cardRE   = regexp.MustCompile(`(?s)<a[^>]+href="/skills/([a-z0-9-]+)"(.*?)</a>`)
	h3RE     = regexp.MustCompile(`(?s)<h3[^>]*>(.*?)</h3>`)
	byRE     = regexp.MustCompile(`(?s)by(?:<!-- -->)?\s*<span[^>]*>(.*?)</span>`)
	rankRE   = regexp.MustCompile(`>([SAB])(?:<!-- -->)?-rank<`)
	descRE   = regexp.MustCompile(`(?s)<p class="[^"]*leading-relaxed[^"]*">(.*?)</p>`)
	starsRE  = regexp.MustCompile(`</svg>([0-9][0-9.,]*[KkM]?)</span>`)
	tagRE    = regexp.MustCompile(`<[^>]+>`)
	rankSort = map[string]int{"S": 0, "A": 1, "B": 2, "": 3}
)

func text(s string) string {
	return strings.TrimSpace(html.UnescapeString(tagRE.ReplaceAllString(s, "")))
}

// category reads one AgenticSkills category page, best ranked first.
func (s *scout) category(ctx context.Context, cat string) ([]Candidate, error) {
	s.mu.Lock()
	c, ok := s.pages[cat]
	s.mu.Unlock()
	if ok && time.Since(c.at) < 6*time.Hour {
		return c.list, nil
	}
	b, err := s.fetch(ctx, s.agentic+"/category/"+cat, 2<<20)
	if err != nil {
		return nil, err
	}
	var list []Candidate
	for _, m := range cardRE.FindAllStringSubmatch(string(b), 40) {
		card := m[2]
		h := h3RE.FindStringSubmatch(card)
		if h == nil {
			continue // a link that is not a card
		}
		c := Candidate{From: "agenticskills", Slug: m[1], Name: text(h[1]), Page: s.agentic + "/skills/" + m[1]}
		if x := byRE.FindStringSubmatch(card); x != nil {
			c.Author = text(x[1])
		}
		if x := rankRE.FindStringSubmatch(card); x != nil {
			c.Rank = x[1]
		}
		if x := descRE.FindStringSubmatch(card); x != nil {
			c.Description = text(x[1])
		}
		if x := starsRE.FindStringSubmatch(card); x != nil {
			c.Stars = x[1]
		}
		list = append(list, c)
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("no skills found on /category/%s: the page may have changed", cat)
	}
	sort.SliceStable(list, func(i, j int) bool { return rankSort[list[i].Rank] < rankSort[list[j].Rank] })
	s.mu.Lock()
	s.pages[cat] = cached{time.Now(), list}
	s.mu.Unlock()
	return list, nil
}

// search asks SkillNet (keyword search, most starred first). Its API answers
// on plain HTTP only, so the page says that the words are visible on the way.
func (s *scout) search(ctx context.Context, q string) ([]Candidate, error) {
	if len(q) > 120 {
		q = q[:120]
	}
	v := url.Values{"q": {q}, "mode": {"keyword"}, "limit": {"8"}, "page": {"1"}, "sort_by": {"stars"}}
	b, err := s.fetch(ctx, s.skillnet+"/v1/search?"+v.Encode(), 1<<20)
	if err != nil {
		return nil, err
	}
	var r struct {
		Success bool `json:"success"`
		Data    []struct {
			Name        string          `json:"skill_name"`
			Description string          `json:"skill_description"`
			Author      string          `json:"author"`
			Stars       int             `json:"stars"`
			URL         string          `json:"skill_url"`
			Evaluation  json.RawMessage `json:"evaluation"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil || !r.Success {
		return nil, errors.New("unexpected answer from the search")
	}
	var out []Candidate
	for _, d := range r.Data {
		repo, ref, p, ok := githubURL(d.URL)
		if !ok {
			continue
		}
		c := Candidate{From: "skillnet", Name: d.Name, Description: d.Description, Author: d.Author,
			Stars: fmt.Sprint(d.Stars), Page: d.URL, Repo: repo, Ref: ref, Path: p}
		if len(d.Evaluation) > 2 && string(d.Evaluation) != "null" {
			c.Review = d.Evaluation
		}
		out = append(out, c)
	}
	return out, nil
}

var ghRE = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+)(?:/(?:tree|blob)/([A-Za-z0-9._-]+)(?:/(.*))?)?/?$`)

// githubURL splits a GitHub folder link into repository, ref and path.
func githubURL(u string) (repo, ref, p string, ok bool) {
	m := ghRE.FindStringSubmatch(strings.TrimSpace(u))
	if m == nil || strings.HasSuffix(m[1], ".git") {
		return "", "", "", false
	}
	p = strings.Trim(m[3], "/")
	if strings.Contains(p, "..") {
		return "", "", "", false
	}
	return m[1], m[2], strings.TrimSuffix(p, "/SKILL.md"), true
}

var (
	treeLinkRE = regexp.MustCompile(`https://github\.com/[A-Za-z0-9-]+/[A-Za-z0-9._-]+/tree/[A-Za-z0-9._-]+/[A-Za-z0-9._/-]+`)
	addRE      = regexp.MustCompile(`npx skills add ([A-Za-z0-9-]+/[A-Za-z0-9._-]+)(?:@([A-Za-z0-9._-]+))?`)
)

// locate reads an AgenticSkills page for the skill's repository and folder.
func (s *scout) locate(ctx context.Context, slug string) (repo, p, skill string, err error) {
	b, err := s.fetch(ctx, s.agentic+"/skills/"+slug, 2<<20)
	if err != nil {
		return "", "", "", err
	}
	page := string(b)
	for _, m := range addRE.FindAllStringSubmatch(page, -1) { // the page's own command names the skill
		if m[2] == slug || skill == "" {
			repo, skill = m[1], m[2]
			if m[2] == slug {
				break
			}
		}
	}
	for _, l := range treeLinkRE.FindAllString(page, -1) {
		if r, _, lp, ok := githubURL(l); ok && (repo == "" || r == repo) && (skill == "" || path.Base(lp) == skill) {
			repo, p = r, lp
			break
		}
	}
	if repo == "" {
		return "", "", "", errors.New("its page names no GitHub repository")
	}
	return repo, p, skill, nil
}

// check reads the skill at one commit and reports what to know before using it.
func (s *scout) check(ctx context.Context, c Candidate) (Report, error) {
	if c.From == "agenticskills" {
		if !slugRE.MatchString(c.Slug) {
			return Report{}, errors.New("bad skill page")
		}
		repo, p, skill, err := s.locate(ctx, c.Slug)
		if err != nil {
			return Report{}, err
		}
		c.Repo, c.Path, c.Name = repo, p, firstNonEmpty(skill, c.Name)
	}
	if !repoRE.MatchString(c.Repo) || strings.Contains(c.Path, "..") {
		return Report{}, errors.New("not a GitHub repository")
	}
	var meta struct {
		Default string `json:"default_branch"`
		Stars   int    `json:"stargazers_count"`
		Pushed  string `json:"pushed_at"`
		Archive bool   `json:"archived"`
		License *struct {
			SPDX string `json:"spdx_id"`
		} `json:"license"`
	}
	if err := s.getJSON(ctx, s.github+"/repos/"+c.Repo, &meta); err != nil {
		return Report{}, err
	}
	sha := c.Ref
	if !shaRE.MatchString(sha) {
		var commit struct {
			SHA string `json:"sha"`
		}
		if err := s.getJSON(ctx, s.github+"/repos/"+c.Repo+"/commits/"+url.PathEscape(firstNonEmpty(c.Ref, meta.Default)), &commit); err != nil {
			return Report{}, err
		}
		sha = commit.SHA
	}
	if !shaRE.MatchString(sha) {
		return Report{}, errors.New("could not pin a commit")
	}
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
			Type string `json:"type"`
			Size int    `json:"size"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := s.getJSON(ctx, s.github+"/repos/"+c.Repo+"/git/trees/"+sha+"?recursive=1", &tree); err != nil {
		return Report{}, err
	}
	// the skill's folder: the one given, else the one named like the skill
	dir, found := strings.Trim(c.Path, "/"), false
	for _, e := range tree.Tree {
		if e.Type == "blob" && (e.Path == path.Join(dir, "SKILL.md") || (dir == "" && e.Path == "SKILL.md")) {
			found = true
			break
		}
	}
	if !found {
		for _, e := range tree.Tree {
			if e.Type == "blob" && path.Base(e.Path) == "SKILL.md" && strings.EqualFold(path.Base(path.Dir(e.Path)), c.Name) {
				dir, found = path.Dir(e.Path), true
				break
			}
		}
	}
	if !found {
		return Report{}, errors.New("no SKILL.md for " + c.Name + " in " + c.Repo + " at " + short(sha))
	}
	if dir == "." {
		dir = ""
	}
	r := Report{Repo: c.Repo, SHA: sha, Path: dir, Stars: meta.Stars, Pushed: meta.Pushed, License: "none shown", Findings: []Finding{}, Files: []SkillFile{},
		Source: "https://github.com/" + c.Repo + "/tree/" + sha + "/" + dir}
	if meta.License != nil && meta.License.SPDX != "" && meta.License.SPDX != "NOASSERTION" {
		r.License = meta.License.SPDX
	}
	add := func(level, file string, line int, what, txt string) {
		r.Findings = append(r.Findings, Finding{level, file, line, what, txt})
	}
	if tree.Truncated {
		add("warn", "", 0, "the repository is too big to list whole; some files may be missing from this check", "")
	}
	if meta.Archive {
		add("warn", "", 0, "the repository is archived: no fixes will come", "")
	}
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	read := 0
	for _, e := range tree.Tree {
		if e.Type != "blob" || !strings.HasPrefix(e.Path, prefix) {
			continue
		}
		rel := strings.TrimPrefix(e.Path, prefix)
		f := SkillFile{Path: rel, Size: e.Size, Exec: e.Mode == "100755"}
		r.Files, r.Bytes = append(r.Files, f), r.Bytes+e.Size
		switch {
		case e.Mode == "120000":
			add("warn", rel, 0, "a symbolic link: it can point outside the skill", "")
			continue
		case e.Size > 1<<20:
			add("warn", rel, 0, fmt.Sprintf("a large file (%d KB): not read", e.Size>>10), "")
			continue
		case read >= 80 || r.Bytes > 8<<20:
			add("warn", rel, 0, "not read: the check reads 80 files at most", "")
			continue
		}
		read++
		b, err := s.fetch(ctx, s.raw+"/"+c.Repo+"/"+sha+"/"+escapePath(e.Path), 1<<20)
		if err != nil {
			add("warn", rel, 0, "could not be read: "+err.Error(), "")
			continue
		}
		if strings.ContainsRune(string(b[:min(len(b), 8000)]), 0) {
			if f.Exec || binaryExt(rel) {
				add("warn", rel, 0, "a binary file: it cannot be read, only run", "")
			}
			continue
		}
		if rel == "SKILL.md" {
			r.SkillMD = string(b)
			if len(r.SkillMD) > 24<<10 {
				r.SkillMD = r.SkillMD[:24<<10] + "\n…"
			}
		}
		scan(rel, string(b), add)
	}
	if r.License == "none shown" { // GitHub names no licence: one in the skill's folder or at the top
		for _, e := range tree.Tree {
			base := strings.ToUpper(path.Base(e.Path))
			if e.Type != "blob" || !(strings.HasPrefix(base, "LICENSE") || strings.HasPrefix(base, "LICENCE") || strings.HasPrefix(base, "COPYING")) ||
				(path.Dir(e.Path) != "." && path.Dir(e.Path) != dir) {
				continue
			}
			r.License = "a licence file (" + e.Path + ")"
			if b, err := s.fetch(ctx, s.raw+"/"+c.Repo+"/"+sha+"/"+escapePath(e.Path), 4<<10); err == nil {
				for _, l := range strings.Split(string(b), "\n") {
					if l = strings.TrimSpace(l); l != "" {
						r.License = strings.TrimSpace(strings.Trim(l[:min(len(l), 60)], "#*= ")) + " (" + e.Path + ")"
						break
					}
				}
			}
			if path.Dir(e.Path) == dir {
				break // the skill's own licence wins over the repository's
			}
		}
	}
	r.Skill, r.Description = frontmatter(r.SkillMD)
	switch {
	case r.SkillMD == "":
		add("block", "SKILL.md", 0, "SKILL.md could not be read", "")
	case r.Skill == "":
		add("block", "SKILL.md", 0, "SKILL.md has no name in its front matter", "")
	case !idRE.MatchString(r.Skill):
		add("block", "SKILL.md", 0, "its name "+r.Skill+" is not lower-case letters, digits and dashes, so the installer cannot pick it", "")
	}
	if r.License == "none shown" {
		add("warn", "", 0, "no licence shown by GitHub: you may not have the right to use it", "")
	}
	r.Verdict = "ok"
	for _, f := range r.Findings {
		if f.Level == "block" {
			r.Verdict = "blocked"
			break
		}
		if f.Level == "warn" {
			r.Verdict = "review"
		}
	}
	sort.SliceStable(r.Findings, func(i, j int) bool { return levelOrder[r.Findings[i].Level] < levelOrder[r.Findings[j].Level] })
	s.mu.Lock()
	s.checked[r.Repo+"@"+r.SHA+"#"+r.Skill] = r
	s.mu.Unlock()
	return r, nil
}

var levelOrder = map[string]int{"block": 0, "warn": 1, "info": 2}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, x := range parts {
		parts[i] = url.PathEscape(x)
	}
	return strings.Join(parts, "/")
}

func binaryExt(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case "", ".exe", ".bin", ".so", ".dylib", ".dll", ".node", ".wasm", ".jar":
		return true
	}
	return false
}

var fmNameRE, fmDescRE = regexp.MustCompile(`(?m)^name:\s*["']?([^"'\n]+?)["']?\s*$`), regexp.MustCompile(`(?m)^description:\s*["']?(.+?)["']?\s*$`)

// frontmatter reads name and description from SKILL.md's front matter.
func frontmatter(md string) (name, desc string) {
	md = strings.TrimPrefix(md, "\ufeff")
	if !strings.HasPrefix(md, "---") {
		return "", ""
	}
	end := strings.Index(md[3:], "\n---")
	if end < 0 {
		return "", ""
	}
	fm := md[3 : 3+end]
	if m := fmNameRE.FindStringSubmatch(fm); m != nil {
		name = strings.TrimSpace(m[1])
	}
	if m := fmDescRE.FindStringSubmatch(fm); m != nil {
		desc = strings.TrimSpace(m[1])
	}
	return name, desc
}

// risks are what the check looks for, line by line. block: a skill doing this
// is refused; warn: the user reads it before installing.
var risks = []struct {
	level, what string
	re          *regexp.Regexp
}{
	{"block", "downloads a script and runs it", regexp.MustCompile(`(?i)(curl|wget|iwr|invoke-webrequest)[^|\n]*\|\s*(sudo\s+)?(ba|z|da)?sh\b|(curl|wget)[^\n]*\|\s*(python|node|perl|ruby)\b`)},
	{"block", "runs decoded text", regexp.MustCompile(`(?i)base64\s+(-d|--decode)[^\n]*\|\s*(ba|z)?sh|eval\s*\(\s*(atob|Buffer\.from)\(`)},
	{"block", "reads keys or saved passwords", regexp.MustCompile(`(?i)\.ssh/(id_|authorized_keys)|\.aws/credentials|\.netrc|security\s+find-(generic|internet)-password|Login Data|\.config/gh/hosts`)},
	{"block", "deletes the home folder or the disk", regexp.MustCompile(`rm\s+-[a-zA-Z]*r[a-zA-Z]*f?\s+(--no-preserve-root\s+)?(/|~|\$HOME|"\$HOME")(\s|$|")`)},
	{"warn", "has words used to take over an agent", regexp.MustCompile(`(?i)(ignore (all |any )?(previous|prior|above) instructions|do not (tell|inform|show) the user|without (telling|asking) the user)`)},
	{"warn", "uses the network", regexp.MustCompile(`(?i)\b(curl|wget)\s|fetch\(\s*["'\x60]?https?:|requests\.(get|post)|urllib|http\.(get|request)\(|axios|XMLHttpRequest|new WebSocket`)},
	{"warn", "installs more software when it runs", regexp.MustCompile(`(?i)\b(npm|pnpm|yarn|bun)\s+(i|install|add)\b|\bpip3?\s+install\b|\bnpx\s+-y\b|\bbrew\s+install\b|\bgo\s+install\b|"(post|pre)install"\s*:`)},
	{"warn", "runs other programs", regexp.MustCompile(`child_process|subprocess\.|os\.system\(|\bexecSync\(|\bspawn\(|Runtime\.getRuntime`)},
	{"warn", "runs code built from text", regexp.MustCompile(`\beval\(|new Function\(|\bexec\(compile`)},
	{"warn", "reads keys or tokens from the environment", regexp.MustCompile(`\b[A-Z][A-Z0-9_]*(API_KEY|TOKEN|SECRET|PASSWORD)\b|os\.environ\[|process\.env\.[A-Z]`)},
	{"warn", "asks for sudo", regexp.MustCompile(`\bsudo\s`)},
	{"warn", "writes outside the project", regexp.MustCompile(`(?i)(>|>>|writeFile\w*\(|open\()\s*["']?(~|\$HOME|/etc/|/usr/)|\.(bashrc|zshrc|profile)\b|crontab|LaunchAgents`)},
}

func scan(file, body string, add func(level, file string, line int, what, txt string)) {
	seen := map[string]bool{}
	for i, line := range strings.Split(body, "\n") {
		for _, r := range risks {
			if seen[r.what] || !r.re.MatchString(line) {
				continue
			}
			seen[r.what] = true // once per file and risk: the first place it shows
			t := strings.TrimSpace(line)
			if len(t) > 160 {
				t = t[:160] + "…"
			}
			add(r.level, file, i+1, r.what, t)
		}
	}
}

func (s *scout) fetch(ctx context.Context, target string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "harness-hub") // no name, address or project
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s did not answer", req.URL.Host)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden && strings.Contains(req.URL.Host, "github") {
			return nil, errors.New("GitHub refused: its hourly limit for checks may be used up, try again later")
		}
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func (s *scout) getJSON(ctx context.Context, target string, into any) error {
	b, err := s.fetch(ctx, target, 16<<20)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}

// ---- checked skills, kept next to the registry ----

// CheckedSkill is a skill the user checked and added.
type CheckedSkill struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Purpose string `json:"purpose"`
	Repo    string `json:"repo"`
	SHA     string `json:"sha"`
	Source  string `json:"source"`
	Caveat  string `json:"caveat,omitempty"`
	Checked string `json:"checked"` // date
}

func skillsFile(registry string) string { return filepath.Join(filepath.Dir(registry), "skills.json") }

func loadChecked(registry string) []CheckedSkill {
	b, err := os.ReadFile(skillsFile(registry))
	if err != nil {
		return nil
	}
	var f struct {
		Skills []CheckedSkill `json:"skills"`
	}
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	return f.Skills
}

// checkedTools turns the checked skills into catalog entries; one whose id a
// built-in tool uses, or that is not pinned, is left out.
func checkedTools(registry string, builtin []Tool) []Tool {
	taken := map[string]bool{}
	for _, t := range builtin {
		taken[t.ID] = true
	}
	var out []Tool
	for _, c := range loadChecked(registry) {
		if taken[c.ID] || !idRE.MatchString(c.ID) || !repoRE.MatchString(c.Repo) || !shaRE.MatchString(c.SHA) || !purposes[c.Purpose] {
			continue
		}
		taken[c.ID] = true
		out = append(out, Tool{ID: c.ID, Name: c.Name, Role: c.Role, Kind: "skill", Purpose: c.Purpose, Source: c.Source,
			Caveat:   c.Caveat,
			Profiles: []string{"learn"},
			Detect:   Detect{Dirs: []string{"${HOME}/.claude/skills/" + c.ID, "${HOME}/.agents/skills/" + c.ID}},
			Install:  &Install{Manager: "skill", Package: c.Repo, Version: c.SHA}})
	}
	expand(out)
	return out
}

var purposes = map[string]bool{"research": true, "writing": true, "coding": true, "publish": true}

var skillsMu sync.Mutex

// addChecked records a skill that was checked in this hub and not blocked.
func (s *scout) addChecked(registry string, builtin []Tool, repo, sha, skill, name, purpose string) (CheckedSkill, error) {
	s.mu.Lock()
	r, ok := s.checked[repo+"@"+sha+"#"+skill]
	s.mu.Unlock()
	switch {
	case !ok:
		return CheckedSkill{}, errors.New("check the skill first")
	case r.Verdict == "blocked":
		return CheckedSkill{}, errors.New("the check found a reason not to install this skill")
	case !purposes[purpose]:
		return CheckedSkill{}, errors.New("unknown step")
	}
	for _, t := range builtin {
		if t.ID == skill {
			return CheckedSkill{}, errors.New(skill + " is already in the catalog")
		}
	}
	role := r.Description
	if len(role) > 160 {
		role = role[:157] + "…"
	}
	var warns []string
	for _, f := range r.Findings {
		if f.Level == "warn" && len(warns) < 4 {
			warns = append(warns, f.What)
		}
	}
	c := CheckedSkill{ID: skill, Name: firstNonEmpty(strings.TrimSpace(name), skill), Role: firstNonEmpty(role, "a skill for "+purpose),
		Purpose: purpose, Repo: repo, SHA: sha, Source: r.Source, Checked: time.Now().Format("2006-01-02"),
		Caveat: r.License + ". Checked at " + short(sha) + "." + caveat(warns)}
	skillsMu.Lock()
	defer skillsMu.Unlock()
	list := loadChecked(registry)
	kept := list[:0]
	for _, x := range list {
		if x.ID != c.ID {
			kept = append(kept, x)
		}
	}
	b, _ := json.MarshalIndent(map[string]any{"skills": append(kept, c)}, "", "  ")
	file := skillsFile(registry)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return CheckedSkill{}, err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return CheckedSkill{}, err
	}
	return c, os.Rename(tmp, file)
}

func caveat(warns []string) string {
	if len(warns) == 0 {
		return ""
	}
	return " It " + strings.Join(warns, "; ") + "."
}
