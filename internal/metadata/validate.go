package metadata

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/version"
)

var (
	apiIDRe          = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(::[A-Za-z_][A-Za-z0-9_]*)*[#.][A-Za-z_][A-Za-z0-9_!?=]*$`)
	tierIDRe         = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)+$`)
	schemaIDRe       = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	configKeyRe      = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`)
	assetKindRe      = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	extensionRe      = regexp.MustCompile(`^\.[a-z0-9]+$`)
	ruleIDRe         = regexp.MustCompile(`^[a-z][a-z0-9-]*/[a-z0-9][a-z0-9-]*$`)
	docRefRe         = regexp.MustCompile(`^[A-Za-z0-9_./#:-]+$`)
	sha256HexRe      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	featureNameRe    = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	gapIDRe          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	signalIDRe       = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)
	tierValues       = map[string]bool{"standard": true, "indie": true, "pro": true}
	tierAvailability = map[string]bool{"allowed": true, "denied": true, "uncertain": true}
	severities       = map[string]bool{"error": true, "warning": true, "info": true, "hint": true}
	confidences      = map[string]bool{"oss-verified": true, "doc-only-curated": true, "inferred-gap": true}
	contractStatuses = map[string]bool{"exact": true, "curated": true, "partial": true, "unknown": true}
	mappingStatuses  = map[string]bool{"mapped": true, "partial": true, "concept": true, "stale": true, "unmapped": true}
	assetStatuses    = map[string]bool{"confirmed": true, "observed": true, "documented-unverified": true, "unknown": true}
	hlslStatuses     = map[string]bool{"confirmed": true, "observed": true, "uncertain": true, "denied": true}
	configTypes      = map[string]bool{"string": true, "bool": true, "int": true, "number": true, "enum": true, "comma-list": true, "path": true, "list": true}
	optionTypes      = map[string]bool{"bool": true, "int": true, "string": true, "enum": true, "number": true, "string-list": true}
)

// IsValidEntityID reports whether id matches the canonical API ID grammar.
func IsValidEntityID(id string) bool { return apiIDRe.MatchString(id) }

func ValidatePack(p *Pack) error {
	if p == nil {
		return fmt.Errorf("nil metadata pack")
	}
	if p.MetadataSchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported metadataSchemaVersion %d (supported: %d)", p.MetadataSchemaVersion, SchemaVersion)
	}
	rv, err := version.Parse(p.ReleaseVersion)
	if err != nil {
		return fmt.Errorf("invalid releaseVersion %q: %w", p.ReleaseVersion, err)
	}
	_ = rv
	if p.ProfileID == "" || p.ProfileID != "dragonruby-"+p.ReleaseVersion {
		return fmt.Errorf("profileId %q does not match releaseVersion %q", p.ProfileID, p.ReleaseVersion)
	}
	if p.Build.ReleaseVersion != p.ReleaseVersion {
		return fmt.Errorf("build.releaseVersion %q does not match releaseVersion %q", p.Build.ReleaseVersion, p.ReleaseVersion)
	}
	if strings.TrimSpace(p.Build.Provenance) == "" {
		return fmt.Errorf("build.provenance is required")
	}
	if err := validateTiers(p.Tiers); err != nil {
		return err
	}
	if err := validateConfigSchemas(p.ConfigSchemas); err != nil {
		return err
	}
	if err := validateAssets(&p.AssetRegistry); err != nil {
		return err
	}
	if err := validateHLSL(&p.HLSL, p.Rules); err != nil {
		return err
	}
	if err := validateLayout(&p.Layout); err != nil {
		return err
	}
	if err := validateAPI(&p.API, p); err != nil {
		return err
	}
	if err := validateLanguage(&p.Language, p.ProfileID, p.ReleaseVersion); err != nil {
		return err
	}
	if err := validateRules(p.Rules); err != nil {
		return err
	}
	if err := validateRBS(&p.RBS, p); err != nil {
		return err
	}
	if err := validateCuration(p); err != nil {
		return err
	}
	if err := validateTierTargets(p); err != nil {
		return err
	}
	if err := validateTierSignals(p.TierSignals); err != nil {
		return err
	}
	if err := validateCoverage(p); err != nil {
		return err
	}
	if err := ValidateContent(p); err != nil {
		return err
	}
	if !sha256HexRe.MatchString(p.ContentSHA256) {
		return fmt.Errorf("invalid contentSha256 %q", p.ContentSHA256)
	}
	want, err := ComputeContentHash(*p)
	if err != nil {
		return fmt.Errorf("compute content hash: %w", err)
	}
	if p.ContentSHA256 != want {
		return fmt.Errorf("contentSha256 mismatch: got %s want %s", p.ContentSHA256, want)
	}
	return nil
}

func validateTiers(tiers []TierCapability) error {
	if len(tiers) == 0 {
		return fmt.Errorf("tiers section must not be empty")
	}
	seen := map[string]bool{}
	for _, t := range tiers {
		if !tierIDRe.MatchString(t.ID) {
			return fmt.Errorf("invalid tier capability id %q", t.ID)
		}
		if seen[t.ID] {
			return fmt.Errorf("duplicate tier capability id %q", t.ID)
		}
		seen[t.ID] = true
		if strings.TrimSpace(t.Kind) == "" {
			return fmt.Errorf("tier capability %q missing kind", t.ID)
		}
		if len(t.Availability) != 3 {
			return fmt.Errorf("tier capability %q must define standard, indie, pro availability", t.ID)
		}
		for tier := range tierValues {
			v, ok := t.Availability[tier]
			if !ok || !tierAvailability[v] {
				return fmt.Errorf("tier capability %q has invalid %s availability", t.ID, tier)
			}
		}
		if strings.TrimSpace(t.Provenance) == "" {
			return fmt.Errorf("tier capability %q missing provenance", t.ID)
		}
		if strings.TrimSpace(t.Reviewer) == "" {
			return fmt.Errorf("tier capability %q missing reviewer", t.ID)
		}
	}
	return nil
}

