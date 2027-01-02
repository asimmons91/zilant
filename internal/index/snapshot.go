package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

// ResultMeta tags query results with snapshot identity for stale-result
// rejection by in-memory consumers.
type ResultMeta struct {
	Revision      string        `json:"revision"`
	Generation    uint64        `json:"generation"`
	Partial       bool          `json:"partial,omitempty"`
	ContextStatus ContextStatus `json:"contextStatus"`
}

// SnapshotMetadata exposes root/profile/revision/coverage metadata.
type SnapshotMetadata struct {
	SchemaVersion         int                 `json:"schemaVersion"`
	Root                  string              `json:"root"`
	ScopeKind             workspace.ScopeKind `json:"scopeKind"`
	ContextStatus         ContextStatus       `json:"contextStatus"`
	ProfileID             string              `json:"profileId"`
	ReleaseVersion        string              `json:"releaseVersion"`
	ProfileConfidence     string              `json:"profileConfidence"`
	ExactProfile          bool                `json:"exactProfile"`
	Tier                  string              `json:"tier"`
	TierSource            string              `json:"tierSource"`
	TierStatus            string              `json:"tierStatus,omitempty"`
	VersionSensitive      bool                `json:"versionSensitive,omitempty"`
	WorkspaceRevision     string              `json:"workspaceRevision,omitempty"`
	Fingerprint           string              `json:"fingerprint"`
	Revision              string              `json:"revision"`
	Generation            uint64              `json:"generation"`
	Partial               bool                `json:"partial"`
	FileCount             int                 `json:"fileCount"`
	IndexedFileCount      int                 `json:"indexedFileCount"`
	SyntaxOnlyFileCount   int                 `json:"syntaxOnlyFileCount"`
	NotIndexedFileCount   int                 `json:"notIndexedFileCount"`
	SymbolCount           int                 `json:"symbolCount"`
	DeclarationCount      int                 `json:"declarationCount"`
	ReferenceCount        int                 `json:"referenceCount"`
	RelationCount         int                 `json:"relationCount"`
	RenderTargetCount     int                 `json:"renderTargetCount"`
	BundledSignatureFiles int                 `json:"bundledSignatureFiles,omitempty"`
	ConfigRBSPaths        []string            `json:"configRbsPaths,omitempty"`
	Limits                []LimitStatus       `json:"limits,omitempty"`
}

// CoverageReport is deterministic index coverage across symbol/reference/
// render-target/join/file dimensions.
type CoverageReport struct {
	Root                           string         `json:"root"`
	ContextStatus                  ContextStatus  `json:"contextStatus"`
	ProfileID                      string         `json:"profileId"`
	Partial                        bool           `json:"partial,omitempty"`
	Files                          int            `json:"files"`
	RubyFiles                      int            `json:"rubyFiles"`
	RBSFiles                       int            `json:"rbsFiles"`
	BundledSigFiles                int            `json:"bundledSignatureFiles"`
	FilesByStatus                  map[string]int `json:"filesByStatus"`
	FilesByRole                    map[string]int `json:"filesByRole"`
	Symbols                        int            `json:"symbols"`
	SymbolsByKind                  map[string]int `json:"symbolsByKind"`
	SymbolsByStatus                map[string]int `json:"symbolsByStatus"`
	SymbolsBySource                map[string]int `json:"symbolsBySource"`
	Declarations                   int            `json:"declarations"`
	ReopenedSymbols                int            `json:"reopenedSymbols"`
	MultiLocationSymbols           int            `json:"multiLocationSymbols"`
	Ambiguities                    int            `json:"ambiguities"`
	References                     int            `json:"references"`
	ReferencesByKind               map[string]int `json:"referencesByKind"`
	ReferencesByStatus             map[string]int `json:"referencesByStatus"`
	Relations                      int            `json:"relations"`
	RelationsByKind                map[string]int `json:"relationsByKind"`
	RenderTargets                  int            `json:"renderTargets"`
	RenderTargetDeclarations       int            `json:"renderTargetDeclarations"`
	RenderTargetOccurrences        int            `json:"renderTargetOccurrences"`
	RenderTargetDuplicateLocations int            `json:"renderTargetDuplicateLocations"`
	RenderTargetSkips              int            `json:"renderTargetSkips"`
	LocalBindings                  int            `json:"localBindings"`
	Diagnostics                    int            `json:"diagnostics"`
	Limits                         []LimitStatus  `json:"limits,omitempty"`
}

func (c CoverageReport) clone() CoverageReport {
	cp := c
	cp.FilesByStatus = cloneStringIntMap(c.FilesByStatus)
	cp.FilesByRole = cloneStringIntMap(c.FilesByRole)
	cp.SymbolsByKind = cloneStringIntMap(c.SymbolsByKind)
	cp.SymbolsByStatus = cloneStringIntMap(c.SymbolsByStatus)
	cp.SymbolsBySource = cloneStringIntMap(c.SymbolsBySource)
	cp.ReferencesByKind = cloneStringIntMap(c.ReferencesByKind)
	cp.ReferencesByStatus = cloneStringIntMap(c.ReferencesByStatus)
	cp.RelationsByKind = cloneStringIntMap(c.RelationsByKind)
	cp.Limits = append([]LimitStatus(nil), c.Limits...)
	return cp
}

