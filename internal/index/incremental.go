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
		case workspace.EventFileCreated, workspace.EventFileModified, workspace.EventFileDeleted, workspace.EventFileRenamed, workspace.EventConfigChanged:
		default:
			// Unknown/empty event kinds are treated conservatively.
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
	opts := m.opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	oldSnap, resolvedID, err := resolveSyntaxTarget(prev, fileID)
	if err != nil {
		return nil, err
	}
	var existing *FileSummary
	for i := range oldSnap.files {
		if oldSnap.files[i].ID == resolvedID {
			cp := oldSnap.files[i].clone()
			existing = &cp
			break
		}
	}
	isRBS := strings.HasSuffix(resolvedID.Path, ".rbs") ||
		(existing != nil && (existing.Language == workspace.LangRBS || existing.Role == workspace.RoleRBS))
	var fs *FileSyntax
	if isRBS {
		patterns := normalizeRBSConfigPatterns(opts.ConfigRBSPaths, oldSnap.root)
		if !syntaxRBSSelected(oldSnap.root, resolvedID.Path, patterns, opts.RBSFiles, len(prev.snapshots) > 1) {
			rawPath := resolvedID.Path
			if existing != nil && existing.RawPath != "" {
				rawPath = existing.RawPath
			}
			fs = &FileSyntax{
				File: FileSummary{
					ID: resolvedID, Path: resolvedID.Path, RawPath: rawPath,
					Role: workspace.RoleRBS, Language: workspace.LangRBS,
					Status: FileNotApplicable, ParseStatus: "not-configured-rbs",
					Reachability: loadgraph.ReachabilityNotApplicable,
				},
				ContextStatus: ContextSyntaxOnly,
			}
		}
	}
	if fs == nil {
		fs, err = buildFileSyntaxWithGraph(ctx, resolvedID, source, opts, oldSnap.loadGraph)
		if err != nil {
			return nil, err
		}
	}
	generation := prev.generation + 1
	newSnap, err := mergeFileSyntax(ctx, oldSnap, fs, opts, generation)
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

func syntaxRBSSelected(root, rel string, patterns []string, inputs []RBSInput, multiRoot bool) bool {
	if rbsPathSelected(rel, patterns) {
		return true
	}
	for _, extra := range inputs {
		if extra.Root != "" {
			if workspace.CanonicalAbsolute(extra.Root) != root {
				continue
			}
		} else if multiRoot {
			continue
		}
		if p, ok := normalizeRBSInputPath(root, extra); ok && p == rel {
			return true
		}
	}
	return false
}

func syntaxAbsolutePath(p string) bool {
	return strings.HasPrefix(p, "/") || isSlashAbsolutePattern(p)
}

