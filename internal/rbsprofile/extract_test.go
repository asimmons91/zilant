package rbsprofile

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/metadata"
)

func fixtureRoot() string { return filepath.Join("..", "..", "testdata", "fixtures", "f14") }

func fixturePins() Pins {
	var p Pins
	p.Upstream.Commit = "0123456789abcdef0123456789abcdef01234567"
	p.Upstream.Tag = "3.0.0"
	p.Upstream.ArchiveSHA256 = strings.Repeat("a", 64)
	p.Upstream.SourceTreeSHA256 = strings.Repeat("b", 64)
	p.PatchSeries = []PatchPin{{Order: 1, Name: "dragonruby-mruby-1.patch", SHA256: strings.Repeat("c", 64)}}
	p.PatchedTreeSHA256 = strings.Repeat("d", 64)
	p.PatchedTreeFiles = 12
	return p
}

func findCoreEntity(cp *metadata.CoreProfileMetadata, id string) (metadata.CoreProfileEntity, bool) {
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			if e.ID == id {
				return e, true
			}
		}
	}
	return metadata.CoreProfileEntity{}, false
}

func TestExtractMiniTreeInventoryAvailabilityAndProvenance(t *testing.T) {
	cp, err := Extract(ExtractInput{
		TreeRoot: filepath.Join(fixtureRoot(), "mini-tree"), Pins: fixturePins(),
		PatchTouched: map[string][]string{"src/core.c": {"dragonruby-mruby-1.patch"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cp.EngineProfileID != "dragonruby-7.25" || cp.ReleaseVersion != "7.25" || cp.MRubyVersion != "3.0.0" {
		t.Fatalf("profile identity = %+v", cp)
	}
	expectedAvailable := []string{
		"Array", "BareError", "Enumerable", "Kernel", "Array#size", "Array#length", "Array#each",
		"Enumerable#count", "Array.new", "Array#pair", "Array#macro_method", "Array::LIMIT",
		"Array::INFINITY", "Kernel#puts", "Kernel#helper", "Rat", "Rat#new", "Rat#[]", "Rat.make",
		"Math", "Math::DomainError", "Math::DomainError#msg", "Array::Constants",
		"Array#marker", "Array#writer=", "Array#both", "Array#both=", "Array#commented_reader",
		"Array#commented_both", "Array#commented_both=", "Array#commented_other", "Array#commented_other=", "Array.single_reader",
		"Array.single_both", "Array.single_both=", "Array.shared", "Array#shared",
		"Array::SAMPLE", "EnumerableConst", "Enumerable::NONE",
	}
	for _, id := range expectedAvailable {
		e, ok := findCoreEntity(cp, id)
		if !ok {
			t.Errorf("missing expected available core entity %s", id)
			continue
		}
		if e.Status != "available" {
			t.Errorf("%s status = %s, want available", id, e.Status)
		}
	}
	size, _ := findCoreEntity(cp, "Array#size")
	if len(size.Provenance) == 0 || size.Provenance[0].Kind != "source" || !strings.HasPrefix(size.Provenance[0].Ref, "src/core.c:") {
		t.Errorf("Array#size provenance = %+v", size.Provenance)
	}
	pair, ok := findCoreEntity(cp, "Array#pair")
	if !ok || pair.Kind != "module-function" || len(pair.Aliases) != 2 || pair.Aliases[0] != "Array.duo" || pair.Aliases[1] != "Array.pair" {
		t.Errorf("module-function entity = %+v %v", pair, ok)
	}
	each, _ := findCoreEntity(cp, "Array#each")
	if len(each.Aliases) != 3 || each.Aliases[0] != "Array#choose" || each.Aliases[1] != "Array#collect" || each.Aliases[2] != "Array#map" {
		t.Errorf("Ruby alias/alias_method mapping = %+v", each.Aliases)
	}
	pairEntity, _ := findCoreEntity(cp, "Array#pair")
	if len(pairEntity.Aliases) != 2 || pairEntity.Aliases[0] != "Array.duo" || pairEntity.Aliases[1] != "Array.pair" {
		t.Errorf("module-function alias mapping = %+v", pairEntity.Aliases)
	}
	if _, ok := findCoreEntity(cp, "Array#ghost_from_comment"); ok {
		t.Error("commented-out method registration was extracted")
	}
	sharedSingleton, _ := findCoreEntity(cp, "Array.shared")
	if len(sharedSingleton.Aliases) != 1 || sharedSingleton.Aliases[0] != "Array.other" {
		t.Errorf("singleton alias mapping = %+v", sharedSingleton.Aliases)
	}
	sharedInstance, _ := findCoreEntity(cp, "Array#shared")
	if len(sharedInstance.Aliases) != 0 {
		t.Errorf("singleton alias leaked to instance method: %+v", sharedInstance.Aliases)
	}
	cond, ok := findCoreEntity(cp, "Array#conditional_method")
	if !ok || cond.Status != "uncertain" || !strings.Contains(cond.Notes, "Preprocessor-conditional") {
		t.Errorf("conditional method = %+v %v", cond, ok)
	}
	constant, ok := findCoreEntity(cp, "Array::LIMIT")
	if !ok || constant.Kind != "constant" || constant.Status != "available" {
		t.Errorf("constant entity = %+v %v", constant, ok)
	}
	for _, id := range []string{"Demo", "Demo#run", "Demo#helper"} {
		e, ok := findCoreEntity(cp, id)
		if !ok || e.Status != "uncertain" {
			t.Errorf("gem entity %s = %+v %v, want uncertain", id, e, ok)
			continue
		}
		if e.Notes == "" {
			t.Errorf("gem entity %s missing uncertainty notes", id)
		}
		foundGem := false
		for _, p := range e.Provenance {
			if p.Kind == "mrbgem" && p.Ref == "mrbgems/mruby-demo" {
				foundGem = true
			}
		}
		if !foundGem {
			t.Errorf("gem entity %s missing mrbgem provenance: %+v", id, e.Provenance)
		}
	}
	if _, ok := findCoreEntity(cp, "ToolOnly"); ok {
		t.Error("mruby-bin-tool should be excluded from runtime API inventory")
	}
	data, ok := findCoreEntity(cp, "Data")
	if !ok || data.Status != "absent" || data.Notes == "" || len(data.Provenance) == 0 || data.Provenance[0].Kind != "absence" {
		t.Errorf("Data absence entity = %+v %v", data, ok)
	}
	// Patch sensitivity attaches to all entities from touched source files.
	if len(size.PatchRefs) != 1 || size.PatchRefs[0] != "dragonruby-mruby-1.patch" {
		t.Errorf("Array#size patchRefs = %v", size.PatchRefs)
	}
	if len(cp.PatchChanged) == 0 {
		t.Fatal("patchChanged list empty")
	}
	for _, pc := range cp.PatchChanged {
		if len(pc.PatchRefs) == 0 || pc.EntityID == "" {
			t.Errorf("invalid patchChanged row %+v", pc)
		}
	}
	macroConst, ok := findCoreEntity(cp, "Array::Constants::ALPHA")
	if !ok || macroConst.Status != "uncertain" || !strings.Contains(macroConst.Notes, "Macro/helper-generated") {
		t.Errorf("macro-generated conditional constant = %+v %v", macroConst, ok)
	}
	if cp.Coverage.Total == 0 || cp.Coverage.Available == 0 || cp.Coverage.Uncertain == 0 || cp.Coverage.Absent != 1 {
		t.Fatalf("coverage = %+v", cp.Coverage)
	}
	if cp.Reviewer == "" || len(cp.Provenance) == 0 {
		t.Fatal("core profile missing provenance/reviewer")
	}
}

func TestExtractDeterministic(t *testing.T) {
	in := ExtractInput{TreeRoot: filepath.Join(fixtureRoot(), "mini-tree"), Pins: fixturePins(), PatchTouched: map[string][]string{"src/core.c": {"dragonruby-mruby-1.patch"}}}
	a, err := Extract(in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Extract(in)
	if err != nil {
		t.Fatal(err)
	}
	ba, _ := metadata.CanonicalJSON(a, true)
	bb, _ := metadata.CanonicalJSON(b, true)
	if string(ba) != string(bb) {
		t.Fatal("extraction not deterministic")
	}
}

func writeFactsPack(t *testing.T) string {
	t.Helper()
	rbsRules := []metadata.RuleMetadata{
		{ID: "rbs/expected-token", Title: "Expected RBS token", Provider: "rbs", DefaultSeverity: "error", Preset: "recommended", Provenance: []string{"test"}, Reviewer: "test"},
		{ID: "rbs/invalid-inline-annotation", Title: "Invalid inline RBS annotation", Provider: "rbs", DefaultSeverity: "error", Preset: "recommended", Provenance: []string{"test"}, Reviewer: "test"},
		{ID: "rbs/invalid-inline-directive", Title: "Invalid inline RBS directive", Provider: "rbs", DefaultSeverity: "error", Preset: "recommended", Provenance: []string{"test"}, Reviewer: "test"},
		{ID: "rbs/invalid-literal", Title: "Invalid RBS literal", Provider: "rbs", DefaultSeverity: "error", Preset: "recommended", Provenance: []string{"test"}, Reviewer: "test"},
		{ID: "rbs/limit-exceeded", Title: "RBS parser limit exceeded", Provider: "rbs", DefaultSeverity: "error", Preset: "recommended", Provenance: []string{"test"}, Reviewer: "test"},
		{ID: "rbs/unexpected-token", Title: "Unexpected RBS token", Provider: "rbs", DefaultSeverity: "error", Preset: "recommended", Provenance: []string{"test"}, Reviewer: "test"},
		{ID: "rbs/unterminated-construct", Title: "Unterminated RBS construct", Provider: "rbs", DefaultSeverity: "error", Preset: "recommended", Provenance: []string{"test"}, Reviewer: "test"},
	}
	entities := []metadata.APIEntity{
		{ID: "DR.read_file", Kind: "method", Provider: "dragonruby", Confidence: "oss-verified", Provenance: []string{"fixture:1"}, Reviewer: "fixture"},
		{ID: "GTK::Args#outputs", Kind: "method", Provider: "dragonruby", Confidence: "oss-verified", Provenance: []string{"fixture:2"}, Reviewer: "fixture"},
		{ID: "Kernel#tick_count", Kind: "method", Provider: "dragonruby", Confidence: "oss-verified", Provenance: []string{"fixture:3"}, Reviewer: "fixture"},
		{ID: "Kernel#version_pro?", Kind: "method", Provider: "dragonruby", Confidence: "oss-verified", Provenance: []string{"fixture:4"}, Reviewer: "fixture"},
	}
	raw, err := json.Marshal(map[string]any{
		"api":   metadata.APICatalog{Entities: entities},
		"rules": rbsRules,
	})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "facts.json")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func generateMini(t *testing.T) *Output {
	t.Helper()
	out, err := Generate(context.Background(), GenerateConfig{
		TreeRoot:         filepath.Join(fixtureRoot(), "mini-tree"),
		OverlayPath:      filepath.Join(fixtureRoot(), "mini-overlay.json"),
		MetadataPackPath: writeFactsPack(t),
		Pins:             fixturePins(),
		PatchTouched:     map[string][]string{"src/core.c": {"dragonruby-mruby-1.patch"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGenerateMiniTreeArtifactsJoinsAndDeterminism(t *testing.T) {
	out := generateMini(t)
	out2 := generateMini(t)
	if out.RBS.CoreProfile.Reviewer != "fixture-reviewer" || out.RBS.Reviewer != "fixture-reviewer" {
		t.Fatalf("reviewer = %q / %q", out.RBS.CoreProfile.Reviewer, out.RBS.Reviewer)
	}
	ghost, ok := findCoreEntity(&out.RBS.CoreProfile, "Ghost")
	if !ok || ghost.Status != "absent" {
		t.Fatalf("overlay absent entity = %+v %v", ghost, ok)
	}
	size, _ := findCoreEntity(&out.RBS.CoreProfile, "Array#size")
	if size.Status != "available" {
		t.Fatalf("Array#size status = %s", size.Status)
	}
	if len(out.RBS.SignaturePacks) != 1 || len(out.RBS.SignaturePacks[0].Layers) != 2 {
		t.Fatalf("signature packs/layers = %+v", out.RBS.SignaturePacks)
	}
	coreRBS := string(out.PackFiles["core/core.rbs"])
	for _, want := range []string{"class Array", "class BareError", "def size: () -> Integer", "def self?.pair", "alias map each", "alias collect each", "alias choose each", "alias self.duo self.pair", "module Kernel", "def marker:", "def writer=:", "def both:", "def both=:", "def commented_reader:", "def commented_both:", "def commented_other=:", "def self.single_reader:", "def self.single_both:", "def self.single_both=:", "alias self.other self.shared", "SAMPLE: untyped", "NONE: untyped", "EnumerableConst: untyped"} {
		if !strings.Contains(coreRBS, want) {
			t.Errorf("core RBS missing %q\n%s", want, coreRBS)
		}
	}
	if strings.Contains(coreRBS, "class Demo") || strings.Contains(coreRBS, "conditional_method") {
		t.Errorf("uncertain gem/conditional entity leaked into core RBS\n%s", coreRBS)
	}
	if strings.Contains(coreRBS, "Data") || strings.Contains(coreRBS, "Ghost") {
		t.Error("absent/uncertain entities leaked into available core RBS layer")
	}
	dragonRBS := string(out.PackFiles["dragonruby/dragonruby.rbs"])
	for _, want := range []string{"module DR", "module Kernel", "class GTK::Args", "def outputs: (?) -> untyped", "def tick_count: () -> untyped", "def version_pro?: (?) -> untyped", "def self.read_file: (?) -> untyped"} {
		if !strings.Contains(dragonRBS, want) {
			t.Errorf("dragon RBS missing %q\n%s", want, dragonRBS)
		}
	}
	sp := out.RBS.SignaturePacks[0]
	if err := metadata.ValidateSignaturePackMetadata(&sp, "dragonruby-7.25", "7.25"); err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	// Joins cover every API entity plus every available core entity.
	j := out.RBS.Joins
	if j.Coverage.BySourceKind["api-entity"].Total != 4 || j.Coverage.BySourceKind["core-profile"].Total != out.RBS.CoreProfile.Coverage.Available {
		t.Fatalf("join coverage = %+v", j.Coverage)
	}
	rowBySource := map[string]metadata.RBSJoinRow{}
	for _, row := range j.Rows {
		rowBySource[row.SourceKind+":"+row.SourceID] = row
	}
	if row, ok := rowBySource["api-entity:Kernel#tick_count"]; !ok || row.SignatureStatus != "signed" || row.TargetLayer != "dragonruby" {
		t.Fatalf("Kernel#tick_count join = %+v %v", row, ok)
	}
	if row, ok := rowBySource["api-entity:GTK::Args#outputs"]; !ok || row.SignatureStatus != "untyped" || row.Rationale == "" {
		t.Fatalf("GTK::Args#outputs join = %+v %v", row, ok)
	}
	if row, ok := rowBySource["core-profile:Array#size"]; !ok || row.SignatureStatus != "signed" || row.TargetLayer != "core" {
		t.Fatalf("Array#size join = %+v %v", row, ok)
	}
	if _, exists := rowBySource["core-profile:Ghost"]; exists {
		t.Fatal("absent core entity must not be joined")
	}
	ownerNames := map[string]string{}
	for _, o := range j.Owners {
		ownerNames[o.Name] = o.Kind
	}
	if ownerNames["Kernel"] != "module" || ownerNames["DR"] != "module" || ownerNames["GTK::Args"] != "class" {
		t.Fatalf("owner joins = %v", ownerNames)
	}
	// Determinism.
	if string(out.ManifestBytes) != string(out2.ManifestBytes) || string(out.OverlayBytes) != string(out2.OverlayBytes) || string(out.CoverageBytes) != string(out2.CoverageBytes) {
		t.Fatal("generation outputs not deterministic")
	}
	for k, v := range out.PackFiles {
		if string(v) != string(out2.PackFiles[k]) {
			t.Fatalf("pack file %s not deterministic", k)
		}
	}
	// Write/check workflow in temp repo root and stale-file cleanup.
	repo := t.TempDir()
	if err := WriteOutputs(repo, out); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutputs(repo, out); err != nil {
		t.Fatalf("check after write: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "docs", "rbs-coverage.json")); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(repo, "internal", "rbssigs", "packs", "dragonruby-7.25", "stale.rbs")
	if err := os.WriteFile(stale, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteOutputs(repo, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale generated file was not removed: %v", err)
	}
	packFile := filepath.Join(repo, "internal", "rbssigs", "packs", "dragonruby-7.25", "core", "core.rbs")
	if err := os.WriteFile(packFile, []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutputs(repo, out); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("check tampered output err = %v", err)
	}
	// A second additive profile pack is accepted; orphan pack directories are rejected.
	if err := WriteOutputs(repo, out); err != nil {
		t.Fatal(err)
	}
	other := out.RBS.SignaturePacks[0]
	other.ID = "sigpack-dragonruby-7.26"
	other.EngineProfileID = "dragonruby-7.26"
	other.ReleaseVersion = "7.26"
	other.EmbeddedAsset = "internal/rbssigs/packs/dragonruby-7.26"
	otherBytes, err := metadata.CanonicalJSON(other, true)
	if err != nil {
		t.Fatal(err)
	}
	otherDir := filepath.Join(repo, "internal", "rbssigs", "packs", "dragonruby-7.26")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherDir, "manifest.json"), append(otherBytes, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"core/core.rbs", "dragonruby/dragonruby.rbs"} {
		if err := os.MkdirAll(filepath.Join(otherDir, filepath.Dir(filepath.FromSlash(rel))), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(otherDir, filepath.FromSlash(rel)), out.PackFiles[rel], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckOutputs(repo, out); err != nil {
		t.Fatalf("second additive profile broke CheckOutputs: %v", err)
	}
	extraOther := filepath.Join(otherDir, "core", "extra.rbs")
	if err := os.WriteFile(extraOther, []byte("class Extra\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutputs(repo, out); err == nil || !strings.Contains(err.Error(), "unmanifested") {
		t.Fatalf("other profile unmanifested file err = %v", err)
	}
	_ = os.Remove(extraOther)
	otherCore := filepath.Join(otherDir, "core", "core.rbs")
	if err := os.WriteFile(otherCore, []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutputs(repo, out); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("other profile hash mismatch err = %v", err)
	}
	if err := os.WriteFile(otherCore, out.PackFiles["core/core.rbs"], 0o644); err != nil {
		t.Fatal(err)
	}
	otherDragon := filepath.Join(otherDir, "dragonruby", "dragonruby.rbs")
	if err := os.Remove(otherDragon); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutputs(repo, out); err == nil || !strings.Contains(err.Error(), "missing from signature pack") {
		t.Fatalf("other profile missing source err = %v", err)
	}
	if err := os.WriteFile(otherDragon, out.PackFiles["dragonruby/dragonruby.rbs"], 0o644); err != nil {
		t.Fatal(err)
	}
	orphanDir := filepath.Join(repo, "internal", "rbssigs", "packs", "orphan")
	if err := os.MkdirAll(orphanDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanDir, "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutputs(repo, out); err == nil || !strings.Contains(err.Error(), "orphan") {
		t.Fatalf("orphan pack directory err = %v", err)
	}
}

func TestGenerateRejectsInvalidOverlayInputs(t *testing.T) {
	base, err := os.ReadFile(filepath.Join(fixtureRoot(), "mini-overlay.json"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		mut  func(map[string]any)
		want string
	}{
		{"unknown core signature", func(m map[string]any) {
			m["coreSignatures"] = []map[string]any{{"entityId": "Nope#missing", "signature": "() -> void", "status": "signed"}}
		}, "unknown entity"},
		{"signed missing signature", func(m map[string]any) {
			m["coreSignatures"] = []map[string]any{{"entityId": "Array#size", "status": "signed", "rationale": "test"}}
		}, "requires signature"},
		{"untyped missing rationale", func(m map[string]any) {
			m["dragonRubySignatures"] = []map[string]any{{"entityId": "GTK::Args#outputs", "status": "untyped"}}
		}, "requires rationale"},
		{"unknown owner kind", func(m map[string]any) {
			m["ownerKinds"] = map[string]any{"Nope": "module"}
		}, "unknown API owner"},
		{"duplicate core availability", func(m map[string]any) {
			a := m["coreAvailability"].([]any)
			a = append(a, map[string]any{
				"id": "Ghost", "kind": "class", "status": "uncertain", "notes": "duplicate",
				"provenance": []any{map[string]any{"kind": "review", "ref": "fixture"}}, "reviewer": "r",
			})
			m["coreAvailability"] = a
		}, "duplicate entity id"},
		{"mismatched core availability kind", func(m map[string]any) {
			a := m["coreAvailability"].([]any)
			a = append(a, map[string]any{
				"id": "Array", "kind": "module", "status": "uncertain", "notes": "wrong kind",
				"provenance": []any{map[string]any{"kind": "review", "ref": "fixture"}}, "reviewer": "r",
			})
			m["coreAvailability"] = a
		}, "does not match profile kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(base, &m); err != nil {
				t.Fatal(err)
			}
			tc.mut(m)
			var ov CuratedOverlay
			raw, _ := json.Marshal(m)
			if err := metadata.DecodeStrict(raw, &ov, false); err != nil {
				t.Fatal(err)
			}
			_, err := Generate(context.Background(), GenerateConfig{
				TreeRoot: filepath.Join(fixtureRoot(), "mini-tree"), OverlayOverride: &ov,
				MetadataPackPath: writeFactsPack(t), Pins: fixturePins(),
				PatchTouched: map[string][]string{"src/core.c": {"dragonruby-mruby-1.patch"}},
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Generate err = %v, want %q", err, tc.want)
			}
		})
	}
	// Unknown JSON field in curated overlay rejected by strict decoding.
	var ov CuratedOverlay
	bad := strings.Replace(string(base), `"reviewer":`, `"unexpectedField": true, "reviewer":`, 1)
	if err := metadata.DecodeStrict([]byte(bad), &ov, false); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("strict overlay decode err = %v", err)
	}
}

func TestBuildCoreLayerClassAlias(t *testing.T) {
	cp := &metadata.CoreProfileMetadata{
		Inventory: []metadata.CoreProfileGroup{{
			Kind: "class",
			Entities: []metadata.CoreProfileEntity{{
				ID: "Array", Kind: "class", Status: "available", Aliases: []string{"ArrayAlias"},
				Provenance: []metadata.CoreProvenance{{Kind: "source", Ref: "src/array.c:1"}}, Reviewer: "test",
			}},
		}},
	}
	rbs, decls, _, _, err := buildCoreLayer(cp, map[string]SignatureOverlay{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rbs, "class ArrayAlias = Array\n") {
		t.Fatalf("class alias RBS missing:\n%s", rbs)
	}
	found := false
	for _, d := range decls {
		if d.ID == "Array" && len(d.Aliases) == 1 && d.Aliases[0] == "ArrayAlias" {
			found = true
		}
	}
	if !found {
		t.Fatalf("class alias declaration index missing: %+v", decls)
	}
}

func TestStripRubyInlineComment(t *testing.T) {
	cases := map[string]string{
		"attr_reader :name # comment":        "attr_reader :name ",
		`attr_reader :"hash#name" # comment`: `attr_reader :"hash#name" `,
		`attr_reader "escaped\"#name" # c`:   `attr_reader "escaped\"#name" `,
		"attr_reader :none":                  "attr_reader :none",
	}
	for in, want := range cases {
		if got := stripRubyInlineComment(in); got != want {
			t.Errorf("stripRubyInlineComment(%q) = %q, want %q", in, got, want)
		}
	}
}
