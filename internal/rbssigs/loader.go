// Package rbssigs provides embedded, immutable, validated access to canonical
// RBS signature packs and the F14 core-profile/signature/join views.
// Runtime loading never reads the filesystem, environment, SDK, or network.
package rbssigs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/rbssyntax"
)

//go:embed packs
var embeddedPacks embed.FS

const MaxPackBytes = 2 << 20

type LayerView struct {
	id           string
	order        int
	contentSHA   string
	files        []metadata.RBSFileHash
	declarations []metadata.RBSSignatureDeclaration
	counts       metadata.RBSSignatureCounts
	provenance   []string
	fileData     map[string][]byte
	parsed       []*rbsparser.Result
}

func (l *LayerView) ID() string                          { return l.id }
func (l *LayerView) Order() int                          { return l.order }
func (l *LayerView) ContentSHA256() string               { return l.contentSHA }
func (l *LayerView) Counts() metadata.RBSSignatureCounts { return l.counts }
func (l *LayerView) SourceFiles() []metadata.RBSFileHash {
	out := make([]metadata.RBSFileHash, len(l.files))
	copy(out, l.files)
	return out
}
func (l *LayerView) Declarations() []metadata.RBSSignatureDeclaration {
	out := make([]metadata.RBSSignatureDeclaration, len(l.declarations))
	for i, d := range l.declarations {
		out[i] = cloneDeclaration(d)
	}
	return out
}
func (l *LayerView) Provenance() []string {
	out := make([]string, len(l.provenance))
	copy(out, l.provenance)
	return out
}
func (l *LayerView) File(path string) ([]byte, bool) {
	b, ok := l.fileData[path]
	if !ok {
		return nil, false
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp, true
}
func (l *LayerView) Files() map[string][]byte {
	out := make(map[string][]byte, len(l.fileData))
	for p, b := range l.fileData {
		cp := make([]byte, len(b))
		copy(cp, b)
		out[p] = cp
	}
	return out
}

// ParsedResults returns fresh F13 parser results parsed from copies of the
// embedded source bytes, so callers cannot mutate shared parser state.
func (l *LayerView) ParsedResults() []*rbsparser.Result {
	var out []*rbsparser.Result
	for _, fh := range l.files {
		b, ok := l.fileData[fh.Path]
		if !ok {
			continue
		}
		src := make([]byte, len(b))
		copy(src, b)
		res, err := rbsparser.Parse(context.Background(), src, rbsparser.Options{Path: fh.Path})
		if err == nil {
			out = append(out, res)
		}
	}
	return out
}

type ProfileView struct {
	profileID    string
	release      string
	core         metadata.CoreProfileMetadata
	pack         metadata.RBSSignaturePack
	joins        metadata.RBSJoins
	layers       map[string]*LayerView
	layerOrder   []string
	declarations map[string]map[string]metadata.RBSSignatureDeclaration
	coreEntities map[string]metadata.CoreProfileEntity
	coreAliases  map[string]string
}

func (p *ProfileView) ProfileID() string      { return p.profileID }
func (p *ProfileView) ReleaseVersion() string { return p.release }
func (p *ProfileView) CoreProfile() metadata.CoreProfileMetadata {
	return cloneCoreProfile(p.core)
}
func (p *ProfileView) SignaturePack() metadata.RBSSignaturePack { return clonePack(p.pack) }
func (p *ProfileView) Joins() metadata.RBSJoins                 { return cloneJoins(p.joins) }
func (p *ProfileView) Layers() []*LayerView {
	out := make([]*LayerView, 0, len(p.layerOrder))
	for _, id := range p.layerOrder {
		out = append(out, p.layers[id])
	}
	return out
}
func (p *ProfileView) Layer(id string) (*LayerView, bool) {
	l, ok := p.layers[id]
	return l, ok
}
func (p *ProfileView) Declaration(layer, id string) (metadata.RBSSignatureDeclaration, bool) {
	d, ok := p.declarations[layer][id]
	if !ok {
		return metadata.RBSSignatureDeclaration{}, false
	}
	return cloneDeclaration(d), true
}
func (p *ProfileView) CoreEntity(id string) (metadata.CoreProfileEntity, bool) {
	if canonical, ok := p.coreAliases[id]; ok {
		id = canonical
	}
	e, ok := p.coreEntities[id]
	if !ok {
		return metadata.CoreProfileEntity{}, false
	}
	return cloneEntity(e), true
}
func (p *ProfileView) CoreEntities() []metadata.CoreProfileEntity {
	out := make([]metadata.CoreProfileEntity, 0, len(p.coreEntities))
	for _, e := range p.coreEntities {
		out = append(out, cloneEntity(e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type Registry struct {
	profiles map[string]*ProfileView
	order    []string
}

func (r *Registry) Profile(profileID string) (*ProfileView, bool) {
	if r == nil {
		return nil, false
	}
	p, ok := r.profiles[profileID]
	return p, ok
}
func (r *Registry) ProfileIDs() []string {
	if r == nil {
		return nil
	}
	out := append([]string(nil), r.order...)
	return out
}

var (
	embeddedOnce sync.Once
	embeddedReg  *Registry
	embeddedErr  error
)

// Default loads and caches all embedded signature packs once.
func Default() (*Registry, error) {
	embeddedOnce.Do(func() {
		embeddedReg, embeddedErr = LoadEmbedded()
	})
	return embeddedReg, embeddedErr
}

// LoadEmbedded validates every embedded metadata profile signature pack.
func LoadEmbedded() (*Registry, error) {
	metaReg, err := metadata.Default()
	if err != nil {
		return nil, fmt.Errorf("load embedded metadata: %w", err)
	}
	sub, err := fs.Sub(embeddedPacks, "packs")
	if err != nil {
		return nil, err
	}
	profiles := metaReg.Profiles()
	knownProfiles := map[string]bool{}
	for _, p := range profiles {
		knownProfiles[p.ProfileID] = true
	}
	entries, rerr := fs.ReadDir(sub, ".")
	if rerr != nil {
		return nil, fmt.Errorf("read embedded signature packs root: %w", rerr)
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && name == "README.md" {
			continue
		}
		if !e.IsDir() || !knownProfiles[name] {
			return nil, fmt.Errorf("unexpected embedded signature-pack entry %q", name)
		}
	}
	reg := &Registry{profiles: map[string]*ProfileView{}}
	for _, p := range profiles {
		packCopy := p
		view, lerr := loadProfileFromFS(sub, &packCopy)
		if lerr != nil {
			return nil, fmt.Errorf("load embedded signature pack %s: %w", p.ProfileID, lerr)
		}
		reg.profiles[p.ProfileID] = view
		reg.order = append(reg.order, p.ProfileID)
	}
	sort.Strings(reg.order)
	if len(reg.profiles) == 0 {
		return nil, fmt.Errorf("no embedded signature packs found")
	}
	return reg, nil
}

// Load returns the immutable view for profileID from embedded packs only.
func Load(profileID string) (*ProfileView, error) {
	reg, err := Default()
	if err != nil {
		return nil, err
	}
	p, ok := reg.Profile(profileID)
	if !ok {
		return nil, fmt.Errorf("unknown embedded signature-pack profile %q", profileID)
	}
	return p, nil
}

func verifyPackDirFiles(packRoot fs.FS, packDir string, expected map[string]bool) error {
	seen := map[string]bool{}
	err := fs.WalkDir(packRoot, packDir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, packDir+"/")
		if rel == p {
			return fmt.Errorf("unexpected file outside pack directory %q", p)
		}
		if !expected[rel] {
			return fmt.Errorf("unmanifested file in signature pack %q: %s", packDir, rel)
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		return err
	}
	for rel := range expected {
		if !seen[rel] {
			return fmt.Errorf("manifest file missing from signature pack %q: %s", packDir, rel)
		}
	}
	return nil
}

// ValidateSignaturePackFS runs the full loader validation (manifest hash/file
// integrity, F13 parse/lossless check, declaration index comparison, and
// manifest-vs-reference consistency) against a signature pack tree.
func ValidateSignaturePackFS(packsRoot fs.FS, sp metadata.RBSSignaturePack) error {
	p := &metadata.Pack{
		ProfileID: sp.EngineProfileID, ReleaseVersion: sp.ReleaseVersion,
		RBS: metadata.RBSCatalog{SignaturePacks: []metadata.RBSSignaturePack{sp}},
	}
	_, err := loadProfileFromFS(packsRoot, p)
	return err
}

func loadProfileFromFS(packRoot fs.FS, p *metadata.Pack) (*ProfileView, error) {
	if p == nil {
		return nil, fmt.Errorf("nil metadata pack")
	}
	if len(p.RBS.SignaturePacks) != 1 {
		return nil, fmt.Errorf("profile %s must reference exactly one signature pack (got %d)", p.ProfileID, len(p.RBS.SignaturePacks))
	}
	wantPack := p.RBS.SignaturePacks[0]
	if err := metadata.ValidateSignaturePackMetadata(&wantPack, p.ProfileID, p.ReleaseVersion); err != nil {
		return nil, fmt.Errorf("signature pack metadata: %w", err)
	}
	packDir := p.ProfileID
	manifestRel := path.Join(packDir, "manifest.json")
	manifestBytes, err := fs.ReadFile(packRoot, manifestRel)
	if err != nil {
		return nil, fmt.Errorf("read manifest %s: %w", manifestRel, err)
	}
	var manifest metadata.RBSSignaturePack
	if err := metadata.DecodeStrict(manifestBytes, &manifest, false); err != nil {
		return nil, fmt.Errorf("decode manifest %s: %w", manifestRel, err)
	}
	if err := metadata.ValidateSignaturePackMetadata(&manifest, p.ProfileID, p.ReleaseVersion); err != nil {
		return nil, fmt.Errorf("manifest validation: %w", err)
	}
	wantCanon, _ := metadata.CanonicalJSON(wantPack, false)
	gotCanon, _ := metadata.CanonicalJSON(manifest, false)
	if !bytes.Equal(wantCanon, gotCanon) {
		return nil, fmt.Errorf("manifest %s diverges from metadata signaturePacks reference", manifestRel)
	}
	expectedFiles := map[string]bool{"manifest.json": true}
	for _, layer := range manifest.Layers {
		for _, fh := range layer.SourceFiles {
			if expectedFiles[fh.Path] {
				return nil, fmt.Errorf("signature source path %q referenced more than once", fh.Path)
			}
			expectedFiles[fh.Path] = true
		}
	}
	if err := verifyPackDirFiles(packRoot, packDir, expectedFiles); err != nil {
		return nil, err
	}
	var packBytes int
	manifestSize := len(manifestBytes)
	packBytes += manifestSize
	if packBytes > MaxPackBytes {
		return nil, fmt.Errorf("signature pack exceeds size budget (%d bytes > %d)", packBytes, MaxPackBytes)
	}
	view := &ProfileView{
		profileID: p.ProfileID, release: p.ReleaseVersion,
		core: cloneCoreProfile(p.RBS.CoreProfile), pack: clonePack(manifest), joins: cloneJoins(p.RBS.Joins),
		layers: map[string]*LayerView{}, declarations: map[string]map[string]metadata.RBSSignatureDeclaration{},
		coreEntities: map[string]metadata.CoreProfileEntity{}, coreAliases: map[string]string{},
	}
	for _, g := range p.RBS.CoreProfile.Inventory {
		for _, e := range g.Entities {
			view.coreEntities[e.ID] = cloneEntity(e)
			for _, a := range e.Aliases {
				view.coreAliases[a] = e.ID
			}
		}
	}
	orderedLayers := append([]metadata.RBSSignatureLayer(nil), manifest.Layers...)
	sort.Slice(orderedLayers, func(i, j int) bool {
		if orderedLayers[i].Order != orderedLayers[j].Order {
			return orderedLayers[i].Order < orderedLayers[j].Order
		}
		return orderedLayers[i].ID < orderedLayers[j].ID
	})
	for _, layer := range orderedLayers {
		lv := &LayerView{id: layer.ID, order: layer.Order, contentSHA: layer.ContentSHA256, files: append([]metadata.RBSFileHash(nil), layer.SourceFiles...), declarations: make([]metadata.RBSSignatureDeclaration, len(layer.Declarations)), counts: layer.Counts, provenance: append([]string(nil), layer.Provenance...), fileData: map[string][]byte{}}
		for i, d := range layer.Declarations {
			lv.declarations[i] = cloneDeclaration(d)
		}
		layerHashInput := make([]metadata.RBSFileHash, 0, len(layer.SourceFiles))
		actualDecls := map[string]parsedDecl{}
		var pendingAliases []pendingAlias
		for _, fh := range layer.SourceFiles {
			rel := path.Join(packDir, fh.Path)
			b, rerr := fs.ReadFile(packRoot, rel)
			if rerr != nil {
				return nil, fmt.Errorf("read embedded signature file %s: %w", rel, rerr)
			}
			packBytes += len(b)
			if packBytes > MaxPackBytes {
				return nil, fmt.Errorf("signature pack exceeds size budget (%d bytes > %d)", packBytes, MaxPackBytes)
			}
			sum := sha256.Sum256(b)
			actualHash := hex.EncodeToString(sum[:])
			if actualHash != fh.SHA256 {
				return nil, fmt.Errorf("signature file %s SHA-256 mismatch (got %s want %s)", rel, actualHash, fh.SHA256)
			}
			layerHashInput = append(layerHashInput, metadata.RBSFileHash{Path: fh.Path, SHA256: actualHash})
			cp := make([]byte, len(b))
			copy(cp, b)
			lv.fileData[fh.Path] = cp
			parseSrc := make([]byte, len(b))
			copy(parseSrc, b)
			res, perr := rbsparser.Parse(context.Background(), parseSrc, rbsparser.Options{Path: rel})
			if perr != nil {
				return nil, fmt.Errorf("parse signature file %s: %w", rel, perr)
			}
			if !res.FullyParsed || len(res.Diagnostics) > 0 || res.Tree == nil || res.Tree.Reconstruct() != string(b) {
				return nil, fmt.Errorf("signature file %s is not fully parsed/lossless (%d diagnostics)", rel, len(res.Diagnostics))
			}
			lv.parsed = append(lv.parsed, res)
			if err := collectRBSSignatures(res.Declarations, "", actualDecls, &pendingAliases); err != nil {
				return nil, fmt.Errorf("signature file %s: %w", rel, err)
			}
		}
		layerHash := metadata.ComputeSignatureLayerContentHash(layerHashInput)
		if layerHash != layer.ContentSHA256 {
			return nil, fmt.Errorf("layer %s computed content hash mismatch", layer.ID)
		}
		if err := resolveRBSAliases(actualDecls, pendingAliases); err != nil {
			return nil, fmt.Errorf("layer %s: %w", layer.ID, err)
		}
		if err := compareDeclarations(layer.ID, layer.Declarations, actualDecls); err != nil {
			return nil, err
		}
		view.layers[layer.ID] = lv
		view.layerOrder = append(view.layerOrder, layer.ID)
		declMap := map[string]metadata.RBSSignatureDeclaration{}
		for _, d := range layer.Declarations {
			declMap[d.ID] = cloneDeclaration(d)
		}
		view.declarations[layer.ID] = declMap
	}
	// Recompute combined hash over actual layers.
	actualLayers := make([]metadata.RBSSignatureLayer, 0, len(orderedLayers))
	for _, id := range view.layerOrder {
		lv := view.layers[id]
		actualLayers = append(actualLayers, metadata.RBSSignatureLayer{ID: lv.id, Order: lv.order, ContentSHA256: lv.contentSHA})
	}
	if got := metadata.ComputeSignatureCombinedHash(actualLayers); got != manifest.CombinedContentSHA256 {
		return nil, fmt.Errorf("combined signature hash mismatch (got %s want %s)", got, manifest.CombinedContentSHA256)
	}
	return view, nil
}

type parsedDecl struct {
	kind    string
	owner   string
	aliases []string
}

type pendingAlias struct {
	owner      string
	newName    string
	targetName string
	self       bool
	classAlias bool
	spanFile   string
}

func collectRBSSignatures(decls []*rbssyntax.Declaration, prefix string, actual map[string]parsedDecl, pending *[]pendingAlias) error {
	for _, d := range decls {
		if d == nil {
			continue
		}
		full := d.Name
		if prefix != "" && !strings.HasPrefix(full, prefix+"::") {
			full = prefix + "::" + full
		}
		switch d.Kind {
		case rbssyntax.DeclClass, rbssyntax.DeclModule:
			kind := "class"
			if d.Kind == rbssyntax.DeclModule {
				kind = "module"
			}
			if !metadata.ValidClassModuleName(full) {
				return fmt.Errorf("invalid declaration name %q", full)
			}
			if _, dup := actual[full]; dup {
				return fmt.Errorf("duplicate declaration %q", full)
			}
			actual[full] = parsedDecl{kind: kind}
			for _, m := range d.Members {
				if m == nil {
					continue
				}
				switch m.Kind {
				case rbssyntax.MemberMethod:
					kind := "instance-method"
					id := full + "#" + m.Name
					switch m.MethodKind {
					case "singleton":
						kind = "singleton-method"
						id = full + "." + m.Name
					case "module_function":
						kind = "module-function"
						id = full + "#" + m.Name
					case "instance", "":
					default:
						return fmt.Errorf("unsupported method kind %q for %s", m.MethodKind, m.Name)
					}
					if !metadata.IsValidSignatureDeclarationID(kind, id) {
						return fmt.Errorf("invalid method declaration %q (%s)", id, kind)
					}
					if _, dup := actual[id]; dup {
						return fmt.Errorf("duplicate method declaration %q", id)
					}
					pd := parsedDecl{kind: kind, owner: full}
					if kind == "module-function" {
						pd.aliases = append(pd.aliases, full+"."+m.Name)
					}
					actual[id] = pd
				case rbssyntax.MemberAlias:
					newName := strings.TrimPrefix(m.Name, "self.")
					targetName := strings.TrimPrefix(m.Target, "self.")
					self := strings.HasPrefix(m.Name, "self.") || strings.HasPrefix(m.Target, "self.")
					*pending = append(*pending, pendingAlias{owner: full, newName: newName, targetName: targetName, self: self})
				case rbssyntax.MemberVisibility:
					// Visibility members do not introduce declarations.
				default:
					return fmt.Errorf("unsupported RBS member kind %q in class/module %q", m.Kind, full)
				}
			}
			if err := collectRBSSignatures(d.Nested, full, actual, pending); err != nil {
				return err
			}
		case rbssyntax.DeclClassAlias, rbssyntax.DeclModuleAlias:
			if !metadata.ValidClassModuleName(full) {
				return fmt.Errorf("invalid class/module alias name %q", full)
			}
			target := d.AliasTarget
			if prefix != "" && target != "" && !strings.Contains(target, "::") {
				target = prefix + "::" + target
			}
			if target == "" {
				return fmt.Errorf("class/module alias %q missing target", full)
			}
			*pending = append(*pending, pendingAlias{newName: full, targetName: target, classAlias: true})
		case rbssyntax.DeclConstant:
			if !metadata.IsValidSignatureDeclarationID("constant", full) {
				return fmt.Errorf("invalid constant declaration %q", full)
			}
			if _, dup := actual[full]; dup {
				return fmt.Errorf("duplicate declaration %q", full)
			}
			actual[full] = parsedDecl{kind: "constant"}
		default:
			return fmt.Errorf("unsupported RBS declaration kind %q (%s) in signature pack", d.Kind, full)
		}
	}
	return nil
}

func resolveRBSAliases(actual map[string]parsedDecl, pending []pendingAlias) error {
	canonSet := map[string]bool{}
	aliasSet := map[string]string{}
	for id, d := range actual {
		canonSet[id] = true
		for _, a := range d.aliases {
			if prev, dup := aliasSet[a]; dup && prev != id {
				return fmt.Errorf("alias collision %q between %q and %q", a, prev, id)
			}
			aliasSet[a] = id
		}
	}
	for _, pa := range pending {
		if pa.classAlias {
			targetID := pa.targetName
			target, ok := actual[targetID]
			if !ok {
				return fmt.Errorf("class/module alias %q targets unknown declaration %q", pa.newName, targetID)
			}
			if target.kind != "class" && target.kind != "module" {
				return fmt.Errorf("class/module alias %q target %q is %s", pa.newName, targetID, target.kind)
			}
			aliasID := pa.newName
			if canonSet[aliasID] {
				return fmt.Errorf("class/module alias %q collides with canonical declaration", aliasID)
			}
			if prev, dup := aliasSet[aliasID]; dup && prev != targetID {
				return fmt.Errorf("alias collision %q between %q and %q", aliasID, prev, targetID)
			}
			aliasSet[aliasID] = targetID
			target.aliases = append(target.aliases, aliasID)
			actual[targetID] = target
			continue
		}
		aliasSep := byte('#')
		if pa.self {
			aliasSep = '.'
		}
		targetID := pa.owner + string(aliasSep) + pa.targetName
		_, ok := actual[targetID]
		if !ok {
			// Try dual separator for module-function/instance targets without
			// changing the alias's own canonical form.
			altSep := byte('.')
			if aliasSep == '.' {
				altSep = '#'
			}
			targetID = pa.owner + string(altSep) + pa.targetName
			if _, ok = actual[targetID]; !ok {
				return fmt.Errorf("alias %s in %s targets unknown method %q", pa.newName, pa.owner, pa.targetName)
			}
		}
		aliasID := pa.owner + string(aliasSep) + pa.newName
		if canonSet[aliasID] {
			return fmt.Errorf("alias %q collides with canonical declaration", aliasID)
		}
		if prev, dup := aliasSet[aliasID]; dup && prev != targetID {
			return fmt.Errorf("alias collision %q between %q and %q", aliasID, prev, targetID)
		}
		aliasSet[aliasID] = targetID
		d := actual[targetID]
		d.aliases = append(d.aliases, aliasID)
		actual[targetID] = d
	}
	return nil
}

func compareDeclarations(layer string, expected []metadata.RBSSignatureDeclaration, actual map[string]parsedDecl) error {
	if len(expected) != len(actual) {
		return fmt.Errorf("layer %s declaration count mismatch: manifest %d, RBS %d", layer, len(expected), len(actual))
	}
	expByID := map[string]metadata.RBSSignatureDeclaration{}
	for _, d := range expected {
		expByID[d.ID] = d
	}
	for id, act := range actual {
		exp, ok := expByID[id]
		if !ok {
			return fmt.Errorf("layer %s has undeclared RBS declaration/member %q", layer, id)
		}
		if exp.Kind != act.kind || exp.Owner != act.owner {
			return fmt.Errorf("layer %s declaration %q kind/owner mismatch (manifest %s/%s, RBS %s/%s)", layer, id, exp.Kind, exp.Owner, act.kind, act.owner)
		}
		wantAliases := append([]string(nil), exp.Aliases...)
		gotAliases := append([]string(nil), act.aliases...)
		sort.Strings(wantAliases)
		sort.Strings(gotAliases)
		if strings.Join(wantAliases, "\x00") != strings.Join(gotAliases, "\x00") {
			return fmt.Errorf("layer %s declaration %q aliases mismatch (manifest %v, RBS %v)", layer, id, wantAliases, gotAliases)
		}
	}
	return nil
}

func cloneDeclaration(d metadata.RBSSignatureDeclaration) metadata.RBSSignatureDeclaration {
	d.Aliases = append([]string(nil), d.Aliases...)
	return d
}
func cloneEntity(e metadata.CoreProfileEntity) metadata.CoreProfileEntity {
	e.Aliases = append([]string(nil), e.Aliases...)
	e.PatchRefs = append([]string(nil), e.PatchRefs...)
	e.Provenance = append([]metadata.CoreProvenance(nil), e.Provenance...)
	return e
}
func cloneCoreProfile(cp metadata.CoreProfileMetadata) metadata.CoreProfileMetadata {
	cp.PatchSeries = append([]metadata.LanguagePatchRef(nil), cp.PatchSeries...)
	cp.Provenance = append([]string(nil), cp.Provenance...)
	cp.PatchChanged = make([]metadata.PatchChangedAPI, len(cp.PatchChanged))
	for i, pc := range cp.PatchChanged {
		pc.PatchRefs = append([]string(nil), pc.PatchRefs...)
		cp.PatchChanged[i] = pc
	}
	groups := make([]metadata.CoreProfileGroup, len(cp.Inventory))
	for i, g := range cp.Inventory {
		ng := metadata.CoreProfileGroup{Kind: g.Kind, Entities: make([]metadata.CoreProfileEntity, len(g.Entities))}
		for j, e := range g.Entities {
			ng.Entities[j] = cloneEntity(e)
		}
		groups[i] = ng
	}
	cp.Inventory = groups
	byKind := map[string]metadata.CoreStatusCounts{}
	for k, v := range cp.Coverage.ByKind {
		byKind[k] = v
	}
	cp.Coverage.ByKind = byKind
	return cp
}
func clonePack(sp metadata.RBSSignaturePack) metadata.RBSSignaturePack {
	sp.Capabilities = append([]string(nil), sp.Capabilities...)
	sp.Provenance = append([]string(nil), sp.Provenance...)
	sp.Attribution = append([]metadata.RBSAttribution(nil), sp.Attribution...)
	layers := make([]metadata.RBSSignatureLayer, len(sp.Layers))
	for i, l := range sp.Layers {
		nl := l
		nl.SourceFiles = append([]metadata.RBSFileHash(nil), l.SourceFiles...)
		nl.Provenance = append([]string(nil), l.Provenance...)
		nl.Declarations = make([]metadata.RBSSignatureDeclaration, len(l.Declarations))
		for j, d := range l.Declarations {
			nl.Declarations[j] = cloneDeclaration(d)
		}
		layers[i] = nl
	}
	sp.Layers = layers
	return sp
}
func cloneJoins(j metadata.RBSJoins) metadata.RBSJoins {
	j.Provenance = append([]string(nil), j.Provenance...)
	owners := make([]metadata.RBSOwnerJoin, len(j.Owners))
	for i, o := range j.Owners {
		o.Provenance = append([]string(nil), o.Provenance...)
		owners[i] = o
	}
	j.Owners = owners
	rows := make([]metadata.RBSJoinRow, len(j.Rows))
	for i, r := range j.Rows {
		r.Provenance = append([]string(nil), r.Provenance...)
		rows[i] = r
	}
	j.Rows = rows
	byKind := map[string]metadata.RBSJoinStatusCounts{}
	for k, v := range j.Coverage.BySourceKind {
		byKind[k] = v
	}
	j.Coverage.BySourceKind = byKind
	return j
}

var _ = json.Marshal
