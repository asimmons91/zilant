package index

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/asimmons91/zilant/internal/fixtures"
	"github.com/asimmons91/zilant/internal/workspace"
)

type f19Expectations struct {
	SchemaVersion    int                           `json:"schemaVersion"`
	FixtureRoot      string                        `json:"fixtureRoot"`
	WorkspaceRoot    string                        `json:"workspaceRoot"`
	Profile          map[string]any                `json:"profile"`
	RequiredFeatures []string                      `json:"requiredFeatures"`
	Scenarios        []f19Scenario                 `json:"scenarios"`
	FixtureFeatures  map[string][]string           `json:"fixtureFeatures"`
	Roots            map[string]f19RootExpectation `json:"roots"`
	SingleFile       f19SingleFileExpectation      `json:"singleFile"`
	Syntax           f19SyntaxExpectation          `json:"syntax"`
}

type f19Scenario struct {
	ID   string   `json:"id"`
	Kind string   `json:"kind"`
	Path string   `json:"path,omitempty"`
	Tags []string `json:"tags"`
}

type f19RootExpectation struct {
	ScopeKind         string                      `json:"scopeKind"`
	ContextStatus     string                      `json:"contextStatus"`
	Partial           bool                        `json:"partial"`
	Profile           map[string]any              `json:"profile"`
	Coverage          *CoverageReport             `json:"coverage"`
	Files             []f19FileExpectation        `json:"files"`
	Entities          map[string]f19EntityExp     `json:"entities"`
	LocationsReopened *f19LocationsExpectation    `json:"locations_reopened"`
	References        map[string]f19ReferencesExp `json:"references"`
	ReferenceChecks   []f19ReferenceCheck         `json:"referenceChecks"`
	Relations         []f19RelationCheck          `json:"relations"`
	RenderTargets     []f19RenderTargetExp        `json:"renderTargets"`
	RenderTargetNames []string                    `json:"renderTargetNames"`
	RenderTargetSkips []f19SkipExpectation        `json:"renderTargetSkips"`
	Ambiguities       []f19AmbiguityExpectation   `json:"ambiguities"`
	Joins             map[string]any              `json:"joins"`
	Queries           map[string]any              `json:"queries"`
	Present           []string                    `json:"present"`
	Absent            []string                    `json:"absent"`
	ReachabilityPlain string                      `json:"reachability_plain"`
}

type f19FileExpectation struct {
	Path                 string   `json:"path"`
	Role                 string   `json:"role"`
	Language             string   `json:"language"`
	Status               string   `json:"status"`
	ParseStatus          string   `json:"parseStatus"`
	Reachability         string   `json:"reachability"`
	BootReachable        bool     `json:"bootReachable"`
	ExplicitTestRoots    []string `json:"explicitTestRoots"`
	ConditionalCandidate bool     `json:"conditionalCandidate"`
	SymbolCount          int      `json:"symbolCount"`
	DeclarationCount     int      `json:"declarationCount"`
	ReferenceCount       int      `json:"referenceCount"`
	RenderTargetCount    int      `json:"renderTargetCount"`
}

type f19EntityExp struct {
	Found        bool                `json:"found"`
	Status       SymbolStatus        `json:"status"`
	HasSymbol    bool                `json:"hasSymbol"`
	FallbackOnly bool                `json:"fallbackOnly"`
	Symbol       *f19SymbolExp       `json:"symbol"`
	Declarations []f19DeclarationExp `json:"declarations"`
	Ambiguities  []f19AmbiguityExp   `json:"ambiguities"`
	Fallback     *f19FallbackExp     `json:"fallback"`
}

type f19SymbolExp struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	QualifiedName string       `json:"qualifiedName"`
	Kind          SymbolKind   `json:"kind"`
	Owner         string       `json:"owner"`
	Status        SymbolStatus `json:"status"`
	Reopened      bool         `json:"reopened"`
	Conflicting   bool         `json:"conflicting"`
	Aliases       []string     `json:"aliases"`
	TypeParams    []string     `json:"typeParams"`
	Superclass    string       `json:"superclass"`
	AliasTarget   string       `json:"aliasTarget"`
	Includes      []string     `json:"includes"`
	Extends       []string     `json:"extends"`
	Prepends      []string     `json:"prepends"`
	Sources       []SourceKind `json:"sources"`
}

type f19DeclarationExp struct {
	Source        SourceKind     `json:"source"`
	RawKind       string         `json:"rawKind"`
	Visibility    string         `json:"visibility"`
	AliasTarget   string         `json:"aliasTarget"`
	Superclass    string         `json:"superclass"`
	AttributeKind string         `json:"attributeKind"`
	Path          string         `json:"path"`
	Span          spanJSON       `json:"span"`
	Range         rangeJSON      `json:"range"`
	TypeParams    []string       `json:"typeParams"`
	Signature     map[string]any `json:"signature"`
}

type spanJSON struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type posJSON struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type rangeJSON struct {
	Start posJSON `json:"start"`
	End   posJSON `json:"end"`
}

type f19AmbiguityExp struct {
	ID     string       `json:"id"`
	Owner  string       `json:"owner"`
	Name   string       `json:"name"`
	Kind   string       `json:"kind"`
	Status SymbolStatus `json:"status"`
	Reason string       `json:"reason"`
}

type f19FallbackExp struct {
	Found          bool   `json:"found"`
	Eligible       bool   `json:"eligible"`
	EntityID       string `json:"entityId"`
	Source         string `json:"source"`
	Status         string `json:"status"`
	Confidence     string `json:"confidence"`
	FallbackGlobal bool   `json:"fallbackGlobal"`
}

type f19LocationsExpectation struct {
	Found     bool         `json:"found"`
	Status    SymbolStatus `json:"status"`
	Total     int          `json:"total"`
	Locations []struct {
		Path  string    `json:"path"`
		Span  spanJSON  `json:"span"`
		Range rangeJSON `json:"range"`
	} `json:"locations"`
}

type f19ReferencesExp struct {
	EntityID   string       `json:"entityId"`
	Found      bool         `json:"found"`
	Status     SymbolStatus `json:"status"`
	Total      int          `json:"total"`
	References []struct {
		Kind            ReferenceKind   `json:"kind"`
		Name            string          `json:"name"`
		Receiver        string          `json:"receiver"`
		Status          ReferenceStatus `json:"status"`
		TargetID        string          `json:"targetId"`
		Path            string          `json:"path"`
		Span            spanJSON        `json:"span"`
		Range           rangeJSON       `json:"range"`
		EnclosingSymbol string          `json:"enclosingSymbol"`
	} `json:"references"`
}

