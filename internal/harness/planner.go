package harness

import (
	"encoding/json"
	"net/http"

	"github.com/devex/harness/internal/storesync"
)

// handlePlanner reports the link to a portal_planner (GET) and sends this machine's agent sessions
// now (POST). The token is only ever read from the environment, and never returned.
func (rt *Runtime) handlePlanner(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost {
		if _, err := storesync.SyncPlanner(r.Context(), rt.root, rt.cfg); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	st := storesync.ReadPlannerState(rt.root)
	out := map[string]any{"linked": rt.cfg.Planner != nil, "url": storesync.PlannerURL(rt.cfg.Planner),
		"token": storesync.PlannerToken(rt.cfg.Planner) != "", "at": st.At, "error": st.Error, "sent": st.Sent, "sealed": st.Sealed}
	if rt.cfg.Planner != nil {
		out["project"] = rt.cfg.Planner.Project
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