func cloneStringIntMap(in map[string]int) map[string]int {
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// IndexSnapshot is one immutable per-game-root (or limited single-file/
// fallback) semantic snapshot. Data fields are unexported; query methods return
// defensive copies.
type IndexSnapshot struct {
	schemaVersion       int
	root                string
	scopeKind           workspace.ScopeKind
	contextStatus       ContextStatus
	profileID           string
	releaseVersion      string
	profileConfidence   string
	exactProfile        bool
	versionSensitive    bool
	tier                string
	tierSource          string
	tierStatus          string
	engineStatuses      []string
	workspaceRevision   string
	profileFingerprint  string
	fingerprint         string
	revision            string
	generation          uint64
	partial             bool
	limits              []LimitStatus
	configRBSPaths      []string
	bundledSigFiles     int
	loadGraph           *loadgraph.LoadGraph
	metadataRegistry    *metadata.Registry
	signatures          *rbssigs.ProfileView
	typeEnvironment     *typecheck.Environment
	typeEnvScoped       bool
	rbsAvailability     map[string]string
	bundledAliases      map[string][]string
	visibilityOverrides map[string]map[string]string
	sourceBytes         int
	declObserved        int
	refObserved         int
	relObserved         int
	rtObserved          int
	maxQueryResults     int

	files          []FileSummary
	fileByID       map[string]FileSummary
	symbols        []Symbol
	symbolByID     map[string]Symbol
	aliasToID      map[string]string
	nameToIDs      map[string][]string
	declsByFile    map[string][]Declaration
	symbolsByFile  map[string][]string
	references     []Reference
	refsByTarget   map[string][]Reference
	refsByFile     map[string][]Reference
	relations      []Relation
	relationsBySrc map[string][]Relation
	relationsByDst map[string][]Relation
	ambiguities    []AmbiguityRecord
	ambByID        map[string][]AmbiguityRecord
	ambByFile      map[string][]AmbiguityRecord
	renderTargets  []RenderTargetSymbol
	rtByName       map[string]RenderTargetSymbol
	rtByID         map[string]RenderTargetSymbol
	renderSkips    []RenderTargetSkip
	rtSkipsByFile  map[string][]RenderTargetSkip
	locals         []LocalBinding
	localsByFile   map[string][]LocalBinding
	diagnostics    []diag.Diagnostic
	diagByFile     map[string][]diag.Diagnostic
	coverage       CoverageReport
}

type IndexSet struct {
	workspaceRevision string
	workspaceRoots    []string
	snapshots         []*IndexSnapshot
	byRoot            map[string]*IndexSnapshot
	byPath            []*IndexSnapshot
	revision          string
	generation        uint64
	partial           bool
}

// SchemaVersion returns the snapshot schema version.
func (s *IndexSnapshot) SchemaVersion() int {
	if s == nil {
		return 0
	}
	return s.schemaVersion
}

func (s *IndexSnapshot) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

func (s *IndexSnapshot) ScopeKind() workspace.ScopeKind {
	if s == nil {
		return ""
	}
	return s.scopeKind
}

func (s *IndexSnapshot) ContextStatus() ContextStatus {
	if s == nil {
		return ""
	}
	return s.contextStatus
}

func (s *IndexSnapshot) ProfileID() string {
	if s == nil {
		return ""
	}
	return s.profileID
}

func (s *IndexSnapshot) ReleaseVersion() string {
	if s == nil {
		return ""
	}
	return s.releaseVersion
}

func (s *IndexSnapshot) ProfileConfidence() string {
	if s == nil {
		return ""
	}
	return s.profileConfidence
}

func (s *IndexSnapshot) ExactProfile() bool { return s != nil && s.exactProfile }

func (s *IndexSnapshot) Tier() string {
	if s == nil {
		return ""
	}
	return s.tier
}

func (s *IndexSnapshot) TierSource() string {
	if s == nil {
		return ""
	}
	return s.tierSource
}

func (s *IndexSnapshot) TierStatus() string {
	if s == nil {
		return ""
	}
	return s.tierStatus
}

func (s *IndexSnapshot) VersionSensitive() bool { return s != nil && s.versionSensitive }

// Capabilities reports which read models are available in this snapshot.
type Capabilities struct {
	SchemaVersion     int           `json:"schemaVersion"`
	ContextStatus     ContextStatus `json:"contextStatus"`
	Partial           bool          `json:"partial"`
	FullProject       bool          `json:"fullProject"`
	ImmediateSyntax   bool          `json:"immediateSyntax"`
	Symbols           bool          `json:"symbols"`
	References        bool          `json:"references"`
	RenderTargets     bool          `json:"renderTargets"`
	MetadataJoins     bool          `json:"metadataJoins"`
	RBSSignatureJoins bool          `json:"rbsSignatureJoins"`
	TypeEnvironment   bool          `json:"typeEnvironment"`
	LoadGraph         bool          `json:"loadGraph"`
}

func (s *IndexSnapshot) Capabilities() Capabilities {
	if s == nil {
		return Capabilities{}
	}
	return Capabilities{
		SchemaVersion: s.schemaVersion, ContextStatus: s.contextStatus, Partial: s.partial,
		FullProject: s.contextStatus == ContextFullProject, ImmediateSyntax: s.contextStatus == ContextSyntaxOnly,
		Symbols: true, References: true, RenderTargets: true,
		MetadataJoins:     s.metadataRegistry != nil,
		RBSSignatureJoins: s.signatures != nil,
		TypeEnvironment:   s.typeEnvironment != nil && s.typeEnvScoped,
		LoadGraph:         s.loadGraph != nil,
	}
}

func (s *IndexSnapshot) Fingerprint() string {
	if s == nil {
		return ""
	}
	return s.fingerprint
}

func (s *IndexSnapshot) Revision() string {
	if s == nil {
		return ""
	}
	return s.revision
}

func (s *IndexSnapshot) Generation() uint64 {
	if s == nil {
		return 0
	}
	return s.generation
}

func (s *IndexSnapshot) Partial() bool { return s != nil && s.partial }

func (s *IndexSnapshot) Limits() []LimitStatus {
	if s == nil {
		return nil
	}
	return append([]LimitStatus(nil), s.limits...)
}

func (s *IndexSnapshot) meta() ResultMeta {
	if s == nil {
		return ResultMeta{}
	}
	return ResultMeta{Revision: s.revision, Generation: s.generation, Partial: s.partial, ContextStatus: s.contextStatus}
}

// Meta returns the snapshot revision/generation tag for result correlation.
func (s *IndexSnapshot) Meta() ResultMeta { return s.meta() }

func (s *IndexSnapshot) Metadata() SnapshotMetadata {
	if s == nil {
		return SnapshotMetadata{}
	}
	md := SnapshotMetadata{
		SchemaVersion: s.schemaVersion, Root: s.root, ScopeKind: s.scopeKind,
		ContextStatus: s.contextStatus, ProfileID: s.profileID,
		ReleaseVersion: s.releaseVersion, ProfileConfidence: s.profileConfidence,
		ExactProfile: s.exactProfile, Tier: s.tier, TierSource: s.tierSource,
		TierStatus: s.tierStatus, VersionSensitive: s.versionSensitive,
		WorkspaceRevision: s.workspaceRevision, Fingerprint: s.fingerprint,
		Revision: s.revision, Generation: s.generation, Partial: s.partial,
		FileCount:   len(s.files),
		SymbolCount: len(s.symbols), DeclarationCount: s.coverage.Declarations,
		ReferenceCount: len(s.references), RelationCount: len(s.relations),
		RenderTargetCount:     len(s.renderTargets),
		BundledSignatureFiles: s.bundledSigFiles,
		ConfigRBSPaths:        append([]string(nil), s.configRBSPaths...),
		Limits:                append([]LimitStatus(nil), s.limits...),
	}
	for _, f := range s.files {
		switch f.Status {
		case FileIndexed:
			md.IndexedFileCount++
		case FileSyntaxOnly:
			md.SyntaxOnlyFileCount++
		case FileNotIndexed, FileError, FilePartial, FileCompiled, FileNotApplicable:
			if f.Status == FileNotIndexed {
				md.NotIndexedFileCount++
			}
		}
	}
	return md
}

// EnsureCurrent rejects a result/lookup tagged with a superseded snapshot
// revision/generation.
func (s *IndexSnapshot) EnsureCurrent(revision string, generation uint64) error {
	if s == nil || s.revision != revision || s.generation != generation {
		return ErrStaleResult
	}
	return nil
}

func (s *IndexSnapshot) IsStale(revision string, generation uint64) bool {
	return s == nil || s.revision != revision || s.generation != generation
}

func (s *IndexSet) Revision() string {
	if s == nil {
		return ""
	}
	return s.revision
}

func (s *IndexSet) Generation() uint64 {
	if s == nil {
		return 0
	}
	return s.generation
}

func (s *IndexSet) Partial() bool { return s != nil && s.partial }

func (s *IndexSet) WorkspaceRevision() string {
	if s == nil {
		return ""
	}
	return s.workspaceRevision
}

func (s *IndexSet) WorkspaceRoots() []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s.workspaceRoots...)
}

