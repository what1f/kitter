package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"

	"github.com/BurntSushi/toml"
	"github.com/MoeForge/moejs"
	"gopkg.in/yaml.v3"
)

// HostContext supplies read-only environment and filesystem context to hooks.
type HostContext struct {
	Home      string
	Cwd       string
	RepoRoot  string
	IsGlobal  bool
	EnvLookup func(string) (string, bool)
}

func (c HostContext) lookupEnv(name string) (string, bool) {
	var val string
	var ok bool
	if c.EnvLookup != nil {
		val, ok = c.EnvLookup(name)
	} else {
		val, ok = os.LookupEnv(name)
	}
	if !ok || val == "" {
		return "", false
	}
	return val, true
}

// EnvPaths splits an OS path list env var and resolves relative entries against cwd.
func (c HostContext) EnvPaths(name string) []string {
	raw, ok := c.lookupEnv(name)
	if !ok {
		return []string{}
	}
	parts := filepath.SplitList(raw)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(c.Cwd, p)
		}
		out = append(out, filepath.Clean(p))
	}
	return out
}

func currentPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return "linux"
	}
}

// ToJSMap constructs the read-only host ctx object exposed to JS hooks.
func (c HostContext) ToJSMap() map[string]any {
	var repoRoot any
	if c.RepoRoot != "" {
		repoRoot = c.RepoRoot
	}

	return map[string]any{
		"home":     c.Home,
		"cwd":      c.Cwd,
		"repoRoot": repoRoot,
		"isGlobal": c.IsGlobal,
		"platform": currentPlatform(),
		"env": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			name, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			val, ok := c.lookupEnv(name.String())
			if !ok {
				return moejs.Null(), nil
			}
			return moejs.String(val), nil
		}),
		"path": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			tmpl, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			base := c.Home
			if arg1 := moejs.Arg(args, 1); !arg1.IsNullish() {
				b, err := r.ToString(arg1)
				if err != nil {
					return moejs.Undefined(), err
				}
				base = b.String()
			}
			return moejs.String(ExpandPathWith(tmpl.String(), c.Home, base, c.lookupEnv)), nil
		}),
		"walkUp": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return r.FromGo(WalkUp(c.Cwd, c.RepoRoot, c.IsGlobal))
		}),
		"envPaths": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			name, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(c.EnvPaths(name.String()))
		}),
		"exists": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			_, statErr := os.Stat(p.String())
			return moejs.Bool(statErr == nil), nil
		}),
		"isFile": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			info, statErr := os.Stat(p.String())
			return moejs.Bool(statErr == nil && !info.IsDir()), nil
		}),
		"isDir": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			info, statErr := os.Stat(p.String())
			return moejs.Bool(statErr == nil && info.IsDir()), nil
		}),
		"isSymlink": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			info, statErr := os.Lstat(p.String())
			return moejs.Bool(statErr == nil && info.Mode()&os.ModeSymlink != 0), nil
		}),
		"canonical": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(canonicalize(p.String())), nil
		}),
		"listDir": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			entries, readErr := os.ReadDir(p.String())
			if readErr != nil {
				return r.FromGo([]string{})
			}
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			sort.Strings(names)
			return r.FromGo(names)
		}),
		"readText": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			data, readErr := os.ReadFile(p.String())
			if readErr != nil {
				return moejs.Null(), nil
			}
			return moejs.String(string(data)), nil
		}),
		"readJson":  makeStructuredReader("json"),
		"readJsonc": makeStructuredReader("jsonc"),
		"readToml":  makeStructuredReader("toml"),
		"readYaml":  makeStructuredReader("yaml"),
		"wildcard": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			pat, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			val, err := r.ToString(moejs.Arg(args, 1))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.Bool(WildcardMatch(pat.String(), val.String())), nil
		}),
		"native": c.nativeHelpers(),
	}
}

func makeStructuredReader(format string) moejs.NativeFunc {
	return func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		p, err := r.ToString(moejs.Arg(args, 0))
		if err != nil {
			return moejs.Undefined(), err
		}
		raw, readErr := os.ReadFile(p.String())
		if readErr != nil {
			return moejs.Null(), nil
		}
		var parsed any
		switch format {
		case "json":
			if json.Unmarshal(raw, &parsed) != nil {
				return moejs.Null(), nil
			}
		case "jsonc":
			if json.Unmarshal([]byte(NormalizeJSONC(string(raw))), &parsed) != nil {
				return moejs.Null(), nil
			}
		case "toml":
			if toml.Unmarshal(raw, &parsed) != nil {
				return moejs.Null(), nil
			}
		case "yaml":
			if yaml.Unmarshal(raw, &parsed) != nil {
				return moejs.Null(), nil
			}
			parsed = normalizeYAMLValue(parsed)
		}
		encoded, encErr := json.Marshal(parsed)
		if encErr != nil {
			return moejs.Null(), nil
		}
		return r.FromGo(json.RawMessage(encoded))
	}
}

func normalizeYAMLValue(v any) any {
	switch x := v.(type) {
	case map[any]any:
		m := make(map[string]any, len(x))
		for k, val := range x {
			if ks, ok := k.(string); ok {
				m[ks] = normalizeYAMLValue(val)
			}
		}
		return m
	case map[string]any:
		for k, val := range x {
			x[k] = normalizeYAMLValue(val)
		}
		return x
	case []any:
		for i, val := range x {
			x[i] = normalizeYAMLValue(val)
		}
		return x
	default:
		return v
	}
}
