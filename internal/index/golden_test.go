package index

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"github.com/asimmons91/zilant/internal/golden"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/workspace"
)

type f19GoldenDoc struct {
	SchemaVersion int              `json:"schemaVersion"`
	Roots         []f19GoldenRoot  `json:"roots"`
	Contexts      map[string]any   `json:"contexts"`
	Incremental   []map[string]any `json:"incremental"`
}

type f19GoldenRoot struct {
	Root          string           `json:"root"`
	Metadata      map[string]any   `json:"metadata"`
	Capabilities  map[string]any   `json:"capabilities"`
	Coverage      map[string]any   `json:"coverage"`
	Files         []map[string]any `json:"files"`
	Symbols       []map[string]any `json:"symbols"`
	RenderTargets []map[string]any `json:"renderTargets"`
	Skips         []map[string]any `json:"skips"`
	Ambiguities   []map[string]any `json:"ambiguities"`
	Queries       map[string]any   `json:"queries"`
	Joins         map[string]any   `json:"joins"`
}

func goldenSpanRange(span spanJSON, rn rangeJSON) map[string]any {
	return map[string]any{
		"span": span, "range": rn,
	}
}

func goldenSpan(loc Location) spanJSON {
	return spanJSON{Start: loc.Span.Start, End: loc.Span.End}
}

func goldenRange(loc Location) rangeJSON {
	return rangeJSON{
		Start: posJSON{Line: loc.Range.Start.Line, Column: loc.Range.Start.Column},
		End:   posJSON{Line: loc.Range.End.Line, Column: loc.Range.End.Column},
	}
}

func goldenLocation(loc Location) map[string]any {
	return map[string]any{
		"path": loc.Path, "span": goldenSpan(loc), "range": goldenRange(loc),
	}
}

func goldenMeta(snap *IndexSnapshot) map[string]any {
	md := snap.Metadata()
	return map[string]any{
		"scopeKind": md.ScopeKind, "contextStatus": md.ContextStatus,
		"profileId": md.ProfileID, "releaseVersion": md.ReleaseVersion,
		"profileConfidence": md.ProfileConfidence, "exactProfile": md.ExactProfile,
		"tier": md.Tier, "tierSource": md.TierSource, "tierStatus": md.TierStatus,
		"partial": md.Partial, "fileCount": md.FileCount,
		"indexedFileCount": md.IndexedFileCount, "syntaxOnlyFileCount": md.SyntaxOnlyFileCount,
		"notIndexedFileCount": md.NotIndexedFileCount, "symbolCount": md.SymbolCount,
		"declarationCount": md.DeclarationCount, "referenceCount": md.ReferenceCount,
		"relationCount": md.RelationCount, "renderTargetCount": md.RenderTargetCount,
		"bundledSignatureFiles": md.BundledSignatureFiles,
		"configRbsPaths":        md.ConfigRBSPaths,
		"limits":                md.Limits,
	}
}

func goldenCoverage(cov CoverageReport) map[string]any {
	return map[string]any{
		"files": cov.Files, "rubyFiles": cov.RubyFiles, "rbsFiles": cov.RBSFiles,
		"bundledSignatureFiles": cov.BundledSigFiles,
		"filesByStatus":         cov.FilesByStatus, "filesByRole": cov.FilesByRole,
		"symbols": cov.Symbols, "symbolsByKind": cov.SymbolsByKind,
		"symbolsByStatus": cov.SymbolsByStatus, "symbolsBySource": cov.SymbolsBySource,
		"declarations": cov.Declarations, "reopenedSymbols": cov.ReopenedSymbols,
		"multiLocationSymbols": cov.MultiLocationSymbols, "ambiguities": cov.Ambiguities,
		"references": cov.References, "referencesByKind": cov.ReferencesByKind,
		"referencesByStatus": cov.ReferencesByStatus, "relations": cov.Relations,
		"relationsByKind": cov.RelationsByKind, "renderTargets": cov.RenderTargets,
		"renderTargetDeclarations":       cov.RenderTargetDeclarations,
		"renderTargetOccurrences":        cov.RenderTargetOccurrences,
		"renderTargetDuplicateLocations": cov.RenderTargetDuplicateLocations,
		"renderTargetSkips":              cov.RenderTargetSkips,
		"localBindings":                  cov.LocalBindings,
		"diagnostics":                    cov.Diagnostics,
	}
}

