package metadata

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	contractIDRe        = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.:#-]*$`)
	suffixRe            = regexp.MustCompile(`^\.[a-z0-9]+(\.[a-z0-9]+)+$`)
	optionRuleProviders = map[string]bool{
		"lint": true, "syntax": true, "rbs": true, "types": true, "config": true, "asset": true, "hlsl": true,
	}
	ruleKinds        = map[string]bool{"": true, "rule": true, "infrastructure": true}
	ruleCapabilities = map[string]bool{
		"ast": true, "comments": true, "project-symbols": true, "load-graph": true, "rbs-types": true, "metadata-profile": true,
	}
	fixSafeties           = map[string]bool{"": true, "none": true, "safe": true, "unsafe": true}
	schemaKinds           = map[string]bool{"hash": true, "tuple": true, "array": true}
	additionalKeyPolicies = map[string]bool{"allowed": true, "forbidden": true, "unknown": true}
	enumStatuses          = map[string]bool{"closed": true, "unknown": true}
	enumValueKinds        = map[string]bool{"symbol": true, "string": true, "int": true, "bool": true}
	assetKindValues       = map[string]bool{
		"sprite": true, "audio": true, "font": true, "shader": true,
		"data-file": true, "any-file": true, "directory": true,
	}
	assetDirections = map[string]bool{
		"input": true, "output": true, "both": true,
		"input-directory": true, "output-directory": true,
	}
	assetResolvers = map[string]bool{
		"loader": true, "file-read": true, "file-write": true,
		"shader-loader": true, "shader-source": true, "ruby-source": true,
	}
	assetValuePolicies = map[string]bool{"static-literal": true, "dynamic": true}
	annotationStatuses = map[string]bool{
		"confirmed": true, "curated": true, "partial": true, "unverified": true,
	}
	assetCapabilities = map[string]bool{
		"classification": true, "completion": true, "formatting": true,
	}
	lifecycleStatuses    = map[string]bool{"deprecated": true, "removed": true}
	sourceResolverValues = map[string]bool{"ruby-source": true, "shader-source": true}
	sourceResolverBases  = map[string]bool{"game-root": true, "containing-file": true}
	curationGapStatuses  = map[string]bool{"covered": true, "silent-deferred": true}
	configStatusValues   = map[string]bool{
		"": true, "confirmed-template": true, "code-sample-confirmed": true,
		"documented-only-verification-needed": true, "derived-internal-excluded": true,
	}
)

type legacyAnnotationRole struct {
	EntityID  string
	Target    string
	AssetKind string
	Direction string
	Resolver  string
}

var legacyAnnotationBaseline = map[legacyAnnotationRole]bool{
	{"DR.read_file", "param.path", "any-file", "input", "file-read"}:         true,
	{"DR.write_file", "param.path", "any-file", "output", "file-write"}:      true,
	{"GTK::Outputs#sprites", "element.path", "sprite", "input", "loader"}:    true,
	{"GTK::Outputs#shader", "hash.path", "shader", "input", "shader-loader"}: true,
}

func isLegacyAnnotationBaseline(entityID, target, kind, direction, resolver string) bool {
	role := legacyAnnotationRole{
		EntityID: entityID, Target: target, AssetKind: kind,
		Direction: direction, Resolver: resolver,
	}
	return legacyAnnotationBaseline[role]
}

func validAssetKind(kind string, assets AssetRegistry) bool {
	if !assetKindValues[kind] {
		return false
	}
	for _, k := range assets.Kinds {
		if k.Kind == kind {
			return true
		}
	}
	return true
}

func validateAssetAnnotation(ownerID string, ann AssetAnnotation, assets AssetRegistry, p *Pack, requireEntityID bool) error {
	if strings.TrimSpace(ann.Target) == "" || strings.TrimSpace(ann.AssetKind) == "" ||
		strings.TrimSpace(ann.Direction) == "" || strings.TrimSpace(ann.Resolver) == "" {
		return fmt.Errorf("asset annotation %q missing target/assetKind/direction/resolver", ownerID)
	}
	if requireEntityID {
		if strings.TrimSpace(ann.EntityID) == "" {
			return fmt.Errorf("asset annotation %q missing entityId", ownerID)
		}
		if ann.EntityID != ownerID {
			return fmt.Errorf("asset annotation entityId %q does not match owner %q", ann.EntityID, ownerID)
		}
	} else if ann.EntityID != "" && ann.EntityID != ownerID {
		return fmt.Errorf("entity annotation on %q has mismatched entityId %q", ownerID, ann.EntityID)
	}
	if !validAssetKind(ann.AssetKind, assets) {
		return fmt.Errorf("asset annotation %q references unknown assetKind %q", ownerID, ann.AssetKind)
	}
	if !assetDirections[ann.Direction] {
		return fmt.Errorf("asset annotation %q invalid direction %q", ownerID, ann.Direction)
	}
	if !assetResolvers[ann.Resolver] {
		return fmt.Errorf("asset annotation %q invalid resolver %q", ownerID, ann.Resolver)
	}
	if ann.ValuePolicy != "" && !assetValuePolicies[ann.ValuePolicy] {
		return fmt.Errorf("asset annotation %q invalid valuePolicy %q", ownerID, ann.ValuePolicy)
	}
	legacyBaseline := isLegacyAnnotationBaseline(ownerID, ann.Target, ann.AssetKind, ann.Direction, ann.Resolver)
	status := ann.Status
	switch status {
	case "":
		if requireEntityID || !legacyBaseline {
			return fmt.Errorf("asset annotation %q new annotations require explicit canonical status", ownerID)
		}
	case "authoritative":
		if !legacyBaseline || !requireEntityID {
			return fmt.Errorf("asset annotation %q legacy authoritative status is only valid for top-level compatibility rows", ownerID)
		}
	default:
		if !annotationStatuses[status] {
			return fmt.Errorf("asset annotation %q invalid status %q", ownerID, status)
		}
	}
	if ann.Confidence != "" && !annotationStatuses[ann.Confidence] {
		return fmt.Errorf("asset annotation %q invalid confidence %q", ownerID, ann.Confidence)
	}
	if ann.ProfileID != "" && ann.ProfileID != p.ProfileID {
		return fmt.Errorf("asset annotation %q profileId %q does not match profile %q", ownerID, ann.ProfileID, p.ProfileID)
	}
	if ann.Version != "" && ann.Version != p.ReleaseVersion {
		return fmt.Errorf("asset annotation %q version %q does not match release %q", ownerID, ann.Version, p.ReleaseVersion)
	}
	isCanonicalNew := annotationStatuses[status]
	if isCanonicalNew {
		if strings.TrimSpace(ann.ID) == "" || !contractIDRe.MatchString(ann.ID) {
			return fmt.Errorf("asset annotation %q missing/invalid canonical id", ownerID)
		}
		if strings.TrimSpace(ann.FieldID) == "" {
			return fmt.Errorf("asset annotation %q missing fieldId", ownerID)
		}
		if ann.ValuePolicy == "" || ann.Confidence == "" || ann.ProfileID == "" || ann.Version == "" {
			return fmt.Errorf("asset annotation %q missing required valuePolicy/confidence/profile/version", ownerID)
		}
		if len(ann.Provenance) == 0 || strings.TrimSpace(ann.Reviewer) == "" || strings.TrimSpace(ann.Notes) == "" {
			return fmt.Errorf("asset annotation %q missing provenance/reviewer/notes", ownerID)
		}
		for _, pr := range ann.Provenance {
			if strings.TrimSpace(pr) == "" {
				return fmt.Errorf("asset annotation %q has empty provenance", ownerID)
			}
		}
	} else {
		if len(ann.Provenance) == 0 && requireEntityID {
			return fmt.Errorf("asset annotation %q missing provenance", ownerID)
		}
		if strings.TrimSpace(ann.Reviewer) == "" && requireEntityID {
			return fmt.Errorf("asset annotation %q missing reviewer", ownerID)
		}
	}
	if len(ann.Provenance) > 0 {
		for _, pr := range ann.Provenance {
			if strings.TrimSpace(pr) == "" {
				return fmt.Errorf("asset annotation %q has empty provenance", ownerID)
			}
		}
	}
	return nil
}

