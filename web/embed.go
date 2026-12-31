// Package web embeds the static shell so the harness binary is self-contained.
package web

import "embed"

//go:embed index.html markdown.js mention.js shell.js remotesetup.js trail.js shell.css filetree.js explorer.js telemetry.js floorplan.js graphbubbles.js evals.js qe.js learn.js library.js sessions.js activity.js terminal.js vendor
var FS embed.FS
