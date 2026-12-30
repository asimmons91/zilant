package metadata

import (
	"strings"
	"testing"
)

func TestValidatePackRejectsMissingCoreProfileStatus(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	orig := reg.Newest()
	if orig == nil {
		t.Fatal("no embedded pack")
	}
	bad := *orig
	bad.RBS.CoreProfile = map[string]any{}
	if err := ValidatePack(&bad); err == nil || !strings.Contains(err.Error(), "coreProfile.status") {
		t.Fatalf("missing coreProfile.status err = %v", err)
	}
	bad.RBS.CoreProfile = map[string]any{"status": 123}
	if err := ValidatePack(&bad); err == nil || !strings.Contains(err.Error(), "coreProfile.status") {
		t.Fatalf("non-string coreProfile.status err = %v", err)
	}
}