func (s *IndexSet) Snapshots() []*IndexSnapshot {
	if s == nil {
		return nil
	}
	return append([]*IndexSnapshot(nil), s.snapshots...)
}

func (s *IndexSet) SnapshotCount() int {
	if s == nil {
		return 0
	}
	return len(s.snapshots)
}

func (s *IndexSet) SnapshotForRoot(root string) (*IndexSnapshot, bool) {
	if s == nil {
		return nil, false
	}
	snap, ok := s.byRoot[workspace.CanonicalAbsolute(root)]
	return snap, ok
}

func (s *IndexSet) SnapshotForPath(path string) (*IndexSnapshot, bool) {
	if s == nil {
		return nil, false
	}
	abs := workspace.CanonicalAbsolute(path)
	best := ""
	var bestSnap *IndexSnapshot
	for _, snap := range s.snapshots {
		if snap == nil || snap.root == "" {
			continue
		}
		if workspace.IsWithin(snap.root, abs) && len(snap.root) >= len(best) {
			best = snap.root
			bestSnap = snap
		}
	}
	return bestSnap, bestSnap != nil
}

// SnapshotForFile returns the snapshot owning a canonical FileID.
func (s *IndexSet) SnapshotForFile(id workspace.FileID) (*IndexSnapshot, bool) {
	if s == nil {
		return nil, false
	}
	if snap, ok := s.SnapshotForRoot(id.Scope.Root); ok {
		return snap, true
	}
	if id.Scope.Root != "" {
		return s.SnapshotForPath(workspace.JoinCanonical(id.Scope.Root, id.Path))
	}
	return nil, false
}

// EnsureCurrent rejects results from a superseded set generation/revision.
func (s *IndexSet) EnsureCurrent(revision string, generation uint64) error {
	if s == nil || s.revision != revision || s.generation != generation {
		return ErrStaleResult
	}
	return nil
}

// Coverage returns deterministic coverage reports per snapshot.
func (s *IndexSet) Coverage() []CoverageReport {
	if s == nil {
		return nil
	}
	out := make([]CoverageReport, 0, len(s.snapshots))
	for _, snap := range s.snapshots {
		out = append(out, snap.Coverage())
	}
	return out
}

func (s *IndexSet) Limits() []LimitStatus {
	if s == nil {
		return nil
	}
	var out []LimitStatus
	for _, snap := range s.snapshots {
		out = append(out, snap.limits...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].Phase != out[j].Phase {
			return out[i].Phase < out[j].Phase
		}
		return out[i].Observed > out[j].Observed
	})
	return out
}

func (s *IndexSnapshot) Coverage() CoverageReport {
	if s == nil {
		return CoverageReport{}
	}
	return s.coverage.clone()
}

// snapshotParts carries raw materialized content into finalizeSnapshot; used
// by both fresh builds and syntax-only incremental updates.
type snapshotParts struct {
	ctx                 context.Context
	files               []FileSummary
	symbols             []Symbol
	references          []Reference
	relations           []Relation
	ambiguities         []AmbiguityRecord
	renderTargets       []RenderTargetSymbol
	renderSkips         []RenderTargetSkip
	locals              []LocalBinding
	diagnostics         []diag.Diagnostic
	limits              []LimitStatus
	partial             bool
	contextStatus       ContextStatus
	root                string
	scopeKind           workspace.ScopeKind
	metadata            *metadata.Registry
	signatures          *rbssigs.ProfileView
	typeEnv             *typecheck.Environment
	loadGraph           *loadgraph.LoadGraph
	profileID           string
	releaseVersion      string
	confidence          string
	exact               bool
	versionSensitive    bool
	tier                string
	tierSource          string
	tierStatus          string
	engineStatuses      []string
	workspaceRevision   string
	configRBSPaths      []string
	bundledSigFiles     int
	maxQueryResults     int
	rbsAvailability     map[string]string
	bundledAliases      map[string][]string
	visibilityOverrides map[string]map[string]string
	sourceBytes         int
	declObserved        int
	refObserved         int
	relObserved         int
	rtObserved          int
	generation          uint64
}

func typeEnvExpectedSnapshotFile(f FileSummary) bool {
	if f.Role != workspace.RoleRBS && f.Language != workspace.LangRBS && f.Language != workspace.LangRuby {
		return false
	}
	if f.Status == FileNotApplicable && f.ParseStatus == "not-configured-rbs" {
		return false
	}
	return true
}

