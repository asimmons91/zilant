package config

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

func testCatalog() OptionRuleCatalog {
	min0 := 0
	return OptionRuleCatalog{Rules: map[string]map[string]OptionSchema{
		"correctness/duplicate-hash-key":          {},
		"correctness/unused-local":                {"max": {Type: "int", Min: &min0}, "mode": {Type: "enum", Allowed: []string{"all", "params"}}},
		"mruby/unsupported-syntax":                {},
		"dragonruby/tier-restricted-api":          {"enabled": {Type: "bool"}},
		"correctness/duplicate-method-definition": {},
	}}
}

func parse(t *testing.T, content string) (Effective, []diag.Diagnostic) {
	t.Helper()
	return Parse([]byte(content), "/ws/zilant.toml", testCatalog())
}

func TestTOMLAdapterRangesAndSyntax(t *testing.T) {
	data := []byte("\ufeffschema-version = 1\r\n[formatter]\r\nprint-width = 80\r\n[lint.rules]\r\n\"correctness/unused-local\" = { severity = \"warning\", options = { max = 2, mode = \"all\" } }\r\n")
	doc, aerr := decodeTOML(data)
	if aerr != nil {
		t.Fatalf("decodeTOML: %v", aerr)
	}
	if doc.BOM != 3 {
		t.Fatalf("BOM = %d", doc.BOM)
	}
	if _, ok := doc.Entries["schema-version"]; !ok {
		t.Fatal("missing schema-version entry")
	}
	if e, ok := doc.Entries["formatter.print-width"]; !ok || e.KeyRaw != "print-width" || e.ValueRaw != "80" {
		t.Fatalf("print-width entry = %+v ok=%v", e, ok)
	}
	if e := doc.Entries["formatter.print-width"]; e.KeyRange.Start.Line != 3 || e.ValueRange.Start.Line != 3 || e.ValueRange.StartOffset != 3+len("schema-version = 1\r\n[formatter]\r\nprint-width = ") {
		t.Fatalf("print-width range = %+v", e)
	}
	if e, ok := doc.Entries["lint.rules.correctness/unused-local.severity"]; !ok || e.ValueRaw != `"warning"` {
		t.Fatalf("nested inline severity entry = %+v ok=%v", e, ok)
	}
	if e, ok := doc.Entries["lint.rules.correctness/unused-local.options.max"]; !ok || e.ValueRaw != "2" {
		t.Fatalf("nested inline option entry = %+v ok=%v", e, ok)
	}
	if _, aerr := decodeTOML([]byte("schema-version = 1\n[engine\nversion = 'x' = y\n")); aerr == nil {
		t.Fatal("expected syntax error")
	} else if aerr.Range.Start.Line < 1 {
		t.Fatalf("syntax range = %+v", aerr.Range)
	}
	if _, aerr := decodeTOML([]byte("schema-version = 1\n\xff\n")); aerr == nil || !strings.Contains(aerr.Message, "UTF-8") {
		t.Fatalf("invalid UTF-8 error = %v", aerr)
	}
	doc, aerr = decodeTOML([]byte("schema-version = 1\n[engine]\nversion = \"7.25\"\n"))
	if aerr != nil {
		t.Fatal(aerr)
	}
	if _, ok := doc.Entries["engine.version"]; !ok {
		t.Fatal("dotted table key missing")
	}
}

