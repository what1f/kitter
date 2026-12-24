package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

func openProxyTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dataDir,
		WithHomeDir(homeDir),
		WithDefaultDataDir(dataDir),
		WithDirOpener(func(string) error { return nil }),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		store.Close()
		platform.SetNetworkProxy("")
	})
	return store, dataDir
}

func TestSettingsStoreNetworkProxySignal(t *testing.T) {
	store, dataDir := openProxyTestStore(t)

	if got := store.Settings.NetworkProxy.Peek(); got != "" {
		t.Fatalf("initial NetworkProxy signal = %q, want empty", got)
	}

	const manual = "http://127.0.0.1:7890"
	if err := store.Settings.SetNetworkProxy(manual); err != nil {
		t.Fatal(err)
	}
	if got := store.Settings.NetworkProxy.Peek(); got != manual {
		t.Fatalf("after SetNetworkProxy signal = %q, want %q", got, manual)
	}

	cfg := store.Config()
	cfg.NetworkProxy = "off"
	if err := config.SaveTo(dataDir, cfg); err != nil {
		t.Fatal(err)
	}
	if err := store.RefreshAll(); err != nil {
		t.Fatal(err)
	}
	if got := store.Settings.NetworkProxy.Peek(); got != "off" {
		t.Fatalf("after RefreshAll signal = %q, want off", got)
	}
}

func TestSetNetworkProxyPreservesLanguageAndTheme(t *testing.T) {
	store, dataDir := openProxyTestStore(t)

	if err := store.SetLanguage(domain.LanguageEn); err != nil {
		t.Fatal(err)
	}
	if err := store.SetThemeMode(domain.ThemeModeDark); err != nil {
		t.Fatal(err)
	}
	const manual = "http://127.0.0.1:7890"
	if err := store.Settings.SetNetworkProxy(manual); err != nil {
		t.Fatal(err)
	}

	disk, err := config.LoadFrom(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if disk.Language != domain.LanguageEn || disk.Theme != domain.ThemeModeDark || disk.NetworkProxy != manual {
		t.Fatalf("disk config = language %q theme %q proxy %q", disk.Language, disk.Theme, disk.NetworkProxy)
	}
	cfg := store.Config()
	if cfg.Language != domain.LanguageEn || cfg.Theme != domain.ThemeModeDark || cfg.NetworkProxy != manual {
		t.Fatalf("store config = language %q theme %q proxy %q", cfg.Language, cfg.Theme, cfg.NetworkProxy)
	}
	if got := store.Language.Peek(); got != domain.LanguageEn {
		t.Fatalf("store language = %q, want en", got)
	}
	if got := store.ThemeMode.Peek(); got != domain.ThemeModeDark {
		t.Fatalf("store theme mode = %q, want dark", got)
	}
}
