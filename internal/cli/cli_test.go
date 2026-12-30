package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/buildinfo"
	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

type runResult struct {
	code   int
	stdout string
	stderr string
}

func runMap(t *testing.T, args []string, setup func(*workspace.MapFS), mutate func(*RunOptions)) runResult {
	t.Helper()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/ws")
	if setup != nil {
		setup(fsys)
	}
	return runMapWith(t, fsys, args, mutate, "")
}

func runMapWith(t *testing.T, fsys *workspace.MapFS, args []string, mutate func(*RunOptions), stdin string) runResult {
	t.Helper()
	var out, errBuf bytes.Buffer
	opts := RunOptions{
		Args: args, Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errBuf,
		FS: fsys, Env: map[string]string{}, CWD: "/ws", Platform: "linux",
		Capabilities: TerminalCapabilities{},
	}
	if mutate != nil {
		mutate(&opts)
	}
	code := Run(opts)
	return runResult{code: code, stdout: out.String(), stderr: errBuf.String()}
}

func addGame(fsys *workspace.MapFS) {
	fsys.AddFile("/ws/app/main.rb", "puts 1\n")
}

func TestHelpGrammarAndFixedSurface(t *testing.T) {
	// No args prints top-level help exit 0.
	r := runMap(t, nil, nil, nil)
	if r.code != 0 || r.stderr != "" || !strings.HasPrefix(r.stdout, "Usage: zilant <command> [flags]") {
		t.Fatalf("no args: %+v", r)
	}
	for _, want := range []string{"Commands:", "lsp [flags]", "lint [<operands> ...] [flags]", "fmt [<operands> ...] [flags]", "doctor [flags]", "version [flags]", "help [<command>] [flags]", "--help", "--version", "--quiet", "--verbose", "--color=\"auto\"", "--config=PATH", "--engine-version=VERSION", "--tier=TIER"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("top help missing %q", want)
		}
	}
	for _, forbidden := range []string{"completion", "init [", "rules [", "explain [", "check [", "-q,", "-v,", "-V,"} {
		if strings.Contains(r.stdout, forbidden) {
			t.Errorf("top help must not expose %q", forbidden)
		}
	}
	// Fixed 80-column wrapping.
	for _, line := range strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n") {
		if len([]rune(line)) > 80 {
			t.Errorf("help line exceeds 80 columns (%d): %q", len([]rune(line)), line)
		}
	}
	// Commands listing order fixed.
	order := []string{"  lsp [flags]", "  lint [<operands> ...] [flags]", "  fmt [<operands> ...] [flags]", "  doctor [flags]", "  version [flags]", "  help [<command>] [flags]"}
	last := -1
	for _, c := range order {
		idx := strings.Index(r.stdout, c)
		if idx <= last {
			t.Errorf("command %q out of order/found", c)
		}
		last = idx
	}

	helpForms := [][]string{{"help"}, {"--help"}, {"-h"}, {"help", "lint"}, {"lint", "--help"}, {"fmt", "-h"}, {"help", "help"}, {"version", "--help"}, {"lsp", "--help"}, {"doctor", "--help"}}
	for _, args := range helpForms {
		rr := runMap(t, args, nil, nil)
		if rr.code != 0 || rr.stderr != "" || !strings.Contains(rr.stdout, "Usage: zilant") {
			t.Errorf("%v => %+v", args, rr)
		}
	}
	// Help precedence over missing operands/config and invalid config.
	rr := runMap(t, []string{"--config", "/missing.toml", "lint", "--help"}, nil, nil)
	if rr.code != 0 || !strings.Contains(rr.stdout, "Usage: zilant lint") {
		t.Fatalf("help precedence: %+v", rr)
	}
	// Unknown help command and extra help operand.
	for _, args := range [][]string{{"help", "bogus"}, {"help", "lint", "extra"}, {"bogus"}, {"diagnose"}, {"lint", "--bogus"}, {"lint", "-q"}, {"--format", "json", "lint"}, {"doctor", "--format", "json"}, {"fmt", "--print-width", "80"}, {"-V"}} {
		rr := runMap(t, args, nil, nil)
		if rr.code != 2 || rr.stdout != "" || !strings.Contains(rr.stderr, "zilant: error:") || !strings.Contains(rr.stderr, "Try 'zilant") {
			t.Errorf("usage error %v => %+v", args, rr)
		}
	}
	// Quiet/verbose conflict, invalid enums, missing option value.
	for _, args := range [][]string{
		{"--quiet", "--verbose", "version"},
		{"--color", "rainbow", "version"},
		{"--tier", "enterprise", "version"},
		{"lint", "--fail-on", "fatal", "app/main.rb"},
		{"lint", "--format", "xml", "app/main.rb"},
		{"lint", "--unsafe-fixes", "app/main.rb"},
		{"lint", "--config"},
	} {
		rr := runMap(t, args, addGame, nil)
		if rr.code != 2 || rr.stdout != "" || !strings.Contains(rr.stderr, "Try 'zilant") {
			t.Errorf("usage validation %v => %+v", args, rr)
		}
	}
}

