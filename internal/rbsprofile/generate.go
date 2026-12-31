package rbsprofile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/rbssigs"
)

type SignatureOverlay struct {
	EntityID   string   `json:"entityId"`
	Signature  string   `json:"signature,omitempty"`
	Status     string   `json:"status"`
	Rationale  string   `json:"rationale,omitempty"`
	Provenance []string `json:"provenance,omitempty"`
}

type CoreAvailabilityOverlay struct {
	ID         string                    `json:"id"`
	Kind       string                    `json:"kind"`
	Status     string                    `json:"status"`
	Notes      string                    `json:"notes,omitempty"`
	Provenance []metadata.CoreProvenance `json:"provenance"`
	Reviewer   string                    `json:"reviewer"`
}

type CuratedOverlay struct {
	SchemaVersion        int                       `json:"schemaVersion"`
	ProfileID            string                    `json:"profileId"`
	ReleaseVersion       string                    `json:"releaseVersion"`
	Reviewer             string                    `json:"reviewer"`
	Provenance           []string                  `json:"provenance"`
	OwnerKinds           map[string]string         `json:"ownerKinds,omitempty"`
	CoreAvailability     []CoreAvailabilityOverlay `json:"coreAvailability,omitempty"`
	CoreSignatures       []SignatureOverlay        `json:"coreSignatures,omitempty"`
	DragonRubySignatures []SignatureOverlay        `json:"dragonRubySignatures,omitempty"`
}

type GenerateConfig struct {
	TreeRoot          string
	OverlayPath       string
	OverlayOverride   *CuratedOverlay
	MetadataPackPath  string
	Pins              Pins
	PatchTouched      map[string][]string
	ProfileID         string
	ReleaseVersion    string
	MRubyVersion      string
	PatchedTreeSHA256 string
	PatchedTreeFiles  int
	Reviewer          string
}

type Output struct {
	ProfileID     string
	RBS           metadata.RBSCatalog
	PackFiles     map[string][]byte
	ManifestBytes []byte
	OverlayBytes  []byte
	CoverageBytes []byte
}

func loadCuratedOverlay(cfg GenerateConfig) (*CuratedOverlay, error) {
	if cfg.OverlayOverride != nil {
		if err := validateCuratedOverlay(cfg.OverlayOverride, cfg.ProfileID, cfg.ReleaseVersion); err != nil {
			return nil, fmt.Errorf("curated overlay override: %w", err)
		}
		return cfg.OverlayOverride, nil
	}
	p := cfg.OverlayPath
	if p == "" {
		if cfg.ProfileID == "" {
			cfg.ProfileID = metadata.ProfileID725
		}
		p = filepath.Join("internal", "rbssigs", "overlays", cfg.ProfileID+".json")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("read curated overlay %s: %w", p, err)
	}
	var ov CuratedOverlay
	if err := metadata.DecodeStrict(b, &ov, false); err != nil {
		return nil, fmt.Errorf("decode curated overlay %s: %w", p, err)
	}
	if err := validateCuratedOverlay(&ov, cfg.ProfileID, cfg.ReleaseVersion); err != nil {
		return nil, fmt.Errorf("curated overlay %s: %w", p, err)
	}
	return &ov, nil
}

func validateCuratedOverlay(ov *CuratedOverlay, profileID, release string) error {
	if ov.SchemaVersion != 1 {
		return fmt.Errorf("unsupported schemaVersion %d", ov.SchemaVersion)
	}
	if profileID != "" && ov.ProfileID != profileID {
		return fmt.Errorf("profileId %q does not match %q", ov.ProfileID, profileID)
	}
	if release != "" && ov.ReleaseVersion != release {
		return fmt.Errorf("releaseVersion %q does not match %q", ov.ReleaseVersion, release)
	}
	if strings.TrimSpace(ov.Reviewer) == "" || len(ov.Provenance) == 0 {
		return fmt.Errorf("reviewer and provenance are required")
	}
	for owner, kind := range ov.OwnerKinds {
		if !metadata.ValidClassModuleName(owner) {
			return fmt.Errorf("ownerKinds invalid owner %q", owner)
		}
		if kind != "class" && kind != "module" {
			return fmt.Errorf("ownerKinds %q invalid kind %q", owner, kind)
		}
	}
	seenSig := map[string]string{}
	checkSigs := func(label string, list []SignatureOverlay) error {
		for _, s := range list {
			if s.EntityID == "" || !metadata.ValidMethodName(signatureNameFromEntity(s.EntityID)) {
				return fmt.Errorf("%s signature entry invalid entityId %q", label, s.EntityID)
			}
			if _, dup := seenSig[label+":"+s.EntityID]; dup {
				return fmt.Errorf("%s duplicate signature overlay for %q", label, s.EntityID)
			}
			seenSig[label+":"+s.EntityID] = label
			if s.Status != "signed" && s.Status != "untyped" && s.Status != "deferred" {
				return fmt.Errorf("%s signature %q invalid status %q", label, s.EntityID, s.Status)
			}
			if s.Status == "signed" && strings.TrimSpace(s.Signature) == "" {
				return fmt.Errorf("%s signature %q signed status requires signature", label, s.EntityID)
			}
			if s.Status != "signed" && strings.TrimSpace(s.Rationale) == "" {
				return fmt.Errorf("%s signature %q status %s requires rationale", label, s.EntityID, s.Status)
			}
			if strings.ContainsAny(s.Signature, "\r\n") || strings.ContainsAny(s.Rationale, "\r\n") {
				return fmt.Errorf("%s signature %q must be single-line", label, s.EntityID)
			}
		}
		return nil
	}
	if err := checkSigs("core", ov.CoreSignatures); err != nil {
		return err
	}
	if err := checkSigs("dragonruby", ov.DragonRubySignatures); err != nil {
		return err
	}
	seenAvail := map[string]bool{}
	for _, a := range ov.CoreAvailability {
		if seenAvail[a.ID] {
			return fmt.Errorf("coreAvailability duplicate entity id %q", a.ID)
		}
		seenAvail[a.ID] = true
		if !metadata.IsValidCoreProfileEntityID(a.Kind, a.ID) {
			return fmt.Errorf("coreAvailability invalid id/kind %q/%q", a.ID, a.Kind)
		}
		if a.Status != "available" && a.Status != "absent" && a.Status != "uncertain" {
			return fmt.Errorf("coreAvailability %q invalid status %q", a.ID, a.Status)
		}
		if len(a.Provenance) == 0 || strings.TrimSpace(a.Reviewer) == "" {
			return fmt.Errorf("coreAvailability %q missing provenance/reviewer", a.ID)
		}
	}
	return nil
}

