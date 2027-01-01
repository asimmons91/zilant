// Package config implements the strict zilant.toml schema v1 subsystem:
// adapter-isolated TOML parsing, schema validation with exact source ranges,
// discovery/scope, immutable effective snapshots, overrides, and reload.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

const SchemaVersion = 1

type Source string

const (
	SourceDefault        Source = "default"
	SourceConfig         Source = "config"
	SourceCLI            Source = "cli"
	SourceClientFallback Source = "client-fallback"
)

type Value[T any] struct {
	Value  T
	Source Source
	Set    bool
	Range  diag.Range
}

type KeySource struct {
	KeyPath string
	Source  Source
	Present bool
	Range   diag.Range
	Value   any
}

type RuleConfig struct {
	Severity string
	Options  map[string]any
}

type EngineConfig struct {
	Version Value[string]
	Tier    Value[string]
	SDKPath Value[string]
}

type LintConfig struct {
	Preset Value[string]
	FailOn Value[string]
	Rules  map[string]RuleConfig
}

type FormatterConfig struct {
	PrintWidth                      Value[int]
	IndentWidth                     Value[int]
	IndentWidthSet                  bool
	LineEnding                      Value[string]
	QuoteStyle                      Value[string]
	SpaceInsideArrayLiteralBrackets Value[bool]
	SpaceInsideArrayPercentLiterals Value[bool]
	SpaceInsideHashLiteralBraces    Value[bool]
	SpaceInsideBlockBraces          Value[bool]
}

type RBSConfig struct {
	Paths           Value[[]string]
	TypeDiagnostics Value[string]
}

type AssetsConfig struct {
	Exclude Value[[]string]
}

type FilesConfig struct {
	Include Value[[]string]
	Exclude Value[[]string]
}

type Effective struct {
	ScopeRoot        string
	ConfigPath       string
	Engine           EngineConfig
	Lint             LintConfig
	Formatter        FormatterConfig
	RBS              RBSConfig
	Assets           AssetsConfig
	Files            FilesConfig
	Present          map[string]bool
	Sources          map[string]KeySource
	Revision         string
	ConfigError      string
	ConfigRange      diag.Range
	InsideGameRoot   bool
	PackagingWarning bool
	Misplaced        []string
	Status           string
}

type Overrides struct {
	EngineVersion *string
	Tier          *string
	LintFailOn    *string
}

type ClientFallbacks struct {
	EngineVersion *string
	Tier          *string
	SDKPath       *string // nil = silent; non-nil (including empty) = explicit client setting
}

func Default(scopeRoot, configPath string) Effective {
	root := workspace.CanonicalAbsolute(scopeRoot)
	e := Effective{
		ScopeRoot:  root,
		ConfigPath: configPath,
		Present:    map[string]bool{},
		Sources:    map[string]KeySource{},
		Status:     "defaults",
		Engine: EngineConfig{
			Version: Value[string]{Source: SourceDefault},
			Tier:    Value[string]{Value: "unknown", Source: SourceDefault},
			SDKPath: Value[string]{Source: SourceDefault},
		},
		Lint: LintConfig{
			Preset: Value[string]{Value: "recommended", Source: SourceDefault},
			FailOn: Value[string]{Value: "warning", Source: SourceDefault},
			Rules:  map[string]RuleConfig{},
		},
		Formatter: FormatterConfig{
			PrintWidth:                      Value[int]{Value: 100, Source: SourceDefault},
			IndentWidth:                     Value[int]{Source: SourceDefault},
			LineEnding:                      Value[string]{Value: "lf", Source: SourceDefault},
			QuoteStyle:                      Value[string]{Value: "single", Source: SourceDefault},
			SpaceInsideArrayLiteralBrackets: Value[bool]{Value: false, Source: SourceDefault},
			SpaceInsideArrayPercentLiterals: Value[bool]{Value: false, Source: SourceDefault},
			SpaceInsideHashLiteralBraces:    Value[bool]{Value: true, Source: SourceDefault},
			SpaceInsideBlockBraces:          Value[bool]{Value: true, Source: SourceDefault},
		},
		RBS: RBSConfig{
			Paths:           Value[[]string]{Value: []string{}, Source: SourceDefault},
			TypeDiagnostics: Value[string]{Value: "off", Source: SourceDefault},
		},
		Assets: AssetsConfig{Exclude: Value[[]string]{Value: []string{}, Source: SourceDefault}},
		Files: FilesConfig{
			Include: Value[[]string]{Value: []string{}, Source: SourceDefault},
			Exclude: Value[[]string]{Value: []string{}, Source: SourceDefault},
		},
	}
	e.Revision = revisionOf(nil, root, configPath)
	e.initSources()
	return e
}

