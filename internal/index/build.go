package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/inlinerbs"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

// Build builds an immutable per-root semantic index set from existing F06
// workspace and F18 load-graph snapshots. If lg is nil, loadgraph.Build is
// called with Options.LoadGraphOptions.
func Build(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, lg *loadgraph.Snapshot, opts Options) (*IndexSet, error) {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if opts.Metadata == nil {
		reg, err := metadata.Default()
		if err != nil {
			return nil, fmt.Errorf("index: load embedded metadata: %w", err)
		}
		opts.Metadata = reg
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
			return nil, err
		}
		lg = built
	}
	return buildIndexSet(ctx, fsys, ws, lg, opts, 0, nil)
}

// BuildWorkspace runs F06 discovery, F18 load graph build, and F19 index build
// against a fresh per-invocation snapshot. Callers that already own F06/F18
// snapshots should call Build directly.
func BuildWorkspace(ctx context.Context, fsys workspace.FileSystem, workspaceRoot string, opts Options) (*IndexSet, error) {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if opts.Metadata == nil {
		reg, err := metadata.Default()
		if err != nil {
			return nil, fmt.Errorf("index: load embedded metadata: %w", err)
		}
		opts.Metadata = reg
	}
	disc := opts.Discovery
	disc.Context = ctx
	var layout workspace.Layout
	if disc.Layout != nil {
		layout = *disc.Layout
	} else {
		layout = workspace.LayoutFromRegistry(opts.Metadata)
		disc.Layout = &layout
	}
	ws, err := workspace.BuildSnapshot(fsys, workspaceRoot, disc)
	if err != nil {
		return nil, err
	}
	lgOpts := opts.LoadGraphOptions
	lgOpts.Registry = opts.Metadata
	if lgOpts.Engine == nil {
		lgOpts.Engine = opts.Engine
	}
	lgOpts.Context = ctx
	if lgOpts.Layout == nil {
		lgOpts.Layout = &layout
	}
	if lgOpts.Discovery.Layout == nil {
		lgOpts.Discovery.Layout = &layout
	}
	if len(lgOpts.Parser.Profile.DivergentSyntax) == 0 && opts.Parser.Profile.ID != "" {
		lgOpts.Parser.Profile = opts.Parser.Profile
	}
	lg, err := loadgraph.Build(ctx, fsys, ws, lgOpts)
	if err != nil {
		return nil, err
	}
	return buildIndexSet(ctx, fsys, ws, lg, opts, 0, nil)
}

func buildIndexSet(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, lg *loadgraph.Snapshot, opts Options, generation uint64, prev *IndexSet) (*IndexSet, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	graphs := lg.Graphs()
	if len(graphs) == 0 {
		// Empty workspace: expose an explicit limited fallback snapshot.
		snap, err := buildEmptyFallbackSnapshot(ctx, ws, opts, generation)
		if err != nil {
			return nil, err
		}
		return finalizeSet(ws, []*IndexSnapshot{snap}, generation), nil
	}
	var snaps []*IndexSnapshot
	multiRoot := len(graphs) > 1
	for _, graph := range graphs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		snap, err := buildSnapshotForGraph(ctx, fsys, ws, graph, opts, generation, multiRoot)
		if err != nil {
			return nil, err
		}
		snaps = append(snaps, snap)
	}
	return finalizeSet(ws, snaps, generation), nil
}

func finalizeSet(ws workspace.Snapshot, snaps []*IndexSnapshot, generation uint64) *IndexSet {
	sort.SliceStable(snaps, func(i, j int) bool { return snaps[i].root < snaps[j].root })
	roots := append([]string(nil), ws.WorkspaceRoots...)
	sort.Strings(roots)
	byRoot := make(map[string]*IndexSnapshot, len(snaps))
	partial := false
	for _, snap := range snaps {
		if _, exists := byRoot[snap.root]; !exists {
			byRoot[snap.root] = snap
		}
		if snap.partial {
			partial = true
		}
	}
	set := &IndexSet{
		workspaceRevision: ws.Revision, workspaceRoots: roots,
		snapshots: snaps, byRoot: byRoot, generation: generation, partial: partial,
	}
	set.revision = combineSetRevision(snaps, roots)
	return set
}

func buildEmptyFallbackSnapshot(ctx context.Context, ws workspace.Snapshot, opts Options, generation uint64) (*IndexSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root := workspace.CanonicalAbsolute(ws.WorkspaceRoot)
	if root == "" && len(ws.WorkspaceRoots) > 0 {
		root = workspace.CanonicalAbsolute(ws.WorkspaceRoots[0])
	}
	profile := indexProfile(opts, nil)
	reg := metadataForProfile(opts.Metadata, profile.id, profile.version)
	sigView := opts.Signatures
	if sigView == nil && profile.id != "" {
		if loaded, err := rbssigs.Load(profile.id); err == nil {
			sigView = loaded
		}
	}
	return finalizeSnapshot(snapshotParts{
		ctx:  ctx,
		root: root, scopeKind: workspace.ScopeWorkspaceFallback,
		contextStatus: ContextWorkspaceFallback, partial: true, metadata: reg,
		signatures: sigView, typeEnv: opts.TypeEnvironment,
		profileID: profile.id, releaseVersion: profile.version, confidence: profile.confidence,
		exact: profile.exact, versionSensitive: profile.versionSensitive,
		tier: profile.tier, tierSource: profile.tierSource, tierStatus: profile.tierStatus,
		engineStatuses:    profile.engineStatuses,
		workspaceRevision: ws.Revision, configRBSPaths: normalizeRBSConfigPatterns(opts.ConfigRBSPaths, root),
		maxQueryResults: opts.MaxQueryResults, generation: generation,
	})
}

func metadataForProfile(reg *metadata.Registry, profileID, version string) *metadata.Registry {
	if reg == nil {
		return nil
	}
	if profileID != "" {
		if view, ok := reg.ForProfile(profileID); ok && view != nil {
			return view
		}
	}
	return reg
}

type profileDetails struct {
	id, version, confidence      string
	exact, versionSensitive      bool
	tier, tierSource, tierStatus string
	engineStatuses               []string
	profile                      syntax.Profile
}

func indexProfile(opts Options, graph *loadgraph.LoadGraph) profileDetails {
	var pd profileDetails
	if graph != nil {
		id, ver, conf, exact, vs := graph.Profile()
		pd.id, pd.version, pd.confidence, pd.exact, pd.versionSensitive = id, ver, conf, exact, vs
	}
	if opts.Engine != nil {
		pd.id = opts.Engine.ProfileID
		pd.version = opts.Engine.ProfileVersion
		pd.confidence = opts.Engine.Confidence
		pd.tier = opts.Engine.Tier
		pd.tierSource = opts.Engine.TierSource
		pd.tierStatus = opts.Engine.TierStatus
		pd.engineStatuses = append([]string(nil), opts.Engine.Statuses...)
		if pd.confidence == "" {
			if opts.Engine.MatchKind == "exact" {
				pd.confidence = "exact"
			} else {
				pd.confidence = "fallback"
			}
		}
		pd.exact = pd.confidence == "exact"
		pd.versionSensitive = pd.exact && opts.Engine.VersionSensitiveDiagnosticsEnabled
	}
	if pd.id == "" && opts.Metadata != nil && opts.Metadata.Newest() != nil {
		if pd.id == "" {
			pd.id = opts.Metadata.Newest().ProfileID
			pd.version = opts.Metadata.Newest().ReleaseVersion
		}
		if pd.confidence == "" {
			pd.confidence = "fallback"
		}
	}
	if pd.confidence == "" {
		if pd.exact {
			pd.confidence = "exact"
		} else {
			pd.confidence = "fallback"
		}
	}
	if pd.tier == "" {
		pd.tier = "unknown"
	}
	if pd.tierSource == "" {
		pd.tierSource = "unknown"
	}
	if opts.Engine == nil && graph == nil {
		pd.exact = pd.confidence == "exact"
	} else if pd.exact != (pd.confidence == "exact") {
		// Preserve engine/graph exactness when confidence labels are custom.
		if pd.exact && pd.confidence == "" {
			pd.confidence = "exact"
		}
	}
	if !pd.exact {
		pd.versionSensitive = false
	}
	sp := opts.Parser.Profile.Clone()
	if pd.id != "" {
		sp.ID = pd.id
	}
	if pd.version != "" {
		sp.ReleaseVersion = pd.version
	}
	sp.Confidence = pd.confidence
	sp.Exact = pd.exact
	sp.VersionSensitive = pd.versionSensitive
	if opts.Metadata != nil {
		if pack, ok := opts.Metadata.ProfileByID(pd.id); ok && pack != nil {
			sp.ContentSHA256 = pack.ContentSHA256
			lang := pack.Language
			if sp.MRubyVersion == "" {
				sp.MRubyVersion = lang.MRubyVersion
			}
			if sp.GrammarVersion == "" {
				sp.GrammarVersion = lang.GrammarVersion
			}
			if len(sp.DivergentSyntax) == 0 {
				for _, d := range lang.DivergentSyntax {
					sp.DivergentSyntax = append(sp.DivergentSyntax, syntax.DivergentConstruct{
						ID: d.ID, Construct: d.Construct, Description: d.Description,
						Diagnostic: d.Diagnostic, Severity: d.Severity, ExactProfileOnly: d.ExactProfileOnly,
					})
				}
			}
			if len(sp.GrammarDeltas) == 0 {
				for _, d := range lang.GrammarDeltas {
					sp.GrammarDeltas = append(sp.GrammarDeltas, d.ID)
				}
			}
		}
	}
	pd.profile = sp.Clone()
	return pd
}

func signatureAvailability(view *rbssigs.ProfileView) map[string]string {
	out := map[string]string{}
	if view == nil {
		return out
	}
	for _, ent := range view.CoreEntities() {
		out[ent.ID] = ent.Status
		for _, alias := range ent.Aliases {
			if _, exists := out[alias]; !exists {
				out[alias] = ent.Status
			}
		}
	}
	joins := view.Joins()
	for _, row := range joins.Rows {
		if row.TargetID != "" {
			out[row.TargetID] = row.Availability
		}
		if row.SourceID != "" {
			if _, exists := out[row.SourceID]; !exists {
				out[row.SourceID] = row.Availability
			}
		}
	}
	for _, owner := range joins.Owners {
		if owner.Name != "" {
			if _, exists := out[owner.Name]; !exists {
				out[owner.Name] = owner.Availability
			}
		}
		if owner.SignatureID != "" {
			if _, exists := out[owner.SignatureID]; !exists {
				out[owner.SignatureID] = owner.Availability
			}
		}
	}
	return out
}

