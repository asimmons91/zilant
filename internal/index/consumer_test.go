package index_test

import (
	"context"
	"testing"

	"github.com/asimmons91/zilant/internal/index"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/workspace"
)

func buildConsumerProject(t *testing.T) (*index.IndexSet, *workspace.MapFS, index.Options) {
	t.Helper()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/consumer-ws")
	fsys.AddDir("/consumer-ws/game")
	fsys.AddFile("/consumer-ws/game/app/main.rb", `require_relative 'helper'
class GameRule
  def run
    helper = Helper.new
    helper.work
    outputs[:scene] = []
    DR.read_file("x")
  end
end
`)
	fsys.AddFile("/consumer-ws/game/app/helper.rb", `class Helper
  def work
    1
  end
end
`)
	fsys.AddFile("/consumer-ws/game/sig/game.rbs", `class Helper
  def work: () -> Integer
end
`)
	opts := index.Options{
		ConfigRBSPaths:   []string{"custom/*.rbs"},
		LoadGraphOptions: loadgraph.Options{ExplicitTests: []string{"tests/foo_tests.rb"}},
	}
	set, err := index.BuildWorkspace(context.Background(), fsys, "/consumer-ws", opts)
	if err != nil {
		t.Fatal(err)
	}
	return set, fsys, opts
}

func TestF19ConsumerMocksExportedAPIsOnly(t *testing.T) {
	set, fsys, opts := buildConsumerProject(t)
	snap, ok := set.SnapshotForPath("/consumer-ws/game/app/main.rb")
	if !ok {
		t.Fatal("no snapshot for path")
	}
	if snap.Revision() == "" || snap.Fingerprint() == "" || snap.ProfileID() == "" {
		t.Fatal("snapshot metadata incomplete")
	}
	meta := snap.Meta()
	if err := snap.EnsureCurrent(meta.Revision, meta.Generation); err != nil {
		t.Fatal(err)
	}
	if caps := snap.Capabilities(); !caps.Symbols || !caps.References || !caps.RenderTargets || !caps.MetadataJoins || !caps.RBSSignatureJoins {
		t.Fatalf("capabilities = %+v", caps)
	}
	// F27/F28 lint rule mock: project symbols/references/reachability.
	search := snap.SearchSymbols(index.SymbolSearchQuery{Query: "GameRule", Limit: 10})
	if search.Total == 0 {
		t.Fatal("symbol search failed")
	}
	defs := snap.Definitions("GameRule#run")
	if !defs.Found || defs.Status != index.StatusDefinitive || len(defs.Declarations) == 0 {
		t.Fatalf("definitions = %+v", defs)
	}
	if snap.EnsureCurrent(defs.Revision, defs.Generation) != nil {
		t.Fatal("result meta stale on current snapshot")
	}
	mainID := snap.Files()[0].ID
	for _, f := range snap.Files() {
		if f.Path == "app/main.rb" {
			mainID = f.ID
		}
	}
	if info := snap.Reachability(mainID); info.Status == "" {
		t.Fatal("reachability missing")
	}
	if files := snap.FilesByRole(workspace.RoleBootEntry); len(files) != 1 {
		t.Fatalf("boot entry files = %+v", files)
	}
	if refs := snap.References("GameRule#run"); refs.Total < 0 {
		t.Fatal("invalid references result")
	}
	// F32 config provider mock.
	if cfg := snap.ConfigJoin("game_metadata", "devid"); !cfg.Found || cfg.Key == nil {
		t.Fatalf("config join = %+v", cfg)
	}
	// F33 asset provider mock.
	metaJoin := snap.MetadataJoin("GTK::Outputs#shader")
	if !metaJoin.Known || len(metaJoin.AssetAnnotations) == 0 {
		t.Fatalf("asset metadata join = %+v", metaJoin)
	}
	if ann := metaJoin.AssetAnnotations[0]; ann.AssetKind != "shader" || ann.Resolver == "" {
		t.Fatalf("asset annotation = %+v", ann)
	}
	// F35 HLSL analyzer mock: render targets + contracts.
	rt := snap.RenderTarget("scene")
	if !rt.Found || len(rt.Target.Declarations) != 1 {
		t.Fatalf("render target query = %+v", rt)
	}
	if decls := snap.RenderTargetDeclarations(":scene"); len(decls) != 1 {
		t.Fatalf("render target declarations = %+v", decls)
	}
	hlsl := snap.HLSLJoin()
	if !hlsl.Found || hlsl.Profile.EntryPoint == "" {
		t.Fatalf("hlsl join = %+v", hlsl)
	}
	if res, ok := snap.ResolveHLSLRuleID("texture-binding-limit"); !ok || res.Canonical != "hlsl/texture-binding-limit" {
		t.Fatalf("hlsl rule id = %+v %v", res, ok)
	}
	if contract := snap.ContractJoin("contract.DR.read_file"); !contract.Found || contract.Contract == nil {
		t.Fatalf("contract join = %+v", contract)
	}
	// M4 LSP adapter-style mock: hover/definition/references/document symbols/enclosing scope.
	doc := snap.DocumentSymbols(mainID)
	if !doc.Found || len(doc.Symbols) == 0 {
		t.Fatalf("document symbols = %+v", doc)
	}
	loc := snap.Locations("GameRule#run")
	if !loc.Found || len(loc.Locations) != 1 {
		t.Fatalf("locations = %+v", loc)
	}
	if scope := snap.EnclosingScope(mainID, 40); !scope.Found {
		t.Fatalf("enclosing scope = %+v", scope)
	}
	if fs := snap.FileByPath("app/main.rb"); !fs.Found || fs.File.Path != "app/main.rb" {
		t.Fatalf("file by path = %+v", fs)
	}
	if res := snap.RBSJoin("DR.read_file"); !res.Known || res.Availability != "available" {
		t.Fatalf("rbs join = %+v", res)
	}
	if tj := snap.TypeJoin("Array"); tj.EnvironmentAvailable || tj.Status != "unavailable" {
		t.Fatalf("type join without F15 environment = %+v", tj)
	}
	if fb := snap.FallbackEntity("DR.read_file"); !fb.Found || !fb.Eligible {
		t.Fatalf("fallback = %+v", fb)
	}
	if snap.RenderTarget("builtin-solid").Found {
		t.Fatal("builtin render target fabricated")
	}
	// Incremental Manager adapter contract: stale-result rejection after swap.
	ctx := context.Background()
	mgr := index.NewManager(opts)
	ws, err := workspace.BuildSnapshot(fsys, "/consumer-ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	built, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	oldMeta := built.Snapshots()[0].Meta()
	fsys.SetFile("/consumer-ws/game/app/extra.rb", "class ExtraConsumer; end\n")
	ws2, err := workspace.BuildSnapshot(fsys, "/consumer-ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := mgr.Update(ctx, fsys, ws2, nil, []workspace.Event{{Kind: workspace.EventFileCreated, Path: "/consumer-ws/game/app/extra.rb"}})
	if err != nil {
		t.Fatal(err)
	}
	if mgr.EnsureCurrent(oldMeta.Revision, oldMeta.Generation) == nil {
		t.Fatal("stale result accepted")
	}
	if err := mgr.EnsureCurrent(next.Revision(), next.Generation()); err != nil {
		t.Fatal(err)
	}
	if ent, ok := next.SnapshotForRoot("/consumer-ws/game"); !ok || !ent.Entity("ExtraConsumer").HasSymbol {
		t.Fatal("consumer update missing new symbol")
	}
}
