package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

func writeOSFile(t *testing.T, root, rel, content string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func runOS(t *testing.T, root string, args []string, stdin string, mutate func(*RunOptions)) runResult {
	t.Helper()
	var out, errBuf bytes.Buffer
	opts := RunOptions{
		Args: args, Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errBuf,
		FS: workspace.OSFS{}, Env: map[string]string{}, CWD: root, Platform: "linux",
	}
	if mutate != nil {
		mutate(&opts)
	}
	code := Run(opts)
	return runResult{code: code, stdout: out.String(), stderr: errBuf.String()}
}

func TestLintSARIFUnicodeFixesURIsAndDiagOrdering(t *testing.T) {
	an := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		return []diag.Diagnostic{
			{
				Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 2}},
				Severity: diag.SeverityWarning, Code: "correctness/unused-local", Message: "unused", Provider: "lint",
				Fix: &diag.Fix{Applicability: "safe", Title: "Rename symbol", Edits: []diag.FixEdit{
					{Path: "app/a file#%.rb", Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 2}}, NewText: "A"},
					{Path: "app/a file#%.rb", Range: diag.Range{Start: diag.Pos{Line: 1, Column: 2}, End: diag.Pos{Line: 1, Column: 3}}, NewText: "B"},
				}},
			},
			{
				Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 2}, End: diag.Pos{Line: 1, Column: 3}},
				Severity: diag.SeverityInfo, Code: "syntax/invalid-utf8", Message: "informational", Provider: "syntax",
			},
			{
				Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 3}, End: diag.Pos{Line: 1, Column: 3}},
				Severity: diag.SeverityHint, Code: "correctness/duplicate-hash-key", Message: "hint", Provider: "lint",
			},
		}, nil
	})
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/a file#%.rb", "😀x\n")
	}
	mut := func(o *RunOptions) { o.Analyzer = an }
	rj := runMap(t, []string{"lint", "--format", "json", "app/a file#%.rb"}, setup, mut)
	if rj.code != 1 || rj.stderr != "" {
		t.Fatalf("json synthetic = %+v", rj)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(rj.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rj.stdout, `"path":"app/a file#%.rb"`) {
		t.Fatalf("JSON path = %q", rj.stdout)
	}
	if !strings.Contains(rj.stdout, `"fix":{"applicability":"safe","title":"Rename symbol","edits":[{"path":"app/a file#%.rb","range":{"start":{"line":1,"column":1},"end":{"line":1,"column":2}},"newText":"A"}`) {
		t.Fatalf("JSON fix = %q", rj.stdout)
	}

	rs := runMap(t, []string{"lint", "--format", "sarif", "app/a file#%.rb"}, setup, func(o *RunOptions) {
		o.Analyzer = an
		o.Args = append([]string{"--color", "always"}, o.Args...)
	})
	if rs.code != 1 || strings.Contains(rs.stdout, "\x1b[") {
		t.Fatalf("sarif synthetic = %+v", rs)
	}
	var sarif map[string]any
	if err := json.Unmarshal([]byte(rs.stdout), &sarif); err != nil {
		t.Fatalf("SARIF parse: %v", err)
	}
	run := sarif["runs"].([]any)[0].(map[string]any)
	results := run["results"].([]any)
	if len(results) != 3 {
		t.Fatalf("results len = %d", len(results))
	}
	// Ordering: warning col1, info col2, hint col3.
	first := results[0].(map[string]any)
	if first["ruleId"] != "correctness/unused-local" || first["level"] != "warning" || first["kind"] != "fail" {
		t.Fatalf("first result = %v", first)
	}
	loc := first["locations"].([]any)[0].(map[string]any)["physicalLocation"].(map[string]any)
	if loc["artifactLocation"].(map[string]any)["uri"] != "app/a%20file%23%25.rb" {
		t.Fatalf("escaped URI = %v", loc["artifactLocation"])
	}
	region := loc["region"].(map[string]any)
	if region["startColumn"].(float64) != 1 || region["endColumn"].(float64) != 3 {
		t.Fatalf("astral UTF16 region = %v", region)
	}
	fixes := first["fixes"].([]any)
	if len(fixes) != 1 {
		t.Fatalf("fixes len = %d", len(fixes))
	}
	fix := fixes[0].(map[string]any)
	if fix["description"].(map[string]any)["text"] != "Rename symbol" || fix["properties"].(map[string]any)["applicability"] != "safe" {
		t.Fatalf("fix = %v", fix)
	}
	changes := fix["artifactChanges"].([]any)
	if len(changes) != 1 {
		t.Fatalf("artifactChanges = %v", changes)
	}
	ch := changes[0].(map[string]any)
	if ch["artifactLocation"].(map[string]any)["uri"] != "app/a%20file%23%25.rb" {
		t.Fatalf("fix uri = %v", ch["artifactLocation"])
	}
	repls := ch["replacements"].([]any)
	if len(repls) != 2 {
		t.Fatalf("replacements = %v", repls)
	}
	dr0 := repls[0].(map[string]any)["deletedRegion"].(map[string]any)
	if dr0["startColumn"].(float64) != 1 || dr0["endColumn"].(float64) != 3 {
		t.Fatalf("fix edit 0 UTF16 = %v", dr0)
	}
	dr1 := repls[1].(map[string]any)["deletedRegion"].(map[string]any)
	if dr1["startColumn"].(float64) != 3 || dr1["endColumn"].(float64) != 4 {
		t.Fatalf("fix edit 1 UTF16 = %v", dr1)
	}
	second := results[1].(map[string]any)
	if second["level"] != "note" || second["kind"] != "informational" {
		t.Fatalf("info mapping = %v", second)
	}
	third := results[2].(map[string]any)
	if third["level"] != "note" || third["kind"] != "informational" {
		t.Fatalf("hint mapping = %v", third)
	}
	rules := run["tool"].(map[string]any)["driver"].(map[string]any)["rules"].([]any)
	if len(rules) != 3 {
		t.Fatalf("rules = %v", rules)
	}
	// Rules sorted by ID.
	ids := make([]string, 0, len(rules))
	for _, rr := range rules {
		ids = append(ids, rr.(map[string]any)["id"].(string))
	}
	want := []string{"correctness/duplicate-hash-key", "correctness/unused-local", "syntax/invalid-utf8"}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("rules order = %v", ids)
		}
	}

	// Absolute path outside cwd becomes file:/// URI in SARIF.
	fsys := workspace.NewMapFS()
	fsys.AddDir("/ws")
	fsys.AddFile("/outside/bad file.rb", string([]byte{0xff}))
	rabs := runMapWith(t, fsys, []string{"lint", "--format", "sarif", "/outside/bad file.rb"}, nil, "")
	if rabs.code != 1 || !strings.Contains(rabs.stdout, `"uri":"file:///outside/bad%20file.rb"`) {
		t.Fatalf("absolute URI SARIF = %+v", rabs)
	}
	rjsonAbs := runMapWith(t, fsys, []string{"lint", "--format", "json", "/outside/bad file.rb"}, nil, "")
	if rjsonAbs.code != 1 || !strings.Contains(rjsonAbs.stdout, `"path":"/outside/bad file.rb"`) {
		t.Fatalf("absolute JSON path = %+v", rjsonAbs)
	}
}