func (e *Effective) initSources() {
	set := func(path string, val any) {
		e.Sources[path] = KeySource{KeyPath: path, Source: SourceDefault, Present: false, Value: val}
	}
	set("engine.version", "")
	set("engine.tier", "unknown")
	set("engine.sdk-path", "")
	set("lint.preset", "recommended")
	set("lint.fail-on", "warning")
	set("formatter.print-width", 100)
	set("formatter.indent-width", nil)
	set("formatter.line-ending", "lf")
	set("formatter.quote-style", "single")
	set("formatter.space-inside-array-literal-brackets", false)
	set("formatter.space-inside-array-percent-literals", false)
	set("formatter.space-inside-hash-literal-braces", true)
	set("formatter.space-inside-block-braces", true)
	set("rbs.paths", []string{})
	set("rbs.type-diagnostics", "off")
	set("assets.exclude", []string{})
	set("files.include", []string{})
	set("files.exclude", []string{})
}

func revisionOf(data []byte, scopeRoot, configPath string, extra ...string) string {
	h := sha256.New()
	h.Write([]byte(scopeRoot))
	h.Write([]byte{0})
	h.Write([]byte(configPath))
	h.Write([]byte{0})
	h.Write(data)
	for _, x := range extra {
		h.Write([]byte{0})
		h.Write([]byte(x))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Parse parses and validates zilant.toml bytes. Returned diagnostics are fatal
// schema/syntax errors; on any error the returned effective config is defaults
// with explicit config-error status (no partial semantic application).
func Parse(data []byte, configPath string, catalog RuleCatalog) (Effective, []diag.Diagnostic) {
	scopeRoot := workspace.ConfigScopeRoot(configPath)
	eff := Default(scopeRoot, configPath)
	if catalog == nil {
		catalog = NullCatalog{}
	}
	doc, aerr := decodeTOML(data)
	if aerr != nil {
		diags := []diag.Diagnostic{configDiag("config/toml-syntax", configPath, aerr.Range, "", aerr.Message, "")}
		return errorEffective(eff, diags, data), diags
	}
	var diags []diag.Diagnostic
	add := func(code, path string, r diag.Range, keyPath, suggestion, msg string) {
		diags = append(diags, configDiag(code, configPath, r, keyPath, msg, suggestion))
	}
	valueRange := func(path string) diag.Range {
		if e, ok := doc.Entries[path]; ok {
			if !e.Table {
				return e.ValueRange
			}
			return e.KeyRange
		}
		if r, ok := doc.Tables[path]; ok {
			return r
		}
		// fall back to nearest ancestor table/key
		for p := path; p != ""; {
			idx := strings.LastIndex(p, ".")
			if idx < 0 {
				break
			}
			p = p[:idx]
			if e, ok := doc.Entries[p]; ok {
				return e.KeyRange
			}
			if r, ok := doc.Tables[p]; ok {
				return r
			}
		}
		return diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}}
	}
	keyRange := func(path string) diag.Range {
		if e, ok := doc.Entries[path]; ok {
			return e.KeyRange
		}
		if r, ok := doc.Tables[path]; ok {
			return r
		}
		return valueRange(path)
	}
	root := doc.Root
	topAllowed := map[string]bool{"schema-version": true, "engine": true, "lint": true, "formatter": true, "rbs": true, "assets": true, "files": true}
	// Schema-version is mandatory and short-circuits semantic validation.
	sv, ok := root["schema-version"]
	if !ok {
		add("config/schema-version", "", keyRange("schema-version"), "schema-version", "", "missing required top-level schema-version = 1")
		return errorEffective(eff, finalizeDiags(diags), data), finalizeDiags(diags)
	}
	n, ok := sv.(int64)
	if !ok {
		add("config/schema-version", "", valueRange("schema-version"), "schema-version", "", "schema-version must be an integer")
		return errorEffective(eff, finalizeDiags(diags), data), finalizeDiags(diags)
	}
	if n != SchemaVersion {
		add("config/schema-version", "", valueRange("schema-version"), "schema-version", "", fmt.Sprintf("unsupported zilant.toml schema-version (supported: %d)", SchemaVersion))
		return errorEffective(eff, finalizeDiags(diags), data), finalizeDiags(diags)
	}
	eff.setKey("schema-version", 1, SourceConfig, true, valueRange("schema-version"))
	// Unknown top-level keys/tables.
	topKeys := make([]string, 0, len(root))
	for k := range root {
		topKeys = append(topKeys, k)
	}
	sort.Strings(topKeys)
	for _, k := range topKeys {
		if topAllowed[k] {
			continue
		}
		code := "config/unknown-key"
		if _, isMap := root[k].(map[string]any); isMap {
			code = "config/unknown-table"
		}
		sug := closestSuggestion(k, []string{"engine", "lint", "formatter", "rbs", "assets", "files", "schema-version"})
		msg := fmt.Sprintf("unknown top-level key %q", sanitizeKey(k))
		if sug != "" {
			msg = fmt.Sprintf("unknown top-level key %q (did you mean %q?)", sanitizeKey(k), sug)
		}
		add(code, "", keyRange(k), k, sug, msg)
	}
	validateEngine(&eff, root["engine"], doc, add, valueRange, keyRange)
	validateLint(&eff, root["lint"], catalog, doc, add, valueRange, keyRange)
	validateFormatter(&eff, root["formatter"], add, valueRange, keyRange)
	validateRBS(&eff, root["rbs"], add, valueRange, keyRange)
	validateAssets(&eff, root["assets"], add, valueRange, keyRange)
	validateFiles(&eff, root["files"], add, valueRange, keyRange)
	diags = finalizeDiags(diags)
	if len(diags) > 0 {
		return errorEffective(Default(scopeRoot, configPath), diags, data), diags
	}
	eff.Revision = revisionOf(data, scopeRoot, configPath)
	eff.Status = "ok"
	return eff, nil
}

