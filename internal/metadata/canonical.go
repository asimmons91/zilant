package metadata

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CanonicalJSON serializes v deterministically with object keys sorted
// recursively and deterministic formatting (2-space indentation when pretty).
func CanonicalJSON(v any, pretty bool) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := writeCanonicalValue(&buf, generic, pretty, 0); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeCanonicalValue(buf *bytes.Buffer, v any, pretty bool, depth int) error {
	switch val := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if val {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case json.Number:
		buf.WriteString(val.String())
	case string:
		b, err := marshalString(val)
		if err != nil {
			return err
		}
		buf.Write(b)
	case []any:
		if len(val) == 0 {
			buf.WriteString("[]")
			return nil
		}
		buf.WriteByte('[')
		for i, item := range val {
			if i > 0 {
				buf.WriteByte(',')
			}
			if pretty {
				buf.WriteByte('\n')
				buf.WriteString(strings.Repeat("  ", depth+1))
			}
			if err := writeCanonicalValue(buf, item, pretty, depth+1); err != nil {
				return err
			}
		}
		if pretty {
			buf.WriteByte('\n')
			buf.WriteString(strings.Repeat("  ", depth))
		}
		buf.WriteByte(']')
	case map[string]any:
		if len(val) == 0 {
			buf.WriteString("{}")
			return nil
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			if pretty {
				buf.WriteByte('\n')
				buf.WriteString(strings.Repeat("  ", depth+1))
			}
			kb, err := marshalString(k)
			if err != nil {
				return err
			}
			buf.Write(kb)
			buf.WriteByte(':')
			if pretty {
				buf.WriteByte(' ')
			}
			if err := writeCanonicalValue(buf, val[k], pretty, depth+1); err != nil {
				return err
			}
		}
		if pretty {
			buf.WriteByte('\n')
			buf.WriteString(strings.Repeat("  ", depth))
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("unsupported canonical JSON value %T", v)
	}
	return nil
}

func marshalString(s string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b, nil
}

// NormalizePack sorts non-semantic collections into canonical order.
func NormalizePack(p *Pack) {
	sort.Slice(p.Tiers, func(i, j int) bool { return p.Tiers[i].ID < p.Tiers[j].ID })
	for i := range p.Tiers {
		p.Tiers[i].Kind = strings.TrimSpace(p.Tiers[i].Kind)
	}
	sort.Slice(p.ConfigSchemas, func(i, j int) bool { return p.ConfigSchemas[i].ID < p.ConfigSchemas[j].ID })
	for i := range p.ConfigSchemas {
		sort.Slice(p.ConfigSchemas[i].Keys, func(a, b int) bool {
			return p.ConfigSchemas[i].Keys[a].Name < p.ConfigSchemas[i].Keys[b].Name
		})
		for j := range p.ConfigSchemas[i].Keys {
			k := &p.ConfigSchemas[i].Keys[j]
			sort.Strings(k.Allowed)
			sort.Strings(k.Provenance)
		}
		sort.Slice(p.ConfigSchemas[i].Suggestions, func(a, b int) bool {
			return p.ConfigSchemas[i].Suggestions[a].From < p.ConfigSchemas[i].Suggestions[b].From
		})
		for j := range p.ConfigSchemas[i].Suggestions {
			sort.Strings(p.ConfigSchemas[i].Suggestions[j].Provenance)
		}
		sort.Slice(p.ConfigSchemas[i].DerivedKeys, func(a, b int) bool {
			return p.ConfigSchemas[i].DerivedKeys[a].Name < p.ConfigSchemas[i].DerivedKeys[b].Name
		})
		for j := range p.ConfigSchemas[i].DerivedKeys {
			sort.Strings(p.ConfigSchemas[i].DerivedKeys[j].Provenance)
		}
		sort.Strings(p.ConfigSchemas[i].Ambiguities)
		sort.Strings(p.ConfigSchemas[i].Provenance)
	}
	sort.Slice(p.AssetRegistry.Kinds, func(i, j int) bool {
		if p.AssetRegistry.Kinds[i].Kind != p.AssetRegistry.Kinds[j].Kind {
			return p.AssetRegistry.Kinds[i].Kind < p.AssetRegistry.Kinds[j].Kind
		}
		return strings.Join(p.AssetRegistry.Kinds[i].Extensions, ",") < strings.Join(p.AssetRegistry.Kinds[j].Extensions, ",")
	})
	for i := range p.AssetRegistry.Kinds {
		sort.Strings(p.AssetRegistry.Kinds[i].Extensions)
		sort.Strings(p.AssetRegistry.Kinds[i].Capabilities)
		sort.Slice(p.AssetRegistry.Kinds[i].Suffixes, func(a, b int) bool {
			return p.AssetRegistry.Kinds[i].Suffixes[a].Suffix < p.AssetRegistry.Kinds[i].Suffixes[b].Suffix
		})
		for j := range p.AssetRegistry.Kinds[i].Suffixes {
			sort.Strings(p.AssetRegistry.Kinds[i].Suffixes[j].Capabilities)
			sort.Strings(p.AssetRegistry.Kinds[i].Suffixes[j].Provenance)
		}
		sort.Strings(p.AssetRegistry.Kinds[i].Provenance)
	}
	sort.Strings(p.AssetRegistry.Provenance)

	sortFeatureStatuses(p.HLSL.Stages)
	sortFeatureStatuses(p.HLSL.Features)
	sortFeatureStatuses(p.HLSL.Builtins)
	sortFeatureStatuses(p.HLSL.Parity)
	sort.Strings(p.HLSL.EntryPointProvenance)
	sort.Strings(p.HLSL.WrapperProvenance)
	sort.Strings(p.HLSL.Provenance)
	sort.Strings(p.HLSL.Textures.Provenance)
	sort.Strings(p.HLSL.RenderTargets.Provenance)
	sort.Strings(p.HLSL.Preprocessor.Directives)
	sort.Strings(p.HLSL.Preprocessor.SystemIncludeRoots)
	sort.Strings(p.HLSL.Preprocessor.Provenance)
	sort.Strings(p.HLSL.Toolchain.UnknownFields)
	sort.Slice(p.HLSL.RuleIDMappings, func(i, j int) bool {
		return p.HLSL.RuleIDMappings[i].Legacy < p.HLSL.RuleIDMappings[j].Legacy
	})
	for i := range p.HLSL.RuleIDMappings {
		sort.Strings(p.HLSL.RuleIDMappings[i].Provenance)
	}
	if p.HLSL.Uniforms.Contract != nil {
		sort.Strings(p.HLSL.Uniforms.Contract.ExcludedLegacyFields)
		sort.Strings(p.HLSL.Uniforms.Contract.Provenance)
	}

	sort.Strings(p.Layout.Layouts)
	sort.Strings(p.Layout.GameRootMarkers)
	sort.Strings(p.Layout.CandidateMarkers)
	sort.Strings(p.Layout.BuiltinExclusions)
	sort.Strings(p.Layout.NativeExtensions)
	sort.Strings(p.Layout.Markers)
	sort.Strings(p.Layout.Provenance)
	for lang, exts := range p.Layout.LanguageExtensions {
		sort.Strings(exts)
		p.Layout.LanguageExtensions[lang] = exts
	}
	sort.Slice(p.API.Entities, func(i, j int) bool { return p.API.Entities[i].ID < p.API.Entities[j].ID })
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		sort.Strings(e.Aliases)
		sort.Strings(e.Provenance)
		sort.Slice(e.Annotations, func(a, b int) bool {
			x, y := e.Annotations[a], e.Annotations[b]
			if x.Target != y.Target {
				return x.Target < y.Target
			}
			if x.AssetKind != y.AssetKind {
				return x.AssetKind < y.AssetKind
			}
			if x.Direction != y.Direction {
				return x.Direction < y.Direction
			}
			if x.Resolver != y.Resolver {
				return x.Resolver < y.Resolver
			}
			return x.ID < y.ID
		})
		for j := range e.Annotations {
			sort.Strings(e.Annotations[j].Provenance)
		}
		if e.Contract != nil {
			normalizeCallableSignature(&e.Contract.CallableSignature)
			for j := range e.Contract.Overloads {
				normalizeCallableSignature(&e.Contract.Overloads[j])
			}
			for j := range e.Contract.Variants {
				normalizeCallableSignature(&e.Contract.Variants[j])
			}
		}
	}
	sort.Slice(p.API.Mappings, func(i, j int) bool {
		if p.API.Mappings[i].Ref != p.API.Mappings[j].Ref {
			return p.API.Mappings[i].Ref < p.API.Mappings[j].Ref
		}
		return strings.Join(p.API.Mappings[i].Targets, ",") < strings.Join(p.API.Mappings[j].Targets, ",")
	})
	for i := range p.API.Mappings {
		sort.Strings(p.API.Mappings[i].Targets)
	}
	sort.Slice(p.API.NativeOverlays, func(i, j int) bool {
		return p.API.NativeOverlays[i].EntityID < p.API.NativeOverlays[j].EntityID
	})
	sort.Slice(p.API.AssetAnnotations, func(i, j int) bool {
		a, b := p.API.AssetAnnotations[i], p.API.AssetAnnotations[j]
		if a.EntityID != b.EntityID {
			return a.EntityID < b.EntityID
		}
		if a.Target != b.Target {
			return a.Target < b.Target
		}
		if a.AssetKind != b.AssetKind {
			return a.AssetKind < b.AssetKind
		}
		if a.Direction != b.Direction {
			return a.Direction < b.Direction
		}
		if a.Resolver != b.Resolver {
			return a.Resolver < b.Resolver
		}
		return a.ID < b.ID
	})
	for i := range p.API.AssetAnnotations {
		sort.Strings(p.API.AssetAnnotations[i].Provenance)
	}
	sort.Slice(p.API.Schemas, func(i, j int) bool { return p.API.Schemas[i].ID < p.API.Schemas[j].ID })
	for i := range p.API.Schemas {
		sc := &p.API.Schemas[i]
		if sc.Kind == "hash" {
			sort.Slice(sc.Fields, func(a, b int) bool {
				if sc.Fields[a].Name != sc.Fields[b].Name {
					return sc.Fields[a].Name < sc.Fields[b].Name
				}
				return sc.Fields[a].ID < sc.Fields[b].ID
			})
			for j := range sc.Fields {
				normalizeSchemaField(&sc.Fields[j])
			}
		} else if sc.Kind == "tuple" {
			sort.Slice(sc.Tuple, func(a, b int) bool {
				ai, bi := 0, 0
				if sc.Tuple[a].Index != nil {
					ai = *sc.Tuple[a].Index
				}
				if sc.Tuple[b].Index != nil {
					bi = *sc.Tuple[b].Index
				}
				if ai != bi {
					return ai < bi
				}
				return sc.Tuple[a].ID < sc.Tuple[b].ID
			})
			for j := range sc.Tuple {
				normalizeSchemaField(&sc.Tuple[j])
			}
		} else if sc.Items != nil {
			normalizeSchemaField(sc.Items)
		}
		if sc.AdditionalKeys == "" && sc.Kind == "hash" {
			sc.AdditionalKeys = "unknown"
		}
		sort.Strings(sc.Provenance)
	}
	sort.Slice(p.API.Enums, func(i, j int) bool { return p.API.Enums[i].ID < p.API.Enums[j].ID })
	for i := range p.API.Enums {
		sort.Slice(p.API.Enums[i].Values, func(a, b int) bool { return p.API.Enums[i].Values[a].Value < p.API.Enums[i].Values[b].Value })
		sort.Strings(p.API.Enums[i].Provenance)
	}
	sort.Slice(p.API.SourceResolvers, func(i, j int) bool { return p.API.SourceResolvers[i].ID < p.API.SourceResolvers[j].ID })
	for i := range p.API.SourceResolvers {
		sort.Strings(p.API.SourceResolvers[i].Extensions)
		sort.Strings(p.API.SourceResolvers[i].Provenance)
	}
	sort.Slice(p.API.Gaps, func(i, j int) bool { return p.API.Gaps[i].ID < p.API.Gaps[j].ID })
	normalizeRBS(&p.RBS)
	sort.Slice(p.Language.PatchSeries, func(i, j int) bool {
		ni, nj := languagePatchOrder(p.Language.PatchSeries[i].Name), languagePatchOrder(p.Language.PatchSeries[j].Name)
		if ni != nj {
			return ni < nj
		}
		return p.Language.PatchSeries[i].Name < p.Language.PatchSeries[j].Name
	})
	sort.Slice(p.Language.GrammarDeltas, func(i, j int) bool { return p.Language.GrammarDeltas[i].ID < p.Language.GrammarDeltas[j].ID })
	for i := range p.Language.GrammarDeltas {
		sort.Strings(p.Language.GrammarDeltas[i].PatchRefs)
		sort.Strings(p.Language.GrammarDeltas[i].Provenance)
	}
	sort.Slice(p.Language.DivergentSyntax, func(i, j int) bool { return p.Language.DivergentSyntax[i].ID < p.Language.DivergentSyntax[j].ID })
	for i := range p.Language.DivergentSyntax {
		sort.Strings(p.Language.DivergentSyntax[i].Provenance)
	}
	sort.Strings(p.Language.Unresolved)
	sort.Strings(p.Language.Provenance)
	sort.Slice(p.Rules, func(i, j int) bool { return p.Rules[i].ID < p.Rules[j].ID })
	for i := range p.Rules {
		sort.Strings(p.Rules[i].Capabilities)
		sort.Strings(p.Rules[i].Provenance)
	}
	sortCuration(&p.Curation)
	sort.Slice(p.TierSignals, func(i, j int) bool { return p.TierSignals[i].ID < p.TierSignals[j].ID })
	sort.Slice(p.Coverage, func(i, j int) bool { return p.Coverage[i].Area < p.Coverage[j].Area })
	for i := range p.Coverage {
		sort.Strings(p.Coverage[i].Notes)
	}
}

