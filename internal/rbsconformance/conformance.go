// Package rbsconformance validates and runs the committed offline F13 RBS and
// Zilant Inline RBS v1 fixture corpus/expectations and coverage report.
package rbsconformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/fixtures"
	"github.com/asimmons91/zilant/internal/inlinerbs"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/rbssyntax"
)

type ExpectedDiagnostic struct {
	Code        string `json:"code"`
	Provider    string `json:"provider"`
	Severity    string `json:"severity"`
	StartLine   int    `json:"startLine"`
	StartColumn int    `json:"startColumn"`
	EndLine     int    `json:"endLine"`
	EndColumn   int    `json:"endColumn"`
	StartOffset int    `json:"startOffset"`
	EndOffset   int    `json:"endOffset"`
}

type Expected struct {
	Outcome      string               `json:"outcome"`
	FullyParsed  *bool                `json:"fullyParsed"`
	Enabled      *bool                `json:"enabled,omitempty"`
	Declarations []string             `json:"declarations,omitempty"`
	Members      []string             `json:"members,omitempty"`
	Diagnostics  []ExpectedDiagnostic `json:"diagnostics"`
}

type FixtureSpec struct {
	ID              string   `json:"id"`
	Path            string   `json:"path"`
	Kind            string   `json:"kind"`
	Features        []string `json:"features"`
	MaxNestingDepth int      `json:"maxNestingDepth,omitempty"`
	Expected        Expected `json:"expected"`
}

type Corpus struct {
	SchemaVersion    int           `json:"schemaVersion"`
	ProfileID        string        `json:"profileId"`
	InlineDialect    string        `json:"inlineDialect"`
	RequiredFeatures []string      `json:"requiredFeatures"`
	Fixtures         []FixtureSpec `json:"fixtures"`
}

type Loaded struct {
	Root        string
	FixtureRoot string
	Manifest    fixtures.Manifest
	Corpus      Corpus
}

