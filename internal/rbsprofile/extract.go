package rbsprofile

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/asimmons91/zilant/internal/metadata"
)

type ExtractInput struct {
	TreeRoot          string
	Pins              Pins
	PatchTouched      map[string][]string
	ProfileID         string
	ReleaseVersion    string
	MRubyVersion      string
	PatchedTreeSHA256 string
	PatchedTreeFiles  int
	Reviewer          string
}

var (
	reFieldClass       = regexp.MustCompile(`mrb->([A-Za-z0-9_]+)\s*=\s*(?:([A-Za-z_][A-Za-z0-9_]*)\s*=\s*)?mrb_define_(class|module)\s*\(\s*mrb\s*,\s*"([^"]+)"`)
	reVarClass         = regexp.MustCompile(`(?:struct\s+RClass\s*\*\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*mrb_define_(class|module)\s*\(\s*mrb\s*,\s*"([^"]+)"`)
	reBareClass        = regexp.MustCompile(`mrb_define_(class|module)\s*\(\s*mrb\s*,\s*"([^"]+)"`)
	reUnderClass       = regexp.MustCompile(`(?:struct\s+RClass\s*\*\s*)?([A-Za-z_][A-Za-z0-9_]*)?\s*=?\s*mrb_define_(class|module)_under\s*\(\s*mrb\s*,\s*([^,]+?)\s*,\s*"([^"]+)"`)
	reBootstrapConstID = regexp.MustCompile(`mrb_define_const_id\s*\(\s*mrb\s*,\s*([A-Za-z_][A-Za-z0-9_]*)\s*,\s*MRB_SYM\(([A-Za-z0-9_]+)\)\s*,\s*mrb_obj_value\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)\s*\)\s*\)`)
	reMethodCall       = regexp.MustCompile(`(?s)mrb_define_(method_raw|method_id|method|class_method_id|class_method|singleton_method_id|singleton_method|module_function_id|module_function)\s*\(([^;]*?)\)\s*;`)
	reConstCall        = regexp.MustCompile(`(?s)mrb_define_(global_)?const\s*\(([^;]*?)\)\s*;`)
	reConstIDCall      = regexp.MustCompile(`(?s)mrb_define_const_id\s*\(\s*mrb\s*,\s*([^,]+?)\s*,\s*(MRB_[A-Z0-9_]+\([^)]*\))\s*,`)
	reBareClassID      = regexp.MustCompile(`(?:struct\s+RClass\s*\*\s*)?([A-Za-z_][A-Za-z0-9_]*)?\s*=?\s*mrb_define_(class|module)_id\s*\(\s*mrb\s*,\s*(MRB_[A-Z0-9_]+\([^)]*\))`)
	reUnderClassID     = regexp.MustCompile(`(?:struct\s+RClass\s*\*\s*)?([A-Za-z_][A-Za-z0-9_]*)?\s*=?\s*mrb_define_(class|module)_under_id\s*\(\s*mrb\s*,\s*([^,]+?)\s*,\s*(MRB_[A-Z0-9_]+\([^)]*\))`)
	reVarAlias         = regexp.MustCompile(`(?:struct\s+RClass\s*\*\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(mrb->[A-Za-z0-9_]+|mrb_(?:class|module)_get(?:_id|_under_id)?\s*\([^;]*\))`)
	reMRBSym           = regexp.MustCompile(`^MRB_(OPSYM|SYM_B|SYM_E|SYM_2|SYM_Q|SYM_END|SYM)\(([A-Za-z0-9_!?=]+)\)$`)
	reRubyClass        = regexp.MustCompile(`^(class|module)\s+([A-Z][A-Za-z0-9_:]*)(?:\s*<\s*[A-Za-z0-9_:]+)?`)
	reRubyDef          = regexp.MustCompile(`^def\s+(self\.)?([^\s(]+)`)
	reRubyAlias        = regexp.MustCompile(`^alias\s+([^\s]+)\s+([^\s]+)`)
	reRubyAttr         = regexp.MustCompile(`^attr_(reader|writer|accessor)\s*\(?([^)]*)\)?$`)
	reRubyConstAssign  = regexp.MustCompile(`^([A-Z][A-Za-z0-9_]*)\s*=\s*([^=~>]|$)`)
	reRubyAliasMethod  = regexp.MustCompile(`^alias_method\s*\(?\s*["':]?([^"',\s)]+)["']?\s*,\s*["':]?([^"',\s)]+)["']?\s*\)?`)
	reGemboxGem        = regexp.MustCompile(`conf\.gem\s+:core\s*=>\s*"([^"]+)"`)
	reGemboxBox        = regexp.MustCompile(`conf\.gembox\s+"([^"]+)"`)
)

var defaultFieldOwners = map[string]string{
	"object_class": "Object", "kernel_module": "Kernel", "proc_class": "Proc",
	"module_class": "Module", "class_class": "Class", "array_class": "Array",
	"hash_class": "Hash", "string_class": "String", "symbol_class": "Symbol",
	"range_class": "Range", "float_class": "Float", "integer_class": "Integer",
	"nil_class": "NilClass", "true_class": "TrueClass", "false_class": "FalseClass",
	"eException_class": "Exception", "eStandardError_class": "StandardError",
}

type rawEntity struct {
	entity metadata.CoreProfileEntity
}

type extractor struct {
	entities map[string]*rawEntity
	aliases  []pendingAlias
	touched  map[string][]string
	reviewer string
}