func normalizeRBSConfigPatterns(patterns []string, root string) []string {
	out := make([]string, 0, len(patterns))
	seen := map[string]bool{}
	for _, raw := range patterns {
		p := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
		if p == "" {
			continue
		}
		if isSlashAbsolutePattern(p) {
			abs := workspace.CanonicalAbsolute(p)
			if rel, ok := workspace.RelUnder(root, abs); ok && rel != "" {
				rel = workspace.CanonicalizeRelative(rel)
				if rel != "" && !seen[rel] {
					seen[rel] = true
					out = append(out, rel)
				}
				continue
			}
			if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") {
				rel := workspace.CanonicalizeRelative(strings.TrimLeft(p, "/"))
				if rel != "" && !seen[rel] {
					seen[rel] = true
					out = append(out, rel)
				}
			}
			continue
		}
		rel := workspace.CanonicalizeRelative(p)
		if rel != "" && !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

func isSlashAbsolutePattern(p string) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && p[2] == '/' {
		return true
	}
	return false
}

func normalizeRBSInputPath(root string, extra RBSInput) (string, bool) {
	rawPath := strings.ReplaceAll(strings.TrimSpace(extra.Path), "\\", "/")
	if rawPath == "" {
		return "", false
	}
	var rel string
	if strings.HasPrefix(rawPath, "/") || isSlashAbsolutePattern(rawPath) {
		abs := workspace.CanonicalAbsolute(rawPath)
		r, ok := workspace.RelUnder(root, abs)
		if !ok || r == "" {
			return "", false
		}
		rel = workspace.CanonicalizeRelative(r)
	} else {
		rel = workspace.CanonicalizeRelative(rawPath)
	}
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") ||
		strings.Contains(rel, "\\") || !strings.HasSuffix(rel, ".rbs") {
		return "", false
	}
	return rel, true
}

func explicitRBSInputAllowed(ws workspace.Snapshot, root, rel string) bool {
	current := workspace.CanonicalAbsolute(root)
	abs := workspace.JoinCanonical(current, rel)
	for _, gr := range ws.GameRoots {
		r := workspace.CanonicalAbsolute(gr.Root)
		if r == "" || r == current {
			continue
		}
		// Reject paths owned by a strictly nested game-root snapshot.
		if workspace.IsWithin(current, r) && workspace.IsWithin(r, abs) {
			return false
		}
	}
	return true
}

func collectExplicitRBSInputs(opts Options, root string, multiRoot bool, ws workspace.Snapshot) map[string]RBSInput {
	extras := append([]RBSInput(nil), opts.RBSFiles...)
	sort.SliceStable(extras, func(i, j int) bool {
		if extras[i].Root != extras[j].Root {
			return extras[i].Root < extras[j].Root
		}
		return extras[i].Path < extras[j].Path
	})
	explicitByRel := map[string]RBSInput{}
	root = workspace.CanonicalAbsolute(root)
	for _, extra := range extras {
		if extra.Root != "" {
			if workspace.CanonicalAbsolute(extra.Root) != root {
				continue
			}
		} else if multiRoot {
			continue
		}
		rel, ok := normalizeRBSInputPath(root, extra)
		if !ok || !explicitRBSInputAllowed(ws, root, rel) {
			continue
		}
		explicitByRel[rel] = extra
	}
	return explicitByRel
}

func readBoundedSource(fsys workspace.FileSystem, abs string, remaining int) ([]byte, bool, error) {
	if remaining < 0 {
		remaining = 0
	}
	if pr, ok := fsys.(interface {
		ReadPrefix(name string, maxBytes int) ([]byte, error)
	}); ok {
		b, err := pr.ReadPrefix(abs, remaining+1)
		if err != nil {
			// OSFS.ReadPrefix returns io.EOF with zero bytes for an empty file.
			if errors.Is(err, io.EOF) && len(b) == 0 {
				return []byte{}, false, nil
			}
			return nil, false, err
		}
		if len(b) > remaining {
			return nil, true, nil
		}
		return b, false, nil
	}
	if fi, err := fsys.Stat(abs); err == nil && fi.Size() > int64(remaining) {
		return nil, true, nil
	}
	b, err := fsys.ReadFile(abs)
	if err != nil {
		return nil, false, err
	}
	if len(b) > remaining {
		return nil, true, nil
	}
	return b, false, nil
}

func rbsPathSelected(rel string, patterns []string) bool {
	rel = workspace.CanonicalizeRelative(rel)
	if rel == "" {
		return false
	}
	if strings.HasPrefix(rel, "sig/") {
		return true
	}
	for _, pat := range patterns {
		if workspace.MatchGlob(pat, rel) || workspace.MatchRelative(pat, rel, false) {
			return true
		}
	}
	return false
}

