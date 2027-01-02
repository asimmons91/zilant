package loadgraph

import (
	"context"
	"sort"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

// LoadGraph is one immutable per-game-root (or explicit fallback) load graph.
// Its data fields are unexported; all query methods return defensive copies.
type LoadGraph struct {
	root                      string
	scopeKind                 workspace.ScopeKind
	rootStatus                string
	marker                    string
	noGameRoot                bool
	partial                   bool
	profileID                 string
	profileVersion            string
	profileConfidence         string
	exactProfile              bool
	versionSensitive          bool
	boot                      BootRoot
	explicitTests             []ExplicitTestRoot
	files                     []FileNode
	calls                     []CallRecord
	edges                     []Edge
	bootReachable             []workspace.FileID
	combinedReachable         []workspace.FileID
	conditionalCandidateFiles []workspace.FileID
	limits                    []LimitStatus
	coverage                  CoverageReport

	nodeByID           map[string]FileNode
	callByID           map[string]CallRecord
	callsBySource      map[string][]CallRecord
	edgesByCall        map[string][]Edge
	edgesBySource      map[string][]Edge
	bootReachMap       map[string]bool
	explicitReach      map[string]map[string]bool
	conditionalTargets map[string]bool
}

type buildLimits struct {
	items map[string]LimitStatus
}

func newBuildLimits() *buildLimits { return &buildLimits{items: map[string]LimitStatus{}} }

func (l *buildLimits) add(kind string, limit, observed int, phase string) {
	if existing, ok := l.items[kind]; ok {
		if observed > existing.Observed {
			existing.Observed = observed
		}
		l.items[kind] = existing
		return
	}
	l.items[kind] = LimitStatus{Kind: kind, Limit: limit, Observed: observed, Phase: phase}
}

func (l *buildLimits) list() []LimitStatus {
	if l == nil || len(l.items) == 0 {
		return nil
	}
	out := make([]LimitStatus, 0, len(l.items))
	for _, item := range l.items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Phase < out[j].Phase
	})
	return out
}

func fileIDKey(id workspace.FileID) string { return id.String() }

func fileIDLess(a, b workspace.FileID) bool { return a.String() < b.String() }

func sortFileIDs(ids []workspace.FileID) []workspace.FileID {
	out := append([]workspace.FileID(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return fileIDLess(out[i], out[j]) })
	return out
}

func uniqueFileIDs(ids []workspace.FileID) []workspace.FileID {
	if len(ids) == 0 {
		return nil
	}
	sorted := sortFileIDs(ids)
	out := sorted[:0]
	for i, id := range sorted {
		if i == 0 || id != sorted[i-1] {
			out = append(out, id)
		}
	}
	return out
}