func typeEnvMatchesSnapshot(env *typecheck.Environment, files []FileSummary) bool {
	if env == nil {
		return false
	}
	matchedFiles := map[string]bool{}
	cov := env.Coverage()
	for _, src := range cov.Sources {
		if src.Layer == "core" || src.Layer == "dragonruby" || src.Role == "profile-signature" {
			continue
		}
		p := strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(src.Path), "./"), "\\", "/")
		if p == "" {
			continue
		}
		matchedKey := ""
		for i := range files {
			f := files[i]
			for _, fp := range []string{f.Path, f.RawPath, f.ID.Path} {
				fp = strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(fp), "./"), "\\", "/")
				if fp == "" {
					continue
				}
				if p != fp && !strings.HasSuffix(p, "/"+fp) {
					continue
				}
				if src.SHA256 != "" && f.SourceSHA256 != "" && src.SHA256 != f.SourceSHA256 {
					continue
				}
				matchedKey = f.ID.String()
				break
			}
			if matchedKey != "" {
				break
			}
		}
		if matchedKey == "" {
			return false
		}
		matchedFiles[matchedKey] = true
	}
	// Every snapshot source file in scope must also be represented by the
	// environment; a subset environment from another root is not compatible.
	for i := range files {
		f := files[i]
		if !typeEnvExpectedSnapshotFile(f) {
			continue
		}
		if !matchedFiles[f.ID.String()] {
			return false
		}
	}
	return true
}

