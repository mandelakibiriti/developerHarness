package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/devex/harness/internal/events"
)

// An IDE the Explorer can open the project in: by its macOS app, or its
// command elsewhere (and on a Mac without the app bundle).
type ideApp struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	apps []string // macOS bundle names, without .app
	bin  string
}

var ides = []ideApp{
	{ID: "vscode", Name: "VS Code", apps: []string{"Visual Studio Code"}, bin: "code"},
	{ID: "cursor", Name: "Cursor", apps: []string{"Cursor"}, bin: "cursor"},
	{ID: "windsurf", Name: "Windsurf", apps: []string{"Windsurf"}, bin: "windsurf"},
	{ID: "zed", Name: "Zed", apps: []string{"Zed"}, bin: "zed"},
	{ID: "goland", Name: "GoLand", apps: []string{"GoLand"}, bin: "goland"},
	{ID: "idea", Name: "IntelliJ IDEA", apps: []string{"IntelliJ IDEA", "IntelliJ IDEA CE", "IntelliJ IDEA Ultimate"}, bin: "idea"},
	{ID: "webstorm", Name: "WebStorm", apps: []string{"WebStorm"}, bin: "webstorm"},
	{ID: "pycharm", Name: "PyCharm", apps: []string{"PyCharm", "PyCharm CE", "PyCharm Professional Edition"}, bin: "pycharm"},
	{ID: "sublime", Name: "Sublime Text", apps: []string{"Sublime Text"}, bin: "subl"},
}

// ideHome and lookIDE are swapped by tests.
var (
	ideHome = func() string { h, _ := os.UserHomeDir(); return h }
	lookIDE = exec.LookPath
	openIDE = func(name string, args ...string) error { return exec.Command(name, args...).Start() }
)

// launch says how to open dir in the IDE, or false if it is not installed.
func (a ideApp) launch(dir string) ([]string, bool) {
	if runtime.GOOS == "darwin" {
		for _, base := range []string{"/Applications", filepath.Join(ideHome(), "Applications")} {
			for _, name := range a.apps {
				if fi, err := os.Stat(filepath.Join(base, name+".app")); err == nil && fi.IsDir() {
					return []string{"open", "-a", name, dir}, true
				}
			}
		}
	}
	if p, err := lookIDE(a.bin); err == nil {
		return []string{p, dir}, true
	}
	return nil, false
}

// /api/ide: GET lists the IDEs on this machine; POST {id, dir} opens the
// project, or one folder of it (where the code was generated), in one.
func (rt *Runtime) handleIDE(w http.ResponseWriter, r *http.Request) {
	root := rt.workDir()
	switch r.Method {
	case http.MethodGet:
		list := []ideApp{}
		for _, a := range ides {
			if _, ok := a.launch(root); ok {
				list = append(list, a)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ides": list})
	case http.MethodPost:
		var req struct{ ID, Dir string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		dir := root
		if d := strings.TrimSpace(filepath.ToSlash(req.Dir)); d != "" && d != "." {
			if strings.HasPrefix(d, "/") || filepath.IsAbs(d) || strings.Contains(d, "..") || strings.HasPrefix(d, ".") || !codeDirRE.MatchString(d) {
				http.Error(w, "the folder must be a plain relative path inside the project", http.StatusBadRequest)
				return
			}
			if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(d))); err == nil && fi.IsDir() {
				dir = filepath.Join(root, filepath.FromSlash(d))
			}
		}
		for _, a := range ides {
			if a.ID != req.ID {
				continue
			}
			argv, ok := a.launch(dir)
			if !ok {
				http.Error(w, a.Name+" is not installed", http.StatusNotFound)
				return
			}
			if err := openIDE(argv[0], argv[1:]...); err != nil {
				http.Error(w, "could not open "+a.Name+": "+err.Error(), http.StatusInternalServerError)
				return
			}
			rt.log.Append(events.Event{Ev: "ide-open", Data: map[string]any{"ide": a.ID, "dir": dir}})
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{"opened": a.Name, "dir": homeRel(dir)})
			return
		}
		http.Error(w, "unknown IDE", http.StatusBadRequest)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
