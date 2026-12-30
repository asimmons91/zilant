package workspace

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/metadata"
)

type ScopeKind string

const (
	ScopeWorkspace         ScopeKind = "workspace"
	ScopeGameRoot          ScopeKind = "game-root"
	ScopeConfigScope       ScopeKind = "config-scope"
	ScopeSingleFile        ScopeKind = "single-file"
	ScopeWorkspaceFallback ScopeKind = "workspace-fallback"
	ScopeStdinVirtual      ScopeKind = "stdin-virtual"
)

type ScopeID struct {
	Kind ScopeKind
	Root string // canonical absolute root path, slash-separated
}

type FileID struct {
	Scope ScopeID
	Path  string // canonical exact-case root-relative slash path
}

func (f FileID) String() string {
	return string(f.Scope.Kind) + ":" + f.Scope.Root + ":" + f.Path
}

type Role string

const (
	RoleBootEntry          Role = "boot-entry"
	RoleConditionalSpecial Role = "conditional-special"
	RoleAutoTest           Role = "auto-discovered-test"
	RoleExplicitTest       Role = "explicit-test"
	RoleOrdinary           Role = "ordinary"
	RoleRBS                Role = "rbs"
	RoleHLSL               Role = "hlsl"
	RoleConfig             Role = "config"
	RoleProjectConfig      Role = "project-config"
	RoleConfigExample      Role = "config-example"
	RoleMarker             Role = "marker"
	RoleNativeExtension    Role = "native-extension"
	RoleAsset              Role = "asset"
	RoleDataFile           Role = "data-file"
	RoleUnknown            Role = "unknown"
)

type Language string

const (
	LangRuby    Language = "ruby"
	LangRBC     Language = "ruby-bytecode"
	LangRBS     Language = "rbs"
	LangHLSL    Language = "hlsl"
	LangConfig  Language = "config"
	LangTOML    Language = "toml"
	LangUnknown Language = "unknown"
)

type DiscoveryMode string

const (
	ModeDirectoryWalk     DiscoveryMode = "directory-walk"
	ModeExplicitFile      DiscoveryMode = "explicit-file"
	ModeLSPOpenFile       DiscoveryMode = "lsp-open-file"
	ModeAssetInventory    DiscoveryMode = "asset-inventory"
	ModeConfigScope       DiscoveryMode = "config-scope-lookup"
	ModeWorkspaceSnapshot DiscoveryMode = "workspace-snapshot"
)

type Layout struct {
	Layouts            []string
	GameRootMarkers    []string
	CandidateMarkers   []string
	BuiltinExclusions  []string
	NativeExtensions   []string
	SpecialFiles       map[string]string
	FileRoles          map[string]string
	LanguageExtensions map[string][]string
	Markers            []string
	ConfigPlacement    map[string]any
	AssetRules         []metadata.AssetKindRule
}

// DefaultLayout is the safe fallback baseline matching F01/F05 metadata facts.
func DefaultLayout() Layout {
	return Layout{
		Layouts:           []string{"game-only", "full-sdk", "nested-sample"},
		GameRootMarkers:   []string{"app/main.rb", "app/main.rbc"},
		CandidateMarkers:  []string{"app/+metadata/game_metadata.txt"},
		BuiltinExclusions: []string{".git", ".dragonruby", "build", "builds", "dist", "out", "tmp", "logs", "vendor", "node_modules", ".cache", "native", "app-native"},
		NativeExtensions:  []string{".c", ".h", ".so", ".dylib", ".dll", ".wasm"},
		SpecialFiles: map[string]string{
			"app/repl.rb":  "conditional-special",
			"repl.rb":      "conditional-special",
			"app/tests.rb": "conditional-special",
			"app/test.rb":  "conditional-special",
			"app/stdin.rb": "conditional-special",
		},
		Markers: []string{"metadata/dragonruby_remote_hotload", "metadata/dragonruby_steam_build", "metadata/dragonruby_production_build"},
		AssetRules: []metadata.AssetKindRule{
			{Kind: "sprite", Extensions: []string{".png", ".gif", ".svg"}, Status: "confirmed"},
			{Kind: "audio", Extensions: []string{".ogg", ".wav", ".mp3"}, Status: "confirmed"},
			{Kind: "font", Extensions: []string{".ttf", ".otf"}, Status: "confirmed"},
			{Kind: "shader", Extensions: []string{".hlsl", ".glsl"}, Status: "confirmed"},
		},
	}
}

