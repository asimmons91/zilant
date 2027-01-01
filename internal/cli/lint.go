package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/buildinfo"
	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/encoding"
	"github.com/asimmons91/zilant/internal/fix"
	"github.com/asimmons91/zilant/internal/formatio"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/syntax"
)

// Analyzer is the F03 shell analysis boundary; feature engines plug in here.
type Analyzer interface {
	Analyze(path string, content []byte) ([]diag.Diagnostic, error)
}

// contextAnalyzer is the optional internal F10/F12 context/profile-aware hook
// used only by shipped default wrappers; M0 Analyzer remains unchanged.
type contextAnalyzer interface {
	AnalyzeContext(ctx context.Context, path string, content []byte, profile syntax.Profile) ([]diag.Diagnostic, error)
}

type defaultAnalyzer struct {
	ctx     context.Context
	profile func(path string) syntax.Profile
	scope   func(ctx context.Context, path string, content []byte, profile syntax.Profile) ([]diag.Diagnostic, error)
}

func (a defaultAnalyzer) Analyze(path string, content []byte) ([]diag.Diagnostic, error) {
	var profile syntax.Profile
	if a.profile != nil {
		profile = a.profile(path)
	}
	if a.scope != nil {
		return a.scope(a.ctx, path, content, profile)
	}
	if !isRubySourcePath(path) {
		return validateNonRubyUTF8(path, content), nil
	}
	return analyzeRuby(a.ctx, content, profile)
}

func (a defaultAnalyzer) AnalyzeContext(ctx context.Context, path string, content []byte, profile syntax.Profile) ([]diag.Diagnostic, error) {
	if a.scope != nil {
		return a.scope(ctx, path, content, profile)
	}
	if !isRubySourcePath(path) {
		return validateNonRubyUTF8(path, content), nil
	}
	return analyzeRuby(ctx, content, profile)
}

func analyzeRuby(ctx context.Context, content []byte, profile syntax.Profile) ([]diag.Diagnostic, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	res, err := parser.Parse(ctx, content, parser.Options{Profile: profile})
	if err != nil {
		return nil, err
	}
	return append([]diag.Diagnostic(nil), res.Diagnostics...), nil
}

func isRubySourcePath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".rb")
}

// validateNonRubyUTF8 preserves the M0 shell UTF-8 encoding check for
// supported non-Ruby targets (RBS/HLSL/config) until their feature parsers land.
func validateNonRubyUTF8(path string, content []byte) []diag.Diagnostic {
	if line, col, _, ok := encoding.FirstInvalidUTF8(content); !ok {
		return []diag.Diagnostic{{
			Path: path,
			Range: diag.Range{
				Start: diag.Pos{Line: line, Column: col},
				End:   diag.Pos{Line: line, Column: col + 1},
			},
			Severity: diag.SeverityError, Code: "syntax/invalid-utf8",
			Message: "invalid UTF-8 source encoding", Provider: "syntax",
		}}
	}
	return nil
}

var documentedProviders = []string{"lint", "syntax", "rbs", "types", "config", "hlsl", "asset"}

func validProvider(p string) bool {
	for _, v := range documentedProviders {
		if v == p {
			return true
		}
	}
	return false
}

func splitCSV(values []string) []string {
	var out []string
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func closest(input string, candidates []string) string {
	best := ""
	bestDist := 1 << 30
	for _, c := range candidates {
		d := editDistance(strings.ToLower(input), strings.ToLower(c))
		if d < bestDist {
			bestDist, best = d, c
		}
	}
	limit := len(input)/2 + 1
	if bestDist > limit {
		return ""
	}
	return best
}

func editDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			x := cur[j-1] + 1
			y := prev[j] + 1
			z := prev[j-1] + cost
			m := x
			if y < m {
				m = y
			}
			if z < m {
				m = z
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

type lintFilters struct {
	providers map[string]bool
	rules     map[string]bool
	excludes  map[string]bool
}

func (f lintFilters) accept(d diag.Diagnostic) bool {
	if f.excludes[d.Code] {
		return false
	}
	if len(f.providers) > 0 && !f.providers[d.Provider] {
		return false
	}
	if len(f.rules) > 0 && !f.rules[d.Code] {
		return false
	}
	return true
}

func splitCSVStrict(values []string) ([]string, bool) {
	var out []string
	for _, raw := range values {
		parts := strings.Split(raw, ",")
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				return nil, false
			}
			out = append(out, part)
		}
	}
	return out, true
}

