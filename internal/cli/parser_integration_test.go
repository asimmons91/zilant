package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultLintSyntaxDiagnosticsFiltersAndProfiles(t *testing.T) {
	root := t.TempDir()
	writeOSFile(t, root, "app/main.rb", "puts 1\n", 0o644)
	writeOSFile(t, root, "app/bad.rb", "x = { key: }\n", 0o644)
	writeOSFile(t, root, "app/recovery.rb", "x = 1 )\n", 0o644)
	writeOSFile(t, root, "app/warn.rb", "# encoding: Shift_JIS\nputs 1\n", 0o644)

	// Clean valid file: exit 0, unchanged report.
	r := runOS(t, root, []string{"lint", "app/main.rb"}, "", nil)
	if r.code != 0 || r.stderr != "" || !strings.Contains(r.stdout, "no problems found") {
		t.Fatalf("clean lint = %+v", r)
	}
	// Fallback (no target) suppresses targeted classification but still reports structural error.
	r = runOS(t, root, []string{"lint", "--format", "json", "app/bad.rb"}, "", nil)
	if r.code != 1 || r.stderr != "" {
		t.Fatalf("fallback lint = %+v", r)
	}
	if strings.Contains(r.stdout, "mruby/unsupported-syntax") || !strings.Contains(r.stdout, `"code":"syntax/expected-token"`) || !strings.Contains(r.stdout, `"provider":"syntax"`) {
		t.Fatalf("fallback lint output = %s", r.stdout)
	}
	// Exact profile enables targeted unsupported-syntax diagnostic and provider metadata.
	r = runOS(t, root, []string{"lint", "--engine-version", "7.25", "--format", "json", "app/bad.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, `"code":"mruby/unsupported-syntax"`) || strings.Contains(r.stdout, "syntax/expected-token") {
		t.Fatalf("exact unsupported lint = %+v %s", r, r.stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	// SARIF carries syntax provider rule metadata for both codes.
	r = runOS(t, root, []string{"lint", "--engine-version", "7.25", "--format", "sarif", "app/bad.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, `"ruleId":"mruby/unsupported-syntax"`) || !strings.Contains(r.stdout, `"provider":"syntax"`) || !strings.Contains(r.stdout, `"rules":[`) {
		t.Fatalf("sarif unsupported = %+v %s", r, r.stdout)
	}
	r = runOS(t, root, []string{"lint", "--format", "sarif", "app/recovery.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, `"ruleId":"syntax/unexpected-token"`) {
		t.Fatalf("sarif recovery = %+v %s", r, r.stdout)
	}
	// Warning magic declaration: warning severity, default threshold warning exits 1; fail-on error exits 0.
	r = runOS(t, root, []string{"lint", "app/warn.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, "warning [syntax/non-utf8-encoding-declaration]") {
		t.Fatalf("warning lint = %+v", r)
	}
	r = runOS(t, root, []string{"lint", "--fail-on", "error", "app/warn.rb"}, "", nil)
	if r.code != 0 || !strings.Contains(r.stdout, "warning [syntax/non-utf8-encoding-declaration]") {
		t.Fatalf("fail-on error warning lint = %+v", r)
	}
	r = runOS(t, root, []string{"lint", "--exclude-rule", "syntax/non-utf8-encoding-declaration", "app/warn.rb"}, "", nil)
	if r.code != 0 || strings.Contains(r.stdout, "syntax/non-utf8-encoding-declaration") {
		t.Fatalf("excluded warning lint = %+v", r)
	}
	r = runOS(t, root, []string{"lint", "--provider", "lint", "app/recovery.rb"}, "", nil)
	if r.code != 0 || strings.Contains(r.stdout, "syntax/") {
		t.Fatalf("provider lint filter = %+v", r)
	}
	r = runOS(t, root, []string{"lint", "--provider", "syntax", "--rule", "syntax/unexpected-token", "--format", "json", "app/recovery.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, `"code":"syntax/unexpected-token"`) {
		t.Fatalf("provider syntax rule filter = %+v", r)
	}

	// preset=none cannot disable syntax diagnostics.
	writeOSFile(t, root, "zilant.toml", "schema-version = 1\n[lint]\npreset = \"none\"\n", 0o644)
	r = runOS(t, root, []string{"lint", "--engine-version", "7.25", "app/bad.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, "mruby/unsupported-syntax") {
		t.Fatalf("preset none syntax = %+v", r)
	}
	// [lint.rules] rejects syntax diagnostics as non-configurable.
	writeOSFile(t, root, "zilant.toml", "schema-version = 1\n[lint.rules]\n\"syntax/unexpected-token\" = \"off\"\n", 0o644)
	r = runOS(t, root, []string{"lint", "app/recovery.rb"}, "", nil)
	if r.code != 2 || !strings.Contains(r.stderr, "syntax diagnostic and cannot be configured") {
		t.Fatalf("config syntax rule = %+v", r)
	}
	writeOSFile(t, root, "zilant.toml", "schema-version = 1\n[lint.rules]\n\"mruby/unsupported-syntax\" = \"off\"\n", 0o644)
	r = runOS(t, root, []string{"lint", "app/bad.rb"}, "", nil)
	if r.code != 2 || !strings.Contains(r.stderr, "syntax diagnostic and cannot be configured") {
		t.Fatalf("config unsupported-syntax rule = %+v", r)
	}
}

func TestDefaultFmtPassthroughRefusalWarningAndProfiles(t *testing.T) {
	root := t.TempDir()
	validPath := writeOSFile(t, root, "app/valid.rb", "puts 1   \n", 0o644)
	bomPath := writeOSFile(t, root, "app/bom.rb", "\xef\xbb\xbfputs 1\r\n", 0o644)
	badPath := writeOSFile(t, root, "app/bad.rb", "def broken(\n", 0o644)
	hashPath := writeOSFile(t, root, "app/hash.rb", "x = { key: }\n", 0o644)
	warnPath := writeOSFile(t, root, "app/warn.rb", "# encoding: Shift_JIS\nputs 1\n", 0o644)

	// Valid files remain passthrough (no trailing-space trims) and do not fail.
	r := runOS(t, root, []string{"fmt", "app/valid.rb"}, "", nil)
	if r.code != 0 || r.stderr != "" || !strings.Contains(r.stdout, "Formatted 0 file(s), 1 unchanged, 0 failed to format.") {
		t.Fatalf("fmt valid passthrough = %+v", r)
	}
	if b, _ := os.ReadFile(validPath); string(b) != "puts 1   \n" {
		t.Fatalf("fmt modified valid passthrough: %q", b)
	}
	r = runOS(t, root, []string{"fmt", "app/bom.rb"}, "", nil)
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("fmt BOM = %+v", r)
	}
	if b, _ := os.ReadFile(bomPath); string(b) != "\xef\xbb\xbfputs 1\r\n" {
		t.Fatalf("fmt changed BOM/CRLF: %q", b)
	}
	// Warning-only magic declaration succeeds silently and preserves comment.
	r = runOS(t, root, []string{"fmt", "app/warn.rb"}, "", nil)
	if r.code != 0 || r.stderr != "" || strings.Contains(r.stdout, "syntax/") {
		t.Fatalf("fmt warning-only = %+v", r)
	}
	if b, _ := os.ReadFile(warnPath); string(b) != "# encoding: Shift_JIS\nputs 1\n" {
		t.Fatalf("fmt changed warning file: %q", b)
	}
	// Invalid file refused: no writes, diagnostics stderr, exit 1.
	origBad := "def broken(\n"
	r = runOS(t, root, []string{"fmt", "app/bad.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stderr, "error [syntax/expected-token]") || !strings.Contains(r.stdout, "1 failed to format") {
		t.Fatalf("fmt invalid = %+v", r)
	}
	if b, _ := os.ReadFile(badPath); string(b) != origBad {
		t.Fatalf("fmt wrote invalid file: %q", b)
	}
	// check/diff/stdin refusal modes.
	r = runOS(t, root, []string{"fmt", "--check", "app/bad.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, "0 file(s) would be reformatted, 0 already formatted, 1 failed to format.") || !strings.Contains(r.stderr, "syntax/") {
		t.Fatalf("fmt check invalid = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "--diff", "app/bad.rb"}, "", nil)
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "syntax/") {
		t.Fatalf("fmt diff invalid = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "-", "--stdin-filepath", "app/stdin.rb"}, origBad, nil)
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "syntax/") {
		t.Fatalf("fmt stdin invalid = %+v", r)
	}
	// Mixed valid/invalid: valid untouched, invalid refused, summary counts, exit 1.
	r = runOS(t, root, []string{"fmt", "app/valid.rb", "app/bad.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, "Formatted 0 file(s), 1 unchanged, 1 failed to format.") || !strings.Contains(r.stderr, "syntax/") {
		t.Fatalf("fmt mixed = %+v", r)
	}
	// Exact profile targeted refusal.
	r = runOS(t, root, []string{"fmt", "--engine-version", "7.25", "app/hash.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stderr, "mruby/unsupported-syntax") || strings.Contains(r.stderr, "syntax/expected-token") {
		t.Fatalf("fmt exact unsupported = %+v", r)
	}
	if b, _ := os.ReadFile(hashPath); string(b) != "x = { key: }\n" {
		t.Fatalf("fmt wrote unsupported file: %q", b)
	}
	// Fallback still structurally refuses but suppresses targeted classification.
	r = runOS(t, root, []string{"fmt", "app/hash.rb"}, "", nil)
	if r.code != 1 || strings.Contains(r.stderr, "mruby/unsupported-syntax") || !strings.Contains(r.stderr, "syntax/expected-token") {
		t.Fatalf("fmt fallback structural refusal = %+v", r)
	}
	// Stdin virtual path uses resolved profile.
	r = runOS(t, root, []string{"fmt", "-", "--stdin-filepath", "app/main.rb", "--engine-version", "7.25"}, "x = { key: }\n", nil)
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "mruby/unsupported-syntax") {
		t.Fatalf("fmt stdin exact = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "-", "--stdin-filepath", "app/main.rb"}, "x = { key: }\n", nil)
	if r.code != 1 || strings.Contains(r.stderr, "mruby/unsupported-syntax") || !strings.Contains(r.stderr, "syntax/expected-token") {
		t.Fatalf("fmt stdin fallback = %+v", r)
	}
	// Config/inline directives never affect formatter refusal.
	writeOSFile(t, root, "zilant.toml", "schema-version = 1\n[lint]\npreset = \"none\"\n", 0o644)
	directivePath := writeOSFile(t, root, "app/directive.rb", "# zilant:disable all\nx = { key: }\n", 0o644)
	r = runOS(t, root, []string{"fmt", "--engine-version", "7.25", "app/directive.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stderr, "mruby/unsupported-syntax") {
		t.Fatalf("fmt directive bypass = %+v", r)
	}
	if b, _ := os.ReadFile(directivePath); string(b) != "# zilant:disable all\nx = { key: }\n" {
		t.Fatalf("fmt wrote directive-invalid file: %q", b)
	}
}

func TestDefaultAnalyzerFormatterCancelAndRawComments(t *testing.T) {
	root := t.TempDir()
	writeOSFile(t, root, "app/main.rb", "puts 1\n", 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := runOS(t, root, []string{"lint", "app/main.rb"}, "", func(o *RunOptions) {
		o.Context = ctx
		o.CancelExit = 143
	})
	if r.code != 143 || r.stdout != "" {
		t.Fatalf("lint cancel = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "app/main.rb"}, "", func(o *RunOptions) {
		o.Context = ctx
		o.CancelExit = 143
	})
	if r.code != 143 || r.stdout != "" {
		t.Fatalf("fmt cancel = %+v", r)
	}
}

func TestDefaultLintRequireFactsDoNotResolveLoadGraph(t *testing.T) {
	root := t.TempDir()
	writeOSFile(t, root, "app/main.rb", "require 'app/missing_file'\nrequire_relative \"../outside\"\n", 0o644)
	// M1 parser only exposes require call syntax; no path/load diagnostics.
	r := runOS(t, root, []string{"lint", "--format", "json", "app/main.rb"}, "", nil)
	if r.code != 0 || r.stderr != "" || !strings.Contains(r.stdout, `"diagnostics":[]`) {
		t.Fatalf("require syntax should not produce load diagnostics: %+v", r)
	}
}

func TestDefaultLintFixPathProfileResolution(t *testing.T) {
	root := t.TempDir()
	path := writeOSFile(t, root, "app/hash.rb", "x = { key: }\n", 0o644)
	r := runOS(t, root, []string{"lint", "--fix", "--engine-version", "7.25", "--format", "json", "app/hash.rb"}, "", nil)
	if r.code != 1 || r.stderr != "" || !strings.Contains(r.stdout, `"code":"mruby/unsupported-syntax"`) {
		t.Fatalf("lint fix exact profile = %+v", r)
	}
	if b, _ := os.ReadFile(path); string(b) != "x = { key: }\n" {
		t.Fatalf("lint fix modified invalid file: %q", b)
	}
}

func TestDefaultHandlersSkipParsingNonRubyTargets(t *testing.T) {
	root := t.TempDir()
	// HLSL and RBS content is not valid Ruby; M1 feature parsers are not implemented,
	// so default handlers must preserve UTF-8 shell behavior/passthrough only.
	writeOSFile(t, root, "app/shader.frag.hlsl", "float4 main() : SV_Target {\n  return float4(1, 0, 0, 1);\n}\n", 0o644)
	writeOSFile(t, root, "sig/main.rbs", "class Player\n  def update: (Float) -> void\nend\n", 0o644)
	r := runOS(t, root, []string{"lint", "app/shader.frag.hlsl", "sig/main.rbs"}, "", nil)
	if r.code != 0 || r.stderr != "" || !strings.Contains(r.stdout, "no problems found") {
		t.Fatalf("non-ruby lint = %+v", r)
	}
	shaderPath := filepath.Join(root, "app", "shader.frag.hlsl")
	r = runOS(t, root, []string{"fmt", "app/shader.frag.hlsl", "sig/main.rbs"}, "", nil)
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("non-ruby fmt = %+v", r)
	}
	if b, _ := os.ReadFile(shaderPath); !strings.Contains(string(b), "float4 main") {
		t.Fatalf("non-ruby fmt changed file: %q", b)
	}
	// Invalid UTF-8 is still reported by the shared shell encoding check.
	writeOSFile(t, root, "sig/bad.rbs", string([]byte{'o', 'k', '\n', 0xff}), 0o644)
	r = runOS(t, root, []string{"lint", "sig/bad.rbs"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, "syntax/invalid-utf8") {
		t.Fatalf("non-ruby invalid utf8 lint = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "sig/bad.rbs"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stderr, "syntax/invalid-utf8") {
		t.Fatalf("non-ruby invalid utf8 fmt = %+v", r)
	}
}

func TestDefaultFmtInvalidUTF8AndLimitRefusal(t *testing.T) {
	root := t.TempDir()
	badUTF8 := string([]byte{'o', 'k', '\n', 0xff})
	badPath := writeOSFile(t, root, "app/invalid.rb", badUTF8, 0o644)
	r := runOS(t, root, []string{"fmt", "app/invalid.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stderr, "syntax/invalid-utf8") {
		t.Fatalf("fmt invalid utf8 = %+v", r)
	}
	if b, _ := os.ReadFile(badPath); string(b) != badUTF8 {
		t.Fatalf("fmt wrote invalid utf8 file: %q", b)
	}
	r = runOS(t, root, []string{"fmt", "-", "--stdin-filepath", "app/stdin.rb"}, badUTF8, nil)
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "syntax/invalid-utf8") {
		t.Fatalf("fmt stdin invalid utf8 = %+v", r)
	}
	deep := strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300) + "\n"
	deepPath := writeOSFile(t, root, "app/deep.rb", deep, 0o644)
	r = runOS(t, root, []string{"lint", "--format", "json", "app/deep.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stdout, `"code":"syntax/limit-exceeded"`) {
		t.Fatalf("lint limit = %+v", r)
	}
	r = runOS(t, root, []string{"fmt", "app/deep.rb"}, "", nil)
	if r.code != 1 || !strings.Contains(r.stderr, "syntax/limit-exceeded") {
		t.Fatalf("fmt limit refusal = %+v", r)
	}
	if b, _ := os.ReadFile(deepPath); string(b) != deep {
		t.Fatal("fmt wrote limit-exceeded file")
	}
}