// LayoutFromMetadata converts F05 metadata layout facts into the F06 layout profile.
func LayoutFromMetadata(lp metadata.LayoutProfile, kinds []metadata.AssetKindRule) Layout {
	out := DefaultLayout()
	if len(lp.Layouts) > 0 {
		out.Layouts = append([]string(nil), lp.Layouts...)
	}
	if len(lp.GameRootMarkers) > 0 {
		out.GameRootMarkers = append([]string(nil), lp.GameRootMarkers...)
	}
	if len(lp.CandidateMarkers) > 0 {
		out.CandidateMarkers = append([]string(nil), lp.CandidateMarkers...)
	}
	if len(lp.BuiltinExclusions) > 0 {
		out.BuiltinExclusions = append([]string(nil), lp.BuiltinExclusions...)
	}
	if len(lp.NativeExtensions) > 0 {
		out.NativeExtensions = append([]string(nil), lp.NativeExtensions...)
	}
	if len(lp.SpecialFiles) > 0 {
		out.SpecialFiles = map[string]string{}
		for k, v := range lp.SpecialFiles {
			out.SpecialFiles[k] = v
		}
	}
	if len(lp.FileRoles) > 0 {
		out.FileRoles = map[string]string{}
		for k, v := range lp.FileRoles {
			out.FileRoles[k] = v
		}
	}
	if len(lp.LanguageExtensions) > 0 {
		out.LanguageExtensions = map[string][]string{}
		for k, v := range lp.LanguageExtensions {
			out.LanguageExtensions[k] = append([]string(nil), v...)
		}
	}
	if len(lp.Markers) > 0 {
		out.Markers = append([]string(nil), lp.Markers...)
	}
	if len(lp.ConfigPlacement) > 0 {
		out.ConfigPlacement = map[string]any{}
		for k, v := range lp.ConfigPlacement {
			out.ConfigPlacement[k] = v
		}
	}
	if len(kinds) > 0 {
		out.AssetRules = append([]metadata.AssetKindRule(nil), kinds...)
	}
	return out
}

// LayoutFromRegistry builds the F06 layout profile from embedded F05 metadata.
func LayoutFromRegistry(reg *metadata.Registry) Layout {
	if reg == nil {
		return DefaultLayout()
	}
	lp := reg.Layout()
	var kinds []metadata.AssetKindRule
	if p := reg.Newest(); p != nil {
		kinds = p.AssetRegistry.Kinds
	}
	return LayoutFromMetadata(lp, kinds)
}

// CanonicalizeRelative normalizes a relative path into canonical slash form:
// no leading ./, no trailing slash, clean . and .., exact case preserved.
func CanonicalizeRelative(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if p == "" {
		return ""
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == "/" {
		return ""
	}
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.TrimLeft(cleaned, "/")
	if cleaned == "." {
		return ""
	}
	return cleaned
}

// CanonicalRootIdentity normalizes a scope root identity across platforms.
// POSIX absolute paths, Windows drive paths, and UNC paths become stable
// slash-separated forms without resolving symlinks or folding case.
func CanonicalRootIdentity(p string) string {
	return CanonicalAbsolute(p)
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// isSlashAbsolute reports whether p (using slash separators) is an absolute
// POSIX, Windows drive, or UNC path independent of host OS.
func isSlashAbsolute(p string) bool {
	p = strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(p, "/") {
		return true
	}
	if len(p) >= 3 && isASCIIAlpha(p[0]) && p[1] == ':' && p[2] == '/' {
		return true
	}
	if len(p) == 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		return true
	}
	return false
}

func CanonicalAbsolute(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if p == "" {
		return ""
	}
	if len(p) == 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		p += "/"
	}
	if len(p) >= 3 && isASCIIAlpha(p[0]) && p[1] == ':' && p[2] == '/' {
		drive := strings.ToUpper(p[:1]) + ":"
		rest := path.Clean(p[2:])
		if rest == "." {
			rest = "/"
		}
		if rest == "/" {
			return drive + "/"
		}
		return drive + rest
	}
	if strings.HasPrefix(p, "//") {
		rest := path.Clean(p[2:])
		if rest == "." {
			return "//"
		}
		return "//" + strings.TrimPrefix(rest, "/")
	}
	if strings.HasPrefix(p, "/") {
		cleaned := path.Clean(p)
		if cleaned == "." {
			return "/"
		}
		return cleaned
	}
	abs, err := filepath.Abs(filepath.FromSlash(p))
	if err != nil {
		abs = filepath.Clean(filepath.FromSlash(p))
	}
	return CanonicalAbsolute(filepath.ToSlash(abs))
}