type pendingAlias struct {
	owner, newName, oldName string
	status                  string
	singleton               bool
	prov                    []metadata.CoreProvenance
	patchRefs               []string
	reviewer                string
}

type cSourceFile struct {
	rel       string
	treeRoot  string
	data      []byte
	status    string
	notes     string
	gemName   string
	provExtra []metadata.CoreProvenance
	codeMask  []bool
	condMask  []bool
}

// Extract statically scans a reconstructed patched mRuby tree into the
// deterministic core-profile inventory. It never executes source or builds.
func Extract(in ExtractInput) (*metadata.CoreProfileMetadata, error) {
	if in.TreeRoot == "" {
		return nil, fmt.Errorf("extraction tree root is required")
	}
	if in.ProfileID == "" {
		in.ProfileID = "dragonruby-7.25"
	}
	if in.ReleaseVersion == "" {
		in.ReleaseVersion = "7.25"
	}
	if in.MRubyVersion == "" {
		in.MRubyVersion = "3.0.0"
	}
	if in.Reviewer == "" {
		in.Reviewer = "zilant-f14-extraction"
	}
	if in.PatchedTreeSHA256 == "" {
		in.PatchedTreeSHA256 = in.Pins.PatchedTreeSHA256
	}
	if in.PatchedTreeFiles == 0 {
		in.PatchedTreeFiles = in.Pins.PatchedTreeFiles
	}
	ex := &extractor{entities: map[string]*rawEntity{}, touched: in.PatchTouched, reviewer: in.Reviewer}
	if in.PatchTouched == nil {
		ex.touched = map[string][]string{}
	}

	coreFiles, gemFiles, err := collectSourceFiles(in.TreeRoot)
	if err != nil {
		return nil, err
	}
	var cFiles []cSourceFile
	var rubyFiles []cSourceFile
	for _, rel := range coreFiles {
		b, err := os.ReadFile(filepath.Join(in.TreeRoot, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		f := cSourceFile{rel: rel, treeRoot: in.TreeRoot, data: b, status: "available"}
		if strings.HasSuffix(rel, ".c") {
			cFiles = append(cFiles, f)
		} else {
			rubyFiles = append(rubyFiles, f)
		}
	}
	for _, gf := range gemFiles {
		b, err := os.ReadFile(filepath.Join(in.TreeRoot, filepath.FromSlash(gf.rel)))
		if err != nil {
			return nil, err
		}
		f := gf
		f.treeRoot = in.TreeRoot
		f.data = b
		f.status = "uncertain"
		f.notes = "Upstream default gembox gem; DragonRuby build configuration is not shipped, so availability is uncertain."
		f.provExtra = []metadata.CoreProvenance{{Kind: "mrbgem", Ref: "mrbgems/" + gf.gemName, Note: "upstream default gembox membership is not proof of DragonRuby build configuration"}}
		if strings.HasSuffix(gf.rel, ".c") {
			cFiles = append(cFiles, f)
		} else {
			rubyFiles = append(rubyFiles, f)
		}
	}
	sort.Slice(cFiles, func(i, j int) bool { return cFiles[i].rel < cFiles[j].rel })
	sort.Slice(rubyFiles, func(i, j int) bool { return rubyFiles[i].rel < rubyFiles[j].rel })
	if err := ex.extractC(cFiles); err != nil {
		return nil, err
	}
	for _, f := range rubyFiles {
		ex.extractRuby(f)
	}
	ex.resolveAliases()
	// Explicit, evidence-backed absence for Data (F14 research fact).
	if _, exists := ex.entities["Data"]; !exists {
		ex.add("Data", "class", "absent", []metadata.CoreProvenance{{
			Kind: "absence",
			Ref:  "docs/research/f14/mruby-core-profile-facts.md#2",
			Note: "no Ruby-level Data class/gem or DragonRuby patch addition in 7.25",
		}}, nil, "No Ruby-level Data class or Data.define in mruby 3.0.0, upstream mrbgems, DragonRuby patches 1-10, or OSS runtime usage.", "zilant-f14-curation")
	}

	groups := buildGroups(ex.entities)
	patchChanged := buildPatchChanged(ex.entities)
	cp := &metadata.CoreProfileMetadata{
		ID:                       "mruby-core-profile",
		SchemaVersion:            1,
		Version:                  "1",
		EngineProfileID:          in.ProfileID,
		ReleaseVersion:           in.ReleaseVersion,
		MRubyVersion:             in.MRubyVersion,
		MRubyCommit:              in.Pins.Upstream.Commit,
		UpstreamArchiveSHA256:    in.Pins.Upstream.ArchiveSHA256,
		UpstreamSourceTreeSHA256: in.Pins.Upstream.SourceTreeSHA256,
		PatchedSourceTreeSHA256:  in.PatchedTreeSHA256,
		PatchedSourceTreeFiles:   in.PatchedTreeFiles,
		Inventory:                groups,
		PatchChanged:             patchChanged,
		Coverage:                 metadata.ComputeCoreCoverage(groups, len(patchChanged)),
		Provenance: []string{
			"docs/research/f14/mruby-core-profile-facts.md",
			"docs/research/f08/delta-manifest.json",
			"static extraction from pinned upstream mruby 3.0.0 + DragonRuby 7.25 patches; no source copied",
		},
		Reviewer: in.Reviewer,
	}
	for _, p := range in.Pins.PatchSeries {
		cp.PatchSeries = append(cp.PatchSeries, metadata.LanguagePatchRef{Name: p.Name, SHA256: p.SHA256})
	}
	return cp, nil
}

func (ex *extractor) add(id, kind, status string, prov []metadata.CoreProvenance, patchRefs []string, notes, reviewer string) {
	if !metadata.IsValidCoreProfileEntityID(kind, id) {
		return
	}
	if reviewer == "" {
		reviewer = ex.reviewer
	}
	if cur, ok := ex.entities[id]; ok {
		e := &cur.entity
		if e.Kind != kind {
			return
		}
		if e.Status != "available" && status == "available" {
			e.Status = status
			e.Notes = ""
		}
		if status == e.Status && status != "available" && notes != "" && e.Notes == "" {
			e.Notes = notes
		}
		e.Provenance = mergeProvenance(e.Provenance, prov)
		e.PatchRefs = mergeStrings(e.PatchRefs, patchRefs)
		if e.Reviewer == "" {
			e.Reviewer = reviewer
		}
		return
	}
	ex.entities[id] = &rawEntity{entity: metadata.CoreProfileEntity{
		ID: id, Kind: kind, Status: status, Provenance: mergeProvenance(nil, prov),
		PatchRefs: mergeStrings(nil, patchRefs), Notes: notes, Reviewer: reviewer,
	}}
}

func mergeProvenance(dst, add []metadata.CoreProvenance) []metadata.CoreProvenance {
	seen := map[metadata.CoreProvenance]bool{}
	for _, p := range dst {
		seen[p] = true
	}
	for _, p := range add {
		if p.Kind == "" || p.Ref == "" || seen[p] {
			continue
		}
		seen[p] = true
		dst = append(dst, p)
	}
	return dst
}

func mergeStrings(dst, add []string) []string {
	for _, s := range add {
		if s == "" {
			continue
		}
		found := false
		for _, d := range dst {
			if d == s {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, s)
		}
	}
	return dst
}

func (ex *extractor) provFor(rel string, line int, extra []metadata.CoreProvenance) []metadata.CoreProvenance {
	out := []metadata.CoreProvenance{{Kind: "source", Ref: fmt.Sprintf("%s:%d", rel, line)}}
	out = append(out, extra...)
	return out
}

func (ex *extractor) patchesFor(rel string) []string {
	refs := append([]string(nil), ex.touched[rel]...)
	sort.Strings(refs)
	return refs
}

func maskCCommentsAndStrings(data []byte) []bool {
	masked := make([]bool, len(data))
	i := 0
	for i < len(data) {
		switch {
		case i+1 < len(data) && data[i] == '/' && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				masked[i] = true
				i++
			}
		case i+1 < len(data) && data[i] == '/' && data[i+1] == '*':
			masked[i], masked[i+1] = true, true
			i += 2
			for i < len(data) {
				masked[i] = true
				if i+1 < len(data) && data[i] == '*' && data[i+1] == '/' {
					masked[i+1] = true
					i += 2
					break
				}
				i++
			}
		case data[i] == '"' || data[i] == '\'':
			quote := data[i]
			masked[i] = true
			i++
			for i < len(data) {
				masked[i] = true
				if data[i] == '\\' && i+1 < len(data) {
					masked[i+1] = true
					i += 2
					continue
				}
				if data[i] == quote {
					i++
					break
				}
				i++
			}
		default:
			i++
		}
	}
	return masked
}

func conditionalMask(data []byte) []bool {
	cond := make([]bool, len(data))
	depth := 0
	offset := 0
	for offset < len(data) {
		end := offset
		for end < len(data) && data[end] != '\n' {
			end++
		}
		line := data[offset:end]
		trimmed := strings.TrimSpace(string(line))
		if strings.HasPrefix(trimmed, "#") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
			switch {
			case strings.HasPrefix(rest, "if") || strings.HasPrefix(rest, "ifdef") || strings.HasPrefix(rest, "ifndef"):
				depth++
			case strings.HasPrefix(rest, "endif"):
				if depth > 0 {
					depth--
				}
			}
		}
		if depth > 0 {
			for i := offset; i < end; i++ {
				cond[i] = true
			}
		}
		offset = end
		if offset < len(data) {
			offset++
		}
	}
	return cond
}