func signatureNameFromEntity(id string) string {
	_, name, _, ok := metadata.SplitMethodID(id)
	if !ok {
		return ""
	}
	return name
}

func overlaySignatureProvenance(list []SignatureOverlay) []string {
	seen := map[string]bool{}
	var out []string
	for _, sig := range list {
		for _, p := range sig.Provenance {
			if strings.TrimSpace(p) == "" || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// Generate produces all F14 artifacts from a reconstructed tree and curated
// overlay. It does not write to the repository.
func Generate(ctx context.Context, cfg GenerateConfig) (*Output, error) {
	if cfg.ProfileID == "" {
		cfg.ProfileID = metadata.ProfileID725
	}
	if cfg.ReleaseVersion == "" {
		cfg.ReleaseVersion = "7.25"
	}
	if cfg.MRubyVersion == "" {
		cfg.MRubyVersion = "3.0.0"
	}
	if cfg.PatchedTreeSHA256 == "" {
		cfg.PatchedTreeSHA256 = cfg.Pins.PatchedTreeSHA256
	}
	if cfg.PatchedTreeSHA256 == "" {
		cfg.PatchedTreeSHA256 = DefaultPatchedTreeSHA256
	}
	if cfg.PatchedTreeFiles == 0 {
		cfg.PatchedTreeFiles = cfg.Pins.PatchedTreeFiles
	}
	if cfg.PatchedTreeFiles == 0 {
		cfg.PatchedTreeFiles = DefaultPatchedTreeFiles
	}
	ov, err := loadCuratedOverlay(cfg)
	if err != nil {
		return nil, err
	}
	if ov.ProfileID == "" {
		ov.ProfileID = cfg.ProfileID
	}
	if ov.ReleaseVersion == "" {
		ov.ReleaseVersion = cfg.ReleaseVersion
	}
	if cfg.Reviewer == "" {
		if strings.TrimSpace(ov.Reviewer) != "" {
			cfg.Reviewer = ov.Reviewer
		} else {
			cfg.Reviewer = "zilant-f14-curation"
		}
	}
	cp, err := Extract(ExtractInput{
		TreeRoot: cfg.TreeRoot, Pins: cfg.Pins, PatchTouched: cfg.PatchTouched,
		ProfileID: cfg.ProfileID, ReleaseVersion: cfg.ReleaseVersion, MRubyVersion: cfg.MRubyVersion,
		PatchedTreeSHA256: cfg.PatchedTreeSHA256, PatchedTreeFiles: cfg.PatchedTreeFiles,
		Reviewer: cfg.Reviewer,
	})
	if err != nil {
		return nil, err
	}
	if err := applyCoreAvailability(cp, ov.CoreAvailability); err != nil {
		return nil, err
	}
	normalizeCoreProfileInventory(cp)
	if err := applyCoreSignaturesValidation(cp, ov.CoreSignatures); err != nil {
		return nil, err
	}
	apiPack, err := currentMetadataFacts(cfg.MetadataPackPath)
	if err != nil {
		return nil, err
	}
	if err := applyDragonRubiesValidation(apiPack, ov.DragonRubySignatures, ov.OwnerKinds); err != nil {
		return nil, err
	}
	coreSig := map[string]SignatureOverlay{}
	for _, s := range ov.CoreSignatures {
		coreSig[s.EntityID] = s
	}
	dragonSig := map[string]SignatureOverlay{}
	for _, s := range ov.DragonRubySignatures {
		dragonSig[s.EntityID] = s
	}
	// Build core layer RBS + declaration index.
	coreRBS, coreDecls, coreStatus, coreRationale, err := buildCoreLayer(cp, coreSig)
	if err != nil {
		return nil, err
	}
	// Build DragonRuby owner kinds (core profile knowledge, overlay, class default).
	ownerKinds := map[string]string{}
	coreKinds := map[string]string{}
	for _, g := range cp.Inventory {
		if g.Kind == "class" || g.Kind == "module" {
			for _, e := range g.Entities {
				coreKinds[e.ID] = g.Kind
			}
		}
	}
	apiOwners := map[string]bool{}
	for _, e := range apiPack.API.Entities {
		owner, _, _, ok := metadata.SplitMethodID(e.ID)
		if !ok {
			return nil, fmt.Errorf("API entity %q has non-canonical method id", e.ID)
		}
		apiOwners[owner] = true
	}
	for owner := range apiOwners {
		if kind, ok := ov.OwnerKinds[owner]; ok {
			ownerKinds[owner] = kind
		} else if kind, ok := coreKinds[owner]; ok {
			ownerKinds[owner] = kind
		} else {
			ownerKinds[owner] = "class"
		}
	}
	for owner := range ov.OwnerKinds {
		if !apiOwners[owner] {
			return nil, fmt.Errorf("curated overlay ownerKinds references unknown API owner %q", owner)
		}
	}
	dragonRBS, dragonDecls, dragonStatus, dragonRationale, err := buildDragonLayer(apiPack, ownerKinds, dragonSig)
	if err != nil {
		return nil, err
	}
	// Parse and validate generated RBS source with F13 before packaging.
	coreBytes := []byte(coreRBS)
	dragonBytes := []byte(dragonRBS)
	for name, b := range map[string][]byte{"core/core.rbs": coreBytes, "dragonruby/dragonruby.rbs": dragonBytes} {
		res, perr := rbsparser.Parse(ctx, append([]byte(nil), b...), rbsparser.Options{Path: name})
		if perr != nil {
			return nil, fmt.Errorf("parse generated %s: %w", name, perr)
		}
		if !res.FullyParsed || len(res.Diagnostics) > 0 || res.Tree == nil || res.Tree.Reconstruct() != string(b) {
			return nil, fmt.Errorf("generated %s is not fully parsed (%d diagnostics)", name, len(res.Diagnostics))
		}
	}
	coreHash := sha256.Sum256(coreBytes)
	dragonHash := sha256.Sum256(dragonBytes)
	coreFile := metadata.RBSFileHash{Path: "core/core.rbs", SHA256: hex.EncodeToString(coreHash[:])}
	dragonFile := metadata.RBSFileHash{Path: "dragonruby/dragonruby.rbs", SHA256: hex.EncodeToString(dragonHash[:])}
	coreSigProv := overlaySignatureProvenance(ov.CoreSignatures)
	dragonSigProv := overlaySignatureProvenance(ov.DragonRubySignatures)
	allCuratedProv := append(append([]string(nil), ov.Provenance...), append(coreSigProv, dragonSigProv...)...)
	coreLayer := metadata.RBSSignatureLayer{
		ID: "core", Order: 1, SourceFiles: []metadata.RBSFileHash{coreFile},
		ContentSHA256: metadata.ComputeSignatureLayerContentHash([]metadata.RBSFileHash{coreFile}),
		Declarations:  coreDecls, Counts: metadata.ComputeSignatureCounts(coreDecls),
		Provenance: append([]string{"Zilant-owned filtered/adapted RBS 4.4.1 core type reference for mRuby 3.0.0 + DragonRuby 7.25 patches"}, coreSigProv...),
	}
	dragonLayer := metadata.RBSSignatureLayer{
		ID: "dragonruby", Order: 2, SourceFiles: []metadata.RBSFileHash{dragonFile},
		ContentSHA256: metadata.ComputeSignatureLayerContentHash([]metadata.RBSFileHash{dragonFile}),
		Declarations:  dragonDecls, Counts: metadata.ComputeSignatureCounts(dragonDecls),
		Provenance: append([]string{"Zilant-owned conservative untyped/curated DragonRuby API signatures derived from metadata API facts"}, dragonSigProv...),
	}
	manifest := metadata.RBSSignaturePack{
		SchemaVersion: 1, ID: "sigpack-" + cfg.ProfileID, Version: "1",
		EngineProfileID: cfg.ProfileID, ReleaseVersion: cfg.ReleaseVersion,
		ParserLanguage: "rbs-4.4.1", ParserSchemaVersion: 1,
		Capabilities:  []string{"core-profile", "dragonruby-api", "inline-rbs-v1"},
		Layers:        []metadata.RBSSignatureLayer{coreLayer, dragonLayer},
		EmbeddedAsset: "internal/rbssigs/packs/" + cfg.ProfileID,
		Attribution: []metadata.RBSAttribution{
			{
				Subject: "RBS 4.4.1 type reference", License: "BSD-2-Clause",
				Copyright: "Copyright (C) 2019 Soutaro Matsumoto. All rights reserved.",
				Source:    "https://github.com/ruby/rbs tag v4.4.1 commit 2a7370da4fbd9241a670a7f07d7b6cf626c05099",
				Notice:    "Zilant-owned filtered/adapted signatures; no upstream core/stdlib files bundled",
			},
			{
				Subject: "mRuby 3.0.0 core and OSS runtime facts", License: "MIT",
				Copyright: "Copyright (c) 2010-2021 mruby developers",
				Source:    "https://github.com/mruby/mruby tag 3.0.0 commit 0f45836b5954accf508f333f932741b925214471",
				Notice:    "Derived structural inventory only; no upstream source or SDK content copied",
			},
			{
				Subject: "DragonRuby OSS runtime API facts", License: "MIT",
				Copyright: "DragonRuby OSS runtime contributors",
				Source:    "docs/research/f14/mruby-core-profile-facts.md; docs/research/f01/source-manifest.yaml",
				Notice:    "Derived metadata/API facts only; no SDK samples, docs, or assets copied",
			},
		},
		Provenance: append([]string{
			"generated by maintainer zilant-tool rbs-profile from pinned source facts and reviewed overlays",
			"docs/research/f14/mruby-core-profile-facts.md",
		}, allCuratedProv...),
		Reviewer: cfg.Reviewer,
	}
	manifest.CombinedContentSHA256 = metadata.ComputeSignatureCombinedHash(manifest.Layers)
	manifest.Counts = aggregateCounts(manifest.Layers)
	// Build joins.
	joins, err := buildJoins(cp, apiPack, ownerKinds, coreStatus, coreRationale, dragonStatus, dragonRationale, ov, cfg)
	if err != nil {
		return nil, err
	}
	rbsCatalog := metadata.RBSCatalog{
		InlineRBS: metadata.InlineRBSMetadata{
			Enabled: true, Identity: "zilant-inline-rbs-v1", Version: "v1",
			BaseLanguage: "rbs-4.4.1", Spec: "docs/inline-rbs-v1.md",
			Sources: []string{
				"docs/requirements/f13-rbs-parser-and-inline-dialect.md",
				"docs/inline-rbs-v1.md",
			},
			DiagnosticProvider: "rbs",
			DiagnosticCodes:    providerRuleIDs(apiPack, "rbs"),
			Provenance:         []string{"F13 inline RBS v1 spec and provider-rbs diagnostic catalog"},
		},
		CoreProfile:    *cp,
		SignaturePacks: []metadata.RBSSignaturePack{manifest},
		Joins:          joins,
		Provenance: append([]string{
			"F14 typed rbs metadata section; generated from pinned F14 facts and curated overlays",
			"docs/requirements/f14-mruby-core-profile-and-signature-packs.md",
		}, allCuratedProv...),
		Reviewer: cfg.Reviewer,
	}
	// Normalize using the metadata canonical normalizer so overlay and pack
	// sections are byte-identical after regeneration.
	tmp := metadata.Pack{RBS: rbsCatalog}
	metadata.NormalizePack(&tmp)
	rbsCatalog = tmp.RBS
	manifest = rbsCatalog.SignaturePacks[0]
	manifestBytes, err := metadata.CanonicalJSON(manifest, true)
	if err != nil {
		return nil, err
	}
	manifestBytes = append(manifestBytes, '\n')
	if err := metadata.ValidateSignaturePackMetadata(&manifest, cfg.ProfileID, cfg.ReleaseVersion); err != nil {
		return nil, fmt.Errorf("generated signature pack validation: %w", err)
	}
	if err := metadata.ValidateRBSCatalog(&rbsCatalog, &apiPack.API, apiPack.Rules, &apiPack.Language, cfg.ProfileID, cfg.ReleaseVersion); err != nil {
		return nil, fmt.Errorf("generated RBS metadata validation: %w", err)
	}
	overlayWrapper := struct {
		Layer    string              `json:"layer"`
		Reviewer string              `json:"reviewer"`
		Source   string              `json:"source"`
		RBS      metadata.RBSCatalog `json:"rbs"`
	}{
		Layer: "rbs", Reviewer: cfg.Reviewer,
		Source: "generated by zilant-tool rbs-profile from pinned F14 facts and curated overlays; no SDK content",
		RBS:    rbsCatalog,
	}
	overlayBytes, err := metadata.CanonicalJSON(overlayWrapper, true)
	if err != nil {
		return nil, err
	}
	overlayBytes = append(overlayBytes, '\n')
	files := map[string][]byte{
		"manifest.json":             manifestBytes,
		"core/core.rbs":             coreBytes,
		"dragonruby/dragonruby.rbs": dragonBytes,
	}
	_, coverageBytes, err := rbssigs.BuildCoverageReport(rbsCatalog.CoreProfile, manifest, rbsCatalog.Joins, files)
	if err != nil {
		return nil, err
	}
	return &Output{
		ProfileID: cfg.ProfileID, RBS: rbsCatalog, PackFiles: files,
		ManifestBytes: manifestBytes, OverlayBytes: overlayBytes, CoverageBytes: coverageBytes,
	}, nil
}

func currentMetadataFacts(packPath string) (*metadata.Pack, error) {
	if packPath == "" {
		packPath = filepath.Join("internal", "metadata", "packs", metadata.ProfileID725+".json")
	}
	raw, err := os.ReadFile(packPath)
	if err != nil {
		return nil, fmt.Errorf("read metadata facts pack %s: %w", packPath, err)
	}
	// Maintainer-only extraction needs only API/rules facts from the committed
	// pack; plain decoding keeps generation bootstrappable during schema
	// evolution before metadata-gen rewrites the canonical pack.
	var facts struct {
		API      metadata.APICatalog      `json:"api"`
		Rules    []metadata.RuleMetadata  `json:"rules"`
		Language metadata.LanguageProfile `json:"language"`
	}
	if err := json.Unmarshal(raw, &facts); err != nil {
		return nil, fmt.Errorf("decode metadata facts pack %s: %w", packPath, err)
	}
	if len(facts.API.Entities) == 0 {
		return nil, fmt.Errorf("metadata facts pack %s has no API entities", packPath)
	}
	return &metadata.Pack{API: facts.API, Rules: facts.Rules, Language: facts.Language}, nil
}

func providerRuleIDs(p *metadata.Pack, provider string) []string {
	var out []string
	for _, r := range p.Rules {
		if r.Provider == provider {
			out = append(out, r.ID)
		}
	}
	sort.Strings(out)
	return out
}

func aggregateCounts(layers []metadata.RBSSignatureLayer) metadata.RBSSignatureCounts {
	var total metadata.RBSSignatureCounts
	for _, l := range layers {
		total.Declarations += l.Counts.Declarations
		total.Methods += l.Counts.Methods
		total.Signed += l.Counts.Signed
		total.Untyped += l.Counts.Untyped
		total.Deferred += l.Counts.Deferred
	}
	return total
}

func applyCoreAvailability(cp *metadata.CoreProfileMetadata, overlays []CoreAvailabilityOverlay) error {
	for _, ov := range overlays {
		found := false
		for gi := range cp.Inventory {
			g := &cp.Inventory[gi]
			for ei := range g.Entities {
				if g.Entities[ei].ID == ov.ID {
					if g.Kind != ov.Kind {
						return fmt.Errorf("coreAvailability entity %q kind %q does not match profile kind %q", ov.ID, ov.Kind, g.Kind)
					}
					g.Entities[ei].Status = ov.Status
					g.Entities[ei].Notes = ov.Notes
					g.Entities[ei].Provenance = mergeProvenance(g.Entities[ei].Provenance, ov.Provenance)
					g.Entities[ei].Reviewer = ov.Reviewer
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			cp.Inventory = append(cp.Inventory, metadata.CoreProfileGroup{Kind: ov.Kind, Entities: []metadata.CoreProfileEntity{{
				ID: ov.ID, Kind: ov.Kind, Status: ov.Status, Notes: ov.Notes,
				Provenance: mergeProvenance(nil, ov.Provenance), Reviewer: ov.Reviewer,
			}}})
		}
	}
	return nil
}

func normalizeCoreProfileInventory(cp *metadata.CoreProfileMetadata) {
	byKind := map[string][]metadata.CoreProfileEntity{}
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			e.Reviewer = strings.TrimSpace(e.Reviewer)
			sort.Strings(e.Aliases)
			sort.Strings(e.PatchRefs)
			sort.Slice(e.Provenance, func(i, j int) bool {
				if e.Provenance[i].Kind != e.Provenance[j].Kind {
					return e.Provenance[i].Kind < e.Provenance[j].Kind
				}
				if e.Provenance[i].Ref != e.Provenance[j].Ref {
					return e.Provenance[i].Ref < e.Provenance[j].Ref
				}
				return e.Provenance[i].Note < e.Provenance[j].Note
			})
			byKind[e.Kind] = append(byKind[e.Kind], e)
		}
	}
	cp.Inventory = nil
	order := []string{"class", "constant", "instance-method", "module", "module-function", "singleton-method"}
	for _, kind := range order {
		es := byKind[kind]
		if len(es) == 0 {
			continue
		}
		sort.Slice(es, func(i, j int) bool { return es[i].ID < es[j].ID })
		cp.Inventory = append(cp.Inventory, metadata.CoreProfileGroup{Kind: kind, Entities: es})
	}
	// Rebuild patchChanged after availability overlays.
	var pc []metadata.PatchChangedAPI
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			if len(e.PatchRefs) > 0 {
				refs := append([]string(nil), e.PatchRefs...)
				sort.Strings(refs)
				pc = append(pc, metadata.PatchChangedAPI{EntityID: e.ID, PatchRefs: refs, Status: e.Status})
			}
		}
	}
	sort.Slice(pc, func(i, j int) bool { return pc[i].EntityID < pc[j].EntityID })
	cp.PatchChanged = pc
	cp.Coverage = metadata.ComputeCoreCoverage(cp.Inventory, len(cp.PatchChanged))
}

func coreEntityIndex(cp *metadata.CoreProfileMetadata) map[string]metadata.CoreProfileEntity {
	out := map[string]metadata.CoreProfileEntity{}
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			out[e.ID] = e
		}
	}
	return out
}

