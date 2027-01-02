package index

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/workspace"
)

// Manager owns the current immutable IndexSet and atomically swaps it on
// in-memory updates. It never writes files or maintains a persistent cache.
type Manager struct {
	opts               Options
	updateMu           sync.Mutex
	mu                 sync.RWMutex
	set                *IndexSet
	pendingSyntaxRoots map[string]bool
	optionsDirty       bool
}

func NewManager(opts Options) *Manager {
	return &Manager{opts: opts.normalized(), pendingSyntaxRoots: map[string]bool{}}
}

// SetOptions replaces Manager options (e.g. resolved profile/config changes).
// The current snapshot remains readable until the next Build/Update/Refresh,
// which rebuilds affected roots atomically.
func (m *Manager) SetOptions(opts Options) {
	if m == nil {
		return
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	m.opts = opts.normalized()
	m.mu.Lock()
	m.optionsDirty = true
	m.mu.Unlock()
}

func (m *Manager) Current() *IndexSet {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.set
}

func (m *Manager) IsCurrent(revision string, generation uint64) bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.set != nil && m.set.revision == revision && m.set.generation == generation
}

func (m *Manager) EnsureCurrent(revision string, generation uint64) error {
	if !m.IsCurrent(revision, generation) {
		return ErrStaleResult
	}
	return nil
}

func setWithGeneration(set *IndexSet, generation uint64) *IndexSet {
	if set == nil {
		return nil
	}
	cp := *set
	cp.generation = generation
	cp.snapshots = make([]*IndexSnapshot, len(set.snapshots))
	cp.byRoot = make(map[string]*IndexSnapshot, len(set.snapshots))
	for i, snap := range set.snapshots {
		ns := cloneSnapshotForGeneration(snap, generation)
		cp.snapshots[i] = ns
		if _, exists := cp.byRoot[ns.root]; !exists {
			cp.byRoot[ns.root] = ns
		}
	}
	cp.revision = combineSetRevision(cp.snapshots, cp.workspaceRoots)
	return &cp
}

