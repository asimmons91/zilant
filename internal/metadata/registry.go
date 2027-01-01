package metadata

import (
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/zilant/internal/version"
)

//go:embed packs/*.json
var embeddedPacks embed.FS

type Registry struct {
	packs     []Pack
	byID      map[string]*Pack
	byNumeric map[string]*Pack
	byProfile map[string]*Registry
	entities  map[string]*APIEntity
	aliases   map[string]string
	rules     map[string]*RuleMetadata
	tiers     map[string]*TierCapability
	configs   map[string]*ConfigSchema
	assetExt  map[string][]AssetKindRule
	query     *queryIndex
}

var (
	embeddedOnce sync.Once
	embeddedReg  *Registry
	embeddedErr  error
)

// Default returns the immutable registry loaded from embedded committed packs.
func Default() (*Registry, error) {
	embeddedOnce.Do(func() {
		embeddedReg, embeddedErr = LoadEmbedded()
	})
	return embeddedReg, embeddedErr
}

// LoadEmbedded loads all embedded committed canonical packs.
func LoadEmbedded() (*Registry, error) {
	entries, err := embeddedPacks.ReadDir("packs")
	if err != nil {
		return nil, fmt.Errorf("read embedded metadata packs: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var raw [][]byte
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := embeddedPacks.ReadFile(path.Join("packs", e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read embedded pack %s: %w", e.Name(), err)
		}
		raw = append(raw, b)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("no embedded metadata packs found")
	}
	return LoadPacks(raw)
}

// LoadPacks strictly decodes, validates, verifies hashes, and indexes packs.
// Convenience lookups on the returned Registry use the newest bundled profile;
// ForProfile returns an immutable single-profile view for exact-profile
// consumers (F07/F17/F19/F27–F36).
func LoadPacks(raw [][]byte) (*Registry, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("no metadata packs supplied")
	}
	var packs []Pack
	numericSeen := map[string]string{}
	for i, b := range raw {
		var p Pack
		if err := DecodeStrict(b, &p, false); err != nil {
			return nil, fmt.Errorf("decode metadata pack %d: %w", i, err)
		}
		if err := ValidatePack(&p); err != nil {
			return nil, fmt.Errorf("validate metadata pack %q: %w", p.ProfileID, err)
		}
		v, _ := version.Parse(p.ReleaseVersion)
		key := NumericKey(v)
		if prev, dup := numericSeen[key]; dup {
			return nil, fmt.Errorf("duplicate numeric profile version %q (%s and %s)", p.ReleaseVersion, prev, p.ProfileID)
		}
		numericSeen[key] = p.ProfileID
		packs = append(packs, p)
	}
	sort.Slice(packs, func(i, j int) bool {
		vi, _ := version.Parse(packs[i].ReleaseVersion)
		vj, _ := version.Parse(packs[j].ReleaseVersion)
		return vi.Compare(vj) < 0
	})
	byID := map[string]*Pack{}
	byNumeric := map[string]*Pack{}
	for i := range packs {
		p := &packs[i]
		if _, dup := byID[p.ProfileID]; dup {
			return nil, fmt.Errorf("duplicate profile ID %q", p.ProfileID)
		}
		byID[p.ProfileID] = p
		v, _ := version.Parse(p.ReleaseVersion)
		byNumeric[NumericKey(v)] = p
	}
	latest := packs[len(packs)-1]
	reg := &Registry{
		packs:     packs,
		byID:      byID,
		byNumeric: byNumeric,
		byProfile: map[string]*Registry{},
	}
	if err := indexRegistryPack(reg, &latest); err != nil {
		return nil, fmt.Errorf("index newest metadata profile %q: %w", latest.ProfileID, err)
	}
	for i := range packs {
		p := packs[i]
		view := &Registry{
			packs:     []Pack{p},
			byID:      map[string]*Pack{},
			byNumeric: map[string]*Pack{},
			byProfile: map[string]*Registry{},
		}
		view.byID[p.ProfileID] = &view.packs[0]
		v, _ := version.Parse(p.ReleaseVersion)
		view.byNumeric[NumericKey(v)] = &view.packs[0]
		if err := indexRegistryPack(view, &view.packs[0]); err != nil {
			return nil, fmt.Errorf("index metadata profile %q: %w", p.ProfileID, err)
		}
		view.byProfile[p.ProfileID] = view
		reg.byProfile[p.ProfileID] = view
	}
	return reg, nil
}

// ForProfile returns an immutable single-profile Registry view for exact
// profile-scoped queries.
func (r *Registry) ForProfile(profileID string) (*Registry, bool) {
	if r == nil {
		return nil, false
	}
	if view, ok := r.byProfile[profileID]; ok {
		return view, true
	}
	return nil, false
}

// QueriesFor is an alias for ForProfile kept for consumer discoverability.
func (r *Registry) QueriesFor(profileID string) (*Registry, bool) {
	return r.ForProfile(profileID)
}

func indexRegistryPack(reg *Registry, p *Pack) error {
	reg.entities = map[string]*APIEntity{}
	reg.aliases = map[string]string{}
	reg.rules = map[string]*RuleMetadata{}
	reg.tiers = map[string]*TierCapability{}
	reg.configs = map[string]*ConfigSchema{}
	reg.assetExt = map[string][]AssetKindRule{}
	for i := range p.API.Entities {
		entity := p.API.Entities[i]
		if _, exists := reg.entities[entity.ID]; !exists {
			reg.entities[entity.ID] = &entity
		}
		for _, alias := range entity.Aliases {
			if _, exists := reg.aliases[alias]; !exists {
				reg.aliases[alias] = entity.ID
			}
		}
	}
	for i := range p.Rules {
		rule := p.Rules[i]
		if _, exists := reg.rules[rule.ID]; !exists {
			reg.rules[rule.ID] = &rule
		}
	}
	for i := range p.Tiers {
		tier := p.Tiers[i]
		if _, exists := reg.tiers[tier.ID]; !exists {
			reg.tiers[tier.ID] = &tier
		}
	}
	for i := range p.ConfigSchemas {
		schema := p.ConfigSchemas[i]
		if _, exists := reg.configs[schema.ID]; !exists {
			reg.configs[schema.ID] = &schema
		}
	}
	for _, k := range p.AssetRegistry.Kinds {
		for _, ext := range k.Extensions {
			reg.assetExt[ext] = append(reg.assetExt[ext], k)
		}
	}
	for ext := range reg.assetExt {
		sort.Slice(reg.assetExt[ext], func(i, j int) bool {
			a, b := reg.assetExt[ext][i], reg.assetExt[ext][j]
			if a.Kind != b.Kind {
				return a.Kind < b.Kind
			}
			return a.Status < b.Status
		})
	}
	idx, err := buildQueryIndex(p)
	if err != nil {
		return err
	}
	reg.query = idx
	return nil
}

// NumericKey returns a canonical numeric ordering key independent of trailing
// zero components.
func NumericKey(v version.Version) string {
	parts := append([]int(nil), v.Parts...)
	for len(parts) > 1 && parts[len(parts)-1] == 0 {
		parts = parts[:len(parts)-1]
	}
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = fmt.Sprintf("%08d", p)
	}
	return strings.Join(out, ".")
}