func Load(repoRoot string) (*Loaded, error) {
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	fixtureRoot := filepath.Join(root, "testdata", "fixtures", "f13")
	manifestPath := filepath.Join(fixtureRoot, "manifest.yaml")
	corpusPath := filepath.Join(fixtureRoot, "corpus.json")
	list, err := fixtures.ValidateManifest(fixtureRoot, manifestPath)
	if err != nil {
		return nil, fmt.Errorf("f13 manifest: %w", err)
	}
	mb, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	m, err := fixtures.ParseManifest(mb)
	if err != nil {
		return nil, err
	}
	cb, err := os.ReadFile(corpusPath)
	if err != nil {
		return nil, err
	}
	var c Corpus
	if err := metadata.DecodeStrict(cb, &c, false); err != nil {
		return nil, fmt.Errorf("f13 corpus.json: %w", err)
	}
	if c.SchemaVersion != 1 {
		return nil, fmt.Errorf("f13 corpus.json: unsupported schemaVersion %d", c.SchemaVersion)
	}
	if strings.TrimSpace(c.ProfileID) == "" || c.InlineDialect != "zilant-inline-rbs-v1" {
		return nil, fmt.Errorf("f13 corpus.json: invalid profileId/inlineDialect")
	}
	manifestSet := map[string]fixtures.Fixture{}
	for _, f := range list {
		manifestSet[f.Path] = f
	}
	if _, ok := manifestSet["corpus.json"]; !ok {
		return nil, fmt.Errorf("f13 manifest must manifest corpus.json")
	}
	seenID, seenPath := map[string]bool{}, map[string]bool{}
	featureSet := map[string]bool{}
	for _, rf := range c.RequiredFeatures {
		if strings.TrimSpace(rf) == "" {
			return nil, fmt.Errorf("f13 corpus has empty required feature")
		}
		if featureSet[rf] {
			return nil, fmt.Errorf("f13 duplicate required feature %q", rf)
		}
		featureSet[rf] = true
	}
	covered := map[string]bool{}
	for _, f := range c.Fixtures {
		if !strings.HasPrefix(f.ID, "F13-") || seenID[f.ID] {
			return nil, fmt.Errorf("f13 invalid/duplicate fixture id %q", f.ID)
		}
		seenID[f.ID] = true
		if seenPath[f.Path] {
			return nil, fmt.Errorf("f13 duplicate fixture path %q", f.Path)
		}
		seenPath[f.Path] = true
		mf, ok := manifestSet[f.Path]
		if !ok {
			return nil, fmt.Errorf("f13 fixture %q not manifested", f.Path)
		}
		switch f.Kind {
		case "rbs":
			if mf.Kind != "rbs" {
				return nil, fmt.Errorf("f13 fixture %q manifest kind %q does not match rbs", f.ID, mf.Kind)
			}
		case "ruby-inline":
			if mf.Kind != "ruby" {
				return nil, fmt.Errorf("f13 fixture %q manifest kind %q does not match ruby-inline", f.ID, mf.Kind)
			}
		default:
			return nil, fmt.Errorf("f13 fixture %q invalid kind %q", f.ID, f.Kind)
		}
		validOutcome := f.Expected.Outcome == "accepted" || f.Expected.Outcome == "inline" || f.Expected.Outcome == "rejected" || f.Expected.Outcome == "recovery"
		if !validOutcome {
			return nil, fmt.Errorf("f13 fixture %q invalid outcome %q", f.ID, f.Expected.Outcome)
		}
		if f.Expected.Outcome == "inline" && f.Kind != "ruby-inline" {
			return nil, fmt.Errorf("f13 fixture %q inline outcome requires ruby-inline kind", f.ID)
		}
		if f.Expected.FullyParsed == nil {
			return nil, fmt.Errorf("f13 fixture %q missing expected.fullyParsed", f.ID)
		}
		okOutcome := f.Expected.Outcome == "accepted" || f.Expected.Outcome == "inline"
		if okOutcome && !*f.Expected.FullyParsed {
			return nil, fmt.Errorf("f13 fixture %q accepted outcome requires fullyParsed=true", f.ID)
		}
		if !okOutcome && *f.Expected.FullyParsed {
			return nil, fmt.Errorf("f13 fixture %q rejected/recovery outcome requires fullyParsed=false", f.ID)
		}
		if !okOutcome && len(f.Expected.Diagnostics) == 0 {
			return nil, fmt.Errorf("f13 fixture %q rejected without expected diagnostics", f.ID)
		}
		if okOutcome && len(f.Expected.Diagnostics) != 0 {
			return nil, fmt.Errorf("f13 fixture %q accepted with expected diagnostics", f.ID)
		}
		for _, d := range f.Expected.Diagnostics {
			if d.Provider == "rbs" {
				if !strings.HasPrefix(d.Code, "rbs/") {
					return nil, fmt.Errorf("f13 fixture %q invalid rbs diagnostic %+v", f.ID, d)
				}
			} else if d.Provider == "syntax" {
				if d.Code != "syntax/invalid-utf8" {
					return nil, fmt.Errorf("f13 fixture %q invalid syntax diagnostic %+v", f.ID, d)
				}
			} else {
				return nil, fmt.Errorf("f13 fixture %q invalid expected diagnostic provider %+v", f.ID, d)
			}
			if d.Severity != "error" || d.StartLine < 1 || d.StartColumn < 1 || d.EndLine < d.StartLine || d.EndColumn < 1 || d.StartOffset < 0 || d.EndOffset < d.StartOffset {
				return nil, fmt.Errorf("f13 fixture %q invalid expected diagnostic range/severity %+v", f.ID, d)
			}
		}
		if len(f.Features) == 0 {
			return nil, fmt.Errorf("f13 fixture %q missing features", f.ID)
		}
		for _, feat := range f.Features {
			if !featureSet[feat] {
				return nil, fmt.Errorf("f13 fixture %q references unrequired feature %q", f.ID, feat)
			}
			covered[feat] = true
		}
	}
	var missing []string
	for _, rf := range c.RequiredFeatures {
		if !covered[rf] {
			missing = append(missing, rf)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("f13 uncovered required features: %s", strings.Join(missing, ", "))
	}
	return &Loaded{Root: root, FixtureRoot: fixtureRoot, Manifest: m, Corpus: c}, nil
}

type Result struct {
	Failures []string
	Checks   int
}

type actualDiagnostic struct {
	Code        string
	Provider    string
	Severity    string
	StartLine   int
	StartColumn int
	EndLine     int
	EndColumn   int
	StartOffset int
	EndOffset   int
}

func Verify(l *Loaded) Result {
	var res Result
	if l == nil {
		res.Failures = append(res.Failures, "nil f13 corpus")
		return res
	}
	ctx := context.Background()
	for _, spec := range l.Corpus.Fixtures {
		res.Checks++
		fullPath := filepath.Join(l.FixtureRoot, filepath.FromSlash(spec.Path))
		src, err := os.ReadFile(fullPath)
		if err != nil {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: read: %v", spec.ID, err))
			continue
		}
		var fully bool
		var enabled *bool
		var declNames []string
		var memberNames []string
		var diags []actualDiagnostic
		switch spec.Kind {
		case "rbs":
			pres, err := rbsparser.Parse(ctx, src, rbsparser.Options{Path: spec.Path, MaxNestingDepth: spec.MaxNestingDepth})
			if err != nil {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: parse error: %v", spec.ID, err))
				continue
			}
			if pres.Tree == nil || pres.Tree.Reconstruct() != string(src) {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: RBS source not lossless", spec.ID))
			}
			fully = pres.FullyParsed
			for _, d := range pres.Declarations {
				if d != nil {
					declNames = append(declNames, d.Name)
					for _, m := range d.Members {
						if m != nil && m.Name != "" {
							memberNames = append(memberNames, d.Name+"#"+m.Name)
						}
					}
				}
			}
			for _, d := range pres.Diagnostics {
				diags = append(diags, actualDiagnostic{d.Code, d.Provider, string(d.Severity), d.Range.Start.Line, d.Range.Start.Column, d.Range.End.Line, d.Range.End.Column, d.Range.StartOffset, d.Range.EndOffset})
			}
		case "ruby-inline":
			rr, err := parser.Parse(ctx, src, parser.Options{})
			if err != nil {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: ruby parse error: %v", spec.ID, err))
				continue
			}
			if rr.Tree.Reconstruct() != string(src) {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: Ruby source not lossless", spec.ID))
			}
			ires, err := inlinerbs.Extract(ctx, rr, inlinerbs.Options{Path: spec.Path})
			if err != nil {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: inline extract error: %v", spec.ID, err))
				continue
			}
			fully = ires.FullyParsed
			en := ires.Enabled
			enabled = &en
			for _, d := range ires.Declarations {
				if d != nil && d.Decl != nil {
					declNames = append(declNames, d.Decl.Name)
					for _, m := range d.Decl.Members {
						if m != nil && m.Name != "" {
							memberNames = append(memberNames, d.Decl.Name+"#"+m.Name)
						}
					}
				}
			}
			for _, d := range ires.Diagnostics {
				diags = append(diags, actualDiagnostic{d.Code, d.Provider, string(d.Severity), d.Range.Start.Line, d.Range.Start.Column, d.Range.End.Line, d.Range.End.Column, d.Range.StartOffset, d.Range.EndOffset})
			}
		}
		// Validate diagnostic catalog/range invariants and deterministic order.
		for _, d := range diags {
			if d.StartLine < 1 || d.StartColumn < 1 || d.EndLine < d.StartLine || d.EndColumn < 1 || d.StartOffset < 0 || d.EndOffset < d.StartOffset || d.EndOffset > len(src) {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: invalid diagnostic range %+v", spec.ID, d))
			}
			if d.Provider == "rbs" {
				if _, ok := rbssyntax.DiagnosticSpecs[d.Code]; !ok {
					res.Failures = append(res.Failures, fmt.Sprintf("%s: unknown rbs diagnostic code %q", spec.ID, d.Code))
				}
			} else if !(d.Provider == "syntax" && d.Code == "syntax/invalid-utf8") {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: unexpected diagnostic provider/code %s/%s", spec.ID, d.Provider, d.Code))
			}
		}
		if fully != *spec.Expected.FullyParsed {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: fullyParsed=%v want %v", spec.ID, fully, *spec.Expected.FullyParsed))
		}
		if spec.Expected.Enabled != nil && (enabled == nil || *enabled != *spec.Expected.Enabled) {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: enabled mismatch want=%v got=%v", spec.ID, *spec.Expected.Enabled, enabled))
		}
		for _, wantName := range spec.Expected.Declarations {
			found := false
			for _, got := range declNames {
				if got == wantName {
					found = true
					break
				}
			}
			if !found {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: missing expected declaration %q (got %v)", spec.ID, wantName, declNames))
			}
		}
		for _, wantMember := range spec.Expected.Members {
			found := false
			for _, got := range memberNames {
				if got == wantMember {
					found = true
					break
				}
			}
			if !found {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: missing expected member %q (got %v)", spec.ID, wantMember, memberNames))
			}
		}
		if spec.Expected.Outcome == "accepted" || spec.Expected.Outcome == "inline" {
			if len(diags) != 0 {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: accepted fixture produced diagnostics %+v", spec.ID, diags))
			}
			continue
		}
		if len(diags) != len(spec.Expected.Diagnostics) {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: diagnostic count=%d want %d (got=%+v)", spec.ID, len(diags), len(spec.Expected.Diagnostics), diags))
		}
		for i, want := range spec.Expected.Diagnostics {
			if i >= len(diags) {
				break
			}
			got := diags[i]
			if got.Code != want.Code || got.Provider != want.Provider || got.Severity != want.Severity || got.StartLine != want.StartLine || got.StartColumn != want.StartColumn || got.EndLine != want.EndLine || got.EndColumn != want.EndColumn || got.StartOffset != want.StartOffset || got.EndOffset != want.EndOffset {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: diagnostic[%d] got %+v want %+v", spec.ID, i, got, want))
			}
		}
	}
	return res
}

type FeatureCoverage struct {
	Fixtures []string `json:"fixtures"`
}

type Coverage struct {
	SchemaVersion      int                        `json:"schemaVersion"`
	ProfileID          string                     `json:"profileId"`
	InlineDialect      string                     `json:"inlineDialect"`
	FixtureCount       int                        `json:"fixtureCount"`
	FeatureCount       int                        `json:"featureCount"`
	Features           map[string]FeatureCoverage `json:"features"`
	AllFeaturesCovered bool                       `json:"allFeaturesCovered"`
}

func BuildCoverage(l *Loaded) Coverage {
	cov := Coverage{
		SchemaVersion: 1, ProfileID: l.Corpus.ProfileID, InlineDialect: l.Corpus.InlineDialect,
		FixtureCount: len(l.Corpus.Fixtures), FeatureCount: len(l.Corpus.RequiredFeatures),
		Features: map[string]FeatureCoverage{}, AllFeaturesCovered: true,
	}
	fixtureLists := map[string][]string{}
	for _, f := range l.Corpus.Fixtures {
		for _, feat := range f.Features {
			fixtureLists[feat] = append(fixtureLists[feat], f.ID)
		}
	}
	for _, feat := range l.Corpus.RequiredFeatures {
		ids := append([]string(nil), fixtureLists[feat]...)
		sort.Strings(ids)
		cov.Features[feat] = FeatureCoverage{Fixtures: ids}
		if len(ids) == 0 {
			cov.AllFeaturesCovered = false
		}
	}
	return cov
}

func MarshalCoverage(c Coverage) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func LoadAndVerify(repoRoot string) (*Loaded, Result, error) {
	l, err := Load(repoRoot)
	if err != nil {
		return nil, Result{}, err
	}
	res := Verify(l)
	return l, res, nil
}
