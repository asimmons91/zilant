package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/config"
	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/engine"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

type configFailure struct {
	diags []diag.Diagnostic
	msg   string
}

type rootContext struct {
	Key              string
	GameRoot         string
	WorkspaceRoot    string
	Snapshot         config.ScopeSnapshot
	Effective        config.Effective
	Engine           *engine.ResolvedEngine
	Misplaced        []string
	PackagingWarning bool
}

type cmdRuntime struct {
	opts        *RunOptions
	parsed      *parsedCLI
	cli         *CLI
	p           *printer
	reg         *metadata.Registry
	catalog     config.RuleCatalog
	cwd         string
	outColor    bool
	errColor    bool
	explicit    string
	explicitSet bool
	contexts    map[string]*rootContext
}

func newRuntime(opts *RunOptions, parsed *parsedCLI, p *printer) *cmdRuntime {
	cli := &parsed.CLI
	rt := &cmdRuntime{
		opts: opts, parsed: parsed, cli: cli, p: p, reg: opts.Metadata,
		catalog:  config.CatalogFromMetadata(opts.Metadata),
		cwd:      workspace.CanonicalAbsolute(opts.CWD),
		outColor: outputColor(cli, *opts, true),
		errColor: outputColor(cli, *opts, false),
		contexts: map[string]*rootContext{},
	}
	if flagWasSet(parsed, "config") {
		rt.explicitSet = true
		raw := cli.Config
		if raw == "" {
			rt.explicit = ""
		} else {
			rt.explicit = workspace.ResolveOperandPathFor(rt.cwd, raw, rt.opts.Platform)
		}
	}
	return rt
}

func (rt *cmdRuntime) contextForRoots(gameRoot, workspaceRoot string) (*rootContext, *configFailure, error) {
	gameRoot = workspace.CanonicalAbsolute(gameRoot)
	if workspaceRoot == "" {
		workspaceRoot = gameRoot
	}
	workspaceRoot = workspace.CanonicalAbsolute(workspaceRoot)
	key := "root:" + gameRoot + "|" + workspaceRoot
	if rt.explicitSet {
		key = "explicit:" + gameRoot
	}
	if c, ok := rt.contexts[key]; ok {
		return c, nil, nil
	}
	explicitPath := ""
	if rt.explicitSet {
		if rt.explicit == "" {
			return nil, &configFailure{msg: "explicit --config path is empty"}, nil
		}
		explicitPath = rt.explicit
	}
	mgr := config.NewScopeManager(rt.opts.FS, gameRoot, workspaceRoot, explicitPath, rt.catalog)
	snap, diags, err := mgr.Refresh()
	if err != nil {
		return nil, nil, err
	}
	// Any error-severity diagnostic is fatal for CLI commands.
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			return nil, &configFailure{diags: diags, msg: "invalid zilant.toml configuration"}, nil
		}
	}
	if snap.Status == "config-error" || snap.Status == "discovery-error" {
		msg := "invalid zilant.toml configuration"
		if len(diags) == 0 {
			msg = "config error in " + explicitPath
		}
		return nil, &configFailure{diags: diags, msg: msg}, nil
	}
	eff := snap.Effective.Clone()
	overrides := config.Overrides{}
	anyOverride := false
	if flagWasSet(rt.parsed, "engine-version") {
		v := rt.cli.EngineVersion
		overrides.EngineVersion = &v
		anyOverride = true
	}
	if flagWasSet(rt.parsed, "tier") {
		v := rt.cli.Tier
		overrides.Tier = &v
		anyOverride = true
	}
	if rt.parsed.Command == "lint" && flagWasSet(rt.parsed, "fail-on") {
		v := rt.cli.Lint.FailOn
		overrides.LintFailOn = &v
		anyOverride = true
	}
	if anyOverride {
		eff.ApplyOverrides(overrides)
	}
	detected := ""
	if gr, ferr := workspace.FindGameRoot(rt.opts.FS, gameRoot); ferr == nil && gr != nil {
		if gr.SDKRoot != "" {
			detected = gr.SDKRoot
		}
		if gr.Root != "" && gr.SDKRoot != "" {
			// gameRoot may be SDK root; keep engine context game root normalized to mygame
			gameRoot = gr.Root
		}
	} else if sdk, ok := workspace.LooksLikeSDKRoot(rt.opts.FS, gameRoot); ok {
		detected = sdk
	}
	resolved, rerr := engine.Resolve(engine.ResolveOptions{
		FS: rt.opts.FS, Registry: rt.reg, Config: eff,
		GameRoot: gameRoot, WorkspaceRoot: workspaceRoot,
		ConfigScopeRoot: eff.ScopeRoot, CWD: rt.cwd,
		Env: rt.opts.Env, Platform: rt.opts.Platform,
		DetectedSDKRoot: detected,
	})
	if rerr != nil {
		return nil, nil, rerr
	}
	ctx := &rootContext{
		Key: key, GameRoot: gameRoot, WorkspaceRoot: workspaceRoot,
		Snapshot: snap, Effective: eff, Engine: resolved,
		Misplaced: snap.Misplaced, PackagingWarning: snap.PackagingWarning,
	}
	rt.contexts[key] = ctx
	return ctx, nil, nil
}

