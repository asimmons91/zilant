package metadata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clonePackF14(t *testing.T, p *Pack) Pack {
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

func TestEmbeddedF14RBSMetadata(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := reg.ProfileByID(ProfileID725)
	if !ok {
		t.Fatal("missing profile")
	}
	r := p.RBS
	if r.InlineRBS.Identity != "zilant-inline-rbs-v1" || !r.InlineRBS.Enabled || r.InlineRBS.DiagnosticProvider != "rbs" {
		t.Fatalf("inline RBS metadata = %+v", r.InlineRBS)
	}
	rbsRules := map[string]bool{}
	for _, rule := range p.Rules {
		if rule.Provider == "rbs" {
			rbsRules[rule.ID] = true
		}
	}
	if len(r.InlineRBS.DiagnosticCodes) != len(rbsRules) {
		t.Fatalf("inline diagnostic codes %v != rbs rules %v", r.InlineRBS.DiagnosticCodes, rbsRules)
	}
	for _, code := range r.InlineRBS.DiagnosticCodes {
		if !rbsRules[code] {
			t.Fatalf("inline diagnostic code %q missing fixed rbs rule", code)
		}
	}
	cp := r.CoreProfile
	if cp.ID != "mruby-core-profile" || cp.EngineProfileID != p.ProfileID || cp.ReleaseVersion != p.ReleaseVersion || cp.MRubyVersion != "3.0.0" {
		t.Fatalf("core profile identity = %+v", cp)
	}
	if len(cp.PatchSeries) != 10 || cp.UpstreamArchiveSHA256 == "" || cp.PatchedSourceTreeSHA256 == "" {
		t.Fatalf("core profile pins = %+v", cp)
	}
	if cp.Coverage.Total == 0 || cp.Coverage.Available == 0 || cp.Coverage.Uncertain == 0 || cp.Coverage.Absent != 1 {
		t.Fatalf("unexpected core coverage = %+v", cp.Coverage)
	}
	foundData, foundStruct := false, false
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			if e.ID == "Data" {
				foundData = true
				if e.Kind != "class" || e.Status != "absent" {
					t.Fatalf("Data entity = %+v", e)
				}
			}
			if e.ID == "Struct" {
				foundStruct = true
				if e.Status != "uncertain" {
					t.Fatalf("Struct entity = %+v", e)
				}
			}
		}
	}
	if !foundData || !foundStruct {
		t.Fatalf("expected Data absent and Struct uncertain entries (data=%v struct=%v)", foundData, foundStruct)
	}
	if len(r.SignaturePacks) != 1 {
		t.Fatalf("signature packs = %d", len(r.SignaturePacks))
	}
	sp := r.SignaturePacks[0]
	if len(sp.Layers) != 2 || sp.Layers[0].ID != "core" || sp.Layers[1].ID != "dragonruby" {
		t.Fatalf("signature layers = %+v", sp.Layers)
	}
	if sp.Counts.Methods < 2000 || sp.Counts.Declarations == 0 {
		t.Fatalf("signature counts = %+v", sp.Counts)
	}
	licenses := map[string]bool{}
	for _, a := range sp.Attribution {
		licenses[a.License] = true
	}
	if !licenses["BSD-2-Clause"] || !licenses["MIT"] {
		t.Fatalf("attribution licenses = %v", licenses)
	}
	j := r.Joins
	if j.Coverage.Total != len(j.Rows) || j.Coverage.Joined != len(j.Rows) || j.Coverage.Missing != 0 {
		t.Fatalf("join coverage = %+v rows=%d", j.Coverage, len(j.Rows))
	}
	if j.Coverage.BySourceKind["api-entity"].Total != len(p.API.Entities) {
		t.Fatalf("API join coverage = %+v (entities=%d)", j.Coverage.BySourceKind["api-entity"], len(p.API.Entities))
	}
	if j.Coverage.BySourceKind["core-profile"].Total != cp.Coverage.Available {
		t.Fatalf("core join coverage = %+v (available=%d)", j.Coverage.BySourceKind["core-profile"], cp.Coverage.Available)
	}
	if len(j.Owners) == 0 {
		t.Fatal("owner joins missing")
	}
}