func fromSlash(p string) string { return filepath.FromSlash(p) }

// resolvedPath resolves symlinks for scope comparisons when the FS supports it.
// On real filesystems this also resolves symlinked ancestors (e.g. macOS
// /var -> /private/var); fake FS values remain lexical when unavailable.
func resolvedPath(fsys FileSystem, p string) string {
	p = CanonicalAbsolute(p)
	if fsys == nil || p == "" {
		return p
	}
	if real, err := fsys.RealPath(p); err == nil && real != "" {
		return CanonicalAbsolute(real)
	}
	return p
}

// pathComparisonKeyFor normalizes canonical paths for same-file/scope
// comparisons when the underlying filesystem is case-insensitive, without
// changing exact-case IDs or matching semantics elsewhere.
func pathComparisonKeyFor(p string, foldCase bool) string {
	p = CanonicalAbsolute(p)
	if foldCase {
		return strings.ToLower(p)
	}
	return p
}

// fsIsCaseInsensitive reports whether fsys is a case-insensitive filesystem.
// Fake/exact-case filesystems remain exact-case regardless of host OS.
func fsIsCaseInsensitive(fsys FileSystem) bool {
	if fsys == nil {
		fsys = OSFS{}
	}
	if c, ok := fsys.(interface{ CaseInsensitive() bool }); ok {
		return c.CaseInsensitive()
	}
	return false
}

func pathComparisonKey(fsys FileSystem, p string) string {
	return pathComparisonKeyFor(p, fsIsCaseInsensitive(fsys))
}

// IsWithinResolved reports whether target is within root after resolving
// symlinks in both paths (scope roots may themselves have symlinked ancestors).
func IsWithinResolved(fsys FileSystem, root, target string) bool {
	return IsWithin(pathComparisonKey(fsys, resolvedPath(fsys, root)), pathComparisonKey(fsys, resolvedPath(fsys, target)))
}

// parentCanonical returns the lexical parent of a canonical path while
// preserving Windows drive and UNC ("//server/share") root prefixes.
func parentCanonical(p string) string {
	p = CanonicalAbsolute(p)
	if p == "" || p == "/" {
		return p
	}
	if strings.HasPrefix(p, "//") {
		parts := strings.Split(strings.TrimPrefix(p, "//"), "/")
		if len(parts) <= 2 {
			return p
		}
		return "//" + strings.Join(parts[:len(parts)-1], "/")
	}
	if len(p) >= 3 && p[1] == ':' && p[2] == '/' {
		rest := p[3:]
		if rest == "" {
			return p
		}
		idx := strings.LastIndex(rest, "/")
		if idx < 0 {
			return p[:3]
		}
		return CanonicalAbsolute(p[:3] + rest[:idx])
	}
	idx := strings.LastIndex(p, "/")
	if idx <= 0 {
		return "/"
	}
	return p[:idx]
}

// ParentCanonical returns the lexical parent of a canonical path while
// preserving Windows drive and UNC root prefixes.
func ParentCanonical(p string) string { return parentCanonical(p) }

// JoinCanonical joins base and a relative path without collapsing a UNC
// prefix, then lexically canonicalizes the result.
func JoinCanonical(base, rel string) string { return joinCanonicalPath(base, rel) }

// joinCanonicalPath joins base and a relative path without collapsing a UNC
// prefix ("//server/share"), then lexically canonicalizes the result.
func joinCanonicalPath(base, rel string) string {
	base = CanonicalAbsolute(base)
	rel = strings.ReplaceAll(rel, "\\", "/")
	if rel == "" {
		return base
	}
	if base == "" {
		return CanonicalAbsolute(rel)
	}
	rel = strings.TrimPrefix(rel, "/")
	if strings.HasSuffix(base, "/") {
		return CanonicalAbsolute(base + rel)
	}
	return CanonicalAbsolute(base + "/" + rel)
}

// ContainmentBoundary chooses the longest ancestor of target among candidates,
// ignoring candidates equal to target (a project root's own symlinked ancestor
// is allowed; symlinks below the boundary are rejected).
func ContainmentBoundary(target string, candidates ...string) string {
	target = CanonicalAbsolute(target)
	best := ""
	for _, c := range candidates {
		if c == "" {
			continue
		}
		cc := CanonicalAbsolute(c)
		if cc == target || !IsWithin(cc, target) {
			continue
		}
		if best == "" || len(cc) > len(best) {
			best = cc
		}
	}
	return best
}

