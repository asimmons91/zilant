package index

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbstypes"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

func (s *IndexSnapshot) queryLimit() int {
	if s != nil && s.maxQueryResults > 0 {
		return s.maxQueryResults
	}
	return DefaultMaxQueryResults
}

type FileSummaryResult struct {
	ResultMeta
	Found bool        `json:"found"`
	File  FileSummary `json:"file"`
}

func (s *IndexSnapshot) FileSummary(id workspace.FileID) FileSummaryResult {
	if s == nil {
		return FileSummaryResult{}
	}
	f, ok := s.fileByID[id.String()]
	return FileSummaryResult{ResultMeta: s.meta(), Found: ok, File: f.clone()}
}

// FileByPath resolves a canonical relative or display path within this root.
func (s *IndexSnapshot) FileByPath(path string) FileSummaryResult {
	res := FileSummaryResult{}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	raw := strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	if raw == "" {
		return res
	}
	if strings.HasPrefix(raw, "/") || isSlashAbsolutePattern(raw) {
		rel, ok := workspace.RelUnder(s.root, workspace.CanonicalAbsolute(raw))
		if !ok || rel == "" {
			return res
		}
		raw = rel
	}
	rel := workspace.CanonicalizeRelative(raw)
	for _, f := range s.files {
		if f.ID.Path == rel || f.Path == rel || f.RawPath == rel || f.Path == raw || f.RawPath == raw {
			res.Found = true
			res.File = f.clone()
			return res
		}
	}
	return res
}

