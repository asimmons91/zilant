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
)

type ExpectedDiagnostic struct {
	Code     string `json:"code"`
	Provider string `json:"provider"`
}

type Expected struct {
	Outcome     string               `json:"outcome"`
	FullyParsed *bool                `json:"fullyParsed,omitempty"`
	Diagnostics []ExpectedDiagnostic `json:"diagnostics"`
}

type FixtureSpec struct {
	ID       string   `json:"id"`
	Path     string   `json:"path"`
	Kind     string   `json:"kind"`
	Features []string `json:"features"`
	Expected Expected `json:"expected"`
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
		if _, ok := manifestSet[f.Path]; !ok {
			return nil, fmt.Errorf("f13 fixture %q not manifested", f.Path)
		}
		switch f.Kind {
		case "rbs", "ruby-inline":
		default:
			return nil, fmt.Errorf("f13 fixture %q invalid kind %q", f.ID, f.Kind)
		}
		if f.Expected.Outcome != "accepted" && f.Expected.Outcome != "rejected" {
			return nil, fmt.Errorf("f13 fixture %q invalid outcome %q", f.ID, f.Expected.Outcome)
		}
		if len(f.Expected.Diagnostics) == 0 && f.Expected.Outcome == "rejected" {
			return nil, fmt.Errorf("f13 fixture %q rejected without expected diagnostics", f.ID)
		}
		for _, d := range f.Expected.Diagnostics {
			if !strings.HasPrefix(d.Code, "rbs/") || d.Provider != "rbs" {
				return nil, fmt.Errorf("f13 fixture %q invalid expected diagnostic %+v", f.ID, d)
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
		var diags []struct{ Code, Provider string }
		switch spec.Kind {
		case "rbs":
			pres, err := rbsparser.Parse(ctx, src, rbsparser.Options{Path: spec.Path})
			if err != nil {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: parse error: %v", spec.ID, err))
				continue
			}
			if pres.Tree == nil || pres.Tree.Reconstruct() != string(src) {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: RBS source not lossless", spec.ID))
			}
			fully = pres.FullyParsed
			for _, d := range pres.Diagnostics {
				diags = append(diags, struct{ Code, Provider string }{d.Code, d.Provider})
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
			for _, d := range ires.Diagnostics {
				diags = append(diags, struct{ Code, Provider string }{d.Code, d.Provider})
			}
		}
		if spec.Expected.FullyParsed != nil && fully != *spec.Expected.FullyParsed {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: fullyParsed=%v want %v", spec.ID, fully, *spec.Expected.FullyParsed))
		}
		if spec.Expected.Outcome == "accepted" && len(diags) != 0 {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: accepted fixture produced diagnostics %+v", spec.ID, diags))
		}
		if spec.Expected.Outcome == "rejected" {
			for _, want := range spec.Expected.Diagnostics {
				found := false
				for _, got := range diags {
					if got.Code == want.Code && got.Provider == want.Provider {
						found = true
						break
					}
				}
				if !found {
					res.Failures = append(res.Failures, fmt.Sprintf("%s: missing expected diagnostic %s/%s; got %+v", spec.ID, want.Provider, want.Code, diags))
				}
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
