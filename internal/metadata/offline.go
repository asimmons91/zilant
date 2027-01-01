package metadata

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

func verifyAPICoverageOffline(p Pack) error {
	cov := p.API.Coverage
	if cov == nil {
		return fmt.Errorf("F17 api.coverage is missing")
	}
	entityCount, ok := numberAsInt(cov["entityCount"])
	if !ok || entityCount != len(p.API.Entities) {
		return fmt.Errorf("F17 api.coverage entityCount is stale/out of date")
	}
	mappingCount, ok := numberAsInt(cov["mappingCount"])
	if !ok || mappingCount != len(p.API.Mappings) {
		return fmt.Errorf("F17 api.coverage mappingCount is stale/out of date")
	}
	rawCounts, ok := cov["contractStatusCounts"].(map[string]any)
	if !ok {
		return fmt.Errorf("F17 api.coverage contractStatusCounts is missing/invalid")
	}
	want := map[string]int{"exact": 0, "curated": 0, "partial": 0, "unknown": 0}
	for _, e := range p.API.Entities {
		if e.Contract == nil {
			want["unknown"]++
			continue
		}
		switch e.Contract.Status {
		case "exact", "curated", "partial", "unknown":
			want[e.Contract.Status]++
		default:
			want["unknown"]++
		}
	}
	for status, count := range want {
		got, ok := numberAsInt(rawCounts[status])
		if !ok || got != count {
			return fmt.Errorf("F17 api.coverage contractStatusCounts.%s is stale/out of date", status)
		}
	}
	baseline, ok := cov["baseline"].(string)
	if !ok || strings.TrimSpace(baseline) == "" {
		return fmt.Errorf("F17 api.coverage baseline is missing")
	}
	if gaps, ok := cov["knownGaps"]; !ok || gaps == nil {
		return fmt.Errorf("F17 api.coverage knownGaps is missing")
	}
	return nil
}

var explicitAnchorRe = regexp.MustCompile(`<a\s+(?:id|name)="([^"]+)"\s*></a>`)

func markdownHasAnchor(content, anchor string) bool {
	for _, m := range explicitAnchorRe.FindAllStringSubmatch(content, -1) {
		if m[1] == anchor {
			return true
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		heading = strings.TrimSpace(strings.TrimRight(heading, "#"))
		var b strings.Builder
		for _, r := range strings.ToLower(heading) {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
				b.WriteRune(r)
			case r == ' ':
				b.WriteByte('-')
			}
		}
		if b.String() == anchor {
			return true
		}
	}
	return false
}

func verifyDocsPathsOffline(repoRoot string, p Pack) error {
	cache := map[string]string{}
	for _, rule := range p.Rules {
		if rule.DocsPath == "" {
			if ruleRequiresDocsPath(rule) {
				return fmt.Errorf("rule %q missing docsPath", rule.ID)
			}
			continue
		}
		file, anchor, ok := strings.Cut(rule.DocsPath, "#")
		if !ok || strings.TrimSpace(file) == "" || strings.TrimSpace(anchor) == "" {
			return fmt.Errorf("rule %q docsPath %q missing file#anchor", rule.ID, rule.DocsPath)
		}
		if err := cleanF17DocPath(file); err != nil {
			return fmt.Errorf("rule %q docsPath %q invalid: %w", rule.ID, rule.DocsPath, err)
		}
		content, seen := cache[file]
		if !seen {
			data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(file)))
			if err != nil {
				return fmt.Errorf("rule %q docsPath file %q missing: %w", rule.ID, file, err)
			}
			content = string(data)
			cache[file] = content
		}
		if !markdownHasAnchor(content, anchor) {
			return fmt.Errorf("rule %q docsPath anchor %q missing in %s", rule.ID, anchor, file)
		}
	}
	return nil
}

func cleanF17DocPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") || strings.Contains(p, "\\") || strings.Contains(p, "..") {
		return fmt.Errorf("must be a clean relative path")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." {
			return fmt.Errorf("invalid path segment")
		}
	}
	return nil
}

func canonicalEqual(got, want any) (bool, error) {
	gb, err := CanonicalJSON(got, false)
	if err != nil {
		return false, err
	}
	wb, err := CanonicalJSON(want, false)
	if err != nil {
		return false, err
	}
	return string(gb) == string(wb), nil
}

