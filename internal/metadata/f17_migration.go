package metadata

import (
	"fmt"
	"sort"
	"strings"
)

// NormalizedAssetAnnotation is the canonical, deduplicated read model F33
// consumes. Raw legacy forms remain accepted in the pack for compatibility but
// are never authoritative without this normalization.
type NormalizedAssetAnnotation struct {
	ID             string
	RoleKey        string
	OwnerID        string
	ContractID     string
	FieldID        string
	Target         string
	AssetKind      string
	Direction      string
	Resolver       string
	ValuePolicy    string
	SymbolsAllowed bool
	ProfileID      string
	Version        string
	Status         string
	Confidence     string
	Provenance     []string
	Reviewer       string
	Reviewers      []string
	Notes          string
	LegacySources  []string
	Authoritative  bool
}

type annotationCandidate struct {
	ownerID        string
	contractID     string
	fieldID        string
	id             string
	target         string
	assetKind      string
	direction      string
	resolver       string
	valuePolicy    string
	profileID      string
	version        string
	status         string
	confidence     string
	provenance     []string
	reviewer       string
	notes          string
	symbolsAllowed *bool
	source         string
	rank           int
	legacy         bool
}

type annotationMigrationStats struct {
	RawForms          int
	LegacyForms       int
	CanonicalRawForms int
	Normalized        int
}

