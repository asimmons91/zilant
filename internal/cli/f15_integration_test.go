package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

func f15GameSetup(typeDiag string) func(*workspace.MapFS) {
	return func(f *workspace.MapFS) {
		f.AddFile("/ws/zilant.toml", "schema-version = 1\n[rbs]\ntype-diagnostics = \""+typeDiag+"\"\n")
		f.AddFile("/ws/mygame/app/main.rb", `class Calc
  # @rbs () -> void
  def run
    takes_integer("oops")
  end

  def takes_integer(x)
    x
  end
end
`)
		f.AddFile("/ws/sig/app.rbs", `class Calc
  def takes_integer: (Integer) -> Integer
end
`)
	}
}

func TestF15LintTypeDiagnosticsSeverityFiltersAndOff(t *testing.T) {
	r := runMap(t, []string{"lint", "mygame/app/main.rb"}, f15GameSetup("warning"), nil)
	if r.code != 1 || !strings.Contains(r.stdout, "warning [types/argument-type-mismatch]") || !strings.Contains(r.stdout, "expected Integer, got String") {
		t.Fatalf("type lint = %+v", r)
	}
	// Provider filter excludes/includes.
	r = runMap(t, []string{"lint", "--provider", "types", "mygame/app/main.rb"}, f15GameSetup("warning"), nil)
	if r.code != 1 || !strings.Contains(r.stdout, "types/argument-type-mismatch") {
		t.Fatalf("provider types filter = %+v", r)
	}
	r = runMap(t, []string{"lint", "--provider", "rbs", "mygame/app/main.rb"}, f15GameSetup("warning"), nil)
	if strings.Contains(r.stdout, "types/argument-type-mismatch") {
		t.Fatalf("provider rbs filter leaked types: %+v", r)
	}
	// Rule/exclude filters and fail-on.
	r = runMap(t, []string{"lint", "--fail-on", "error", "mygame/app/main.rb"}, f15GameSetup("warning"), nil)
	if r.code != 0 || !strings.Contains(r.stdout, "types/argument-type-mismatch") {
		t.Fatalf("fail-on error warning = %+v", r)
	}
	r = runMap(t, []string{"lint", "--exclude-rule", "types/argument-type-mismatch", "mygame/app/main.rb"}, f15GameSetup("warning"), nil)
	if strings.Contains(r.stdout, "types/argument-type-mismatch") {
		t.Fatalf("exclude rule failed: %+v", r)
	}
	// Default/off suppresses types but still parses/checks syntax.
	r = runMap(t, []string{"lint", "mygame/app/main.rb"}, f15GameSetup("off"), nil)
	if r.code != 0 || strings.Contains(r.stdout, "types/argument-type-mismatch") || !strings.Contains(r.stdout, "no problems found") {
		t.Fatalf("type diagnostics off = %+v", r)
	}
	// JSON and SARIF shape preserve providers.
	r = runMap(t, []string{"lint", "--format", "json", "mygame/app/main.rb"}, f15GameSetup("error"), nil)
	if r.code != 1 || !strings.Contains(r.stdout, `"provider":"types"`) || !strings.Contains(r.stdout, `"schemaVersion":1`) || !strings.Contains(r.stdout, `"types/argument-type-mismatch"`) {
		t.Fatalf("json type diag = %+v", r)
	}
	r = runMap(t, []string{"lint", "--format", "sarif", "mygame/app/main.rb"}, f15GameSetup("error"), nil)
	if r.code != 1 || !strings.Contains(r.stdout, `"types/argument-type-mismatch"`) || !strings.Contains(r.stdout, `"provider":"types"`) {
		t.Fatalf("sarif type diag = %+v", r)
	}
}