func sortedKeysString(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedLimits(limits map[string]LimitStatus) []LimitStatus {
	if len(limits) == 0 {
		return nil
	}
	out := make([]LimitStatus, 0, len(limits))
	for _, l := range limits {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

func newBaseGraph(opts Options) (*LoadGraph, profileInfo) {
	profile := resolveProfile(opts)
	return &LoadGraph{
		profileID:         profile.id,
		profileVersion:    profile.version,
		profileConfidence: profile.confidence,
		exactProfile:      profile.exact,
		versionSensitive:  profile.versionSensitive,
	}, profile
}

func buildGameGraph(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, gr workspace.GameRoot, nestedRoots []string, opts Options, limits *buildLimits) (*LoadGraph, error) {
	g, profile := newBaseGraph(opts)
	g.root = workspace.CanonicalAbsolute(gr.Root)
	g.scopeKind = workspace.ScopeGameRoot
	g.rootStatus = string(gr.Status)
	g.marker = gr.Marker
	if opts.Layout == nil {
		layout := workspace.DefaultLayout()
		switch {
		case opts.Registry != nil:
			layout = workspace.LayoutFromRegistry(opts.Registry)
		}
		opts.Layout = &layout
	}
	layout := *opts.Layout
	var records []workspace.FileRecord
	recordByID := map[string]workspace.FileRecord{}
	for idx, rec := range ws.Files {
		if idx&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if rec.ID.Scope.Kind != workspace.ScopeGameRoot || rec.ID.Scope.Root != g.root {
			continue
		}
		abs := rec.AbsPath
		if abs == "" {
			abs = workspace.JoinCanonical(g.root, rec.ID.Path)
		}
		nested := false
		for _, nr := range nestedRoots {
			if nr == g.root || nr == "" {
				continue
			}
			// Exclude files owned by a game root strictly nested under this root;
			// a parent root containing this graph's root must not shadow it.
			if workspace.IsWithin(g.root, nr) && workspace.IsWithin(nr, abs) {
				nested = true
				break
			}
		}
		if nested {
			continue
		}
		records = append(records, rec)
		recordByID[fileIDKey(rec.ID)] = rec
	}
	sort.SliceStable(records, func(i, j int) bool { return fileIDLess(records[i].ID, records[j].ID) })
	if len(records) > opts.MaxFiles {
		limits.add("files", opts.MaxFiles, len(records), "discovery")
		records = records[:opts.MaxFiles]
	}
	for fileIdx, rec := range records {
		if fileIdx&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		g.files = append(g.files, nodeFromRecord(rec, layout))
	}
	g.nodeByID = make(map[string]FileNode, len(g.files))
	for _, node := range g.files {
		g.nodeByID[fileIDKey(node.ID)] = node
	}
	resolver := NewResolver(g.files)
	g.boot = determineBootRoot(gr, g.files)
	explicitTests, err := resolveExplicitTests(ctx, resolver, opts.ExplicitTests, &g.files)
	if err != nil {
		return nil, err
	}
	g.explicitTests = explicitTests
	for i := range g.files {
		g.nodeByID[fileIDKey(g.files[i].ID)] = g.files[i]
	}
	// Parse only Ruby source files. .rbc is never parsed or read as source.
	parseOpts := opts.Parser
	parseOpts.Profile = profile.profile
	parseErrors := 0
	skippedParseFiles := 0
	observedCalls := 0
	maxCallsExceeded := false
	for i := range g.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		node := &g.files[i]
		rec := recordByID[fileIDKey(node.ID)]
		if node.Compiled {
			node.ParseStatus = ParseCompiledTarget
			continue
		}
		if !node.RubySource {
			node.ParseStatus = ParseNotApplicable
			continue
		}
		abs := rec.AbsPath
		if abs == "" {
			abs = workspace.JoinCanonical(g.root, node.ID.Path)
		}
		if !workspace.IsWithin(g.root, abs) || (rec.Symlink != "" && !workspace.IsWithinResolved(fsys, g.root, abs)) {
			node.ParseStatus = ParseOutOfScope
			continue
		}
		if parseErrors >= opts.MaxParseErrors {
			node.ParseStatus = ParseSkippedLimit
			skippedParseFiles++
			continue
		}
		src, err := fsys.ReadFile(abs)
		if err != nil {
			node.ParseStatus = ParseReadError
			continue
		}
		res, err := parser.Parse(ctx, src, parseOpts)
		if err != nil {
			return nil, err
		}
		node.SourceSHA256 = res.SourceSHA256
		if res.LimitExceeded() {
			node.ParseStatus = ParseLimitExceeded
			limits.add("parse-limit", 1, 1, "parse")
			continue
		}
		if hasInvalidUTF8(res.Diagnostics) {
			node.ParseStatus = ParseInvalidUTF8
			node.ParseErrors = countErrorDiagnostics(res.Diagnostics)
			parseErrors++
			continue
		}
		if !res.FullyParsed {
			node.ParseStatus = ParseMalformed
			node.ParseErrors = countErrorDiagnostics(res.Diagnostics)
			parseErrors++
		} else {
			node.ParseStatus = ParseParsed
		}
		extracted, err := extractCallsContext(ctx, node.ID, res)
		if err != nil {
			return nil, err
		}
		for _, call := range extracted {
			observedCalls++
			if len(g.calls) < opts.MaxCalls {
				g.calls = append(g.calls, call)
			} else {
				maxCallsExceeded = true
			}
		}
	}
	if maxCallsExceeded {
		limits.add("calls", opts.MaxCalls, observedCalls, "extract")
	}
	if parseErrors+skippedParseFiles > opts.MaxParseErrors {
		limits.add("parse-errors", opts.MaxParseErrors, parseErrors+skippedParseFiles, "parse")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Resolve extracted calls against exact-case F06 indexed paths.
	for i := range g.calls {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if g.calls[i].Status != CallExtracted {
			continue
		}
		r := resolver.Resolve(g.calls[i].RawPath, g.calls[i].Callee, g.calls[i].Source.Path)
		g.calls[i].Resolution = &r
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g.rebuildCallIndexes()
	// Reachability per root context.
	g.callsBySource = map[string][]CallRecord{}
	for _, call := range g.calls {
		g.callsBySource[fileIDKey(call.Source)] = append(g.callsBySource[fileIDKey(call.Source)], call)
	}
	for k := range g.callsBySource {
		sortCallRecords(g.callsBySource[k])
	}
	g.bootReachMap = map[string]bool{}
	g.explicitReach = map[string]map[string]bool{}
	if g.boot.HasSelected {
		reach, depthHit, depthObserved, err := g.bfsReach(ctx, g.boot.Selected, opts.MaxReachabilityDepth)
		if err != nil {
			return nil, err
		}
		g.bootReachMap = reach
		if depthHit {
			limits.add("depth", opts.MaxReachabilityDepth, depthObserved, "reachability")
		}
		var ids []workspace.FileID
		for key := range reach {
			if node, ok := g.nodeByID[key]; ok {
				ids = append(ids, node.ID)
			}
		}
		g.bootReachable = sortFileIDs(ids)
	}
	combined := map[string]bool{}
	for _, id := range g.bootReachable {
		combined[fileIDKey(id)] = true
	}
	for i := range g.explicitTests {
		root := &g.explicitTests[i]
		if !root.HasTarget || (root.Status != TargetResolved && root.Status != TargetCompiledTarget) {
			continue
		}
		reach, depthHit, depthObserved, err := g.bfsReach(ctx, root.Target, opts.MaxReachabilityDepth)
		if err != nil {
			return nil, err
		}
		g.explicitReach[root.ContextID] = reach
		if depthHit {
			limits.add("depth", opts.MaxReachabilityDepth, depthObserved, "reachability")
		}
		var ids []workspace.FileID
		for key := range reach {
			if node, ok := g.nodeByID[key]; ok {
				ids = append(ids, node.ID)
				combined[key] = true
			}
		}
		root.Reachable = sortFileIDs(ids)
	}
	var combinedIDs []workspace.FileID
	for key := range combined {
		if node, ok := g.nodeByID[key]; ok {
			combinedIDs = append(combinedIDs, node.ID)
		}
	}
	g.combinedReachable = sortFileIDs(combinedIDs)
	// Edges + conditional candidates.
	sortedCalls := append([]CallRecord(nil), g.calls...)
	sort.SliceStable(sortedCalls, func(i, j int) bool {
		if sortedCalls[i].Source != sortedCalls[j].Source {
			return fileIDLess(sortedCalls[i].Source, sortedCalls[j].Source)
		}
		if sortedCalls[i].Span.Start != sortedCalls[j].Span.Start {
			return sortedCalls[i].Span.Start < sortedCalls[j].Span.Start
		}
		if sortedCalls[i].Span.End != sortedCalls[j].Span.End {
			return sortedCalls[i].Span.End < sortedCalls[j].Span.End
		}
		return sortedCalls[i].ID < sortedCalls[j].ID
	})
	maxEdgesExceeded := false
	observedEdges := 0
	for callIdx, call := range sortedCalls {
		if callIdx&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if call.Status != CallExtracted || call.Resolution == nil {
			continue
		}
		r := call.Resolution
		if !r.HasTarget || (r.Status != TargetResolved && r.Status != TargetCompiledTarget) {
			continue
		}
		addEdge := func(e Edge) {
			observedEdges++
			if len(g.edges) < opts.MaxEdges {
				g.edges = append(g.edges, e)
			} else {
				maxEdgesExceeded = true
			}
		}
		if call.Unconditional {
			added := false
			if g.boot.HasSelected && g.bootReachMap[fileIDKey(call.Source)] {
				addEdge(Edge{
					ID: "edge|confirmed-boot|boot|" + call.ID, Kind: EdgeConfirmedBoot,
					RootContext: "boot", RootContexts: []string{"boot"},
					Source: call.Source, Target: r.TargetID, CallID: call.ID, Span: call.Span,
					Callee: call.Callee, TargetStatus: r.Status,
				})
				added = true
			}
			for _, root := range g.explicitTests {
				if !root.HasTarget {
					continue
				}
				reach := g.explicitReach[root.ContextID]
				if reach == nil || !reach[fileIDKey(call.Source)] {
					continue
				}
				addEdge(Edge{
					ID:   "edge|confirmed-explicit-test|" + root.ContextID + "|" + call.ID,
					Kind: EdgeConfirmedExplicitTest, RootContext: root.ContextID,
					RootContexts: []string{root.ContextID}, Source: call.Source, Target: r.TargetID,
					CallID: call.ID, Span: call.Span, Callee: call.Callee, TargetStatus: r.Status,
				})
				added = true
			}
			if !added {
				addEdge(Edge{
					ID: "edge|conditional-candidate|" + call.ID, Kind: EdgeConditionalCandidate,
					Source: call.Source, Target: r.TargetID, CallID: call.ID, Span: call.Span,
					Callee: call.Callee, TargetStatus: r.Status, Reason: "source-not-root-reachable",
					ContextReasons: append([]string(nil), call.ContextReasons...),
				})
			}
		} else {
			rootCtxs := g.reachableRootContexts(call.Source)
			addEdge(Edge{
				ID: "edge|conditional-candidate|" + call.ID, Kind: EdgeConditionalCandidate,
				RootContexts: rootCtxs, Source: call.Source, Target: r.TargetID, CallID: call.ID,
				Span: call.Span, Callee: call.Callee, TargetStatus: r.Status,
				Reason: "conditional-context", ContextReasons: append([]string(nil), call.ContextReasons...),
			})
		}
	}
	if maxEdgesExceeded {
		limits.add("edges", opts.MaxEdges, observedEdges, "graph")
	}
	sort.SliceStable(g.edges, func(i, j int) bool {
		if g.edges[i].Source != g.edges[j].Source {
			return fileIDLess(g.edges[i].Source, g.edges[j].Source)
		}
		if g.edges[i].Span.Start != g.edges[j].Span.Start {
			return g.edges[i].Span.Start < g.edges[j].Span.Start
		}
		if g.edges[i].Span.End != g.edges[j].Span.End {
			return g.edges[i].Span.End < g.edges[j].Span.End
		}
		if g.edges[i].Kind != g.edges[j].Kind {
			return g.edges[i].Kind < g.edges[j].Kind
		}
		if g.edges[i].RootContext != g.edges[j].RootContext {
			return g.edges[i].RootContext < g.edges[j].RootContext
		}
		return g.edges[i].ID < g.edges[j].ID
	})
	g.conditionalTargets = map[string]bool{}
	var condFiles []workspace.FileID
	for _, e := range g.edges {
		if e.Kind != EdgeConditionalCandidate {
			continue
		}
		key := fileIDKey(e.Target)
		if !g.conditionalTargets[key] {
			g.conditionalTargets[key] = true
			condFiles = append(condFiles, e.Target)
		}
	}
	g.conditionalCandidateFiles = sortFileIDs(condFiles)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g.limits = limits.list()
	g.partial = len(g.limits) > 0
	g.rebuildEdgeIndexes()
	// Refresh node map after parse/role mutations.
	for _, node := range g.files {
		g.nodeByID[fileIDKey(node.ID)] = node
	}
	cov, err := computeCoverage(ctx, g)
	if err != nil {
		return nil, err
	}
	g.coverage = cov
	return g, nil
}

func buildFallbackGraph(ctx context.Context, root string, scopeKind workspace.ScopeKind, records []workspace.FileRecord, opts Options, limits *buildLimits) (*LoadGraph, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g, _ := newBaseGraph(opts)
	g.root = workspace.CanonicalAbsolute(root)
	g.scopeKind = scopeKind
	g.noGameRoot = true
	g.rootStatus = string(scopeKind)
	if scopeKind == workspace.ScopeSingleFile {
		g.boot.Status = BootRootSingleFile
	} else {
		g.boot.Status = BootRootNoGameRoot
	}
	g.boot.Reason = "no confirmed game root; no project-wide load graph invented"
	layout := workspace.DefaultLayout()
	if opts.Layout != nil {
		layout = *opts.Layout
	} else if opts.Registry != nil {
		layout = workspace.LayoutFromRegistry(opts.Registry)
	}
	sort.SliceStable(records, func(i, j int) bool { return fileIDLess(records[i].ID, records[j].ID) })
	if len(records) > opts.MaxFiles {
		limits.add("files", opts.MaxFiles, len(records), "discovery")
		records = records[:opts.MaxFiles]
	}
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		node := nodeFromRecord(rec, layout)
		if node.RubySource {
			node.ParseStatus = ParseNotIndexedNoRoot
		} else if node.Compiled {
			node.ParseStatus = ParseCompiledTarget
		} else {
			node.ParseStatus = ParseNotApplicable
		}
		g.files = append(g.files, node)
	}
	g.nodeByID = make(map[string]FileNode, len(g.files))
	for _, node := range g.files {
		g.nodeByID[fileIDKey(node.ID)] = node
	}
	// Preserve explicit-test inputs as unresolved/no-game-root statuses without
	// inventing project-wide edges.
	raws := append([]string(nil), opts.ExplicitTests...)
	sort.Strings(raws)
	for _, raw := range dedupeStrings(raws) {
		g.explicitTests = append(g.explicitTests, ExplicitTestRoot{
			ContextID: "explicit-test:" + raw, RawPath: raw, RawPaths: []string{raw},
			Status: TargetUnknown, HasTarget: false, Reason: "no-game-root",
		})
	}
	g.callsBySource = map[string][]CallRecord{}
	g.edgesByCall = map[string][]Edge{}
	g.edgesBySource = map[string][]Edge{}
	g.bootReachMap = map[string]bool{}
	g.explicitReach = map[string]map[string]bool{}
	g.conditionalTargets = map[string]bool{}
	g.limits = limits.list()
	g.partial = len(g.limits) > 0
	cov, err := computeCoverage(ctx, g)
	if err != nil {
		return nil, err
	}
	g.coverage = cov
	return g, nil
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func determineBootRoot(gr workspace.GameRoot, files []FileNode) BootRoot {
	br := BootRoot{}
	hasRB := false
	hasRBC := false
	var rbID, rbcID workspace.FileID
	for _, node := range files {
		if node.Role != workspace.RoleBootEntry {
			continue
		}
		switch node.ID.Path {
		case "app/main.rb":
			hasRB = true
			rbID = node.ID
			br.Candidates = append(br.Candidates, node.ID.Path)
		case "app/main.rbc":
			hasRBC = true
			rbcID = node.ID
			br.Candidates = append(br.Candidates, node.ID.Path)
		}
	}
	sort.Strings(br.Candidates)
	br.DualPresent = hasRB && hasRBC
	if gr.Status == workspace.RootCandidateMissingEntry {
		br.Status = BootRootCandidateMissingEntry
		br.Reason = "candidate game root missing boot entry"
		return br
	}
	if gr.Status != workspace.RootConfirmed {
		br.Status = BootRootMissing
		br.Reason = "game root not confirmed"
		return br
	}
	br.Status = BootRootConfirmed
	if hasRBC {
		br.Selected = rbcID
		br.HasSelected = true
		br.Compiled = true
		if hasRB {
			br.Reason = "dual-boot-entries-rbc-preferred"
		}
		return br
	}
	if hasRB {
		br.Selected = rbID
		br.HasSelected = true
		return br
	}
	br.Status = BootRootUnindexed
	br.Reason = "confirmed game root has no indexed boot-entry file"
	return br
}

func resolveExplicitTests(ctx context.Context, resolver *Resolver, raws []string, files *[]FileNode) ([]ExplicitTestRoot, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	sorted := append([]string(nil), raws...)
	sort.Strings(sorted)
	sorted = dedupeStrings(sorted)
	nodeIndex := map[string]int{}
	for i := range *files {
		nodeIndex[fileIDKey((*files)[i].ID)] = i
	}
	byContext := map[string]*ExplicitTestRoot{}
	var missing []*ExplicitTestRoot
	for rawIdx, raw := range sorted {
		if rawIdx&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		res := resolver.Resolve(raw, CalleeRequire, "")
		if res.HasTarget && (res.Status == TargetResolved || res.Status == TargetCompiledTarget) {
			ctx := "explicit-test:" + res.TargetPath
			root := byContext[ctx]
			if root == nil {
				root = &ExplicitTestRoot{
					ContextID: ctx, RawPath: raw, RawPaths: []string{raw},
					Status: res.Status, Target: res.TargetID, HasTarget: true,
				}
				byContext[ctx] = root
			} else {
				root.RawPaths = append(root.RawPaths, raw)
				if raw < root.RawPath {
					root.RawPath = raw
				}
			}
			if idx, ok := nodeIndex[fileIDKey(res.TargetID)]; ok {
				(*files)[idx].ExplicitTest = true
			}
		} else {
			missing = append(missing, &ExplicitTestRoot{
				ContextID: "explicit-test-missing:" + raw, RawPath: raw, RawPaths: []string{raw},
				Status: res.Status, HasTarget: false, Reason: res.Reason,
			})
		}
	}
	out := make([]ExplicitTestRoot, 0, len(byContext)+len(missing))
	for _, root := range byContext {
		sort.Strings(root.RawPaths)
		root.RawPaths = dedupeStrings(root.RawPaths)
		if root.RawPath == "" && len(root.RawPaths) > 0 {
			root.RawPath = root.RawPaths[0]
		}
		out = append(out, *root)
	}
	for _, root := range missing {
		out = append(out, *root)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ContextID != out[j].ContextID {
			return out[i].ContextID < out[j].ContextID
		}
		return out[i].RawPath < out[j].RawPath
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (g *LoadGraph) rebuildCallIndexes() {
	g.callByID = make(map[string]CallRecord, len(g.calls))
	for _, call := range g.calls {
		g.callByID[call.ID] = call
	}
}

func (g *LoadGraph) rebuildEdgeIndexes() {
	g.edgesByCall = map[string][]Edge{}
	g.edgesBySource = map[string][]Edge{}
	for _, e := range g.edges {
		ec := e.clone()
		g.edgesByCall[e.CallID] = append(g.edgesByCall[e.CallID], ec)
		g.edgesBySource[fileIDKey(e.Source)] = append(g.edgesBySource[fileIDKey(e.Source)], ec)
	}
	for k := range g.edgesByCall {
		sortEdges(g.edgesByCall[k])
	}
	for k := range g.edgesBySource {
		sortEdges(g.edgesBySource[k])
	}
}

func sortEdges(edges []Edge) {
	sort.SliceStable(edges, func(i, j int) bool {
		if edges[i].Span.Start != edges[j].Span.Start {
			return edges[i].Span.Start < edges[j].Span.Start
		}
		if edges[i].Span.End != edges[j].Span.End {
			return edges[i].Span.End < edges[j].Span.End
		}
		if edges[i].Kind != edges[j].Kind {
			return edges[i].Kind < edges[j].Kind
		}
		if edges[i].RootContext != edges[j].RootContext {
			return edges[i].RootContext < edges[j].RootContext
		}
		return edges[i].ID < edges[j].ID
	})
}

func (g *LoadGraph) reachableRootContexts(source workspace.FileID) []string {
	var out []string
	if g.boot.HasSelected && g.bootReachMap[fileIDKey(source)] {
		out = append(out, "boot")
	}
	for _, root := range g.explicitTests {
		if !root.HasTarget {
			continue
		}
		if reach := g.explicitReach[root.ContextID]; reach != nil && reach[fileIDKey(source)] {
			out = append(out, root.ContextID)
		}
	}
	sort.Strings(out)
	return out
}

func (g *LoadGraph) bfsReach(ctx context.Context, start workspace.FileID, maxDepth int) (map[string]bool, bool, int, error) {
	visited := map[string]bool{fileIDKey(start): true}
	if _, ok := g.nodeByID[fileIDKey(start)]; !ok {
		return visited, false, 0, nil
	}
	type item struct {
		id    workspace.FileID
		depth int
	}
	queue := []item{{id: start, depth: 0}}
	depthHit := false
	depthObserved := 0
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, false, 0, err
		}
		cur := queue[0]
		queue = queue[1:]
		calls := g.callsBySource[fileIDKey(cur.id)]
		for callIdx, call := range calls {
			if callIdx&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, false, 0, err
				}
			}
			if call.Status != CallExtracted || !call.Unconditional || call.Resolution == nil {
				continue
			}
			r := call.Resolution
			if !r.HasTarget || (r.Status != TargetResolved && r.Status != TargetCompiledTarget) {
				continue
			}
			targetKey := fileIDKey(r.TargetID)
			if visited[targetKey] {
				continue
			}
			nextDepth := cur.depth + 1
			if nextDepth > maxDepth {
				depthHit = true
				if nextDepth > depthObserved {
					depthObserved = nextDepth
				}
				continue
			}
			if _, ok := g.nodeByID[targetKey]; !ok {
				continue
			}
			visited[targetKey] = true
			queue = append(queue, item{id: r.TargetID, depth: nextDepth})
		}
	}
	return visited, depthHit, depthObserved, nil
}

func countErrorDiagnostics(diags []diag.Diagnostic) int {
	n := 0
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			n++
		}
	}
	return n
}