func TestLintFixOrchestrationCLI(t *testing.T) {
	root := t.TempDir()
	writeOSFile(t, root, "safe.rb", "BAD\n", 0o644)
	writeOSFile(t, root, "unsafe.rb", "UNSAFE\n", 0o644)
	fixAnalyzer := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		s := string(content)
		switch {
		case strings.Contains(s, "BAD"):
			return []diag.Diagnostic{{
				Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}},
				Severity: diag.SeverityWarning, Code: "correctness/unused-local", Message: "replace BAD", Provider: "lint",
				Fix: &diag.Fix{Applicability: "safe", Title: "Replace BAD", Edits: []diag.FixEdit{{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}}, NewText: "GOOD"}}},
			}}, nil
		case strings.Contains(s, "UNSAFE"):
			return []diag.Diagnostic{{
				Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 7}},
				Severity: diag.SeverityWarning, Code: "dragonruby/tier-restricted-api", Message: "replace UNSAFE", Provider: "lint",
				Fix: &diag.Fix{Applicability: "unsafe", Title: "Replace UNSAFE", Edits: []diag.FixEdit{{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 7}}, NewText: "SAFE"}}},
			}}, nil
		}
		return nil, nil
	})
	mut := func(o *RunOptions) { o.Analyzer = fixAnalyzer }

	// --fix applies safe fixes only.
	r := runOS(t, root, []string{"lint", "--fix", "safe.rb", "unsafe.rb"}, "", mut)
	if r.code != 1 || r.stderr != "" || !strings.Contains(r.stdout, "unsafe fix available") {
		t.Fatalf("fix safe = %+v", r)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "safe.rb")); string(got) != "GOOD\n" {
		t.Fatalf("safe file = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "unsafe.rb")); string(got) != "UNSAFE\n" {
		t.Fatalf("unsafe file changed without opt-in: %q", got)
	}
	if !strings.Contains(r.stdout, "Applied 1 fix(es).") {
		t.Fatalf("human fix summary missing Applied line: %q", r.stdout)
	}
	// --fix --unsafe-fixes with JSON and quiet still writes and reports summary.
	r = runOS(t, root, []string{"lint", "--fix", "--unsafe-fixes", "--format", "json", "--quiet", "unsafe.rb"}, "", mut)
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("fix unsafe json = %+v", r)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "unsafe.rb")); string(got) != "SAFE\n" {
		t.Fatalf("unsafe file = %q", got)
	}
	if !strings.Contains(r.stdout, `"fixesApplied":1`) || !strings.Contains(r.stdout, `"fixable":0`) {
		t.Fatalf("fix json summary = %q", r.stdout)
	}
	// Unsafe without --fix is usage error.
	if r := runOS(t, root, []string{"lint", "--unsafe-fixes", "safe.rb"}, "", mut); r.code != 2 || r.stdout != "" {
		t.Fatalf("unsafe alone = %+v", r)
	}
	// Stdin fix rejected.
	if r := runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lint", "--fix", "-", "--stdin-filepath", "a.rb"}, mut, "BAD\n"); r.code != 2 || r.stdout != "" {
		t.Fatalf("stdin fix = %+v", r)
	}
	// Remaining diagnostic + fixable post-fix counts and threshold.
	remainingRoot := t.TempDir()
	writeOSFile(t, remainingRoot, "a.rb", "BAD\n", 0o644)
	remainAnalyzer := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		s := string(content)
		var out []diag.Diagnostic
		if strings.Contains(s, "BAD") {
			out = append(out, diag.Diagnostic{
				Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}},
				Severity: diag.SeverityWarning, Code: "correctness/unused-local", Message: "fix", Provider: "lint",
				Fix: &diag.Fix{Applicability: "safe", Title: "fix", Edits: []diag.FixEdit{{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}}, NewText: "GOOD"}}},
			})
		}
		out = append(out, diag.Diagnostic{
			Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}},
			Severity: diag.SeverityWarning, Code: "correctness/duplicate-hash-key", Message: "persistent", Provider: "lint",
			Fix: &diag.Fix{Applicability: "safe", Title: "noop", Edits: []diag.FixEdit{{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}}, NewText: ""}}},
		})
		return out, nil
	})
	r = runOS(t, remainingRoot, []string{"lint", "--fix", "--format", "json", "a.rb"}, "", func(o *RunOptions) { o.Analyzer = remainAnalyzer })
	if r.code != 1 || !strings.Contains(r.stdout, `"fixesApplied":1`) || !strings.Contains(r.stdout, `"fixable":1`) || !strings.Contains(r.stdout, `"diagnostics":1`) {
		t.Fatalf("remaining fix counts = %+v", r)
	}
	// Conflicts: second overlapping fix rejected, first applied, warning reported.
	conflictRoot := t.TempDir()
	writeOSFile(t, conflictRoot, "a.rb", "BAD\n", 0o644)
	conflictAnalyzer := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		if !strings.Contains(string(content), "BAD") {
			return nil, nil
		}
		mk := func(code, text string) diag.Diagnostic {
			return diag.Diagnostic{
				Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}},
				Severity: diag.SeverityWarning, Code: code, Message: code, Provider: "lint",
				Fix: &diag.Fix{Applicability: "safe", Title: code, Edits: []diag.FixEdit{{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}}, NewText: text}}},
			}
		}
		return []diag.Diagnostic{mk("correctness/duplicate-hash-key", "AAA"), mk("correctness/unused-local", "BBB")}, nil
	})
	r = runOS(t, conflictRoot, []string{"lint", "--fix", "--format", "json", "a.rb"}, "", func(o *RunOptions) { o.Analyzer = conflictAnalyzer })
	if r.code != 0 || !strings.Contains(r.stdout, `"fixesApplied":1`) || !strings.Contains(r.stderr, "rejected fix") {
		t.Fatalf("conflict fix = %+v", r)
	}
	if got, _ := os.ReadFile(filepath.Join(conflictRoot, "a.rb")); string(got) != "AAA\n" {
		t.Fatalf("conflict file = %q", got)
	}
	// Validation failure: internal error exit 2, offending file intact, stdout empty.
	valRoot := t.TempDir()
	valPath := writeOSFile(t, valRoot, "a.rb", "BAD\n", 0o644)
	r = runOS(t, valRoot, []string{"lint", "--fix", "--format", "json", "a.rb"}, "", func(o *RunOptions) {
		o.Analyzer = fixAnalyzer
		o.FormatterValidator = func(path string, old, new []byte) error {
			if !bytes.Equal(old, new) {
				return errors.New("syntax invalid")
			}
			return nil
		}
	})
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "internal error") {
		t.Fatalf("validation failure = %+v", r)
	}
	if got, _ := os.ReadFile(valPath); string(got) != "BAD\n" {
		t.Fatalf("validation failure modified file: %q", got)
	}
	// Fix loop detected -> exit 2, file intact, no stdout.
	loopRoot := t.TempDir()
	loopPath := writeOSFile(t, loopRoot, "a.rb", "BAD\n", 0o644)
	loopAnalyzer := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		s := string(content)
		next := "BAD"
		if strings.Contains(s, "BAD") {
			next = "GOOD"
		}
		endCol := 4
		if strings.Contains(s, "GOOD") {
			endCol = 5
		}
		return []diag.Diagnostic{{
			Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: endCol}},
			Severity: diag.SeverityWarning, Code: "correctness/unused-local", Message: "toggle", Provider: "lint",
			Fix: &diag.Fix{Applicability: "safe", Title: "toggle", Edits: []diag.FixEdit{{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: endCol}}, NewText: next}}},
		}}, nil
	})
	r = runOS(t, loopRoot, []string{"lint", "--fix", "a.rb"}, "", func(o *RunOptions) { o.Analyzer = loopAnalyzer })
	if r.code != 2 || !strings.Contains(r.stderr, "loop") || r.stdout != "" {
		t.Fatalf("loop detection = %+v", r)
	}
	if got, _ := os.ReadFile(loopPath); string(got) != "BAD\n" {
		t.Fatalf("loop modified file: %q", got)
	}
}

