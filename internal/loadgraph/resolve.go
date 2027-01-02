package loadgraph

import (
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/workspace"
)

// IndexedFile is one F06-indexed canonical game-root entry used for exact-case
// resolution lookups.
type IndexedFile struct {
	Path     string
	ID       workspace.FileID
	Role     workspace.Role
	Language workspace.Language
}

// Resolver resolves folded require/require_relative paths against an exact-case
// F06-indexed game-root key set. It never reads the filesystem, folds host case,
// or traverses symlinks.
type Resolver struct {
	files map[string]IndexedFile
}

// NewResolver builds a resolver from graph file nodes.
func NewResolver(nodes []FileNode) *Resolver {
	r := &Resolver{files: map[string]IndexedFile{}}
	for _, n := range nodes {
		if n.ID.Path == "" {
			continue
		}
		if _, exists := r.files[n.ID.Path]; exists {
			continue
		}
		r.files[n.ID.Path] = IndexedFile{Path: n.ID.Path, ID: n.ID, Role: n.Role, Language: n.Language}
	}
	return r
}

// NewResolverFromPaths builds a deterministic resolver for path-only inputs
// (tests/fuzz helpers). IDs use a synthetic /game game-root scope.
func NewResolverFromPaths(paths []string) *Resolver {
	r := &Resolver{files: map[string]IndexedFile{}}
	scope := workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/game"}
	for _, p := range paths {
		clean, out, ok := normalizeRelativePath(p)
		if !ok || out {
			continue
		}
		if _, exists := r.files[clean]; exists {
			continue
		}
		role, lang, _, _ := workspace.ClassifyWithLayout(clean, workspace.DefaultLayout())
		r.files[clean] = IndexedFile{
			Path: clean,
			ID:   workspace.FileID{Scope: scope, Path: clean},
			Role: role, Language: lang,
		}
	}
	return r
}

// Resolve resolves raw path for callee ("require" or "require_relative") from
// sourcePath (canonical game-root-relative source path; empty uses the
// context-free app/main.rb require_relative fallback per F16 M3-LG-022).
func (r *Resolver) Resolve(raw, callee, sourcePath string) Resolution {
	res := r.resolve(raw, callee, sourcePath)
	res.Provenance = resolutionProvenance(callee, res.Status, res.ShaderTarget)
	return res
}

func (r *Resolver) resolve(raw, callee, sourcePath string) Resolution {
	res := Resolution{RawPath: raw, Base: "game-root"}
	if callee != CalleeRequire && callee != CalleeRequireRelative {
		res.Status = TargetUnknown
		res.Reason = "unsupported-callee"
		return res
	}
	if callee == CalleeRequireRelative {
		res.Base = "containing-file"
	}
	joined := raw
	if callee == CalleeRequireRelative {
		baseSource := sourcePath
		if baseSource == "" {
			baseSource = "app/main.rb"
			res.Base = "fallback-app-main"
		}
		if !validSourcePath(baseSource) {
			baseSource = "app/main.rb"
			res.Base = "fallback-app-main"
		}
		dir := path.Dir(strings.ReplaceAll(baseSource, "\\", "/"))
		if dir == "." || dir == "/" {
			dir = ""
		}
		if dir != "" {
			joined = dir + "/" + raw
		}
	}
	res.JoinedPath = joined
	if raw == "" {
		res.Status = TargetUnsupported
		res.Reason = "empty-path"
		return res
	}
	if !utf8.ValidString(raw) || containsUnsupportedPathChar(raw) {
		res.Status = TargetUnsupported
		res.Reason = "invalid-path-characters"
		return res
	}
	if abs, reason := absoluteLikePath(raw); abs {
		res.Status = TargetAbsolute
		res.Reason = reason
		return res
	}
	if strings.Contains(raw, "\\") {
		res.Status = TargetUnsupported
		res.Reason = "backslash-separator"
		return res
	}
	if strings.Contains(joined, "\\") {
		res.Status = TargetUnsupported
		res.Reason = "backslash-separator"
		return res
	}
	if strings.HasSuffix(raw, "/") || strings.HasSuffix(joined, "/") {
		res.Status = TargetUnsupported
		res.Reason = "trailing-separator"
		return res
	}
	clean, escaped, ok := normalizeRelativePath(joined)
	if escaped {
		res.Status = TargetOutOfRoot
		res.Reason = "lexical-escape"
		return res
	}
	if !ok {
		res.Status = TargetUnsupported
		res.Reason = "empty-canonical-path"
		return res
	}
	res.CanonicalPath = clean
	if strings.HasSuffix(clean, ".hlsl") {
		res.Status = TargetUnsupported
		res.Reason = "hlsl-shader-target"
		res.ShaderTarget = true
		res.Candidates = []string{clean}
		return res
	}
	var candidateB string
	switch {
	case strings.HasSuffix(clean, ".rb"):
		candidateB = clean
	case strings.HasSuffix(clean, ".rbc"):
		candidateB = strings.ReplaceAll(clean, ".rbc", ".rb")
	default:
		candidateB = clean + ".rb"
	}
	candidateC := candidateB + "c"
	res.Candidates = []string{candidateB, candidateC}
	if r != nil {
		if target, exists := r.files[candidateC]; exists {
			res.Status = TargetCompiledTarget
			res.TargetPath = target.Path
			res.TargetID = target.ID
			res.HasTarget = true
			res.TargetRole = target.Role
			res.TargetLanguage = target.Language
			return res
		}
		if target, exists := r.files[candidateB]; exists {
			res.Status = TargetResolved
			res.TargetPath = target.Path
			res.TargetID = target.ID
			res.HasTarget = true
			res.TargetRole = target.Role
			res.TargetLanguage = target.Language
			return res
		}
	}
	res.Status = TargetMissingTarget
	res.Reason = "no-candidate-exists"
	return res
}