func goldenFiles(snap *IndexSnapshot) []map[string]any {
	var out []map[string]any
	for _, f := range snap.Files() {
		out = append(out, map[string]any{
			"path": f.Path, "role": f.Role, "language": f.Language, "status": f.Status,
			"parseStatus": f.ParseStatus, "reachability": f.Reachability,
			"bootReachable": f.BootReachable, "explicitTestRoots": f.ExplicitTestRoots,
			"conditionalCandidate": f.ConditionalCandidate,
			"symbolCount":          f.SymbolCount, "declarationCount": f.DeclarationCount,
			"referenceCount": f.ReferenceCount, "renderTargetCount": f.RenderTargetCount,
		})
	}
	return out
}

func goldenKeySymbols(snap *IndexSnapshot, ids []string) []map[string]any {
	var out []map[string]any
	for _, id := range ids {
		ent := snap.Entity(id)
		if !ent.HasSymbol {
			out = append(out, map[string]any{"id": id, "found": ent.Found, "status": ent.Status})
			continue
		}
		s := ent.Symbol
		var decls []map[string]any
		for _, d := range s.Declarations {
			dm := map[string]any{
				"source": d.Source, "rawKind": d.RawKind, "path": d.Location.Path,
				"span": goldenSpan(d.Location), "range": goldenRange(d.Location),
			}
			if d.Visibility != "" {
				dm["visibility"] = d.Visibility
			}
			if d.Signature != nil && d.Signature.ReturnType != "" {
				dm["returnType"] = d.Signature.ReturnType
			}
			if d.AliasTarget != "" {
				dm["aliasTarget"] = d.AliasTarget
			}
			decls = append(decls, dm)
		}
		sm := map[string]any{
			"id": s.ID, "kind": s.Kind, "status": s.Status, "reopened": s.Reopened,
			"sources": s.Sources, "aliases": s.Aliases, "declarations": decls,
		}
		if s.Superclass != "" {
			sm["superclass"] = s.Superclass
		}
		if s.AliasTarget != "" {
			sm["aliasTarget"] = s.AliasTarget
		}
		if len(s.Includes) > 0 {
			sm["includes"] = s.Includes
		}
		if len(s.Extends) > 0 {
			sm["extends"] = s.Extends
		}
		if len(s.Prepends) > 0 {
			sm["prepends"] = s.Prepends
		}
		if len(s.TypeParams) > 0 {
			sm["typeParams"] = s.TypeParams
		}
		out = append(out, sm)
	}
	return out
}

func goldenRenderTargets(snap *IndexSnapshot) []map[string]any {
	var out []map[string]any
	for _, rt := range snap.RenderTargets() {
		occ := func(list []RenderTargetOccurrence) []map[string]any {
			var res []map[string]any
			for _, o := range list {
				res = append(res, map[string]any{
					"kind": o.Kind, "receiverForm": o.ReceiverForm,
					"path": o.Location.Path, "span": goldenSpan(o.Location),
					"range": goldenRange(o.Location),
				})
			}
			return res
		}
		out = append(out, map[string]any{
			"id": rt.ID, "name": rt.Name, "status": rt.Status,
			"declarations": occ(rt.Declarations), "occurrences": occ(rt.Occurrences),
			"locations": occ(rt.Locations),
		})
	}
	return out
}

func goldenSkips(snap *IndexSnapshot) []map[string]any {
	var out []map[string]any
	for _, s := range snap.RenderTargetSkips() {
		out = append(out, map[string]any{
			"kind": s.Kind, "receiverForm": s.ReceiverForm, "reason": s.Reason,
			"path": s.Location.Path, "span": goldenSpan(s.Location),
		})
	}
	return out
}