func (e *Effective) setKey(path string, val any, source Source, present bool, r diag.Range) {
	e.Sources[path] = KeySource{KeyPath: path, Source: source, Present: present, Range: r, Value: val}
	if present {
		e.Present[path] = true
	}
}

func errorEffective(eff Effective, diags []diag.Diagnostic, data []byte) Effective {
	eff.ConfigError = diags[0].Message
	if len(diags) > 0 {
		eff.ConfigRange = diags[0].Range
	}
	eff.Status = "config-error"
	eff.Revision = revisionOf(data, eff.ScopeRoot, eff.ConfigPath, "config-error")
	return eff
}

func configDiag(code, path string, r diag.Range, keyPath, msg, suggestion string) diag.Diagnostic {
	return diag.Diagnostic{
		Path: path, Range: r, Severity: diag.SeverityError, Code: code,
		Message: msg, Provider: "config", KeyPath: keyPath, Suggestion: suggestion,
	}
}

func finalizeDiags(d []diag.Diagnostic) []diag.Diagnostic {
	return diag.Normalize(d)
}

func validateEngine(eff *Effective, v any, doc *document, add func(string, string, diag.Range, string, string, string), valueRange, keyRange func(string) diag.Range) {
	if v == nil {
		return
	}
	tbl, ok := v.(map[string]any)
	if !ok {
		add("config/invalid-type", "", valueRange("engine"), "engine", "", "engine must be a table")
		return
	}
	allowed := map[string]bool{"version": true, "tier": true, "sdk-path": true}
	keys := sortedKeys(tbl)
	for _, k := range keys {
		if allowed[k] {
			continue
		}
		code := "config/unknown-key"
		if _, isMap := tbl[k].(map[string]any); isMap {
			code = "config/unknown-table"
		}
		sug := closestSuggestion(k, []string{"version", "tier", "sdk-path"})
		msg := fmt.Sprintf("unknown engine key %q", sanitizeKey(k))
		if sug != "" {
			msg = fmt.Sprintf("unknown engine key %q (did you mean %q?)", sanitizeKey(k), sug)
		}
		add(code, "", keyRange("engine."+k), "engine."+k, sug, msg)
	}
	if val, exists := tbl["version"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("engine.version"), "engine.version", "", "engine.version must be a string")
		} else {
			eff.Engine.Version = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("engine.version")}
			eff.setKey("engine.version", s, SourceConfig, true, valueRange("engine.version"))
		}
	}
	if val, exists := tbl["tier"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("engine.tier"), "engine.tier", "", "engine.tier must be a string")
		} else if s != "standard" && s != "indie" && s != "pro" {
			add("config/invalid-value", "", valueRange("engine.tier"), "engine.tier", "", "engine.tier must be one of: standard, indie, pro")
		} else {
			eff.Engine.Tier = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("engine.tier")}
			eff.setKey("engine.tier", s, SourceConfig, true, valueRange("engine.tier"))
		}
	}
	if val, exists := tbl["sdk-path"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("engine.sdk-path"), "engine.sdk-path", "", "engine.sdk-path must be a string path")
		} else if strings.ContainsAny(s, "\x00\n\r") || len(s) > 4096 {
			add("config/invalid-pattern", "", valueRange("engine.sdk-path"), "engine.sdk-path", "", "engine.sdk-path must be a valid path string without control characters")
		} else {
			eff.Engine.SDKPath = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("engine.sdk-path")}
			eff.setKey("engine.sdk-path", s, SourceConfig, true, valueRange("engine.sdk-path"))
		}
	}
}