func validateCallableParameter(entityID string, param CallableParameter, p *Pack, allowLegacyRole bool) error {
	target := "param." + param.Name
	if param.Name == "" {
		target = "param." + param.ID
	}
	return validateCallableParameterAt(entityID, param, p, allowLegacyRole, target)
}

func validateCallableParameterAt(entityID string, param CallableParameter, p *Pack, allowLegacyRole bool, target string) error {
	if strings.TrimSpace(param.Name) == "" && strings.TrimSpace(param.ID) == "" {
		return fmt.Errorf("API entity %q contract parameter missing name/id", entityID)
	}
	if param.ID != "" && !contractIDRe.MatchString(param.ID) {
		return fmt.Errorf("API entity %q contract parameter invalid id %q", entityID, param.ID)
	}
	if len(param.Provenance) > 0 {
		for _, pr := range param.Provenance {
			if strings.TrimSpace(pr) == "" {
				return fmt.Errorf("API entity %q contract parameter has empty provenance", entityID)
			}
		}
	}
	if strings.TrimSpace(param.Type) != "" && (len(param.Type) > 80 || strings.ContainsAny(param.Type, "\r\n`")) {
		return fmt.Errorf("API entity %q contract parameter invalid type %q", entityID, param.Type)
	}
	hasAssetRole := param.AssetKind != "" || param.Direction != "" || param.Resolver != "" ||
		param.ValuePolicy != "" || param.SymbolsAllowed != nil || param.ProfileID != "" || param.Version != ""
	legacyEmbedded := false
	if hasAssetRole {
		if param.Status != "" && param.Status != "authoritative" && !annotationStatuses[param.Status] {
			return fmt.Errorf("API entity %q contract parameter invalid status %q", entityID, param.Status)
		}
		if param.Confidence != "" && !annotationStatuses[param.Confidence] {
			return fmt.Errorf("API entity %q contract parameter invalid confidence %q", entityID, param.Confidence)
		}
		legacyBaseline := isLegacyAnnotationBaseline(entityID, target, param.AssetKind, param.Direction, param.Resolver)
		if param.AssetKind != "" && !validAssetKind(param.AssetKind, AssetRegistry{}) {
			return fmt.Errorf("API entity %q contract parameter invalid assetKind %q", entityID, param.AssetKind)
		}
		if param.Direction != "" && !assetDirections[param.Direction] {
			return fmt.Errorf("API entity %q contract parameter invalid direction %q", entityID, param.Direction)
		}
		if param.Resolver != "" && !assetResolvers[param.Resolver] {
			return fmt.Errorf("API entity %q contract parameter invalid resolver %q", entityID, param.Resolver)
		}
		if param.ValuePolicy != "" && !assetValuePolicies[param.ValuePolicy] {
			return fmt.Errorf("API entity %q contract parameter invalid valuePolicy %q", entityID, param.ValuePolicy)
		}
		if param.ProfileID != "" && param.ProfileID != p.ProfileID {
			return fmt.Errorf("API entity %q contract parameter profile mismatch", entityID)
		}
		if param.Version != "" && param.Version != p.ReleaseVersion {
			return fmt.Errorf("API entity %q contract parameter version mismatch", entityID)
		}
		if param.Status == "" || param.Status == "authoritative" {
			if !allowLegacyRole || !legacyBaseline {
				return fmt.Errorf("API entity %q new embedded asset annotations require canonical status", entityID)
			}
			legacyEmbedded = true
		} else {
			if strings.TrimSpace(param.ID) == "" || strings.TrimSpace(param.ValuePolicy) == "" || strings.TrimSpace(param.ProfileID) == "" ||
				strings.TrimSpace(param.Version) == "" || strings.TrimSpace(param.Confidence) == "" ||
				len(param.Provenance) == 0 || strings.TrimSpace(param.Reviewer) == "" || strings.TrimSpace(param.Notes) == "" {
				return fmt.Errorf("API entity %q embedded asset annotation missing required canonical fields", entityID)
			}
		}
	} else {
		if param.Status != "" && !contractStatuses[param.Status] {
			return fmt.Errorf("API entity %q contract parameter invalid status %q", entityID, param.Status)
		}
		if param.Confidence != "" && !contractStatuses[param.Confidence] {
			return fmt.Errorf("API entity %q contract parameter invalid confidence %q", entityID, param.Confidence)
		}
	}
	if !legacyEmbedded {
		if param.Status == "" || param.Confidence == "" {
			return fmt.Errorf("API entity %q contract parameter requires status/confidence", entityID)
		}
	}
	return nil
}