func goldenAmbiguities(snap *IndexSnapshot) []map[string]any {
	var out []map[string]any
	for _, a := range snap.Ambiguities() {
		out = append(out, map[string]any{
			"owner": a.Owner, "name": a.Name, "kind": a.Kind, "status": a.Status,
			"reason": a.Reason, "path": a.Location.Path, "span": goldenSpan(a.Location),
		})
	}
	return out
}

func goldenQueries(t *testing.T, snap *IndexSnapshot) map[string]any {
	enc := snap.EnclosingScope(mustFileID(t, snap, "app/main.rb"), 450)
	scopes := []string{}
	for _, sc := range enc.Scopes {
		scopes = append(scopes, sc.SymbolID)
	}
	locals := []string{}
	seen := map[string]bool{}
	for _, lb := range enc.LocalBindings {
		if !seen[lb.Name] {
			seen[lb.Name] = true
			locals = append(locals, lb.Name)
		}
	}
	sort.Strings(locals)
	docs := []string{}
	for _, ds := range snap.DocumentSymbols(mustFileID(t, snap, "app/main.rb")).Symbols {
		docs = append(docs, ds.SymbolID)
	}
	search := snap.SearchSymbols(SymbolSearchQuery{Query: "Game", Limit: 5})
	searchIDs := []string{}
	for _, s := range search.Symbols {
		searchIDs = append(searchIDs, s.ID)
	}
	completion := snap.RenderTargetCompletionCandidates("", 10)
	drRefs := snap.References("DR.read_file")
	refList := []map[string]any{}
	for _, r := range drRefs.References {
		refList = append(refList, map[string]any{
			"kind": r.Kind, "name": r.Name, "receiver": r.Receiver, "status": r.Status,
			"targetId": r.TargetID, "path": r.Location.Path,
			"span": goldenSpan(r.Location), "enclosingSymbol": r.EnclosingSymbol,
		})
	}
	loc := snap.Locations("Reopened")
	locPaths := []map[string]any{}
	for _, l := range loc.Locations {
		locPaths = append(locPaths, goldenLocation(l))
	}
	return map[string]any{
		"capabilities":        snap.Capabilities(),
		"searchGame":          searchIDs,
		"renderCompletion":    completion,
		"referencesDR":        refList,
		"locationsReopened":   locPaths,
		"enclosingRunScopes":  scopes,
		"enclosingRunLocals":  locals,
		"documentMainSymbols": docs,
		"unknownRenderStatus": snap.RenderTarget("nope").Status,
		"unknownEntityStatus": snap.Entity("Nope").Status,
		"fileByPathHelper":    snap.FileByPath("app/helper.rb").Found,
	}
}

