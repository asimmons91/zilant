package metadata

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

// ComputeCoverage builds the deterministic versioned metadata coverage reports.
// It includes all F05/F14/F17 dimensions and never uses timestamps or host paths.
func ComputeCoverage(p Pack) []CoverageReport {
	// Existing summary dimensions are preserved additively.
	complete, partial := 0, 0
	keyCount, descriptionCount, rangeCount, sensitiveCount, tierNoteCount := 0, 0, 0, 0, 0
	configSuggestionCount, configDerivedCount, configAmbiguityCount := 0, 0, 0
	for _, cs := range p.ConfigSchemas {
		keyCount += len(cs.Keys)
		if cs.Coverage == "complete" {
			complete++
		} else {
			partial++
		}
		configSuggestionCount += len(cs.Suggestions)
		configDerivedCount += len(cs.DerivedKeys)
		configAmbiguityCount += len(cs.Ambiguities)
		tierNoteCount += len(cs.TierNotes)
		for _, k := range cs.Keys {
			if strings.TrimSpace(k.Description) != "" {
				descriptionCount++
			}
			if k.Range != nil {
				rangeCount++
			}
			if k.Sensitive {
				sensitiveCount++
			}
			tierNoteCount += len(k.TierNotes)
		}
	}
	assetKinds := map[string]bool{}
	extensionCount := 0
	suffixCount := 0
	assetStatusCounts := map[string]int{}
	for _, k := range p.AssetRegistry.Kinds {
		assetKinds[k.Kind] = true
		extensionCount += len(k.Extensions)
		assetStatusCounts[k.Status]++
		suffixCount += len(k.Suffixes)
		for _, s := range k.Suffixes {
			assetStatusCounts[s.Status]++
		}
	}
	uncertainTiers, definitiveTiers := 0, 0
	apiCapabilities := 0
	for _, t := range p.Tiers {
		if t.Kind == "api" {
			apiCapabilities++
		}
		for _, v := range t.Availability {
			switch v {
			case "uncertain":
				uncertainTiers++
			case "allowed", "denied":
				definitiveTiers++
			}
		}
	}

	contractCounts := map[string]int{}
	missingContractStatus := 0
	noContract := 0
	schemaKindCounts := map[string]int{}
	schemaFieldCount := 0
	additionalKeyCounts := map[string]int{}
	enumStatusCounts := map[string]int{}
	ranges := 0
	lifecycleCounts := map[string]int{}
	tieredEntities := 0
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		if len(e.Tier) > 0 {
			tieredEntities++
		}
		if e.LifecycleInfo != nil {
			lifecycleCounts[e.LifecycleInfo.Status]++
		}
		if e.Contract == nil {
			noContract++
		} else {
			status := e.Contract.Status
			if status == "" {
				missingContractStatus++
			} else {
				contractCounts[status]++
			}
		}
	}
	for _, sc := range p.API.Schemas {
		schemaKindCounts[sc.Kind]++
		n := len(sc.Fields) + len(sc.Tuple)
		if sc.Items != nil {
			n++
		}
		schemaFieldCount += n
		pol := sc.AdditionalKeys
		if pol == "" {
			pol = "unknown"
		}
		additionalKeyCounts[pol]++
		for _, f := range sc.Fields {
			if f.Range != nil {
				ranges++
			}
		}
		for _, f := range sc.Tuple {
			if f.Range != nil {
				ranges++
			}
		}
		if sc.Items != nil && sc.Items.Range != nil {
			ranges++
		}
	}
	for _, en := range p.API.Enums {
		enumStatusCounts[en.Status]++
	}
	normalized, annStats, _ := normalizeAssetAnnotationsDetailed(&p)
	annotationStatusCounts := map[string]int{}
	annotationKindCounts := map[string]int{}
	annotationDirectionCounts := map[string]int{}
	annotationResolverCounts := map[string]int{}
	annotationEntityCounts := map[string]int{}
	annotationAuthoritative, annotationInformational := 0, 0
	for _, ann := range normalized {
		annotationStatusCounts[ann.Status]++
		annotationKindCounts[ann.AssetKind]++
		annotationDirectionCounts[ann.Direction]++
		annotationResolverCounts[ann.Resolver]++
		annotationEntityCounts[ann.OwnerID]++
		if ann.Authoritative {
			annotationAuthoritative++
		} else {
			annotationInformational++
		}
	}
	legacyForms := annStats.LegacyForms
	ruleProviders := map[string]int{}
	lintKinds := map[string]int{}
	rulesWithOptions, rulesWithDocs, rulesWithProvenance := 0, 0, 0
	for _, r := range p.Rules {
		ruleProviders[r.Provider]++
		if r.Provider == "lint" {
			k := r.Kind
			if k == "" {
				k = "unspecified"
			}
			lintKinds[k]++
		}
		if len(r.OptionSchemas) > 0 {
			rulesWithOptions++
		}
		if r.DocsPath != "" {
			rulesWithDocs++
		}
		if len(r.Provenance) > 0 {
			rulesWithProvenance++
		}
	}
	gapCovered, gapDeferred := 0, 0
	for _, g := range p.Curation.Gaps {
		if g.Status == "covered" {
			gapCovered++
		} else {
			gapDeferred++
		}
	}

	apiCounts := map[string]int{
		"entities": len(p.API.Entities), "mappings": len(p.API.Mappings),
		"nativeOverlays": len(p.API.NativeOverlays), "assetAnnotations": len(p.API.AssetAnnotations),
		"gaps":           len(p.API.Gaps),
		"contractsExact": contractCounts["exact"], "contractsCurated": contractCounts["curated"],
		"contractsPartial": contractCounts["partial"], "contractsUnknown": contractCounts["unknown"],
		"contractsMissingStatus": missingContractStatus, "contractsMissing": noContract,
		"schemas": len(p.API.Schemas), "schemaFields": schemaFieldCount,
		"hashSchemas": schemaKindCounts["hash"], "tupleSchemas": schemaKindCounts["tuple"], "arraySchemas": schemaKindCounts["array"],
		"additionalKeysAllowed": additionalKeyCounts["allowed"], "additionalKeysForbidden": additionalKeyCounts["forbidden"],
		"additionalKeysUnknown": additionalKeyCounts["unknown"],
		"enums":                 len(p.API.Enums), "closedEnums": enumStatusCounts["closed"], "unknownEnums": enumStatusCounts["unknown"],
		"ranges": ranges, "sourceResolvers": len(p.API.SourceResolvers),
		"tieredEntities": tieredEntities, "deprecatedEntities": lifecycleCounts["deprecated"], "removedEntities": lifecycleCounts["removed"],
		"canonicalAssetAnnotations": len(normalized), "legacyAnnotationForms": legacyForms,
		"rawAnnotationForms": annStats.RawForms, "canonicalAnnotationForms": annStats.CanonicalRawForms,
	}
	assetCounts := map[string]int{
		"rules": len(p.AssetRegistry.Kinds), "kinds": len(assetKinds), "extensions": extensionCount,
		"suffixes": suffixCount, "confirmedExtensions": assetStatusCounts["confirmed"],
		"observedExtensions": assetStatusCounts["observed"], "unverifiedExtensions": assetStatusCounts["documented-unverified"],
		"annotations": len(normalized), "annotationAuthoritative": annotationAuthoritative,
		"annotationInformational": annotationInformational,
	}
	hlslCounts := map[string]int{
		"stages": len(p.HLSL.Stages), "features": len(p.HLSL.Features),
		"builtins": len(p.HLSL.Builtins), "parity": len(p.HLSL.Parity),
		"ruleIdMappings": len(p.HLSL.RuleIDMappings), "canonicalRules": ruleProviders["hlsl"],
		"preprocessorDirectives": len(p.HLSL.Preprocessor.Directives),
		"systemIncludeRoots":     len(p.HLSL.Preprocessor.SystemIncludeRoots),
		"uniformTypes":           len(p.HLSL.Uniforms.Types), "toolchainKnownHashes": len(p.HLSL.Toolchain.KnownHashes),
		"texturesMax": p.HLSL.Textures.AdditionalMax, "renderTargetsMax": p.HLSL.RenderTargets.MaxAdditional,
		"fixedInputs": len(p.HLSL.FixedInterface.Inputs),
	}
	rbsCounts := map[string]int{
		"coreProfileEntities": p.RBS.CoreProfile.Coverage.Total,
		"coreAvailable":       p.RBS.CoreProfile.Coverage.Available,
		"coreUncertain":       p.RBS.CoreProfile.Coverage.Uncertain,
		"coreAbsent":          p.RBS.CoreProfile.Coverage.Absent,
		"signaturePacks":      len(p.RBS.SignaturePacks),
		"signatureMethods":    rbsSignatureMethodCount(p.RBS.SignaturePacks),
		"joinOwners":          len(p.RBS.Joins.Owners),
		"joinRows":            len(p.RBS.Joins.Rows),
		"absenceJoins":        len(p.Curation.AbsenceJoins),
	}
	rulesCounts := map[string]int{
		"total": len(p.Rules), "lint": ruleProviders["lint"], "lintRules": lintKinds["rule"],
		"lintInfrastructure": lintKinds["infrastructure"], "syntax": ruleProviders["syntax"],
		"rbs": ruleProviders["rbs"], "types": ruleProviders["types"], "config": ruleProviders["config"],
		"asset": ruleProviders["asset"], "hlsl": ruleProviders["hlsl"],
		"withOptions": rulesWithOptions, "withDocsPath": rulesWithDocs, "withProvenance": rulesWithProvenance,
	}
	annotationsCounts := map[string]int{
		"total": len(normalized), "authoritative": annotationAuthoritative,
		"informational": annotationInformational, "rawForms": annStats.RawForms,
		"legacyForms": legacyForms, "canonicalForms": annStats.CanonicalRawForms,
		"unannotatedCandidates": len(p.Curation.UnannotatedCandidates), "staleLeads": len(p.Curation.StaleLeads),
	}
	for k, v := range annotationKindCounts {
		annotationsCounts["kind."+k] = v
	}
	for k, v := range annotationDirectionCounts {
		annotationsCounts["direction."+k] = v
	}
	for k, v := range annotationResolverCounts {
		annotationsCounts["resolver."+k] = v
	}
	for k, v := range annotationStatusCounts {
		annotationsCounts["status."+k] = v
	}
	for k, v := range annotationEntityCounts {
		annotationsCounts["entity."+k] = v
	}
	curationCounts := map[string]int{
		"gaps": len(p.Curation.Gaps), "gapsCovered": gapCovered, "gapsSilentDeferred": gapDeferred,
		"absenceJoins": len(p.Curation.AbsenceJoins), "unannotatedCandidates": len(p.Curation.UnannotatedCandidates),
		"staleLeads": len(p.Curation.StaleLeads), "ruleIdMappings": len(p.HLSL.RuleIDMappings),
		"sourceResolvers": len(p.API.SourceResolvers),
	}
	tierCounts := map[string]int{
		"capabilities": len(p.Tiers), "uncertainCells": uncertainTiers, "tierSignals": len(p.TierSignals),
		"apiCapabilities": apiCapabilities, "definitiveCells": definitiveTiers,
	}
	configCounts := map[string]int{
		"schemas": len(p.ConfigSchemas), "keys": keyCount, "complete": complete, "partial": partial,
		"descriptions": descriptionCount, "ranges": rangeCount, "suggestions": configSuggestionCount,
		"derivedKeys": configDerivedCount, "sensitiveKeys": sensitiveCount, "tierNotes": tierNoteCount,
		"ambiguities": configAmbiguityCount,
	}

	reports := []CoverageReport{
		{Area: "api", Counts: apiCounts, Notes: []string{"curated F05/F17 API contracts, schemas, annotations, and explicit gaps"}},
		{Area: "assets", Counts: assetCounts, Notes: []string{"extension/suffix registry and asset-role annotation coverage; data/files remain open-set"}},
		{Area: "assetAnnotations", Counts: annotationsCounts, Notes: []string{"canonical normalized annotations (legacy forms accepted and merged); advisory leads only"}},
		{Area: "configSchemas", Counts: configCounts},
		{Area: "curation", Counts: curationCounts, Notes: []string{"F16 gap resolution state and reviewed compatibility ledgers"}},
		{Area: "hlsl", Counts: hlslCounts},
		{Area: "language", Counts: map[string]int{"patchSeries": len(p.Language.PatchSeries), "grammarDeltas": len(p.Language.GrammarDeltas), "divergentSyntax": len(p.Language.DivergentSyntax), "unresolved": len(p.Language.Unresolved)}},
		{Area: "layout", Counts: map[string]int{"layouts": len(p.Layout.Layouts), "exclusions": len(p.Layout.BuiltinExclusions), "fileRoles": len(p.Layout.FileRoles)}, Notes: []string{"config placement verified by 2026-12-30 packaging spike"}},
		{Area: "rbs", Counts: rbsCounts, Notes: []string{"typed F14 core profile, embedded signature packs, and joins"}},
		{Area: "rules", Counts: rulesCounts, Notes: []string{"provider-prefixed rule registry metadata and fixed provider catalogs"}},
		{Area: "tiers", Counts: tierCounts},
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Area < reports[j].Area })
	return reports
}

