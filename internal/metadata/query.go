package metadata

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Status gating helpers implement the F17-R7 authoritative/unknown contract.
// Unknown, partial, uncertain, or unverified states must always produce
// non-authoritative results so consumers stay silent.
func IsAuthoritativeContractStatus(status string) bool {
	return status == "exact" || status == "curated"
}

func IsAuthoritativeSchemaStatus(status string) bool {
	return IsAuthoritativeContractStatus(status)
}

func IsAuthoritativeAssetStatus(status string) bool {
	return status == "confirmed" || status == "curated"
}

func IsAuthoritativeAvailability(status string) bool {
	return status == "allowed" || status == "denied"
}

func IsDeniedTierStatus(status string) bool { return status == "denied" }

func IsAbsentAvailability(status string) bool { return status == "absent" }

func IsAuthoritativeLifecycleStatus(status string) bool {
	return status == "deprecated" || status == "removed"
}

func IsConfirmedOrObservedHLSLStatus(status string) bool {
	return status == "confirmed" || status == "observed"
}

func IsDefinitiveHLSLStatus(status string) bool {
	return status == "confirmed" || status == "observed" || status == "denied"
}

// ContractQuery is the immutable typed callable-contract read model.
type ContractQuery struct {
	EntityID           string
	ContractID         string
	Status             string
	Confidence         string
	Authoritative      bool
	Arity              *AritySpec
	Parameters         []CallableParameter
	PositionalRequired []CallableParameter
	PositionalOptional []CallableParameter
	RestPositional     *CallableParameter
	KeywordRequired    []CallableParameter
	KeywordOptional    []CallableParameter
	RestKeyword        *CallableParameter
	Block              *CallableParameter
	Defaults           map[string]any
	Overloads          []CallableSignature
	Variants           []CallableSignature
	Provenance         []string
	Reviewer           string
	Notes              string
}

// ClosedArity returns positional arity bounds only when the contract is
// authoritative and has a closed callable shape. A nil max means unbounded
// via a rest positional parameter.
func (q ContractQuery) ClosedArity() (min int, max *int, ok bool) {
	if !q.Authoritative || len(q.Overloads) > 0 || len(q.Variants) > 0 {
		return 0, nil, false
	}
	for _, list := range [][]CallableParameter{q.Parameters, q.PositionalRequired, q.PositionalOptional} {
		for _, param := range list {
			if !contractParamAuthoritative(param) {
				return 0, nil, false
			}
		}
	}
	if q.RestPositional != nil && !contractParamAuthoritative(*q.RestPositional) {
		return 0, nil, false
	}
	if q.Arity != nil {
		m := 0
		if q.Arity.Min != nil {
			m = *q.Arity.Min
		} else if len(q.PositionalRequired) > 0 {
			m = len(q.PositionalRequired)
		}
		if q.RestPositional != nil {
			return m, nil, true
		}
		if q.Arity.Max == nil {
			return 0, nil, false
		}
		upper := *q.Arity.Max
		return m, &upper, true
	}
	if len(q.PositionalRequired) > 0 || len(q.PositionalOptional) > 0 || q.RestPositional != nil {
		m := len(q.PositionalRequired)
		if q.RestPositional != nil {
			return m, nil, true
		}
		upper := m + len(q.PositionalOptional)
		return m, &upper, true
	}
	return 0, nil, false
}

func paramHasAssetRole(p CallableParameter) bool {
	return p.AssetKind != "" || p.Direction != "" || p.Resolver != "" ||
		p.ValuePolicy != "" || p.SymbolsAllowed != nil || p.ProfileID != "" || p.Version != ""
}

func contractParamAuthoritative(p CallableParameter) bool {
	auth := IsAuthoritativeContractStatus
	if paramHasAssetRole(p) {
		auth = IsAuthoritativeAssetStatus
	}
	if p.Status != "" && !auth(p.Status) {
		return false
	}
	if p.Confidence != "" && !auth(p.Confidence) {
		return false
	}
	return true
}

func (q ContractQuery) RequiredKeywords() []string {
	if !q.Authoritative || len(q.Overloads) > 0 || len(q.Variants) > 0 {
		return nil
	}
	out := make([]string, 0, len(q.KeywordRequired))
	for _, p := range q.KeywordRequired {
		if p.Name != "" && contractParamAuthoritative(p) {
			out = append(out, p.Name)
		}
	}
	sort.Strings(out)
	return out
}

func (q ContractQuery) OptionalKeywords() []string {
	if !q.Authoritative || len(q.Overloads) > 0 || len(q.Variants) > 0 {
		return nil
	}
	out := make([]string, 0, len(q.KeywordOptional))
	for _, p := range q.KeywordOptional {
		if p.Name != "" && contractParamAuthoritative(p) {
			out = append(out, p.Name)
		}
	}
	sort.Strings(out)
	return out
}

// RequiredBlock reports whether an authoritative contract requires a block.
func (q ContractQuery) RequiredBlock() bool {
	return q.Authoritative && len(q.Overloads) == 0 && len(q.Variants) == 0 &&
		q.Block != nil && contractParamAuthoritative(*q.Block) &&
		q.Block.Required != nil && *q.Block.Required
}

// SchemaFieldQuery is a field lookup result.
type SchemaFieldQuery struct {
	SchemaID   string
	Schema     ContractSchema
	Field      SchemaField
	Tuple      bool
	Array      bool
	ClosedEnum bool
}

// EnumDomainQuery describes enum lookup/gating state.
type EnumDomainQuery struct {
	Domain        EnumDomain
	Closed        bool
	Authoritative bool
}

// ConfigKeyQuery describes config key lookup/gating state.
type ConfigKeyQuery struct {
	SchemaID string
	Key      ConfigKey
	Derived  *DerivedConfigKey
}

