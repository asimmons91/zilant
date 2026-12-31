// Package diag defines Zilant's shared diagnostic model and machine/human renderers.
package diag

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
	SeverityHint    Severity = "hint"
)

// Rank orders severities for failure thresholds (higher is more severe).
func (s Severity) Rank() int {
	switch s {
	case SeverityError:
		return 4
	case SeverityWarning:
		return 3
	case SeverityInfo:
		return 2
	case SeverityHint:
		return 1
	default:
		return 0
	}
}

func ValidSeverity(s string) (Severity, bool) {
	sev := Severity(s)
	return sev, sev.Rank() > 0
}

type Pos struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type Range struct {
	Start       Pos `json:"start"`
	End         Pos `json:"end"`
	StartOffset int `json:"-"`
	EndOffset   int `json:"-"`
}

// Compare compares ranges deterministically.
func (r Range) Compare(o Range) int {
	if c := compareInt(r.Start.Line, o.Start.Line); c != 0 {
		return c
	}
	if c := compareInt(r.Start.Column, o.Start.Column); c != 0 {
		return c
	}
	if c := compareInt(r.End.Line, o.End.Line); c != 0 {
		return c
	}
	return compareInt(r.End.Column, o.End.Column)
}

type FixEdit struct {
	Path       string `json:"path"`
	Range      Range  `json:"range"`
	NewText    string `json:"newText"`
	UTF16Range *Range `json:"-"`
}

type Fix struct {
	Applicability string    `json:"applicability"`
	Title         string    `json:"title"`
	Edits         []FixEdit `json:"edits"`
}

type Diagnostic struct {
	Path       string   `json:"path"`
	Range      Range    `json:"range"`
	Severity   Severity `json:"severity"`
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Provider   string   `json:"provider"`
	Fix        *Fix     `json:"fix,omitempty"`
	KeyPath    string   `json:"keyPath,omitempty"`
	Suggestion string   `json:"suggestion,omitempty"`
	UTF16Range *Range   `json:"-"`
}

type Summary struct {
	Files        int              `json:"files"`
	Diagnostics  int              `json:"diagnostics"`
	BySeverity   map[Severity]int `json:"bySeverity"`
	Fixable      int              `json:"fixable"`
	FixesApplied int              `json:"fixesApplied"`
}

// MarshalJSON fixes bySeverity key order for stable machine output.
func (s Summary) MarshalJSON() ([]byte, error) {
	out := struct {
		Files       int `json:"files"`
		Diagnostics int `json:"diagnostics"`
		BySeverity  struct {
			Error   int `json:"error"`
			Warning int `json:"warning"`
			Info    int `json:"info"`
			Hint    int `json:"hint"`
		} `json:"bySeverity"`
		Fixable      int `json:"fixable"`
		FixesApplied int `json:"fixesApplied"`
	}{Files: s.Files, Diagnostics: s.Diagnostics, Fixable: s.Fixable, FixesApplied: s.FixesApplied}
	out.BySeverity.Error = s.BySeverity[SeverityError]
	out.BySeverity.Warning = s.BySeverity[SeverityWarning]
	out.BySeverity.Info = s.BySeverity[SeverityInfo]
	out.BySeverity.Hint = s.BySeverity[SeverityHint]
	return json.Marshal(out)
}

type Report struct {
	SchemaVersion int          `json:"schemaVersion"`
	Diagnostics   []Diagnostic `json:"diagnostics"`
	Summary       Summary      `json:"summary"`
}

type SummaryInput struct {
	Files        int
	Diagnostics  []Diagnostic
	FixesApplied int
}

func BuildSummary(in SummaryInput) Summary {
	s := Summary{
		Files:        in.Files,
		Diagnostics:  len(in.Diagnostics),
		BySeverity:   map[Severity]int{SeverityError: 0, SeverityWarning: 0, SeverityInfo: 0, SeverityHint: 0},
		FixesApplied: in.FixesApplied,
	}
	for _, d := range in.Diagnostics {
		s.BySeverity[d.Severity]++
		if d.Fix != nil {
			s.Fixable++
		}
	}
	return s
}