func (f cSourceFile) matchStatus(start int) (bool, string, string) {
	if start >= 0 && start < len(f.codeMask) && f.codeMask[start] {
		return false, "", ""
	}
	status, notes := f.status, f.notes
	if start >= 0 && start < len(f.condMask) && f.condMask[start] && status == "available" {
		status = "uncertain"
		notes = "Preprocessor-conditional registration; DragonRuby build-config dependent availability is uncertain."
	}
	return true, status, notes
}

func (ex *extractor) extractC(files []cSourceFile) error {
	fieldOwners := map[string]string{}
	for k, v := range defaultFieldOwners {
		fieldOwners[k] = v
	}
	fileVars := map[string]map[string]string{}
	type underDef struct {
		rel, outer, name, kind, status, notes string
		variable                              string
		line                                  int
		extra                                 []metadata.CoreProvenance
	}
	var underDefs []underDef
	type aliasDef struct{ rel, variable, expr string }
	var aliasDefs []aliasDef
	for i := range files {
		files[i].codeMask = maskCCommentsAndStrings(files[i].data)
		files[i].condMask = conditionalMask(files[i].data)
	}
	// Pass 1: discover classes/modules and variable/field bindings.
	for _, f := range files {
		vm := map[string]string{}
		fileVars[f.rel] = vm
		forEachMatch(reFieldClass, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			field, variable, kind, name := g[1], g[2], g[3], g[4]
			line := lineNumber(f.data, start)
			fieldOwners[field] = name
			if variable != "" {
				vm[variable] = name
			}
			if metadata.ValidClassModuleName(name) {
				ex.add(name, kind, status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
			}
		})
		forEachMatch(reVarClass, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			variable, kind, name := g[1], g[2], g[3]
			line := lineNumber(f.data, start)
			if metadata.ValidClassModuleName(name) {
				vm[variable] = name
				ex.add(name, kind, status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
			}
		})
		forEachMatch(reBareClass, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			kind, name := g[1], g[2]
			if metadata.ValidClassModuleName(name) {
				line := lineNumber(f.data, start)
				ex.add(name, kind, status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
			}
		})
		forEachMatch(reBareClassID, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			variable, kind, token := g[1], g[2], g[3]
			name, okName := parsePresymToken(token)
			if !okName || !metadata.ValidClassModuleName(name) {
				return
			}
			if variable != "" {
				vm[variable] = name
			}
			line := lineNumber(f.data, start)
			ex.add(name, kind, status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
		})
		forEachMatch(reConstIDCall, f.data, func(start int, g []string) {
			// Handled in pass 2 after class/field bindings exist.
		})
		forEachMatch(reVarAlias, f.data, func(start int, g []string) {
			ok, _, _ := f.matchStatus(start)
			if !ok {
				return
			}
			aliasDefs = append(aliasDefs, aliasDef{rel: f.rel, variable: g[1], expr: strings.TrimSpace(g[2])})
		})
		forEachMatch(reUnderClassID, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			variable, kind, outer, token := g[1], g[2], strings.TrimSpace(g[3]), g[4]
			name, okName := parsePresymToken(token)
			if !okName {
				return
			}
			underDefs = append(underDefs, underDef{rel: f.rel, outer: outer, name: name, kind: kind, status: status, notes: notes, variable: variable, line: lineNumber(f.data, start), extra: f.provExtra})
		})
		forEachMatch(reBootstrapConstID, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			// Bootstrap constants name a newly allocated class/module value; map
			// the value variable (rhs) to its canonical name so subsequent method
			// registrations resolve to BasicObject/Object/Module/Class.
			name, rhs := g[2], g[3]
			if !metadata.ValidClassModuleName(name) {
				return
			}
			line := lineNumber(f.data, start)
			vm[rhs] = name
			ex.add(name, "class", status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
		})
		forEachMatch(reUnderClass, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			variable, kind, outer, name := g[1], g[2], strings.TrimSpace(g[3]), g[4]
			underDefs = append(underDefs, underDef{rel: f.rel, outer: outer, name: name, kind: kind, status: status, notes: notes, variable: variable, line: lineNumber(f.data, start), extra: f.provExtra})
			_ = variable
		})
	}
	// Resolve local RClass aliases to known owners iteratively.
	for pass := 0; pass < 5; pass++ {
		changed := false
		for _, ad := range aliasDefs {
			vm := fileVars[ad.rel]
			if vm == nil {
				continue
			}
			if _, exists := vm[ad.variable]; exists {
				continue
			}
			if owner := resolveTarget(ad.expr, vm, fieldOwners); owner != "" {
				vm[ad.variable] = owner
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	// Resolve class/module_under definitions iteratively (nested namespace support).
	for pass := 0; pass < 3; pass++ {
		var remain []underDef
		for _, u := range underDefs {
			outer := resolveTarget(u.outer, fileVars[u.rel], fieldOwners)
			if outer == "" {
				remain = append(remain, u)
				continue
			}
			full := outer + "::" + u.name
			if !metadata.ValidClassModuleName(full) {
				continue
			}
			if u.variable != "" {
				if vm := fileVars[u.rel]; vm != nil {
					vm[u.variable] = full
				}
			}
			ex.add(full, u.kind, u.status, ex.provFor(u.rel, u.line, u.extra), ex.patchesFor(u.rel), u.notes, ex.reviewer)
		}
		underDefs = remain
		if len(underDefs) == 0 {
			break
		}
	}
	// Pass 2: methods and constants.
	for _, f := range files {
		vm := fileVars[f.rel]
		forEachMatch(reMethodCall, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			kindTok, argsRaw := g[1], g[2]
			args := splitTopLevelArgs(argsRaw)
			if len(args) < 3 {
				return
			}
			target := resolveTarget(args[1], vm, fieldOwners)
			if target == "" {
				return
			}
			name, ok := parseCNameArg(args[2])
			if !ok || !metadata.ValidMethodName(name) {
				return
			}
			line := lineNumber(f.data, start)
			var kind, id string
			switch kindTok {
			case "method", "method_raw", "method_id":
				kind, id = "instance-method", target+"#"+name
			case "class_method", "class_method_id", "singleton_method", "singleton_method_id":
				kind, id = "singleton-method", target+"."+name
			case "module_function", "module_function_id":
				kind, id = "module-function", target+"#"+name
			}
			ex.add(id, kind, status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
			if kind == "module-function" {
				if cur, ok := ex.entities[id]; ok {
					cur.entity.Aliases = mergeStrings(cur.entity.Aliases, []string{target + "." + name})
				}
			}
		})
		forEachMatch(reConstCall, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			global, argsRaw := g[1], g[2]
			args := splitTopLevelArgs(argsRaw)
			line := lineNumber(f.data, start)
			if global != "" {
				if len(args) < 2 {
					return
				}
				name, ok := parseCNameArg(args[1])
				if !ok || !isConstantToken(name) {
					return
				}
				ex.add(name, "constant", status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
				return
			}
			if len(args) < 3 {
				return
			}
			target := resolveTarget(args[1], vm, fieldOwners)
			name, ok := parseCNameArg(args[2])
			if target == "" || !ok || !isConstantToken(name) {
				return
			}
			id := target + "::" + name
			if metadata.IsValidCoreProfileEntityID("constant", id) {
				ex.add(id, "constant", status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
			}
		})
		forEachMatch(reConstIDCall, f.data, func(start int, g []string) {
			ok, status, notes := f.matchStatus(start)
			if !ok {
				return
			}
			target := resolveTarget(g[1], vm, fieldOwners)
			name, okName := parsePresymToken(g[2])
			if target == "" || !okName || !isConstantToken(name) {
				return
			}
			// Skip bootstrap self-constant aliases whose names are class/module
			// entities (e.g. Object::Module/Class); other constants like
			// Float::INFINITY/Math::PI are real profile constants.
			if existing, exists := ex.entities[name]; exists && (existing.entity.Kind == "class" || existing.entity.Kind == "module") {
				return
			}
			id := target + "::" + name
			if metadata.IsValidCoreProfileEntityID("constant", id) {
				line := lineNumber(f.data, start)
				ex.add(id, "constant", status, ex.provFor(f.rel, line, f.provExtra), ex.patchesFor(f.rel), notes, ex.reviewer)
			}
		})
		if m := reConstMacroTarget.FindStringSubmatch(string(f.data)); m != nil {
			macroTarget := resolveTarget(m[1], vm, fieldOwners)
			if macroTarget != "" {
				for _, st := range extractMacroConstantSources(f) {
					for _, loc := range reDefineConstCall.FindAllStringSubmatchIndex(st.text, -1) {
						name := st.text[loc[2]:loc[3]]
						if !isConstantToken(name) {
							continue
						}
						id := macroTarget + "::" + name
						if !metadata.IsValidCoreProfileEntityID("constant", id) {
							continue
						}
						status, notes := f.status, f.notes
						rel := st.rel
						line := lineNumber([]byte(st.text), loc[0])
						if st.conditional || status == "available" {
							status = "uncertain"
							notes = "Macro/helper-generated or preprocessor-conditional constant; DragonRuby build-config dependent availability is uncertain."
						}
						ex.add(id, "constant", status, ex.provFor(rel, line, f.provExtra), ex.patchesFor(rel), notes, ex.reviewer)
					}
				}
			}
		}
	}
	return nil
}

var (
	reConstMacroTarget = regexp.MustCompile(`mrb_define_const\s*\(\s*mrb\s*,\s*([A-Za-z_][A-Za-z0-9_]*)\s*,\s*#SYM`)
	reDefineConstCall  = regexp.MustCompile(`define_const\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)\s*\)`)
	reIncludeCstub     = regexp.MustCompile(`#include\s+"([^"]+\.cstub)"`)
)

type macroConstSource struct {
	rel         string
	text        string
	conditional bool
}

func extractMacroConstantSources(f cSourceFile) []macroConstSource {
	var out []macroConstSource
	includeMatches := reIncludeCstub.FindAllStringSubmatch(string(f.data), -1)
	for _, im := range includeMatches {
		incRel := path.Join(path.Dir(f.rel), im[1])
		if len(f.treeRoot) == 0 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(f.treeRoot, filepath.FromSlash(incRel)))
		if err != nil {
			continue
		}
		out = append(out, macroConstSource{rel: incRel, text: string(b), conditional: strings.Contains(string(b), "#if")})
	}
	// Direct macro calls in the C file itself are handled by the normal const
	// extractor; the .cstub includes carry the generated list.
	return out
}

func isConstantToken(name string) bool {
	if name == "" || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	for _, r := range name {
		if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

func resolveTarget(expr string, vars map[string]string, fields map[string]string) string {
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	// Strip C casts like "(struct RObject*)c".
	if strings.HasPrefix(s, "(struct ") {
		if idx := strings.LastIndex(s, ")"); idx >= 0 {
			s = strings.TrimSpace(s[idx+1:])
		}
	}
	s = strings.TrimLeft(s, "*&")
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "mrb->") {
		field := strings.TrimPrefix(s, "mrb->")
		field = strings.TrimSpace(field)
		return fields[field]
	}
	if strings.HasPrefix(s, "mrb_class_get_id") || strings.HasPrefix(s, "mrb_class_get") || strings.HasPrefix(s, "mrb_module_get_id") || strings.HasPrefix(s, "mrb_module_get") {
		if name := extractSymbolName(s); name != "" {
			return name
		}
	}
	if vars != nil {
		if v, ok := vars[s]; ok {
			return v
		}
	}
	// Handle a bare C identifier after cast/whitespace.
	if fields != nil {
		if v, ok := fields[s]; ok {
			return v
		}
	}
	return ""
}

func extractSymbolName(s string) string {
	if name, ok := parsePresymToken(strings.TrimSpace(s)); ok {
		return name
	}
	if idx := strings.Index(s, "MRB_"); idx >= 0 {
		if open := strings.IndexByte(s[idx:], '('); open >= 0 {
			start := idx + open + 1
			if close := strings.IndexByte(s[start:], ')'); close > 0 {
				if name, ok := presymNameFromKindPrefix(s[idx:idx+open], strings.TrimSpace(s[start:start+close])); ok {
					return name
				}
			}
		}
	}
	if idx := strings.Index(s, `"`); idx >= 0 {
		if end := strings.IndexByte(s[idx+1:], '"'); end >= 0 {
			return s[idx+1 : idx+1+end]
		}
	}
	return ""
}

func splitTopLevelArgs(raw string) []string {
	var out []string
	depth := 0
	inStr := false
	escaped := false
	start := 0
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(raw[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(raw[start:]))
	return out
}

func parseCNameArg(arg string) (string, bool) {
	return parsePresymToken(strings.TrimSpace(arg))
}

func parsePresymToken(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return u, u != ""
		}
		return "", false
	}
	m := reMRBSym.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return presymNameFromKindPrefix("MRB_"+m[1], m[2])
}

func presymNameFromKindPrefix(prefix, name string) (string, bool) {
	switch prefix {
	case "MRB_SYM", "MRB_SYM_2", "MRB_SYM_END":
		return name, true
	case "MRB_SYM_Q":
		return name + "?", true
	case "MRB_SYM_B":
		return name + "!", true
	case "MRB_SYM_E":
		return name + "=", true
	case "MRB_OPSYM":
		if mapped, ok := opsymNames[name]; ok {
			return mapped, true
		}
		return "", false
	default:
		return "", false
	}
}

var opsymNames = map[string]string{
	"not": "!", "mod": "%", "and": "&", "mul": "*", "add": "+", "sub": "-",
	"div": "/", "lt": "<", "gt": ">", "xor": "^", "tick": "`", "or": "|",
	"neg": "-@", "neq": "!=", "nmatch": "!~", "andand": "&&", "pow": "**",
	"plus": "+@", "minus": "-@", "lshift": "<<", "le": "<=", "eq": "==",
	"match": "=~", "ge": ">=", "rshift": ">>", "aref": "[]", "aset": "[]=",
	"oror": "||", "cmp": "<=>", "eqq": "===",
}

type rubyScope struct {
	kind   string // class|module|singleton|method
	name   string // full owner for namespace/singleton, method name for method
	indent int
}

func (ex *extractor) extractRuby(f cSourceFile) {
	lines := strings.Split(strings.TrimPrefix(string(f.data), "\ufeff"), "\n")
	var scopes []rubyScope
	for i, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := rubyIndent(line)
		for len(scopes) > 0 && indent <= scopes[len(scopes)-1].indent {
			scopes = scopes[:len(scopes)-1]
		}
		if strings.HasPrefix(trimmed, "end") || strings.HasPrefix(trimmed, "else") || strings.HasPrefix(trimmed, "elsif") || strings.HasPrefix(trimmed, "when") || strings.HasPrefix(trimmed, "rescue") || strings.HasPrefix(trimmed, "ensure") {
			continue
		}
		if trimmed == "class << self" || strings.HasPrefix(trimmed, "class << self ") {
			owner := currentOwner(scopes)
			if owner != "" {
				scopes = append(scopes, rubyScope{kind: "singleton", name: owner, indent: indent})
			}
			continue
		}
		if m := reRubyClass.FindStringSubmatch(trimmed); m != nil {
			kind, name := m[1], m[2]
			parent := currentNamespaceOwner(scopes)
			full := name
			if parent != "" && !strings.Contains(name, "::") {
				full = parent + "::" + name
			}
			if metadata.ValidClassModuleName(full) {
				ex.add(full, kind, f.status, ex.provFor(f.rel, i+1, f.provExtra), ex.patchesFor(f.rel), f.notes, ex.reviewer)
				scopes = append(scopes, rubyScope{kind: kind, name: full, indent: indent})
			}
			continue
		}
		if m := reRubyAttr.FindStringSubmatch(strings.TrimSpace(stripRubyInlineComment(trimmed))); m != nil {
			if topIsMethod(scopes) {
				continue
			}
			owner := currentOwner(scopes)
			if owner == "" {
				continue
			}
			attrKind := m[1]
			methodKind := "instance-method"
			sep := "#"
			if topIsSingleton(scopes) {
				methodKind = "singleton-method"
				sep = "."
			}
			args := strings.Split(m[2], ",")
			for _, rawArg := range args {
				name := strings.TrimSpace(rawArg)
				name = strings.Trim(name, `"':`)
				name = strings.TrimSpace(name)
				if name == "" || !metadata.ValidMethodName(name) {
					continue
				}
				if attrKind == "reader" || attrKind == "accessor" {
					ex.add(owner+sep+name, methodKind, f.status, ex.provFor(f.rel, i+1, f.provExtra), ex.patchesFor(f.rel), f.notes, ex.reviewer)
				}
				if attrKind == "writer" || attrKind == "accessor" {
					setter := name + "="
					if metadata.ValidMethodName(setter) {
						ex.add(owner+sep+setter, methodKind, f.status, ex.provFor(f.rel, i+1, f.provExtra), ex.patchesFor(f.rel), f.notes, ex.reviewer)
					}
				}
			}
			continue
		}
		if m := reRubyConstAssign.FindStringSubmatch(trimmed); m != nil {
			if topIsMethod(scopes) {
				continue
			}
			owner := currentNamespaceOwner(scopes)
			id := m[1]
			if owner != "" {
				id = owner + "::" + m[1]
			}
			if metadata.IsValidCoreProfileEntityID("constant", id) {
				ex.add(id, "constant", f.status, ex.provFor(f.rel, i+1, f.provExtra), ex.patchesFor(f.rel), f.notes, ex.reviewer)
			}
			continue
		}
		if m := reRubyDef.FindStringSubmatch(trimmed); m != nil {
			if topIsMethod(scopes) {
				continue
			}
			owner := currentOwner(scopes)
			if owner == "" {
				continue
			}
			selfRecv := m[1] != ""
			name := strings.TrimRight(m[2], ")")
			if name == "" {
				continue
			}
			// Ignore trailing argument text for definitions like `def foo(a,b)`.
			if idx := strings.IndexAny(name, "(,;"); idx >= 0 {
				name = name[:idx]
			}
			if !metadata.ValidMethodName(name) {
				continue
			}
			kind := "instance-method"
			id := owner + "#" + name
			if selfRecv || topIsSingleton(scopes) {
				kind = "singleton-method"
				id = owner + "." + name
			}
			ex.add(id, kind, f.status, ex.provFor(f.rel, i+1, f.provExtra), ex.patchesFor(f.rel), f.notes, ex.reviewer)
			scopes = append(scopes, rubyScope{kind: "method", name: name, indent: indent})
			continue
		}
		if m := reRubyAlias.FindStringSubmatch(trimmed); m != nil {
			if topIsMethod(scopes) {
				continue
			}
			owner := currentOwner(scopes)
			if owner == "" {
				continue
			}
			ex.aliases = append(ex.aliases, pendingAlias{owner: owner, newName: strings.Trim(m[1], ":"), oldName: strings.Trim(m[2], ":"), status: f.status, singleton: topIsSingleton(scopes), prov: ex.provFor(f.rel, i+1, f.provExtra), patchRefs: ex.patchesFor(f.rel)})
			continue
		}
		if m := reRubyAliasMethod.FindStringSubmatch(trimmed); m != nil {
			if topIsMethod(scopes) {
				continue
			}
			owner := currentOwner(scopes)
			if owner == "" {
				continue
			}
			ex.aliases = append(ex.aliases, pendingAlias{owner: owner, newName: strings.Trim(m[1], ":"), oldName: strings.Trim(m[2], ":"), status: f.status, singleton: topIsSingleton(scopes), prov: ex.provFor(f.rel, i+1, f.provExtra), patchRefs: ex.patchesFor(f.rel)})
		}
	}
}

func stripRubyInlineComment(line string) string {
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			quote = c
			continue
		}
		if c == '#' {
			return line[:i]
		}
	}
	return line
}

