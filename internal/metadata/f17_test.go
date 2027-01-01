package metadata

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/asimmons91/zilant/internal/golden"
)

func cloneF17Pack(t *testing.T, p *Pack) Pack {
	t.Helper()
	b, err := p.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	var cp Pack
	if err := DecodeStrict(b, &cp, false); err != nil {
		t.Fatal(err)
	}
	return cp
}

func mustF17Profile(t *testing.T) (*Registry, *Pack) {
	t.Helper()
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := reg.ProfileByID(ProfileID725)
	if !ok {
		t.Fatal("dragonruby-7.25 missing")
	}
	return reg, p
}

func readF17Fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "f17", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestF17CommittedMetadataInventoryAndQueries(t *testing.T) {
	reg, p := mustF17Profile(t)
	if len(p.API.Entities) != 1856 {
		t.Fatalf("API entities = %d, want preserved 1856", len(p.API.Entities))
	}
	if len(p.Rules) != 73 {
		t.Fatalf("rules = %d, want 73", len(p.Rules))
	}
	providers := map[string]int{}
	for _, r := range p.Rules {
		providers[r.Provider]++
	}
	if providers["lint"] != 14 || providers["config"] != 7 || providers["asset"] != 11 || providers["hlsl"] != 19 {
		t.Fatalf("rule providers = %+v", providers)
	}
	if r, ok := reg.Rule("correctness/duplicate-method-definition"); !ok || r.DefaultSeverity != "warning" || r.Kind != "rule" {
		t.Fatalf("duplicate-method severity correction missing: %+v %v", r, ok)
	}
	if r, ok := reg.Rule("dragonruby/deprecated-api"); !ok || r.Title != "Deprecated API" || r.FixSafety != "unsafe" {
		t.Fatalf("deprecated-api narrowing missing: %+v %v", r, ok)
	}
	for _, id := range []string{
		"correctness/unreachable-code", "correctness/unused-parameter", "dragonruby/removed-api",
		"dragonruby/invalid-arity", "dragonruby/unknown-argument-key", "dragonruby/invalid-enum-value",
		"lint/unknown-suppression-rule", "lint/invalid-suppression",
		"config/runtime-malformed-line", "config/runtime-appname-length", "config/runtime-limit-exceeded",
		"asset/missing", "asset/overlay-unverified", "asset/limit-exceeded",
		"hlsl/unexpected-token", "hlsl/texture-binding-limit", "hlsl/render-target-unresolved",
	} {
		if !reg.HasRule(id) {
			t.Fatalf("missing F17 rule %q", id)
		}
	}
	if r, _ := reg.Rule("lint/unknown-suppression-rule"); r.Kind != "infrastructure" || r.Preset != "" {
		t.Fatalf("infrastructure rule metadata invalid: %+v", r)
	}
	if r, _ := reg.Rule("hlsl/texture-binding-limit"); r.DefaultSeverity != "warning" || r.Provider != "hlsl" {
		t.Fatalf("hlsl/texture-binding-limit metadata invalid: %+v", r)
	}

	// Callable contracts and authoritative gating.
	dr, ok := reg.Contract("DR.read_file")
	if !ok || !dr.Authoritative || dr.Status != "curated" || dr.ContractID != "contract.DR.read_file" {
		t.Fatalf("DR.read_file contract = %+v %v", dr, ok)
	}
	min, max, ok := dr.ClosedArity()
	if !ok || min != 1 || max == nil || *max != 1 {
		t.Fatalf("DR.read_file closed arity = %d/%v/%v", min, max, ok)
	}
	if _, ok := reg.ContractByID("contract.Kernel.tick_count"); !ok {
		t.Fatal("contract lookup by ID failed")
	}
	if sp, ok := reg.Contract("GTK::Outputs#sprites"); ok && sp.Authoritative {
		t.Fatalf("partial contract marked authoritative: %+v", sp)
	} else if _, _, closed := sp.ClosedArity(); closed {
		t.Fatal("partial contract returned closed arity")
	}

	// Schemas/enums/ranges and gating.
	if _, ok := reg.Schema("schema.shader.uniform.descriptor"); !ok {
		t.Fatal("uniform descriptor schema missing")
	}
	if q, ok := reg.SchemaField("field.shader.uniform.descriptor.type"); !ok || q.Field.EnumID != "enum.shader.uniform_type" || q.ClosedEnum {
		t.Fatalf("uniform type field = %+v %v", q, ok)
	}
	if gate := reg.EnumValueGate("enum.shader.uniform_type", "int"); gate.Authoritative || !gate.Known {
		t.Fatalf("unknown enum domain must not be authoritative: %+v", gate)
	}
	if _, ok := reg.ConfigKey("game_metadata", "orientation_both"); !ok {
		t.Fatal("derived orientation_both metadata missing")
	}
	if q, ok := reg.ConfigKey("game_metadata", "devtitle"); !ok || q.Key.Description == "" {
		t.Fatalf("config key description missing: %+v %v", q, ok)
	}
	if s, ok := reg.ConfigSuggestion("game_metadata", "devname"); !ok || s.To != "devtitle" || s.Status != "curated" {
		t.Fatalf("devname suggestion = %+v %v", s, ok)
	}
	if d, ok := reg.ConfigDerivedKey("game_metadata", "orientation_both"); !ok || d.Settable || d.Explanation == "" {
		t.Fatalf("derived key = %+v %v", d, ok)
	}
	if q, ok := reg.ConfigKey("cvars", "renderer.background_sleep"); !ok || q.Key.Range == nil || q.Key.Range.Minimum == nil || *q.Key.Range.Minimum != 0 {
		t.Fatalf("background_sleep range = %+v %v", q, ok)
	}
	if q, ok := reg.ConfigKey("steam_metadata", "steam.username"); !ok || !q.Key.Sensitive {
		t.Fatalf("steam.username sensitivity = %+v %v", q, ok)
	}
	if cs, ok := reg.ConfigSchema("steam_metadata"); !ok || cs.Coverage != "partial" || len(cs.TierNotes) == 0 || len(cs.Ambiguities) == 0 {
		t.Fatalf("steam schema metadata = %+v %v", cs, ok)
	}
	if cs, _ := reg.ConfigSchema("game_metadata"); len(cs.Keys) != 23 || len(cs.Suggestions) != 1 || len(cs.DerivedKeys) != 1 {
		t.Fatalf("game_metadata inventory = %+v", cs)
	}
	for _, cs := range p.ConfigSchemas {
		for _, k := range cs.Keys {
			if strings.TrimSpace(k.Description) == "" {
				t.Fatalf("config key %s/%s missing description", cs.ID, k.Name)
			}
		}
	}

	// Tiers and lifecycle gating.
	if q, ok := reg.TierAvailability("GTK::Outputs#shader", "standard"); !ok || q.Status != "denied" || !q.Authoritative {
		t.Fatalf("shader standard tier = %+v %v", q, ok)
	}
	if q, ok := reg.TierAvailability("GTK#dlopen", "standard"); !ok || q.Status != "uncertain" || q.Authoritative {
		t.Fatalf("dlopen standard tier = %+v %v", q, ok)
	}
	if _, ok := reg.Lifecycle("DR.read_file"); ok {
		t.Fatal("unexpected authoritative lifecycle data for DR.read_file")
	}

	// RBS absence join and asset annotation normalization.
	if a, ok := reg.RBSCoreAvailability("Data"); !ok || a.Status != "absent" || a.Absence == nil || a.Absence.ID != "absence.Data" {
		t.Fatalf("Data absence join = %+v %v", a, ok)
	}
	if a, ok := reg.RBSCoreAvailability("Struct"); !ok || a.Status != "uncertain" {
		t.Fatalf("Struct availability = %+v %v", a, ok)
	}
	if a, ok := reg.RBSCoreAvailability("String"); ok && a.Absence != nil {
		t.Fatalf("available core entity must not carry absence evidence: %+v", a)
	}
	if _, ok := reg.AbsenceJoin("Data"); !ok {
		t.Fatal("AbsenceJoin(Data) lookup failed")
	}
	anns := reg.AssetAnnotations()
	if len(anns) != 6 {
		// 4 baseline roles + 2 new canonical roles; source slots are separate.
		t.Fatalf("normalized annotations = %d, want 6", len(anns))
	}
	var sprites *NormalizedAssetAnnotation
	for i := range anns {
		if anns[i].OwnerID == "GTK::Outputs#sprites" {
			sprites = &anns[i]
		}
	}
	if sprites == nil || !sprites.SymbolsAllowed || sprites.Status != "confirmed" || !sprites.Authoritative || sprites.ValuePolicy != "static-literal" {
		t.Fatalf("sprites normalized annotation = %+v", sprites)
	}
	if len(sprites.LegacySources) != 2 || len(sprites.Provenance) == 0 || len(sprites.Reviewers) == 0 {
		t.Fatalf("sprites legacy merge lost provenance: %+v", sprites)
	}
	if got := reg.AssetAnnotationsForEntity("GTK::Outputs#audio"); len(got) != 1 || got[0].Status != "curated" || !got[0].Authoritative {
		t.Fatalf("audio annotations = %+v", got)
	}
	if got := reg.AssetAnnotationsForField("field.GTK.Outputs.sounds.element.path"); len(got) != 1 || got[0].Resolver != "loader" {
		t.Fatalf("sounds field annotations = %+v", got)
	}
	if got := reg.SourceResolvers("Object#require"); len(got) != 2 {
		t.Fatalf("require source resolvers = %+v", got)
	}
	if sr, ok := reg.SourceResolverForExtension("Object#require", ".hlsl"); !ok || sr.Resolver != "shader-source" || sr.Base != "game-root" {
		t.Fatalf("require shader source resolver = %+v %v", sr, ok)
	}
	if sr, ok := reg.SourceResolverForExtension("Object#require_relative", ".rb"); !ok || sr.Resolver != "ruby-source" || sr.Base != "containing-file" {
		t.Fatalf("require_relative ruby source resolver = %+v %v", sr, ok)
	}

	// Asset suffix metadata and classification.
	if c, ok := reg.AssetClassification(".frag.hlsl"); !ok || c.Kind != "shader" || c.Status != "observed" || c.Suffix != ".frag.hlsl" {
		t.Fatalf("frag.hlsl classification = %+v %v", c, ok)
	}
	if c, ok := reg.AssetClassification(".glsl"); !ok || c.Status != "documented-unverified" {
		t.Fatalf("glsl classification = %+v %v", c, ok)
	}
	hasFormatting := func(caps []string) bool {
		for _, c := range caps {
			if c == "formatting" {
				return true
			}
		}
		return false
	}
	if c, _ := reg.AssetClassification(".hlsl"); !hasFormatting(c.Capabilities) {
		t.Fatalf("hlsl should be formatting-capable: %+v", c)
	}
	if c, _ := reg.AssetClassification(".glsl"); hasFormatting(c.Capabilities) {
		t.Fatalf("glsl must exclude formatting capability: %+v", c)
	}

	// HLSL structured facts and rule-ID normalization.
	h := reg.HLSLProfile()
	if h.EntryPointStatus != "observed" || h.WrapperStatus != "uncertain" || h.Toolchain.ShadercrossStatus != "observed" ||
		h.Toolchain.DXCStatus != "uncertain" || h.Textures.Status != "confirmed" || len(h.RuleIDMappings) != 19 {
		t.Fatalf("hlsl F17 facts = %+v", h)
	}
	if raw, res, ok := reg.HLSLRenderTargetOverflowRuleID(); !ok || raw != "texture-binding-limit" || res.Canonical != "hlsl/texture-binding-limit" || !res.Legacy {
		t.Fatalf("overflow rule mapping = %q %+v %v", raw, res, ok)
	}
	if res, ok := reg.ResolveHLSLRuleID("hlsl/include-unresolved"); !ok || res.Legacy || res.Canonical != "hlsl/include-unresolved" {
		t.Fatalf("canonical hlsl rule resolution = %+v %v", res, ok)
	}
	if _, ok := reg.ResolveHLSLRuleID("not-a-rule"); ok {
		t.Fatal("unknown bare rule ID resolved")
	}

	// Curation gaps/leads/absence ledger.
	gaps := reg.CurationGaps()
	if len(gaps) != 13 {
		t.Fatalf("curation gaps = %d, want 13", len(gaps))
	}
	covered, deferred := 0, 0
	for _, g := range gaps {
		if g.Status == "covered" {
			covered++
		} else if g.Status == "silent-deferred" {
			deferred++
		} else {
			t.Fatalf("gap %s invalid status %q", g.ID, g.Status)
		}
	}
	if covered == 0 || deferred == 0 {
		t.Fatalf("gap status distribution covered=%d deferred=%d", covered, deferred)
	}
	if _, ok := reg.CurationGap("M3-GAP-012"); !ok {
		t.Fatal("M3-GAP-012 missing")
	}
	if len(p.Curation.AbsenceJoins) != 1 || len(p.Curation.UnannotatedCandidates) != 1 || len(p.Curation.StaleLeads) != 1 {
		t.Fatalf("curation ledgers = %+v", p.Curation)
	}
	covByArea := map[string]CoverageReport{}
	for _, c := range p.Coverage {
		covByArea[c.Area] = c
	}
	if covByArea["api"].Counts["canonicalAssetAnnotations"] != 6 || covByArea["api"].Counts["legacyAnnotationForms"] != 9 ||
		covByArea["api"].Counts["rawAnnotationForms"] != 11 || covByArea["api"].Counts["canonicalAnnotationForms"] != 2 {
		t.Fatalf("annotation coverage counts = %+v", covByArea["api"].Counts)
	}
	if covByArea["assetAnnotations"].Counts["legacyForms"] != 9 || covByArea["assetAnnotations"].Counts["canonicalForms"] != 2 ||
		covByArea["assetAnnotations"].Counts["rawForms"] != 11 {
		t.Fatalf("assetAnnotations coverage counts = %+v", covByArea["assetAnnotations"].Counts)
	}
	if covByArea["rules"].Counts["total"] != 73 || covByArea["hlsl"].Counts["canonicalRules"] != 19 ||
		covByArea["configSchemas"].Counts["descriptions"] != 46 || covByArea["assets"].Counts["suffixes"] != 2 {
		t.Fatalf("dimension coverage counts = %+v", covByArea)
	}

	// Query returns deep copies: mutating results must not affect the registry.
	schemas := reg.Schemas()
	schemas[0].Provenance[0] = "mutated"
	again, _ := reg.Schema(schemas[0].ID)
	if again.Provenance[0] == "mutated" {
		t.Fatal("schema query returned mutable shared state")
	}
	ann2 := reg.AssetAnnotations()
	ann2[0].Provenance[0] = "mutated"
	ann3 := reg.AssetAnnotations()
	if ann3[0].Provenance[0] == "mutated" {
		t.Fatal("annotation query returned mutable shared state")
	}
	dr2, _ := reg.Contract("DR.read_file")
	dr2.Provenance[0] = "mutated"
	dr3, _ := reg.Contract("DR.read_file")
	if dr3.Provenance[0] == "mutated" {
		t.Fatal("contract query returned mutable shared state")
	}
	h2 := reg.HLSLProfile()
	h2.RuleIDMappings[0].Provenance[0] = "mutated"
	h3 := reg.HLSLProfile()
	if h3.RuleIDMappings[0].Provenance[0] == "mutated" {
		t.Fatal("hlsl query returned mutable shared state")
	}
}