func (s *IndexSnapshot) Files() []FileSummary {
	if s == nil {
		return nil
	}
	out := cloneFileSummarySlice(s.files)
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *IndexSnapshot) FilesByRole(role workspace.Role) []FileSummary {
	if s == nil {
		return nil
	}
	limit := s.queryLimit()
	var out []FileSummary
	for _, f := range s.files {
		if f.Role == role {
			out = append(out, f.clone())
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (s *IndexSnapshot) FilesByStatus(status FileStatus) []FileSummary {
	if s == nil {
		return nil
	}
	limit := s.queryLimit()
	var out []FileSummary
	for _, f := range s.files {
		if f.Status == status {
			out = append(out, f.clone())
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (s *IndexSnapshot) FileDiagnostics(id workspace.FileID) []diag.Diagnostic {
	if s == nil {
		return nil
	}
	out := diag.Normalize(append([]diag.Diagnostic(nil), s.diagByFile[id.String()]...))
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *IndexSnapshot) Diagnostics() []diag.Diagnostic {
	if s == nil {
		return nil
	}
	out := diag.Normalize(append([]diag.Diagnostic(nil), s.diagnostics...))
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Reachability exposes F18 load-graph reachability for a file without
// recomputing it.
func (s *IndexSnapshot) Reachability(id workspace.FileID) loadgraph.ReachabilityInfo {
	if s != nil && s.loadGraph != nil {
		return s.loadGraph.Reachability(id)
	}
	status := loadgraph.ReachabilityUnindexed
	if s != nil {
		if fs, ok := s.fileByID[id.String()]; ok {
			status = loadgraph.ReachabilityNotApplicable
			if fs.Language == workspace.LangRuby {
				if s.contextStatus == ContextSingleFile || s.contextStatus == ContextStdinVirtual || s.contextStatus == ContextWorkspaceFallback {
					status = loadgraph.ReachabilityUnknown
				} else {
					status = fs.Reachability
					if status == "" {
						status = loadgraph.ReachabilityUnknown
					}
				}
			}
		} else if s.contextStatus == ContextFullProject {
			status = loadgraph.ReachabilityUnindexed
		} else {
			status = loadgraph.ReachabilityUnknown
		}
	}
	return loadgraph.ReachabilityInfo{FileID: id, Status: status}
}

// LoadGraph exposes the immutable F18 load graph consumed by this snapshot.
func (s *IndexSnapshot) LoadGraph() (*loadgraph.LoadGraph, bool) {
	if s == nil || s.loadGraph == nil {
		return nil, false
	}
	return s.loadGraph, true
}

func (s *IndexSnapshot) BootRoot() loadgraph.BootRoot {
	if s == nil || s.loadGraph == nil {
		return loadgraph.BootRoot{}
	}
	return s.loadGraph.BootRoot()
}

func (s *IndexSnapshot) ExplicitTestRoots() []loadgraph.ExplicitTestRoot {
	if s == nil || s.loadGraph == nil {
		return nil
	}
	return s.loadGraph.ExplicitTestRoots()
}

func (s *IndexSnapshot) CombinedReachableFiles() []workspace.FileID {
	if s == nil || s.loadGraph == nil {
		return nil
	}
	return s.loadGraph.CombinedReachable()
}

func (s *IndexSnapshot) ConditionalCandidateFiles() []workspace.FileID {
	if s == nil || s.loadGraph == nil {
		return nil
	}
	return s.loadGraph.ConditionalCandidateFiles()
}

func (s *IndexSnapshot) EdgesForFile(id workspace.FileID) []loadgraph.Edge {
	if s == nil || s.loadGraph == nil {
		return nil
	}
	return s.loadGraph.EdgesForFile(id)
}

func (s *IndexSnapshot) CallsForFile(id workspace.FileID) []loadgraph.CallRecord {
	if s == nil || s.loadGraph == nil {
		return nil
	}
	return s.loadGraph.CallsForFile(id)
}

func (s *IndexSnapshot) CallsAtSpan(id workspace.FileID, span syntax.Span) []loadgraph.CallRecord {
	if s == nil || s.loadGraph == nil {
		return nil
	}
	return s.loadGraph.CallsAtSpan(id, span)
}

func (s *IndexSnapshot) Call(id string) (loadgraph.CallRecord, bool) {
	if s == nil || s.loadGraph == nil {
		return loadgraph.CallRecord{}, false
	}
	return s.loadGraph.Call(id)
}

func (s *IndexSnapshot) BootReachableFiles() []workspace.FileID {
	if s != nil && s.loadGraph != nil {
		return s.loadGraph.BootReachable()
	}
	return nil
}

func (s *IndexSnapshot) ExplicitTestReachableFiles(root string) ([]workspace.FileID, bool) {
	if s != nil && s.loadGraph != nil {
		return s.loadGraph.ExplicitTestReachable(root)
	}
	return nil, false
}

// --- entity queries ---

type FallbackResult struct {
	Found          bool                    `json:"found"`
	Eligible       bool                    `json:"eligible"`
	EntityID       string                  `json:"entityId,omitempty"`
	Source         string                  `json:"source,omitempty"` // metadata-api | core-profile | signature-pack
	Kind           string                  `json:"kind,omitempty"`
	Status         string                  `json:"status"` // available | absent | uncertain | unavailable | unknown
	Confidence     string                  `json:"confidence,omitempty"`
	Contract       *metadata.ContractQuery `json:"contract,omitempty"`
	Lifecycle      *metadata.LifecycleInfo `json:"lifecycle,omitempty"`
	Provenance     []string                `json:"provenance,omitempty"`
	Reviewer       string                  `json:"reviewer,omitempty"`
	FallbackGlobal bool                    `json:"fallbackGlobal"`
}

func (f FallbackResult) clone() FallbackResult {
	cp := f
	if f.Contract != nil {
		c := *f.Contract
		c.Provenance = append([]string(nil), f.Contract.Provenance...)
		cp.Contract = &c
	}
	if f.Lifecycle != nil {
		l := *f.Lifecycle
		l.Provenance = append([]string(nil), f.Lifecycle.Provenance...)
		cp.Lifecycle = &l
	}
	cp.Provenance = append([]string(nil), f.Provenance...)
	return cp
}

// FallbackEntity returns explicit global/API/core/signature fallback
// intelligence for a name or ID without fabricating a local definition.
func (s *IndexSnapshot) FallbackEntity(query string) FallbackResult {
	if s == nil {
		return FallbackResult{Status: "unknown"}
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return FallbackResult{Status: "unknown"}
	}
	candidates := []string{query}
	if alt := MethodAlternateID(query); alt != "" {
		candidates = append(candidates, alt)
	}
	if s.metadataRegistry != nil {
		for _, cand := range dedupeStrings(candidates) {
			if canonical, ent, ok := s.metadataRegistry.ResolveAlias(cand); ok {
				fb := FallbackResult{
					Found: true, Eligible: true, EntityID: canonical, Source: "metadata-api",
					Kind: ent.Kind, Status: "available", Confidence: ent.Confidence,
					FallbackGlobal: true,
					Provenance:     append([]string(nil), ent.Provenance...), Reviewer: ent.Reviewer,
				}
				if ent.Kind != "" {
					fb.Kind = ent.Kind
				}
				if c, ok := s.metadataRegistry.Contract(canonical); ok {
					cc := c
					fb.Contract = &cc
				}
				if l, ok := s.metadataRegistry.LifecycleForProfile(canonical, s.profileID, s.releaseVersion); ok {
					ll := l
					fb.Lifecycle = &ll
					if ll.Status == "removed" {
						fb.Eligible = false
					}
				} else if ent.Lifecycle == "removed" {
					fb.Eligible = false
				}
				return fb
			}
		}
	}
	if s.metadataRegistry != nil {
		for _, cand := range dedupeStrings(candidates) {
			if avail, ok := s.metadataRegistry.RBSCoreAvailability(cand); ok {
				return FallbackResult{
					Found: true, Eligible: avail.Status == "available", EntityID: avail.ID,
					Source: "core-profile", Kind: avail.Kind, Status: avail.Status,
					FallbackGlobal: true, Provenance: coreEvidenceStrings(avail.Evidence), Reviewer: avail.Reviewer,
				}
			}
		}
	}
	if s.signatures != nil {
		for _, cand := range dedupeStrings(candidates) {
			if ent, ok := s.signatures.CoreEntity(cand); ok {
				return FallbackResult{
					Found: true, Eligible: ent.Status == "available", EntityID: ent.ID,
					Source: "core-profile", Kind: ent.Kind, Status: ent.Status,
					FallbackGlobal: true, Reviewer: ent.Reviewer,
				}
			}
		}
	}
	for _, cand := range dedupeStrings(candidates) {
		if avail := s.rbsAvailability[cand]; avail != "" {
			return FallbackResult{
				Found: true, Eligible: avail == "available", EntityID: cand,
				Source: "signature-pack", Status: avail, FallbackGlobal: true,
			}
		}
	}
	return FallbackResult{Status: "unknown"}
}

func cloneAbsenceJoinPtr(in *metadata.RBSAbsenceJoin) *metadata.RBSAbsenceJoin {
	if in == nil {
		return nil
	}
	cp := *in
	cp.Provenance = append([]string(nil), in.Provenance...)
	return &cp
}

func cloneCoreAvailability(in metadata.CoreAvailability) metadata.CoreAvailability {
	cp := in
	cp.Evidence = append([]metadata.CoreProvenance(nil), in.Evidence...)
	cp.Absence = cloneAbsenceJoinPtr(in.Absence)
	return cp
}

func coreEvidenceStrings(ev []metadata.CoreProvenance) []string {
	out := make([]string, 0, len(ev))
	for _, e := range ev {
		if e.Ref != "" {
			out = append(out, e.Ref)
		} else if e.Kind != "" {
			out = append(out, e.Kind)
		}
	}
	return out
}

type EntityResult struct {
	ResultMeta
	Found        bool              `json:"found"`
	EntityID     string            `json:"entityId,omitempty"`
	Status       SymbolStatus      `json:"status"`
	FallbackOnly bool              `json:"fallbackOnly,omitempty"`
	HasSymbol    bool              `json:"hasSymbol,omitempty"`
	Symbol       Symbol            `json:"symbol"`
	Declarations []Declaration     `json:"declarations,omitempty"`
	Aliases      []string          `json:"aliases,omitempty"`
	Ambiguities  []AmbiguityRecord `json:"ambiguities,omitempty"`
	Fallback     *FallbackResult   `json:"fallback,omitempty"`
}

func (s *IndexSnapshot) Entity(idOrName string) EntityResult {
	if s == nil {
		return EntityResult{}
	}
	res := EntityResult{ResultMeta: s.meta()}
	query := strings.TrimSpace(idOrName)
	if query == "" {
		return res
	}
	canonical := query
	if mapped, ok := s.aliasToID[query]; ok && mapped != query {
		canonical = mapped
	}
	if _, isExactID := s.symbolByID[query]; !isExactID && canonical == query {
		if ids := s.nameToIDs[query]; len(ids) == 1 {
			canonical = ids[0]
		} else if len(ids) > 1 {
			res.Found = true
			res.EntityID = query
			res.Status = StatusAmbiguous
			res.Aliases = append([]string(nil), ids...)
			for _, id := range ids {
				if sym, ok := s.symbolByID[id]; ok {
					for _, d := range sym.Declarations {
						res.Declarations = append(res.Declarations, d.clone())
					}
				}
			}
			sort.SliceStable(res.Declarations, func(i, j int) bool {
				return locationLess(res.Declarations[i].Location, res.Declarations[j].Location)
			})
			if fb := s.FallbackEntity(query); fb.Found {
				fbCopy := fb.clone()
				res.Fallback = &fbCopy
			}
			return res
		}
	}
	if sym, ok := s.symbolByID[canonical]; ok {
		res.Found = true
		res.HasSymbol = true
		res.EntityID = sym.ID
		res.Symbol = sym.clone()
		res.Declarations = make([]Declaration, len(sym.Declarations))
		for i, d := range sym.Declarations {
			res.Declarations[i] = d.clone()
		}
		res.Aliases = append([]string(nil), sym.Aliases...)
		res.Status = sym.Status
		res.Ambiguities = s.ambiguitiesForID(sym.ID)
		if fb := s.FallbackEntity(sym.ID); fb.Found {
			fbCopy := fb.clone()
			res.Fallback = &fbCopy
		}
		return res
	}
	if ambs := s.ambiguitiesForID(canonical); len(ambs) > 0 {
		res.Found = true
		res.EntityID = canonical
		res.Ambiguities = ambs
		res.Status = StatusUnknown
		for _, a := range ambs {
			if a.Status != "" {
				res.Status = a.Status
				if a.Status == StatusAmbiguous || a.Status == StatusDynamic {
					break
				}
			}
		}
		if fb := s.FallbackEntity(canonical); fb.Found {
			fbCopy := fb.clone()
			res.Fallback = &fbCopy
		}
		return res
	}
	if fb := s.FallbackEntity(query); fb.Found {
		res.Found = true
		res.FallbackOnly = true
		res.EntityID = fb.EntityID
		res.Status = StatusFallbackGlobal
		fbCopy := fb.clone()
		res.Fallback = &fbCopy
		if fb.Status == "absent" {
			res.Status = StatusAbsent
		} else if fb.Status == "uncertain" {
			res.Status = StatusUncertain
		} else if fb.Status == "unavailable" {
			res.Status = StatusUnavailable
		}
		return res
	}
	res.Status = StatusUnknown
	return res
}

func (s *IndexSnapshot) ambiguitiesForID(id string) []AmbiguityRecord {
	out := make([]AmbiguityRecord, 0)
	for _, a := range s.ambByID[id] {
		out = append(out, a.clone())
	}
	return out
}

func (s *IndexSnapshot) Ambiguities() []AmbiguityRecord {
	if s == nil {
		return nil
	}
	out := cloneAmbiguities(s.ambiguities)
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *IndexSnapshot) AmbiguitiesForFile(id workspace.FileID) []AmbiguityRecord {
	if s == nil {
		return nil
	}
	out := cloneAmbiguities(s.ambByFile[id.String()])
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

type SymbolSearchQuery struct {
	Query            string           `json:"query,omitempty"`
	Name             string           `json:"name,omitempty"`
	Kind             SymbolKind       `json:"kind,omitempty"`
	Owner            string           `json:"owner,omitempty"`
	FileID           workspace.FileID `json:"fileId,omitempty"`
	HasFile          bool             `json:"hasFile,omitempty"`
	Source           SourceKind       `json:"source,omitempty"`
	Status           SymbolStatus     `json:"status,omitempty"`
	IncludeFallbacks bool             `json:"includeFallbacks,omitempty"`
	Limit            int              `json:"limit,omitempty"`
	Offset           int              `json:"offset,omitempty"`
}

type SymbolSearchResult struct {
	ResultMeta
	Query     SymbolSearchQuery `json:"query"`
	Symbols   []Symbol          `json:"symbols,omitempty"`
	Total     int               `json:"total"`
	Truncated bool              `json:"truncated,omitempty"`
}

// SearchSymbols provides deterministic workspace symbol search with filtering,
// stable ID ordering, and result caps.
func (s *IndexSnapshot) SearchSymbols(q SymbolSearchQuery) SymbolSearchResult {
	res := SymbolSearchResult{Query: q}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	query := strings.ToLower(strings.TrimSpace(q.Query))
	name := strings.TrimSpace(q.Name)
	match := func(sym Symbol) bool {
		if q.Kind != "" && sym.Kind != q.Kind {
			return false
		}
		if q.Owner != "" && sym.Owner != CanonicalNamespace(q.Owner) {
			return false
		}
		if q.Status != "" && sym.Status != q.Status {
			return false
		}
		if q.Source != "" {
			found := false
			for _, d := range sym.Declarations {
				if d.Source == q.Source {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		if q.HasFile {
			found := false
			for _, d := range sym.Declarations {
				if d.Location.FileID == q.FileID {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		if name != "" && sym.Name != name && sym.QualifiedName != name && sym.ID != name {
			return false
		}
		if query != "" {
			hay := strings.ToLower(sym.ID + " " + sym.Name + " " + strings.Join(sym.Aliases, " "))
			if !strings.Contains(hay, query) {
				return false
			}
		}
		return true
	}
	for _, sym := range s.symbols {
		if match(sym) {
			res.Symbols = append(res.Symbols, sym.clone())
		}
	}
	if q.IncludeFallbacks && s.metadataRegistry != nil && s.metadataRegistry.Newest() != nil {
		for _, ent := range s.metadataRegistry.Newest().API.Entities {
			if q.Kind != "" && !fallbackKindMatches(q.Kind, ent.Kind) {
				continue
			}
			if q.Owner != "" && OwnerOf(ent.ID) != CanonicalNamespace(q.Owner) {
				continue
			}
			if q.Status != "" && q.Status != StatusFallbackGlobal {
				continue
			}
			if q.Source != "" && q.Source != SourceFallback {
				continue
			}
			if name != "" && ent.ID != name && SimpleName(ent.ID) != name {
				continue
			}
			hay := strings.ToLower(ent.ID + " " + ent.Summary + " " + strings.Join(ent.Aliases, " "))
			if query != "" && !strings.Contains(hay, query) {
				continue
			}
			if q.HasFile {
				continue
			}
			res.Symbols = append(res.Symbols, Symbol{
				ID: ent.ID, Name: SimpleName(ent.ID), QualifiedName: ent.ID,
				Kind: fallbackSymbolKind(ent.Kind), Owner: OwnerOf(ent.ID),
				Status: StatusFallbackGlobal, Aliases: append([]string(nil), ent.Aliases...),
				Sources: []SourceKind{SourceFallback}, Provenance: append([]string(nil), ent.Provenance...),
			})
		}
	}
	if q.IncludeFallbacks && s.signatures != nil {
		for _, ent := range s.signatures.CoreEntities() {
			if ent.Status != "available" {
				continue
			}
			if q.Kind != "" && !fallbackKindMatches(q.Kind, ent.Kind) {
				continue
			}
			if q.Owner != "" && OwnerOf(ent.ID) != CanonicalNamespace(q.Owner) {
				continue
			}
			if q.Status != "" && q.Status != StatusFallbackGlobal {
				continue
			}
			if q.Source != "" && q.Source != SourceFallback {
				continue
			}
			if name != "" && ent.ID != name && SimpleName(ent.ID) != name {
				continue
			}
			hay := strings.ToLower(ent.ID + " " + strings.Join(ent.Aliases, " "))
			if query != "" && !strings.Contains(hay, query) {
				continue
			}
			if q.HasFile {
				continue
			}
			res.Symbols = append(res.Symbols, Symbol{
				ID: ent.ID, Name: SimpleName(ent.ID), QualifiedName: ent.ID,
				Kind: fallbackSymbolKind(ent.Kind), Owner: OwnerOf(ent.ID),
				Status: StatusFallbackGlobal, Aliases: append([]string(nil), ent.Aliases...),
				Sources: []SourceKind{SourceFallback}, Provenance: coreEvidenceStrings(ent.Provenance),
			})
		}
	}
	sort.SliceStable(res.Symbols, func(i, j int) bool {
		if res.Symbols[i].ID != res.Symbols[j].ID {
			return res.Symbols[i].ID < res.Symbols[j].ID
		}
		return res.Symbols[i].Status < res.Symbols[j].Status
	})
	deduped := res.Symbols[:0]
	seenID := map[string]bool{}
	for _, sym := range res.Symbols {
		if seenID[sym.ID] {
			continue
		}
		seenID[sym.ID] = true
		deduped = append(deduped, sym)
	}
	res.Symbols = deduped
	res.Total = len(res.Symbols)
	limit := q.Limit
	if limit <= 0 || (s.maxQueryResults > 0 && limit > s.maxQueryResults) {
		limit = s.maxQueryResults
	}
	if limit <= 0 {
		limit = DefaultMaxQueryResults
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(res.Symbols) {
		res.Symbols = nil
		res.Truncated = false
		return res
	}
	remaining := res.Symbols[offset:]
	if len(remaining) > limit {
		remaining = remaining[:limit]
	}
	res.Truncated = offset+len(remaining) < res.Total
	res.Symbols = remaining
	return res
}

func fallbackSymbolKind(kind string) SymbolKind {
	switch kind {
	case "method":
		return SymbolInstanceMethod
	case "class":
		return SymbolClass
	case "module":
		return SymbolModule
	case "constant":
		return SymbolConstant
	default:
		return SymbolKind(kind)
	}
}

func fallbackKindMatches(want SymbolKind, got string) bool {
	switch want {
	case SymbolInstanceMethod, SymbolSingletonMethod, SymbolModuleFunction, SymbolAttribute, SymbolAlias:
		return got == "method" || strings.Contains(got, "method") || got == string(want)
	case SymbolClass, SymbolModule, SymbolConstant, SymbolInterface, SymbolGlobal, SymbolTypeAlias, SymbolMixin, SymbolField:
		switch want {
		case SymbolTypeAlias:
			return got == "type-alias" || got == "type_alias" || got == "typealias"
		case SymbolField:
			return got == "field" || got == "ivar" || got == "cvar"
		default:
			return want == SymbolKind(got)
		}
	}
	return false
}

// Members returns deterministic owner members/children (namespace nested
// entities and methods/attributes/constants).
func (s *IndexSnapshot) Members(ownerID string) []Symbol {
	if s == nil {
		return nil
	}
	owner := CanonicalNamespace(ownerID)
	var out []Symbol
	for _, sym := range s.symbols {
		if sym.Owner == owner {
			out = append(out, sym.clone())
			continue
		}
		if strings.HasPrefix(sym.ID, owner+"::") && sym.Owner == owner {
			out = append(out, sym.clone())
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	limit := s.maxQueryResults
	if limit <= 0 {
		limit = DefaultMaxQueryResults
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *IndexSnapshot) Namespaces() []Symbol {
	if s == nil {
		return nil
	}
	var out []Symbol
	limit := s.maxQueryResults
	if limit <= 0 {
		limit = DefaultMaxQueryResults
	}
	for _, sym := range s.symbols {
		if sym.Kind == SymbolClass || sym.Kind == SymbolModule || sym.Kind == SymbolInterface {
			out = append(out, sym.clone())
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

type DeclarationsResult struct {
	ResultMeta
	EntityID     string            `json:"entityId"`
	Found        bool              `json:"found"`
	Status       SymbolStatus      `json:"status"`
	Reopened     bool              `json:"reopened,omitempty"`
	Declarations []Declaration     `json:"declarations,omitempty"`
	Ambiguities  []AmbiguityRecord `json:"ambiguities,omitempty"`
	Fallback     *FallbackResult   `json:"fallback,omitempty"`
}

func (s *IndexSnapshot) Definitions(idOrName string) DeclarationsResult {
	res := DeclarationsResult{EntityID: idOrName}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	ent := s.Entity(idOrName)
	if ent.HasSymbol {
		res.Found = true
		res.EntityID = ent.EntityID
		res.Status = ent.Status
		res.Reopened = ent.Symbol.Reopened
		res.Declarations = ent.Declarations
		res.Ambiguities = ent.Ambiguities
		res.Fallback = ent.Fallback
		return res
	}
	if ent.Found && ent.Status == StatusAmbiguous && len(ent.Aliases) > 0 {
		// Multiple distinct canonical entities share this simple name; return
		// all candidate declarations/status without choosing a winner.
		res.Found = true
		res.EntityID = ent.EntityID
		res.Status = StatusAmbiguous
		res.Declarations = ent.Declarations
		res.Fallback = ent.Fallback
		return res
	}
	if len(ent.Ambiguities) > 0 {
		res.Found = true
		res.EntityID = ent.EntityID
		res.Status = ent.Status
		res.Ambiguities = ent.Ambiguities
		res.Fallback = ent.Fallback
		return res
	}
	if ent.FallbackOnly {
		res.Found = true
		res.EntityID = ent.EntityID
		res.Status = ent.Status
		res.Fallback = ent.Fallback
		return res
	}
	res.Status = StatusUnknown
	return res
}

// Declarations is an alias for Definitions.
func (s *IndexSnapshot) Declarations(idOrName string) DeclarationsResult {
	return s.Definitions(idOrName)
}

type LocationsResult struct {
	ResultMeta
	EntityID  string       `json:"entityId"`
	Found     bool         `json:"found"`
	Status    SymbolStatus `json:"status"`
	Locations []Location   `json:"locations,omitempty"`
	Total     int          `json:"total"`
	Truncated bool         `json:"truncated,omitempty"`
	Limit     int          `json:"limit,omitempty"`
}

// Locations returns the distinct source locations for an entity's
// declarations (including all reopened definitions), deterministically sorted.
func (s *IndexSnapshot) Locations(idOrName string) LocationsResult {
	res := LocationsResult{EntityID: idOrName, Status: StatusUnknown}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	ent := s.Entity(idOrName)
	res.Status = ent.Status
	if ent.Found {
		res.Found = true
	}
	if ent.EntityID != "" {
		res.EntityID = ent.EntityID
	}
	if len(ent.Declarations) == 0 {
		return res
	}
	seen := map[string]bool{}
	var locs []Location
	for _, d := range ent.Declarations {
		key := d.Location.FileID.String() + "|" + fmt.Sprintf("%d-%d", d.Location.Span.Start, d.Location.Span.End) + "|" + d.Location.Path
		if seen[key] {
			continue
		}
		seen[key] = true
		locs = append(locs, d.Location)
	}
	sort.SliceStable(locs, func(i, j int) bool { return locationLess(locs[i], locs[j]) })
	res.Total = len(locs)
	limit := s.maxQueryResults
	if limit <= 0 {
		limit = DefaultMaxQueryResults
	}
	res.Limit = limit
	if len(locs) > limit {
		locs = locs[:limit]
		res.Truncated = true
	}
	res.Locations = locs
	return res
}

type ReferencesResult struct {
	ResultMeta
	EntityID   string       `json:"entityId"`
	Found      bool         `json:"found"`
	Status     SymbolStatus `json:"status"`
	References []Reference  `json:"references,omitempty"`
	Total      int          `json:"total"`
	Truncated  bool         `json:"truncated,omitempty"`
	Limit      int          `json:"limit,omitempty"`
}

func (s *IndexSnapshot) References(idOrName string) ReferencesResult {
	res := ReferencesResult{EntityID: idOrName, Status: StatusUnknown}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	query := strings.TrimSpace(idOrName)
	if query == "" {
		return res
	}
	canonical := query
	ent := s.Entity(query)
	if ent.Found && ent.EntityID != "" {
		canonical = ent.EntityID
		res.Status = ent.Status
		res.Found = true
	}
	if mapped, ok := s.aliasToID[query]; ok {
		canonical = mapped
		if _, exists := s.symbolByID[mapped]; exists {
			res.Found = true
		}
	}
	if !res.Found {
		return res
	}
	var refs []Reference
	if !ent.HasSymbol && ent.Status == StatusAmbiguous && len(ent.Aliases) > 0 {
		// Aggregate references for every ambiguous candidate; the result status
		// remains ambiguous so callers never treat it as one resolved target.
		seen := map[string]bool{}
		for _, id := range ent.Aliases {
			for _, r := range s.refsByTarget[id] {
				if seen[r.ID] {
					continue
				}
				seen[r.ID] = true
				refs = append(refs, r)
			}
		}
		sort.SliceStable(refs, func(i, j int) bool { return locationLess(refs[i].Location, refs[j].Location) })
	} else {
		refs = s.refsByTarget[canonical]
		if len(refs) == 0 && ent.HasSymbol && ent.Symbol.AliasTarget != "" {
			refs = s.refsByTarget[ent.Symbol.AliasTarget]
		}
	}
	res.Total = len(refs)
	limit := s.maxQueryResults
	if limit <= 0 {
		limit = DefaultMaxQueryResults
	}
	res.Limit = limit
	if len(refs) > limit {
		refs = refs[:limit]
		res.Truncated = true
	}
	res.References = make([]Reference, 0, len(refs))
	for _, r := range refs {
		res.References = append(res.References, r.clone())
	}
	return res
}

func (s *IndexSnapshot) ReferencesForFile(id workspace.FileID) []Reference {
	if s == nil {
		return nil
	}
	src := s.refsByFile[id.String()]
	limit := s.queryLimit()
	if len(src) > limit {
		src = src[:limit]
	}
	out := make([]Reference, len(src))
	for i, r := range src {
		out[i] = r.clone()
	}
	return out
}

func (s *IndexSnapshot) ReferencesAt(id workspace.FileID, span syntax.Span) []Reference {
	if s == nil {
		return nil
	}
	limit := s.queryLimit()
	var out []Reference
	for _, r := range s.refsByFile[id.String()] {
		if r.Location.Span.Start == span.Start && r.Location.Span.End == span.End {
			out = append(out, r.clone())
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

type DocumentSymbol struct {
	SymbolID string       `json:"symbolId"`
	Name     string       `json:"name"`
	Kind     SymbolKind   `json:"kind"`
	Status   SymbolStatus `json:"status"`
	Owner    string       `json:"owner,omitempty"`
	Location Location     `json:"location"`
}

type DocumentSymbolsResult struct {
	ResultMeta
	FileID    workspace.FileID `json:"fileId"`
	Found     bool             `json:"found"`
	Symbols   []DocumentSymbol `json:"symbols,omitempty"`
	Total     int              `json:"total,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
	Limit     int              `json:"limit,omitempty"`
}

func (s *IndexSnapshot) DocumentSymbols(id workspace.FileID) DocumentSymbolsResult {
	res := DocumentSymbolsResult{FileID: id}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if _, ok := s.fileByID[id.String()]; ok {
		res.Found = true
	}
	key := id.String()
	for _, symID := range s.symbolsByFile[key] {
		sym, ok := s.symbolByID[symID]
		if !ok {
			continue
		}
		for _, d := range sym.Declarations {
			if d.Location.FileID != id {
				continue
			}
			res.Symbols = append(res.Symbols, DocumentSymbol{
				SymbolID: sym.ID, Name: d.Name, Kind: d.Kind, Status: sym.Status,
				Owner: d.Owner, Location: d.Location,
			})
		}
	}
	sort.SliceStable(res.Symbols, func(i, j int) bool {
		if res.Symbols[i].Location.Span.Start != res.Symbols[j].Location.Span.Start {
			return res.Symbols[i].Location.Span.Start < res.Symbols[j].Location.Span.Start
		}
		if res.Symbols[i].SymbolID != res.Symbols[j].SymbolID {
			return res.Symbols[i].SymbolID < res.Symbols[j].SymbolID
		}
		return res.Symbols[i].Kind < res.Symbols[j].Kind
	})
	seen := map[string]bool{}
	uniq := res.Symbols[:0]
	for _, ds := range res.Symbols {
		key := ds.SymbolID + "|" + string(ds.Kind) + "|" + ds.Location.FileID.String() + "|" + fmt.Sprintf("%d-%d", ds.Location.Span.Start, ds.Location.Span.End)
		if seen[key] {
			continue
		}
		seen[key] = true
		uniq = append(uniq, ds)
	}
	res.Symbols = uniq
	res.Total = len(res.Symbols)
	res.Limit = s.queryLimit()
	if len(res.Symbols) > res.Limit {
		res.Symbols = res.Symbols[:res.Limit]
		res.Truncated = true
	}
	return res
}

type ScopeInfo struct {
	SymbolID string       `json:"symbolId"`
	Name     string       `json:"name"`
	Kind     SymbolKind   `json:"kind"`
	Status   SymbolStatus `json:"status"`
	Location Location     `json:"location"`
}

type EnclosingScopeResult struct {
	ResultMeta
	FileID        workspace.FileID `json:"fileId"`
	Found         bool             `json:"found"`
	Offset        int              `json:"offset"`
	Scopes        []ScopeInfo      `json:"scopes,omitempty"`
	LocalBindings []LocalBinding   `json:"localBindings,omitempty"`
}

func (s *IndexSnapshot) EnclosingScope(id workspace.FileID, offset int) EnclosingScopeResult {
	res := EnclosingScopeResult{FileID: id, Offset: offset}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if _, ok := s.fileByID[id.String()]; ok {
		res.Found = true
	}
	type scoped struct {
		info ScopeInfo
		size int
	}
	var scopes []scoped
	for _, symID := range s.symbolsByFile[id.String()] {
		sym, ok := s.symbolByID[symID]
		if !ok {
			continue
		}
		if sym.Kind != SymbolClass && sym.Kind != SymbolModule && sym.Kind != SymbolInterface &&
			!IsCallableKind(sym.Kind) && sym.Kind != SymbolField {
			continue
		}
		for _, d := range sym.Declarations {
			if d.Location.FileID != id {
				continue
			}
			inSpan := d.Location.Span.Start <= offset && (offset < d.Location.Span.End || (d.Location.Span.Start == d.Location.Span.End && offset == d.Location.Span.Start))
			if inSpan {
				scopes = append(scopes, scoped{
					info: ScopeInfo{SymbolID: sym.ID, Name: sym.Name, Kind: sym.Kind, Status: sym.Status, Location: d.Location},
					size: d.Location.Span.End - d.Location.Span.Start,
				})
			}
		}
	}
	sort.SliceStable(scopes, func(i, j int) bool {
		if scopes[i].size != scopes[j].size {
			return scopes[i].size < scopes[j].size
		}
		return scopes[i].info.SymbolID < scopes[j].info.SymbolID
	})
	enclosingIDs := map[string]bool{id.String(): true}
	innermostCallable := ""
	for _, sc := range scopes {
		res.Scopes = append(res.Scopes, sc.info)
		enclosingIDs[sc.info.SymbolID] = true
		if innermostCallable == "" && IsCallableKind(sc.info.Kind) {
			innermostCallable = sc.info.SymbolID
		}
	}
	added := map[string]bool{}
	addLocal := func(lb LocalBinding) {
		key := lb.ScopeID + "|" + lb.Name + "|" + lb.Kind + "|" + lb.Location.FileID.String() + "|" + spanKey(lb.Location.Span)
		if added[key] {
			return
		}
		added[key] = true
		res.LocalBindings = append(res.LocalBindings, lb)
	}
	for _, lb := range s.localsByFile[id.String()] {
		if innermostCallable != "" {
			if lb.ScopeID != innermostCallable {
				continue
			}
		} else if !enclosingIDs[lb.ScopeID] {
			continue
		}
		if lb.ScopeSpan.Start != 0 || lb.ScopeSpan.End != 0 {
			inSpan := lb.ScopeSpan.Start <= offset && (offset < lb.ScopeSpan.End || (lb.ScopeSpan.Start == lb.ScopeSpan.End && offset == lb.ScopeSpan.Start))
			if !inSpan {
				continue
			}
		}
		if lb.Kind != "param" && lb.Kind != "block-param" && lb.Location.Span.Start > offset {
			continue
		}
		addLocal(lb)
	}
	sort.SliceStable(res.LocalBindings, func(i, j int) bool {
		if res.LocalBindings[i].Location.Span.Start != res.LocalBindings[j].Location.Span.Start {
			return res.LocalBindings[i].Location.Span.Start < res.LocalBindings[j].Location.Span.Start
		}
		return res.LocalBindings[i].Name < res.LocalBindings[j].Name
	})
	limit := s.queryLimit()
	if len(res.Scopes) > limit {
		res.Scopes = res.Scopes[:limit]
	}
	if len(res.LocalBindings) > limit {
		res.LocalBindings = res.LocalBindings[:limit]
	}
	return res
}

// --- render-target queries ---

type RenderTargetResult struct {
	ResultMeta
	Query             string             `json:"query"`
	Found             bool               `json:"found"`
	Status            SymbolStatus       `json:"status"`
	Target            RenderTargetSymbol `json:"target"`
	TotalDeclarations int                `json:"totalDeclarations,omitempty"`
	TotalOccurrences  int                `json:"totalOccurrences,omitempty"`
	TotalLocations    int                `json:"totalLocations,omitempty"`
	Truncated         bool               `json:"truncated,omitempty"`
	Limit             int                `json:"limit,omitempty"`
}

func (s *IndexSnapshot) RenderTargets() []RenderTargetSymbol {
	if s == nil {
		return nil
	}
	out := cloneRenderTargets(s.renderTargets)
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *IndexSnapshot) RenderTarget(query string) RenderTargetResult {
	res := RenderTargetResult{Query: query}
	if s == nil {
		res.Status = StatusUnknown
		return res
	}
	res.ResultMeta = s.meta()
	q := strings.TrimSpace(query)
	if strings.HasPrefix(q, "render-target:") {
		q = strings.TrimPrefix(q, "render-target:")
	}
	if strings.HasPrefix(q, ":") {
		q = strings.TrimPrefix(q, ":")
	}
	id := CanonicalRenderTargetID(q)
	rt, ok := s.rtByName[q]
	if !ok {
		rt, ok = s.rtByID[id]
	}
	if !ok {
		res.Status = StatusUnknown
		return res
	}
	res.Found = true
	res.Status = rt.Status
	res.Target = rt.clone()
	res.TotalDeclarations = len(res.Target.Declarations)
	res.TotalOccurrences = len(res.Target.Occurrences)
	res.TotalLocations = len(res.Target.Locations)
	limit := s.queryLimit()
	res.Limit = limit
	if len(res.Target.Declarations) > limit {
		res.Target.Declarations = res.Target.Declarations[:limit]
		res.Truncated = true
	}
	if len(res.Target.Occurrences) > limit {
		res.Target.Occurrences = res.Target.Occurrences[:limit]
		res.Truncated = true
	}
	if len(res.Target.Locations) > limit {
		res.Target.Locations = res.Target.Locations[:limit]
		res.Truncated = true
	}
	return res
}

func (s *IndexSnapshot) RenderTargetDeclarations(query string) []RenderTargetOccurrence {
	res := s.RenderTarget(query)
	if !res.Found {
		return nil
	}
	return cloneRTocc(res.Target.Declarations)
}

func (s *IndexSnapshot) RenderTargetOccurrences(query string) []RenderTargetOccurrence {
	res := s.RenderTarget(query)
	if !res.Found {
		return nil
	}
	return cloneRTocc(res.Target.Occurrences)
}

type RenderTargetCompletionCandidate struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Insert string `json:"insert"`
}

func (s *IndexSnapshot) RenderTargetCompletionCandidates(prefix string, limit int) []RenderTargetCompletionCandidate {
	if s == nil {
		return nil
	}
	prefix = strings.TrimPrefix(strings.TrimSpace(prefix), ":")
	if limit <= 0 || (s.maxQueryResults > 0 && limit > s.maxQueryResults) {
		limit = s.maxQueryResults
	}
	if limit <= 0 {
		limit = DefaultMaxQueryResults
	}
	var out []RenderTargetCompletionCandidate
	for _, rt := range s.renderTargets {
		if prefix != "" && !strings.HasPrefix(rt.Name, prefix) {
			continue
		}
		out = append(out, RenderTargetCompletionCandidate{ID: rt.ID, Name: rt.Name, Insert: ":" + rt.Name})
		if len(out) >= limit {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *IndexSnapshot) RenderTargetSkips() []RenderTargetSkip {
	if s == nil {
		return nil
	}
	out := cloneRenderSkips(s.renderSkips)
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *IndexSnapshot) RenderTargetSkipsForFile(id workspace.FileID) []RenderTargetSkip {
	if s == nil {
		return nil
	}
	out := cloneRenderSkips(s.rtSkipsByFile[id.String()])
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

// --- relations/joins ---

func (s *IndexSnapshot) Relations(entityID string) []Relation {
	if s == nil {
		return nil
	}
	var out []Relation
	seen := map[string]bool{}
	add := func(list []Relation) {
		for _, r := range list {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			out = append(out, r.clone())
		}
	}
	add(s.relationsBySrc[entityID])
	add(s.relationsByDst[entityID])
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *IndexSnapshot) AllRelations() []Relation {
	if s == nil {
		return nil
	}
	out := cloneRelations(s.relations)
	if limit := s.queryLimit(); len(out) > limit {
		out = out[:limit]
	}
	return out
}

type TierJoin struct {
	Tier      string                         `json:"tier"`
	Available bool                           `json:"available"`
	Query     metadata.TierAvailabilityQuery `json:"query"`
}

type MetadataJoinResult struct {
	ResultMeta
	Query            string                               `json:"query"`
	EntityID         string                               `json:"entityId,omitempty"`
	Known            bool                                 `json:"known"`
	Status           string                               `json:"status"` // available | unknown | unavailable
	Confidence       string                               `json:"confidence,omitempty"`
	Entity           metadata.APIEntity                   `json:"entity,omitempty"`
	Contract         *metadata.ContractQuery              `json:"contract,omitempty"`
	Schemas          []metadata.ContractSchema            `json:"schemas,omitempty"`
	Lifecycle        *metadata.LifecycleInfo              `json:"lifecycle,omitempty"`
	CoreAvailability *metadata.CoreAvailability           `json:"coreAvailability,omitempty"`
	Absence          *metadata.RBSAbsenceJoin             `json:"absence,omitempty"`
	Tiers            []TierJoin                           `json:"tiers,omitempty"`
	AssetAnnotations []metadata.NormalizedAssetAnnotation `json:"assetAnnotations,omitempty"`
	SourceResolvers  []metadata.SourceResolver            `json:"sourceResolvers,omitempty"`
	Provenance       []string                             `json:"provenance,omitempty"`
}

func (s *IndexSnapshot) MetadataJoin(entityID string) MetadataJoinResult {
	res := MetadataJoinResult{Query: entityID, Status: "unknown"}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if s.metadataRegistry == nil {
		return res
	}
	entityID = strings.TrimSpace(entityID)
	if entityID == "" {
		return res
	}
	canonical := entityID
	var ent metadata.APIEntity
	known := false
	if c, e, ok := s.metadataRegistry.ResolveAlias(entityID); ok {
		canonical = c
		ent = e
		known = true
	}
	if !known {
		if s.metadataRegistry != nil {
			if avail, ok := s.metadataRegistry.RBSCoreAvailability(entityID); ok {
				cp := cloneCoreAvailability(avail)
				res.Known = true
				res.EntityID = avail.ID
				res.CoreAvailability = &cp
				res.Absence = cloneAbsenceJoinPtr(avail.Absence)
				res.Provenance = coreEvidenceStrings(avail.Evidence)
				switch avail.Status {
				case "available":
					res.Status = "available"
				case "absent", "unavailable":
					res.Status = "unavailable"
				default:
					res.Status = "unknown"
				}
				return res
			}
			if aj, ok := s.metadataRegistry.AbsenceJoin(entityID); ok {
				cp := cloneAbsenceJoinPtr(&aj)
				res.Known = true
				res.EntityID = entityID
				res.Absence = cp
				res.Status = "unavailable"
				return res
			}
		}
		return res
	}
	res.Known = true
	res.Status = "available"
	res.EntityID = canonical
	res.Entity = ent
	res.Confidence = ent.Confidence
	res.Provenance = append([]string(nil), ent.Provenance...)
	if c, ok := s.metadataRegistry.Contract(canonical); ok {
		cc := c
		res.Contract = &cc
	}
	res.Schemas = s.metadataRegistry.SchemasForOwner(canonical)
	if l, ok := s.metadataRegistry.LifecycleForProfile(canonical, s.profileID, s.releaseVersion); ok {
		ll := l
		res.Lifecycle = &ll
		if ll.Status == "removed" {
			res.Status = "unavailable"
		}
	}
	if avail, ok := s.metadataRegistry.RBSCoreAvailability(canonical); ok {
		cp := cloneCoreAvailability(avail)
		res.CoreAvailability = &cp
	}
	if aj, ok := s.metadataRegistry.AbsenceJoin(canonical); ok {
		res.Absence = cloneAbsenceJoinPtr(&aj)
	} else if aj, ok := s.metadataRegistry.AbsenceJoin(entityID); ok {
		res.Absence = cloneAbsenceJoinPtr(&aj)
	}
	for _, tier := range []string{"standard", "indie", "pro"} {
		if q, ok := s.metadataRegistry.TierAvailability(canonical, tier); ok {
			res.Tiers = append(res.Tiers, TierJoin{Tier: tier, Available: q.Authoritative && q.Status == "allowed", Query: q})
		}
	}
	res.AssetAnnotations = s.metadataRegistry.AssetAnnotationsForEntity(canonical)
	res.SourceResolvers = s.metadataRegistry.SourceResolvers(canonical)
	return res
}

// --- additional metadata/RBS/type/HLSL/config joins ---

type ContractJoinResult struct {
	ResultMeta
	Query    string                  `json:"query"`
	Found    bool                    `json:"found"`
	Contract *metadata.ContractQuery `json:"contract,omitempty"`
}

func (s *IndexSnapshot) ContractJoin(idOrEntity string) ContractJoinResult {
	res := ContractJoinResult{Query: idOrEntity}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if s.metadataRegistry == nil || strings.TrimSpace(idOrEntity) == "" {
		return res
	}
	if c, ok := s.metadataRegistry.ContractByID(idOrEntity); ok {
		cc := c
		res.Contract = &cc
		res.Found = true
		return res
	}
	if c, ok := s.metadataRegistry.Contract(idOrEntity); ok {
		cc := c
		res.Contract = &cc
		res.Found = true
	}
	return res
}

type SchemaJoinResult struct {
	ResultMeta
	Query  string                     `json:"query"`
	Found  bool                       `json:"found"`
	Schema *metadata.ContractSchema   `json:"schema,omitempty"`
	Field  *metadata.SchemaFieldQuery `json:"field,omitempty"`
	Enum   *metadata.EnumDomainQuery  `json:"enum,omitempty"`
}

func (s *IndexSnapshot) SchemaJoin(id string) SchemaJoinResult {
	res := SchemaJoinResult{Query: id}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if s.metadataRegistry == nil || strings.TrimSpace(id) == "" {
		return res
	}
	if sc, ok := s.metadataRegistry.Schema(id); ok {
		c := sc
		res.Schema = &c
		res.Found = true
	}
	if f, ok := s.metadataRegistry.SchemaField(id); ok {
		c := f
		res.Field = &c
		res.Found = true
	}
	if en, ok := s.metadataRegistry.EnumDomain(id); ok {
		c := en
		res.Enum = &c
		res.Found = true
	}
	return res
}

type ConfigJoinResult struct {
	ResultMeta
	SchemaID   string                     `json:"schemaId,omitempty"`
	Name       string                     `json:"name,omitempty"`
	Found      bool                       `json:"found"`
	Schema     *metadata.ConfigSchema     `json:"schema,omitempty"`
	Key        *metadata.ConfigKeyQuery   `json:"key,omitempty"`
	Derived    *metadata.DerivedConfigKey `json:"derived,omitempty"`
	Suggestion *metadata.ConfigSuggestion `json:"suggestion,omitempty"`
}

func (s *IndexSnapshot) ConfigJoin(schemaID, name string) ConfigJoinResult {
	res := ConfigJoinResult{SchemaID: schemaID, Name: name}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if s.metadataRegistry == nil {
		return res
	}
	if sc, ok := s.metadataRegistry.ConfigSchema(schemaID); ok {
		c := sc
		res.Schema = &c
		res.Found = true
	}
	if k, ok := s.metadataRegistry.ConfigKey(schemaID, name); ok {
		c := k
		res.Key = &c
		res.Found = true
		if c.Derived != nil {
			d := *c.Derived
			d.Provenance = append([]string(nil), c.Derived.Provenance...)
			res.Derived = &d
		}
	}
	if d, ok := s.metadataRegistry.ConfigDerivedKey(schemaID, name); ok && res.Derived == nil {
		c := d
		res.Derived = &c
		res.Found = true
	}
	if sug, ok := s.metadataRegistry.ConfigSuggestion(schemaID, name); ok {
		c := sug
		res.Suggestion = &c
		res.Found = true
	}
	return res
}

type HLSLJoinResult struct {
	ResultMeta
	Found          bool                           `json:"found"`
	Profile        metadata.HLSLProfile           `json:"profile,omitempty"`
	OverflowRuleID string                         `json:"overflowRuleId,omitempty"`
	OverflowRule   *metadata.HLSLRuleIDResolution `json:"overflowRule,omitempty"`
	RuleIDMappings []metadata.HLSLRuleIDMapping   `json:"ruleIdMappings,omitempty"`
}

func (s *IndexSnapshot) HLSLJoin() HLSLJoinResult {
	res := HLSLJoinResult{}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if s.metadataRegistry == nil {
		return res
	}
	profile := s.metadataRegistry.HLSLProfile()
	res.Profile = profile
	for _, m := range profile.RuleIDMappings {
		m.Provenance = append([]string(nil), m.Provenance...)
		res.RuleIDMappings = append(res.RuleIDMappings, m)
	}
	res.Found = profile.EntryPoint != "" || len(profile.Features) > 0 || len(profile.Stages) > 0 || len(profile.RuleIDMappings) > 0 || len(profile.Provenance) > 0
	if raw, resolution, ok := s.metadataRegistry.HLSLRenderTargetOverflowRuleID(); ok {
		res.OverflowRuleID = raw
		cp := resolution
		cp.Provenance = append([]string(nil), resolution.Provenance...)
		res.OverflowRule = &cp
		res.Found = true
	}
	return res
}

func (s *IndexSnapshot) ResolveHLSLRuleID(raw string) (metadata.HLSLRuleIDResolution, bool) {
	if s == nil || s.metadataRegistry == nil {
		return metadata.HLSLRuleIDResolution{}, false
	}
	return s.metadataRegistry.ResolveHLSLRuleID(raw)
}

type CoreAvailabilityJoinResult struct {
	ResultMeta
	Query        string                     `json:"query"`
	Found        bool                       `json:"found"`
	Availability *metadata.CoreAvailability `json:"availability,omitempty"`
	Absence      *metadata.RBSAbsenceJoin   `json:"absence,omitempty"`
}

func (s *IndexSnapshot) CoreAvailabilityJoin(id string) CoreAvailabilityJoinResult {
	res := CoreAvailabilityJoinResult{Query: id}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	if s.metadataRegistry == nil || strings.TrimSpace(id) == "" {
		return res
	}
	if avail, ok := s.metadataRegistry.RBSCoreAvailability(id); ok {
		cp := avail
		res.Availability = &cp
		res.Absence = avail.Absence
		res.Found = true
	}
	if aj, ok := s.metadataRegistry.AbsenceJoin(id); ok && res.Absence == nil {
		cp := aj
		res.Absence = &cp
		res.Found = true
	}
	return res
}

type RBSJoinResult struct {
	ResultMeta
	Query           string                     `json:"query"`
	EntityID        string                     `json:"entityId,omitempty"`
	Known           bool                       `json:"known"`
	Availability    string                     `json:"availability"` // available | absent | uncertain | unknown | local
	Status          SymbolStatus               `json:"status"`
	HasCoreEntity   bool                       `json:"hasCoreEntity,omitempty"`
	CoreEntity      metadata.CoreProfileEntity `json:"coreEntity,omitempty"`
	SignatureLayer  string                     `json:"signatureLayer,omitempty"`
	SignatureID     string                     `json:"signatureId,omitempty"`
	SignatureStatus string                     `json:"signatureStatus,omitempty"`
	Declarations    []Declaration              `json:"declarations,omitempty"`
	Joins           []metadata.RBSJoinRow      `json:"joins,omitempty"`
	Provenance      []string                   `json:"provenance,omitempty"`
}

func (s *IndexSnapshot) RBSJoin(entityID string) RBSJoinResult {
	res := RBSJoinResult{Query: entityID, Availability: "unknown", Status: StatusUnknown}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	query := strings.TrimSpace(entityID)
	if query == "" {
		return res
	}
	canonical := query
	if mapped, ok := s.aliasToID[query]; ok {
		canonical = mapped
	} else if strings.HasPrefix(query, "render-target:") {
		canonical = query
	}
	if ent := s.Entity(query); ent.Found && ent.EntityID != "" {
		if _, isSym := s.symbolByID[canonical]; !isSym {
			canonical = ent.EntityID
		}
	}
	res.EntityID = canonical
	setAvailability := func(avail string) {
		if avail == "" {
			return
		}
		if res.Availability == "unknown" || (res.Availability == "local" && avail != "local") {
			res.Availability = avail
			res.Known = true
			switch avail {
			case "available", "local":
				if res.Status == StatusUnknown {
					res.Status = StatusDefinitive
				}
			case "absent":
				res.Status = StatusAbsent
			case "uncertain":
				res.Status = StatusUncertain
			case "unavailable":
				res.Status = StatusUnavailable
			}
		}
	}
	if s.metadataRegistry != nil {
		if avail, ok := s.metadataRegistry.RBSCoreAvailability(canonical); ok {
			res.Known = true
			res.HasCoreEntity = true
			res.CoreEntity = metadata.CoreProfileEntity{
				ID: avail.ID, Kind: avail.Kind, Status: avail.Status,
				Provenance: append([]metadata.CoreProvenance(nil), avail.Evidence...), Reviewer: avail.Reviewer,
			}
			res.Provenance = append(res.Provenance, coreEvidenceStrings(avail.Evidence)...)
			setAvailability(avail.Status)
		}
	}
	if s.signatures != nil {
		joins := s.signatures.Joins()
		for _, row := range joins.Rows {
			if row.TargetID == canonical || row.SourceID == canonical {
				row.Provenance = append([]string(nil), row.Provenance...)
				res.Joins = append(res.Joins, row)
				if res.SignatureStatus == "" {
					res.SignatureStatus = row.SignatureStatus
					res.SignatureLayer = row.TargetLayer
					res.SignatureID = row.TargetID
					if res.SignatureID == "" && row.SourceID == canonical {
						res.SignatureID = canonical
					}
				}
				if res.Availability == "unknown" || res.Availability == "local" {
					setAvailability(row.Availability)
				}
			}
		}
		for _, owner := range joins.Owners {
			if owner.Name == canonical || owner.SignatureID == canonical {
				res.Known = true
				if res.SignatureStatus == "" {
					res.SignatureStatus = owner.SignatureStatus
					res.SignatureID = owner.SignatureID
					res.SignatureLayer = owner.SignatureLayer
				}
				if res.Availability == "unknown" || res.Availability == "local" {
					setAvailability(owner.Availability)
				}
			}
		}
		if ent, ok := s.signatures.CoreEntity(canonical); ok && !res.HasCoreEntity {
			res.Known = true
			res.HasCoreEntity = true
			res.CoreEntity = ent
			setAvailability(ent.Status)
		}
	}
	if mapped, ok := s.aliasToID[query]; ok && mapped != canonical {
		// alias symbol target lookup for availability when the alias itself has
		// no direct availability entry.
		if res.Availability == "unknown" {
			if a, ok := s.rbsAvailability[mapped]; ok {
				setAvailability(a)
			}
		}
	}
	if a, ok := s.rbsAvailability[canonical]; ok {
		if res.Availability == "unknown" || res.Availability == "local" {
			setAvailability(a)
		}
	}
	if sym, ok := s.symbolByID[canonical]; ok {
		res.Known = true
		if res.Availability == "unknown" {
			res.Availability = "local"
			res.Status = sym.Status
		} else if res.Status == StatusUnknown || res.Status == StatusDefinitive {
			if sym.Status != StatusDefinitive && res.Availability == "local" {
				res.Status = sym.Status
			}
		}
		res.Declarations = make([]Declaration, len(sym.Declarations))
		for i, d := range sym.Declarations {
			res.Declarations[i] = d.clone()
		}
		if len(res.Provenance) == 0 {
			res.Provenance = append([]string(nil), sym.Provenance...)
		}
	} else if ent := s.Entity(query); ent.Found && ent.Status != StatusUnknown {
		res.Known = true
		if res.Availability == "unknown" {
			res.Availability = "local"
			res.Status = ent.Status
		}
	}
	if res.Known && res.Availability == "available" && res.Status == StatusUnknown {
		res.Status = StatusDefinitive
	}
	if res.Availability == "available" && res.SignatureID == "" {
		res.SignatureID = canonical
	}
	return res
}

type TypeJoinResult struct {
	ResultMeta
	Query                    string                   `json:"query"`
	EntityID                 string                   `json:"entityId,omitempty"`
	Known                    bool                     `json:"known"`
	Status                   string                   `json:"status"` // known | unknown | unavailable | partial
	EnvironmentAvailable     bool                     `json:"environmentAvailable"`
	EnvironmentLimitExceeded bool                     `json:"environmentLimitExceeded,omitempty"`
	ProfileID                string                   `json:"profileId,omitempty"`
	PackHash                 string                   `json:"packHash,omitempty"`
	ClassName                string                   `json:"className,omitempty"`
	ClassDeclared            bool                     `json:"classDeclared,omitempty"`
	Superclass               string                   `json:"superclass,omitempty"`
	Includes                 []string                 `json:"includes,omitempty"`
	HasGenericParams         bool                     `json:"hasGenericParams,omitempty"`
	GenericParams            []rbstypes.TypeParamInfo `json:"genericParams,omitempty"`
	HasMethod                bool                     `json:"hasMethod,omitempty"`
	Method                   *typecheck.Method        `json:"method,omitempty"`
	MethodOwner              string                   `json:"methodOwner,omitempty"`
	MethodName               string                   `json:"methodName,omitempty"`
	MethodKind               string                   `json:"methodKind,omitempty"`
	HasConstant              bool                     `json:"hasConstant,omitempty"`
	Constant                 *rbstypes.Type           `json:"constant,omitempty"`
	HasDeclaredType          bool                     `json:"hasDeclaredType,omitempty"`
	ResolvedType             *rbstypes.Type           `json:"resolvedType,omitempty"`
	ResolvedClassName        string                   `json:"resolvedClassName,omitempty"`
	Provenance               []string                 `json:"provenance,omitempty"`
}

func (s *IndexSnapshot) TypeEnvironment() (*typecheck.Environment, bool) {
	if s == nil || s.typeEnvironment == nil || !s.typeEnvScoped {
		return nil, false
	}
	return s.typeEnvironment, true
}

// TypeJoin exposes read-only F15 environment/type lookups; it never re-runs
// type inference or type checking.
func (s *IndexSnapshot) TypeJoin(query string) TypeJoinResult {
	res := TypeJoinResult{Query: query, Status: "unknown"}
	if s == nil {
		return res
	}
	res.ResultMeta = s.meta()
	env := s.typeEnvironment
	if env == nil {
		res.Status = "unavailable"
		return res
	}
	trustedEnv := s.typeEnvScoped
	allowEnv := func(name string) bool {
		name = strings.TrimSpace(name)
		if name == "" {
			return false
		}
		if trustedEnv {
			return true
		}
		if s.rbsAvailability[name] == "available" {
			return true
		}
		if s.metadataRegistry != nil {
			if _, _, ok := s.metadataRegistry.ResolveAlias(name); ok {
				return true
			}
			if _, ok := s.metadataRegistry.Entity(name); ok {
				return true
			}
			if avail, ok := s.metadataRegistry.RBSCoreAvailability(name); ok && avail.Status == "available" {
				return true
			}
		}
		if s.signatures != nil {
			if ent, ok := s.signatures.CoreEntity(name); ok && ent.Status == "available" {
				return true
			}
		}
		return false
	}
	res.EnvironmentAvailable = trustedEnv
	res.EnvironmentLimitExceeded = env.LimitExceeded()
	res.ProfileID = env.ProfileID()
	res.PackHash = env.PackHash()
	res.Provenance = []string{"F15 type environment (read-only)"}
	q := strings.TrimSpace(query)
	if q == "" {
		return res
	}
	canonical := q
	var sym Symbol
	hasSym := false
	if ent := s.Entity(q); ent.HasSymbol {
		sym = ent.Symbol
		canonical = ent.EntityID
		hasSym = true
	}
	res.EntityID = canonical
	if hasSym && !allowEnv(sym.ID) {
		return res
	}
	if !hasSym && !allowEnv(q) {
		return res
	}
	if hasSym {
		switch sym.Kind {
		case SymbolClass, SymbolModule, SymbolInterface:
			res.ClassName = sym.ID
			res.ClassDeclared = env.Declared(sym.ID)
			if env.HasClass(sym.ID) {
				res.Known = true
				res.Status = "known"
			}
			if sc, ok := env.Superclass(sym.ID); ok {
				res.Superclass = sc
			}
			res.Includes = env.Includes(sym.ID)
			if gp, ok := env.GenericParams(sym.ID); ok {
				res.HasGenericParams = true
				res.GenericParams = gp
			}
		case SymbolInstanceMethod, SymbolSingletonMethod, SymbolModuleFunction, SymbolAttribute, SymbolAlias:
			owner, name, singleton, isMethod := SplitMethodID(sym.ID)
			if sym.Kind == SymbolAlias && isMethod && sym.AliasTarget != "" {
				if o, n, sg, ok2 := SplitMethodID(sym.AliasTarget); ok2 {
					owner, name, singleton, isMethod = o, n, sg, true
				}
			}
			if isMethod {
				kind := "instance-method"
				switch sym.Kind {
				case SymbolSingletonMethod:
					kind = "singleton-method"
				case SymbolModuleFunction:
					kind = "module-function"
				case SymbolAlias:
					if singleton {
						kind = "singleton-method"
					}
				}
				res.MethodOwner = owner
				res.MethodName = name
				res.MethodKind = kind
				kinds := []string{kind}
				if kind != "instance-method" {
					kinds = append(kinds, "instance-method")
				}
				if kind != "module-function" {
					kinds = append(kinds, "module-function")
				}
				for _, k := range kinds {
					if m := env.LookupMethod(owner, name, k); m != nil {
						res.HasMethod = true
						res.Method = m
						res.MethodKind = k
						res.Known = true
						res.Status = "known"
						break
					}
				}
			} else if sym.Kind == SymbolAlias && sym.AliasTarget != "" {
				// RBS class/module alias declaration: expose the target class
				// data read-only rather than guessing a method shape.
				target := strings.TrimSpace(sym.AliasTarget)
				res.ClassName = CanonicalNamespace(target)
				res.ResolvedClassName = res.ClassName
				if resolved, ok := env.ResolveClassReference("", target); ok && resolved != "" {
					res.ClassName = resolved
					res.ResolvedClassName = resolved
				}
				if strings.HasPrefix(target, "::") && res.ClassName == "" {
					res.ClassName = CanonicalNamespace(target)
					res.ResolvedClassName = res.ClassName
				}
				if res.ClassName != "" {
					res.ClassDeclared = env.Declared(res.ClassName)
					if env.HasClass(res.ClassName) || env.Declared(res.ClassName) {
						res.Known = true
						res.Status = "known"
					}
					if sc, ok := env.Superclass(res.ClassName); ok {
						res.Superclass = sc
					}
					res.Includes = env.Includes(res.ClassName)
					if gp, ok := env.GenericParams(res.ClassName); ok {
						res.HasGenericParams = true
						res.GenericParams = gp
					}
				}
				if t, ok := env.ResolveAlias(sym.ID, nil); ok {
					tt := t
					res.ResolvedType = &tt
					res.HasDeclaredType = true
					res.Known = true
					res.Status = "known"
				}
			}
		case SymbolConstant, SymbolGlobal:
			owner := sym.Owner
			name := sym.Name
			key := name
			if sym.Kind == SymbolGlobal {
				owner = ""
				key = "global:" + sym.ID
			}
			if t, ok := env.LookupConstant(owner, key); ok {
				tt := t
				res.HasConstant = true
				res.Constant = &tt
				res.Known = true
				res.Status = "known"
			}
		case SymbolTypeAlias:
			if env.HasType(sym.ID) {
				res.HasDeclaredType = true
				res.Known = true
				res.Status = "known"
			}
			if t, ok := env.ResolveAlias(sym.ID, nil); ok {
				tt := t
				res.ResolvedType = &tt
				res.HasDeclaredType = true
				res.Known = true
				res.Status = "known"
			}
		}
		return res
	}
	// Query a method-shaped ID directly in the F15 environment even when no
	// local/bundled symbol exists in this snapshot.
	if owner, name, singleton, ok := SplitMethodID(q); ok {
		res.MethodOwner = owner
		res.MethodName = name
		kind := "instance-method"
		if singleton {
			kind = "singleton-method"
		}
		res.MethodKind = kind
		for _, k := range []string{kind, "module-function", "instance-method", "singleton-method"} {
			if m := env.LookupMethod(owner, name, k); m != nil {
				res.HasMethod = true
				res.Method = m
				res.MethodKind = k
				res.Known = true
				res.Status = "known"
				break
			}
		}
		if env.Declared(owner) || env.HasClass(owner) {
			res.ClassName = owner
			res.ClassDeclared = env.Declared(owner)
			if sc, ok := env.Superclass(owner); ok {
				res.Superclass = sc
			}
			res.Includes = env.Includes(owner)
		}
		if res.Known {
			return res
		}
	}
	if idx := strings.LastIndex(q, "::"); idx > 0 {
		owner := CanonicalNamespace(q[:idx])
		name := q[idx+2:]
		if t, ok := env.LookupConstant(owner, name); ok {
			tt := t
			res.HasConstant = true
			res.Constant = &tt
			res.Known = true
			res.Status = "known"
			res.ClassName = owner
			return res
		}
	}
	// Query as a type/class/alias/constant name in the F15 environment.
	if resolved, ok := env.ResolveClassReference("", q); ok && resolved != "" {
		res.ResolvedClassName = resolved
		res.ClassName = resolved
		res.ClassDeclared = env.Declared(resolved)
		res.Known = true
		res.Status = "known"
		if sc, ok := env.Superclass(resolved); ok {
			res.Superclass = sc
		}
		res.Includes = env.Includes(resolved)
		if gp, ok := env.GenericParams(resolved); ok {
			res.HasGenericParams = true
			res.GenericParams = gp
		}
		return res
	}
	if t, ok := env.ResolveAlias(q, nil); ok {
		tt := t
		res.ResolvedType = &tt
		res.HasDeclaredType = true
		res.Known = true
		res.Status = "known"
		return res
	}
	if strings.HasPrefix(q, "$") {
		if t, ok := env.LookupConstant("", "global:"+q); ok {
			tt := t
			res.HasConstant = true
			res.Constant = &tt
			res.Known = true
			res.Status = "known"
			return res
		}
	}
	if t, ok := env.LookupConstant("", q); ok {
		tt := t
		res.HasConstant = true
		res.Constant = &tt
		res.Known = true
		res.Status = "known"
		return res
	}
	if env.HasType(q) || env.HasClass(q) {
		res.Known = true
		res.Status = "known"
		res.ClassName = q
		res.ClassDeclared = env.Declared(q)
	}
	if !res.Known && res.EnvironmentLimitExceeded {
		res.Status = "partial"
	}
	return res
}