// safeIDPart provides an injective encoding of entity/target IDs into metadata
// ID segments. Only ASCII alphanumerics are emitted verbatim; every other rune
// (including underscore, separators, and ?/!/=) is hex-escaped with _hex_, so
// distinct entity IDs can never collapse to the same generated contract/field/
// annotation ID.
func safeIDPart(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		fmt.Fprintf(&b, "_%x_", r)
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

func canonicalContractID(entityID string) string {
	return "contract." + safeIDPart(entityID)
}

func canonicalFieldID(ownerID, target string) string {
	return "field." + safeIDPart(ownerID) + "." + safeIDPart(target)
}

func canonicalAnnotationID(ownerID, target string) string {
	return "annotation." + safeIDPart(ownerID) + "." + safeIDPart(target)
}

func normalizeLegacyAnnotationStatus(status string) string {
	if status == "" || status == "authoritative" {
		return "confirmed"
	}
	return status
}

func candidateFromAnnotation(ownerID string, ann AssetAnnotation, p *Pack, source string, rank int) annotationCandidate {
	status := normalizeLegacyAnnotationStatus(ann.Status)
	confidence := ann.Confidence
	if confidence == "" {
		confidence = status
	}
	valuePolicy := ann.ValuePolicy
	if valuePolicy == "" {
		valuePolicy = "static-literal"
	}
	profile := ann.ProfileID
	if profile == "" {
		profile = p.ProfileID
	}
	version := ann.Version
	if version == "" {
		version = p.ReleaseVersion
	}
	return annotationCandidate{
		ownerID: ownerID, contractID: ann.ContractID, fieldID: ann.FieldID, id: ann.ID,
		target: ann.Target, assetKind: ann.AssetKind, direction: ann.Direction,
		resolver: ann.Resolver, valuePolicy: valuePolicy, profileID: profile,
		version: version, status: status, confidence: confidence,
		provenance: append([]string(nil), ann.Provenance...), reviewer: ann.Reviewer,
		notes: ann.Notes, symbolsAllowed: ann.SymbolsAllowed, source: source,
		rank: rank, legacy: ann.Status == "" || ann.Status == "authoritative",
	}
}

func embeddedCandidate(ownerID, contractID, target, fieldID string, p *Pack, source string,
	assetKind, direction, resolver, valuePolicy, profile, version, status, confidence string,
	symbolsAllowed *bool, provenance []string, reviewer, notes string) annotationCandidate {
	if valuePolicy == "" {
		valuePolicy = "static-literal"
	}
	if profile == "" {
		profile = p.ProfileID
	}
	if version == "" {
		version = p.ReleaseVersion
	}
	normStatus := normalizeLegacyAnnotationStatus(status)
	if confidence == "" {
		confidence = normStatus
	}
	return annotationCandidate{
		ownerID: ownerID, contractID: contractID, fieldID: fieldID, id: "",
		target: target, assetKind: assetKind, direction: direction, resolver: resolver,
		valuePolicy: valuePolicy, profileID: profile, version: version,
		status: normStatus, confidence: confidence, provenance: append([]string(nil), provenance...),
		reviewer: reviewer, notes: notes, symbolsAllowed: symbolsAllowed,
		source: source, rank: 1, legacy: status == "" || status == "authoritative",
	}
}

type callableParamCollection struct {
	sig    *CallableSignature
	prefix string // source prefix, e.g. "contract-overload-1-"
	slot   string // target prefix, e.g. "overload[0]."
}

func callableParamTarget(slotPrefix, slot string, idx int, param CallableParameter) string {
	target := slotPrefix + slot
	switch {
	case param.Name != "":
		target += "." + param.Name
	case param.ID != "":
		target += "." + param.ID
	default:
		target += fmt.Sprintf("[%d]", idx)
	}
	return target
}

func schemaFieldTarget(sc ContractSchema, field SchemaField, idx int) string {
	switch sc.Kind {
	case "hash":
		prefix := sc.Slot
		if prefix == "" {
			prefix = "hash"
		}
		if field.Name != "" {
			return prefix + "." + field.Name
		}
		return prefix + "." + field.ID
	case "tuple":
		return fmt.Sprintf("tuple[%d]", idx)
	case "array":
		prefix := sc.Slot
		if prefix == "" {
			prefix = "element"
		}
		if field.Name != "" && field.Name != "element" && field.Name != prefix {
			return prefix + "." + field.Name
		}
		last := field.ID
		if i := strings.LastIndex(last, "."); i >= 0 {
			last = last[i+1:]
		}
		if last != "" && last != "element" && last != prefix {
			return prefix + "." + last
		}
		return prefix
	default:
		return field.ID
	}
}

func knownFieldTargets(a *APICatalog) map[string]string {
	out := map[string]string{}
	put := func(owner, target, fieldID string) {
		if owner == "" || target == "" || fieldID == "" {
			return
		}
		key := owner + "|" + target
		if _, exists := out[key]; !exists {
			out[key] = fieldID
		}
	}
	for _, sc := range a.Schemas {
		switch sc.Kind {
		case "hash":
			for _, f := range sc.Fields {
				put(sc.OwnerID, schemaFieldTarget(sc, f, 0), f.ID)
			}
		case "tuple":
			for _, f := range sc.Tuple {
				idx := 0
				if f.Index != nil {
					idx = *f.Index
				}
				put(sc.OwnerID, schemaFieldTarget(sc, f, idx), f.ID)
			}
		case "array":
			if sc.Items != nil {
				put(sc.OwnerID, schemaFieldTarget(sc, *sc.Items, 0), sc.Items.ID)
			}
		}
	}
	for i := range a.Entities {
		e := &a.Entities[i]
		if e.Contract == nil {
			continue
		}
		collections := []callableParamCollection{{sig: &e.Contract.CallableSignature}}
		for j := range e.Contract.Overloads {
			collections = append(collections, callableParamCollection{sig: &e.Contract.Overloads[j], slot: fmt.Sprintf("overload[%d].", j)})
		}
		for j := range e.Contract.Variants {
			collections = append(collections, callableParamCollection{sig: &e.Contract.Variants[j], slot: fmt.Sprintf("variant[%d].", j)})
		}
		for _, col := range collections {
			sig := col.sig
			if sig == nil {
				continue
			}
			add := func(slot string, idx int, p *CallableParameter) {
				if p != nil && p.ID != "" {
					put(e.ID, callableParamTarget(col.slot, slot, idx, *p), p.ID)
				}
			}
			for j := range sig.Parameters {
				add("param", j, &sig.Parameters[j])
			}
			for j := range sig.PositionalRequired {
				add("param", j, &sig.PositionalRequired[j])
			}
			for j := range sig.PositionalOptional {
				add("param", j, &sig.PositionalOptional[j])
			}
			add("rest-positional", 0, sig.RestPositional)
			for j := range sig.KeywordRequired {
				add("keyword", j, &sig.KeywordRequired[j])
			}
			for j := range sig.KeywordOptional {
				add("keyword", j, &sig.KeywordOptional[j])
			}
			add("keyword-rest", 0, sig.RestKeyword)
			add("block", 0, sig.Block)
		}
	}
	return out
}

func appendSignatureEmbeddedCandidates(out []annotationCandidate, ownerID, contractID string, p *Pack,
	collection callableParamCollection) []annotationCandidate {
	sig := collection.sig
	if sig == nil {
		return out
	}
	addParam := func(label, slot string, idx int, param *CallableParameter) {
		if param == nil {
			return
		}
		if param.AssetKind == "" && param.Direction == "" && param.Resolver == "" &&
			param.ValuePolicy == "" && param.SymbolsAllowed == nil && param.ProfileID == "" && param.Version == "" {
			return
		}
		target := callableParamTarget(collection.slot, slot, idx, *param)
		out = append(out, embeddedCandidate(
			ownerID, contractID, target, param.ID, p, collection.prefix+"contract-"+label,
			param.AssetKind, param.Direction, param.Resolver, param.ValuePolicy,
			param.ProfileID, param.Version, param.Status, param.Confidence,
			param.SymbolsAllowed, param.Provenance, param.Reviewer, param.Notes,
		))
	}
	for i := range sig.Parameters {
		addParam("parameters", "param", i, &sig.Parameters[i])
	}
	for i := range sig.PositionalRequired {
		addParam("positionalRequired", "param", i, &sig.PositionalRequired[i])
	}
	for i := range sig.PositionalOptional {
		addParam("positionalOptional", "param", i, &sig.PositionalOptional[i])
	}
	addParam("restPositional", "rest-positional", 0, sig.RestPositional)
	for i := range sig.KeywordRequired {
		addParam("keywordRequired", "keyword", i, &sig.KeywordRequired[i])
	}
	for i := range sig.KeywordOptional {
		addParam("keywordOptional", "keyword", i, &sig.KeywordOptional[i])
	}
	addParam("restKeyword", "keyword-rest", 0, sig.RestKeyword)
	addParam("block", "block", 0, sig.Block)
	return out
}

func appendContractEmbeddedCandidates(out []annotationCandidate, e *APIEntity, p *Pack) []annotationCandidate {
	c := e.Contract
	if c == nil {
		return out
	}
	contractID := c.ID
	if contractID == "" {
		contractID = canonicalContractID(e.ID)
	}
	collections := []callableParamCollection{{sig: &c.CallableSignature, prefix: "", slot: ""}}
	for i := range c.Overloads {
		collections = append(collections, callableParamCollection{
			sig: &c.Overloads[i], prefix: fmt.Sprintf("contract-overload-%d-", i+1), slot: fmt.Sprintf("overload[%d].", i),
		})
	}
	for i := range c.Variants {
		collections = append(collections, callableParamCollection{
			sig: &c.Variants[i], prefix: fmt.Sprintf("contract-variant-%d-", i+1), slot: fmt.Sprintf("variant[%d].", i),
		})
	}
	for _, collection := range collections {
		out = appendSignatureEmbeddedCandidates(out, e.ID, contractID, p, collection)
	}
	return out
}

func appendSchemaEmbeddedCandidates(out []annotationCandidate, a *APICatalog, p *Pack) []annotationCandidate {
	for _, sc := range a.Schemas {
		contractID := sc.ContractID
		addField := func(field SchemaField, target string) {
			if field.AssetKind == "" && field.Direction == "" && field.Resolver == "" &&
				field.ValuePolicy == "" && field.SymbolsAllowed == nil {
				return
			}
			status := field.Status
			if status != "" && !annotationStatuses[status] {
				status = ""
			}
			out = append(out, embeddedCandidate(
				sc.OwnerID, contractID, target, field.ID, p, "schema-"+sc.ID,
				field.AssetKind, field.Direction, field.Resolver, field.ValuePolicy,
				field.ProfileID, field.Version, status, field.Confidence,
				field.SymbolsAllowed, field.Provenance, field.Reviewer, field.Notes,
			))
		}
		switch sc.Kind {
		case "hash":
			for _, f := range sc.Fields {
				addField(f, schemaFieldTarget(sc, f, 0))
			}
		case "tuple":
			for _, f := range sc.Tuple {
				idx := 0
				if f.Index != nil {
					idx = *f.Index
				}
				addField(f, schemaFieldTarget(sc, f, idx))
			}
		case "array":
			if sc.Items != nil {
				addField(*sc.Items, schemaFieldTarget(sc, *sc.Items, 0))
			}
		}
	}
	return out
}

func collectAnnotationCandidates(p *Pack) []annotationCandidate {
	known := knownFieldTargets(&p.API)
	var candidates []annotationCandidate
	for _, ann := range p.API.AssetAnnotations {
		candidates = append(candidates, candidateFromAnnotation(ann.EntityID, ann, p, "top-level", 3))
	}
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		for _, ann := range e.Annotations {
			candidates = append(candidates, candidateFromAnnotation(e.ID, ann, p, "entity", 2))
		}
		candidates = appendContractEmbeddedCandidates(candidates, e, p)
	}
	candidates = appendSchemaEmbeddedCandidates(candidates, &p.API, p)
	for i := range candidates {
		if candidates[i].fieldID != "" {
			continue
		}
		if id, ok := known[candidates[i].ownerID+"|"+candidates[i].target]; ok {
			candidates[i].fieldID = id
		} else {
			candidates[i].fieldID = canonicalFieldID(candidates[i].ownerID, candidates[i].target)
		}
	}
	return candidates
}