func validateLint(eff *Effective, v any, catalog RuleCatalog, doc *document, add func(string, string, diag.Range, string, string, string), valueRange, keyRange func(string) diag.Range) {
	if v == nil {
		return
	}
	tbl, ok := v.(map[string]any)
	if !ok {
		add("config/invalid-type", "", valueRange("lint"), "lint", "", "lint must be a table")
		return
	}
	allowed := map[string]bool{"preset": true, "fail-on": true, "rules": true}
	for _, k := range sortedKeys(tbl) {
		if allowed[k] {
			continue
		}
		code := "config/unknown-key"
		if _, isMap := tbl[k].(map[string]any); isMap {
			code = "config/unknown-table"
		}
		sug := closestSuggestion(k, []string{"preset", "fail-on", "rules"})
		msg := fmt.Sprintf("unknown lint key %q", sanitizeKey(k))
		if sug != "" {
			msg = fmt.Sprintf("unknown lint key %q (did you mean %q?)", sanitizeKey(k), sug)
		}
		add(code, "", keyRange("lint."+k), "lint."+k, sug, msg)
	}
	if val, exists := tbl["preset"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("lint.preset"), "lint.preset", "", "lint.preset must be a string")
		} else if s != "recommended" && s != "none" {
			add("config/invalid-value", "", valueRange("lint.preset"), "lint.preset", "", "lint.preset must be one of: recommended, none")
		} else {
			eff.Lint.Preset = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("lint.preset")}
			eff.setKey("lint.preset", s, SourceConfig, true, valueRange("lint.preset"))
		}
	}
	if val, exists := tbl["fail-on"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("lint.fail-on"), "lint.fail-on", "", "lint.fail-on must be a string")
		} else if !isSeverity(s) {
			add("config/invalid-value", "", valueRange("lint.fail-on"), "lint.fail-on", "", "lint.fail-on must be one of: error, warning, info, hint")
		} else {
			eff.Lint.FailOn = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("lint.fail-on")}
			eff.setKey("lint.fail-on", s, SourceConfig, true, valueRange("lint.fail-on"))
		}
	}
	if rawRules, exists := tbl["rules"]; exists {
		rules, ok := rawRules.(map[string]any)
		if !ok {
			add("config/invalid-type", "", valueRange("lint.rules"), "lint.rules", "", "lint.rules must be a table")
			return
		}
		eff.setKey("lint.rules", nil, SourceConfig, true, keyRange("lint.rules"))
		catalogIDs := []string{}
		if catalog != nil {
			catalogIDs = catalog.RuleIDs()
		}
		for _, id := range sortedKeys(rules) {
			rpath := "lint.rules." + id
			if catalog == nil || !catalog.HasRule(id) {
				if nc, ok := catalog.(interface{ NonConfigurableRule(string) bool }); ok && nc.NonConfigurableRule(id) {
					provider := "syntax"
					if rp, ok := catalog.(interface{ RuleProvider(string) string }); ok {
						if p := rp.RuleProvider(id); p != "" {
							provider = p
						}
					}
					kind := ""
					if rk, ok := catalog.(interface{ RuleKind(string) string }); ok {
						kind = rk.RuleKind(id)
					}
					article := "a"
					if provider == "rbs" || provider == "asset" {
						article = "an"
					}
					kindLabel := provider
					if provider == "lint" && kind == "infrastructure" {
						kindLabel = "lint infrastructure"
					}
					msg := fmt.Sprintf("rule %q is %s %s diagnostic and cannot be configured in [lint.rules]", sanitizeKey(id), article, kindLabel)
					add("config/unknown-rule", "", keyRange(rpath), rpath, "", msg)
					continue
				}
				sug := closestSuggestion(id, catalogIDs)
				msg := fmt.Sprintf("unknown lint rule %q", sanitizeKey(id))
				if sug != "" {
					msg = fmt.Sprintf("unknown lint rule %q (did you mean %q?)", sanitizeKey(id), sug)
				}
				add("config/unknown-rule", "", keyRange(rpath), rpath, sug, msg)
				continue
			}
			rc := RuleConfig{Options: map[string]any{}}
			switch rv := rules[id].(type) {
			case string:
				if rv != "off" && !isSeverity(rv) {
					add("config/invalid-value", "", valueRange(rpath), rpath, "", "rule severity must be off, error, warning, info, or hint")
					continue
				}
				rc.Severity = rv
			case map[string]any:
				allowedRuleKeys := map[string]bool{"severity": true, "options": true}
				for _, rk := range sortedKeys(rv) {
					if allowedRuleKeys[rk] {
						continue
					}
					sug := closestSuggestion(rk, []string{"severity", "options"})
					msg := fmt.Sprintf("unknown rule key %q", sanitizeKey(rk))
					if sug != "" {
						msg = fmt.Sprintf("unknown rule key %q (did you mean %q?)", sanitizeKey(rk), sug)
					}
					add("config/unknown-key", "", keyRange(rpath+"."+rk), rpath+"."+rk, sug, msg)
				}
				if sev, exists := rv["severity"]; exists {
					s, ok := sev.(string)
					if !ok {
						add("config/invalid-type", "", valueRange(rpath+".severity"), rpath+".severity", "", "rule severity must be a string")
					} else if s != "off" && !isSeverity(s) {
						add("config/invalid-value", "", valueRange(rpath+".severity"), rpath+".severity", "", "rule severity must be off, error, warning, info, or hint")
					} else {
						rc.Severity = s
					}
				}
				if rawOpts, exists := rv["options"]; exists {
					opts, ok := rawOpts.(map[string]any)
					if !ok {
						add("config/invalid-type", "", valueRange(rpath+".options"), rpath+".options", "", "rule options must be a table")
					} else {
						schemas, hasSchema := catalog.RuleOptionSchema(id)
						if len(opts) > 0 && (!hasSchema || len(schemas) == 0) {
							add("config/unknown-option", "", valueRange(rpath+".options"), rpath+".options", "", fmt.Sprintf("rule %q does not accept options", sanitizeKey(id)))
						} else {
							optNames := make([]string, 0, len(schemas))
							for n := range schemas {
								optNames = append(optNames, n)
							}
							sort.Strings(optNames)
							for _, opt := range sortedKeys(opts) {
								opath := rpath + ".options." + opt
								schema, known := schemas[opt]
								if !known {
									sug := closestSuggestion(opt, optNames)
									msg := fmt.Sprintf("unknown option %q for rule %q", sanitizeKey(opt), sanitizeKey(id))
									if sug != "" {
										msg = fmt.Sprintf("unknown option %q for rule %q (did you mean %q?)", sanitizeKey(opt), sanitizeKey(id), sug)
									}
									add("config/unknown-option", "", keyRange(opath), opath, sug, msg)
									continue
								}
								val := opts[opt]
								if code, expect := optionValueIssue(val, schema); code != "" {
									add(code, "", valueRange(opath), opath, "", fmt.Sprintf("option %q must be %s", sanitizeKey(opt), expect))
									continue
								}
								rc.Options[opt] = val
							}
						}
					}
				}
			default:
				add("config/invalid-rule", "", valueRange(rpath), rpath, "", "rule entry must be a severity string or table")
				continue
			}
			eff.Lint.Rules[id] = rc
			eff.Present[rpath] = true
			eff.setKey(rpath, rc, SourceConfig, true, keyRange(rpath))
		}
	}
}