func TestF15LintRBSAndInlineDiagnosticsAlways(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/main.rb", "x = 1\n")
		f.AddFile("/ws/sig/bad.rbs", "class Foo\n  def x: (:\nend\n")
		f.AddFile("/ws/app/bad_inline.rb", "class BadInline\n  # @rbs (malformed\n  def x\n  end\nend\n")
	}
	r := runMap(t, []string{"lint", "sig/bad.rbs"}, setup, nil)
	if r.code != 1 || !strings.Contains(r.stdout, "provider rbs") && !strings.Contains(r.stdout, "[rbs/") {
		t.Fatalf("rbs target lint = %+v", r)
	}
	r = runMap(t, []string{"lint", "app/bad_inline.rb"}, setup, nil)
	if r.code != 1 || !strings.Contains(r.stdout, "[rbs/invalid-inline-annotation]") {
		t.Fatalf("inline rbs lint = %+v", r)
	}
	// Provider rbs filter works; unknown provider rejected.
	r = runMap(t, []string{"lint", "--provider", "rbs", "sig/bad.rbs"}, setup, nil)
	if r.code != 1 || !strings.Contains(r.stdout, "[rbs/") {
		t.Fatalf("rbs provider filter = %+v", r)
	}
	r = runMap(t, []string{"lint", "--provider", "bogus", "app/main.rb"}, setup, nil)
	if r.code != 2 || !strings.Contains(r.stderr, "unknown provider") {
		t.Fatalf("unknown provider = %+v", r)
	}
}

func TestF15FmtRBSAndMalformedInlineRuby(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/sig/good.rbs", "\ufeffclass Good\r\n  def value: () -> Integer\r\nend\r\n")
		f.AddFile("/ws/sig/bad.rbs", "class Bad\n  def value: (:\nend\n")
		f.AddFile("/ws/app/inline_bad.rb", "class InlineBad\n  # @rbs (malformed\n  def x\n  end\nend\n")
	}
	r := runMap(t, []string{"fmt", "--check", "sig/good.rbs"}, setup, nil)
	if r.code != 0 || strings.Contains(r.stdout, "sig/good.rbs") {
		t.Fatalf("fmt good rbs check = %+v", r)
	}
	r = runMap(t, []string{"fmt", "sig/bad.rbs"}, setup, nil)
	if r.code != 1 || r.stderr == "" || (!strings.Contains(r.stderr, "[rbs/") && !strings.Contains(r.stderr, "unexpected-token")) {
		t.Fatalf("fmt bad rbs = %+v", r)
	}
	r = runMap(t, []string{"fmt", "app/inline_bad.rb"}, setup, nil)
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("fmt ruby malformed inline should not refuse = %+v", r)
	}
	r = runMap(t, []string{"fmt", "--diff", "sig/bad.rbs"}, setup, nil)
	if r.code != 1 || strings.Contains(r.stdout, "---") {
		t.Fatalf("fmt bad rbs diff = %+v", r)
	}
}

func TestF15LintConfiguredRBSPathsAndStdin(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/zilant.toml", "schema-version = 1\n[rbs]\ntype-diagnostics = \"error\"\npaths = [\"types/**/*.rbs\"]\n")
		f.AddFile("/ws/mygame/app/main.rb", `class Calc
  def run
    takes_integer("oops")
  end
end
`)
		f.AddFile("/ws/types/calc.rbs", `class Calc
  def takes_integer: (Integer) -> Integer
end
`)
	}
	r := runMap(t, []string{"lint", "mygame/app/main.rb"}, setup, nil)
	if r.code != 1 || !strings.Contains(r.stdout, "types/argument-type-mismatch") {
		t.Fatalf("configured rbs paths not loaded: %+v", r)
	}
	fsys := workspace.NewMapFS()
	fsys.AddDir("/ws")
	setup(fsys)
	stdin := "class Calc\n  def run\n    takes_integer(\"stdin-bad\")\n  end\nend\n"
	r = runMapWith(t, fsys, []string{"lint", "--format", "json", "-", "--stdin-filepath", "mygame/app/main.rb"}, nil, stdin)
	if r.code != 1 || !strings.Contains(r.stdout, `"types/argument-type-mismatch"`) || !strings.Contains(r.stdout, `"mygame/app/main.rb"`) {
		t.Fatalf("stdin type diagnostics = %+v", r)
	}
}