func (rt *cmdRuntime) discoveryOptions(ctx *rootContext) workspace.DiscoveryOptions {
	eff := ctx.Effective
	ignoreRoot := ctx.WorkspaceRoot
	if eff.ScopeRoot != "" && ignoreRoot != "" && workspace.IsWithin(eff.ScopeRoot, ignoreRoot) {
		ignoreRoot = eff.ScopeRoot
	}
	if ignoreRoot == "" {
		ignoreRoot = eff.ScopeRoot
	}
	if ignoreRoot == "" {
		ignoreRoot = ctx.GameRoot
	}
	scopeRoot := ctx.WorkspaceRoot
	if scopeRoot == "" || !workspace.IsWithin(scopeRoot, ctx.GameRoot) {
		scopeRoot = ctx.GameRoot
	}
	return workspace.DiscoveryOptions{
		ExcludePatterns: eff.Files.Exclude.Value,
		IncludePatterns: eff.Files.Include.Value,
		PatternRoot:     eff.ScopeRoot,
		IgnoreRoot:      ignoreRoot,
		ScopeRoot:       scopeRoot,
		Context:         rt.opts.Context,
		Layout:          ptrLayout(workspace.LayoutFromRegistry(rt.reg)),
		Platform:        rt.opts.Platform,
	}
}

func ptrLayout(l workspace.Layout) *workspace.Layout { return &l }