func validateCallableSignature(entityID string, sig *CallableSignature, p *Pack, allowLegacyRole bool, targetPrefix string) error {
	if sig == nil {
		return nil
	}
	if sig.Status != "" && !contractStatuses[sig.Status] {
		return fmt.Errorf("API entity %q contract invalid status %q", entityID, sig.Status)
	}
	if sig.Confidence != "" && !contractStatuses[sig.Confidence] {
		return fmt.Errorf("API entity %q contract invalid confidence %q", entityID, sig.Confidence)
	}
	if sig.Arity != nil {
		if err := validateArity(entityID, sig.Arity); err != nil {
			return err
		}
	}
	checkParams := func(label, slot string, params []CallableParameter) error {
		seenName := map[string]bool{}
		seenID := map[string]bool{}
		for i, param := range params {
			target := callableParamTarget(targetPrefix, slot, i, param)
			if err := validateCallableParameterAt(entityID, param, p, allowLegacyRole, target); err != nil {
				return err
			}
			if param.Name != "" {
				if seenName[param.Name] {
					return fmt.Errorf("API entity %q contract %s duplicate parameter %q", entityID, label, param.Name)
				}
				seenName[param.Name] = true
			}
			if param.ID != "" {
				if seenID[param.ID] {
					return fmt.Errorf("API entity %q contract duplicate parameter id %q", entityID, param.ID)
				}
				seenID[param.ID] = true
			}
		}
		return nil
	}
	for _, set := range []struct {
		label  string
		slot   string
		params []CallableParameter
	}{
		{"parameters", "param", sig.Parameters},
		{"positionalRequired", "param", sig.PositionalRequired},
		{"positionalOptional", "param", sig.PositionalOptional},
		{"keywordRequired", "keyword", sig.KeywordRequired},
		{"keywordOptional", "keyword", sig.KeywordOptional},
	} {
		if err := checkParams(set.label, set.slot, set.params); err != nil {
			return err
		}
	}
	for _, single := range []struct {
		label string
		slot  string
		ptr   *CallableParameter
	}{
		{"restPositional", "rest-positional", sig.RestPositional},
		{"restKeyword", "keyword-rest", sig.RestKeyword},
		{"block", "block", sig.Block},
	} {
		if single.ptr != nil {
			target := callableParamTarget(targetPrefix, single.slot, 0, *single.ptr)
			if err := validateCallableParameterAt(entityID, *single.ptr, p, allowLegacyRole, target); err != nil {
				return err
			}
		}
	}
	if sig.Arity != nil && (len(sig.PositionalRequired) > 0 || len(sig.PositionalOptional) > 0 || sig.RestPositional != nil) {
		min := len(sig.PositionalRequired)
		if sig.Arity.Min == nil || *sig.Arity.Min != min {
			return fmt.Errorf("API entity %q contract arity min inconsistent with positional required parameters", entityID)
		}
		if sig.RestPositional != nil {
			if sig.Arity.Max != nil {
				return fmt.Errorf("API entity %q contract arity with rest positional must be unbounded", entityID)
			}
		} else {
			max := min + len(sig.PositionalOptional)
			if sig.Arity.Max == nil || *sig.Arity.Max != max {
				return fmt.Errorf("API entity %q contract arity max inconsistent with positional parameters", entityID)
			}
		}
	}
	for _, pr := range sig.Provenance {
		if strings.TrimSpace(pr) == "" {
			return fmt.Errorf("API entity %q contract has empty provenance", entityID)
		}
	}
	return nil
}

func validateArity(entityID string, arity *AritySpec) error {
	if arity == nil {
		return nil
	}
	minOK := arity.Min != nil
	maxOK := arity.Max != nil
	if minOK && *arity.Min < 0 {
		return fmt.Errorf("API entity %q invalid arity range", entityID)
	}
	if maxOK && *arity.Max < 0 {
		return fmt.Errorf("API entity %q invalid arity range", entityID)
	}
	if minOK && maxOK && *arity.Min > *arity.Max {
		return fmt.Errorf("API entity %q invalid arity range", entityID)
	}
	return nil
}

func validateCallableContract(entityID string, c *CallableContract, p *Pack) error {
	if c == nil {
		return nil
	}
	if c.ID != "" && !contractIDRe.MatchString(c.ID) {
		return fmt.Errorf("API entity %q contract invalid id %q", entityID, c.ID)
	}
	if err := validateCallableSignature(entityID, &c.CallableSignature, p, true, ""); err != nil {
		return err
	}
	for i := range c.Overloads {
		if err := validateCallableSignature(entityID, &c.Overloads[i], p, false, fmt.Sprintf("overload[%d].", i)); err != nil {
			return fmt.Errorf("API entity %q contract overload %d: %w", entityID, i, err)
		}
	}
	for i := range c.Variants {
		if err := validateCallableSignature(entityID, &c.Variants[i], p, false, fmt.Sprintf("variant[%d].", i)); err != nil {
			return fmt.Errorf("API entity %q contract variant %d: %w", entityID, i, err)
		}
	}
	if c.Status == "exact" || c.Status == "curated" {
		if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Confidence) == "" || len(c.Provenance) == 0 || strings.TrimSpace(c.Reviewer) == "" {
			return fmt.Errorf("API entity %q authoritative contract requires id/confidence/provenance/reviewer", entityID)
		}
		if c.Arity == nil && len(c.PositionalRequired) == 0 && len(c.PositionalOptional) == 0 &&
			c.RestPositional == nil && len(c.KeywordRequired) == 0 && len(c.KeywordOptional) == 0 &&
			c.RestKeyword == nil && c.Block == nil && len(c.Parameters) == 0 {
			return fmt.Errorf("API entity %q authoritative contract requires callable shape", entityID)
		}
	}
	return nil
}

func validateSchemaField(field SchemaField, p *Pack, schemaID string) error {
	if strings.TrimSpace(field.ID) == "" || !contractIDRe.MatchString(field.ID) {
		return fmt.Errorf("schema %q field invalid id %q", schemaID, field.ID)
	}
	if strings.TrimSpace(field.Type) == "" || len(field.Type) > 80 || strings.ContainsAny(field.Type, "\r\n`") {
		return fmt.Errorf("schema %q field %q invalid type %q", schemaID, field.ID, field.Type)
	}
	hasAssetRole := field.AssetKind != "" || field.Direction != "" || field.Resolver != "" ||
		field.ValuePolicy != "" || field.SymbolsAllowed != nil
	if hasAssetRole {
		if !annotationStatuses[field.Status] {
			return fmt.Errorf("schema %q field %q embedded asset role requires canonical annotation status", schemaID, field.ID)
		}
		if field.ValuePolicy == "" || field.ProfileID == "" || field.Version == "" || field.Confidence == "" ||
			len(field.Provenance) == 0 || strings.TrimSpace(field.Reviewer) == "" || strings.TrimSpace(field.Notes) == "" {
			return fmt.Errorf("schema %q field %q embedded asset role missing required canonical fields", schemaID, field.ID)
		}
	} else {
		if !contractStatuses[field.Status] {
			return fmt.Errorf("schema %q field %q invalid/missing status %q", schemaID, field.ID, field.Status)
		}
		if !contractStatuses[field.Confidence] {
			return fmt.Errorf("schema %q field %q invalid/missing confidence %q", schemaID, field.ID, field.Confidence)
		}
	}
	if field.Range != nil {
		if field.Range.Minimum != nil && field.Range.Maximum != nil && *field.Range.Minimum > *field.Range.Maximum {
			return fmt.Errorf("schema %q field %q invalid range", schemaID, field.ID)
		}
	}
	if field.ValuePolicy != "" && !assetValuePolicies[field.ValuePolicy] {
		return fmt.Errorf("schema %q field %q invalid valuePolicy %q", schemaID, field.ID, field.ValuePolicy)
	}
	if field.AssetKind != "" && !assetKindValues[field.AssetKind] {
		return fmt.Errorf("schema %q field %q invalid assetKind %q", schemaID, field.ID, field.AssetKind)
	}
	if field.Direction != "" && !assetDirections[field.Direction] {
		return fmt.Errorf("schema %q field %q invalid direction %q", schemaID, field.ID, field.Direction)
	}
	if field.Resolver != "" && !assetResolvers[field.Resolver] {
		return fmt.Errorf("schema %q field %q invalid resolver %q", schemaID, field.ID, field.Resolver)
	}
	if field.ProfileID != "" && field.ProfileID != p.ProfileID {
		return fmt.Errorf("schema %q field %q profile mismatch", schemaID, field.ID)
	}
	if field.Version != "" && field.Version != p.ReleaseVersion {
		return fmt.Errorf("schema %q field %q version mismatch", schemaID, field.ID)
	}
	for _, alias := range field.Aliases {
		if strings.TrimSpace(alias) == "" {
			return fmt.Errorf("schema %q field %q empty alias", schemaID, field.ID)
		}
	}
	for _, pr := range field.Provenance {
		if strings.TrimSpace(pr) == "" {
			return fmt.Errorf("schema %q field %q empty provenance", schemaID, field.ID)
		}
	}
	return nil
}