func goldenJoins(snap *IndexSnapshot) map[string]any {
	metaDR := snap.MetadataJoin("DR.read_file")
	metaShader := snap.MetadataJoin("GTK::Outputs#shader")
	metaData := snap.MetadataJoin("Data")
	tiers := map[string]any{}
	for _, tj := range metaShader.Tiers {
		tiers[tj.Tier] = map[string]any{"available": tj.Available, "status": tj.Query.Status, "authoritative": tj.Query.Authoritative}
	}
	rbs := map[string]any{}
	for _, q := range []string{"Array#length", "DR.read_file", "Data", "Struct", "Enumerable#map", "Array#map"} {
		rj := snap.RBSJoin(q)
		rbs[q] = map[string]any{
			"known": rj.Known, "availability": rj.Availability, "status": rj.Status,
			"signatureLayer": rj.SignatureLayer, "signatureStatus": rj.SignatureStatus,
			"declarationCount": len(rj.Declarations), "joinCount": len(rj.Joins),
			"coreStatus": rj.CoreEntity.Status,
		}
	}
	typeJoins := map[string]any{}
	for _, q := range []string{"Array", "ExternalBase#initialize", "InlineClass#annotated", "Game::Runner#run", "Data"} {
		tj := snap.TypeJoin(q)
		m := map[string]any{
			"known": tj.Known, "status": tj.Status, "environmentAvailable": tj.EnvironmentAvailable,
			"hasMethod": tj.HasMethod, "methodOwner": tj.MethodOwner, "methodName": tj.MethodName,
			"methodKind": tj.MethodKind, "className": tj.ClassName, "classDeclared": tj.ClassDeclared,
		}
		if tj.Method != nil {
			m["returnType"] = tj.Method.Sig.Return.Render()
		}
		typeJoins[q] = m
	}
	fallback := map[string]any{}
	for _, q := range []string{"DR.read_file", "Data", "Struct", "Missing.call", "Kernel#tick_count"} {
		fb := snap.FallbackEntity(q)
		fallback[q] = map[string]any{
			"found": fb.Found, "eligible": fb.Eligible, "entityId": fb.EntityID,
			"source": fb.Source, "kind": fb.Kind, "status": fb.Status,
			"confidence": fb.Confidence, "fallbackGlobal": fb.FallbackGlobal,
		}
	}
	hlsl := snap.HLSLJoin()
	cfg := snap.ConfigJoin("game_metadata", "devid")
	cfgD := snap.ConfigJoin("game_metadata", "orientation_both")
	schema := snap.SchemaJoin("schema.outputs.shader.hash")
	contract := snap.ContractJoin("contract.DR.read_file")
	core := snap.CoreAvailabilityJoin("Data")
	rule, _ := snap.ResolveHLSLRuleID("texture-binding-limit")
	return map[string]any{
		"metadataDR": map[string]any{
			"known": metaDR.Known, "status": metaDR.Status, "confidence": metaDR.Confidence,
			"schemas": len(metaDR.Schemas), "annotations": len(metaDR.AssetAnnotations),
			"resolvers": len(metaDR.SourceResolvers),
		},
		"metadataShader": map[string]any{
			"known": metaShader.Known, "status": metaShader.Status, "tiers": tiers,
			"annotations": len(metaShader.AssetAnnotations), "schemas": len(metaShader.Schemas),
		},
		"metadataData": map[string]any{
			"known": metaData.Known, "status": metaData.Status,
			"coreStatus": func() string {
				if metaData.CoreAvailability == nil {
					return ""
				}
				return metaData.CoreAvailability.Status
			}(),
		},
		"rbs": rbs, "type": typeJoins, "fallback": fallback,
		"hlsl": map[string]any{
			"found": hlsl.Found, "entryPoint": hlsl.Profile.EntryPoint,
			"entryPointStatus": hlsl.Profile.EntryPointStatus, "stages": len(hlsl.Profile.Stages),
			"overflowRuleId": hlsl.OverflowRuleID, "ruleCanonical": rule.Canonical,
		},
		"config": map[string]any{
			"devid": map[string]any{"found": cfg.Found, "schemaId": cfg.SchemaID, "name": cfg.Name},
			"derived": map[string]any{
				"found": cfgD.Found,
				"name": func() string {
					if cfgD.Derived == nil {
						return ""
					}
					return cfgD.Derived.Name
				}(),
				"settable": func() bool {
					return cfgD.Derived != nil && cfgD.Derived.Settable
				}(),
			},
		},
		"schema": map[string]any{
			"found": schema.Found,
			"id": func() string {
				if schema.Schema == nil {
					return ""
				}
				return schema.Schema.ID
			}(),
		},
		"contract": map[string]any{
			"found": contract.Found,
			"entity": func() string {
				if contract.Contract == nil {
					return ""
				}
				return contract.Contract.EntityID
			}(),
			"authoritative": contract.Contract != nil && contract.Contract.Authoritative,
		},
		"coreData": map[string]any{
			"found": core.Found,
			"status": func() string {
				if core.Availability == nil {
					return ""
				}
				return core.Availability.Status
			}(),
		},
	}
}