func computeCoverage(ctx context.Context, g *LoadGraph) (CoverageReport, error) {
	if err := ctx.Err(); err != nil {
		return CoverageReport{}, err
	}
	cov := CoverageReport{
		Root: g.root, RootStatus: g.rootStatus,
		ProfileID: g.profileID, ProfileVersion: g.profileVersion,
		ProfileConfidence: g.profileConfidence, ExactProfile: g.exactProfile,
		VersionSensitive: g.versionSensitive, NoGameRoot: g.noGameRoot, Partial: g.partial,
		Files: len(g.files),
	}
	roleKeys := []workspace.Role{
		workspace.RoleBootEntry, workspace.RoleConditionalSpecial, workspace.RoleAutoTest,
		workspace.RoleExplicitTest, workspace.RoleOrdinary, workspace.RoleRBS,
		workspace.RoleHLSL, workspace.RoleConfig, workspace.RoleProjectConfig,
		workspace.RoleConfigExample, workspace.RoleMarker, workspace.RoleNativeExtension,
		workspace.RoleAsset, workspace.RoleDataFile, workspace.RoleUnknown,
	}
	cov.Roles = map[string]int{}
	for _, r := range roleKeys {
		cov.Roles[string(r)] = 0
	}
	cov.ParseStatuses = map[string]int{}
	for _, s := range allParseStatuses() {
		cov.ParseStatuses[string(s)] = 0
	}
	for fileIdx, node := range g.files {
		if fileIdx&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return CoverageReport{}, err
			}
		}
		if node.RubySource {
			cov.RubyFiles++
		}
		cov.Roles[string(node.EffectiveRole())]++
		cov.ParseStatuses[string(node.ParseStatus)]++
	}
	cov.Calls = len(g.calls)
	cov.CallsByStatus = map[string]int{}
	for _, s := range allCallStatuses() {
		cov.CallsByStatus[string(s)] = 0
	}
	cov.CallsByCallee = map[string]int{CalleeRequire: 0, CalleeRequireRelative: 0}
	cov.Resolutions = map[string]int{}
	for _, s := range allTargetStatuses() {
		cov.Resolutions[string(s)] = 0
	}
	for callIdx, call := range g.calls {
		if callIdx&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return CoverageReport{}, err
			}
		}
		cov.CallsByStatus[string(call.Status)]++
		cov.CallsByCallee[call.Callee]++
		if call.Unconditional {
			cov.UnconditionalCalls++
		} else {
			cov.ConditionalCalls++
		}
		if call.Resolution != nil {
			cov.Resolutions[string(call.Resolution.Status)]++
		}
	}
	cov.Edges = len(g.edges)
	cov.EdgesByKind = map[string]int{
		string(EdgeConfirmedBoot): 0, string(EdgeConfirmedExplicitTest): 0,
		string(EdgeConditionalCandidate): 0,
	}
	for edgeIdx, e := range g.edges {
		if edgeIdx&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return CoverageReport{}, err
			}
		}
		cov.EdgesByKind[string(e.Kind)]++
	}
	cov.BootReachable = len(g.bootReachable)
	explicitUnion := map[string]bool{}
	for _, root := range g.explicitTests {
		for _, id := range root.Reachable {
			explicitUnion[fileIDKey(id)] = true
		}
	}
	cov.ExplicitTestReachable = len(explicitUnion)
	cov.CombinedReachable = len(g.combinedReachable)
	cov.ConditionalCandidateFiles = len(g.conditionalCandidateFiles)
	cov.Limits = append([]LimitStatus(nil), g.limits...)
	if err := ctx.Err(); err != nil {
		return CoverageReport{}, err
	}
	return cov, nil
}