// ancestorDirectories returns absolute directory components from the volume
// root down to target (inclusive).
func ancestorDirectories(target string) []string {
	target = CanonicalAbsolute(target)
	var out []string
	if strings.HasPrefix(target, "//") {
		parts := strings.Split(strings.TrimPrefix(target, "//"), "/")
		if len(parts) >= 2 {
			cur := "//" + parts[0] + "/" + parts[1]
			out = append(out, cur)
			for _, part := range parts[2:] {
				if part == "" {
					continue
				}
				cur = CanonicalAbsolute(cur + "/" + part)
				out = append(out, cur)
			}
		}
		return out
	}
	if len(target) >= 3 && target[1] == ':' && target[2] == '/' {
		cur := target[:2] + "/"
		out = append(out, cur)
		for _, part := range strings.Split(target[3:], "/") {
			if part == "" {
				continue
			}
			cur = CanonicalAbsolute(strings.TrimSuffix(cur, "/") + "/" + part)
			out = append(out, cur)
		}
		return out
	}
	cur := "/"
	for _, part := range strings.Split(strings.TrimPrefix(target, "/"), "/") {
		if part == "" {
			continue
		}
		cur = CanonicalAbsolute(strings.TrimSuffix(cur, "/") + "/" + part)
		out = append(out, cur)
	}
	return out
}

// SymlinkDirectoryInPath reports the first non-allowed symlink component of
// target. Components below a containment boundary are checked; when no
// boundary encloses target, absolute ancestors are checked as well. Symlinks
// that are ancestors of (or equal to) an allowed project root are permitted so
// a project whose own path has a symlinked ancestor continues to work.
func SymlinkDirectoryInPath(fsys FileSystem, target string, allowedRoots []string, boundaries ...string) (string, bool) {
	if fsys == nil {
		return "", false
	}
	target = CanonicalAbsolute(target)
	allowed := func(cur string) bool {
		for _, r := range allowedRoots {
			if r == "" {
				continue
			}
			rr := CanonicalAbsolute(r)
			ck, rk := pathComparisonKey(fsys, cur), pathComparisonKey(fsys, rr)
			if ck == rk || IsWithin(ck, rk) {
				return true
			}
		}
		return false
	}
	if boundary := ContainmentBoundary(target, boundaries...); boundary != "" {
		rel, ok := RelUnder(boundary, target)
		if ok && rel != "" {
			cur := boundary
			for _, part := range strings.Split(rel, "/") {
				cur = joinCanonicalPath(cur, part)
				li, err := fsys.Lstat(cur)
				if err != nil {
					break
				}
				if li.Mode()&os.ModeSymlink != 0 && !allowed(cur) {
					return cur, true
				}
			}
			return "", false
		}
	}
	for _, cur := range ancestorDirectories(target) {
		li, err := fsys.Lstat(cur)
		if err != nil {
			continue
		}
		if li.Mode()&os.ModeSymlink != 0 && !allowed(cur) {
			return cur, true
		}
	}
	return "", false
}

// IsWithin reports whether target is inside root (or equal) using lexical paths.
func IsWithin(root, target string) bool {
	r := CanonicalRootIdentity(root)
	t := CanonicalRootIdentity(target)
	if r == t {
		return true
	}
	if !strings.HasSuffix(r, "/") {
		r += "/"
	}
	return strings.HasPrefix(t, r)
}

func RelUnder(root, target string) (string, bool) {
	r := CanonicalRootIdentity(root)
	t := CanonicalRootIdentity(target)
	if r == t {
		return "", true
	}
	prefix := strings.TrimSuffix(r, "/") + "/"
	if !strings.HasPrefix(t, prefix) {
		return "", false
	}
	return t[len(prefix):], true
}