func rubyIndent(line string) int {
	n := 0
	for _, r := range line {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 2
		default:
			return n
		}
	}
	return n
}

func currentOwner(scopes []rubyScope) string {
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].kind == "class" || scopes[i].kind == "module" || scopes[i].kind == "singleton" {
			return scopes[i].name
		}
	}
	return ""
}

func currentNamespaceOwner(scopes []rubyScope) string {
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].kind == "class" || scopes[i].kind == "module" {
			return scopes[i].name
		}
	}
	return ""
}

func topIsMethod(scopes []rubyScope) bool {
	return len(scopes) > 0 && scopes[len(scopes)-1].kind == "method"
}

func topIsSingleton(scopes []rubyScope) bool {
	return len(scopes) > 0 && scopes[len(scopes)-1].kind == "singleton"
}

func (ex *extractor) resolveAliases() {
	for _, a := range ex.aliases {
		if a.newName == "" || a.oldName == "" {
			continue
		}
		var targetID, aliasID, kind string
		var sep byte = '#'
		instanceID := a.owner + "#" + a.oldName
		singletonID := a.owner + "." + a.oldName
		// Prefer the target form matching the alias scope (class << self vs class body).
		if a.singleton {
			if cur, ok := ex.entities[singletonID]; ok {
				targetID, aliasID, kind, sep = singletonID, a.owner+"."+a.newName, cur.entity.Kind, '.'
			} else if cur, ok := ex.entities[instanceID]; ok {
				targetID, aliasID, kind, sep = instanceID, a.owner+"#"+a.newName, cur.entity.Kind, '#'
			} else {
				continue
			}
		} else if cur, ok := ex.entities[instanceID]; ok {
			targetID, aliasID, kind, sep = instanceID, a.owner+"#"+a.newName, cur.entity.Kind, '#'
		} else if cur, ok := ex.entities[singletonID]; ok {
			targetID, aliasID, kind, sep = singletonID, a.owner+"."+a.newName, cur.entity.Kind, '.'
		} else {
			continue
		}
		_ = sep
		if !metadata.ValidMethodName(a.newName) {
			continue
		}
		if _, collision := ex.entities[aliasID]; collision {
			continue
		}
		target := ex.entities[targetID]
		if target == nil {
			continue
		}
		if kind != "module-function" && kind != "instance-method" && kind != "singleton-method" {
			continue
		}
		if a.status == "uncertain" && target.entity.Status == "available" {
			// Do not attach gem/uncertain aliases to available core APIs.
			continue
		}
		if kind == "module-function" {
			if !metadata.ValidMethodName(a.newName) {
				continue
			}
			aliasID = a.owner + "." + a.newName
			if _, collision := ex.entities[aliasID]; collision {
				continue
			}
		} else if !metadata.IsValidCoreProfileEntityID(kind, aliasID) {
			continue
		}
		target.entity.Aliases = mergeStrings(target.entity.Aliases, []string{aliasID})
		target.entity.Provenance = mergeProvenance(target.entity.Provenance, a.prov)
		target.entity.PatchRefs = mergeStrings(target.entity.PatchRefs, a.patchRefs)
	}
}