func applyCoreSignaturesValidation(cp *metadata.CoreProfileMetadata, list []SignatureOverlay) error {
	idx := coreEntityIndex(cp)
	for _, s := range list {
		e, ok := idx[s.EntityID]
		if !ok {
			return fmt.Errorf("curated core signature references unknown entity %q", s.EntityID)
		}
		if e.Status != "available" {
			return fmt.Errorf("curated core signature references non-available entity %q", s.EntityID)
		}
		if e.Kind != "instance-method" && e.Kind != "singleton-method" && e.Kind != "module-function" {
			return fmt.Errorf("curated core signature %q must target a method entity", s.EntityID)
		}
	}
	return nil
}

func applyDragonRubiesValidation(p *metadata.Pack, list []SignatureOverlay, ownerKinds map[string]string) error {
	byID := map[string]bool{}
	for _, e := range p.API.Entities {
		byID[e.ID] = true
	}
	for _, s := range list {
		if !byID[s.EntityID] {
			return fmt.Errorf("curated dragonruby signature references unknown API entity %q", s.EntityID)
		}
	}
	owners := map[string]bool{}
	for _, e := range p.API.Entities {
		o, _, _, ok := metadata.SplitMethodID(e.ID)
		if !ok {
			return fmt.Errorf("API entity %q has non-canonical method id", e.ID)
		}
		owners[o] = true
	}
	for o := range ownerKinds {
		if !owners[o] {
			return fmt.Errorf("curated ownerKinds references unknown API owner %q", o)
		}
	}
	return nil
}