func TestF14RBSValidationRejectsCorruption(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	base := mustProfile(t, reg)
	coreGroup := func(p *Pack, kind string) *CoreProfileGroup {
		for i := range p.RBS.CoreProfile.Inventory {
			if p.RBS.CoreProfile.Inventory[i].Kind == kind {
				return &p.RBS.CoreProfile.Inventory[i]
			}
		}
		return nil
	}
	findEntity := func(p *Pack, id string) *CoreProfileEntity {
		for gi := range p.RBS.CoreProfile.Inventory {
			g := &p.RBS.CoreProfile.Inventory[gi]
			for ei := range g.Entities {
				if g.Entities[ei].ID == id {
					return &g.Entities[ei]
				}
			}
		}
		return nil
	}
	firstAPI := func(p *Pack) int {
		for i, row := range p.RBS.Joins.Rows {
			if row.SourceKind == "api-entity" {
				return i
			}
		}
		return -1
	}
	findDecl := func(p *Pack, layer, id string) *RBSSignatureDeclaration {
		for li := range p.RBS.SignaturePacks[0].Layers {
			l := &p.RBS.SignaturePacks[0].Layers[li]
			if l.ID != layer {
				continue
			}
			for di := range l.Declarations {
				if l.Declarations[di].ID == id {
					return &l.Declarations[di]
				}
			}
		}
		return nil
	}
	firstCoreRow := func(p *Pack) int {
		for i, row := range p.RBS.Joins.Rows {
			if row.SourceKind == "core-profile" {
				return i
			}
		}
		return -1
	}
	cases := []struct {
		name string
		fn   func(p *Pack)
		want string
	}{
		{"duplicate core entity", func(p *Pack) {
			g := coreGroup(p, "class")
			g.Entities = append(g.Entities, g.Entities[0])
		}, "duplicate entity id"},
		{"invalid status", func(p *Pack) {
			coreGroup(p, "class").Entities[0].Status = "maybe"
		}, "invalid status"},
		{"available lacks positive evidence", func(p *Pack) {
			e := findEntity(p, "Array")
			e.Provenance = []CoreProvenance{{Kind: "gem", Ref: "mrbgems/default.gembox"}}
			e.Notes = ""
		}, "lacks positive"},
		{"absent requires notes", func(p *Pack) {
			findEntity(p, "Data").Notes = ""
		}, "absent entity"},
		{"uncertain requires notes", func(p *Pack) {
			findEntity(p, "Struct").Notes = ""
		}, "uncertain entity"},
		{"core patch series mismatch", func(p *Pack) {
			p.RBS.CoreProfile.PatchSeries[0].SHA256 = strings.Repeat("0", 64)
		}, "does not match language.patchSeries"},
		{"core coverage mismatch", func(p *Pack) {
			p.RBS.CoreProfile.Coverage.Total++
		}, "coverage summary does not match"},
		{"signature layer hash mismatch", func(p *Pack) {
			p.RBS.SignaturePacks[0].Layers[0].SourceFiles[0].SHA256 = strings.Repeat("a", 64)
		}, "content hash mismatch"},
		{"signature combined hash mismatch", func(p *Pack) {
			p.RBS.SignaturePacks[0].CombinedContentSHA256 = strings.Repeat("b", 64)
		}, "combined content hash mismatch"},
		{"duplicate declaration in layer", func(p *Pack) {
			l := &p.RBS.SignaturePacks[0].Layers[0]
			l.Declarations = append(l.Declarations, l.Declarations[0])
		}, "duplicate declaration id"},
		{"signature profile mismatch", func(p *Pack) {
			p.RBS.SignaturePacks[0].ReleaseVersion = "7.24"
		}, "profile/release mismatch"},
		{"signature counts mismatch", func(p *Pack) {
			p.RBS.SignaturePacks[0].Layers[0].Counts.Methods++
		}, "counts do not match"},
		{"missing MIT attribution", func(p *Pack) {
			sp := &p.RBS.SignaturePacks[0]
			var keep []RBSAttribution
			for _, a := range sp.Attribution {
				if a.License != "MIT" {
					keep = append(keep, a)
				}
			}
			sp.Attribution = keep
		}, "attribution must include BSD-2-Clause and MIT"},
		{"dangling join target", func(p *Pack) {
			p.RBS.Joins.Rows[firstAPI(p)].TargetID = "Kernel#does_not_exist"
		}, "dangling target"},
		{"missing API join row", func(p *Pack) {
			idx := firstAPI(p)
			p.RBS.Joins.Rows = append(p.RBS.Joins.Rows[:idx], p.RBS.Joins.Rows[idx+1:]...)
		}, "missing API entity row"},
		{"missing core join row", func(p *Pack) {
			idx := firstCoreRow(p)
			p.RBS.Joins.Rows = append(p.RBS.Joins.Rows[:idx], p.RBS.Joins.Rows[idx+1:]...)
		}, "missing available core profile row"},
		{"API row non-available", func(p *Pack) {
			p.RBS.Joins.Rows[firstAPI(p)].Availability = "absent"
		}, "availability must be available"},
		{"duplicate join target", func(p *Pack) {
			tick, ver := -1, -1
			for i, row := range p.RBS.Joins.Rows {
				if row.SourceKind != "api-entity" {
					continue
				}
				if row.SourceID == "Kernel#tick_count" {
					tick = i
				}
				if row.SourceID == "Kernel#version_pro?" {
					ver = i
				}
			}
			if tick >= 0 && ver >= 0 {
				p.RBS.Joins.Rows[ver].TargetID = p.RBS.Joins.Rows[tick].TargetID
			}
		}, "duplicate target"},
		{"join status diverges", func(p *Pack) {
			idx := firstAPI(p)
			p.RBS.Joins.Rows[idx].SignatureStatus = "signed"
		}, "diverges from declaration"},
		{"orphan core declaration leak", func(p *Pack) {
			sp := &p.RBS.SignaturePacks[0]
			l := &sp.Layers[0]
			l.Declarations = append(l.Declarations, RBSSignatureDeclaration{ID: "Data", Kind: "class", Status: "signed"})
			l.Counts = ComputeSignatureCounts(l.Declarations)
			sp.Counts = RBSSignatureCounts{}
			for _, layer := range sp.Layers {
				sp.Counts.Declarations += layer.Counts.Declarations
				sp.Counts.Methods += layer.Counts.Methods
				sp.Counts.Signed += layer.Counts.Signed
				sp.Counts.Untyped += layer.Counts.Untyped
				sp.Counts.Deferred += layer.Counts.Deferred
			}
		}, "not backed by an available core profile entity"},
		{"orphan dragon declaration", func(p *Pack) {
			sp := &p.RBS.SignaturePacks[0]
			l := &sp.Layers[1]
			l.Declarations = append(l.Declarations, RBSSignatureDeclaration{ID: "Orphan", Kind: "class", Status: "signed"})
			l.Counts = ComputeSignatureCounts(l.Declarations)
			sp.Counts = RBSSignatureCounts{}
			for _, layer := range sp.Layers {
				sp.Counts.Declarations += layer.Counts.Declarations
				sp.Counts.Methods += layer.Counts.Methods
				sp.Counts.Signed += layer.Counts.Signed
				sp.Counts.Untyped += layer.Counts.Untyped
				sp.Counts.Deferred += layer.Counts.Deferred
			}
		}, "not backed by an owner join"},
		{"joins coverage mismatch", func(p *Pack) {
			p.RBS.Joins.Coverage.Total++
		}, "coverage summary does not match rows"},
		{"joins duplicate owner", func(p *Pack) {
			p.RBS.Joins.Owners = append(p.RBS.Joins.Owners, p.RBS.Joins.Owners[0])
		}, "duplicate owner"},
		{"dangling patchChanged entry", func(p *Pack) {
			p.RBS.CoreProfile.PatchChanged = append(p.RBS.CoreProfile.PatchChanged, PatchChangedAPI{
				EntityID: "Ghost", PatchRefs: []string{"dragonruby-mruby-1.patch"}, Status: "available",
			})
			p.RBS.CoreProfile.Coverage.PatchChanged++
		}, "patchChanged references dangling entity"},
		{"owner join non-available", func(p *Pack) {
			p.RBS.Joins.Owners[0].Availability = "absent"
		}, "must be available"},
		{"cross-owner core alias", func(p *Pack) {
			e := findEntity(p, "Array#push")
			e.Aliases = append(e.Aliases, "Hash#push")
			if d := findDecl(p, "core", "Array#push"); d != nil {
				d.Aliases = append(d.Aliases, "Hash#push")
			}
		}, "invalid alias"},
		{"duplicate source path across layers", func(p *Pack) {
			p.RBS.SignaturePacks[0].Layers[1].SourceFiles[0].Path = p.RBS.SignaturePacks[0].Layers[0].SourceFiles[0].Path
		}, "duplicate source path"},
		{"mruby version mismatch", func(p *Pack) {
			p.RBS.CoreProfile.MRubyVersion = "9.9.9"
		}, "does not match language.mrubyVersion"},
		{"inline diagnostic codes missing provider rule", func(p *Pack) {
			codes := p.RBS.InlineRBS.DiagnosticCodes
			p.RBS.InlineRBS.DiagnosticCodes = codes[:len(codes)-1]
		}, "missing provider rbs rule"},
		{"gem-only source is not positive evidence", func(p *Pack) {
			e := findEntity(p, "Array")
			e.Provenance = []CoreProvenance{{Kind: "source", Ref: "mrbgems/mruby-array-ext/mrblib/array.rb:1"}}
			e.Notes = ""
		}, "lacks positive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := clonePackF14(t, base)
			tc.fn(&bad)
			err := ValidatePack(&bad)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ValidatePack error = %v, want substring %q", err, tc.want)
			}
		})
	}

	// Strict decoding rejects unknown fields inside the typed rbs section.
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "metadata", "packs", "dragonruby-7.25.json"))
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), `"rbs": {`, `"rbs": { "unexpectedField": true,`, 1)
	var p Pack
	if err := DecodeStrict([]byte(tampered), &p, false); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("strict decode unknown rbs field err = %v", err)
	}
}