// Root returns the canonical game-root (or fallback) root path.
func (g *LoadGraph) Root() string {
	if g == nil {
		return ""
	}
	return g.root
}

// ScopeKind returns the F06 scope kind for this graph.
func (g *LoadGraph) ScopeKind() workspace.ScopeKind {
	if g == nil {
		return ""
	}
	return g.scopeKind
}

// RootStatus returns the F06 game-root status or fallback-kind label.
func (g *LoadGraph) RootStatus() string {
	if g == nil {
		return ""
	}
	return g.rootStatus
}

// Marker returns the F06 game-root marker, when any.
func (g *LoadGraph) Marker() string {
	if g == nil {
		return ""
	}
	return g.marker
}

// NoGameRoot reports an explicit workspace-fallback/single-file graph without
// invented project edges.
func (g *LoadGraph) NoGameRoot() bool { return g != nil && g.noGameRoot }

// Partial reports whether a deterministic internal limit was hit.
func (g *LoadGraph) Partial() bool { return g != nil && g.partial }

// Profile returns the profile identity/confidence provenance used for parsing.
func (g *LoadGraph) Profile() (id, version, confidence string, exact, versionSensitive bool) {
	if g == nil {
		return "", "", "", false, false
	}
	return g.profileID, g.profileVersion, g.profileConfidence, g.exactProfile, g.versionSensitive
}