func TestF17ValidOverlayFixturePackAndQueries(t *testing.T) {
	_, p := mustF17Profile(t)
	var ov Overlay
	if err := DecodeStrict(readF17Fixture(t, "valid-overlay.json"), &ov, false); err != nil {
		t.Fatalf("valid overlay fixture decode: %v", err)
	}
	if ov.API == nil || len(ov.API.Entities) == 0 || len(ov.API.Schemas) == 0 {
		t.Fatal("valid overlay fixture missing API content")
	}
	base := cloneF17Pack(t, p)
	// Replace the existing entity under test and append the fixture-only
	// contract/schema/enum/source-resolver/annotation rows.
	for _, fe := range ov.API.Entities {
		replaced := false
		for i := range base.API.Entities {
			if base.API.Entities[i].ID == fe.ID {
				base.API.Entities[i] = fe
				replaced = true
				break
			}
		}
		if !replaced {
			t.Fatalf("fixture entity %q not present in committed pack", fe.ID)
		}
	}
	base.API.Schemas = append(base.API.Schemas, ov.API.Schemas...)
	base.API.Enums = append(base.API.Enums, ov.API.Enums...)
	base.API.SourceResolvers = append(base.API.SourceResolvers, ov.API.SourceResolvers...)
	base.API.AssetAnnotations = append(base.API.AssetAnnotations, ov.API.AssetAnnotations...)
	if err := SealPack(&base); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&base); err != nil {
		t.Fatalf("valid fixture pack validation: %v", err)
	}
	raw, err := base.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	fixtureReg, err := LoadPacks([][]byte{raw})
	if err != nil {
		t.Fatalf("load fixture pack: %v", err)
	}
	cq, ok := fixtureReg.Contract("GTK#calcstringbox")
	if !ok || !cq.Authoritative || cq.ContractID != "contract.GTK.calcstringbox" {
		t.Fatalf("fixture contract = %+v %v", cq, ok)
	}
	if _, _, closed := cq.ClosedArity(); closed {
		t.Fatalf("overloaded fixture contract must not return closed arity: %+v", cq)
	}
	if got := cq.RequiredKeywords(); len(got) != 0 {
		t.Fatalf("overloaded fixture keyword shape must be non-authoritative, got %v", got)
	}
	if gate := fixtureReg.EnumValueGate("enum.fixture.font_mode", "mono"); !gate.Authoritative || !gate.Allowed {
		t.Fatalf("closed enum allow gate = %+v", gate)
	}
	if gate := fixtureReg.EnumValueGate("enum.fixture.font_mode", "bogus"); !gate.Authoritative || gate.Allowed {
		t.Fatalf("closed enum deny gate = %+v", gate)
	}
	if gate := fixtureReg.FieldValueGate("field.GTK.calcstringbox.hash.font", "mono"); !gate.Authoritative || !gate.Allowed {
		t.Fatalf("field enum gate = %+v", gate)
	}
	if sc, ok := fixtureReg.Schema("schema.fixture.calcstringbox.hash"); !ok || sc.AdditionalKeys != "forbidden" {
		t.Fatalf("fixture schema = %+v %v", sc, ok)
	}
	anns := fixtureReg.AssetAnnotationsForEntity("GTK#calcstringbox")
	if len(anns) != 7 {
		t.Fatalf("fixture annotations = %+v", anns)
	}
	for _, ann := range anns {
		if (ann.AssetKind != "font" && ann.AssetKind != "any-file") || ann.Resolver == "" || !ann.Authoritative {
			t.Fatalf("fixture annotation invalid: %+v", ann)
		}
	}
	if got := fixtureReg.AssetAnnotationsForField("field.GTK.calcstringbox.keyword.font"); len(got) != 1 || got[0].Target != "keyword.font" ||
		!strings.Contains(strings.Join(got[0].LegacySources, ","), "contract-keywordRequired") {
		t.Fatalf("keyword annotation lookup = %+v", got)
	}
	if got := fixtureReg.AssetAnnotationsForField("field.GTK.calcstringbox.tuple.font"); len(got) != 1 || got[0].Target != "tuple[0]" {
		t.Fatalf("tuple annotation lookup = %+v", got)
	}
	if got := fixtureReg.AssetAnnotationsForField("field.GTK.calcstringbox.overload.text"); len(got) != 1 || got[0].Target != "overload[0].param.text" {
		t.Fatalf("overload annotation lookup = %+v", got)
	}
	if got := fixtureReg.AssetAnnotationsForField("field.GTK.calcstringbox.keywordrest.opts"); len(got) != 1 || got[0].Target != "keyword-rest.options" {
		t.Fatalf("keyword-rest annotation lookup = %+v", got)
	}
	if got := fixtureReg.AssetAnnotationsForField("field.GTK.calcstringbox.block.callback"); len(got) != 1 || got[0].Target != "block.callback" {
		t.Fatalf("block annotation lookup = %+v", got)
	}
	if got := fixtureReg.AssetAnnotationsForField("field.GTK.calcstringbox.variant.text"); len(got) != 1 || got[0].Target != "variant[0].param.text" {
		t.Fatalf("variant annotation lookup = %+v", got)
	}
	if len(cq.Overloads) != 1 || len(cq.Overloads[0].PositionalRequired) != 1 || cq.Overloads[0].PositionalRequired[0].ID != "field.GTK.calcstringbox.overload.text" {
		t.Fatalf("fixture overload = %+v", cq.Overloads)
	}
	if sc, ok := fixtureReg.Schema("schema.fixture.calcstringbox.tuple"); !ok || len(sc.Tuple) != 1 || sc.Tuple[0].Index == nil || *sc.Tuple[0].Index != 0 {
		t.Fatalf("fixture tuple schema = %+v %v", sc, ok)
	}
	if _, ok := fixtureReg.SourceResolverForExtension("GTK#calcstringbox", ".rb"); !ok {
		t.Fatal("fixture source resolver missing")
	}
	// Strict decode rejects unknown fields.
	var strict strictOverlayProbe
	if err := DecodeStrict([]byte(`{"layer":"x","reviewer":"r","source":"s","unknown":true}`), &strict, false); err == nil {
		t.Fatal("strict overlay unknown field accepted")
	}
}