// ResolveRequire is a path-only convenience helper for tests/fuzz targets.
func ResolveRequire(raw, callee, sourcePath string, indexedPaths []string) Resolution {
	return NewResolverFromPaths(indexedPaths).Resolve(raw, callee, sourcePath)
}

func resolutionProvenance(callee string, status TargetStatus, shader bool) []string {
	out := []string{"F16:load-graph-facts M3-LG-009..014"}
	add := func(s string) {
		for _, existing := range out {
			if existing == s {
				return
			}
		}
		out = append(out, s)
	}
	if callee == CalleeRequireRelative {
		add("F16:load-graph-facts M3-LG-011/M3-LG-022/M3-LG-039")
	}
	switch status {
	case TargetCompiledTarget:
		add("F16:load-graph-facts M3-LG-013/M3-LG-015")
	case TargetMissingTarget:
		add("F16:load-graph-facts M3-LG-018/M3-LG-038")
	case TargetOutOfRoot, TargetAbsolute, TargetUnsupported:
		add("F16:load-graph-facts M3-LG-019..021")
	}
	if shader {
		add("F16:load-graph-facts M3-LG-017")
	}
	return out
}

func validSourcePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") || strings.Contains(p, "\\") {
		return false
	}
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		return false
	}
	return !containsUnsupportedPathChar(p) && utf8.ValidString(p)
}

func containsUnsupportedPathChar(s string) bool {
	for _, r := range s {
		if r == 0 || r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func absoluteLikePath(raw string) (bool, string) {
	if strings.HasPrefix(raw, "//") {
		return true, "unc-path"
	}
	if strings.HasPrefix(raw, "/") {
		return true, "absolute-path"
	}
	if strings.HasPrefix(raw, "\\") {
		return true, "backslash-absolute-path"
	}
	if strings.HasPrefix(raw, "~") {
		return true, "tilde-path"
	}
	if len(raw) >= 2 && isASCIIAlpha(raw[0]) && raw[1] == ':' {
		return true, "drive-path"
	}
	return false, ""
}

// normalizeRelativePath lexically cleans '.' and '..' segments without host
// case folding or filesystem access. It reports escaped when '..' pops above
// the game-root base.
func normalizeRelativePath(raw string) (clean string, escaped bool, ok bool) {
	raw = strings.ReplaceAll(raw, "\\", "/")
	parts := strings.Split(raw, "/")
	stack := make([]string, 0, len(parts))
	for _, seg := range parts {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(stack) == 0 {
				return "", true, false
			}
			stack = stack[:len(stack)-1]
		default:
			stack = append(stack, seg)
		}
	}
	if len(stack) == 0 {
		return "", false, false
	}
	return strings.Join(stack, "/"), false, true
}

// CandidatePaths returns a sorted copy of candidate paths in a Resolution.
func (r Resolution) CandidatePaths() []string {
	out := append([]string(nil), r.Candidates...)
	sort.Strings(out)
	return out
}
