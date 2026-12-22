// Package uikit holds the small browser module the shell and the hub share, so
// a button means the same thing and looks the same on both pages.
package uikit

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed icons.js
var files embed.FS

// Handler serves icons.js. Mount it at /uikit/.
func Handler() http.Handler {
	sub, err := fs.Sub(files, ".")
	if err != nil {
		panic(err) // embedded at build time
	}
	return http.StripPrefix("/uikit/", http.FileServer(http.FS(sub)))
}
