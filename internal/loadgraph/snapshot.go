package loadgraph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/zilant/internal/workspace"
)

// Snapshot is an immutable set of per-root LoadGraphs plus deterministic
// revision/limit metadata. Query methods return defensive copies.
type Snapshot struct {
	workspaceRevision string
	workspaceRoots    []string
	gameRoots         []workspace.GameRoot
	graphs            []*LoadGraph
	graphByRoot       map[string]*LoadGraph
	limits            []LimitStatus
	revision          string
}

// Revision returns the deterministic snapshot revision hash.
func (s *Snapshot) Revision() string {
	if s == nil {
		return ""
	}
	return s.revision
}

// WorkspaceRevision returns the F06 workspace snapshot revision consumed.
func (s *Snapshot) WorkspaceRevision() string {
	if s == nil {
		return ""
	}
	return s.workspaceRevision
}

// WorkspaceRoots returns canonical workspace roots consumed.
func (s *Snapshot) WorkspaceRoots() []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s.workspaceRoots...)
}

// GameRoots returns a defensive copy of the consumed F06 game roots.
func (s *Snapshot) GameRoots() []workspace.GameRoot {
	if s == nil || len(s.gameRoots) == 0 {
		return nil
	}
	out := make([]workspace.GameRoot, len(s.gameRoots))
	copy(out, s.gameRoots)
	return out
}

// Graphs returns the immutable per-root graphs in deterministic root order.
func (s *Snapshot) Graphs() []*LoadGraph {
	if s == nil || len(s.graphs) == 0 {
		return nil
	}
	return append([]*LoadGraph(nil), s.graphs...)
}

// GraphCount returns the number of per-root graphs.
func (s *Snapshot) GraphCount() int {
	if s == nil {
		return 0
	}
	return len(s.graphs)
}

// GraphForRoot returns the graph for a canonical game/fallback root.
func (s *Snapshot) GraphForRoot(root string) (*LoadGraph, bool) {
	if s == nil {
		return nil, false
	}
	g, ok := s.graphByRoot[workspace.CanonicalAbsolute(root)]
	return g, ok
}

// GraphForPath returns the most specific graph whose root contains path.
func (s *Snapshot) GraphForPath(path string) (*LoadGraph, bool) {
	if s == nil {
		return nil, false
	}
	abs := workspace.CanonicalAbsolute(path)
	best := ""
	var bestGraph *LoadGraph
	for _, g := range s.graphs {
		if g == nil || g.root == "" {
			continue
		}
		if workspace.IsWithin(g.root, abs) && len(g.root) >= len(best) {
			best = g.root
			bestGraph = g
		}
	}
	if bestGraph == nil {
		return nil, false
	}
	return bestGraph, true
}

// Limits returns aggregated deterministic limit statuses.
func (s *Snapshot) Limits() []LimitStatus {
	if s == nil || len(s.limits) == 0 {
		return nil
	}
	return append([]LimitStatus(nil), s.limits...)
}

// Partial reports whether any graph hit a deterministic limit.
func (s *Snapshot) Partial() bool {
	if s == nil {
		return false
	}
	for _, g := range s.graphs {
		if g.partial {
			return true
		}
	}
	return false
}

// Coverage returns coverage reports for every graph in deterministic order.
func (s *Snapshot) Coverage() []CoverageReport {
	if s == nil || len(s.graphs) == 0 {
		return nil
	}
	out := make([]CoverageReport, 0, len(s.graphs))
	for _, g := range s.graphs {
		out = append(out, g.Coverage())
	}
	return out
}

// Build builds an immutable snapshot from a previously built F06 workspace
// snapshot. It consumes F06 records/canonical IDs and never re-discovers files.
func Build(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, opts Options) (*Snapshot, error) {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	return buildSnapshotWithReuse(ctx, fsys, ws, opts, nil, nil, true)
}