func normalizeAssetAnnotationsDetailed(p *Pack) ([]NormalizedAssetAnnotation, annotationMigrationStats, error) {
	var stats annotationMigrationStats
	if p == nil {
		return nil, stats, nil
	}
	candidates := collectAnnotationCandidates(p)
	stats.RawForms = len(candidates)
	for _, c := range candidates {
		if c.legacy {
			stats.LegacyForms++
		} else {
			stats.CanonicalRawForms++
		}
	}

	// Validate candidate values and group by compatible role signature.
	type groupKey struct {
		owner, fieldID, target, kind, direction, resolver string
	}
	groups := map[groupKey][]annotationCandidate{}
	ownerFieldSig := map[string]string{}
	targetFieldID := map[string]string{}
	fieldTarget := map[string]string{}
	for _, c := range candidates {
		if !validAssetKind(c.assetKind, p.AssetRegistry) {
			return nil, stats, fmt.Errorf("asset annotation %q references unknown assetKind %q", c.ownerID, c.assetKind)
		}
		if !assetDirections[c.direction] {
			return nil, stats, fmt.Errorf("asset annotation %q invalid direction %q", c.ownerID, c.direction)
		}
		if !assetResolvers[c.resolver] {
			return nil, stats, fmt.Errorf("asset annotation %q invalid resolver %q", c.ownerID, c.resolver)
		}
		if !assetValuePolicies[c.valuePolicy] {
			return nil, stats, fmt.Errorf("asset annotation %q invalid valuePolicy %q", c.ownerID, c.valuePolicy)
		}
		if !annotationStatuses[c.status] {
			return nil, stats, fmt.Errorf("asset annotation %q invalid status %q", c.ownerID, c.status)
		}
		if !annotationStatuses[c.confidence] {
			return nil, stats, fmt.Errorf("asset annotation %q invalid confidence %q", c.ownerID, c.confidence)
		}
		if c.profileID != p.ProfileID || c.version != p.ReleaseVersion {
			return nil, stats, fmt.Errorf("asset annotation %q profile/version does not match pack", c.ownerID)
		}
		if strings.TrimSpace(c.target) == "" || strings.TrimSpace(c.ownerID) == "" {
			return nil, stats, fmt.Errorf("asset annotation missing owner/target")
		}
		if strings.TrimSpace(c.fieldID) == "" {
			return nil, stats, fmt.Errorf("asset annotation %q missing field id", c.ownerID)
		}
		sig := c.assetKind + "|" + c.direction + "|" + c.resolver + "|" + c.valuePolicy
		ofKey := c.ownerID + "|" + c.fieldID
		if prev, exists := ownerFieldSig[ofKey]; exists && prev != sig {
			return nil, stats, fmt.Errorf("conflicting asset role definitions for %s field %s", c.ownerID, c.fieldID)
		}
		ownerFieldSig[ofKey] = sig
		ofTargetKey := c.ownerID + "|" + c.fieldID
		if prev, exists := fieldTarget[ofTargetKey]; exists && prev != c.target {
			return nil, stats, fmt.Errorf("conflicting target for %s field %s (%s vs %s)", c.ownerID, c.fieldID, prev, c.target)
		}
		fieldTarget[ofTargetKey] = c.target
		roleTarget := strings.Join([]string{c.ownerID, c.target, c.assetKind, c.direction, c.resolver}, "|")
		if prev, exists := targetFieldID[roleTarget]; exists && prev != c.fieldID {
			return nil, stats, fmt.Errorf("conflicting fieldId for %s target %s", c.ownerID, c.target)
		}
		targetFieldID[roleTarget] = c.fieldID
		key := groupKey{c.ownerID, c.fieldID, c.target, c.assetKind, c.direction, c.resolver}
		groups[key] = append(groups[key], c)
	}

	entityContractIDs := map[string]string{}
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		if e.Contract != nil {
			if e.Contract.ID != "" {
				entityContractIDs[e.ID] = e.Contract.ID
			} else {
				entityContractIDs[e.ID] = canonicalContractID(e.ID)
			}
		}
	}
	out := make([]NormalizedAssetAnnotation, 0, len(groups))
	ids := map[string]bool{}
	for key, group := range groups {
		sort.SliceStable(group, func(i, j int) bool {
			if group[i].rank != group[j].rank {
				return group[i].rank > group[j].rank
			}
			if group[i].source != group[j].source {
				return group[i].source < group[j].source
			}
			return group[i].id < group[j].id
		})
		// Precedence is intentional across top-level > entity > embedded.
		// Compatible duplicates at the same rank/source are resolved through
		// provenance merging, while duplicate representations from the same
		// rank+source or conflicting statuses at the highest rank are errors.
		seenRankSource := map[string]bool{}
		maxRank := group[0].rank
		topStatuses := map[string]bool{}
		for _, c := range group {
			rs := fmt.Sprintf("%d|%s", c.rank, c.source)
			if seenRankSource[rs] {
				return nil, stats, fmt.Errorf("duplicate annotation representations for %s target %s at rank %d", key.owner, key.target, c.rank)
			}
			seenRankSource[rs] = true
			if c.rank == maxRank {
				topStatuses[c.status] = true
			}
		}
		if len(topStatuses) > 1 {
			return nil, stats, fmt.Errorf("conflicting status for %s target %s", key.owner, key.target)
		}
		var symbolsAllowed bool
		symbolsSet := false
		seenTrue, seenFalse := false, false
		for _, c := range group {
			if c.symbolsAllowed != nil {
				symbolsSet = true
				if *c.symbolsAllowed {
					seenTrue = true
				} else {
					seenFalse = true
				}
			}
		}
		if seenTrue && seenFalse {
			return nil, stats, fmt.Errorf("conflicting symbolsAllowed values for %s target %s", key.owner, key.target)
		}
		if symbolsSet {
			symbolsAllowed = seenTrue
		}
		status := group[0].status
		valuePolicy := group[0].valuePolicy
		profile := group[0].profileID
		version := group[0].version
		confidences := map[string]bool{}
		fieldIDs := map[string]bool{}
		contractIDs := map[string]bool{}
		explicitIDs := map[string]bool{}
		for _, c := range group {
			if c.valuePolicy != valuePolicy {
				return nil, stats, fmt.Errorf("conflicting valuePolicy for %s target %s", key.owner, key.target)
			}
			if c.profileID != profile || c.version != version {
				return nil, stats, fmt.Errorf("conflicting profile/version for %s target %s", key.owner, key.target)
			}
			if c.confidence != "" {
				confidences[c.confidence] = true
			}
			if c.fieldID != "" {
				fieldIDs[c.fieldID] = true
			}
			if c.contractID != "" {
				contractIDs[c.contractID] = true
			}
			if c.id != "" {
				explicitIDs[c.id] = true
			}
		}
		checkSingle := func(label string, set map[string]bool) error {
			if len(set) > 1 {
				return fmt.Errorf("conflicting %s for %s target %s", label, key.owner, key.target)
			}
			return nil
		}
		if err := checkSingle("confidence", confidences); err != nil {
			return nil, stats, err
		}
		if err := checkSingle("fieldId", fieldIDs); err != nil {
			return nil, stats, err
		}
		if err := checkSingle("contractId", contractIDs); err != nil {
			return nil, stats, err
		}
		if err := checkSingle("annotation id", explicitIDs); err != nil {
			return nil, stats, err
		}
		confidence := group[0].confidence
		for _, c := range group {
			if c.confidence != "" {
				confidence = c.confidence
				break
			}
		}
		var provenance []string
		var reviewers []string
		var notes []string
		var sources []string
		fieldID := key.fieldID
		contractID := ""
		for _, c := range group {
			provenance = append(provenance, c.provenance...)
			if strings.TrimSpace(c.reviewer) != "" {
				reviewers = append(reviewers, c.reviewer)
			}
			if strings.TrimSpace(c.notes) != "" {
				notes = append(notes, c.notes)
			}
			sources = append(sources, c.source)
			if contractID == "" && c.contractID != "" {
				contractID = c.contractID
			}
		}
		if contractID == "" {
			contractID = entityContractIDs[key.owner]
		}
		id := ""
		for _, c := range group {
			if c.id != "" {
				id = c.id
				break
			}
		}
		if id == "" {
			id = canonicalAnnotationID(key.owner, key.target)
		}
		if ids[id] {
			return nil, stats, fmt.Errorf("duplicate canonical asset annotation id %q", id)
		}
		ids[id] = true
		provenance = sortStringsUnique(provenance)
		reviewers = sortStringsUnique(reviewers)
		notes = sortStringsUnique(notes)
		sources = sortStringsUnique(sources)
		reviewer := ""
		if len(reviewers) > 0 {
			reviewer = strings.Join(reviewers, ", ")
		}
		roleKey := strings.Join([]string{key.owner, contractID, fieldID, key.target, key.kind, key.direction, key.resolver, valuePolicy}, "|")
		out = append(out, NormalizedAssetAnnotation{
			ID: id, RoleKey: roleKey, OwnerID: key.owner, ContractID: contractID,
			FieldID: fieldID, Target: key.target, AssetKind: key.kind,
			Direction: key.direction, Resolver: key.resolver, ValuePolicy: valuePolicy,
			SymbolsAllowed: symbolsAllowed, ProfileID: profile, Version: version,
			Status: status, Confidence: confidence, Provenance: provenance,
			Reviewer: reviewer, Reviewers: reviewers, Notes: strings.Join(notes, "; "),
			LegacySources: sources, Authoritative: status == "confirmed" || status == "curated",
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OwnerID != out[j].OwnerID {
			return out[i].OwnerID < out[j].OwnerID
		}
		return out[i].RoleKey < out[j].RoleKey
	})
	stats.Normalized = len(out)
	return out, stats, nil
}

// NormalizeAssetAnnotations validates/merges all legacy and canonical asset
// annotation representations into one canonical annotation per role. It
// preserves legacy compatibility forms without silently resolving conflicts.
func NormalizeAssetAnnotations(p *Pack) ([]NormalizedAssetAnnotation, error) {
	out, _, err := normalizeAssetAnnotationsDetailed(p)
	return out, err
}
