package metadata

import (
	"testing"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

func TestEmbeddedRBSDiagnosticRuleSync(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, spec := range rbssyntax.AllDiagnosticSpecs {
		count++
		rule, ok := reg.Rule(spec.Code)
		if !ok {
			t.Errorf("metadata missing generated RBS diagnostic rule %s", spec.Code)
			continue
		}
		if rule.Provider != "rbs" || rule.Provider != spec.Provider || rule.DefaultSeverity != spec.DefaultSeverity || rule.Title != spec.Title || rule.Summary != spec.Summary || rule.Preset != spec.Preset {
			t.Errorf("RBS rule %s diverges from generated spec: rule=%+v spec=%+v", spec.Code, rule, spec)
		}
	}
	if count != 7 {
		t.Fatalf("generated RBS diagnostic count = %d", count)
	}
}