func buildLintFilters(cli *LintCmd, reg *metadata.Registry) (lintFilters, *usageError) {
	f := lintFilters{providers: map[string]bool{}, rules: map[string]bool{}, excludes: map[string]bool{}}
	ruleIDs := reg.RuleIDs()
	providers, ok := splitCSVStrict(cli.Providers)
	if !ok {
		return f, &usageError{msg: "unknown provider \"\""}
	}
	for _, p := range providers {
		if !validProvider(p) {
			msg := fmt.Sprintf("unknown provider %q", p)
			if s := closest(p, documentedProviders); s != "" {
				msg += fmt.Sprintf(" (did you mean %q?)", s)
			}
			return f, &usageError{msg: msg}
		}
		f.providers[p] = true
	}
	validateRuleList := func(vals []string, target map[string]bool) *usageError {
		rules, ok := splitCSVStrict(vals)
		if !ok {
			return &usageError{msg: "unknown rule \"\""}
		}
		for _, r := range rules {
			if !reg.HasRule(r) {
				msg := fmt.Sprintf("unknown rule %q", r)
				if s := closest(r, ruleIDs); s != "" {
					msg += fmt.Sprintf(" (did you mean %q?)", s)
				}
				return &usageError{msg: msg}
			}
			target[r] = true
		}
		return nil
	}
	if ue := validateRuleList(cli.Rules, f.rules); ue != nil {
		return f, ue
	}
	if ue := validateRuleList(cli.ExcludeRules, f.excludes); ue != nil {
		return f, ue
	}
	return f, nil
}