// optionValueIssue returns empty code when val satisfies schema; otherwise it
// returns a diagnostic code and expected description (without echoing values).
func optionValueIssue(val any, schema OptionSchema) (code, expect string) {
	switch schema.Type {
	case "bool":
		if _, ok := val.(bool); !ok {
			return "config/invalid-type", "a bool"
		}
	case "int":
		n, ok := val.(int64)
		if !ok {
			if ni, ok2 := val.(int); ok2 {
				n = int64(ni)
			} else {
				return "config/invalid-type", "an integer"
			}
		}
		if (schema.Min != nil && int(n) < *schema.Min) || (schema.Max != nil && int(n) > *schema.Max) {
			return "config/invalid-value", "an integer within the allowed range"
		}
	case "number":
		var f float64
		switch n := val.(type) {
		case int64:
			f = float64(n)
		case float64:
			f = n
		case int:
			f = float64(n)
		default:
			return "config/invalid-type", "a number"
		}
		if (schema.Min != nil && f < float64(*schema.Min)) || (schema.Max != nil && f > float64(*schema.Max)) {
			return "config/invalid-value", "a number within the allowed range"
		}
	case "string":
		if _, ok := val.(string); !ok {
			return "config/invalid-type", "a string"
		}
	case "string-list":
		if _, ok := stringSliceStrict(val); !ok {
			return "config/invalid-type", "an array of strings"
		}
	case "enum":
		s, ok := val.(string)
		if !ok {
			return "config/invalid-type", "a string"
		}
		for _, a := range schema.Allowed {
			if s == a {
				return "", ""
			}
		}
		return "config/invalid-value", "one of: " + strings.Join(schema.Allowed, ", ")
	default:
		return "config/invalid-type", "a supported option type"
	}
	return "", ""
}