// resolveSyntaxTarget validates the canonical FileID against the current
// isolated snapshots. It never falls back to another root or accepts escaping
// paths.
func resolveSyntaxTarget(prev *IndexSet, fileID workspace.FileID) (*IndexSnapshot, workspace.FileID, error) {
	if prev == nil || len(prev.snapshots) == 0 {
		return nil, workspace.FileID{}, fmt.Errorf("index: no current snapshot")
	}
	if strings.Contains(fileID.Path, "\\") || strings.ContainsRune(fileID.Path, '\x00') {
		return nil, workspace.FileID{}, fmt.Errorf("index: invalid canonical file path %q", fileID.Path)
	}
	if strings.TrimSpace(fileID.Path) == "" {
		return nil, workspace.FileID{}, fmt.Errorf("index: empty file path")
	}
	var snap *IndexSnapshot
	rootHint := strings.TrimSpace(fileID.Scope.Root)
	if rootHint != "" {
		s, ok := prev.SnapshotForRoot(workspace.CanonicalAbsolute(rootHint))
		if !ok {
			return nil, workspace.FileID{}, fmt.Errorf("index: no snapshot root for file %s", fileID.String())
		}
		snap = s
	} else if syntaxAbsolutePath(fileID.Path) {
		s, ok := prev.SnapshotForPath(fileID.Path)
		if !ok {
			return nil, workspace.FileID{}, fmt.Errorf("index: no snapshot root for file %s", fileID.String())
		}
		snap = s
	} else {
		if len(prev.snapshots) != 1 {
			return nil, workspace.FileID{}, fmt.Errorf("index: file scope root is required with multiple snapshots")
		}
		snap = prev.snapshots[0]
	}
	if snap == nil {
		return nil, workspace.FileID{}, fmt.Errorf("index: no snapshot root for file %s", fileID.String())
	}
	if fileID.Scope.Kind != "" && snap.scopeKind != "" && fileID.Scope.Kind != snap.scopeKind {
		return nil, workspace.FileID{}, fmt.Errorf("index: file scope kind %q does not match snapshot scope kind %q", fileID.Scope.Kind, snap.scopeKind)
	}
	rel := ""
	if syntaxAbsolutePath(fileID.Path) {
		abs := workspace.CanonicalAbsolute(fileID.Path)
		r, ok := workspace.RelUnder(snap.root, abs)
		if !ok || r == "" {
			return nil, workspace.FileID{}, fmt.Errorf("index: file %s is outside snapshot root %s", fileID.Path, snap.root)
		}
		rel = workspace.CanonicalizeRelative(r)
	} else {
		rel = workspace.CanonicalizeRelative(fileID.Path)
	}
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") || syntaxAbsolutePath(rel) {
		return nil, workspace.FileID{}, fmt.Errorf("index: file path %q escapes snapshot root %s", fileID.Path, snap.root)
	}
	abs := workspace.JoinCanonical(snap.root, rel)
	if !workspace.IsWithin(snap.root, abs) {
		return nil, workspace.FileID{}, fmt.Errorf("index: file path %q escapes snapshot root %s", fileID.Path, snap.root)
	}
	if owner, ok := prev.SnapshotForPath(abs); ok && owner != nil && owner.root != snap.root {
		return nil, workspace.FileID{}, fmt.Errorf("index: file %s belongs to isolated snapshot root %s", fileID.Path, owner.root)
	}
	resolvedID := workspace.FileID{
		Scope: workspace.ScopeID{Kind: snap.scopeKind, Root: snap.root},
		Path:  rel,
	}
	for _, existing := range snap.files {
		if existing.ID.Path == rel {
			resolvedID = existing.ID
			break
		}
	}
	return snap, resolvedID, nil
}

func isSourceFileSummary(f FileSummary) bool {
	if f.Role != workspace.RoleRBS && f.Language != workspace.LangRBS && f.Language != workspace.LangRuby {
		return false
	}
	if f.Status == FileNotApplicable && f.ParseStatus == "not-configured-rbs" {
		return false
	}
	if f.Status == FileError {
		// Only invalid-UTF-8 files were actually processed/read; read-error and
		// out-of-scope summaries never consumed the source-file budget.
		return f.ParseStatus == "invalid-utf8"
	}
	// Indexed/syntax-only/partial/not-indexed source summaries are candidates;
	// bytes-limited summaries consumed the fresh-build file budget before being
	// marked not-indexed/limit-exceeded.
	return true
}

func lessReference(a, b Reference) bool {
	if !sameLocation(a.Location, b.Location) {
		return locationLess(a.Location, b.Location)
	}
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	return a.ID < b.ID
}

func lessRelation(a, b Relation) bool {
	if a.SourceID != b.SourceID {
		return a.SourceID < b.SourceID
	}
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	if a.TargetName != b.TargetName {
		return a.TargetName < b.TargetName
	}
	if a.TargetID != b.TargetID {
		return a.TargetID < b.TargetID
	}
	if !sameLocation(a.Location, b.Location) {
		return locationLess(a.Location, b.Location)
	}
	if a.Source != b.Source {
		return a.Source < b.Source
	}
	return a.ID < b.ID
}

func sourceExtractionRank(s SourceKind) int {
	switch s {
	case SourceRuby:
		return 0
	case SourceInlineRBS:
		return 1
	case SourceProjectRBS:
		return 2
	case SourceProfileSignature:
		return 3
	case SourceFallback:
		return 4
	default:
		return 5
	}
}