func validateConfigSchemas(schemas []ConfigSchema) error {
	if len(schemas) == 0 {
		return fmt.Errorf("configSchemas section must not be empty")
	}
	byID := map[string]bool{}
	byFile := map[string]bool{}
	required := map[string]string{"cvars": "metadata/cvars.txt", "game_metadata": "metadata/game_metadata.txt", "ios_metadata": "metadata/ios_metadata.txt", "steam_metadata": "metadata/steam_metadata.txt"}
	for _, cs := range schemas {
		if !schemaIDRe.MatchString(cs.ID) {
			return fmt.Errorf("invalid config schema id %q", cs.ID)
		}
		if byID[cs.ID] {
			return fmt.Errorf("duplicate config schema id %q", cs.ID)
		}
		byID[cs.ID] = true
		if !strings.HasPrefix(cs.File, "metadata/") || !strings.HasSuffix(cs.File, ".txt") || strings.Contains(cs.File, "..") {
			return fmt.Errorf("config schema %q has invalid file %q", cs.ID, cs.File)
		}
		if byFile[cs.File] {
			return fmt.Errorf("duplicate config schema file %q", cs.File)
		}
		byFile[cs.File] = true
		if cs.Coverage != "complete" && cs.Coverage != "partial" {
			return fmt.Errorf("config schema %q invalid coverage %q", cs.ID, cs.Coverage)
		}
		if len(cs.Provenance) == 0 {
			return fmt.Errorf("config schema %q missing provenance", cs.ID)
		}
		for _, p := range cs.Provenance {
			if strings.TrimSpace(p) == "" {
				return fmt.Errorf("config schema %q has empty provenance", cs.ID)
			}
		}
		if strings.TrimSpace(cs.Reviewer) == "" {
			return fmt.Errorf("config schema %q missing reviewer", cs.ID)
		}
		if len(cs.Keys) == 0 {
			return fmt.Errorf("config schema %q has no keys", cs.ID)
		}
		seenKey := map[string]bool{}
		for _, k := range cs.Keys {
			if !configKeyRe.MatchString(k.Name) {
				return fmt.Errorf("config schema %q invalid key %q", cs.ID, k.Name)
			}
			if seenKey[k.Name] {
				return fmt.Errorf("config schema %q duplicate key %q", cs.ID, k.Name)
			}
			seenKey[k.Name] = true
			if !configTypes[k.Type] {
				return fmt.Errorf("config schema %q key %q has invalid type %q", cs.ID, k.Name, k.Type)
			}
			if k.Type == "enum" && len(k.Allowed) == 0 {
				return fmt.Errorf("config schema %q key %q enum missing allowed values", cs.ID, k.Name)
			}
			if k.Default != nil && !matchesConfigType(k.Type, k.Default, k.Allowed) {
				return fmt.Errorf("config schema %q key %q default does not match type %q", cs.ID, k.Name, k.Type)
			}
			for tier, avail := range k.Tier {
				if !tierValues[tier] || !tierAvailability[avail] {
					return fmt.Errorf("config schema %q key %q has invalid tier map", cs.ID, k.Name)
				}
			}
			if len(k.Provenance) == 0 {
				return fmt.Errorf("config schema %q key %q missing provenance", cs.ID, k.Name)
			}
			for _, p := range k.Provenance {
				if strings.TrimSpace(p) == "" {
					return fmt.Errorf("config schema %q key %q has empty provenance", cs.ID, k.Name)
				}
			}
		}
	}
	for id, file := range required {
		if !byID[id] {
			return fmt.Errorf("missing required config schema %q", id)
		}
		found := false
		for _, cs := range schemas {
			if cs.ID == id && cs.File == file {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("config schema %q must use file %q", id, file)
		}
	}
	return validateConfigF17(schemas)
}

func matchesConfigType(typ string, val any, allowed []string) bool {
	switch typ {
	case "string", "path":
		_, ok := val.(string)
		return ok
	case "bool":
		_, ok := val.(bool)
		return ok
	case "int":
		switch n := val.(type) {
		case float64:
			return n == float64(int64(n))
		case int, int64:
			return true
		default:
			return false
		}
	case "number":
		switch val.(type) {
		case float64, int, int64:
			return true
		default:
			return false
		}
	case "enum":
		s, ok := val.(string)
		if !ok {
			return false
		}
		for _, a := range allowed {
			if s == a {
				return true
			}
		}
		return false
	case "comma-list":
		_, ok := val.(string)
		return ok
	case "list":
		_, ok := val.([]any)
		return ok
	default:
		return false
	}
}

func validateAssets(a *AssetRegistry) error {
	if len(a.Kinds) == 0 {
		return fmt.Errorf("assetRegistry.kinds must not be empty")
	}
	if a.DataPolicy != "open-set" {
		return fmt.Errorf("assetRegistry.dataPolicy must be open-set")
	}
	if len(a.Provenance) == 0 {
		return fmt.Errorf("assetRegistry missing provenance")
	}
	if strings.TrimSpace(a.Reviewer) == "" {
		return fmt.Errorf("assetRegistry missing reviewer")
	}
	seen := map[string]bool{}
	for _, k := range a.Kinds {
		if !assetKindRe.MatchString(k.Kind) {
			return fmt.Errorf("invalid asset kind %q", k.Kind)
		}
		if !assetStatuses[k.Status] {
			return fmt.Errorf("asset rule %q invalid status %q", k.Kind, k.Status)
		}
		if len(k.Extensions) == 0 {
			return fmt.Errorf("asset rule %q has no extensions", k.Kind)
		}
		if len(k.Provenance) == 0 {
			return fmt.Errorf("asset rule %q missing provenance", k.Kind)
		}
		if strings.TrimSpace(k.Reviewer) == "" {
			return fmt.Errorf("asset rule %q missing reviewer", k.Kind)
		}
		for _, ext := range k.Extensions {
			if !extensionRe.MatchString(ext) {
				return fmt.Errorf("asset rule %q invalid extension %q", k.Kind, ext)
			}
			key := k.Kind + ":" + ext
			if seen[key] {
				return fmt.Errorf("duplicate asset rule %q", key)
			}
			seen[key] = true
		}
	}
	return validateAssetsF17(a)
}

func validateHLSL(h *HLSLProfile, rules []RuleMetadata) error {
	if len(h.Stages) == 0 {
		return fmt.Errorf("hlsl.stages must not be empty")
	}
	seenStage := map[string]bool{}
	fragmentConfirmed := false
	for _, s := range h.Stages {
		if !featureNameRe.MatchString(s.Name) {
			return fmt.Errorf("invalid hlsl stage %q", s.Name)
		}
		if seenStage[s.Name] {
			return fmt.Errorf("duplicate hlsl stage %q", s.Name)
		}
		seenStage[s.Name] = true
		if !hlslStatuses[s.Status] {
			return fmt.Errorf("hlsl stage %q invalid status %q", s.Name, s.Status)
		}
		if s.Name == "fragment" && s.Status == "confirmed" {
			fragmentConfirmed = true
		}
	}
	if !fragmentConfirmed {
		return fmt.Errorf("hlsl profile must mark fragment stage confirmed")
	}
	if strings.TrimSpace(h.EntryPoint) == "" {
		return fmt.Errorf("hlsl.entryPoint is required")
	}
	if len(h.FixedInterface.Inputs) == 0 || h.Uniforms.Binding == "" || len(h.Uniforms.Types) == 0 ||
		h.Textures.ReservedSlot == "" || h.Textures.AdditionalMax <= 0 {
		return fmt.Errorf("hlsl fixed interface/uniforms/textures are required")
	}
	if len(h.Features) == 0 {
		return fmt.Errorf("hlsl.features must not be empty")
	}
	for _, f := range append(append([]FeatureStatus{}, h.Features...), append(append([]FeatureStatus{}, h.Builtins...), h.Parity...)...) {
		if !featureNameRe.MatchString(f.Name) {
			return fmt.Errorf("invalid hlsl feature name %q", f.Name)
		}
		if !hlslStatuses[f.Status] {
			return fmt.Errorf("hlsl feature %q invalid status %q", f.Name, f.Status)
		}
	}
	if strings.TrimSpace(h.Toolchain.ShadercrossVersion) == "" {
		return fmt.Errorf("hlsl.toolchain.shadercrossVersion is required")
	}
	if strings.TrimSpace(h.Toolchain.DXCVersion) == "" || strings.TrimSpace(h.Toolchain.SPIRVCross) == "" {
		return fmt.Errorf("hlsl.toolchain dxcVersion/spirvCross fields are required")
	}
	if strings.TrimSpace(h.Toolchain.Provenance) == "" {
		return fmt.Errorf("hlsl.toolchain missing provenance")
	}
	if len(h.Provenance) == 0 {
		return fmt.Errorf("hlsl section missing provenance")
	}
	if strings.TrimSpace(h.Reviewer) == "" {
		return fmt.Errorf("hlsl section missing reviewer")
	}
	return validateHLSLF17(h, rules)
}

func validateLayout(l *LayoutProfile) error {
	if len(l.Layouts) == 0 {
		return fmt.Errorf("layout.layouts must not be empty")
	}
	if len(l.GameRootMarkers) != 2 || l.GameRootMarkers[0] != "app/main.rb" || l.GameRootMarkers[1] != "app/main.rbc" {
		// Order-insensitive check after normalization; require exact set.
		hasRB, hasRBC := false, false
		for _, m := range l.GameRootMarkers {
			if m == "app/main.rb" {
				hasRB = true
			}
			if m == "app/main.rbc" {
				hasRBC = true
			}
		}
		if !hasRB || !hasRBC || len(l.GameRootMarkers) != 2 {
			return fmt.Errorf("layout.gameRootMarkers must be app/main.rb and app/main.rbc")
		}
	}
	hasCandidate := false
	for _, m := range l.CandidateMarkers {
		if m == "app/+metadata/game_metadata.txt" {
			hasCandidate = true
		}
	}
	if !hasCandidate {
		return fmt.Errorf("layout.candidateMarkers must include app/+metadata/game_metadata.txt")
	}
	requiredExcludes := []string{".git", ".dragonruby", "build", "builds", "dist", "out", "tmp", "logs", "vendor", "node_modules", ".cache", "native", "app-native"}
	ex := map[string]bool{}
	for _, e := range l.BuiltinExclusions {
		ex[e] = true
	}
	for _, req := range requiredExcludes {
		if !ex[req] {
			return fmt.Errorf("layout.builtinExclusions missing %q", req)
		}
	}
	for _, role := range []string{"boot-entry", "conditional-special", "auto-discovered-test", "config", "project-config", "config-example", "marker", "native-extension"} {
		if strings.TrimSpace(l.FileRoles[role]) == "" {
			return fmt.Errorf("layout.fileRoles missing %q", role)
		}
	}
	for _, ext := range []string{".c", ".h", ".so", ".dylib", ".dll", ".wasm"} {
		found := false
		for _, e := range l.NativeExtensions {
			if e == ext {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("layout.nativeExtensions missing %q", ext)
		}
	}
	if len(l.LanguageExtensions) == 0 {
		return fmt.Errorf("layout.languageExtensions must not be empty")
	}
	for _, lang := range []string{"ruby", "rbs", "hlsl"} {
		if len(l.LanguageExtensions[lang]) == 0 {
			return fmt.Errorf("layout.languageExtensions missing %q", lang)
		}
	}
	if len(l.ConfigPlacement) == 0 {
		return fmt.Errorf("layout.configPlacement is required")
	}
	if len(l.Provenance) == 0 {
		return fmt.Errorf("layout missing provenance")
	}
	if strings.TrimSpace(l.Reviewer) == "" {
		return fmt.Errorf("layout missing reviewer")
	}
	return nil
}

func validateAPI(a *APICatalog, p *Pack) error {
	assets := p.AssetRegistry
	if len(a.Entities) == 0 {
		return fmt.Errorf("api.entities must not be empty")
	}
	entityIDs := map[string]bool{}
	aliasOwner := map[string]string{}
	assetKinds := map[string]bool{"any-file": true}
	for _, k := range assets.Kinds {
		assetKinds[k.Kind] = true
	}
	for _, e := range a.Entities {
		if !apiIDRe.MatchString(e.ID) {
			return fmt.Errorf("invalid API entity id %q", e.ID)
		}
		if entityIDs[e.ID] {
			return fmt.Errorf("duplicate API entity id %q", e.ID)
		}
		entityIDs[e.ID] = true
		if strings.TrimSpace(e.Kind) == "" {
			return fmt.Errorf("API entity %q missing kind", e.ID)
		}
		if !confidences[e.Confidence] {
			return fmt.Errorf("API entity %q invalid confidence %q", e.ID, e.Confidence)
		}
		if strings.TrimSpace(e.Provider) == "" {
			return fmt.Errorf("API entity %q missing provider", e.ID)
		}
		if len(e.Provenance) == 0 {
			return fmt.Errorf("API entity %q missing provenance", e.ID)
		}
		if strings.TrimSpace(e.Reviewer) == "" {
			return fmt.Errorf("API entity %q missing reviewer", e.ID)
		}
		if len(e.Summary) > 280 || strings.ContainsAny(e.Summary, "\r\n") {
			return fmt.Errorf("API entity %q summary exceeds concise original-summary limit", e.ID)
		}
		for tier, avail := range e.Tier {
			if !tierValues[tier] || !tierAvailability[avail] {
				return fmt.Errorf("API entity %q invalid tier map", e.ID)
			}
		}
		for _, alias := range e.Aliases {
			if !apiIDRe.MatchString(alias) {
				return fmt.Errorf("API entity %q invalid alias %q", e.ID, alias)
			}
			if owner, exists := aliasOwner[alias]; exists && owner != e.ID {
				return fmt.Errorf("API alias collision %q between %q and %q", alias, owner, e.ID)
			}
			if alias == e.ID {
				return fmt.Errorf("API entity %q aliases itself", e.ID)
			}
			aliasOwner[alias] = e.ID
		}
	}
	for alias, owner := range aliasOwner {
		if entityIDs[alias] {
			return fmt.Errorf("API alias %q collides with canonical entity id (owner %q)", alias, owner)
		}
	}
	seenRef := map[string]bool{}
	for _, m := range a.Mappings {
		if !docRefRe.MatchString(m.Ref) || !strings.Contains(m.Ref, "/") {
			return fmt.Errorf("invalid docs mapping ref %q", m.Ref)
		}
		if !mappingStatuses[m.Status] {
			return fmt.Errorf("docs mapping %q invalid status %q", m.Ref, m.Status)
		}
		if strings.TrimSpace(m.Provenance) == "" {
			return fmt.Errorf("docs mapping %q missing provenance", m.Ref)
		}
		if strings.TrimSpace(m.Reviewer) == "" {
			return fmt.Errorf("docs mapping %q missing reviewer", m.Ref)
		}
		key := m.Ref + "|" + strings.Join(m.Targets, ",")
		if seenRef[key] {
			return fmt.Errorf("duplicate docs mapping %q", m.Ref)
		}
		seenRef[key] = true
		if len(m.Targets) == 0 && m.Status != "unmapped" && m.Status != "stale" {
			return fmt.Errorf("docs mapping %q requires targets for status %s", m.Ref, m.Status)
		}
		for _, target := range m.Targets {
			if !entityIDs[target] {
				return fmt.Errorf("docs mapping %q references dangling entity %q", m.Ref, target)
			}
		}
	}
	seenOverlay := map[string]bool{}
	for _, n := range a.NativeOverlays {
		if !entityIDs[n.EntityID] {
			return fmt.Errorf("native overlay references dangling entity %q", n.EntityID)
		}
		if seenOverlay[n.EntityID] {
			return fmt.Errorf("duplicate native overlay for %q", n.EntityID)
		}
		seenOverlay[n.EntityID] = true
		if len(n.Sources) == 0 || strings.TrimSpace(n.Status) == "" || strings.TrimSpace(n.Reviewer) == "" || len(n.Provenance) == 0 || !confidences[n.Confidence] {
			return fmt.Errorf("native overlay %q missing required provenance/status/reviewer/sources", n.EntityID)
		}
	}
	seenGap := map[string]bool{}
	for _, g := range a.Gaps {
		if !gapIDRe.MatchString(g.ID) {
			return fmt.Errorf("invalid gap id %q", g.ID)
		}
		if seenGap[g.ID] {
			return fmt.Errorf("duplicate gap id %q", g.ID)
		}
		seenGap[g.ID] = true
		if strings.TrimSpace(g.Area) == "" || strings.TrimSpace(g.Status) == "" {
			return fmt.Errorf("gap %q missing area/status", g.ID)
		}
	}
	return validateAPIExtensions(a, p)
}

func validateAnnotationMap(entityID string, ann map[string]any, assetKinds map[string]bool) error {
	for _, k := range []string{"target", "assetKind", "direction", "resolver"} {
		s, ok := ann[k].(string)
		if !ok || strings.TrimSpace(s) == "" {
			return fmt.Errorf("API entity %q annotation missing %s", entityID, k)
		}
	}
	ak, _ := ann["assetKind"].(string)
	if ak != "any-file" && !assetKinds[ak] {
		return fmt.Errorf("API entity %q annotation references unknown assetKind %q", entityID, ak)
	}
	dir, _ := ann["direction"].(string)
	if dir != "input" && dir != "output" && dir != "both" {
		return fmt.Errorf("API entity %q annotation invalid direction", entityID)
	}
	return nil
}

func numberAsInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}

func validateLanguage(l *LanguageProfile, profileID, releaseVersion string) error {
	if l == nil {
		return fmt.Errorf("language section is required")
	}
	if l.ProfileID != profileID || l.ReleaseVersion != releaseVersion {
		return fmt.Errorf("language profile %q/%q does not match pack %q/%q", l.ProfileID, l.ReleaseVersion, profileID, releaseVersion)
	}
	if strings.TrimSpace(l.MRubyVersion) == "" || strings.TrimSpace(l.GrammarVersion) == "" {
		return fmt.Errorf("language mrubyVersion and grammarVersion are required")
	}
	if strings.TrimSpace(l.AcceptedSyntaxStatus) == "" {
		return fmt.Errorf("language acceptedSyntaxStatus is required")
	}
	patchNames := map[string]bool{}
	for _, p := range l.PatchSeries {
		if strings.TrimSpace(p.Name) == "" || !sha256HexRe.MatchString(p.SHA256) {
			return fmt.Errorf("language patch series entry %q invalid name/hash", p.Name)
		}
		if patchNames[p.Name] {
			return fmt.Errorf("duplicate language patch series entry %q", p.Name)
		}
		patchNames[p.Name] = true
	}
	allowedClass := map[string]bool{"accepted": true, "rejected": true, "divergent": true, "uncertain": true}
	seenDelta := map[string]bool{}
	for _, d := range l.GrammarDeltas {
		if !gapIDRe.MatchString(d.ID) {
			return fmt.Errorf("invalid language delta id %q", d.ID)
		}
		if seenDelta[d.ID] {
			return fmt.Errorf("duplicate language delta id %q", d.ID)
		}
		seenDelta[d.ID] = true
		if !allowedClass[d.Classification] {
			return fmt.Errorf("language delta %q has unknown classification %q", d.ID, d.Classification)
		}
		if strings.TrimSpace(d.Summary) == "" {
			return fmt.Errorf("language delta %q missing summary", d.ID)
		}
		for _, ref := range d.PatchRefs {
			if !patchNames[ref] {
				return fmt.Errorf("language delta %q references unknown patch %q", d.ID, ref)
			}
		}
		if len(d.Provenance) == 0 {
			return fmt.Errorf("language delta %q missing provenance", d.ID)
		}
	}
	seenDiv := map[string]bool{}
	for _, d := range l.DivergentSyntax {
		if !gapIDRe.MatchString(d.ID) {
			return fmt.Errorf("invalid divergent syntax id %q", d.ID)
		}
		if seenDiv[d.ID] {
			return fmt.Errorf("duplicate divergent syntax id %q", d.ID)
		}
		seenDiv[d.ID] = true
		if strings.TrimSpace(d.Construct) == "" || strings.TrimSpace(d.Description) == "" {
			return fmt.Errorf("divergent syntax %q missing construct/description", d.ID)
		}
		if d.Diagnostic != "mruby/unsupported-syntax" || d.Severity != "error" || !d.ExactProfileOnly {
			return fmt.Errorf("divergent syntax %q must target mruby/unsupported-syntax error at exact profile only", d.ID)
		}
		if len(d.Provenance) == 0 {
			return fmt.Errorf("divergent syntax %q missing provenance", d.ID)
		}
	}
	for _, u := range l.Unresolved {
		if strings.TrimSpace(u) == "" {
			return fmt.Errorf("language unresolved entry must be non-empty")
		}
	}
	if len(l.Provenance) == 0 {
		return fmt.Errorf("language section missing provenance")
	}
	if strings.TrimSpace(l.Reviewer) == "" {
		return fmt.Errorf("language section missing reviewer")
	}
	return nil
}

func validateRules(rules []RuleMetadata) error {
	if len(rules) == 0 {
		return fmt.Errorf("rules section must not be empty")
	}
	seen := map[string]bool{}
	for _, r := range rules {
		if !ruleIDRe.MatchString(r.ID) {
			return fmt.Errorf("invalid rule id %q", r.ID)
		}
		if seen[r.ID] {
			return fmt.Errorf("duplicate rule id %q", r.ID)
		}
		seen[r.ID] = true
		if strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Provider) == "" {
			return fmt.Errorf("rule %q missing title/provider", r.ID)
		}
		if !severities[r.DefaultSeverity] {
			return fmt.Errorf("rule %q invalid defaultSeverity %q", r.ID, r.DefaultSeverity)
		}
		if r.Preset != "" && r.Preset != "recommended" && r.Preset != "none" {
			return fmt.Errorf("rule %q invalid preset %q", r.ID, r.Preset)
		}
		for opt, schema := range r.OptionSchemas {
			if strings.TrimSpace(opt) == "" || !optionTypes[schema.Type] {
				return fmt.Errorf("rule %q invalid option schema %q", r.ID, opt)
			}
			if schema.Type == "enum" && len(schema.Allowed) == 0 {
				return fmt.Errorf("rule %q option %q enum missing allowed", r.ID, opt)
			}
			if schema.Minimum != nil && schema.Maximum != nil && *schema.Minimum > *schema.Maximum {
				return fmt.Errorf("rule %q option %q invalid min/max", r.ID, opt)
			}
		}
		if len(r.Provenance) == 0 || strings.TrimSpace(r.Reviewer) == "" {
			return fmt.Errorf("rule %q missing provenance/reviewer", r.ID)
		}
	}
	return validateRulesF17(rules)
}

