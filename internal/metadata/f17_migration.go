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

func safeIDPart(s string) string {
	r := strings.NewReplacer(
		"::", ".", "#", ".", "?", "_", "!", "_", "=", "_",
		"/", "_", " ", "_", "-", "_", "[", "_", "]", "", "\"", "", "'", "",
	)
	out := r.Replace(strings.TrimSpace(s))
	for strings.Contains(out, "..") {
		out = strings.ReplaceAll(out, "..", ".")
	}
	return strings.Trim(out, ".")
}

func canonicalContractID(entityID string) string {
	return "contract." + safeIDPart(entityID)
}

func canonicalFieldID(ownerID, target string) string {
	return "field." + safeIDPart(ownerID) + "." + strings.TrimPrefix(safeIDPart(target), ".")
}

func canonicalAnnotationID(ownerID, target string) string {
	return "annotation." + safeIDPart(ownerID) + "." + strings.TrimPrefix(safeIDPart(target), ".")
}

func normalizeLegacyAnnotationStatus(status string) string {
	if status == "" || status == "authoritative" {
		return "confirmed"
	}
	return status
}

func candidateFromAnnotation(ownerID string, ann AssetAnnotation, p *Pack, source string, rank int, legacy bool) annotationCandidate {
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
	fieldID := ann.FieldID
	if fieldID == "" {
		fieldID = canonicalFieldID(ownerID, ann.Target)
	}
	return annotationCandidate{
		ownerID: ownerID, contractID: ann.ContractID, fieldID: fieldID, id: ann.ID,
		target: ann.Target, assetKind: ann.AssetKind, direction: ann.Direction,
		resolver: ann.Resolver, valuePolicy: valuePolicy, profileID: profile,
		version: version, status: status, confidence: confidence,
		provenance: append([]string(nil), ann.Provenance...), reviewer: ann.Reviewer,
		notes: ann.Notes, symbolsAllowed: ann.SymbolsAllowed, source: source,
		rank: rank, legacy: legacy,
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
	if fieldID == "" {
		fieldID = canonicalFieldID(ownerID, target)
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

func appendContractEmbeddedCandidates(out []annotationCandidate, e *APIEntity, p *Pack) []annotationCandidate {
	c := e.Contract
	if c == nil {
		return out
	}
	contractID := c.ID
	if contractID == "" {
		contractID = canonicalContractID(e.ID)
	}
	addParam := func(label string, idx int, param *CallableParameter) {
		if param == nil {
			return
		}
		if param.AssetKind == "" && param.Direction == "" && param.Resolver == "" &&
			param.ValuePolicy == "" && param.SymbolsAllowed == nil && param.ProfileID == "" && param.Version == "" {
			return
		}
		target := "param." + param.Name
		if param.Name == "" {
			target = fmt.Sprintf("param[%d]", idx)
		}
		out = append(out, embeddedCandidate(
			e.ID, contractID, target, param.ID, p, "contract-"+label,
			param.AssetKind, param.Direction, param.Resolver, param.ValuePolicy,
			param.ProfileID, param.Version, param.Status, param.Confidence,
			param.SymbolsAllowed, param.Provenance, param.Reviewer, param.Notes,
		))
	}
	for i := range c.Parameters {
		addParam("parameters", i, &c.Parameters[i])
	}
	for i := range c.PositionalRequired {
		addParam("positionalRequired", i, &c.PositionalRequired[i])
	}
	for i := range c.PositionalOptional {
		addParam("positionalOptional", i, &c.PositionalOptional[i])
	}
	addParam("restPositional", 0, c.RestPositional)
	for i := range c.KeywordRequired {
		addParam("keywordRequired", i, &c.KeywordRequired[i])
	}
	for i := range c.KeywordOptional {
		addParam("keywordOptional", i, &c.KeywordOptional[i])
	}
	addParam("restKeyword", 0, c.RestKeyword)
	addParam("block", 0, c.Block)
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
				// Schema field statuses are separate from annotation statuses;
				// embedded schema asset roles require a canonical annotation status.
				status = ""
			}
			out = append(out, embeddedCandidate(
				sc.OwnerID, contractID, target, field.ID, p, "schema-"+sc.ID,
				field.AssetKind, field.Direction, field.Resolver, field.ValuePolicy,
				field.ProfileID, field.Version, status, field.Confidence,
				field.SymbolsAllowed, field.Provenance, field.Reviewer, field.Notes,
			))
		}
		if sc.Kind == "hash" {
			for _, f := range sc.Fields {
				target := "hash." + f.Name
				if f.Name == "" {
					target = "hash." + f.ID
				}
				addField(f, target)
			}
		} else if sc.Kind == "tuple" {
			for _, f := range sc.Tuple {
				idx := 0
				if f.Index != nil {
					idx = *f.Index
				}
				addField(f, fmt.Sprintf("tuple[%d]", idx))
			}
		} else if sc.Items != nil {
			addField(*sc.Items, "element")
		}
	}
	return out
}

