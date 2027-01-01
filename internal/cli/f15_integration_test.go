package cli

import (
	"strings"
	"testing"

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