func findVCSRoot(fsys workspace.FileSystem, start string) (string, bool) {
	abs := workspace.CanonicalAbsolute(start)
	info, err := fsys.Stat(abs)
	if err == nil && !info.IsDir() {
		abs = workspace.ParentCanonical(abs)
	}
	cur := abs
	for {
		if _, err := fsys.Stat(workspace.JoinCanonical(cur, ".git")); err == nil {
			return cur, true
		}
		parent := workspace.ParentCanonical(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
}

func findEnclosingSDKRoot(fsys workspace.FileSystem, start string) (string, bool) {
	cur := workspace.CanonicalAbsolute(start)
	for {
		if sdk, ok := workspace.LooksLikeSDKRoot(fsys, cur); ok {
			return sdk, true
		}
		parent := workspace.ParentCanonical(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
}

func (rt *cmdRuntime) rootsForPath(path string, virtual bool) (gameRoot, workspaceRoot string) {
	start := path
	if virtual {
		start = workspace.ParentCanonical(path)
	} else if info, err := rt.opts.FS.Stat(path); err == nil {
		if !info.IsDir() {
			start = workspace.ParentCanonical(path)
		}
	} else {
		start = workspace.ParentCanonical(path)
	}
	start = workspace.CanonicalAbsolute(start)
	if gr, err := workspace.FindGameRoot(rt.opts.FS, start); err == nil && gr != nil {
		gameRoot = gr.Root
	}
	if vcs, ok := findVCSRoot(rt.opts.FS, start); ok {
		workspaceRoot = vcs
	} else if gameRoot != "" {
		if workspace.IsWithin(gameRoot, rt.cwd) || workspace.IsWithin(rt.cwd, gameRoot) {
			workspaceRoot = rt.cwd
		} else {
			workspaceRoot = gameRoot
		}
	} else if workspace.IsWithin(rt.cwd, start) {
		workspaceRoot = rt.cwd
	} else {
		workspaceRoot = start
	}
	if gameRoot == "" {
		// Inside an SDK root but outside mygame (docs/tooling), do not inherit
		// the SDK's mygame game-root/config context.
		if sdkRoot, ok := findEnclosingSDKRoot(rt.opts.FS, start); ok {
			mygame := workspace.JoinCanonical(sdkRoot, "mygame")
			if !workspace.IsWithin(mygame, start) {
				gameRoot = start
			}
		}
	}
	if gameRoot == "" {
		// Use the workspace/single-file context root for config discovery.
		gameRoot = workspaceRoot
	}
	return gameRoot, workspaceRoot
}

func (rt *cmdRuntime) ctxForPath(path string, virtual bool) (*rootContext, *configFailure, error) {
	gameRoot, workspaceRoot := rt.rootsForPath(path, virtual)
	return rt.contextForRoots(gameRoot, workspaceRoot)
}

func lintSupported(r workspace.FileRecord) bool {
	if r.Language == workspace.LangRBC {
		return false
	}
	switch r.Role {
	case workspace.RoleBootEntry, workspace.RoleConditionalSpecial, workspace.RoleAutoTest,
		workspace.RoleExplicitTest, workspace.RoleOrdinary, workspace.RoleRBS, workspace.RoleHLSL,
		workspace.RoleConfig, workspace.RoleConfigExample, workspace.RoleProjectConfig:
		return true
	default:
		return false
	}
}

func fmtSupported(r workspace.FileRecord) bool {
	if r.Language == workspace.LangRBC {
		return false
	}
	switch r.Role {
	case workspace.RoleBootEntry, workspace.RoleConditionalSpecial, workspace.RoleAutoTest,
		workspace.RoleExplicitTest, workspace.RoleOrdinary, workspace.RoleRBS, workspace.RoleHLSL:
		return true
	default:
		return false
	}
}

type stdinOperand struct {
	isStdin bool
	record  workspace.FileRecord
	ops     []string
}

// parseStdinOperands enforces F03 stdin combination/virtual-path rules.
func parseStdinOperands(fsys workspace.FileSystem, cwd, platform string, operands []string, stdinFilepath string, stdinFlagSet bool) (*stdinOperand, *usageError) {
	dashCount := 0
	var nonDash []string
	for _, op := range operands {
		if op == "-" {
			dashCount++
		} else {
			nonDash = append(nonDash, op)
		}
	}
	if dashCount > 0 {
		if dashCount > 1 {
			return nil, &usageError{msg: "stdin '-' may be specified at most once"}
		}
		if len(nonDash) > 0 {
			return nil, &usageError{msg: "stdin '-' cannot be combined with file/glob/directory operands"}
		}
		if !stdinFlagSet || stdinFilepath == "" {
			return nil, &usageError{msg: "--stdin-filepath is required when reading from stdin"}
		}
		rec, err := workspace.ResolveStdinVirtualPathForPlatform(cwd, stdinFilepath, platform)
		if err != nil {
			return nil, &usageError{msg: err.Error()}
		}
		return &stdinOperand{isStdin: true, record: rec}, nil
	}
	if stdinFlagSet && stdinFilepath != "" {
		return nil, &usageError{msg: "--stdin-filepath is only valid with '-' stdin operand"}
	}
	if stdinFlagSet && stdinFilepath == "" {
		return nil, &usageError{msg: "--stdin-filepath requires a path value"}
	}
	return &stdinOperand{isStdin: false, ops: operands}, nil
}

type resolvedTargets struct {
	targets  []workspace.Target
	stdin    *stdinOperand
	contexts []*rootContext
}

// resolveTargetsWithConfigs resolves filesystem/stdin operands using per-root
// config exclusions/includes and command role support.
func (rt *cmdRuntime) resolveTargets(parsed *parsedCLI, stdinOperand *stdinOperand, allowed func(workspace.FileRecord) bool) (*resolvedTargets, *configFailure, error) {
	if stdinOperand != nil && stdinOperand.isStdin {
		ctx, cf, err := rt.ctxForPath(stdinOperand.record.AbsPath, true)
		if cf != nil || err != nil {
			return nil, cf, err
		}
		rec := stdinOperand.record
		// Classify the virtual path relative to the resolved game/workspace root
		// using metadata-driven layout facts while preserving the cwd-relative
		// display path in RawPath.
		if rel, ok := workspace.RelUnder(ctx.GameRoot, rec.AbsPath); ok && rel != "" {
			role, lang, category, assetKind := workspace.ClassifyWithLayout(rel, workspace.LayoutFromRegistry(rt.reg))
			if lang == workspace.LangUnknown {
				lang = workspace.SniffLanguageFromName(rel)
			}
			rec.Role, rec.Language, rec.Category, rec.AssetKind = role, lang, category, assetKind
		} else if rel, ok := workspace.RelUnder(ctx.WorkspaceRoot, rec.AbsPath); ok && rel != "" {
			role, lang, category, assetKind := workspace.ClassifyWithLayout(rel, workspace.LayoutFromRegistry(rt.reg))
			if lang == workspace.LangUnknown {
				lang = workspace.SniffLanguageFromName(rel)
			}
			rec.Role, rec.Language, rec.Category, rec.AssetKind = role, lang, category, assetKind
		}
		if allowed != nil && !allowed(rec) {
			return nil, nil, &targetFailure{msg: "unsupported file kind for this command: " + rec.RawPath}
		}
		t := workspace.Target{Path: rec.AbsPath, Record: &rec, Virtual: true, Stdin: true, Display: rec.RawPath}
		return &resolvedTargets{targets: []workspace.Target{t}, stdin: stdinOperand, contexts: []*rootContext{ctx}}, nil, nil
	}
	ops := stdinOperand.ops
	if len(ops) == 0 {
		rootOps, _, err := workspace.CwdTargets(rt.opts.FS, rt.cwd, "")
		if err != nil {
			return nil, nil, &targetFailure{msg: err.Error()}
		}
		ops = rootOps
	}
	var out []workspace.Target
	seen := map[string]bool{}
	addTargets := func(ts []workspace.Target) {
		for _, t := range ts {
			key := t.Record.ID.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, t)
		}
	}
	resolveWithCtx := func(ctx *rootContext, operands []string) ([]workspace.Target, error) {
		opts := rt.discoveryOptions(ctx)
		return workspace.ResolveTargets(rt.opts.FS, rt.cwd, operands, opts, allowed)
	}
	for _, op := range ops {
		if err := rt.opts.Context.Err(); err != nil {
			return nil, nil, err
		}
		abs := workspace.ResolveOperandPathFor(rt.cwd, op, rt.opts.Platform)
		if link, ok := workspace.SymlinkDirectoryInPath(rt.opts.FS, workspace.ParentCanonical(abs), []string{rt.cwd}, rt.cwd); ok {
			return nil, nil, &targetFailure{msg: "directory symlink is not traversed: " + link}
		}
		if li, lerr := rt.opts.FS.Lstat(abs); lerr == nil && li.Mode()&os.ModeSymlink != 0 {
			if ti, terr := rt.opts.FS.Stat(abs); terr == nil && ti.IsDir() && abs != rt.cwd && !workspace.IsWithin(abs, rt.cwd) {
				return nil, nil, &targetFailure{msg: "directory symlink is not traversed: " + abs}
			}
		}
		if info, err := rt.opts.FS.Stat(abs); err == nil {
			if info.IsDir() {
				if gr, gerr := workspace.FindGameRoot(rt.opts.FS, abs); gerr == nil && gr != nil {
					ctx, cf, cerr := rt.contextForRoots(gr.Root, rt.workspaceForGameRoot(gr.Root))
					if cf != nil || cerr != nil {
						return nil, cf, cerr
					}
					ts, rerr := resolveWithCtx(ctx, []string{op})
					if rerr != nil {
						return nil, nil, &targetFailure{msg: rerr.Error()}
					}
					addTargets(ts)
					continue
				}
				roots, _ := workspace.ResolveGameRoots(rt.opts.FS, abs, nil)
				if len(roots) > 0 {
					for _, gr := range roots {
						ctx, cf, cerr := rt.contextForRoots(gr.Root, rt.workspaceForGameRoot(gr.Root))
						if cf != nil || cerr != nil {
							return nil, cf, cerr
						}
						ts, rerr := resolveWithCtx(ctx, []string{gr.Root})
						if rerr != nil {
							return nil, nil, &targetFailure{msg: rerr.Error()}
						}
						addTargets(ts)
					}
					continue
				}
				ctx, cf, cerr := rt.ctxForPath(abs, false)
				if cf != nil || cerr != nil {
					return nil, cf, cerr
				}
				ts, rerr := resolveWithCtx(ctx, []string{op})
				if rerr != nil {
					return nil, nil, &targetFailure{msg: rerr.Error()}
				}
				addTargets(ts)
				continue
			}
			// existing file
			ctx, cf, cerr := rt.ctxForPath(abs, false)
			if cf != nil || cerr != nil {
				return nil, cf, cerr
			}
			ts, rerr := resolveWithCtx(ctx, []string{op})
			if rerr != nil {
				return nil, nil, &targetFailure{msg: rerr.Error()}
			}
			addTargets(ts)
			continue
		}
		// Non-existent: glob or error. Resolve base context for glob.
		base := abs
		if idx := strings.IndexAny(op, "*?["); idx >= 0 {
			prefix := op[:idx]
			if prefix == "" {
				base = rt.cwd
			} else {
				// Resolve the directory prefix before the first glob meta.
				if !strings.HasSuffix(prefix, "/") && !strings.HasSuffix(prefix, "\\") {
					prefix = prefix + "/"
				}
				base = workspace.ResolveOperandPathFor(rt.cwd, prefix, rt.opts.Platform)
			}
			for {
				base = workspace.CanonicalAbsolute(base)
				if _, err := rt.opts.FS.Stat(base); err == nil {
					break
				}
				parent := workspace.ParentCanonical(base)
				if parent == base {
					break
				}
				base = parent
			}
		}
		if link, ok := workspace.SymlinkDirectoryInPath(rt.opts.FS, base, []string{rt.cwd}, rt.cwd); ok {
			return nil, nil, &targetFailure{msg: "directory symlink is not traversed: " + link}
		}
		if li, lerr := rt.opts.FS.Lstat(base); lerr == nil && li.Mode()&os.ModeSymlink != 0 {
			if ti, terr := rt.opts.FS.Stat(base); terr == nil && ti.IsDir() && base != rt.cwd && !workspace.IsWithin(base, rt.cwd) {
				return nil, nil, &targetFailure{msg: "directory symlink is not traversed: " + base}
			}
		}
		ctx, cf, cerr := rt.ctxForPath(base, false)
		if cf != nil || cerr != nil {
			return nil, cf, cerr
		}
		ts, rerr := resolveWithCtx(ctx, []string{op})
		if rerr != nil {
			return nil, nil, &targetFailure{msg: rerr.Error()}
		}
		addTargets(ts)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Display != out[j].Display {
			return out[i].Display < out[j].Display
		}
		return out[i].Record.ID.String() < out[j].Record.ID.String()
	})
	// Determine the effective context for every target (handles cross-root globs).
	var contexts []*rootContext
	seenCtx := map[string]bool{}
	for i := range out {
		t := &out[i]
		ctx, cf, err := rt.ctxForPath(t.Path, false)
		if cf != nil || err != nil {
			return nil, cf, err
		}
		if !seenCtx[ctx.Key] {
			seenCtx[ctx.Key] = true
			contexts = append(contexts, ctx)
		}
	}
	return &resolvedTargets{targets: out, contexts: contexts}, nil, nil
}

func (rt *cmdRuntime) workspaceForGameRoot(gameRoot string) string {
	if vcs, ok := findVCSRoot(rt.opts.FS, gameRoot); ok {
		return vcs
	}
	if workspace.IsWithin(gameRoot, rt.cwd) || workspace.IsWithin(rt.cwd, gameRoot) {
		return rt.cwd
	}
	return gameRoot
}

type targetFailure struct{ msg string }

func (e *targetFailure) Error() string { return e.msg }

func isTargetFailure(err error) bool {
	var tf *targetFailure
	if errors.As(err, &tf) {
		return true
	}
	var te *workspace.TargetError
	return errors.As(err, &te)
}

func (rt *cmdRuntime) handleConfigFailure(cf *configFailure) int {
	if cf == nil {
		return 0
	}
	if len(cf.diags) > 0 {
		reportConfigDiagnostics(rt.p, *rt.opts, rt.cli, cf.diags)
	}
	fatalLine(rt.p, *rt.opts, rt.cli, cf.msg)
	return 2
}

func (rt *cmdRuntime) printEngineWarnings(contexts []*rootContext) {
	if rt.cli.Quiet {
		return
	}
	seen := map[string]bool{}
	for _, ctx := range contexts {
		for _, w := range ctx.Engine.Warnings {
			key := w.Code + "|" + w.Message + "|" + w.FieldPath + "|" + w.ConfigPath + "|" + w.SDKPath
			if seen[key] {
				continue
			}
			seen[key] = true
			msg := "zilant: warning: [" + w.Code + "] " + w.Message + "\n"
			if w.ConfigPath != "" && w.Range.Start.Line > 0 {
				d := diag.Diagnostic{
					Path: w.ConfigPath, Range: w.Range, Severity: diag.SeverityWarning,
					Code: w.Code, Message: w.Message, Provider: "engine",
				}
				msg = formatDiagLine(d, rt.errColor, false) + "\n"
			} else if rt.errColor {
				msg = "\x1b[33mzilant: warning:\x1b[0m [" + w.Code + "] " + w.Message + "\n"
			}
			rt.p.err(msg)
		}
	}
}

func (rt *cmdRuntime) printMisplacedWarnings(contexts []*rootContext) {
	if rt.cli.Quiet {
		return
	}
	seen := map[string]bool{}
	for _, ctx := range contexts {
		for _, d := range ctx.Snapshot.Diagnostics {
			if d.Severity != diag.SeverityWarning || seen[d.Path+d.Code] {
				continue
			}
			seen[d.Path+d.Code] = true
			rt.p.err(formatDiagLine(d, rt.errColor, false) + "\n")
		}
	}
}

func (rt *cmdRuntime) engineForTargetContexts(contexts []*rootContext) []*rootContext {
	return contexts
}

// printVerbose emits config/engine/target search detail to stderr only.
func (rt *cmdRuntime) printVerbose(contexts []*rootContext, targets int) {
	if !rt.cli.Verbose {
		return
	}
	rt.p.err("zilant: verbose: cwd: " + rt.cwd + "\n")
	rt.p.err(fmt.Sprintf("zilant: verbose: targets: %d, config contexts: %d\n", targets, len(contexts)))
	for _, ctx := range contexts {
		cfgPath := ctx.Effective.ConfigPath
		if cfgPath == "" {
			cfgPath = "none"
		}
		rt.p.err(fmt.Sprintf("zilant: verbose: config: %s (scope %s, status %s)\n", cfgPath, ctx.Effective.ScopeRoot, ctx.Snapshot.Status))
		if ctx.Engine != nil {
			rt.p.err(fmt.Sprintf("zilant: verbose: engine: root %s target %s profile %s match %s tier %s\n",
				ctx.GameRoot, ctx.Engine.RequestedTarget.Raw, ctx.Engine.ProfileID, ctx.Engine.MatchKind, ctx.Engine.Tier))
		}
	}
}

// syntaxProfileFor builds the immutable parser language profile from the
// resolved engine profile and F05 metadata language section. No parser facts
// are hardcoded here; missing metadata degrades to a fallback profile with
// version-sensitive classification suppressed.
func (rt *cmdRuntime) syntaxProfileFor(ctx *rootContext) syntax.Profile {
	profile := syntax.Profile{}
	if ctx == nil || ctx.Engine == nil {
		return profile
	}
	eng := ctx.Engine
	profile.ID = eng.ProfileID
	profile.ReleaseVersion = eng.ProfileVersion
	profile.Confidence = eng.Confidence
	if profile.Confidence == "" {
		if eng.Confidence == "exact" {
			profile.Confidence = "exact"
		} else {
			profile.Confidence = "fallback"
		}
	}
	profile.Exact = eng.Confidence == "exact"
	profile.VersionSensitive = eng.VersionSensitiveDiagnosticsEnabled
	if rt.reg != nil {
		if pack, ok := rt.reg.ProfileByID(eng.ProfileID); ok && pack != nil {
			profile.ContentSHA256 = pack.ContentSHA256
			lang := pack.Language
			if lang.ProfileID != "" {
				profile.ID = lang.ProfileID
			}
			if lang.ReleaseVersion != "" {
				profile.ReleaseVersion = lang.ReleaseVersion
			}
			profile.MRubyVersion = lang.MRubyVersion
			profile.GrammarVersion = lang.GrammarVersion
			for _, d := range lang.DivergentSyntax {
				profile.DivergentSyntax = append(profile.DivergentSyntax, syntax.DivergentConstruct{
					ID: d.ID, Construct: d.Construct, Description: d.Description,
					Diagnostic: d.Diagnostic, Severity: d.Severity, ExactProfileOnly: d.ExactProfileOnly,
				})
			}
			for _, d := range lang.GrammarDeltas {
				profile.GrammarDeltas = append(profile.GrammarDeltas, d.ID)
			}
			profile.UnresolvedFacts = append(profile.UnresolvedFacts, lang.Unresolved...)
		}
	}
	return profile.Clone()
}

func (rt *cmdRuntime) syntaxProfileForPath(path string, virtual bool) syntax.Profile {
	if path != "" && !virtual && !filepath.IsAbs(path) {
		path = workspace.ResolveOperandPathFor(rt.cwd, path, rt.opts.Platform)
	}
	ctx, cf, err := rt.ctxForPath(path, virtual)
	if err != nil || cf != nil || ctx == nil {
		return syntax.Profile{}
	}
	return rt.syntaxProfileFor(ctx)
}

func (rt *cmdRuntime) syntaxProfileForTarget(t workspace.Target, resolved *resolvedTargets) syntax.Profile {
	ctx, cf, err := rt.ctxForPath(t.Path, t.Virtual || t.Stdin)
	if err == nil && cf == nil && ctx != nil {
		return rt.syntaxProfileFor(ctx)
	}
	if resolved != nil && len(resolved.contexts) == 1 {
		return rt.syntaxProfileFor(resolved.contexts[0])
	}
	return syntax.Profile{}
}

var _ = os.ErrNotExist