// NormalizeAssetAnnotations validates/merges all legacy and canonical asset
// notation representations into one canonical annotation per role. It
// preserves legacy compatibility forms without silently resolving conflicts.
func NormalizeAssetAnnotations(p *Pack) ([]NormalizedAssetAnnotation, error) {
	if p == nil {
		return nil, nil
	}
	var candidates []annotationCandidate
	for _, ann := range p.API.AssetAnnotations {
		legacy := ann.Status == "authoritative" || ann.Status == ""
		candidates = append(candidates, candidateFromAnnotation(ann.EntityID, ann, p, "top-level", 3, legacy))
	}
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		for _, ann := range e.Annotations {
			legacy := ann.Status == "" || ann.Status == "authoritative"
			candidate := candidateFromAnnotation(e.ID, ann, p, "entity", 2, legacy)
			candidates = append(candidates, candidate)
		}
		candidates = appendContractEmbeddedCandidates(candidates, e, p)
	}
	candidates = appendSchemaEmbeddedCandidates(candidates, &p.API, p)

	// Validate candidate values and group by compatible role signature.
	type groupKey struct {
		owner, target, kind, direction, resolver string
	}
	groups := map[groupKey][]annotationCandidate{}
	ownerTargetSig := map[string]string{}
	ownerFieldSig := map[string]string{}
	for _, c := range candidates {
		if !validAssetKind(c.assetKind, p.AssetRegistry) {
			return nil, fmt.Errorf("asset annotation %q references unknown assetKind %q", c.ownerID, c.assetKind)
		}
		if !assetDirections[c.direction] {
			return nil, fmt.Errorf("asset annotation %q invalid direction %q", c.ownerID, c.direction)
		}
		if !assetResolvers[c.resolver] {
			return nil, fmt.Errorf("asset annotation %q invalid resolver %q", c.ownerID, c.resolver)
		}
		if !assetValuePolicies[c.valuePolicy] {
			return nil, fmt.Errorf("asset annotation %q invalid valuePolicy %q", c.ownerID, c.valuePolicy)
		}
		if !annotationStatuses[c.status] {
			return nil, fmt.Errorf("asset annotation %q invalid status %q", c.ownerID, c.status)
		}
		if !annotationStatuses[c.confidence] {
			return nil, fmt.Errorf("asset annotation %q invalid confidence %q", c.ownerID, c.confidence)
		}
		if c.profileID != p.ProfileID || c.version != p.ReleaseVersion {
			return nil, fmt.Errorf("asset annotation %q profile/version does not match pack", c.ownerID)
		}
		if strings.TrimSpace(c.target) == "" || strings.TrimSpace(c.ownerID) == "" {
			return nil, fmt.Errorf("asset annotation missing owner/target")
		}
		sig := c.assetKind + "|" + c.direction + "|" + c.resolver + "|" + c.valuePolicy
		otKey := c.ownerID + "|" + c.target
		if prev, exists := ownerTargetSig[otKey]; exists && prev != sig {
			return nil, fmt.Errorf("conflicting asset role definitions for %s target %s (%s vs %s)", c.ownerID, c.target, prev, sig)
		}
		ownerTargetSig[otKey] = sig
		if c.fieldID != "" {
			ofKey := c.ownerID + "|" + c.fieldID
			if prev, exists := ownerFieldSig[ofKey]; exists && prev != sig {
				return nil, fmt.Errorf("conflicting asset role definitions for %s field %s", c.ownerID, c.fieldID)
			}
			ownerFieldSig[ofKey] = sig
		}
		key := groupKey{c.ownerID, c.target, c.assetKind, c.direction, c.resolver}
		groups[key] = append(groups[key], c)
	}

	out := make([]NormalizedAssetAnnotation, 0, len(groups))
	ids := map[string]bool{}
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
			return nil, fmt.Errorf("conflicting symbolsAllowed values for %s target %s", key.owner, key.target)
		}
		if symbolsSet {
			symbolsAllowed = seenTrue
		}
		status := group[0].status
		confidence := group[0].confidence
		valuePolicy := group[0].valuePolicy
		profile := group[0].profileID
		version := group[0].version
		for _, c := range group[1:] {
			if c.valuePolicy != valuePolicy {
				return nil, fmt.Errorf("conflicting valuePolicy for %s target %s", key.owner, key.target)
			}
			if c.profileID != profile || c.version != version {
				return nil, fmt.Errorf("conflicting profile/version for %s target %s", key.owner, key.target)
			}
		}
		var provenance []string
		var reviewers []string
		var notes []string
		var sources []string
		fieldID := ""
		contractID := ""
		id := ""
		for _, c := range group {
			provenance = append(provenance, c.provenance...)
			if strings.TrimSpace(c.reviewer) != "" {
				reviewers = append(reviewers, c.reviewer)
			}
			if strings.TrimSpace(c.notes) != "" {
				notes = append(notes, c.notes)
			}
			sources = append(sources, c.source)
			if fieldID == "" && c.fieldID != "" {
				fieldID = c.fieldID
			}
			if contractID == "" && c.contractID != "" {
				contractID = c.contractID
			}
			if id == "" && c.id != "" {
				id = c.id
			}
		}
		if fieldID == "" {
			fieldID = canonicalFieldID(key.owner, key.target)
		}
		if contractID == "" {
			contractID = entityContractIDs[key.owner]
		}
		if id == "" {
			id = canonicalAnnotationID(key.owner, key.target)
		}
		if ids[id] {
			return nil, fmt.Errorf("duplicate canonical asset annotation id %q", id)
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
	return out, nil
}
