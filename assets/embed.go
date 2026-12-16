package assets

import "embed"

// FS embeds UI icons, official brand SVGs, and bundled fonts.
//
//go:embed icons/*.svg fonts
var FS embed.FS