func TestParseFullValidConfigAndPresentSources(t *testing.T) {
	content := `schema-version = 1

[engine]
version = "7.25"
tier = "pro"
sdk-path = "vendor/dragonruby"

[lint]
preset = "none"
fail-on = "error"

[lint.rules]
"correctness/unused-local" = { severity = "warning", options = { max = 2, mode = "all" } }
"correctness/duplicate-hash-key" = "off"
"dragonruby/tier-restricted-api" = { options = { enabled = true } }

[formatter]
print-width = 120
indent-width = 2
line-ending = "crlf"
quote-style = "double"
space-inside-array-literal-brackets = true
space-inside-array-percent-literals = true
space-inside-hash-literal-braces = false
space-inside-block-braces = false

[rbs]
paths = ["sig/**/*.rbs", "types/*.rbs"]
type-diagnostics = "warning"

[assets]
exclude = ["sprites/generated/**"]

[files]
include = ["ignored/keep.rb"]
exclude = ["vendor/**"]
`
	eff, diags := parse(t, content)
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if eff.Status != "ok" || eff.ConfigError != "" {
		t.Fatalf("status = %q err=%q", eff.Status, eff.ConfigError)
	}
	if eff.Engine.Version.Value != "7.25" || eff.Engine.Version.Source != SourceConfig || !eff.Engine.Version.Set {
		t.Fatalf("engine version = %+v", eff.Engine.Version)
	}
	if eff.Engine.Tier.Value != "pro" || eff.Engine.SDKPath.Value != "vendor/dragonruby" {
		t.Fatalf("engine = %+v", eff.Engine)
	}
	if eff.Lint.Preset.Value != "none" || eff.Lint.FailOn.Value != "error" {
		t.Fatalf("lint = %+v", eff.Lint)
	}
	rc := eff.Lint.Rules["correctness/unused-local"]
	if rc.Severity != "warning" || rc.Options["max"] != int64(2) || rc.Options["mode"] != "all" {
		t.Fatalf("rule config = %+v", rc)
	}
	if eff.Lint.Rules["correctness/duplicate-hash-key"].Severity != "off" {
		t.Fatalf("rule off = %+v", eff.Lint.Rules["correctness/duplicate-hash-key"])
	}
	if eff.Formatter.PrintWidth.Value != 120 || eff.Formatter.IndentWidth.Value != 2 || !eff.Formatter.IndentWidthSet {
		t.Fatalf("formatter = %+v", eff.Formatter)
	}
	if eff.Formatter.LineEnding.Value != "crlf" || eff.Formatter.QuoteStyle.Value != "double" {
		t.Fatalf("formatter strings = %+v", eff.Formatter)
	}
	if !eff.Formatter.SpaceInsideArrayLiteralBrackets.Value || eff.Formatter.SpaceInsideHashLiteralBraces.Value {
		t.Fatalf("formatter bools = %+v", eff.Formatter)
	}
	if len(eff.RBS.Paths.Value) != 2 || eff.RBS.TypeDiagnostics.Value != "warning" {
		t.Fatalf("rbs = %+v", eff.RBS)
	}
	if len(eff.Assets.Exclude.Value) != 1 || len(eff.Files.Include.Value) != 1 || len(eff.Files.Exclude.Value) != 1 {
		t.Fatalf("patterns = %+v %+v", eff.Assets, eff.Files)
	}
	if !eff.Present["engine.version"] || !eff.Present["formatter.print-width"] || !eff.Present["lint.rules.correctness/unused-local"] {
		t.Fatalf("presence missing: %+v", eff.Present)
	}
	ks, ok := eff.KeySource("engine.version")
	if !ok || ks.Source != SourceConfig || !ks.Present || ks.Range.Start.Line != 4 {
		t.Fatalf("key source = %+v ok=%v", ks, ok)
	}
	if _, ok := eff.KeySource("engine.tier"); !ok {
		t.Fatal("missing key source")
	}
	// Scope root is directory containing config.
	if eff.ScopeRoot != "/ws" {
		t.Fatalf("scope root = %q", eff.ScopeRoot)
	}
}