func buildSnapshotForGraph(ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, graph *loadgraph.LoadGraph, opts Options, generation uint64, multiRoot bool) (*IndexSnapshot, error) {
	profile := indexProfile(opts, graph)
	root := graph.Root()
	scopeKind := graph.ScopeKind()
	contextStatus := ContextFullProject
	if graph.NoGameRoot() {
		switch scopeKind {
		case workspace.ScopeSingleFile:
			contextStatus = ContextSingleFile
		case workspace.ScopeStdinVirtual:
			contextStatus = ContextStdinVirtual
		default:
			contextStatus = ContextWorkspaceFallback
		}
	}
	recordByID := map[string]workspace.FileRecord{}
	for _, rec := range ws.Files {
		if rec.ID.Scope.Root == root {
			recordByID[rec.ID.String()] = rec
		}
	}
	b := newBuilder(ctx, opts, root, scopeKind, graph)
	b.profileID = profile.id
	b.release = profile.version
	b.confidence = profile.confidence
	b.exact = profile.exact
	b.versionSensitive = profile.versionSensitive
	reg := metadataForProfile(opts.Metadata, profile.id, profile.version)
	b.metadata = reg
	if opts.Signatures != nil {
		b.signatures = opts.Signatures
	} else if profile.id != "" {
		if loaded, err := rbssigs.Load(profile.id); err == nil {
			b.signatures = loaded
		}
	}
	parseOpts := opts.Parser
	parseOpts.Profile = profile.profile
	if parseOpts.MaxInputBytes == 0 || parseOpts.MaxInputBytes > opts.MaxTotalBytes {
		parseOpts.MaxInputBytes = opts.MaxTotalBytes
	}
	if parseOpts.MaxNestingDepth == 0 || parseOpts.MaxNestingDepth > opts.MaxNestingDepth {
		parseOpts.MaxNestingDepth = opts.MaxNestingDepth
	}
	if parseOpts.MaxDiagnostics == 0 || parseOpts.MaxDiagnostics > opts.MaxDiagnostics {
		parseOpts.MaxDiagnostics = opts.MaxDiagnostics
	}
	if parseOpts.MaxErrors == 0 || parseOpts.MaxErrors > opts.MaxDiagnostics {
		parseOpts.MaxErrors = opts.MaxDiagnostics
	}
	configPatterns := normalizeRBSConfigPatterns(opts.ConfigRBSPaths, root)

	// Seed file summaries from F18 file nodes; preserves non-Ruby roles and
	// load-graph reachability.
	nodes := graph.Files()
	limitFilesHit := false
	processedSourceFiles := 0
	var totalBytes int
	for _, node := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fs := b.ensureFileSummary(node.ID)
		fs.RawPath = node.RawPath
		if fs.RawPath == "" {
			fs.RawPath = node.ID.Path
		}
		fs.Role = node.EffectiveRole()
		fs.Language = node.Language
		fs.ParseStatus = string(node.ParseStatus)
		if node.Compiled {
			fs.Status = FileCompiled
		} else if node.RubySource || node.Role == workspace.RoleRBS || node.Language == workspace.LangRBS || strings.HasSuffix(node.ID.Path, ".rbs") {
			fs.Status = FileNotIndexed
		} else {
			fs.Status = FileNotApplicable
		}
		reach := graph.Reachability(node.ID)
		fs.Reachability = reach.Status
		fs.BootReachable = reach.BootReachable
		fs.ExplicitTestRoots = append([]string(nil), reach.ExplicitRoots...)
		fs.ConditionalCandidate = reach.Conditional
	}

	syntaxPartial := false
	processRBS := func(fs *FileSummary, data []byte, fileID workspace.FileID, path string) error {
		if totalBytes+len(data) > opts.MaxTotalBytes {
			b.limits.add("bytes", opts.MaxTotalBytes, totalBytes+len(data), "source")
			fs.Status = FileNotIndexed
			fs.ParseStatus = "limit-exceeded"
			return nil
		}
		totalBytes += len(data)
		fs.SourceSHA256 = sha256Hex(data)
		fs.SourceBytes = len(data)
		res, err := rbsparser.Parse(ctx, data, rbsparser.Options{
			Path: fs.RawPath, MaxDiagnostics: opts.MaxDiagnostics,
			MaxNestingDepth: opts.MaxNestingDepth, MaxInputBytes: opts.MaxTotalBytes,
		})
		if err != nil {
			return err
		}
		for _, d := range res.Diagnostics {
			if d.Path == "" {
				d.Path = fs.RawPath
			}
			if d.Provider == "" {
				d.Provider = "rbs"
			}
			b.addFileDiagnostic(fs, d)
		}
		if hasInvalidUTF8Diag(res.Diagnostics) {
			fs.Status = FileError
			fs.ParseStatus = "invalid-utf8"
			syntaxPartial = true
			return nil
		}
		if res.LimitExceeded() || diagnosticsHaveCode(res.Diagnostics, "rbs/limit-exceeded") {
			fs.Status = FilePartial
			fs.ParseStatus = "limit-exceeded"
			addParseLimitPhase(fs, "rbs")
			b.limits.add("parse-limit", 1, 1, "rbs")
			syntaxPartial = true
			return nil
		}
		if !res.FullyParsed {
			fs.Status = FilePartial
			fs.ParseStatus = "malformed"
			syntaxPartial = true
		} else {
			fs.Status = FileIndexed
			fs.ParseStatus = "parsed"
		}
		b.extractRBSFile(fs, res, fileID, path, SourceProjectRBS, "project", true)
		return nil
	}

	// Explicit RBS content supplied by the caller overrides inventory content
	// for the same canonical path and can also target configured or previously
	// unmapped .rbs inventory entries. Validate/scoping happens before reads.
	explicitByRel := collectExplicitRBSInputs(opts, root, multiRoot, ws)
	processedExplicit := map[string]bool{}
	if opts.TypeEnvironment != nil {
		var pseudo []FileSummary
		seenPseudo := map[string]bool{}
		for _, node := range nodes {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			isRBSNode := node.Role == workspace.RoleRBS || node.Language == workspace.LangRBS || strings.HasSuffix(node.ID.Path, ".rbs")
			if !node.RubySource && !isRBSNode {
				continue
			}
			if seenPseudo[node.ID.String()] {
				continue
			}
			seenPseudo[node.ID.String()] = true
			relNode := workspace.CanonicalizeRelative(node.ID.Path)
			extra, hasExplicit := explicitByRel[relNode]
			fs := FileSummary{
				ID: node.ID, Path: node.ID.Path, RawPath: node.RawPath,
				Role: node.EffectiveRole(), Language: node.Language,
				Status: FileIndexed, SourceSHA256: node.SourceSHA256,
			}
			unconfiguredRBS := isRBSNode && !node.RubySource && !hasExplicit && !rbsPathSelected(relNode, configPatterns)
			if unconfiguredRBS {
				fs.Status = FileNotApplicable
				fs.ParseStatus = "not-configured-rbs"
			}
			if hasExplicit {
				fs.SourceSHA256 = sha256Hex(extra.Content)
			} else if !unconfiguredRBS && (node.RubySource || isRBSNode) {
				rec := recordByID[node.ID.String()]
				abs := rec.AbsPath
				if abs == "" {
					abs = workspace.JoinCanonical(node.ID.Scope.Root, node.ID.Path)
				}
				if node.ID.Scope.Root != "" && workspace.IsWithin(node.ID.Scope.Root, abs) {
					if data, over, err := readBoundedSource(fsys, abs, opts.MaxTotalBytes); err == nil && !over {
						fs.SourceSHA256 = sha256Hex(data)
					}
				}
			}
			pseudo = append(pseudo, fs)
		}
		for rel, extra := range explicitByRel {
			fid := workspace.FileID{Scope: workspace.ScopeID{Kind: scopeKind, Root: root}, Path: rel}
			if seenPseudo[fid.String()] {
				continue
			}
			seenPseudo[fid.String()] = true
			fs := FileSummary{ID: fid, Path: rel, RawPath: rel, Role: workspace.RoleRBS, Language: workspace.LangRBS, Status: FileIndexed}
			fs.SourceSHA256 = sha256Hex(extra.Content)
			pseudo = append(pseudo, fs)
		}
		if !typeEnvMatchesSnapshot(opts.TypeEnvironment, pseudo) {
			b.typeEnv = nil
		}
	}

	nodeMap := map[string]loadgraph.FileNode{}
	for _, n := range nodes {
		nodeMap[n.ID.String()] = n
	}
	for i := range b.fileOrder {
		key := b.fileOrder[i]
		fs := b.fileSummaries[key]
		node, ok := nodeMap[key]
		if !ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		isRuby := node.RubySource
		isRBS := node.Role == workspace.RoleRBS || node.Language == workspace.LangRBS || strings.HasSuffix(node.ID.Path, ".rbs")
		if !isRuby && !isRBS {
			continue
		}
		relNode := workspace.CanonicalizeRelative(node.ID.Path)
		extra, hasExplicit := explicitByRel[relNode]
		if isRBS && !hasExplicit && !rbsPathSelected(relNode, configPatterns) {
			fs.Status = FileNotApplicable
			fs.ParseStatus = "not-configured-rbs"
			continue
		}
		if processedSourceFiles >= opts.MaxFiles {
			limitFilesHit = true
			b.limits.add("files", opts.MaxFiles, processedSourceFiles+1, "source")
			fs.Status = FileNotIndexed
			fs.ParseStatus = "limit-exceeded"
			if hasExplicit {
				processedExplicit[relNode] = true
			}
			continue
		}
		if isRBS && hasExplicit {
			processedExplicit[relNode] = true
			processedSourceFiles++
			fs.ConsumedFileBudget = true
			if err := processRBS(fs, extra.Content, node.ID, node.ID.Path); err != nil {
				return nil, err
			}
			continue
		}
		rec := recordByID[key]
		abs := rec.AbsPath
		scopeRoot := node.ID.Scope.Root
		if abs == "" {
			abs = workspace.JoinCanonical(scopeRoot, node.ID.Path)
		}
		if scopeRoot == "" || !workspace.IsWithin(scopeRoot, abs) ||
			(rec.Symlink != "" && !workspace.IsWithinResolved(fsys, scopeRoot, abs)) {
			fs.Status = FileError
			fs.ParseStatus = "out-of-scope"
			continue
		}
		remaining := opts.MaxTotalBytes - totalBytes
		data, over, err := readBoundedSource(fsys, abs, remaining)
		if err != nil {
			fs.Status = FileError
			fs.ParseStatus = "read-error"
			continue
		}
		processedSourceFiles++
		fs.ConsumedFileBudget = true
		if over {
			observed := opts.MaxTotalBytes + 1
			if rec.Size > 0 && int(rec.Size) > remaining && totalBytes+int(rec.Size) > observed {
				observed = totalBytes + int(rec.Size)
			}
			b.limits.add("bytes", opts.MaxTotalBytes, observed, "source")
			fs.Status = FileNotIndexed
			fs.ParseStatus = "limit-exceeded"
			continue
		}
		if isRBS {
			if err := processRBS(fs, data, node.ID, node.ID.Path); err != nil {
				return nil, err
			}
			continue
		}
		totalBytes += len(data)
		// Ruby source: M1 parse + inline RBS extraction + index extraction.
		fs.SourceSHA256 = sha256Hex(data)
		fs.SourceBytes = len(data)
		res, err := parser.Parse(ctx, data, parseOpts)
		if err != nil {
			return nil, err
		}
		for _, d := range res.Diagnostics {
			if d.Path == "" {
				d.Path = fs.RawPath
			}
			if d.Provider == "" {
				d.Provider = "syntax"
			}
			b.addFileDiagnostic(fs, d)
		}
		if res.LimitExceeded() || diagnosticsHaveCode(res.Diagnostics, "syntax/limit-exceeded") {
			fs.Status = FilePartial
			fs.ParseStatus = "limit-exceeded"
			addParseLimitPhase(fs, "ruby")
			b.limits.add("parse-limit", 1, 1, "ruby")
			syntaxPartial = true
			continue
		}
		if hasInvalidUTF8Diag(res.Diagnostics) {
			fs.Status = FileError
			fs.ParseStatus = "invalid-utf8"
			syntaxPartial = true
			continue
		}
		if !res.FullyParsed {
			fs.Status = FilePartial
			fs.ParseStatus = "malformed"
			syntaxPartial = true
		} else {
			fs.Status = FileIndexed
			fs.ParseStatus = "parsed"
		}
		b.extractRubyFile(fs, res, data, node.ID, node.ID.Path)
		inlineRes, ierr := inlinerbs.Extract(ctx, res, inlinerbs.Options{
			Path: node.ID.Path, MaxDiagnostics: opts.MaxDiagnostics, MaxErrors: opts.MaxDiagnostics,
		})
		if ierr != nil {
			return nil, ierr
		}
		for _, d := range inlineRes.Diagnostics {
			if d.Path == "" {
				d.Path = fs.RawPath
			}
			if d.Provider == "" {
				d.Provider = "rbs"
			}
			b.addFileDiagnostic(fs, d)
		}
		if inlineRes.LimitExceeded {
			fs.Status = FilePartial
			fs.ParseStatus = "limit-exceeded"
			addParseLimitPhase(fs, "inline-rbs")
			b.limits.add("parse-limit", 1, 1, "inline-rbs")
			syntaxPartial = true
		}
		b.extractInlineRBSFile(fs, res, inlineRes, node.ID, node.ID.Path)
		// F18 require references joined from load graph resolution data.
		for _, call := range graph.CallsForFile(node.ID) {
			if call.Status != loadgraph.CallExtracted || call.Resolution == nil {
				continue
			}
			if call.Span.Start < 0 || call.Span.End < call.Span.Start || call.Span.End > len(data) {
				continue
			}
			ref := Reference{
				ID:   referenceID(node.ID, call.Span, ReferenceRequire, call.RawPath),
				Kind: ReferenceRequire, Name: call.RawPath, Source: SourceRuby,
				Status: RefUnknown, Location: Location{
					FileID: node.ID, Path: node.ID.Path, RawPath: fs.RawPath,
					Span: call.Span, Range: res.Range(call.Span),
				},
				Provenance: []string{"F18 loadgraph resolution"},
			}
			if call.Resolution.HasTarget && (call.Resolution.Status == loadgraph.TargetResolved || call.Resolution.Status == loadgraph.TargetCompiledTarget) {
				ref.Status = RefResolved
				ref.TargetFile = call.Resolution.TargetID
				ref.HasTargetFile = true
			}
			b.addReference(ref)
		}
	}
	_ = limitFilesHit

	// Remaining explicit RBS inputs that are not represented in the F06
	// inventory (caller-resolved additional project RBS files).
	remaining := make([]string, 0, len(explicitByRel))
	for rel := range explicitByRel {
		if !processedExplicit[rel] {
			remaining = append(remaining, rel)
		}
	}
	sort.Strings(remaining)
	for _, rel := range remaining {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		extra := explicitByRel[rel]
		fileID := workspace.FileID{Scope: workspace.ScopeID{Kind: scopeKind, Root: root}, Path: rel}
		key := fileID.String()
		if _, exists := b.fileSummaries[key]; exists {
			continue
		}
		if processedSourceFiles >= opts.MaxFiles {
			b.limits.add("files", opts.MaxFiles, processedSourceFiles+1, "source")
			continue
		}
		fs := b.ensureFileSummary(fileID)
		fs.Role = workspace.RoleRBS
		fs.Language = workspace.LangRBS
		fs.RawPath = rel
		fs.Status = FileNotIndexed
		fs.Reachability = loadgraph.ReachabilityNotApplicable
		if err := processRBS(fs, extra.Content, fileID, rel); err != nil {
			return nil, err
		}
		processedSourceFiles++
		fs.ConsumedFileBudget = true
	}
	// Available-only bundled profile signatures (sharing the MaxFiles budget
	// with processed project source files).
	if err := b.extractBundledSignatures(processedSourceFiles); err != nil {
		return nil, err
	}

	// Finalize symbols, references, relations, render targets, file summaries.
	symbolMap, err := finalizeDeclarations(b)
	if err != nil {
		return nil, err
	}
	references, relations, err := resolveIndexReferencesAndRelations(b, symbolMap)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	symbols := make([]Symbol, 0, len(symbolMap))
	for _, sym := range symbolMap {
		symbols = append(symbols, sym)
	}
	// Render-target symbols.
	var rtSymbols []RenderTargetSymbol
	for _, rt := range b.renderTargets {
		loc := make([]RenderTargetOccurrence, 0, len(rt.decls)+len(rt.occ))
		loc = append(loc, rt.decls...)
		loc = append(loc, rt.occ...)
		sort.SliceStable(loc, func(i, j int) bool {
			if loc[i].Location.FileID.String() != loc[j].Location.FileID.String() {
				return loc[i].Location.FileID.String() < loc[j].Location.FileID.String()
			}
			if loc[i].Location.Span.Start != loc[j].Location.Span.Start {
				return loc[i].Location.Span.Start < loc[j].Location.Span.Start
			}
			return loc[i].Kind < loc[j].Kind
		})
		rtSymbols = append(rtSymbols, RenderTargetSymbol{
			ID: CanonicalRenderTargetID(rt.symbol), Name: rt.symbol, Status: StatusDefinitive,
			Declarations: cloneRTocc(rt.decls), Occurrences: cloneRTocc(rt.occ), Locations: loc,
			Provenance: []string{"F19 static render-target index"},
		})
	}
	// File summaries final counts.
	for i := range b.fileOrder {
		key := b.fileOrder[i]
		fs := b.fileSummaries[key]
		fs.Diagnostics = diag.Normalize(append([]diag.Diagnostic(nil), fs.Diagnostics...))
		if len(fs.Diagnostics) > 0 && fs.Status == FileIndexed {
			// Diagnostics alone do not change status; parse status tracks it.
		}
		seq := symbolsForFile(symbols, key)
		fs.SymbolCount = len(seq)
		fs.DeclarationCount = countDeclarationsForFile(symbols, key)
		fs.ReferenceCount = countReferencesForFile(references, key)
		fs.RenderTargetCount = countRenderTargetsForFile(rtSymbols, key)
		fs.RelationCount = countRelationsForFile(relations, key)
	}
	files := make([]FileSummary, 0, len(b.fileOrder))
	for _, key := range b.fileOrder {
		files = append(files, *b.fileSummaries[key])
	}
	limits := b.limits.list()
	partial := len(limits) > 0 || syntaxPartial || contextStatus != ContextFullProject
	// Also mark partial if any file is syntax-only/not-indexed/partial/error.
	for _, fs := range files {
		switch fs.Status {
		case FilePartial, FileError, FileNotIndexed, FileSyntaxOnly:
			partial = true
		}
	}
	parts := snapshotParts{
		ctx:   ctx,
		files: files, symbols: symbols, references: references, relations: relations,
		ambiguities: b.ambiguities, renderTargets: rtSymbols, renderSkips: b.renderSkips,
		locals: b.locals, diagnostics: b.diagnostics, limits: limits, partial: partial,
		contextStatus: contextStatus, root: root, scopeKind: scopeKind,
		metadata: reg, signatures: b.signatures, typeEnv: opts.TypeEnvironment,
		rbsAvailability: b.sigAvailability,
		bundledAliases:  b.bundledAliases,
		loadGraph:       graph, profileID: profile.id, releaseVersion: profile.version,
		confidence: profile.confidence, exact: profile.exact, versionSensitive: profile.versionSensitive,
		tier: profile.tier, tierSource: profile.tierSource, tierStatus: profile.tierStatus,
		engineStatuses:    profile.engineStatuses,
		workspaceRevision: ws.Revision, configRBSPaths: configPatterns,
		bundledSigFiles: len(b.bundledDeclarations), maxQueryResults: opts.MaxQueryResults,
		sourceBytes: totalBytes, visibilityOverrides: cloneVisibilityOverrides(b.visibilityOverrides),
		declObserved: b.declObserved, refObserved: b.refObserved,
		relObserved: b.relObserved, rtObserved: b.rtObserved,
		generation: generation,
	}
	return finalizeSnapshot(parts)
}

