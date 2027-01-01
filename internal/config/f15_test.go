package config

import (
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/metadata"
)

func TestF15NonConfigurableTypeAndRBSRulesRejected(t *testing.T) {
	reg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	cat := CatalogFromMetadata(reg)
	for _, id := range []string{"rbs/unknown-name", "types/argument-type-mismatch"} {
		content := "schema-version = 1\n[lint.rules]\n\"" + id + "\" = \"error\"\n"
		eff, diags := Parse([]byte(content), "/ws/zilant.toml", cat)
		if eff.Status != "config-error" || len(diags) == 0 {
			t.Fatalf("%s expected rejection: eff=%+v diags=%+v", id, eff, diags)
		}
		found := false
		for _, d := range diags {
			if d.Code == "config/unknown-rule" && strings.Contains(d.Message, "cannot be configured") && strings.Contains(d.Message, "diagnostic") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s rejection message = %+v", id, diags)
		}
	}
}
