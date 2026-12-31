// Package generator implements the maintainer-only metadata pack generator.
// It reads a local licensed DragonRuby SDK (read-only, never executed) and
// committed strict-JSON overlays, then emits deterministic canonical packs.
package generator

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/version"
)

type Options struct {
	SDKPath     string
	OverlayDir  string
	OutDir      string
	CoverageOut string
	Check       bool
}

type Result struct {
	Pack         *metadata.Pack
	OutputPath   string
	CoveragePath string
	Changed      bool
}

const maxSDKFileBytes = 1 << 20

var (
	moduleClassRe = regexp.MustCompile(`^\s*(module|class)\s+([A-Z][A-Za-z0-9_:]*)`)
	defRe         = regexp.MustCompile(`^\s*def\s+(self\.)?([A-Za-z_][A-Za-z0-9_!?=]*)\s*(\(([^)]*)\))?`)
	codeSpanRe    = regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_:]*[#.][A-Za-z_][A-Za-z0-9_!?=]*)`")
)

// Generate builds and writes (or checks) the canonical metadata pack.
func Generate(opts Options) (Result, error) {
	if strings.TrimSpace(opts.SDKPath) == "" {
		return Result{}, fmt.Errorf("SDK path is required")
	}
	sdkAbs, err := filepath.Abs(opts.SDKPath)
	if err != nil {
		return Result{}, err
	}
	if info, err := os.Stat(sdkAbs); err != nil || !info.IsDir() {
		return Result{}, fmt.Errorf("SDK path is not a readable directory: %s", opts.SDKPath)
	}
	if opts.OverlayDir == "" {
		opts.OverlayDir = "internal/metadata/overlays"
	}
	if opts.OutDir == "" {
		opts.OutDir = "internal/metadata/packs"
	}
	if isInside(sdkAbs, opts.OutDir) {
		return Result{}, fmt.Errorf("refusing to write generated pack inside SDK path: %s", opts.OutDir)
	}
	if opts.CoverageOut != "" && isInside(sdkAbs, opts.CoverageOut) {
		return Result{}, fmt.Errorf("refusing to write coverage output inside SDK path: %s", opts.CoverageOut)
	}
	rel, rerr := versionFromSDK(sdkAbs)
	if rerr != nil {
		return Result{}, rerr
	}
	overlays, err := loadOverlays(opts.OverlayDir)
	if err != nil {
		return Result{}, err
	}
	merged, err := mergeOverlays(overlays)
	if err != nil {
		return Result{}, err
	}
	// Extract structural OSS Ruby facts and docs candidate mappings. These only
	// add IDs/provenance/candidates; no SDK prose, code samples, or binaries are copied.
	ossEntities, err := extractOSSEntities(sdkAbs)
	if err != nil {
		return Result{}, err
	}
	merged.API.Entities = mergeEntities(merged.API.Entities, ossEntities)
	merged.API.Mappings = mergeMappings(merged.API.Mappings, extractDocsMappings(sdkAbs, merged.API.Entities))

	build := metadata.BuildProvenance{
		ReleaseVersion: rel.String(),
		Provenance:     "SDK docs/version.txt + CHANGELOG-CURR.txt + VERSION.txt (read-only, never executed); generated deterministically by zilant-metadata-gen",
	}
	if b, err := readBounded(filepath.Join(sdkAbs, "VERSION.txt")); err == nil {
		build.BuildDate, build.GitSHA = parseVersionTxt(b)
	}
	hashes := map[string]string{}
	for _, name := range []string{"docs/version.txt", "CHANGELOG-CURR.txt", "VERSION.txt"} {
		if b, err := readBounded(filepath.Join(sdkAbs, filepath.FromSlash(name))); err == nil {
			sum := sha256.Sum256(b)
			hashes[name] = hex.EncodeToString(sum[:])
		}
	}
	if len(hashes) > 0 {
		build.SourceHashes = hashes
	}
	pack := metadata.Pack{
		MetadataSchemaVersion: metadata.SchemaVersion,
		ProfileID:             "dragonruby-" + rel.String(),
		ReleaseVersion:        rel.String(),
		Build:                 build,
		Tiers:                 merged.Tiers,
		ConfigSchemas:         merged.ConfigSchemas,
		AssetRegistry:         merged.AssetRegistry,
		HLSL:                  merged.HLSL,
		Layout:                merged.Layout,
		API:                   merged.API,
		RBS:                   merged.RBS,
		Language:              merged.Language,
		Rules:                 merged.Rules,
		TierSignals:           merged.TierSignals,
		Coverage:              merged.Coverage,
	}
	metadata.NormalizePack(&pack)
	pack.Coverage = computeCoverage(pack)
	if err := metadata.SealPack(&pack); err != nil {
		return Result{}, err
	}
	if err := metadata.ValidatePack(&pack); err != nil {
		return Result{}, fmt.Errorf("generated pack failed validation: %w", err)
	}
	canonical, err := pack.MarshalCanonical()
	if err != nil {
		return Result{}, err
	}
	canonical = append(canonical, '\n')
	outPath := filepath.Join(opts.OutDir, pack.ProfileID+".json")
	if isInside(sdkAbs, outPath) {
		return Result{}, fmt.Errorf("refusing to write generated pack inside SDK path: %s", outPath)
	}
	res := Result{Pack: &pack, OutputPath: outPath}
	if opts.CoverageOut != "" {
		if isInside(sdkAbs, opts.CoverageOut) {
			return Result{}, fmt.Errorf("refusing to write coverage output inside SDK path: %s", opts.CoverageOut)
		}
		res.CoveragePath = opts.CoverageOut
	}
	if opts.Check {
		existing, err := os.ReadFile(outPath)
		if err != nil {
			return res, fmt.Errorf("metadata pack missing or unreadable: %s: %w", outPath, err)
		}
		if !bytes.Equal(existing, canonical) {
			return res, fmt.Errorf("metadata pack is out of date: %s (re-run zilant-metadata-gen)", outPath)
		}
		if opts.CoverageOut != "" {
			covBytes, err := coverageJSON(pack)
			if err != nil {
				return res, err
			}
			if existing, err := os.ReadFile(opts.CoverageOut); err != nil || !bytes.Equal(existing, covBytes) {
				return res, fmt.Errorf("metadata coverage report is out of date: %s", opts.CoverageOut)
			}
		}
		return res, nil
	}
	existing, readErr := os.ReadFile(outPath)
	if readErr != nil || !bytes.Equal(existing, canonical) {
		if err := writeAtomic(outPath, canonical); err != nil {
			return res, err
		}
		res.Changed = true
	}
	if opts.CoverageOut != "" {
		covBytes, err := coverageJSON(pack)
		if err != nil {
			return res, err
		}
		if existing, err := os.ReadFile(opts.CoverageOut); err != nil || !bytes.Equal(existing, covBytes) {
			if err := writeAtomic(opts.CoverageOut, covBytes); err != nil {
				return res, err
			}
			res.Changed = true
		}
	}
	return res, nil
}