// BootRoot returns a defensive copy of boot-root metadata.
func (g *LoadGraph) BootRoot() BootRoot {
	if g == nil {
		return BootRoot{}
	}
	return g.boot.clone()
}

// ExplicitTestRoots returns defensive copies of explicit-test root metadata.
func (g *LoadGraph) ExplicitTestRoots() []ExplicitTestRoot {
	if g == nil || len(g.explicitTests) == 0 {
		return nil
	}
	out := make([]ExplicitTestRoot, len(g.explicitTests))
	for i, r := range g.explicitTests {
		out[i] = r.clone()
	}
	return out
}

// Files returns defensive copies of all discovered file nodes in ID order.
func (g *LoadGraph) Files() []FileNode {
	if g == nil || len(g.files) == 0 {
		return nil
	}
	return append([]FileNode(nil), g.files...)
}

// RubyFiles returns Ruby source file nodes (excluding .rbc compiled markers).
func (g *LoadGraph) RubyFiles() []FileNode {
	if g == nil {
		return nil
	}
	var out []FileNode
	for _, n := range g.files {
		if n.RubySource {
			out = append(out, n)
		}
	}
	return out
}

// File returns one file node by canonical F06 ID.
func (g *LoadGraph) File(id workspace.FileID) (FileNode, bool) {
	if g == nil {
		return FileNode{}, false
	}
	n, ok := g.nodeByID[fileIDKey(id)]
	return n, ok
}