func collectSourceFiles(treeRoot string) (core []string, gems []cSourceFile, err error) {
	coreSet := map[string]bool{}
	for _, pattern := range []string{"src/*.c", "mrblib/*.rb"} {
		matches, gerr := filepath.Glob(filepath.Join(treeRoot, filepath.FromSlash(pattern)))
		if gerr != nil {
			return nil, nil, gerr
		}
		for _, m := range matches {
			rel, rerr := filepath.Rel(treeRoot, m)
			if rerr == nil {
				coreSet[filepath.ToSlash(rel)] = true
			}
		}
	}
	for rel := range coreSet {
		core = append(core, rel)
	}
	sort.Strings(core)
	gemNames, err := resolveDefaultGemboxGems(treeRoot)
	if err != nil {
		return nil, nil, err
	}
	for _, gem := range gemNames {
		if strings.HasPrefix(gem, "mruby-bin-") {
			continue
		}
		for _, sub := range []string{"src", "mrblib"} {
			root := filepath.Join(treeRoot, "mrbgems", gem, sub)
			_ = filepath.WalkDir(root, func(p string, d os.DirEntry, werr error) error {
				if werr != nil || d == nil || d.IsDir() {
					return nil
				}
				if !strings.HasSuffix(d.Name(), ".c") && !strings.HasSuffix(d.Name(), ".rb") {
					return nil
				}
				rel, rerr := filepath.Rel(treeRoot, p)
				if rerr != nil {
					return nil
				}
				gems = append(gems, cSourceFile{rel: filepath.ToSlash(rel), gemName: gem})
				return nil
			})
		}
	}
	sort.Slice(gems, func(i, j int) bool { return gems[i].rel < gems[j].rel })
	return core, gems, nil
}

