package jsrt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"github.com/MoeForge/moejs"
)

const (
	virtualModuleKitter       = "kitter"
	virtualModuleKitterNative = "kitter-native"
	virtualModuleEntry        = "__kitter_plugin_entry__"
	nativeGlobalKey           = "__kitter_native"
)

const nativeModuleSource = `
const bridge = globalThis.__kitter_native;
delete globalThis.__kitter_native;
export const __native = bridge;
`

const harnessModuleSource = `
import def from "__kitter_plugin_entry__";
import { __describe, __callHook } from "kitter";

export function __describeDefault() {
  return __describe(def);
}

export function __invokeHook(path, hasInput, input, ctx) {
  return __callHook(def, path, hasInput, input, ctx);
}
`

// CompiledPlugin holds an immutable linked moejs.Module and a pool of warm,
// pre-loaded runtimes dedicated to that module.
type CompiledPlugin struct {
	name         string
	module       *moejs.Module
	describeHook moejs.Hook
	invokeHook   moejs.Hook
	pool         sync.Pool
}

// Engine compiles, caches, and executes isolated ES module plugins on moejs.
type Engine struct {
	opts       Options
	nativeMod  *moejs.Module
	kitterMod  *moejs.Module
	harnessMod *moejs.Module

	mu    sync.RWMutex
	cache map[string]*CompiledPlugin
}

// NewEngine creates a reusable moejs sandbox engine with compiled virtual modules.
func NewEngine(opts Options) (*Engine, error) {
	if opts.MemoryLimit <= 0 {
		opts.MemoryLimit = DefaultMemoryLimit
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}

	nativeMod, err := moejs.Compile(virtualModuleKitterNative, nativeModuleSource)
	if err != nil {
		return nil, fmt.Errorf("compile virtual module %q: %w", virtualModuleKitterNative, err)
	}
	kitterMod, err := moejs.Compile(virtualModuleKitter, opts.PreludeSource)
	if err != nil {
		return nil, fmt.Errorf("compile virtual module %q: %w", virtualModuleKitter, err)
	}
	harnessMod, err := moejs.Compile("__kitter_harness__", harnessModuleSource)
	if err != nil {
		return nil, fmt.Errorf("compile plugin harness: %w", err)
	}

	return &Engine{
		opts:       opts,
		nativeMod:  nativeMod,
		kitterMod:  kitterMod,
		harnessMod: harnessMod,
		cache:      make(map[string]*CompiledPlugin),
	}, nil
}

// Compile compiles and links a plugin module once, caching the immutable result
// by (name, source hash). Only "kitter" and "kitter-native" imports are allowed.
func (e *Engine) Compile(ctx context.Context, name, source string) (*CompiledPlugin, error) {
	key := cacheKey(name, source)

	e.mu.RLock()
	if cached, ok := e.cache[key]; ok {
		e.mu.RUnlock()
		return cached, nil
	}
	e.mu.RUnlock()

	compileCtx, cancel := e.withTimeout(ctx)
	defer cancel()

	entryMod, err := moejs.CompileWith(name, source, moejs.CompileOptions{
		Context: compileCtx,
	})
	if err != nil {
		return nil, FormatError(nil, err)
	}

	linked, err := moejs.Link(e.harnessMod, func(referrer moejs.Referrer, specifier string) (*moejs.Module, error) {
		switch specifier {
		case virtualModuleEntry:
			if referrer == e.harnessMod {
				return entryMod, nil
			}
			return nil, fmt.Errorf("module import %q is not allowed", specifier)
		case virtualModuleKitter:
			return e.kitterMod, nil
		case virtualModuleKitterNative:
			return e.nativeMod, nil
		default:
			return nil, fmt.Errorf("module import %q is not allowed in plugin sandbox", specifier)
		}
	})
	if err != nil {
		return nil, FormatError(nil, err)
	}

	describeHook, err := linked.Hook("__describeDefault")
	if err != nil {
		return nil, FormatError(nil, err)
	}
	invokeHook, err := linked.Hook("__invokeHook")
	if err != nil {
		return nil, FormatError(nil, err)
	}

	compiled := &CompiledPlugin{
		name:         name,
		module:       linked,
		describeHook: describeHook,
		invokeHook:   invokeHook,
	}

	e.mu.Lock()
	if existing, ok := e.cache[key]; ok {
		e.mu.Unlock()
		return existing, nil
	}
	e.cache[key] = compiled
	e.mu.Unlock()
	return compiled, nil
}