// Normalize sorts and deduplicates diagnostics per F03 JSON contract.
func Normalize(diags []Diagnostic) []Diagnostic {
	if len(diags) == 0 {
		return []Diagnostic{}
	}
	out := append([]Diagnostic(nil), diags...)
	for i := range out {
		if out[i].Fix != nil {
			f := *out[i].Fix
			f.Edits = append([]FixEdit(nil), out[i].Fix.Edits...)
			sort.SliceStable(f.Edits, func(a, b int) bool {
				ea, eb := f.Edits[a], f.Edits[b]
				if ea.Path != eb.Path {
					return ea.Path < eb.Path
				}
				if c := ea.Range.Compare(eb.Range); c != 0 {
					return c < 0
				}
				return ea.NewText < eb.NewText
			})
			out[i].Fix = &f
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if c := a.Range.Compare(b.Range); c != 0 {
			return c < 0
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.Severity != b.Severity {
			return a.Severity < b.Severity
		}
		return a.Message < b.Message
	})
	dedup := out[:0]
	for _, d := range out {
		if len(dedup) > 0 && equalDiagnostic(dedup[len(dedup)-1], d) {
			continue
		}
		dedup = append(dedup, d)
	}
	return dedup
}

func equalDiagnostic(a, b Diagnostic) bool {
	if a.Path != b.Path || a.Range != b.Range || a.Severity != b.Severity || a.Code != b.Code || a.Message != b.Message || a.Provider != b.Provider || a.KeyPath != b.KeyPath || a.Suggestion != b.Suggestion {
		return false
	}
	if (a.Fix == nil) != (b.Fix == nil) {
		return false
	}
	if a.Fix == nil {
		return true
	}
	return fixEqual(*a.Fix, *b.Fix)
}

func fixEqual(a, b Fix) bool {
	if a.Applicability != b.Applicability || a.Title != b.Title || len(a.Edits) != len(b.Edits) {
		return false
	}
	for i := range a.Edits {
		if a.Edits[i] != b.Edits[i] {
			return false
		}
	}
	return true
}

// RenderJSON emits schemaVersion 1 compact JSON plus a newline.
func RenderJSON(diags []Diagnostic, summary Summary) ([]byte, error) {
	normalized := Normalize(diags)
	report := Report{
		SchemaVersion: 1,
		Diagnostics:   normalized,
		Summary:       summary,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(report); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type RuleMetadata struct {
	ID           string
	Title        string
	Summary      string
	HelpURI      string
	DefaultLevel string
	Provider     string
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifRuleProps struct {
	Provider string `json:"provider"`
}

type sarifRule struct {
	ID                   string            `json:"id"`
	ShortDescription     sarifText         `json:"shortDescription"`
	FullDescription      *sarifText        `json:"fullDescription,omitempty"`
	HelpURI              string            `json:"helpUri,omitempty"`
	DefaultConfiguration *sarifDefaultConf `json:"defaultConfiguration,omitempty"`
	Properties           sarifRuleProps    `json:"properties"`
}

type sarifDefaultConf struct {
	Level string `json:"level"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifArtifactLocation struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine   int `json:"startLine"`
	StartColumn int `json:"startColumn"`
	EndLine     int `json:"endLine"`
	EndColumn   int `json:"endColumn"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           sarifRegion           `json:"region"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifResultProps struct {
	Provider       string   `json:"provider"`
	ZilantSeverity Severity `json:"zilantSeverity"`
}

type sarifInsertedContent struct {
	Text string `json:"text"`
}

type sarifReplacement struct {
	DeletedRegion   sarifRegion          `json:"deletedRegion"`
	InsertedContent sarifInsertedContent `json:"insertedContent"`
}

type sarifArtifactChange struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Replacements     []sarifReplacement    `json:"replacements"`
}

type sarifFixProps struct {
	Applicability string `json:"applicability"`
}

type sarifFix struct {
	Description     sarifText             `json:"description"`
	ArtifactChanges []sarifArtifactChange `json:"artifactChanges"`
	Properties      sarifFixProps         `json:"properties"`
}

type sarifResult struct {
	RuleID     string           `json:"ruleId"`
	RuleIndex  int              `json:"ruleIndex"`
	Level      string           `json:"level"`
	Kind       string           `json:"kind"`
	Message    sarifText        `json:"message"`
	Locations  []sarifLocation  `json:"locations"`
	Fixes      []sarifFix       `json:"fixes,omitempty"`
	Properties sarifResultProps `json:"properties"`
}

type sarifSeverityCounts struct {
	Error   int `json:"error"`
	Warning int `json:"warning"`
	Info    int `json:"info"`
	Hint    int `json:"hint"`
}

type sarifRunProperties struct {
	Files        int                 `json:"files"`
	Diagnostics  int                 `json:"diagnostics"`
	BySeverity   sarifSeverityCounts `json:"bySeverity"`
	Fixable      int                 `json:"fixable"`
	FixesApplied int                 `json:"fixesApplied"`
}

type sarifRun struct {
	Tool       sarifTool          `json:"tool"`
	ColumnKind string             `json:"columnKind"`
	Results    []sarifResult      `json:"results"`
	Properties sarifRunProperties `json:"properties"`
}

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

// RenderSARIF emits compact SARIF 2.1.0 JSON plus newline with fixed key order.
func RenderSARIF(diags []Diagnostic, summary Summary, version string, rules map[string]RuleMetadata) ([]byte, error) {
	normalized := Normalize(diags)
	ruleIDs := map[string]bool{}
	for _, d := range normalized {
		ruleIDs[d.Code] = true
	}
	sortedIDs := make([]string, 0, len(ruleIDs))
	for id := range ruleIDs {
		sortedIDs = append(sortedIDs, id)
	}
	sort.Strings(sortedIDs)
	providerByCode := map[string]string{}
	for _, d := range normalized {
		if _, ok := providerByCode[d.Code]; !ok {
			providerByCode[d.Code] = d.Provider
		}
	}
	ruleIndex := make(map[string]int, len(sortedIDs))
	sarifRules := make([]sarifRule, 0, len(sortedIDs))
	for i, id := range sortedIDs {
		ruleIndex[id] = i
		meta := rules[id]
		title := meta.Title
		if title == "" {
			title = id
		}
		provider := meta.Provider
		if provider == "" {
			provider = providerByCode[id]
		}
		r := sarifRule{
			ID: id, ShortDescription: sarifText{Text: title},
			HelpURI: meta.HelpURI, Properties: sarifRuleProps{Provider: provider},
		}
		if meta.Summary != "" {
			r.FullDescription = &sarifText{Text: meta.Summary}
		}
		if meta.DefaultLevel != "" {
			r.DefaultConfiguration = &sarifDefaultConf{Level: meta.DefaultLevel}
		}
		sarifRules = append(sarifRules, r)
	}
	results := make([]sarifResult, 0, len(normalized))
	for _, d := range normalized {
		level := map[string]string{"error": "error", "warning": "warning", "info": "note", "hint": "note"}[string(d.Severity)]
		kind := "informational"
		if d.Severity == SeverityError || d.Severity == SeverityWarning {
			kind = "fail"
		}
		rng := d.Range
		if d.UTF16Range != nil {
			rng = *d.UTF16Range
		}
		res := sarifResult{
			RuleID: d.Code, RuleIndex: ruleIndex[d.Code], Level: level, Kind: kind,
			Message: sarifText{Text: d.Message},
			Locations: []sarifLocation{{
				PhysicalLocation: sarifPhysicalLocation{
					ArtifactLocation: sarifArtifactLocation{URI: sarifURI(d.Path)},
					Region: sarifRegion{
						StartLine: maxInt(rng.Start.Line, 1), StartColumn: maxInt(rng.Start.Column, 1),
						EndLine: maxInt(rng.End.Line, 1), EndColumn: maxInt(rng.End.Column, 1),
					},
				},
			}},
			Properties: sarifResultProps{Provider: d.Provider, ZilantSeverity: d.Severity},
		}
		if d.Fix != nil {
			editsByPath := map[string][]FixEdit{}
			pathOrder := []string{}
			for _, edit := range d.Fix.Edits {
				if _, ok := editsByPath[edit.Path]; !ok {
					pathOrder = append(pathOrder, edit.Path)
				}
				editsByPath[edit.Path] = append(editsByPath[edit.Path], edit)
			}
			sort.Strings(pathOrder)
			changes := make([]sarifArtifactChange, 0, len(pathOrder))
			for _, p := range pathOrder {
				edits := append([]FixEdit(nil), editsByPath[p]...)
				sort.SliceStable(edits, func(i, j int) bool {
					if c := edits[i].Range.Compare(edits[j].Range); c != 0 {
						return c < 0
					}
					return edits[i].NewText < edits[j].NewText
				})
				replacements := make([]sarifReplacement, 0, len(edits))
				for _, edit := range edits {
					er := edit.Range
					if edit.UTF16Range != nil {
						er = *edit.UTF16Range
					}
					replacements = append(replacements, sarifReplacement{
						DeletedRegion: sarifRegion{
							StartLine: maxInt(er.Start.Line, 1), StartColumn: maxInt(er.Start.Column, 1),
							EndLine: maxInt(er.End.Line, 1), EndColumn: maxInt(er.End.Column, 1),
						},
						InsertedContent: sarifInsertedContent{Text: edit.NewText},
					})
				}
				changes = append(changes, sarifArtifactChange{
					ArtifactLocation: sarifArtifactLocation{URI: sarifURI(p)},
					Replacements:     replacements,
				})
			}
			res.Fixes = []sarifFix{{
				Description: sarifText{Text: d.Fix.Title}, ArtifactChanges: changes,
				Properties: sarifFixProps{Applicability: d.Fix.Applicability},
			}}
		}
		results = append(results, res)
	}
	runProps := sarifRunProperties{
		Files: summary.Files, Diagnostics: summary.Diagnostics,
		BySeverity: sarifSeverityCounts{
			Error: summary.BySeverity[SeverityError], Warning: summary.BySeverity[SeverityWarning],
			Info: summary.BySeverity[SeverityInfo], Hint: summary.BySeverity[SeverityHint],
		},
		Fixable: summary.Fixable, FixesApplied: summary.FixesApplied,
	}
	doc := sarifLog{
		Schema:  "https://docs.oasis-open.org/sarif/sarif/v2.1.0/os/schemas/sarif-schema-2.1.0.json",
		Version: "2.1.0",
		Runs: []sarifRun{{
			Tool:       sarifTool{Driver: sarifDriver{Name: "zilant", Version: version, InformationURI: "https://github.com/asimmons91/zilant", Rules: sarifRules}},
			ColumnKind: "utf16CodeUnits",
			Results:    results,
			Properties: runProps,
		}},
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sarifURI(p string) string {
	if p == "" {
		return ""
	}
	// Relative paths stay relative; absolute Windows/POSIX paths become file URIs.
	norm := strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		return "file://" + escapeURIPath(norm)
	}
	if len(norm) >= 3 && norm[1] == ':' && norm[2] == '/' {
		return "file:///" + escapeURIPath(norm)
	}
	return escapeURIPath(norm)
}

func escapeURIPath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("-._~/:@!$&'()*+,;=", rune(c)) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// HumanOptions controls human diagnostic rendering.
type HumanOptions struct {
	Quiet bool
	Color bool
}

// Colorize applies ANSI SGR codes when enabled.
func Colorize(enabled bool, code, s string) string {
	if !enabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func SeverityColor(sev Severity) string {
	switch sev {
	case SeverityError:
		return "31"
	case SeverityWarning:
		return "33"
	case SeverityInfo:
		return "36"
	case SeverityHint:
		return "2"
	default:
		return "0"
	}
}

func SanitizeLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\r':
			b.WriteString("\\r")
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, "\\x%02x", r)
			} else if r == utf8.RuneError {
				b.WriteString("\\ufffd")
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func FormatDiagnostic(d Diagnostic, opts HumanOptions) string {
	path := SanitizeLine(d.Path)
	sev := string(d.Severity)
	if opts.Color {
		sev = Colorize(true, SeverityColor(d.Severity), sev)
	}
	code := "[" + d.Code + "]"
	if opts.Color {
		code = Colorize(true, "2", code)
	}
	line := fmt.Sprintf("%s:%d:%d: %s %s %s", path, maxInt(d.Range.Start.Line, 1), maxInt(d.Range.Start.Column, 1), sev, code, SanitizeLine(d.Message))
	if d.Fix != nil && !opts.Quiet {
		hint := " (fix available)"
		if d.Fix.Applicability == "unsafe" {
			hint = " (unsafe fix available)"
		}
		if opts.Color {
			hint = Colorize(true, "2", hint)
		}
		line += hint
	}
	return line
}

// FormatLintSummary renders the human summary line.
func FormatLintSummary(s Summary) string {
	if s.Diagnostics == 0 {
		return fmt.Sprintf("%d file(s) checked: no problems found.", s.Files)
	}
	return fmt.Sprintf("%d file(s) checked: %d error(s), %d warning(s), %d info, %d hint(s) (%d fixable).",
		s.Files, s.BySeverity[SeverityError], s.BySeverity[SeverityWarning], s.BySeverity[SeverityInfo], s.BySeverity[SeverityHint], s.Fixable)
}

// ConvertRangeToUTF16 converts a 1-based Unicode code-point range into a
// 1-based UTF-16 code-unit range using the source text.
func ConvertRangeToUTF16(r Range, src []byte) Range {
	if len(src) == 0 {
		return r
	}
	lines := splitLines(src)
	convertPos := func(p Pos) Pos {
		line := p.Line
		if line < 1 {
			line = 1
		}
		if line > len(lines) {
			return p
		}
		text := lines[line-1]
		col := p.Column
		if col < 1 {
			col = 1
		}
		units := 0
		idx := 0
		cp := 1
		for idx < len(text) && cp < col {
			r, size := utf8.DecodeRune(text[idx:])
			if size == 0 {
				break
			}
			n := utf16.RuneLen(r)
			if n < 0 {
				n = 1
			}
			units += n
			idx += size
			cp++
		}
		// Remaining characters between cp and col (if any) count as one UTF-16 unit each.
		return Pos{Line: line, Column: units + 1}
	}
	return Range{Start: convertPos(r.Start), End: convertPos(r.End)}
}

func splitLines(src []byte) [][]byte {
	var lines [][]byte
	start := 0
	// Exclude a leading UTF-8 BOM from line-1 columns (F09/D17).
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		start = 3
	}
	lineStart := start
	for i := start; i < len(src); i++ {
		if src[i] == '\n' {
			end := i
			if end > lineStart && src[end-1] == '\r' {
				end--
			}
			lines = append(lines, src[lineStart:end])
			lineStart = i + 1
		}
	}
	lines = append(lines, src[lineStart:])
	return lines
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