// BuiltinExcludedWithLayout reports baseline built-in layout/VCS/build exclusions.
func BuiltinExcludedWithLayout(rel string, isDir bool, sdkRoot bool, layout Layout) bool {
	c := CanonicalizeRelative(rel)
	if c == "" {
		return false
	}
	parts := strings.Split(c, "/")
	excl := map[string]bool{}
	for _, e := range layout.BuiltinExclusions {
		excl[e] = true
	}
	for i, part := range parts {
		if isDir || i < len(parts)-1 {
			if excl[part] {
				return true
			}
			if sdkRoot && i == 0 {
				switch part {
				case "docs", "samples", "include":
					return true
				}
			}
		}
		if part == "native" || part == "app-native" {
			return true
		}
	}
	last := parts[len(parts)-1]
	if last == ".git" || last == ".dragonruby" {
		return true
	}
	if !isDir {
		lower := strings.ToLower(path.Ext(last))
		for _, ext := range layout.NativeExtensions {
			if strings.ToLower(ext) == lower {
				return true
			}
		}
		if last == "ext-bindings.c" {
			return true
		}
	}
	return false
}

// BuiltinExcluded reports baseline exclusions using the safe default layout.
func BuiltinExcluded(rel string, isDir bool, sdkRoot bool) bool {
	return BuiltinExcludedWithLayout(rel, isDir, sdkRoot, DefaultLayout())
}

func isNativePath(rel string, layout Layout) bool {
	c := CanonicalizeRelative(rel)
	parts := strings.Split(c, "/")
	for _, p := range parts {
		if p == "native" || p == "app-native" {
			return true
		}
	}
	last := parts[len(parts)-1]
	if last == "ext-bindings.c" {
		return true
	}
	ext := strings.ToLower(path.Ext(last))
	for _, e := range layout.NativeExtensions {
		if strings.ToLower(e) == ext {
			return true
		}
	}
	return false
}

// Classify returns role/language using the default layout.
func Classify(rel string) (Role, Language) {
	r, l, _, _ := ClassifyWithLayout(rel, DefaultLayout())
	return r, l
}

// ClassifyWithLayout classifies a game-root-relative path into role, language,
// category, and asset kind using metadata-driven layout/registry facts.
func ClassifyWithLayout(rel string, layout Layout) (Role, Language, string, string) {
	c := CanonicalizeRelative(rel)
	lower := strings.ToLower(c)
	ext := strings.ToLower(path.Ext(lower))
	base := path.Base(c)
	lowerBase := strings.ToLower(base)

	// Reserved filename/path roles take precedence over extension registry.
	if c == "zilant.toml" {
		return RoleProjectConfig, LangTOML, "config", ""
	}
	if c == "app/main.rb" {
		return RoleBootEntry, LangRuby, "source", ""
	}
	if c == "app/main.rbc" {
		return RoleBootEntry, LangRBC, "source", ""
	}
	switch lower {
	case "app/repl.rb", "repl.rb", "app/tests.rb", "app/test.rb", "app/stdin.rb":
		return RoleConditionalSpecial, LangRuby, "source", ""
	}
	if strings.HasPrefix(lower, "tests/") && strings.HasSuffix(lower, "tests.rb") {
		return RoleAutoTest, LangRuby, "test", ""
	}
	if isNativePath(c, layout) {
		return RoleNativeExtension, LangUnknown, "native", ""
	}
	if strings.HasPrefix(lower, "metadata/") {
		switch lowerBase {
		case "cvars.txt", "game_metadata.txt", "ios_metadata.txt", "steam_metadata.txt":
			return RoleConfig, LangConfig, "config", ""
		}
		if strings.HasPrefix(lowerBase, "game_metadata.example-") && strings.HasSuffix(lowerBase, ".txt") {
			return RoleConfigExample, LangConfig, "config", ""
		}
		switch lowerBase {
		case "dragonruby_remote_hotload", "dragonruby_steam_build", "dragonruby_production_build":
			return RoleMarker, LangUnknown, "marker", ""
		}
		if strings.HasSuffix(lowerBase, ".xml") {
			return RoleMarker, LangUnknown, "marker", ""
		}
	}
	for _, marker := range layout.Markers {
		if lower == strings.ToLower(marker) {
			return RoleMarker, LangUnknown, "marker", ""
		}
	}
	if ext == ".rb" {
		return RoleOrdinary, LangRuby, "source", ""
	}
	if ext == ".rbs" {
		return RoleRBS, LangRBS, "rbs", ""
	}
	if ext == ".hlsl" || ext == ".glsl" {
		return RoleHLSL, LangHLSL, "shader", "shader"
	}
	if strings.HasPrefix(lower, "metadata/") {
		// metadata assets still follow registry below
	}
	for _, rule := range layout.AssetRules {
		for _, e := range rule.Extensions {
			if strings.ToLower(e) == ext {
				return RoleAsset, LangUnknown, "asset", rule.Kind
			}
		}
	}
	// Known asset directories with unknown extension remain asset-classified.
	if strings.HasPrefix(lower, "sprites/") || strings.HasPrefix(lower, "sounds/") || strings.HasPrefix(lower, "fonts/") || strings.HasPrefix(lower, "shaders/") {
		kind := ""
		switch {
		case strings.HasPrefix(lower, "sprites/"):
			kind = "sprite"
		case strings.HasPrefix(lower, "sounds/"):
			kind = "audio"
		case strings.HasPrefix(lower, "fonts/"):
			kind = "font"
		case strings.HasPrefix(lower, "shaders/"):
			kind = "shader"
		}
		return RoleAsset, LangUnknown, "asset", kind
	}
	if ext == ".txt" || ext == ".json" || ext == ".xml" || ext == ".csv" || ext == ".off" || ext == ".md" || strings.HasPrefix(lower, "data/") {
		return RoleDataFile, LangUnknown, "data", ""
	}
	return RoleUnknown, LangUnknown, "unknown", ""
}