func TestParseDefaultsEmptyTablesAndExplicitDefaults(t *testing.T) {
	eff, diags := parse(t, "schema-version = 1\n[engine]\n[lint]\n[formatter]\n[rbs]\n[assets]\n[files]\n")
	if len(diags) != 0 {
		t.Fatalf("empty tables diagnostics: %+v", diags)
	}
	if eff.Formatter.PrintWidth.Value != 100 || eff.Formatter.IndentWidthSet || eff.Engine.Tier.Value != "unknown" {
		t.Fatalf("defaults = %+v", eff)
	}
	if eff.Present["formatter.print-width"] {
		t.Fatal("omitted default should not be present")
	}
	eff2, diags := parse(t, "schema-version = 1\n[formatter]\nprint-width = 100\n[lint]\nfail-on = \"warning\"\n")
	if len(diags) != 0 {
		t.Fatalf("explicit default diagnostics: %+v", diags)
	}
	if !eff2.Present["formatter.print-width"] || eff2.Formatter.PrintWidth.Source != SourceConfig {
		t.Fatalf("explicit default not tracked: %+v", eff2.Formatter.PrintWidth)
	}
	if ks, _ := eff2.KeySource("formatter.print-width"); !ks.Present || ks.Source != SourceConfig {
		t.Fatalf("explicit default source = %+v", ks)
	}
}

func TestParseSchemaVersionShortCircuit(t *testing.T) {
	cases := []struct {
		content string
		code    string
		msgPart string
	}{
		{"[engine]\ntier = \"invalid\"\n", "config/schema-version", "missing"},
		{"schema-version = \"1\"\n[engine]\ntier = \"invalid\"\n", "config/schema-version", "integer"},
		{"schema-version = 2\n[engine]\ntier = \"invalid\"\n", "config/schema-version", "unsupported"},
		{"schema-version = 1.0\n", "config/schema-version", "integer"},
	}
	for _, tc := range cases {
		eff, diags := parse(t, tc.content)
		if len(diags) != 1 || diags[0].Code != tc.code || !strings.Contains(diags[0].Message, tc.msgPart) {
			t.Errorf("content %q => diags %+v", tc.content, diags)
		}
		if eff.Status != "config-error" || eff.ConfigError == "" {
			t.Errorf("error status missing: %+v", eff)
		}
	}
}

func TestParseCollectsAllErrorsWithRangesNoValueLeak(t *testing.T) {
	content := `schema-version = 1
unknown-top = true
[unknown-table]
x = 1
[engine]
tier = "sekret-tier-value"
version = 7
bogus = true
[formatter]
print-width = -5
indent-width = "2"
line-ending = "windows"
quote-style = "backtick"
space-inside-block-braces = "yes"
unknown-fmt = 1
[lint]
preset = "all"
[other]
x = 1
`
	eff, diags := parse(t, content)
	if len(diags) < 8 {
		t.Fatalf("expected multiple errors, got %d: %+v", len(diags), diags)
	}
	codes := map[string]int{}
	for _, d := range diags {
		codes[d.Code]++
		if d.Severity != diag.SeverityError || d.Provider != "config" || d.Path != "/ws/zilant.toml" {
			t.Errorf("bad diag metadata: %+v", d)
		}
		if d.Range.Start.Line < 2 {
			t.Errorf("expected precise line range for %s: %+v", d.Code, d.Range)
		}
		if strings.Contains(d.Message, "sekret-tier-value") || strings.Contains(d.Message, "windows") || strings.Contains(d.Message, "backtick") {
			t.Errorf("diagnostic leaked raw value: %+v", d)
		}
	}
	for _, want := range []string{"config/unknown-key", "config/unknown-table", "config/invalid-value", "config/invalid-type"} {
		if codes[want] == 0 {
			t.Errorf("missing code %s in %+v", want, codes)
		}
	}
	if eff.Status != "config-error" {
		t.Fatalf("status = %q", eff.Status)
	}
	// No partial semantic application: invalid engine version must not survive.
	if eff.Engine.Version.Value != "" || eff.Engine.Version.Source != SourceDefault {
		t.Fatalf("partial semantic application leaked: %+v", eff.Engine.Version)
	}
	// Deterministic ordering.
	sorted := diag.Normalize(diags)
	for i := range sorted {
		if sorted[i].Code != diags[i].Code || sorted[i].Range != diags[i].Range {
			t.Fatalf("diagnostics not normalized deterministically")
		}
	}
}