func sortFeatureStatuses(s []FeatureStatus) {
	sort.Slice(s, func(i, j int) bool { return s[i].Name < s[j].Name })
}

func normalizeRBS(r *RBSCatalog) {
	sort.Strings(r.InlineRBS.Sources)
	sort.Strings(r.InlineRBS.DiagnosticCodes)
	sort.Strings(r.InlineRBS.Provenance)
	sort.Strings(r.Provenance)

	cp := &r.CoreProfile
	sort.Slice(cp.PatchSeries, func(i, j int) bool {
		ni, nj := languagePatchOrder(cp.PatchSeries[i].Name), languagePatchOrder(cp.PatchSeries[j].Name)
		if ni != nj {
			return ni < nj
		}
		return cp.PatchSeries[i].Name < cp.PatchSeries[j].Name
	})
	sort.Slice(cp.Inventory, func(i, j int) bool { return cp.Inventory[i].Kind < cp.Inventory[j].Kind })
	for i := range cp.Inventory {
		entities := cp.Inventory[i].Entities
		sort.Slice(entities, func(a, b int) bool { return entities[a].ID < entities[b].ID })
		for j := range entities {
			e := &entities[j]
			sort.Strings(e.Aliases)
			sort.Strings(e.PatchRefs)
			sort.Slice(e.Provenance, func(a, b int) bool {
				if e.Provenance[a].Kind != e.Provenance[b].Kind {
					return e.Provenance[a].Kind < e.Provenance[b].Kind
				}
				if e.Provenance[a].Ref != e.Provenance[b].Ref {
					return e.Provenance[a].Ref < e.Provenance[b].Ref
				}
				return e.Provenance[a].Note < e.Provenance[b].Note
			})
		}
	}
	sort.Slice(cp.PatchChanged, func(i, j int) bool { return cp.PatchChanged[i].EntityID < cp.PatchChanged[j].EntityID })
	for i := range cp.PatchChanged {
		sort.Strings(cp.PatchChanged[i].PatchRefs)
	}
	sort.Strings(cp.Provenance)
	if cp.Coverage.ByKind == nil {
		cp.Coverage.ByKind = map[string]CoreStatusCounts{}
	}

	packs := r.SignaturePacks
	sort.Slice(packs, func(i, j int) bool { return packs[i].ID < packs[j].ID })
	for i := range packs {
		sp := &packs[i]
		sort.Strings(sp.Capabilities)
		sort.Strings(sp.Provenance)
		sort.Slice(sp.Layers, func(a, b int) bool {
			if sp.Layers[a].Order != sp.Layers[b].Order {
				return sp.Layers[a].Order < sp.Layers[b].Order
			}
			return sp.Layers[a].ID < sp.Layers[b].ID
		})
		for li := range sp.Layers {
			l := &sp.Layers[li]
			sort.Slice(l.SourceFiles, func(a, b int) bool { return l.SourceFiles[a].Path < l.SourceFiles[b].Path })
			sort.Slice(l.Declarations, func(a, b int) bool { return l.Declarations[a].ID < l.Declarations[b].ID })
			for di := range l.Declarations {
				sort.Strings(l.Declarations[di].Aliases)
			}
			sort.Strings(l.Provenance)
		}
		sort.Slice(sp.Attribution, func(a, b int) bool {
			if sp.Attribution[a].Subject != sp.Attribution[b].Subject {
				return sp.Attribution[a].Subject < sp.Attribution[b].Subject
			}
			return sp.Attribution[a].License < sp.Attribution[b].License
		})
	}
	j := &r.Joins
	sort.Slice(j.Owners, func(i, k int) bool { return j.Owners[i].Name < j.Owners[k].Name })
	for i := range j.Owners {
		sort.Strings(j.Owners[i].Provenance)
	}
	sort.Slice(j.Rows, func(i, k int) bool { return j.Rows[i].ID < j.Rows[k].ID })
	for i := range j.Rows {
		sort.Strings(j.Rows[i].Provenance)
	}
	if j.Coverage.BySourceKind == nil {
		j.Coverage.BySourceKind = map[string]RBSJoinStatusCounts{}
	}
	sort.Strings(j.Provenance)
}