// SniffLanguage performs bounded, unambiguous content sniffing for LSP fallback
// only. It never overrides explicit filename/metadata roles.
func SniffLanguage(fsys FileSystem, absPath string, maxBytes int) Language {
	b, err := ReadSniff(fsys, absPath, maxBytes)
	if err != nil || len(b) == 0 {
		return LangUnknown
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	firstLine := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		firstLine = text[:i]
	}
	if strings.HasPrefix(firstLine, "#!/usr/bin/env ruby") || strings.HasPrefix(firstLine, "#!/usr/bin/ruby") {
		return LangRuby
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "cbuffer") || strings.Contains(lower, "sv_target") || strings.Contains(lower, "float4 main(") {
		return LangHLSL
	}
	if strings.HasPrefix(strings.TrimSpace(text), "schema-version") || strings.Contains(text, "[engine]") || strings.Contains(text, "[lint]") {
		return LangTOML
	}
	if strings.HasPrefix(firstLine, "class ") || strings.HasPrefix(firstLine, "module ") || strings.Contains(text, "\nend\n") {
		return LangRuby
	}
	return LangUnknown
}

type GameRootStatus string

const (
	RootConfirmed             GameRootStatus = "confirmed"
	RootCandidateMissingEntry GameRootStatus = "candidate-missing-boot-entry"
	RootWorkspaceFallback     GameRootStatus = "workspace-fallback"
)

type GameRoot struct {
	Root          string
	Status        GameRootStatus
	Marker        string
	SDKRoot       string // set when discovered under a full-SDK layout
	ConfigRoot    string
	PackagingRisk bool // config inside game root will be packaged (spike-verified)
}

type WorkspaceInfo struct {
	Root       string
	GameRoots  []GameRoot
	ConfigRoot string
}

// FindGameRoot walks upward from start looking for confirmed/candidate game roots.
func FindGameRoot(fsys FileSystem, start string) (*GameRoot, error) {
	abs := CanonicalAbsolute(start)
	startPath := abs
	info, err := fsys.Stat(abs)
	if err == nil && !info.IsDir() {
		abs = parentCanonical(abs)
	}
	cur := abs
	for {
		root, ok := checkGameRoot(fsys, cur)
		if ok {
			// A synthesized SDK-root -> <sdk>/mygame result is only valid when
			// starting at the SDK root itself or inside <sdk>/mygame. Paths in
			// SDK docs/samples/tooling must not inherit the SDK's bundled game.
			if root.SDKRoot != "" && root.Root != cur {
				if startPath == cur || IsWithin(root.Root, startPath) {
					return &root, nil
				}
			} else {
				return &root, nil
			}
		}
		parent := parentCanonical(cur)
		if parent == cur {
			return nil, nil
		}
		cur = parent
	}
}

func checkGameRoot(fsys FileSystem, dir string) (GameRoot, bool) {
	if sdk, ok := LooksLikeSDKRoot(fsys, dir); ok {
		game := joinCanonicalPath(dir, "mygame")
		if gr, ok2 := checkGameRootAt(fsys, game); ok2 {
			gr.SDKRoot = sdk
			return gr, true
		}
	}
	if filepath.Base(fromSlash(dir)) == "mygame" {
		parent := parentCanonical(dir)
		if sdk, ok := LooksLikeSDKRoot(fsys, parent); ok {
			if gr, ok2 := checkGameRootAt(fsys, dir); ok2 {
				gr.SDKRoot = sdk
				return gr, true
			}
		}
	}
	return checkGameRootAt(fsys, dir)
}