func versionFromSDK(sdkAbs string) (version.Version, error) {
	raw, err := readBounded(filepath.Join(sdkAbs, "docs", "version.txt"))
	if err != nil {
		return version.Version{}, fmt.Errorf("read SDK docs/version.txt: %w", err)
	}
	v, err := version.Parse(strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff")))
	if err != nil {
		return version.Version{}, fmt.Errorf("SDK docs/version.txt: %w", err)
	}
	changelog, err := readBounded(filepath.Join(sdkAbs, "CHANGELOG-CURR.txt"))
	if err != nil {
		return version.Version{}, fmt.Errorf("read SDK CHANGELOG-CURR.txt: %w", err)
	}
	top := parseChangelogTopVersion(string(changelog))
	cv, err := version.Parse(top)
	if err != nil {
		return version.Version{}, fmt.Errorf("SDK CHANGELOG-CURR.txt top version: %w", err)
	}
	if !v.Equal(cv) {
		return version.Version{}, fmt.Errorf("SDK release version mismatch: docs/version.txt=%q vs CHANGELOG-CURR.txt=%q", v.String(), cv.String())
	}
	return v, nil
}

func parseChangelogTopVersion(text string) string {
	for _, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		s := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if s == "" {
			continue
		}
		s = strings.TrimSpace(strings.TrimLeft(s, "*"))
		fields := strings.Fields(s)
		if len(fields) == 0 {
			return ""
		}
		return fields[0]
	}
	return ""
}

