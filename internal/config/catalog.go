package config

import (
	"sort"

	"github.com/asimmons91/zilant/internal/metadata"
)

// OptionSchema describes a rule option accepted by the injected rule catalog.
type OptionSchema struct {
	Type    string // bool|int|number|string|enum|string-list
	Allowed []string
	Min     *int
	Max     *int
}

// RuleCatalog is the injectable rule metadata source used by config validation.
type RuleCatalog interface {
	HasRule(id string) bool
	RuleIDs() []string
	RuleOptionSchema(id string) (map[string]OptionSchema, bool)
}

// OptionRuleCatalog is a deterministic in-memory catalog for tests and callers.
type OptionRuleCatalog struct {
	Rules map[string]map[string]OptionSchema
}

func (c OptionRuleCatalog) HasRule(id string) bool {
	if c.Rules == nil {
		return false
	}
	_, ok := c.Rules[id]
	return ok
}

func (c OptionRuleCatalog) RuleIDs() []string {
	out := make([]string, 0, len(c.Rules))
	for id := range c.Rules {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (c OptionRuleCatalog) RuleOptionSchema(id string) (map[string]OptionSchema, bool) {
	if c.Rules == nil {
		return nil, false
	}
	s, ok := c.Rules[id]
	return s, ok
}

type metadataCatalog struct {
	reg *metadata.Registry
}

// CatalogFromMetadata adapts the F05 metadata registry to F04's rule catalog interface.
func CatalogFromMetadata(reg *metadata.Registry) RuleCatalog {
	return metadataCatalog{reg: reg}
}

func (c metadataCatalog) configurableRule(id string) (metadata.RuleMetadata, bool) {
	if c.reg == nil {
		return metadata.RuleMetadata{}, false
	}
	rule, ok := c.reg.Rule(id)
	if !ok || rule.Provider != "lint" || rule.Kind == "infrastructure" {
		return metadata.RuleMetadata{}, false
	}
	return rule, true
}

func (c metadataCatalog) HasRule(id string) bool {
	_, ok := c.configurableRule(id)
	return ok
}

// NonConfigurableRule reports metadata rules that exist for CLI filters/SARIF
// but cannot be configured through [lint.rules] (e.g. provider syntax rules).
func (c metadataCatalog) NonConfigurableRule(id string) bool {
	if c.reg == nil {
		return false
	}
	rule, ok := c.reg.Rule(id)
	if !ok {
		return false
	}
	return rule.Provider != "lint" || rule.Kind == "infrastructure"
}

// RuleProvider returns the metadata provider for a known rule ID.
func (c metadataCatalog) RuleProvider(id string) string {
	if c.reg == nil {
		return ""
	}
	rule, ok := c.reg.Rule(id)
	if !ok {
		return ""
	}
	return rule.Provider
}

func (c metadataCatalog) RuleKind(id string) string {
	if c.reg == nil {
		return ""
	}
	rule, ok := c.reg.Rule(id)
	if !ok {
		return ""
	}
	return rule.Kind
}

func (c metadataCatalog) RuleIDs() []string {
	if c.reg == nil {
		return nil
	}
	var out []string
	for _, id := range c.reg.RuleIDs() {
		if _, ok := c.configurableRule(id); ok {
			out = append(out, id)
		}
	}
	return out
}

func (c metadataCatalog) RuleOptionSchema(id string) (map[string]OptionSchema, bool) {
	if c.reg == nil {
		return nil, false
	}
	rule, ok := c.configurableRule(id)
	if !ok {
		return nil, false
	}
	out := map[string]OptionSchema{}
	for name, os := range rule.OptionSchemas {
		out[name] = OptionSchema{Type: os.Type, Allowed: append([]string(nil), os.Allowed...), Min: os.Minimum, Max: os.Maximum}
	}
	return out, true
}

// NullCatalog rejects every rule ID; useful when no catalog is available.
type NullCatalog struct{}

func (NullCatalog) HasRule(string) bool                                     { return false }
func (NullCatalog) RuleIDs() []string                                       { return nil }
func (NullCatalog) RuleOptionSchema(string) (map[string]OptionSchema, bool) { return nil, false }