func TestF15LintFixPreservesScopeDiagnosticsAndAbsolutePaths(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/zilant.toml", "schema-version = 1\n[rbs]\ntype-diagnostics = \"error\"\npaths = [\"/ws/types/**/*.rbs\"]\n")
		f.AddFile("/ws/mygame/app/main.rb", `class Calc
  def run
    takes_integer("oops")
  end
end
`)
		f.AddFile("/ws/types/calc.rbs", `class Calc
  def takes_integer: (Integer) -> Integer
end
`)
		f.AddFile("/ws/sig/other.rbs", "class Other\n  def x: (:\nend\n")
	}
	type jsonDiag struct {
		Path     string `json:"path"`
		Code     string `json:"code"`
		Provider string `json:"provider"`
	}
	decode := func(t *testing.T, raw string) ([]jsonDiag, int) {
		t.Helper()
		var doc struct {
			Diagnostics []jsonDiag `json:"diagnostics"`
			Summary     struct {
				Files int `json:"files"`
			} `json:"summary"`
		}
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatalf("decode json %q: %v", raw, err)
		}
		return doc.Diagnostics, doc.Summary.Files
	}
	check := func(t *testing.T, args []string) {
		t.Helper()
		r := runMap(t, args, setup, nil)
		if r.code != 1 {
			t.Fatalf("args %v code=%d stdout=%s stderr=%s", args, r.code, r.stdout, r.stderr)
		}
		diags, files := decode(t, r.stdout)
		if files != 1 {
			t.Fatalf("args %v summary files=%d", args, files)
		}
		hasType, hasRBS := false, false
		for _, d := range diags {
			if d.Code == "types/argument-type-mismatch" && d.Path == "mygame/app/main.rb" && d.Provider == "types" {
				hasType = true
			}
			if d.Provider == "rbs" && d.Path == "sig/other.rbs" {
				hasRBS = true
			}
			if d.Provider == "rbs" && d.Path == "mygame/app/main.rb" {
				t.Fatalf("args %v misattributed scope rbs diagnostic: %+v", args, d)
			}
		}
		if !hasType {
			t.Fatalf("args %v missing type diagnostic via absolute rbs path config: %+v", args, diags)
		}
		if !hasRBS {
			t.Fatalf("args %v dropped malformed-rbs scope diagnostics: %+v", args, diags)
		}
	}
	check(t, []string{"lint", "--format", "json", "mygame/app/main.rb"})
	check(t, []string{"lint", "--fix", "--format", "json", "mygame/app/main.rb"})
}

type cancelingFormatter struct{}

func (cancelingFormatter) Format(path string, content []byte) ([]byte, []diag.Diagnostic, error) {
	return nil, nil, context.Canceled
}

func TestF15FmtStdinCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/ws")
	r := runMapWith(t, fsys, []string{"fmt", "-", "--stdin-filepath", "app/x.rb"}, func(o *RunOptions) {
		o.Context = ctx
		o.CancelExit = 143
		o.Formatter = cancelingFormatter{}
	}, "puts 1\n")
	if r.code != 143 || r.stdout != "" || !strings.Contains(r.stderr, "canceled") {
		t.Fatalf("fmt stdin cancellation = %+v", r)
	}
}

func TestF15LintMultipleExplicitRBSTargetsShareEnvironment(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/zilant.toml", "schema-version = 1\n[rbs]\ntype-diagnostics = \"error\"\n")
		f.AddFile("/ws/app/main.rb", "puts 1\n")
		f.AddFile("/ws/a.rbs", "class A\n  def make: () -> B\nend\n")
		f.AddFile("/ws/b.rbs", "class B\nend\n")
	}
	r := runMap(t, []string{"lint", "--format", "json", "a.rbs", "b.rbs"}, setup, nil)
	if r.code != 0 || strings.Contains(r.stdout, "rbs/unknown-name") || !strings.Contains(r.stdout, `"diagnostics":[]`) {
		t.Fatalf("multi explicit rbs targets shared environment = %+v", r)
	}
}

func TestF15LintPrecollectionIgnoresNonRubyTargets(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/zilant.toml", "# @rbs (malformed\nschema-version = 1\n[rbs]\ntype-diagnostics = \"error\"\n")
		f.AddFile("/ws/mygame/app/main.rb", "puts 1\n")
		f.AddFile("/ws/shader.hlsl", "// @rbs (malformed\nfloat4 main() : SV_Target { return 0; }\n")
	}
	r := runMap(t, []string{"lint", "--format", "json", "mygame/app/main.rb", "zilant.toml", "shader.hlsl"}, setup, nil)
	if r.code != 0 || !strings.Contains(r.stdout, `"diagnostics":[]`) || strings.Contains(r.stdout, "invalid-inline-annotation") {
		t.Fatalf("non-Ruby explicit targets parsed as Ruby = %+v", r)
	}
}

type cancelErrorReader struct {
	cancel context.CancelFunc
}

func (r cancelErrorReader) Read([]byte) (int, error) {
	if r.cancel != nil {
		r.cancel()
	}
	return 0, context.Canceled
}

