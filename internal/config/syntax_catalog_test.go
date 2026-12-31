package config

import (
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/metadata"
)

func TestMetadataCatalogRejectsSyntaxRulesAsNonConfigurable(t *testing.T) {
	reg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	catalog := CatalogFromMetadata(reg)
	if catalog.HasRule("syntax/unexpected-token") || catalog.HasRule("mruby/unsupported-syntax") {
		t.Fatal("provider-syntax diagnostics exposed as configurable lint rules")
	}
	for _, id := range catalog.RuleIDs() {
		rule, ok := reg.Rule(id)
		if !ok || rule.Provider != "lint" {
			t.Fatalf("non-lint rule %q exposed by configurable catalog", id)
		}
	}
	for _, code := range []string{"syntax/unexpected-token", "syntax/invalid-utf8", "mruby/unsupported-syntax"} {
		_, diags := Parse([]byte("schema-version = 1\n[lint.rules]\n\""+code+"\" = \"off\"\n"), "/ws/zilant.toml", catalog)
		if len(diags) != 1 || diags[0].Code != "config/unknown-rule" || !strings.Contains(diags[0].Message, "syntax diagnostic and cannot be configured") {
			t.Fatalf("rule %s config diagnostics = %+v", code, diags)
		}
	}
	// Provider-lint rules remain configurable and validated normally.
	_, diags := Parse([]byte("schema-version = 1\n[lint.rules]\n\"correctness/unused-local\" = \"off\"\n"), "/ws/zilant.toml", catalog)
	if len(diags) != 0 {
		t.Fatalf("provider-lint rule rejected: %+v", diags)
	}
	// Missing metadata syntax entry still gets generic unknown-rule with suggestion.
	if !reg.HasRule("mruby/unsupported-syntax") {
		t.Fatal("metadata registry must retain syntax rules for CLI filters/SARIF")
	}
}

func TestMetadataCatalogRejectsRBSRulesAsNonConfigurable(t *testing.T) {
	reg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	catalog := CatalogFromMetadata(reg)
	for _, code := range []string{"rbs/unexpected-token", "rbs/expected-token", "rbs/invalid-inline-annotation"} {
		if catalog.HasRule(code) {
			t.Fatalf("provider-rbs rule %q exposed as configurable lint rule", code)
		}
		if !reg.HasRule(code) {
			t.Fatalf("provider-rbs rule %q missing from metadata registry", code)
		}
		_, diags := Parse([]byte("schema-version = 1\n[lint.rules]\n\""+code+"\" = \"off\"\n"), "/ws/zilant.toml", catalog)
		if len(diags) != 1 || diags[0].Code != "config/unknown-rule" || !strings.Contains(diags[0].Message, "rbs diagnostic and cannot be configured") {
			t.Fatalf("rule %s config diagnostics = %+v", code, diags)
		}
	}
}