func addUniquePhase(list []string, phase string) []string {
	if phase == "" {
		return list
	}
	for _, p := range list {
		if p == phase {
			return list
		}
	}
	return append(list, phase)
}

func addParseLimitPhase(fs *FileSummary, phase string) {
	if fs == nil {
		return
	}
	fs.ParseLimitPhases = addUniquePhase(fs.ParseLimitPhases, phase)
}

func addNestingLimitPhase(fs *FileSummary, phase string) {
	if fs == nil {
		return
	}
	fs.NestingLimitPhases = addUniquePhase(fs.NestingLimitPhases, phase)
}

func (b *builder) addFileDiagnostic(fs *FileSummary, d diag.Diagnostic) {
	b.diagObserved++
	if fs != nil {
		fs.DiagnosticsObserved++
	}
	if len(b.diagnostics) >= b.opts.MaxDiagnostics {
		b.limits.add("diagnostics", b.opts.MaxDiagnostics, b.diagObserved, "diagnostics")
		return
	}
	fs.Diagnostics = append(fs.Diagnostics, d)
	b.diagnostics = append(b.diagnostics, d)
}

func diagnosticsHaveCode(diags []diag.Diagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func finalizeDeclarations(b *builder) (map[string]Symbol, error) {
	out := map[string]Symbol{}
	ambByID := map[string][]AmbiguityRecord{}
	for _, amb := range b.ambiguities {
		if amb.ID != "" {
			ambByID[amb.ID] = append(ambByID[amb.ID], amb)
		}
	}
	effectiveVisibility := effectiveVisibilityOverrides(b.visibilityOverrides)
	ids := make([]string, 0, len(b.decls))
	for id := range b.decls {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	observedSymbols := len(ids)
	if len(ids) > b.opts.MaxSymbols {
		b.limits.add("symbols", b.opts.MaxSymbols, observedSymbols, "symbols")
		ids = ids[:b.opts.MaxSymbols]
	}
	for _, id := range ids {
		if err := b.ctx.Err(); err != nil {
			return nil, err
		}
		sym, ok := buildSymbolFromDeclarations(id, b.decls[id], ambByID, b.bundledAliases[id], effectiveVisibility)
		if ok {
			out[id] = sym
		}
	}
	return out, nil
}

func buildSymbolFromDeclarations(id string, rawDecls []Declaration, ambByID map[string][]AmbiguityRecord, extraAliases []string, visibilityOverrides map[string]string) (Symbol, bool) {
	if id == "" || len(rawDecls) == 0 {
		return Symbol{}, false
	}
	ds := make([]Declaration, 0, len(rawDecls))
	for _, d := range rawDecls {
		cp := d.clone()
		baseVisibility := cp.OriginalVisibility
		if baseVisibility == "" {
			baseVisibility = cp.Visibility
		}
		cp.OriginalVisibility = baseVisibility
		cp.Visibility = baseVisibility
		if v := visibilityOverrides[cp.SymbolID]; v != "" {
			cp.Visibility = v
		}
		ds = append(ds, cp)
	}
	sort.SliceStable(ds, func(i, j int) bool {
		if ds[i].Location.FileID.String() != ds[j].Location.FileID.String() {
			return ds[i].Location.FileID.String() < ds[j].Location.FileID.String()
		}
		if ds[i].Location.Span.Start != ds[j].Location.Span.Start {
			return ds[i].Location.Span.Start < ds[j].Location.Span.Start
		}
		if ds[i].Source != ds[j].Source {
			return ds[i].Source < ds[j].Source
		}
		return ds[i].RawKind < ds[j].RawKind
	})
	kindSet := map[SymbolKind]bool{}
	for _, d := range ds {
		kindSet[d.Kind] = true
	}
	kind, conflict := resolveSymbolKind(kindSet, ds[0].Kind)
	allConditional := true
	sourcesSet := map[SourceKind]bool{}
	provSet := map[string]bool{}
	aliasesSet := map[string]bool{}
	typeParamSet := map[string]bool{}
	owner := ds[0].Owner
	name := ds[0].Name
	if name == "" {
		name = SimpleName(id)
	}
	superclasses := map[string]bool{}
	aliasTargets := map[string]bool{}
	for _, d := range ds {
		if d.Kind != kind && !(IsCallableKind(d.Kind) && IsCallableKind(kind)) {
			conflict = true
		}
		if !d.Conditional {
			allConditional = false
		}
		sourcesSet[d.Source] = true
		for _, p := range d.Provenance {
			provSet[p] = true
		}
		if d.Superclass != "" {
			superclasses[CanonicalNamespace(d.Superclass)] = true
		}
		if d.AliasTarget != "" {
			aliasTargets[CanonicalNamespace(d.AliasTarget)] = true
		}
		for _, tp := range d.TypeParams {
			if tp != "" {
				typeParamSet[tp] = true
			}
		}
		if owner == "" && d.Owner != "" {
			owner = d.Owner
		}
	}
	superclass := ""
	if len(superclasses) == 1 {
		for s := range superclasses {
			superclass = s
		}
	} else if len(superclasses) > 1 {
		// Conflicting superclass declarations: retain per-declaration values
		// and relations, mark the aggregate ambiguous, and do not pick a winner.
		conflict = true
	}
	aliasTarget := ""
	if len(aliasTargets) == 1 {
		for a := range aliasTargets {
			aliasTarget = a
		}
	} else if len(aliasTargets) > 1 {
		conflict = true
	}
	if owner == "" {
		owner = OwnerOf(id)
	}
	if kind == SymbolModuleFunction {
		if alt := MethodAlternateID(id); alt != "" {
			aliasesSet[alt] = true
		}
	}
	for _, alias := range extraAliases {
		if alias != "" && alias != id {
			aliasesSet[alias] = true
		}
	}
	var aliases []string
	for a := range aliasesSet {
		aliases = append(aliases, a)
	}
	sort.Strings(aliases)
	var typeParams []string
	for tp := range typeParamSet {
		typeParams = append(typeParams, tp)
	}
	sort.Strings(typeParams)
	var sources []SourceKind
	for s := range sourcesSet {
		sources = append(sources, s)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i] < sources[j] })
	var prov []string
	for p := range provSet {
		prov = append(prov, p)
	}
	sort.Strings(prov)
	status := StatusDefinitive
	if conflict {
		status = StatusAmbiguous
	} else if allConditional {
		status = StatusConditional
	}
	if len(ambByID[id]) > 0 && status == StatusDefinitive {
		status = StatusAmbiguous
	}
	reopened := false
	if kind == SymbolClass || kind == SymbolModule || kind == SymbolInterface {
		locSet := map[string]bool{}
		for _, d := range ds {
			locSet[d.Location.FileID.String()+"|"+fmt.Sprintf("%d-%d", d.Location.Span.Start, d.Location.Span.End)] = true
		}
		if len(locSet) > 1 {
			reopened = true
		}
	}
	return Symbol{
		ID: id, Name: name, QualifiedName: id, Kind: kind, Owner: owner,
		Status: status, Reopened: reopened, Conflicting: conflict,
		Aliases: aliases, TypeParams: typeParams, Declarations: ds, Superclass: superclass, AliasTarget: aliasTarget,
		Sources: sources, Provenance: prov,
	}, true
}