func TestRuleCatalogValidationOptionsAndSuggestions(t *testing.T) {
	min5, max10 := 5, 10
	catalog := OptionRuleCatalog{Rules: map[string]map[string]OptionSchema{
		"correctness/unused-local":       {"max": {Type: "int", Min: &min5, Max: &max10}, "mode": {Type: "enum", Allowed: []string{"all", "params"}}},
		"correctness/duplicate-hash-key": {},
	}}
	content := `schema-version = 1
[lint.rules]
"correctness/unused-locla" = "off"
"correctness/duplicate-hash-key" = "fatal"
"correctness/unused-local" = { severity = "bogus", options = { max = 3, mode = "bad", extra = true }, severty = "warning" }
"correctness/duplicate-hash-key" = "off"
`
	_, diags := Parse([]byte(content), "/ws/zilant.toml", catalog)
	// duplicate TOML key should produce syntax error
	if len(diags) != 1 || diags[0].Code != "config/toml-syntax" {
		t.Fatalf("duplicate rule key diag = %+v", diags)
	}
	content2 := `schema-version = 1
[lint.rules]
"correctness/unused-locla" = "off"
"correctness/duplicate-hash-key" = "fatal"
"correctness/unused-local" = { severity = "bogus", options = { max = 3, mode = "bad", extra = true }, severty = "warning" }
"correctness/duplicate-method" = { options = { anything = 1 } }
`
	_, diags = Parse([]byte(content2), "/ws/zilant.toml", catalog)
	find := func(code, keyPart string) *diag.Diagnostic {
		for i := range diags {
			if diags[i].Code == code && strings.Contains(diags[i].KeyPath, keyPart) {
				return &diags[i]
			}
		}
		return nil
	}
	if d := find("config/unknown-rule", "unused-locla"); d == nil || d.Suggestion != "correctness/unused-local" {
		t.Fatalf("unknown rule suggestion = %+v (all=%+v)", d, diags)
	}
	if d := find("config/invalid-value", "duplicate-hash-key"); d == nil {
		t.Fatalf("invalid rule severity missing: %+v", diags)
	}
	if d := find("config/invalid-value", "unused-local.severity"); d == nil {
		t.Fatalf("invalid severity missing: %+v", diags)
	}
	if d := find("config/invalid-value", "unused-local.options.max"); d == nil {
		t.Fatalf("option min check missing: %+v", diags)
	}
	if d := find("config/unknown-option", "unused-local.options.extra"); d == nil {
		t.Fatalf("unknown option missing: %+v", diags)
	}
	if d := find("config/unknown-key", "unused-local.severty"); d == nil || d.Suggestion != "severity" {
		t.Fatalf("unknown rule key suggestion missing: %+v", d)
	}
	if d := find("config/unknown-rule", "duplicate-method"); d == nil {
		t.Fatalf("unknown rule missing: %+v", diags)
	}
	// Rule with no options schema rejects options.
	content3 := `schema-version = 1
[lint.rules]
"correctness/duplicate-hash-key" = { options = { x = 1 } }
`
	_, diags = Parse([]byte(content3), "/ws/zilant.toml", catalog)
	if len(diags) == 0 || diags[0].Code != "config/unknown-option" {
		t.Fatalf("no-options rule diag = %+v", diags)
	}
	// Nil catalog rejects entries deterministically.
	_, diags = Parse([]byte("schema-version = 1\n[lint.rules]\n\"x/y\" = \"off\"\n"), "/ws/zilant.toml", nil)
	if len(diags) != 1 || diags[0].Code != "config/unknown-rule" {
		t.Fatalf("nil catalog diag = %+v", diags)
	}
}

func TestInvalidPatternsAndStringLists(t *testing.T) {
	content := `schema-version = 1
[files]
include = ["good/*.rb", "bad/[unclosed"]
exclude = ["~/.cache", "brace/{a,b}"]
[rbs]
paths = ["sig/*.rbs", "line\nbreak"]
[assets]
exclude = [1]
[engine]
sdk-path = "a\u0000b"
`
	_, diags := parse(t, content)
	codes := map[string]bool{}
	for _, d := range diags {
		codes[d.Code] = true
	}
	if !codes["config/invalid-pattern"] {
		t.Fatalf("missing invalid-pattern: %+v", diags)
	}
	if !codes["config/invalid-type"] {
		t.Fatalf("missing invalid-type for assets.exclude: %+v", diags)
	}
}

