package index

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

func TestTruncatedRebuildPreservesCapLimitedStatus(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/r6ws", "/r6ws/game", "/r6ws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/r6ws/game/app/main.rb", "class A; end\nclass B; end\n")
	opts := Options{SkipBundledSignatures: true, MaxFiles: 1, MaxDeclarations: 1}
	ws, err := workspace.BuildSnapshot(fsys, "/r6ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	zID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/r6ws/game"}, Path: "app/z.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, zID, []byte("class Z; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/r6ws/game")
	z := snap.FileByPath("app/z.rb").File
	if z.Status != FileNotIndexed || z.ParseStatus != "limit-exceeded" || z.SymbolCount != 0 {
		t.Fatalf("MaxFiles-demoted rebuild summary = %+v", z)
	}
}

func TestTruncatedRebuildHandlesExplicitRBSInputs(t *testing.T) {
	ctx := context.Background()
	t.Run("explicit input absent from inventory is recovered", func(t *testing.T) {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/r6rbs1", "/r6rbs1/game", "/r6rbs1/game/app"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/r6rbs1/game/app/main.rb", "class A; end\nclass B; end\n")
		opts := Options{
			SkipBundledSignatures: true, MaxDeclarations: 2,
			RBSFiles: []RBSInput{{Root: "/r6rbs1/game", Path: "extra/added.rbs", Content: []byte("class ExtraAdded; end\n")}},
		}
		ws, err := workspace.BuildSnapshot(fsys, "/r6rbs1", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(opts)
		if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
			t.Fatal(err)
		}
		mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/r6rbs1/game"}, Path: "app/main.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, mainID, []byte("class OnlyA; end\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/r6rbs1/game")
		if !snap.Entity("ExtraAdded").HasSymbol || !snap.Entity("OnlyA").HasSymbol {
			t.Fatalf("explicit RBS input not recovered: ExtraAdded=%v OnlyA=%v", snap.Entity("ExtraAdded").HasSymbol, snap.Entity("OnlyA").HasSymbol)
		}
		freshFS := workspace.NewMapFS()
		for _, d := range []string{"/r6rbs1", "/r6rbs1/game", "/r6rbs1/game/app"} {
			freshFS.AddDir(d)
		}
		freshFS.AddFile("/r6rbs1/game/app/main.rb", "class OnlyA; end\n")
		fresh, err := BuildWorkspace(ctx, freshFS, "/r6rbs1", opts)
		if err != nil {
			t.Fatal(err)
		}
		freshSnap := fresh.Snapshots()[0]
		if !reflect.DeepEqual(snap.Limits(), freshSnap.Limits()) {
			t.Fatalf("limits differ: merged=%+v fresh=%+v", snap.Limits(), freshSnap.Limits())
		}
	})

	t.Run("syntax update overrides explicit inventory content on rebuild", func(t *testing.T) {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/r6rbs2", "/r6rbs2/game", "/r6rbs2/game/app", "/r6rbs2/game/custom_rbs", "/r6rbs2/game/extra"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/r6rbs2/game/app/main.rb", "class Main; end\n")
		fsys.AddFile("/r6rbs2/game/extra/zz.rb", "class Z1; end\nclass Z2; end\n")
		fsys.AddFile("/r6rbs2/game/custom_rbs/a.rbs", "class DiskOld; end\n")
		opts := Options{
			SkipBundledSignatures: true, MaxDeclarations: 3,
			ConfigRBSPaths: []string{"custom_rbs/*.rbs"},
			RBSFiles:       []RBSInput{{Root: "/r6rbs2/game", Path: "custom_rbs/a.rbs", Content: []byte("class OldOverride; end\n")}},
		}
		ws, err := workspace.BuildSnapshot(fsys, "/r6rbs2", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(opts)
		initial, err := mgr.Build(ctx, fsys, ws, nil)
		if err != nil {
			t.Fatal(err)
		}
		initSnap, _ := initial.SnapshotForRoot("/r6rbs2/game")
		if !initSnap.Entity("OldOverride").HasSymbol || initSnap.Entity("DiskOld").HasSymbol {
			t.Fatalf("initial explicit override not applied: Old=%v Disk=%v", initSnap.Entity("OldOverride").HasSymbol, initSnap.Entity("DiskOld").HasSymbol)
		}
		rbsID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/r6rbs2/game"}, Path: "custom_rbs/a.rbs"}
		set, err := mgr.UpdateFileSyntax(ctx, rbsID, []byte("class NewOverride; end\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/r6rbs2/game")
		if !snap.Entity("NewOverride").HasSymbol || snap.Entity("OldOverride").HasSymbol {
			t.Fatalf("rebuild reverted explicit RBS overlay: New=%v Old=%v", snap.Entity("NewOverride").HasSymbol, snap.Entity("OldOverride").HasSymbol)
		}
	})
}