func runLint(opts *RunOptions, parsed *parsedCLI, p *printer, state *runState) int {
	rt := newRuntime(opts, parsed, p)
	cli := rt.cli
	lint := &cli.Lint

	// Flag validation.
	switch lint.Format {
	case "text", "json", "sarif":
	default:
		writeUsage(p, *opts, cli, "--format must be one of: text, json, sarif", "lint")
		return 2
	}
	if lint.UnsafeFixes && !lint.Fix {
		writeUsage(p, *opts, cli, "--unsafe-fixes requires --fix", "lint")
		return 2
	}
	cliFailOn := ""
	if flagWasSet(parsed, "fail-on") {
		if _, ok := diag.ValidSeverity(lint.FailOn); !ok {
			writeUsage(p, *opts, cli, "--fail-on must be one of: error, warning, info, hint", "lint")
			return 2
		}
		cliFailOn = lint.FailOn
	}
	filters, ue := buildLintFilters(lint, rt.reg)
	if ue != nil {
		ue.command = "lint"
		writeUsage(p, *opts, cli, ue.msg, "lint")
		return 2
	}
	stdinInfo, ue := parseStdinOperands(opts.FS, rt.cwd, opts.Platform, lint.Operands, lint.StdinFilepath, flagWasSet(parsed, "stdin-filepath"))
	if ue != nil {
		ue.command = "lint"
		writeUsage(p, *opts, cli, ue.msg, "lint")
		return 2
	}
	if stdinInfo.isStdin && (lint.Fix || lint.UnsafeFixes) {
		writeUsage(p, *opts, cli, "--fix/--unsafe-fixes cannot be used with stdin", "lint")
		return 2
	}

	resolved, cf, err := rt.resolveTargets(parsed, stdinInfo, lintSupported)
	if err != nil {
		if isCanceled(opts.Context) {
			writeCanceled(p, *opts, cli)
			return opts.CancelExit
		}
		if isTargetFailure(err) {
			fatalLine(p, *opts, cli, err.Error())
			return 2
		}
		fatalLine(p, *opts, cli, "internal error: "+err.Error())
		return 2
	}
	if cf != nil {
		return rt.handleConfigFailure(cf)
	}
	rt.printEngineWarnings(resolved.contexts)
	rt.printMisplacedWarnings(resolved.contexts)
	rt.printVerbose(resolved.contexts, len(resolved.targets))

	analyzer := opts.Analyzer
	defaultAnalyzerUsed := false
	typeState := newTypesAnalysisState(rt, opts, resolved)
	if analyzer == nil {
		defaultAnalyzerUsed = true
		analyzer = defaultAnalyzer{ctx: opts.Context, profile: func(path string) syntax.Profile {
			return rt.syntaxProfileForPath(path, false)
		}, scope: func(ctx context.Context, path string, content []byte, profile syntax.Profile) ([]diag.Diagnostic, error) {
			return analyzeDefaultWithTypes(ctx, rt, opts, resolved, typeState, path, content, profile)
		}}
	}

	// Context threshold map by display path.
	thresholdFor := func(displayPath string) int {
		if cliFailOn != "" {
			s, _ := diag.ValidSeverity(cliFailOn)
			return s.Rank()
		}
		ctx, cf, err := rt.ctxForPath(displayPathAbs(displayPath, resolved), resolved.stdin != nil && resolved.stdin.isStdin)
		if cf == nil && err == nil && ctx != nil {
			s, ok := diag.ValidSeverity(ctx.Effective.Lint.FailOn.Value)
			if ok {
				return s.Rank()
			}
		}
		s, _ := diag.ValidSeverity("warning")
		return s.Rank()
	}

	var allDiags []diag.Diagnostic
	filesProcessed := 0
	contentsByDisplay := map[string][]byte{}
	applied := 0
	var rejections []fix.Rejection

	if lint.Fix {
		for _, t := range resolved.targets {
			if t.Record != nil && t.Record.SymlinkStatus == "explicit-external-symlink" {
				fatalLine(p, *opts, cli, "refusing to write external symlink target: "+t.Display)
				return 2
			}
		}
		var absPaths []string
		displayByAbs := map[string]string{}
		absByDisplay := map[string]string{}
		for _, t := range resolved.targets {
			absPaths = append(absPaths, t.Path)
			displayByAbs[t.Path] = t.Display
			absByDisplay[t.Display] = t.Path
		}
		provider := &lintFixProvider{analyzer: analyzer, displayByAbs: displayByAbs, absByDisplay: absByDisplay}
		fixOpts := fix.Options{
			ApplyUnsafe: lint.UnsafeFixes,
			MaxPasses:   5,
			Validate:    opts.FormatterValidator,
			ReadFile:    func(path string) ([]byte, error) { return opts.FS.ReadFile(path) },
			WriteFile: func(path string, data []byte) error {
				return formatio.AtomicWrite(path, data, 0o644)
			},
			Write: true,
		}
		result, ferr := fix.Apply(opts.Context, absPaths, provider, fixOpts)
		if ferr != nil {
			if isCanceled(opts.Context) {
				writeCanceled(p, *opts, cli)
				return opts.CancelExit
			}
			fatalLine(p, *opts, cli, "internal error: fix failed: "+ferr.Error())
			return 2
		}
		applied = result.Applied
		rejections = result.Rejected
		filesProcessed = len(absPaths)
		for _, d := range result.Remaining {
			nd := d
			if d.Fix != nil {
				nf := *d.Fix
				nf.Edits = append([]diag.FixEdit(nil), d.Fix.Edits...)
				for i := range nf.Edits {
					if disp := displayByAbs[nf.Edits[i].Path]; disp != "" {
						nf.Edits[i].Path = disp
					}
				}
				nd.Fix = &nf
			}
			if disp := displayByAbs[nd.Path]; disp != "" {
				nd.Path = disp
			}
			allDiags = append(allDiags, nd)
		}
		for abs, b := range result.Contents {
			contentsByDisplay[displayByAbs[abs]] = b
		}
		for _, r := range rejections {
			if strings.HasPrefix(r.Reason, "validation failed") {
				fatalLine(p, *opts, cli, fmt.Sprintf("internal error: fix validation failed for %s: %s", displayByAbs[r.Path], r.Reason))
				return 2
			}
		}
		if !cli.Quiet {
			for _, r := range rejections {
				msg := fmt.Sprintf("rejected fix %s for %s: %s", r.Code, displayByAbs[r.Path], r.Reason)
				if displayByAbs[r.Path] == "" {
					msg = fmt.Sprintf("rejected fix %s for %s: %s", r.Code, r.Path, r.Reason)
				}
				p.err("zilant: warning: " + msg + "\n")
			}
		}
		if p.brokenOrError() {
			return finalCode(p, 0)
		}
	} else {
		stdinRead := false
		var stdinBytes []byte
		for _, t := range resolved.targets {
			if err := opts.Context.Err(); err != nil {
				writeCanceled(p, *opts, cli)
				return opts.CancelExit
			}
			var content []byte
			display := t.Display
			if t.Stdin {
				if !stdinRead {
					if err := opts.Context.Err(); err != nil {
						writeCanceled(p, *opts, cli)
						return opts.CancelExit
					}
					b, rerr := io.ReadAll(opts.Stdin)
					if rerr != nil {
						if isCanceled(opts.Context) {
							writeCanceled(p, *opts, cli)
							return opts.CancelExit
						}
						fatalLine(p, *opts, cli, "cannot read stdin: "+rerr.Error())
						return 2
					}
					if err := opts.Context.Err(); err != nil {
						writeCanceled(p, *opts, cli)
						return opts.CancelExit
					}
					stdinBytes = b
					stdinRead = true
				}
				content = stdinBytes
				display = t.Record.RawPath
			} else {
				b, rerr := opts.FS.ReadFile(t.Path)
				if rerr != nil {
					fatalLine(p, *opts, cli, fmt.Sprintf("cannot read %s: %v", display, rerr))
					return 2
				}
				content = b
			}
			filesProcessed++
			contentsByDisplay[display] = content
			var ds []diag.Diagnostic
			var aerr error
			if defaultAnalyzerUsed {
				if ca, ok := analyzer.(contextAnalyzer); ok {
					profile := rt.syntaxProfileForTarget(t, resolved)
					ds, aerr = ca.AnalyzeContext(opts.Context, display, content, profile)
				} else {
					ds, aerr = analyzer.Analyze(display, content)
				}
			} else {
				ds, aerr = analyzer.Analyze(display, content)
			}
			if aerr != nil {
				if isCanceled(opts.Context) {
					writeCanceled(p, *opts, cli)
					return opts.CancelExit
				}
				fatalLine(p, *opts, cli, fmt.Sprintf("analysis failed for %s: %v", display, aerr))
				return 2
			}
			for _, d := range ds {
				if d.Path == "" {
					d.Path = display
				}
				allDiags = append(allDiags, d)
			}
		}
	}

	// Apply filters then normalize.
	var filtered []diag.Diagnostic
	for _, d := range allDiags {
		if filters.accept(d) {
			filtered = append(filtered, d)
		}
	}
	filtered = diag.Normalize(filtered)
	summary := diag.BuildSummary(diag.SummaryInput{Files: filesProcessed, Diagnostics: filtered, FixesApplied: applied})

	// Exit status: 1 if any retained diagnostic meets its effective threshold.
	exitCode := 0
	for _, d := range filtered {
		rank := thresholdFor(d.Path)
		if d.Severity.Rank() >= rank {
			exitCode = 1
			break
		}
	}

	for k, v := range typeState.contents {
		if _, ok := contentsByDisplay[k]; !ok {
			contentsByDisplay[k] = v
		}
	}
	switch lint.Format {
	case "json":
		out, rerr := diag.RenderJSON(filtered, summary)
		if rerr != nil {
			fatalLine(p, *opts, cli, "internal error: "+rerr.Error())
			return 2
		}
		p.outBytes(out)
	case "sarif":
		// Convert code-point ranges to UTF-16 for SARIF.
		sarifDiags := make([]diag.Diagnostic, len(filtered))
		for i, d := range filtered {
			nd := d
			src := contentsByDisplay[d.Path]
			r := diag.ConvertRangeToUTF16(d.Range, src)
			nd.UTF16Range = &r
			if d.Fix != nil {
				nf := *d.Fix
				nf.Edits = append([]diag.FixEdit(nil), d.Fix.Edits...)
				for j := range nf.Edits {
					srcEdit := contentsByDisplay[nf.Edits[j].Path]
					if len(srcEdit) == 0 {
						srcEdit = src
					}
					er := diag.ConvertRangeToUTF16(nf.Edits[j].Range, srcEdit)
					nf.Edits[j].UTF16Range = &er
				}
				nd.Fix = &nf
			}
			sarifDiags[i] = nd
		}
		rules := ruleMetadataMap(rt.reg)
		out, rerr := diag.RenderSARIF(sarifDiags, summary, buildinfo.DisplayVersion(), rules)
		if rerr != nil {
			fatalLine(p, *opts, cli, "internal error: "+rerr.Error())
			return 2
		}
		p.outBytes(out)
	default:
		var sb strings.Builder
		for _, d := range filtered {
			sb.WriteString(formatDiagLine(d, rt.outColor, cli.Quiet))
			sb.WriteByte('\n')
		}
		if !cli.Quiet {
			sb.WriteString(coloredLintSummary(summary, rt.outColor))
			sb.WriteByte('\n')
			if applied > 0 {
				sb.WriteString(fmt.Sprintf("Applied %d fix(es).\n", applied))
			}
		}
		p.out(sb.String())
	}
	return finalCode(p, exitCode)
}