func rbsSignatureMethodCount(packs []RBSSignaturePack) int {
	n := 0
	for _, p := range packs {
		n += p.Counts.Methods
	}
	return n
}

// MarshalCoverageSummary serializes the committed docs/metadata-coverage.json
// wrapper deterministically.
func MarshalCoverageSummary(p Pack) ([]byte, error) {
	type report struct {
		ProfileID      string           `json:"profileId"`
		ReleaseVersion string           `json:"releaseVersion"`
		MetadataSchema int              `json:"metadataSchemaVersion"`
		Coverage       []CoverageReport `json:"coverage"`
	}
	b, err := CanonicalJSON(report{
		ProfileID: p.ProfileID, ReleaseVersion: p.ReleaseVersion,
		MetadataSchema: p.MetadataSchemaVersion, Coverage: p.Coverage,
	}, true)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// VerifyCommittedOffline validates the committed canonical metadata pack,
// coverage report, and preserved legacy IDs/tokens without requiring an SDK.
func VerifyCommittedOffline(repoRoot string) error {
	packPath := "internal/metadata/packs/dragonruby-7.25.json"
	raw, err := readOfflineFile(repoRoot, packPath)
	if err != nil {
		return fmt.Errorf("F17 metadata pack: %w", err)
	}
	reg, err := LoadPacks([][]byte{raw})
	if err != nil {
		return fmt.Errorf("F17 metadata pack invalid: %w", err)
	}
	p, ok := reg.ProfileByID(ProfileID725)
	if !ok {
		return fmt.Errorf("F17 metadata pack missing profile %s", ProfileID725)
	}
	canonical, err := p.MarshalCanonical()
	if err != nil {
		return err
	}
	canonical = append(canonical, '\n')
	if string(canonical) != string(raw) {
		return fmt.Errorf("F17 metadata pack is not canonical/up-to-date: %s", packPath)
	}
	expectedCoverage := ComputeCoverage(*p)
	if !reflect.DeepEqual(p.Coverage, expectedCoverage) {
		return fmt.Errorf("F17 embedded coverage report is stale/out-of-date; regenerate the metadata pack")
	}
	if err := verifyAPICoverageOffline(*p); err != nil {
		return err
	}
	cov, err := MarshalCoverageSummary(*p)
	if err != nil {
		return err
	}
	committedCov, err := readOfflineFile(repoRoot, "docs/metadata-coverage.json")
	if err != nil {
		return fmt.Errorf("F17 metadata coverage: %w", err)
	}
	if string(cov) != string(committedCov) {
		return fmt.Errorf("F17 metadata coverage report is out of date: docs/metadata-coverage.json")
	}
	preserved, err := loadPreservedIDs(repoRoot)
	if err != nil {
		return err
	}
	if err := checkPreservedIDs(*p, preserved); err != nil {
		return err
	}
	if err := verifyDocsPathsOffline(repoRoot, *p); err != nil {
		return err
	}
	if err := verifyOverlaysOffline(repoRoot, *p); err != nil {
		return err
	}
	return nil
}

type preservedIDSet struct {
	ProfileIDs    []string            `json:"profileIds"`
	APIEntities   []string            `json:"apiEntities"`
	RuleIDs       []string            `json:"ruleIds"`
	ConfigSchemas []string            `json:"configSchemas"`
	ConfigKeys    map[string][]string `json:"configKeys"`
	AssetRules    []string            `json:"assetRules"`
	TierIDs       []string            `json:"tierIds"`
	HLSLStages    []string            `json:"hlslStages"`
	HLSLFeatures  []string            `json:"hlslFeatures"`
	HLSLBuiltins  []string            `json:"hlslBuiltins"`
	HLSLParity    []string            `json:"hlslParity"`
	APIDocRefs    []string            `json:"apiDocRefs"`
}

func loadPreservedIDs(repoRoot string) (preservedIDSet, error) {
	raw, err := readOfflineFile(repoRoot, "testdata/goldens/f17/preserved-ids.json")
	if err != nil {
		return preservedIDSet{}, fmt.Errorf("F17 preserved ID snapshot: %w", err)
	}
	var out preservedIDSet
	if err := DecodeStrict(raw, &out, false); err != nil {
		return preservedIDSet{}, fmt.Errorf("F17 preserved ID snapshot invalid: %w", err)
	}
	return out, nil
}

func checkPreservedIDs(p Pack, ids preservedIDSet) error {
	hasString := func(list []string, want string) bool {
		for _, s := range list {
			if s == want {
				return true
			}
		}
		return false
	}
	for _, want := range ids.ProfileIDs {
		if want != p.ProfileID {
			return fmt.Errorf("F17 preserved profile ID %q missing", want)
		}
	}
	entities := map[string]bool{}
	for _, e := range p.API.Entities {
		entities[e.ID] = true
	}
	for _, want := range ids.APIEntities {
		if !entities[want] {
			return fmt.Errorf("F17 preserved API entity ID %q missing", want)
		}
	}
	rules := map[string]bool{}
	for _, r := range p.Rules {
		rules[r.ID] = true
	}
	for _, want := range ids.RuleIDs {
		if !rules[want] {
			return fmt.Errorf("F17 preserved rule ID %q missing", want)
		}
	}
	configs := map[string]ConfigSchema{}
	for _, cs := range p.ConfigSchemas {
		configs[cs.ID] = cs
	}
	for _, sid := range ids.ConfigSchemas {
		if _, ok := configs[sid]; !ok {
			return fmt.Errorf("F17 preserved config schema ID %q missing", sid)
		}
	}
	for sid, keys := range ids.ConfigKeys {
		cs, ok := configs[sid]
		if !ok {
			return fmt.Errorf("F17 preserved config schema ID %q missing", sid)
		}
		for _, want := range keys {
			found := false
			for _, k := range cs.Keys {
				if k.Name == want {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("F17 preserved config key %q in %q missing", want, sid)
			}
		}
	}
	assets := map[string]bool{}
	for _, k := range p.AssetRegistry.Kinds {
		for _, ext := range k.Extensions {
			assets[k.Kind+":"+ext] = true
		}
	}
	for _, want := range ids.AssetRules {
		if !assets[want] {
			return fmt.Errorf("F17 preserved asset rule %q missing", want)
		}
	}
	tiers := map[string]bool{}
	for _, t := range p.Tiers {
		tiers[t.ID] = true
	}
	for _, want := range ids.TierIDs {
		if !tiers[want] {
			return fmt.Errorf("F17 preserved tier ID %q missing", want)
		}
	}
	featureNames := func(list []FeatureStatus) []string {
		out := make([]string, 0, len(list))
		for _, f := range list {
			out = append(out, f.Name)
		}
		return out
	}
	for _, check := range []struct {
		label string
		got   []string
		want  []string
	}{
		{"hlsl stage", featureNames(p.HLSL.Stages), ids.HLSLStages},
		{"hlsl feature", featureNames(p.HLSL.Features), ids.HLSLFeatures},
		{"hlsl builtin", featureNames(p.HLSL.Builtins), ids.HLSLBuiltins},
		{"hlsl parity", featureNames(p.HLSL.Parity), ids.HLSLParity},
	} {
		for _, name := range check.want {
			if !hasString(check.got, name) {
				return fmt.Errorf("F17 preserved %s %q missing", check.label, name)
			}
		}
	}
	refs := map[string]bool{}
	for _, m := range p.API.Mappings {
		refs[m.Ref] = true
	}
	for _, want := range ids.APIDocRefs {
		if !refs[want] {
			return fmt.Errorf("F17 preserved API docs mapping ref %q missing", want)
		}
	}
	return nil
}

func readOfflineFile(repoRoot, rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
}