func validateTierSignals(signals []TierSignalDescriptor) error {
	seen := map[string]bool{}
	for _, s := range signals {
		if !signalIDRe.MatchString(s.ID) {
			return fmt.Errorf("invalid tier signal id %q", s.ID)
		}
		if seen[s.ID] {
			return fmt.Errorf("duplicate tier signal id %q", s.ID)
		}
		seen[s.ID] = true
		if s.Path == "" || strings.HasPrefix(s.Path, "/") || strings.Contains(s.Path, "..") {
			return fmt.Errorf("tier signal %q invalid path", s.ID)
		}
		if s.Format != "json" && s.Format != "toml" && s.Format != "text" && s.Format != "key-value" {
			return fmt.Errorf("tier signal %q invalid format %q", s.ID, s.Format)
		}
		if strings.TrimSpace(s.Key) == "" || len(s.Values) == 0 {
			return fmt.Errorf("tier signal %q missing key/values", s.ID)
		}
		for raw, tier := range s.Values {
			if strings.TrimSpace(raw) == "" || !tierValues[tier] {
				return fmt.Errorf("tier signal %q invalid tier mapping", s.ID)
			}
		}
		if s.Status != "unavailable" && s.Status != "verified" && s.Status != "experimental" {
			return fmt.Errorf("tier signal %q invalid status %q", s.ID, s.Status)
		}
		if strings.TrimSpace(s.Provenance) == "" || strings.TrimSpace(s.Reviewer) == "" {
			return fmt.Errorf("tier signal %q missing provenance/reviewer", s.ID)
		}
	}
	return nil
}

