package i18n

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/locales"
)

const (
	localeEn   = "en"
	localeZhCN = "zh-CN"
)

var (
	catalogOnce sync.Once
	catalogs    map[string]map[string]string
	catalogErr  error

	langMu      sync.RWMutex
	langSet     bool
	currentLang domain.Language
)

func loadCatalogs() {
	catalogOnce.Do(func() {
		files := map[string]string{
			localeEn:   "en.yml",
			localeZhCN: "zh-CN.yml",
		}
		loaded := make(map[string]map[string]string, len(files))
		for loc, filename := range files {
			raw, err := locales.FS.ReadFile(filename)
			if err != nil {
				catalogErr = fmt.Errorf("read embedded locale %s: %w", filename, err)
				return
			}
			flat, err := parseFlatYAML(raw)
			if err != nil {
				catalogErr = fmt.Errorf("parse embedded locale %s: %w", filename, err)
				return
			}
			loaded[loc] = flat
		}
		catalogs = loaded
	})
}

// LanguageFromLocale maps a BCP-47 / POSIX locale string (e.g. "zh-CN", "zh_TW.UTF-8", "en-US")
// to a concrete domain.Language (domain.LanguageZhCN or domain.LanguageEn).
func LanguageFromLocale(locale string) domain.Language {
	lower := strings.ToLower(strings.TrimSpace(locale))
	if strings.HasPrefix(lower, "zh") {
		return domain.LanguageZhCN
	}
	return domain.LanguageEn
}

// DetectSystemLanguage inspects locale environment variables (LC_ALL, LC_MESSAGES,
// LANG, LANGUAGE) and falls back to OS locale preferences when unset.
func DetectSystemLanguage() domain.Language {
	for _, envVar := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		if val := strings.TrimSpace(os.Getenv(envVar)); val != "" {
			// LANGUAGE may be a colon-separated preference list.
			if envVar == "LANGUAGE" {
				if first, _, ok := strings.Cut(val, ":"); ok && first != "" {
					val = first
				}
			}
			return LanguageFromLocale(val)
		}
	}
	if osLocale := detectOSLocale(); osLocale != "" {
		return LanguageFromLocale(osLocale)
	}
	return domain.LanguageEn
}

// LocaleFor returns the catalog locale identifier ("zh-CN" or "en") for lang.
func LocaleFor(lang domain.Language) string {
	switch lang {
	case domain.LanguageZhCN:
		return localeZhCN
	case domain.LanguageEn:
		return localeEn
	default:
		if DetectSystemLanguage() == domain.LanguageZhCN {
			return localeZhCN
		}
		return localeEn
	}
}

// SetLanguage sets the active language for subsequent T / TN calls.
// Passing domain.LanguageSystem resolves the current system language.
func SetLanguage(lang domain.Language) {
	resolved := lang
	switch lang {
	case domain.LanguageZhCN, domain.LanguageEn:
	default:
		resolved = DetectSystemLanguage()
	}
	langMu.Lock()
	currentLang = resolved
	langSet = true
	langMu.Unlock()
}

// CurrentLanguage returns the active concrete language (domain.LanguageZhCN or domain.LanguageEn).
func CurrentLanguage() domain.Language {
	langMu.RLock()
	set := langSet
	lang := currentLang
	langMu.RUnlock()
	if set {
		return lang
	}
	return DetectSystemLanguage()
}

// T translates key in the current language, replacing %{name} placeholders with vars.
// Missing keys fall back to English and then to key itself.
//
// vars may be passed either as alternating key/value pairs:
//
//	i18n.T("cli.update_done", "version", "2.0.0", "path", p)
//
// or as a single map[string]any / map[string]string.
func T(key string, vars ...any) string {
	return TFor(CurrentLanguage(), key, vars...)
}

// ShowInFileManagerLabel returns the OS-appropriate label for revealing an item
// in the platform file manager (Finder on macOS, File Explorer on Windows, Folder on Linux).
func ShowInFileManagerLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return T("common.show_in_finder")
	case "windows":
		return T("common.show_in_explorer")
	default:
		return T("common.show_in_folder")
	}
}

// TFor translates key for an explicit language, falling back to English then key.
func TFor(lang domain.Language, key string, vars ...any) string {
	loadCatalogs()
	if catalogErr != nil {
		return key
	}

	loc := LocaleFor(lang)
	tmpl, ok := catalogs[loc][key]
	if !ok && loc != localeEn {
		tmpl, ok = catalogs[localeEn][key]
	}
	if !ok {
		return key
	}
	if len(vars) == 0 {
		return tmpl
	}
	return interpolate(tmpl, collectVars(vars))
}

// TN translates a pluralized key (<key>.one when count == 1, else <key>.other)
// in the current language, automatically binding %{count} unless overridden.
func TN(key string, count int, vars ...any) string {
	return TNFor(CurrentLanguage(), key, count, vars...)
}

// TNFor translates a pluralized key for an explicit language.
func TNFor(lang domain.Language, key string, count int, vars ...any) string {
	suffix := ".other"
	if count == 1 {
		suffix = ".one"
	}
	values := collectVars(vars)
	if _, exists := values["count"]; !exists {
		values["count"] = fmt.Sprint(count)
	}
	return TFor(lang, key+suffix, values)
}

// HasKey reports whether key exists directly in the catalog for lang.
func HasKey(lang domain.Language, key string) bool {
	loadCatalogs()
	if catalogErr != nil {
		return false
	}
	_, ok := catalogs[LocaleFor(lang)][key]
	return ok
}

// Keys returns all sorted flat keys present in the catalog for lang.
func Keys(lang domain.Language) []string {
	loadCatalogs()
	if catalogErr != nil {
		return nil
	}
	cat := catalogs[LocaleFor(lang)]
	out := make([]string, 0, len(cat))
	for k := range cat {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func collectVars(vars []any) map[string]string {
	values := make(map[string]string, len(vars))
	if len(vars) == 1 {
		switch m := vars[0].(type) {
		case map[string]string:
			for k, v := range m {
				values[k] = v
			}
			return values
		case map[string]any:
			for k, v := range m {
				values[k] = fmt.Sprint(v)
			}
			return values
		}
	}
	for i := 0; i+1 < len(vars); i += 2 {
		values[fmt.Sprint(vars[i])] = fmt.Sprint(vars[i+1])
	}
	return values
}

func interpolate(tmpl string, values map[string]string) string {
	if len(values) == 0 || !strings.Contains(tmpl, "%{") {
		return tmpl
	}
	var b strings.Builder
	b.Grow(len(tmpl))
	rest := tmpl
	for {
		start := strings.Index(rest, "%{")
		if start < 0 {
			b.WriteString(rest)
			return b.String()
		}
		b.WriteString(rest[:start])
		end := strings.IndexByte(rest[start+2:], '}')
		if end < 0 {
			b.WriteString(rest[start:])
			return b.String()
		}
		name := rest[start+2 : start+2+end]
		if val, ok := values[name]; ok {
			b.WriteString(val)
		} else {
			b.WriteString(rest[start : start+2+end+1])
		}
		rest = rest[start+2+end+1:]
	}
}