// ValueGate is a deterministic value-domain check result.
type ValueGate struct {
	Known         bool
	Authoritative bool
	Allowed       bool
	Reason        string
	Provenance    []string
	Reviewer      string
}

// TierAvailabilityQuery is a per-target/per-tier availability result.
type TierAvailabilityQuery struct {
	CapabilityID  string
	TargetID      string
	Tier          string
	Status        string
	Authoritative bool
	Provenance    string
	Reviewer      string
}

// AssetClassification is a typed extension/suffix classification result.
type AssetClassification struct {
	Requested    string
	Kind         string
	Status       string
	Extension    string
	Suffix       string
	Capabilities []string
	Provenance   []string
	Reviewer     string
}

// HLSLRuleIDResolution exposes both the raw legacy name and its canonical
// provider-prefixed rule ID mapping.
type HLSLRuleIDResolution struct {
	Raw        string
	Canonical  string
	Legacy     bool
	Provenance []string
	Reviewer   string
}

type queryIndex struct {
	contracts          map[string]ContractQuery
	contractByID       map[string]string
	schemas            map[string]*ContractSchema
	schemaFields       map[string]SchemaFieldQuery
	enums              map[string]*EnumDomain
	annotations        []NormalizedAssetAnnotation
	annotationByID     map[string]*NormalizedAssetAnnotation
	annByEntity        map[string][]NormalizedAssetAnnotation
	annByField         map[string][]NormalizedAssetAnnotation
	sourceByEntity     map[string][]SourceResolver
	sourceByID         map[string]*SourceResolver
	hlslMappings       map[string]HLSLRuleIDMapping
	gaps               map[string]CurationGap
	absence            map[string]RBSAbsenceJoin
	absenceByCandidate map[string]RBSAbsenceJoin
	coreByName         map[string]CoreProfileEntity
	coreAliases        map[string]string
	tiers              map[string]TierCapability
	tierByTarget       map[string]TierCapability
}

func buildQueryIndex(p *Pack) (*queryIndex, error) {
	idx := &queryIndex{
		contracts:          map[string]ContractQuery{},
		contractByID:       map[string]string{},
		schemas:            map[string]*ContractSchema{},
		schemaFields:       map[string]SchemaFieldQuery{},
		enums:              map[string]*EnumDomain{},
		annotationByID:     map[string]*NormalizedAssetAnnotation{},
		annByEntity:        map[string][]NormalizedAssetAnnotation{},
		annByField:         map[string][]NormalizedAssetAnnotation{},
		sourceByEntity:     map[string][]SourceResolver{},
		sourceByID:         map[string]*SourceResolver{},
		hlslMappings:       map[string]HLSLRuleIDMapping{},
		gaps:               map[string]CurationGap{},
		absence:            map[string]RBSAbsenceJoin{},
		absenceByCandidate: map[string]RBSAbsenceJoin{},
		coreByName:         map[string]CoreProfileEntity{},
		coreAliases:        map[string]string{},
		tiers:              map[string]TierCapability{},
		tierByTarget:       map[string]TierCapability{},
	}
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		if e.Contract != nil {
			id := e.Contract.ID
			if id == "" {
				id = canonicalContractID(e.ID)
			}
			q := contractQueryFrom(e)
			if _, dup := idx.contractByID[id]; dup {
				return nil, fmt.Errorf("duplicate effective contract id %q", id)
			}
			idx.contracts[e.ID] = q
			idx.contractByID[id] = e.ID
		}
	}
	for i := range p.API.Enums {
		en := p.API.Enums[i]
		idx.enums[en.ID] = &en
	}
	for i := range p.API.Schemas {
		sc := p.API.Schemas[i]
		copySc := cloneContractSchema(sc)
		idx.schemas[sc.ID] = &copySc
		addField := func(f SchemaField, tuple, array bool) {
			closed := false
			if f.EnumID != "" {
				if en, ok := idx.enums[f.EnumID]; ok && en.Status == "closed" {
					closed = true
				}
			}
			idx.schemaFields[f.ID] = SchemaFieldQuery{
				SchemaID: sc.ID, Schema: copySc, Field: cloneSchemaField(f),
				Tuple: tuple, Array: array, ClosedEnum: closed,
			}
		}
		for _, f := range sc.Fields {
			addField(f, false, false)
		}
		for _, f := range sc.Tuple {
			addField(f, true, false)
		}
		if sc.Items != nil {
			addField(*sc.Items, false, true)
		}
	}
	anns, err := NormalizeAssetAnnotations(p)
	if err != nil {
		return nil, fmt.Errorf("normalize asset annotations: %w", err)
	}
	idx.annotations = append([]NormalizedAssetAnnotation(nil), anns...)
	for i := range idx.annotations {
		ann := cloneNormalizedAnnotation(idx.annotations[i])
		idx.annotationByID[ann.ID] = &ann
		idx.annByEntity[ann.OwnerID] = append(idx.annByEntity[ann.OwnerID], cloneNormalizedAnnotation(ann))
		idx.annByField[ann.FieldID] = append(idx.annByField[ann.FieldID], cloneNormalizedAnnotation(ann))
	}
	for k := range idx.annByEntity {
		sort.Slice(idx.annByEntity[k], func(i, j int) bool { return idx.annByEntity[k][i].ID < idx.annByEntity[k][j].ID })
	}
	for k := range idx.annByField {
		sort.Slice(idx.annByField[k], func(i, j int) bool { return idx.annByField[k][i].ID < idx.annByField[k][j].ID })
	}
	for i := range p.API.SourceResolvers {
		sr := cloneSourceResolver(p.API.SourceResolvers[i])
		idx.sourceByEntity[sr.EntityID] = append(idx.sourceByEntity[sr.EntityID], sr)
		clone := sr
		idx.sourceByID[sr.ID] = &clone
	}
	for k := range idx.sourceByEntity {
		sort.Slice(idx.sourceByEntity[k], func(i, j int) bool { return idx.sourceByEntity[k][i].ID < idx.sourceByEntity[k][j].ID })
	}
	for _, m := range p.HLSL.RuleIDMappings {
		idx.hlslMappings[m.Legacy] = cloneHLSLRuleMapping(m)
	}
	for _, g := range p.Curation.Gaps {
		idx.gaps[g.ID] = cloneCurationGap(g)
	}
	for _, a := range p.Curation.AbsenceJoins {
		cp := cloneAbsenceJoin(a)
		if a.CandidateID != "" {
			idx.absenceByCandidate[a.CandidateID] = cp
		}
		if a.CoreEntityID != "" {
			idx.absence[a.CoreEntityID] = cloneAbsenceJoin(a)
		}
	}
	for _, grp := range p.RBS.CoreProfile.Inventory {
		for _, e := range grp.Entities {
			ec := cloneCoreEntity(e)
			idx.coreByName[ec.ID] = ec
			for _, alias := range ec.Aliases {
				if _, exists := idx.coreAliases[alias]; !exists {
					idx.coreAliases[alias] = ec.ID
				}
			}
		}
	}
	for _, t := range p.Tiers {
		tc := cloneTier(t)
		idx.tiers[tc.ID] = tc
		if tc.TargetID != "" {
			idx.tierByTarget[tc.TargetID] = tc
		}
	}
	return idx, nil
}