func validateAPIExtensions(a *APICatalog, p *Pack) error {
	assets := p.AssetRegistry
	entityIDs := map[string]bool{}
	entityByID := map[string]*APIEntity{}
	for i := range a.Entities {
		e := &a.Entities[i]
		entityIDs[e.ID] = true
		entityByID[e.ID] = e
		if e.LifecycleInfo != nil {
			li := e.LifecycleInfo
			if !lifecycleStatuses[li.Status] {
				return fmt.Errorf("API entity %q invalid lifecycle status %q", e.ID, li.Status)
			}
			if li.ProfileID != p.ProfileID || li.ReleaseVersion != p.ReleaseVersion {
				return fmt.Errorf("API entity %q lifecycle profile/version does not match pack", e.ID)
			}
			if len(li.Provenance) == 0 || strings.TrimSpace(li.Reviewer) == "" {
				return fmt.Errorf("API entity %q lifecycle missing provenance/reviewer", e.ID)
			}
			for _, pr := range li.Provenance {
				if strings.TrimSpace(pr) == "" {
					return fmt.Errorf("API entity %q lifecycle empty provenance", e.ID)
				}
			}
			if li.Replacement != "" && !entityIDs[li.Replacement] {
				// replacement may point forward; checked in a second pass below.
			}
			if li.Replacement == e.ID {
				return fmt.Errorf("API entity %q lifecycle replacement references itself", e.ID)
			}
			if li.RemovedIn != "" && strings.TrimSpace(li.RemovedIn) == "" {
				return fmt.Errorf("API entity %q invalid removedIn", e.ID)
			}
		}
	}
	// Forward lifecycle replacement validation after all entity IDs are known.
	for _, e := range a.Entities {
		if e.LifecycleInfo != nil && e.LifecycleInfo.Replacement != "" && !entityIDs[e.LifecycleInfo.Replacement] {
			return fmt.Errorf("API entity %q lifecycle dangling replacement %q", e.ID, e.LifecycleInfo.Replacement)
		}
	}

	// Contract/annotation ids and source resolver/schema/enum cross-references.
	contractIDs := map[string]bool{}
	annotationIDs := map[string]bool{}
	fieldIDs := map[string]bool{}
	enumIDs := map[string]bool{}
	registerParamIDs := func(sig *CallableSignature) error {
		if sig == nil {
			return nil
		}
		for _, list := range [][]CallableParameter{sig.Parameters, sig.PositionalRequired, sig.PositionalOptional, sig.KeywordRequired, sig.KeywordOptional} {
			for _, p := range list {
				if p.ID != "" {
					if fieldIDs[p.ID] {
						return fmt.Errorf("duplicate field/parameter id %q", p.ID)
					}
					fieldIDs[p.ID] = true
				}
			}
		}
		for _, p := range []*CallableParameter{sig.RestPositional, sig.RestKeyword, sig.Block} {
			if p != nil && p.ID != "" {
				if fieldIDs[p.ID] {
					return fmt.Errorf("duplicate field/parameter id %q", p.ID)
				}
				fieldIDs[p.ID] = true
			}
		}
		return nil
	}
	for _, e := range a.Entities {
		if e.Contract != nil {
			effectiveID := e.Contract.ID
			if effectiveID == "" {
				effectiveID = canonicalContractID(e.ID)
			}
			if contractIDs[effectiveID] {
				return fmt.Errorf("duplicate contract id %q", effectiveID)
			}
			contractIDs[effectiveID] = true
		}
		if e.Contract != nil {
			if err := registerParamIDs(&e.Contract.CallableSignature); err != nil {
				return err
			}
			for i := range e.Contract.Overloads {
				if err := registerParamIDs(&e.Contract.Overloads[i]); err != nil {
					return err
				}
			}
			for i := range e.Contract.Variants {
				if err := registerParamIDs(&e.Contract.Variants[i]); err != nil {
					return err
				}
			}
		}
		for _, ann := range e.Annotations {
			if ann.ID != "" {
				if annotationIDs[ann.ID] {
					return fmt.Errorf("duplicate asset annotation id %q", ann.ID)
				}
				annotationIDs[ann.ID] = true
			}
		}
	}
	for _, ann := range a.AssetAnnotations {
		if ann.ID != "" {
			if annotationIDs[ann.ID] {
				return fmt.Errorf("duplicate asset annotation id %q", ann.ID)
			}
			annotationIDs[ann.ID] = true
		}
		if ann.ContractID != "" && !contractIDs[ann.ContractID] {
			return fmt.Errorf("asset annotation %q references dangling contract %q", ann.ID, ann.ContractID)
		}
	}
	// Enums.
	for _, en := range a.Enums {
		if !contractIDRe.MatchString(en.ID) {
			return fmt.Errorf("invalid enum id %q", en.ID)
		}
		if enumIDs[en.ID] {
			return fmt.Errorf("duplicate enum id %q", en.ID)
		}
		enumIDs[en.ID] = true
		if !enumValueKinds[en.Kind] || !enumStatuses[en.Status] {
			return fmt.Errorf("enum %q invalid kind/status", en.ID)
		}
		if en.Status == "closed" && len(en.Values) == 0 {
			return fmt.Errorf("enum %q closed without values", en.ID)
		}
		if len(en.Provenance) == 0 || strings.TrimSpace(en.Reviewer) == "" {
			return fmt.Errorf("enum %q missing provenance/reviewer", en.ID)
		}
		seenVal := map[string]bool{}
		for _, v := range en.Values {
			if strings.TrimSpace(v.Value) == "" && en.Kind != "string" {
				return fmt.Errorf("enum %q has empty value", en.ID)
			}
			if v.Kind != "" && !enumValueKinds[v.Kind] {
				return fmt.Errorf("enum %q value invalid kind %q", en.ID, v.Kind)
			}
			if seenVal[v.Value] {
				return fmt.Errorf("enum %q duplicate value %q", en.ID, v.Value)
			}
			seenVal[v.Value] = true
		}
	}
	// Schemas.
	schemaIDs := map[string]bool{}
	schemaOwnerExists := map[string]bool{}
	for _, sc := range a.Schemas {
		if !contractIDRe.MatchString(sc.ID) {
			return fmt.Errorf("invalid schema id %q", sc.ID)
		}
		if schemaIDs[sc.ID] {
			return fmt.Errorf("duplicate schema id %q", sc.ID)
		}
		schemaIDs[sc.ID] = true
		if !schemaKinds[sc.Kind] {
			return fmt.Errorf("schema %q invalid kind %q", sc.ID, sc.Kind)
		}
		if !entityIDs[sc.OwnerID] {
			return fmt.Errorf("schema %q references dangling owner %q", sc.ID, sc.OwnerID)
		}
		schemaOwnerExists[sc.OwnerID] = true
		if sc.ContractID != "" && !contractIDs[sc.ContractID] {
			return fmt.Errorf("schema %q references dangling contract %q", sc.ID, sc.ContractID)
		}
		if !contractStatuses[sc.Status] {
			return fmt.Errorf("schema %q invalid status %q", sc.ID, sc.Status)
		}
		if !contractStatuses[sc.Confidence] {
			return fmt.Errorf("schema %q invalid/missing confidence %q", sc.ID, sc.Confidence)
		}
		if sc.AdditionalKeys != "" && !additionalKeyPolicies[sc.AdditionalKeys] {
			return fmt.Errorf("schema %q invalid additionalKeys %q", sc.ID, sc.AdditionalKeys)
		}
		if len(sc.Provenance) == 0 || strings.TrimSpace(sc.Reviewer) == "" {
			return fmt.Errorf("schema %q missing provenance/reviewer", sc.ID)
		}
		if (sc.Status == "exact" || sc.Status == "curated") && (len(sc.Provenance) == 0 || strings.TrimSpace(sc.Reviewer) == "") {
			return fmt.Errorf("schema %q missing provenance/reviewer", sc.ID)
		}
		fieldCount := 0
		checkFields := func(fields []SchemaField, label string, requireNames bool, requireIndex bool) error {
			seenName := map[string]bool{}
			seenIndex := map[int]bool{}
			seenAlias := map[string]bool{}
			names := map[string]bool{}
			for _, f := range fields {
				if f.Name != "" {
					names[f.Name] = true
				}
			}
			for _, f := range fields {
				if err := validateSchemaField(f, p, sc.ID); err != nil {
					return err
				}
				fieldCount++
				if fieldIDs[f.ID] {
					return fmt.Errorf("duplicate schema field id %q", f.ID)
				}
				fieldIDs[f.ID] = true
				if f.EnumID != "" && !enumIDs[f.EnumID] {
					return fmt.Errorf("schema %q field %q dangling enum %q", sc.ID, f.ID, f.EnumID)
				}
				if requireNames {
					if strings.TrimSpace(f.Name) == "" && strings.TrimSpace(f.ID) == "" {
						return fmt.Errorf("schema %q field missing name", sc.ID)
					}
					if f.Name != "" && seenName[f.Name] {
						return fmt.Errorf("schema %q duplicate field name %q", sc.ID, f.Name)
					}
					seenName[f.Name] = true
				}
				if requireIndex {
					if f.Index == nil || *f.Index < 0 {
						return fmt.Errorf("schema %q tuple field %q missing valid index", sc.ID, f.ID)
					}
					if seenIndex[*f.Index] {
						return fmt.Errorf("schema %q duplicate tuple index %d", sc.ID, *f.Index)
					}
					seenIndex[*f.Index] = true
				}
				for _, alias := range f.Aliases {
					if alias == f.Name {
						return fmt.Errorf("schema %q field %q alias equals name", sc.ID, f.ID)
					}
					if seenAlias[alias] {
						return fmt.Errorf("schema %q duplicate field alias %q", sc.ID, alias)
					}
					if names[alias] && alias != f.Name {
						return fmt.Errorf("schema %q field alias %q collides with field name", sc.ID, alias)
					}
					seenAlias[alias] = true
				}
			}
			return nil
		}
		switch sc.Kind {
		case "hash":
			if len(sc.Fields) == 0 || len(sc.Tuple) > 0 || sc.Items != nil {
				return fmt.Errorf("schema %q hash requires fields only", sc.ID)
			}
			if sc.AdditionalKeys == "" {
				// default unknown validated/normalized by NormalizePack
			}
			if err := checkFields(sc.Fields, "fields", true, false); err != nil {
				return err
			}
		case "tuple":
			if len(sc.Tuple) == 0 || len(sc.Fields) > 0 || sc.Items != nil {
				return fmt.Errorf("schema %q tuple requires tuple fields only", sc.ID)
			}
			if err := checkFields(sc.Tuple, "tuple", false, true); err != nil {
				return err
			}
		case "array":
			if sc.Items == nil || len(sc.Fields) > 0 || len(sc.Tuple) > 0 {
				return fmt.Errorf("schema %q array requires items only", sc.ID)
			}
			if err := checkFields([]SchemaField{*sc.Items}, "items", false, false); err != nil {
				return err
			}
		}
		if fieldCount == 0 {
			return fmt.Errorf("schema %q has no fields", sc.ID)
		}
	}
	if p.HLSL.Uniforms.Contract != nil && p.HLSL.Uniforms.Contract.DescriptorSchemaID != "" {
		if !schemaIDs[p.HLSL.Uniforms.Contract.DescriptorSchemaID] {
			return fmt.Errorf("hlsl uniform contract references dangling schema %q", p.HLSL.Uniforms.Contract.DescriptorSchemaID)
		}
	}
	// Ensure explicit annotation field references target existing fields (or
	// derived compatibility field IDs when omitted).
	for _, ann := range a.AssetAnnotations {
		if err := validateAssetAnnotation(ann.EntityID, ann, assets, p, true); err != nil {
			return err
		}
		if !entityIDs[ann.EntityID] {
			return fmt.Errorf("asset annotation references dangling entity %q", ann.EntityID)
		}
		if ann.FieldID != "" && !fieldIDs[ann.FieldID] {
			return fmt.Errorf("asset annotation %q references dangling field %q", ann.ID, ann.FieldID)
		}
	}
	for i := range a.Entities {
		e := &a.Entities[i]
		if e.Contract != nil {
			if err := validateCallableContract(e.ID, e.Contract, p); err != nil {
				return err
			}
		}
		for _, ann := range e.Annotations {
			if err := validateAssetAnnotation(e.ID, ann, assets, p, false); err != nil {
				return err
			}
			if ann.FieldID != "" && !fieldIDs[ann.FieldID] {
				return fmt.Errorf("asset annotation %q references dangling field %q", e.ID, ann.FieldID)
			}
		}
	}
	// Source resolvers.
	sourceIDs := map[string]bool{}
	for _, sr := range a.SourceResolvers {
		if !contractIDRe.MatchString(sr.ID) || sourceIDs[sr.ID] {
			return fmt.Errorf("invalid/duplicate source resolver id %q", sr.ID)
		}
		sourceIDs[sr.ID] = true
		if !entityIDs[sr.EntityID] {
			return fmt.Errorf("source resolver %q references dangling entity %q", sr.ID, sr.EntityID)
		}
		if !sourceResolverValues[sr.Resolver] || !sourceResolverBases[sr.Base] {
			return fmt.Errorf("source resolver %q invalid resolver/base", sr.ID)
		}
		if sr.ValuePolicy != "" && !assetValuePolicies[sr.ValuePolicy] {
			return fmt.Errorf("source resolver %q invalid valuePolicy %q", sr.ID, sr.ValuePolicy)
		}
		if sr.ProfileID != p.ProfileID || sr.Version != p.ReleaseVersion {
			return fmt.Errorf("source resolver %q profile/version does not match pack", sr.ID)
		}
		if !annotationStatuses[sr.Status] {
			return fmt.Errorf("source resolver %q invalid status %q", sr.ID, sr.Status)
		}
		if sr.Confidence != "" && !annotationStatuses[sr.Confidence] {
			return fmt.Errorf("source resolver %q invalid confidence %q", sr.ID, sr.Confidence)
		}
		if len(sr.Extensions) == 0 {
			return fmt.Errorf("source resolver %q requires extensions", sr.ID)
		}
		for _, ext := range sr.Extensions {
			if !extensionRe.MatchString(ext) {
				return fmt.Errorf("source resolver %q invalid extension %q", sr.ID, ext)
			}
		}
		if len(sr.Provenance) == 0 || strings.TrimSpace(sr.Reviewer) == "" {
			return fmt.Errorf("source resolver %q missing provenance/reviewer", sr.ID)
		}
	}
	if _, err := NormalizeAssetAnnotations(p); err != nil {
		return err
	}
	_ = entityByID
	_ = schemaOwnerExists
	return nil
}