func resolveSymbolKind(kinds map[SymbolKind]bool, first SymbolKind) (SymbolKind, bool) {
	if len(kinds) == 0 {
		return first, false
	}
	if len(kinds) == 1 {
		for k := range kinds {
			return k, false
		}
	}
	allCallable := true
	for k := range kinds {
		if !IsCallableKind(k) {
			allCallable = false
			break
		}
	}
	if allCallable {
		for _, pref := range []SymbolKind{SymbolModuleFunction, SymbolSingletonMethod, SymbolInstanceMethod, SymbolAlias, SymbolAttribute} {
			if kinds[pref] {
				return pref, false
			}
		}
	}
	return first, true
}

func resolveIndexReferencesAndRelations(b *builder, symbols map[string]Symbol) ([]Reference, []Relation, error) {
	if err := b.ctx.Err(); err != nil {
		return nil, nil, err
	}
	aliasTargets := map[string]string{}
	for id, sym := range symbols {
		aliasTargets[id] = id
		for _, alias := range sym.Aliases {
			if alias != "" {
				if _, exists := aliasTargets[alias]; !exists {
					aliasTargets[alias] = id
				}
			}
		}
	}
	relations := make([]Relation, 0, len(b.relations))
	symbolMixin := map[string]map[RelationKind]map[string]bool{}
	superclassTargets := map[string]map[string]bool{}
	aliasTargetsByID := map[string]map[string]bool{}
	for i, rel := range b.relations {
		if i%256 == 0 {
			if err := b.ctx.Err(); err != nil {
				return nil, nil, err
			}
		}
		cp := rel.clone()
		switch cp.Kind {
		case RelationSuperclass:
			if target, status := resolveLocalType(symbols, aliasTargets, cp.SourceID, cp.TargetName); status != "" {
				cp.TargetID = target
				cp.Status = status
			} else if fallback := b.resolveFallback(typeCandidates(cp.TargetName, cp.SourceID)); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			}
			if cp.TargetID != "" && (cp.Status == RefResolved || cp.Status == RefFallbackGlobal) {
				if superclassTargets[cp.SourceID] == nil {
					superclassTargets[cp.SourceID] = map[string]bool{}
				}
				superclassTargets[cp.SourceID][cp.TargetID] = true
			}
		case RelationInclude, RelationExtend, RelationPrepend:
			target, status := resolveLocalType(symbols, aliasTargets, cp.SourceID, cp.TargetName)
			if target != "" {
				cp.TargetID = target
				cp.Status = status
			} else if fallback := b.resolveFallback(typeCandidates(cp.TargetName, cp.SourceID)); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			}
			if cp.TargetID != "" && (cp.Status == RefResolved || cp.Status == RefFallbackGlobal) {
				if symbolMixin[cp.SourceID] == nil {
					symbolMixin[cp.SourceID] = map[RelationKind]map[string]bool{}
				}
				if symbolMixin[cp.SourceID][cp.Kind] == nil {
					symbolMixin[cp.SourceID][cp.Kind] = map[string]bool{}
				}
				symbolMixin[cp.SourceID][cp.Kind][cp.TargetID] = true
			}
		case RelationAlias:
			target, status := resolveLocalType(symbols, aliasTargets, cp.SourceID, cp.TargetName)
			if status == "" {
				target, status = resolveLocalMethodOrAny(symbols, aliasTargets, cp.TargetName)
			}
			if status == RefResolved {
				cp.TargetID = target
				cp.Status = RefResolved
			} else if fallback := b.resolveFallback(aliasCandidates(cp.TargetName)); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			}
			if cp.TargetID != "" && (cp.Status == RefResolved || cp.Status == RefFallbackGlobal) {
				if aliasTargetsByID[cp.SourceID] == nil {
					aliasTargetsByID[cp.SourceID] = map[string]bool{}
				}
				aliasTargetsByID[cp.SourceID][cp.TargetID] = true
			}
		}
		if cp.Status == "" {
			cp.Status = RefUnknown
		}
		relations = append(relations, cp)
	}
	markConflicting := func(sym *Symbol) {
		sym.Conflicting = true
		if sym.Status == StatusDefinitive || sym.Status == StatusConditional {
			sym.Status = StatusAmbiguous
		}
	}
	for id, targets := range superclassTargets {
		sym, ok := symbols[id]
		if !ok {
			continue
		}
		rawSet := map[string]bool{}
		for _, d := range sym.Declarations {
			if d.Superclass != "" {
				rawSet[CanonicalNamespace(d.Superclass)] = true
			}
		}
		if len(targets) == 1 && len(rawSet) <= 1 {
			for t := range targets {
				sym.Superclass = t
			}
		} else if len(targets) > 1 || len(rawSet) > 1 {
			sym.Superclass = ""
			markConflicting(&sym)
		}
		symbols[id] = sym
	}
	for id, targets := range aliasTargetsByID {
		sym, ok := symbols[id]
		if !ok {
			continue
		}
		rawSet := map[string]bool{}
		for _, d := range sym.Declarations {
			if d.AliasTarget != "" {
				rawSet[CanonicalNamespace(d.AliasTarget)] = true
			}
		}
		if len(targets) == 1 && len(rawSet) <= 1 {
			for t := range targets {
				sym.AliasTarget = t
			}
		} else if len(targets) > 1 || len(rawSet) > 1 {
			sym.AliasTarget = ""
			markConflicting(&sym)
		}
		symbols[id] = sym
	}
	for id, byKind := range symbolMixin {
		sym, ok := symbols[id]
		if !ok {
			continue
		}
		fill := func(kind RelationKind) []string {
			var out []string
			for t := range byKind[kind] {
				out = append(out, t)
			}
			sort.Strings(out)
			return out
		}
		sym.Includes = fill(RelationInclude)
		sym.Extends = fill(RelationExtend)
		sym.Prepends = fill(RelationPrepend)
		symbols[id] = sym
	}
	refs := make([]Reference, 0, len(b.refs))
	for i, ref := range b.refs {
		if i%256 == 0 {
			if err := b.ctx.Err(); err != nil {
				return nil, nil, err
			}
		}
		cp := ref.clone()
		if cp.Status == RefResolved || cp.Status == RefFallbackGlobal {
			refs = append(refs, cp)
			continue
		}
		if cp.Kind == ReferenceRequire {
			refs = append(refs, cp)
			continue
		}
		switch cp.Kind {
		case ReferenceConstant:
			if target, status := resolveLocalConstant(symbols, aliasTargets, cp.EnclosingSymbol, cp.Name); status == RefResolved {
				cp.TargetID = target
				cp.Status = RefResolved
			} else if fallback := b.resolveFallback(constantCandidates(cp.Name, cp.EnclosingSymbol)); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			} else {
				cp.Status = RefUnknown
			}
		case ReferenceType:
			if target, status := resolveLocalType(symbols, aliasTargets, cp.EnclosingSymbol, cp.Name); status == RefResolved {
				cp.TargetID = target
				cp.Status = RefResolved
			} else if fallback := b.resolveFallback(typeCandidates(cp.Name, cp.EnclosingSymbol)); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			} else {
				cp.Status = RefUnknown
			}
		case ReferenceMethodCall:
			if cp.Receiver == "dynamic" || cp.Receiver == "local" {
				cp.Status = RefDynamic
				break
			}
			if cp.Receiver == "args" || strings.HasPrefix(cp.Receiver, "$") {
				if fallback := b.resolveFallback(methodCandidates(cp.Receiver, cp.Name, cp.EnclosingSymbol, symbols)); fallback != "" {
					cp.TargetID = fallback
					cp.Status = RefFallbackGlobal
				} else {
					cp.Status = RefUnknown
				}
				break
			}
			targetCandidates, localCandidates := methodReferenceCandidates(cp, symbols, aliasTargets)
			foundLocal := ""
			acceptCandidate := func(sym Symbol, requireKind SymbolKind) bool {
				if !IsCallableKind(sym.Kind) {
					return false
				}
				if requireKind != "" && sym.Kind != requireKind {
					return false
				}
				return true
			}
			for _, cand := range localCandidates {
				if sym, ok := symbols[cand.id]; ok && acceptCandidate(sym, cand.requireKind) {
					foundLocal = cand.id
					break
				}
				if aliased, ok := aliasTargets[cand.id]; ok {
					if sym, exists := symbols[aliased]; exists && acceptCandidate(sym, cand.requireKind) {
						foundLocal = aliased
						break
					}
				}
			}
			if foundLocal != "" {
				cp.TargetID = foundLocal
				cp.Status = RefResolved
			} else if fallback := b.resolveFallback(targetCandidates); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			} else {
				cp.Status = RefUnknown
			}
		case ReferenceMixin:
			owner := cp.EnclosingSymbol
			if target, status := resolveLocalType(symbols, aliasTargets, owner, cp.Name); status == RefResolved {
				cp.TargetID = target
				cp.Status = RefResolved
			} else if fallback := b.resolveFallback(typeCandidates(cp.Name, owner)); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			} else {
				cp.Status = RefUnknown
			}
		case ReferenceAlias:
			if target, status := resolveLocalMethodOrAny(symbols, aliasTargets, cp.Name); status == RefResolved {
				cp.TargetID = target
				cp.Status = RefResolved
			} else if fallback := b.resolveFallback(aliasCandidates(cp.Name)); fallback != "" {
				cp.TargetID = fallback
				cp.Status = RefFallbackGlobal
			} else {
				cp.Status = RefUnknown
			}
		default:
			cp.Status = RefUnknown
		}
		refs = append(refs, cp)
	}
	return refs, relations, nil
}

func ownerForResolution(symbols map[string]Symbol, enclosing string) string {
	if enclosing == "" {
		return ""
	}
	if owner, _, _, ok := SplitMethodID(enclosing); ok {
		return CanonicalNamespace(owner)
	}
	return CanonicalNamespace(enclosing)
}

