package index

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

func TestConflictingPartialResolutionDoesNotPickWinner(t *testing.T) {
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/conf2", "/conf2/game", "/conf2/game/app", "/conf2/game/sig"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/conf2/game/app/main.rb", "class Bar; end\nclass TargetA; end\nclass Foo < Bar\nend\n")
	fsys.AddFile("/conf2/game/sig/conf.rbs", `class Foo < Missing
end
class AliasClash = TargetA
class AliasClash = Missing
`)
	set, err := BuildWorkspace(context.Background(), fsys, "/conf2", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	foo := snap.Entity("Foo")
	if !foo.HasSymbol || !foo.Symbol.Conflicting || foo.Status != StatusAmbiguous || foo.Symbol.Superclass != "" {
		t.Fatalf("partial superclass conflict picked a winner: %+v", foo.Symbol)
	}
	aliasClash := snap.Entity("AliasClash")
	if !aliasClash.HasSymbol || !aliasClash.Symbol.Conflicting || aliasClash.Status != StatusAmbiguous || aliasClash.Symbol.AliasTarget != "" {
		t.Fatalf("partial alias conflict picked a winner: %+v", aliasClash.Symbol)
	}
}

func TestBuildTimeTypeEnvironmentScopeIsolation(t *testing.T) {
	rbsA := "class AliasX = RealX\n"
	mainA := "class RealX; end\n"
	env, err := typecheck.Build(context.Background(), typecheck.Options{
		ProfileID: "dragonruby-7.25",
		RBSFiles:  []typecheck.File{{Path: "sig/a.rbs", Content: []byte(rbsA)}},
		RubyFiles: []typecheck.File{{Path: "app/main.rb", Content: []byte(mainA)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved, ok := env.ResolveClassReference("", "AliasX"); !ok || resolved != "RealX" {
		t.Fatalf("test environment does not resolve alias: %q %v", resolved, ok)
	}
	// Root B points its singleton definition at AliasX; env from root A must not
	// redirect that namespace to RealX.
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/envB", "/envB/game", "/envB/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/envB/game/app/main.rb", "class AliasX; end\ndef AliasX.tagged; end\n")
	set, err := BuildWorkspace(context.Background(), fsys, "/envB", Options{Engine: fixtureEngine(), TypeEnvironment: env, SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	if !snap.Entity("AliasX.tagged").HasSymbol || snap.Entity("RealX.tagged").HasSymbol {
		t.Fatalf("build-time env leaked across roots: AliasX.tagged=%v RealX.tagged=%v", snap.Entity("AliasX.tagged").HasSymbol, snap.Entity("RealX.tagged").HasSymbol)
	}
	fileID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: "/envB/game"}, Path: "app/main.rb"}
	fs, err := BuildFileSyntax(context.Background(), fileID, []byte("class AliasX; end\ndef AliasX.tagged; end\n"), Options{Engine: fixtureEngine(), TypeEnvironment: env, SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	hasAlias, hasReal := false, false
	for _, sym := range fs.Symbols {
		if sym.ID == "AliasX.tagged" {
			hasAlias = true
		}
		if sym.ID == "RealX.tagged" {
			hasReal = true
		}
	}
	if !hasAlias || hasReal {
		t.Fatalf("BuildFileSyntax leaked project env: alias=%v real=%v symbols=%+v", hasAlias, hasReal, fs.Symbols)
	}
}

func TestTypeEnvironmentCoverageAndCapabilities(t *testing.T) {
	main := "class MainA; end\n"
	env, err := typecheck.Build(context.Background(), typecheck.Options{
		ProfileID: "dragonruby-7.25",
		RubyFiles: []typecheck.File{{Path: "app/main.rb", Content: []byte(main)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/subws", "/subws/game", "/subws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/subws/game/app/main.rb", main)
	fsys.AddFile("/subws/game/app/extra.rb", "class ExtraB; end\n")
	set, err := BuildWorkspace(context.Background(), fsys, "/subws", Options{Engine: fixtureEngine(), TypeEnvironment: env, SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	if _, ok := snap.TypeEnvironment(); ok {
		t.Fatal("subset environment accepted for snapshot with extra source file")
	}
	if snap.Capabilities().TypeEnvironment {
		t.Fatal("Capabilities.TypeEnvironment true for incompatible environment")
	}
	tj := snap.TypeJoin("ExtraB")
	if tj.EnvironmentAvailable || tj.Known {
		t.Fatalf("incompatible env trusted for TypeJoin: %+v", tj)
	}
}

func TestUpdateFileSyntaxDemotedCountersAndDiscardedFSLimits(t *testing.T) {
	ctx := context.Background()
	t.Run("demoted counters and limits match fresh", func(t *testing.T) {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/demws", "/demws/game", "/demws/game/app"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/demws/game/app/b.rb", "class B; end\n")
		fsys.AddFile("/demws/game/app/c.rb", "class C; end\nclass D; end\n")
		fsys.AddFile("/demws/game/app/main.rb", "class Main; end\n")
		opts := Options{SkipBundledSignatures: true, MaxFiles: 2, MaxDeclarations: 2}
		ws, err := workspace.BuildSnapshot(fsys, "/demws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(opts)
		if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
			t.Fatal(err)
		}
		aID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/demws/game"}, Path: "app/a.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, aID, []byte("class A; end\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/demws/game")
		if !snap.Entity("A").HasSymbol || !snap.Entity("B").HasSymbol || snap.Entity("C").HasSymbol || snap.Entity("D").HasSymbol {
			t.Fatalf("symbols after demotion = A=%v B=%v C=%v D=%v", snap.Entity("A").HasSymbol, snap.Entity("B").HasSymbol, snap.Entity("C").HasSymbol, snap.Entity("D").HasSymbol)
		}
		fresh := workspace.NewMapFS()
		for _, d := range []string{"/demws", "/demws/game", "/demws/game/app"} {
			fresh.AddDir(d)
		}
		fresh.AddFile("/demws/game/app/a.rb", "class A; end\n")
		fresh.AddFile("/demws/game/app/b.rb", "class B; end\n")
		fresh.AddFile("/demws/game/app/c.rb", "class C; end\nclass D; end\n")
		fresh.AddFile("/demws/game/app/main.rb", "class Main; end\n")
		freshSet, err := BuildWorkspace(ctx, fresh, "/demws", opts)
		if err != nil {
			t.Fatal(err)
		}
		freshSnap := freshSet.Snapshots()[0]
		for _, l := range snap.Limits() {
			if l.Kind == "declarations" {
				t.Fatalf("stale declarations limit after demotion: %+v fresh=%+v", snap.Limits(), freshSnap.Limits())
			}
		}
		if !reflect.DeepEqual(snap.Limits(), freshSnap.Limits()) {
			t.Fatalf("limits differ from fresh: merged=%+v fresh=%+v", snap.Limits(), freshSnap.Limits())
		}
	})
	t.Run("maxfiles-demoted new file discards fs limits", func(t *testing.T) {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/fslws", "/fslws/game", "/fslws/game/app"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/fslws/game/app/main.rb", "class Main; end\n")
		ws, err := workspace.BuildSnapshot(fsys, "/fslws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(Options{SkipBundledSignatures: true, MaxFiles: 1})
		if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
			t.Fatal(err)
		}
		deep := strings.Repeat("(", 200) + "1" + strings.Repeat(")", 200)
		zID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/fslws/game"}, Path: "app/zz_deep.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, zID, []byte(deep))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/fslws/game")
		for _, l := range snap.Limits() {
			if l.Kind == "parse-limit" || l.Kind == "bytes" || l.Kind == "nesting" {
				t.Fatalf("discarded MaxFiles-demoted file contributed fs limits: %+v", snap.Limits())
			}
		}
	})
}

func TestNestingLimitClearsAfterFix(t *testing.T) {
	ctx := context.Background()
	var src strings.Builder
	for i := 0; i < 20; i++ {
		src.WriteString("class N")
		src.WriteString(string(rune('A' + i)))
		src.WriteString("\n")
	}
	for i := 0; i < 20; i++ {
		src.WriteString("end\n")
	}
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/nestws", "/nestws/game", "/nestws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/nestws/game/app/main.rb", src.String())
	opts := Options{SkipBundledSignatures: true, MaxNestingDepth: 12}
	ws, err := workspace.BuildSnapshot(fsys, "/nestws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := initial.SnapshotForRoot("/nestws/game")
	hasNesting := false
	for _, l := range snap.Limits() {
		if l.Kind == "nesting" || l.Kind == "parse-limit" {
			hasNesting = true
		}
	}
	if !hasNesting {
		t.Fatalf("deep source did not trigger nesting/parse limit: %+v", snap.Limits())
	}
	mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/nestws/game"}, Path: "app/main.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, mainID, []byte("class A; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/nestws/game")
	if len(snap.Limits()) != 0 || snap.Partial() != true {
		// UpdateFileSyntax snapshots remain explicitly partial, but stale
		// nesting/parse limits must be cleared when no file is limited.
		for _, l := range snap.Limits() {
			if l.Kind == "nesting" || l.Kind == "parse-limit" {
				t.Fatalf("stale nesting limit after fix: %+v", snap.Limits())
			}
		}
	}
}

func TestTruncatedSnapshotSyntaxUpdateRebuildsFreshEquivalent(t *testing.T) {
	ctx := context.Background()
	makeFiles := func(a, main string) *workspace.MapFS {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/trws", "/trws/game", "/trws/game/app"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/trws/game/app/a.rb", a)
		fsys.AddFile("/trws/game/app/b.rb", "class B; end\n")
		fsys.AddFile("/trws/game/app/main.rb", main)
		return fsys
	}
	run := func(t *testing.T, maxDecl int, wantObserved int) {
		fsys := makeFiles("class A; end\n", "class Main; end\n")
		opts := Options{SkipBundledSignatures: true, MaxDeclarations: maxDecl}
		ws, err := workspace.BuildSnapshot(fsys, "/trws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(opts)
		if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
			t.Fatal(err)
		}
		aID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/trws/game"}, Path: "app/a.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, aID, []byte("# removed\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/trws/game")
		if snap.Entity("A").HasSymbol || !snap.Entity("B").HasSymbol {
			t.Fatalf("rebuilt symbols = A=%v B=%v Main=%v", snap.Entity("A").HasSymbol, snap.Entity("B").HasSymbol, snap.Entity("Main").HasSymbol)
		}
		if snap.Entity("Main").HasSymbol != (maxDecl >= 2) {
			t.Fatalf("recovered Main symbol mismatch maxDecl=%d: %v", maxDecl, snap.Entity("Main").HasSymbol)
		}
		freshFS := makeFiles("# removed\n", "class Main; end\n")
		fresh, err := BuildWorkspace(ctx, freshFS, "/trws", opts)
		if err != nil {
			t.Fatal(err)
		}
		freshSnap := fresh.Snapshots()[0]
		if !reflect.DeepEqual(snap.Limits(), freshSnap.Limits()) {
			t.Fatalf("rebuilt limits differ: merged=%+v fresh=%+v", snap.Limits(), freshSnap.Limits())
		}
		foundDecl := false
		for _, l := range snap.Limits() {
			if l.Kind == "declarations" {
				foundDecl = true
				if l.Observed != wantObserved {
					t.Fatalf("declarations observed = %d want %d", l.Observed, wantObserved)
				}
			}
		}
		if maxDecl == 1 && !foundDecl {
			t.Fatalf("expected declarations limit at maxDecl=1: %+v", snap.Limits())
		}
		if maxDecl == 2 && foundDecl {
			t.Fatalf("unexpected declarations limit at maxDecl=2: %+v", snap.Limits())
		}
		if fs := snap.FileByPath("app/a.rb"); fs.File.Status != FileSyntaxOnly {
			t.Fatalf("updated file status = %+v", fs.File)
		}
	}
	run(t, 2, 0)
	run(t, 1, 2)
}

func TestUpdateFileSyntaxNewCompiledRBCMarker(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/rbcws", "/rbcws/game", "/rbcws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/rbcws/game/app/main.rb", "class Main; end\n")
	ws, err := workspace.BuildSnapshot(fsys, "/rbcws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(Options{SkipBundledSignatures: true})
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	rbcID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/rbcws/game"}, Path: "app/new.rbc"}
	set, err := mgr.UpdateFileSyntax(ctx, rbcID, []byte("bytecode-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/rbcws/game")
	fs := snap.FileByPath("app/new.rbc").File
	if fs.Status != FileCompiled || fs.ParseStatus != "compiled-target" || fs.SourceSHA256 != "" || fs.SourceBytes != 0 {
		t.Fatalf("new .rbc summary = %+v", fs)
	}
}

func TestSearchSymbolsFallbackKindFiltering(t *testing.T) {
	set, files, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	_ = files
	for _, kind := range []SymbolKind{SymbolTypeAlias, SymbolGlobal, SymbolMixin, SymbolField} {
		res := ga.SearchSymbols(SymbolSearchQuery{Kind: kind, IncludeFallbacks: true, Limit: 50})
		for _, sym := range res.Symbols {
			if sym.Kind != kind {
				t.Fatalf("fallback kind filter %s returned %+v", kind, sym)
			}
		}
	}
}

func TestTruncatedSnapshotSyntaxUpdatesAccumulateOverlays(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/acws", "/acws/game", "/acws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/acws/game/app/a.rb", "class A; end\n")
	fsys.AddFile("/acws/game/app/b.rb", "class B; end\n")
	fsys.AddFile("/acws/game/app/main.rb", "class Main; end\n")
	opts := Options{SkipBundledSignatures: true, MaxDeclarations: 1}
	ws, err := workspace.BuildSnapshot(fsys, "/acws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	scope := workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/acws/game"}
	aID := workspace.FileID{Scope: scope, Path: "app/a.rb"}
	bID := workspace.FileID{Scope: scope, Path: "app/b.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, aID, []byte("# removed\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/acws/game")
	if snap.Entity("A").HasSymbol || !snap.Entity("B").HasSymbol || snap.Entity("Main").HasSymbol {
		t.Fatalf("after first update: A=%v B=%v Main=%v", snap.Entity("A").HasSymbol, snap.Entity("B").HasSymbol, snap.Entity("Main").HasSymbol)
	}
	set, err = mgr.UpdateFileSyntax(ctx, bID, []byte("# removed too\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/acws/game")
	if snap.Entity("A").HasSymbol || snap.Entity("B").HasSymbol || !snap.Entity("Main").HasSymbol {
		t.Fatalf("after second update (overlay a lost?): A=%v B=%v Main=%v", snap.Entity("A").HasSymbol, snap.Entity("B").HasSymbol, snap.Entity("Main").HasSymbol)
	}
}

func TestTruncatedSnapshotSyntaxUpdateAddsNewFile(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/atws", "/atws/game", "/atws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/atws/game/app/a.rb", "class A; end\n")
	fsys.AddFile("/atws/game/app/b.rb", "class B; end\n")
	fsys.AddFile("/atws/game/app/main.rb", "class Main; end\n")
	opts := Options{SkipBundledSignatures: true, MaxDeclarations: 2}
	ws, err := workspace.BuildSnapshot(fsys, "/atws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	id := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/atws/game"}, Path: "app/0new.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, id, []byte("class NewFirst; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/atws/game")
	if !snap.Entity("NewFirst").HasSymbol || !snap.Entity("A").HasSymbol {
		t.Fatalf("new file symbols: NewFirst=%v A=%v", snap.Entity("NewFirst").HasSymbol, snap.Entity("A").HasSymbol)
	}
	fs := snap.FileByPath("app/0new.rb").File
	if fs.Status != FileSyntaxOnly || fs.Reachability != loadgraph.ReachabilityUnindexed {
		t.Fatalf("new file summary = %+v", fs)
	}
}

func TestUpdateFileSyntaxOversizeBytesLimitMatchesFresh(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/boyws", "/boyws/game", "/boyws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/boyws/game/app/main.rb", "class Main; end\n")
	opts := Options{SkipBundledSignatures: true, MaxFiles: 4, MaxTotalBytes: 20}
	ws, err := workspace.BuildSnapshot(fsys, "/boyws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/boyws/game"}, Path: "app/main.rb"}
	big := []byte(strings.Repeat("x", 150))
	set, err := mgr.UpdateFileSyntax(ctx, mainID, big)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/boyws/game")
	var gotBytes *LimitStatus
	for _, l := range snap.Limits() {
		if l.Kind == "bytes" {
			cp := l
			gotBytes = &cp
		}
	}
	if gotBytes == nil {
		t.Fatalf("bytes limit missing: %+v", snap.Limits())
	}
	fresh := workspace.NewMapFS()
	for _, d := range []string{"/boyws", "/boyws/game", "/boyws/game/app"} {
		fresh.AddDir(d)
	}
	fresh.AddFile("/boyws/game/app/main.rb", string(big))
	freshSet, err := BuildWorkspace(ctx, fresh, "/boyws", opts)
	if err != nil {
		t.Fatal(err)
	}
	var freshBytes *LimitStatus
	for _, l := range freshSet.Snapshots()[0].Limits() {
		if l.Kind == "bytes" {
			cp := l
			freshBytes = &cp
		}
	}
	if freshBytes == nil || gotBytes.Observed != freshBytes.Observed {
		t.Fatalf("bytes observed merged=%+v fresh=%+v", gotBytes, freshBytes)
	}
}