type strictOverlayProbe struct {
	Layer    string `json:"layer"`
	Reviewer string `json:"reviewer"`
	Source   string `json:"source"`
}

func TestF17InvalidOverlayFixtureRejected(t *testing.T) {
	_, p := mustF17Profile(t)
	var ov Overlay
	if err := DecodeStrict(readF17Fixture(t, "invalid-overlay.json"), &ov, false); err != nil {
		t.Fatalf("invalid overlay fixture should decode strictly: %v", err)
	}
	base := cloneF17Pack(t, p)
	for _, fe := range ov.API.Entities {
		for i := range base.API.Entities {
			if base.API.Entities[i].ID == fe.ID {
				base.API.Entities[i].Contract = fe.Contract
			}
		}
	}
	if err := SealPack(&base); err != nil {
		t.Fatal(err)
	}
	err := ValidatePack(&base)
	if err == nil || !strings.Contains(err.Error(), "invalid status") {
		t.Fatalf("invalid overlay validation error = %v", err)
	}
}

func TestF17LegacyAnnotationMigrationFixtures(t *testing.T) {
	reg, p := mustF17Profile(t)
	var mock struct {
		ExpectedNormalized []struct {
			OwnerID        string   `json:"ownerId"`
			Target         string   `json:"target"`
			AssetKind      string   `json:"assetKind"`
			Direction      string   `json:"direction"`
			Resolver       string   `json:"resolver"`
			ValuePolicy    string   `json:"valuePolicy"`
			SymbolsAllowed bool     `json:"symbolsAllowed"`
			Status         string   `json:"status"`
			Authoritative  bool     `json:"authoritative"`
			LegacySources  []string `json:"legacySources"`
		} `json:"expectedNormalized"`
		NewCanonicalAuthoritative []struct {
			OwnerID       string `json:"ownerId"`
			Target        string `json:"target"`
			Status        string `json:"status"`
			Authoritative bool   `json:"authoritative"`
		} `json:"newCanonicalAuthoritative"`
	}
	if err := json.Unmarshal(readF17Fixture(t, "legacy-annotations-mock.json"), &mock); err != nil {
		t.Fatal(err)
	}
	byOwnerTarget := map[string]NormalizedAssetAnnotation{}
	for _, a := range reg.AssetAnnotations() {
		byOwnerTarget[a.OwnerID+"|"+a.Target] = a
	}
	for _, want := range mock.ExpectedNormalized {
		got, ok := byOwnerTarget[want.OwnerID+"|"+want.Target]
		if !ok {
			t.Fatalf("normalized annotation missing for %s/%s", want.OwnerID, want.Target)
		}
		if got.AssetKind != want.AssetKind || got.Direction != want.Direction || got.Resolver != want.Resolver ||
			got.ValuePolicy != want.ValuePolicy || got.SymbolsAllowed != want.SymbolsAllowed ||
			got.Status != want.Status || got.Authoritative != want.Authoritative {
			t.Fatalf("normalized annotation %s/%s = %+v, want %+v", want.OwnerID, want.Target, got, want)
		}
		gotSources := strings.Join(got.LegacySources, ",")
		wantSources := strings.Join(want.LegacySources, ",")
		if gotSources != wantSources {
			t.Fatalf("normalized annotation %s/%s sources = %v, want %v", want.OwnerID, want.Target, got.LegacySources, want.LegacySources)
		}
		if len(got.Provenance) == 0 || got.Reviewer == "" {
			t.Fatalf("normalized annotation %s/%s missing merged provenance/reviewer: %+v", want.OwnerID, want.Target, got)
		}
	}
	for _, want := range mock.NewCanonicalAuthoritative {
		got, ok := byOwnerTarget[want.OwnerID+"|"+want.Target]
		if !ok || got.Status != want.Status || got.Authoritative != want.Authoritative {
			t.Fatalf("new canonical annotation %s/%s = %+v %v", want.OwnerID, want.Target, got, ok)
		}
	}

	// Legacy/embedded baseline annotations must resolve to the existing
	// explicit contract/schema field IDs, not escaped generated fallbacks.
	baselineFields := map[string]string{
		"field.DR.read_file.param.path":          "DR.read_file",
		"field.GTK.Outputs.shader.hash.path":     "GTK::Outputs#shader",
		"field.GTK.Outputs.sounds.element.path":  "GTK::Outputs#sounds",
		"field.GTK.Outputs.sprites.element.path": "GTK::Outputs#sprites",
	}
	for fieldID, owner := range baselineFields {
		got := reg.AssetAnnotationsForField(fieldID)
		if len(got) != 1 || got[0].OwnerID != owner || got[0].FieldID != fieldID {
			t.Fatalf("AssetAnnotationsForField(%s) = %+v, want one %s annotation", fieldID, got, owner)
		}
	}

	// Conflict fixtures: symbolsAllowed explicit true vs false.
	base := cloneF17Pack(t, p)
	for i := range base.API.AssetAnnotations {
		if base.API.AssetAnnotations[i].EntityID == "GTK::Outputs#sprites" {
			f := false
			base.API.AssetAnnotations[i].SymbolsAllowed = &f
		}
	}
	if err := SealPack(&base); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&base); err == nil || !strings.Contains(err.Error(), "conflicting symbolsAllowed") {
		t.Fatalf("symbolsAllowed conflict error = %v", err)
	}
	kindConflict := cloneF17Pack(t, p)
	kindConflict.API.AssetAnnotations = append(kindConflict.API.AssetAnnotations, AssetAnnotation{
		ID: "annotation.conflict.sounds", EntityID: "GTK::Outputs#sounds",
		FieldID: "field.GTK.Outputs.sounds.element.path", Target: "element.path",
		AssetKind: "audio", Direction: "output", Resolver: "loader",
		ValuePolicy: "static-literal", ProfileID: kindConflict.ProfileID, Version: kindConflict.ReleaseVersion,
		Status: "confirmed", Confidence: "confirmed", Provenance: []string{"synthetic conflict fixture"},
		Reviewer: "zilant-f17-fixture", Notes: "synthetic conflicting role fixture",
	})
	if err := SealPack(&kindConflict); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&kindConflict); err == nil || !strings.Contains(err.Error(), "conflicting asset role definitions") {
		t.Fatalf("role conflict error = %v", err)
	}
	// Duplicate top-level canonical representation (same rank) is rejected
	// rather than resolving by annotation ID order.
	duplicate := cloneF17Pack(t, p)
	for _, ann := range duplicate.API.AssetAnnotations {
		if ann.EntityID == "GTK::Outputs#sounds" && ann.Status == "curated" {
			dup := ann
			dup.ID = "annotation.duplicate.sounds"
			duplicate.API.AssetAnnotations = append(duplicate.API.AssetAnnotations, dup)
			break
		}
	}
	if err := SealPack(&duplicate); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&duplicate); err == nil || !strings.Contains(err.Error(), "duplicate annotation representations") {
		t.Fatalf("duplicate annotation representation error = %v", err)
	}
	// Conflicting field IDs for the same owner/target role are rejected.
	fieldConflict := cloneF17Pack(t, p)
	for i := range fieldConflict.API.Entities {
		if fieldConflict.API.Entities[i].ID == "GTK::Outputs#sounds" {
			fieldConflict.API.Entities[i].Annotations = append(fieldConflict.API.Entities[i].Annotations, AssetAnnotation{
				ID: "annotation.conflict.field", FieldID: "field.GTK.Outputs.audio.hash.input",
				Target: "element.path", AssetKind: "audio", Direction: "input", Resolver: "loader",
				ValuePolicy: "static-literal", ProfileID: fieldConflict.ProfileID, Version: fieldConflict.ReleaseVersion,
				Status: "confirmed", Confidence: "confirmed",
				Provenance: []string{"synthetic field conflict fixture"}, Reviewer: "zilant-f17-fixture",
				Notes: "synthetic conflicting field ID fixture",
			})
		}
	}
	if err := SealPack(&fieldConflict); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&fieldConflict); err == nil || !strings.Contains(err.Error(), "conflicting fieldId") {
		t.Fatalf("fieldId conflict error = %v", err)
	}
	// Conflicting confidence across precedence ranks is rejected.
	confidenceConflict := cloneF17Pack(t, p)
	for i := range confidenceConflict.API.Entities {
		if confidenceConflict.API.Entities[i].ID == "GTK::Outputs#sounds" {
			confidenceConflict.API.Entities[i].Annotations = append(confidenceConflict.API.Entities[i].Annotations, AssetAnnotation{
				ID: "annotation.conflict.confidence", FieldID: "field.GTK.Outputs.sounds.element.path",
				Target: "element.path", AssetKind: "audio", Direction: "input", Resolver: "loader",
				ValuePolicy: "static-literal", ProfileID: confidenceConflict.ProfileID, Version: confidenceConflict.ReleaseVersion,
				Status: "confirmed", Confidence: "partial",
				Provenance: []string{"synthetic confidence conflict fixture"}, Reviewer: "zilant-f17-fixture",
				Notes: "synthetic conflicting confidence fixture",
			})
		}
	}
	if err := SealPack(&confidenceConflict); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&confidenceConflict); err == nil || !strings.Contains(err.Error(), "conflicting confidence") {
		t.Fatalf("confidence conflict error = %v", err)
	}
}