func TestVersionFormsAndBuildInfo(t *testing.T) {
	oldV, oldC, oldD, oldDirty := buildinfo.Version, buildinfo.Commit, buildinfo.BuildDate, buildinfo.Dirty
	defer func() {
		buildinfo.Version, buildinfo.Commit, buildinfo.BuildDate, buildinfo.Dirty = oldV, oldC, oldD, oldDirty
	}()
	buildinfo.Version = "1.2.3"
	buildinfo.Commit = "abcdef1234567890"
	buildinfo.BuildDate = "2026-12-30T00:00:00Z"
	buildinfo.Dirty = ""
	r1 := runMap(t, []string{"version"}, nil, nil)
	r2 := runMap(t, []string{"--version"}, nil, nil)
	if r1.code != 0 || r1.stdout != r2.stdout || r1.stderr != "" || r2.stderr != "" {
		t.Fatalf("version forms differ: %+v vs %+v", r1, r2)
	}
	lines := strings.Split(strings.TrimSuffix(r1.stdout, "\n"), "\n")
	if len(lines) < 6 || lines[0] != "zilant 1.2.3" || lines[1] != "commit: abcdef1234567890" || lines[2] != "build date: 2026-12-30T00:00:00Z" || !strings.HasPrefix(lines[3], "go: go") {
		t.Fatalf("version output = %q", r1.stdout)
	}
	if !strings.Contains(r1.stdout, "metadata pack: schema 1; profile dragonruby-7.25 (release 7.25)") || !strings.Contains(r1.stdout, "dragonruby profiles: dragonruby-7.25") {
		t.Fatalf("version metadata lines = %q", r1.stdout)
	}
	// quiet/color/verbose do not alter content or colorize it.
	r3 := runMap(t, []string{"--quiet", "--color", "always", "version"}, nil, nil)
	if r3.stdout != r1.stdout || r3.stderr != "" {
		t.Fatalf("version flags altered output: %+v", r3)
	}
	r3v := runMap(t, []string{"--verbose", "version"}, nil, nil)
	if r3v.stdout != r1.stdout || r3v.stderr != "" {
		t.Fatalf("version verbose altered output: %+v", r3v)
	}
	if r := runMap(t, []string{"version", "extra"}, nil, nil); r.code != 2 || r.stdout != "" {
		t.Fatalf("version extra operand = %+v", r)
	}
	// Development snapshot identity.
	buildinfo.Version = ""
	buildinfo.Commit = "deadbeef123456"
	buildinfo.Dirty = "true"
	r4 := runMap(t, []string{"version"}, nil, nil)
	if !strings.HasPrefix(r4.stdout, "zilant 0.0.0-dev+deadbeef1234.dirty\n") {
		t.Fatalf("dev version = %q", r4.stdout)
	}
}