// Describe evaluates the plugin's default export and returns its JSON description.
func (e *Engine) Describe(ctx context.Context, name, source string) ([]byte, error) {
	plugin, err := e.Compile(ctx, name, source)
	if err != nil {
		return nil, err
	}

	var out []byte
	err = e.withRuntime(ctx, plugin, func(rt *moejs.Runtime) error {
		val, callErr := rt.Call(plugin.describeHook)
		if callErr != nil {
			return callErr
		}
		if val.IsUndefined() {
			return errors.New("plugin default export is undefined")
		}
		encoded, encErr := rt.AppendJSON(nil, val)
		if encErr != nil {
			return encErr
		}
		out = append([]byte(nil), encoded...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CallHook invokes a synchronous hook located at dot-separated hookPath on the
// plugin's default export, passing optional inputJSON and hostMap as arguments.
func (e *Engine) CallHook(
	ctx context.Context,
	name, source, hookPath string,
	inputJSON []byte,
	hasInput bool,
	hostMap map[string]any,
) ([]byte, error) {
	plugin, err := e.Compile(ctx, name, source)
	if err != nil {
		return nil, err
	}

	var out []byte
	err = e.withRuntime(ctx, plugin, func(rt *moejs.Runtime) error {
		var inputVal moejs.Value = moejs.Undefined()
		if hasInput {
			parsed, parseErr := rt.ParseJSON(inputJSON)
			if parseErr != nil {
				return parseErr
			}
			inputVal = parsed
		}

		hostVal, hostErr := rt.FromGo(hostMap)
		if hostErr != nil {
			return hostErr
		}
		hasInputVal, err := rt.FromGo(hasInput)
		if err != nil {
			return err
		}

		val, callErr := rt.Call(plugin.invokeHook, moejs.String(hookPath), hasInputVal, inputVal, hostVal)
		if callErr != nil {
			return callErr
		}
		if val.IsUndefined() {
			return fmt.Errorf("hook %q returned undefined", hookPath)
		}
		encoded, encErr := rt.AppendJSON(nil, val)
		if encErr != nil {
			return encErr
		}
		out = append([]byte(nil), encoded...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CacheSize reports the number of compiled plugin modules held in cache.
func (e *Engine) CacheSize() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.cache)
}

func (e *Engine) withRuntime(ctx context.Context, plugin *CompiledPlugin, fn func(*moejs.Runtime) error) error {
	runCtx, cancel := e.withTimeout(ctx)
	defer cancel()

	var rt *moejs.Runtime
	fresh := false
	if pooled := plugin.pool.Get(); pooled != nil {
		rt = pooled.(*moejs.Runtime)
	} else {
		rt = moejs.NewRuntime(moejs.Options{
			MemoryLimit: e.opts.MemoryLimit,
		})
		fresh = true
	}

	runErr := rt.RunContext(runCtx, func(r *moejs.Runtime) error {
		if fresh {
			if err := r.SetGlobal(nativeGlobalKey, buildNativeBridge(e.opts.Native)); err != nil {
				return err
			}
			if err := r.Load(plugin.module); err != nil {
				return err
			}
		}
		return fn(r)
	})

	if runErr != nil {
		formatted := FormatError(rt, runErr)
		if !fresh && !isTaintedError(runErr) {
			rt.ClearInterrupt()
			rt.ReleaseCallData()
			plugin.pool.Put(rt)
		}
		return formatted
	}

	rt.ClearInterrupt()
	rt.ReleaseCallData()
	plugin.pool.Put(rt)
	return nil
}

func (e *Engine) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, e.opts.Timeout)
}

func cacheKey(name, source string) string {
	sum := sha256.Sum256([]byte(source))
	return name + "\x00" + hex.EncodeToString(sum[:])
}