func TestF17ConsumerGatingFixture(t *testing.T) {
	var mock struct {
		Contracts []struct {
			Status        string `json:"status"`
			Authoritative bool   `json:"authoritative"`
		} `json:"contracts"`
		Assets []struct {
			Status        string `json:"status"`
			Authoritative bool   `json:"authoritative"`
		} `json:"assets"`
		Tiers []struct {
			Status     string `json:"status"`
			Definitive bool   `json:"definitive"`
			Denied     bool   `json:"denied"`
		} `json:"tiers"`
		Lifecycle []struct {
			Status        string `json:"status"`
			Authoritative bool   `json:"authoritative"`
		} `json:"lifecycle"`
		HLSL []struct {
			Status     string `json:"status"`
			Definitive bool   `json:"definitive"`
		} `json:"hlsl"`
		Committed struct {
			CuratedContracts []string `json:"curatedContracts"`
			PartialContract  string   `json:"partialContract"`
			TierDenied       struct {
				EntityID string `json:"entityId"`
				Tier     string `json:"tier"`
				Status   string `json:"status"`
			} `json:"tierDenied"`
			OverflowRule struct {
				Raw       string `json:"raw"`
				Canonical string `json:"canonical"`
			} `json:"overflowRule"`
			AbsenceEntity            string `json:"absenceEntity"`
			AssetSymbolsAllowedOwner string `json:"assetSymbolsAllowedOwner"`
		} `json:"committedConsumers"`
	}
	if err := json.Unmarshal(readF17Fixture(t, "consumer-gating-mock.json"), &mock); err != nil {
		t.Fatal(err)
	}
	for _, c := range mock.Contracts {
		if IsAuthoritativeContractStatus(c.Status) != c.Authoritative {
			t.Fatalf("contract gate %q = %v", c.Status, IsAuthoritativeContractStatus(c.Status))
		}
	}
	for _, a := range mock.Assets {
		if IsAuthoritativeAssetStatus(a.Status) != a.Authoritative {
			t.Fatalf("asset gate %q = %v", a.Status, IsAuthoritativeAssetStatus(a.Status))
		}
	}
	for _, tr := range mock.Tiers {
		if IsAuthoritativeAvailability(tr.Status) != tr.Definitive || IsDeniedTierStatus(tr.Status) != tr.Denied {
			t.Fatalf("tier gate %q invalid", tr.Status)
		}
	}
	for _, l := range mock.Lifecycle {
		if IsAuthoritativeLifecycleStatus(l.Status) != l.Authoritative {
			t.Fatalf("lifecycle gate %q invalid", l.Status)
		}
	}
	for _, h := range mock.HLSL {
		if IsDefinitiveHLSLStatus(h.Status) != h.Definitive {
			t.Fatalf("hlsl gate %q invalid", h.Status)
		}
	}
	reg, _ := mustF17Profile(t)
	for _, id := range mock.Committed.CuratedContracts {
		q, ok := reg.Contract(id)
		if !ok || !q.Authoritative {
			t.Fatalf("committed curated contract %s = %+v %v", id, q, ok)
		}
	}
	if q, ok := reg.Contract(mock.Committed.PartialContract); !ok || q.Authoritative {
		t.Fatalf("partial contract %s = %+v %v", mock.Committed.PartialContract, q, ok)
	}
	if q, ok := reg.TierAvailability(mock.Committed.TierDenied.EntityID, mock.Committed.TierDenied.Tier); !ok || q.Status != mock.Committed.TierDenied.Status || !IsDeniedTierStatus(q.Status) {
		t.Fatalf("tier denied = %+v %v", q, ok)
	}
	raw, res, ok := reg.HLSLRenderTargetOverflowRuleID()
	if !ok || raw != mock.Committed.OverflowRule.Raw || res.Canonical != mock.Committed.OverflowRule.Canonical {
		t.Fatalf("overflow rule = %q %+v %v", raw, res, ok)
	}
	if a, ok := reg.RBSCoreAvailability(mock.Committed.AbsenceEntity); !ok || !IsAbsentAvailability(a.Status) {
		t.Fatalf("absence entity = %+v %v", a, ok)
	}
	foundSymbols := false
	for _, a := range reg.AssetAnnotationsForEntity(mock.Committed.AssetSymbolsAllowedOwner) {
		if a.SymbolsAllowed {
			foundSymbols = true
		}
	}
	if !foundSymbols {
		t.Fatal("symbolsAllowed preservation missing")
	}
}

