package resources

import "embed"

// FS embeds built-in agent plugins, source plugins, sync plugins, themes, and the bundled $kitter skill.
//
//go:embed agents/*.js sources/*.js sync/*.js themes/*.json skills/kitter
var FS embed.FS