// FilesByRole returns nodes matching a design role. For explicit-test it
// returns caller-supplied contextual roots; other roles match preserved F06
// base roles.
func (g *LoadGraph) FilesByRole(role workspace.Role) []FileNode {
	if g == nil {
		return nil
	}
	var out []FileNode
	for _, n := range g.files {
		if role == workspace.RoleExplicitTest {
			if n.ExplicitTest {
				out = append(out, n)
			}
			continue
		}
		if n.Role == role {
			out = append(out, n)
		}
	}
	return out
}

// Calls returns defensive copies of all call records in deterministic order.
func (g *LoadGraph) Calls() []CallRecord {
	if g == nil || len(g.calls) == 0 {
		return nil
	}
	out := make([]CallRecord, len(g.calls))
	for i, c := range g.calls {
		out[i] = c.clone()
	}
	return out
}

// Call returns one call record by deterministic call ID.
func (g *LoadGraph) Call(id string) (CallRecord, bool) {
	if g == nil {
		return CallRecord{}, false
	}
	c, ok := g.callByID[id]
	if !ok {
		return CallRecord{}, false
	}
	return c.clone(), true
}

// CallsForFile returns call records originating in one file.
func (g *LoadGraph) CallsForFile(id workspace.FileID) []CallRecord {
	if g == nil {
		return nil
	}
	src := g.callsBySource[fileIDKey(id)]
	out := make([]CallRecord, len(src))
	for i, c := range src {
		out[i] = c.clone()
	}
	return out
}

