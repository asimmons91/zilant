package rbsprofile

import (
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/metadata"
)

func TestReconcileProbeAdvisoryAndStrict(t *testing.T) {
	cp := metadata.CoreProfileMetadata{
		EngineProfileID: "dragonruby-7.25", ReleaseVersion: "7.25",
		Inventory: []metadata.CoreProfileGroup{{
			Kind: "class",
			Entities: []metadata.CoreProfileEntity{
				{ID: "Struct", Kind: "class", Status: "uncertain"},
				{ID: "Data", Kind: "class", Status: "absent"},
			},
		}},
	}
	probe := ProbeReport{
		SchemaVersion: 1, ProfileID: "dragonruby-7.25", ProbeKind: "approved-sanitized", Reviewer: "maintainer",
		Entities: []ProbeEntity{{ID: "Struct", Status: "available"}, {ID: "Data", Status: "absent"}, {ID: "UnknownClass", Status: "available"}},
	}
	rec, err := ReconcileProbe(cp, probe)
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Advisory || rec.Matched != 1 || len(rec.Differences) != 1 || rec.Differences[0].EntityID != "Struct" || len(rec.UnknownProbe) != 1 {
		t.Fatalf("reconciliation = %+v", rec)
	}
	if cp.Inventory[0].Entities[0].Status != "uncertain" {
		t.Fatal("reconciliation mutated profile")
	}
	b1, err := MarshalReconciliation(rec)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := MarshalReconciliation(rec)
	if string(b1) != string(b2) || !strings.Contains(string(b1), `"advisory": true`) {
		t.Fatalf("reconciliation marshal = %s", b1)
	}
	if _, err := ReconcileProbe(cp, ProbeReport{SchemaVersion: 1, ProfileID: "other", ProbeKind: "x", Reviewer: "r", Entities: probe.Entities}); err == nil {
		t.Fatal("profile mismatch accepted")
	}
	if _, err := ReconcileProbe(cp, ProbeReport{SchemaVersion: 2, ProfileID: "dragonruby-7.25", ProbeKind: "x", Reviewer: "r", Entities: probe.Entities}); err == nil {
		t.Fatal("schema mismatch accepted")
	}
	if _, err := DecodeProbeReport([]byte(`{"schemaVersion":1,"profileId":"dragonruby-7.25","probeKind":"x","reviewer":"r","entities":[],"sdkPath":"/secret"}`)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("probe strict decode err = %v", err)
	}
}