func TestF15LintStdinCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fsys := workspace.NewMapFS()
	fsys.AddDir("/ws")
	var out, errBuf bytes.Buffer
	code := Run(RunOptions{
		Args: []string{"lint", "-", "--stdin-filepath", "app/main.rb"}, Stdin: cancelErrorReader{cancel: cancel},
		Stdout: &out, Stderr: &errBuf, FS: fsys, Env: map[string]string{}, CWD: "/ws", Platform: "linux",
		Capabilities: TerminalCapabilities{}, Context: ctx, CancelExit: 143,
	})
	if code != 143 || out.Len() != 0 || !strings.Contains(errBuf.String(), "canceled") {
		t.Fatalf("lint stdin cancellation = code=%d stdout=%q stderr=%q", code, out.String(), errBuf.String())
	}
}

func TestF15LintScopeLimitDiagnosticOncePerScope(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/ws/zilant.toml", "schema-version = 1\n[rbs]\ntype-diagnostics = \"error\"\n")
		f.AddFile("/ws/app/main.rb", "puts 1\n")
		f.AddFile("/ws/app/other.rb", "puts 2\n")
		var sb strings.Builder
		for i := 0; i < 66; i++ {
			fmt.Fprintf(&sb, "%sclass C%d\n", strings.Repeat("  ", i), i)
		}
		for i := 65; i >= 0; i-- {
			fmt.Fprintf(&sb, "%send\n", strings.Repeat("  ", i))
		}
		f.AddFile("/ws/sig/deep.rbs", sb.String())
	}
	r := runMap(t, []string{"lint", "--format", "json", "app/main.rb", "app/other.rb"}, setup, nil)
	if r.code != 1 {
		t.Fatalf("limited scope lint code=%d stdout=%s stderr=%s", r.code, r.stdout, r.stderr)
	}
	var doc struct {
		Diagnostics []struct {
			Path     string `json:"path"`
			Code     string `json:"code"`
			Provider string `json:"provider"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatalf("decode json %q: %v", r.stdout, err)
	}
	count := 0
	for _, d := range doc.Diagnostics {
		if d.Code == "rbs/limit-exceeded" {
			count++
			if d.Provider != "rbs" || d.Path == "" {
				t.Fatalf("unexpected limit diagnostic: %+v", d)
			}
		}
	}
	if count != 1 {
		t.Fatalf("scope limit diagnostic count=%d diagnostics=%+v", count, doc.Diagnostics)
	}
}

type cancelOnScopeReadFS struct {
	workspace.FileSystem
	cancel       context.CancelFunc
	cancelSuffix string
	canceled     bool
	afterCancel  []string
}

func (f *cancelOnScopeReadFS) ReadFile(name string) ([]byte, error) {
	if f.canceled {
		f.afterCancel = append(f.afterCancel, name)
	}
	b, err := f.FileSystem.ReadFile(name)
	if !f.canceled && strings.HasSuffix(name, f.cancelSuffix) {
		f.canceled = true
		f.cancel()
	}
	return b, err
}

func TestF15ScopeEnvironmentBuildHonorsCancellationInFileLoop(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/zilant.toml", "schema-version = 1\n[rbs]\ntype-diagnostics = \"error\"\n")
	fsys.AddFile("/ws/app/main.rb", "puts 1\n")
	fsys.AddFile("/ws/app/a.rb", "puts 2\n")
	fsys.AddFile("/ws/app/b.rb", "puts 3\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wrapped := &cancelOnScopeReadFS{FileSystem: fsys, cancel: cancel, cancelSuffix: "/app/a.rb"}
	var out, errBuf bytes.Buffer
	code := Run(RunOptions{
		Args: []string{"lint", "--format", "json", "app/main.rb"}, Stdin: strings.NewReader(""),
		Stdout: &out, Stderr: &errBuf, FS: wrapped, Env: map[string]string{}, CWD: "/ws", Platform: "linux",
		Capabilities: TerminalCapabilities{}, Context: ctx, CancelExit: 143,
	})
	if code != 143 || !strings.Contains(errBuf.String(), "canceled") {
		t.Fatalf("scope env cancellation code=%d stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
	if len(wrapped.afterCancel) != 0 {
		t.Fatalf("scope environment kept reading after cancellation: %v", wrapped.afterCancel)
	}
}
