package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/devex/harness/internal/codemode"
)

// --- /api/graph/search: the code-graph search the coding agents get ---
//
// POST {q, k?, mode?} returns ranked file:line hits. The web Graph tab grounds
// its chat with this instead of spawning the graphify CLI traversal, so the
// chat and the coding agents answer from the same index.

const (
	graphSearchDefault = 8
	graphSearchMax     = 30
)

func (rt *Runtime) handleGraphSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Q    string `json:"q"`
		K    int    `json:"k"`
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	q := strings.TrimSpace(req.Q)
	if q == "" {
		http.Error(w, "q is required", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(rt.graphFile()); err != nil {
		http.Error(w, "no graph built yet", http.StatusNotFound)
		return
	}
	k := req.K
	switch {
	case k <= 0:
		k = graphSearchDefault
	case k > graphSearchMax:
		k = graphSearchMax
	}
	env := codemode.Env{Root: rt.workDir(), Cfg: rt.cfg, GraphPath: rt.graphFile()}
	res, err := env.SearchGraph(r.Context(), q, k, req.Mode)
	if err != nil {
		http.Error(w, "search failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(res)
}