// ComputeContentHash computes the canonical content SHA-256 for a pack with
// ContentSHA256 omitted from the digest.
func ComputeContentHash(p Pack) (string, error) {
	p.ContentSHA256 = ""
	NormalizePack(&p)
	b, err := CanonicalJSON(p, false)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// SealPack normalizes, computes, and sets ContentSHA256.
func SealPack(p *Pack) error {
	NormalizePack(p)
	h, err := ComputeContentHash(*p)
	if err != nil {
		return err
	}
	p.ContentSHA256 = h
	return nil
}

// MarshalCanonical returns pretty 2-space canonical JSON including contentSha256.
func (p Pack) MarshalCanonical() ([]byte, error) {
	cp := p
	NormalizePack(&cp)
	return CanonicalJSON(cp, true)
}

var _ = strconv.IntSize

func languagePatchOrder(name string) int {
	i := strings.LastIndex(name, "-")
	if i < 0 || i+1 >= len(name) {
		return 1 << 30
	}
	s := strings.TrimSuffix(name[i+1:], ".patch")
	n, err := strconv.Atoi(s)
	if err != nil {
		return 1 << 30
	}
	return n
}

func normalizeCallableSignature(sig *CallableSignature) {
	if sig == nil {
		return
	}
	sort.Strings(sig.Provenance)
	for _, list := range [][]CallableParameter{sig.Parameters, sig.PositionalRequired, sig.PositionalOptional, sig.KeywordRequired, sig.KeywordOptional} {
		for i := range list {
			sort.Strings(list[i].Provenance)
		}
	}
	for _, param := range []*CallableParameter{sig.RestPositional, sig.RestKeyword, sig.Block} {
		if param != nil {
			sort.Strings(param.Provenance)
		}
	}
}

func normalizeSchemaField(f *SchemaField) {
	if f == nil {
		return
	}
	sort.Strings(f.Aliases)
	sort.Strings(f.Provenance)
}

func sortCuration(c *CurationMetadata) {
	sort.Slice(c.Gaps, func(i, j int) bool { return c.Gaps[i].ID < c.Gaps[j].ID })
	for i := range c.Gaps {
		sort.Strings(c.Gaps[i].Consumers)
		sort.Strings(c.Gaps[i].Provenance)
	}
	sort.Slice(c.AbsenceJoins, func(i, j int) bool { return c.AbsenceJoins[i].ID < c.AbsenceJoins[j].ID })
	for i := range c.AbsenceJoins {
		sort.Strings(c.AbsenceJoins[i].Provenance)
	}
	sort.Slice(c.UnannotatedCandidates, func(i, j int) bool {
		if c.UnannotatedCandidates[i].EntityID != c.UnannotatedCandidates[j].EntityID {
			return c.UnannotatedCandidates[i].EntityID < c.UnannotatedCandidates[j].EntityID
		}
		return c.UnannotatedCandidates[i].Target < c.UnannotatedCandidates[j].Target
	})
	for i := range c.UnannotatedCandidates {
		sort.Strings(c.UnannotatedCandidates[i].Provenance)
	}
	sort.Slice(c.StaleLeads, func(i, j int) bool { return c.StaleLeads[i].Ref < c.StaleLeads[j].Ref })
	for i := range c.StaleLeads {
		sort.Strings(c.StaleLeads[i].Provenance)
	}
	sort.Strings(c.Notes)
	sort.Strings(c.Provenance)
}