func TestTruncatedRebuildDoesNotTrustStaleTypeEnvironment(t *testing.T) {
	ctx := context.Background()
	rbs := "class AliasX = RealX\n"
	mainOld := "class RealX; end\nclass Other; end\n"
	env, err := typecheck.Build(ctx, typecheck.Options{
		ProfileID: "dragonruby-7.25",
		RBSFiles:  []typecheck.File{{Path: "sig/a.rbs", Content: []byte(rbs)}},
		RubyFiles: []typecheck.File{{Path: "app/main.rb", Content: []byte(mainOld)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved, ok := env.ResolveClassReference("", "AliasX"); !ok || resolved != "RealX" {
		t.Fatalf("test environment alias resolution = %q %v", resolved, ok)
	}
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/r6env", "/r6env/game", "/r6env/game/app", "/r6env/game/sig"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/r6env/game/app/main.rb", mainOld)
	fsys.AddFile("/r6env/game/sig/a.rbs", rbs)
	opts := Options{Engine: fixtureEngine(), TypeEnvironment: env, SkipBundledSignatures: true, MaxDeclarations: 1}
	ws, err := workspace.BuildSnapshot(fsys, "/r6env", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/r6env/game"}, Path: "app/main.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, mainID, []byte("def AliasX.tagged; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/r6env/game")
	if !snap.Entity("AliasX.tagged").HasSymbol || snap.Entity("RealX.tagged").HasSymbol {
		t.Fatalf("stale env redirected namespace: AliasX=%v RealX=%v", snap.Entity("AliasX.tagged").HasSymbol, snap.Entity("RealX.tagged").HasSymbol)
	}
	if snap.Capabilities().TypeEnvironment {
		t.Fatal("stale environment reported compatible")
	}
}

func TestSnapshotTruncationDetectsGlobalProfileSignatureDrops(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/r6prof", "/r6prof/game", "/r6prof/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/r6prof/game/app/main.rb", "class A; end\nclass B; end\n")
	opts := Options{MaxDeclarations: 2, MaxFiles: 100}
	ws, err := workspace.BuildSnapshot(fsys, "/r6prof", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	initSnap, _ := initial.SnapshotForRoot("/r6prof/game")
	if !snapshotHasUnrecoveredTruncation(initSnap) {
		t.Fatalf("global profile-signature truncation not detected: limits=%+v", initSnap.Limits())
	}
	mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/r6prof/game"}, Path: "app/main.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, mainID, []byte("class OnlyA; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/r6prof/game")
	freshFS := workspace.NewMapFS()
	for _, d := range []string{"/r6prof", "/r6prof/game", "/r6prof/game/app"} {
		freshFS.AddDir(d)
	}
	freshFS.AddFile("/r6prof/game/app/main.rb", "class OnlyA; end\n")
	fresh, err := BuildWorkspace(ctx, freshFS, "/r6prof", opts)
	if err != nil {
		t.Fatal(err)
	}
	freshSnap := fresh.Snapshots()[0]
	ids := func(s *IndexSnapshot) []string {
		out := make([]string, 0, len(s.symbols))
		for _, sym := range s.symbols {
			out = append(out, sym.ID)
		}
		sort.Strings(out)
		return out
	}
	if got, want := ids(snap), ids(freshSnap); !reflect.DeepEqual(got, want) {
		t.Fatalf("profile truncation not recovered: merged=%v fresh=%v", got, want)
	}
	if !reflect.DeepEqual(snap.Limits(), freshSnap.Limits()) {
		t.Fatalf("limits differ: merged=%+v fresh=%+v", snap.Limits(), freshSnap.Limits())
	}
}
