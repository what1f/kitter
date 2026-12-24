package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// openTarget opens an external URL in the default browser or a local path in
// the platform's file manager / default handler via native OS shell APIs.
func openDir(target string) error {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return fmt.Errorf("target path is empty")
	}
	if isExternalURL(trimmed) {
		return mygo.Shell.OpenExternal(trimmed)
	}
	return mygo.Shell.OpenPath(filepath.Clean(trimmed))
}

func isExternalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return false
	}
	// Exclude single-letter Windows drive prefixes like "C:\foo".
	if len(u.Scheme) == 1 {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return true
	default:
		return false
	}
}