func validateCuration(p *Pack) error {
	c := &p.Curation
	if strings.TrimSpace(c.Reviewer) == "" || len(c.Provenance) == 0 {
		return fmt.Errorf("curation section missing provenance/reviewer")
	}
	seenGap := map[string]bool{}
	covered, deferred := 0, 0
	for _, g := range c.Gaps {
		if !strings.HasPrefix(g.ID, "M3-GAP-") || !gapIDRe.MatchString(g.ID) {
			return fmt.Errorf("curation gap invalid id %q", g.ID)
		}
		if seenGap[g.ID] {
			return fmt.Errorf("curation duplicate gap id %q", g.ID)
		}
		seenGap[g.ID] = true
		if !curationGapStatuses[g.Status] {
			return fmt.Errorf("curation gap %q invalid status %q", g.ID, g.Status)
		}
		if strings.TrimSpace(g.Area) == "" || strings.TrimSpace(g.Summary) == "" {
			return fmt.Errorf("curation gap %q missing area/summary", g.ID)
		}
		if len(g.Provenance) == 0 || strings.TrimSpace(g.Reviewer) == "" {
			return fmt.Errorf("curation gap %q missing provenance/reviewer", g.ID)
		}
		if g.Status == "covered" {
			covered++
		} else {
			deferred++
		}
	}
	if covered+deferred == 0 {
		return fmt.Errorf("curation gaps must not be empty")
	}
	coreEntities := map[string]CoreProfileEntity{}
	for _, grp := range p.RBS.CoreProfile.Inventory {
		for _, e := range grp.Entities {
			coreEntities[e.ID] = e
		}
	}
	coreAliases := map[string]string{}
	for id, e := range coreEntities {
		for _, alias := range e.Aliases {
			if _, exists := coreAliases[alias]; !exists {
				coreAliases[alias] = id
			}
		}
	}
	absenceIDs := map[string]bool{}
	absenceCandidates := map[string]bool{}
	absenceCores := map[string]bool{}
	for _, aj := range c.AbsenceJoins {
		if !contractIDRe.MatchString(aj.ID) || absenceIDs[aj.ID] {
			return fmt.Errorf("invalid/duplicate absence join id %q", aj.ID)
		}
		absenceIDs[aj.ID] = true
		if aj.Availability != "absent" {
			return fmt.Errorf("absence join %q availability must be absent", aj.ID)
		}
		if strings.TrimSpace(aj.CandidateID) == "" || len(aj.Provenance) == 0 || strings.TrimSpace(aj.Reviewer) == "" {
			return fmt.Errorf("absence join %q missing candidate/provenance/reviewer", aj.ID)
		}
		if absenceCandidates[aj.CandidateID] {
			return fmt.Errorf("absence join %q duplicate candidate %q", aj.ID, aj.CandidateID)
		}
		absenceCandidates[aj.CandidateID] = true
		candidateCoreID := aj.CandidateID
		if canonical, ok := coreAliases[aj.CandidateID]; ok {
			candidateCoreID = canonical
		}
		if coreEntity, candidateIsCore := coreEntities[candidateCoreID]; candidateIsCore {
			if coreEntity.Status != "absent" {
				return fmt.Errorf("absence join %q candidate %q contradicts core availability %q", aj.ID, aj.CandidateID, coreEntity.Status)
			}
			if aj.CoreEntityID == "" || aj.CoreEntityID != candidateCoreID {
				return fmt.Errorf("absence join %q candidate %q coreEntityId mismatch %q", aj.ID, aj.CandidateID, aj.CoreEntityID)
			}
		}
		if aj.CoreEntityID != "" {
			e, ok := coreEntities[aj.CoreEntityID]
			if !ok {
				return fmt.Errorf("absence join %q dangling core entity %q", aj.ID, aj.CoreEntityID)
			}
			if e.Status != "absent" {
				return fmt.Errorf("absence join %q core entity %q is not absent", aj.ID, aj.CoreEntityID)
			}
			if absenceCores[aj.CoreEntityID] {
				return fmt.Errorf("absence join %q duplicate core entity %q", aj.ID, aj.CoreEntityID)
			}
			absenceCores[aj.CoreEntityID] = true
		}
	}
	entityIDs := map[string]bool{}
	for _, e := range p.API.Entities {
		entityIDs[e.ID] = true
	}
	leadKey := map[string]bool{}
	for _, lc := range c.UnannotatedCandidates {
		if !entityIDs[lc.EntityID] {
			return fmt.Errorf("unannotated candidate references dangling entity %q", lc.EntityID)
		}
		if strings.TrimSpace(lc.Target) == "" || lc.Status != "advisory-lead" {
			return fmt.Errorf("unannotated candidate %q invalid target/status", lc.EntityID)
		}
		key := lc.EntityID + "|" + lc.Target
		if leadKey[key] {
			return fmt.Errorf("duplicate unannotated candidate %q", key)
		}
		leadKey[key] = true
		if len(lc.Provenance) == 0 || strings.TrimSpace(lc.Reviewer) == "" {
			return fmt.Errorf("unannotated candidate %q missing provenance/reviewer", lc.EntityID)
		}
	}
	staleKey := map[string]bool{}
	for _, sl := range c.StaleLeads {
		if strings.TrimSpace(sl.Ref) == "" || sl.Status != "stale" || strings.TrimSpace(sl.Reason) == "" {
			return fmt.Errorf("stale lead %q invalid ref/status/reason", sl.Ref)
		}
		if staleKey[sl.Ref] {
			return fmt.Errorf("duplicate stale lead %q", sl.Ref)
		}
		staleKey[sl.Ref] = true
		if len(sl.Provenance) == 0 || strings.TrimSpace(sl.Reviewer) == "" {
			return fmt.Errorf("stale lead %q missing provenance/reviewer", sl.Ref)
		}
	}
	return nil
}