func parentNamespace(ns string) string {
	ns = CanonicalNamespace(ns)
	if i := strings.LastIndex(ns, "::"); i > 0 {
		return ns[:i]
	}
	return ""
}

func lexicalCandidates(current, raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	abs := strings.HasPrefix(raw, "::")
	n := CanonicalNamespace(raw)
	if n == "" {
		return nil
	}
	if abs {
		return []string{n}
	}
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		s = CanonicalNamespace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	ns := CanonicalNamespace(current)
	for ns != "" {
		if strings.Contains(n, "::") {
			add(ns + "::" + n)
		} else {
			add(ns + "::" + n)
		}
		ns = parentNamespace(ns)
	}
	add(n)
	if strings.Contains(n, "::") {
		// Relative qualified paths may resolve from root too; add already done.
	}
	return out
}

func resolveLocalType(symbols map[string]Symbol, aliases map[string]string, enclosing, raw string) (string, ReferenceStatus) {
	owner := ownerForResolution(symbols, enclosing)
	for _, cand := range lexicalCandidates(owner, raw) {
		if id, ok := resolveTypeCandidate(cand, symbols, aliases, map[string]bool{}); ok {
			return id, RefResolved
		}
	}
	return "", ""
}

func resolveTypeCandidate(id string, symbols map[string]Symbol, aliases map[string]string, seen map[string]bool) (string, bool) {
	if id == "" || seen[id] {
		return "", false
	}
	seen[id] = true
	if mapped, ok := aliases[id]; ok && mapped != id {
		id = mapped
		if seen[id] {
			return "", false
		}
		seen[id] = true
	}
	sym, ok := symbols[id]
	if !ok {
		return "", false
	}
	switch sym.Kind {
	case SymbolClass, SymbolModule, SymbolInterface, SymbolTypeAlias:
		return sym.ID, true
	case SymbolAlias, SymbolConstant:
		target := strings.TrimSpace(sym.AliasTarget)
		if target == "" {
			return "", false
		}
		if mapped, ok := aliases[target]; ok && mapped != "" {
			target = mapped
		}
		if resolved, ok := resolveTypeCandidate(target, symbols, aliases, seen); ok {
			return resolved, true
		}
		owner := ownerForResolution(symbols, sym.ID)
		if owner != "" {
			for _, cand := range lexicalCandidates(owner, sym.AliasTarget) {
				if cand == target || seen[cand] {
					continue
				}
				if resolved, ok := resolveTypeCandidate(cand, symbols, aliases, seen); ok {
					return resolved, true
				}
			}
		}
	}
	return "", false
}

func resolveLocalConstant(symbols map[string]Symbol, aliases map[string]string, enclosing, raw string) (string, ReferenceStatus) {
	owner := ownerForResolution(symbols, enclosing)
	for _, cand := range lexicalCandidates(owner, raw) {
		id := cand
		if mapped, ok := aliases[cand]; ok {
			id = mapped
		}
		sym, ok := symbols[id]
		if !ok {
			continue
		}
		switch sym.Kind {
		case SymbolClass, SymbolModule, SymbolInterface, SymbolTypeAlias, SymbolConstant, SymbolGlobal, SymbolAlias:
			return sym.ID, RefResolved
		}
	}
	return "", ""
}

func resolveLocalMethodOrAny(symbols map[string]Symbol, aliases map[string]string, raw string) (string, ReferenceStatus) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if mapped, ok := aliases[raw]; ok {
		if _, exists := symbols[mapped]; exists {
			return mapped, RefResolved
		}
	}
	if _, exists := symbols[raw]; exists {
		return raw, RefResolved
	}
	// A raw method name without owner can match a unique method name.
	name := SimpleName(raw)
	var matches []string
	for id, sym := range symbols {
		if sym.Name == name && IsCallableKind(sym.Kind) {
			matches = append(matches, id)
		}
	}
	sort.Strings(matches)
	if len(matches) == 1 {
		return matches[0], RefResolved
	}
	return "", ""
}

type localMethodCandidate struct {
	id          string
	requireKind SymbolKind
}

func enclosingDispatchKind(sym Symbol, hasSym bool) string {
	if !hasSym {
		return "instance"
	}
	switch sym.Kind {
	case SymbolSingletonMethod:
		return "singleton"
	case SymbolModuleFunction:
		return "module-function"
	case SymbolClass, SymbolModule, SymbolInterface:
		return "singleton"
	case SymbolAlias:
		if _, _, singleton, ok := SplitMethodID(sym.ID); ok && singleton {
			return "singleton"
		}
		return "instance"
	default:
		if _, _, singleton, ok := SplitMethodID(sym.ID); ok && singleton {
			return "singleton"
		}
		return "instance"
	}
}

func methodReferenceCandidates(ref Reference, symbols map[string]Symbol, aliases map[string]string) (targetCandidates []string, localCandidates []localMethodCandidate) {
	enclosingOwner := ownerForResolution(symbols, ref.EnclosingSymbol)
	enclosingSym, enclosingFound := symbols[ref.EnclosingSymbol]
	dispatchKind := enclosingDispatchKind(enclosingSym, enclosingFound)
	addFallbackKernel := func() {
		targetCandidates = append(targetCandidates,
			CanonicalMethodID("Kernel", SymbolInstanceMethod, ref.Name),
			CanonicalMethodID("Kernel", SymbolModuleFunction, ref.Name),
			CanonicalMethodID("Kernel", SymbolSingletonMethod, ref.Name),
		)
	}
	seenLocal := map[string]bool{}
	addLocal := func(id string, requireKind SymbolKind) {
		if id == "" {
			return
		}
		key := id + "\x00" + string(requireKind)
		if seenLocal[key] {
			return
		}
		seenLocal[key] = true
		localCandidates = append(localCandidates, localMethodCandidate{id: id, requireKind: requireKind})
	}
	switch ref.Receiver {
	case "":
		owner := enclosingOwner
		if owner == "" {
			owner = "Object"
		}
		switch dispatchKind {
		case "singleton":
			addLocal(CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name), "")
			targetCandidates = append(targetCandidates, CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name))
		case "module-function":
			moduleFn := CanonicalMethodID(owner, SymbolModuleFunction, ref.Name)
			addLocal(moduleFn, SymbolModuleFunction)
			addLocal(CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name), "")
			targetCandidates = append(targetCandidates, moduleFn, CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name))
		default:
			addLocal(CanonicalMethodID(owner, SymbolInstanceMethod, ref.Name), "")
			targetCandidates = append(targetCandidates,
				CanonicalMethodID(owner, SymbolInstanceMethod, ref.Name),
				CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name),
				CanonicalMethodID(owner, SymbolModuleFunction, ref.Name),
			)
		}
		if owner == "Object" {
			addFallbackKernel()
		} else {
			targetCandidates = append(targetCandidates,
				CanonicalMethodID("Object", SymbolInstanceMethod, ref.Name),
				CanonicalMethodID("Object", SymbolSingletonMethod, ref.Name),
			)
			addFallbackKernel()
		}
		targetCandidates = append(targetCandidates, ref.Name)
	case "self":
		owner := enclosingOwner
		if owner == "" {
			owner = "Object"
		}
		switch dispatchKind {
		case "singleton":
			addLocal(CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name), "")
			targetCandidates = append(targetCandidates, CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name))
		case "module-function":
			moduleFn := CanonicalMethodID(owner, SymbolModuleFunction, ref.Name)
			addLocal(moduleFn, SymbolModuleFunction)
			addLocal(CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name), "")
			targetCandidates = append(targetCandidates, moduleFn, CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name))
		default:
			addLocal(CanonicalMethodID(owner, SymbolInstanceMethod, ref.Name), "")
			targetCandidates = append(targetCandidates, CanonicalMethodID(owner, SymbolInstanceMethod, ref.Name))
		}
		targetCandidates = append(targetCandidates,
			CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name),
			CanonicalMethodID(owner, SymbolModuleFunction, ref.Name),
		)
		addFallbackKernel()
		targetCandidates = append(targetCandidates, ref.Name)
	default:
		owner := CanonicalNamespace(ref.Receiver)
		if owner == "" {
			owner = ref.Receiver
		}
		resolvedOwner := ""
		if target, _ := resolveLocalType(symbols, aliases, ref.EnclosingSymbol, ref.Receiver); target != "" {
			resolvedOwner = target
			owner = target
		}
		// Explicit receiver calls target singleton methods (and module-function
		// alternates via aliasTargets) rather than plain instance methods.
		addLocal(CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name), "")
		targetCandidates = append(targetCandidates,
			CanonicalMethodID(owner, SymbolSingletonMethod, ref.Name),
			CanonicalMethodID(owner, SymbolModuleFunction, ref.Name),
		)
		if resolvedOwner != "" && resolvedOwner != ref.Receiver {
			// Keep the resolved namespace first; avoid duplicating candidates.
			targetCandidates = dedupeStrings(targetCandidates)
		}
		targetCandidates = append(targetCandidates, ref.Name)
	}
	targetCandidates = dedupeStrings(targetCandidates)
	return targetCandidates, localCandidates
}

func constantCandidates(raw, enclosing string) []string {
	owner := ""
	if strings.Contains(enclosing, "#") || strings.Contains(enclosing, ".") {
		owner = OwnerOf(enclosing)
	} else {
		owner = enclosing
	}
	cands := lexicalCandidates(owner, raw)
	cands = append(cands, CanonicalNamespace(raw))
	return dedupeStrings(cands)
}

func typeCandidates(raw, enclosing string) []string {
	return constantCandidates(raw, enclosing)
}

func methodCandidates(receiver, name, enclosing string, symbols map[string]Symbol) []string {
	out := []string{}
	if receiver != "" {
		recv := CanonicalNamespace(receiver)
		if recv == "" {
			recv = receiver
		}
		out = append(out,
			CanonicalMethodID(recv, SymbolSingletonMethod, name),
			CanonicalMethodID(recv, SymbolModuleFunction, name),
			CanonicalMethodID(recv, SymbolInstanceMethod, name),
		)
	}
	owner := ownerForResolution(symbols, enclosing)
	if owner != "" {
		out = append(out, CanonicalMethodID(owner, SymbolInstanceMethod, name), CanonicalMethodID(owner, SymbolSingletonMethod, name))
	}
	out = append(out,
		CanonicalMethodID("Kernel", SymbolInstanceMethod, name),
		CanonicalMethodID("Kernel", SymbolModuleFunction, name),
		name,
	)
	return dedupeStrings(out)
}