type coreOwnerDecl struct {
	name      string
	kind      string
	aliases   []string
	methods   []metadata.CoreProfileEntity
	constants []metadata.CoreProfileEntity
}

func buildCoreLayer(cp *metadata.CoreProfileMetadata, sigs map[string]SignatureOverlay) (string, []metadata.RBSSignatureDeclaration, map[string]string, map[string]string, error) {
	owners := map[string]*coreOwnerDecl{}
	available := map[string]metadata.CoreProfileEntity{}
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			if e.Status != "available" {
				continue
			}
			available[e.ID] = e
			switch e.Kind {
			case "class", "module":
				od := owners[e.ID]
				if od == nil {
					od = &coreOwnerDecl{name: e.ID, kind: e.Kind, aliases: append([]string(nil), e.Aliases...)}
					owners[e.ID] = od
				} else {
					od.aliases = mergeStrings(od.aliases, e.Aliases)
				}
			}
		}
	}
	for _, e := range available {
		switch e.Kind {
		case "constant":
			owner := ""
			if i := strings.LastIndex(e.ID, "::"); i > 0 {
				owner = e.ID[:i]
			}
			if od := owners[owner]; od != nil {
				od.constants = append(od.constants, e)
			} else if strings.Contains(e.ID, "::") {
				return "", nil, nil, nil, fmt.Errorf("core constant %q owner %q is not an available class/module", e.ID, owner)
			}
		case "instance-method", "singleton-method", "module-function":
			owner, _, _, ok := metadata.SplitMethodID(e.ID)
			if !ok {
				return "", nil, nil, nil, fmt.Errorf("core method %q has invalid id", e.ID)
			}
			od := owners[owner]
			if od == nil {
				return "", nil, nil, nil, fmt.Errorf("core method %q owner %q is not an available class/module", e.ID, owner)
			}
			od.methods = append(od.methods, e)
		}
	}
	// Top-level constants without an owner declaration.
	var topConstants []metadata.CoreProfileEntity
	for _, e := range available {
		if e.Kind == "constant" && !strings.Contains(e.ID, "::") {
			topConstants = append(topConstants, e)
		}
	}
	var decls []metadata.RBSSignatureDeclaration
	statusByID := map[string]string{}
	rationaleByID := map[string]string{}
	var b strings.Builder
	b.WriteString("# Zilant-owned RBS core signatures for dragonruby-7.25 (mRuby 3.0.0 + DragonRuby patches).\n")
	b.WriteString("# Filtered/adapted with RBS 4.4.1 as a type reference; only available profile entities.\n")
	// Metadata declaration refs for classes/modules/constants.
	var ownerNames []string
	for name := range owners {
		ownerNames = append(ownerNames, name)
	}
	sort.Strings(ownerNames)
	for _, ownerName := range ownerNames {
		owner := owners[ownerName]
		kindName := "class"
		if owner.kind == "module" {
			kindName = "module"
		}
		b.WriteString(kindName + " " + owner.name + "\n")
		sort.Strings(owner.aliases)
		decls = append(decls, metadata.RBSSignatureDeclaration{ID: owner.name, Kind: owner.kind, Status: "signed", Aliases: append([]string(nil), owner.aliases...)})
		statusByID[owner.name] = "signed"
		sort.Slice(owner.constants, func(i, j int) bool { return owner.constants[i].ID < owner.constants[j].ID })
		for _, c := range owner.constants {
			constName := c.ID[strings.LastIndex(c.ID, "::")+2:]
			b.WriteString("  " + constName + ": untyped\n")
			decls = append(decls, metadata.RBSSignatureDeclaration{ID: c.ID, Kind: "constant", Status: "untyped"})
			statusByID[c.ID] = "untyped"
			rationaleByID[c.ID] = "Conservative untyped constant declaration; no curated type in F14"
		}
		// Constants without nested owner declaration that still have nested IDs whose owner exists elsewhere are handled per owner below.
		sort.Slice(owner.methods, func(i, j int) bool { return owner.methods[i].ID < owner.methods[j].ID })
		for _, m := range owner.methods {
			ov, curated := sigs[m.ID]
			sig := "(?) -> untyped"
			status := "untyped"
			rationale := "Conservative untyped signature generated from static mRuby source inventory; typed curation deferred"
			if curated {
				status = ov.Status
				if ov.Signature != "" {
					sig = ov.Signature
				}
				if ov.Rationale != "" {
					rationale = ov.Rationale
				}
			}
			prefix := "def "
			if m.Kind == "singleton-method" {
				prefix = "def self."
			} else if m.Kind == "module-function" {
				prefix = "def self?."
			}
			b.WriteString("  " + prefix + formatRBSMethodName(methodNameOf(m.ID)) + ": " + sig + "\n")
			aliases := append([]string(nil), m.Aliases...)
			if m.Kind == "module-function" {
				dot := strings.TrimSuffix(m.ID, "#"+methodNameOf(m.ID)) + "." + methodNameOf(m.ID)
				aliases = mergeStrings(aliases, []string{dot})
			}
			sort.Strings(aliases)
			decls = append(decls, metadata.RBSSignatureDeclaration{
				ID: m.ID, Kind: m.Kind, Owner: owner.name, Status: status, Aliases: aliases,
			})
			statusByID[m.ID] = status
			if rationale != "" {
				rationaleByID[m.ID] = rationale
			}
		}
		// Emit aliases after methods for deterministic resolution.
		var aliasLines []string
		for _, m := range owner.methods {
			for _, a := range m.Aliases {
				ao, an, sep, ok := metadata.SplitMethodID(a)
				if !ok || ao != owner.name {
					continue
				}
				if m.Kind == "module-function" {
					dual := owner.name + "." + methodNameOf(m.ID)
					if a == dual || sep != '.' {
						continue
					}
					aliasLines = append(aliasLines, "  alias self."+formatRBSMethodName(an)+" self."+formatRBSMethodName(methodNameOf(m.ID))+"\n")
				} else if m.Kind == "singleton-method" && sep == '.' {
					aliasLines = append(aliasLines, "  alias self."+formatRBSMethodName(an)+" self."+formatRBSMethodName(methodNameOf(m.ID))+"\n")
				} else if m.Kind == "instance-method" && sep == '#' {
					aliasLines = append(aliasLines, "  alias "+formatRBSMethodName(an)+" "+formatRBSMethodName(methodNameOf(m.ID))+"\n")
				}
			}
		}
		sort.Strings(aliasLines)
		for _, line := range aliasLines {
			b.WriteString(line)
		}
		b.WriteString("end\n")
	}
	var nsAliasLines []string
	for _, ownerName := range ownerNames {
		owner := owners[ownerName]
		for _, alias := range owner.aliases {
			decl := "class"
			if owner.kind == "module" {
				decl = "module"
			}
			nsAliasLines = append(nsAliasLines, decl+" "+alias+" = "+owner.name+"\n")
		}
	}
	sort.Strings(nsAliasLines)
	for _, line := range nsAliasLines {
		b.WriteString(line)
	}
	if len(topConstants) > 0 {
		sort.Slice(topConstants, func(i, j int) bool { return topConstants[i].ID < topConstants[j].ID })
		for _, c := range topConstants {
			b.WriteString(c.ID + ": untyped\n")
			decls = append(decls, metadata.RBSSignatureDeclaration{ID: c.ID, Kind: "constant", Status: "untyped"})
			statusByID[c.ID] = "untyped"
			rationaleByID[c.ID] = "Conservative untyped constant declaration; no curated type in F14"
		}
	}
	// Verify every curated signature was consumed.
	for id := range sigs {
		if _, ok := available[id]; !ok {
			return "", nil, nil, nil, fmt.Errorf("curated core signature %q was not emitted", id)
		}
	}
	if len(decls) == 0 {
		return "", nil, nil, nil, fmt.Errorf("core signature layer has no declarations")
	}
	return b.String(), decls, statusByID, rationaleByID, nil
}