func validateFormatter(eff *Effective, v any, add func(string, string, diag.Range, string, string, string), valueRange, keyRange func(string) diag.Range) {
	if v == nil {
		return
	}
	tbl, ok := v.(map[string]any)
	if !ok {
		add("config/invalid-type", "", valueRange("formatter"), "formatter", "", "formatter must be a table")
		return
	}
	allowed := map[string]bool{
		"print-width": true, "indent-width": true, "line-ending": true, "quote-style": true,
		"space-inside-array-literal-brackets": true, "space-inside-array-percent-literals": true,
		"space-inside-hash-literal-braces": true, "space-inside-block-braces": true,
	}
	allowedList := sortedKeys(allowed)
	for _, k := range sortedKeys(tbl) {
		if allowed[k] {
			continue
		}
		sug := closestSuggestion(k, allowedList)
		msg := fmt.Sprintf("unknown formatter key %q", sanitizeKey(k))
		if sug != "" {
			msg = fmt.Sprintf("unknown formatter key %q (did you mean %q?)", sanitizeKey(k), sug)
		}
		add("config/unknown-key", "", keyRange("formatter."+k), "formatter."+k, sug, msg)
	}
	if val, exists := tbl["print-width"]; exists {
		n, ok := val.(int64)
		if !ok {
			add("config/invalid-type", "", valueRange("formatter.print-width"), "formatter.print-width", "", "formatter.print-width must be a positive integer")
		} else if n <= 0 {
			add("config/invalid-value", "", valueRange("formatter.print-width"), "formatter.print-width", "", "formatter.print-width must be a positive integer")
		} else {
			eff.Formatter.PrintWidth = Value[int]{Value: int(n), Source: SourceConfig, Set: true, Range: valueRange("formatter.print-width")}
			eff.setKey("formatter.print-width", int(n), SourceConfig, true, valueRange("formatter.print-width"))
		}
	}
	if val, exists := tbl["indent-width"]; exists {
		n, ok := val.(int64)
		if !ok {
			add("config/invalid-type", "", valueRange("formatter.indent-width"), "formatter.indent-width", "", "formatter.indent-width must be a positive integer")
		} else if n <= 0 {
			add("config/invalid-value", "", valueRange("formatter.indent-width"), "formatter.indent-width", "", "formatter.indent-width must be a positive integer")
		} else {
			eff.Formatter.IndentWidth = Value[int]{Value: int(n), Source: SourceConfig, Set: true, Range: valueRange("formatter.indent-width")}
			eff.Formatter.IndentWidthSet = true
			eff.setKey("formatter.indent-width", int(n), SourceConfig, true, valueRange("formatter.indent-width"))
		}
	}
	if val, exists := tbl["line-ending"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("formatter.line-ending"), "formatter.line-ending", "", "formatter.line-ending must be a string")
		} else if s != "lf" && s != "crlf" && s != "auto" {
			add("config/invalid-value", "", valueRange("formatter.line-ending"), "formatter.line-ending", "", "formatter.line-ending must be one of: lf, crlf, auto")
		} else {
			eff.Formatter.LineEnding = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("formatter.line-ending")}
			eff.setKey("formatter.line-ending", s, SourceConfig, true, valueRange("formatter.line-ending"))
		}
	}
	if val, exists := tbl["quote-style"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("formatter.quote-style"), "formatter.quote-style", "", "formatter.quote-style must be a string")
		} else if s != "single" && s != "double" {
			add("config/invalid-value", "", valueRange("formatter.quote-style"), "formatter.quote-style", "", "formatter.quote-style must be one of: single, double")
		} else {
			eff.Formatter.QuoteStyle = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("formatter.quote-style")}
			eff.setKey("formatter.quote-style", s, SourceConfig, true, valueRange("formatter.quote-style"))
		}
	}
	boolKeys := map[string]*Value[bool]{
		"space-inside-array-literal-brackets": &eff.Formatter.SpaceInsideArrayLiteralBrackets,
		"space-inside-array-percent-literals": &eff.Formatter.SpaceInsideArrayPercentLiterals,
		"space-inside-hash-literal-braces":    &eff.Formatter.SpaceInsideHashLiteralBraces,
		"space-inside-block-braces":           &eff.Formatter.SpaceInsideBlockBraces,
	}
	for _, k := range sortedKeys(boolKeys) {
		val, exists := tbl[k]
		if !exists {
			continue
		}
		b, ok := val.(bool)
		if !ok {
			add("config/invalid-type", "", valueRange("formatter."+k), "formatter."+k, "", fmt.Sprintf("formatter.%s must be a boolean", k))
		} else {
			*boolKeys[k] = Value[bool]{Value: b, Source: SourceConfig, Set: true, Range: valueRange("formatter." + k)}
			eff.setKey("formatter."+k, b, SourceConfig, true, valueRange("formatter."+k))
		}
	}
}

func validateRBS(eff *Effective, v any, add func(string, string, diag.Range, string, string, string), valueRange, keyRange func(string) diag.Range) {
	if v == nil {
		return
	}
	tbl, ok := v.(map[string]any)
	if !ok {
		add("config/invalid-type", "", valueRange("rbs"), "rbs", "", "rbs must be a table")
		return
	}
	allowed := map[string]bool{"paths": true, "type-diagnostics": true}
	for _, k := range sortedKeys(tbl) {
		if allowed[k] {
			continue
		}
		sug := closestSuggestion(k, []string{"paths", "type-diagnostics"})
		msg := fmt.Sprintf("unknown rbs key %q", sanitizeKey(k))
		if sug != "" {
			msg = fmt.Sprintf("unknown rbs key %q (did you mean %q?)", sanitizeKey(k), sug)
		}
		add("config/unknown-key", "", keyRange("rbs."+k), "rbs."+k, sug, msg)
	}
	if val, exists := tbl["paths"]; exists {
		list, ok := stringSliceStrict(val)
		if !ok {
			add("config/invalid-type", "", valueRange("rbs.paths"), "rbs.paths", "", "rbs.paths must be an array of strings")
		} else if !validatePatternList(list, "rbs.paths", valueRange("rbs.paths"), add) {
			// diagnostics already added per pattern
		} else {
			eff.RBS.Paths = Value[[]string]{Value: list, Source: SourceConfig, Set: true, Range: valueRange("rbs.paths")}
			eff.setKey("rbs.paths", list, SourceConfig, true, valueRange("rbs.paths"))
		}
	}
	if val, exists := tbl["type-diagnostics"]; exists {
		s, ok := val.(string)
		if !ok {
			add("config/invalid-type", "", valueRange("rbs.type-diagnostics"), "rbs.type-diagnostics", "", "rbs.type-diagnostics must be a string")
		} else if s != "off" && !isSeverity(s) {
			add("config/invalid-value", "", valueRange("rbs.type-diagnostics"), "rbs.type-diagnostics", "", "rbs.type-diagnostics must be one of: off, error, warning, info, hint")
		} else {
			eff.RBS.TypeDiagnostics = Value[string]{Value: s, Source: SourceConfig, Set: true, Range: valueRange("rbs.type-diagnostics")}
			eff.setKey("rbs.type-diagnostics", s, SourceConfig, true, valueRange("rbs.type-diagnostics"))
		}
	}
}