func (r *Registry) Profiles() []Pack {
	out := make([]Pack, len(r.packs))
	copy(out, r.packs)
	return out
}

func (r *Registry) ProfileByID(id string) (*Pack, bool) {
	if r == nil {
		return nil, false
	}
	p, ok := r.byID[id]
	if !ok {
		return nil, false
	}
	cp := *p
	return &cp, true
}

func (r *Registry) ProfileByVersion(v version.Version) (*Pack, bool) {
	if r == nil {
		return nil, false
	}
	p, ok := r.byNumeric[NumericKey(v)]
	if !ok {
		return nil, false
	}
	cp := *p
	return &cp, true
}

func (r *Registry) Newest() *Pack {
	if r == nil || len(r.packs) == 0 {
		return nil
	}
	cp := r.packs[len(r.packs)-1]
	return &cp
}

func (r *Registry) Oldest() *Pack {
	if r == nil || len(r.packs) == 0 {
		return nil
	}
	cp := r.packs[0]
	return &cp
}

// Floor returns the highest bundled profile <= target, clamping to oldest/newest.
// matchKind is "floor", "oldest-edge", or "newest-edge".
func (r *Registry) Floor(v version.Version) (*Pack, string, bool) {
	if r == nil || len(r.packs) == 0 {
		return nil, "", false
	}
	oldestV, _ := version.Parse(r.packs[0].ReleaseVersion)
	if v.Compare(oldestV) < 0 {
		cp := r.packs[0]
		return &cp, "oldest-edge", true
	}
	newestV, _ := version.Parse(r.packs[len(r.packs)-1].ReleaseVersion)
	if v.Compare(newestV) > 0 {
		cp := r.packs[len(r.packs)-1]
		return &cp, "newest-edge", true
	}
	var selected *Pack
	for i := range r.packs {
		pv, _ := version.Parse(r.packs[i].ReleaseVersion)
		if pv.Compare(v) <= 0 {
			selected = &r.packs[i]
		}
	}
	if selected == nil {
		cp := r.packs[0]
		return &cp, "oldest-edge", true
	}
	cp := *selected
	return &cp, "floor", true
}