func mergeFileSyntax(ctx context.Context, prev *IndexSnapshot, fs *FileSyntax, opts Options, generation uint64) (*IndexSnapshot, error) {
	if prev == nil || fs == nil {
		return nil, fmt.Errorf("index: invalid syntax update")
	}
	opts = opts.normalized()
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
			break
		}
	}

	limitsMap := map[string]LimitStatus{}
	for _, l := range prev.limits {
		limitsMap[l.Kind+"\x00"+l.Phase] = l
	}
	fsLimitKeys := map[string]bool{}
	newLimitKeys := map[string]bool{}
	for _, l := range fs.Limits {
		key := l.Kind + "\x00" + l.Phase
		fsLimitKeys[key] = true
		if old, ok := limitsMap[key]; !ok || l.Observed > old.Observed {
			limitsMap[key] = l
		}
	}
	addLimit := func(kind string, limit, observed int, phase string) {
		if limit <= 0 || observed <= limit {
			return
		}
		key := kind + "\x00" + phase
		newLimitKeys[key] = true
		if old, ok := limitsMap[key]; !ok || observed > old.Observed {
			limitsMap[key] = LimitStatus{Kind: kind, Limit: limit, Observed: observed, Phase: phase}
		}
	}

	// Global file/byte caps apply to the merged project state just as in a
	// fresh build. Source candidates are considered in canonical FileID order:
	// the first MaxFiles candidates consume the file budget (including files
	// later bytes/parse-limited), and later candidates are demoted to explicit
	// not-indexed/limit-exceeded summaries without injecting their data.
	sourceSyntax := fs.File.Role == workspace.RoleRBS || fs.File.Language == workspace.LangRBS || fs.File.Language == workspace.LangRuby
	newIsSource := sourceSyntax && !(fs.File.Status == FileNotApplicable && fs.File.ParseStatus == "not-configured-rbs")
	candidateKeys := make([]string, 0, len(files)+1)
	for _, f := range files {
		if f.ID.String() == fileKey {
			continue
		}
		if isSourceFileSummary(f) {
			candidateKeys = append(candidateKeys, f.ID.String())
		}
	}
	if newIsSource {
		candidateKeys = append(candidateKeys, fileKey)
	}
	sort.Strings(candidateKeys)
	filePos := -1
	for i, k := range candidateKeys {
		if k == fileKey {
			filePos = i
			break
		}
	}
	maxFilesLimited := newIsSource && filePos >= opts.MaxFiles
	demoteKeys := map[string]bool{}
	for i, k := range candidateKeys {
		if i >= opts.MaxFiles && k != fileKey {
			demoteKeys[k] = true
		}
	}
	if len(candidateKeys) > opts.MaxFiles {
		addLimit("files", opts.MaxFiles, opts.MaxFiles+1, "source")
	}
	baseBytes := prev.sourceBytes
	if found {
		baseBytes -= oldFS.SourceBytes
	}
	demotedPaths := map[string][]string{}
	for i := range files {
		key := files[i].ID.String()
		if !demoteKeys[key] {
			continue
		}
		baseBytes -= files[i].SourceBytes
		demotedPaths[key] = []string{files[i].Path, files[i].RawPath}
		dem := files[i].clone()
		dem.Status = FileNotIndexed
		dem.ParseStatus = "limit-exceeded"
		dem.SourceBytes = 0
		dem.SourceSHA256 = ""
		dem.SymbolCount = 0
		dem.DeclarationCount = 0
		dem.ReferenceCount = 0
		dem.RenderTargetCount = 0
		dem.Diagnostics = nil
		dem.DiagnosticsObserved = 0
		dem.DeclarationsObserved = 0
		dem.ReferencesObserved = 0
		dem.RelationsObserved = 0
		dem.RenderTargetsObserved = 0
		dem.ParseLimitPhases = nil
		dem.ConsumedFileBudget = false
		files[i] = dem
	}
	if baseBytes < 0 {
		baseBytes = 0
	}
	fileLimited := maxFilesLimited
	newBytes := fs.File.SourceBytes
	if maxFilesLimited {
		// A MaxFiles-demoted file is skipped before reading/parsing; no bytes
		// limit is attributed to it.
	} else if fs.File.ParseStatus == "limit-exceeded" && newBytes == 0 {
		// BuildFileSyntax rejected the single file from MaxTotalBytes.
		fileLimited = true
	} else if newBytes > 0 && baseBytes+newBytes > opts.MaxTotalBytes {
		addLimit("bytes", opts.MaxTotalBytes, baseBytes+newBytes, "source")
		fileLimited = true
	}
	totalBytes := baseBytes + newBytes
	if fileLimited {
		totalBytes = baseBytes
	}
	newProjectCount := len(candidateKeys)
	if newProjectCount > opts.MaxFiles {
		newProjectCount = opts.MaxFiles
	}
	newBudget := opts.MaxFiles - newProjectCount
	if newBudget < 0 {
		newBudget = 0
	}
	trimBundled := prev.bundledSigFiles > newBudget
	keepBundled := map[string]bool{}
	bundledSigFiles := prev.bundledSigFiles
	if trimBundled {
		pathSet := map[string]bool{}
		for _, sym := range prev.symbols {
			for _, d := range sym.Declarations {
				if d.Source == SourceProfileSignature && d.Location.Path != "" {
					pathSet[d.Location.Path] = true
				}
			}
		}
		paths := make([]string, 0, len(pathSet))
		for p := range pathSet {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		keepCount := newBudget
		if keepCount > len(paths) {
			keepCount = len(paths)
		}
		for i := 0; i < keepCount; i++ {
			keepBundled[paths[i]] = true
		}
		bundledSigFiles = newBudget
		if bundledSigFiles > len(paths) {
			bundledSigFiles = len(paths)
		}
		addLimit("files", opts.MaxFiles, newProjectCount+newBudget+1, "profile-signature")
	}

	var newFS FileSummary
	if fileLimited {
		newFS = fs.File.clone()
		newFS.Status = FileNotIndexed
		newFS.ParseStatus = "limit-exceeded"
		newFS.SourceBytes = 0
		newFS.SourceSHA256 = ""
		newFS.SymbolCount = 0
		newFS.DeclarationCount = 0
		newFS.ReferenceCount = 0
		newFS.RenderTargetCount = 0
		newFS.Diagnostics = nil
		newFS.DiagnosticsObserved = 0
		newFS.DeclarationsObserved = 0
		newFS.ReferencesObserved = 0
		newFS.RelationsObserved = 0
		newFS.RenderTargetsObserved = 0
		newFS.ParseLimitPhases = nil
		newFS.ConsumedFileBudget = newIsSource && !maxFilesLimited
		if found {
			newFS.Role = oldFS.Role
			newFS.Language = oldFS.Language
			if oldFS.RawPath != "" {
				newFS.RawPath = oldFS.RawPath
			}
		}
	} else if found {
		if !sourceSyntax {
			// Unsupported/compiled/non-source targets are never parsed or
			// promoted to syntax-only; preserve existing summary semantics.
			newFS = oldFS.clone()
		} else {
			newFS = fs.File.clone()
			newFS.Role = oldFS.Role
			if oldFS.Language != "" {
				newFS.Language = oldFS.Language
			}
			if oldFS.RawPath != "" {
				newFS.RawPath = oldFS.RawPath
			}
			if fs.File.Status == FileSyntaxOnly {
				newFS.Status = FileSyntaxOnly
			} else {
				newFS.Status = fs.File.Status
				newFS.ParseStatus = fs.File.ParseStatus
			}
			newFS.ConsumedFileBudget = newIsSource
			if oldFS.Reachability != "" {
				newFS.Reachability = oldFS.Reachability
			}
			newFS.BootReachable = oldFS.BootReachable
			newFS.ExplicitTestRoots = append([]string(nil), oldFS.ExplicitTestRoots...)
			newFS.ConditionalCandidate = oldFS.ConditionalCandidate
		}
	} else {
		newFS = fs.File.clone()
		if sourceSyntax && fs.File.Status == FileSyntaxOnly {
			newFS.Status = FileSyntaxOnly
		} else if newFS.Status == FileSyntaxOnly {
			newFS.Status = FileNotApplicable
		}
		if newFS.Language == workspace.LangRuby && newFS.Status == FileSyntaxOnly {
			newFS.Reachability = loadgraph.ReachabilityUnindexed
		} else if newFS.Reachability == "" {
			newFS.Reachability = loadgraph.ReachabilityNotApplicable
		}
		newFS.ConsumedFileBudget = newIsSource
	}
	if fileLimited {
		if found {
			newFS.Reachability = oldFS.Reachability
			newFS.BootReachable = oldFS.BootReachable
			newFS.ExplicitTestRoots = append([]string(nil), oldFS.ExplicitTestRoots...)
			newFS.ConditionalCandidate = oldFS.ConditionalCandidate
		} else if newFS.Language == workspace.LangRuby {
			newFS.Reachability = loadgraph.ReachabilityUnindexed
		}
	}
	replaced := false
	for i := range files {
		if files[i].ID.String() == fileKey {
			files[i] = newFS
			replaced = true
			break
		}
	}
	if !replaced {
		files = append(files, newFS)
	}

	newDeclObs := prev.declObserved - oldFS.DeclarationsObserved + newFS.DeclarationsObserved
	newRefObs := prev.refObserved - oldFS.ReferencesObserved + newFS.ReferencesObserved
	newRelObs := prev.relObserved - oldFS.RelationsObserved + newFS.RelationsObserved
	newRtObs := prev.rtObserved - oldFS.RenderTargetsObserved + newFS.RenderTargetsObserved
	if newDeclObs < 0 {
		newDeclObs = 0
	}
	if newRefObs < 0 {
		newRefObs = 0
	}
	if newRelObs < 0 {
		newRelObs = 0
	}
	if newRtObs < 0 {
		newRtObs = 0
	}
	if trimBundled {
		prevFileDecl, prevFileRel := 0, 0
		for _, f := range prev.files {
			prevFileDecl += f.DeclarationsObserved
			prevFileRel += f.RelationsObserved
		}
		profileDecl := prev.declObserved - prevFileDecl
		if profileDecl < 0 {
			profileDecl = 0
		}
		profileRel := prev.relObserved - prevFileRel
		if profileRel < 0 {
			profileRel = 0
		}
		if prev.bundledSigFiles > 0 && newBudget < prev.bundledSigFiles {
			removed := prev.bundledSigFiles - newBudget
			if newBudget == 0 {
				newDeclObs -= profileDecl
				newRelObs -= profileRel
			} else {
				newDeclObs -= profileDecl * removed / prev.bundledSigFiles
				newRelObs -= profileRel * removed / prev.bundledSigFiles
			}
		}
		if newDeclObs < 0 {
			newDeclObs = 0
		}
		if newRelObs < 0 {
			newRelObs = 0
		}
	}

	// Visibility directives are stored per source file and re-applied to all
	// merged declarations; removing a directive from the updated file restores
	// the raw declaration visibility.
	overrides := cloneVisibilityOverrides(prev.visibilityOverrides)
	if overrides == nil {
		overrides = map[string]map[string]string{}
	}
	delete(overrides, fileKey)
	for key := range demoteKeys {
		delete(overrides, key)
	}
	if !fileLimited && len(fs.VisibilityOverrides) > 0 {
		inner := make(map[string]string, len(fs.VisibilityOverrides))
		for id, vis := range fs.VisibilityOverrides {
			inner[id] = vis
		}
		overrides[fileKey] = inner
	}
	effectiveVisibility := effectiveVisibilityOverrides(overrides)
	skipDataKey := func(key string) bool {
		return key == fileKey || demoteKeys[key]
	}

	rawDecls := map[string][]Declaration{}
	for _, sym := range prev.symbols {
		for _, d := range sym.Declarations {
			if skipDataKey(d.Location.FileID.String()) {
				continue
			}
			if trimBundled && d.Source == SourceProfileSignature && !keepBundled[d.Location.Path] {
				continue
			}
			rawDecls[sym.ID] = append(rawDecls[sym.ID], d.clone())
		}
	}
	if !fileLimited {
		for _, sym := range fs.Symbols {
			for _, d := range sym.Declarations {
				rawDecls[sym.ID] = append(rawDecls[sym.ID], d.clone())
			}
		}
	}

	// Cap declarations and symbols deterministically.
	declMat := 0
	for _, ds := range rawDecls {
		declMat += len(ds)
	}
	declObserved := newDeclObs
	if declMat > declObserved {
		declObserved = declMat
	}
	if declMat > opts.MaxDeclarations {
		type declEntry struct {
			id string
			d  Declaration
		}
		entries := make([]declEntry, 0, declObserved)
		for id, ds := range rawDecls {
			for _, d := range ds {
				entries = append(entries, declEntry{id: id, d: d})
			}
		}
		sort.SliceStable(entries, func(i, j int) bool {
			if !sameLocation(entries[i].d.Location, entries[j].d.Location) {
				return locationLess(entries[i].d.Location, entries[j].d.Location)
			}
			if entries[i].id != entries[j].id {
				return entries[i].id < entries[j].id
			}
			ri, rj := sourceExtractionRank(entries[i].d.Source), sourceExtractionRank(entries[j].d.Source)
			if ri != rj {
				return ri < rj
			}
			return entries[i].d.ID < entries[j].d.ID
		})
		entries = entries[:opts.MaxDeclarations]
		rawDecls = map[string][]Declaration{}
		for _, e := range entries {
			rawDecls[e.id] = append(rawDecls[e.id], e.d)
		}
	}
	if declObserved > opts.MaxDeclarations {
		addLimit("declarations", opts.MaxDeclarations, declObserved, "extract")
	}
	ids := make([]string, 0, len(rawDecls))
	for id := range rawDecls {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) > opts.MaxSymbols {
		addLimit("symbols", opts.MaxSymbols, len(ids), "symbols")
		ids = ids[:opts.MaxSymbols]
	}

	ambs := make([]AmbiguityRecord, 0, len(prev.ambiguities)+len(fs.Ambiguities))
	for _, a := range prev.ambiguities {
		if !skipDataKey(a.Location.FileID.String()) {
			ambs = append(ambs, a.clone())
		}
	}
	if !fileLimited {
		ambs = append(ambs, cloneAmbiguities(fs.Ambiguities)...)
	}
	ambByID := map[string][]AmbiguityRecord{}
	for _, a := range ambs {
		if a.ID != "" {
			ambByID[a.ID] = append(ambByID[a.ID], a)
		}
	}
	bundledAliases := prev.bundledAliases
	if trimBundled {
		keptProfileIDs := map[string]bool{}
		for id, ds := range rawDecls {
			for _, d := range ds {
				if d.Source == SourceProfileSignature {
					keptProfileIDs[id] = true
					break
				}
			}
		}
		filtered := map[string][]string{}
		for id, aliases := range prev.bundledAliases {
			if keptProfileIDs[id] {
				filtered[id] = append([]string(nil), aliases...)
			}
		}
		bundledAliases = filtered
	}
	symbolMap := map[string]Symbol{}
	for _, id := range ids {
		sym, ok := buildSymbolFromDeclarations(id, rawDecls[id], ambByID, bundledAliases[id], effectiveVisibility)
		if ok {
			symbolMap[id] = sym
		}
	}

	refs := make([]Reference, 0, len(prev.references)+len(fs.References))
	for _, r := range prev.references {
		if skipDataKey(r.Location.FileID.String()) {
			continue
		}
		if trimBundled && r.Source == SourceProfileSignature && !keepBundled[r.Location.Path] {
			continue
		}
		refs = append(refs, r.clone())
	}
	if !fileLimited {
		for _, r := range fs.References {
			refs = append(refs, r.clone())
		}
	}
	for i := range refs {
		if refs[i].Kind != ReferenceRequire {
			refs[i].Status = RefUnknown
			refs[i].TargetID = ""
			refs[i].TargetFile = workspace.FileID{}
			refs[i].HasTargetFile = false
		}
	}
	sort.SliceStable(refs, func(i, j int) bool { return lessReference(refs[i], refs[j]) })
	refObserved := newRefObs
	if len(refs) > refObserved {
		refObserved = len(refs)
	}
	if len(refs) > opts.MaxReferences {
		refs = refs[:opts.MaxReferences]
	}
	if refObserved > opts.MaxReferences {
		addLimit("references", opts.MaxReferences, refObserved, "extract")
	}
	rels := make([]Relation, 0, len(prev.relations)+len(fs.Relations))
	for _, r := range prev.relations {
		if skipDataKey(r.Location.FileID.String()) {
			continue
		}
		if trimBundled && r.Source == SourceProfileSignature && !keepBundled[r.Location.Path] {
			continue
		}
		rels = append(rels, r.clone())
	}
	if !fileLimited {
		for _, r := range fs.Relations {
			rels = append(rels, r.clone())
		}
	}
	for i := range rels {
		rels[i].Status = RefUnknown
		rels[i].TargetID = ""
	}
	sort.SliceStable(rels, func(i, j int) bool {
		if !sameLocation(rels[i].Location, rels[j].Location) {
			return locationLess(rels[i].Location, rels[j].Location)
		}
		return lessRelation(rels[i], rels[j])
	})
	relObserved := newRelObs
	if len(rels) > relObserved {
		relObserved = len(rels)
	}
	if len(rels) > opts.MaxRelations {
		rels = rels[:opts.MaxRelations]
	}
	if relObserved > opts.MaxRelations {
		addLimit("relations", opts.MaxRelations, relObserved, "extract")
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
	for k, v := range bundledAliases {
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
			if !skipDataKey(o.Location.FileID.String()) {
				decls = append(decls, o.clone())
			}
		}
		for _, o := range cp.Occurrences {
			if !skipDataKey(o.Location.FileID.String()) {
				occ = append(occ, o.clone())
			}
		}
		for _, o := range cp.Locations {
			if !skipDataKey(o.Location.FileID.String()) {
				locs = append(locs, o.clone())
			}
		}
		if len(locs) == 0 && len(decls) == 0 && len(occ) == 0 {
			continue
		}
		cp.Declarations, cp.Occurrences, cp.Locations = decls, occ, locs
		rtMap[cp.Name] = cp
	}
	if !fileLimited {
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
	}
	// Cap total render-target occurrences deterministically.
	rtTotal := 0
	for _, rt := range rtMap {
		rtTotal += len(rt.Locations)
	}
	rtObserved := newRtObs
	if rtTotal > rtObserved {
		rtObserved = rtTotal
	}
	if rtTotal > opts.MaxRenderTargets {
		type rtOcc struct {
			name string
			occ  RenderTargetOccurrence
		}
		all := make([]rtOcc, 0, rtTotal)
		for name, rt := range rtMap {
			for _, o := range rt.Locations {
				all = append(all, rtOcc{name: name, occ: o.clone()})
			}
		}
		sort.SliceStable(all, func(i, j int) bool {
			if !sameLocation(all[i].occ.Location, all[j].occ.Location) {
				return locationLess(all[i].occ.Location, all[j].occ.Location)
			}
			if all[i].name != all[j].name {
				return all[i].name < all[j].name
			}
			if all[i].occ.Kind != all[j].occ.Kind {
				return all[i].occ.Kind < all[j].occ.Kind
			}
			return all[i].occ.ID < all[j].occ.ID
		})
		all = all[:opts.MaxRenderTargets]
		trimmed := map[string]RenderTargetSymbol{}
		for _, e := range all {
			rt, ok := trimmed[e.name]
			if !ok {
				if old, exists := rtMap[e.name]; exists {
					rt = old.clone()
					rt.Declarations = nil
					rt.Occurrences = nil
					rt.Locations = nil
				} else {
					rt = RenderTargetSymbol{ID: CanonicalRenderTargetID(e.name), Name: e.name, Status: StatusDefinitive}
				}
			}
			if e.occ.Kind == RenderTargetDeclaration {
				rt.Declarations = append(rt.Declarations, e.occ.clone())
			} else {
				rt.Occurrences = append(rt.Occurrences, e.occ.clone())
			}
			rt.Locations = append(rt.Locations, e.occ.clone())
			trimmed[e.name] = rt
		}
		rtMap = trimmed
	}
	if rtObserved > opts.MaxRenderTargets {
		addLimit("render-targets", opts.MaxRenderTargets, rtObserved, "render-targets")
	}
	rtSymbols := make([]RenderTargetSymbol, 0, len(rtMap))
	for _, rt := range rtMap {
		rtSymbols = append(rtSymbols, normalizeRenderTarget(rt))
	}
	skips := make([]RenderTargetSkip, 0, len(prev.renderSkips)+len(fs.RenderTargetSkips))
	for _, s := range prev.renderSkips {
		if !skipDataKey(s.Location.FileID.String()) {
			skips = append(skips, s.clone())
		}
	}
	if !fileLimited {
		skips = append(skips, cloneRenderSkips(fs.RenderTargetSkips)...)
	}
	locals := make([]LocalBinding, 0, len(prev.locals)+len(fs.LocalBindings))
	for _, lb := range prev.locals {
		if !skipDataKey(lb.Location.FileID.String()) {
			locals = append(locals, lb)
		}
	}
	if !fileLimited {
		locals = append(locals, fs.LocalBindings...)
	}
	diags := make([]diag.Diagnostic, 0, len(prev.diagnostics)+len(fs.Diagnostics))
	dropPaths := map[string]bool{}
	for _, p := range []string{oldFS.Path, oldFS.RawPath} {
		if p != "" {
			dropPaths[p] = true
		}
	}
	for _, paths := range demotedPaths {
		for _, p := range paths {
			if p != "" {
				dropPaths[p] = true
			}
		}
	}
	if !fileLimited {
		for _, p := range []string{fs.File.Path, fs.File.RawPath} {
			if p != "" {
				dropPaths[p] = true
			}
		}
	}
	for _, d := range prev.diagnostics {
		if !dropPaths[d.Path] {
			diags = append(diags, d)
		}
	}
	if !fileLimited {
		diags = append(diags, fs.Diagnostics...)
	}
	diags = diag.Normalize(diags)
	diagObservedTotal := 0
	for _, f := range files {
		diagObservedTotal += f.DiagnosticsObserved
	}
	if len(diags) > opts.MaxDiagnostics {
		observed := len(diags)
		if diagObservedTotal > observed {
			observed = diagObservedTotal
		}
		addLimit("diagnostics", opts.MaxDiagnostics, observed, "diagnostics")
		diags = diags[:opts.MaxDiagnostics]
	}
	if diagObservedTotal > opts.MaxDiagnostics {
		addLimit("diagnostics", opts.MaxDiagnostics, diagObservedTotal, "diagnostics")
	}
	// Rebuild per-file diagnostics from the bounded global list so summary and
	// snapshot diagnostics stay consistent after caps.
	diagByFile := map[string][]diag.Diagnostic{}
	for _, d := range diags {
		for i := range files {
			f := files[i]
			if d.Path == f.ID.String() || d.Path == f.Path || (f.RawPath != "" && d.Path == f.RawPath) {
				diagByFile[f.ID.String()] = append(diagByFile[f.ID.String()], d)
			}
		}
	}
	for i := range files {
		files[i].Diagnostics = diag.Normalize(append([]diag.Diagnostic(nil), diagByFile[files[i].ID.String()]...))
	}
	// Recompute file-scoped/global limit evidence so fixing a file clears
	// stale limit statuses from the previous generation.
	remainingPhases := map[string]bool{}
	for _, f := range files {
		for _, phase := range f.ParseLimitPhases {
			remainingPhases[phase] = true
		}
	}
	for _, phase := range []string{"ruby", "rbs", "inline-rbs"} {
		key := "parse-limit\x00" + phase
		if fsLimitKeys[key] {
			continue
		}
		if !remainingPhases[phase] {
			delete(limitsMap, key)
		}
	}
	if diagObservedTotal <= opts.MaxDiagnostics && len(diags) <= opts.MaxDiagnostics && !fsLimitKeys["diagnostics\x00diagnostics"] {
		delete(limitsMap, "diagnostics\x00diagnostics")
	} else if diagObservedTotal > opts.MaxDiagnostics {
		delete(limitsMap, "diagnostics\x00diagnostics")
		addLimit("diagnostics", opts.MaxDiagnostics, diagObservedTotal, "diagnostics")
	}
	otherBytesLimit := false
	for _, f := range files {
		if f.ID.String() == fileKey {
			continue
		}
		if f.ConsumedFileBudget && f.ParseStatus == "limit-exceeded" && f.Status == FileNotIndexed {
			otherBytesLimit = true
			break
		}
	}
	if totalBytes <= opts.MaxTotalBytes && !fsLimitKeys["bytes\x00source"] && !newLimitKeys["bytes\x00source"] && !fileLimited && !otherBytesLimit {
		delete(limitsMap, "bytes\x00source")
	}
	if len(candidateKeys) <= opts.MaxFiles && !fsLimitKeys["files\x00source"] && !newLimitKeys["files\x00source"] {
		delete(limitsMap, "files\x00source")
	}
	materializedDecls := 0
	for _, sym := range symbols {
		materializedDecls += len(sym.Declarations)
	}
	if len(symbols) <= opts.MaxSymbols && !fsLimitKeys["symbols\x00symbols"] && !newLimitKeys["symbols\x00symbols"] {
		delete(limitsMap, "symbols\x00symbols")
	}
	if declObserved <= opts.MaxDeclarations {
		delete(limitsMap, "declarations\x00extract")
	}
	if refObserved <= opts.MaxReferences {
		delete(limitsMap, "references\x00extract")
	}
	if relObserved <= opts.MaxRelations {
		delete(limitsMap, "relations\x00extract")
	}
	rtMaterialized := 0
	for _, rt := range rtSymbols {
		rtMaterialized += len(rt.Locations)
	}
	if rtObserved <= opts.MaxRenderTargets && rtMaterialized <= opts.MaxRenderTargets {
		delete(limitsMap, "render-targets\x00render-targets")
	}
	_ = materializedDecls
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
		rbsAvailability: prev.rbsAvailability, bundledAliases: bundledAliases,
		visibilityOverrides: overrides, sourceBytes: totalBytes,
		declObserved: newDeclObs, refObserved: newRefObs, relObserved: newRelObs, rtObserved: newRtObs,
		loadGraph: prev.loadGraph, profileID: prev.profileID, releaseVersion: prev.releaseVersion,
		confidence: prev.profileConfidence, exact: prev.exactProfile, versionSensitive: prev.versionSensitive,
		tier: prev.tier, tierSource: prev.tierSource, tierStatus: prev.tierStatus,
		engineStatuses:    prev.engineStatuses,
		workspaceRevision: prev.workspaceRevision, configRBSPaths: prev.configRBSPaths,
		bundledSigFiles: bundledSigFiles, maxQueryResults: prev.maxQueryResults,
		generation: generation,
	}
	return finalizeSnapshot(parts)
}

var _ = strings.TrimSpace