func methodNameOf(id string) string {
	_, name, _, ok := metadata.SplitMethodID(id)
	if !ok {
		return id
	}
	return name
}

func formatRBSMethodName(name string) string {
	if name == "" {
		return "``"
	}
	if name == "self" {
		return "`self`"
	}
	simple := true
	for i, r := range name {
		if i == 0 {
			if !(r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')) {
				simple = false
				break
			}
			continue
		}
		if !(r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			simple = false
			break
		}
	}
	if simple {
		return name
	}
	if len(name) > 1 && (name[len(name)-1] == '?' || name[len(name)-1] == '!' || name[len(name)-1] == '=') {
		base := name[:len(name)-1]
		if isASCIISimpleIdent(base) {
			return name
		}
	}
	switch name {
	case "+", "-", "*", "/", "%", "**", "==", "===", "!=", "<", "<=", ">", ">=", "<=>", "=~", "!~", "&", "|", "^", "~", "!", "<<", ">>", "`", "[]", "[]=", "+@", "-@":
		return name
	}
	if strings.ContainsAny(name, "`\r\n") {
		return name
	}
	return "`" + name + "`"
}

func isASCIISimpleIdent(s string) bool {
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

func buildDragonLayer(p *metadata.Pack, ownerKinds map[string]string, sigs map[string]SignatureOverlay) (string, []metadata.RBSSignatureDeclaration, map[string]string, map[string]string, error) {
	type ownerInfo struct {
		name    string
		kind    string
		methods []metadata.APIEntity
	}
	owners := map[string]*ownerInfo{}
	for name, kind := range ownerKinds {
		owners[name] = &ownerInfo{name: name, kind: kind}
	}
	for _, e := range p.API.Entities {
		owner, _, _, ok := metadata.SplitMethodID(e.ID)
		if !ok {
			return "", nil, nil, nil, fmt.Errorf("API entity %q invalid method id", e.ID)
		}
		oi := owners[owner]
		if oi == nil {
			return "", nil, nil, nil, fmt.Errorf("API owner %q missing owner kinds", owner)
		}
		oi.methods = append(oi.methods, e)
	}
	for id := range sigs {
		if _, ok := findAPIEntity(p, id); !ok {
			return "", nil, nil, nil, fmt.Errorf("curated dragonruby signature %q references unknown API entity", id)
		}
	}
	var names []string
	for n := range owners {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("# Zilant-owned conservative RBS signatures for DragonRuby 7.25 API entities.\n")
	b.WriteString("# Generated from reviewed metadata API facts; untyped/deferred methods carry explicit rationale in metadata joins.\n")
	var decls []metadata.RBSSignatureDeclaration
	statusByID := map[string]string{}
	rationaleByID := map[string]string{}
	for _, name := range names {
		oi := owners[name]
		b.WriteString(oi.kind + " " + name + "\n")
		decls = append(decls, metadata.RBSSignatureDeclaration{ID: name, Kind: oi.kind, Status: "signed"})
		statusByID[name] = "signed"
		sort.Slice(oi.methods, func(i, j int) bool { return oi.methods[i].ID < oi.methods[j].ID })
		for _, e := range oi.methods {
			owner, mname, sep, _ := metadata.SplitMethodID(e.ID)
			_ = owner
			kind := "instance-method"
			prefix := "def "
			if sep == '.' {
				kind = "singleton-method"
				prefix = "def self."
			}
			sig := "(?) -> untyped"
			status := "untyped"
			rationale := "OSS structural API entity without reliable contract types/arity; conservative untyped signature"
			if ov, ok := sigs[e.ID]; ok {
				status = ov.Status
				if ov.Signature != "" {
					sig = ov.Signature
				}
				if ov.Rationale != "" {
					rationale = ov.Rationale
				}
			}
			b.WriteString("  " + prefix + formatRBSMethodName(mname) + ": " + sig + "\n")
			decls = append(decls, metadata.RBSSignatureDeclaration{ID: e.ID, Kind: kind, Owner: owner, Status: status})
			statusByID[e.ID] = status
			if rationale != "" {
				rationaleByID[e.ID] = rationale
			}
		}
		b.WriteString("end\n")
	}
	return b.String(), decls, statusByID, rationaleByID, nil
}

func findAPIEntity(p *metadata.Pack, id string) (metadata.APIEntity, bool) {
	for _, e := range p.API.Entities {
		if e.ID == id {
			return e, true
		}
	}
	return metadata.APIEntity{}, false
}

func buildJoins(cp *metadata.CoreProfileMetadata, p *metadata.Pack, ownerKinds map[string]string, coreStatus, coreRationale, dragonStatus, dragonRationale map[string]string, ov *CuratedOverlay, cfg GenerateConfig) (metadata.RBSJoins, error) {
	var owners []metadata.RBSOwnerJoin
	var names []string
	for n := range ownerKinds {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		status := dragonStatus[name]
		if status == "" {
			status = "signed"
		}
		owners = append(owners, metadata.RBSOwnerJoin{
			ID: "owner:" + name, Name: name, Kind: ownerKinds[name],
			SignatureID: name, SignatureLayer: "dragonruby",
			Availability: "available", SignatureStatus: status,
			Provenance: []string{"derived from metadata API owner IDs; internal/rbssigs/overlays/" + cfg.ProfileID + ".json"},
			Reviewer:   ov.Reviewer,
		})
	}
	var rows []metadata.RBSJoinRow
	// Core rows for every available core entity.
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			if e.Status != "available" {
				continue
			}
			status := coreStatus[e.ID]
			if status == "" {
				status = "untyped"
			}
			targetKind := "declaration"
			if e.Kind == "instance-method" || e.Kind == "singleton-method" || e.Kind == "module-function" {
				targetKind = "member"
			}
			rationale := coreRationale[e.ID]
			if rationale == "" && status != "signed" {
				rationale = "Conservative untyped signature; typed curation deferred"
			}
			var prov []string
			for _, ev := range e.Provenance {
				prov = append(prov, ev.Kind+":"+ev.Ref)
			}
			if len(prov) == 0 {
				prov = []string{"core-profile:" + e.ID}
			}
			for _, sig := range ov.CoreSignatures {
				if sig.EntityID == e.ID {
					for _, sp := range sig.Provenance {
						prov = mergeStrings(prov, []string{sp})
					}
				}
			}
			rows = append(rows, metadata.RBSJoinRow{
				ID: "core:" + e.ID, SourceKind: "core-profile", SourceID: e.ID,
				TargetKind: targetKind, TargetLayer: "core", TargetID: e.ID,
				SignatureStatus: status, Availability: "available",
				Rationale: rationale, Provenance: prov, Reviewer: e.Reviewer,
			})
		}
	}
	// API rows for every metadata API entity.
	for _, e := range p.API.Entities {
		owner, _, _, ok := metadata.SplitMethodID(e.ID)
		if !ok {
			return metadata.RBSJoins{}, fmt.Errorf("API entity %q invalid method id", e.ID)
		}
		status := dragonStatus[e.ID]
		if status == "" {
			status = "untyped"
		}
		rationale := dragonRationale[e.ID]
		if rationale == "" && status != "signed" {
			rationale = "OSS structural API entity without reliable contract types/arity; conservative untyped signature"
		}
		prov := append([]string(nil), e.Provenance...)
		if len(prov) == 0 {
			prov = []string{"metadata.api:" + e.ID}
		}
		for _, sig := range ov.DragonRubySignatures {
			if sig.EntityID == e.ID {
				for _, sp := range sig.Provenance {
					prov = mergeStrings(prov, []string{sp})
				}
			}
		}
		_ = owner
		rows = append(rows, metadata.RBSJoinRow{
			ID: "api:" + e.ID, SourceKind: "api-entity", SourceID: e.ID,
			TargetKind: "member", TargetLayer: "dragonruby", TargetID: e.ID,
			SignatureStatus: status, Availability: "available",
			Rationale: rationale, Provenance: prov, Reviewer: ov.Reviewer,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	joins := metadata.RBSJoins{
		Owners: owners, Rows: rows,
		Coverage: metadata.ComputeJoinCoverage(rows),
		Provenance: []string{
			"generated deterministic joins from core profile and metadata API entities",
			"docs/requirements/f14-mruby-core-profile-and-signature-packs.md",
		},
		Reviewer: ov.Reviewer,
	}
	return joins, nil
}

// WriteOutputs writes generated artifacts under repoRoot atomically.
func WriteOutputs(repoRoot string, out *Output) error {
	if out == nil {
		return fmt.Errorf("nil output")
	}
	packDir := filepath.Join(repoRoot, "internal", "rbssigs", "packs", out.ProfileID)
	expected := map[string]bool{}
	for rel, data := range out.PackFiles {
		expected[filepath.ToSlash(rel)] = true
		if err := writeAtomic(filepath.Join(packDir, filepath.FromSlash(rel)), data); err != nil {
			return err
		}
	}
	if err := writeAtomic(filepath.Join(repoRoot, "internal", "metadata", "overlays", "rbs.json"), out.OverlayBytes); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(repoRoot, "docs", "rbs-coverage.json"), out.CoverageBytes); err != nil {
		return err
	}
	// Remove stale generated files under this profile pack directory.
	err := filepath.WalkDir(packDir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(packDir, p)
		if rerr != nil {
			return rerr
		}
		if !expected[filepath.ToSlash(rel)] {
			return os.Remove(p)
		}
		return nil
	})
	return err
}

// CheckOutputs verifies committed generated artifacts match out exactly.
func CheckOutputs(repoRoot string, out *Output) error {
	if out == nil {
		return fmt.Errorf("nil output")
	}
	packDir := filepath.Join(repoRoot, "internal", "rbssigs", "packs", out.ProfileID)
	for rel, want := range out.PackFiles {
		got, err := os.ReadFile(filepath.Join(packDir, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("generated signature pack file is out of date: %s", rel)
		}
	}
	for _, item := range []struct {
		path string
		want []byte
	}{
		{filepath.Join(repoRoot, "internal", "metadata", "overlays", "rbs.json"), out.OverlayBytes},
		{filepath.Join(repoRoot, "docs", "rbs-coverage.json"), out.CoverageBytes},
	} {
		got, err := os.ReadFile(item.path)
		if err != nil {
			return fmt.Errorf("read %s: %w", item.path, err)
		}
		if !bytes.Equal(got, item.want) {
			return fmt.Errorf("generated artifact is out of date: %s", item.path)
		}
	}
	expected := map[string]bool{}
	for rel := range out.PackFiles {
		expected[filepath.ToSlash(rel)] = true
	}
	packsRoot := filepath.Join(repoRoot, "internal", "rbssigs", "packs")
	entries, err := os.ReadDir(packsRoot)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			if name != "README.md" {
				return fmt.Errorf("unexpected file under signature packs root: %s", name)
			}
			continue
		}
		if name == out.ProfileID {
			continue
		}
		if err := validateOtherPackDir(filepath.Join(packsRoot, name), name); err != nil {
			return err
		}
	}
	return filepath.WalkDir(packDir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(packDir, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if !expected[rel] {
			return fmt.Errorf("unexpected file in signature pack %s: %s", packDir, rel)
		}
		return nil
	})
}