func TestDiscoveryScopeAndPackagingMetadata(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddFile("/repo/mygame/app/main.rb", "")
	fsys.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\ntier = \"indie\"\n")
	d, err := DiscoverConfig(fsys, "/repo/mygame", "/repo")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Found || d.ConfigPath != "/repo/zilant.toml" || d.ScopeRoot != "/repo" || d.PackagingRisk || d.InsideGameRoot {
		t.Fatalf("outer config discovery = %+v", d)
	}
	if len(d.Misplaced) != 0 {
		t.Fatalf("unexpected misplaced: %+v", d.Misplaced)
	}
	// Game-root config + nested misplaced config.
	fsys.AddFile("/repo/mygame/zilant.toml", "schema-version = 1\n")
	fsys.AddFile("/repo/mygame/app/sub/zilant.toml", "schema-version = 1\n")
	d, _ = DiscoverConfig(fsys, "/repo/mygame", "/repo")
	if !d.Found || d.ConfigPath != "/repo/mygame/zilant.toml" || !d.PackagingRisk || !d.InsideGameRoot {
		t.Fatalf("game-root config discovery = %+v", d)
	}
	if len(d.Misplaced) != 1 || d.Misplaced[0] != "/repo/mygame/app/sub/zilant.toml" {
		t.Fatalf("misplaced = %+v", d.Misplaced)
	}
	// Case-sensitive exact visible filename only.
	fsys2 := workspace.NewMapFS()
	fsys2.AddFile("/repo/mygame/app/main.rb", "")
	fsys2.AddFile("/repo/mygame/Zilant.toml", "schema-version = 1\n")
	d, _ = DiscoverConfig(fsys2, "/repo/mygame", "/repo")
	if d.Found {
		t.Fatalf("case-insensitive config should not be discovered: %+v", d)
	}
	// Explicit config replacement with different filename and scope root.
	fsys2.AddFile("/elsewhere/custom.toml", "schema-version = 1\n")
	mgr := NewScopeManager(fsys2, "/repo/mygame", "/repo", "/elsewhere/custom.toml", testCatalog())
	snap, _, err := mgr.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "ok" || snap.Effective.ScopeRoot != "/elsewhere" || snap.ConfigPath != "/elsewhere/custom.toml" {
		t.Fatalf("explicit scope snapshot = %+v", snap)
	}
	// Nested config shadows outer for only that game root.
	fsys3 := workspace.NewMapFS()
	fsys3.AddFile("/ws/game1/app/main.rb", "")
	fsys3.AddFile("/ws/game2/app/main.rb", "")
	fsys3.AddFile("/ws/zilant.toml", "schema-version = 1\n[engine]\ntier = \"indie\"\n")
	fsys3.AddFile("/ws/game2/zilant.toml", "schema-version = 1\n[engine]\ntier = \"pro\"\n")
	mgr2 := NewScopeManager(fsys3, "/ws/game2", "/ws", "", testCatalog())
	snap, _, _ = mgr2.Refresh()
	if snap.Effective.Engine.Tier.Value != "pro" {
		t.Fatalf("nested shadow = %+v", snap.Effective.Engine.Tier)
	}
	if snap.PackagingWarning != true {
		t.Fatal("game-root config should carry packaging warning")
	}
}