func resolveDefaultGemboxGems(treeRoot string) ([]string, error) {
	seenBox := map[string]bool{}
	gemSet := map[string]bool{}
	var visit func(name string) error
	visit = func(name string) error {
		if seenBox[name] {
			return nil
		}
		seenBox[name] = true
		p := filepath.Join(treeRoot, "mrbgems", name+".gembox")
		b, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("read gembox %s: %w", name, err)
		}
		text := string(b)
		for _, m := range reGemboxGem.FindAllStringSubmatch(text, -1) {
			gemSet[m[1]] = true
		}
		for _, m := range reGemboxBox.FindAllStringSubmatch(text, -1) {
			if err := visit(m[1]); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit("default"); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(gemSet))
	for g := range gemSet {
		out = append(out, g)
	}
	sort.Strings(out)
	return out, nil
}

func buildGroups(entities map[string]*rawEntity) []metadata.CoreProfileGroup {
	order := []string{"class", "constant", "instance-method", "module", "module-function", "singleton-method"}
	byKind := map[string][]metadata.CoreProfileEntity{}
	for _, re := range entities {
		e := re.entity
		sort.Strings(e.Aliases)
		sort.Strings(e.PatchRefs)
		byKind[e.Kind] = append(byKind[e.Kind], e)
	}
	var groups []metadata.CoreProfileGroup
	for _, kind := range order {
		es := byKind[kind]
		if len(es) == 0 {
			continue
		}
		for i := range es {
			// Deterministic provenance ordering.
			sort.Slice(es[i].Provenance, func(a, b int) bool {
				if es[i].Provenance[a].Kind != es[i].Provenance[b].Kind {
					return es[i].Provenance[a].Kind < es[i].Provenance[b].Kind
				}
				if es[i].Provenance[a].Ref != es[i].Provenance[b].Ref {
					return es[i].Provenance[a].Ref < es[i].Provenance[b].Ref
				}
				return es[i].Provenance[a].Note < es[i].Provenance[b].Note
			})
		}
		sort.Slice(es, func(i, j int) bool { return es[i].ID < es[j].ID })
		groups = append(groups, metadata.CoreProfileGroup{Kind: kind, Entities: es})
	}
	return groups
}