func validateTierTargets(p *Pack) error {
	entityIDs := map[string]bool{}
	for _, e := range p.API.Entities {
		entityIDs[e.ID] = true
	}
	apiTargets := map[string]TierCapability{}
	for _, t := range p.Tiers {
		if t.TargetID != "" {
			if t.Kind == "api" {
				if !entityIDs[t.TargetID] {
					return fmt.Errorf("tier capability %q dangling API target %q", t.ID, t.TargetID)
				}
				if prev, dup := apiTargets[t.TargetID]; dup {
					return fmt.Errorf("tier capability %q duplicates API target %q (also %q)", t.ID, t.TargetID, prev.ID)
				}
				apiTargets[t.TargetID] = t
			}
		}
	}
	for _, e := range p.API.Entities {
		t, ok := apiTargets[e.ID]
		if !ok {
			continue
		}
		if len(e.Tier) == 0 {
			return fmt.Errorf("API entity %q missing tier map matching capability %q", e.ID, t.ID)
		}
		for tier, avail := range t.Availability {
			if e.Tier[tier] != avail {
				return fmt.Errorf("API entity %q tier map inconsistent with capability %q", e.ID, t.ID)
			}
		}
	}
	return nil
}

func validateHLSLF17(h *HLSLProfile, rules []RuleMetadata) error {
	if h.EntryPointStatus != "" && !hlslStatuses[h.EntryPointStatus] {
		return fmt.Errorf("hlsl invalid entryPointStatus %q", h.EntryPointStatus)
	}
	if h.WrapperStatus != "" && !hlslStatuses[h.WrapperStatus] {
		return fmt.Errorf("hlsl invalid wrapperStatus %q", h.WrapperStatus)
	}
	if h.EntryPointStatus != "" && len(h.EntryPointProvenance) == 0 {
		return fmt.Errorf("hlsl entryPointStatus requires provenance")
	}
	if h.WrapperStatus != "" && len(h.WrapperProvenance) == 0 {
		return fmt.Errorf("hlsl wrapperStatus requires provenance")
	}
	if h.Uniforms.Contract != nil {
		uc := h.Uniforms.Contract
		if uc.DescriptorSchemaID == "" && len(uc.RequiredFields) == 0 {
			return fmt.Errorf("hlsl uniform contract requires descriptorSchemaId or requiredFields")
		}
		if uc.AdditionalKeys != "" && !additionalKeyPolicies[uc.AdditionalKeys] {
			return fmt.Errorf("hlsl uniform contract invalid additionalKeys %q", uc.AdditionalKeys)
		}
		if uc.PositionalMappingStatus != "" && uc.PositionalMappingStatus != "observed" {
			return fmt.Errorf("hlsl uniform contract positionalMappingStatus must be observed")
		}
		seenField := map[string]bool{}
		for _, f := range uc.RequiredFields {
			if strings.TrimSpace(f) == "" || seenField[f] {
				return fmt.Errorf("hlsl uniform contract invalid/duplicate required field %q", f)
			}
			seenField[f] = true
		}
		if len(uc.Provenance) == 0 || strings.TrimSpace(uc.Reviewer) == "" {
			return fmt.Errorf("hlsl uniform contract missing provenance/reviewer")
		}
	}
	if h.Textures.Status != "" && !hlslStatuses[h.Textures.Status] {
		return fmt.Errorf("hlsl textures invalid status %q", h.Textures.Status)
	}
	if h.RenderTargets.Status != "" && !hlslStatuses[h.RenderTargets.Status] {
		return fmt.Errorf("hlsl renderTargets invalid status %q", h.RenderTargets.Status)
	}
	if h.Preprocessor.PolicyStatus != "" && !hlslStatuses[h.Preprocessor.PolicyStatus] {
		return fmt.Errorf("hlsl preprocessor invalid policyStatus %q", h.Preprocessor.PolicyStatus)
	}
	if h.Preprocessor.SystemIncludeRootsStatus != "" && !hlslStatuses[h.Preprocessor.SystemIncludeRootsStatus] {
		return fmt.Errorf("hlsl preprocessor invalid systemIncludeRootsStatus %q", h.Preprocessor.SystemIncludeRootsStatus)
	}
	for _, d := range h.Preprocessor.Directives {
		if strings.TrimSpace(d) == "" {
			return fmt.Errorf("hlsl preprocessor contains empty directive")
		}
	}
	for _, root := range h.Preprocessor.SystemIncludeRoots {
		if strings.TrimSpace(root) == "" || strings.Contains(root, "..") || strings.HasPrefix(root, "/") {
			return fmt.Errorf("hlsl preprocessor invalid system include root %q", root)
		}
	}
	for _, status := range []struct {
		label, value string
	}{
		{"shadercross", h.Toolchain.ShadercrossStatus},
		{"dxc", h.Toolchain.DXCStatus},
		{"spirvCross", h.Toolchain.SPIRVCrossStatus},
		{"verification", h.Toolchain.VerificationStatus},
	} {
		if status.value != "" && !hlslStatuses[status.value] {
			return fmt.Errorf("hlsl toolchain %s invalid status %q", status.label, status.value)
		}
	}
	for path, hash := range h.Toolchain.KnownHashes {
		if strings.TrimSpace(path) == "" || !sha256HexRe.MatchString(hash) {
			return fmt.Errorf("hlsl toolchain invalid known hash entry %q", path)
		}
	}
	ruleByID := map[string]RuleMetadata{}
	for _, r := range rules {
		ruleByID[r.ID] = r
	}
	seenLegacy := map[string]bool{}
	for _, m := range h.RuleIDMappings {
		if strings.TrimSpace(m.Legacy) == "" || seenLegacy[m.Legacy] {
			return fmt.Errorf("hlsl invalid/duplicate rule id legacy mapping %q", m.Legacy)
		}
		seenLegacy[m.Legacy] = true
		if !strings.HasPrefix(m.Canonical, "hlsl/") {
			return fmt.Errorf("hlsl rule id mapping %q canonical id must be hlsl/*", m.Legacy)
		}
		if _, ok := ruleByID[m.Canonical]; !ok {
			return fmt.Errorf("hlsl rule id mapping %q references missing rule %q", m.Legacy, m.Canonical)
		}
		if len(m.Provenance) == 0 || strings.TrimSpace(m.Reviewer) == "" {
			return fmt.Errorf("hlsl rule id mapping %q missing provenance/reviewer", m.Legacy)
		}
	}
	if h.RenderTargets.OverflowDiagnostic != "" && !seenLegacy[h.RenderTargets.OverflowDiagnostic] {
		return fmt.Errorf("hlsl renderTargets.overflowDiagnostic %q lacks canonical rule id mapping", h.RenderTargets.OverflowDiagnostic)
	}
	return nil
}

