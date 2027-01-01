package cli

import (
	"fmt"
	"strings"

	"github.com/asimmons91/zilant/internal/buildinfo"
	"github.com/asimmons91/zilant/internal/engine"
	"github.com/asimmons91/zilant/internal/workspace"
)

func runDoctor(opts *RunOptions, parsed *parsedCLI, p *printer, state *runState) int {
	rt := newRuntime(opts, parsed, p)
	cli := rt.cli
	cwd := rt.cwd

	workspaceRoot := cwd
	if vcs, ok := findVCSRoot(opts.FS, cwd); ok {
		workspaceRoot = vcs
	} else if gr, err := workspace.FindGameRoot(opts.FS, cwd); err == nil && gr != nil {
		workspaceRoot = gr.Root
	}
	roots, _ := workspace.ResolveGameRoots(opts.FS, workspaceRoot, nil)
	if len(roots) == 0 {
		if gr, err := workspace.FindGameRoot(opts.FS, cwd); err == nil && gr != nil {
			roots = []workspace.GameRoot{*gr}
		}
	}

	contexts := make([]*rootContext, 0, maxInt(1, len(roots)))
	rootByKey := map[string]workspace.GameRoot{}
	for _, gr := range roots {
		key := gr.Root
		rootByKey[key] = gr
		ws := rt.workspaceForGameRoot(gr.Root)
		ctx, cf, err := rt.contextForRoots(gr.Root, ws)
		if err != nil {
			fatalLine(p, *opts, cli, "internal error: "+err.Error())
			return 2
		}
		if cf != nil {
			return rt.handleConfigFailure(cf)
		}
		contexts = append(contexts, ctx)
	}
	if len(contexts) == 0 {
		ctx, cf, err := rt.contextForRoots(workspaceRoot, workspaceRoot)
		if err != nil {
			fatalLine(p, *opts, cli, "internal error: "+err.Error())
			return 2
		}
		if cf != nil {
			return rt.handleConfigFailure(cf)
		}
		contexts = append(contexts, ctx)
	}

	// Collect problems and verbose details.
	var problems []string
	addProblem := func(root, msg string) {
		if len(contexts) > 1 && root != "" {
			problems = append(problems, fmt.Sprintf("[root %s] %s", workspace.GameRootDisplay(cwd, root), msg))
		} else {
			problems = append(problems, msg)
		}
	}
	if len(roots) == 0 {
		problems = append(problems, "no game root detected (expected app/main.rb or app/main.rbc)")
	}
	seenProblem := map[string]bool{}
	addUniqueProblem := func(root, msg string) {
		key := root + "|" + msg
		if seenProblem[key] {
			return
		}
		seenProblem[key] = true
		addProblem(root, msg)
	}
	for _, gr := range roots {
		if gr.Status == workspace.RootCandidateMissingEntry {
			addUniqueProblem(gr.Root, "candidate game root is missing app/main.rb or app/main.rbc")
		}
	}
	for _, ctx := range contexts {
		for _, mis := range ctx.Misplaced {
			addUniqueProblem(ctx.GameRoot, fmt.Sprintf("misplaced zilant.toml not used for game root: %s", displayRel(cwd, mis)))
		}
		if ctx.PackagingWarning {
			addUniqueProblem(ctx.GameRoot, "zilant.toml is inside the packaged game root and will be included in DragonRuby builds; place it outside the game directory (for example repository root beside mygame/)")
		}
		for _, w := range ctx.Engine.Warnings {
			addUniqueProblem(ctx.GameRoot, fmt.Sprintf("[%s] %s", w.Code, w.Message))
		}
	}

	// Verbose details go to stderr only.
	if cli.Verbose {
		p.err("zilant: verbose: workspace root: " + displayRel(cwd, workspaceRoot) + "\n")
		for _, ctx := range contexts {
			p.err(fmt.Sprintf("zilant: verbose: config search root: %s (config scope: %s)\n", displayRel(cwd, ctx.GameRoot), displayRel(cwd, ctx.Effective.ScopeRoot)))
			for _, c := range ctx.Engine.SDK.Candidates {
				detail := fmt.Sprintf("zilant: verbose: sdk candidate: source=%s path=%s status=%s", c.Source, displayRel(cwd, c.Path), c.Status)
				if c.Reason != "" {
					detail += " reason=" + c.Reason
				}
				p.err(detail + "\n")
			}
			for _, w := range ctx.Engine.Warnings {
				p.err(fmt.Sprintf("zilant: verbose: warning: code=%s severity=%s field=%s message=%s\n", w.Code, w.Severity, w.FieldPath, w.Message))
			}
		}
	}

	// Render report.
	var sb strings.Builder
	writeSection := func(title string) {
		if !cli.Quiet {
			line := title + ":"
			if rt.outColor {
				line = "\x1b[1m" + line + "\x1b[0m"
			}
			sb.WriteString(line + "\n")
		}
	}
	writeLine := func(indent int, text string) {
		line := strings.Repeat("  ", indent) + text
		if rt.outColor && strings.HasPrefix(text, "- ") {
			line = strings.Repeat("  ", indent) + "\x1b[33m- " + text[2:] + "\x1b[0m"
		}
		sb.WriteString(line + "\n")
	}

	info := buildinfo.Current()
	writeSection("zilant")
	writeLine(1, "version: "+info.Version)
	writeLine(1, "commit: "+info.Commit)
	writeLine(1, "build date: "+info.BuildDate)
	writeLine(1, "go: "+info.GoVersion)

	writeSection("metadata")
	if rt.reg != nil && len(rt.reg.Profiles()) > 0 {
		packs := rt.reg.Profiles()
		writeLine(1, "schema: 1")
		parts := make([]string, 0, len(packs))
		for _, pk := range packs {
			parts = append(parts, fmt.Sprintf("%s (release %s)", pk.ProfileID, pk.ReleaseVersion))
		}
		writeLine(1, "profiles: "+strings.Join(parts, ", "))
		writeLine(1, "supported dragonruby: "+strings.Join(rt.reg.SupportedVersions(), ", "))
	} else {
		writeLine(1, "profiles: none")
		writeLine(1, "supported dragonruby: none")
	}

	writeSection("rbs")
	if rt.reg != nil {
		if pack := rt.reg.Newest(); pack != nil && pack.RBS.CoreProfile.ID != "" {
			cp := pack.RBS.CoreProfile
			writeLine(1, fmt.Sprintf("inline RBS: %s (%s)", pack.RBS.InlineRBS.Identity, pack.RBS.InlineRBS.Version))
			writeLine(1, fmt.Sprintf("core profile: %s (engine: %s, mruby: %s, available: %d, uncertain: %d, absent: %d)",
				cp.ID, cp.EngineProfileID, cp.MRubyVersion, cp.Coverage.Available, cp.Coverage.Uncertain, cp.Coverage.Absent))
			for _, sp := range pack.RBS.SignaturePacks {
				writeLine(1, fmt.Sprintf("signature pack: %s (version: %s, hash: %s, declarations: %d, methods: %d, signed: %d, untyped: %d)",
					sp.ID, sp.Version, sp.CombinedContentSHA256, sp.Counts.Declarations, sp.Counts.Methods, sp.Counts.Signed, sp.Counts.Untyped))
			}
		} else {
			writeLine(1, "profile: unavailable")
		}
	} else {
		writeLine(1, "profile: unavailable")
	}

	writeSection("game roots")
	if len(roots) == 0 {
		writeLine(1, "none")
	} else {
		for _, gr := range roots {
			writeLine(1, fmt.Sprintf("%s: %s (marker: %s)", workspace.GameRootDisplay(cwd, gr.Root), gr.Status, gr.Marker))
		}
	}

	writeSection("engine")
	for _, ctx := range contexts {
		rootLabel := ctx.GameRoot
		if len(roots) == 0 {
			rootLabel = workspaceRoot
		}
		writeLine(1, "root: "+displayRel(cwd, rootLabel))
		target := ctx.Engine.RequestedTarget.Raw
		if target == "" {
			target = "(unset)"
		}
		writeLine(2, fmt.Sprintf("target: %s (source: %s, status: %s)", target, ctx.Engine.RequestedTarget.Source, ctx.Engine.RequestedTarget.Status))
		vs := "no"
		if ctx.Engine.VersionSensitiveDiagnosticsEnabled {
			vs = "yes"
		}
		writeLine(2, fmt.Sprintf("profile: %s (match: %s, version-sensitive: %s)", ctx.Engine.ProfileID, ctx.Engine.MatchKind, vs))
		writeLine(2, fmt.Sprintf("tier: %s (source: %s, status: %s)", ctx.Engine.Tier, ctx.Engine.TierSource, ctx.Engine.TierStatus))
	}

	writeSection("sdk")
	// Deduplicate SDK summaries by root/status.
	seenSDK := map[string]bool{}
	var sdkParts [][]string
	for _, ctx := range contexts {
		sdk := ctx.Engine.SDK
		key := string(sdk.Status) + "|" + sdk.Root + "|" + sdk.VersionRaw + "|" + string(sdk.Source) + "|" + sdk.Reason
		if seenSDK[key] {
			continue
		}
		seenSDK[key] = true
		sdkParts = append(sdkParts, formatSDKSummary(ctx, cwd))
	}
	if len(sdkParts) == 1 {
		for _, line := range sdkParts[0] {
			writeLine(1, line)
		}
	} else {
		for i, ctx := range contexts {
			lines := formatSDKSummary(ctx, cwd)
			writeLine(1, fmt.Sprintf("root %s: %s", displayRel(cwd, ctx.GameRoot), strings.Join(lines, "; ")))
			_ = i
		}
	}

	writeSection("config")
	if len(contexts) == 1 {
		ctx := contexts[0]
		writeConfigLines(rt, cwd, ctx, func(text string) { writeLine(1, text) })
	} else {
		for _, ctx := range contexts {
			var parts []string
			writeConfigLines(rt, cwd, ctx, func(text string) { parts = append(parts, text) })
			writeLine(1, fmt.Sprintf("root %s: %s", displayRel(cwd, ctx.GameRoot), strings.Join(parts, "; ")))
		}
	}

	writeSection("problems")
	if len(problems) == 0 {
		writeLine(1, "none")
	} else {
		for _, pr := range problems {
			writeLine(1, "- "+pr)
		}
	}
	p.out(sb.String())
	if p.brokenOrError() {
		return finalCode(p, 0)
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

func formatSDKSummary(ctx *rootContext, cwd string) []string {
	sdk := ctx.Engine.SDK
	source := "none"
	if sdk.Source != "" {
		source = string(sdk.Source)
	}
	path := "none"
	if sdk.Root != "" {
		path = displayRel(cwd, sdk.Root)
	}
	version := "unknown"
	if sdk.VersionRaw != "" {
		version = sdk.VersionRaw
	}
	prov := "unavailable"
	if sdk.Status == engine.SDKStatusValid {
		prov = string(sdk.ProvenanceStatus)
	}
	mismatch := "none"
	for _, w := range ctx.Engine.Warnings {
		if w.Code == engine.CodeSDKVersionMismatch {
			mismatch = w.Message
			break
		}
	}
	return []string{
		"status: " + string(sdk.Status) + " (source: " + source + ")",
		"path: " + path,
		"version: " + version,
		"provenance: " + prov,
		"mismatch: " + mismatch,
	}
}

func writeConfigLines(rt *cmdRuntime, cwd string, ctx *rootContext, emit func(string)) {
	cfgPath := "none"
	if ctx.Effective.ConfigPath != "" {
		cfgPath = displayRel(cwd, ctx.Effective.ConfigPath)
	}
	scope := "none"
	if ctx.Effective.ScopeRoot != "" {
		scope = displayRel(cwd, ctx.Effective.ScopeRoot)
	}
	emit("config: " + cfgPath)
	emit("scope: " + scope)
	emit("status: " + ctx.Snapshot.Status)
	pack := "no"
	if ctx.PackagingWarning {
		pack = "yes"
	}
	emit("packaging-warning: " + pack)
	mis := "none"
	if len(ctx.Misplaced) > 0 {
		parts := make([]string, 0, len(ctx.Misplaced))
		for _, m := range ctx.Misplaced {
			parts = append(parts, displayRel(cwd, m))
		}
		mis = strings.Join(parts, ", ")
	}
	emit("misplaced: " + mis)
	emit(fmt.Sprintf("rbs paths: %s (source: %s)", strings.Join(ctx.Effective.RBS.Paths.Value, ", "), ctx.Effective.RBS.Paths.Source))
	emit(fmt.Sprintf("rbs type-diagnostics: %s (source: %s)", ctx.Effective.RBS.TypeDiagnostics.Value, ctx.Effective.RBS.TypeDiagnostics.Source))
	_ = rt
}

func displayRel(cwd, path string) string {
	if path == "" {
		return ""
	}
	abs := workspace.CanonicalAbsolute(path)
	if rel, ok := workspace.RelUnder(workspace.CanonicalAbsolute(cwd), abs); ok {
		if rel == "" {
			return "."
		}
		return rel
	}
	return abs
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