func TestF19FixtureGoldenSummary(t *testing.T) {
	set, files, _ := buildFixtureSet(t)
	ctx := context.Background()
	rootNames := []string{"workspace/game-a", "workspace/game-a/nested", "workspace/game-b"}
	doc := f19GoldenDoc{SchemaVersion: 1, Contexts: map[string]any{}}
	for _, rel := range rootNames {
		snap, ok := set.SnapshotForRoot(fixturePrefix + "/" + rel)
		if !ok {
			t.Fatalf("missing %s", rel)
		}
		gr := f19GoldenRoot{
			Root: rel, Metadata: goldenMeta(snap),
			Coverage: goldenCoverage(snap.Coverage()), Files: goldenFiles(snap),
			RenderTargets: goldenRenderTargets(snap), Skips: goldenSkips(snap),
			Ambiguities: goldenAmbiguities(snap),
		}
		capRaw, _ := json.Marshal(snap.Capabilities())
		var caps map[string]any
		_ = json.Unmarshal(capRaw, &caps)
		gr.Capabilities = caps
		if rel == "workspace/game-a" {
			gr.Symbols = goldenKeySymbols(snap, []string{
				"Game::Runner", "Game::Runner#run", "Game::Runner#hidden",
				"Game::Helper", "Game::Helper.build", "Game::Util#unit", "Game::Util.unit",
				"AliasModule#base_alias", "Reopened", "Reopened#fourth",
				"ExternalBase", "ExternalBase#label=", "ExternalBase@ivar", "ExternalBase.@kind",
				"ExternalBase.create", "player_name", "Game::Aliased", "Game::CONSTANT",
				"InlineClass#annotated", "InlineClass#count", "InlineClass#plain",
				"InlinePoint", "InlineRecord", "ConditionalCases#maybe",
				"DynamicCases#made", "DynamicCases#dyn_attr", "BomClass#value",
				"Recovered", "Unrecovered",
			})
			gr.Queries = goldenQueries(t, snap)
			gr.Joins = goldenJoins(snap)
		}
		doc.Roots = append(doc.Roots, gr)
	}
	// Workspace fallback root.
	fbSet, err := BuildWorkspace(ctx, fixtureFS(files), fixturePrefix+"/workspace/fallback", fixtureOptions(t, files))
	if err != nil {
		t.Fatal(err)
	}
	fb := fbSet.Snapshots()[0]
	doc.Roots = append(doc.Roots, f19GoldenRoot{
		Root: "workspace/fallback", Metadata: goldenMeta(fb),
		Coverage: goldenCoverage(fb.Coverage()), Files: goldenFiles(fb),
		RenderTargets: goldenRenderTargets(fb), Skips: goldenSkips(fb),
		Ambiguities: goldenAmbiguities(fb),
	})
	// Single-file and stdin contexts.
	id := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/solo.rb"}
	sfSet, err := BuildSingleFile(ctx, id, []byte("class Solo\n  def hi(x)\n    Array.new\n    DR.read_file(\"x\")\n    outputs[:solo] = []\n  end\nend\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	sf := sfSet.Snapshots()[0]
	doc.Contexts["singleFile"] = map[string]any{
		"metadata": goldenMeta(sf), "coverage": goldenCoverage(sf.Coverage()),
		"symbols":       goldenKeySymbols(sf, []string{"Solo", "Solo#hi", "Game::Runner"}),
		"renderTargets": goldenRenderTargets(sf),
		"references": func() []map[string]any {
			var out []map[string]any
			for _, r := range sf.ReferencesForFile(id) {
				out = append(out, map[string]any{
					"kind": r.Kind, "name": r.Name, "receiver": r.Receiver,
					"status": r.Status, "targetId": r.TargetID, "path": r.Location.Path,
					"span": goldenSpan(r.Location),
				})
			}
			return out
		}(),
		"fallbackDR": snapFallbackMap(sf.FallbackEntity("DR.read_file")),
		"rbsDR":      rbsJoinMap(sf.RBSJoin("DR.read_file")),
	}
	stdinID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeStdinVirtual, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/stdin.rb"}
	stdinSet, err := BuildSingleFile(ctx, stdinID, []byte{0xff}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	stdin := stdinSet.Snapshots()[0]
	doc.Contexts["stdin"] = map[string]any{
		"metadata": goldenMeta(stdin), "coverage": goldenCoverage(stdin.Coverage()),
		"diagnostics": func() []map[string]any {
			var out []map[string]any
			for _, d := range stdin.Diagnostics() {
				out = append(out, map[string]any{
					"code": d.Code, "provider": d.Provider, "path": d.Path,
					"severity": d.Severity,
				})
			}
			return out
		}(),
	}
	// Immediate syntax summaries.
	clean, err := BuildFileSyntax(ctx, id, []byte("class X\n  def y; args.outputs[:a] = []; end\nend\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	malformed, err := BuildFileSyntax(ctx, id, []byte("class X\n  def y(\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc.Contexts["syntax"] = map[string]any{
		"clean": map[string]any{
			"contextStatus": clean.ContextStatus, "partial": clean.Partial,
			"symbols": func() []string {
				var out []string
				for _, s := range clean.Symbols {
					out = append(out, s.ID)
				}
				return out
			}(),
			"renderTargets": func() []string {
				var out []string
				for _, r := range clean.RenderTargets {
					out = append(out, r.Symbol)
				}
				return out
			}(),
		},
		"malformed": map[string]any{
			"partial": malformed.Partial, "parseStatus": malformed.File.ParseStatus,
			"diagnosticCodes": func() []string {
				var out []string
				for _, d := range malformed.Diagnostics {
					out = append(out, d.Code)
				}
				return out
			}(),
		},
	}
	// Incremental event sequence.
	inc := buildGoldenIncremental(t)
	doc.Incremental = inc
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, '\n')
	golden.Assert(t, "../../testdata/goldens/f19/fixture-summary.json", out)
}

func snapFallbackMap(fb FallbackResult) map[string]any {
	return map[string]any{
		"found": fb.Found, "eligible": fb.Eligible, "entityId": fb.EntityID,
		"source": fb.Source, "kind": fb.Kind, "status": fb.Status,
		"confidence": fb.Confidence, "fallbackGlobal": fb.FallbackGlobal,
	}
}

func rbsJoinMap(rj RBSJoinResult) map[string]any {
	return map[string]any{
		"known": rj.Known, "availability": rj.Availability, "status": rj.Status,
		"entityId": rj.EntityID, "signatureLayer": rj.SignatureLayer,
		"signatureId": rj.SignatureID, "signatureStatus": rj.SignatureStatus,
	}
}

func buildGoldenIncremental(t *testing.T) []map[string]any {
	t.Helper()
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/inc")
	fsys.AddDir("/inc/ws")
	fsys.AddFile("/inc/ws/game-a/app/main.rb", "require_relative 'helper'\nclass Main\n  def run; Helper.new; end\nend\n")
	fsys.AddFile("/inc/ws/game-a/app/helper.rb", "class Helper\n  def work; 1; end\nend\n")
	fsys.AddFile("/inc/ws/game-b/app/main.rb", "class Other\n  def run; 1; end\nend\n")
	mgr := NewManager(Options{Engine: fixtureEngine()})
	ws0, lg0 := goldenWorkspace(t, ctx, fsys, "/inc/ws")
	set, err := mgr.Build(ctx, fsys, ws0, lg0)
	if err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	record := func(label string, set *IndexSet, rebuilt []string, ws workspace.Snapshot, lg *loadgraph.Snapshot, opts Options) {
		fresh, ferr := Build(ctx, fsys, ws, lg, opts)
		if ferr != nil {
			t.Fatal(ferr)
		}
		matches := true
		if len(fresh.Snapshots()) != len(set.Snapshots()) {
			matches = false
		} else {
			for i, snap := range set.Snapshots() {
				f := fresh.Snapshots()[i]
				if snap.root != f.root || snap.revision != f.revision || snap.fingerprint != f.fingerprint {
					matches = false
				}
			}
		}
		roots := []string{}
		for _, snap := range set.Snapshots() {
			roots = append(roots, snap.root)
		}
		events = append(events, map[string]any{
			"event": label, "generation": set.Generation(), "rebuilt": rebuilt,
			"snapshotCount": set.SnapshotCount(), "matchesFresh": matches,
			"revisions": func() []string {
				var out []string
				for _, snap := range set.Snapshots() {
					out = append(out, snap.root+"="+snap.revision)
				}
				return out
			}(),
		})
	}
	opts := mgr.opts.normalized()
	record("initial", set, []string{"/inc/ws/game-a", "/inc/ws/game-b"}, ws0, lg0, opts)
	oldSet := set

	// Modify helper.
	fsys.SetFile("/inc/ws/game-a/app/helper.rb", "class Helper\n  def work; 2; end\nend\nclass Added\n  def extra; 3; end\nend\n")
	ws1, lg1 := goldenWorkspace(t, ctx, fsys, "/inc/ws")
	set, rebuilt, err := mgr.Update(ctx, fsys, ws1, lg1, []workspace.Event{{Kind: workspace.EventFileModified, Path: "/inc/ws/game-a/app/helper.rb", Scope: string(workspace.ScopeGameRoot)}})
	if err != nil {
		t.Fatal(err)
	}
	if oldSet.EnsureCurrent(oldSet.Revision(), oldSet.Generation()) != nil {
		t.Fatal("old set should have been current before update")
	}
	ga, _ := set.SnapshotForRoot("/inc/ws/game-a")
	record("modify", set, rebuilt, ws1, lg1, opts)
	events[len(events)-1]["afterAdded"] = ga.Entity("Added").HasSymbol
	events[len(events)-1]["oldSetStale"] = mgr.EnsureCurrent(oldSet.Revision(), oldSet.Generation()) == ErrStaleResult

	// Create file.
	fsys.AddFile("/inc/ws/game-a/app/new.rb", "class NewFile\n  def fresh; :new; end\nend\n")
	ws2, lg2 := goldenWorkspace(t, ctx, fsys, "/inc/ws")
	set, rebuilt, err = mgr.Update(ctx, fsys, ws2, lg2, []workspace.Event{{Kind: workspace.EventFileCreated, Path: "/inc/ws/game-a/app/new.rb", Scope: string(workspace.ScopeGameRoot)}})
	if err != nil {
		t.Fatal(err)
	}
	ga, _ = set.SnapshotForRoot("/inc/ws/game-a")
	record("create", set, rebuilt, ws2, lg2, opts)
	events[len(events)-1]["hasNewFile"] = ga.Entity("NewFile").HasSymbol

	// Rename file.
	goldenRemoveMapFile(fsys, "/inc/ws/game-a/app/new.rb")
	fsys.AddFile("/inc/ws/game-a/app/renamed.rb", "class Renamed\n  def fresh; :renamed; end\nend\n")
	ws3, lg3 := goldenWorkspace(t, ctx, fsys, "/inc/ws")
	set, rebuilt, err = mgr.Update(ctx, fsys, ws3, lg3, []workspace.Event{{Kind: workspace.EventFileRenamed, Path: "/inc/ws/game-a/app/renamed.rb", OldPath: "/inc/ws/game-a/app/new.rb", Scope: string(workspace.ScopeGameRoot)}})
	if err != nil {
		t.Fatal(err)
	}
	ga, _ = set.SnapshotForRoot("/inc/ws/game-a")
	record("rename", set, rebuilt, ws3, lg3, opts)
	events[len(events)-1]["hasRenamed"] = ga.Entity("Renamed").HasSymbol
	events[len(events)-1]["newFilePresent"] = ga.Entity("NewFile").HasSymbol

	// Delete file.
	goldenRemoveMapFile(fsys, "/inc/ws/game-a/app/renamed.rb")
	ws4, lg4 := goldenWorkspace(t, ctx, fsys, "/inc/ws")
	set, rebuilt, err = mgr.Update(ctx, fsys, ws4, lg4, []workspace.Event{{Kind: workspace.EventFileDeleted, Path: "/inc/ws/game-a/app/renamed.rb", Scope: string(workspace.ScopeGameRoot)}})
	if err != nil {
		t.Fatal(err)
	}
	ga, _ = set.SnapshotForRoot("/inc/ws/game-a")
	record("delete", set, rebuilt, ws4, lg4, opts)
	events[len(events)-1]["renamedPresent"] = ga.Entity("Renamed").HasSymbol
	events[len(events)-1]["helperPresent"] = ga.Entity("Helper").HasSymbol

	// UpdateFileSyntax immediate partial update.
	synSet, err := mgr.UpdateFileSyntax(ctx, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/inc/ws/game-a"}, Path: "app/helper.rb"}, []byte("class Helper\n  def work; 9; end\nend\nclass SyntaxOnly\n  def quick; :syntax; end\nend\n"))
	if err != nil {
		t.Fatal(err)
	}
	synGA, _ := synSet.SnapshotForRoot("/inc/ws/game-a")
	events = append(events, map[string]any{
		"event": "syntax-update", "generation": synSet.Generation(),
		"partial": synGA.Partial(), "contextStatus": synGA.ContextStatus(),
		"hasSyntaxOnly": synGA.Entity("SyntaxOnly").HasSymbol,
		"addedPresent":  synGA.Entity("Added").HasSymbol,
		"helperPresent": synGA.Entity("Helper").HasSymbol,
	})
	// Persist syntax change and refresh full project equivalence.
	fsys.SetFile("/inc/ws/game-a/app/helper.rb", "class Helper\n  def work; 9; end\nend\nclass SyntaxOnly\n  def quick; :syntax; end\nend\n")
	ws5, lg5 := goldenWorkspace(t, ctx, fsys, "/inc/ws")
	set, rebuilt, err = mgr.Update(ctx, fsys, ws5, lg5, []workspace.Event{{Kind: workspace.EventFileModified, Path: "/inc/ws/game-a/app/helper.rb"}})
	if err != nil {
		t.Fatal(err)
	}
	record("refresh-after-syntax", set, rebuilt, ws5, lg5, opts)

	// Config event affecting only game-a.
	set, rebuilt, err = mgr.Update(ctx, fsys, ws5, lg5, []workspace.Event{{Kind: workspace.EventConfigChanged, Path: "/inc/ws/game-a/zilant.toml"}})
	if err != nil {
		t.Fatal(err)
	}
	record("config", set, rebuilt, ws5, lg5, opts)

	// Add a new game root: root change rebuilds all roots.
	fsys.AddFile("/inc/ws/game-c/app/main.rb", "class Third\n  def run; 3; end\nend\n")
	ws6, lg6 := goldenWorkspace(t, ctx, fsys, "/inc/ws")
	set, rebuilt, err = mgr.Update(ctx, fsys, ws6, lg6, []workspace.Event{{Kind: workspace.EventRootChanged, Path: "/inc/ws"}})
	if err != nil {
		t.Fatal(err)
	}
	gc, _ := set.SnapshotForRoot("/inc/ws/game-c")
	record("root-change", set, rebuilt, ws6, lg6, opts)
	events[len(events)-1]["hasThird"] = gc != nil && gc.Entity("Third").HasSymbol

	// Profile/options change via SetOptions invalidates roots on next Update.
	nextOpts := fixtureEngine()
	nextOpts.Confidence = "fallback"
	nextOpts.MatchKind = "floor"
	nextOpts.Tier = "standard"
	mgr.SetOptions(Options{Engine: nextOpts})
	set, rebuilt, err = mgr.Update(ctx, fsys, ws6, lg6, nil)
	if err != nil {
		t.Fatal(err)
	}
	ga, _ = set.SnapshotForRoot("/inc/ws/game-a")
	newOpts := mgr.opts.normalized()
	record("profile-change", set, rebuilt, ws6, lg6, newOpts)
	events[len(events)-1]["profileConfidence"] = ga.ProfileConfidence()
	events[len(events)-1]["exactProfile"] = ga.ExactProfile()
	events[len(events)-1]["tier"] = ga.Tier()
	// Ensure incremental golden event ordering is deterministic.
	return events
}

func goldenRemoveMapFile(fsys *workspace.MapFS, p string) {
	p = workspace.CanonicalAbsolute(p)
	delete(fsys.Files, p)
	delete(fsys.Mtimes, p)
	delete(fsys.ReadErrors, p)
	delete(fsys.Symlinks, p)
}

func goldenWorkspace(t *testing.T, ctx context.Context, fsys workspace.FileSystem, root string) (workspace.Snapshot, *loadgraph.Snapshot) {
	t.Helper()
	ws, err := workspace.BuildSnapshot(fsys, root, workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	lg, err := loadgraph.Build(ctx, fsys, ws, loadgraph.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return ws, lg
}

// Ensure reflection helper stays used in case of future golden shape tweaks.
var _ = reflect.DeepEqual