type f19ReferenceCheck struct {
	Kind            ReferenceKind   `json:"kind"`
	Name            string          `json:"name"`
	Path            string          `json:"path"`
	Status          ReferenceStatus `json:"status"`
	TargetID        string          `json:"targetId"`
	EnclosingSymbol string          `json:"enclosingSymbol"`
}

type f19RelationCheck struct {
	Kind     RelationKind    `json:"kind"`
	SourceID string          `json:"sourceId"`
	TargetID string          `json:"targetId"`
	Status   ReferenceStatus `json:"status"`
}

type f19OccurrenceExp struct {
	Kind         RenderTargetOccurrenceKind `json:"kind"`
	ReceiverForm string                     `json:"receiverForm"`
	Path         string                     `json:"path"`
	Span         spanJSON                   `json:"span"`
	Range        rangeJSON                  `json:"range"`
}

type f19RenderTargetExp struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Status       SymbolStatus       `json:"status"`
	Declarations []f19OccurrenceExp `json:"declarations"`
	Occurrences  []f19OccurrenceExp `json:"occurrences"`
	Locations    []f19OccurrenceExp `json:"locations"`
}

type f19SkipExpectation struct {
	Kind         RenderTargetSkipKind `json:"kind"`
	ReceiverForm string               `json:"receiverForm"`
	Path         string               `json:"path"`
	Span         spanJSON             `json:"span"`
	Reason       string               `json:"reason"`
}

type f19AmbiguityExpectation struct {
	Owner  string       `json:"owner"`
	Name   string       `json:"name"`
	Kind   string       `json:"kind"`
	Status SymbolStatus `json:"status"`
	Reason string       `json:"reason"`
	Path   string       `json:"path"`
	Span   spanJSON     `json:"span"`
}

type f19SingleFileExpectation struct {
	ContextStatus string   `json:"contextStatus"`
	Partial       bool     `json:"partial"`
	ScopeKind     string   `json:"scopeKind"`
	Symbols       []string `json:"symbols"`
	References    []struct {
		Kind     ReferenceKind   `json:"kind"`
		Name     string          `json:"name"`
		Receiver string          `json:"receiver"`
		Status   ReferenceStatus `json:"status"`
		TargetID string          `json:"targetId"`
	} `json:"references"`
	FallbackDR       f19FallbackExp `json:"fallback_dr"`
	RBSDR            map[string]any `json:"rbs_dr"`
	NoProjectMembers []string       `json:"no_project_members"`
}

type f19SyntaxExpectation struct {
	Clean struct {
		ContextStatus string   `json:"contextStatus"`
		Partial       bool     `json:"partial"`
		Symbols       []string `json:"symbols"`
		RenderTargets []string `json:"renderTargets"`
	} `json:"clean"`
	Malformed struct {
		Partial     bool   `json:"partial"`
		ParseStatus string `json:"parseStatus"`
	} `json:"malformed"`
	InvalidUTF8 struct {
		Partial        bool   `json:"partial"`
		ParseStatus    string `json:"parseStatus"`
		DiagnosticCode string `json:"diagnosticCode"`
	} `json:"invalidUTF8"`
}

func loadExpectations(t *testing.T) f19Expectations {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "f19", "expectations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var exp f19Expectations
	if err := json.Unmarshal(raw, &exp); err != nil {
		t.Fatal(err)
	}
	return exp
}