func aliasCandidates(target string) []string {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil
	}
	out := []string{target}
	if alt := MethodAlternateID(target); alt != "" {
		out = append(out, alt)
	}
	return dedupeStrings(out)
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func (b *builder) resolveFallback(candidates []string) string {
	if b == nil {
		return ""
	}
	for _, cand := range candidates {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		if avail := b.rbsAvailability(cand); avail != "" && avail != "available" {
			// Preserve unavailable/absent/uncertain status in availability
			// queries, but never fabricate it as an eligible fallback target.
			continue
		}
		if b.metadata != nil {
			if canonical, _, ok := b.metadata.ResolveAlias(cand); ok && canonical != "" {
				return canonical
			}
			if _, ok := b.metadata.Entity(cand); ok {
				return cand
			}
		}
		if b.signatures != nil {
			if ent, ok := b.signatures.CoreEntity(cand); ok && ent.Status == "available" {
				return cand
			}
		}
		if avail := b.rbsAvailability(cand); avail == "available" {
			return cand
		}
	}
	return ""
}

func (b *builder) rbsAvailability(cand string) string {
	if b == nil {
		return ""
	}
	if status, ok := b.sigAvailability[cand]; ok && status != "" {
		return status
	}
	if b.signatures == nil {
		return ""
	}
	if ent, ok := b.signatures.CoreEntity(cand); ok {
		return ent.Status
	}
	joins := b.signatures.Joins()
	for _, row := range joins.Rows {
		if row.TargetID == cand || row.SourceID == cand {
			return row.Availability
		}
	}
	for _, owner := range joins.Owners {
		if owner.Name == cand || owner.SignatureID == cand {
			return owner.Availability
		}
	}
	return ""
}

