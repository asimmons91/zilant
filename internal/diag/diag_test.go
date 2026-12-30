package diag

import (
	"encoding/json"
	"strings"
	"testing"
)

func sampleDiags() []Diagnostic {
	return []Diagnostic{
		{Path: "b.rb", Range: Range{Start: Pos{Line: 1, Column: 2}, End: Pos{Line: 1, Column: 3}}, Severity: SeverityWarning, Code: "lint/warn", Message: "warn", Provider: "lint"},
		{Path: "a.rb", Range: Range{Start: Pos{Line: 2, Column: 1}, End: Pos{Line: 2, Column: 1}}, Severity: SeverityError, Code: "lint/error", Message: "line1\nline2\tend", Provider: "lint",
			Fix: &Fix{Applicability: "unsafe", Title: "Fix it", Edits: []FixEdit{
				{Path: "a.rb", Range: Range{Start: Pos{Line: 2, Column: 1}, End: Pos{Line: 2, Column: 2}}, NewText: "z"},
				{Path: "a.rb", Range: Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 2}}, NewText: "y"},
			}}},
	}
}

func TestNormalizeSortsDedupesAndSortsFixEdits(t *testing.T) {
	in := append(sampleDiags(), sampleDiags()[1]) // duplicate diagnostic with same fix
	out := Normalize(in)
	if len(out) != 2 {
		t.Fatalf("normalize len = %d: %+v", len(out), out)
	}
	if out[0].Path != "a.rb" || out[1].Path != "b.rb" {
		t.Fatalf("sort order = %+v", out)
	}
	if out[0].Fix == nil || out[0].Fix.Edits[0].NewText != "y" || out[0].Fix.Edits[1].NewText != "z" {
		t.Fatalf("fix edit deterministic sort = %+v", out[0].Fix)
	}
	// Input not mutated.
	if in[1].Fix.Edits[0].NewText != "z" {
		t.Fatal("Normalize mutated input fix order")
	}
	if got := Normalize(nil); got == nil || len(got) != 0 {
		t.Fatal("empty normalize must return non-nil empty slice")
	}
}