func (r *Registry) Entity(id string) (APIEntity, bool) {
	if r == nil {
		return APIEntity{}, false
	}
	if e, ok := r.entities[id]; ok {
		return cloneAPIEntity(*e), true
	}
	if canonical, ok := r.aliases[id]; ok {
		if e, ok := r.entities[canonical]; ok {
			return cloneAPIEntity(*e), true
		}
	}
	return APIEntity{}, false
}

// ResolveAlias maps a canonical ID or alias to its canonical entity.
func (r *Registry) ResolveAlias(name string) (canonical string, entity APIEntity, ok bool) {
	if r == nil {
		return "", APIEntity{}, false
	}
	if e, exists := r.entities[name]; exists {
		return e.ID, cloneAPIEntity(*e), true
	}
	if canonical, exists := r.aliases[name]; exists {
		if e, exists := r.entities[canonical]; exists {
			return canonical, cloneAPIEntity(*e), true
		}
	}
	return "", APIEntity{}, false
}

func (r *Registry) Rule(id string) (RuleMetadata, bool) {
	if r == nil {
		return RuleMetadata{}, false
	}
	rule, ok := r.rules[id]
	if !ok {
		return RuleMetadata{}, false
	}
	return *rule, true
}

func (r *Registry) HasRule(id string) bool {
	_, ok := r.Rule(id)
	return ok
}

func (r *Registry) RuleIDs() []string {
	out := make([]string, 0, len(r.rules))
	for id := range r.rules {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (r *Registry) TierCapability(id string) (TierCapability, bool) {
	if r == nil {
		return TierCapability{}, false
	}
	t, ok := r.tiers[id]
	if !ok {
		return TierCapability{}, false
	}
	return cloneTier(*t), true
}

func (r *Registry) ConfigSchema(id string) (ConfigSchema, bool) {
	if r == nil {
		return ConfigSchema{}, false
	}
	cs, ok := r.configs[id]
	if !ok {
		return ConfigSchema{}, false
	}
	return cloneConfigSchema(*cs), true
}

// AssetKindForExtension returns the highest-status registry rule for ext.
func (r *Registry) AssetKindForExtension(ext string) (AssetKindRule, bool) {
	ext = strings.ToLower(ext)
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if r == nil {
		return AssetKindRule{}, false
	}
	rules := r.assetExt[ext]
	if len(rules) > 0 {
		return cloneAssetKindRule(rules[0]), true
	}
	// Compound observed suffixes (for example .frag.hlsl) classify through the
	// suffix metadata without inventing entries for arbitrary extensions.
	if p := r.Newest(); p != nil {
		var best *AssetKindRule
		var bestSuffix AssetSuffix
		for _, k := range p.AssetRegistry.Kinds {
			for _, s := range k.Suffixes {
				if strings.HasSuffix(ext, strings.ToLower(s.Suffix)) && (best == nil || len(s.Suffix) > len(bestSuffix.Suffix)) {
					rule := cloneAssetKindRule(k)
					rule.Status = s.Status
					rule.Provenance = append([]string(nil), s.Provenance...)
					rule.Reviewer = s.Reviewer
					rule.Capabilities = append([]string(nil), s.Capabilities...)
					rule.Extensions = []string{s.Suffix}
					rule.Suffixes = []AssetSuffix{s}
					best = &rule
					bestSuffix = s
				}
			}
		}
		if best != nil {
			return *best, true
		}
	}
	return AssetKindRule{}, false
}

func cloneAssetKindRule(k AssetKindRule) AssetKindRule {
	k.Extensions = append([]string(nil), k.Extensions...)
	k.Capabilities = append([]string(nil), k.Capabilities...)
	k.Provenance = append([]string(nil), k.Provenance...)
	if len(k.Suffixes) > 0 {
		s := make([]AssetSuffix, len(k.Suffixes))
		for i := range k.Suffixes {
			s[i] = k.Suffixes[i]
			s[i].Capabilities = append([]string(nil), k.Suffixes[i].Capabilities...)
			s[i].Provenance = append([]string(nil), k.Suffixes[i].Provenance...)
		}
		k.Suffixes = s
	}
	return k
}

func (r *Registry) Layout() LayoutProfile {
	if p := r.Newest(); p != nil {
		return cloneLayoutProfile(p.Layout)
	}
	return LayoutProfile{}
}

func (r *Registry) HLSLProfile() HLSLProfile {
	if p := r.Newest(); p != nil {
		return cloneHLSLProfile(p.HLSL)
	}
	return HLSLProfile{}
}

func (r *Registry) TierSignals() []TierSignalDescriptor {
	p := r.Newest()
	if p == nil {
		return nil
	}
	out := make([]TierSignalDescriptor, len(p.TierSignals))
	copy(out, p.TierSignals)
	return out
}

func (r *Registry) SupportedVersions() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.packs))
	for _, p := range r.packs {
		out = append(out, p.ReleaseVersion)
	}
	return out
}