// BuildWorkspace runs F06 BuildSnapshot and then builds the load graph
// snapshot. Callers needing custom config excludes/includes/roots should
// construct a workspace.Snapshot elsewhere and call Build directly.
func BuildWorkspace(ctx context.Context, fsys workspace.FileSystem, workspaceRoot string, opts Options) (*Snapshot, error) {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if opts.Layout == nil {
		if opts.Registry != nil {
			layout := workspace.LayoutFromRegistry(opts.Registry)
			opts.Layout = &layout
		}
	}
	disc := opts.Discovery
	disc.Context = ctx
	if disc.Layout == nil {
		disc.Layout = opts.Layout
	}
	ws, err := workspace.BuildSnapshot(fsys, workspaceRoot, disc)
	if err != nil {
		return nil, err
	}
	return buildSnapshotWithReuse(ctx, fsys, ws, opts, nil, nil, true)
}

// BuildSingleFile builds an explicit single-file snapshot with a no-game-root
// partial graph (no invented project-wide edges).
func BuildSingleFile(ctx context.Context, fsys workspace.FileSystem, absPath string, opts Options) (*Snapshot, error) {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	abs := workspace.CanonicalAbsolute(absPath)
	info, err := fsys.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("loadgraph: single-file target is a directory: %s", abs)
	}
	parent := workspace.ParentCanonical(abs)
	rel := pathBase(abs)
	layout := workspace.DefaultLayout()
	if opts.Layout != nil {
		layout = *opts.Layout
	} else if opts.Registry != nil {
		layout = workspace.LayoutFromRegistry(opts.Registry)
	}
	role, lang, category, assetKind := workspace.ClassifyWithLayout(rel, layout)
	rec := workspace.FileRecord{
		ID: workspace.FileID{
			Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: parent},
			Path:  rel,
		},
		AbsPath: abs, RawPath: rel, Role: role, Language: lang,
		Category: category, AssetKind: assetKind, Mode: workspace.ModeExplicitFile,
		Size: info.Size(), ModTimeNanos: info.ModTime().UTC().UnixNano(),
	}
	ws := workspace.Snapshot{
		WorkspaceRoot: parent, WorkspaceRoots: []string{parent},
		Files:    []workspace.FileRecord{rec},
		Index:    map[string]workspace.FileRecord{rec.ID.String(): rec},
		Revision: "single-file:" + rec.ID.String(),
	}
	return Build(ctx, fsys, ws, opts)
}

func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}

