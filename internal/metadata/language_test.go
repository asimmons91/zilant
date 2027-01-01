package metadata

import (
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/syntax"
)

func TestEmbeddedLanguageSectionAndSyntaxRuleSync(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	pack, ok := reg.ProfileByID("dragonruby-7.25")
	if !ok {
		t.Fatal("missing bundled profile")
	}
	lang := pack.Language
	if lang.ProfileID != "dragonruby-7.25" || lang.ReleaseVersion != "7.25" || lang.MRubyVersion != "3.0.0" || lang.AcceptedSyntaxStatus != "complete-bundled-profile" {
		t.Fatalf("language identity = %+v", lang)
	}
	if len(lang.PatchSeries) != 10 || len(lang.GrammarDeltas) < 12 || len(lang.DivergentSyntax) != 2 || len(lang.Unresolved) != 0 {
		t.Fatalf("language inventory counts: patches=%d deltas=%d divergent=%d unresolved=%d", len(lang.PatchSeries), len(lang.GrammarDeltas), len(lang.DivergentSyntax), len(lang.Unresolved))
	}
	for i, p := range lang.PatchSeries {
		if p.Name != "dragonruby-mruby-"+itoa(i+1)+".patch" || len(p.SHA256) != 64 {
			t.Fatalf("patch series order/hash at %d: %+v", i, p)
		}
	}
	// Generated diagnostic descriptors must match metadata rule entries for the syntax provider.
	syntaxCodes := 0
	for _, spec := range syntax.AllDiagnosticSpecs {
		syntaxCodes++
		rule, ok := reg.Rule(spec.Code)
		if !ok {
			t.Errorf("metadata missing generated diagnostic rule %s", spec.Code)
			continue
		}
		if rule.Provider != "syntax" || rule.DefaultSeverity != spec.DefaultSeverity || rule.Title != spec.Title || rule.Summary != spec.Summary || rule.Preset != spec.Preset {
			t.Errorf("rule %s diverges from generated spec: rule=%+v spec=%+v", spec.Code, rule, spec)
		}
	}
	if syntaxCodes != 8 {
		t.Fatalf("generated diagnostic count = %d", syntaxCodes)
	}
	// Provider syntax rules include the existing mruby/unsupported-syntax semantic code.
	rule, ok := reg.Rule("mruby/unsupported-syntax")
	if !ok || rule.Provider != "syntax" || rule.DefaultSeverity != "error" {
		t.Fatalf("unsupported-syntax rule = %+v", rule)
	}
	// Every divergent inventory entry maps to targeted error contract.
	for _, d := range lang.DivergentSyntax {
		if d.Diagnostic != "mruby/unsupported-syntax" || d.Severity != "error" || !d.ExactProfileOnly || d.Construct == "" || len(d.Provenance) == 0 {
			t.Errorf("divergent inventory entry invalid: %+v", d)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestValidateLanguageRejectsMalformedSections(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	base, _ := reg.ProfileByID("dragonruby-7.25")
	mutate := func(fn func(*LanguageProfile)) Pack {
		p := *base
		l := p.Language
		l.PatchSeries = append([]LanguagePatchRef(nil), l.PatchSeries...)
		l.GrammarDeltas = append([]LanguageDelta(nil), l.GrammarDeltas...)
		l.DivergentSyntax = append([]DivergentSyntax(nil), l.DivergentSyntax...)
		fn(&l)
		p.Language = l
		return p
	}
	cases := []struct {
		name string
		p    Pack
		want string
	}{
		{"empty profile", mutate(func(l *LanguageProfile) { l.ProfileID = "" }), "does not match pack"},
		{"missing mruby version", mutate(func(l *LanguageProfile) { l.MRubyVersion = "" }), "mrubyVersion"},
		{"missing status", mutate(func(l *LanguageProfile) { l.AcceptedSyntaxStatus = "" }), "acceptedSyntaxStatus"},
		{"bad patch hash", mutate(func(l *LanguageProfile) { l.PatchSeries[0].SHA256 = "xyz" }), "invalid name/hash"},
		{"duplicate patch", mutate(func(l *LanguageProfile) { l.PatchSeries = append(l.PatchSeries, l.PatchSeries[0]) }), "duplicate language patch"},
		{"duplicate delta", mutate(func(l *LanguageProfile) { l.GrammarDeltas = append(l.GrammarDeltas, l.GrammarDeltas[0]) }), "duplicate language delta"},
		{"unknown classification", mutate(func(l *LanguageProfile) { l.GrammarDeltas[0].Classification = "maybe" }), "unknown classification"},
		{"missing summary", mutate(func(l *LanguageProfile) { l.GrammarDeltas[0].Summary = "" }), "missing summary"},
		{"unknown patch ref", mutate(func(l *LanguageProfile) { l.GrammarDeltas[0].PatchRefs = []string{"nope.patch"} }), "unknown patch"},
		{"delta provenance", mutate(func(l *LanguageProfile) { l.GrammarDeltas[0].Provenance = nil }), "missing provenance"},
		{"divergent contract", mutate(func(l *LanguageProfile) { l.DivergentSyntax[0].Diagnostic = "syntax/foo" }), "must target mruby/unsupported-syntax"},
		{"duplicate divergent", mutate(func(l *LanguageProfile) { l.DivergentSyntax = append(l.DivergentSyntax, l.DivergentSyntax[0]) }), "duplicate divergent syntax"},
		{"divergent provenance", mutate(func(l *LanguageProfile) { l.DivergentSyntax[0].Provenance = nil }), "missing provenance"},
		{"section provenance", mutate(func(l *LanguageProfile) { l.Provenance = nil }), "language section missing provenance"},
		{"reviewer", mutate(func(l *LanguageProfile) { l.Reviewer = "" }), "missing reviewer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePack(&tc.p)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ValidatePack error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestAdditiveLanguageProfilePreservesOlderBundledProfile(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	base, _ := reg.ProfileByID("dragonruby-7.25")
	raw25, err := base.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	next := *base
	next.ProfileID = "dragonruby-7.26"
	next.ReleaseVersion = "7.26"
	next.Build.ReleaseVersion = "7.26"
	next.Build.Provenance = "synthetic additive language profile test"
	next.Language.ProfileID = "dragonruby-7.26"
	next.Language.ReleaseVersion = "7.26"
	next.Language.GrammarVersion = "dragonruby-7.26-synthetic"
	next.Language.GrammarDeltas = append([]LanguageDelta(nil), base.Language.GrammarDeltas...)
	next.Language.PatchSeries = append([]LanguagePatchRef(nil), base.Language.PatchSeries...)
	next.Language.DivergentSyntax = append([]DivergentSyntax(nil), base.Language.DivergentSyntax...)
	next.RBS.CoreProfile.EngineProfileID = "dragonruby-7.26"
	next.RBS.CoreProfile.ReleaseVersion = "7.26"
	next.RBS.SignaturePacks = append([]RBSSignaturePack(nil), base.RBS.SignaturePacks...)
	for i := range next.RBS.SignaturePacks {
		next.RBS.SignaturePacks[i].EngineProfileID = "dragonruby-7.26"
		next.RBS.SignaturePacks[i].ReleaseVersion = "7.26"
	}
	next.API.AssetAnnotations = append([]AssetAnnotation(nil), base.API.AssetAnnotations...)
	for i := range next.API.AssetAnnotations {
		if next.API.AssetAnnotations[i].ProfileID != "" {
			next.API.AssetAnnotations[i].ProfileID = "dragonruby-7.26"
			next.API.AssetAnnotations[i].Version = "7.26"
		}
	}
	next.API.SourceResolvers = append([]SourceResolver(nil), base.API.SourceResolvers...)
	for i := range next.API.SourceResolvers {
		next.API.SourceResolvers[i].ProfileID = "dragonruby-7.26"
		next.API.SourceResolvers[i].Version = "7.26"
	}
	if err := SealPack(&next); err != nil {
		t.Fatal(err)
	}
	raw26, err := next.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	reg2, err := LoadPacks([][]byte{raw25, raw26})
	if err != nil {
		t.Fatalf("additive profile load: %v", err)
	}
	p25, ok := reg2.ProfileByID("dragonruby-7.25")
	if !ok || p25.Language.ProfileID != "dragonruby-7.25" || p25.Language.MRubyVersion != "3.0.0" {
		t.Fatalf("older profile facts drifted: %+v", p25)
	}
	p26, ok := reg2.ProfileByID("dragonruby-7.26")
	if !ok || p26.Language.ProfileID != "dragonruby-7.26" || p26.Language.ReleaseVersion != "7.26" || len(p26.Language.DivergentSyntax) != len(p25.Language.DivergentSyntax) {
		t.Fatalf("new additive profile language section invalid: %+v", p26)
	}
	if p25.ContentSHA256 == p26.ContentSHA256 {
		t.Fatal("profile content hashes must differ for distinct profiles")
	}
}