func TestInterspersedFlagsAndTerminator(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/main.rb", "puts 1\n")
		f.AddFile("/ws/app/other.rb", "puts 2\n")
	}
	r := runMap(t, []string{"lint", "app/main.rb", "--quiet", "app/other.rb"}, setup, nil)
	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Fatalf("interspersed quiet = %+v", r)
	}
	r = runMap(t, []string{"lint", "app/main.rb", "--format", "json", "app/other.rb"}, setup, nil)
	if r.code != 0 || !strings.Contains(r.stdout, `"files":2`) {
		t.Fatalf("interspersed json = %+v", r)
	}
	r = runMap(t, []string{"--color", "auto", "lint", "app/main.rb", "--format=json"}, func(f *workspace.MapFS) {
		f.AddFile("/ws/app/main.rb", "puts 1\n")
	}, nil)
	if r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("global before command with cmd flag after = %+v", r)
	}
	// '--' terminates flag parsing: --format becomes an operand (path missing).
	r = runMap(t, []string{"lint", "--", "app/main.rb", "--format"}, setup, nil)
	if r.code != 2 || r.stdout != "" || strings.Contains(r.stderr, "unknown flag") {
		t.Fatalf("-- operand handling = %+v", r)
	}
	// Bare '-' is stdin even after --.
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); addGame(f); return f }(), []string{"lint", "--format", "json", "--stdin-filepath", "app/stdin.rb", "--", "-"}, nil, "puts 1\n")
	if r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("stdin after -- = %+v", r)
	}
	// Repeated scalar flags last-occurrence-wins; repeated booleans idempotent.
	r = runMap(t, []string{"doctor", "--engine-version", "7.24", "--engine-version", "7.25"}, addGame, nil)
	if !strings.Contains(r.stdout, "target: 7.25 (source: cli") {
		t.Fatalf("last-occurrence-wins failed: %q", r.stdout)
	}
	r = runMap(t, []string{"lint", "--quiet", "--quiet", "app/main.rb"}, setup, nil)
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("repeated quiet = %+v", r)
	}
	// Command-specific flag after operands with more operands.
	r = runMap(t, []string{"lint", "--provider", "syntax", "app/main.rb", "--format", "json", "app/other.rb"}, setup, nil)
	if r.code != 0 || !strings.Contains(r.stdout, `"files":2`) {
		t.Fatalf("interspersed provider = %+v", r)
	}
}

