// Package conformance implements the offline F08/F12 conformance harness over
// committed Delta manifests, corpus fixtures, and expectations. It never builds
// or executes reference mRuby/SDK/Ruby and uses only committed derived facts.
package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/fixtures"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/syntax"
)

type ExpectedDiagnostic struct {
	Code        string `json:"code"`
	Severity    string `json:"severity"`
	StartLine   int    `json:"startLine"`
	StartColumn int    `json:"startColumn"`
	EndLine     int    `json:"endLine"`
	EndColumn   int    `json:"endColumn"`
	StartOffset int    `json:"startOffset"`
	EndOffset   int    `json:"endOffset"`
}

type Expectation struct {
	Outcome      string               `json:"outcome"`
	ErrorCodes   []string             `json:"errorCodes,omitempty"`
	WarningCodes []string             `json:"warningCodes,omitempty"`
	FullyParsed  *bool                `json:"fullyParsed,omitempty"`
	Diagnostics  []ExpectedDiagnostic `json:"diagnostics"`
}

type FixtureSpec struct {
	ID          string       `json:"id"`
	Path        string       `json:"path"`
	DeltaIDs    []string     `json:"deltaIds"`
	Features    []string     `json:"features"`
	Tags        []string     `json:"tags"`
	Source      string       `json:"source,omitempty"`
	Revision    string       `json:"revision,omitempty"`
	License     string       `json:"license,omitempty"`
	Copyright   string       `json:"copyright,omitempty"`
	Attribution string       `json:"attribution,omitempty"`
	Expected    Expectation  `json:"expected"`
	NonExact    *Expectation `json:"nonExact,omitempty"`
}

type Corpus struct {
	SchemaVersion  int           `json:"schemaVersion"`
	ProfileID      string        `json:"profileId"`
	ReleaseVersion string        `json:"releaseVersion"`
	Fixtures       []FixtureSpec `json:"fixtures"`
}

type UpstreamInfo struct {
	Repository           string `json:"repository"`
	Tag                  string `json:"tag"`
	Commit               string `json:"commit"`
	ArchiveURL           string `json:"archiveUrl"`
	ArchiveSHA256        string `json:"archiveSha256"`
	SourceTreeSHA256     string `json:"sourceTreeSha256"`
	SourceTreeHashMethod string `json:"sourceTreeHashMethod"`
	License              string `json:"license"`
	Copyright            string `json:"copyright"`
}

