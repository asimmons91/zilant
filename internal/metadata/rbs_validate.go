package metadata

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strings"
)

func validPackID(s string) bool {
	if s == "" || len(s) > 120 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func isIdentifierSegment(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !(r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')) {
				return false
			}
			continue
		}
		if !(r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func isClassModuleName(name string) bool {
	if name == "" {
		return false
	}
	for _, seg := range strings.Split(name, "::") {
		if !isIdentifierSegment(seg) || seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
	}
	return true
}

func isConstantName(name string) bool {
	if name == "" || strings.Contains(name, "#") {
		return false
	}
	parts := strings.Split(name, "::")
	for _, seg := range parts {
		if !isIdentifierSegment(seg) || seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
	}
	return true
}

// SplitMethodID splits Owner#method or Owner.method into components.
func SplitMethodID(id string) (owner, method string, sep byte, ok bool) {
	idxHash := strings.LastIndexByte(id, '#')
	idxDot := strings.LastIndexByte(id, '.')
	idx := idxHash
	sep = '#'
	if idxDot > idx {
		idx = idxDot
		sep = '.'
	}
	if idx <= 0 || idx == len(id)-1 {
		return "", "", 0, false
	}
	// Reject ambiguous IDs containing both separators outside the chosen one.
	owner = id[:idx]
	method = id[idx+1:]
	if strings.ContainsAny(owner, "#.") || strings.ContainsAny(method, "#.") {
		return "", "", 0, false
	}
	if !isClassModuleName(owner) {
		return "", "", 0, false
	}
	if !isValidMethodName(method) {
		return "", "", 0, false
	}
	return owner, method, sep, true
}

func isValidMethodName(name string) bool {
	if name == "" || len(name) > 200 {
		return false
	}
	for _, r := range name {
		if r <= 0x20 || r >= 0x7f || r == '#' || r == '.' {
			return false
		}
	}
	return true
}

// IsValidCoreProfileEntityID reports whether id is valid for kind.
func IsValidCoreProfileEntityID(kind, id string) bool {
	switch kind {
	case "class", "module":
		return isClassModuleName(id)
	case "constant":
		return isConstantName(id)
	case "instance-method":
		owner, _, sep, ok := SplitMethodID(id)
		return ok && sep == '#' && isClassModuleName(owner)
	case "singleton-method":
		owner, _, sep, ok := SplitMethodID(id)
		return ok && sep == '.' && isClassModuleName(owner)
	case "module-function":
		owner, _, sep, ok := SplitMethodID(id)
		return ok && sep == '#' && isClassModuleName(owner)
	default:
		return false
	}
}

// IsValidSignatureDeclarationID reports whether id is valid for declaration kind.
func IsValidSignatureDeclarationID(kind, id string) bool {
	return IsValidCoreProfileEntityID(kind, id)
}

// HeaderIdentifier is a small exported helper for the pack loader.
func ValidClassModuleName(name string) bool { return isClassModuleName(name) }
func ValidMethodName(name string) bool      { return isValidMethodName(name) }
func ValidPackID(id string) bool            { return validPackID(id) }

// ComputeSignatureLayerContentHash computes the canonical layer hash over
// ordered file path/hash records.
func ComputeSignatureLayerContentHash(files []RBSFileHash) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s  %s\n", f.SHA256, f.Path)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ComputeSignatureCombinedHash computes the canonical combined pack hash over
// ordered layer ids/orders and content hashes.
func ComputeSignatureCombinedHash(layers []RBSSignatureLayer) string {
	ordered := append([]RBSSignatureLayer(nil), layers...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Order != ordered[j].Order {
			return ordered[i].Order < ordered[j].Order
		}
		return ordered[i].ID < ordered[j].ID
	})
	h := sha256.New()
	for _, l := range ordered {
		fmt.Fprintf(h, "%d  %s  %s\n", l.Order, l.ID, l.ContentSHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func validateRBS(r *RBSCatalog, p *Pack) error {
	if r == nil || p == nil {
		return fmt.Errorf("rbs section is required")
	}
	if len(r.Provenance) == 0 {
		return fmt.Errorf("rbs section missing provenance")
	}
	if strings.TrimSpace(r.Reviewer) == "" {
		return fmt.Errorf("rbs section missing reviewer")
	}
	if err := validateInlineRBS(&r.InlineRBS, p.Rules); err != nil {
		return err
	}
	if err := validateCoreProfileMetadata(&r.CoreProfile, p); err != nil {
		return err
	}
	if len(r.SignaturePacks) == 0 {
		return fmt.Errorf("rbs.signaturePacks must not be empty")
	}
	packIDs := map[string]bool{}
	allSourcePaths := map[string]string{}
	layerDecls := map[string]map[string]RBSSignatureDeclaration{}
	for i := range r.SignaturePacks {
		sp := &r.SignaturePacks[i]
		if err := validateSignaturePack(sp, p); err != nil {
			return err
		}
		for _, layer := range sp.Layers {
			for _, f := range layer.SourceFiles {
				if prev, dup := allSourcePaths[f.Path]; dup {
					return fmt.Errorf("rbs.signaturePacks duplicate source path %q across packs (%s and %s)", f.Path, prev, sp.ID)
				}
				allSourcePaths[f.Path] = sp.ID
			}
		}
		if packIDs[sp.ID] {
			return fmt.Errorf("duplicate signature pack id %q", sp.ID)
		}
		packIDs[sp.ID] = true
		for _, layer := range sp.Layers {
			if layerDecls[layer.ID] == nil {
				layerDecls[layer.ID] = map[string]RBSSignatureDeclaration{}
			}
			for _, d := range layer.Declarations {
				if _, dup := layerDecls[layer.ID][d.ID]; dup {
					return fmt.Errorf("duplicate signature declaration %q across packs/layers", d.ID)
				}
				layerDecls[layer.ID][d.ID] = d
			}
		}
	}
	if err := validateRBSJoins(&r.Joins, p, layerDecls); err != nil {
		return err
	}
	return nil
}

func validateInlineRBS(in *InlineRBSMetadata, rules []RuleMetadata) error {
	if !in.Enabled {
		return fmt.Errorf("rbs.inlineRbs.enabled must be true")
	}
	if in.Identity != "zilant-inline-rbs-v1" {
		return fmt.Errorf("rbs.inlineRbs.identity must be zilant-inline-rbs-v1")
	}
	if strings.TrimSpace(in.Version) == "" || strings.TrimSpace(in.BaseLanguage) == "" || strings.TrimSpace(in.Spec) == "" {
		return fmt.Errorf("rbs.inlineRbs version/baseLanguage/spec are required")
	}
	if len(in.Sources) == 0 || strings.TrimSpace(in.Sources[0]) == "" {
		return fmt.Errorf("rbs.inlineRbs sources are required")
	}
	if in.DiagnosticProvider != "rbs" {
		return fmt.Errorf("rbs.inlineRbs.diagnosticProvider must be rbs")
	}
	if len(in.DiagnosticCodes) == 0 {
		return fmt.Errorf("rbs.inlineRbs.diagnosticCodes must not be empty")
	}
	ruleByID := map[string]RuleMetadata{}
	for _, rule := range rules {
		ruleByID[rule.ID] = rule
	}
	seen := map[string]bool{}
	for _, code := range in.DiagnosticCodes {
		if seen[code] {
			return fmt.Errorf("rbs.inlineRbs duplicate diagnostic code %q", code)
		}
		seen[code] = true
		rule, ok := ruleByID[code]
		if !ok || rule.Provider != in.DiagnosticProvider {
			return fmt.Errorf("rbs.inlineRbs diagnostic code %q missing provider rbs rule", code)
		}
	}
	for _, rule := range rules {
		if rule.Provider == in.DiagnosticProvider && !seen[rule.ID] {
			return fmt.Errorf("rbs.inlineRbs diagnosticCodes missing provider rbs rule %q", rule.ID)
		}
	}
	return nil
}

func validateCoreProfileMetadata(cp *CoreProfileMetadata, p *Pack) error {
	if cp.ID != "mruby-core-profile" {
		return fmt.Errorf("rbs.coreProfile.id must be mruby-core-profile")
	}
	if cp.SchemaVersion != 1 {
		return fmt.Errorf("rbs.coreProfile unsupported schemaVersion %d", cp.SchemaVersion)
	}
	if strings.TrimSpace(cp.Version) == "" || strings.TrimSpace(cp.MRubyVersion) == "" || strings.TrimSpace(cp.MRubyCommit) == "" {
		return fmt.Errorf("rbs.coreProfile version/mrubyVersion/mrubyCommit are required")
	}
	if cp.EngineProfileID != p.ProfileID || cp.ReleaseVersion != p.ReleaseVersion {
		return fmt.Errorf("rbs.coreProfile profile/release mismatch (%q/%q vs %q/%q)", cp.EngineProfileID, cp.ReleaseVersion, p.ProfileID, p.ReleaseVersion)
	}
	for name, h := range map[string]string{
		"upstreamArchiveSha256": cp.UpstreamArchiveSHA256, "upstreamSourceTreeSha256": cp.UpstreamSourceTreeSHA256,
		"patchedSourceTreeSha256": cp.PatchedSourceTreeSHA256,
	} {
		if !sha256HexRe.MatchString(h) {
			return fmt.Errorf("rbs.coreProfile %s invalid sha256 %q", name, h)
		}
	}
	if cp.PatchedSourceTreeFiles <= 0 {
		return fmt.Errorf("rbs.coreProfile patchedSourceTreeFiles must be positive")
	}
	if len(cp.PatchSeries) == 0 {
		return fmt.Errorf("rbs.coreProfile patchSeries must not be empty")
	}
	patchSet := map[string]string{}
	for _, ps := range cp.PatchSeries {
		if strings.TrimSpace(ps.Name) == "" || !sha256HexRe.MatchString(ps.SHA256) {
			return fmt.Errorf("rbs.coreProfile patch series entry %q invalid name/hash", ps.Name)
		}
		if _, dup := patchSet[ps.Name]; dup {
			return fmt.Errorf("rbs.coreProfile duplicate patch series entry %q", ps.Name)
		}
		patchSet[ps.Name] = ps.SHA256
	}
	if len(p.Language.PatchSeries) > 0 {
		if len(p.Language.PatchSeries) != len(cp.PatchSeries) {
			return fmt.Errorf("rbs.coreProfile patchSeries count does not match language.patchSeries")
		}
		for _, lp := range p.Language.PatchSeries {
			if patchSet[lp.Name] != lp.SHA256 {
				return fmt.Errorf("rbs.coreProfile patchSeries entry %q does not match language.patchSeries", lp.Name)
			}
		}
	}
	if len(cp.Inventory) == 0 {
		return fmt.Errorf("rbs.coreProfile inventory must not be empty")
	}
	seenGroup := map[string]bool{}
	seenID := map[string]string{}
	aliasOwner := map[string]string{}
	actualStatus := map[string]string{}
	actualKind := map[string]string{}
	byKind := map[string]*CoreStatusCounts{}
	entityByID := map[string]*CoreProfileEntity{}
	for gi := range cp.Inventory {
		g := &cp.Inventory[gi]
		if !coreProfileKinds[g.Kind] {
			return fmt.Errorf("rbs.coreProfile inventory group has invalid kind %q", g.Kind)
		}
		if seenGroup[g.Kind] {
			return fmt.Errorf("rbs.coreProfile duplicate inventory kind %q", g.Kind)
		}
		seenGroup[g.Kind] = true
		if len(g.Entities) == 0 {
			return fmt.Errorf("rbs.coreProfile inventory group %q must not be empty", g.Kind)
		}
		kc := byKind[g.Kind]
		if kc == nil {
			kc = &CoreStatusCounts{}
			byKind[g.Kind] = kc
		}
		for ei := range g.Entities {
			e := &g.Entities[ei]
			if e.Kind != g.Kind {
				return fmt.Errorf("rbs.coreProfile entity %q kind %q does not match group %q", e.ID, e.Kind, g.Kind)
			}
			if !IsValidCoreProfileEntityID(e.Kind, e.ID) {
				return fmt.Errorf("rbs.coreProfile entity %q invalid id for kind %q", e.ID, e.Kind)
			}
			if prev, dup := seenID[e.ID]; dup {
				return fmt.Errorf("rbs.coreProfile duplicate entity id %q (kinds %s and %s)", e.ID, prev, e.Kind)
			}
			seenID[e.ID] = e.Kind
			if !coreProfileStatuses[e.Status] {
				return fmt.Errorf("rbs.coreProfile entity %q invalid status %q", e.ID, e.Status)
			}
			if len(e.Provenance) == 0 {
				return fmt.Errorf("rbs.coreProfile entity %q missing provenance", e.ID)
			}
			positive := false
			absence := false
			for _, ev := range e.Provenance {
				if !coreProvenanceKinds[ev.Kind] || strings.TrimSpace(ev.Ref) == "" {
					return fmt.Errorf("rbs.coreProfile entity %q has invalid provenance entry", e.ID)
				}
				switch ev.Kind {
				case "source":
					if strings.HasPrefix(ev.Ref, "src/") || strings.HasPrefix(ev.Ref, "mrblib/") {
						positive = true
					}
				case "presym", "reference-build", "oss-runtime", "review":
					positive = true
				case "absence":
					absence = true
				}
			}
			switch e.Status {
			case "available":
				if !positive {
					return fmt.Errorf("rbs.coreProfile available entity %q lacks positive source/presym/reference/OSS/review evidence", e.ID)
				}
			case "absent":
				if !absence || strings.TrimSpace(e.Notes) == "" {
					return fmt.Errorf("rbs.coreProfile absent entity %q requires absence evidence and notes", e.ID)
				}
			case "uncertain":
				if strings.TrimSpace(e.Notes) == "" {
					return fmt.Errorf("rbs.coreProfile uncertain entity %q requires explicit notes", e.ID)
				}
			}
			if strings.TrimSpace(e.Reviewer) == "" {
				return fmt.Errorf("rbs.coreProfile entity %q missing reviewer", e.ID)
			}
			for _, ref := range e.PatchRefs {
				if _, ok := patchSet[ref]; !ok {
					return fmt.Errorf("rbs.coreProfile entity %q references unknown patch %q", e.ID, ref)
				}
			}
			for _, alias := range e.Aliases {
				if alias == e.ID {
					return fmt.Errorf("rbs.coreProfile entity %q aliases itself", e.ID)
				}
				if !coreAliasValidForKind(e.Kind, e.ID, alias) {
					return fmt.Errorf("rbs.coreProfile entity %q invalid alias %q", e.ID, alias)
				}
				if prev, exists := aliasOwner[alias]; exists && prev != e.ID {
					return fmt.Errorf("rbs.coreProfile alias collision %q between %q and %q", alias, prev, e.ID)
				}
				aliasOwner[alias] = e.ID
			}
			actualStatus[e.ID] = e.Status
			actualKind[e.ID] = e.Kind
			entityByID[e.ID] = e
			switch e.Status {
			case "available":
				kc.Available++
			case "absent":
				kc.Absent++
			case "uncertain":
				kc.Uncertain++
			}
		}
	}
	for alias := range aliasOwner {
		if _, exists := seenID[alias]; exists {
			return fmt.Errorf("rbs.coreProfile alias %q collides with canonical entity id", alias)
		}
	}
	// Patch-changed inventory must exactly reflect entities with patch refs.
	pcSet := map[string]PatchChangedAPI{}
	for _, pc := range cp.PatchChanged {
		if pc.EntityID == "" || len(pc.PatchRefs) == 0 {
			return fmt.Errorf("rbs.coreProfile patchChanged entry invalid for %q", pc.EntityID)
		}
		if _, dup := pcSet[pc.EntityID]; dup {
			return fmt.Errorf("rbs.coreProfile duplicate patchChanged entry %q", pc.EntityID)
		}
		pcSet[pc.EntityID] = pc
	}
	for id, pc := range pcSet {
		if _, ok := entityByID[id]; !ok {
			return fmt.Errorf("rbs.coreProfile patchChanged references dangling entity %q", id)
		}
		for _, ref := range pc.PatchRefs {
			if _, ok := patchSet[ref]; !ok {
				return fmt.Errorf("rbs.coreProfile patchChanged entity %q references unknown patch %q", id, ref)
			}
		}
	}
	for id, e := range entityByID {
		pc, listed := pcSet[id]
		if len(e.PatchRefs) > 0 && !listed {
			return fmt.Errorf("rbs.coreProfile patch-changed entity %q missing from patchChanged list", id)
		}
		if len(e.PatchRefs) == 0 && listed {
			return fmt.Errorf("rbs.coreProfile patchChanged entry %q references entity without patchRefs", id)
		}
		if listed {
			if pc.Status != e.Status || !sameStringSet(pc.PatchRefs, e.PatchRefs) {
				return fmt.Errorf("rbs.coreProfile patchChanged entry %q does not match entity", id)
			}
		}
	}
	if len(pcSet) != len(cp.PatchChanged) {
		return fmt.Errorf("rbs.coreProfile patchChanged duplicate entry")
	}
	// Coverage must exactly match inventory.
	total := 0
	var avail, absent, unc int
	for kind, kc := range byKind {
		total += kc.Available + kc.Absent + kc.Uncertain
		avail += kc.Available
		absent += kc.Absent
		unc += kc.Uncertain
		_ = kind
	}
	if cp.Coverage.Total != total || cp.Coverage.Available != avail || cp.Coverage.Absent != absent || cp.Coverage.Uncertain != unc || cp.Coverage.PatchChanged != len(cp.PatchChanged) {
		return fmt.Errorf("rbs.coreProfile coverage summary does not match inventory")
	}
	if len(cp.Coverage.ByKind) != len(byKind) {
		return fmt.Errorf("rbs.coreProfile coverage byKind does not match inventory")
	}
	for kind, want := range byKind {
		if got, ok := cp.Coverage.ByKind[kind]; !ok || got != *want {
			return fmt.Errorf("rbs.coreProfile coverage byKind %q does not match inventory", kind)
		}
	}
	if strings.TrimSpace(p.Language.MRubyVersion) != "" && cp.MRubyVersion != p.Language.MRubyVersion {
		return fmt.Errorf("rbs.coreProfile mrubyVersion %q does not match language.mrubyVersion %q", cp.MRubyVersion, p.Language.MRubyVersion)
	}
	if len(cp.Provenance) == 0 || strings.TrimSpace(cp.Reviewer) == "" {
		return fmt.Errorf("rbs.coreProfile missing provenance/reviewer")
	}
	return nil
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	as := append([]string(nil), a...)
	bs := append([]string(nil), b...)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

func coreAliasValidForKind(kind, id, alias string) bool {
	if kind == "class" || kind == "module" {
		return isClassModuleName(alias)
	}
	entityOwner, _, entitySep, ok := SplitMethodID(id)
	if !ok {
		return false
	}
	owner, _, sep, ok := SplitMethodID(alias)
	if !ok || owner != entityOwner {
		return false
	}
	switch kind {
	case "instance-method":
		return entitySep == '#' && sep == '#'
	case "singleton-method":
		return entitySep == '.' && sep == '.'
	case "module-function":
		// Canonical id uses #; the singleton dual alias uses dot.
		return entitySep == '#' && sep == '.'
	default:
		return false
	}
}

func validateSignaturePack(sp *RBSSignaturePack, p *Pack) error {
	if !validPackID(sp.ID) {
		return fmt.Errorf("rbs.signaturePacks invalid id %q", sp.ID)
	}
	if sp.SchemaVersion != 1 {
		return fmt.Errorf("rbs.signaturePacks %q unsupported schemaVersion %d", sp.ID, sp.SchemaVersion)
	}
	if strings.TrimSpace(sp.Version) == "" || strings.TrimSpace(sp.ParserLanguage) == "" {
		return fmt.Errorf("rbs.signaturePacks %q missing version/parserLanguage", sp.ID)
	}
	if sp.ParserSchemaVersion != 1 {
		return fmt.Errorf("rbs.signaturePacks %q unsupported parserSchemaVersion %d", sp.ID, sp.ParserSchemaVersion)
	}
	if sp.EngineProfileID != p.ProfileID || sp.ReleaseVersion != p.ReleaseVersion {
		return fmt.Errorf("rbs.signaturePacks %q profile/release mismatch", sp.ID)
	}
	if len(sp.Layers) != 2 {
		return fmt.Errorf("rbs.signaturePacks %q must define core and dragonruby layers", sp.ID)
	}
	layerIDs := map[string]bool{}
	orders := map[int]bool{}
	seenCanon := map[string]RBSSignatureDeclaration{}
	seenAlias := map[string]string{}
	seenSourcePaths := map[string]string{}
	layerDecls := map[string]map[string]RBSSignatureDeclaration{}
	for _, layer := range sp.Layers {
		if layer.ID != "core" && layer.ID != "dragonruby" {
			return fmt.Errorf("rbs.signaturePacks %q invalid layer id %q", sp.ID, layer.ID)
		}
		if layerIDs[layer.ID] {
			return fmt.Errorf("rbs.signaturePacks %q duplicate layer %q", sp.ID, layer.ID)
		}
		layerIDs[layer.ID] = true
		wantOrder := 1
		if layer.ID == "dragonruby" {
			wantOrder = 2
		}
		if layer.Order != wantOrder {
			return fmt.Errorf("rbs.signaturePacks %q layer %q order must be %d", sp.ID, layer.ID, wantOrder)
		}
		if orders[layer.Order] {
			return fmt.Errorf("rbs.signaturePacks %q duplicate layer order %d", sp.ID, layer.Order)
		}
		orders[layer.Order] = true
		if len(layer.SourceFiles) == 0 {
			return fmt.Errorf("rbs.signaturePacks %q layer %q has no source files", sp.ID, layer.ID)
		}
		for _, f := range layer.SourceFiles {
			if f.Path == "" || strings.Contains(f.Path, "\\") || strings.HasPrefix(f.Path, "/") || path.Clean(f.Path) != f.Path || strings.HasPrefix(path.Clean(f.Path), "../") || !strings.HasSuffix(f.Path, ".rbs") {
				return fmt.Errorf("rbs.signaturePacks %q layer %q invalid source path %q", sp.ID, layer.ID, f.Path)
			}
			if prev, dup := seenSourcePaths[f.Path]; dup {
				return fmt.Errorf("rbs.signaturePacks %q duplicate source path %q across layers %s and %s", sp.ID, f.Path, prev, layer.ID)
			}
			seenSourcePaths[f.Path] = layer.ID
			if !sha256HexRe.MatchString(f.SHA256) {
				return fmt.Errorf("rbs.signaturePacks %q layer %q source %q invalid sha256", sp.ID, layer.ID, f.Path)
			}
		}
		wantLayerHash := ComputeSignatureLayerContentHash(layer.SourceFiles)
		if layer.ContentSHA256 != wantLayerHash {
			return fmt.Errorf("rbs.signaturePacks %q layer %q content hash mismatch", sp.ID, layer.ID)
		}
		if len(layer.Declarations) == 0 {
			return fmt.Errorf("rbs.signaturePacks %q layer %q has no declarations", sp.ID, layer.ID)
		}
		ld := map[string]RBSSignatureDeclaration{}
		layerCounts := RBSSignatureCounts{}
		for _, d := range layer.Declarations {
			if !signatureKinds[d.Kind] {
				return fmt.Errorf("rbs.signaturePacks %q layer %q declaration %q invalid kind %q", sp.ID, layer.ID, d.ID, d.Kind)
			}
			if !IsValidSignatureDeclarationID(d.Kind, d.ID) {
				return fmt.Errorf("rbs.signaturePacks %q layer %q declaration %q invalid id for kind %q", sp.ID, layer.ID, d.ID, d.Kind)
			}
			if !signatureStatuses[d.Status] {
				return fmt.Errorf("rbs.signaturePacks %q layer %q declaration %q invalid status %q", sp.ID, layer.ID, d.ID, d.Status)
			}
			if _, dup := ld[d.ID]; dup {
				return fmt.Errorf("rbs.signaturePacks %q layer %q duplicate declaration id %q", sp.ID, layer.ID, d.ID)
			}
			if prev, dup := seenCanon[d.ID]; dup {
				// Core and DragonRuby layers may reopen the same core class/module
				// or method (same canonical ID/kind/owner); duplicates within a
				// layer are rejected above.
				if prev.Kind != d.Kind || prev.Owner != d.Owner {
					return fmt.Errorf("rbs.signaturePacks conflicting declaration id %q across layers", d.ID)
				}
			} else {
				seenCanon[d.ID] = d
			}
			if isMethodKind(d.Kind) {
				owner, _, sep, ok := SplitMethodID(d.ID)
				if !ok {
					return fmt.Errorf("rbs.signaturePacks %q declaration %q invalid method id", sp.ID, d.ID)
				}
				if d.Owner != owner {
					return fmt.Errorf("rbs.signaturePacks %q declaration %q owner %q mismatch", sp.ID, d.ID, d.Owner)
				}
				if (d.Kind == "singleton-method" && sep != '.') || ((d.Kind == "instance-method" || d.Kind == "module-function") && sep != '#') {
					return fmt.Errorf("rbs.signaturePacks %q declaration %q separator/kind mismatch", sp.ID, d.ID)
				}
			} else if d.Owner != "" {
				return fmt.Errorf("rbs.signaturePacks %q declaration %q non-method must not set owner", sp.ID, d.ID)
			}
			for _, alias := range d.Aliases {
				if alias == d.ID {
					return fmt.Errorf("rbs.signaturePacks %q declaration %q aliases itself", sp.ID, d.ID)
				}
				if isNamespaceKind(d.Kind) {
					if !isClassModuleName(alias) {
						return fmt.Errorf("rbs.signaturePacks %q declaration %q invalid class/module alias %q", sp.ID, d.ID, alias)
					}
				} else {
					aowner, _, sep, ok := SplitMethodID(alias)
					if !ok {
						return fmt.Errorf("rbs.signaturePacks %q declaration %q invalid alias %q", sp.ID, d.ID, alias)
					}
					if aowner != d.Owner {
						return fmt.Errorf("rbs.signaturePacks %q declaration %q alias %q owner mismatch", sp.ID, d.ID, alias)
					}
					switch d.Kind {
					case "instance-method":
						if sep != '#' {
							return fmt.Errorf("rbs.signaturePacks %q declaration %q instance alias %q separator mismatch", sp.ID, d.ID, alias)
						}
					case "singleton-method":
						if sep != '.' {
							return fmt.Errorf("rbs.signaturePacks %q declaration %q singleton alias %q separator mismatch", sp.ID, d.ID, alias)
						}
					case "module-function":
						if sep != '.' {
							return fmt.Errorf("rbs.signaturePacks %q declaration %q module-function alias %q must use singleton dot form", sp.ID, d.ID, alias)
						}
					}
				}
				if prev, dup := seenAlias[alias]; dup {
					return fmt.Errorf("rbs.signaturePacks alias collision %q between %q and %q", alias, prev, d.ID)
				}
				seenAlias[alias] = d.ID
			}
			ld[d.ID] = d
			if isMethodKind(d.Kind) {
				layerCounts.Methods++
			} else {
				layerCounts.Declarations++
			}
			switch d.Status {
			case "signed":
				layerCounts.Signed++
			case "untyped":
				layerCounts.Untyped++
			case "deferred":
				layerCounts.Deferred++
			}
		}
		if !countsEqual(layer.Counts, layerCounts) {
			return fmt.Errorf("rbs.signaturePacks %q layer %q counts do not match declarations", sp.ID, layer.ID)
		}
		layerDecls[layer.ID] = ld
	}
	if !layerIDs["core"] || !layerIDs["dragonruby"] {
		return fmt.Errorf("rbs.signaturePacks %q must include core and dragonruby layers", sp.ID)
	}
	for alias, owner := range seenAlias {
		if other, exists := seenCanon[alias]; exists && other.ID != owner {
			return fmt.Errorf("rbs.signaturePacks alias %q collides with declaration id %q", alias, other.ID)
		}
	}
	wantCombined := ComputeSignatureCombinedHash(sp.Layers)
	if sp.CombinedContentSHA256 != wantCombined {
		return fmt.Errorf("rbs.signaturePacks %q combined content hash mismatch", sp.ID)
	}
	if sp.EmbeddedAsset == "" || strings.Contains(sp.EmbeddedAsset, "\\") || strings.HasPrefix(sp.EmbeddedAsset, "/") || path.Clean(sp.EmbeddedAsset) != sp.EmbeddedAsset || strings.HasPrefix(path.Clean(sp.EmbeddedAsset), "../") || !strings.HasPrefix(sp.EmbeddedAsset, "internal/rbssigs/packs/") {
		return fmt.Errorf("rbs.signaturePacks %q invalid embeddedAsset %q", sp.ID, sp.EmbeddedAsset)
	}
	if len(sp.Attribution) == 0 {
		return fmt.Errorf("rbs.signaturePacks %q missing attribution", sp.ID)
	}
	licenses := map[string]bool{}
	for _, a := range sp.Attribution {
		if strings.TrimSpace(a.Subject) == "" || strings.TrimSpace(a.License) == "" || strings.TrimSpace(a.Copyright) == "" || strings.TrimSpace(a.Source) == "" {
			return fmt.Errorf("rbs.signaturePacks %q attribution entry missing required fields", sp.ID)
		}
		licenses[a.License] = true
	}
	if !licenses["BSD-2-Clause"] || !licenses["MIT"] {
		return fmt.Errorf("rbs.signaturePacks %q attribution must include BSD-2-Clause and MIT provenance", sp.ID)
	}
	var total RBSSignatureCounts
	for _, l := range sp.Layers {
		total.Declarations += l.Counts.Declarations
		total.Methods += l.Counts.Methods
		total.Signed += l.Counts.Signed
		total.Untyped += l.Counts.Untyped
		total.Deferred += l.Counts.Deferred
	}
	if !countsEqual(sp.Counts, total) {
		return fmt.Errorf("rbs.signaturePacks %q aggregate counts do not match layers", sp.ID)
	}
	if len(sp.Provenance) == 0 || strings.TrimSpace(sp.Reviewer) == "" {
		return fmt.Errorf("rbs.signaturePacks %q missing provenance/reviewer", sp.ID)
	}
	return nil
}

func countsEqual(a, b RBSSignatureCounts) bool { return a == b }

// ComputeCoreCoverage derives the deterministic core-profile coverage summary.
func ComputeCoreCoverage(groups []CoreProfileGroup, patchChanged int) CoreProfileCoverage {
	cov := CoreProfileCoverage{ByKind: map[string]CoreStatusCounts{}, PatchChanged: patchChanged}
	for _, g := range groups {
		var kc CoreStatusCounts
		for _, e := range g.Entities {
			switch e.Status {
			case "available":
				kc.Available++
				cov.Available++
			case "absent":
				kc.Absent++
				cov.Absent++
			case "uncertain":
				kc.Uncertain++
				cov.Uncertain++
			}
			cov.Total++
		}
		cov.ByKind[g.Kind] = kc
	}
	return cov
}

// ComputeSignatureCounts derives deterministic declaration/signature counts.
func ComputeSignatureCounts(decls []RBSSignatureDeclaration) RBSSignatureCounts {
	var c RBSSignatureCounts
	for _, d := range decls {
		if isMethodKind(d.Kind) {
			c.Methods++
		} else {
			c.Declarations++
		}
		switch d.Status {
		case "signed":
			c.Signed++
		case "untyped":
			c.Untyped++
		case "deferred":
			c.Deferred++
		}
	}
	return c
}

// ComputeJoinCoverage derives deterministic join coverage counts from rows.
// Missing is always zero for a validated row set; missing-source checks are
// performed by validation.
func ComputeJoinCoverage(rows []RBSJoinRow) RBSJoinCoverage {
	cov := RBSJoinCoverage{BySourceKind: map[string]RBSJoinStatusCounts{}}
	for _, kind := range []string{"api-entity", "core-profile"} {
		cov.BySourceKind[kind] = RBSJoinStatusCounts{}
	}
	for _, r := range rows {
		sc := cov.BySourceKind[r.SourceKind]
		sc.Total++
		sc.Joined++
		switch r.SignatureStatus {
		case "signed":
			sc.Signed++
			cov.Signed++
		case "untyped":
			sc.Untyped++
			cov.Untyped++
		case "deferred":
			sc.Deferred++
			cov.Deferred++
		}
		cov.BySourceKind[r.SourceKind] = sc
		cov.Total++
		cov.Joined++
	}
	return cov
}

// ValidateSignaturePackMetadata validates a standalone manifest-shaped
// signature-pack description against a profile identity.
func ValidateSignaturePackMetadata(sp *RBSSignaturePack, profileID, releaseVersion string) error {
	if sp == nil {
		return fmt.Errorf("nil signature pack")
	}
	p := &Pack{ProfileID: profileID, ReleaseVersion: releaseVersion}
	return validateSignaturePack(sp, p)
}

func isNamespaceKind(kind string) bool {
	return kind == "class" || kind == "module"
}

func isMethodKind(kind string) bool {
	return kind == "instance-method" || kind == "singleton-method" || kind == "module-function"
}

func validateRBSJoins(j *RBSJoins, p *Pack, layerDecls map[string]map[string]RBSSignatureDeclaration) error {
	if j == nil {
		return fmt.Errorf("rbs.joins is required")
	}
	if len(j.Provenance) == 0 || strings.TrimSpace(j.Reviewer) == "" {
		return fmt.Errorf("rbs.joins missing provenance/reviewer")
	}
	ownerByName := map[string]RBSOwnerJoin{}
	for _, o := range j.Owners {
		if !strings.HasPrefix(o.ID, "owner:") || o.Name == "" || o.ID != "owner:"+o.Name {
			return fmt.Errorf("rbs.joins owner %q invalid id/name", o.ID)
		}
		if !isClassModuleName(o.Name) {
			return fmt.Errorf("rbs.joins owner %q invalid namespace name", o.Name)
		}
		if o.Kind != "class" && o.Kind != "module" {
			return fmt.Errorf("rbs.joins owner %q invalid kind %q", o.Name, o.Kind)
		}
		if o.SignatureID != o.Name || o.SignatureLayer != "dragonruby" {
			return fmt.Errorf("rbs.joins owner %q signature binding invalid", o.Name)
		}
		if o.Availability != "available" || !signatureStatuses[o.SignatureStatus] {
			return fmt.Errorf("rbs.joins owner %q must be available with valid signature status", o.Name)
		}
		if len(o.Provenance) == 0 || strings.TrimSpace(o.Reviewer) == "" {
			return fmt.Errorf("rbs.joins owner %q missing provenance/reviewer", o.Name)
		}
		if _, dup := ownerByName[o.Name]; dup {
			return fmt.Errorf("rbs.joins duplicate owner %q", o.Name)
		}
		decl, ok := layerDecls[o.SignatureLayer][o.SignatureID]
		if !ok || decl.Kind != o.Kind {
			return fmt.Errorf("rbs.joins owner %q target declaration %q missing/kind mismatch", o.Name, o.SignatureID)
		}
		if o.SignatureStatus != decl.Status {
			return fmt.Errorf("rbs.joins owner %q status %q diverges from signature declaration status %q", o.Name, o.SignatureStatus, decl.Status)
		}
		ownerByName[o.Name] = o
	}
	apiByID := map[string]*APIEntity{}
	apiOwnerNames := map[string]bool{}
	for i := range p.API.Entities {
		e := &p.API.Entities[i]
		apiByID[e.ID] = e
		owner, _, _, ok := SplitMethodID(e.ID)
		if !ok {
			// Metadata IDs may contain aliases/other shapes; derive owner conservatively.
			owner = apiOwnerFromID(e.ID)
		}
		if owner == "" {
			return fmt.Errorf("rbs.joins cannot derive owner for API entity %q", e.ID)
		}
		apiOwnerNames[owner] = true
		if _, ok := ownerByName[owner]; !ok {
			return fmt.Errorf("rbs.joins missing owner join for API owner %q", owner)
		}
	}
	for name := range ownerByName {
		if !apiOwnerNames[name] {
			return fmt.Errorf("rbs.joins owner %q has no metadata API entity", name)
		}
	}
	coreEntities := map[string]CoreProfileEntity{}
	for _, g := range p.RBS.CoreProfile.Inventory {
		for _, e := range g.Entities {
			coreEntities[e.ID] = e
		}
	}
	rowID := map[string]bool{}
	apiRows := map[string]RBSJoinRow{}
	coreRows := map[string]RBSJoinRow{}
	targetSeen := map[string]string{}
	actualCov := RBSJoinCoverage{BySourceKind: map[string]RBSJoinStatusCounts{}}
	for _, row := range j.Rows {
		if row.ID == "" || rowID[row.ID] {
			return fmt.Errorf("rbs.joins duplicate/invalid row id %q", row.ID)
		}
		rowID[row.ID] = true
		if row.SourceKind != "api-entity" && row.SourceKind != "core-profile" {
			return fmt.Errorf("rbs.joins row %q invalid sourceKind %q", row.ID, row.SourceKind)
		}
		if row.TargetKind != "declaration" && row.TargetKind != "member" {
			return fmt.Errorf("rbs.joins row %q invalid targetKind %q", row.ID, row.TargetKind)
		}
		if !coreProfileStatuses[row.Availability] || !signatureStatuses[row.SignatureStatus] {
			return fmt.Errorf("rbs.joins row %q invalid availability/signature status", row.ID)
		}
		if len(row.Provenance) == 0 || strings.TrimSpace(row.Reviewer) == "" {
			return fmt.Errorf("rbs.joins row %q missing provenance/reviewer", row.ID)
		}
		if row.SignatureStatus != "signed" && strings.TrimSpace(row.Rationale) == "" {
			return fmt.Errorf("rbs.joins row %q status %s requires rationale", row.ID, row.SignatureStatus)
		}
		if row.TargetLayer != "core" && row.TargetLayer != "dragonruby" {
			return fmt.Errorf("rbs.joins row %q invalid targetLayer %q", row.ID, row.TargetLayer)
		}
		decl, ok := layerDecls[row.TargetLayer][row.TargetID]
		if !ok {
			return fmt.Errorf("rbs.joins row %q dangling target %s/%s", row.ID, row.TargetLayer, row.TargetID)
		}
		wantTargetKind := "declaration"
		if isMethodKind(decl.Kind) {
			wantTargetKind = "member"
		}
		if row.TargetKind != wantTargetKind {
			return fmt.Errorf("rbs.joins row %q target %q kind %q does not match targetKind %q", row.ID, row.TargetID, decl.Kind, row.TargetKind)
		}
		if row.SignatureStatus != decl.Status {
			return fmt.Errorf("rbs.joins row %q status %q diverges from declaration %q status %q", row.ID, row.SignatureStatus, row.TargetID, decl.Status)
		}
		key := row.TargetLayer + ":" + row.TargetID
		if _, dup := targetSeen[key]; dup {
			return fmt.Errorf("rbs.joins row %q duplicate target %s", row.ID, key)
		}
		targetSeen[key] = row.SourceID
		sc := actualCov.BySourceKind[row.SourceKind]
		sc.Total++
		sc.Joined++
		switch row.SignatureStatus {
		case "signed":
			sc.Signed++
			actualCov.Signed++
		case "untyped":
			sc.Untyped++
			actualCov.Untyped++
		case "deferred":
			sc.Deferred++
			actualCov.Deferred++
		}
		actualCov.BySourceKind[row.SourceKind] = sc
		actualCov.Total++
		actualCov.Joined++
		switch row.SourceKind {
		case "api-entity":
			e, ok := apiByID[row.SourceID]
			if !ok {
				return fmt.Errorf("rbs.joins row %q references unknown API entity %q", row.ID, row.SourceID)
			}
			if row.TargetLayer != "dragonruby" {
				return fmt.Errorf("rbs.joins API row %q must target dragonruby layer", row.ID)
			}
			if row.Availability != "available" {
				return fmt.Errorf("rbs.joins API row %q availability must be available", row.ID)
			}
			if _, dup := apiRows[row.SourceID]; dup {
				return fmt.Errorf("rbs.joins duplicate row for API entity %q", row.SourceID)
			}
			apiRows[row.SourceID] = row
			owner, _, sep, ok := SplitMethodID(e.ID)
			if !ok {
				owner = apiOwnerFromID(e.ID)
			}
			if decl.Owner != owner {
				return fmt.Errorf("rbs.joins row %q target owner %q does not match API owner %q", row.ID, decl.Owner, owner)
			}
			if e.Kind == "method" {
				wantKind := "instance-method"
				if sep == '.' {
					wantKind = "singleton-method"
				}
				if decl.Kind != wantKind {
					return fmt.Errorf("rbs.joins row %q API separator/kind %q mismatched with signature kind %q", row.ID, sep, decl.Kind)
				}
			}
		case "core-profile":
			e, ok := coreEntities[row.SourceID]
			if !ok {
				return fmt.Errorf("rbs.joins row %q references unknown core profile entity %q", row.ID, row.SourceID)
			}
			if row.TargetLayer != "core" {
				return fmt.Errorf("rbs.joins core row %q must target core layer", row.ID)
			}
			if e.Status != "available" || row.Availability != "available" {
				return fmt.Errorf("rbs.joins row %q references non-available core entity %q", row.ID, row.SourceID)
			}
			if _, dup := coreRows[row.SourceID]; dup {
				return fmt.Errorf("rbs.joins duplicate row for core entity %q", row.SourceID)
			}
			coreRows[row.SourceID] = row
			if decl.Kind != e.Kind {
				return fmt.Errorf("rbs.joins row %q target kind %q does not match core entity kind %q", row.ID, decl.Kind, e.Kind)
			}
			if decl.ID != e.ID {
				return fmt.Errorf("rbs.joins row %q target id %q mismatch core entity %q", row.ID, decl.ID, e.ID)
			}
		}
	}
	for id := range apiByID {
		if _, ok := apiRows[id]; !ok {
			return fmt.Errorf("rbs.joins missing API entity row %q", id)
		}
	}
	for id, e := range coreEntities {
		_, joined := coreRows[id]
		if e.Status == "available" && !joined {
			return fmt.Errorf("rbs.joins missing available core profile row %q", id)
		}
		if e.Status != "available" && joined {
			return fmt.Errorf("rbs.joins joins non-available core profile entity %q", id)
		}
	}
	// Every signature declaration must be backed by profile/API/join data;
	// absent/uncertain core entities and CRuby-only orphans are rejected.
	for id, decl := range layerDecls["core"] {
		e, ok := coreEntities[id]
		if !ok || e.Status != "available" || e.Kind != decl.Kind {
			return fmt.Errorf("rbs signature core declaration %q is not backed by an available core profile entity", id)
		}
		if !sameStringSet(e.Aliases, decl.Aliases) {
			return fmt.Errorf("rbs signature core declaration %q aliases diverge from core profile entity", id)
		}
	}
	dragonTargets := map[string]bool{}
	for _, row := range j.Rows {
		if row.TargetLayer == "dragonruby" && row.TargetKind == "member" {
			dragonTargets[row.TargetID] = true
		}
	}
	for id, decl := range layerDecls["dragonruby"] {
		if isNamespaceKind(decl.Kind) {
			o, ok := ownerByName[id]
			if !ok || o.Kind != decl.Kind || o.SignatureID != id {
				return fmt.Errorf("rbs signature dragonruby declaration %q is not backed by an owner join", id)
			}
			continue
		}
		if decl.Kind == "constant" {
			return fmt.Errorf("rbs signature dragonruby declaration %q has unexpected constant kind", id)
		}
		if !dragonTargets[id] {
			return fmt.Errorf("rbs signature dragonruby member %q is not targeted by any metadata join row", id)
		}
	}
	if actualCov.Total != j.Coverage.Total || actualCov.Joined != j.Coverage.Joined || j.Coverage.Missing != 0 ||
		actualCov.Signed != j.Coverage.Signed || actualCov.Untyped != j.Coverage.Untyped || actualCov.Deferred != j.Coverage.Deferred {
		return fmt.Errorf("rbs.joins coverage summary does not match rows")
	}
	if len(j.Coverage.BySourceKind) != len(actualCov.BySourceKind) {
		return fmt.Errorf("rbs.joins coverage bySourceKind does not match rows")
	}
	for kind, want := range actualCov.BySourceKind {
		got, ok := j.Coverage.BySourceKind[kind]
		if !ok || got != want {
			return fmt.Errorf("rbs.joins coverage bySourceKind %q does not match rows", kind)
		}
	}
	return nil
}

func apiOwnerFromID(id string) string {
	if i := strings.LastIndexByte(id, '#'); i > 0 {
		return id[:i]
	}
	if i := strings.LastIndexByte(id, '.'); i > 0 {
		return id[:i]
	}
	return ""
}

var (
	coreProfileKinds = map[string]bool{
		"class": true, "module": true, "constant": true,
		"instance-method": true, "singleton-method": true, "module-function": true,
	}
	coreProfileStatuses = map[string]bool{"available": true, "absent": true, "uncertain": true}
	coreProvenanceKinds = map[string]bool{
		"source": true, "presym": true, "mrbgem": true, "gem": true, "patch": true,
		"reference-build": true, "oss-runtime": true, "absence": true, "review": true,
	}
	signatureKinds = map[string]bool{
		"class": true, "module": true, "constant": true,
		"instance-method": true, "singleton-method": true, "module-function": true,
	}
	signatureStatuses = map[string]bool{"signed": true, "untyped": true, "deferred": true}
)

// ValidateRBSCatalog validates the typed rbs section against API/rules/language
// facts without requiring unrelated pack sections (used by maintainer
// generation before committing artifacts).
func ValidateRBSCatalog(r *RBSCatalog, api *APICatalog, rules []RuleMetadata, language *LanguageProfile, profileID, releaseVersion string) error {
	p := &Pack{ProfileID: profileID, ReleaseVersion: releaseVersion, API: APICatalog{}, Rules: rules}
	if r != nil {
		p.RBS = *r
	}
	if api != nil {
		p.API = *api
	}
	if language != nil {
		p.Language = *language
	}
	return validateRBS(r, p)
}
