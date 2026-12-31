package web

import "embed"

// FS embeds the unified Vue 3 + Naive UI Ferry dashboard bundle.
//
//go:embed all:dist
var FS embed.FS