func validateOtherPackDir(dir, dirName string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return fmt.Errorf("unknown/orphan signature pack directory %q (no valid manifest.json): %w", dirName, err)
	}
	var sp metadata.RBSSignaturePack
	if err := metadata.DecodeStrict(raw, &sp, false); err != nil {
		return fmt.Errorf("signature pack directory %q invalid manifest: %w", dirName, err)
	}
	if sp.EngineProfileID != dirName {
		return fmt.Errorf("signature pack directory %q manifest profileId mismatch %q", dirName, sp.EngineProfileID)
	}
	if err := metadata.ValidateSignaturePackMetadata(&sp, sp.EngineProfileID, sp.ReleaseVersion); err != nil {
		return fmt.Errorf("signature pack directory %q manifest invalid: %w", dirName, err)
	}
	expected := map[string]bool{"manifest.json": true}
	for _, layer := range sp.Layers {
		for _, fh := range layer.SourceFiles {
			if expected[fh.Path] {
				return fmt.Errorf("signature pack directory %q duplicate source path %q", dirName, fh.Path)
			}
			expected[fh.Path] = true
			b, rerr := os.ReadFile(filepath.Join(dir, filepath.FromSlash(fh.Path)))
			if rerr != nil {
				return fmt.Errorf("signature pack directory %q missing source %q: %w", dirName, fh.Path, rerr)
			}
			sum := sha256.Sum256(b)
			if hex.EncodeToString(sum[:]) != fh.SHA256 {
				return fmt.Errorf("signature pack directory %q source %q hash mismatch", dirName, fh.Path)
			}
			actualLen := len(b)
			_ = actualLen
		}
		if got := metadata.ComputeSignatureLayerContentHash(layer.SourceFiles); got != layer.ContentSHA256 {
			return fmt.Errorf("signature pack directory %q layer %q content hash mismatch", dirName, layer.ID)
		}
	}
	// Verify actual layer bytes hash via manifest hashes and no unmanifested files.
	var actualLayers []metadata.RBSSignatureLayer
	for _, layer := range sp.Layers {
		actualLayers = append(actualLayers, layer)
	}
	if got := metadata.ComputeSignatureCombinedHash(actualLayers); got != sp.CombinedContentSHA256 {
		return fmt.Errorf("signature pack directory %q combined hash mismatch", dirName)
	}
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if !expected[rel] {
			return fmt.Errorf("signature pack directory %q has unmanifested file %q", dirName, rel)
		}
		return nil
	})
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".zilant-rbs-*")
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
	if err := tmp.Chmod(0o644); err != nil {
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

var _ = json.Marshal
var _ = path.Clean