func contractQueryFrom(e *APIEntity) ContractQuery {
	c := e.Contract
	if c == nil {
		return ContractQuery{}
	}
	id := c.ID
	if id == "" {
		id = canonicalContractID(e.ID)
	}
	return ContractQuery{
		EntityID: e.ID, ContractID: id, Status: c.Status, Confidence: c.Confidence,
		Authoritative:      IsAuthoritativeContractStatus(c.Status),
		Arity:              cloneArity(c.Arity),
		Parameters:         cloneParams(c.Parameters),
		PositionalRequired: cloneParams(c.PositionalRequired),
		PositionalOptional: cloneParams(c.PositionalOptional),
		RestPositional:     cloneParamPtr(c.RestPositional),
		KeywordRequired:    cloneParams(c.KeywordRequired),
		KeywordOptional:    cloneParams(c.KeywordOptional),
		RestKeyword:        cloneParamPtr(c.RestKeyword),
		Block:              cloneParamPtr(c.Block),
		Defaults:           cloneAnyMap(c.Defaults),
		Overloads:          cloneSignatures(c.Overloads),
		Variants:           cloneSignatures(c.Variants),
		Provenance:         append([]string(nil), c.Provenance...),
		Reviewer:           c.Reviewer, Notes: c.Notes,
	}
}

// Contract returns the typed callable contract for an entity ID or alias.
func (r *Registry) Contract(entityID string) (ContractQuery, bool) {
	if r == nil || r.query == nil {
		return ContractQuery{}, false
	}
	canonical, _, ok := r.ResolveAlias(entityID)
	if !ok {
		return ContractQuery{}, false
	}
	q, ok := r.query.contracts[canonical]
	if !ok {
		return ContractQuery{}, false
	}
	return cloneContractQuery(q), true
}

// ContractByID looks up a contract by stable contract ID.
func (r *Registry) ContractByID(id string) (ContractQuery, bool) {
	if r == nil || r.query == nil {
		return ContractQuery{}, false
	}
	entityID, ok := r.query.contractByID[id]
	if !ok {
		return ContractQuery{}, false
	}
	q, ok := r.query.contracts[entityID]
	if !ok {
		return ContractQuery{}, false
	}
	return cloneContractQuery(q), true
}