func validateConfigF17(schemas []ConfigSchema) error {
	for _, cs := range schemas {
		seenSuggestion := map[string]bool{}
		for _, s := range cs.Suggestions {
			if strings.TrimSpace(s.From) == "" || strings.TrimSpace(s.To) == "" || s.From == s.To {
				return fmt.Errorf("config schema %q invalid suggestion %q->%q", cs.ID, s.From, s.To)
			}
			knownFrom, knownTo := false, false
			for _, k := range cs.Keys {
				if k.Name == s.From {
					knownFrom = true
				}
				if k.Name == s.To {
					knownTo = true
				}
			}
			_ = knownFrom
			if !knownTo {
				return fmt.Errorf("config schema %q suggestion target %q is not a known key", cs.ID, s.To)
			}
			if seenSuggestion[s.From] {
				return fmt.Errorf("config schema %q duplicate suggestion %q", cs.ID, s.From)
			}
			seenSuggestion[s.From] = true
			if !annotationStatuses[s.Status] {
				return fmt.Errorf("config schema %q suggestion invalid status %q", cs.ID, s.Status)
			}
			if len(s.Provenance) == 0 || strings.TrimSpace(s.Reviewer) == "" {
				return fmt.Errorf("config schema %q suggestion missing provenance/reviewer", cs.ID)
			}
		}
		seenDerived := map[string]bool{}
		for _, d := range cs.DerivedKeys {
			if strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Explanation) == "" || strings.TrimSpace(d.Status) == "" {
				return fmt.Errorf("config schema %q invalid derived key entry", cs.ID)
			}
			if d.Settable {
				return fmt.Errorf("config schema %q derived key %q must be non-settable", cs.ID, d.Name)
			}
			if seenDerived[d.Name] {
				return fmt.Errorf("config schema %q duplicate derived key %q", cs.ID, d.Name)
			}
			seenDerived[d.Name] = true
			for _, k := range cs.Keys {
				if k.Name == d.Name {
					return fmt.Errorf("config schema %q derived key %q also present in keys", cs.ID, d.Name)
				}
			}
			if len(d.Provenance) == 0 || strings.TrimSpace(d.Reviewer) == "" {
				return fmt.Errorf("config schema %q derived key %q missing provenance/reviewer", cs.ID, d.Name)
			}
		}
		for tier, note := range cs.TierNotes {
			if !tierValues[tier] || strings.TrimSpace(note) == "" {
				return fmt.Errorf("config schema %q invalid tier note %q", cs.ID, tier)
			}
		}
		for _, a := range cs.Ambiguities {
			if strings.TrimSpace(a) == "" {
				return fmt.Errorf("config schema %q contains empty ambiguity note", cs.ID)
			}
		}
		for _, k := range cs.Keys {
			if !configStatusValues[k.Status] {
				return fmt.Errorf("config schema %q key %q invalid status %q", cs.ID, k.Name, k.Status)
			}
			if k.Range != nil {
				if k.Range.Minimum != nil && k.Range.Maximum != nil && *k.Range.Minimum > *k.Range.Maximum {
					return fmt.Errorf("config schema %q key %q invalid range", cs.ID, k.Name)
				}
				if k.Type != "int" && k.Type != "number" {
					return fmt.Errorf("config schema %q key %q range only valid for int/number", cs.ID, k.Name)
				}
			}
			for tier, note := range k.TierNotes {
				if !tierValues[tier] || strings.TrimSpace(note) == "" {
					return fmt.Errorf("config schema %q key %q invalid tier note", cs.ID, k.Name)
				}
			}
			if k.Tier != nil {
				for tier, avail := range k.Tier {
					if !tierValues[tier] || !tierAvailability[avail] {
						return fmt.Errorf("config schema %q key %q has invalid tier map", cs.ID, k.Name)
					}
				}
			}
		}
	}
	return nil
}