func buildSnapshotWithReuse(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, opts Options, prev *Snapshot, dirty map[string]bool, dirtyAll bool) (*Snapshot, error) {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Layout == nil {
		if opts.Registry != nil {
			layout := workspace.LayoutFromRegistry(opts.Registry)
			opts.Layout = &layout
		}
	}
	gameRoots := append([]workspace.GameRoot(nil), ws.GameRoots...)
	sort.Slice(gameRoots, func(i, j int) bool { return gameRoots[i].Root < gameRoots[j].Root })
	var snapGameRoots []workspace.GameRoot
	var graphs []*LoadGraph
	var allLimits []LimitStatus
	reuse := func(root string) *LoadGraph {
		if prev == nil || dirtyAll || dirty == nil || dirty[root] {
			return nil
		}
		if old, ok := prev.graphByRoot[root]; ok {
			return old
		}
		return nil
	}
	if len(gameRoots) > 0 {
		nested := make([]string, 0, len(gameRoots))
		for _, gr := range gameRoots {
			nested = append(nested, workspace.CanonicalAbsolute(gr.Root))
		}
		for _, gr := range gameRoots {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			root := workspace.CanonicalAbsolute(gr.Root)
			if old := reuse(root); old != nil && old.rootStatus == string(gr.Status) && old.marker == gr.Marker && !old.noGameRoot {
				graphs = append(graphs, old)
				allLimits = append(allLimits, old.limits...)
				snapGameRoots = append(snapGameRoots, gr)
				continue
			}
			lim := newBuildLimits()
			g, err := buildGameGraph(ctx, fsys, ws, gr, nested, opts, lim)
			if err != nil {
				return nil, err
			}
			graphs = append(graphs, g)
			allLimits = append(allLimits, g.limits...)
			snapGameRoots = append(snapGameRoots, gr)
		}
	} else {
		// Explicit workspace-fallback or single-file graphs: no project-wide
		// edges/reachability are invented.
		type fallbackGroup struct {
			root      string
			scopeKind workspace.ScopeKind
			records   []workspace.FileRecord
		}
		groups := map[string]*fallbackGroup{}
		mergeScope := func(a, b workspace.ScopeKind) workspace.ScopeKind {
			if a == b {
				return a
			}
			if a == workspace.ScopeSingleFile || b == workspace.ScopeSingleFile {
				return workspace.ScopeSingleFile
			}
			return workspace.ScopeWorkspaceFallback
		}
		for _, rec := range ws.Files {
			kind := rec.ID.Scope.Kind
			if kind == "" {
				kind = workspace.ScopeWorkspaceFallback
			}
			root := workspace.CanonicalAbsolute(rec.ID.Scope.Root)
			if root == "" {
				root = workspace.CanonicalAbsolute(ws.WorkspaceRoot)
			}
			grp := groups[root]
			if grp == nil {
				grp = &fallbackGroup{root: root, scopeKind: kind}
				groups[root] = grp
			} else {
				grp.scopeKind = mergeScope(grp.scopeKind, kind)
			}
			grp.records = append(grp.records, rec)
		}
		if len(groups) == 0 {
			roots := ws.WorkspaceRoots
			if len(roots) == 0 && ws.WorkspaceRoot != "" {
				roots = []string{ws.WorkspaceRoot}
			}
			if len(roots) == 0 {
				roots = []string{""}
			}
			for _, root := range roots {
				canon := workspace.CanonicalAbsolute(root)
				groups[canon] = &fallbackGroup{root: canon, scopeKind: workspace.ScopeWorkspaceFallback}
			}
		}
		keys := make([]string, 0, len(groups))
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			grp := groups[k]
			if old := reuse(grp.root); old != nil && old.noGameRoot && old.scopeKind == grp.scopeKind {
				graphs = append(graphs, old)
				allLimits = append(allLimits, old.limits...)
				continue
			}
			lim := newBuildLimits()
			g, err := buildFallbackGraph(ctx, grp.root, grp.scopeKind, grp.records, opts, lim)
			if err != nil {
				return nil, err
			}
			graphs = append(graphs, g)
			allLimits = append(allLimits, g.limits...)
		}
	}
	sort.SliceStable(graphs, func(i, j int) bool { return graphs[i].root < graphs[j].root })
	byRoot := make(map[string]*LoadGraph, len(graphs))
	for _, g := range graphs {
		if _, exists := byRoot[g.root]; !exists {
			byRoot[g.root] = g
		}
	}
	sort.SliceStable(allLimits, func(i, j int) bool {
		if allLimits[i].Kind != allLimits[j].Kind {
			return allLimits[i].Kind < allLimits[j].Kind
		}
		if allLimits[i].Phase != allLimits[j].Phase {
			return allLimits[i].Phase < allLimits[j].Phase
		}
		return allLimits[i].Observed > allLimits[j].Observed
	})
	rootsCopy := append([]string(nil), ws.WorkspaceRoots...)
	sort.Strings(rootsCopy)
	snap := &Snapshot{
		workspaceRevision: ws.Revision,
		workspaceRoots:    rootsCopy,
		gameRoots:         snapGameRoots,
		graphs:            graphs,
		graphByRoot:       byRoot,
		limits:            allLimits,
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rev, err := computeSnapshotRevision(ctx, snap)
	if err != nil {
		return nil, err
	}
	snap.revision = rev
	return snap, nil
}