// CallsAtSpan finds calls whose source span matches exactly.
func (g *LoadGraph) CallsAtSpan(id workspace.FileID, span syntax.Span) []CallRecord {
	if g == nil {
		return nil
	}
	var out []CallRecord
	for _, c := range g.callsBySource[fileIDKey(id)] {
		if c.Span.Start == span.Start && c.Span.End == span.End {
			out = append(out, c.clone())
		}
	}
	return out
}

// SkippedCalls returns unknown/dynamic/unrecognized/bad-argument records.
func (g *LoadGraph) SkippedCalls() []CallRecord {
	if g == nil {
		return nil
	}
	var out []CallRecord
	for _, c := range g.calls {
		if c.Status != CallExtracted {
			out = append(out, c.clone())
		}
	}
	return out
}

// UnresolvedCalls returns extracted static calls whose resolution is not a
// resolved/compiled Ruby target (missing/out-of-root/absolute/unsupported/etc).
func (g *LoadGraph) UnresolvedCalls() []CallRecord {
	if g == nil {
		return nil
	}
	var out []CallRecord
	for _, c := range g.calls {
		if c.Status != CallExtracted || c.Resolution == nil {
			continue
		}
		if c.Resolution.Status == TargetResolved || c.Resolution.Status == TargetCompiledTarget {
			continue
		}
		out = append(out, c.clone())
	}
	return out
}

// Edges returns defensive copies of all edges in deterministic order.
func (g *LoadGraph) Edges() []Edge {
	if g == nil || len(g.edges) == 0 {
		return nil
	}
	out := make([]Edge, len(g.edges))
	for i, e := range g.edges {
		out[i] = e.clone()
	}
	return out
}

// ConfirmedBootEdges returns confirmed boot-root edges.
func (g *LoadGraph) ConfirmedBootEdges() []Edge {
	return g.edgesOfKind(EdgeConfirmedBoot)
}

// ConfirmedExplicitTestEdges returns confirmed explicit-test edges (all roots
// or one root when rootContext is non-empty).
func (g *LoadGraph) ConfirmedExplicitTestEdges(rootContext ...string) []Edge {
	edges := g.edgesOfKind(EdgeConfirmedExplicitTest)
	if len(rootContext) == 0 || rootContext[0] == "" {
		return edges
	}
	filter := rootContext[0]
	var out []Edge
	for _, e := range edges {
		if e.RootContext == filter {
			out = append(out, e)
		}
	}
	return out
}

// ConditionalCandidates returns conditional-candidate edges with reasons.
func (g *LoadGraph) ConditionalCandidates() []Edge {
	return g.edgesOfKind(EdgeConditionalCandidate)
}

func (g *LoadGraph) edgesOfKind(kind EdgeKind) []Edge {
	if g == nil {
		return nil
	}
	var out []Edge
	for _, e := range g.edges {
		if e.Kind == kind {
			out = append(out, e.clone())
		}
	}
	return out
}

