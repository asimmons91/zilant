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
		} else if filepath.IsAbs(filepath.FromSlash(raw)) {
			rt.explicit = workspace.CanonicalAbsolute(raw)
		} else {
			rt.explicit = workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(rt.cwd), filepath.FromSlash(raw)))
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
	return workspace.DiscoveryOptions{
		ExcludePatterns: eff.Files.Exclude.Value,
		IncludePatterns: eff.Files.Include.Value,
		PatternRoot:     eff.ScopeRoot,
		Context:         rt.opts.Context,
		Layout:          ptrLayout(workspace.LayoutFromRegistry(rt.reg)),
	}
}

func ptrLayout(l workspace.Layout) *workspace.Layout { return &l }

func findVCSRoot(fsys workspace.FileSystem, start string) (string, bool) {
	abs := workspace.CanonicalAbsolute(start)
	info, err := fsys.Stat(abs)
	if err == nil && !info.IsDir() {
		abs = workspace.CanonicalAbsolute(filepath.Dir(filepath.FromSlash(abs)))
	}
	cur := abs
	for {
		if _, err := fsys.Stat(workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(cur), ".git"))); err == nil {
			return cur, true
		}
		parent := workspace.CanonicalAbsolute(filepath.Dir(filepath.FromSlash(cur)))
		if parent == cur {
			return "", false
		}
		cur = parent
	}
}

func (rt *cmdRuntime) rootsForPath(path string, virtual bool) (gameRoot, workspaceRoot string) {
	start := path
	if virtual {
		start = filepath.Dir(filepath.FromSlash(path))
	} else if info, err := rt.opts.FS.Stat(path); err == nil {
		if !info.IsDir() {
			start = filepath.Dir(filepath.FromSlash(path))
		}
	} else {
		start = filepath.Dir(filepath.FromSlash(path))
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
func parseStdinOperands(fsys workspace.FileSystem, cwd string, operands []string, stdinFilepath string, stdinFlagSet bool) (*stdinOperand, *usageError) {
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
		rec, err := workspace.ResolveStdinVirtualPath(cwd, stdinFilepath)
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
		abs := op
		if !filepath.IsAbs(filepath.FromSlash(op)) {
			abs = filepath.Join(filepath.FromSlash(rt.cwd), filepath.FromSlash(op))
		}
		abs = workspace.CanonicalAbsolute(abs)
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
			base = op[:idx]
			if base != "" {
				if !filepath.IsAbs(filepath.FromSlash(base)) {
					base = filepath.Join(filepath.FromSlash(rt.cwd), filepath.FromSlash(base))
				}
			} else {
				base = rt.cwd
			}
			for {
				base = workspace.CanonicalAbsolute(base)
				if _, err := rt.opts.FS.Stat(base); err == nil {
					break
				}
				parent := workspace.CanonicalAbsolute(filepath.Dir(filepath.FromSlash(base)))
				if parent == base {
					break
				}
				base = parent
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

var _ = os.ErrNotExist