func TestRenderJSONFixedSchemaAndOrdering(t *testing.T) {
	d := sampleDiags()
	d = append(d, Diagnostic{Path: "a.rb", Range: d[1].Range, Severity: SeverityInfo, Code: "syntax/info", Message: "info", Provider: "syntax"})
	summary := BuildSummary(SummaryInput{Files: 2, Diagnostics: d, FixesApplied: 1})
	out, err := RenderJSON(d, summary)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.HasSuffix(s, "\n") || strings.Contains(s, "\n{") || strings.Contains(s, "\r") {
		t.Fatalf("JSON must be single compact line LF: %q", s)
	}
	if !strings.HasPrefix(s, `{"schemaVersion":1,"diagnostics":[`) {
		t.Fatalf("prefix = %q", s)
	}
	if !strings.Contains(s, `"bySeverity":{"error":1,"warning":1,"info":1,"hint":0},"fixable":1,"fixesApplied":1}`) {
		t.Fatalf("summary order/count = %q", s)
	}
	// Fix edits sorted path/range.
	idx := strings.Index(s, `"newText":"y"`)
	idx2 := strings.Index(s, `"newText":"z"`)
	if idx < 0 || idx2 < 0 || idx > idx2 {
		t.Fatalf("fix edits not deterministic: %q", s)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	// Message escaped not HTML escaped.
	if strings.Contains(s, "\u003c") || !strings.Contains(s, `"line1\nline2\tend"`) {
		t.Fatalf("message escaping = %q", s)
	}
}

func TestRenderSARIFStructureFixesURIsAndOrder(t *testing.T) {
	d := []Diagnostic{
		{
			Path: "a file#%.rb", Range: Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 2}},
			UTF16Range: &Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 3}},
			Severity:   SeverityWarning, Code: "lint/warn", Message: "warn", Provider: "lint",
			Fix: &Fix{Applicability: "safe", Title: "Edit", Edits: []FixEdit{
				{Path: "a file#%.rb", Range: Range{Start: Pos{Line: 1, Column: 2}, End: Pos{Line: 1, Column: 3}}, UTF16Range: &Range{Start: Pos{Line: 1, Column: 3}, End: Pos{Line: 1, Column: 4}}, NewText: "b"},
				{Path: "a file#%.rb", Range: Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 2}}, UTF16Range: &Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 3}}, NewText: "a"},
				{Path: "C:\\dir\\x.rb", Range: Range{Start: Pos{Line: 2, Column: 1}, End: Pos{Line: 2, Column: 1}}, NewText: ""},
			}},
		},
		{Path: "b.rb", Range: Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 1}}, Severity: SeverityHint, Code: "lint/hint", Message: "hint", Provider: "lint"},
	}
	summary := BuildSummary(SummaryInput{Files: 3, Diagnostics: d})
	rules := map[string]RuleMetadata{
		"lint/warn": {ID: "lint/warn", Title: "Warning rule", Summary: "summary", HelpURI: "https://example.com/rule", DefaultLevel: "warning", Provider: "lint"},
	}
	out, err := RenderSARIF(d, summary, "1.2.3", rules)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.HasPrefix(s, `{"$schema":"https://docs.oasis-open.org/sarif/sarif/v2.1.0/os/schemas/sarif-schema-2.1.0.json","version":"2.1.0","runs":[{"tool":{"driver":{"name":"zilant","version":"1.2.3","informationUri":"https://github.com/asimmons91/zilant","rules":[`) {
		t.Fatalf("SARIF fixed top-level order = %q", s[:250])
	}
	if !strings.Contains(s, `"columnKind":"utf16CodeUnits"`) || !strings.Contains(s, `"bySeverity":{"error":0,"warning":1,"info":0,"hint":1}`) {
		t.Fatalf("SARIF run fields = %q", s)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("invalid SARIF: %v", err)
	}
	run := doc["runs"].([]any)[0].(map[string]any)
	rulesArr := run["tool"].(map[string]any)["driver"].(map[string]any)["rules"].([]any)
	if len(rulesArr) != 2 {
		t.Fatalf("rules = %v", rulesArr)
	}
	if rulesArr[0].(map[string]any)["id"] != "lint/hint" || rulesArr[1].(map[string]any)["id"] != "lint/warn" {
		t.Fatalf("rules not sorted: %v", rulesArr)
	}
	if rulesArr[0].(map[string]any)["shortDescription"].(map[string]any)["text"] != "lint/hint" || rulesArr[0].(map[string]any)["properties"].(map[string]any)["provider"] != "lint" {
		t.Fatalf("metadata gap fallback = %v", rulesArr[0])
	}
	if rulesArr[1].(map[string]any)["helpUri"] != "https://example.com/rule" || rulesArr[1].(map[string]any)["defaultConfiguration"].(map[string]any)["level"] != "warning" {
		t.Fatalf("rule metadata = %v", rulesArr[1])
	}
	results := run["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("results = %v", results)
	}
	// Ordering by path: "a file#%.rb" before "b.rb".
	first := results[0].(map[string]any)
	loc := first["locations"].([]any)[0].(map[string]any)["physicalLocation"].(map[string]any)
	if loc["artifactLocation"].(map[string]any)["uri"] != "a%20file%23%25.rb" {
		t.Fatalf("URI = %v", loc["artifactLocation"])
	}
	region := loc["region"].(map[string]any)
	if region["endColumn"].(float64) != 3 || first["level"] != "warning" || first["kind"] != "fail" {
		t.Fatalf("region/result = %v %v", region, first)
	}
	fixes := first["fixes"].([]any)
	fix := fixes[0].(map[string]any)
	if fix["description"].(map[string]any)["text"] != "Edit" || fix["properties"].(map[string]any)["applicability"] != "safe" {
		t.Fatalf("fix = %v", fix)
	}
	changes := fix["artifactChanges"].([]any)
	if len(changes) != 2 {
		t.Fatalf("artifactChanges = %v", changes)
	}
	if changes[0].(map[string]any)["artifactLocation"].(map[string]any)["uri"] != "file:///C:/dir/x.rb" {
		t.Fatalf("windows fix uri = %v", changes[0])
	}
	repls := changes[0].(map[string]any)["replacements"].([]any)
	if len(repls) != 1 || repls[0].(map[string]any)["insertedContent"].(map[string]any)["text"] != "" {
		t.Fatalf("empty replacement = %v", repls)
	}
	// Empty results/rules arrays are [] not null.
	empty, err := RenderSARIF(nil, Summary{BySeverity: map[Severity]int{}}, "dev", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(empty), `"rules":[]`) || !strings.Contains(string(empty), `"results":[]`) {
		t.Fatalf("empty SARIF = %s", empty)
	}
}