func TestF17ValidationRejectsMalformedNewFields(t *testing.T) {
	_, baseProfile := mustF17Profile(t)
	baseRaw, err := baseProfile.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	mutations := []struct {
		name string
		want string
		mut  func(t *testing.T, p *Pack)
	}{
		{"callable arity mismatch", "arity min inconsistent", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					zero := 0
					p.API.Entities[i].Contract.Arity.Min = &zero
				}
			}
		}},
		{"missing authoritative contract confidence", "requires id/confidence/provenance/reviewer", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "Kernel#tick_count" {
					p.API.Entities[i].Contract.Confidence = ""
				}
			}
		}},
		{"duplicate schema field id", "duplicate schema field", func(t *testing.T, p *Pack) {
			p.API.Schemas[0].Fields = append(p.API.Schemas[0].Fields, p.API.Schemas[0].Fields[0])
		}},
		{"schema dangling enum", "dangling enum", func(t *testing.T, p *Pack) {
			for i := range p.API.Schemas {
				if p.API.Schemas[i].ID == "schema.shader.uniform.descriptor" {
					p.API.Schemas[i].Fields[0].EnumID = "enum.missing"
				}
			}
		}},
		{"schema invalid additionalKeys", "invalid additionalKeys", func(t *testing.T, p *Pack) {
			p.API.Schemas[0].AdditionalKeys = "maybe"
		}},
		{"closed enum without values", "closed without values", func(t *testing.T, p *Pack) {
			p.API.Enums[0].Status = "closed"
			p.API.Enums[0].Values = nil
		}},
		{"duplicate schema id", "duplicate schema id", func(t *testing.T, p *Pack) {
			p.API.Schemas = append(p.API.Schemas, p.API.Schemas[0])
		}},
		{"lifecycle invalid status", "invalid lifecycle status", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" {
					p.API.Entities[i].LifecycleInfo = &LifecycleInfo{
						Status: "gone", ProfileID: p.ProfileID, ReleaseVersion: p.ReleaseVersion,
						Provenance: []string{"fixture"}, Reviewer: "fixture",
					}
				}
			}
		}},
		{"lifecycle dangling replacement", "dangling replacement", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" {
					p.API.Entities[i].LifecycleInfo = &LifecycleInfo{
						Status: "deprecated", ProfileID: p.ProfileID, ReleaseVersion: p.ReleaseVersion,
						Replacement: "Missing#api", Provenance: []string{"fixture"}, Reviewer: "fixture",
					}
				}
			}
		}},
		{"schema missing confidence", "invalid/missing confidence", func(t *testing.T, p *Pack) {
			p.API.Schemas[0].Confidence = ""
		}},
		{"schema field alias collision", "collides with field name", func(t *testing.T, p *Pack) {
			for i := range p.API.Schemas {
				if p.API.Schemas[i].ID == "schema.outputs.shader.hash" {
					p.API.Schemas[i].Fields[0].Aliases = []string{"textures"}
				}
			}
		}},
		{"contract parameter missing confidence", "requires status/confidence", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.PositionalRequired[0].Confidence = ""
				}
			}
		}},
		{"annotation invalid direction", "invalid direction", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].EntityID == "GTK::Outputs#audio" && p.API.AssetAnnotations[i].Status == "curated" {
					p.API.AssetAnnotations[i].Direction = "sideways"
				}
			}
		}},
		{"annotation invalid resolver", "invalid resolver", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].EntityID == "GTK::Outputs#audio" && p.API.AssetAnnotations[i].Status == "curated" {
					p.API.AssetAnnotations[i].Resolver = "telepathy"
				}
			}
		}},
		{"annotation invalid valuePolicy", "invalid valuePolicy", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].EntityID == "GTK::Outputs#audio" && p.API.AssetAnnotations[i].Status == "curated" {
					p.API.AssetAnnotations[i].ValuePolicy = "guess"
				}
			}
		}},
		{"annotation unknown assetKind", "unknown assetKind", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].EntityID == "GTK::Outputs#audio" && p.API.AssetAnnotations[i].Status == "curated" {
					p.API.AssetAnnotations[i].AssetKind = "hologram"
				}
			}
		}},
		{"annotation duplicate id", "duplicate asset annotation id", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].ID == "annotation.GTK.Outputs.audio.hash.input" {
					p.API.AssetAnnotations[i].ID = "annotation.GTK.Outputs.sounds.element.path"
				}
			}
		}},
		{"annotation dangling entity", "dangling entity", func(t *testing.T, p *Pack) {
			p.API.AssetAnnotations = append(p.API.AssetAnnotations, AssetAnnotation{
				ID: "annotation.missing.entity", EntityID: "Missing#api", FieldID: "field.GTK.Outputs.audio.hash.input",
				Target: "hash.input", AssetKind: "audio", Direction: "input", Resolver: "loader",
				ValuePolicy: "static-literal", ProfileID: p.ProfileID, Version: p.ReleaseVersion,
				Status: "confirmed", Confidence: "confirmed", Provenance: []string{"fixture"}, Reviewer: "fixture", Notes: "fixture",
			})
		}},
		{"canonical baseline role missing fields", "missing/invalid canonical id", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].EntityID == "DR.read_file" {
					p.API.AssetAnnotations[i].Status = "confirmed"
				}
			}
		}},
		{"absence available candidate", "contradicts core availability", func(t *testing.T, p *Pack) {
			p.Curation.AbsenceJoins = append(p.Curation.AbsenceJoins, RBSAbsenceJoin{
				ID: "absence.bad", CandidateID: "String", CoreEntityID: "Data", Availability: "absent",
				Provenance: []string{"fixture"}, Reviewer: "fixture",
			})
		}},
		{"absence duplicate candidate", "duplicate candidate", func(t *testing.T, p *Pack) {
			p.Curation.AbsenceJoins = append(p.Curation.AbsenceJoins, RBSAbsenceJoin{
				ID: "absence.dup", CandidateID: "Data", CoreEntityID: "Data", Availability: "absent",
				Provenance: []string{"fixture"}, Reviewer: "fixture",
			})
		}},
		{"contract parameter fenced notes", "fenced code", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.PositionalRequired[0].Notes = "```ruby\nputs 1\n```"
				}
			}
		}},
		{"annotation target content", "fenced code", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].ID == "annotation.GTK.Outputs.audio.hash.input" {
					p.API.AssetAnnotations[i].Target = "hash.input```"
				}
			}
		}},
		{"callable parameter default content", "fenced code", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.PositionalRequired[0].Default = "```ruby\nputs 1\n```"
				}
			}
		}},
		{"contract defaults map content", "fenced code", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.Defaults = map[string]any{"path": "```text\nforbidden\n```"}
				}
			}
		}},
		{"schema field default content", "fenced code", func(t *testing.T, p *Pack) {
			p.API.Schemas[0].Fields[0].Default = "```text\nforbidden\n```"
		}},
		{"config key default content", "fenced code", func(t *testing.T, p *Pack) {
			for i := range p.ConfigSchemas {
				for j := range p.ConfigSchemas[i].Keys {
					if p.ConfigSchemas[i].Keys[j].Type == "string" {
						p.ConfigSchemas[i].Keys[j].Default = "```text\nforbidden\n```"
						return
					}
				}
			}
			t.Fatal("no string config key found")
		}},
		{"entity reviewer content", "fenced code", func(t *testing.T, p *Pack) {
			p.API.Entities[0].Reviewer = "```text\nforbidden\n```"
		}},
		{"statusless embedded keyword role", "new embedded asset annotations require canonical status", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.KeywordRequired = append(p.API.Entities[i].Contract.KeywordRequired, CallableParameter{
						Name: "path", AssetKind: "any-file", Direction: "input", Resolver: "file-read",
					})
				}
			}
		}},
		{"statusless embedded rest positional role", "new embedded asset annotations require canonical status", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.RestPositional = &CallableParameter{
						Name: "path", AssetKind: "any-file", Direction: "input", Resolver: "file-read",
					}
				}
			}
		}},
		{"statusless embedded rest keyword role", "new embedded asset annotations require canonical status", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.RestKeyword = &CallableParameter{
						Name: "path", AssetKind: "any-file", Direction: "input", Resolver: "file-read",
					}
				}
			}
		}},
		{"statusless embedded block role", "new embedded asset annotations require canonical status", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "DR.read_file" && p.API.Entities[i].Contract != nil {
					p.API.Entities[i].Contract.Block = &CallableParameter{
						Name: "path", AssetKind: "any-file", Direction: "input", Resolver: "file-read",
					}
				}
			}
		}},
		{"config tier note content", "fenced code", func(t *testing.T, p *Pack) {
			for i := range p.ConfigSchemas {
				if len(p.ConfigSchemas[i].TierNotes) > 0 {
					for tier := range p.ConfigSchemas[i].TierNotes {
						p.ConfigSchemas[i].TierNotes[tier] = "```text\nforbidden\n```"
						return
					}
				}
				for j := range p.ConfigSchemas[i].Keys {
					if len(p.ConfigSchemas[i].Keys[j].TierNotes) > 0 {
						for tier := range p.ConfigSchemas[i].Keys[j].TierNotes {
							p.ConfigSchemas[i].Keys[j].TierNotes[tier] = "```text\nforbidden\n```"
							return
						}
					}
				}
			}
			t.Fatal("no config tier notes found")
		}},
		{"hlsl rule mapping legacy content", "fenced code", func(t *testing.T, p *Pack) {
			p.HLSL.RuleIDMappings[0].Legacy = "```text\nforbidden\n```"
		}},
		{"curation consumer content", "fenced code", func(t *testing.T, p *Pack) {
			p.Curation.Gaps[0].Consumers = append(p.Curation.Gaps[0].Consumers, "```text\nforbidden\n```")
		}},
		{"hlsl rule mapping provenance content", "concise content limit", func(t *testing.T, p *Pack) {
			p.HLSL.RuleIDMappings[0].Provenance = []string{strings.Repeat("x", 500)}
		}},
		{"curation provenance content", "fenced code", func(t *testing.T, p *Pack) {
			p.Curation.Provenance = []string{"```text\nforbidden\n```"}
		}},
		{"new rule missing docsPath", "missing docsPath", func(t *testing.T, p *Pack) {
			for i := range p.Rules {
				if p.Rules[i].Kind != "" {
					p.Rules[i].DocsPath = ""
					return
				}
			}
			t.Fatal("no new-kind rule found")
		}},
		{"annotation conflicting target for field", "conflicting target", func(t *testing.T, p *Pack) {
			p.API.AssetAnnotations = append(p.API.AssetAnnotations, AssetAnnotation{
				ID: "annotation.conflict.target", EntityID: "GTK::Outputs#sounds",
				FieldID: "field.GTK.Outputs.sounds.element.path", Target: "element",
				AssetKind: "audio", Direction: "input", Resolver: "loader",
				ValuePolicy: "static-literal", ProfileID: p.ProfileID, Version: p.ReleaseVersion,
				Status: "confirmed", Confidence: "confirmed",
				Provenance: []string{"synthetic target conflict fixture"}, Reviewer: "zilant-f17-fixture",
				Notes: "synthetic target conflict fixture",
			})
		}},
		{"annotation dangling field", "dangling field", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].ID == "annotation.GTK.Outputs.audio.hash.input" {
					p.API.AssetAnnotations[i].FieldID = "field.missing"
				}
			}
		}},
		{"new statusless annotation rejected", "require explicit canonical status", func(t *testing.T, p *Pack) {
			p.API.AssetAnnotations = append(p.API.AssetAnnotations, AssetAnnotation{
				EntityID: "GTK::Outputs#audio", Target: "hash.input", AssetKind: "audio",
				Direction: "input", Resolver: "loader", Provenance: []string{"fixture"}, Reviewer: "fixture",
			})
		}},
		{"new annotation missing notes", "missing provenance/reviewer/notes", func(t *testing.T, p *Pack) {
			for i := range p.API.AssetAnnotations {
				if p.API.AssetAnnotations[i].ID == "annotation.GTK.Outputs.audio.hash.input" {
					p.API.AssetAnnotations[i].Notes = ""
				}
			}
		}},
		{"source resolver dangling entity", "dangling entity", func(t *testing.T, p *Pack) {
			p.API.SourceResolvers[0].EntityID = "Missing#api"
		}},
		{"source resolver invalid resolver", "invalid resolver/base", func(t *testing.T, p *Pack) {
			p.API.SourceResolvers[0].Resolver = "not-a-resolver"
		}},
		{"rule invalid provider", "invalid provider", func(t *testing.T, p *Pack) {
			p.Rules[0].Provider = "bogus"
		}},
		{"rule invalid capability", "invalid capability", func(t *testing.T, p *Pack) {
			p.Rules[0].Capabilities = []string{"not-a-capability"}
		}},
		{"infra rule preset", "must not define preset/options/fixes", func(t *testing.T, p *Pack) {
			for i := range p.Rules {
				if p.Rules[i].ID == "lint/invalid-suppression" {
					p.Rules[i].Preset = "recommended"
				}
			}
		}},
		{"rule invalid docsPath", "invalid docsPath", func(t *testing.T, p *Pack) {
			p.Rules[0].DocsPath = "docs/no-anchor.md"
		}},
		{"hlsl missing mapping", "lacks canonical rule id mapping", func(t *testing.T, p *Pack) {
			filtered := p.HLSL.RuleIDMappings[:0]
			for _, m := range p.HLSL.RuleIDMappings {
				if m.Legacy != "texture-binding-limit" {
					filtered = append(filtered, m)
				}
			}
			p.HLSL.RuleIDMappings = filtered
		}},
		{"hlsl mapping missing rule", "missing rule", func(t *testing.T, p *Pack) {
			p.HLSL.RuleIDMappings[0].Canonical = "hlsl/not-registered"
		}},
		{"hlsl invalid entry status", "invalid entryPointStatus", func(t *testing.T, p *Pack) {
			p.HLSL.EntryPointStatus = "maybe"
		}},
		{"config suggestion unknown target", "suggestion target", func(t *testing.T, p *Pack) {
			for i := range p.ConfigSchemas {
				if p.ConfigSchemas[i].ID == "game_metadata" {
					p.ConfigSchemas[i].Suggestions[0].To = "missing"
				}
			}
		}},
		{"config derived key settable", "must be non-settable", func(t *testing.T, p *Pack) {
			for i := range p.ConfigSchemas {
				if p.ConfigSchemas[i].ID == "game_metadata" {
					p.ConfigSchemas[i].DerivedKeys[0].Settable = true
				}
			}
		}},
		{"config invalid description limit", "exceeds concise content limit", func(t *testing.T, p *Pack) {
			p.ConfigSchemas[0].Keys[0].Description = strings.Repeat("x", 400)
		}},
		{"asset invalid suffix", "invalid suffix", func(t *testing.T, p *Pack) {
			for i := range p.AssetRegistry.Kinds {
				if len(p.AssetRegistry.Kinds[i].Suffixes) > 0 {
					p.AssetRegistry.Kinds[i].Suffixes[0].Suffix = "frag.hlsl"
				}
			}
		}},
		{"asset invalid capability", "invalid capability", func(t *testing.T, p *Pack) {
			p.AssetRegistry.Kinds[0].Capabilities = []string{"bogus"}
		}},
		{"curation duplicate gap", "duplicate gap id", func(t *testing.T, p *Pack) {
			p.Curation.Gaps = append(p.Curation.Gaps, p.Curation.Gaps[0])
		}},
		{"absence join not absent", "availability must be absent", func(t *testing.T, p *Pack) {
			p.Curation.AbsenceJoins[0].Availability = "uncertain"
		}},
		{"absence join dangling core", "dangling core entity", func(t *testing.T, p *Pack) {
			p.Curation.AbsenceJoins = append(p.Curation.AbsenceJoins, RBSAbsenceJoin{
				ID: "absence.external", CandidateID: "External.stdlib", CoreEntityID: "Missing",
				Availability: "absent", Provenance: []string{"fixture"}, Reviewer: "fixture",
			})
		}},
		{"tier map inconsistent", "tier map inconsistent", func(t *testing.T, p *Pack) {
			for i := range p.API.Entities {
				if p.API.Entities[i].ID == "GTK::Outputs#shader" {
					p.API.Entities[i].Tier["standard"] = "allowed"
				}
			}
		}},
	}
	for _, tc := range mutations {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var p Pack
			if err := DecodeStrict(baseRaw, &p, false); err != nil {
				t.Fatal(err)
			}
			tc.mut(t, &p)
			// Negative mutations return during validation before the final
			// content-hash check; avoid recomputing the whole pack hash.
			err := ValidatePack(&p)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ValidatePack error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestF17ValidPackPatchLifecycleFixture(t *testing.T) {
	reg, p := mustF17Profile(t)
	raw := readF17Fixture(t, "valid-pack-patch.json")
	var fixture struct {
		Lifecycle struct {
			EntityID string `json:"entityId"`
			LifecycleInfo
		} `json:"lifecycle"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	base := cloneF17Pack(t, p)
	found := false
	for i := range base.API.Entities {
		if base.API.Entities[i].ID == fixture.Lifecycle.EntityID {
			li := fixture.Lifecycle.LifecycleInfo
			base.API.Entities[i].LifecycleInfo = &li
			found = true
		}
	}
	if !found {
		t.Fatalf("lifecycle fixture entity %q missing", fixture.Lifecycle.EntityID)
	}
	if err := SealPack(&base); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&base); err != nil {
		t.Fatalf("lifecycle fixture pack validation: %v", err)
	}
	canonical, _ := base.MarshalCanonical()
	r2, err := LoadPacks([][]byte{canonical})
	if err != nil {
		t.Fatal(err)
	}
	li, ok := r2.LifecycleForProfile(fixture.Lifecycle.EntityID, "dragonruby-7.25", "7.25")
	if !ok || li.Status != "deprecated" || li.Replacement != "GTK#calcstringbox" {
		t.Fatalf("lifecycle query = %+v %v", li, ok)
	}
	if _, ok := r2.LifecycleForProfile(fixture.Lifecycle.EntityID, "dragonruby-7.26", "7.26"); ok {
		t.Fatal("lifecycle query must require exact profile/version")
	}
	if _, ok := reg.LifecycleForProfile(fixture.Lifecycle.EntityID, "dragonruby-7.25", "7.25"); ok {
		t.Fatal("lifecycle fixture leaked into committed registry")
	}
}

func TestF17CoverageAndOfflineVerification(t *testing.T) {
	reg, p := mustF17Profile(t)
	var mock struct {
		RequiredAreas  []string            `json:"requiredAreas"`
		RequiredCounts map[string][]string `json:"requiredCounts"`
	}
	if err := json.Unmarshal(readF17Fixture(t, "coverage-mock.json"), &mock); err != nil {
		t.Fatal(err)
	}
	areas := map[string]CoverageReport{}
	for _, c := range p.Coverage {
		areas[c.Area] = c
	}
	for _, area := range mock.RequiredAreas {
		if _, ok := areas[area]; !ok {
			t.Fatalf("coverage missing area %q", area)
		}
	}
	for area, keys := range mock.RequiredCounts {
		report, ok := areas[area]
		if !ok {
			t.Fatalf("coverage missing area %q", area)
		}
		for _, key := range keys {
			if _, ok := report.Counts[key]; !ok {
				t.Fatalf("coverage area %q missing count %q", area, key)
			}
		}
	}
	covBytes, err := MarshalCoverageSummary(*p)
	if err != nil {
		t.Fatal(err)
	}
	docsCov, err := os.ReadFile(filepath.Join("..", "..", "docs", "metadata-coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(covBytes, docsCov) {
		t.Fatal("docs/metadata-coverage.json differs from computed pack coverage")
	}
	if err := VerifyCommittedOffline(filepath.Join("..", "..")); err != nil {
		t.Fatalf("VerifyCommittedOffline: %v", err)
	}
	// Golden coverage snapshot check.
	golden.Assert(t, filepath.Join("..", "..", "testdata", "goldens", "f17", "coverage-summary.json"), covBytes)
	_ = reg
}

func TestF17QueryShapesGolden(t *testing.T) {
	reg, _ := mustF17Profile(t)
	dr, _ := reg.Contract("DR.read_file")
	tick, _ := reg.Contract("Kernel#tick_count")
	sprites, _ := reg.Contract("GTK::Outputs#sprites")
	schema, _ := reg.Schema("schema.shader.uniform.descriptor")
	enums := []EnumDomainQuery{}
	for _, id := range []string{"enum.shader.uniform_type"} {
		en, _ := reg.EnumDomain(id)
		enums = append(enums, en)
	}
	configG, _ := reg.ConfigSchema("game_metadata")
	steam, _ := reg.ConfigSchema("steam_metadata")
	h := reg.HLSLProfile()
	shapes := map[string]any{
		"profileId": reg.Newest().ProfileID,
		"contracts": map[string]any{"dr": dr, "tick": tick, "sprites": sprites},
		"schemas":   reg.Schemas(),
		"enums":     enums,
		"schema":    schema,
		"configGame": map[string]any{
			"keys": configG.Keys,
			"descriptions": func() map[string]string {
				out := map[string]string{}
				for _, k := range configG.Keys {
					out[k.Name] = k.Description
				}
				return out
			}(),
			"suggestions": configG.Suggestions,
			"derivedKeys": configG.DerivedKeys,
		},
		"configSteam": map[string]any{
			"tierNotes":   steam.TierNotes,
			"ambiguities": steam.Ambiguities,
			"keys":        steam.Keys,
		},
		"annotations":   reg.AssetAnnotations(),
		"assetSuffixes": reg.AssetSuffixes(),
		"sourceResolvers": map[string]any{
			"require":         reg.SourceResolvers("Object#require"),
			"requireRelative": reg.SourceResolvers("Object#require_relative"),
		},
		"tiers": func() []TierAvailabilityQuery {
			out := []TierAvailabilityQuery{}
			for _, target := range []string{"GTK::Outputs#shader", "GTK#dlopen", "feature.shaders"} {
				for _, tier := range []string{"standard", "indie", "pro"} {
					if q, ok := reg.TierAvailability(target, tier); ok {
						out = append(out, q)
					}
				}
			}
			return out
		}(),
		"hlsl": map[string]any{
			"entryPointStatus": h.EntryPointStatus,
			"wrapperStatus":    h.WrapperStatus,
			"toolchain":        h.Toolchain,
			"textures":         h.Textures,
			"renderTargets":    h.RenderTargets,
			"preprocessor":     h.Preprocessor,
			"uniformContract":  h.Uniforms.Contract,
			"ruleIdMappings":   h.RuleIDMappings,
		},
		"curationGaps": reg.CurationGaps(),
		"absenceJoins": reg.AbsenceJoins(),
		"overflow": func() any {
			raw, res, _ := reg.HLSLRenderTargetOverflowRuleID()
			return map[string]any{"raw": raw, "resolution": res}
		}(),
		"ruleIds": reg.RuleIDs(),
	}
	b, err := CanonicalJSON(shapes, true)
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	golden.Assert(t, filepath.Join("..", "..", "testdata", "goldens", "f17", "query-shapes.json"), b)
}

func TestF17ConcurrentQueries(t *testing.T) {
	reg, _ := mustF17Profile(t)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				_ = reg.AssetAnnotations()
				_ = reg.AssetSuffixes()
				_ = reg.Schemas()
				_ = reg.RuleIDs()
				_ = reg.CurationGaps()
				_ = reg.HLSLProfile()
				if q, ok := reg.Contract("DR.read_file"); ok {
					q.Provenance = append(q.Provenance, "local")
					q.PositionalRequired[0].Name = "local"
				}
				if anns := reg.AssetAnnotations(); len(anns) > 0 {
					anns[0].Status = "local"
				}
				if h := reg.HLSLProfile(); len(h.RuleIDMappings) > 0 {
					h.RuleIDMappings[0].Canonical = "local"
				}
				_ = reg.SourceResolvers("Object#require")
				_, _ = reg.ConfigSchema("game_metadata")
				_, _ = reg.EnumDomain("enum.shader.uniform_type")
				_, _ = reg.SchemaField("field.shader.uniform.descriptor.type")
				_, _ = reg.TierAvailability("GTK::Outputs#shader", "standard")
				_, _ = reg.RBSCoreAvailability("Data")
				_, _ = reg.ResolveHLSLRuleID("texture-binding-limit")
			}
		}(g)
	}
	wg.Wait()
}

func TestF17OfflineVerificationRejectsDrift(t *testing.T) {
	repo := filepath.Join("..", "..")
	root := t.TempDir()
	copyPath := func(rel string) {
		t.Helper()
		src := filepath.Join(repo, filepath.FromSlash(rel))
		info, err := os.Stat(src)
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(root, filepath.FromSlash(rel))
		if info.IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(src)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if !e.IsDir() {
					data, err := os.ReadFile(filepath.Join(src, e.Name()))
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dst, e.Name()), data, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			return
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{
		"internal/metadata/packs/dragonruby-7.25.json",
		"internal/metadata/overlays",
		"docs/metadata-coverage.json",
		"docs/diagnostics.md",
		"docs/lint-rules.md",
		"testdata/goldens/f17/preserved-ids.json",
	} {
		copyPath(rel)
	}
	if err := VerifyCommittedOffline(root); err != nil {
		t.Fatalf("baseline offline verification failed: %v", err)
	}
	// Coverage doc drift must fail.
	covPath := filepath.Join(root, "docs", "metadata-coverage.json")
	origCov, _ := os.ReadFile(covPath)
	if err := os.WriteFile(covPath, append(append([]byte{}, origCov...), ' '), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommittedOffline(root); err == nil || !strings.Contains(err.Error(), "coverage report is out of date") {
		t.Fatalf("coverage drift error = %v", err)
	}
	if err := os.WriteFile(covPath, origCov, 0o644); err != nil {
		t.Fatal(err)
	}
	// Pack drift must fail.
	packPath := filepath.Join(root, "internal", "metadata", "packs", "dragonruby-7.25.json")
	origPack, _ := os.ReadFile(packPath)
	if err := os.WriteFile(packPath, replaceFirst(origPack, []byte(`"metadataSchemaVersion": 1`), []byte(`"metadataSchemaVersion": 1 `)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommittedOffline(root); err == nil {
		t.Fatal("non-canonical pack drift should fail")
	}
	// Embedded coverage stale after valid pack reseal must fail.
	var p Pack
	if err := DecodeStrict(origPack, &p, false); err != nil {
		t.Fatal(err)
	}
	for i := range p.Coverage {
		if p.Coverage[i].Area == "api" {
			p.Coverage[i].Counts["entities"]++
		}
	}
	if err := SealPack(&p); err != nil {
		t.Fatal(err)
	}
	stalePack, _ := p.MarshalCanonical()
	if err := os.WriteFile(packPath, append(stalePack, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommittedOffline(root); err == nil || !strings.Contains(err.Error(), "embedded coverage report is stale") {
		t.Fatalf("embedded coverage drift error = %v", err)
	}
	// API coverage stale after valid pack reseal must fail.
	var p2 Pack
	if err := DecodeStrict(origPack, &p2, false); err != nil {
		t.Fatal(err)
	}
	if cov, ok := p2.API.Coverage["entityCount"]; ok {
		if _, ok := numberAsInt(cov); !ok {
			t.Fatal("api coverage entityCount not numeric")
		}
	}
	p2.API.Coverage["entityCount"] = 1
	if err := SealPack(&p2); err != nil {
		t.Fatal(err)
	}
	apiStale, _ := p2.MarshalCanonical()
	if err := os.WriteFile(packPath, append(apiStale, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommittedOffline(root); err == nil || !strings.Contains(err.Error(), "entityCount is stale") {
		t.Fatalf("api coverage drift error = %v", err)
	}
	if err := os.WriteFile(packPath, origPack, 0o644); err != nil {
		t.Fatal(err)
	}
	// Overlay-only drift must fail.
	tiersPath := filepath.Join(root, "internal", "metadata", "overlays", "tiers.json")
	origTiers, _ := os.ReadFile(tiersPath)
	if err := os.WriteFile(tiersPath, replaceFirst(origTiers, []byte(`"F01-TIER-04/08; template/docs conflict"`), []byte(`"drifted provenance"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommittedOffline(root); err == nil || !strings.Contains(err.Error(), "overlay drift") {
		t.Fatalf("overlay drift error = %v", err)
	}
	if err := os.WriteFile(tiersPath, origTiers, 0o644); err != nil {
		t.Fatal(err)
	}
	// Missing docsPath file/anchor must fail.
	lintDocsPath := filepath.Join(root, "docs", "lint-rules.md")
	origLintDocs, _ := os.ReadFile(lintDocsPath)
	if err := os.WriteFile(lintDocsPath, bytes.Replace(origLintDocs, []byte("## correctness/unused-local"), []byte("## changed-heading"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommittedOffline(root); err == nil || !strings.Contains(err.Error(), "docsPath anchor") {
		t.Fatalf("docsPath anchor drift error = %v", err)
	}
	if err := os.WriteFile(lintDocsPath, origLintDocs, 0o644); err != nil {
		t.Fatal(err)
	}
	// Preserved-ID regression must fail.
	goldPath := filepath.Join(root, "testdata", "goldens", "f17", "preserved-ids.json")
	origGold, _ := os.ReadFile(goldPath)
	var gold map[string]any
	if err := json.Unmarshal(origGold, &gold); err != nil {
		t.Fatal(err)
	}
	gold["apiEntities"] = append(gold["apiEntities"].([]any), "Missing#api")
	b, _ := json.Marshal(gold)
	if err := os.WriteFile(goldPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommittedOffline(root); err == nil || !strings.Contains(err.Error(), "preserved API entity ID") {
		t.Fatalf("preserved ID regression error = %v", err)
	}
}

func replaceFirst(data, old, new []byte) []byte {
	idx := bytes.Index(data, old)
	if idx < 0 {
		return data
	}
	out := append([]byte{}, data[:idx]...)
	out = append(out, new...)
	out = append(out, data[idx+len(old):]...)
	return out
}

func TestF17CanonicalIDsInjectiveAndProfileIsolation(t *testing.T) {
	reg, p := mustF17Profile(t)
	if safeIDPart("GTK#tick") == safeIDPart("GTK.tick") ||
		safeIDPart("GTK::Grid#letterbox=") == safeIDPart("GTK::Grid#letterbox?") ||
		safeIDPart("a_b") == safeIDPart("a-23-_b") {
		t.Fatal("safeIDPart is not injective")
	}
	for _, id := range []string{"GTK#tick", "GTK.tick", "GTK::Grid#letterbox=", "GTK::Grid#letterbox?"} {
		q, ok := reg.Contract(id)
		if !ok {
			t.Fatalf("partial contract lookup failed for %s", id)
		}
		resolved, ok := reg.ContractByID(canonicalContractID(id))
		if !ok || resolved.EntityID != id || resolved.ContractID != q.ContractID {
			t.Fatalf("ContractByID(%s) = %+v %v, want entity %s", canonicalContractID(id), resolved, ok, id)
		}
	}

	// Multi-profile isolation: build a synthetic 7.26 clone with a distinct
	// F17 contract note and ensure ForProfile returns exact-profile views while
	// default Registry lookups consistently use the newest profile.
	next := cloneF17Pack(t, p)
	next.ProfileID = "dragonruby-7.26"
	next.ReleaseVersion = "7.26"
	next.Build.ReleaseVersion = "7.26"
	next.Build.Provenance = "synthetic F17 multi-profile test"
	next.Language.ProfileID = "dragonruby-7.26"
	next.Language.ReleaseVersion = "7.26"
	next.RBS.CoreProfile.EngineProfileID = "dragonruby-7.26"
	next.RBS.CoreProfile.ReleaseVersion = "7.26"
	for i := range next.RBS.SignaturePacks {
		next.RBS.SignaturePacks[i].EngineProfileID = "dragonruby-7.26"
		next.RBS.SignaturePacks[i].ReleaseVersion = "7.26"
	}
	for i := range next.API.AssetAnnotations {
		if next.API.AssetAnnotations[i].ProfileID != "" {
			next.API.AssetAnnotations[i].ProfileID = "dragonruby-7.26"
			next.API.AssetAnnotations[i].Version = "7.26"
		}
	}
	for i := range next.API.SourceResolvers {
		next.API.SourceResolvers[i].ProfileID = "dragonruby-7.26"
		next.API.SourceResolvers[i].Version = "7.26"
	}
	for i := range next.API.Entities {
		if next.API.Entities[i].ID == "DR.read_file" && next.API.Entities[i].Contract != nil {
			next.API.Entities[i].Contract.Notes = "synthetic 7.26 contract note"
		}
	}
	if err := SealPack(&next); err != nil {
		t.Fatal(err)
	}
	raw25, _ := p.MarshalCanonical()
	raw26, _ := next.MarshalCanonical()
	reg2, err := LoadPacks([][]byte{raw25, raw26})
	if err != nil {
		t.Fatal(err)
	}
	q26, ok := reg2.Contract("DR.read_file")
	if !ok || q26.Notes != "synthetic 7.26 contract note" {
		t.Fatalf("default newest contract = %+v %v", q26, ok)
	}
	e26, ok := reg2.Entity("DR.read_file")
	if !ok || e26.Contract == nil || e26.Contract.Notes != "synthetic 7.26 contract note" {
		t.Fatalf("default newest entity = %+v %v", e26, ok)
	}
	v25, ok := reg2.ForProfile("dragonruby-7.25")
	if !ok {
		t.Fatal("ForProfile(7.25) missing")
	}
	q25, ok := v25.Contract("DR.read_file")
	if !ok || q25.Notes == "synthetic 7.26 contract note" {
		t.Fatalf("7.25 view contract = %+v %v", q25, ok)
	}
	if _, ok := v25.ProfileByID("dragonruby-7.26"); ok {
		t.Fatal("7.25 view leaked 7.26 profile")
	}
	v26, ok := reg2.ForProfile("dragonruby-7.26")
	if !ok {
		t.Fatal("ForProfile(7.26) missing")
	}
	q26View, _ := v26.Contract("DR.read_file")
	if q26View.Notes != "synthetic 7.26 contract note" {
		t.Fatalf("7.26 view contract = %+v", q26View)
	}
	if _, ok := v26.ProfileByID("dragonruby-7.25"); ok {
		t.Fatal("7.26 view leaked 7.25 profile")
	}
	if _, ok := reg2.QueriesFor("dragonruby-7.25"); !ok {
		t.Fatal("QueriesFor alias failed")
	}
}

func TestF17EmbeddedCanonicalAssetRoleStatuses(t *testing.T) {
	p := &Pack{ProfileID: ProfileID725, ReleaseVersion: "7.25"}
	for _, status := range []string{"confirmed", "curated", "partial", "unverified"} {
		base := true
		param := CallableParameter{
			ID: "field.Synthetic#call.param.x", Name: "x", Type: "string", Required: &base,
			Status: status, Confidence: status, AssetKind: "any-file", Direction: "input",
			Resolver: "file-read", ValuePolicy: "static-literal", ProfileID: p.ProfileID,
			Version: p.ReleaseVersion, Provenance: []string{"fixture"}, Reviewer: "fixture", Notes: "fixture",
		}
		if err := validateCallableParameter("Synthetic#call", param, p, true); err != nil {
			t.Fatalf("canonical embedded status %s rejected: %v", status, err)
		}
	}
	// Legacy DR.read_file statusless embedded baseline role remains accepted.
	legacy := CallableParameter{Name: "path", AssetKind: "any-file", Direction: "input", Resolver: "file-read"}
	if err := validateCallableParameter("DR.read_file", legacy, p, true); err != nil {
		t.Fatalf("legacy embedded baseline rejected: %v", err)
	}
	// New statusless non-baseline embedded role is rejected.
	bad := CallableParameter{Name: "x", AssetKind: "any-file", Direction: "input", Resolver: "file-read"}
	if err := validateCallableParameter("Synthetic#call", bad, p, true); err == nil {
		t.Fatal("new statusless embedded role accepted")
	}
	// Baseline role with explicit canonical status still requires canonical fields.
	badCanonical := CallableParameter{Name: "path", Status: "confirmed", Confidence: "confirmed", AssetKind: "any-file", Direction: "input", Resolver: "file-read"}
	if err := validateCallableParameter("DR.read_file", badCanonical, p, true); err == nil {
		t.Fatal("incomplete canonical baseline embedded role accepted")
	}
}

func TestF17QueryGatingHelpersAndIDOnlyTargets(t *testing.T) {
	req := true
	overloaded := ContractQuery{
		Authoritative: true, Arity: &AritySpec{Min: testIntPtr(1), Max: testIntPtr(1)},
		Overloads:       []CallableSignature{{Arity: &AritySpec{Min: testIntPtr(2), Max: testIntPtr(2)}}},
		KeywordRequired: []CallableParameter{{Name: "font", Status: "curated", Confidence: "curated"}},
		Block:           &CallableParameter{Required: &req, Status: "curated", Confidence: "curated"},
	}
	if _, _, ok := overloaded.ClosedArity(); ok {
		t.Fatal("overloaded contract returned closed arity")
	}
	if len(overloaded.RequiredKeywords()) != 0 || len(overloaded.OptionalKeywords()) != 0 || overloaded.RequiredBlock() {
		t.Fatalf("overloaded contract returned authoritative shape: %+v", overloaded)
	}
	partial := ContractQuery{
		Authoritative:   false,
		KeywordRequired: []CallableParameter{{Name: "font", Status: "curated", Confidence: "curated"}},
		KeywordOptional: []CallableParameter{{Name: "mode"}},
	}
	if len(partial.RequiredKeywords()) != 0 || len(partial.OptionalKeywords()) != 0 || partial.RequiredBlock() {
		t.Fatal("non-authoritative contract returned keyword/block shape")
	}
	closed := ContractQuery{
		Authoritative: true, Arity: &AritySpec{Min: testIntPtr(1), Max: testIntPtr(2)},
		PositionalRequired: []CallableParameter{{Name: "a", Status: "curated", Confidence: "curated"}},
		PositionalOptional: []CallableParameter{{Name: "b", Status: "curated", Confidence: "curated"}},
		KeywordRequired: []CallableParameter{
			{Name: "font", Status: "curated", Confidence: "curated"},
			{Name: "hidden", Status: "partial", Confidence: "partial"},
		},
		KeywordOptional: []CallableParameter{{Name: "mode", Status: "curated", Confidence: "curated"}},
	}
	if min, max, ok := closed.ClosedArity(); !ok || min != 1 || max == nil || *max != 2 {
		t.Fatalf("closed arity = %d/%v/%v", min, max, ok)
	}
	if got := closed.RequiredKeywords(); len(got) != 1 || got[0] != "font" {
		t.Fatalf("authoritative required keywords = %v", got)
	}
	if got := closed.OptionalKeywords(); len(got) != 1 || got[0] != "mode" {
		t.Fatalf("authoritative optional keywords = %v", got)
	}
	// ID-only rest-positional/block targets must remain distinct.
	roleParam := func(id string) *CallableParameter {
		return &CallableParameter{
			ID: id, Status: "confirmed", Confidence: "confirmed", AssetKind: "any-file",
			Direction: "input", Resolver: "file-read", ValuePolicy: "static-literal",
			ProfileID: ProfileID725, Version: "7.25", Provenance: []string{"fixture"},
			Reviewer: "fixture", Notes: "fixture",
		}
	}
	entity := &APIEntity{
		ID: "Synthetic#idonly", Contract: &CallableContract{
			ID: "contract.Synthetic.idonly",
			CallableSignature: CallableSignature{
				Status: "curated", Confidence: "curated", Provenance: []string{"fixture"}, Reviewer: "fixture",
				RestPositional: roleParam("field.Synthetic.idonly.rest"),
				Block:          roleParam("field.Synthetic.idonly.block"),
			},
		},
	}
	p := &Pack{ProfileID: ProfileID725, ReleaseVersion: "7.25"}
	cands := appendContractEmbeddedCandidates(nil, entity, p)
	if len(cands) != 2 || cands[0].target == cands[1].target ||
		cands[0].target != "rest-positional.field.Synthetic.idonly.rest" ||
		cands[1].target != "block.field.Synthetic.idonly.block" {
		t.Fatalf("ID-only embedded targets = %+v", cands)
	}
}

func testIntPtr(v int) *int { return &v }

func TestF17UnnamedContractEffectiveIDReference(t *testing.T) {
	_, p := mustF17Profile(t)
	base := cloneF17Pack(t, p)
	soundsID := canonicalContractID("GTK::Outputs#sounds")
	for i := range base.API.Entities {
		if base.API.Entities[i].ID == "GTK::Outputs#sounds" && base.API.Entities[i].Contract != nil && base.API.Entities[i].Contract.ID == "" {
			for j := range base.API.AssetAnnotations {
				if base.API.AssetAnnotations[j].EntityID == "GTK::Outputs#sounds" && base.API.AssetAnnotations[j].Status == "curated" {
					base.API.AssetAnnotations[j].ContractID = soundsID
				}
			}
		}
	}
	if err := SealPack(&base); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&base); err != nil {
		t.Fatalf("effective unnamed contract ID reference rejected: %v", err)
	}
	canonical, _ := base.MarshalCanonical()
	reg2, err := LoadPacks([][]byte{canonical})
	if err != nil {
		t.Fatal(err)
	}
	anns := reg2.AssetAnnotationsForEntity("GTK::Outputs#sounds")
	if len(anns) != 1 || anns[0].ContractID != soundsID {
		t.Fatalf("normalized unnamed contract ID = %+v, want %q", anns, soundsID)
	}
}

func TestF17EmbeddedFieldResolutionAndSameRankMerge(t *testing.T) {
	_, p := mustF17Profile(t)
	base := cloneF17Pack(t, p)
	found := false
	for i := range base.API.Entities {
		e := &base.API.Entities[i]
		if e.ID != "DR.read_file" || e.Contract == nil || len(e.Contract.PositionalRequired) == 0 {
			continue
		}
		param := &e.Contract.PositionalRequired[0]
		param.AssetKind = "any-file"
		param.Direction = "input"
		param.Resolver = "file-read"
		param.ValuePolicy = "static-literal"
		param.ProfileID = base.ProfileID
		param.Version = base.ReleaseVersion
		param.Status = "confirmed"
		param.Confidence = "confirmed"
		param.Provenance = []string{"synthetic F17 canonical embedded role fixture"}
		param.Reviewer = "zilant-f17-fixture"
		param.Notes = "Synthetic canonical embedded path role fixture only."
		found = true
	}
	if !found {
		t.Fatal("DR.read_file positional parameter missing")
	}
	if err := SealPack(&base); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&base); err != nil {
		t.Fatalf("compatible legacy+canonical embedded merge rejected: %v", err)
	}
	raw, err := base.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	reg, err := LoadPacks([][]byte{raw})
	if err != nil {
		t.Fatal(err)
	}
	got := reg.AssetAnnotationsForField("field.DR.read_file.param.path")
	if len(got) != 1 || got[0].Target != "param.path" || got[0].FieldID != "field.DR.read_file.param.path" {
		t.Fatalf("merged baseline field annotations = %+v", got)
	}
	sources := strings.Join(got[0].LegacySources, ",")
	for _, want := range []string{"contract-parameters", "contract-positionalRequired", "top-level", "entity"} {
		if !strings.Contains(sources, want) {
			t.Fatalf("merged annotation sources %q missing %q", sources, want)
		}
	}
}

func TestF17ArraySchemaEmbeddedRoleTargetAndConflicts(t *testing.T) {
	_, p := mustF17Profile(t)
	base := cloneF17Pack(t, p)
	found := false
	for i := range base.API.Schemas {
		sc := &base.API.Schemas[i]
		if sc.ID != "schema.outputs.sounds.element" || sc.Items == nil {
			continue
		}
		item := sc.Items
		item.AssetKind = "audio"
		item.Direction = "input"
		item.Resolver = "loader"
		item.ValuePolicy = "static-literal"
		item.ProfileID = base.ProfileID
		item.Version = base.ReleaseVersion
		item.Status = "curated"
		item.Confidence = "curated"
		item.Provenance = []string{"synthetic F17 array schema embedded role fixture"}
		item.Reviewer = "zilant-f17-fixture"
		item.Notes = "Synthetic array item asset role fixture only."
		found = true
	}
	if !found {
		t.Fatal("schema.outputs.sounds.element items missing")
	}
	if err := SealPack(&base); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&base); err != nil {
		t.Fatalf("array schema embedded role rejected: %v", err)
	}
	raw, err := base.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	reg, err := LoadPacks([][]byte{raw})
	if err != nil {
		t.Fatal(err)
	}
	got := reg.AssetAnnotationsForField("field.GTK.Outputs.sounds.element.path")
	if len(got) != 1 || got[0].Target != "element.path" {
		t.Fatalf("array schema embedded role normalized to %+v, want one element.path annotation", got)
	}
	sources := strings.Join(got[0].LegacySources, ",")
	if !strings.Contains(sources, "schema-schema.outputs.sounds.element") || !strings.Contains(sources, "top-level") {
		t.Fatalf("array schema embedded merge sources = %q", sources)
	}
	// A second representation for the same field with a different target must
	// be rejected rather than producing duplicate annotations for one field.
	conflict := cloneF17Pack(t, p)
	conflict.API.AssetAnnotations = append(conflict.API.AssetAnnotations, AssetAnnotation{
		ID: "annotation.conflict.target.embed", EntityID: "GTK::Outputs#sounds",
		FieldID: "field.GTK.Outputs.sounds.element.path", Target: "element",
		AssetKind: "audio", Direction: "input", Resolver: "loader",
		ValuePolicy: "static-literal", ProfileID: conflict.ProfileID, Version: conflict.ReleaseVersion,
		Status: "confirmed", Confidence: "confirmed",
		Provenance: []string{"synthetic target conflict fixture"}, Reviewer: "zilant-f17-fixture",
		Notes: "synthetic target conflict fixture",
	})
	if err := SealPack(&conflict); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&conflict); err == nil || !strings.Contains(err.Error(), "conflicting target") {
		t.Fatalf("conflicting target error = %v", err)
	}
}

func TestF17QueryShapeHelpersPerParameterStatus(t *testing.T) {
	req := true
	assetRole := func(name string) CallableParameter {
		return CallableParameter{
			Name: name, Status: "confirmed", Confidence: "confirmed",
			AssetKind: "any-file", Direction: "input", Resolver: "file-read",
			ValuePolicy: "static-literal", ProfileID: ProfileID725, Version: "7.25",
		}
	}
	block := assetRole("callback")
	block.Required = &req
	one := 1
	q := ContractQuery{
		Authoritative: true,
		Arity:         &AritySpec{Min: &one, Max: &one},
		PositionalRequired: []CallableParameter{{
			Name: "path", Status: "curated", Confidence: "curated",
		}},
		KeywordRequired: []CallableParameter{assetRole("font")},
		Block:           &block,
	}
	if got := q.RequiredKeywords(); len(got) != 1 || got[0] != "font" {
		t.Fatalf("confirmed embedded asset-role required keyword = %v", got)
	}
	if !q.RequiredBlock() {
		t.Fatal("confirmed embedded asset-role required block was not authoritative")
	}
	if min, max, ok := q.ClosedArity(); !ok || min != 1 || max == nil || *max != 1 {
		t.Fatalf("closed arity = %d/%v/%v", min, max, ok)
	}
	// Per-parameter partial/unknown statuses must silence closed arity.
	for _, status := range []string{"partial", "unknown"} {
		partial := q
		partial.PositionalRequired = []CallableParameter{{
			Name: "path", Status: status, Confidence: status,
		}}
		if _, _, ok := partial.ClosedArity(); ok {
			t.Fatalf("closed arity with %s positional parameter = authoritative", status)
		}
		partialKeyword := q
		partialKeyword.KeywordRequired = []CallableParameter{assetRole("font")}
		partialKeyword.KeywordRequired[0].Status = "partial"
		partialKeyword.KeywordRequired[0].Confidence = "partial"
		if got := partialKeyword.RequiredKeywords(); len(got) != 0 {
			t.Fatalf("partial asset-role keyword returned %v", got)
		}
		partialBlock := q
		partialBlock.Block = &block
		pb := block
		pb.Status = "partial"
		pb.Confidence = "partial"
		partialBlock.Block = &pb
		if partialBlock.RequiredBlock() {
			t.Fatal("partial asset-role block reported required")
		}
	}
}
