package locales

import "embed"

// FS embeds built-in locale catalogs (en.yml, zh-CN.yml).
//
//go:embed *.yml
var FS embed.FS