func validateCoverage(p *Pack) error {
	if len(p.Coverage) == 0 {
		return fmt.Errorf("coverage section must not be empty")
	}
	seen := map[string]bool{}
	for _, c := range p.Coverage {
		if strings.TrimSpace(c.Area) == "" {
			return fmt.Errorf("coverage report missing area")
		}
		if seen[c.Area] {
			return fmt.Errorf("duplicate coverage area %q", c.Area)
		}
		seen[c.Area] = true
		if len(c.Counts) == 0 {
			return fmt.Errorf("coverage area %q missing counts", c.Area)
		}
	}
	for _, required := range []string{"api", "tiers", "configSchemas", "assets", "assetAnnotations", "curation", "hlsl", "language", "layout", "rbs", "rules"} {
		if !seen[required] {
			return fmt.Errorf("coverage missing area %q", required)
		}
	}
	return nil
}

// ValidateContent rejects copied SDK prose/examples and missing summary
// provenance using conservative structural heuristics.
func ValidateContent(p *Pack) error {
	check := func(field, s string, max int) error {
		if len([]rune(s)) > max {
			return fmt.Errorf("%s exceeds concise content limit (%d characters)", field, max)
		}
		if strings.Contains(s, "```") {
			return fmt.Errorf("%s contains embedded fenced code content", field)
		}
		lower := strings.ToLower(s)
		for _, marker := range []string{"eula", "license key", "end user license"} {
			if strings.Contains(lower, marker) && field != "build.provenance" {
				return fmt.Errorf("%s contains forbidden licensing text reference", field)
			}
		}
		return nil
	}
	for _, e := range p.API.Entities {
		if err := check("api entity "+e.ID+" summary", e.Summary, 280); err != nil {
			return err
		}
		if strings.Contains(e.Summary, "\n") {
			return fmt.Errorf("api entity %s summary must be single-line original text", e.ID)
		}
	}
	for _, r := range p.Rules {
		if err := check("rule "+r.ID+" summary", r.Summary, 280); err != nil {
			return err
		}
		if err := check("rule "+r.ID+" title", r.Title, 120); err != nil {
			return err
		}
		if err := check("rule "+r.ID+" reviewer", r.Reviewer, 200); err != nil {
			return err
		}
		if err := check("rule "+r.ID+" docsPath", r.DocsPath, 300); err != nil {
			return err
		}
		if err := check("rule "+r.ID+" helpUri", r.HelpURI, 400); err != nil {
			return err
		}
		for _, pr := range r.Provenance {
			if err := check("rule "+r.ID+" provenance", pr, 400); err != nil {
				return err
			}
		}
		optNames := make([]string, 0, len(r.OptionSchemas))
		for name := range r.OptionSchemas {
			optNames = append(optNames, name)
		}
		sort.Strings(optNames)
		for _, name := range optNames {
			opt := r.OptionSchemas[name]
			if err := check("rule "+r.ID+" option description", opt.Description, 280); err != nil {
				return err
			}
			for _, allowed := range opt.Allowed {
				if err := check("rule "+r.ID+" option allowed value", allowed, 200); err != nil {
					return err
				}
			}
		}
	}
	for _, t := range p.Tiers {
		if strings.ContainsAny(t.ID, "\r\n") {
			return fmt.Errorf("tier id contains newline")
		}
	}
	// Deterministic traversal of provenance/citations: reject absurdly long
	// strings that likely indicate copied prose or payloads.
	for i := range p.ConfigSchemas {
		for _, pr := range p.ConfigSchemas[i].Provenance {
			if err := check("config schema provenance", pr, 400); err != nil {
				return err
			}
		}
		for j := range p.ConfigSchemas[i].Keys {
			k := p.ConfigSchemas[i].Keys[j]
			if err := check("config key description", k.Description, 280); err != nil {
				return err
			}
			for _, pr := range k.Provenance {
				if err := check("config key provenance", pr, 400); err != nil {
					return err
				}
			}
		}
	}
	checkProvenance := func(field string, list []string, max int) error {
		for _, pr := range list {
			if err := check(field, pr, max); err != nil {
				return err
			}
		}
		return nil
	}
	for _, ann := range p.API.AssetAnnotations {
		if err := check("asset annotation notes", ann.Notes, 280); err != nil {
			return err
		}
		if err := check("asset annotation reviewer", ann.Reviewer, 200); err != nil {
			return err
		}
		if err := checkProvenance("asset annotation provenance", ann.Provenance, 400); err != nil {
			return err
		}
	}
	for _, e := range p.API.Entities {
		for _, ann := range e.Annotations {
			if err := check("entity annotation notes", ann.Notes, 280); err != nil {
				return err
			}
			if err := check("entity annotation reviewer", ann.Reviewer, 200); err != nil {
				return err
			}
			if err := checkProvenance("entity annotation provenance", ann.Provenance, 400); err != nil {
				return err
			}
		}
	}
	for _, sc := range p.API.Schemas {
		if err := check("schema notes", sc.Notes, 280); err != nil {
			return err
		}
		if err := check("schema reviewer", sc.Reviewer, 200); err != nil {
			return err
		}
		if err := checkProvenance("schema provenance", sc.Provenance, 400); err != nil {
			return err
		}
		checkField := func(f SchemaField) error {
			if err := check("schema field notes", f.Notes, 280); err != nil {
				return err
			}
			if err := check("schema field name", f.Name, 200); err != nil {
				return err
			}
			if err := check("schema field reviewer", f.Reviewer, 200); err != nil {
				return err
			}
			for _, alias := range f.Aliases {
				if err := check("schema field alias", alias, 200); err != nil {
					return err
				}
			}
			return checkProvenance("schema field provenance", f.Provenance, 400)
		}
		for _, f := range sc.Fields {
			if err := checkField(f); err != nil {
				return err
			}
		}
		for _, f := range sc.Tuple {
			if err := checkField(f); err != nil {
				return err
			}
		}
		if sc.Items != nil {
			if err := checkField(*sc.Items); err != nil {
				return err
			}
		}
	}
	for _, en := range p.API.Enums {
		if err := check("enum notes", en.Notes, 280); err != nil {
			return err
		}
		if err := check("enum reviewer", en.Reviewer, 200); err != nil {
			return err
		}
		if err := checkProvenance("enum provenance", en.Provenance, 400); err != nil {
			return err
		}
		for _, v := range en.Values {
			if err := check("enum value", v.Value, 200); err != nil {
				return err
			}
			if err := check("enum value notes", v.Notes, 280); err != nil {
				return err
			}
		}
	}
	for _, sr := range p.API.SourceResolvers {
		if err := check("source resolver notes", sr.Notes, 280); err != nil {
			return err
		}
		if err := check("source resolver reviewer", sr.Reviewer, 200); err != nil {
			return err
		}
		if err := checkProvenance("source resolver provenance", sr.Provenance, 400); err != nil {
			return err
		}
	}
	for i := range p.ConfigSchemas {
		for _, s := range p.ConfigSchemas[i].Suggestions {
			if err := check("config suggestion notes", s.Notes, 280); err != nil {
				return err
			}
			if err := checkProvenance("config suggestion provenance", s.Provenance, 400); err != nil {
				return err
			}
		}
		for _, d := range p.ConfigSchemas[i].DerivedKeys {
			if err := check("config derived key explanation", d.Explanation, 280); err != nil {
				return err
			}
			if err := checkProvenance("config derived key provenance", d.Provenance, 400); err != nil {
				return err
			}
		}
		for _, a := range p.ConfigSchemas[i].Ambiguities {
			if err := check("config ambiguity note", a, 400); err != nil {
				return err
			}
		}
	}
	if p.HLSL.Uniforms.Contract != nil {
		if err := check("hlsl uniform contract notes", p.HLSL.Uniforms.Contract.Notes, 280); err != nil {
			return err
		}
	}
	if err := check("hlsl preprocessor notes", p.HLSL.Preprocessor.Notes, 280); err != nil {
		return err
	}
	for _, g := range p.Curation.Gaps {
		if err := check("curation gap summary", g.Summary, 400); err != nil {
			return err
		}
		if err := check("curation gap conservative behavior", g.ConservativeBehavior, 400); err != nil {
			return err
		}
		if err := checkProvenance("curation gap provenance", g.Provenance, 400); err != nil {
			return err
		}
	}
	for _, l := range p.Curation.UnannotatedCandidates {
		if err := check("unannotated candidate notes", l.Notes, 280); err != nil {
			return err
		}
	}
	for _, s := range p.Curation.StaleLeads {
		if err := check("stale lead reason", s.Reason, 280); err != nil {
			return err
		}
	}
	for _, n := range p.Curation.Notes {
		if err := check("curation note", n, 400); err != nil {
			return err
		}
	}
	// F17 callable contract/parameter and curation free-text/provenance scans.
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		if e.LifecycleInfo != nil {
			if err := check("lifecycle notes", e.LifecycleInfo.Notes, 280); err != nil {
				return err
			}
			if err := check("lifecycle replacement notes", e.LifecycleInfo.ReplacementNotes, 280); err != nil {
				return err
			}
			for _, item := range []struct {
				label string
				value string
			}{
				{"lifecycle deprecatedIn", e.LifecycleInfo.DeprecatedIn},
				{"lifecycle removedIn", e.LifecycleInfo.RemovedIn},
				{"lifecycle reviewer", e.LifecycleInfo.Reviewer},
			} {
				if err := check(item.label, item.value, 200); err != nil {
					return err
				}
			}
			if err := checkProvenance("lifecycle provenance", e.LifecycleInfo.Provenance, 400); err != nil {
				return err
			}
		}
		if e.Contract == nil {
			continue
		}
		checkParam := func(label string, param *CallableParameter) error {
			if param == nil {
				return nil
			}
			if err := check("contract "+label+" parameter notes", param.Notes, 280); err != nil {
				return err
			}
			if err := check("contract "+label+" parameter reviewer", param.Reviewer, 200); err != nil {
				return err
			}
			return checkProvenance("contract "+label+" parameter provenance", param.Provenance, 400)
		}
		checkSig := func(label string, sig *CallableSignature) error {
			if sig == nil {
				return nil
			}
			if err := check("contract "+label+" notes", sig.Notes, 280); err != nil {
				return err
			}
			if err := check("contract "+label+" reviewer", sig.Reviewer, 200); err != nil {
				return err
			}
			if err := checkProvenance("contract "+label+" provenance", sig.Provenance, 400); err != nil {
				return err
			}
			for _, list := range [][]CallableParameter{sig.Parameters, sig.PositionalRequired, sig.PositionalOptional, sig.KeywordRequired, sig.KeywordOptional} {
				for j := range list {
					if err := checkParam(label, &list[j]); err != nil {
						return err
					}
				}
			}
			for _, param := range []*CallableParameter{sig.RestPositional, sig.RestKeyword, sig.Block} {
				if err := checkParam(label, param); err != nil {
					return err
				}
			}
			return nil
		}
		if err := checkSig("contract", &e.Contract.CallableSignature); err != nil {
			return err
		}
		for j := range e.Contract.Overloads {
			if err := checkSig("overload", &e.Contract.Overloads[j]); err != nil {
				return err
			}
		}
		for j := range e.Contract.Variants {
			if err := checkSig("variant", &e.Contract.Variants[j]); err != nil {
				return err
			}
		}
	}
	for _, aj := range p.Curation.AbsenceJoins {
		if err := check("absence join rationale", aj.Rationale, 400); err != nil {
			return err
		}
		if err := checkProvenance("absence join provenance", aj.Provenance, 400); err != nil {
			return err
		}
	}
	for _, lc := range p.Curation.UnannotatedCandidates {
		if err := check("unannotated candidate notes", lc.Notes, 280); err != nil {
			return err
		}
		if err := checkProvenance("unannotated candidate provenance", lc.Provenance, 400); err != nil {
			return err
		}
	}
	for _, sl := range p.Curation.StaleLeads {
		if err := check("stale lead reason", sl.Reason, 280); err != nil {
			return err
		}
		if err := checkProvenance("stale lead provenance", sl.Provenance, 400); err != nil {
			return err
		}
	}
	if err := checkProvenance("hlsl profile provenance", p.HLSL.Provenance, 400); err != nil {
		return err
	}
	for _, group := range [][]FeatureStatus{p.HLSL.Stages, p.HLSL.Features, p.HLSL.Builtins, p.HLSL.Parity} {
		for _, status := range group {
			if err := check("hlsl feature provenance", status.Provenance, 400); err != nil {
				return err
			}
		}
	}
	if err := checkProvenance("hlsl entryPoint provenance", p.HLSL.EntryPointProvenance, 400); err != nil {
		return err
	}
	if err := checkProvenance("hlsl wrapper provenance", p.HLSL.WrapperProvenance, 400); err != nil {
		return err
	}
	if err := checkProvenance("hlsl textures provenance", p.HLSL.Textures.Provenance, 400); err != nil {
		return err
	}
	if err := checkProvenance("hlsl renderTargets provenance", p.HLSL.RenderTargets.Provenance, 400); err != nil {
		return err
	}
	if err := checkProvenance("hlsl preprocessor provenance", p.HLSL.Preprocessor.Provenance, 400); err != nil {
		return err
	}
	if p.HLSL.Uniforms.Contract != nil {
		if err := checkProvenance("hlsl uniform contract provenance", p.HLSL.Uniforms.Contract.Provenance, 400); err != nil {
			return err
		}
	}
	if err := check("hlsl toolchain provenance", p.HLSL.Toolchain.Provenance, 400); err != nil {
		return err
	}
	for _, field := range p.HLSL.Toolchain.UnknownFields {
		if err := check("hlsl toolchain unknown field", field, 120); err != nil {
			return err
		}
	}
	for _, mapping := range p.HLSL.RuleIDMappings {
		if err := checkProvenance("hlsl rule id mapping provenance", mapping.Provenance, 400); err != nil {
			return err
		}
	}
	if err := checkProvenance("curation provenance", p.Curation.Provenance, 400); err != nil {
		return err
	}
	for _, note := range p.Curation.Notes {
		if err := check("curation note", note, 400); err != nil {
			return err
		}
	}
	checkStrings := func(label string, list []string, max int) error {
		for _, s := range list {
			if err := check(label, s, max); err != nil {
				return err
			}
		}
		return nil
	}
	checkMap := func(label string, m map[string]string, max int) error {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if err := check(label+" key", k, max); err != nil {
				return err
			}
			if err := check(label+" value", m[k], max); err != nil {
				return err
			}
		}
		return nil
	}
	if err := check("asset registry reviewer", p.AssetRegistry.Reviewer, 200); err != nil {
		return err
	}
	if err := checkProvenance("asset registry provenance", p.AssetRegistry.Provenance, 400); err != nil {
		return err
	}
	if err := check("asset registry dataPolicy", p.AssetRegistry.DataPolicy, 280); err != nil {
		return err
	}
	for _, kind := range p.AssetRegistry.Kinds {
		for _, item := range []struct {
			label string
			value string
		}{
			{"asset kind", kind.Kind},
			{"asset kind status", kind.Status},
			{"asset kind reviewer", kind.Reviewer},
		} {
			if err := check(item.label, item.value, 200); err != nil {
				return err
			}
		}
		if err := checkProvenance("asset kind provenance", kind.Provenance, 400); err != nil {
			return err
		}
		if err := checkStrings("asset kind extension", kind.Extensions, 200); err != nil {
			return err
		}
		for _, suffix := range kind.Suffixes {
			for _, item := range []struct {
				label string
				value string
			}{
				{"asset suffix", suffix.Suffix},
				{"asset suffix status", suffix.Status},
				{"asset suffix reviewer", suffix.Reviewer},
			} {
				if err := check(item.label, item.value, 200); err != nil {
					return err
				}
			}
			if err := checkProvenance("asset suffix provenance", suffix.Provenance, 400); err != nil {
				return err
			}
		}
	}
	for _, cs := range p.ConfigSchemas {
		if err := check("config schema file", cs.File, 200); err != nil {
			return err
		}
		if err := check("config schema coverage", cs.Coverage, 120); err != nil {
			return err
		}
		if err := checkMap("config schema tier note", cs.TierNotes, 400); err != nil {
			return err
		}
		if err := check("config schema reviewer", cs.Reviewer, 200); err != nil {
			return err
		}
		for _, k := range cs.Keys {
			if err := check("config key name", k.Name, 200); err != nil {
				return err
			}
			if err := checkStrings("config key allowed value", k.Allowed, 200); err != nil {
				return err
			}
			if err := checkMap("config key tier note", k.TierNotes, 400); err != nil {
				return err
			}
			if err := checkMap("config key tier", k.Tier, 200); err != nil {
				return err
			}
		}
		for _, s := range cs.Suggestions {
			if err := check("config suggestion from", s.From, 200); err != nil {
				return err
			}
			if err := check("config suggestion to", s.To, 200); err != nil {
				return err
			}
			if err := check("config suggestion reviewer", s.Reviewer, 200); err != nil {
				return err
			}
		}
		for _, d := range cs.DerivedKeys {
			if err := check("config derived key name", d.Name, 200); err != nil {
				return err
			}
			if err := check("config derived key reviewer", d.Reviewer, 200); err != nil {
				return err
			}
		}
	}
	h := &p.HLSL
	for _, item := range []struct {
		label string
		value string
		max   int
	}{
		{"hlsl entryPoint", h.EntryPoint, 120},
		{"hlsl entryPointStatus", h.EntryPointStatus, 120},
		{"hlsl wrapperStatus", h.WrapperStatus, 120},
		{"hlsl reviewer", h.Reviewer, 200},
		{"hlsl fixedInterface output", h.FixedInterface.Output, 120},
		{"hlsl uniforms binding", h.Uniforms.Binding, 120},
		{"hlsl textures reservedSlot", h.Textures.ReservedSlot, 120},
		{"hlsl textures order", h.Textures.Order, 120},
		{"hlsl textures status", h.Textures.Status, 120},
		{"hlsl textures reviewer", h.Textures.Reviewer, 200},
		{"hlsl renderTargets primaryTexture", h.RenderTargets.PrimaryTexture, 280},
		{"hlsl renderTargets additionalTextures", h.RenderTargets.AdditionalTextures, 280},
		{"hlsl renderTargets overflowDiagnostic", h.RenderTargets.OverflowDiagnostic, 120},
		{"hlsl renderTargets resolution", h.RenderTargets.Resolution, 280},
		{"hlsl renderTargets status", h.RenderTargets.Status, 120},
		{"hlsl renderTargets reviewer", h.RenderTargets.Reviewer, 200},
		{"hlsl preprocessor includeResolution", h.Preprocessor.IncludeResolution, 280},
		{"hlsl preprocessor macroExpansion", h.Preprocessor.MacroExpansion, 280},
		{"hlsl preprocessor policyStatus", h.Preprocessor.PolicyStatus, 120},
		{"hlsl preprocessor systemIncludeRootsStatus", h.Preprocessor.SystemIncludeRootsStatus, 120},
		{"hlsl preprocessor reviewer", h.Preprocessor.Reviewer, 200},
		{"hlsl toolchain shadercrossVersion", h.Toolchain.ShadercrossVersion, 200},
		{"hlsl toolchain shadercrossStatus", h.Toolchain.ShadercrossStatus, 120},
		{"hlsl toolchain dxcVersion", h.Toolchain.DXCVersion, 200},
		{"hlsl toolchain dxcStatus", h.Toolchain.DXCStatus, 120},
		{"hlsl toolchain spirvCross", h.Toolchain.SPIRVCross, 200},
		{"hlsl toolchain spirvCrossStatus", h.Toolchain.SPIRVCrossStatus, 120},
		{"hlsl toolchain spirvCrossPkgconfigVersion", h.Toolchain.SPIRVCrossPkgconfigVersion, 200},
		{"hlsl toolchain verificationStatus", h.Toolchain.VerificationStatus, 120},
		{"hlsl toolchain reviewer", h.Toolchain.Reviewer, 200},
	} {
		if err := check(item.label, item.value, item.max); err != nil {
			return err
		}
	}
	if err := checkStrings("hlsl fixedInterface input", h.FixedInterface.Inputs, 120); err != nil {
		return err
	}
	for _, group := range [][]FeatureStatus{h.Stages, h.Features, h.Builtins, h.Parity} {
		for _, status := range group {
			if err := check("hlsl feature name", status.Name, 120); err != nil {
				return err
			}
			if err := check("hlsl feature status", status.Status, 120); err != nil {
				return err
			}
		}
	}
	if err := checkMap("hlsl uniform type", h.Uniforms.Types, 120); err != nil {
		return err
	}
	if h.Uniforms.Contract != nil {
		uc := h.Uniforms.Contract
		for _, item := range []struct {
			label string
			value string
			max   int
		}{
			{"hlsl uniform contract descriptorSchemaId", uc.DescriptorSchemaID, 200},
			{"hlsl uniform contract additionalKeys", uc.AdditionalKeys, 120},
			{"hlsl uniform contract cbufferBinding", uc.CBufferBinding, 120},
			{"hlsl uniform contract positionalMappingStatus", uc.PositionalMappingStatus, 120},
			{"hlsl uniform contract reviewer", uc.Reviewer, 200},
		} {
			if err := check(item.label, item.value, item.max); err != nil {
				return err
			}
		}
		if err := checkStrings("hlsl uniform contract required field", uc.RequiredFields, 120); err != nil {
			return err
		}
		if err := checkStrings("hlsl uniform contract excluded legacy field", uc.ExcludedLegacyFields, 120); err != nil {
			return err
		}
	}
	if err := checkStrings("hlsl preprocessor directive", h.Preprocessor.Directives, 120); err != nil {
		return err
	}
	if err := checkStrings("hlsl preprocessor system include root", h.Preprocessor.SystemIncludeRoots, 280); err != nil {
		return err
	}
	if err := checkMap("hlsl toolchain known hash", h.Toolchain.KnownHashes, 400); err != nil {
		return err
	}
	for _, mapping := range h.RuleIDMappings {
		if err := check("hlsl rule id mapping legacy", mapping.Legacy, 200); err != nil {
			return err
		}
		if err := check("hlsl rule id mapping canonical", mapping.Canonical, 200); err != nil {
			return err
		}
		if err := check("hlsl rule id mapping reviewer", mapping.Reviewer, 200); err != nil {
			return err
		}
	}
	if err := check("curation reviewer", p.Curation.Reviewer, 200); err != nil {
		return err
	}
	for _, g := range p.Curation.Gaps {
		if err := check("curation gap area", g.Area, 120); err != nil {
			return err
		}
		if err := checkStrings("curation gap consumer", g.Consumers, 200); err != nil {
			return err
		}
		if err := check("curation gap reviewer", g.Reviewer, 200); err != nil {
			return err
		}
	}
	for _, aj := range p.Curation.AbsenceJoins {
		for _, item := range []struct {
			label string
			value string
		}{
			{"curation absence join id", aj.ID},
			{"curation absence join candidateId", aj.CandidateID},
			{"curation absence join coreEntityId", aj.CoreEntityID},
			{"curation absence join kind", aj.Kind},
			{"curation absence join availability", aj.Availability},
			{"curation absence join reviewer", aj.Reviewer},
		} {
			if err := check(item.label, item.value, 200); err != nil {
				return err
			}
		}
	}
	for _, u := range p.Curation.UnannotatedCandidates {
		for _, item := range []struct {
			label string
			value string
		}{
			{"curation unannotated candidate entityId", u.EntityID},
			{"curation unannotated candidate target", u.Target},
			{"curation unannotated candidate assetKind", u.AssetKind},
			{"curation unannotated candidate status", u.Status},
			{"curation unannotated candidate reviewer", u.Reviewer},
		} {
			if err := check(item.label, item.value, 200); err != nil {
				return err
			}
		}
	}
	for _, sl := range p.Curation.StaleLeads {
		for _, item := range []struct {
			label string
			value string
		}{
			{"curation stale lead ref", sl.Ref},
			{"curation stale lead status", sl.Status},
			{"curation stale lead reviewer", sl.Reviewer},
		} {
			if err := check(item.label, item.value, 200); err != nil {
				return err
			}
		}
	}
	// Recursively scan every remaining string/default/map-key value in the
	// pack so new F17 fields cannot bypass the content boundary.
	var scanPackStrings func(reflect.Value, string) error
	scanPackStrings = func(v reflect.Value, path string) error {
		if !v.IsValid() {
			return nil
		}
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if v.IsNil() {
				return nil
			}
			return scanPackStrings(v.Elem(), path)
		case reflect.Struct:
			typ := v.Type()
			for i := 0; i < v.NumField(); i++ {
				field := typ.Field(i)
				if field.PkgPath != "" {
					continue
				}
				child := field.Name
				if path != "" {
					child = path + "." + field.Name
				}
				if err := scanPackStrings(v.Field(i), child); err != nil {
					return err
				}
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				if err := scanPackStrings(v.Index(i), fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		case reflect.Map:
			keys := v.MapKeys()
			sort.Slice(keys, func(i, j int) bool {
				return fmt.Sprint(keys[i].Interface()) < fmt.Sprint(keys[j].Interface())
			})
			for _, key := range keys {
				keyLabel := "pack content " + path + " key"
				if key.Kind() != reflect.String {
					if err := scanPackStrings(key, path+"[key]"); err != nil {
						return err
					}
				} else if err := check(keyLabel, key.String(), 400); err != nil {
					return err
				}
				child := path + "[" + fmt.Sprint(key.Interface()) + "]"
				if err := scanPackStrings(v.MapIndex(key), child); err != nil {
					return err
				}
			}
		case reflect.String:
			label := "pack content " + path
			if path == "Build.Provenance" {
				label = "build.provenance"
			}
			return check(label, v.String(), 400)
		}
		return nil
	}
	if err := scanPackStrings(reflect.ValueOf(p), ""); err != nil {
		return err
	}
	// Ensure deterministic sorted iteration for map-ish checks.
	var labels []string
	for area := range p.API.Coverage {
		labels = append(labels, area)
	}
	sort.Strings(labels)
	for _, area := range labels {
		switch v := p.API.Coverage[area].(type) {
		case string:
			if err := check("api coverage note", v, 400); err != nil {
				return err
			}
		case []string:
			if err := checkStrings("api coverage note", v, 400); err != nil {
				return err
			}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok {
					if err := check("api coverage note", s, 400); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
