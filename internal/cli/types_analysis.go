package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/inlinerbs"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

type typesAnalysisState struct {
	rt           *cmdRuntime
	opts         *RunOptions
	resolved     *resolvedTargets
	envByCtx     map[string]*typecheck.Environment
	contents     map[string][]byte
	ctxByDisp    map[string]*rootContext
	targetsByCtx map[string][]typesTarget
}

type typesTarget struct {
	Path    string
	Display string
	Stdin   bool
}

func newTypesAnalysisState(rt *cmdRuntime, opts *RunOptions, resolved *resolvedTargets) *typesAnalysisState {
	st := &typesAnalysisState{
		rt: rt, opts: opts, resolved: resolved,
		envByCtx: map[string]*typecheck.Environment{},
		contents: map[string][]byte{}, ctxByDisp: map[string]*rootContext{},
		targetsByCtx: map[string][]typesTarget{},
	}
	for _, t := range resolved.targets {
		ctx, cf, err := rt.ctxForPath(t.Path, t.Virtual || t.Stdin)
		if err == nil && cf == nil && ctx != nil {
			display := t.Display
			if t.Stdin && t.Record != nil {
				display = t.Record.RawPath
			}
			st.ctxByDisp[display] = ctx
			st.targetsByCtx[ctx.Key] = append(st.targetsByCtx[ctx.Key], typesTarget{Path: t.Path, Display: display, Stdin: t.Stdin})
		}
	}
	return st
}

func isRBSPath(path string) bool { return strings.EqualFold(filepath.Ext(path), ".rbs") }
func isRBPath(path string) bool  { return strings.EqualFold(filepath.Ext(path), ".rb") }

func (st *typesAnalysisState) contextForDisplay(path string) *rootContext {
	if ctx := st.ctxByDisp[path]; ctx != nil {
		return ctx
	}
	abs := workspace.ResolveOperandPathFor(st.rt.cwd, path, st.rt.opts.Platform)
	ctx, cf, err := st.rt.ctxForPath(abs, false)
	if err == nil && cf == nil {
		return ctx
	}
	if len(st.resolved.contexts) == 1 {
		return st.resolved.contexts[0]
	}
	return nil
}

func typeSeverity(ctx *rootContext) (diag.Severity, bool) {
	if ctx == nil {
		return "", false
	}
	raw := strings.TrimSpace(ctx.Effective.RBS.TypeDiagnostics.Value)
	if raw == "" || raw == "off" {
		return "", false
	}
	sev, ok := diag.ValidSeverity(raw)
	return sev, ok
}

func analyzeDefaultWithTypes(ctx context.Context, rt *cmdRuntime, opts *RunOptions, resolved *resolvedTargets, st *typesAnalysisState, path string, content []byte, profile syntax.Profile) ([]diag.Diagnostic, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if isRBSPath(path) {
		res, err := rbsparser.Parse(ctx, content, rbsparser.Options{Path: path})
		if err != nil {
			return nil, err
		}
		var out []diag.Diagnostic
		for _, d := range res.Diagnostics {
			if d.Path == "" {
				d.Path = path
			}
			out = append(out, d)
		}
		ctxRoot := st.contextForDisplay(path)
		sev, enabled := typeSeverity(ctxRoot)
		if enabled {
			env, err := st.environment(ctx, ctxRoot, path, content, profile, true)
			if err != nil {
				return nil, err
			}
			_ = sev
			out = append(out, st.scopeDiagnostics(ctxRoot, env)...)
		}
		return out, nil
	}
	if !isRBPath(path) {
		return validateNonRubyUTF8(path, content), nil
	}
	pres, err := parser.Parse(ctx, content, parser.Options{Profile: profile})
	if err != nil {
		return nil, err
	}
	var out []diag.Diagnostic
	for _, d := range pres.Diagnostics {
		if d.Path == "" {
			d.Path = path
		}
		out = append(out, d)
	}
	inlineRes, ierr := inlinerbs.Extract(ctx, pres, inlinerbs.Options{Path: path})
	if ierr != nil {
		return nil, ierr
	}
	for _, d := range inlineRes.Diagnostics {
		if d.Path == "" {
			d.Path = path
		}
		out = append(out, d)
	}
	ctxRoot := st.contextForDisplay(path)
	sev, enabled := typeSeverity(ctxRoot)
	if !enabled {
		return out, nil
	}
	env, err := st.environment(ctx, ctxRoot, path, content, profile, false)
	if err != nil {
		return nil, err
	}
	out = append(out, st.scopeDiagnostics(ctxRoot, env)...)
	tdiags, err := typecheck.Check(ctx, env, content, typecheck.CheckOptions{
		Path: path, SyntaxProfile: profile, Severity: sev, MaxDiagnostics: typecheck.DefaultMaxTypeDiagnostics,
	})
	if err != nil {
		return nil, err
	}
	out = append(out, tdiags...)
	return out, nil
}