// exactPathExists checks each path segment against actual directory entries so
// marker detection remains exact-case even on case-insensitive filesystems.
func exactPathExists(fsys FileSystem, base, rel string, wantDir bool) bool {
	rel = CanonicalizeRelative(rel)
	if rel == "" {
		return false
	}
	parts := strings.Split(rel, "/")
	cur := CanonicalAbsolute(base)
	for i, part := range parts {
		entries, err := fsys.ReadDir(cur)
		if err != nil {
			return false
		}
		found := false
		isDir := false
		isLink := false
		for _, e := range entries {
			if e.Name() == part {
				found = true
				isLink = e.Type()&os.ModeSymlink != 0
				isDir = e.IsDir() && !isLink
				break
			}
		}
		if !found {
			return false
		}
		cur = joinCanonicalPath(cur, part)
		if i < len(parts)-1 {
			if !isDir {
				return false
			}
			continue
		}
		if wantDir {
			return isDir
		}
		if isLink {
			real, err := fsys.RealPath(cur)
			if err != nil || !IsWithinResolved(fsys, base, real) {
				return false
			}
		}
		info, err := fsys.Stat(cur)
		return err == nil && !info.IsDir()
	}
	return false
}

func checkGameRootAt(fsys FileSystem, dir string) (GameRoot, bool) {
	if exactPathExists(fsys, dir, "app/main.rb", false) {
		return GameRoot{Root: dir, Status: RootConfirmed, Marker: "app/main.rb"}, true
	}
	if exactPathExists(fsys, dir, "app/main.rbc", false) {
		return GameRoot{Root: dir, Status: RootConfirmed, Marker: "app/main.rbc"}, true
	}
	appOK := exactPathExists(fsys, dir, "app", true)
	metaOK := exactPathExists(fsys, dir, "metadata/game_metadata.txt", false)
	if appOK && metaOK {
		return GameRoot{Root: dir, Status: RootCandidateMissingEntry, Marker: "app/+metadata/game_metadata.txt"}, true
	}
	return GameRoot{}, false
}

// LooksLikeSDKRoot conservatively detects DragonRuby full-SDK roots.
func LooksLikeSDKRoot(fsys FileSystem, dir string) (string, bool) {
	hasFile := func(rel string) bool { return exactPathExists(fsys, dir, rel, false) }
	hasDir := func(rel string) bool { return exactPathExists(fsys, dir, rel, true) }
	mygameMain := hasFile("mygame/app/main.rb") || hasFile("mygame/app/main.rbc")
	if !mygameMain {
		return "", false
	}
	score := 0
	if hasFile("VERSION.txt") {
		score++
	}
	if hasDir(".dragonruby") {
		score++
	}
	if hasDir("docs/oss/dragon") || hasDir("docs/oss") {
		score++
	}
	if hasFile("dragonruby") || hasFile("dragonruby.exe") {
		score++
	}
	if score >= 2 {
		return CanonicalAbsolute(dir), true
	}
	return "", false
}

// FindWorkspaceRoot finds nearest enclosing VCS root (git dir/file) or start dir.
func FindWorkspaceRoot(fsys FileSystem, start string) string {
	abs := CanonicalAbsolute(start)
	if info, err := fsys.Stat(abs); err == nil && !info.IsDir() {
		abs = parentCanonical(abs)
	}
	cur := abs
	for {
		if _, err := fsys.Stat(joinCanonicalPath(cur, ".git")); err == nil {
			return cur
		}
		parent := parentCanonical(cur)
		if parent == cur {
			return abs
		}
		cur = parent
	}
}