func parseVersionTxt(raw []byte) (date, git string) {
	text := strings.TrimPrefix(string(raw), "\ufeff")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "date:") {
			date = strings.TrimSpace(line[len("date:"):])
		}
		if strings.HasPrefix(lower, "git:") {
			git = strings.TrimSpace(line[len("git:"):])
		}
	}
	return date, git
}

func readBounded(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("unexpected directory: %s", path)
	}
	if info.Size() > maxSDKFileBytes {
		return nil, fmt.Errorf("file exceeds read limit (%d bytes): %s", maxSDKFileBytes, filepath.Base(path))
	}
	return os.ReadFile(path)
}

func loadOverlays(dir string) ([]metadata.Overlay, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read overlay directory: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no JSON overlays found in %s", dir)
	}
	var out []metadata.Overlay
	seenLayer := map[string]string{}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read overlay %s: %w", name, err)
		}
		var ov metadata.Overlay
		if err := metadata.DecodeStrict(b, &ov, false); err != nil {
			return nil, fmt.Errorf("decode overlay %s: %w", name, err)
		}
		if strings.TrimSpace(ov.Layer) == "" || strings.TrimSpace(ov.Reviewer) == "" || strings.TrimSpace(ov.Source) == "" {
			return nil, fmt.Errorf("overlay %s must define layer, reviewer, and source provenance", name)
		}
		if prev, dup := seenLayer[ov.Layer]; dup {
			return nil, fmt.Errorf("duplicate overlay layer %q in %s and %s", ov.Layer, prev, name)
		}
		seenLayer[ov.Layer] = name
		ov.Reviewer = strings.TrimSpace(ov.Reviewer)
		out = append(out, ov)
	}
	return out, nil
}

