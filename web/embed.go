// Package web embeds the built web UI into the artio binary.
package web

import "embed"

// Dist is the Vite build output under dist/. A plain checkout holds only
// dist/.gitkeep, and the server then shows a "run make web" placeholder.
//
//go:embed all:dist
var Dist embed.FS
