package metadata

import (
	"strings"
	"testing"
)

func TestValidatePackRejectsInvalidTypedCoreProfile(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	orig := reg.Newest()
	if orig == nil {
		t.Fatal("no embedded pack")
	}
	bad := *orig
	bad.RBS.CoreProfile.ID = ""
	if err := ValidatePack(&bad); err == nil || !strings.Contains(err.Error(), "coreProfile.id") {
		t.Fatalf("missing coreProfile.id err = %v", err)
	}
	bad.RBS.CoreProfile = orig.RBS.CoreProfile
	bad.RBS.CoreProfile.SchemaVersion = 99
	if err := ValidatePack(&bad); err == nil || !strings.Contains(err.Error(), "coreProfile unsupported schemaVersion") {
		t.Fatalf("invalid coreProfile schemaVersion err = %v", err)
	}
}