func verifyOverlaysOffline(repoRoot string, p Pack) error {
	dir := filepath.Join(repoRoot, "internal", "metadata", "overlays")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("F17 overlays directory missing: %w", err)
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("F17 no metadata overlays found")
	}
	seenLayer := map[string]string{}
	haveAssets, haveHLSL, haveLayout, haveAPI, haveRBS, haveLanguage, haveSignals, haveCuration := false, false, false, false, false, false, false, false
	var expectedTiers []TierCapability
	var expectedConfigs []ConfigSchema
	var expectedRules []RuleMetadata
	var expectedSignals []TierSignalDescriptor
	var expectedAssets AssetRegistry
	var expectedHLSL HLSLProfile
	var expectedLayout LayoutProfile
	var expectedLanguage LanguageProfile
	var expectedAPI APICatalog
	var expectedCuration CurationMetadata
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		var ov Overlay
		if err := DecodeStrict(raw, &ov, false); err != nil {
			return fmt.Errorf("F17 overlay %s: %w", name, err)
		}
		if strings.TrimSpace(ov.Layer) == "" || strings.TrimSpace(ov.Reviewer) == "" || strings.TrimSpace(ov.Source) == "" {
			return fmt.Errorf("F17 overlay %s missing layer/reviewer/source", name)
		}
		if prev, dup := seenLayer[ov.Layer]; dup {
			return fmt.Errorf("F17 overlay %s duplicates layer %q from %s", name, ov.Layer, prev)
		}
		seenLayer[ov.Layer] = name
		seenTier := map[string]bool{}
		for _, t := range ov.Tiers {
			if seenTier[t.ID] {
				return fmt.Errorf("F17 overlay %s duplicate tier %q", name, t.ID)
			}
			seenTier[t.ID] = true
			if t.Reviewer == "" {
				t.Reviewer = ov.Reviewer
			}
			if len(t.Provenance) == 0 {
				return fmt.Errorf("F17 overlay %s tier %q missing provenance", name, t.ID)
			}
			expectedTiers = append(expectedTiers, t)
		}
		seenSchema := map[string]bool{}
		for _, cs := range ov.ConfigSchemas {
			if seenSchema[cs.ID] {
				return fmt.Errorf("F17 overlay %s duplicate config schema %q", name, cs.ID)
			}
			seenSchema[cs.ID] = true
			if cs.Reviewer == "" {
				cs.Reviewer = ov.Reviewer
			}
			for _, k := range cs.Keys {
				if len(k.Provenance) == 0 {
					return fmt.Errorf("F17 overlay %s config key %s/%s missing provenance", name, cs.ID, k.Name)
				}
			}
			expectedConfigs = append(expectedConfigs, cs)
		}
		if ov.AssetRegistry != nil {
			if haveAssets {
				return fmt.Errorf("F17 conflicting assetRegistry overlays")
			}
			haveAssets = true
			ar := *ov.AssetRegistry
			if ar.Reviewer == "" {
				ar.Reviewer = ov.Reviewer
			}
			for i := range ar.Kinds {
				if ar.Kinds[i].Reviewer == "" {
					ar.Kinds[i].Reviewer = ov.Reviewer
				}
				if len(ar.Kinds[i].Provenance) == 0 {
					return fmt.Errorf("F17 overlay %s asset rule %q missing provenance", name, ar.Kinds[i].Kind)
				}
			}
			expectedAssets = ar
		}
		if ov.HLSL != nil {
			if haveHLSL {
				return fmt.Errorf("F17 conflicting hlsl overlays")
			}
			haveHLSL = true
			h := *ov.HLSL
			if h.Reviewer == "" {
				h.Reviewer = ov.Reviewer
			}
			expectedHLSL = h
		}
		if ov.Layout != nil {
			if haveLayout {
				return fmt.Errorf("F17 conflicting layout overlays")
			}
			haveLayout = true
			l := *ov.Layout
			if l.Reviewer == "" {
				l.Reviewer = ov.Reviewer
			}
			expectedLayout = l
		}
		if ov.API != nil {
			if haveAPI {
				return fmt.Errorf("F17 conflicting api overlays")
			}
			haveAPI = true
			api := *ov.API
			seenEntity := map[string]bool{}
			for i := range api.Entities {
				if seenEntity[api.Entities[i].ID] {
					return fmt.Errorf("F17 overlay %s duplicate API entity %q", name, api.Entities[i].ID)
				}
				seenEntity[api.Entities[i].ID] = true
				if api.Entities[i].Reviewer == "" {
					api.Entities[i].Reviewer = ov.Reviewer
				}
				if len(api.Entities[i].Provenance) == 0 {
					return fmt.Errorf("F17 overlay %s API entity %q missing provenance", name, api.Entities[i].ID)
				}
			}
			for i := range api.Mappings {
				if api.Mappings[i].Reviewer == "" {
					api.Mappings[i].Reviewer = ov.Reviewer
				}
				if strings.TrimSpace(api.Mappings[i].Provenance) == "" {
					return fmt.Errorf("F17 overlay %s docs mapping %q missing provenance", name, api.Mappings[i].Ref)
				}
			}
			for i := range api.AssetAnnotations {
				if api.AssetAnnotations[i].Reviewer == "" {
					api.AssetAnnotations[i].Reviewer = ov.Reviewer
				}
			}
			for i := range api.NativeOverlays {
				if api.NativeOverlays[i].Reviewer == "" {
					api.NativeOverlays[i].Reviewer = ov.Reviewer
				}
			}
			expectedAPI = api
		}
		if ov.RBS != nil {
			if haveRBS {
				return fmt.Errorf("F17 conflicting rbs overlays")
			}
			haveRBS = true
		}
		if ov.Language != nil {
			if haveLanguage {
				return fmt.Errorf("F17 conflicting language overlays")
			}
			haveLanguage = true
			l := *ov.Language
			if l.Reviewer == "" {
				l.Reviewer = ov.Reviewer
			}
			expectedLanguage = l
		}
		seenRule := map[string]bool{}
		for _, r := range ov.Rules {
			if seenRule[r.ID] {
				return fmt.Errorf("F17 overlay %s duplicate rule %q", name, r.ID)
			}
			seenRule[r.ID] = true
			if r.Reviewer == "" {
				r.Reviewer = ov.Reviewer
			}
			if len(r.Provenance) == 0 {
				return fmt.Errorf("F17 overlay %s rule %q missing provenance", name, r.ID)
			}
			expectedRules = append(expectedRules, r)
		}
		if ov.TierSignals != nil {
			if haveSignals {
				return fmt.Errorf("F17 conflicting tierSignals overlays")
			}
			haveSignals = true
			seenSignal := map[string]bool{}
			for _, s := range *ov.TierSignals {
				if seenSignal[s.ID] {
					return fmt.Errorf("F17 overlay %s duplicate tier signal %q", name, s.ID)
				}
				seenSignal[s.ID] = true
				if s.Reviewer == "" {
					s.Reviewer = ov.Reviewer
				}
				expectedSignals = append(expectedSignals, s)
			}
		}
		if ov.Curation != nil {
			if haveCuration {
				return fmt.Errorf("F17 conflicting curation overlays")
			}
			haveCuration = true
			c := *ov.Curation
			if c.Reviewer == "" {
				c.Reviewer = ov.Reviewer
			}
			expectedCuration = c
		}
	}
	if len(expectedTiers) == 0 || len(expectedConfigs) == 0 || !haveAssets || !haveHLSL || !haveLayout || !haveAPI || !haveRBS || !haveLanguage || len(expectedRules) == 0 || !haveSignals || !haveCuration {
		return fmt.Errorf("F17 overlays missing required section(s)")
	}
	temp := Pack{
		Tiers: expectedTiers, ConfigSchemas: expectedConfigs, AssetRegistry: expectedAssets,
		HLSL: expectedHLSL, Layout: expectedLayout, Language: expectedLanguage,
		Rules: expectedRules, TierSignals: expectedSignals, Curation: expectedCuration,
	}
	NormalizePack(&temp)
	checks := []struct {
		label     string
		got, want any
	}{
		{"tiers", p.Tiers, temp.Tiers},
		{"configSchemas", p.ConfigSchemas, temp.ConfigSchemas},
		{"assetRegistry", p.AssetRegistry, temp.AssetRegistry},
		{"hlsl", p.HLSL, temp.HLSL},
		{"layout", p.Layout, temp.Layout},
		{"language", p.Language, temp.Language},
		{"rules", p.Rules, temp.Rules},
		{"tierSignals", p.TierSignals, temp.TierSignals},
		{"curation", p.Curation, temp.Curation},
	}
	for _, check := range checks {
		equal, err := canonicalEqual(check.got, check.want)
		if err != nil {
			return err
		}
		if !equal {
			return fmt.Errorf("F17 overlay drift: committed pack %s differs from curated overlays", check.label)
		}
	}

	// API curated rows: compare normalized top-level annotation/schema/enum/
	// source-resolver/gap arrays, entity subset fields, mappings subset, and
	// non-derived API coverage metadata. Generated OSS entities/mappings are
	// intentionally absent from overlays and remain allowed additions.
	apiOnly := Pack{API: APICatalog{
		AssetAnnotations: expectedAPI.AssetAnnotations,
		Schemas:          expectedAPI.Schemas,
		Enums:            expectedAPI.Enums,
		SourceResolvers:  expectedAPI.SourceResolvers,
		Gaps:             expectedAPI.Gaps,
		NativeOverlays:   expectedAPI.NativeOverlays,
	}}
	NormalizePack(&apiOnly)
	apiChecks := []struct {
		label     string
		got, want any
	}{
		{"api.assetAnnotations", p.API.AssetAnnotations, apiOnly.API.AssetAnnotations},
		{"api.schemas", p.API.Schemas, apiOnly.API.Schemas},
		{"api.enums", p.API.Enums, apiOnly.API.Enums},
		{"api.sourceResolvers", p.API.SourceResolvers, apiOnly.API.SourceResolvers},
		{"api.gaps", p.API.Gaps, apiOnly.API.Gaps},
		{"api.nativeOverlays", p.API.NativeOverlays, apiOnly.API.NativeOverlays},
	}
	for _, check := range apiChecks {
		equal, err := canonicalEqual(check.got, check.want)
		if err != nil {
			return err
		}
		if !equal {
			return fmt.Errorf("F17 overlay drift: committed pack %s differs from curated overlays", check.label)
		}
	}
	// Compare overlay entity fields except provenance (committed pack retains
	// additional generated provenance); every overlay provenance must remain.
	entityTemp := Pack{API: APICatalog{Entities: expectedAPI.Entities}}
	NormalizePack(&entityTemp)
	actualByID := map[string]APIEntity{}
	for _, e := range p.API.Entities {
		actualByID[e.ID] = e
	}
	for _, want := range entityTemp.API.Entities {
		got, ok := actualByID[want.ID]
		if !ok {
			return fmt.Errorf("F17 overlay drift: API entity %q missing from committed pack", want.ID)
		}
		gotCopy, wantCopy := got, want
		gotCopy.Provenance = nil
		wantCopy.Provenance = nil
		equal, err := canonicalEqual(gotCopy, wantCopy)
		if err != nil {
			return err
		}
		if !equal {
			return fmt.Errorf("F17 overlay drift: API entity %q differs from curated overlay", want.ID)
		}
		actualProv := map[string]bool{}
		for _, pr := range got.Provenance {
			actualProv[pr] = true
		}
		for _, pr := range want.Provenance {
			if !actualProv[pr] {
				return fmt.Errorf("F17 overlay drift: API entity %q lost overlay provenance %q", want.ID, pr)
			}
		}
	}
	// Overlay mappings must each exist unchanged in the committed mapping set.
	mappingTemp := Pack{API: APICatalog{Mappings: expectedAPI.Mappings}}
	NormalizePack(&mappingTemp)
	actualMappings := map[string]DocsMapping{}
	for _, m := range p.API.Mappings {
		key := m.Ref + "|" + strings.Join(m.Targets, ",")
		actualMappings[key] = m
	}
	for _, want := range mappingTemp.API.Mappings {
		key := want.Ref + "|" + strings.Join(want.Targets, ",")
		got, ok := actualMappings[key]
		if !ok {
			return fmt.Errorf("F17 overlay drift: docs mapping %q missing from committed pack", want.Ref)
		}
		equal, err := canonicalEqual(got, want)
		if err != nil {
			return err
		}
		if !equal {
			return fmt.Errorf("F17 overlay drift: docs mapping %q differs from curated overlay", want.Ref)
		}
	}
	// API coverage baseline/knownGaps are authored in the overlay; counts are
	// generated and checked by verifyAPICoverageOffline.
	if expectedAPI.Coverage != nil {
		for _, key := range []string{"baseline", "knownGaps"} {
			want, ok := expectedAPI.Coverage[key]
			if !ok {
				continue
			}
			got, exists := p.API.Coverage[key]
			if !exists {
				return fmt.Errorf("F17 overlay drift: api.coverage.%s missing from pack", key)
			}
			equal, err := canonicalEqual(got, want)
			if err != nil {
				return err
			}
			if !equal {
				return fmt.Errorf("F17 overlay drift: api.coverage.%s differs from overlay", key)
			}
		}
	}
	return nil
}