// EdgesForCall returns every edge created for one call site.
func (g *LoadGraph) EdgesForCall(callID string) []Edge {
	if g == nil {
		return nil
	}
	src := g.edgesByCall[callID]
	out := make([]Edge, len(src))
	for i, e := range src {
		out[i] = e.clone()
	}
	return out
}

// EdgesForFile returns edges originating in a file.
func (g *LoadGraph) EdgesForFile(id workspace.FileID) []Edge {
	if g == nil {
		return nil
	}
	src := g.edgesBySource[fileIDKey(id)]
	out := make([]Edge, len(src))
	for i, e := range src {
		out[i] = e.clone()
	}
	return out
}

// BootReachable returns confirmed boot-reachable files (empty when no boot root
// is selected; conditional candidates and explicit tests are never included).
func (g *LoadGraph) BootReachable() []workspace.FileID {
	if g == nil {
		return nil
	}
	return append([]workspace.FileID(nil), g.bootReachable...)
}

// ExplicitTestReachable returns confirmed reachable files for one explicit-test
// root identified by raw path, context ID, or target path.
func (g *LoadGraph) ExplicitTestReachable(root string) ([]workspace.FileID, bool) {
	if g == nil {
		return nil, false
	}
	for _, r := range g.explicitTests {
		if r.ContextID == root || r.RawPath == root || r.Target.Path == root {
			return append([]workspace.FileID(nil), r.Reachable...), true
		}
		for _, raw := range r.RawPaths {
			if raw == root {
				return append([]workspace.FileID(nil), r.Reachable...), true
			}
		}
	}
	return nil, false
}

// CombinedReachable returns the sorted union of boot and explicit-test
// reachable files. Boot reachability itself remains separate.
func (g *LoadGraph) CombinedReachable() []workspace.FileID {
	if g == nil {
		return nil
	}
	return append([]workspace.FileID(nil), g.combinedReachable...)
}

// ConditionalCandidateFiles returns resolved targets of conditional candidates.
func (g *LoadGraph) ConditionalCandidateFiles() []workspace.FileID {
	if g == nil {
		return nil
	}
	return append([]workspace.FileID(nil), g.conditionalCandidateFiles...)
}

// Reachability answers per-file reachability/gating without collapsing
// not-reachable, conditional, unknown, and unindexed states.
func (g *LoadGraph) Reachability(id workspace.FileID) ReachabilityInfo {
	if g == nil {
		return ReachabilityInfo{FileID: id, Status: ReachabilityUnindexed}
	}
	node, ok := g.nodeByID[fileIDKey(id)]
	if !ok {
		return ReachabilityInfo{FileID: id, Status: ReachabilityUnindexed}
	}
	info := ReachabilityInfo{
		FileID: id, ParseStatus: node.ParseStatus, EffectiveRole: node.EffectiveRole(),
	}
	key := fileIDKey(id)
	info.BootReachable = g.boot.HasSelected && g.bootReachMap[key]
	for _, root := range g.explicitTests {
		if !root.HasTarget {
			continue
		}
		if reach := g.explicitReach[root.ContextID]; reach != nil && reach[key] {
			info.ExplicitRoots = append(info.ExplicitRoots, root.ContextID)
		}
	}
	sort.Strings(info.ExplicitRoots)
	if info.BootReachable || len(info.ExplicitRoots) > 0 {
		info.Status = ReachabilityReachable
		return info
	}
	if g.conditionalTargets[key] {
		info.Status = ReachabilityConditionalCandidate
		info.Conditional = true
		return info
	}
	if !node.RubySource {
		info.Status = ReachabilityNotApplicable
		return info
	}
	if g.noGameRoot {
		info.Status = ReachabilityUnknown
		return info
	}
	switch node.ParseStatus {
	case ParseMalformed, ParseInvalidUTF8, ParseLimitExceeded, ParseReadError, ParseSkippedLimit, ParseOutOfScope:
		info.Status = ReachabilityUnknown
	default:
		info.Status = ReachabilityNotReachable
	}
	return info
}

// Limits returns deterministic limit statuses for this graph.
func (g *LoadGraph) Limits() []LimitStatus {
	if g == nil {
		return nil
	}
	return append([]LimitStatus(nil), g.limits...)
}

// Coverage returns deterministic role/call/edge/status coverage for this graph.
func (g *LoadGraph) Coverage() CoverageReport {
	if g == nil {
		return CoverageReport{}
	}
	return g.coverage.clone()
}

// GraphSummary returns a stable host-path-free shape used by tests/goldens.
func (g *LoadGraph) GraphSummary() map[string]any {
	if g == nil {
		return nil
	}
	cov := g.Coverage()
	sum := map[string]any{
		"scopeKind":                 string(g.scopeKind),
		"rootStatus":                g.rootStatus,
		"noGameRoot":                g.noGameRoot,
		"partial":                   g.partial,
		"bootRoot":                  g.boot.clone(),
		"explicitTests":             g.ExplicitTestRoots(),
		"files":                     g.Files(),
		"calls":                     g.Calls(),
		"edges":                     g.Edges(),
		"bootReachable":             filePaths(g.bootReachable),
		"combinedReachable":         filePaths(g.combinedReachable),
		"conditionalCandidateFiles": filePaths(g.conditionalCandidateFiles),
		"limits":                    g.Limits(),
		"coverage":                  cov,
	}
	return sum
}

func filePaths(ids []workspace.FileID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Path)
	}
	return out
}
