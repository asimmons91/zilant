package metadata

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/version"
)

func TestEmbeddedPackLoadsAndQueries(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatalf("Default(): %v", err)
	}
	if got := reg.SupportedVersions(); len(got) != 1 || got[0] != "7.25" {
		t.Fatalf("supported versions = %v", got)
	}
	pack, ok := reg.ProfileByID("dragonruby-7.25")
	if !ok {
		t.Fatal("dragonruby-7.25 missing")
	}
	if pack.MetadataSchemaVersion != 1 || pack.ReleaseVersion != "7.25" {
		t.Fatalf("unexpected pack identity: %+v", pack)
	}
	v, _ := version.Parse("7.25.0")
	if p, ok := reg.ProfileByVersion(v); !ok || p.ProfileID != "dragonruby-7.25" {
		t.Fatalf("numeric lookup failed: %+v %v", p, ok)
	}
	if p, kind, ok := reg.Floor(*mustVersion(t, "7.26")); !ok || p.ProfileID != "dragonruby-7.25" || kind != "newest-edge" {
		t.Fatalf("newest edge floor = %+v %q %v", p, kind, ok)
	}
	if p, kind, ok := reg.Floor(*mustVersion(t, "7.9")); !ok || p.ProfileID != "dragonruby-7.25" || kind != "oldest-edge" {
		t.Fatalf("oldest edge floor = %+v %q %v", p, kind, ok)
	}
	if e, ok := reg.Entity("Kernel#tick_count"); !ok || e.Confidence != "oss-verified" {
		t.Fatalf("Kernel#tick_count = %+v %v", e, ok)
	}
	if e, ok := reg.Entity("DR.read_file"); !ok || len(e.Annotations) == 0 {
		t.Fatalf("DR.read_file = %+v %v", e, ok)
	}
	if !reg.HasRule("correctness/unused-local") {
		t.Fatal("rule missing from embedded pack")
	}
	if caps, ok := reg.TierCapability("feature.shaders"); !ok || caps.Availability["standard"] != "denied" || caps.Availability["indie"] != "allowed" {
		t.Fatalf("shader tier capability = %+v %v", caps, ok)
	}
	if cs, ok := reg.ConfigSchema("game_metadata"); !ok || cs.Coverage != "complete" {
		t.Fatalf("game_metadata schema = %+v %v", cs, ok)
	}
	if rule, ok := reg.AssetKindForExtension(".png"); !ok || rule.Kind != "sprite" || rule.Status != "confirmed" {
		t.Fatalf("png asset rule = %+v %v", rule, ok)
	}
	if _, ok := reg.AssetKindForExtension(".xyz"); ok {
		t.Fatal("unknown extension should not match")
	}
	if l := reg.Layout(); len(l.GameRootMarkers) != 2 || l.ConfigPlacement["gameRootPolicy"] == nil {
		t.Fatalf("layout profile missing facts: %+v", l)
	}
	if h := reg.HLSLProfile(); h.Toolchain.ShadercrossVersion != "3.0.0" || h.Toolchain.DXCVersion != "unknown" {
		t.Fatalf("hlsl toolchain = %+v", h.Toolchain)
	}
	if len(reg.TierSignals()) != 0 {
		t.Fatalf("expected no static tier signals in initial profile")
	}
}