func TestOverridesPrecedenceAndClientFallbacks(t *testing.T) {
	cfg := "schema-version = 1\n[engine]\nversion = \"7.24\"\n"
	eff, diags := parse(t, cfg)
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	// Explicit config blocks client fallbacks.
	fallbackVersion := "7.23"
	tier := "pro"
	eff.ApplyClientFallbacks(ClientFallbacks{EngineVersion: &fallbackVersion, Tier: &tier})
	if eff.Engine.Version.Value != "7.24" || eff.Engine.Version.Source != SourceConfig {
		t.Fatalf("client overrode config: %+v", eff.Engine.Version)
	}
	if eff.Engine.Tier.Value != "pro" || eff.Engine.Tier.Source != SourceClientFallback {
		t.Fatalf("client fallback for silent key = %+v", eff.Engine.Tier)
	}
	// CLI overrides config and client.
	cliVersion := "7.25"
	cliTier := "standard"
	eff.ApplyOverrides(Overrides{EngineVersion: &cliVersion, Tier: &cliTier})
	if eff.Engine.Version.Value != "7.25" || eff.Engine.Version.Source != SourceCLI {
		t.Fatalf("cli version = %+v", eff.Engine.Version)
	}
	if eff.Engine.Tier.Value != "standard" || eff.Engine.Tier.Source != SourceCLI {
		t.Fatalf("cli tier = %+v", eff.Engine.Tier)
	}
	// Client fallback applies only to silent defaults.
	def := Default("/ws", "/ws/zilant.toml")
	def.ApplyClientFallbacks(ClientFallbacks{EngineVersion: &fallbackVersion, Tier: &tier})
	if def.Engine.Version.Source != SourceClientFallback || def.Engine.Tier.Source != SourceClientFallback {
		t.Fatalf("default client fallback = %+v", def.Engine)
	}
	// Clone isolation.
	clone := eff.Clone()
	clone.ApplyOverrides(Overrides{LintFailOn: strptr("hint")})
	if eff.Lint.FailOn.Value != "warning" {
		t.Fatal("clone mutation leaked to original")
	}
	// Explicit default in config still blocks client fallback.
	effDefault, _ := parse(t, "schema-version = 1\n[lint]\nfail-on = \"warning\"\n")
	effDefault.ApplyClientFallbacks(ClientFallbacks{})
	if !effDefault.Present["lint.fail-on"] || effDefault.Lint.FailOn.Source != SourceConfig {
		t.Fatal("explicit default not distinguished from silent")
	}
}

func strptr(s string) *string { return &s }