func computeSnapshotRevision(ctx context.Context, s *Snapshot) (string, error) {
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
	for _, root := range s.workspaceRoots {
		w("wsroot", root)
	}
	for graphIdx, g := range s.graphs {
		if graphIdx&15 == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		w("graph", g.root, string(g.scopeKind), g.rootStatus, g.marker,
			fmt.Sprintf("%t/%t/%t", g.noGameRoot, g.partial, g.exactProfile),
			g.profileID, g.profileVersion, g.profileConfidence)
		br := g.boot
		w("boot", string(br.Status), br.Selected.String(), fmt.Sprintf("%t", br.HasSelected), fmt.Sprintf("%t/%t", br.Compiled, br.DualPresent), br.Reason)
		for fileIdx, f := range g.files {
			if fileIdx&255 == 0 {
				if err := ctx.Err(); err != nil {
					return "", err
				}
			}
			w("file", f.ID.String(), string(f.Role), string(f.Language), f.RawPath,
				fmt.Sprintf("%t/%t/%t/%d", f.RubySource, f.Compiled, f.ExplicitTest, f.ParseErrors),
				string(f.ParseStatus), f.SourceSHA256)
		}
		for callIdx, c := range g.calls {
			if callIdx&255 == 0 {
				if err := ctx.Err(); err != nil {
					return "", err
				}
			}
			res := ""
			if c.Resolution != nil {
				res = fmt.Sprintf("%s|%s|%s|%t|%s|%s", c.Resolution.Status, c.Resolution.TargetID.String(), c.Resolution.CanonicalPath, c.Resolution.HasTarget, c.Resolution.Reason, strings.Join(c.Resolution.Provenance, ","))
			}
			w("call", c.ID, c.Source.String(), c.Callee, c.Receiver,
				fmt.Sprintf("%d-%d", c.Span.Start, c.Span.End), string(c.ArgForm), string(c.Status),
				c.SkipReason, strings.Join(c.ContextReasons, ","), fmt.Sprintf("%t", c.Unconditional), c.RawPath, res)
		}
		for edgeIdx, e := range g.edges {
			if edgeIdx&255 == 0 {
				if err := ctx.Err(); err != nil {
					return "", err
				}
			}
			w("edge", e.ID, string(e.Kind), e.RootContext, strings.Join(e.RootContexts, ","),
				e.Source.String(), e.Target.String(), e.CallID, fmt.Sprintf("%d-%d", e.Span.Start, e.Span.End),
				e.Callee, string(e.TargetStatus), e.Reason, strings.Join(e.ContextReasons, ","))
		}
		for reachIdx, id := range g.bootReachable {
			if reachIdx&255 == 0 {
				if err := ctx.Err(); err != nil {
					return "", err
				}
			}
			w("bootreach", id.String())
		}
		for reachIdx, id := range g.combinedReachable {
			if reachIdx&255 == 0 {
				if err := ctx.Err(); err != nil {
					return "", err
				}
			}
			w("combinedreach", id.String())
		}
		for reachIdx, id := range g.conditionalCandidateFiles {
			if reachIdx&255 == 0 {
				if err := ctx.Err(); err != nil {
					return "", err
				}
			}
			w("condfile", id.String())
		}
		for _, root := range g.explicitTests {
			w("explicit", root.ContextID, root.RawPath, string(root.Status), root.Target.String(), fmt.Sprintf("%t", root.HasTarget), root.Reason, strings.Join(root.RawPaths, ","))
			for _, id := range root.Reachable {
				w("explicitreach", root.ContextID, id.String())
			}
		}
		for _, lim := range g.limits {
			w("limit", lim.Kind, lim.Phase, fmt.Sprintf("%d/%d", lim.Limit, lim.Observed))
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Manager maintains an atomically swapped immutable Snapshot and consumes F06
// workspace snapshots/change events. It never discovers files or watches the
// filesystem itself and keeps no persistent/disk cache.
type Manager struct {
	fsys     workspace.FileSystem
	opts     Options
	updateMu sync.Mutex
	mu       sync.RWMutex
	snap     *Snapshot
}

// NewManager creates a load-graph manager. Initial Current is nil until Build
// or Update is called.
func NewManager(fsys workspace.FileSystem, opts Options) *Manager {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	return &Manager{fsys: fsys, opts: opts.normalized()}
}

// Current returns the current immutable snapshot pointer (race-safe).
func (m *Manager) Current() *Snapshot {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snap
}

// Build performs an initial full build from an F06 workspace snapshot.
func (m *Manager) Build(ctx context.Context, ws workspace.Snapshot) (*Snapshot, error) {
	if m == nil {
		return nil, fmt.Errorf("loadgraph: nil manager")
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	snap, err := buildSnapshotWithReuse(ctx, m.fsys, ws, m.opts, nil, nil, true)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.snap = snap
	m.mu.Unlock()
	return snap, nil
}

// Update consumes F06 change events and rebuilds only affected roots, reusing
// unchanged immutable graphs. It returns the new snapshot and sorted rebuilt
// root keys.
func (m *Manager) Update(ctx context.Context, ws workspace.Snapshot, events []workspace.Event) (*Snapshot, []string, error) {
	if m == nil {
		return nil, nil, fmt.Errorf("loadgraph: nil manager")
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	prev := m.Current()
	dirty, dirtyAll := dirtyRootsForEvents(prev, ws, events)
	snap, err := buildSnapshotWithReuse(ctx, m.fsys, ws, m.opts, prev, dirty, dirtyAll)
	if err != nil {
		return nil, nil, err
	}
	var rebuilt []string
	for _, g := range snap.graphs {
		if prev == nil || dirtyAll || dirty[g.root] {
			rebuilt = append(rebuilt, g.root)
		} else if old, ok := prev.graphByRoot[g.root]; !ok || old != g {
			rebuilt = append(rebuilt, g.root)
		}
	}
	sort.Strings(rebuilt)
	m.mu.Lock()
	m.snap = snap
	m.mu.Unlock()
	return snap, rebuilt, nil
}

// Rebuild performs a full rebuild from a fresh F06 snapshot and swaps it.
func (m *Manager) Rebuild(ctx context.Context, ws workspace.Snapshot) (*Snapshot, error) {
	if m == nil {
		return nil, fmt.Errorf("loadgraph: nil manager")
	}
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	snap, err := buildSnapshotWithReuse(ctx, m.fsys, ws, m.opts, nil, nil, true)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.snap = snap
	m.mu.Unlock()
	return snap, nil
}

func dirtyRootsForEvents(prev *Snapshot, ws workspace.Snapshot, events []workspace.Event) (map[string]bool, bool) {
	dirty := map[string]bool{}
	if prev == nil {
		return dirty, true
	}
	prevRoots := map[string]workspace.GameRoot{}
	for _, gr := range prev.gameRoots {
		prevRoots[gr.Root] = gr
	}
	nextRoots := map[string]workspace.GameRoot{}
	for _, gr := range ws.GameRoots {
		nextRoots[workspace.CanonicalAbsolute(gr.Root)] = gr
	}
	if len(prevRoots) != len(nextRoots) || !sameGameRoots(prevRoots, nextRoots) {
		return dirty, true
	}
	wsRoots := append([]string(nil), ws.WorkspaceRoots...)
	sort.Strings(wsRoots)
	if !reflect.DeepEqual(prev.workspaceRoots, append([]string(nil), wsRoots...)) {
		return dirty, true
	}
	if len(events) == 0 {
		if prev.workspaceRevision != ws.Revision {
			return dirty, true
		}
		return dirty, false
	}
	roots := make([]string, 0, len(nextRoots))
	for r := range nextRoots {
		roots = append(roots, r)
	}
	sort.Strings(roots)
	markPath := func(p string) bool {
		if p == "" {
			return false
		}
		abs := workspace.CanonicalAbsolute(p)
		matched := false
		for _, root := range roots {
			if workspace.IsWithin(root, abs) {
				dirty[root] = true
				matched = true
			}
		}
		// fallback graphs keyed by their roots
		for _, g := range prev.graphs {
			if g.noGameRoot && g.root != "" && workspace.IsWithin(g.root, abs) {
				dirty[g.root] = true
				matched = true
			}
		}
		return matched
	}
	for _, ev := range events {
		switch ev.Kind {
		case workspace.EventRootChanged, workspace.EventWorkspaceChanged, workspace.EventConfigChanged:
			return dirty, true
		}
		matched := markPath(ev.Path)
		if ev.OldPath != "" {
			if markPath(ev.OldPath) {
				matched = true
			}
		}
		if !matched {
			// Unknown/unmapped change: conservatively rebuild all roots.
			return dirty, true
		}
	}
	return dirty, false
}

func sameGameRoots(a, b map[string]workspace.GameRoot) bool {
	for root, ga := range a {
		gb, ok := b[root]
		if !ok || ga.Status != gb.Status || ga.Marker != gb.Marker || ga.SDKRoot != gb.SDKRoot {
			return false
		}
	}
	return true
}