func validateAssets(eff *Effective, v any, add func(string, string, diag.Range, string, string, string), valueRange, keyRange func(string) diag.Range) {
	if v == nil {
		return
	}
	tbl, ok := v.(map[string]any)
	if !ok {
		add("config/invalid-type", "", valueRange("assets"), "assets", "", "assets must be a table")
		return
	}
	for _, k := range sortedKeys(tbl) {
		if k == "exclude" {
			continue
		}
		sug := closestSuggestion(k, []string{"exclude"})
		msg := fmt.Sprintf("unknown assets key %q", sanitizeKey(k))
		if sug != "" {
			msg = fmt.Sprintf("unknown assets key %q (did you mean %q?)", sanitizeKey(k), sug)
		}
		add("config/unknown-key", "", keyRange("assets."+k), "assets."+k, sug, msg)
	}
	if val, exists := tbl["exclude"]; exists {
		list, ok := stringSliceStrict(val)
		if !ok {
			add("config/invalid-type", "", valueRange("assets.exclude"), "assets.exclude", "", "assets.exclude must be an array of strings")
		} else if !validatePatternList(list, "assets.exclude", valueRange("assets.exclude"), add) {
		} else {
			eff.Assets.Exclude = Value[[]string]{Value: list, Source: SourceConfig, Set: true, Range: valueRange("assets.exclude")}
			eff.setKey("assets.exclude", list, SourceConfig, true, valueRange("assets.exclude"))
		}
	}
}

func validateFiles(eff *Effective, v any, add func(string, string, diag.Range, string, string, string), valueRange, keyRange func(string) diag.Range) {
	if v == nil {
		return
	}
	tbl, ok := v.(map[string]any)
	if !ok {
		add("config/invalid-type", "", valueRange("files"), "files", "", "files must be a table")
		return
	}
	allowed := map[string]bool{"include": true, "exclude": true}
	for _, k := range sortedKeys(tbl) {
		if allowed[k] {
			continue
		}
		sug := closestSuggestion(k, []string{"include", "exclude"})
		msg := fmt.Sprintf("unknown files key %q", sanitizeKey(k))
		if sug != "" {
			msg = fmt.Sprintf("unknown files key %q (did you mean %q?)", sanitizeKey(k), sug)
		}
		add("config/unknown-key", "", keyRange("files."+k), "files."+k, sug, msg)
	}
	for _, key := range []string{"include", "exclude"} {
		val, exists := tbl[key]
		if !exists {
			continue
		}
		list, ok := stringSliceStrict(val)
		if !ok {
			add("config/invalid-type", "", valueRange("files."+key), "files."+key, "", "files."+key+" must be an array of strings")
			continue
		}
		if !validatePatternList(list, "files."+key, valueRange("files."+key), add) {
			continue
		}
		v := Value[[]string]{Value: list, Source: SourceConfig, Set: true, Range: valueRange("files." + key)}
		if key == "include" {
			eff.Files.Include = v
		} else {
			eff.Files.Exclude = v
		}
		eff.setKey("files."+key, list, SourceConfig, true, valueRange("files."+key))
	}
}

func validatePatternList(list []string, keyPath string, r diag.Range, add func(string, string, diag.Range, string, string, string)) bool {
	ok := true
	for _, p := range list {
		if err := workspace.ValidateGlobPattern(p); err != nil {
			add("config/invalid-pattern", "", r, keyPath, "", fmt.Sprintf("%s contains an invalid pattern: %s", keyPath, err.Error()))
			ok = false
		}
	}
	return ok
}