func validateAssetsF17(a *AssetRegistry) error {
	for _, k := range a.Kinds {
		for _, cap := range k.Capabilities {
			if !assetCapabilities[cap] {
				return fmt.Errorf("asset rule %q invalid capability %q", k.Kind, cap)
			}
		}
		seenSuffix := map[string]bool{}
		for _, s := range k.Suffixes {
			if !suffixRe.MatchString(s.Suffix) {
				return fmt.Errorf("asset rule %q invalid suffix %q", k.Kind, s.Suffix)
			}
			if seenSuffix[s.Suffix] {
				return fmt.Errorf("asset rule %q duplicate suffix %q", k.Kind, s.Suffix)
			}
			seenSuffix[s.Suffix] = true
			if !assetStatuses[s.Status] {
				return fmt.Errorf("asset suffix %q invalid status %q", s.Suffix, s.Status)
			}
			for _, cap := range s.Capabilities {
				if !assetCapabilities[cap] {
					return fmt.Errorf("asset suffix %q invalid capability %q", s.Suffix, cap)
				}
			}
			if len(s.Provenance) == 0 || strings.TrimSpace(s.Reviewer) == "" {
				return fmt.Errorf("asset suffix %q missing provenance/reviewer", s.Suffix)
			}
		}
	}
	return nil
}

func ruleRequiresDocsPath(r RuleMetadata) bool {
	return r.Kind != "" || r.Provider == "lint" || r.Provider == "config" || r.Provider == "asset" || r.Provider == "hlsl"
}

func validateRulesF17(rules []RuleMetadata) error {
	for _, r := range rules {
		if !optionRuleProviders[r.Provider] {
			return fmt.Errorf("rule %q invalid provider %q", r.ID, r.Provider)
		}
		if !ruleKinds[r.Kind] {
			return fmt.Errorf("rule %q invalid kind %q", r.ID, r.Kind)
		}
		if r.Provider == "lint" && r.Kind == "" {
			return fmt.Errorf("lint rule %q missing kind", r.ID)
		}
		if r.Kind == "infrastructure" && r.Provider != "lint" {
			return fmt.Errorf("rule %q kind infrastructure requires provider lint", r.ID)
		}
		if !fixSafeties[r.FixSafety] {
			return fmt.Errorf("rule %q invalid fixSafety %q", r.ID, r.FixSafety)
		}
		for _, cap := range r.Capabilities {
			if !ruleCapabilities[cap] {
				return fmt.Errorf("rule %q invalid capability %q", r.ID, cap)
			}
		}
		if r.DocsPath != "" {
			if strings.ContainsAny(r.DocsPath, " \t\r\n") || !strings.Contains(r.DocsPath, "#") {
				return fmt.Errorf("rule %q invalid docsPath %q", r.ID, r.DocsPath)
			}
		} else if ruleRequiresDocsPath(r) {
			return fmt.Errorf("rule %q missing docsPath", r.ID)
		}
		if r.Kind == "infrastructure" {
			if r.Preset != "" || len(r.OptionSchemas) > 0 || (r.FixSafety != "" && r.FixSafety != "none") {
				return fmt.Errorf("infrastructure rule %q must not define preset/options/fixes", r.ID)
			}
		}
		for opt, schema := range r.OptionSchemas {
			if schema.Default != nil && !matchesOptionType(schema.Type, schema.Default, schema.Allowed) {
				return fmt.Errorf("rule %q option %q default does not match type %q", r.ID, opt, schema.Type)
			}
		}
	}
	return nil
}

func matchesOptionType(typ string, val any, allowed []string) bool {
	switch typ {
	case "bool":
		_, ok := val.(bool)
		return ok
	case "int":
		_, ok := numberAsInt(val)
		return ok
	case "number":
		switch val.(type) {
		case float64, int, int64:
			return true
		default:
			return false
		}
	case "string":
		_, ok := val.(string)
		return ok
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
	case "string-list":
		switch slice := val.(type) {
		case []any:
			for _, item := range slice {
				if _, ok := item.(string); !ok {
					return false
				}
			}
			return true
		case []string:
			return true
		default:
			return false
		}
	default:
		return false
	}
}

// sortStringsUnique returns a sorted copy with duplicates and empty strings
// removed. It never mutates its input.
func sortStringsUnique(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if strings.TrimSpace(s) == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
