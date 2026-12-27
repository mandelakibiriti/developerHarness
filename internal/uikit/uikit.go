// Package uikit holds the browser kit the shell and the hub share, so a
// button means the same thing and looks the same on both pages, and the
// schema-first components (Kit.ui) other harnesses can copy as one folder.
package uikit

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed icons.js components.js kit.css openui.schema.json gallery.html README.md
var files embed.FS

// Handler serves the kit: icons.js (buttons, toast, loader), components.js
// and kit.css (Kit.ui), openui.schema.json and gallery.html. Mount it at /uikit/.
func Handler() http.Handler {
	sub, err := fs.Sub(files, ".")
	if err != nil {
		panic(err) // embedded at build time
	}
	return http.StripPrefix("/uikit/", http.FileServer(http.FS(sub)))
}