func mustVersion(t *testing.T, raw string) *version.Version {
	t.Helper()
	v, err := version.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

func TestCommittedPackIsCanonicalAndReproducible(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := reg.ProfileByID(ProfileID725)
	got, err := p.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	committed, err := os.ReadFile(filepath.Join("..", "..", "internal", "metadata", "packs", "dragonruby-7.25.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, committed) {
		t.Fatalf("committed pack is not canonical/up-to-date (len got=%d committed=%d)", len(got), len(committed))
	}
	again, _ := p.MarshalCanonical()
	if !bytes.Equal(bytes.TrimSuffix(got, []byte("\n")), again) {
		t.Fatal("canonical serialization not deterministic")
	}
}

func TestStrictDecodeRules(t *testing.T) {
	type sample struct {
		A int `json:"a"`
	}
	cases := []struct {
		name string
		data []byte
		ok   bool
	}{
		{"valid", []byte(`{"a":1}`), true},
		{"duplicate key", []byte(`{"a":1,"a":2}`), false},
		{"unknown field", []byte(`{"a":1,"b":2}`), false},
		{"trailing", []byte(`{"a":1}{"a":2}`), false},
		{"invalid utf8", []byte{'{', '"', 'a', '"', ':', 0xff, '}'}, false},
		{"wrong type", []byte(`{"a":"x"}`), false},
	}
	for _, tc := range cases {
		var s sample
		err := DecodeStrict(tc.data, &s, false)
		if tc.ok && err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
}

func TestValidateRejectsTamperedPackAndContent(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := reg.ProfileByID(ProfileID725)
	tampered := *orig
	tampered.ReleaseVersion = "7.26" // hash/identity mismatch
	if err := ValidatePack(&tampered); err == nil {
		t.Fatal("expected validation error for tampered pack")
	}
	bad := *orig
	bad.API.Entities = append([]APIEntity(nil), orig.API.Entities...)
	bad.API.Entities[0].Summary = strings.Repeat("copied prose ", 40)
	if err := SealPack(&bad); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&bad); err == nil {
		t.Fatal("expected concise content limit rejection")
	}
	bad2 := *orig
	bad2.API.Entities = append([]APIEntity(nil), orig.API.Entities...)
	bad2.API.Entities[0].Summary = "```ruby\nputs 1\n```"
	if err := SealPack(&bad2); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&bad2); err == nil {
		t.Fatal("expected fenced code rejection")
	}
}

func TestRegistryRejectsDuplicatesAndDanglingRefs(t *testing.T) {
	reg, _ := Default()
	p := *mustProfile(t, reg)
	raw, _ := p.MarshalCanonical()
	if _, err := LoadPacks([][]byte{raw, raw}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate profile rejection, got %v", err)
	}
	bad := *mustProfile(t, reg)
	bad.API.Mappings = append([]DocsMapping(nil), bad.API.Mappings...)
	bad.API.Mappings = append(bad.API.Mappings, DocsMapping{
		Ref: "docs/api/x.md", Targets: []string{"Missing#oops"}, Status: "mapped",
		Provenance: "test", Reviewer: "reviewer",
	})
	if err := SealPack(&bad); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&bad); err == nil || !strings.Contains(err.Error(), "dangling") {
		t.Fatalf("expected dangling ref error, got %v", err)
	}
	alias := *mustProfile(t, reg)
	alias.API.Entities = append([]APIEntity(nil), alias.API.Entities...)
	alias.API.Entities[0].Aliases = []string{alias.API.Entities[1].ID}
	if err := SealPack(&alias); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(&alias); err == nil || !(strings.Contains(err.Error(), "collision") || strings.Contains(err.Error(), "collides")) {
		t.Fatalf("expected alias collision error, got %v", err)
	}
}

func mustProfile(t *testing.T, reg *Registry) *Pack {
	t.Helper()
	p, ok := reg.ProfileByID(ProfileID725)
	if !ok {
		t.Fatal("profile missing")
	}
	return p
}

func TestStrictJSONFuzzSeeds(t *testing.T) {
	seeds := [][]byte{
		[]byte(`{}`),
		[]byte(`{"metadataSchemaVersion":1}`),
		[]byte(`{"a":[1,2,{"b":"c"}]}`),
		[]byte(`{"a":1,"a":2}`),
		[]byte(`not json`),
	}
	for _, seed := range seeds {
		var dst map[string]any
		_ = DecodeStrict(seed, &dst, false)
	}
}

func FuzzDecodeStrict(f *testing.F) {
	f.Add([]byte(`{"a":1}`))
	f.Add([]byte(`{"a":[true,null,"x"]}`))
	f.Add([]byte(`{"a":1,"a":2}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var dst any
		_ = DecodeStrict(data, &dst, true)
		_, _ = CanonicalJSON(map[string]any{"x": string(data)}, false)
	})
}

func TestCanonicalJSONSortsKeys(t *testing.T) {
	b, err := CanonicalJSON(map[string]any{"z": 1, "a": map[string]any{"y": 2, "b": []any{1, 2}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	idxA := strings.Index(string(b), `"a"`)
	idxZ := strings.Index(string(b), `"z"`)
	if idxA < 0 || idxZ < 0 || idxA > idxZ {
		t.Fatalf("keys not sorted: %s", b)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("canonical output invalid JSON: %v", err)
	}
}

func TestCommittedPackSizeBudget(t *testing.T) {
	info, err := os.Stat(filepath.Join("..", "..", "internal", "metadata", "packs", "dragonruby-7.25.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 4<<20 {
		t.Fatalf("metadata pack size %d exceeds 4MiB budget", info.Size())
	}
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Profiles()) == 0 || reg.Newest() == nil {
		t.Fatal("embedded registry not loaded")
	}
}

func BenchmarkEmbeddedQueries(b *testing.B) {
	reg, err := Default()
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = reg.Entity("Kernel#tick_count")
		_, _ = reg.Rule("correctness/unused-local")
		_, _ = reg.AssetKindForExtension(".png")
		_, _, _ = reg.Floor(*mustVersionB(b, "7.26"))
	}
}

func BenchmarkLoadCommittedPack(b *testing.B) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "metadata", "packs", "dragonruby-7.25.json"))
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := LoadPacks([][]byte{raw}); err != nil {
			b.Fatal(err)
		}
	}
}

func mustVersionB(b *testing.B, raw string) *version.Version {
	b.Helper()
	v, err := version.Parse(raw)
	if err != nil {
		b.Fatal(err)
	}
	return &v
}