func symbolsForFile(symbols []Symbol, fileKey string) []string {
	var out []string
	for _, sym := range symbols {
		for _, d := range sym.Declarations {
			if d.Location.FileID.String() == fileKey {
				out = append(out, sym.ID)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

func countDeclarationsForFile(symbols []Symbol, fileKey string) int {
	n := 0
	for _, sym := range symbols {
		for _, d := range sym.Declarations {
			if d.Location.FileID.String() == fileKey {
				n++
			}
		}
	}
	return n
}

func countReferencesForFile(refs []Reference, fileKey string) int {
	n := 0
	for _, r := range refs {
		if r.Location.FileID.String() == fileKey {
			n++
		}
	}
	return n
}

func countRenderTargetsForFile(rts []RenderTargetSymbol, fileKey string) int {
	n := 0
	for _, rt := range rts {
		for _, occ := range rt.Locations {
			if occ.Location.FileID.String() == fileKey {
				n++
			}
		}
	}
	return n
}

func countRelationsForFile(relations []Relation, fileKey string) int {
	n := 0
	for _, rel := range relations {
		if rel.Location.FileID.String() == fileKey {
			n++
		}
	}
	return n
}

// BuildFileSyntax synchronously parses/indexes one file (M1/F13 extraction plus
// static render-target symbols) without waiting for a full project build.
func BuildFileSyntax(ctx context.Context, fileID workspace.FileID, source []byte, opts Options) (*FileSyntax, error) {
	return buildFileSyntaxWithGraph(ctx, fileID, source, opts, nil)
}

func buildFileSyntaxWithGraph(ctx context.Context, fileID workspace.FileID, source []byte, opts Options, lg *loadgraph.LoadGraph) (*FileSyntax, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Metadata == nil {
		if reg, err := metadata.Default(); err == nil {
			opts.Metadata = reg
		}
	}
	if fileID.Scope.Kind == "" {
		fileID.Scope.Kind = workspace.ScopeSingleFile
	}
	layout := workspace.DefaultLayout()
	if opts.Discovery.Layout != nil {
		layout = *opts.Discovery.Layout
	} else if opts.Metadata != nil {
		layout = workspace.LayoutFromRegistry(opts.Metadata)
	}
	role, lang, _, _ := workspace.ClassifyWithLayout(fileID.Path, layout)
	fs := &FileSummary{
		ID: fileID, Path: fileID.Path, RawPath: fileID.Path, Role: role, Language: lang,
		Status: FileSyntaxOnly, Reachability: loadgraph.ReachabilityNotApplicable,
	}
	profile := indexProfile(opts, nil)
	reg := metadataForProfile(opts.Metadata, profile.id, profile.version)
	b := newBuilder(ctx, opts, fileID.Scope.Root, fileID.Scope.Kind, nil)
	b.metadata = reg
	b.profileID = profile.id
	b.release = profile.version
	b.confidence = profile.confidence
	b.exact = profile.exact
	b.versionSensitive = profile.versionSensitive
	if opts.Signatures != nil {
		b.signatures = opts.Signatures
	} else if profile.id != "" {
		if loaded, err := rbssigs.Load(profile.id); err == nil {
			b.signatures = loaded
		}
	}
	parseOpts := opts.Parser
	parseOpts.Profile = profile.profile
	if parseOpts.MaxInputBytes == 0 || parseOpts.MaxInputBytes > opts.MaxTotalBytes {
		parseOpts.MaxInputBytes = opts.MaxTotalBytes
	}
	if parseOpts.MaxNestingDepth == 0 || parseOpts.MaxNestingDepth > opts.MaxNestingDepth {
		parseOpts.MaxNestingDepth = opts.MaxNestingDepth
	}
	if parseOpts.MaxDiagnostics == 0 || parseOpts.MaxDiagnostics > opts.MaxDiagnostics {
		parseOpts.MaxDiagnostics = opts.MaxDiagnostics
	}
	if parseOpts.MaxErrors == 0 || parseOpts.MaxErrors > opts.MaxDiagnostics {
		parseOpts.MaxErrors = opts.MaxDiagnostics
	}
	if len(source) > opts.MaxTotalBytes {
		b.limits.add("bytes", opts.MaxTotalBytes, len(source), "source")
		fs.ParseStatus = "limit-exceeded"
		if lang == workspace.LangRuby {
			fs.Reachability = loadgraph.ReachabilityUnknown
		}
		return &FileSyntax{
			File: *fs, Diagnostics: diag.Normalize(append([]diag.Diagnostic(nil), b.diagnostics...)),
			Limits: b.limits.list(), ContextStatus: ContextSyntaxOnly, Partial: true,
			sourceLen: len(source),
		}, nil
	}
	fs.SourceSHA256 = sha256Hex(source)
	if lang == workspace.LangRuby || lang == workspace.LangRBS || role == workspace.RoleRBS {
		fs.SourceBytes = len(source)
	}
	if b.typeEnv != nil && !typeEnvMatchesSnapshot(b.typeEnv, []FileSummary{*fs}) {
		b.typeEnv = nil
	}
	var extractErr error
	if lang == workspace.LangRuby {
		// Immediate syntax summaries have no F18 reachability context; never
		// claim not-applicable for Ruby source.
		fs.Reachability = loadgraph.ReachabilityUnknown
		res, err := parser.Parse(ctx, source, parseOpts)
		if err != nil {
			return nil, err
		}
		for _, d := range res.Diagnostics {
			if d.Path == "" {
				d.Path = fs.RawPath
			}
			if d.Provider == "" {
				d.Provider = "syntax"
			}
			b.addFileDiagnostic(fs, d)
		}
		if hasInvalidUTF8Diag(res.Diagnostics) {
			fs.ParseStatus = "invalid-utf8"
		} else if res.LimitExceeded() || diagnosticsHaveCode(res.Diagnostics, "syntax/limit-exceeded") {
			fs.ParseStatus = "limit-exceeded"
			addParseLimitPhase(fs, "ruby")
			b.limits.add("parse-limit", 1, 1, "ruby")
		} else {
			if !res.FullyParsed {
				fs.ParseStatus = "malformed"
			} else {
				fs.ParseStatus = "parsed"
			}
			b.extractRubyFile(fs, res, source, fileID, fileID.Path)
			inlineRes, ierr := inlinerbs.Extract(ctx, res, inlinerbs.Options{
				Path: fileID.Path, MaxDiagnostics: opts.MaxDiagnostics, MaxErrors: opts.MaxDiagnostics,
			})
			if ierr != nil {
				extractErr = ierr
			} else {
				for _, d := range inlineRes.Diagnostics {
					if d.Path == "" {
						d.Path = fs.RawPath
					}
					if d.Provider == "" {
						d.Provider = "rbs"
					}
					b.addFileDiagnostic(fs, d)
				}
				if inlineRes.LimitExceeded {
					fs.ParseStatus = "limit-exceeded"
					addParseLimitPhase(fs, "inline-rbs")
					b.limits.add("parse-limit", 1, 1, "inline-rbs")
				}
				b.extractInlineRBSFile(fs, res, inlineRes, fileID, fileID.Path)
			}
		}
		if lg != nil {
			for _, call := range lg.CallsForFile(fileID) {
				if call.Status != loadgraph.CallExtracted || call.Resolution == nil {
					continue
				}
				if call.Span.Start < 0 || call.Span.End < call.Span.Start || call.Span.End > len(source) {
					continue
				}
				ref := Reference{
					ID:   referenceID(fileID, call.Span, ReferenceRequire, call.RawPath),
					Kind: ReferenceRequire, Name: call.RawPath, Source: SourceRuby,
					Status: RefUnknown, Location: Location{
						FileID: fileID, Path: fileID.Path, RawPath: fs.RawPath,
						Span: call.Span, Range: res.Range(call.Span),
					},
					Provenance: []string{"F18 loadgraph resolution"},
				}
				if call.Resolution.HasTarget && (call.Resolution.Status == loadgraph.TargetResolved || call.Resolution.Status == loadgraph.TargetCompiledTarget) {
					ref.Status = RefResolved
					ref.TargetFile = call.Resolution.TargetID
					ref.HasTargetFile = true
				}
				b.addReference(ref)
			}
		}
	} else if lang == workspace.LangRBS || role == workspace.RoleRBS {
		res, err := rbsparser.Parse(ctx, source, rbsparser.Options{
			Path: fs.RawPath, MaxDiagnostics: opts.MaxDiagnostics,
			MaxNestingDepth: opts.MaxNestingDepth, MaxInputBytes: opts.MaxTotalBytes,
		})
		if err != nil {
			return nil, err
		}
		for _, d := range res.Diagnostics {
			if d.Path == "" {
				d.Path = fs.RawPath
			}
			if d.Provider == "" {
				d.Provider = "rbs"
			}
			b.addFileDiagnostic(fs, d)
		}
		if hasInvalidUTF8Diag(res.Diagnostics) {
			fs.ParseStatus = "invalid-utf8"
		} else if res.LimitExceeded() || diagnosticsHaveCode(res.Diagnostics, "rbs/limit-exceeded") {
			fs.ParseStatus = "limit-exceeded"
			addParseLimitPhase(fs, "rbs")
			b.limits.add("parse-limit", 1, 1, "rbs")
		} else {
			if !res.FullyParsed {
				fs.ParseStatus = "malformed"
			} else {
				fs.ParseStatus = "parsed"
			}
			b.extractRBSFile(fs, res, fileID, fileID.Path, SourceProjectRBS, "project", true)
		}
	} else {
		fs.Status = FileNotApplicable
	}
	if extractErr != nil {
		return nil, extractErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	symbolsMap, err := finalizeDeclarations(b)
	if err != nil {
		return nil, err
	}
	references, relations, err := resolveIndexReferencesAndRelations(b, symbolsMap)
	if err != nil {
		return nil, err
	}
	symbols := make([]Symbol, 0, len(symbolsMap))
	for _, sym := range symbolsMap {
		symbols = append(symbols, sym)
	}
	sort.SliceStable(symbols, func(i, j int) bool { return symbols[i].ID < symbols[j].ID })
	var rtOccurrences []RenderTargetOccurrence
	for _, rt := range b.renderTargets {
		rtOccurrences = append(rtOccurrences, rt.decls...)
		rtOccurrences = append(rtOccurrences, rt.occ...)
	}
	sort.SliceStable(rtOccurrences, func(i, j int) bool {
		if !sameLocation(rtOccurrences[i].Location, rtOccurrences[j].Location) {
			return locationLess(rtOccurrences[i].Location, rtOccurrences[j].Location)
		}
		return rtOccurrences[i].Kind < rtOccurrences[j].Kind
	})
	limits := b.limits.list()
	fs.Diagnostics = diag.Normalize(append([]diag.Diagnostic(nil), fs.Diagnostics...))
	fs.SymbolCount = len(symbolsForFile(symbols, fileID.String()))
	fs.DeclarationCount = countDeclarationsForFile(symbols, fileID.String())
	fs.ReferenceCount = countReferencesForFile(references, fileID.String())
	fs.RenderTargetCount = len(rtOccurrences)
	fs.RelationCount = countRelationsForFile(relations, fileID.String())
	partial := len(limits) > 0 || fs.ParseStatus == "malformed" || fs.ParseStatus == "invalid-utf8" || fs.ParseStatus == "limit-exceeded"
	fs.DeclarationsObserved = b.declObserved
	fs.ReferencesObserved = b.refObserved
	fs.RelationsObserved = b.relObserved
	fs.RenderTargetsObserved = b.rtObserved
	var fileOverrides map[string]string
	if raw := b.visibilityOverrides[fileID.String()]; len(raw) > 0 {
		fileOverrides = make(map[string]string, len(raw))
		for k, v := range raw {
			fileOverrides[k] = v
		}
	}
	return &FileSyntax{
		File: *fs, Symbols: symbols, References: references, Relations: relations,
		Ambiguities: cloneAmbiguities(b.ambiguities), RenderTargets: rtOccurrences,
		RenderTargetSkips: cloneRenderSkips(b.renderSkips), LocalBindings: append([]LocalBinding(nil), b.locals...),
		Diagnostics: diag.Normalize(append([]diag.Diagnostic(nil), b.diagnostics...)),
		Limits:      limits, ContextStatus: ContextSyntaxOnly, Partial: partial,
		VisibilityOverrides: fileOverrides,
	}, nil
}

// FileSyntax is the immediate single-file syntax/declaration summary.
type FileSyntax struct {
	File                FileSummary
	Symbols             []Symbol
	References          []Reference
	Relations           []Relation
	Ambiguities         []AmbiguityRecord
	RenderTargets       []RenderTargetOccurrence
	RenderTargetSkips   []RenderTargetSkip
	LocalBindings       []LocalBinding
	Diagnostics         []diag.Diagnostic
	Limits              []LimitStatus
	ContextStatus       ContextStatus
	Partial             bool
	VisibilityOverrides map[string]string
	sourceLen           int
}

func singleFileVisibilityOverrides(fs *FileSyntax) map[string]map[string]string {
	if fs == nil || len(fs.VisibilityOverrides) == 0 {
		return nil
	}
	inner := make(map[string]string, len(fs.VisibilityOverrides))
	for k, v := range fs.VisibilityOverrides {
		inner[k] = v
	}
	return map[string]map[string]string{fs.File.ID.String(): inner}
}

// BuildSingleFile builds a limited single-file snapshot with syntax/declaration
// data plus global/core/API joins, without project-wide membership/edges.
func BuildSingleFile(ctx context.Context, fileID workspace.FileID, source []byte, opts Options) (*IndexSet, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	opts = opts.normalized()
	ctx = effectiveContext(ctx, opts)
	opts.Context = ctx
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Metadata == nil {
		if reg, err := metadata.Default(); err == nil {
			opts.Metadata = reg
		}
	}
	if fileID.Scope.Kind == "" {
		fileID.Scope.Kind = workspace.ScopeSingleFile
	}
	profile := indexProfile(opts, nil)
	reg := metadataForProfile(opts.Metadata, profile.id, profile.version)
	sigView := opts.Signatures
	if sigView == nil && profile.id != "" {
		if loaded, err := rbssigs.Load(profile.id); err == nil {
			sigView = loaded
		}
	}
	opts.Signatures = sigView
	opts.SkipBundledSignatures = true
	fs, err := BuildFileSyntax(ctx, fileID, source, opts)
	if err != nil {
		return nil, err
	}
	// Resolve references/relations against local file symbols + global
	// metadata/core/signature fallback only (never project-wide members).
	symbolMap := map[string]Symbol{}
	for _, sym := range fs.Symbols {
		symbolMap[sym.ID] = sym.clone()
	}
	b := newBuilder(ctx, opts, fileID.Scope.Root, fileID.Scope.Kind, nil)
	b.typeEnv = nil
	b.metadata = reg
	b.signatures = sigView
	b.profileID = profile.id
	b.release = profile.version
	b.confidence = profile.confidence
	b.exact = profile.exact
	b.versionSensitive = profile.versionSensitive
	refs := make([]Reference, 0, len(fs.References))
	for _, ref := range fs.References {
		cp := ref.clone()
		if cp.Kind != ReferenceRequire {
			cp.Status = RefUnknown
			cp.TargetID = ""
			cp.TargetFile = workspace.FileID{}
			cp.HasTargetFile = false
		}
		refs = append(refs, cp)
	}
	rels := cloneRelations(fs.Relations)
	for i := range rels {
		rels[i].Status = RefUnknown
		rels[i].TargetID = ""
	}
	b.refs = refs
	b.relations = rels
	resolvedRefs, resolvedRels, err := resolveIndexReferencesAndRelations(b, symbolMap)
	if err != nil {
		return nil, err
	}
	fs.References = resolvedRefs
	fs.Relations = resolvedRels
	fs.File.ReferenceCount = countReferencesForFile(resolvedRefs, fileID.String())
	symbols := make([]Symbol, 0, len(symbolMap))
	for _, sym := range symbolMap {
		symbols = append(symbols, sym.clone())
	}
	sort.SliceStable(symbols, func(i, j int) bool { return symbols[i].ID < symbols[j].ID })
	fs.Symbols = symbols
	var rtSymbols []RenderTargetSymbol
	byName := map[string][]RenderTargetOccurrence{}
	for _, occ := range fs.RenderTargets {
		byName[occ.Symbol] = append(byName[occ.Symbol], occ)
	}
	for name, occs := range byName {
		decls := []RenderTargetOccurrence{}
		usage := []RenderTargetOccurrence{}
		for _, occ := range occs {
			if occ.Kind == RenderTargetDeclaration {
				decls = append(decls, occ)
			} else {
				usage = append(usage, occ)
			}
		}
		rtSymbols = append(rtSymbols, RenderTargetSymbol{
			ID: CanonicalRenderTargetID(name), Name: name, Status: StatusDefinitive,
			Declarations: decls, Occurrences: usage, Locations: append([]RenderTargetOccurrence(nil), occs...),
			Provenance: []string{"F19 static render-target index"},
		})
	}
	sort.SliceStable(rtSymbols, func(i, j int) bool { return rtSymbols[i].Name < rtSymbols[j].Name })
	root := workspace.CanonicalAbsolute(fileID.Scope.Root)
	contextStatus := ContextSingleFile
	switch fileID.Scope.Kind {
	case workspace.ScopeStdinVirtual:
		contextStatus = ContextStdinVirtual
	case workspace.ScopeWorkspaceFallback:
		contextStatus = ContextWorkspaceFallback
	}
	revision := "single-file:" + fileID.String()
	parts := snapshotParts{
		ctx:   ctx,
		files: []FileSummary{fs.File}, symbols: fs.Symbols, references: fs.References,
		relations: fs.Relations, ambiguities: fs.Ambiguities, renderTargets: rtSymbols,
		renderSkips: fs.RenderTargetSkips, locals: fs.LocalBindings, diagnostics: fs.Diagnostics,
		limits: fs.Limits, partial: true, contextStatus: contextStatus,
		root: root, scopeKind: fileID.Scope.Kind,
		metadata: reg, signatures: sigView, typeEnv: opts.TypeEnvironment,
		profileID: profile.id, releaseVersion: profile.version, confidence: profile.confidence,
		exact: profile.exact, versionSensitive: profile.versionSensitive,
		tier: profile.tier, tierSource: profile.tierSource, tierStatus: profile.tierStatus,
		engineStatuses:    profile.engineStatuses,
		workspaceRevision: revision, configRBSPaths: normalizeRBSConfigPatterns(opts.ConfigRBSPaths, root),
		maxQueryResults: opts.MaxQueryResults, sourceBytes: fs.File.SourceBytes,
		visibilityOverrides: singleFileVisibilityOverrides(fs),
		declObserved:        fs.File.DeclarationsObserved, refObserved: fs.File.ReferencesObserved,
		relObserved: fs.File.RelationsObserved, rtObserved: fs.File.RenderTargetsObserved,
		generation: 0,
	}
	snap, err := finalizeSnapshot(parts)
	if err != nil {
		return nil, err
	}
	ws := workspace.Snapshot{
		WorkspaceRoot: snap.root, WorkspaceRoots: []string{snap.root}, Revision: revision,
	}
	return finalizeSet(ws, []*IndexSnapshot{snap}, 0), nil
}