func stringSliceStrict(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func isSeverity(s string) bool {
	_, ok := diag.ValidSeverity(s)
	return ok
}

func sortedKeys[M ~map[string]V, V any](m M) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sanitizeKey(s string) string {
	if len(s) > 64 {
		return s[:64] + "..."
	}
	return s
}

func closestSuggestion(input string, candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}
	best := ""
	bestDist := 1 << 30
	for _, c := range candidates {
		d := levenshtein(strings.ToLower(input), strings.ToLower(c))
		if d < bestDist {
			bestDist, best = d, c
		}
	}
	limit := len(input) / 2
	if limit < 2 {
		limit = 2
	}
	if bestDist > limit {
		return ""
	}
	return best
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func min3(a, b, c int) int {
	if a < b && a < c {
		return a
	}
	if b < c {
		return b
	}
	return c
}

// LoadFile reads and validates a config file, returning IO errors separately from
// validation diagnostics.
func LoadFile(fsys workspace.FileSystem, path string, catalog RuleCatalog) (Effective, []diag.Diagnostic, error) {
	abs := workspace.CanonicalAbsolute(path)
	data, err := fsys.ReadFile(abs)
	if err != nil {
		scope := workspace.ConfigScopeRoot(abs)
		return Default(scope, abs), nil, err
	}
	eff, diags := Parse(data, abs, catalog)
	return eff, diags, nil
}

// Discover walks upward from gameRoot to workspaceRoot looking for nearest visible zilant.toml.
func Discover(fsys workspace.FileSystem, gameRoot, workspaceRoot string) (string, error) {
	start := workspace.CanonicalAbsolute(gameRoot)
	bound := ""
	if workspaceRoot != "" {
		bound = workspace.CanonicalAbsolute(workspaceRoot)
		// A bound is only meaningful when it encloses the starting scope.
		if !workspace.IsWithin(bound, start) {
			bound = ""
		}
	}
	scopeRoot := start
	if bound != "" {
		scopeRoot = bound
	}
	cur := start
	for {
		candidate := workspace.JoinCanonical(cur, "zilant.toml")
		if exactVisibleFile(fsys, cur, "zilant.toml", scopeRoot) {
			return candidate, nil
		}
		parent := workspace.ParentCanonical(cur)
		if parent == cur {
			break
		}
		if bound != "" && cur == bound {
			break
		}
		if bound != "" && !workspace.IsWithin(bound, parent) {
			break
		}
		cur = parent
	}
	return "", os.ErrNotExist
}

// exactVisibleFile enforces exact-case visible filename matching independent of
// host filesystem case folding.
func exactVisibleFile(fsys workspace.FileSystem, dir, name, scopeRoot string) bool {
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name() != name || e.IsDir() {
			continue
		}
		p := workspace.JoinCanonical(dir, name)
		if li, lerr := fsys.Lstat(p); lerr == nil && li.Mode()&os.ModeSymlink != 0 {
			real, rerr := fsys.RealPath(p)
			if rerr != nil || !workspace.IsWithinResolved(fsys, scopeRoot, real) {
				return false
			}
		}
		if info, err := fsys.Stat(p); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// ApplyOverrides applies CLI per-invocation overrides without touching config files.
func (e *Effective) ApplyOverrides(o Overrides) {
	if o.EngineVersion != nil {
		e.Engine.Version = Value[string]{Value: *o.EngineVersion, Source: SourceCLI, Set: true}
		e.Present["engine.version"] = true
		e.setKey("engine.version", *o.EngineVersion, SourceCLI, true, diag.Range{})
	}
	if o.Tier != nil {
		e.Engine.Tier = Value[string]{Value: *o.Tier, Source: SourceCLI, Set: true}
		e.Present["engine.tier"] = true
		e.setKey("engine.tier", *o.Tier, SourceCLI, true, diag.Range{})
	}
	if o.LintFailOn != nil {
		e.Lint.FailOn = Value[string]{Value: *o.LintFailOn, Source: SourceCLI, Set: true}
		e.Present["lint.fail-on"] = true
		e.setKey("lint.fail-on", *o.LintFailOn, SourceCLI, true, diag.Range{})
	}
}

// ApplyClientFallbacks applies LSP client/workspace settings only when project
// config (and CLI override) is silent for that key.
func (e *Effective) ApplyClientFallbacks(f ClientFallbacks) {
	if f.EngineVersion != nil && e.Engine.Version.Source == SourceDefault && !e.Engine.Version.Set {
		e.Engine.Version = Value[string]{Value: *f.EngineVersion, Source: SourceClientFallback}
		e.setKey("engine.version", *f.EngineVersion, SourceClientFallback, false, diag.Range{})
	}
	if f.Tier != nil && (e.Engine.Tier.Source == SourceDefault && !e.Engine.Tier.Set) {
		v := *f.Tier
		if v == "standard" || v == "indie" || v == "pro" {
			e.Engine.Tier = Value[string]{Value: v, Source: SourceClientFallback}
			e.setKey("engine.tier", v, SourceClientFallback, false, diag.Range{})
		}
	}
	if f.SDKPath != nil && e.Engine.SDKPath.Source == SourceDefault && !e.Engine.SDKPath.Set {
		e.Engine.SDKPath = Value[string]{Value: *f.SDKPath, Source: SourceClientFallback}
		e.setKey("engine.sdk-path", *f.SDKPath, SourceClientFallback, false, diag.Range{})
	}
}

// KeySource returns source/presence/range metadata for a config key path.
func (e Effective) KeySource(path string) (KeySource, bool) {
	ks, ok := e.Sources[path]
	return ks, ok
}

// Clone returns a deep-enough copy safe for applying overrides to an effective snapshot.
func (e Effective) Clone() Effective {
	out := e
	out.Present = map[string]bool{}
	for k, v := range e.Present {
		out.Present[k] = v
	}
	out.Sources = map[string]KeySource{}
	for k, v := range e.Sources {
		ks := v
		ks.Value = cloneAny(v.Value)
		out.Sources[k] = ks
	}
	out.Lint.Rules = map[string]RuleConfig{}
	for k, v := range e.Lint.Rules {
		opt := map[string]any{}
		for ok, ov := range v.Options {
			opt[ok] = ov
		}
		out.Lint.Rules[k] = RuleConfig{Severity: v.Severity, Options: opt}
	}
	out.RBS.Paths.Value = append([]string{}, e.RBS.Paths.Value...)
	out.RBS.Paths.Range = e.RBS.Paths.Range
	out.Assets.Exclude.Value = append([]string{}, e.Assets.Exclude.Value...)
	out.Files.Include.Value = append([]string{}, e.Files.Include.Value...)
	out.Files.Exclude.Value = append([]string{}, e.Files.Exclude.Value...)
	out.Misplaced = append([]string(nil), e.Misplaced...)
	return out
}

func cloneAny(v any) any {
	switch x := v.(type) {
	case []string:
		return append([]string(nil), x...)
	default:
		return v
	}
}