func buildPatchChanged(entities map[string]*rawEntity) []metadata.PatchChangedAPI {
	var out []metadata.PatchChangedAPI
	for _, re := range entities {
		if len(re.entity.PatchRefs) == 0 {
			continue
		}
		refs := append([]string(nil), re.entity.PatchRefs...)
		sort.Strings(refs)
		out = append(out, metadata.PatchChangedAPI{EntityID: re.entity.ID, PatchRefs: refs, Status: re.entity.Status})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EntityID < out[j].EntityID })
	return out
}

func forEachMatch(re *regexp.Regexp, data []byte, fn func(start int, groups []string)) {
	all := re.FindAllSubmatchIndex(data, -1)
	for _, loc := range all {
		if len(loc) == 0 {
			continue
		}
		groups := make([]string, len(loc)/2)
		for i := 0; i < len(loc)/2; i++ {
			s, e := loc[2*i], loc[2*i+1]
			if s >= 0 && e >= s {
				groups[i] = string(data[s:e])
			}
		}
		fn(loc[0], groups)
	}
}

func lineNumber(data []byte, offset int) int {
	if offset < 0 {
		return 1
	}
	if offset > len(data) {
		offset = len(data)
	}
	return bytes.Count(data[:offset], []byte("\n")) + 1
}

var _ = path.Clean