// displayPathAbs is a helper to resolve the display path back to a filesystem
// path for threshold context lookup.
func displayPathAbs(display string, resolved *resolvedTargets) string {
	for _, t := range resolved.targets {
		d := t.Display
		if t.Stdin {
			d = t.Record.RawPath
		}
		if d == display {
			return t.Path
		}
	}
	return display
}

type lintFixProvider struct {
	analyzer     Analyzer
	displayByAbs map[string]string
	absByDisplay map[string]string
}

func (p *lintFixProvider) Analyze(path string, content []byte) ([]diag.Diagnostic, error) {
	display := p.displayByAbs[path]
	if display == "" {
		display = path
	}
	ds, err := p.analyzer.Analyze(display, content)
	if err != nil {
		return nil, err
	}
	out := make([]diag.Diagnostic, 0, len(ds))
	for _, d := range ds {
		if d.Path == "" {
			d.Path = display
		}
		if d.Fix != nil {
			nf := *d.Fix
			nf.Edits = append([]diag.FixEdit(nil), d.Fix.Edits...)
			for i := range nf.Edits {
				if abs, ok := p.absByDisplay[nf.Edits[i].Path]; ok {
					nf.Edits[i].Path = abs
				} else if nf.Edits[i].Path == display {
					nf.Edits[i].Path = path
				}
			}
			d.Fix = &nf
		}
		out = append(out, d)
	}
	return out, nil
}

