package resources

import "embed"

// FS embeds built-in agent plugins, themes, and the bundled $kitter skill.
//
//go:embed agents/*.js themes/*.json skills/kitter
var FS embed.FS