func TestColorMatrixAndQuietVerbose(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/main.rb", "puts 1\n")
	}
	// auto non-TTY -> no color
	r := runMap(t, []string{"--color", "auto", "lint", "app/main.rb"}, setup, nil)
	if strings.Contains(r.stdout+r.stderr, "\x1b[") {
		t.Fatalf("auto non-tty emitted ANSI: %+v", r)
	}
	// always forces ANSI on human output
	r = runMap(t, []string{"--color", "always", "lint", "app/main.rb"}, setup, nil)
	if !strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("always human missing ANSI: %+v", r)
	}
	// never suppresses even on TTY
	r = runMap(t, []string{"--color", "never", "lint", "app/main.rb"}, setup, func(o *RunOptions) {
		o.Capabilities = TerminalCapabilities{StdoutTTY: true, StderrTTY: true}
	})
	if strings.Contains(r.stdout+r.stderr, "\x1b[") {
		t.Fatalf("never emitted ANSI: %+v", r)
	}
	// auto TTY with color
	r = runMap(t, []string{"lint", "app/main.rb"}, setup, func(o *RunOptions) {
		o.Capabilities = TerminalCapabilities{StdoutTTY: true, StderrTTY: true}
	})
	if !strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("auto tty missing ANSI: %+v", r)
	}
	// NO_COLOR non-empty disables auto; empty does not.
	r = runMap(t, []string{"lint", "app/main.rb"}, setup, func(o *RunOptions) {
		o.Capabilities = TerminalCapabilities{StdoutTTY: true, StderrTTY: true}
		o.Env["NO_COLOR"] = "1"
	})
	if strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("NO_COLOR did not disable: %+v", r)
	}
	r = runMap(t, []string{"lint", "app/main.rb"}, setup, func(o *RunOptions) {
		o.Capabilities = TerminalCapabilities{StdoutTTY: true, StderrTTY: true}
		o.Env["NO_COLOR"] = ""
	})
	if !strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("empty NO_COLOR should not disable: %+v", r)
	}
	// TERM=dumb disables auto.
	r = runMap(t, []string{"lint", "app/main.rb"}, setup, func(o *RunOptions) {
		o.Capabilities = TerminalCapabilities{StdoutTTY: true, StderrTTY: true}
		o.Env["TERM"] = "dumb"
	})
	if strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("TERM=dumb did not disable: %+v", r)
	}
	// Windows without VT disables auto.
	r = runMap(t, []string{"lint", "app/main.rb"}, setup, func(o *RunOptions) {
		o.Platform = "windows"
		o.Capabilities = TerminalCapabilities{StdoutTTY: true, StderrTTY: true, WindowsVT: false}
	})
	if strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("windows fallback did not disable: %+v", r)
	}
	// Help color always includes ANSI and strips back to plain.
	rColor := runMap(t, []string{"--color", "always", "--help"}, nil, nil)
	rPlain := runMap(t, []string{"--help"}, nil, nil)
	if !strings.Contains(rColor.stdout, "\x1b[1m") {
		t.Fatal("colored help missing bold")
	}
	stripANSI := func(s string) string {
		for {
			i := strings.Index(s, "\x1b[")
			if i < 0 {
				return s
			}
			j := strings.IndexByte(s[i:], 'm')
			if j < 0 {
				return s
			}
			s = s[:i] + s[i+j+1:]
		}
	}
	if stripANSI(rColor.stdout) != rPlain.stdout {
		t.Fatal("colored help text differs from plain after stripping ANSI")
	}
	// Machine output never colorized by --color always.
	r = runMap(t, []string{"--color", "always", "lint", "--format", "json", "app/main.rb"}, setup, nil)
	if strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("machine JSON colored: %q", r.stdout)
	}
	// Verbose details go to stderr only; quiet suppresses summary.
	r = runMap(t, []string{"--verbose", "doctor"}, addGame, nil)
	if !strings.Contains(r.stderr, "zilant: verbose:") || strings.Contains(r.stdout, "zilant: verbose:") {
		t.Fatalf("verbose stream separation = %+v", r)
	}
	r = runMap(t, []string{"--quiet", "lint", "app/main.rb"}, setup, nil)
	if r.stdout != "" || r.stderr != "" || r.code != 0 {
		t.Fatalf("quiet lint = %+v", r)
	}
}