func (st *typesAnalysisState) scopeDiagnostics(ctx *rootContext, env *typecheck.Environment) []diag.Diagnostic {
	if env == nil || ctx == nil {
		return nil
	}
	// Scope environment diagnostics are returned on every analysis pass. Normal
	// lint and fix-apply normalize/dedupe identical diagnostics, ensuring scope
	// diagnostics survive the final --fix re-analysis pass. Assign any
	// pathless scope diagnostic a stable scope path so multiple targets in the
	// same scope dedupe it once instead of attributing it to each target.
	scopePath := ""
	for _, candidate := range []string{ctx.Effective.ScopeRoot, ctx.GameRoot, ctx.WorkspaceRoot} {
		if candidate == "" {
			continue
		}
		if rel := displayRel(st.rt.cwd, candidate); rel != "" {
			scopePath = rel
			break
		}
	}
	if scopePath == "" {
		scopePath = "."
	}
	raw := env.Diagnostics()
	out := make([]diag.Diagnostic, 0, len(raw))
	for _, d := range raw {
		if d.Path == "" {
			d.Path = scopePath
		}
		out = append(out, d)
	}
	return out
}

func (st *typesAnalysisState) environment(ctx context.Context, ctxRoot *rootContext, targetPath string, targetContent []byte, profile syntax.Profile, targetRBS bool) (*typecheck.Environment, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ctxRoot == nil {
		// Best-effort single-file context.
		files := []typecheck.File{{Path: targetPath, Content: append([]byte(nil), targetContent...)}}
		opts := typecheck.Options{ProfileID: "dragonruby-7.25", SyntaxProfile: profile}
		if targetRBS {
			opts.RBSFiles = files
		} else {
			opts.RubyFiles = files
		}
		return typecheck.Build(ctx, opts)
	}
	if env, ok := st.envByCtx[ctxRoot.Key]; ok {
		return env, nil
	}
	opts, err := st.buildEnvOptions(ctx, ctxRoot, profile)
	if err != nil {
		return nil, err
	}
	// Pre-collect all resolved targets belonging to this context before the
	// first build so explicit .rbs/.rb targets outside discovery (for example
	// `lint a.rbs b.rbs`) participate in the same environment cache.
	for _, tr := range st.targetsByCtx[ctxRoot.Key] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var content []byte
		if tr.Display == targetPath {
			content = append([]byte(nil), targetContent...)
		} else if tr.Stdin {
			continue
		} else {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			b, rerr := st.rt.opts.FS.ReadFile(tr.Path)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if rerr != nil {
				return nil, rerr
			}
			content = append([]byte(nil), b...)
		}
		st.contents[tr.Display] = content
		isRBS := isRBSPath(tr.Display)
		if tr.Display == targetPath {
			isRBS = targetRBS
		}
		if isRBS {
			opts.RBSFiles = upsertTypeFile(opts.RBSFiles, tr.Display, content)
		} else if isRBPath(tr.Display) {
			opts.RubyFiles = upsertTypeFile(opts.RubyFiles, tr.Display, content)
		}
	}
	// Ensure the current target content (including stdin virtual paths) is in
	// the corresponding layer.
	if targetRBS {
		found := false
		for i := range opts.RBSFiles {
			if opts.RBSFiles[i].Path == targetPath {
				opts.RBSFiles[i].Content = append([]byte(nil), targetContent...)
				found = true
				break
			}
		}
		if !found {
			opts.RBSFiles = append(opts.RBSFiles, typecheck.File{Path: targetPath, Content: append([]byte(nil), targetContent...)})
		}
	} else {
		found := false
		for i := range opts.RubyFiles {
			if opts.RubyFiles[i].Path == targetPath {
				opts.RubyFiles[i].Content = append([]byte(nil), targetContent...)
				found = true
				break
			}
		}
		if !found {
			opts.RubyFiles = append(opts.RubyFiles, typecheck.File{Path: targetPath, Content: append([]byte(nil), targetContent...)})
		}
	}
	st.contents[targetPath] = append([]byte(nil), targetContent...)
	env, err := typecheck.Build(ctx, opts)
	if err != nil {
		return nil, err
	}
	st.envByCtx[ctxRoot.Key] = env
	return env, nil
}

func upsertTypeFile(files []typecheck.File, path string, content []byte) []typecheck.File {
	for i := range files {
		if files[i].Path == path {
			files[i].Content = content
			return files
		}
	}
	return append(files, typecheck.File{Path: path, Content: content})
}

