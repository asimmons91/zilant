package index

import (
	"context"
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

type limitTracker struct {
	items map[string]LimitStatus
}

func newLimitTracker() *limitTracker { return &limitTracker{items: map[string]LimitStatus{}} }

func (l *limitTracker) add(kind string, limit, observed int, phase string) {
	if l == nil {
		return
	}
	key := kind + "\x00" + phase
	if existing, ok := l.items[key]; ok {
		if observed > existing.Observed {
			existing.Observed = observed
		}
		l.items[key] = existing
		return
	}
	l.items[key] = LimitStatus{Kind: kind, Limit: limit, Observed: observed, Phase: phase}
}

func (l *limitTracker) list() []LimitStatus {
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

type rtBuilder struct {
	symbol string
	decls  []RenderTargetOccurrence
	occ    []RenderTargetOccurrence
}

type builder struct {
	ctx              context.Context
	opts             Options
	root             string
	scopeKind        workspace.ScopeKind
	loadGraph        *loadgraph.LoadGraph
	metadata         *metadata.Registry
	signatures       *rbssigs.ProfileView
	typeEnv          *typecheck.Environment
	profileID        string
	release          string
	confidence       string
	exact            bool
	versionSensitive bool
	limits           *limitTracker

	decls               map[string][]Declaration
	declCount           int
	declObserved        int
	symbolObserved      int
	refs                []Reference
	refObserved         int
	relations           []Relation
	relObserved         int
	ambiguities         []AmbiguityRecord
	renderTargets       map[string]*rtBuilder
	rtObserved          int
	renderSkips         []RenderTargetSkip
	locals              []LocalBinding
	diagnostics         []diag.Diagnostic
	diagObserved        int
	fileSummaries       map[string]*FileSummary
	fileOrder           []string
	bundledDeclarations []string
	bundledAliases      map[string][]string
	sigAvailability     map[string]string
	visibilityOverrides map[string]map[string]string
	rubyDepth           int
	currentFile         *FileSummary
}

func newBuilder(ctx context.Context, opts Options, root string, scopeKind workspace.ScopeKind, lg *loadgraph.LoadGraph) *builder {
	return &builder{
		ctx: ctx, opts: opts, root: root, scopeKind: scopeKind, loadGraph: lg,
		metadata: opts.Metadata, signatures: opts.Signatures, typeEnv: opts.TypeEnvironment,
		limits: newLimitTracker(),
		decls:  map[string][]Declaration{}, renderTargets: map[string]*rtBuilder{},
		fileSummaries:       map[string]*FileSummary{},
		bundledAliases:      map[string][]string{},
		sigAvailability:     map[string]string{},
		visibilityOverrides: map[string]map[string]string{},
	}
}

func (b *builder) addDeclaration(d Declaration) bool {
	if b == nil || d.ID == "" || d.SymbolID == "" {
		return false
	}
	b.declObserved++
	if fs := b.fileSummaries[d.Location.FileID.String()]; fs != nil {
		fs.DeclarationsObserved++
	}
	if b.declCount >= b.opts.MaxDeclarations {
		b.limits.add("declarations", b.opts.MaxDeclarations, b.declObserved, "extract")
		return false
	}
	if ValidateSymbolID(d.ID) != nil {
		return false
	}
	d.Location.Span, d.Location.Range = normalizeLocationSpan(d.Location.Span, d.Location.Range)
	b.decls[d.SymbolID] = append(b.decls[d.SymbolID], d)
	b.declCount++
	return true
}

func normalizeLocationSpan(span syntax.Span, r diag.Range) (syntax.Span, diag.Range) {
	if span.End < span.Start {
		span.End = span.Start
	}
	if r.EndOffset < r.StartOffset {
		r.EndOffset = r.StartOffset
	}
	return span, r
}

func (b *builder) addReference(r Reference) bool {
	if b == nil || r.Kind == "" {
		return false
	}
	b.refObserved++
	if fs := b.fileSummaries[r.Location.FileID.String()]; fs != nil {
		fs.ReferencesObserved++
	}
	if len(b.refs) >= b.opts.MaxReferences {
		b.limits.add("references", b.opts.MaxReferences, b.refObserved, "extract")
		return false
	}
	r.Location.Span, r.Location.Range = normalizeLocationSpan(r.Location.Span, r.Location.Range)
	if len(r.Provenance) == 0 {
		switch r.Source {
		case SourceRuby:
			r.Provenance = []string{"M1 parser AST reference"}
		case SourceProjectRBS, SourceInlineRBS, SourceProfileSignature:
			r.Provenance = []string{"F13 RBS reference (" + string(r.Source) + ")"}
		}
	}
	b.refs = append(b.refs, r)
	return true
}

func (b *builder) addRelation(r Relation) bool {
	if b == nil || r.SourceID == "" {
		return false
	}
	b.relObserved++
	if fs := b.fileSummaries[r.Location.FileID.String()]; fs != nil {
		fs.RelationsObserved++
	}
	if len(b.relations) >= b.opts.MaxRelations {
		b.limits.add("relations", b.opts.MaxRelations, b.relObserved, "extract")
		return false
	}
	r.Location.Span, r.Location.Range = normalizeLocationSpan(r.Location.Span, r.Location.Range)
	b.relations = append(b.relations, r)
	return true
}

func (b *builder) addAmbiguity(a AmbiguityRecord) {
	if b == nil {
		return
	}
	a.Location.Span, a.Location.Range = normalizeLocationSpan(a.Location.Span, a.Location.Range)
	b.ambiguities = append(b.ambiguities, a)
}

func (b *builder) addDiagnostic(d diag.Diagnostic) {
	if b == nil {
		return
	}
	b.diagObserved++
	if len(b.diagnostics) >= b.opts.MaxDiagnostics {
		b.limits.add("diagnostics", b.opts.MaxDiagnostics, b.diagObserved, "diagnostics")
		return
	}
	b.diagnostics = append(b.diagnostics, d)
}

func (b *builder) addLocalBinding(l LocalBinding) {
	if b == nil || strings.TrimSpace(l.Name) == "" {
		return
	}
	l.Location.Span, l.Location.Range = normalizeLocationSpan(l.Location.Span, l.Location.Range)
	b.locals = append(b.locals, l)
}

func (b *builder) addRenderTargetOccurrence(name, receiverForm string, kind RenderTargetOccurrenceKind, loc Location, prov []string) bool {
	if b == nil || name == "" {
		return false
	}
	b.rtObserved++
	if fs := b.fileSummaries[loc.FileID.String()]; fs != nil {
		fs.RenderTargetsObserved++
	}
	if b.rtObserved > b.opts.MaxRenderTargets {
		b.limits.add("render-targets", b.opts.MaxRenderTargets, b.rtObserved, "render-targets")
		return false
	}
	occID := fmt.Sprintf("%s@%s:%d-%d:%s", CanonicalRenderTargetID(name), loc.FileID.Path, loc.Span.Start, loc.Span.End, kind)
	occ := RenderTargetOccurrence{
		Symbol: name, ID: occID, Kind: kind,
		ReceiverForm: receiverForm, Source: SourceRuby, Location: loc,
		Provenance: append([]string(nil), prov...),
	}
	occ.Location.Span, occ.Location.Range = normalizeLocationSpan(occ.Location.Span, occ.Location.Range)
	rt := b.renderTargets[name]
	if rt == nil {
		rt = &rtBuilder{symbol: name}
		b.renderTargets[name] = rt
	}
	if kind == RenderTargetDeclaration {
		rt.decls = append(rt.decls, occ)
	} else {
		rt.occ = append(rt.occ, occ)
	}
	return true
}

func (b *builder) addRenderTargetSkip(skip RenderTargetSkip) {
	if b == nil {
		return
	}
	skip.Location.Span, skip.Location.Range = normalizeLocationSpan(skip.Location.Span, skip.Location.Range)
	b.renderSkips = append(b.renderSkips, skip)
}

func (b *builder) setAvailability(id, status string) {
	if b == nil || id == "" || status == "" {
		return
	}
	if _, exists := b.sigAvailability[id]; !exists {
		b.sigAvailability[id] = status
	}
}

func (b *builder) setVisibilityOverride(id, visibility string, fileID workspace.FileID) {
	if b == nil || id == "" || visibility == "" {
		return
	}
	key := fileID.String()
	if b.visibilityOverrides[key] == nil {
		b.visibilityOverrides[key] = map[string]string{}
	}
	b.visibilityOverrides[key][id] = visibility
}

func cloneVisibilityOverrides(in map[string]map[string]string) map[string]map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(in))
	for fileKey, overrides := range in {
		if len(overrides) == 0 {
			continue
		}
		inner := make(map[string]string, len(overrides))
		for id, vis := range overrides {
			inner[id] = vis
		}
		out[fileKey] = inner
	}
	return out
}

// effectiveVisibilityOverrides applies per-file visibility directives in
// deterministic canonical FileID order (later files win on conflict).
func effectiveVisibilityOverrides(in map[string]map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[string]string{}
	for _, fileKey := range keys {
		for id, vis := range in[fileKey] {
			if id != "" && vis != "" {
				out[id] = vis
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (b *builder) ensureFileSummary(id workspace.FileID) *FileSummary {
	key := id.String()
	if fs := b.fileSummaries[key]; fs != nil {
		return fs
	}
	path := id.Path
	fs := &FileSummary{ID: id, Path: path, RawPath: path, Status: FileIndexed}
	b.fileSummaries[key] = fs
	b.fileOrder = append(b.fileOrder, key)
	return fs
}