func TestLintInvalidUTF8JSONAndSARIF(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/main.rb", "puts 1\n")
		f.AddFile("/ws/app/bad.rb", string([]byte{'o', 'k', '\n', 0xff, '\n'}))
	}
	// Human diagnostic: line 2 col 1, summary, exit 1, stderr empty.
	r := runMap(t, []string{"lint", "app/bad.rb"}, setup, nil)
	if r.code != 1 || r.stderr != "" {
		t.Fatalf("invalid UTF8 human = %+v", r)
	}
	wantDiag := "app/bad.rb:2:1: error [syntax/invalid-utf8] invalid UTF-8 source encoding"
	if !strings.Contains(r.stdout, wantDiag) {
		t.Fatalf("diag line missing %q in %q", wantDiag, r.stdout)
	}
	if !strings.Contains(r.stdout, "1 file(s) checked: 1 error(s), 0 warning(s), 0 info, 0 hint(s) (0 fixable).") {
		t.Fatalf("summary missing: %q", r.stdout)
	}
	if !strings.HasSuffix(r.stdout, "\n") || strings.Contains(r.stdout, "\r") {
		t.Fatal("stdout not LF terminated")
	}
	// JSON contract.
	rj := runMap(t, []string{"lint", "--format", "json", "app/bad.rb"}, setup, nil)
	if rj.code != 1 || rj.stderr != "" || strings.Count(rj.stdout, "\n") != 1 {
		t.Fatalf("json lint = %+v", rj)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(rj.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if doc["schemaVersion"].(float64) != 1 {
		t.Fatalf("schemaVersion = %v", doc["schemaVersion"])
	}
	if !strings.HasPrefix(rj.stdout, `{"schemaVersion":1,"diagnostics":[{"path":"app/bad.rb","range":{"start":{"line":2,"column":1},"end":{"line":2,"column":2}},"severity":"error","code":"syntax/invalid-utf8"`) {
		t.Fatalf("JSON field order/shape = %q", rj.stdout)
	}
	summary := doc["summary"].(map[string]any)
	if summary["files"].(float64) != 1 || summary["diagnostics"].(float64) != 1 || summary["fixable"].(float64) != 0 || summary["fixesApplied"].(float64) != 0 {
		t.Fatalf("summary = %v", summary)
	}
	bySev := summary["bySeverity"].(map[string]any)
	if bySev["error"].(float64) != 1 || bySev["warning"].(float64) != 0 || bySev["info"].(float64) != 0 || bySev["hint"].(float64) != 0 {
		t.Fatalf("bySeverity = %v", bySev)
	}
	if !strings.Contains(rj.stdout, `"bySeverity":{"error":1,"warning":0,"info":0,"hint":0},"fixable":0,"fixesApplied":0}`) {
		t.Fatalf("summary fixed key order = %q", rj.stdout)
	}
	// JSON clean exit 0.
	rClean := runMap(t, []string{"lint", "--format", "json", "app/main.rb"}, setup, nil)
	if rClean.code != 0 || !strings.Contains(rClean.stdout, `"diagnostics":[],"summary":{"files":1,"diagnostics":0`) {
		t.Fatalf("clean JSON = %+v", rClean)
	}
	// SARIF contract.
	rs := runMap(t, []string{"lint", "--format", "sarif", "app/bad.rb"}, setup, func(o *RunOptions) { o.Args = append([]string{"--color", "always"}, o.Args...) })
	if rs.code != 1 || rs.stderr != "" || strings.Contains(rs.stdout, "\x1b[") || strings.Count(rs.stdout, "\n") != 1 {
		t.Fatalf("sarif = %+v", rs)
	}
	var sarif map[string]any
	if err := json.Unmarshal([]byte(rs.stdout), &sarif); err != nil {
		t.Fatalf("invalid SARIF JSON: %v", err)
	}
	if sarif["version"] != "2.1.0" || sarif["$schema"] != "https://docs.oasis-open.org/sarif/sarif/v2.1.0/os/schemas/sarif-schema-2.1.0.json" {
		t.Fatalf("SARIF header = %v", sarif["$schema"])
	}
	runs := sarif["runs"].([]any)
	if len(runs) != 1 {
		t.Fatalf("runs len = %d", len(runs))
	}
	run := runs[0].(map[string]any)
	if run["columnKind"] != "utf16CodeUnits" {
		t.Fatalf("columnKind = %v", run["columnKind"])
	}
	driver := run["tool"].(map[string]any)["driver"].(map[string]any)
	if driver["name"] != "zilant" || driver["informationUri"] != "https://github.com/asimmons91/zilant" {
		t.Fatalf("driver = %v", driver)
	}
	results := run["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("results = %v", results)
	}
	res := results[0].(map[string]any)
	if res["ruleId"] != "syntax/invalid-utf8" || res["level"] != "error" || res["kind"] != "fail" {
		t.Fatalf("result = %v", res)
	}
	loc := res["locations"].([]any)[0].(map[string]any)["physicalLocation"].(map[string]any)
	if loc["artifactLocation"].(map[string]any)["uri"] != "app/bad.rb" {
		t.Fatalf("uri = %v", loc["artifactLocation"])
	}
	region := loc["region"].(map[string]any)
	if region["startLine"].(float64) != 2 || region["startColumn"].(float64) != 1 || region["endColumn"].(float64) != 2 {
		t.Fatalf("region = %v", region)
	}
	props := run["properties"].(map[string]any)
	if props["files"].(float64) != 1 || props["diagnostics"].(float64) != 1 {
		t.Fatalf("run properties = %v", props)
	}
	// Clean SARIF empty results/rules.
	rsClean := runMap(t, []string{"lint", "--format", "sarif", "app/main.rb"}, setup, nil)
	if rsClean.code != 0 || !strings.Contains(rsClean.stdout, `"rules":[]`) || !strings.Contains(rsClean.stdout, `"results":[]`) {
		t.Fatalf("clean SARIF = %+v", rsClean)
	}
	// Syntax failure exit 1; fatal usage exit 2 stdout empty.
	rf := runMap(t, []string{"lint", "--format", "json", "/missing.rb"}, setup, nil)
	if rf.code != 2 || rf.stdout != "" || rf.stderr == "" {
		t.Fatalf("fatal json = %+v", rf)
	}
}

func TestLintFiltersThresholdAndFlags(t *testing.T) {
	// Fake analyzer emitting two providers/rules and severities.
	an := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		return []diag.Diagnostic{
			{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 2}}, Severity: diag.SeverityWarning, Code: "correctness/unused-local", Message: "unused", Provider: "lint"},
			{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 2}, End: diag.Pos{Line: 1, Column: 3}}, Severity: diag.SeverityInfo, Code: "correctness/duplicate-hash-key", Message: "duplicate", Provider: "lint"},
			{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 3}, End: diag.Pos{Line: 1, Column: 4}}, Severity: diag.SeverityHint, Code: "syntax/invalid-utf8", Message: "hint-like", Provider: "syntax"},
		}, nil
	})
	mut := func(o *RunOptions) { o.Analyzer = an }
	setup := func(f *workspace.MapFS) { f.AddFile("/ws/app/main.rb", "abc\n") }
	// Default threshold warning -> warning triggers exit1, all reported.
	r := runMap(t, []string{"lint", "app/main.rb"}, setup, mut)
	if r.code != 1 || !strings.Contains(r.stdout, "1 error(s)") && !strings.Contains(r.stdout, "0 error(s), 1 warning(s), 1 info, 1 hint(s)") {
		// assertion below more precise
	}
	if r.code != 1 || !strings.Contains(r.stdout, "1 warning(s), 1 info, 1 hint(s)") {
		t.Fatalf("default threshold = %+v", r)
	}
	// CLI threshold info -> still 1; hint -> 1; none above threshold config fail-on hint...
	r = runMap(t, []string{"lint", "--fail-on", "error", "app/main.rb"}, setup, mut)
	if r.code != 0 || !strings.Contains(r.stdout, "1 warning(s), 1 info, 1 hint(s)") {
		t.Fatalf("below threshold should still report exit0: %+v", r)
	}
	// Provider filter combined AND rule filter; exclude wins.
	r = runMap(t, []string{"lint", "--provider", "syntax", "--format", "json", "app/main.rb"}, setup, mut)
	if r.code != 0 || strings.Contains(r.stdout, "correctness/") || !strings.Contains(r.stdout, "syntax/invalid-utf8") {
		t.Fatalf("provider filter = %+v", r)
	}
	r = runMap(t, []string{"lint", "--rule", "correctness/unused-local", "--rule", "syntax/invalid-utf8", "--format", "json", "app/main.rb"}, setup, mut)
	if r.code != 1 || strings.Contains(r.stdout, "duplicate-hash") || !strings.Contains(r.stdout, "unused-local") || !strings.Contains(r.stdout, "syntax/invalid-utf8") {
		t.Fatalf("rule filter = %+v", r)
	}
	r = runMap(t, []string{"lint", "--rule", "correctness/unused-local", "--exclude-rule", "correctness/unused-local", "--format", "json", "app/main.rb"}, setup, mut)
	if r.code != 0 || !strings.Contains(r.stdout, `"diagnostics":[]`) {
		t.Fatalf("exclude wins = %+v", r)
	}
	// Unknown provider/rule IDs are usage errors exit 2 with hint.
	for _, args := range [][]string{{"lint", "--provider", "nope", "app/main.rb"}, {"lint", "--rule", "correctness/typo", "app/main.rb"}, {"lint", "--exclude-rule", "nope/rule", "app/main.rb"}} {
		rr := runMap(t, args, setup, mut)
		if rr.code != 2 || rr.stdout != "" || !strings.Contains(rr.stderr, "Try 'zilant lint --help'.") {
			t.Errorf("unknown filter %v => %+v", args, rr)
		}
	}
	// Config threshold vs CLI override.
	cfgSetup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/main.rb", "abc\n")
		f.AddFile("/ws/zilant.toml", "schema-version = 1\n[lint]\nfail-on = \"error\"\n")
	}
	r = runMap(t, []string{"lint", "app/main.rb"}, cfgSetup, mut)
	if r.code != 0 {
		t.Fatalf("config fail-on error should exit0: %+v", r)
	}
	r = runMap(t, []string{"lint", "--fail-on", "warning", "app/main.rb"}, cfgSetup, mut)
	if r.code != 1 {
		t.Fatalf("CLI fail-on should override config: %+v", r)
	}
	// Quiet retains diagnostics but suppresses summary.
	r = runMap(t, []string{"lint", "--quiet", "app/main.rb"}, setup, mut)
	if r.code != 1 || strings.Contains(r.stdout, "file(s) checked") || !strings.Contains(r.stdout, "unused") {
		t.Fatalf("quiet lint = %+v", r)
	}
}