func (st *typesAnalysisState) buildEnvOptions(ctx context.Context, ctxRoot *rootContext, profile syntax.Profile) (typecheck.Options, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rt := st.rt
	opts := typecheck.Options{
		ProfileID: ctxRoot.Engine.ProfileID, SyntaxProfile: profile,
		ConfigRBSPaths: append([]string(nil), ctxRoot.Effective.RBS.Paths.Value...),
	}
	if opts.ProfileID == "" {
		opts.ProfileID = "dragonruby-7.25"
	}
	scopeRoot := ctxRoot.Effective.ScopeRoot
	if scopeRoot == "" {
		scopeRoot = ctxRoot.GameRoot
	}
	if scopeRoot == "" {
		scopeRoot = ctxRoot.WorkspaceRoot
	}
	if scopeRoot == "" {
		return opts, nil
	}
	if err := ctx.Err(); err != nil {
		return opts, err
	}
	disc := rt.discoveryOptions(ctxRoot)
	recs, _, derr := workspace.Discover(rt.opts.FS, scopeRoot, disc)
	if err := ctx.Err(); err != nil {
		return opts, err
	}
	if derr != nil {
		return opts, derr
	}
	opts.ScopeRoot = displayRel(rt.cwd, scopeRoot)
	configuredPatterns := normalizeRBSConfigPatterns(ctxRoot.Effective.RBS.Paths.Value, scopeRoot, rt.opts.Platform)
	opts.ConfigRBSPaths = append([]string(nil), configuredPatterns...)
	seenRBS := map[string]bool{}
	for _, r := range recs {
		if err := ctx.Err(); err != nil {
			return opts, err
		}
		if r.Excluded {
			continue
		}
		display := displayRel(rt.cwd, r.AbsPath)
		switch r.Language {
		case workspace.LangRuby:
			if r.Role == workspace.RoleNativeExtension {
				continue
			}
			if err := ctx.Err(); err != nil {
				return opts, err
			}
			b, rerr := rt.opts.FS.ReadFile(r.AbsPath)
			if err := ctx.Err(); err != nil {
				return opts, err
			}
			if rerr != nil {
				return opts, rerr
			}
			opts.RubyFiles = append(opts.RubyFiles, typecheck.File{Path: display, Content: b})
			st.contents[display] = append([]byte(nil), b...)
		case workspace.LangRBS:
			rel, ok := workspace.RelUnder(scopeRoot, r.AbsPath)
			if !ok {
				continue
			}
			rel = workspace.CanonicalizeRelative(rel)
			matches := strings.HasPrefix(rel, "sig/")
			if !matches {
				for _, pat := range configuredPatterns {
					if workspace.MatchGlob(pat, rel) || workspace.MatchRelative(pat, rel, false) {
						matches = true
						break
					}
				}
			}
			if !matches || seenRBS[display] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return opts, err
			}
			b, rerr := rt.opts.FS.ReadFile(r.AbsPath)
			if err := ctx.Err(); err != nil {
				return opts, err
			}
			if rerr != nil {
				return opts, rerr
			}
			opts.RBSFiles = append(opts.RBSFiles, typecheck.File{Path: display, Content: b})
			st.contents[display] = append([]byte(nil), b...)
			seenRBS[display] = true
		}
	}
	sort.Slice(opts.RubyFiles, func(i, j int) bool { return opts.RubyFiles[i].Path < opts.RubyFiles[j].Path })
	sort.Slice(opts.RBSFiles, func(i, j int) bool { return opts.RBSFiles[i].Path < opts.RBSFiles[j].Path })
	return opts, nil
}

func normalizeRBSConfigPatterns(patterns []string, scopeRoot, platform string) []string {
	out := make([]string, 0, len(patterns))
	for _, raw := range patterns {
		p := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
		if p == "" {
			continue
		}
		if isSlashAbsolutePattern(p) {
			abs := workspace.CanonicalAbsolute(p)
			if rel, ok := workspace.RelUnder(scopeRoot, abs); ok && rel != "" {
				out = append(out, workspace.CanonicalizeRelative(rel))
				continue
			}
			if strings.HasPrefix(p, "/") && !(len(p) >= 2 && p[1] == '/') {
				// Treat a root-anchored pattern like /sig/*.rbs as relative to
				// the scope root, matching F04 gitignore/glob semantics.
				out = append(out, workspace.CanonicalizeRelative(strings.TrimLeft(p, "/")))
				continue
			}
			continue
		}
		out = append(out, workspace.CanonicalizeRelative(p))
	}
	return out
}

func isSlashAbsolutePattern(p string) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && p[2] == '/' {
		return true
	}
	return false
}

var _ = fmt.Sprintf