func TestConvertRangeToUTF16AndFormatting(t *testing.T) {
	src := []byte("😀x\tz\r\nsecond😀\n")
	// Line 1: 😀 = cols 1-2 (UTF16 1-3), x=col2..3 (UTF16 3..4), tab col3..4 (UTF16 4..5), z col4..5 (UTF16 5..6)
	r := ConvertRangeToUTF16(Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 2}}, src)
	if r.Start.Column != 1 || r.End.Column != 3 {
		t.Fatalf("astral UTF16 = %+v", r)
	}
	r = ConvertRangeToUTF16(Range{Start: Pos{Line: 1, Column: 3}, End: Pos{Line: 1, Column: 4}}, src)
	if r.Start.Column != 4 || r.End.Column != 5 {
		t.Fatalf("tab UTF16 = %+v", r)
	}
	d := Diagnostic{Path: "path\nwith\tcontrol", Range: Range{Start: Pos{Line: 1, Column: 2}, End: Pos{Line: 1, Column: 3}}, Severity: SeverityError, Code: "c", Message: "bad\nline\tmsg", Provider: "lint"}
	plain := FormatDiagnostic(d, HumanOptions{})
	if plain != `path\nwith\tcontrol:1:2: error [c] bad\nline\tmsg` {
		t.Fatalf("format sanitize = %q", plain)
	}
	d.Fix = &Fix{Applicability: "safe", Title: "x"}
	if got := FormatDiagnostic(d, HumanOptions{}); !strings.HasSuffix(got, " (fix available)") {
		t.Fatalf("safe fix hint = %q", got)
	}
	d.Fix.Applicability = "unsafe"
	if got := FormatDiagnostic(d, HumanOptions{}); !strings.HasSuffix(got, " (unsafe fix available)") {
		t.Fatalf("unsafe fix hint = %q", got)
	}
	d.Path = "p\x1b[31m"
	if got := FormatDiagnostic(d, HumanOptions{}); !strings.Contains(got, `p\x1b[31m`) || strings.Contains(got, "\x1b") {
		t.Fatalf("control chars not sanitized: %q", got)
	}
	if got := FormatDiagnostic(d, HumanOptions{Quiet: true}); strings.Contains(got, "fix available") {
		t.Fatalf("quiet fix hint = %q", got)
	}
	colored := FormatDiagnostic(d, HumanOptions{Color: true})
	if !strings.Contains(colored, "\x1b[31merror\x1b[0m") || !strings.Contains(colored, "\x1b[2m[c]\x1b[0m") {
		t.Fatalf("color format = %q", colored)
	}
	if got := FormatLintSummary(Summary{Files: 2, BySeverity: map[Severity]int{}}); got != "2 file(s) checked: no problems found." {
		t.Fatalf("clean summary = %q", got)
	}
	s := Summary{Files: 2, Diagnostics: 3, BySeverity: map[Severity]int{SeverityError: 1, SeverityWarning: 1, SeverityInfo: 0, SeverityHint: 1}, Fixable: 2}
	if got := FormatLintSummary(s); got != "2 file(s) checked: 1 error(s), 1 warning(s), 0 info, 1 hint(s) (2 fixable)." {
		t.Fatalf("summary = %q", got)
	}
}