// ResolveGameRoots discovers game roots beneath a workspace root deterministically.
func ResolveGameRoots(fsys FileSystem, workspaceRoot string, explicit []string) ([]GameRoot, error) {
	root := CanonicalAbsolute(workspaceRoot)
	if len(explicit) > 0 {
		out := make([]GameRoot, 0, len(explicit))
		seen := map[string]bool{}
		for _, d := range explicit {
			abs := CanonicalAbsolute(d)
			if gr, ok := checkGameRoot(fsys, abs); ok && !seen[gr.Root] {
				seen[gr.Root] = true
				out = append(out, gr)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Root < out[j].Root })
		return out, nil
	}
	rootMap := map[string]GameRoot{}
	addRoot := func(dir string) {
		if gr, ok := checkGameRoot(fsys, dir); ok {
			if existing, exists := rootMap[gr.Root]; exists && existing.SDKRoot != "" && gr.SDKRoot == "" {
				gr.SDKRoot = existing.SDKRoot
			}
			rootMap[gr.Root] = gr
		}
	}
	addRoot(root)
	err := walkRoots(fsys, root, root, 0, addRoot)
	roots := make([]GameRoot, 0, len(rootMap))
	for _, gr := range rootMap {
		roots = append(roots, gr)
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].Root < roots[j].Root })
	return roots, err
}

func walkRoots(fsys FileSystem, sdkRoot, dir string, depth int, visit func(string)) error {
	if depth > 64 {
		return nil
	}
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	_, isSDK := LooksLikeSDKRoot(fsys, dir)
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && e.Type()&os.ModeSymlink == 0 {
			continue
		}
		full := joinCanonicalPath(dir, name)
		if e.Type()&os.ModeSymlink != 0 {
			continue // never traverse directory symlinks
		}
		if BuiltinExcludedWithLayout(name, true, false, DefaultLayout()) && name != "mygame" {
			continue
		}
		if isSDK && (name == "docs" || name == "samples" || name == "include" || name == ".dragonruby") {
			continue
		}
		// Do not descend into nested VCS repositories during auto-discovery.
		if _, err := fsys.Stat(joinCanonicalPath(full, ".git")); err == nil {
			continue
		}
		visit(full)
		_ = walkRoots(fsys, sdkRoot, full, depth+1, visit)
	}
	return nil
}

// ConfigScopeRoot returns the directory containing configPath.
func ConfigScopeRoot(configPath string) string {
	return parentCanonical(configPath)
}

// GameRootDisplay returns path display relative to cwd when possible.
func GameRootDisplay(cwd, root string) string {
	return displayPath(cwd, root)
}

func joinPath(cwd, p string) string {
	return ResolveOperandPathFor(cwd, p, runtime.GOOS)
}

func joinPathFor(cwd, p, platform string) string {
	return ResolveOperandPathFor(cwd, p, platform)
}

// windowsDriveOf returns "C:" for a canonical Windows drive path, or "".
func windowsDriveOf(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		return strings.ToUpper(p[:1]) + ":"
	}
	return ""
}

// ResolveOperandPath resolves a CLI/config operand relative to cwd using
// platform-independent slash/canonical rules.
func ResolveOperandPath(cwd, p string) string {
	return ResolveOperandPathFor(cwd, p, runtime.GOOS)
}

// ResolveOperandPathFor resolves an operand for a host platform. On Windows a
// rooted path without a drive (e.g. "/foo" or "\foo") resolves against the
// current drive (taken from canonical cwd, matching os.Stat behavior) instead
// of becoming a drive-less absolute identity. Synthetic POSIX paths on other
// platforms remain unchanged.
func ResolveOperandPathFor(cwd, p, platform string) string {
	if platform == "" {
		platform = runtime.GOOS
	}
	p = strings.ReplaceAll(p, "\\", "/")
	cwdCanon := CanonicalAbsolute(cwd)
	if platform == "windows" && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") {
		if drive := windowsDriveOf(cwdCanon); drive != "" {
			return CanonicalAbsolute(drive + p)
		}
		if runtime.GOOS == "windows" {
			if abs, err := filepath.Abs(filepath.FromSlash(p)); err == nil {
				return CanonicalAbsolute(filepath.ToSlash(abs))
			}
		}
		return CanonicalAbsolute(p)
	}
	if isSlashAbsolute(p) {
		return CanonicalAbsolute(p)
	}
	return joinCanonicalPath(cwdCanon, p)
}

func displayPath(cwd, abs string) string {
	abs = CanonicalAbsolute(abs)
	if rel, ok := RelUnder(cwd, abs); ok {
		if rel == "" {
			return "."
		}
		return rel
	}
	return abs
}

// MatchRelative reports whether rel matches a single gitignore-style pattern.
func MatchRelative(pattern, rel string, isDir bool) bool {
	rules := ParseIgnore("", "pattern", []byte(pattern))
	set := IgnoreSet{Rules: rules}
	m, _ := set.Match(rel, isDir)
	return m
}