// Build performs the initial full build (generation 1) and atomically stores
// the immutable set.
func (m *Manager) Build(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, lg *loadgraph.Snapshot) (*IndexSet, error) {
	if m == nil {
		return nil, fmt.Errorf("index: nil manager")
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	set, _, err := m.build(ctx, fsys, ws, lg, 1, nil, nil, true)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.set = set
	m.pendingSyntaxRoots = map[string]bool{}
	m.optionsDirty = false
	m.mu.Unlock()
	return set, nil
}

func (m *Manager) build(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, lg *loadgraph.Snapshot, generation uint64, prev *IndexSet, events []workspace.Event, forceAll bool) (*IndexSet, []string, error) {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	opts := m.opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if opts.Metadata == nil {
		reg, err := metadata.Default()
		if err != nil {
			return nil, nil, fmt.Errorf("index: load embedded metadata: %w", err)
		}
		opts.Metadata = reg
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if lg == nil {
		lgOpts := opts.LoadGraphOptions
		if lgOpts.Registry == nil {
			lgOpts.Registry = opts.Metadata
		}
		if lgOpts.Engine == nil {
			lgOpts.Engine = opts.Engine
		}
		lgOpts.Context = ctx
		if len(lgOpts.Parser.Profile.DivergentSyntax) == 0 && opts.Parser.Profile.ID != "" {
			lgOpts.Parser.Profile = opts.Parser.Profile
		}
		built, err := loadgraph.Build(ctx, fsys, ws, lgOpts)
		if err != nil {
			return nil, nil, err
		}
		lg = built
	}
	graphs := lg.Graphs()
	if forceAll || prev == nil || len(graphs) == 0 {
		snaps := make([]*IndexSnapshot, 0, len(graphs))
		var rebuilt []string
		if len(graphs) == 0 {
			snap, err := buildEmptyFallbackSnapshot(ctx, ws, opts, generation)
			if err != nil {
				return nil, nil, err
			}
			snaps = append(snaps, snap)
			rebuilt = append(rebuilt, snap.root)
		} else {
			for _, graph := range graphs {
				if err := ctx.Err(); err != nil {
					return nil, nil, err
				}
				snap, err := buildSnapshotForGraph(ctx, fsys, ws, graph, opts, generation, len(graphs) > 1)
				if err != nil {
					return nil, nil, err
				}
				snaps = append(snaps, snap)
				rebuilt = append(rebuilt, snap.root)
			}
		}
		sort.Strings(rebuilt)
		return finalizeSet(ws, snaps, generation), rebuilt, nil
	}

	dirtyAll := false
	dirty := map[string]bool{}
	for root := range m.pendingSyntaxRoots {
		dirty[root] = true
	}
	if m.optionsDirty {
		dirtyAll = true
	}
	prevRoots := map[string]bool{}
	for _, snap := range prev.snapshots {
		prevRoots[snap.root] = true
	}
	nextRoots := map[string]bool{}
	var graphRoots []string
	for _, g := range graphs {
		r := workspace.CanonicalAbsolute(g.Root())
		nextRoots[r] = true
		graphRoots = append(graphRoots, r)
	}
	if len(prevRoots) != len(nextRoots) {
		dirtyAll = true
	} else {
		for r := range nextRoots {
			if !prevRoots[r] {
				dirtyAll = true
			}
		}
	}
	if !dirtyAll && len(events) == 0 && ws.Revision != prev.workspaceRevision {
		dirtyAll = true
	}
	markPath := func(raw string) bool {
		if raw == "" {
			return false
		}
		abs := workspace.CanonicalAbsolute(raw)
		matched := false
		for _, r := range graphRoots {
			if workspace.IsWithin(r, abs) {
				dirty[r] = true
				matched = true
			}
		}
		return matched
	}
	for _, ev := range events {
		if dirtyAll {
			break
		}
		switch ev.Kind {
		case workspace.EventRootChanged, workspace.EventWorkspaceChanged:
			dirtyAll = true
			continue
		}
		matched := markPath(ev.Path)
		if ev.OldPath != "" && markPath(ev.OldPath) {
			matched = true
		}
		if ev.Kind == workspace.EventConfigChanged && ev.Path == "" {
			dirtyAll = true
			continue
		}
		if !matched {
			dirtyAll = true
			break
		}
	}
	// Profile/config/options changes for a root force that root dirty.
	for _, graph := range graphs {
		r := workspace.CanonicalAbsolute(graph.Root())
		old, ok := prev.byRoot[r]
		if !ok {
			dirty[r] = true
			continue
		}
		prof := indexProfile(opts, graph)
		if old.profileID != prof.id || old.releaseVersion != prof.version ||
			old.profileConfidence != prof.confidence || old.exactProfile != prof.exact ||
			old.scopeKind != graph.ScopeKind() {
			dirty[r] = true
		}
	}
	var snaps []*IndexSnapshot
	var rebuilt []string
	for _, graph := range graphs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		r := workspace.CanonicalAbsolute(graph.Root())
		if !dirtyAll && !dirty[r] {
			if old, ok := prev.byRoot[r]; ok {
				refreshed, err := refreshSnapshotForReuse(ctx, old, generation, ws.Revision)
				if err != nil {
					return nil, nil, err
				}
				snaps = append(snaps, refreshed)
				continue
			}
		}
		snap, err := buildSnapshotForGraph(ctx, fsys, ws, graph, opts, generation, len(graphs) > 1)
		if err != nil {
			return nil, nil, err
		}
		snaps = append(snaps, snap)
		rebuilt = append(rebuilt, snap.root)
	}
	if dirtyAll {
		rebuilt = rebuilt[:0]
		for _, snap := range snaps {
			rebuilt = append(rebuilt, snap.root)
		}
		sort.Strings(rebuilt)
	}
	return finalizeSet(ws, snaps, generation), rebuilt, nil
}

// Update consumes F06/F18 snapshots and F06 change events, reusing unchanged
// root snapshots and rebuilding affected roots, then atomically swaps the set.
func (m *Manager) Update(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, lg *loadgraph.Snapshot, events []workspace.Event) (*IndexSet, []string, error) {
	if m == nil {
		return nil, nil, fmt.Errorf("index: nil manager")
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	prev := m.Current()
	if prev == nil {
		set, _, err := m.build(ctx, fsys, ws, lg, 1, nil, events, true)
		if err != nil {
			return nil, nil, err
		}
		var rebuilt []string
		for _, snap := range set.snapshots {
			rebuilt = append(rebuilt, snap.root)
		}
		sort.Strings(rebuilt)
		m.mu.Lock()
		m.set = set
		m.pendingSyntaxRoots = map[string]bool{}
		m.optionsDirty = false
		m.mu.Unlock()
		return set, rebuilt, nil
	}
	generation := prev.generation + 1
	set, rebuilt, err := m.build(ctx, fsys, ws, lg, generation, prev, events, false)
	if err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	m.set = set
	m.pendingSyntaxRoots = map[string]bool{}
	m.optionsDirty = false
	m.mu.Unlock()
	return set, rebuilt, nil
}

// Refresh forces a full rebuild from fresh F06/F18 snapshots and swaps it.
func (m *Manager) Refresh(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, lg *loadgraph.Snapshot) (*IndexSet, error) {
	if m == nil {
		return nil, fmt.Errorf("index: nil manager")
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	generation := uint64(1)
	if prev := m.Current(); prev != nil {
		generation = prev.generation + 1
	}
	set, _, err := m.build(ctx, fsys, ws, lg, generation, m.Current(), nil, true)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.set = set
	m.pendingSyntaxRoots = map[string]bool{}
	m.optionsDirty = false
	m.mu.Unlock()
	return set, nil
}

// UpdateFileSyntax applies an immediate single-file syntax/declaration update
// without waiting for a full project rebuild. The changed file is marked
// syntax-only and the snapshot partial=true; a later Refresh/Update restores
// full cross-project joins.
func (m *Manager) UpdateFileSyntax(ctx context.Context, fileID workspace.FileID, source []byte) (*IndexSet, error) {
	if m == nil {
		return nil, fmt.Errorf("index: nil manager")
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	prev := m.Current()
	if prev == nil {
		return nil, fmt.Errorf("index: manager has no current snapshot")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root := workspace.CanonicalAbsolute(fileID.Scope.Root)
	oldSnap, ok := prev.SnapshotForRoot(root)
	if !ok {
		if strings.HasPrefix(fileID.Path, "/") || isSlashAbsolutePattern(fileID.Path) {
			oldSnap, ok = prev.SnapshotForPath(fileID.Path)
		}
		if !ok && len(prev.snapshots) == 1 {
			oldSnap, ok = prev.snapshots[0], true
		}
		if !ok {
			return nil, fmt.Errorf("index: no snapshot root for file %s", fileID.String())
		}
		root = oldSnap.root
	}
	resolvedID := fileID
	if strings.HasPrefix(resolvedID.Path, "/") || isSlashAbsolutePattern(resolvedID.Path) {
		if rel, ok := workspace.RelUnder(oldSnap.root, workspace.CanonicalAbsolute(resolvedID.Path)); ok {
			resolvedID.Path = workspace.CanonicalizeRelative(rel)
		}
	}
	resolvedID.Path = workspace.CanonicalizeRelative(resolvedID.Path)
	resolvedID.Scope.Root = oldSnap.root
	if resolvedID.Scope.Kind == "" {
		resolvedID.Scope.Kind = oldSnap.scopeKind
	}
	for _, existing := range oldSnap.files {
		if existing.ID.Path == resolvedID.Path && (existing.ID.Scope.Root == "" || workspace.CanonicalAbsolute(existing.ID.Scope.Root) == oldSnap.root) {
			if resolvedID.Scope.Kind == existing.ID.Scope.Kind || fileID.Scope.Kind == "" || fileID.Scope.Root != oldSnap.root {
				resolvedID = existing.ID
				break
			}
		}
	}
	fs, err := BuildFileSyntax(ctx, resolvedID, source, m.opts)
	if err != nil {
		return nil, err
	}
	generation := prev.generation + 1
	newSnap, err := mergeFileSyntax(ctx, oldSnap, fs, m.opts, generation)
	if err != nil {
		return nil, err
	}
	snaps := make([]*IndexSnapshot, 0, len(prev.snapshots))
	for _, snap := range prev.snapshots {
		if snap.root == oldSnap.root {
			snaps = append(snaps, newSnap)
		} else {
			snaps = append(snaps, cloneSnapshotForGeneration(snap, generation))
		}
	}
	ws := workspace.Snapshot{WorkspaceRoots: prev.workspaceRoots, Revision: prev.workspaceRevision}
	set := finalizeSet(ws, snaps, generation)
	m.mu.Lock()
	m.set = set
	if m.pendingSyntaxRoots == nil {
		m.pendingSyntaxRoots = map[string]bool{}
	}
	m.pendingSyntaxRoots[oldSnap.root] = true
	m.mu.Unlock()
	return set, nil
}

func mergeFileSyntax(ctx context.Context, prev *IndexSnapshot, fs *FileSyntax, opts Options, generation uint64) (*IndexSnapshot, error) {
	if prev == nil || fs == nil {
		return nil, fmt.Errorf("index: invalid syntax update")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fileKey := fs.File.ID.String()
	files := cloneFileSummarySlice(prev.files)
	found := false
	var oldFS FileSummary
	for i := range files {
		if files[i].ID.String() == fileKey {
			oldFS = files[i]
			found = true
			newFS := fs.File.clone()
			if oldFS.Reachability != "" {
				newFS.Reachability = oldFS.Reachability
			}
			newFS.BootReachable = oldFS.BootReachable
			newFS.ExplicitTestRoots = append([]string(nil), oldFS.ExplicitTestRoots...)
			newFS.ConditionalCandidate = oldFS.ConditionalCandidate
			newFS.Status = FileSyntaxOnly
			files[i] = newFS
			break
		}
	}
	if !found {
		newFS := fs.File.clone()
		newFS.Status = FileSyntaxOnly
		if newFS.Reachability == "" {
			if newFS.Language == workspace.LangRuby {
				newFS.Reachability = loadgraph.ReachabilityUnknown
			} else {
				newFS.Reachability = loadgraph.ReachabilityNotApplicable
			}
		}
		files = append(files, newFS)
	}
	rawDecls := map[string][]Declaration{}
	for _, sym := range prev.symbols {
		for _, d := range sym.Declarations {
			if d.Location.FileID.String() != fileKey {
				rawDecls[sym.ID] = append(rawDecls[sym.ID], d.clone())
			}
		}
	}
	for _, sym := range fs.Symbols {
		for _, d := range sym.Declarations {
			rawDecls[sym.ID] = append(rawDecls[sym.ID], d.clone())
		}
	}
	ambs := make([]AmbiguityRecord, 0, len(prev.ambiguities)+len(fs.Ambiguities))
	for _, a := range prev.ambiguities {
		if a.Location.FileID.String() != fileKey {
			ambs = append(ambs, a.clone())
		}
	}
	ambs = append(ambs, cloneAmbiguities(fs.Ambiguities)...)
	ambByID := map[string][]AmbiguityRecord{}
	for _, a := range ambs {
		if a.ID != "" {
			ambByID[a.ID] = append(ambByID[a.ID], a)
		}
	}
	symbolMap := map[string]Symbol{}
	for id, ds := range rawDecls {
		sym, ok := buildSymbolFromDeclarations(id, ds, ambByID, prev.bundledAliases[id], nil)
		if ok {
			symbolMap[id] = sym
		}
	}
	refs := make([]Reference, 0, len(prev.references)+len(fs.References))
	for _, r := range prev.references {
		if r.Location.FileID.String() != fileKey {
			refs = append(refs, r.clone())
		}
	}
	for _, r := range fs.References {
		refs = append(refs, r.clone())
	}
	for i := range refs {
		if refs[i].Kind != ReferenceRequire {
			refs[i].Status = RefUnknown
			refs[i].TargetID = ""
			refs[i].TargetFile = workspace.FileID{}
			refs[i].HasTargetFile = false
		}
	}
	rels := make([]Relation, 0, len(prev.relations)+len(fs.Relations))
	for _, r := range prev.relations {
		if r.Location.FileID.String() != fileKey {
			rels = append(rels, r.clone())
		}
	}
	for _, r := range fs.Relations {
		rels = append(rels, r.clone())
	}
	for i := range rels {
		rels[i].Status = RefUnknown
		rels[i].TargetID = ""
	}
	mergeBuilder := newBuilder(ctx, opts, prev.root, prev.scopeKind, prev.loadGraph)
	mergeBuilder.metadata = prev.metadataRegistry
	mergeBuilder.signatures = prev.signatures
	mergeBuilder.typeEnv = prev.typeEnvironment
	mergeBuilder.profileID = prev.profileID
	mergeBuilder.release = prev.releaseVersion
	mergeBuilder.confidence = prev.profileConfidence
	mergeBuilder.exact = prev.exactProfile
	mergeBuilder.versionSensitive = prev.versionSensitive
	for k, v := range prev.rbsAvailability {
		mergeBuilder.sigAvailability[k] = v
	}
	for k, v := range prev.bundledAliases {
		mergeBuilder.bundledAliases[k] = append([]string(nil), v...)
	}
	mergeBuilder.refs = refs
	mergeBuilder.relations = rels
	resolvedRefs, resolvedRels, err := resolveIndexReferencesAndRelations(mergeBuilder, symbolMap)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	symbols := make([]Symbol, 0, len(symbolMap))
	for _, sym := range symbolMap {
		symbols = append(symbols, sym.clone())
	}
	rtMap := map[string]RenderTargetSymbol{}
	for _, rt := range prev.renderTargets {
		cp := rt.clone()
		var decls, occ, locs []RenderTargetOccurrence
		for _, o := range cp.Declarations {
			if o.Location.FileID.String() != fileKey {
				decls = append(decls, o.clone())
			}
		}
		for _, o := range cp.Occurrences {
			if o.Location.FileID.String() != fileKey {
				occ = append(occ, o.clone())
			}
		}
		for _, o := range cp.Locations {
			if o.Location.FileID.String() != fileKey {
				locs = append(locs, o.clone())
			}
		}
		if len(locs) == 0 && len(decls) == 0 && len(occ) == 0 {
			continue
		}
		cp.Declarations, cp.Occurrences, cp.Locations = decls, occ, locs
		rtMap[cp.Name] = cp
	}
	for _, o := range fs.RenderTargets {
		rt, ok := rtMap[o.Symbol]
		if !ok {
			rt = RenderTargetSymbol{
				ID: CanonicalRenderTargetID(o.Symbol), Name: o.Symbol, Status: StatusDefinitive,
				Provenance: []string{"F19 static render-target index"},
			}
		}
		if o.Kind == RenderTargetDeclaration {
			rt.Declarations = append(rt.Declarations, o.clone())
		} else {
			rt.Occurrences = append(rt.Occurrences, o.clone())
		}
		rt.Locations = append(rt.Locations, o.clone())
		rtMap[o.Symbol] = rt
	}
	rtSymbols := make([]RenderTargetSymbol, 0, len(rtMap))
	for _, rt := range rtMap {
		rtSymbols = append(rtSymbols, normalizeRenderTarget(rt))
	}
	skips := make([]RenderTargetSkip, 0, len(prev.renderSkips)+len(fs.RenderTargetSkips))
	for _, s := range prev.renderSkips {
		if s.Location.FileID.String() != fileKey {
			skips = append(skips, s.clone())
		}
	}
	skips = append(skips, cloneRenderSkips(fs.RenderTargetSkips)...)
	locals := make([]LocalBinding, 0, len(prev.locals)+len(fs.LocalBindings))
	for _, lb := range prev.locals {
		if lb.Location.FileID.String() != fileKey {
			locals = append(locals, lb)
		}
	}
	locals = append(locals, fs.LocalBindings...)
	diags := make([]diag.Diagnostic, 0, len(prev.diagnostics)+len(fs.Diagnostics))
	dropPaths := map[string]bool{}
	for _, p := range []string{oldFS.Path, oldFS.RawPath, fs.File.Path, fs.File.RawPath} {
		if p != "" {
			dropPaths[p] = true
		}
	}
	for _, d := range prev.diagnostics {
		if !dropPaths[d.Path] {
			diags = append(diags, d)
		}
	}
	diags = append(diags, fs.Diagnostics...)
	limitsMap := map[string]LimitStatus{}
	for _, l := range prev.limits {
		limitsMap[l.Kind+"\x00"+l.Phase] = l
	}
	for _, l := range fs.Limits {
		key := l.Kind + "\x00" + l.Phase
		if old, ok := limitsMap[key]; !ok || l.Observed > old.Observed {
			limitsMap[key] = l
		}
	}
	limits := make([]LimitStatus, 0, len(limitsMap))
	for _, l := range limitsMap {
		limits = append(limits, l)
	}
	sort.SliceStable(limits, func(i, j int) bool {
		if limits[i].Kind != limits[j].Kind {
			return limits[i].Kind < limits[j].Kind
		}
		return limits[i].Phase < limits[j].Phase
	})
	for i := range files {
		key := files[i].ID.String()
		files[i].SymbolCount = len(symbolsForFile(symbols, key))
		files[i].DeclarationCount = countDeclarationsForFile(symbols, key)
		files[i].ReferenceCount = countReferencesForFile(resolvedRefs, key)
		files[i].RenderTargetCount = countRenderTargetsForFile(rtSymbols, key)
	}
	parts := snapshotParts{
		ctx:   ctx,
		files: files, symbols: symbols, references: resolvedRefs, relations: resolvedRels,
		ambiguities: ambs, renderTargets: rtSymbols, renderSkips: skips, locals: locals,
		diagnostics: diags, limits: limits, partial: true, contextStatus: prev.contextStatus,
		root: prev.root, scopeKind: prev.scopeKind, metadata: prev.metadataRegistry,
		signatures: prev.signatures, typeEnv: prev.typeEnvironment,
		rbsAvailability: prev.rbsAvailability, bundledAliases: prev.bundledAliases,
		loadGraph: prev.loadGraph, profileID: prev.profileID, releaseVersion: prev.releaseVersion,
		confidence: prev.profileConfidence, exact: prev.exactProfile, versionSensitive: prev.versionSensitive,
		tier: prev.tier, tierSource: prev.tierSource, tierStatus: prev.tierStatus,
		engineStatuses:    prev.engineStatuses,
		workspaceRevision: prev.workspaceRevision, configRBSPaths: prev.configRBSPaths,
		bundledSigFiles: prev.bundledSigFiles, maxQueryResults: prev.maxQueryResults,
		generation: generation,
	}
	return finalizeSnapshot(parts)
}

var _ = strings.TrimSpace
