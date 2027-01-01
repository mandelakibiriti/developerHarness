// Package web embeds the static shell so the harness binary is self-contained.
package web

import (
	"embed"
	"mime"
)

//go:embed index.html markdown.js mention.js shell.js remotesetup.js trail.js shell.css filetree.js explorer.js telemetry.js floorplan.js graphbubbles.js evals.js qe.js learn.js library.js sessions.js activity.js terminal.js vendor fonts
var FS embed.FS

// Go's built-in MIME table has no .woff2, and the OS table is not on every
// machine; without this the self-hosted fonts may go out as octet-stream.
func init() { _ = mime.AddExtensionType(".woff2", "font/woff2") }