func mergeOverlays(overlays []metadata.Overlay) (*metadata.Pack, error) {
	p := &metadata.Pack{MetadataSchemaVersion: metadata.SchemaVersion}
	seenTier := map[string]bool{}
	seenSchema := map[string]bool{}
	seenRule := map[string]bool{}
	seenSignal := map[string]bool{}
	haveAPI := false
	haveAssets := false
	haveHLSL := false
	haveLayout := false
	haveRBS := false
	haveLanguage := false
	haveSignals := false
	for _, ov := range overlays {
		for _, t := range ov.Tiers {
			if seenTier[t.ID] {
				return nil, fmt.Errorf("duplicate tier capability %q across overlays", t.ID)
			}
			seenTier[t.ID] = true
			if t.Reviewer == "" {
				t.Reviewer = ov.Reviewer
			}
			if strings.TrimSpace(t.Provenance) == "" {
				return nil, fmt.Errorf("tier capability %q missing provenance", t.ID)
			}
			p.Tiers = append(p.Tiers, t)
		}
		for _, cs := range ov.ConfigSchemas {
			if seenSchema[cs.ID] {
				return nil, fmt.Errorf("duplicate config schema %q across overlays", cs.ID)
			}
			seenSchema[cs.ID] = true
			if cs.Reviewer == "" {
				cs.Reviewer = ov.Reviewer
			}
			for i := range cs.Keys {
				if len(cs.Keys[i].Provenance) == 0 {
					return nil, fmt.Errorf("config schema %q key %q missing provenance in overlay", cs.ID, cs.Keys[i].Name)
				}
			}
			p.ConfigSchemas = append(p.ConfigSchemas, cs)
		}
		if ov.AssetRegistry != nil {
			if haveAssets {
				return nil, fmt.Errorf("conflicting assetRegistry overlays")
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
					return nil, fmt.Errorf("asset rule %q missing provenance in overlay", ar.Kinds[i].Kind)
				}
			}
			p.AssetRegistry = ar
		}
		if ov.HLSL != nil {
			if haveHLSL {
				return nil, fmt.Errorf("conflicting hlsl overlays")
			}
			haveHLSL = true
			h := *ov.HLSL
			if h.Reviewer == "" {
				h.Reviewer = ov.Reviewer
			}
			p.HLSL = h
		}
		if ov.Layout != nil {
			if haveLayout {
				return nil, fmt.Errorf("conflicting layout overlays")
			}
			haveLayout = true
			l := *ov.Layout
			if l.Reviewer == "" {
				l.Reviewer = ov.Reviewer
			}
			p.Layout = l
		}
		if ov.API != nil {
			if haveAPI {
				return nil, fmt.Errorf("conflicting api overlays")
			}
			haveAPI = true
			api := *ov.API
			for i := range api.Entities {
				if api.Entities[i].Reviewer == "" {
					api.Entities[i].Reviewer = ov.Reviewer
				}
				if len(api.Entities[i].Provenance) == 0 {
					return nil, fmt.Errorf("API entity %q missing provenance in overlay", api.Entities[i].ID)
				}
			}
			for i := range api.Mappings {
				if api.Mappings[i].Reviewer == "" {
					api.Mappings[i].Reviewer = ov.Reviewer
				}
				if strings.TrimSpace(api.Mappings[i].Provenance) == "" {
					return nil, fmt.Errorf("docs mapping %q missing provenance in overlay", api.Mappings[i].Ref)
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
			p.API = api
		}
		if ov.RBS != nil {
			if haveRBS {
				return nil, fmt.Errorf("conflicting rbs overlays")
			}
			haveRBS = true
			r := *ov.RBS
			if r.Reviewer == "" {
				r.Reviewer = ov.Reviewer
			}
			p.RBS = r
		}
		if ov.Language != nil {
			if haveLanguage {
				return nil, fmt.Errorf("conflicting language overlays")
			}
			haveLanguage = true
			l := *ov.Language
			if l.Reviewer == "" {
				l.Reviewer = ov.Reviewer
			}
			p.Language = l
		}
		for _, r := range ov.Rules {
			if seenRule[r.ID] {
				return nil, fmt.Errorf("duplicate rule %q across overlays", r.ID)
			}
			seenRule[r.ID] = true
			if r.Reviewer == "" {
				r.Reviewer = ov.Reviewer
			}
			if len(r.Provenance) == 0 {
				return nil, fmt.Errorf("rule %q missing provenance in overlay", r.ID)
			}
			p.Rules = append(p.Rules, r)
		}
		if ov.TierSignals != nil {
			if haveSignals {
				return nil, fmt.Errorf("conflicting tierSignals overlays")
			}
			haveSignals = true
			for _, s := range *ov.TierSignals {
				if seenSignal[s.ID] {
					return nil, fmt.Errorf("duplicate tier signal %q", s.ID)
				}
				seenSignal[s.ID] = true
				if s.Reviewer == "" {
					s.Reviewer = ov.Reviewer
				}
				p.TierSignals = append(p.TierSignals, s)
			}
		}
	}
	if len(p.Tiers) == 0 || len(p.ConfigSchemas) == 0 || !haveAssets || !haveHLSL || !haveLayout || !haveAPI || !haveRBS || !haveLanguage || len(p.Rules) == 0 || !haveSignals {
		return nil, fmt.Errorf("overlays must define all required sections (tiers, configSchemas, assetRegistry, hlsl, layout, api, rbs, language, rules, tierSignals)")
	}
	return p, nil
}

func mergeEntities(curated, extracted []metadata.APIEntity) []metadata.APIEntity {
	seen := map[string]metadata.APIEntity{}
	for _, e := range curated {
		seen[e.ID] = e
	}
	for _, e := range extracted {
		if existing, ok := seen[e.ID]; ok {
			// Preserve curated reviewed facts; retain generated provenance as audit.
			for _, p := range e.Provenance {
				found := false
				for _, ep := range existing.Provenance {
					if ep == p {
						found = true
						break
					}
				}
				if !found {
					existing.Provenance = append(existing.Provenance, p)
				}
			}
			seen[e.ID] = existing
			continue
		}
		seen[e.ID] = e
	}
	out := make([]metadata.APIEntity, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func mergeMappings(curated, extracted []metadata.DocsMapping) []metadata.DocsMapping {
	seen := map[string]metadata.DocsMapping{}
	for _, m := range curated {
		key := m.Ref + "|" + strings.Join(m.Targets, ",")
		seen[key] = m
	}
	for _, m := range extracted {
		key := m.Ref + "|" + strings.Join(m.Targets, ",")
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = m
	}
	out := make([]metadata.DocsMapping, 0, len(seen))
	for _, m := range seen {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ref != out[j].Ref {
			return out[i].Ref < out[j].Ref
		}
		return strings.Join(out[i].Targets, ",") < strings.Join(out[j].Targets, ",")
	})
	return out
}

func extractOSSEntities(sdkAbs string) ([]metadata.APIEntity, error) {
	root := filepath.Join(sdkAbs, "docs", "oss", "dragon")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, nil
	}
	byID := map[string]metadata.APIEntity{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".rb") || strings.HasSuffix(d.Name(), "_docs.rb") {
			// *_docs.rb are SDK documentation metadata helpers, not runtime API.
			return nil
		}
		rel, err := filepath.Rel(sdkAbs, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		b, err := readBounded(path)
		if err != nil {
			return nil
		}
		type scope struct {
			name   string
			indent int
		}
		var stack []scope
		for i, rawLine := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
			line := strings.TrimSuffix(rawLine, "\r")
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			indent := len(line) - len(strings.TrimLeft(line, " \t"))
			if strings.HasPrefix(trimmed, "end") {
				for len(stack) > 0 && indent <= stack[len(stack)-1].indent {
					stack = stack[:len(stack)-1]
				}
				continue
			}
			if m := moduleClassRe.FindStringSubmatch(line); m != nil {
				name := strings.TrimSpace(m[2])
				for _, existing := range stack {
					_ = existing
				}
				full := name
				if len(stack) > 0 {
					full = stack[len(stack)-1].name + "::" + name
				}
				stack = append(stack, scope{name: full, indent: indent})
				continue
			}
			dm := defRe.FindStringSubmatch(line)
			if dm == nil || len(stack) == 0 {
				continue
			}
			container := stack[len(stack)-1].name
			sep := "#"
			if dm[1] != "" {
				sep = "."
			}
			id := container + sep + dm[2]
			if !metadata.IsValidEntityID(id) {
				continue
			}
			contract := map[string]any{"status": "partial"}
			if params := strings.TrimSpace(dm[4]); params != "" && !strings.ContainsAny(params, "*&:\"'\n") {
				parts := strings.Split(params, ",")
				minArgs, maxArgs := 0, 0
				safe := true
				for _, p := range parts {
					p = strings.TrimSpace(p)
					if p == "" {
						safe = false
						break
					}
					maxArgs++
					if strings.Contains(p, "=") {
						// optional argument; max only
					} else {
						minArgs++
					}
					if strings.ContainsAny(p, " ") && !strings.Contains(p, "=") && !strings.Contains(p, "\\") {
						// simple keyword args are not safe to model as positional arity
						safe = false
						break
					}
				}
				if safe {
					contract["arity"] = map[string]any{"min": minArgs, "max": maxArgs}
				}
			}
			prov := fmt.Sprintf("%s:%d", rel, i+1)
			if existing, ok := byID[id]; ok {
				existing.Provenance = append(existing.Provenance, prov)
				byID[id] = existing
			} else {
				byID[id] = metadata.APIEntity{
					ID:         id,
					Kind:       "method",
					Provider:   "dragonruby",
					Confidence: "oss-verified",
					Contract:   contract,
					Provenance: []string{prov},
					Reviewer:   "generated-from-oss",
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("extract OSS entities: %w", err)
	}
	out := make([]metadata.APIEntity, 0, len(byID))
	for _, e := range byID {
		sort.Strings(e.Provenance)
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func extractDocsMappings(sdkAbs string, entities []metadata.APIEntity) []metadata.DocsMapping {
	root := filepath.Join(sdkAbs, "docs", "api")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	known := map[string]bool{}
	for _, e := range entities {
		known[e.ID] = true
		for _, a := range e.Aliases {
			known[a] = true
		}
	}
	var out []metadata.DocsMapping
	seen := map[string]bool{}
	count := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || count >= 500 {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, err := filepath.Rel(sdkAbs, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		b, err := readBounded(path)
		if err != nil {
			return nil
		}
		for i, rawLine := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
			line := strings.TrimSuffix(rawLine, "\r")
			matches := codeSpanRe.FindAllStringSubmatch(line, -1)
			for _, m := range matches {
				id := m[1]
				if !known[id] {
					continue
				}
				ref := fmt.Sprintf("%s:L%d", rel, i+1)
				key := ref + "|" + id
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, metadata.DocsMapping{
					Ref:        ref,
					Targets:    []string{id},
					Status:     "concept",
					Provenance: ref,
					Reviewer:   "generated-from-docs-candidates",
				})
				count++
				if count >= 500 {
					return nil
				}
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ref != out[j].Ref {
			return out[i].Ref < out[j].Ref
		}
		return strings.Join(out[i].Targets, ",") < strings.Join(out[j].Targets, ",")
	})
	return out
}

func computeCoverage(p metadata.Pack) []metadata.CoverageReport {
	complete, partial := 0, 0
	keyCount := 0
	for _, cs := range p.ConfigSchemas {
		keyCount += len(cs.Keys)
		if cs.Coverage == "complete" {
			complete++
		} else {
			partial++
		}
	}
	assetKinds := map[string]bool{}
	for _, k := range p.AssetRegistry.Kinds {
		assetKinds[k.Kind] = true
	}
	uncertainTiers := 0
	for _, t := range p.Tiers {
		for _, v := range t.Availability {
			if v == "uncertain" {
				uncertainTiers++
			}
		}
	}
	return []metadata.CoverageReport{
		{Area: "api", Counts: map[string]int{
			"entities": len(p.API.Entities), "mappings": len(p.API.Mappings),
			"nativeOverlays": len(p.API.NativeOverlays), "assetAnnotations": len(p.API.AssetAnnotations),
			"gaps": len(p.API.Gaps),
		}, Notes: []string{"initial curated baseline; gaps are explicit and incremental"}},
		{Area: "assets", Counts: map[string]int{"rules": len(p.AssetRegistry.Kinds), "kinds": len(assetKinds)}, Notes: []string{"data/files remain open-set"}},
		{Area: "configSchemas", Counts: map[string]int{"schemas": len(p.ConfigSchemas), "keys": keyCount, "complete": complete, "partial": partial}},
		{Area: "hlsl", Counts: map[string]int{"stages": len(p.HLSL.Stages), "features": len(p.HLSL.Features), "builtins": len(p.HLSL.Builtins)}},
		{Area: "layout", Counts: map[string]int{"layouts": len(p.Layout.Layouts), "exclusions": len(p.Layout.BuiltinExclusions), "fileRoles": len(p.Layout.FileRoles)}, Notes: []string{"config placement verified by 2026-12-30 packaging spike"}},
		{Area: "rbs", Counts: map[string]int{
			"coreProfileEntities": p.RBS.CoreProfile.Coverage.Total,
			"coreAvailable":       p.RBS.CoreProfile.Coverage.Available,
			"coreUncertain":       p.RBS.CoreProfile.Coverage.Uncertain,
			"coreAbsent":          p.RBS.CoreProfile.Coverage.Absent,
			"signaturePacks":      len(p.RBS.SignaturePacks),
			"signatureMethods":    rbsSignatureMethodCount(p.RBS.SignaturePacks),
			"joinOwners":          len(p.RBS.Joins.Owners),
			"joinRows":            len(p.RBS.Joins.Rows),
		}, Notes: []string{"typed F14 core profile, embedded signature packs, and joins"}},
		{Area: "language", Counts: map[string]int{"patchSeries": len(p.Language.PatchSeries), "grammarDeltas": len(p.Language.GrammarDeltas), "divergentSyntax": len(p.Language.DivergentSyntax), "unresolved": len(p.Language.Unresolved)}},
		{Area: "tiers", Counts: map[string]int{"capabilities": len(p.Tiers), "uncertainCells": uncertainTiers, "tierSignals": len(p.TierSignals)}},
	}
}

func rbsSignatureMethodCount(packs []metadata.RBSSignaturePack) int {
	n := 0
	for _, p := range packs {
		n += p.Counts.Methods
	}
	return n
}

func coverageJSON(p metadata.Pack) ([]byte, error) {
	type report struct {
		ProfileID      string                    `json:"profileId"`
		ReleaseVersion string                    `json:"releaseVersion"`
		MetadataSchema int                       `json:"metadataSchemaVersion"`
		Coverage       []metadata.CoverageReport `json:"coverage"`
	}
	b, err := metadata.CanonicalJSON(report{
		ProfileID: p.ProfileID, ReleaseVersion: p.ReleaseVersion,
		MetadataSchema: p.MetadataSchemaVersion, Coverage: p.Coverage,
	}, true)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func isInside(root, target string) bool {
	r, err1 := filepath.Abs(root)
	t, err2 := filepath.Abs(target)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(r, t)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".zilant-metadata-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
