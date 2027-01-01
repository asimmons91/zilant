package config

import (
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/metadata"
)

func TestF17ProviderAndInfrastructureRulesNonConfigurable(t *testing.T) {
	reg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	cat := CatalogFromMetadata(reg)
	rejected := []string{
		"lint/unknown-suppression-rule", "lint/invalid-suppression",
		"config/runtime-malformed-line", "config/runtime-invalid-value",
		"asset/missing", "asset/overlay-unverified",
		"hlsl/unexpected-token", "hlsl/texture-binding-limit",
	}
	for _, id := range rejected {
		if cat.HasRule(id) {
			t.Fatalf("%s exposed as configurable lint rule", id)
		}
		if !reg.HasRule(id) {
			t.Fatalf("%s missing from metadata registry", id)
		}
		content := "schema-version = 1\n[lint.rules]\n\"" + id + "\" = \"off\"\n"
		_, diags := Parse([]byte(content), "/ws/zilant.toml", cat)
		if len(diags) != 1 || diags[0].Code != "config/unknown-rule" || !strings.Contains(diags[0].Message, "cannot be configured") {
			t.Fatalf("%s config rejection = %+v", id, diags)
		}
		if strings.HasPrefix(id, "lint/") && !strings.Contains(diags[0].Message, "lint infrastructure diagnostic") {
			t.Fatalf("%s infrastructure message = %+v", id, diags)
		}
	}
	// New configurable starter rules and options/defaults are accepted.
	content := "schema-version = 1\n[lint.rules]\n" +
		"\"dragonruby/invalid-arity\" = \"warning\"\n" +
		"\"correctness/unused-parameter\" = { severity = \"warning\", options = { ignore-underscore-prefix = false, allow-names = [\"x\"] } }\n" +
		"\"correctness/unused-local\" = { options = { ignore-underscore-prefix = true, allow-names = [] } }\n"
	eff, diags := Parse([]byte(content), "/ws/zilant.toml", cat)
	if len(diags) != 0 || eff.Status != "ok" {
		t.Fatalf("configurable F17 rules rejected: eff=%+v diags=%+v", eff, diags)
	}
	if eff.Lint.Rules["dragonruby/invalid-arity"].Severity != "warning" {
		t.Fatalf("invalid-arity config = %+v", eff.Lint.Rules["dragonruby/invalid-arity"])
	}
}