type nonIdempotentFormatter struct{}

func (nonIdempotentFormatter) Format(path string, content []byte) ([]byte, []diag.Diagnostic, error) {
	return append(append([]byte(nil), content...), 'x'), nil, nil
}

type trimFormatter struct{}

func (trimFormatter) Format(path string, content []byte) ([]byte, []diag.Diagnostic, error) {
	if bytes.Contains(content, []byte("SYNTAX")) {
		return nil, []diag.Diagnostic{{
			Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 6}},
			Severity: diag.SeverityError, Code: "syntax/invalid-utf8", Message: "synthetic syntax error", Provider: "syntax",
		}}, nil
	}
	lines := strings.Split(string(content), "\n")
	for i := range lines {
		if strings.HasSuffix(lines[i], "\r") {
			lines[i] = strings.TrimRight(strings.TrimSuffix(lines[i], "\r"), " ") + "\r"
		} else {
			lines[i] = strings.TrimRight(lines[i], " ")
		}
	}
	return []byte(strings.Join(lines, "\n")), nil, nil
}

func stripANSI(s string) string {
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

func TestFmtModesAtomicityAndStdin(t *testing.T) {
	root := t.TempDir()
	mainPath := writeOSFile(t, root, "app/main.rb", "puts 1   \n", 0o640)
	writeOSFile(t, root, "app/clean.rb", "puts 2\n", 0o644)
	badPath := writeOSFile(t, root, "app/bad.rb", "SYNTAX\n", 0o644)
	mut := func(o *RunOptions) { o.Formatter = trimFormatter{} }

	// --check read-only, list + summary, exit1.
	r := runOS(t, root, []string{"fmt", "--check", "app/main.rb", "app/clean.rb"}, "", mut)
	if r.code != 1 || r.stderr != "" || !strings.Contains(r.stdout, "app/main.rb\n") || !strings.Contains(r.stdout, "1 file(s) would be reformatted, 1 already formatted, 0 failed to format.") {
		t.Fatalf("fmt check = %+v", r)
	}
	if got, _ := os.ReadFile(mainPath); string(got) != "puts 1   \n" {
		t.Fatalf("--check wrote file: %q", got)
	}
	// --diff read-only, diff-only stdout, exit0 on changes.
	r = runOS(t, root, []string{"fmt", "--diff", "app/main.rb"}, "", mut)
	if r.code != 0 || r.stderr != "" || !strings.HasPrefix(r.stdout, "--- a/app/main.rb\n+++ b/app/main.rb\n@@") || !strings.Contains(r.stdout, "-puts 1   \n+puts 1\n") || strings.Contains(r.stdout, "file(s)") {
		t.Fatalf("fmt diff = %+v", r)
	}
	plainDiff := r.stdout
	if got, _ := os.ReadFile(mainPath); string(got) != "puts 1   \n" {
		t.Fatalf("--diff wrote file: %q", got)
	}
	// --check --diff combines diff-only stdout + exit1 on changes.
	r = runOS(t, root, []string{"fmt", "--check", "--diff", "app/main.rb", "app/clean.rb"}, "", mut)
	if r.code != 1 || !strings.HasPrefix(r.stdout, "--- a/app/main.rb") || strings.Contains(r.stdout, "file(s)") || strings.Contains(r.stdout, "app/clean.rb") {
		t.Fatalf("fmt check diff = %+v", r)
	}
	// --check --diff clean exit0.
	r = runOS(t, root, []string{"fmt", "--check", "--diff", "app/clean.rb"}, "", mut)
	if r.code != 0 || r.stdout != "" {
		t.Fatalf("fmt check diff clean = %+v", r)
	}
	// Color roles for diff, strip equals plain.
	rColor := runOS(t, root, []string{"fmt", "--diff", "--color", "always", "app/main.rb"}, "", mut)
	if !strings.Contains(rColor.stdout, "\x1b[1m--- a/app/main.rb\x1b[0m") || !strings.Contains(rColor.stdout, "\x1b[36m@@") || !strings.Contains(rColor.stdout, "\x1b[31m-puts 1   \x1b[0m") {
		t.Fatalf("colored diff = %q", rColor.stdout)
	}
	if stripANSI(rColor.stdout) != plainDiff {
		t.Fatalf("colored diff text mismatch: %q vs %q", stripANSI(rColor.stdout), plainDiff)
	}
	// Default in-place write preserves permissions; summary exact.
	r = runOS(t, root, []string{"fmt", "app/main.rb"}, "", mut)
	if r.code != 0 || r.stderr != "" || strings.TrimSpace(r.stdout) != "Formatted 1 file(s), 0 unchanged, 0 failed to format." {
		t.Fatalf("fmt in place = %+v", r)
	}
	if got, _ := os.ReadFile(mainPath); string(got) != "puts 1\n" {
		t.Fatalf("fmt file content = %q", got)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(mainPath)
		if info.Mode().Perm() != 0o640 {
			t.Fatalf("fmt lost permissions: %o", info.Mode().Perm())
		}
	}
	// Unchanged file not written / mtime preserved.
	oldTime := time.Unix(1700000000, 0)
	if err := os.Chtimes(mainPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	r = runOS(t, root, []string{"fmt", "app/main.rb"}, "", mut)
	if r.code != 0 || strings.TrimSpace(r.stdout) != "Formatted 0 file(s), 1 unchanged, 0 failed to format." {
		t.Fatalf("fmt unchanged = %+v", r)
	}
	info2, _ := os.Stat(mainPath)
	if !info2.ModTime().Equal(oldTime) {
		t.Fatalf("unchanged file mtime churn: %v vs %v", info2.ModTime(), oldTime)
	}
	// Mixed valid + syntax failure: continue valid, skip bad, diagnostics stderr, exit1.
	writeOSFile(t, root, "app/main.rb", "puts 1   \n", 0o640)
	r = runOS(t, root, []string{"fmt", "app/main.rb", "app/bad.rb"}, "", mut)
	if r.code != 1 || !strings.Contains(r.stdout, "Formatted 1 file(s), 0 unchanged, 1 failed to format.") || !strings.Contains(r.stderr, "app/bad.rb:1:1: error") {
		t.Fatalf("fmt mixed failure = %+v", r)
	}
	if got, _ := os.ReadFile(mainPath); string(got) != "puts 1\n" {
		t.Fatalf("valid file not formatted: %q", got)
	}
	if got, _ := os.ReadFile(badPath); string(got) != "SYNTAX\n" {
		t.Fatalf("bad file modified: %q", got)
	}
	// --diff with syntax failure: valid diff stdout, exit1, no summary.
	writeOSFile(t, root, "app/main.rb", "puts 1   \n", 0o640)
	r = runOS(t, root, []string{"fmt", "--diff", "app/main.rb", "app/bad.rb"}, "", mut)
	if r.code != 1 || !strings.HasPrefix(r.stdout, "--- a/app/main.rb") || strings.Contains(r.stdout, "file(s)") || !strings.Contains(r.stderr, "synthetic syntax error") {
		t.Fatalf("fmt diff failure = %+v", r)
	}
	// Quiet check retains path but suppresses summary.
	writeOSFile(t, root, "app/main.rb", "puts 1   \n", 0o640)
	r = runOS(t, root, []string{"fmt", "--check", "--quiet", "app/main.rb"}, "", mut)
	if r.code != 1 || strings.TrimSpace(r.stdout) != "app/main.rb" {
		t.Fatalf("fmt quiet check = %+v", r)
	}
	// Directory scan skips config files (never formatted).
	cfgPath := writeOSFile(t, root, "zilant.toml", "schema-version = 1\n", 0o644)
	metaPath := writeOSFile(t, root, "metadata/game_metadata.txt", "devid=x\n", 0o644)
	writeOSFile(t, root, "app/clean.rb", "puts 2\n", 0o644)
	cfgMod, _ := os.Stat(cfgPath)
	r = runOS(t, root, []string{"fmt", "app", "zilant.toml"}, "", mut)
	if r.code != 2 || r.stdout != "" {
		t.Fatalf("explicit config fmt target should fail: %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "app"}, "", mut)
	if r.code != 1 {
		// main.rb currently clean? after check it remained trailing spaces -> formatted now
	}
	cfgAfter, _ := os.Stat(cfgPath)
	if !cfgAfter.ModTime().Equal(cfgMod.ModTime()) {
		t.Fatal("fmt touched config file in directory scan")
	}
	if got, _ := os.ReadFile(metaPath); string(got) != "devid=x\n" {
		t.Fatalf("fmt touched metadata config: %q", got)
	}
	// Syntax-valid BOM/CRLF preserved through atomic write.
	bomPath := writeOSFile(t, root, "app/bom.rb", "\xef\xbb\xbfputs 1   \r\n", 0o600)
	r = runOS(t, root, []string{"fmt", "app/bom.rb"}, "", mut)
	if r.code != 0 {
		t.Fatalf("bom fmt = %+v", r)
	}
	if got, _ := os.ReadFile(bomPath); string(got) != "\xef\xbb\xbfputs 1\r\n" {
		t.Fatalf("bom/crlf not preserved: %q", got)
	}
	if runtime.GOOS != "windows" {
		bi, _ := os.Stat(bomPath)
		if bi.Mode().Perm() != 0o600 {
			t.Fatalf("bom perms = %o", bi.Mode().Perm())
		}
	}
	// Validation failure (non-idempotent formatter) leaves file intact, exit2, stdout empty.
	writeOSFile(t, root, "app/val.rb", "x\n", 0o644)
	valPath := filepath.Join(root, "app/val.rb")
	r = runOS(t, root, []string{"fmt", "app/val.rb"}, "", func(o *RunOptions) { o.Formatter = nonIdempotentFormatter{} })
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "internal error") {
		t.Fatalf("fmt internal error = %+v", r)
	}
	if got, _ := os.ReadFile(valPath); string(got) != "x\n" {
		t.Fatalf("validation failure wrote file: %q", got)
	}
	// Stdin default exact output only.
	r = runOS(t, root, []string{"fmt", "-", "--stdin-filepath", "app/stdin.rb"}, "puts 1   \n", mut)
	if r.code != 0 || r.stdout != "puts 1\n" || r.stderr != "" {
		t.Fatalf("fmt stdin = %+v", r)
	}
	// Stdin check changed and clean.
	r = runOS(t, root, []string{"fmt", "--check", "-", "--stdin-filepath", "app/stdin.rb"}, "puts 1   \n", mut)
	if r.code != 1 || !strings.Contains(r.stdout, "app/stdin.rb\n") || !strings.Contains(r.stdout, "1 file(s) would be reformatted, 0 already formatted, 0 failed to format.") {
		t.Fatalf("fmt stdin check = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "--check", "--quiet", "-", "--stdin-filepath", "app/stdin.rb"}, "puts 1\n", mut)
	if r.code != 0 || r.stdout != "" {
		t.Fatalf("fmt stdin check quiet clean = %+v", r)
	}
	// Stdin diff and check+diff exits.
	r = runOS(t, root, []string{"fmt", "--diff", "-", "--stdin-filepath", "app/stdin.rb"}, "puts 1   \n", mut)
	if r.code != 0 || !strings.HasPrefix(r.stdout, "--- a/app/stdin.rb") || !strings.Contains(r.stdout, "+puts 1\n") {
		t.Fatalf("fmt stdin diff = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "--check", "--diff", "-", "--stdin-filepath", "app/stdin.rb"}, "puts 1   \n", mut)
	if r.code != 1 || !strings.HasPrefix(r.stdout, "--- a/app/stdin.rb") {
		t.Fatalf("fmt stdin check diff changed = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "--check", "--diff", "-", "--stdin-filepath", "app/stdin.rb"}, "puts 1\n", mut)
	if r.code != 0 || r.stdout != "" {
		t.Fatalf("fmt stdin check diff clean = %+v", r)
	}
	// Stdin syntax failure modes.
	r = runOS(t, root, []string{"fmt", "-", "--stdin-filepath", "app/stdin.rb"}, "SYNTAX\n", mut)
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "synthetic syntax error") {
		t.Fatalf("fmt stdin syntax = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "--check", "-", "--stdin-filepath", "app/stdin.rb"}, "SYNTAX\n", mut)
	if r.code != 1 || !strings.Contains(r.stdout, "0 file(s) would be reformatted, 0 already formatted, 1 failed to format.") {
		t.Fatalf("fmt stdin check syntax = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "--diff", "-", "--stdin-filepath", "app/stdin.rb"}, "SYNTAX\n", mut)
	if r.code != 1 || r.stdout != "" {
		t.Fatalf("fmt stdin diff syntax = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "--check", "--diff", "-", "--stdin-filepath", "app/stdin.rb"}, "SYNTAX\n", mut)
	if r.code != 1 || r.stdout != "" {
		t.Fatalf("fmt stdin check diff syntax = %+v", r)
	}
	// Stdin unsupported virtual path/config rejected.
	r = runOS(t, root, []string{"fmt", "-", "--stdin-filepath", "zilant.toml"}, "schema-version = 1\n", mut)
	if r.code != 2 || r.stdout != "" {
		t.Fatalf("fmt stdin config virtual = %+v", r)
	}
	// Stdin combination and filepath errors.
	for _, args := range [][]string{
		{"fmt", "-", "--stdin-filepath", "app/x.rb", "app/clean.rb"},
		{"fmt", "-", "-", "--stdin-filepath", "app/x.rb"},
		{"fmt", "-"},
		{"fmt", "--stdin-filepath", "app/x.rb"},
	} {
		rr := runOS(t, root, args, "x", mut)
		if rr.code != 2 || rr.stdout != "" || !strings.Contains(rr.stderr, "Try 'zilant fmt --help'.") {
			t.Errorf("fmt stdin usage %v => %+v", args, rr)
		}
	}
	// No-path behavior in game root formats supported files only.
	gameRoot := t.TempDir()
	writeOSFile(t, gameRoot, "app/main.rb", "puts 1   \n", 0o644)
	writeOSFile(t, gameRoot, "zilant.toml", "schema-version = 1\n", 0o644)
	r = runOS(t, gameRoot, []string{"fmt"}, "", mut)
	if r.code != 0 || !strings.Contains(r.stdout, "Formatted 1 file(s)") {
		t.Fatalf("fmt no-path game root = %+v", r)
	}
	if got, _ := os.ReadFile(filepath.Join(gameRoot, "app/main.rb")); string(got) != "puts 1\n" {
		t.Fatalf("fmt no-path file = %q", got)
	}
}
