// Package web embeds the built UI (web/dist, produced by `npm run build`).
package web

import "embed"

// Dist holds the built UI. It contains only .keep until the UI is built.
//
//go:embed all:dist
var Dist embed.FS

// NavJSON is the sidebar's definition (src/lib/nav.json): the UI draws its
// sidebar from it and GET /api/v1/ui/nav serves it, so the two cannot differ.
//
//go:embed src/lib/nav.json
var NavJSON []byte