func TestF19FixtureManifestExpectationsAndCoverage(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "fixtures", "f19")
	listed, err := fixtures.ValidateManifest(root, filepath.Join(root, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	exp := loadExpectations(t)
	if exp.SchemaVersion != 1 || exp.FixtureRoot != fixturePrefix || len(exp.RequiredFeatures) == 0 {
		t.Fatalf("bad expectations header: %+v", exp)
	}
	coverageRaw, err := os.ReadFile(filepath.Join(root, "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cov struct {
		SchemaVersion    int      `json:"schemaVersion"`
		RequiredFeatures []string `json:"requiredFeatures"`
		Fixtures         []struct {
			Path     string   `json:"path"`
			Features []string `json:"features"`
		} `json:"fixtures"`
		Scenarios []struct {
			ID       string   `json:"id"`
			Features []string `json:"features"`
		} `json:"scenarios"`
		FeatureCoverage map[string]struct {
			Fixtures  []string `json:"fixtures"`
			Scenarios []string `json:"scenarios"`
		} `json:"featureCoverage"`
	}
	if err := json.Unmarshal(coverageRaw, &cov); err != nil {
		t.Fatal(err)
	}
	if cov.SchemaVersion != 1 {
		t.Fatalf("coverage schema version = %d", cov.SchemaVersion)
	}
	required := map[string]bool{}
	for _, f := range exp.RequiredFeatures {
		if required[f] {
			t.Fatalf("duplicate required feature %q", f)
		}
		required[f] = true
	}
	if !reflect.DeepEqual(exp.RequiredFeatures, cov.RequiredFeatures) {
		t.Fatal("coverage requiredFeatures mismatch expectations requiredFeatures")
	}
	manifestPaths := map[string]bool{}
	for _, fx := range listed {
		manifestPaths[fx.Path] = true
	}
	// Every fixture path must be mapped in expectations and coverage.
	for p := range manifestPaths {
		if _, ok := exp.FixtureFeatures[p]; !ok {
			t.Fatalf("fixture %q missing from expectations.fixtureFeatures", p)
		}
	}
	for p, tags := range exp.FixtureFeatures {
		if !manifestPaths[p] {
			t.Fatalf("unknown fixture path in expectations.fixtureFeatures: %q", p)
		}
		if len(tags) == 0 {
			t.Fatalf("fixture %q has no feature tags", p)
		}
		for _, tag := range tags {
			if !required[tag] {
				t.Fatalf("fixture %q has unknown/undeclared feature tag %q", p, tag)
			}
		}
	}
	scenarioIDs := map[string]bool{}
	scenarioTags := map[string][]string{}
	for _, sc := range exp.Scenarios {
		if sc.ID == "" || scenarioIDs[sc.ID] {
			t.Fatalf("invalid/duplicate scenario %q", sc.ID)
		}
		scenarioIDs[sc.ID] = true
		scenarioTags[sc.ID] = sc.Tags
		for _, tag := range sc.Tags {
			if !required[tag] {
				t.Fatalf("scenario %q has unknown feature tag %q", sc.ID, tag)
			}
		}
	}
	// Coverage fixtures/scenarios must resolve to known manifest/scenario entries.
	coverageFixtureTags := map[string]map[string]bool{}
	for _, f := range cov.Fixtures {
		if !manifestPaths[f.Path] {
			t.Fatalf("unknown fixture path in coverage.json: %q", f.Path)
		}
		tags := map[string]bool{}
		for _, tag := range f.Features {
			if !required[tag] {
				t.Fatalf("coverage fixture %q has unknown feature %q", f.Path, tag)
			}
			tags[tag] = true
		}
		coverageFixtureTags[f.Path] = tags
	}
	for p, tags := range exp.FixtureFeatures {
		for _, tag := range tags {
			if !coverageFixtureTags[p][tag] {
				t.Fatalf("coverage.json fixture %q missing tag %q", p, tag)
			}
		}
	}
	coverageScenarioTags := map[string]map[string]bool{}
	for _, sc := range cov.Scenarios {
		if !scenarioIDs[sc.ID] {
			t.Fatalf("unknown scenario in coverage.json: %q", sc.ID)
		}
		tags := map[string]bool{}
		for _, tag := range sc.Features {
			if !required[tag] {
				t.Fatalf("coverage scenario %q has unknown feature %q", sc.ID, tag)
			}
			tags[tag] = true
		}
		coverageScenarioTags[sc.ID] = tags
	}
	for id, tags := range scenarioTags {
		for _, tag := range tags {
			if !coverageScenarioTags[id][tag] {
				t.Fatalf("coverage.json scenario %q missing tag %q", id, tag)
			}
		}
	}
	// Every required feature must be covered by a known fixture or scenario.
	for _, feature := range exp.RequiredFeatures {
		entry, ok := cov.FeatureCoverage[feature]
		if !ok {
			t.Fatalf("required feature %q missing from featureCoverage", feature)
		}
		if len(entry.Fixtures) == 0 && len(entry.Scenarios) == 0 {
			t.Fatalf("required feature %q has no fixture/scenario coverage", feature)
		}
		for _, p := range entry.Fixtures {
			if !manifestPaths[p] {
				t.Fatalf("feature %q maps unknown fixture %q", feature, p)
			}
			if !coverageFixtureTags[p][feature] {
				t.Fatalf("feature %q lists fixture %q that does not carry that tag", feature, p)
			}
		}
		for _, id := range entry.Scenarios {
			if !scenarioIDs[id] {
				t.Fatalf("feature %q maps unknown scenario %q", feature, id)
			}
			if !coverageScenarioTags[id][feature] {
				t.Fatalf("feature %q lists scenario %q that does not carry that tag", feature, id)
			}
		}
	}
	for feature := range cov.FeatureCoverage {
		if !required[feature] {
			t.Fatalf("coverage.json featureCoverage has undeclared feature %q", feature)
		}
	}
}

func normalizeJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(generic)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestF19FixtureRootExpectations(t *testing.T) {
	set, files, _ := buildFixtureSet(t)
	exp := loadExpectations(t)
	rootChecks := map[string]*IndexSnapshot{}
	for rel := range exp.Roots {
		if rel == "workspace/fallback" {
			continue
		}
		snap, ok := set.SnapshotForRoot(fixturePrefix + "/" + rel)
		if !ok {
			t.Fatalf("missing snapshot for %s", rel)
		}
		rootChecks[rel] = snap
	}
	fbSet, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace/fallback", fixtureOptions(t, files))
	if err != nil {
		t.Fatal(err)
	}
	if len(fbSet.Snapshots()) != 1 {
		t.Fatalf("fallback snapshots = %d", len(fbSet.Snapshots()))
	}
	rootChecks["workspace/fallback"] = fbSet.Snapshots()[0]
	for rel, rexp := range exp.Roots {
		snap := rootChecks[rel]
		if string(snap.ScopeKind()) != rexp.ScopeKind || string(snap.ContextStatus()) != rexp.ContextStatus || snap.Partial() != rexp.Partial {
			t.Fatalf("%s metadata mismatch: got %s/%s/%v want %s/%s/%v", rel, snap.ScopeKind(), snap.ContextStatus(), snap.Partial(), rexp.ScopeKind, rexp.ContextStatus, rexp.Partial)
		}
		if rexp.Profile != nil {
			md := snap.Metadata()
			if md.ProfileID != rexp.Profile["profileId"] || md.ReleaseVersion != rexp.Profile["releaseVersion"] ||
				md.ProfileConfidence != rexp.Profile["profileConfidence"] || md.ExactProfile != rexp.Profile["exactProfile"] ||
				md.Tier != rexp.Profile["tier"] || md.TierSource != rexp.Profile["tierSource"] || md.TierStatus != rexp.Profile["tierStatus"] {
				t.Fatalf("%s profile mismatch: %+v vs %+v", rel, md, rexp.Profile)
			}
		}
		if rexp.Coverage != nil {
			got := snap.Coverage()
			want := *rexp.Coverage
			if !reflect.DeepEqual(got, want) {
				gb, _ := json.Marshal(got)
				wb, _ := json.Marshal(want)
				t.Fatalf("%s coverage mismatch:\n got %s\nwant %s", rel, gb, wb)
			}
		}
		if len(rexp.Files) > 0 {
			gotFiles := snap.Files()
			if len(gotFiles) != len(rexp.Files) {
				t.Fatalf("%s file count = %d want %d", rel, len(gotFiles), len(rexp.Files))
			}
			for i, wf := range rexp.Files {
				gf := gotFiles[i]
				if gf.Path != wf.Path || string(gf.Role) != wf.Role || string(gf.Status) != wf.Status || gf.ParseStatus != wf.ParseStatus ||
					string(gf.Reachability) != wf.Reachability || gf.BootReachable != wf.BootReachable ||
					!slicesEqual(gf.ExplicitTestRoots, wf.ExplicitTestRoots) || gf.ConditionalCandidate != wf.ConditionalCandidate ||
					(wf.Language != "" && string(gf.Language) != wf.Language) ||
					(wf.SymbolCount != 0 && gf.SymbolCount != wf.SymbolCount) ||
					(wf.DeclarationCount != 0 && gf.DeclarationCount != wf.DeclarationCount) ||
					(wf.ReferenceCount != 0 && gf.ReferenceCount != wf.ReferenceCount) ||
					(wf.RenderTargetCount != 0 && gf.RenderTargetCount != wf.RenderTargetCount) {
					t.Fatalf("%s file[%d] mismatch: got %+v want %+v", rel, i, gf, wf)
				}
			}
		}
		for _, id := range rexp.Present {
			if ent := snap.Entity(id); !ent.Found || !ent.HasSymbol {
				t.Fatalf("%s expected present entity %s, got %+v", rel, id, ent)
			}
		}
		for _, id := range rexp.Absent {
			if ent := snap.Entity(id); ent.Found && ent.HasSymbol {
				t.Fatalf("%s expected absent entity %s, got %+v", rel, id, ent)
			}
		}
		if rel == "workspace/fallback" && rexp.ReachabilityPlain != "" {
			info := snap.Reachability(mustFileID(t, snap, "plain.rb"))
			if string(info.Status) != rexp.ReachabilityPlain {
				t.Fatalf("fallback reachability = %s want %s", info.Status, rexp.ReachabilityPlain)
			}
		}
		if rel == "workspace/game-b" || rel == "workspace/game-a/nested" {
			var names []string
			for _, rt := range snap.RenderTargets() {
				names = append(names, rt.Name)
			}
			sort.Strings(names)
			want := append([]string(nil), rexp.RenderTargetNames...)
			sort.Strings(want)
			if !slicesEqual(names, want) {
				t.Fatalf("%s render targets = %v want %v", rel, names, want)
			}
		}
		if rel != "workspace/game-a" {
			continue
		}
		assertGameAExpectations(t, snap, rexp)
	}
}

func entityProjection(ent EntityResult) map[string]any {
	out := map[string]any{
		"found": ent.Found, "status": string(ent.Status), "hasSymbol": ent.HasSymbol, "fallbackOnly": ent.FallbackOnly,
	}
	if ent.HasSymbol {
		s := ent.Symbol
		nonNilStr := func(v []string) []string {
			if v == nil {
				return []string{}
			}
			return v
		}
		sources := make([]string, 0, len(s.Sources))
		for _, src := range s.Sources {
			sources = append(sources, string(src))
		}
		out["symbol"] = map[string]any{
			"id": s.ID, "name": s.Name, "qualifiedName": s.QualifiedName,
			"kind": string(s.Kind), "owner": s.Owner, "status": string(s.Status),
			"reopened": s.Reopened, "conflicting": s.Conflicting,
			"aliases": nonNilStr(s.Aliases), "typeParams": nonNilStr(s.TypeParams), "superclass": s.Superclass,
			"aliasTarget": s.AliasTarget, "includes": nonNilStr(s.Includes), "extends": nonNilStr(s.Extends),
			"prepends": nonNilStr(s.Prepends), "sources": sources,
		}
		decls := []map[string]any{}
		for _, d := range s.Declarations {
			dm := map[string]any{
				"source": string(d.Source), "rawKind": d.RawKind, "visibility": d.Visibility,
				"aliasTarget": d.AliasTarget, "superclass": d.Superclass,
				"attributeKind": d.AttributeKind, "path": d.Location.Path,
				"span": map[string]any{"start": d.Location.Span.Start, "end": d.Location.Span.End},
				"range": map[string]any{
					"start": map[string]any{"line": d.Location.Range.Start.Line, "column": d.Location.Range.Start.Column},
					"end":   map[string]any{"line": d.Location.Range.End.Line, "column": d.Location.Range.End.Column},
				},
			}
			if len(d.TypeParams) > 0 {
				dm["typeParams"] = d.TypeParams
			}
			if d.Signature != nil {
				sig := map[string]any{}
				if d.Signature.MethodKind != "" {
					sig["methodKind"] = d.Signature.MethodKind
				}
				if d.Signature.ParamCount != 0 {
					sig["paramCount"] = d.Signature.ParamCount
				}
				if len(d.Signature.ParamNames) > 0 {
					sig["paramNames"] = d.Signature.ParamNames
				}
				if d.Signature.ReturnType != "" {
					sig["returnType"] = d.Signature.ReturnType
				}
				if d.Signature.Untyped {
					sig["untyped"] = true
				}
				if d.Signature.Overloaded {
					sig["overloaded"] = true
				}
				if len(sig) > 0 {
					dm["signature"] = sig
				}
			}
			decls = append(decls, dm)
		}
		out["declarations"] = decls
	}
	if len(ent.Ambiguities) > 0 {
		ambs := []map[string]any{}
		for _, a := range ent.Ambiguities {
			ambs = append(ambs, map[string]any{
				"id": a.ID, "owner": a.Owner, "name": a.Name, "kind": a.Kind,
				"status": string(a.Status), "reason": a.Reason,
			})
		}
		out["ambiguities"] = ambs
	}
	if ent.Fallback != nil {
		fb := ent.Fallback
		out["fallback"] = map[string]any{
			"found": fb.Found, "eligible": fb.Eligible, "entityId": fb.EntityID,
			"source": fb.Source, "status": fb.Status, "confidence": fb.Confidence,
			"fallbackGlobal": fb.FallbackGlobal,
		}
	}
	return out
}

func assertGameAExpectations(t *testing.T, snap *IndexSnapshot, rexp f19RootExpectation) {
	t.Helper()
	for id, want := range rexp.Entities {
		got := entityProjection(snap.Entity(id))
		// Compare expected subset recursively.
		compareExpectedJSON(t, "entity "+id, got, wantJSONOf(want))
	}
	assertLocationsExpectation(t, snap, "Reopened", rexp.LocationsReopened)
	for name, want := range rexp.References {
		res := snap.References(name)
		if !res.Found || res.EntityID != want.EntityID || res.Status != want.Status || res.Total != want.Total || len(res.References) != len(want.References) {
			t.Fatalf("references %s mismatch: got %+v vs expected %+v", name, res, want)
		}
		for i, wr := range want.References {
			gr := res.References[i]
			if gr.Kind != wr.Kind || gr.Name != wr.Name || gr.Receiver != wr.Receiver || gr.Status != wr.Status ||
				gr.TargetID != wr.TargetID || gr.Location.Path != wr.Path ||
				gr.Location.Span.Start != wr.Span.Start || gr.Location.Span.End != wr.Span.End ||
				gr.Location.Range.Start.Line != wr.Range.Start.Line || gr.Location.Range.Start.Column != wr.Range.Start.Column ||
				gr.Location.Range.End.Line != wr.Range.End.Line || gr.Location.Range.End.Column != wr.Range.End.Column ||
				gr.EnclosingSymbol != wr.EnclosingSymbol {
				t.Fatalf("reference %s[%d] mismatch: got %+v want %+v", name, i, gr, wr)
			}
		}
	}
	for i, want := range rexp.ReferenceChecks {
		found := false
		for _, r := range snap.references {
			if r.Kind != want.Kind || r.Name != want.Name || r.Location.Path != want.Path || r.Status != want.Status {
				continue
			}
			if want.TargetID != "" && r.TargetID != want.TargetID {
				continue
			}
			if (want.Status == RefUnknown || want.Status == RefDynamic) && r.TargetID != "" {
				continue
			}
			if want.EnclosingSymbol != "" && r.EnclosingSymbol != want.EnclosingSymbol {
				continue
			}
			found = true
			break
		}
		if !found {
			t.Fatalf("reference check %d not satisfied: %+v", i, want)
		}
	}
	for i, want := range rexp.Relations {
		found := false
		for _, r := range snap.relations {
			if r.Kind != want.Kind || r.SourceID != want.SourceID || r.Status != want.Status {
				continue
			}
			if want.TargetID != "" && r.TargetID != want.TargetID {
				continue
			}
			if want.TargetID == "" && r.TargetID != "" {
				continue
			}
			found = true
			break
		}
		if !found {
			t.Fatalf("relation check %d not satisfied: %+v", i, want)
		}
	}
	// Render targets.
	if len(snap.renderTargets) != len(rexp.RenderTargets) {
		t.Fatalf("render target count = %d want %d", len(snap.renderTargets), len(rexp.RenderTargets))
	}
	for _, want := range rexp.RenderTargets {
		res := snap.RenderTarget(want.Name)
		if !res.Found || res.Target.ID != want.ID || res.Target.Status != want.Status {
			t.Fatalf("render target %s mismatch: %+v want %+v", want.Name, res, want)
		}
		checkOcc := func(what string, got []RenderTargetOccurrence, expected []f19OccurrenceExp) {
			if len(got) != len(expected) {
				t.Fatalf("render target %s %s count = %d want %d", want.Name, what, len(got), len(expected))
			}
			for i, w := range expected {
				g := got[i]
				if g.Kind != w.Kind || g.ReceiverForm != w.ReceiverForm || g.Location.Path != w.Path ||
					g.Location.Span.Start != w.Span.Start || g.Location.Span.End != w.Span.End ||
					g.Location.Range.Start.Line != w.Range.Start.Line || g.Location.Range.Start.Column != w.Range.Start.Column ||
					g.Location.Range.End.Line != w.Range.End.Line || g.Location.Range.End.Column != w.Range.End.Column {
					t.Fatalf("render target %s %s[%d] mismatch: got %+v want %+v", want.Name, what, i, g, w)
				}
			}
		}
		checkOcc("declarations", res.Target.Declarations, want.Declarations)
		checkOcc("occurrences", res.Target.Occurrences, want.Occurrences)
		checkOcc("locations", res.Target.Locations, want.Locations)
	}
	gotSkips := snap.RenderTargetSkips()
	if len(gotSkips) != len(rexp.RenderTargetSkips) {
		t.Fatalf("render target skip count = %d want %d", len(gotSkips), len(rexp.RenderTargetSkips))
	}
	for i, w := range rexp.RenderTargetSkips {
		g := gotSkips[i]
		if g.Kind != w.Kind || g.ReceiverForm != w.ReceiverForm || g.Location.Path != w.Path ||
			g.Location.Span.Start != w.Span.Start || g.Location.Span.End != w.Span.End || g.Reason != w.Reason {
			t.Fatalf("render skip[%d] mismatch: got %+v want %+v", i, g, w)
		}
	}
	gotAmbs := snap.Ambiguities()
	if len(gotAmbs) != len(rexp.Ambiguities) {
		t.Fatalf("ambiguity count = %d want %d", len(gotAmbs), len(rexp.Ambiguities))
	}
	for i, w := range rexp.Ambiguities {
		g := gotAmbs[i]
		if g.Owner != w.Owner || g.Name != w.Name || g.Kind != w.Kind || g.Status != w.Status ||
			g.Reason != w.Reason || g.Location.Path != w.Path || g.Location.Span.Start != w.Span.Start || g.Location.Span.End != w.Span.End {
			t.Fatalf("ambiguity[%d] mismatch: got %+v want %+v", i, g, w)
		}
	}
	assertJoinsExpectations(t, snap, rexp.Joins)
	assertQueriesExpectations(t, snap, rexp.Queries)
}

func wantJSONOf(v any) map[string]any {
	raw, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func compareExpectedJSON(t *testing.T, label string, got map[string]any, want map[string]any) {
	t.Helper()
	normalize := func(m map[string]any) map[string]any {
		raw, _ := json.Marshal(m)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	if !looseJSONEqual(normalize(got), normalize(want)) {
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		t.Fatalf("%s mismatch:\n got %s\nwant %s", label, gb, wb)
	}
}

func isZeroJSON(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case float64:
		return x == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func looseJSONEqual(got, want any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			if len(w) == 0 && isZeroJSON(got) {
				return true
			}
			return len(w) == 0 && got == nil
		}
		for k, wv := range w {
			gv, exists := g[k]
			if !exists {
				if isZeroJSON(wv) {
					continue
				}
				return false
			}
			if !looseJSONEqual(gv, wv) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok {
			if len(w) == 0 && isZeroJSON(got) {
				return true
			}
			return false
		}
		if len(g) != len(w) {
			return false
		}
		for i := range w {
			if !looseJSONEqual(g[i], w[i]) {
				return false
			}
		}
		return true
	default:
		if want == nil && got == nil {
			return true
		}
		if want == nil && isZeroJSON(got) {
			return true
		}
		if got == nil && isZeroJSON(want) {
			return true
		}
		return reflect.DeepEqual(got, want)
	}
}

func assertLocationsExpectation(t *testing.T, snap *IndexSnapshot, id string, exp *f19LocationsExpectation) {
	t.Helper()
	if exp == nil {
		return
	}
	got := snap.Locations(id)
	if got.Found != exp.Found || got.Status != exp.Status || got.Total != exp.Total || len(got.Locations) != len(exp.Locations) {
		t.Fatalf("locations %s mismatch: got %+v want %+v", id, got, exp)
	}
	for i, w := range exp.Locations {
		g := got.Locations[i]
		if g.Path != w.Path || g.Span.Start != w.Span.Start || g.Span.End != w.Span.End ||
			g.Range.Start.Line != w.Range.Start.Line || g.Range.Start.Column != w.Range.Start.Column ||
			g.Range.End.Line != w.Range.End.Line || g.Range.End.Column != w.Range.End.Column {
			t.Fatalf("location %s[%d] mismatch: got %+v want %+v", id, i, g, w)
		}
	}
}

func nestedMap(t *testing.T, m map[string]any, path ...string) map[string]any {
	t.Helper()
	cur := m
	for _, p := range path {
		v, ok := cur[p]
		if !ok {
			t.Fatalf("missing expected join key %v", path)
		}
		nm, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("join key %v is not object", path)
		}
		cur = nm
	}
	return cur
}

func assertJoinsExpectations(t *testing.T, snap *IndexSnapshot, joins map[string]any) {
	t.Helper()
	// Metadata joins.
	mdDR := snap.MetadataJoin("DR.read_file")
	dr := nestedMap(t, joins, "metadata_dr")
	checkMapFields(t, "metadata_dr", map[string]any{
		"known": mdDR.Known, "status": mdDR.Status, "entityId": mdDR.EntityID,
		"confidence": mdDR.Confidence,
		"contractStatus": func() string {
			if mdDR.Contract == nil {
				return ""
			}
			return mdDR.Contract.Status
		}(),
		"contractAuthoritative": mdDR.Contract != nil && mdDR.Contract.Authoritative,
		"annotations":           len(mdDR.AssetAnnotations),
		"resolvers":             len(mdDR.SourceResolvers),
	}, dr)
	shader := snap.MetadataJoin("GTK::Outputs#shader")
	shExp := nestedMap(t, joins, "metadata_shader")
	if shader.Known != shExp["known"] || shader.Status != shExp["status"] || len(shader.AssetAnnotations) != int(shExp["annotationCount"].(float64)) || len(shader.Schemas) != int(shExp["schemaCount"].(float64)) {
		t.Fatalf("metadata_shader mismatch: %+v vs %+v", shader, shExp)
	}
	tierExp := shExp["tiers"].(map[string]any)
	for _, tj := range shader.Tiers {
		want, ok := tierExp[tj.Tier].(map[string]any)
		if !ok {
			t.Fatalf("missing expected tier %s", tj.Tier)
		}
		if tj.Available != want["available"] || tj.Query.Status != want["status"] || tj.Query.Authoritative != want["authoritative"] {
			t.Fatalf("tier %s mismatch: got %+v want %+v", tj.Tier, tj, want)
		}
	}
	dataJoin := snap.MetadataJoin("Data")
	dataExp := nestedMap(t, joins, "metadata_data")
	if dataJoin.Known != dataExp["known"] || dataJoin.Status != dataExp["status"] ||
		(dataJoin.CoreAvailability == nil || dataJoin.CoreAvailability.Status != dataExp["coreStatus"]) ||
		(dataJoin.Absence == nil || dataJoin.Absence.Availability != dataExp["absence"]) {
		t.Fatalf("metadata_data mismatch: %+v vs %+v", dataJoin, dataExp)
	}
	// RBS joins.
	rbsExp := nestedMap(t, joins, "rbs")
	for key, query := range map[string]string{
		"array_length": "Array#length", "dr_read_file": "DR.read_file", "data": "Data",
		"struct": "Struct", "array_map": "Array#map",
	} {
		res := snap.RBSJoin(query)
		we := nestedMap(t, rbsExp, key)
		checkMapFields(t, "rbs."+key, map[string]any{
			"known": res.Known, "availability": res.Availability, "status": string(res.Status),
			"entityId": res.EntityID, "signatureLayer": res.SignatureLayer,
			"signatureId": res.SignatureID, "signatureStatus": res.SignatureStatus,
			"coreStatus": res.CoreEntity.Status,
		}, we)
	}
	if len(snap.RBSJoin("Array#map").Declarations) != int(rbsExp["array_map_declarations"].(float64)) {
		t.Fatalf("array_map declarations mismatch")
	}
	if rj := snap.RBSJoin("Enumerable#map"); rj.Availability != "available" || rj.Status != StatusDefinitive || len(rj.Declarations) == 0 {
		t.Fatalf("Enumerable#map alias join = %+v", rj)
	}
	if rj := snap.RBSJoin("Enumerable#collect"); rj.Availability != "available" {
		t.Fatalf("Enumerable#collect join = %+v", rj)
	}
	// Type joins.
	typeExp := nestedMap(t, joins, "type")
	typeCases := []struct {
		key, query, returnField string
	}{
		{"external_init", "ExternalBase#initialize", "Base"},
		{"inline_annotated", "InlineClass#annotated", "Name"},
		{"runner_run", "Game::Runner#run", ""},
		{"array", "Array", ""},
		{"data", "Data", ""},
	}
	for _, tc := range typeCases {
		res := snap.TypeJoin(tc.query)
		we := nestedMap(t, typeExp, tc.key)
		fields := map[string]any{
			"known": res.Known, "status": res.Status, "environmentAvailable": res.EnvironmentAvailable,
			"entityId": res.EntityID, "hasMethod": res.HasMethod, "methodOwner": res.MethodOwner,
			"methodName": res.MethodName, "methodKind": res.MethodKind,
			"className": res.ClassName, "classDeclared": res.ClassDeclared,
		}
		if tc.returnField != "" && res.Method != nil {
			if tc.returnField == "Base" {
				fields["returnType"] = res.Method.Sig.Return.Base
			} else {
				fields["returnType"] = res.Method.Sig.Return.Name
			}
		}
		checkMapFields(t, "type."+tc.key, fields, we)
	}
	// HLSL/config/schema/contract/core/fallback joins.
	hlsl := snap.HLSLJoin()
	hlslExp := nestedMap(t, joins, "hlsl")
	checkMapFields(t, "hlsl", map[string]any{
		"found": hlsl.Found, "entryPoint": hlsl.Profile.EntryPoint,
		"entryPointStatus": hlsl.Profile.EntryPointStatus, "stageCount": len(hlsl.Profile.Stages),
		"overflowRuleId": hlsl.OverflowRuleID,
	}, hlslExp)
	cfgExp := nestedMap(t, joins, "config")
	cfg := snap.ConfigJoin("game_metadata", "devid")
	checkMapFields(t, "config.devid", map[string]any{
		"found": cfg.Found, "schemaId": cfg.SchemaID, "name": cfg.Name,
	}, nestedMap(t, cfgExp, "devid"))
	cfgD := snap.ConfigJoin("game_metadata", "orientation_both")
	derivedFields := map[string]any{"found": cfgD.Found, "hasDerived": cfgD.Derived != nil}
	if cfgD.Derived != nil {
		derivedFields["derivedName"] = cfgD.Derived.Name
		derivedFields["derivedSettable"] = cfgD.Derived.Settable
	}
	checkMapFields(t, "config.derived", derivedFields, nestedMap(t, cfgExp, "derived"))
	if res := snap.SchemaJoin("schema.outputs.shader.hash"); res.Found != joins["schema_found"] || (res.Schema == nil || res.Schema.ID != joins["schema_id"]) {
		t.Fatalf("schema join mismatch: %+v vs %+v", res, joins)
	}
	if res := snap.ContractJoin("contract.DR.read_file"); res.Found != joins["contract_found"] || res.Contract == nil || res.Contract.EntityID != joins["contract_entity"] || res.Contract.Authoritative != joins["contract_authoritative"] {
		t.Fatalf("contract join mismatch: %+v vs %+v", res, joins)
	}
	core := snap.CoreAvailabilityJoin("Data")
	coreExp := nestedMap(t, joins, "core_data")
	if core.Found != coreExp["found"] || core.Availability == nil || core.Availability.Status != coreExp["status"] || core.Absence == nil || core.Absence.Availability != coreExp["absence"] {
		t.Fatalf("core availability mismatch: %+v vs %+v", core, coreExp)
	}
	fallbackExp := map[string]map[string]any{
		"fallback_dr":      nestedMap(t, joins, "fallback_dr"),
		"fallback_data":    nestedMap(t, joins, "fallback_data"),
		"fallback_struct":  nestedMap(t, joins, "fallback_struct"),
		"fallback_missing": nestedMap(t, joins, "fallback_missing"),
	}
	for key, query := range map[string]string{
		"fallback_dr": "DR.read_file", "fallback_data": "Data", "fallback_struct": "Struct",
		"fallback_missing": "Missing.call",
	} {
		fb := snap.FallbackEntity(query)
		checkMapFields(t, key, map[string]any{
			"found": fb.Found, "eligible": fb.Eligible, "entityId": fb.EntityID,
			"source": fb.Source, "kind": fb.Kind, "status": fb.Status,
			"confidence": fb.Confidence, "fallbackGlobal": fb.FallbackGlobal,
		}, fallbackExp[key])
	}
}

func checkMapFields(t *testing.T, label string, got map[string]any, want map[string]any) {
	t.Helper()
	for k, wv := range want {
		gv, ok := got[k]
		if !ok {
			t.Fatalf("%s: missing actual field %q", label, k)
		}
		// Only compare keys that were non-zero/expected in the JSON. The
		// expectation generator omitted zero-valued optional fields.
		if wv == nil {
			if gv != nil && gv != "" && gv != false && gv != float64(0) {
				t.Fatalf("%s field %q got %v want null/empty", label, k, gv)
			}
			continue
		}
		if reflect.DeepEqual(gv, wv) {
			continue
		}
		gb, _ := json.Marshal(gv)
		wb, _ := json.Marshal(wv)
		if string(gb) == string(wb) {
			continue
		}
		if string(gb) == "null" && (string(wb) == `""` || string(wb) == "false" || string(wb) == "0" || string(wb) == "[]" || string(wb) == "{}") {
			continue
		}
		if string(wb) == "null" && (string(gb) == `""` || string(gb) == "false" || string(gb) == "0" || string(gb) == "[]" || string(gb) == "{}") {
			continue
		}
		t.Fatalf("%s field %q mismatch: got %s want %s", label, k, gb, wb)
	}
}

func assertQueriesExpectations(t *testing.T, snap *IndexSnapshot, queries map[string]any) {
	t.Helper()
	// capabilities
	capExpRaw, _ := json.Marshal(queries["capabilities"])
	var capExp Capabilities
	_ = json.Unmarshal(capExpRaw, &capExp)
	if !reflect.DeepEqual(snap.Capabilities(), capExp) {
		t.Fatalf("capabilities mismatch: %+v want %+v", snap.Capabilities(), capExp)
	}
	// completion
	compRaw, _ := json.Marshal(queries["render_completion"])
	var compExp []RenderTargetCompletionCandidate
	_ = json.Unmarshal(compRaw, &compExp)
	if !reflect.DeepEqual(snap.RenderTargetCompletionCandidates("", 10), compExp) {
		t.Fatalf("render completion mismatch: %+v want %+v", snap.RenderTargetCompletionCandidates("", 10), compExp)
	}
	// HLSL rule resolution
	if res, ok := snap.ResolveHLSLRuleID("texture-binding-limit"); !ok || res.Canonical != queries["texture_rule_canonical"] {
		t.Fatalf("HLSL rule resolution = %+v ok=%v", res, ok)
	}
	// enclosing scope
	mainID := mustFileID(t, snap, "app/main.rb")
	esc := snap.EnclosingScope(mainID, 450)
	var wantScopes []string
	for _, v := range queries["enclosing_run_scopes"].([]any) {
		wantScopes = append(wantScopes, v.(string))
	}
	var gotScopes []string
	for _, sc := range esc.Scopes {
		gotScopes = append(gotScopes, sc.SymbolID)
	}
	if !slicesEqual(gotScopes, wantScopes) {
		t.Fatalf("enclosing scopes = %v want %v", gotScopes, wantScopes)
	}
	var wantLocals []string
	for _, v := range queries["enclosing_run_locals"].([]any) {
		wantLocals = append(wantLocals, v.(string))
	}
	gotSet := map[string]bool{}
	for _, lb := range esc.LocalBindings {
		gotSet[lb.Name] = true
	}
	var gotLocals []string
	for n := range gotSet {
		gotLocals = append(gotLocals, n)
	}
	sort.Strings(gotLocals)
	sort.Strings(wantLocals)
	if !slicesEqual(gotLocals, wantLocals) {
		t.Fatalf("enclosing locals = %v want %v", gotLocals, wantLocals)
	}
	// document symbols
	var wantDocs []string
	for _, v := range queries["document_main_symbols"].([]any) {
		wantDocs = append(wantDocs, v.(string))
	}
	var gotDocs []string
	for _, ds := range snap.DocumentSymbols(mainID).Symbols {
		gotDocs = append(gotDocs, ds.SymbolID)
	}
	if !slicesEqual(gotDocs, wantDocs) {
		t.Fatalf("document symbols = %v want %v", gotDocs, wantDocs)
	}
	if snap.RenderTarget("does-not-exist").Status != SymbolStatus(queries["unknown_render_status"].(string)) {
		t.Fatalf("unknown render target status mismatch")
	}
	if snap.Entity("Missing").Status != SymbolStatus(queries["unknown_entity_status"].(string)) {
		t.Fatalf("unknown entity status mismatch")
	}
}

func TestF19FixtureSingleFileAndSyntaxExpectations(t *testing.T) {
	exp := loadExpectations(t)
	id := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/solo.rb"}
	set, err := BuildSingleFile(context.Background(), id, []byte("class Solo\n  def hi(x)\n    Array.new\n    DR.read_file(\"x\")\n  end\nend\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	sf := exp.SingleFile
	if string(snap.ContextStatus()) != sf.ContextStatus || snap.Partial() != sf.Partial || string(snap.ScopeKind()) != sf.ScopeKind {
		t.Fatalf("single-file metadata mismatch: %s/%v/%s", snap.ContextStatus(), snap.Partial(), snap.ScopeKind())
	}
	var gotSyms []string
	for _, sym := range snap.symbols {
		gotSyms = append(gotSyms, sym.ID)
	}
	if !slicesEqual(gotSyms, sf.Symbols) {
		t.Fatalf("single-file symbols = %v want %v", gotSyms, sf.Symbols)
	}
	refs := snap.ReferencesForFile(id)
	if len(refs) != len(sf.References) {
		t.Fatalf("single-file refs = %d want %d", len(refs), len(sf.References))
	}
	for i, w := range sf.References {
		g := refs[i]
		if g.Kind != w.Kind || g.Name != w.Name || g.Receiver != w.Receiver || g.Status != w.Status || g.TargetID != w.TargetID {
			t.Fatalf("single ref[%d] mismatch: %+v want %+v", i, g, w)
		}
	}
	fb := snap.FallbackEntity("DR.read_file")
	if fb.Found != sf.FallbackDR.Found || fb.Eligible != sf.FallbackDR.Eligible || fb.EntityID != sf.FallbackDR.EntityID ||
		fb.Source != sf.FallbackDR.Source || fb.Status != sf.FallbackDR.Status || fb.FallbackGlobal != sf.FallbackDR.FallbackGlobal {
		t.Fatalf("single fallback mismatch: %+v vs %+v", fb, sf.FallbackDR)
	}
	rj := snap.RBSJoin("DR.read_file")
	checkMapFields(t, "single.rbs_dr", map[string]any{
		"known": rj.Known, "availability": rj.Availability, "status": string(rj.Status),
		"entityId": rj.EntityID, "signatureId": rj.SignatureID, "signatureLayer": rj.SignatureLayer,
	}, sf.RBSDR)
	for _, id := range sf.NoProjectMembers {
		if snap.Entity(id).Found {
			t.Fatalf("single-file snapshot leaked project member %s", id)
		}
	}
	// stdin virtual context.
	stdinID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeStdinVirtual, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/stdin.rb"}
	stdinSet, err := BuildSingleFile(context.Background(), stdinID, []byte{0xff}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	stdinSnap := stdinSet.Snapshots()[0]
	if stdinSnap.ContextStatus() != ContextStdinVirtual || !stdinSnap.Partial() || len(stdinSnap.symbols) != 0 || len(stdinSnap.Diagnostics()) == 0 {
		t.Fatalf("stdin snapshot mismatch: ctx=%s partial=%v symbols=%d diags=%d", stdinSnap.ContextStatus(), stdinSnap.Partial(), len(stdinSnap.symbols), len(stdinSnap.Diagnostics()))
	}
	// Immediate syntax summaries.
	clean, err := BuildFileSyntax(context.Background(), id, []byte("class X\n  def y; args.outputs[:a] = []; end\nend\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if string(clean.ContextStatus) != exp.Syntax.Clean.ContextStatus || clean.Partial != exp.Syntax.Clean.Partial {
		t.Fatalf("syntax clean metadata mismatch")
	}
	var cleanSyms []string
	for _, s := range clean.Symbols {
		cleanSyms = append(cleanSyms, s.ID)
	}
	if !slicesEqual(cleanSyms, exp.Syntax.Clean.Symbols) {
		t.Fatalf("syntax clean symbols = %v want %v", cleanSyms, exp.Syntax.Clean.Symbols)
	}
	var rts []string
	for _, rt := range clean.RenderTargets {
		rts = append(rts, rt.Symbol)
	}
	if !slicesEqual(rts, exp.Syntax.Clean.RenderTargets) {
		t.Fatalf("syntax clean render targets = %v want %v", rts, exp.Syntax.Clean.RenderTargets)
	}
	mal, err := BuildFileSyntax(context.Background(), id, []byte("class X\n  def y(\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if mal.Partial != exp.Syntax.Malformed.Partial || mal.File.ParseStatus != exp.Syntax.Malformed.ParseStatus {
		t.Fatalf("malformed syntax summary mismatch: %+v", mal.File)
	}
	inv, err := BuildFileSyntax(context.Background(), id, []byte{0xff}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Partial != exp.Syntax.InvalidUTF8.Partial || inv.File.ParseStatus != exp.Syntax.InvalidUTF8.ParseStatus ||
		len(inv.Diagnostics) == 0 || inv.Diagnostics[0].Code != exp.Syntax.InvalidUTF8.DiagnosticCode {
		t.Fatalf("invalid utf8 syntax summary mismatch: file=%+v diags=%+v", inv.File, inv.Diagnostics)
	}
}
