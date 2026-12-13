package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// openDir opens a local directory in the platform's file manager
// (Finder on macOS, Explorer on Windows, xdg-open on Linux).
func openDir(dir string) error {
	target := strings.TrimSpace(dir)
	if target == "" {
		return fmt.Errorf("directory path is empty")
	}
	target = filepath.Clean(target)

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("explorer", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