type analyzerFunc func(path string, content []byte) ([]diag.Diagnostic, error)

func (f analyzerFunc) Analyze(path string, content []byte) ([]diag.Diagnostic, error) {
	return f(path, content)
}

func TestRegistryExactlySixFixedCommands(t *testing.T) {
	g := grammar()
	if len(g.commands) != 6 || len(fixedCommands) != 6 {
		t.Fatalf("registry commands=%d fixed=%d", len(g.commands), len(fixedCommands))
	}
	for _, name := range fixedCommands {
		if _, ok := g.commands[name]; !ok {
			t.Errorf("missing fixed command %q", name)
		}
	}
	if _, ok := g.commands["init"]; ok {
		t.Error("unexpected init command")
	}
	// No hidden aliases/short flags beyond -h on root global flags.
	for short := range g.globalShort {
		if short != 'h' {
			t.Errorf("unexpected global short flag -%c", short)
		}
	}
	for name, shorts := range g.cmdShort {
		if len(shorts) != 0 {
			t.Errorf("command %q has unexpected short flags: %v", name, shorts)
		}
	}
}

func TestLintVerboseDetailsOnlyStderr(t *testing.T) {
	setup := func(f *workspace.MapFS) { f.AddFile("/ws/app/main.rb", "puts 1\n") }
	plain := runMap(t, []string{"lint", "app/main.rb"}, setup, nil)
	verbose := runMap(t, []string{"--verbose", "lint", "app/main.rb"}, setup, nil)
	if plain.code != verbose.code || plain.stdout != verbose.stdout {
		t.Fatalf("verbose altered stdout: plain=%+v verbose=%+v", plain, verbose)
	}
	if verbose.stderr == "" || !strings.Contains(verbose.stderr, "zilant: verbose:") || plain.stderr != "" {
		t.Fatalf("verbose stderr detail missing: %+v", verbose)
	}
}