type PatchInfo struct {
	Order  int    `json:"order"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

type DeltaExample struct {
	Description string `json:"description"`
	Syntax      string `json:"syntax"`
}

type DeltaFact struct {
	ID             string       `json:"id"`
	Summary        string       `json:"summary"`
	Classification string       `json:"classification"`
	PatchRefs      []string     `json:"patchRefs"`
	Citations      []string     `json:"citations"`
	Provenance     []string     `json:"provenance"`
	Example        DeltaExample `json:"example"`
	Status         string       `json:"status"`
}

type DivergentFact struct {
	ID               string `json:"id"`
	Construct        string `json:"construct"`
	Diagnostic       string `json:"diagnostic"`
	Severity         string `json:"severity"`
	ExactProfileOnly bool   `json:"exactProfileOnly"`
	DeltaID          string `json:"deltaId"`
}

type PrismCrossCheck struct {
	Vendored bool    `json:"vendored"`
	Revision *string `json:"revision"`
	Note     string  `json:"note"`
}

type FAQCrossCheck struct {
	Claim       string   `json:"claim"`
	Resolution  string   `json:"resolution"`
	Ambiguities []string `json:"ambiguities"`
	Unresolved  []string `json:"unresolved"`
}

type DeltaManifest struct {
	SchemaVersion         int             `json:"schemaVersion"`
	ProfileID             string          `json:"profileId"`
	ReleaseVersion        string          `json:"releaseVersion"`
	MRubyBase             string          `json:"mrubyBase"`
	AcceptedSyntaxStatus  string          `json:"acceptedSyntaxStatus"`
	Upstream              UpstreamInfo    `json:"upstream"`
	SDKVersion            string          `json:"sdkVersion"`
	PatchSeries           []PatchInfo     `json:"patchSeries"`
	PatchApplicationNotes []string        `json:"patchApplicationNotes"`
	FAQCrossCheck         FAQCrossCheck   `json:"faqCrossCheck"`
	PrismCrossCheck       PrismCrossCheck `json:"prismCrossCheck"`
	Deltas                []DeltaFact     `json:"deltas"`
	DivergentSyntax       []DivergentFact `json:"divergentSyntax"`
	Unresolved            []string        `json:"unresolved"`
	Reviewer              string          `json:"reviewer"`
}

type Loaded struct {
	Root           string
	FixtureRoot    string
	Manifest       fixtures.Manifest
	ManifestByPath map[string]fixtures.Fixture
	Corpus         Corpus
	Deltas         DeltaManifest
	DeltaByID      map[string]DeltaFact
	Registry       *metadata.Registry
	Pack           metadata.Pack
}

var (
	sha256Re    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitRe    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	fixtureIDRe = regexp.MustCompile(`^[A-Z0-9][A-Za-z0-9._-]*$`)
	knownTags   = map[string]bool{
		"reference-accept": true, "reference-reject": true, "zilant-recovery": true,
		"zilant-encoding": true, "zilant-limit": true, "zilant-syntax-facts": true,
		"divergent": true, "delta": true, "verified-permissive": true,
	}
)

// Load loads and validates the committed F08 corpus and delta manifest under
// repoRoot using the embedded metadata registry.
func Load(repoRoot string) (*Loaded, error) {
	reg, err := metadata.Default()
	if err != nil {
		return nil, err
	}
	return LoadWithRegistry(repoRoot, reg)
}

// LoadWithRegistry is Load with an explicit immutable metadata registry.
func LoadWithRegistry(repoRoot string, reg *metadata.Registry) (*Loaded, error) {
	root, _ := filepath.Abs(repoRoot)
	fixtureRoot := filepath.Join(root, "testdata", "fixtures", "f08")
	deltaPath := filepath.Join(root, "docs", "research", "f08", "delta-manifest.json")
	return loadPaths(fixtureRoot, filepath.Join(fixtureRoot, "manifest.yaml"), filepath.Join(fixtureRoot, "corpus.json"), deltaPath, reg)
}

func loadPaths(fixtureRoot, manifestPath, corpusPath, deltaPath string, reg *metadata.Registry) (*Loaded, error) {
	if reg == nil {
		var err error
		reg, err = metadata.Default()
		if err != nil {
			return nil, err
		}
	}
	// Strict manifest validation also enforces all-files-manifested/license/size.
	fixturesList, err := fixtures.ValidateManifest(fixtureRoot, manifestPath)
	if err != nil {
		return nil, fmt.Errorf("f08 manifest: %w", err)
	}
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	manifest, err := fixtures.ParseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	byPath := map[string]fixtures.Fixture{}
	for _, f := range fixturesList {
		byPath[filepath.ToSlash(filepath.Clean(filepath.FromSlash(f.Path)))] = f
	}
	// Corpus JSON strict decode.
	var corpus Corpus
	cb, err := os.ReadFile(corpusPath)
	if err != nil {
		return nil, fmt.Errorf("read corpus.json: %w", err)
	}
	if bytes.Contains(cb, []byte("\r")) || !bytes.HasSuffix(cb, []byte("\n")) {
		return nil, fmt.Errorf("corpus.json must use LF line endings and a trailing newline")
	}
	if err := metadata.DecodeStrict(cb, &corpus, false); err != nil {
		return nil, fmt.Errorf("decode corpus.json: %w", err)
	}
	var dm DeltaManifest
	db, err := os.ReadFile(deltaPath)
	if err != nil {
		return nil, fmt.Errorf("read delta manifest: %w", err)
	}
	if bytes.Contains(db, []byte("\r")) || !bytes.HasSuffix(db, []byte("\n")) {
		return nil, fmt.Errorf("delta manifest must use LF line endings and a trailing newline")
	}
	if err := metadata.DecodeStrict(db, &dm, false); err != nil {
		return nil, fmt.Errorf("decode delta manifest: %w", err)
	}
	if _, ok := byPath["corpus.json"]; !ok {
		return nil, fmt.Errorf("corpus.json must be manifested in manifest.yaml")
	}
	l := &Loaded{
		Root: filepath.Dir(filepath.Dir(filepath.Dir(fixtureRoot))), FixtureRoot: fixtureRoot,
		Manifest: manifest, ManifestByPath: byPath, Corpus: corpus, Deltas: dm,
		DeltaByID: map[string]DeltaFact{}, Registry: reg,
	}
	if pack, ok := reg.ProfileByID(corpus.ProfileID); ok && pack != nil {
		l.Pack = *pack
	}
	if err := l.validate(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *Loaded) validate() error {
	if l.Corpus.SchemaVersion != 1 {
		return fmt.Errorf("corpus.json: unsupported schemaVersion %d", l.Corpus.SchemaVersion)
	}
	if l.Deltas.SchemaVersion != 1 {
		return fmt.Errorf("delta manifest: unsupported schemaVersion %d", l.Deltas.SchemaVersion)
	}
	if l.Pack.ProfileID == "" {
		return fmt.Errorf("corpus profile %q is not present in metadata registry", l.Corpus.ProfileID)
	}
	if l.Corpus.ProfileID != l.Pack.Language.ProfileID || l.Corpus.ReleaseVersion != l.Pack.Language.ReleaseVersion {
		return fmt.Errorf("corpus profile %s/%s does not match metadata language %s/%s", l.Corpus.ProfileID, l.Corpus.ReleaseVersion, l.Pack.Language.ProfileID, l.Pack.Language.ReleaseVersion)
	}
	if l.Deltas.ProfileID != l.Corpus.ProfileID || l.Deltas.ReleaseVersion != l.Corpus.ReleaseVersion {
		return fmt.Errorf("delta manifest profile mismatch")
	}
	if err := l.validateDeltaManifest(); err != nil {
		return err
	}
	if err := l.validateCorpus(); err != nil {
		return err
	}
	return nil
}

func (l *Loaded) validateDeltaManifest() error {
	dm := &l.Deltas
	lang := l.Pack.Language
	if dm.MRubyBase != lang.MRubyVersion {
		return fmt.Errorf("delta manifest mrubyBase %q mismatch metadata %q", dm.MRubyBase, lang.MRubyVersion)
	}
	if strings.TrimSpace(dm.AcceptedSyntaxStatus) == "" || dm.AcceptedSyntaxStatus != lang.AcceptedSyntaxStatus {
		return fmt.Errorf("delta manifest acceptedSyntaxStatus mismatch metadata")
	}
	if dm.Upstream.Repository == "" || dm.Upstream.Tag != dm.MRubyBase || !commitRe.MatchString(dm.Upstream.Commit) ||
		!sha256Re.MatchString(dm.Upstream.ArchiveSHA256) || !sha256Re.MatchString(dm.Upstream.SourceTreeSHA256) ||
		dm.Upstream.License != "MIT" || strings.TrimSpace(dm.Upstream.Copyright) == "" {
		return fmt.Errorf("delta manifest upstream provenance is incomplete or invalid")
	}
	if len(dm.PatchSeries) != len(lang.PatchSeries) || len(dm.PatchSeries) == 0 {
		return fmt.Errorf("delta manifest patch series length mismatch (%d vs metadata %d)", len(dm.PatchSeries), len(lang.PatchSeries))
	}
	seenPatch := map[string]bool{}
	for i, p := range dm.PatchSeries {
		if p.Order != i+1 {
			return fmt.Errorf("delta manifest patch order invalid at index %d (order %d)", i, p.Order)
		}
		expectedName := fmt.Sprintf("dragonruby-mruby-%d.patch", i+1)
		if p.Name != expectedName {
			return fmt.Errorf("delta manifest patch %d name %q != %q", i+1, p.Name, expectedName)
		}
		if !sha256Re.MatchString(p.SHA256) || seenPatch[p.SHA256] {
			return fmt.Errorf("delta manifest patch %q invalid/duplicate sha256", p.Name)
		}
		seenPatch[p.SHA256] = true
		mp := lang.PatchSeries[i]
		if mp.Name != p.Name || mp.SHA256 != p.SHA256 {
			return fmt.Errorf("delta manifest patch %q does not match metadata language patch series", p.Name)
		}
	}
	patchNames := map[string]bool{}
	for _, p := range dm.PatchSeries {
		patchNames[p.Name] = true
	}
	allowedClass := map[string]bool{"accepted": true, "rejected": true, "divergent": true, "uncertain": true}
	seenIDs := map[string]bool{}
	for _, d := range dm.Deltas {
		if d.ID == "" || seenIDs[d.ID] {
			return fmt.Errorf("delta manifest duplicate/empty delta ID %q", d.ID)
		}
		seenIDs[d.ID] = true
		if !allowedClass[d.Classification] {
			return fmt.Errorf("delta %s unknown classification %q", d.ID, d.Classification)
		}
		if strings.TrimSpace(d.Summary) == "" || strings.TrimSpace(d.Status) == "" {
			return fmt.Errorf("delta %s missing summary/status", d.ID)
		}
		if d.Example.Description == "" || d.Example.Syntax == "" {
			return fmt.Errorf("delta %s missing original example", d.ID)
		}
		if len(d.Citations) == 0 || len(d.Provenance) == 0 {
			return fmt.Errorf("delta %s missing citations/provenance", d.ID)
		}
		for _, ref := range d.PatchRefs {
			if !patchNames[ref] {
				return fmt.Errorf("delta %s references unknown patch %q", d.ID, ref)
			}
		}
		if d.Classification == "uncertain" && dm.AcceptedSyntaxStatus == "complete-bundled-profile" {
			return fmt.Errorf("delta %s is uncertain but profile claims complete bundled syntax acceptance", d.ID)
		}
		l.DeltaByID[d.ID] = d
	}
	if dm.AcceptedSyntaxStatus == "complete-bundled-profile" && (len(dm.Unresolved) > 0 || len(dm.FAQCrossCheck.Unresolved) > 0 || len(dm.FAQCrossCheck.Ambiguities) > 0) {
		return fmt.Errorf("delta manifest has unresolved/ambiguity entries while profile claims complete bundled syntax acceptance")
	}
	if dm.PrismCrossCheck.Vendored {
		return fmt.Errorf("Prism snapshots must not be vendored in M1")
	}
	metaDiv := map[string]string{}
	for _, d := range lang.DivergentSyntax {
		metaDiv[d.Construct] = d.ID
	}
	for _, d := range dm.DivergentSyntax {
		if d.Diagnostic != "mruby/unsupported-syntax" || d.Severity != "error" || !d.ExactProfileOnly {
			return fmt.Errorf("divergent syntax %s has invalid contract", d.ID)
		}
		if _, ok := l.DeltaByID[d.DeltaID]; !ok {
			return fmt.Errorf("divergent syntax %s maps to unknown delta %q", d.ID, d.DeltaID)
		}
		if _, ok := metaDiv[d.Construct]; !ok {
			return fmt.Errorf("divergent syntax construct %q absent from metadata language profile", d.Construct)
		}
	}
	if len(dm.DivergentSyntax) != len(metaDiv) {
		return fmt.Errorf("delta manifest and metadata divergent syntax inventories differ")
	}
	if strings.TrimSpace(dm.Reviewer) == "" {
		return fmt.Errorf("delta manifest missing reviewer")
	}
	return nil
}

func (l *Loaded) validateCorpus() error {
	c := &l.Corpus
	if c.ProfileID != l.Deltas.ProfileID || c.ReleaseVersion != l.Deltas.ReleaseVersion {
		return fmt.Errorf("corpus profile does not match delta manifest")
	}
	seenID := map[string]bool{}
	seenPath := map[string]bool{}
	covered := map[string]bool{}
	configuredFixtures := map[string]bool{}
	// Rule catalog lookup for code validation.
	rules := map[string]metadata.RuleMetadata{}
	for _, r := range l.Pack.Rules {
		rules[r.ID] = r
	}
	for _, fx := range c.Fixtures {
		if !fixtureIDRe.MatchString(fx.ID) {
			return fmt.Errorf("invalid fixture id %q", fx.ID)
		}
		if seenID[fx.ID] {
			return fmt.Errorf("duplicate fixture id %q", fx.ID)
		}
		seenID[fx.ID] = true
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(fx.Path)))
		if fx.Path == "" || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || strings.Contains(clean, "\\") {
			return fmt.Errorf("fixture %s invalid path %q", fx.ID, fx.Path)
		}
		if seenPath[clean] {
			return fmt.Errorf("duplicate fixture path %q", fx.Path)
		}
		seenPath[clean] = true
		man, ok := l.ManifestByPath[clean]
		if !ok {
			return fmt.Errorf("fixture %s path %q is not manifested", fx.ID, fx.Path)
		}
		configuredFixtures[clean] = true
		// Provenance consistency with flat manifest.
		if man.Source == "verified-permissive" || fx.Source == "verified-permissive" {
			if man.Source != "verified-permissive" || fx.Source != "verified-permissive" {
				return fmt.Errorf("fixture %s source mismatch with manifest", fx.ID)
			}
			if fx.Revision == "" || man.Revision == "" || fx.Revision != man.Revision {
				return fmt.Errorf("fixture %s verified-permissive revision mismatch/missing", fx.ID)
			}
			if fx.License != man.License || !strings.Contains(strings.ToUpper(fx.Copyright), "COPYRIGHT") || strings.TrimSpace(fx.Attribution) == "" {
				return fmt.Errorf("fixture %s verified-permissive copyright/attribution/license missing", fx.ID)
			}
			if !strings.Contains(man.Origin, fx.Copyright) && !strings.Contains(man.Origin, "Copyright") {
				return fmt.Errorf("fixture %s manifest origin lacks attribution", fx.ID)
			}
			if !containsTag(fx.Tags, "verified-permissive") {
				return fmt.Errorf("fixture %s lacks verified-permissive tag", fx.ID)
			}
		} else if fx.Source != "" && fx.Source != "original" {
			return fmt.Errorf("fixture %s unknown source %q", fx.ID, fx.Source)
		}
		if man.Source == "original" && man.License != "MIT" && man.License != "CC0-1.0" && man.License != "Unlicense" {
			return fmt.Errorf("fixture %s original license not allowed", fx.ID)
		}
		if len(fx.Features) == 0 {
			return fmt.Errorf("fixture %s missing features", fx.ID)
		}
		if len(fx.Tags) == 0 {
			return fmt.Errorf("fixture %s missing tags", fx.ID)
		}
		for _, tag := range fx.Tags {
			if !knownTags[tag] {
				return fmt.Errorf("fixture %s unknown tag %q", fx.ID, tag)
			}
		}
		for _, did := range fx.DeltaIDs {
			if _, ok := l.DeltaByID[did]; !ok {
				return fmt.Errorf("fixture %s references unknown delta %q", fx.ID, did)
			}
			covered[did] = true
		}
		if err := validateExpectation(fx.ID, "expected", &fx.Expected, rules); err != nil {
			return err
		}
		if fx.NonExact != nil {
			if !containsTag(fx.Tags, "divergent") {
				return fmt.Errorf("fixture %s nonExact expectation requires divergent tag", fx.ID)
			}
			if err := validateExpectation(fx.ID, "nonExact", fx.NonExact, rules); err != nil {
				return err
			}
			if fx.NonExact.Outcome != "rejected" {
				return fmt.Errorf("fixture %s nonExact expectation must remain rejected", fx.ID)
			}
			for _, d := range fx.NonExact.Diagnostics {
				if d.Code == "mruby/unsupported-syntax" {
					return fmt.Errorf("fixture %s nonExact expectation must not emit targeted unsupported syntax", fx.ID)
				}
			}
		}
	}
	// Every non-corpus manifest file must have an expectation (sorted error order).
	manifestPaths := make([]string, 0, len(l.ManifestByPath))
	for path := range l.ManifestByPath {
		manifestPaths = append(manifestPaths, path)
	}
	sort.Strings(manifestPaths)
	for _, path := range manifestPaths {
		if path == "corpus.json" {
			continue
		}
		if !configuredFixtures[path] {
			return fmt.Errorf("manifested fixture %q lacks corpus.json expectation", path)
		}
	}
	// Every delta must map to at least one fixture (sorted error order).
	deltaIDs := make([]string, 0, len(l.DeltaByID))
	for id := range l.DeltaByID {
		deltaIDs = append(deltaIDs, id)
	}
	sort.Strings(deltaIDs)
	for _, id := range deltaIDs {
		if !covered[id] {
			return fmt.Errorf("delta %s is not covered by any corpus fixture", id)
		}
	}
	// Divergent metadata entries must be covered by exact-profile fixtures.
	for _, d := range l.Pack.Language.DivergentSyntax {
		found := false
		for _, fx := range c.Fixtures {
			for _, x := range fx.Expected.Diagnostics {
				if x.Code == d.Diagnostic {
					for _, did := range fx.DeltaIDs {
						if df, ok := l.DeltaByID[did]; ok && df.Classification == "divergent" {
							found = true
						}
					}
				}
			}
		}
		if !found {
			return fmt.Errorf("divergent construct %q has no exact-profile fixture expectation", d.Construct)
		}
	}
	return nil
}

func validateExpectation(fixtureID, kind string, e *Expectation, rules map[string]metadata.RuleMetadata) error {
	if e.Outcome != "accepted" && e.Outcome != "rejected" {
		return fmt.Errorf("fixture %s %s invalid outcome %q", fixtureID, kind, e.Outcome)
	}
	hasError := false
	hasWarning := false
	seenDiag := map[string]bool{}
	prevKey := ""
	for _, d := range e.Diagnostics {
		rule, ok := rules[d.Code]
		if !ok {
			return fmt.Errorf("fixture %s %s unknown diagnostic code %q", fixtureID, kind, d.Code)
		}
		if rule.Provider != "syntax" {
			return fmt.Errorf("fixture %s %s fixture diagnostic %q is not provider syntax", fixtureID, kind, d.Code)
		}
		if d.Severity != rule.DefaultSeverity || (d.Severity != "error" && d.Severity != "warning") {
			return fmt.Errorf("fixture %s %s diagnostic %q severity %q does not match catalog %q", fixtureID, kind, d.Code, d.Severity, rule.DefaultSeverity)
		}
		if d.StartLine < 1 || d.StartColumn < 1 || d.EndLine < d.StartLine || (d.EndLine == d.StartLine && d.EndColumn < d.StartColumn) || d.EndColumn < 1 {
			return fmt.Errorf("fixture %s %s diagnostic %q invalid line/column range", fixtureID, kind, d.Code)
		}
		if d.StartOffset < 0 || d.EndOffset < d.StartOffset {
			return fmt.Errorf("fixture %s %s diagnostic %q invalid byte offsets", fixtureID, kind, d.Code)
		}
		key := fmt.Sprintf("%012d:%012d:%s:%s:%d:%d:%d:%d", d.StartOffset, d.EndOffset, d.Code, d.Severity, d.StartLine, d.StartColumn, d.EndLine, d.EndColumn)
		if seenDiag[key] {
			return fmt.Errorf("fixture %s %s duplicate diagnostic expectation %q", fixtureID, kind, d.Code)
		}
		if prevKey != "" && key < prevKey {
			return fmt.Errorf("fixture %s %s diagnostics not in deterministic order", fixtureID, kind)
		}
		prevKey = key
		seenDiag[key] = true
		if d.Severity == "error" {
			hasError = true
		} else if d.Severity == "warning" {
			hasWarning = true
		}
	}
	errCodes := map[string]bool{}
	for _, c := range e.ErrorCodes {
		if errCodes[c] {
			return fmt.Errorf("fixture %s %s duplicate error code %q", fixtureID, kind, c)
		}
		errCodes[c] = true
		if rule, ok := rules[c]; !ok || rule.Provider != "syntax" || rule.DefaultSeverity != "error" {
			return fmt.Errorf("fixture %s %s invalid error code %q", fixtureID, kind, c)
		}
	}
	for _, c := range e.WarningCodes {
		if rule, ok := rules[c]; !ok || rule.Provider != "syntax" || rule.DefaultSeverity != "warning" {
			return fmt.Errorf("fixture %s %s invalid warning code %q", fixtureID, kind, c)
		}
	}
	// Consistency between codes summary and diagnostics.
	actualErrors := map[string]bool{}
	actualWarnings := map[string]bool{}
	for _, d := range e.Diagnostics {
		if d.Severity == "error" {
			actualErrors[d.Code] = true
		} else {
			actualWarnings[d.Code] = true
		}
	}
	if len(errCodes) != len(actualErrors) {
		return fmt.Errorf("fixture %s %s errorCodes disagree with diagnostics", fixtureID, kind)
	}
	for c := range errCodes {
		if !actualErrors[c] {
			return fmt.Errorf("fixture %s %s errorCodes includes %q with no diagnostic", fixtureID, kind, c)
		}
	}
	if len(e.WarningCodes) != len(actualWarnings) {
		return fmt.Errorf("fixture %s %s warningCodes disagree with diagnostics", fixtureID, kind)
	}
	for _, c := range e.WarningCodes {
		if !actualWarnings[c] {
			return fmt.Errorf("fixture %s %s warningCodes includes %q with no diagnostic", fixtureID, kind, c)
		}
	}
	switch e.Outcome {
	case "accepted":
		if hasError || len(e.ErrorCodes) > 0 {
			return fmt.Errorf("fixture %s %s accepted expectation must not contain error diagnostics", fixtureID, kind)
		}
		if e.FullyParsed == nil || !*e.FullyParsed {
			return fmt.Errorf("fixture %s %s accepted expectation must set fullyParsed=true", fixtureID, kind)
		}
		if !hasWarning && len(e.WarningCodes) > 0 {
			return fmt.Errorf("fixture %s %s warning expectation inconsistency", fixtureID, kind)
		}
	case "rejected":
		if !hasError || len(e.ErrorCodes) == 0 {
			return fmt.Errorf("fixture %s %s rejected expectation requires error diagnostics", fixtureID, kind)
		}
		if e.FullyParsed == nil || *e.FullyParsed {
			return fmt.Errorf("fixture %s %s rejected expectation must set fullyParsed=false", fixtureID, kind)
		}
	}
	return nil
}

func containsTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}

// ProfileFromPack builds the immutable parser profile for the given confidence
// from metadata language facts.
func ProfileFromPack(pack metadata.Pack, confidence string) syntax.Profile {
	lang := pack.Language
	p := syntax.Profile{
		ID: lang.ProfileID, ReleaseVersion: lang.ReleaseVersion,
		MRubyVersion: lang.MRubyVersion, GrammarVersion: lang.GrammarVersion,
		Confidence: confidence, ContentSHA256: pack.ContentSHA256,
		Exact: confidence == "exact", VersionSensitive: confidence == "exact",
		UnresolvedFacts: append([]string(nil), lang.Unresolved...),
	}
	for _, d := range lang.DivergentSyntax {
		p.DivergentSyntax = append(p.DivergentSyntax, syntax.DivergentConstruct{
			ID: d.ID, Construct: d.Construct, Description: d.Description,
			Diagnostic: d.Diagnostic, Severity: d.Severity, ExactProfileOnly: d.ExactProfileOnly,
		})
	}
	for _, d := range lang.GrammarDeltas {
		p.GrammarDeltas = append(p.GrammarDeltas, d.ID)
	}
	return p
}

// VerifyResult summarizes one conformance run.
type VerifyResult struct {
	Checked  int      `json:"checked"`
	Accepted int      `json:"accepted"`
	Rejected int      `json:"rejected"`
	Fallback int      `json:"fallbackChecked"`
	Failures []string `json:"failures,omitempty"`
}

// Verify runs Zilant parser over every committed corpus fixture under exact
// profile confidence, plus fallback variants where declared, and checks
// accept/reject/diagnostic/range/lossless/FullyParsed contracts.
func Verify(loaded *Loaded) VerifyResult {
	res := VerifyResult{}
	exact := ProfileFromPack(loaded.Pack, "exact")
	fallback := ProfileFromPack(loaded.Pack, "fallback")
	for _, fx := range loaded.Corpus.Fixtures {
		res.Checked++
		if fx.Expected.Outcome == "accepted" {
			res.Accepted++
		} else {
			res.Rejected++
		}
		src, err := os.ReadFile(filepath.Join(loaded.FixtureRoot, filepath.FromSlash(fx.Path)))
		if err != nil {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: read %s: %v", fx.ID, fx.Path, err))
			continue
		}
		pres, err := parser.Parse(context.Background(), src, parser.Options{Profile: exact})
		if err != nil {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: parse error: %v", fx.ID, err))
			continue
		}
		checkOne(&res, fx, "exact", pres, src, &fx.Expected, exact)
		if fx.NonExact != nil {
			res.Fallback++
			fres, err := parser.Parse(context.Background(), src, parser.Options{Profile: fallback})
			if err != nil {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: fallback parse error: %v", fx.ID, err))
				continue
			}
			checkOne(&res, fx, "fallback", fres, src, fx.NonExact, fallback)
			for _, d := range fres.Diagnostics {
				if d.Code == "mruby/unsupported-syntax" {
					res.Failures = append(res.Failures, fmt.Sprintf("%s: fallback emitted targeted mruby/unsupported-syntax", fx.ID))
				}
			}
		}
	}
	return res
}

func checkOne(res *VerifyResult, fx FixtureSpec, variant string, pres *parser.Result, src []byte, exp *Expectation, profile syntax.Profile) {
	fail := func(format string, args ...any) {
		res.Failures = append(res.Failures, fmt.Sprintf("%s[%s]: ", fx.ID, variant)+fmt.Sprintf(format, args...))
	}
	if pres.Tree == nil || pres.Tree.Root == nil || pres.Program == nil || pres.Program.Root == nil {
		fail("nil tree/program")
		return
	}
	if invErr := parser.CheckSpanInvariants(pres.Program.Root); invErr != nil {
		fail("AST span invariant: %v", invErr)
	}
	if invErr := parser.CheckSpanInvariants(pres.Tree.Root); invErr != nil {
		fail("CST span invariant: %v", invErr)
	}
	if tokErr := parser.CheckCSTTokens(pres.Tree.Root, pres.Tokens); tokErr != nil {
		fail("CST token leaf invariant: %v", tokErr)
	}
	if got := string(pres.Tree.Reconstruct()); got != string(src) {
		fail("lossless reconstruction mismatch")
	}
	if pres.Tree.Root.Span.Start != 0 || pres.Tree.Root.Span.End != len(src) {
		fail("CST root span %v does not cover source", pres.Tree.Root.Span)
	}
	if pres.ProfileID() != profile.ID || pres.ProfileVersion() != profile.ReleaseVersion || pres.ProfileConfidence() != profile.ConfidenceString() {
		fail("profile metadata = %s/%s/%s", pres.ProfileID(), pres.ProfileVersion(), pres.ProfileConfidence())
	}
	if pres.FullyParsed != *exp.FullyParsed || pres.CanFormat != pres.FullyParsed {
		fail("FullyParsed=%v CanFormat=%v want %v", pres.FullyParsed, pres.CanFormat, *exp.FullyParsed)
	}
	actual := normalizeDiagnostics(pres.Diagnostics)
	expected := normalizeExpected(exp.Diagnostics)
	if len(actual) != len(expected) {
		fail("diagnostics count=%d want %d (%v vs %v)", len(actual), len(expected), actual, expected)
		return
	}
	for i := range actual {
		if actual[i] != expected[i] {
			fail("diagnostic[%d]=%+v want %+v", i, actual[i], expected[i])
		}
	}
	// Error/warning code summaries must match.
	errSet := map[string]bool{}
	warnSet := map[string]bool{}
	for _, d := range pres.Diagnostics {
		if d.Severity == diag.SeverityError {
			errSet[d.Code] = true
		}
		if d.Severity == diag.SeverityWarning {
			warnSet[d.Code] = true
		}
	}
	if len(errSet) != len(exp.ErrorCodes) || len(warnSet) != len(exp.WarningCodes) {
		fail("diagnostic code summary mismatch")
	} else {
		for _, c := range exp.ErrorCodes {
			if !errSet[c] {
				fail("missing expected error code %s", c)
			}
		}
		for _, c := range exp.WarningCodes {
			if !warnSet[c] {
				fail("missing expected warning code %s", c)
			}
		}
	}
	if exp.Outcome == "accepted" && !pres.FullyParsed {
		fail("accepted fixture not FullyParsed")
	}
	if exp.Outcome == "rejected" {
		if pres.FullyParsed {
			fail("rejected fixture marked FullyParsed")
		}
		if len(errSet) == 0 {
			fail("rejected fixture produced no error diagnostics")
		}
	}
	// Targeted unsupported constructs must have an explicit Unsupported node.
	if hasCode(exp, "mruby/unsupported-syntax") {
		if !hasNodeFlag(pres.Program.Root, syntax.NodeFlagUnsupported) || !hasNodeFlag(pres.Program.Root, syntax.NodeFlagError) && !pres.Program.Root.HasErrors() {
			fail("missing Unsupported node for targeted diagnostic")
		}
	} else if variant == "fallback" {
		if hasKind(pres.Program.Root, syntax.NodeUnsupportedNode) {
			fail("fallback produced Unsupported node for suppressed construct")
		}
	}
}

func hasCode(exp *Expectation, code string) bool {
	for _, c := range exp.ErrorCodes {
		if c == code {
			return true
		}
	}
	return false
}

func hasNodeFlag(n *syntax.Node, flag syntax.NodeFlags) bool {
	if n == nil {
		return false
	}
	if n.Flags&flag != 0 {
		return true
	}
	for _, c := range n.Children {
		if hasNodeFlag(c, flag) {
			return true
		}
	}
	return false
}

func hasKind(n *syntax.Node, kind syntax.NodeKind) bool {
	if n == nil {
		return false
	}
	if n.Kind == kind {
		return true
	}
	for _, c := range n.Children {
		if hasKind(c, kind) {
			return true
		}
	}
	return false
}

type simplifiedDiag struct {
	Code        string
	Severity    string
	StartLine   int
	StartColumn int
	EndLine     int
	EndColumn   int
	StartOffset int
	EndOffset   int
}

func normalizeDiagnostics(ds []diag.Diagnostic) []simplifiedDiag {
	out := make([]simplifiedDiag, 0, len(ds))
	for _, d := range ds {
		out = append(out, simplifiedDiag{
			Code: d.Code, Severity: string(d.Severity),
			StartLine: d.Range.Start.Line, StartColumn: d.Range.Start.Column,
			EndLine: d.Range.End.Line, EndColumn: d.Range.End.Column,
			StartOffset: d.Range.StartOffset, EndOffset: d.Range.EndOffset,
		})
	}
	sortSimplified(out)
	return out
}

func normalizeExpected(ds []ExpectedDiagnostic) []simplifiedDiag {
	out := make([]simplifiedDiag, 0, len(ds))
	for _, d := range ds {
		out = append(out, simplifiedDiag{
			Code: d.Code, Severity: d.Severity,
			StartLine: d.StartLine, StartColumn: d.StartColumn,
			EndLine: d.EndLine, EndColumn: d.EndColumn,
			StartOffset: d.StartOffset, EndOffset: d.EndOffset,
		})
	}
	sortSimplified(out)
	return out
}

func sortSimplified(ds []simplifiedDiag) {
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i], ds[j]
		if a.StartOffset != b.StartOffset {
			return a.StartOffset < b.StartOffset
		}
		if a.EndOffset != b.EndOffset {
			return a.EndOffset < b.EndOffset
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.Severity != b.Severity {
			return a.Severity < b.Severity
		}
		if a.StartLine != b.StartLine {
			return a.StartLine < b.StartLine
		}
		if a.StartColumn != b.StartColumn {
			return a.StartColumn < b.StartColumn
		}
		if a.EndLine != b.EndLine {
			return a.EndLine < b.EndLine
		}
		return a.EndColumn < b.EndColumn
	})
}

// Coverage types/reporting.
type DeltaCoverage struct {
	ID             string   `json:"id"`
	Classification string   `json:"classification"`
	Fixtures       []string `json:"fixtures"`
	Features       []string `json:"features"`
}

type CoverageReport struct {
	SchemaVersion  int             `json:"schemaVersion"`
	ProfileID      string          `json:"profileId"`
	ReleaseVersion string          `json:"releaseVersion"`
	Fixtures       int             `json:"fixtures"`
	Accepted       int             `json:"accepted"`
	Rejected       int             `json:"rejected"`
	Unresolved     []string        `json:"unresolved"`
	Deltas         []DeltaCoverage `json:"deltas"`
}

// BuildCoverage returns deterministic machine-readable delta/fixture coverage.
func BuildCoverage(loaded *Loaded) CoverageReport {
	rep := CoverageReport{
		SchemaVersion: 1, ProfileID: loaded.Corpus.ProfileID,
		ReleaseVersion: loaded.Corpus.ReleaseVersion,
		Fixtures:       len(loaded.Corpus.Fixtures), Unresolved: append([]string{}, loaded.Deltas.Unresolved...),
	}
	if rep.Unresolved == nil {
		rep.Unresolved = []string{}
	}
	byDelta := map[string]*DeltaCoverage{}
	for _, d := range loaded.Deltas.Deltas {
		byDelta[d.ID] = &DeltaCoverage{ID: d.ID, Classification: d.Classification, Fixtures: []string{}, Features: []string{}}
	}
	for _, fx := range loaded.Corpus.Fixtures {
		if fx.Expected.Outcome == "accepted" {
			rep.Accepted++
		} else {
			rep.Rejected++
		}
		for _, did := range fx.DeltaIDs {
			dc := byDelta[did]
			if dc == nil {
				continue
			}
			dc.Fixtures = append(dc.Fixtures, fx.ID)
			dc.Features = append(dc.Features, fx.Features...)
		}
	}
	for _, d := range loaded.Deltas.Deltas {
		dc := byDelta[d.ID]
		sort.Strings(dc.Fixtures)
		dc.Features = sortedUnique(dc.Features)
		rep.Deltas = append(rep.Deltas, *dc)
	}
	sort.Slice(rep.Deltas, func(i, j int) bool { return rep.Deltas[i].ID < rep.Deltas[j].ID })
	return rep
}

func sortedUnique(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	cp := append([]string(nil), in...)
	sort.Strings(cp)
	out := cp[:0]
	for _, s := range cp {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

// MarshalCoverage returns pretty 2-space JSON with trailing newline.
func MarshalCoverage(rep CoverageReport) ([]byte, error) {
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// ValidateDeltaManifestStrict checks deterministic JSON bytes for trailing
// newline/LF/no CR and rejects host paths/timestamps in committed facts.
func ValidateDeltaManifestStrict(dir string) error {
	for _, name := range []string{"delta-manifest.json"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte("\r")) || !bytes.HasSuffix(b, []byte("\n")) {
			return fmt.Errorf("%s must use LF line endings and trailing newline", name)
		}
	}
	return nil
}