func finalizeSnapshot(parts snapshotParts) (*IndexSnapshot, error) {
	ctx := parts.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := &IndexSnapshot{
		schemaVersion: SchemaVersion,
		root:          parts.root, scopeKind: parts.scopeKind, contextStatus: parts.contextStatus,
		profileID: parts.profileID, releaseVersion: parts.releaseVersion,
		profileConfidence: parts.confidence, exactProfile: parts.exact,
		versionSensitive: parts.versionSensitive,
		tier:             parts.tier, tierSource: parts.tierSource, tierStatus: parts.tierStatus,
		engineStatuses:    append([]string(nil), parts.engineStatuses...),
		workspaceRevision: parts.workspaceRevision,
		generation:        parts.generation, partial: parts.partial,
		limits:              append([]LimitStatus(nil), parts.limits...),
		configRBSPaths:      append([]string(nil), parts.configRBSPaths...),
		bundledSigFiles:     parts.bundledSigFiles,
		maxQueryResults:     parts.maxQueryResults,
		sourceBytes:         parts.sourceBytes,
		declObserved:        parts.declObserved,
		refObserved:         parts.refObserved,
		relObserved:         parts.relObserved,
		rtObserved:          parts.rtObserved,
		visibilityOverrides: cloneVisibilityOverrides(parts.visibilityOverrides),
		loadGraph:           parts.loadGraph, metadataRegistry: parts.metadata,
		signatures: parts.signatures, typeEnvironment: parts.typeEnv,
		files:         cloneFileSummarySlice(parts.files),
		symbols:       append([]Symbol(nil), parts.symbols...),
		references:    append([]Reference(nil), parts.references...),
		relations:     append([]Relation(nil), parts.relations...),
		ambiguities:   append([]AmbiguityRecord(nil), parts.ambiguities...),
		renderTargets: append([]RenderTargetSymbol(nil), parts.renderTargets...),
		renderSkips:   append([]RenderTargetSkip(nil), parts.renderSkips...),
		locals:        append([]LocalBinding(nil), parts.locals...),
		diagnostics:   append([]diag.Diagnostic(nil), parts.diagnostics...),
	}
	if err := s.sortAndDedupe(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.typeEnvScoped = typeEnvMatchesSnapshot(parts.typeEnv, s.files)
	s.rbsAvailability = signatureAvailability(parts.signatures)
	for k, v := range parts.rbsAvailability {
		if v != "" {
			s.rbsAvailability[k] = v
		}
	}
	if parts.bundledAliases != nil {
		s.bundledAliases = make(map[string][]string, len(parts.bundledAliases))
		for k, v := range parts.bundledAliases {
			s.bundledAliases[k] = append([]string(nil), v...)
		}
	}
	if err := s.rebuildIndexes(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cov, err := s.computeCoverage(ctx)
	if err != nil {
		return nil, err
	}
	s.coverage = cov
	fp, err := s.computeFingerprint(ctx)
	if err != nil {
		return nil, err
	}
	s.fingerprint = fp
	s.revision = "idx1:" + s.fingerprint
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *IndexSnapshot) sortAndDedupe(ctx context.Context) error {
	sort.SliceStable(s.files, func(i, j int) bool { return s.files[i].ID.String() < s.files[j].ID.String() })
	sort.SliceStable(s.symbols, func(i, j int) bool { return s.symbols[i].ID < s.symbols[j].ID })
	for i := range s.symbols {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		s.symbols[i] = s.symbols[i].clone()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sort.SliceStable(s.references, func(i, j int) bool {
		return locationLess(s.references[i].Location, s.references[j].Location) ||
			(sameLocation(s.references[i].Location, s.references[j].Location) &&
				(s.references[i].Kind < s.references[j].Kind ||
					(s.references[i].Kind == s.references[j].Kind && s.references[i].ID < s.references[j].ID)))
	})
	if len(s.references) > 1 {
		uniq := s.references[:0]
		seen := map[string]bool{}
		for _, r := range s.references {
			key := r.ID
			if key == "" {
				key = fmt.Sprintf("%s|%d-%d|%s|%s", r.Location.FileID.String(), r.Location.Span.Start, r.Location.Span.End, r.Kind, r.Name)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			uniq = append(uniq, r)
		}
		s.references = uniq
	}
	sort.SliceStable(s.relations, func(i, j int) bool {
		if s.relations[i].SourceID != s.relations[j].SourceID {
			return s.relations[i].SourceID < s.relations[j].SourceID
		}
		if s.relations[i].Kind != s.relations[j].Kind {
			return s.relations[i].Kind < s.relations[j].Kind
		}
		if s.relations[i].TargetName != s.relations[j].TargetName {
			return s.relations[i].TargetName < s.relations[j].TargetName
		}
		if s.relations[i].TargetID != s.relations[j].TargetID {
			return s.relations[i].TargetID < s.relations[j].TargetID
		}
		if !sameLocation(s.relations[i].Location, s.relations[j].Location) {
			return locationLess(s.relations[i].Location, s.relations[j].Location)
		}
		if s.relations[i].Source != s.relations[j].Source {
			return s.relations[i].Source < s.relations[j].Source
		}
		return s.relations[i].ID < s.relations[j].ID
	})
	if len(s.relations) > 1 {
		uniq := s.relations[:0]
		seen := map[string]bool{}
		for _, rel := range s.relations {
			key := rel.ID
			if key == "" {
				key = fmt.Sprintf("%s|%s|%s|%s|%d-%d|%s", rel.SourceID, rel.Kind, rel.TargetName, rel.Location.FileID.String(), rel.Location.Span.Start, rel.Location.Span.End, rel.Source)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			rel = rel.clone()
			uniq = append(uniq, rel)
		}
		s.relations = uniq
	} else {
		for i := range s.relations {
			s.relations[i] = s.relations[i].clone()
		}
	}
	sort.SliceStable(s.ambiguities, func(i, j int) bool {
		if s.ambiguities[i].Location.FileID.String() != s.ambiguities[j].Location.FileID.String() {
			return s.ambiguities[i].Location.FileID.String() < s.ambiguities[j].Location.FileID.String()
		}
		if s.ambiguities[i].Location.Span.Start != s.ambiguities[j].Location.Span.Start {
			return s.ambiguities[i].Location.Span.Start < s.ambiguities[j].Location.Span.Start
		}
		if s.ambiguities[i].Kind != s.ambiguities[j].Kind {
			return s.ambiguities[i].Kind < s.ambiguities[j].Kind
		}
		return s.ambiguities[i].Reason < s.ambiguities[j].Reason
	})
	sort.SliceStable(s.renderTargets, func(i, j int) bool { return s.renderTargets[i].Name < s.renderTargets[j].Name })
	for i := range s.renderTargets {
		s.renderTargets[i] = normalizeRenderTarget(s.renderTargets[i])
	}
	sort.SliceStable(s.renderSkips, func(i, j int) bool {
		if !sameLocation(s.renderSkips[i].Location, s.renderSkips[j].Location) {
			return locationLess(s.renderSkips[i].Location, s.renderSkips[j].Location)
		}
		if s.renderSkips[i].Kind != s.renderSkips[j].Kind {
			return s.renderSkips[i].Kind < s.renderSkips[j].Kind
		}
		return s.renderSkips[i].Reason < s.renderSkips[j].Reason
	})
	sort.SliceStable(s.locals, func(i, j int) bool {
		if s.locals[i].Location.FileID.String() != s.locals[j].Location.FileID.String() {
			return s.locals[i].Location.FileID.String() < s.locals[j].Location.FileID.String()
		}
		if s.locals[i].Location.Span.Start != s.locals[j].Location.Span.Start {
			return s.locals[i].Location.Span.Start < s.locals[j].Location.Span.Start
		}
		return s.locals[i].Name < s.locals[j].Name
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	s.diagnostics = diag.Normalize(append([]diag.Diagnostic(nil), s.diagnostics...))
	return nil
}

func normalizeRenderTarget(rt RenderTargetSymbol) RenderTargetSymbol {
	cp := rt.clone()
	sortOcc := func(in []RenderTargetOccurrence) []RenderTargetOccurrence {
		out := append([]RenderTargetOccurrence(nil), in...)
		sort.SliceStable(out, func(i, j int) bool {
			if !sameLocation(out[i].Location, out[j].Location) {
				return locationLess(out[i].Location, out[j].Location)
			}
			if out[i].Kind != out[j].Kind {
				return out[i].Kind < out[j].Kind
			}
			return out[i].ID < out[j].ID
		})
		dedup := out[:0]
		seen := map[string]bool{}
		for _, occ := range out {
			key := occ.ID
			if key == "" {
				key = fmt.Sprintf("%s|%s|%d-%d|%s", occ.Symbol, occ.Location.FileID.String(), occ.Location.Span.Start, occ.Location.Span.End, occ.Kind)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			dedup = append(dedup, occ.clone())
		}
		return dedup
	}
	cp.Declarations = sortOcc(cp.Declarations)
	cp.Occurrences = sortOcc(cp.Occurrences)
	cp.Locations = sortOcc(cp.Locations)
	if cp.Status == "" {
		cp.Status = StatusDefinitive
	}
	return cp
}

func locationLess(a, b Location) bool {
	if a.FileID.String() != b.FileID.String() {
		return a.FileID.String() < b.FileID.String()
	}
	if a.Span.Start != b.Span.Start {
		return a.Span.Start < b.Span.Start
	}
	if a.Span.End != b.Span.End {
		return a.Span.End < b.Span.End
	}
	return a.Path < b.Path
}

func sameLocation(a, b Location) bool {
	return a.FileID == b.FileID && a.Span == b.Span && a.Path == b.Path
}

func (s *IndexSnapshot) rebuildIndexes(ctx context.Context) error {
	s.fileByID = make(map[string]FileSummary, len(s.files))
	for _, f := range s.files {
		key := f.ID.String()
		if _, dup := s.fileByID[key]; dup {
			return fmt.Errorf("index: duplicate file summary %s", key)
		}
		s.fileByID[key] = f.clone()
	}
	s.symbolByID = make(map[string]Symbol, len(s.symbols))
	s.aliasToID = map[string]string{}
	s.nameToIDs = map[string][]string{}
	s.declsByFile = map[string][]Declaration{}
	s.symbolsByFile = map[string][]string{}
	for i, sym := range s.symbols {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if ValidateSymbolID(sym.ID) != nil {
			return fmt.Errorf("index: invalid canonical symbol id %q", sym.ID)
		}
		if _, dup := s.symbolByID[sym.ID]; dup {
			return fmt.Errorf("index: duplicate symbol id %q", sym.ID)
		}
		cp := sym.clone()
		s.symbolByID[sym.ID] = cp
		if cp.Kind != SymbolMixin {
			if cp.Name != "" {
				s.nameToIDs[cp.Name] = append(s.nameToIDs[cp.Name], cp.ID)
			}
			if cp.QualifiedName != "" && cp.QualifiedName != cp.Name {
				s.nameToIDs[cp.QualifiedName] = append(s.nameToIDs[cp.QualifiedName], cp.ID)
			}
		}
		s.aliasToID[cp.ID] = cp.ID
		for _, alias := range cp.Aliases {
			if alias != "" {
				if _, exists := s.aliasToID[alias]; !exists {
					s.aliasToID[alias] = cp.ID
				}
			}
		}
		fileIDs := map[string]bool{}
		for _, d := range cp.Declarations {
			key := d.Location.FileID.String()
			s.declsByFile[key] = append(s.declsByFile[key], d.clone())
			fileIDs[key] = true
		}
		for key := range fileIDs {
			s.symbolsByFile[key] = append(s.symbolsByFile[key], cp.ID)
		}
	}
	for k := range s.nameToIDs {
		sort.Strings(s.nameToIDs[k])
	}
	for k := range s.symbolsByFile {
		sort.Strings(s.symbolsByFile[k])
	}
	for k := range s.declsByFile {
		sort.SliceStable(s.declsByFile[k], func(i, j int) bool {
			return locationLess(s.declsByFile[k][i].Location, s.declsByFile[k][j].Location)
		})
	}
	s.refsByTarget = map[string][]Reference{}
	s.refsByFile = map[string][]Reference{}
	for i, ref := range s.references {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		cp := ref.clone()
		if cp.TargetID != "" {
			s.refsByTarget[cp.TargetID] = append(s.refsByTarget[cp.TargetID], cp)
		}
		key := cp.Location.FileID.String()
		s.refsByFile[key] = append(s.refsByFile[key], cp)
	}
	for k := range s.refsByTarget {
		sort.SliceStable(s.refsByTarget[k], func(i, j int) bool {
			return locationLess(s.refsByTarget[k][i].Location, s.refsByTarget[k][j].Location)
		})
	}
	for k := range s.refsByFile {
		sort.SliceStable(s.refsByFile[k], func(i, j int) bool {
			return locationLess(s.refsByFile[k][i].Location, s.refsByFile[k][j].Location)
		})
	}
	s.relationsBySrc = map[string][]Relation{}
	s.relationsByDst = map[string][]Relation{}
	for _, rel := range s.relations {
		cp := rel.clone()
		s.relationsBySrc[cp.SourceID] = append(s.relationsBySrc[cp.SourceID], cp)
		if cp.TargetID != "" {
			s.relationsByDst[cp.TargetID] = append(s.relationsByDst[cp.TargetID], cp)
		}
	}
	s.ambByID = map[string][]AmbiguityRecord{}
	s.ambByFile = map[string][]AmbiguityRecord{}
	for _, amb := range s.ambiguities {
		cp := amb.clone()
		if cp.ID != "" {
			s.ambByID[cp.ID] = append(s.ambByID[cp.ID], cp)
		}
		key := cp.Location.FileID.String()
		s.ambByFile[key] = append(s.ambByFile[key], cp)
	}
	s.rtByName = map[string]RenderTargetSymbol{}
	s.rtByID = map[string]RenderTargetSymbol{}
	for _, rt := range s.renderTargets {
		cp := rt.clone()
		s.rtByName[cp.Name] = cp
		s.rtByID[cp.ID] = cp
	}
	s.rtSkipsByFile = map[string][]RenderTargetSkip{}
	for _, skip := range s.renderSkips {
		key := skip.Location.FileID.String()
		s.rtSkipsByFile[key] = append(s.rtSkipsByFile[key], skip.clone())
	}
	s.localsByFile = map[string][]LocalBinding{}
	for _, lb := range s.locals {
		key := lb.Location.FileID.String()
		s.localsByFile[key] = append(s.localsByFile[key], lb)
	}
	diagKeys := map[string]string{}
	for _, f := range s.files {
		for _, k := range []string{f.ID.String(), f.Path, f.RawPath} {
			if k != "" {
				diagKeys[k] = f.ID.String()
			}
		}
	}
	s.diagByFile = map[string][]diag.Diagnostic{}
	for _, d := range s.diagnostics {
		key := diagKeys[d.Path]
		if key == "" {
			key = d.Path
		}
		s.diagByFile[key] = append(s.diagByFile[key], d)
	}
	return nil
}

func (s *IndexSnapshot) computeCoverage(ctx context.Context) (CoverageReport, error) {
	cov := CoverageReport{
		Root: s.root, ContextStatus: s.contextStatus, ProfileID: s.profileID,
		Partial: s.partial, Files: len(s.files), Symbols: len(s.symbols),
		References: len(s.references), Relations: len(s.relations),
		Ambiguities: len(s.ambiguities), RenderTargets: len(s.renderTargets),
		RenderTargetSkips: len(s.renderSkips), LocalBindings: len(s.locals),
		Diagnostics: len(s.diagnostics), BundledSigFiles: s.bundledSigFiles,
		Limits: append([]LimitStatus(nil), s.limits...),
	}
	cov.FilesByStatus = map[string]int{}
	for _, st := range []FileStatus{FileIndexed, FileSyntaxOnly, FileNotIndexed, FileCompiled, FileNotApplicable, FilePartial, FileError} {
		cov.FilesByStatus[string(st)] = 0
	}
	cov.FilesByRole = map[string]int{}
	for _, f := range s.files {
		if f.Language == workspace.LangRuby {
			cov.RubyFiles++
		}
		if f.Language == workspace.LangRBS || f.Role == workspace.RoleRBS {
			cov.RBSFiles++
		}
		cov.FilesByStatus[string(f.Status)]++
		cov.FilesByRole[string(f.Role)]++
	}
	cov.SymbolsByKind = map[string]int{}
	for _, k := range []SymbolKind{SymbolClass, SymbolModule, SymbolInterface, SymbolTypeAlias, SymbolConstant, SymbolGlobal, SymbolInstanceMethod, SymbolSingletonMethod, SymbolModuleFunction, SymbolAttribute, SymbolAlias, SymbolMixin, SymbolField} {
		cov.SymbolsByKind[string(k)] = 0
	}
	cov.SymbolsByStatus = map[string]int{}
	for _, st := range []SymbolStatus{StatusDefinitive, StatusAmbiguous, StatusDynamic, StatusUnknown, StatusPartial, StatusUnavailable, StatusAbsent, StatusUncertain, StatusNotIndexed, StatusFallbackGlobal, StatusConditional, StatusUnreachable} {
		cov.SymbolsByStatus[string(st)] = 0
	}
	cov.SymbolsBySource = map[string]int{}
	for _, src := range []SourceKind{SourceRuby, SourceInlineRBS, SourceProjectRBS, SourceProfileSignature, SourceFallback} {
		cov.SymbolsBySource[string(src)] = 0
	}
	for i, sym := range s.symbols {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return CoverageReport{}, err
			}
		}
		cov.SymbolsByKind[string(sym.Kind)]++
		cov.SymbolsByStatus[string(sym.Status)]++
		cov.Declarations += len(sym.Declarations)
		if sym.Reopened {
			cov.ReopenedSymbols++
		}
		locSet := map[string]bool{}
		for _, d := range sym.Declarations {
			locSet[d.Location.FileID.String()+"|"+fmt.Sprintf("%d-%d", d.Location.Span.Start, d.Location.Span.End)] = true
		}
		if len(locSet) > 1 {
			cov.MultiLocationSymbols++
		}
		seenSrc := map[SourceKind]bool{}
		for _, d := range sym.Declarations {
			if !seenSrc[d.Source] {
				seenSrc[d.Source] = true
				cov.SymbolsBySource[string(d.Source)]++
			}
		}
	}
	cov.ReferencesByKind = map[string]int{}
	for _, k := range []ReferenceKind{ReferenceConstant, ReferenceMethodCall, ReferenceType, ReferenceMixin, ReferenceAlias, ReferenceRequire} {
		cov.ReferencesByKind[string(k)] = 0
	}
	cov.ReferencesByStatus = map[string]int{}
	for _, st := range []ReferenceStatus{RefResolved, RefFallbackGlobal, RefUnknown, RefAmbiguous, RefDynamic, RefNotIndexed} {
		cov.ReferencesByStatus[string(st)] = 0
	}
	for _, ref := range s.references {
		cov.ReferencesByKind[string(ref.Kind)]++
		cov.ReferencesByStatus[string(ref.Status)]++
	}
	cov.RelationsByKind = map[string]int{}
	for _, k := range []RelationKind{RelationSuperclass, RelationInclude, RelationExtend, RelationPrepend, RelationAlias} {
		cov.RelationsByKind[string(k)] = 0
	}
	for _, rel := range s.relations {
		cov.RelationsByKind[string(rel.Kind)]++
	}
	for _, rt := range s.renderTargets {
		cov.RenderTargetDeclarations += len(rt.Declarations)
		cov.RenderTargetOccurrences += len(rt.Occurrences)
		locSet := map[string]bool{}
		for _, occ := range rt.Locations {
			locSet[occ.Location.FileID.String()+"|"+fmt.Sprintf("%d-%d", occ.Location.Span.Start, occ.Location.Span.End)] = true
		}
		if len(locSet) > 1 {
			cov.RenderTargetDuplicateLocations++
		}
	}
	if err := ctx.Err(); err != nil {
		return CoverageReport{}, err
	}
	return cov, nil
}

func (s *IndexSnapshot) computeFingerprint(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	h := sha256.New()
	w := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(p))
			h.Write([]byte{0})
		}
	}
	w("schema", fmt.Sprintf("%d", s.schemaVersion))
	w("root", s.root, string(s.scopeKind), string(s.contextStatus))
	w("profile", s.profileID, s.releaseVersion, s.profileConfidence, fmt.Sprintf("%t/%t", s.exactProfile, s.versionSensitive), s.tier, s.tierSource, s.tierStatus, strings.Join(s.engineStatuses, ","))
	for _, p := range s.configRBSPaths {
		w("rbspath", p)
	}
	for _, f := range s.files {
		w("file", f.ID.String(), string(f.Role), string(f.Language), f.Path, f.RawPath,
			string(f.Status), f.ParseStatus, f.SourceSHA256, fmt.Sprintf("%d", f.SourceBytes),
			fmt.Sprintf("%d/%d/%d/%d/%d/%t/%t", f.SymbolCount, f.DeclarationCount, f.ReferenceCount, f.RenderTargetCount, len(f.Diagnostics), f.BootReachable, f.ConditionalCandidate),
			string(f.Reachability), strings.Join(f.ExplicitTestRoots, ","))
		for _, d := range f.Diagnostics {
			w("filediag", d.Path, string(d.Provider), d.Code, string(d.Severity), d.Message,
				fmt.Sprintf("%d:%d-%d:%d", d.Range.Start.Line, d.Range.Start.Column, d.Range.End.Line, d.Range.End.Column))
		}
	}
	for i, sym := range s.symbols {
		if i%64 == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		w("symbol", sym.ID, string(sym.Kind), string(sym.Status), sym.Confidence, sym.Owner, sym.Name, sym.QualifiedName,
			sym.Superclass, sym.AliasTarget, fmt.Sprintf("%t/%t", sym.Reopened, sym.Conflicting),
			strings.Join(sym.Aliases, ","), strings.Join(sym.TypeParams, ","), strings.Join(sym.Includes, ","), strings.Join(sym.Extends, ","), strings.Join(sym.Prepends, ","),
			strings.Join(sym.Provenance, ";"))
		for _, d := range sym.Declarations {
			w("decl", d.ID, d.SymbolID, string(d.Kind), d.RawKind, string(d.Source), d.Layer, d.Owner, d.Name,
				d.Visibility, d.OriginalVisibility, d.Superclass, d.AliasTarget, d.AttributeKind, fmt.Sprintf("%t", d.Conditional),
				strings.Join(d.TypeParams, ","),
				d.Location.FileID.String(), d.Location.Path, fmt.Sprintf("%d-%d", d.Location.Span.Start, d.Location.Span.End),
				strings.Join(d.Provenance, ";"))
			if d.Signature != nil {
				w("sig", d.Signature.MethodKind, fmt.Sprintf("%d", d.Signature.ParamCount), strings.Join(d.Signature.ParamNames, ","),
					d.Signature.ReturnType, fmt.Sprintf("%t/%t", d.Signature.Untyped, d.Signature.Overloaded))
			}
		}
	}
	for _, ref := range s.references {
		w("ref", ref.ID, string(ref.Kind), string(ref.Status), ref.Name, ref.Receiver, ref.TargetID,
			ref.TargetFile.String(), fmt.Sprintf("%t", ref.HasTargetFile), ref.EnclosingSymbol,
			ref.Location.FileID.String(), fmt.Sprintf("%d-%d", ref.Location.Span.Start, ref.Location.Span.End))
	}
	for _, rel := range s.relations {
		w("rel", rel.ID, string(rel.Kind), rel.SourceID, rel.TargetID, rel.TargetName, string(rel.Status), string(rel.Source),
			strings.Join(rel.Provenance, ";"),
			rel.Location.FileID.String(), fmt.Sprintf("%d-%d", rel.Location.Span.Start, rel.Location.Span.End))
	}
	for _, amb := range s.ambiguities {
		w("amb", amb.ID, amb.Owner, amb.Name, amb.Kind, string(amb.Status), amb.Reason, string(amb.Source),
			strings.Join(amb.Provenance, ";"),
			amb.Location.FileID.String(), fmt.Sprintf("%d-%d", amb.Location.Span.Start, amb.Location.Span.End))
	}
	for _, rt := range s.renderTargets {
		w("rt", rt.ID, rt.Name, string(rt.Status), strings.Join(rt.Provenance, ";"))
		for _, occ := range rt.Locations {
			w("rtocc", occ.ID, string(occ.Kind), occ.ReceiverForm, string(occ.Source), strings.Join(occ.Provenance, ";"),
				occ.Location.FileID.String(), fmt.Sprintf("%d-%d", occ.Location.Span.Start, occ.Location.Span.End))
		}
	}
	for _, skip := range s.renderSkips {
		w("rtskip", string(skip.Kind), skip.Reason, string(skip.Source), skip.ReceiverForm, skip.Location.FileID.String(),
			fmt.Sprintf("%d-%d", skip.Location.Span.Start, skip.Location.Span.End))
	}
	for _, lb := range s.locals {
		w("local", lb.Name, lb.Kind, string(lb.Source), lb.ScopeID, lb.Location.FileID.String(),
			fmt.Sprintf("%d-%d", lb.ScopeSpan.Start, lb.ScopeSpan.End),
			fmt.Sprintf("%d-%d", lb.Location.Span.Start, lb.Location.Span.End))
	}
	for _, d := range s.diagnostics {
		w("diag", d.Path, string(d.Provider), d.Code, string(d.Severity), d.Message,
			fmt.Sprintf("%d:%d-%d:%d", d.Range.Start.Line, d.Range.Start.Column, d.Range.End.Line, d.Range.End.Column))
	}
	for _, lim := range s.limits {
		w("limit", lim.Kind, lim.Phase, fmt.Sprintf("%d/%d", lim.Limit, lim.Observed))
	}
	w("bundled", fmt.Sprintf("%d/%d", s.bundledSigFiles, s.maxQueryResults))
	w("bytes", fmt.Sprintf("%d", s.sourceBytes))
	w("observed", fmt.Sprintf("%d/%d/%d/%d", s.declObserved, s.refObserved, s.relObserved, s.rtObserved))
	if len(s.visibilityOverrides) > 0 {
		fkeys := make([]string, 0, len(s.visibilityOverrides))
		for k := range s.visibilityOverrides {
			fkeys = append(fkeys, k)
		}
		sort.Strings(fkeys)
		for _, fk := range fkeys {
			w("visfile", fk)
			ids := make([]string, 0, len(s.visibilityOverrides[fk]))
			for id := range s.visibilityOverrides[fk] {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				w("vis", id, s.visibilityOverrides[fk][id])
			}
		}
	}
	if len(s.rbsAvailability) > 0 {
		keys := make([]string, 0, len(s.rbsAvailability))
		for k := range s.rbsAvailability {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			w("avail", k, s.rbsAvailability[k])
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func combineSetRevision(snaps []*IndexSnapshot, workspaceRoots []string) string {
	h := sha256.New()
	w := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(p))
			h.Write([]byte{0})
		}
	}
	for _, r := range workspaceRoots {
		w("wsroot", r)
	}
	for _, snap := range snaps {
		w("snap", snap.root, snap.revision)
	}
	return "idxset1:" + hex.EncodeToString(h.Sum(nil))
}

func cloneSnapshotForGeneration(s *IndexSnapshot, generation uint64) *IndexSnapshot {
	if s == nil {
		return nil
	}
	cp := *s
	cp.generation = generation
	return &cp
}

func refreshSnapshotForReuse(ctx context.Context, old *IndexSnapshot, generation uint64, workspaceRevision string) (*IndexSnapshot, error) {
	if old == nil {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cp := *old
	cp.generation = generation
	if workspaceRevision != "" {
		// Workspace revision is provenance metadata only; the content
		// fingerprint/revision stays stable when only workspace snapshot
		// metadata/mtimes change without indexed content changes.
		cp.workspaceRevision = workspaceRevision
	}
	return &cp, nil
}

func cloneFileSummarySlice(in []FileSummary) []FileSummary {
	out := make([]FileSummary, len(in))
	for i, f := range in {
		out[i] = f.clone()
	}
	return out
}

func cloneSymbols(in []Symbol) []Symbol {
	out := make([]Symbol, len(in))
	for i, s := range in {
		out[i] = s.clone()
	}
	return out
}

func cloneReferences(in []Reference) []Reference {
	out := make([]Reference, len(in))
	for i, r := range in {
		out[i] = r.clone()
	}
	return out
}

func cloneRelations(in []Relation) []Relation {
	out := make([]Relation, len(in))
	for i, r := range in {
		out[i] = r.clone()
	}
	return out
}

func cloneAmbiguities(in []AmbiguityRecord) []AmbiguityRecord {
	out := make([]AmbiguityRecord, len(in))
	for i, a := range in {
		out[i] = a.clone()
	}
	return out
}

func cloneRenderTargets(in []RenderTargetSymbol) []RenderTargetSymbol {
	out := make([]RenderTargetSymbol, len(in))
	for i, r := range in {
		out[i] = r.clone()
	}
	return out
}

func cloneRenderSkips(in []RenderTargetSkip) []RenderTargetSkip {
	out := make([]RenderTargetSkip, len(in))
	for i, s := range in {
		out[i] = s.clone()
	}
	return out
}

func cloneDiagnostics(in []diag.Diagnostic) []diag.Diagnostic {
	return append([]diag.Diagnostic(nil), in...)
}

// helper for tests/goldens to map a span start/end compactly.
func spanKey(sp syntax.Span) string {
	return fmt.Sprintf("%d-%d", sp.Start, sp.End)
}
