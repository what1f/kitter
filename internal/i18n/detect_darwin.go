//go:build darwin

package i18n

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func detectOSLocale() string {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleLocale").Output()
	if err == nil {
		if locale := strings.TrimSpace(string(out)); locale != "" {
			return locale
		}
	}
	return ""
}