func TestScopeManagerReloadLastKnownGoodRecoveryDelete(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/mygame/app/main.rb", "")
	fsys.AddFile("/ws/mygame/zilant.toml", "schema-version = 1\n[engine]\ntier = \"pro\"\n")
	mgr := NewScopeManager(fsys, "/ws/mygame", "/ws", "", testCatalog())
	snap, diags, err := mgr.Refresh()
	if err != nil || snap.Status != "ok" || len(diags) != 0 || snap.Effective.Engine.Tier.Value != "pro" {
		t.Fatalf("initial = %+v diags=%+v err=%v", snap, diags, err)
	}
	// Invalid edit retains last-known-good effective config and publishes ranged diagnostics.
	fsys.SetFile("/ws/mygame/zilant.toml", "schema-version = 1\n[engine]\ntier = \"invalid\"\n")
	snap2, diags2, _ := mgr.Refresh()
	if snap2.Status != "config-error" || !snap2.LastKnownGood || !snap2.HasValid {
		t.Fatalf("invalid snapshot status = %+v", snap2)
	}
	if snap2.Effective.Engine.Tier.Value != "pro" {
		t.Fatalf("last-known-good not retained: %+v", snap2.Effective.Engine.Tier)
	}
	if len(diags2) == 0 || diags2[0].Code != "config/invalid-value" || diags2[0].Range.Start.Line != 3 {
		t.Fatalf("invalid diagnostics = %+v", diags2)
	}
	if snap2.Revision == snap.Revision {
		t.Fatal("invalid edit did not change snapshot revision")
	}
	// Recovery clears diagnostics and swaps effective config.
	fsys.SetFile("/ws/mygame/zilant.toml", "schema-version = 1\n[engine]\ntier = \"indie\"\n")
	snap3, diags3, _ := mgr.Refresh()
	if snap3.Status != "ok" || snap3.Effective.Engine.Tier.Value != "indie" || len(diags3) != 0 || snap3.LastKnownGood {
		t.Fatalf("recovery = %+v diags=%+v", snap3, diags3)
	}
	// Deletion falls back to outer discovered config (or defaults).
	fsys.AddFile("/ws/zilant.toml", "schema-version = 1\n[engine]\ntier = \"standard\"\n")
	fsys.SetFile("/ws/mygame/zilant.toml", "schema-version = 1\n[engine]\ntier = \"indie\"\n")
	snap4, _, _ := mgr.Refresh()
	if snap4.Effective.Engine.Tier.Value != "indie" {
		t.Fatalf("predelete = %+v", snap4.Effective.Engine.Tier)
	}
	delete(fsys.Files, "/ws/mygame/zilant.toml")
	snap5, _, _ := mgr.Refresh()
	if snap5.Status != "ok" || snap5.ConfigPath != "/ws/zilant.toml" || snap5.Effective.Engine.Tier.Value != "standard" {
		t.Fatalf("deletion fallback = %+v", snap5)
	}
	// Read error retains last-known-good or errors with no prior valid.
	fsys.SetFile("/ws/zilant.toml", "schema-version = 1\n[engine]\ntier = \"indie\"\n")
	snap6, _, _ := mgr.Refresh()
	if snap6.Status != "ok" {
		t.Fatalf("before read error = %+v", snap6)
	}
	fsys.ReadErrors["/ws/zilant.toml"] = fmt.Errorf("permission denied")
	snap7, diags7, _ := mgr.Refresh()
	if snap7.Status != "config-error" || !snap7.LastKnownGood || len(diags7) == 0 || diags7[0].Code != "config/read-error" {
		t.Fatalf("read error = %+v diags=%+v", snap7, diags7)
	}
	// No prior valid -> defaults with config-error status.
	fresh := workspace.NewMapFS()
	fresh.AddFile("/x/app/main.rb", "")
	fresh.AddFile("/x/zilant.toml", "schema-version = 1\n[engine]\ntier = \"bad\"\n")
	m2 := NewScopeManager(fresh, "/x", "/x", "", testCatalog())
	s, d, _ := m2.Refresh()
	if s.Status != "config-error" || s.HasValid || !strings.Contains(s.Effective.ConfigError, "engine.tier") || len(d) == 0 {
		// message doesn't echo tier value; it should mention engine.tier
		t.Fatalf("no prior invalid = %+v diags=%+v", s, d)
	}
	// Missing explicit config is fatal error diagnostics.
	missing := NewScopeManager(workspace.NewMapFS(), "/x", "/x", "/missing/custom.toml", testCatalog())
	s, d, _ = missing.Refresh()
	if s.Status != "config-error" || len(d) == 0 || d[0].Code != "config/read-error" {
		t.Fatalf("missing explicit = %+v diags=%+v", s, d)
	}
}