// Schemas returns deterministic schema copies.
func (r *Registry) Schemas() []ContractSchema {
	if r == nil || r.query == nil {
		return nil
	}
	out := make([]ContractSchema, 0, len(r.query.schemas))
	for id := range r.query.schemas {
		out = append(out, cloneContractSchema(*r.query.schemas[id]))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *Registry) Schema(id string) (ContractSchema, bool) {
	if r == nil || r.query == nil {
		return ContractSchema{}, false
	}
	sc, ok := r.query.schemas[id]
	if !ok {
		return ContractSchema{}, false
	}
	return cloneContractSchema(*sc), true
}

func (r *Registry) SchemasForOwner(ownerID string) []ContractSchema {
	if r == nil || r.query == nil {
		return nil
	}
	canonical, _, ok := r.ResolveAlias(ownerID)
	if ok {
		ownerID = canonical
	}
	out := []ContractSchema{}
	for _, sc := range r.query.schemas {
		if sc.OwnerID == ownerID {
			out = append(out, cloneContractSchema(*sc))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *Registry) SchemaField(fieldID string) (SchemaFieldQuery, bool) {
	if r == nil || r.query == nil {
		return SchemaFieldQuery{}, false
	}
	q, ok := r.query.schemaFields[fieldID]
	if !ok {
		return SchemaFieldQuery{}, false
	}
	q.Schema = cloneContractSchema(q.Schema)
	q.Field = cloneSchemaField(q.Field)
	return q, true
}

func (r *Registry) EnumDomain(id string) (EnumDomainQuery, bool) {
	if r == nil || r.query == nil {
		return EnumDomainQuery{}, false
	}
	en, ok := r.query.enums[id]
	if !ok {
		return EnumDomainQuery{}, false
	}
	cp := *en
	cp.Values = append([]EnumValue(nil), en.Values...)
	cp.Provenance = append([]string(nil), en.Provenance...)
	return EnumDomainQuery{Domain: cp, Closed: cp.Status == "closed", Authoritative: cp.Status == "closed"}, true
}

// EnumValueGate checks a value against an enum domain. Unknown domains are
// explicitly non-authoritative.
func (r *Registry) EnumValueGate(enumID, value string) ValueGate {
	if r == nil || r.query == nil {
		return ValueGate{Reason: "unknown enum"}
	}
	en, ok := r.query.enums[enumID]
	if !ok {
		return ValueGate{Reason: "unknown enum"}
	}
	gate := ValueGate{
		Known: true, Authoritative: en.Status == "closed",
		Provenance: append([]string(nil), en.Provenance...), Reviewer: en.Reviewer,
	}
	if en.Status != "closed" {
		gate.Reason = "domain is unknown/open"
		return gate
	}
	for _, v := range en.Values {
		if v.Value == value {
			gate.Allowed = true
			return gate
		}
	}
	gate.Reason = "value not in closed enum"
	return gate
}

// FieldValueGate checks a string value against a field's closed enum/range.
func (r *Registry) FieldValueGate(fieldID, value string) ValueGate {
	q, ok := r.SchemaField(fieldID)
	if !ok {
		return ValueGate{Reason: "unknown field"}
	}
	if q.Field.EnumID != "" {
		return r.EnumValueGate(q.Field.EnumID, value)
	}
	if q.Field.Range != nil {
		gate := ValueGate{Known: true, Provenance: append([]string(nil), q.Field.Provenance...), Reviewer: q.Field.Reviewer}
		if q.Field.Range.Minimum == nil && q.Field.Range.Maximum == nil {
			gate.Reason = "range has no authoritative bounds"
			return gate
		}
		n, err := strconv.Atoi(value)
		if err != nil {
			gate.Reason = "value is not an integer"
			return gate
		}
		gate.Authoritative = true
		if q.Field.Range.Minimum != nil && n < *q.Field.Range.Minimum {
			gate.Reason = "value below minimum"
			return gate
		}
		if q.Field.Range.Maximum != nil && n > *q.Field.Range.Maximum {
			gate.Reason = "value above maximum"
			return gate
		}
		gate.Allowed = true
		return gate
	}
	return ValueGate{Known: true, Reason: "field has no closed value domain"}
}

// ConfigKey returns a config key or derived-key lookup.
func (r *Registry) ConfigKey(schemaID, name string) (ConfigKeyQuery, bool) {
	cs, ok := r.ConfigSchema(schemaID)
	if !ok {
		return ConfigKeyQuery{}, false
	}
	for _, k := range cs.Keys {
		if k.Name == name {
			return ConfigKeyQuery{SchemaID: schemaID, Key: cloneConfigKey(k)}, true
		}
	}
	for i := range cs.DerivedKeys {
		if cs.DerivedKeys[i].Name == name {
			d := cs.DerivedKeys[i]
			return ConfigKeyQuery{SchemaID: schemaID, Derived: &d}, true
		}
	}
	return ConfigKeyQuery{}, false
}

func (r *Registry) ConfigSuggestion(schemaID, from string) (ConfigSuggestion, bool) {
	cs, ok := r.ConfigSchema(schemaID)
	if !ok {
		return ConfigSuggestion{}, false
	}
	for _, s := range cs.Suggestions {
		if s.From == from {
			s.Provenance = append([]string(nil), s.Provenance...)
			return s, true
		}
	}
	return ConfigSuggestion{}, false
}

func (r *Registry) ConfigDerivedKey(schemaID, name string) (DerivedConfigKey, bool) {
	cs, ok := r.ConfigSchema(schemaID)
	if !ok {
		return DerivedConfigKey{}, false
	}
	for _, d := range cs.DerivedKeys {
		if d.Name == name {
			d.Provenance = append([]string(nil), d.Provenance...)
			return d, true
		}
	}
	return DerivedConfigKey{}, false
}

// AssetClassification resolves direct extensions and compound suffixes.
func (r *Registry) AssetClassification(extension string) (AssetClassification, bool) {
	if r == nil || r.query == nil {
		return AssetClassification{}, false
	}
	ext := strings.ToLower(strings.TrimSpace(extension))
	if ext == "" {
		return AssetClassification{}, false
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	p := r.Newest()
	if p == nil {
		return AssetClassification{}, false
	}
	var best *AssetClassification
	for _, k := range p.AssetRegistry.Kinds {
		for _, s := range k.Suffixes {
			if strings.HasSuffix(ext, s.Suffix) {
				baseExt := ""
				for _, e := range k.Extensions {
					if strings.HasSuffix(ext, strings.ToLower(e)) && len(e) > len(baseExt) {
						baseExt = e
					}
				}
				if baseExt == "" {
					baseExt = s.Suffix
				}
				cand := AssetClassification{
					Requested: ext, Kind: k.Kind, Status: s.Status,
					Extension: baseExt, Suffix: s.Suffix, Capabilities: append([]string(nil), s.Capabilities...),
					Provenance: append([]string(nil), s.Provenance...), Reviewer: s.Reviewer,
				}
				if best == nil || len(s.Suffix) > len(best.Suffix) {
					cp := cand
					best = &cp
				}
			}
		}
		for _, e := range k.Extensions {
			if ext == strings.ToLower(e) {
				return AssetClassification{
					Requested: ext, Kind: k.Kind, Status: k.Status, Extension: e,
					Capabilities: append([]string(nil), k.Capabilities...),
					Provenance:   append([]string(nil), k.Provenance...), Reviewer: k.Reviewer,
				}, true
			}
		}
	}
	if best != nil {
		return *best, true
	}
	return AssetClassification{}, false
}

func (r *Registry) AssetSuffixes() []AssetSuffix {
	p := r.Newest()
	if p == nil {
		return nil
	}
	var out []AssetSuffix
	for _, k := range p.AssetRegistry.Kinds {
		for _, s := range k.Suffixes {
			s.Provenance = append([]string(nil), s.Provenance...)
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Suffix < out[j].Suffix })
	return out
}

// AssetAnnotations returns the canonical deduplicated annotations.
func (r *Registry) AssetAnnotations() []NormalizedAssetAnnotation {
	if r == nil || r.query == nil {
		return nil
	}
	out := make([]NormalizedAssetAnnotation, 0, len(r.query.annotations))
	for _, a := range r.query.annotations {
		out = append(out, cloneNormalizedAnnotation(a))
	}
	return out
}

func (r *Registry) AssetAnnotation(id string) (NormalizedAssetAnnotation, bool) {
	if r == nil || r.query == nil {
		return NormalizedAssetAnnotation{}, false
	}
	a, ok := r.query.annotationByID[id]
	if !ok {
		return NormalizedAssetAnnotation{}, false
	}
	return cloneNormalizedAnnotation(*a), true
}

func (r *Registry) AssetAnnotationsForEntity(entityID string) []NormalizedAssetAnnotation {
	if r == nil || r.query == nil {
		return nil
	}
	canonical, _, ok := r.ResolveAlias(entityID)
	if ok {
		entityID = canonical
	}
	list := r.query.annByEntity[entityID]
	out := make([]NormalizedAssetAnnotation, 0, len(list))
	for _, a := range list {
		out = append(out, cloneNormalizedAnnotation(a))
	}
	return out
}

func (r *Registry) AssetAnnotationsForField(fieldID string) []NormalizedAssetAnnotation {
	if r == nil || r.query == nil {
		return nil
	}
	list := r.query.annByField[fieldID]
	out := make([]NormalizedAssetAnnotation, 0, len(list))
	for _, a := range list {
		out = append(out, cloneNormalizedAnnotation(a))
	}
	return out
}

func (r *Registry) SourceResolvers(entityID string) []SourceResolver {
	if r == nil || r.query == nil {
		return nil
	}
	canonical, _, ok := r.ResolveAlias(entityID)
	if ok {
		entityID = canonical
	}
	list := r.query.sourceByEntity[entityID]
	out := make([]SourceResolver, 0, len(list))
	for _, sr := range list {
		out = append(out, cloneSourceResolver(sr))
	}
	return out
}

func (r *Registry) SourceResolverForExtension(entityID, extension string) (SourceResolver, bool) {
	ext := strings.ToLower(strings.TrimSpace(extension))
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	for _, sr := range r.SourceResolvers(entityID) {
		for _, e := range sr.Extensions {
			if strings.ToLower(e) == ext {
				return sr, true
			}
		}
	}
	return SourceResolver{}, false
}

func (r *Registry) TierAvailability(targetID, tier string) (TierAvailabilityQuery, bool) {
	if r == nil || r.query == nil {
		return TierAvailabilityQuery{}, false
	}
	if t, ok := r.query.tierByTarget[targetID]; ok {
		avail, exists := t.Availability[tier]
		if !exists {
			return TierAvailabilityQuery{}, false
		}
		return TierAvailabilityQuery{
			CapabilityID: t.ID, TargetID: targetID, Tier: tier, Status: avail,
			Authoritative: IsAuthoritativeAvailability(avail), Provenance: t.Provenance, Reviewer: t.Reviewer,
		}, true
	}
	if t, ok := r.query.tiers[targetID]; ok {
		avail, exists := t.Availability[tier]
		if !exists {
			return TierAvailabilityQuery{}, false
		}
		return TierAvailabilityQuery{
			CapabilityID: t.ID, TargetID: t.TargetID, Tier: tier, Status: avail,
			Authoritative: IsAuthoritativeAvailability(avail), Provenance: t.Provenance, Reviewer: t.Reviewer,
		}, true
	}
	if e, ok := r.Entity(targetID); ok && len(e.Tier) > 0 {
		avail, exists := e.Tier[tier]
		if !exists {
			return TierAvailabilityQuery{}, false
		}
		return TierAvailabilityQuery{
			TargetID: e.ID, Tier: tier, Status: avail,
			Authoritative: IsAuthoritativeAvailability(avail),
			Provenance:    strings.Join(e.Provenance, "; "), Reviewer: e.Reviewer,
		}, true
	}
	return TierAvailabilityQuery{}, false
}

// Lifecycle returns the authoritative lifecycle record for an entity; legacy
// string/bool fields are not treated as authoritative on their own.
func (r *Registry) Lifecycle(entityID string) (LifecycleInfo, bool) {
	e, ok := r.Entity(entityID)
	if !ok || e.LifecycleInfo == nil {
		return LifecycleInfo{}, false
	}
	li := *e.LifecycleInfo
	li.Provenance = append([]string(nil), li.Provenance...)
	return li, true
}

func (r *Registry) LifecycleForProfile(entityID, profileID, releaseVersion string) (LifecycleInfo, bool) {
	li, ok := r.Lifecycle(entityID)
	if !ok || li.ProfileID != profileID || li.ReleaseVersion != releaseVersion {
		return LifecycleInfo{}, false
	}
	if !IsAuthoritativeLifecycleStatus(li.Status) {
		return LifecycleInfo{}, false
	}
	return li, true
}

type CoreAvailability struct {
	ID       string
	Kind     string
	Status   string
	Evidence []CoreProvenance
	Reviewer string
	Absence  *RBSAbsenceJoin
}

func (r *Registry) RBSCoreAvailability(id string) (CoreAvailability, bool) {
	if r == nil || r.query == nil {
		return CoreAvailability{}, false
	}
	if canonical, ok := r.query.coreAliases[id]; ok {
		id = canonical
	}
	e, ok := r.query.coreByName[id]
	if !ok {
		return CoreAvailability{}, false
	}
	out := CoreAvailability{ID: e.ID, Kind: e.Kind, Status: e.Status, Evidence: append([]CoreProvenance(nil), e.Provenance...), Reviewer: e.Reviewer}
	if aj, exists := r.query.absence[e.ID]; exists {
		cp := cloneAbsenceJoin(aj)
		out.Absence = &cp
	}
	return out, true
}

func (r *Registry) AbsenceJoin(candidateID string) (RBSAbsenceJoin, bool) {
	if r == nil || r.query == nil {
		return RBSAbsenceJoin{}, false
	}
	aj, ok := r.query.absenceByCandidate[candidateID]
	if !ok {
		return RBSAbsenceJoin{}, false
	}
	return cloneAbsenceJoin(aj), true
}

func (r *Registry) AbsenceJoins() []RBSAbsenceJoin {
	p := r.Newest()
	if p == nil {
		return nil
	}
	out := make([]RBSAbsenceJoin, 0, len(p.Curation.AbsenceJoins))
	for _, aj := range p.Curation.AbsenceJoins {
		out = append(out, cloneAbsenceJoin(aj))
	}
	return out
}

// ResolveHLSLRuleID maps historical bare logical names to canonical hlsl/*
// rule IDs while preserving raw legacy provenance.
func (r *Registry) ResolveHLSLRuleID(raw string) (HLSLRuleIDResolution, bool) {
	if r == nil || r.query == nil || strings.TrimSpace(raw) == "" {
		return HLSLRuleIDResolution{}, false
	}
	if strings.HasPrefix(raw, "hlsl/") {
		if rule, ok := r.Rule(raw); ok && rule.Provider == "hlsl" {
			return HLSLRuleIDResolution{
				Raw: raw, Canonical: raw, Legacy: false,
				Provenance: append([]string(nil), rule.Provenance...), Reviewer: rule.Reviewer,
			}, true
		}
		return HLSLRuleIDResolution{}, false
	}
	m, ok := r.query.hlslMappings[raw]
	if !ok {
		return HLSLRuleIDResolution{}, false
	}
	return HLSLRuleIDResolution{
		Raw: raw, Canonical: m.Canonical, Legacy: true,
		Provenance: append([]string(nil), m.Provenance...), Reviewer: m.Reviewer,
	}, true
}

func (r *Registry) HLSLRenderTargetOverflowRuleID() (raw string, resolution HLSLRuleIDResolution, ok bool) {
	p := r.Newest()
	if p == nil {
		return "", HLSLRuleIDResolution{}, false
	}
	raw = p.HLSL.RenderTargets.OverflowDiagnostic
	if raw == "" {
		return "", HLSLRuleIDResolution{}, false
	}
	res, ok := r.ResolveHLSLRuleID(raw)
	return raw, res, ok
}

func (r *Registry) CurationGaps() []CurationGap {
	p := r.Newest()
	if p == nil {
		return nil
	}
	out := make([]CurationGap, 0, len(p.Curation.Gaps))
	for _, g := range p.Curation.Gaps {
		out = append(out, cloneCurationGap(g))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *Registry) CurationGap(id string) (CurationGap, bool) {
	if r == nil || r.query == nil {
		return CurationGap{}, false
	}
	g, ok := r.query.gaps[id]
	if !ok {
		return CurationGap{}, false
	}
	return cloneCurationGap(g), true
}

// Clone helpers keep returned query models isolated from the embedded packs.
func cloneArity(a *AritySpec) *AritySpec {
	if a == nil {
		return nil
	}
	cp := *a
	if a.Min != nil {
		v := *a.Min
		cp.Min = &v
	}
	if a.Max != nil {
		v := *a.Max
		cp.Max = &v
	}
	return &cp
}

func cloneParamPtr(p *CallableParameter) *CallableParameter {
	if p == nil {
		return nil
	}
	cp := cloneParam(*p)
	return &cp
}

func cloneParams(in []CallableParameter) []CallableParameter {
	if len(in) == 0 {
		return nil
	}
	out := make([]CallableParameter, len(in))
	for i := range in {
		out[i] = cloneParam(in[i])
	}
	return out
}

func cloneParam(p CallableParameter) CallableParameter {
	p.Provenance = append([]string(nil), p.Provenance...)
	if p.Required != nil {
		v := *p.Required
		p.Required = &v
	}
	if p.SymbolsAllowed != nil {
		v := *p.SymbolsAllowed
		p.SymbolsAllowed = &v
	}
	return p
}

func cloneSignatures(in []CallableSignature) []CallableSignature {
	if len(in) == 0 {
		return nil
	}
	out := make([]CallableSignature, len(in))
	for i := range in {
		s := in[i]
		out[i] = CallableSignature{
			Arity: cloneArity(s.Arity), Parameters: cloneParams(s.Parameters),
			PositionalRequired: cloneParams(s.PositionalRequired), PositionalOptional: cloneParams(s.PositionalOptional),
			RestPositional: cloneParamPtr(s.RestPositional), KeywordRequired: cloneParams(s.KeywordRequired),
			KeywordOptional: cloneParams(s.KeywordOptional), RestKeyword: cloneParamPtr(s.RestKeyword),
			Block: cloneParamPtr(s.Block), Defaults: cloneAnyMap(s.Defaults),
			Status: s.Status, Confidence: s.Confidence, Provenance: append([]string(nil), s.Provenance...),
			Reviewer: s.Reviewer, Notes: s.Notes,
		}
	}
	return out
}

func cloneContractQuery(q ContractQuery) ContractQuery {
	return ContractQuery{
		EntityID: q.EntityID, ContractID: q.ContractID, Status: q.Status, Confidence: q.Confidence,
		Authoritative: q.Authoritative, Arity: cloneArity(q.Arity), Parameters: cloneParams(q.Parameters),
		PositionalRequired: cloneParams(q.PositionalRequired), PositionalOptional: cloneParams(q.PositionalOptional),
		RestPositional: cloneParamPtr(q.RestPositional), KeywordRequired: cloneParams(q.KeywordRequired),
		KeywordOptional: cloneParams(q.KeywordOptional), RestKeyword: cloneParamPtr(q.RestKeyword),
		Block: cloneParamPtr(q.Block), Defaults: cloneAnyMap(q.Defaults),
		Overloads: cloneSignatures(q.Overloads), Variants: cloneSignatures(q.Variants),
		Provenance: append([]string(nil), q.Provenance...), Reviewer: q.Reviewer, Notes: q.Notes,
	}
}

func cloneSchemaField(f SchemaField) SchemaField {
	f.Aliases = append([]string(nil), f.Aliases...)
	f.Provenance = append([]string(nil), f.Provenance...)
	if f.Index != nil {
		v := *f.Index
		f.Index = &v
	}
	if f.Range != nil {
		r := *f.Range
		f.Range = &r
	}
	if f.SymbolsAllowed != nil {
		v := *f.SymbolsAllowed
		f.SymbolsAllowed = &v
	}
	return f
}

func cloneContractSchema(sc ContractSchema) ContractSchema {
	sc.Provenance = append([]string(nil), sc.Provenance...)
	if len(sc.Fields) > 0 {
		f := make([]SchemaField, len(sc.Fields))
		for i := range sc.Fields {
			f[i] = cloneSchemaField(sc.Fields[i])
		}
		sc.Fields = f
	}
	if len(sc.Tuple) > 0 {
		t := make([]SchemaField, len(sc.Tuple))
		for i := range sc.Tuple {
			t[i] = cloneSchemaField(sc.Tuple[i])
		}
		sc.Tuple = t
	}
	if sc.Items != nil {
		v := cloneSchemaField(*sc.Items)
		sc.Items = &v
	}
	return sc
}

func cloneNormalizedAnnotation(a NormalizedAssetAnnotation) NormalizedAssetAnnotation {
	a.Provenance = append([]string(nil), a.Provenance...)
	a.Reviewers = append([]string(nil), a.Reviewers...)
	a.LegacySources = append([]string(nil), a.LegacySources...)
	return a
}

func cloneSourceResolver(s SourceResolver) SourceResolver {
	s.Extensions = append([]string(nil), s.Extensions...)
	s.Provenance = append([]string(nil), s.Provenance...)
	return s
}

func cloneHLSLRuleMapping(m HLSLRuleIDMapping) HLSLRuleIDMapping {
	m.Provenance = append([]string(nil), m.Provenance...)
	return m
}

func cloneCurationGap(g CurationGap) CurationGap {
	g.Consumers = append([]string(nil), g.Consumers...)
	g.Provenance = append([]string(nil), g.Provenance...)
	return g
}

func cloneAbsenceJoin(a RBSAbsenceJoin) RBSAbsenceJoin {
	a.Provenance = append([]string(nil), a.Provenance...)
	return a
}

func cloneCoreEntity(e CoreProfileEntity) CoreProfileEntity {
	e.Aliases = append([]string(nil), e.Aliases...)
	e.Provenance = append([]CoreProvenance(nil), e.Provenance...)
	e.PatchRefs = append([]string(nil), e.PatchRefs...)
	return e
}

func cloneTier(t TierCapability) TierCapability {
	if t.Availability != nil {
		m := make(map[string]string, len(t.Availability))
		for k, v := range t.Availability {
			m[k] = v
		}
		t.Availability = m
	}
	return t
}

func cloneAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneConfigKey(k ConfigKey) ConfigKey {
	k.Allowed = append([]string(nil), k.Allowed...)
	k.Provenance = append([]string(nil), k.Provenance...)
	if k.Range != nil {
		cp := *k.Range
		k.Range = &cp
	}
	if k.Tier != nil {
		m := make(map[string]string, len(k.Tier))
		for kk, v := range k.Tier {
			m[kk] = v
		}
		k.Tier = m
	}
	if k.TierNotes != nil {
		m := make(map[string]string, len(k.TierNotes))
		for kk, v := range k.TierNotes {
			m[kk] = v
		}
		k.TierNotes = m
	}
	if k.Settable != nil {
		v := *k.Settable
		k.Settable = &v
	}
	return k
}

func cloneConfigSchema(cs ConfigSchema) ConfigSchema {
	out := cs
	out.Keys = make([]ConfigKey, len(cs.Keys))
	for i := range cs.Keys {
		out.Keys[i] = cloneConfigKey(cs.Keys[i])
	}
	out.Suggestions = make([]ConfigSuggestion, len(cs.Suggestions))
	for i := range cs.Suggestions {
		out.Suggestions[i] = cs.Suggestions[i]
		out.Suggestions[i].Provenance = append([]string(nil), cs.Suggestions[i].Provenance...)
	}
	out.DerivedKeys = make([]DerivedConfigKey, len(cs.DerivedKeys))
	for i := range cs.DerivedKeys {
		out.DerivedKeys[i] = cs.DerivedKeys[i]
		out.DerivedKeys[i].Provenance = append([]string(nil), cs.DerivedKeys[i].Provenance...)
	}
	if cs.TierNotes != nil {
		m := make(map[string]string, len(cs.TierNotes))
		for k, v := range cs.TierNotes {
			m[k] = v
		}
		out.TierNotes = m
	}
	out.Ambiguities = append([]string(nil), cs.Ambiguities...)
	out.Provenance = append([]string(nil), cs.Provenance...)
	return out
}

func cloneAPIEntity(e APIEntity) APIEntity {
	e.Aliases = append([]string(nil), e.Aliases...)
	e.Provenance = append([]string(nil), e.Provenance...)
	if e.Contract != nil {
		c := &CallableContract{
			ID: e.Contract.ID,
			CallableSignature: CallableSignature{
				Arity: cloneArity(e.Contract.Arity), Parameters: cloneParams(e.Contract.Parameters),
				PositionalRequired: cloneParams(e.Contract.PositionalRequired), PositionalOptional: cloneParams(e.Contract.PositionalOptional),
				RestPositional: cloneParamPtr(e.Contract.RestPositional), KeywordRequired: cloneParams(e.Contract.KeywordRequired),
				KeywordOptional: cloneParams(e.Contract.KeywordOptional), RestKeyword: cloneParamPtr(e.Contract.RestKeyword),
				Block: cloneParamPtr(e.Contract.Block), Defaults: cloneAnyMap(e.Contract.Defaults),
				Status: e.Contract.Status, Confidence: e.Contract.Confidence,
				Provenance: append([]string(nil), e.Contract.Provenance...), Reviewer: e.Contract.Reviewer, Notes: e.Contract.Notes,
			},
			Overloads: cloneSignatures(e.Contract.Overloads),
			Variants:  cloneSignatures(e.Contract.Variants),
		}
		e.Contract = c
	}
	if len(e.Annotations) > 0 {
		anns := make([]AssetAnnotation, len(e.Annotations))
		for i := range e.Annotations {
			anns[i] = e.Annotations[i]
			anns[i].Provenance = append([]string(nil), e.Annotations[i].Provenance...)
			if e.Annotations[i].SymbolsAllowed != nil {
				v := *e.Annotations[i].SymbolsAllowed
				anns[i].SymbolsAllowed = &v
			}
		}
		e.Annotations = anns
	}
	if e.Tier != nil {
		m := make(map[string]string, len(e.Tier))
		for k, v := range e.Tier {
			m[k] = v
		}
		e.Tier = m
	}
	if e.LifecycleInfo != nil {
		li := *e.LifecycleInfo
		li.Provenance = append([]string(nil), li.Provenance...)
		e.LifecycleInfo = &li
	}
	return e
}

func cloneHLSLProfile(h HLSLProfile) HLSLProfile {
	h.Stages = append([]FeatureStatus(nil), h.Stages...)
	h.Features = append([]FeatureStatus(nil), h.Features...)
	h.Builtins = append([]FeatureStatus(nil), h.Builtins...)
	h.Parity = append([]FeatureStatus(nil), h.Parity...)
	h.EntryPointProvenance = append([]string(nil), h.EntryPointProvenance...)
	h.WrapperProvenance = append([]string(nil), h.WrapperProvenance...)
	h.Provenance = append([]string(nil), h.Provenance...)
	h.FixedInterface.Inputs = append([]string(nil), h.FixedInterface.Inputs...)
	if h.Uniforms.Types != nil {
		m := make(map[string]string, len(h.Uniforms.Types))
		for k, v := range h.Uniforms.Types {
			m[k] = v
		}
		h.Uniforms.Types = m
	}
	if h.Uniforms.Contract != nil {
		c := *h.Uniforms.Contract
		c.RequiredFields = append([]string(nil), c.RequiredFields...)
		c.ExcludedLegacyFields = append([]string(nil), c.ExcludedLegacyFields...)
		c.Provenance = append([]string(nil), c.Provenance...)
		h.Uniforms.Contract = &c
	}
	h.Textures.Provenance = append([]string(nil), h.Textures.Provenance...)
	h.RenderTargets.Provenance = append([]string(nil), h.RenderTargets.Provenance...)
	h.Preprocessor.Directives = append([]string(nil), h.Preprocessor.Directives...)
	h.Preprocessor.SystemIncludeRoots = append([]string(nil), h.Preprocessor.SystemIncludeRoots...)
	h.Preprocessor.Provenance = append([]string(nil), h.Preprocessor.Provenance...)
	if h.Toolchain.KnownHashes != nil {
		m := make(map[string]string, len(h.Toolchain.KnownHashes))
		for k, v := range h.Toolchain.KnownHashes {
			m[k] = v
		}
		h.Toolchain.KnownHashes = m
	}
	h.Toolchain.UnknownFields = append([]string(nil), h.Toolchain.UnknownFields...)
	if len(h.RuleIDMappings) > 0 {
		m := make([]HLSLRuleIDMapping, len(h.RuleIDMappings))
		for i := range h.RuleIDMappings {
			m[i] = cloneHLSLRuleMapping(h.RuleIDMappings[i])
		}
		h.RuleIDMappings = m
	}
	if h.Language != nil {
		m := make(map[string]any, len(h.Language))
		for k, v := range h.Language {
			m[k] = v
		}
		h.Language = m
	}
	return h
}

func cloneLayoutProfile(l LayoutProfile) LayoutProfile {
	l.Layouts = append([]string(nil), l.Layouts...)
	l.GameRootMarkers = append([]string(nil), l.GameRootMarkers...)
	l.CandidateMarkers = append([]string(nil), l.CandidateMarkers...)
	l.BuiltinExclusions = append([]string(nil), l.BuiltinExclusions...)
	l.NativeExtensions = append([]string(nil), l.NativeExtensions...)
	l.Markers = append([]string(nil), l.Markers...)
	l.Provenance = append([]string(nil), l.Provenance...)
	if l.FileRoles != nil {
		m := make(map[string]string, len(l.FileRoles))
		for k, v := range l.FileRoles {
			m[k] = v
		}
		l.FileRoles = m
	}
	if l.LanguageExtensions != nil {
		m := make(map[string][]string, len(l.LanguageExtensions))
		for k, v := range l.LanguageExtensions {
			m[k] = append([]string(nil), v...)
		}
		l.LanguageExtensions = m
	}
	if l.SpecialFiles != nil {
		m := make(map[string]string, len(l.SpecialFiles))
		for k, v := range l.SpecialFiles {
			m[k] = v
		}
		l.SpecialFiles = m
	}
	if l.ConfigPlacement != nil {
		m := make(map[string]any, len(l.ConfigPlacement))
		for k, v := range l.ConfigPlacement {
			m[k] = v
		}
		l.ConfigPlacement = m
	}
	return l
}
