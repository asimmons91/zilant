package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"sort"
	"sync"

	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/workspace"
)

type cacheEntry struct {
	result      *ResolvedEngine
	fingerprint string
}

// Resolver provides thread-safe per-scope immutable snapshots with refresh and
// invalidation. Cache keys include scope/config/override revisions and env;
// valid SDK cache entries also verify SDK identity file metadata.
type Resolver struct {
	mu       sync.RWMutex
	fs       workspace.FileSystem
	registry *metadata.Registry
	env      map[string]string
	platform string
	cache    map[string]cacheEntry
	byScope  map[string]*ResolvedEngine
}

func NewResolver(fsys workspace.FileSystem, reg *metadata.Registry, env map[string]string, platform string) *Resolver {
	envCopy := map[string]string{}
	for k, v := range env {
		envCopy[k] = v
	}
	return &Resolver{
		fs: fsys, registry: reg, env: envCopy, platform: platform,
		cache: map[string]cacheEntry{}, byScope: map[string]*ResolvedEngine{},
	}
}

func (r *Resolver) SetEnv(env map[string]string) {
	envCopy := map[string]string{}
	for k, v := range env {
		envCopy[k] = v
	}
	r.mu.Lock()
	r.env = envCopy
	r.cache = map[string]cacheEntry{}
	r.mu.Unlock()
}

func (r *Resolver) Refresh() {
	r.mu.Lock()
	r.cache = map[string]cacheEntry{}
	r.mu.Unlock()
}

func (r *Resolver) Invalidate(gameRoot string) {
	root := ""
	if gameRoot != "" {
		root = workspace.CanonicalAbsolute(gameRoot)
	}
	r.mu.Lock()
	delete(r.byScope, root)
	for k, e := range r.cache {
		if e.result != nil && (root == "" || e.result.GameRoot == root) {
			delete(r.cache, k)
		}
	}
	r.mu.Unlock()
}

// Snapshot returns the latest resolved engine for a game root.
func (r *Resolver) Snapshot(gameRoot string) (*ResolvedEngine, bool) {
	root := ""
	if gameRoot != "" {
		root = workspace.CanonicalAbsolute(gameRoot)
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	res, ok := r.byScope[root]
	if !ok {
		return nil, false
	}
	return res, true
}

// Resolve computes or returns a cached immutable per-scope resolution.
func (r *Resolver) Resolve(opts ResolveOptions) (*ResolvedEngine, error) {
	r.mu.RLock()
	if opts.FS == nil {
		opts.FS = r.fs
	}
	if opts.Registry == nil {
		opts.Registry = r.registry
	}
	if opts.Env == nil {
		opts.Env = r.env
	}
	if opts.Platform == "" {
		opts.Platform = r.platform
	}
	r.mu.RUnlock()
	key := resolveCacheKey(opts)
	r.mu.RLock()
	entry, cached := r.cache[key]
	r.mu.RUnlock()
	if cached && entry.result != nil && entry.result.SDK.Status == SDKStatusValid {
		// Re-evaluate candidate selection (cheap metadata inspection) so a newly
		// appeared higher-priority workspace-local SDK invalidates the cache.
		platform := opts.Platform
		if platform == "" {
			platform = runtime.GOOS
		}
		gameRoot := canonicalOr(opts.GameRoot, opts.WorkspaceRoot)
		wsRoot := canonicalOr(opts.WorkspaceRoot, gameRoot)
		cfgScope := canonicalOr(opts.ConfigScopeRoot, opts.Config.ScopeRoot)
		if cfgScope == "" {
			cfgScope = wsRoot
		}
		cwd := canonicalOr(opts.CWD, wsRoot)
		search := buildSDKSearchOptions(opts, wsRoot, cfgScope, cwd, opts.Env, platform)
		current := DiscoverSDK(search)
		if current.Info.Status == SDKStatusValid && current.Info.Root == entry.result.SDK.Root &&
			current.Info.VersionRaw == entry.result.SDK.VersionRaw &&
			sdkFingerprint(opts.FS, entry.result.SDK.Root, opts.Env, opts.Platform) == entry.fingerprint {
			r.mu.Lock()
			r.byScope[entry.result.GameRoot] = entry.result
			r.mu.Unlock()
			return entry.result, nil
		}
	}
	res, err := Resolve(opts)
	if err != nil {
		return nil, err
	}
	fp := ""
	if res.SDK.Status == SDKStatusValid {
		fp = sdkFingerprint(opts.FS, res.SDK.Root, opts.Env, opts.Platform)
		r.mu.Lock()
		r.cache[key] = cacheEntry{result: res, fingerprint: fp}
		r.mu.Unlock()
	} else {
		r.mu.Lock()
		delete(r.cache, key)
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.byScope[res.GameRoot] = res
	r.mu.Unlock()
	return res, nil
}

func resolveCacheKey(opts ResolveOptions) string {
	h := sha256.New()
	write := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	rootGame := opts.GameRoot
	if rootGame != "" && opts.FS != nil {
		rootGame = workspace.CanonicalAbsolute(rootGame)
	}
	write("game:" + rootGame)
	write("ws:" + opts.WorkspaceRoot)
	write("cfgscope:" + opts.ConfigScopeRoot)
	write("cwd:" + opts.CWD)
	write(fmt.Sprintf("lsp:%v", opts.LSP))
	write("platform:" + opts.Platform)
	write("detected:" + opts.DetectedSDKRoot)
	cfg := opts.Config
	write("cfgrev:" + cfg.Revision + "|" + cfg.ConfigPath + "|" + cfg.ScopeRoot)
	write("ver:" + cfg.Engine.Version.Value + "|" + string(cfg.Engine.Version.Source) + fmt.Sprintf("|%v", cfg.Engine.Version.Set))
	write("tier:" + cfg.Engine.Tier.Value + "|" + string(cfg.Engine.Tier.Source) + fmt.Sprintf("|%v", cfg.Engine.Tier.Set))
	write("sdkpath:" + cfg.Engine.SDKPath.Value + "|" + string(cfg.Engine.SDKPath.Source) + fmt.Sprintf("|%v", cfg.Engine.SDKPath.Set))
	keys := make([]string, 0, len(opts.Env))
	for k := range opts.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		write("env:" + k + "=" + opts.Env[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sdkFingerprint(fsys workspace.FileSystem, root string, env map[string]string, platform string) string {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	h := sha256.New()
	h.Write([]byte(workspace.CanonicalAbsolute(root)))
	for _, rel := range []string{"docs/version.txt", "CHANGELOG-CURR.txt", "VERSION.txt"} {
		p := workspace.CanonicalAbsolute(fmt.Sprintf("%s/%s", root, rel))
		if st, err := fsys.Stat(p); err == nil {
			fmt.Fprintf(h, "|%s|%d|%d", rel, st.Size(), st.ModTime().UnixNano())
		} else {
			fmt.Fprintf(h, "|%s|missing", rel)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
