package harness

import (
	"net/http"

	"github.com/devex/harness/internal/hub"
	"github.com/devex/harness/internal/uikit"
)

// mountHub serves the machine-wide hub at /hub/ on the same address as the
// shell, so one process and one origin show both. It is read-only; the same
// loopback checks as `harness hub` apply.
func (rt *Runtime) mountHub(mux *http.ServeMux, port string) {
	path, err := hub.DefaultPath()
	if err != nil {
		return // no home folder: the Hub button is simply absent
	}
	mux.Handle("/hub/", http.StripPrefix("/hub", hub.Handler(path, port, func() string { return rt.root })))
	mux.Handle("/uikit/", uikit.Handler()) // the shell and the hub share one button vocabulary
	mux.Handle("/hub", http.RedirectHandler("/hub/", http.StatusMovedPermanently))
}