func coloredLintSummary(s diag.Summary, color bool) string {
	if !color {
		return diag.FormatLintSummary(s)
	}
	paint := func(code, text string) string { return "\x1b[" + code + "m" + text + "\x1b[0m" }
	if s.Diagnostics == 0 {
		return fmt.Sprintf("%d file(s) checked: %s", s.Files, paint("32", "no problems found."))
	}
	return fmt.Sprintf("%d file(s) checked: %s, %s, %s, %s (%d fixable).",
		s.Files,
		paint("31", fmt.Sprintf("%d error(s)", s.BySeverity[diag.SeverityError])),
		paint("33", fmt.Sprintf("%d warning(s)", s.BySeverity[diag.SeverityWarning])),
		paint("36", fmt.Sprintf("%d info", s.BySeverity[diag.SeverityInfo])),
		paint("2", fmt.Sprintf("%d hint(s)", s.BySeverity[diag.SeverityHint])),
		s.Fixable)
}

func ruleMetadataMap(reg *metadata.Registry) map[string]diag.RuleMetadata {
	out := map[string]diag.RuleMetadata{}
	if reg == nil {
		return out
	}
	for _, p := range reg.Profiles() {
		for _, r := range p.Rules {
			level := map[string]string{"error": "error", "warning": "warning", "info": "note", "hint": "note"}[r.DefaultSeverity]
			out[r.ID] = diag.RuleMetadata{
				ID: r.ID, Title: r.Title, Summary: r.Summary, HelpURI: r.HelpURI,
				DefaultLevel: level, Provider: r.Provider,
			}
		}
	}
	return out
}

var _ = json.Marshal
var _ = sort.Strings