func TestConfigManagerMultiRootWatchAndFallbacks(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/game1/app/main.rb", "")
	fsys.AddFile("/ws/game2/app/main.rb", "")
	fsys.AddFile("/ws/game1/zilant.toml", "schema-version = 1\n[engine]\ntier = \"standard\"\n")
	fsys.AddFile("/ws/game2/zilant.toml", "schema-version = 1\n[engine]\ntier = \"pro\"\n")
	mgr := NewConfigManager(fsys, "/ws", "", testCatalog())
	mgr.SetGameRoots([]string{"/ws/game1", "/ws/game2"})
	ch, cancel := mgr.Subscribe()
	defer cancel()
	snaps, diags := mgr.RefreshAll()
	if len(snaps) != 2 || len(diags) != 0 {
		t.Fatalf("refresh all snaps=%+v diags=%+v", snaps, diags)
	}
	if snaps["/ws/game1"].Effective.Engine.Tier.Value != "standard" || snaps["/ws/game2"].Effective.Engine.Tier.Value != "pro" {
		t.Fatalf("multi-root isolation failed: %+v", snaps)
	}
	select {
	case ev := <-ch:
		if ev.GameRoot == "" {
			t.Fatalf("bad event %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no subscriber snapshot")
	}
	// Client fallback changes only the targeted silent scope.
	mgr.SetGameRoots([]string{"/ws/game1", "/ws/game2", "/ws/game3"})
	fsys.AddFile("/ws/game3/app/main.rb", "")
	mgr.RefreshAll()
	tier := "indie"
	snap, _ := mgr.SetClientFallbacks("/ws/game3", ClientFallbacks{Tier: &tier})
	if snap.Effective.Engine.Tier.Value != "indie" || snap.Effective.Engine.Tier.Source != SourceClientFallback {
		t.Fatalf("client fallback = %+v", snap.Effective.Engine.Tier)
	}
	s1, _ := mgr.Snapshot("/ws/game1")
	if s1.Effective.Engine.Tier.Value != "standard" {
		t.Fatal("client fallback leaked across roots")
	}
	// Unrelated file changes are ignored by coalesced flush; config changes refresh once.
	mgr.NoteChangedPaths([]string{"/ws/game1/app/main.rb"})
	beforeCount := mgr.PendingCount()
	if beforeCount != 1 {
		t.Fatalf("pending = %d", beforeCount)
	}
	mgr.FlushPending()
	if mgr.PendingCount() != 0 {
		t.Fatal("pending should clear")
	}
	fsys.SetFile("/ws/game1/zilant.toml", "schema-version = 1\n[engine]\ntier = \"indie\"\n")
	mgr.NoteChangedPaths([]string{"/ws/game1/zilant.toml", "/ws/game1/zilant.toml"})
	snaps2, _ := mgr.FlushPending()
	if snaps2["/ws/game1"].Effective.Engine.Tier.Value != "indie" {
		t.Fatalf("config change not applied: %+v", snaps2["/ws/game1"].Effective.Engine.Tier)
	}
	// Invalid edit published with diagnostics while valid other roots unchanged; recovery clears.
	fsys.SetFile("/ws/game1/zilant.toml", "schema-version = 1\n[formatter]\nprint-width = 0\n")
	snaps3, diags3 := mgr.RefreshAll()
	if snaps3["/ws/game1"].Status != "config-error" || snaps3["/ws/game1"].Effective.Engine.Tier.Value != "indie" || len(diags3) == 0 {
		t.Fatalf("manager invalid = %+v diags=%+v", snaps3["/ws/game1"], diags3)
	}
	if snaps3["/ws/game2"].Effective.Engine.Tier.Value != "pro" {
		t.Fatal("other root affected by invalid edit")
	}
	// Polling fallback detects valid config change.
	ctx, cancelCtx := context.WithCancel(context.Background())
	defer cancelCtx()
	w := mgr.StartPolling(ctx, 5*time.Millisecond)
	defer w.Close()
	fsys.SetFile("/ws/game1/zilant.toml", "schema-version = 1\n[engine]\ntier = \"pro\"\n")
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if s, ok := mgr.Snapshot("/ws/game1"); ok && s.Status == "ok" && s.Effective.Engine.Tier.Value == "pro" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("polling fallback did not pick up valid config recovery")
}

func TestParseFuzzSeeds(t *testing.T) {
	seeds := []string{
		"",
		"schema-version = 1",
		"schema-version = 1\n[engine]\nversion = \"7.25\"",
		"schema-version = 1\n[lint.rules]\n\"a/b\" = { options = { x = 1 } }",
		"not toml = [",
	}
	for _, s := range seeds {
		_, _ = Parse([]byte(s), "/ws/zilant.toml", testCatalog())
	}
}

func FuzzParseConfig(f *testing.F) {
	f.Add([]byte("schema-version = 1\n[engine]\ntier = \"pro\"\n"))
	f.Add([]byte("schema-version = 1\n[lint.rules]\n\"a/b\" = \"off\"\n"))
	f.Add([]byte("schema-version = 1\n[formatter]\nprint-width = 80\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = Parse(data, "/ws/zilant.toml", testCatalog())
	})
}
