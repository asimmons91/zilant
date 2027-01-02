package index

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/workspace"
)

func TestMethodReferenceResolutionContexts(t *testing.T) {
	src := `class A
  def foo(x)
  end
  def self.bar
    foo(1)
    self.foo(1)
  end
  def baz
    foo(1)
    self.foo(1)
  end
  foo(1)
  self.foo(1)
end
module M
  module_function
  def unit
  end
  def caller_one
    unit()
  end
end
`
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/refws", "/refws/game", "/refws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/refws/game/app/main.rb", src)
	set, err := BuildWorkspace(context.Background(), fsys, "/refws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	fileID := mustFileID(t, snap, "app/main.rb")
	barRefs, bazRefs, classRefs := 0, 0, 0
	unitFound := false
	for _, ref := range snap.ReferencesForFile(fileID) {
		switch ref.Name {
		case "foo":
			switch ref.EnclosingSymbol {
			case "A.bar":
				barRefs++
				if ref.Status == RefResolved && ref.TargetID == "A#foo" {
					t.Fatalf("singleton/class-body call resolved to instance method: %+v", ref)
				}
			case "A#baz":
				bazRefs++
				if ref.Status != RefResolved || ref.TargetID != "A#foo" {
					t.Fatalf("instance call did not resolve to A#foo: %+v", ref)
				}
			case "A":
				classRefs++
				if ref.Status == RefResolved && ref.TargetID == "A#foo" {
					t.Fatalf("class-body call resolved to instance method: %+v", ref)
				}
			}
		case "unit":
			if ref.EnclosingSymbol == "M#caller_one" {
				unitFound = true
				if ref.Status != RefResolved || ref.TargetID != "M#unit" {
					t.Fatalf("module-function call did not resolve: %+v", ref)
				}
			}
		}
	}
	if barRefs != 2 || bazRefs != 2 || classRefs != 2 || !unitFound {
		t.Fatalf("reference coverage mismatch: bar=%d baz=%d class=%d unit=%v", barRefs, bazRefs, classRefs, unitFound)
	}
}

func TestTypeEnvironmentScopeIsolation(t *testing.T) {
	set, files, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	gb, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-b")
	if !ga.TypeJoin("Game::Runner").Known {
		t.Fatal("game-a lost its own TypeJoin")
	}
	if gb.TypeJoin("Game::Runner").Known {
		t.Fatalf("game-b TypeJoin leaked game-a environment: %+v", gb.TypeJoin("Game::Runner"))
	}
	if _, ok := gb.TypeEnvironment(); ok {
		t.Fatal("game-b exposed mismatched project environment")
	}
	if _, ok := ga.TypeEnvironment(); !ok {
		t.Fatal("game-a lost matching project environment")
	}
	opts := fixtureOptions(t, files)
	id := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/solo.rb"}
	solo, err := BuildSingleFile(context.Background(), id, []byte("class Solo\nend\n"), opts)
	if err != nil {
		t.Fatal(err)
	}
	sf := solo.Snapshots()[0]
	if sf.TypeJoin("Game::Runner").Known {
		t.Fatalf("single-file TypeJoin leaked project environment: %+v", sf.TypeJoin("Game::Runner"))
	}
	if _, ok := sf.TypeEnvironment(); ok {
		t.Fatal("single-file exposed project-wide environment")
	}
	if !sf.TypeJoin("Array").Known {
		t.Fatalf("single-file lost profile/core TypeJoin(Array): %+v", sf.TypeJoin("Array"))
	}
}

func TestFileBudgetAfterBytesLimitedFile(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/bfws", "/bfws/game", "/bfws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/bfws/game/app/a_huge.rb", strings.Repeat("x", 30))
	fsys.AddFile("/bfws/game/app/main.rb", "class B; end\n")
	fsys.AddFile("/bfws/game/app/z.rb", "class C; end\n")
	opts := Options{SkipBundledSignatures: true, MaxFiles: 2, MaxTotalBytes: 27}
	ws, err := workspace.BuildSnapshot(fsys, "/bfws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := initial.SnapshotForRoot("/bfws/game")
	if fs := snap.FileByPath("app/z.rb"); !fs.Found || fs.File.Status != FileNotIndexed || snap.Entity("C").HasSymbol {
		t.Fatalf("initial maxfiles demotion = %+v", fs.File)
	}
	zID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/bfws/game"}, Path: "app/z.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, zID, []byte("class Z; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/bfws/game")
	if fs := snap.FileByPath("app/z.rb"); !fs.Found || fs.File.Status != FileNotIndexed || fs.File.ParseStatus != "limit-exceeded" || snap.Entity("Z").HasSymbol {
		t.Fatalf("bytes-limited file did not consume MaxFiles budget: %+v limits=%+v", fs.File, snap.Limits())
	}
	hasFilesLimit := false
	for _, l := range snap.Limits() {
		if l.Kind == "files" {
			hasFilesLimit = true
		}
	}
	if !hasFilesLimit {
		t.Fatalf("files limit missing: %+v", snap.Limits())
	}
}

func commentOfLen(n int) string {
	if n < 3 {
		return ""
	}
	return "# " + strings.Repeat("x", n-3) + "\n"
}

func TestStaleBoundaryLimitClearing(t *testing.T) {
	ctx := context.Background()
	t.Run("bytes-exact-boundary", func(t *testing.T) {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/bndws", "/bndws/game", "/bndws/game/app"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/bndws/game/app/a.rb", commentOfLen(60))
		fsys.AddFile("/bndws/game/app/main.rb", commentOfLen(60))
		opts := Options{SkipBundledSignatures: true, MaxTotalBytes: 100}
		ws, err := workspace.BuildSnapshot(fsys, "/bndws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(opts)
		if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
			t.Fatal(err)
		}
		mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/bndws/game"}, Path: "app/main.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, mainID, []byte(commentOfLen(40)))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/bndws/game")
		for _, l := range snap.Limits() {
			if l.Kind == "bytes" {
				t.Fatalf("stale bytes limit at exact boundary: %+v", snap.Limits())
			}
		}
		if fs := snap.FileByPath("app/main.rb"); fs.File.Status != FileSyntaxOnly {
			t.Fatalf("main summary = %+v", fs.File)
		}
	})
	t.Run("symbols-exact-boundary", func(t *testing.T) {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/symws", "/symws/game", "/symws/game/app"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/symws/game/app/a.rb", "class Z; end\nclass Y; end\n")
		fsys.AddFile("/symws/game/app/b.rb", "class B; end\n")
		fsys.AddFile("/symws/game/app/main.rb", "")
		opts := Options{SkipBundledSignatures: true, MaxSymbols: 2}
		ws, err := workspace.BuildSnapshot(fsys, "/symws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(opts)
		if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
			t.Fatal(err)
		}
		aID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/symws/game"}, Path: "app/a.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, aID, []byte("class A; end\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/symws/game")
		for _, l := range snap.Limits() {
			if l.Kind == "symbols" {
				t.Fatalf("stale symbols limit at exact boundary: %+v", snap.Limits())
			}
		}
		if !snap.Entity("A").HasSymbol || !snap.Entity("B").HasSymbol || snap.Entity("Y").HasSymbol {
			t.Fatalf("symbols after boundary update = %+v", snap.Coverage().SymbolsByStatus)
		}
	})
}

func TestPerPhaseParseLimitClearing(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/perws", "/perws/game", "/perws/game/app", "/perws/game/sig"} {
		fsys.AddDir(d)
	}
	deepRuby := strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40)
	var rbs strings.Builder
	for i := 0; i < 20; i++ {
		rbs.WriteString("class C")
		rbs.WriteString(string(rune('A' + i)))
		rbs.WriteString("\n")
	}
	for i := 0; i < 20; i++ {
		rbs.WriteString("end\n")
	}
	fsys.AddFile("/perws/game/app/main.rb", deepRuby)
	fsys.AddFile("/perws/game/sig/a.rbs", rbs.String())
	opts := Options{SkipBundledSignatures: true, MaxNestingDepth: 4}
	ws, err := workspace.BuildSnapshot(fsys, "/perws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := initial.SnapshotForRoot("/perws/game")
	phaseLimit := func(s *IndexSnapshot, phase string) bool {
		for _, l := range s.Limits() {
			if l.Kind == "parse-limit" && l.Phase == phase {
				return true
			}
		}
		return false
	}
	if !phaseLimit(snap, "ruby") || !phaseLimit(snap, "rbs") {
		t.Fatalf("initial parse-limit phases missing: %+v files=%+v", snap.Limits(), snap.Files())
	}
	rbsID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/perws/game"}, Path: "sig/a.rbs"}
	set, err := mgr.UpdateFileSyntax(ctx, rbsID, []byte("class A; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/perws/game")
	if phaseLimit(snap, "rbs") || !phaseLimit(snap, "ruby") {
		t.Fatalf("per-phase parse-limit cleanup incorrect: %+v", snap.Limits())
	}
}

func TestMaxFilesSelectionOrderMatchesFresh(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/mfo", "/mfo/game", "/mfo/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/mfo/game/app/b.rb", "class B; end\n")
	fsys.AddFile("/mfo/game/app/c.rb", "class C; end\n")
	fsys.AddFile("/mfo/game/app/main.rb", "")
	opts := Options{SkipBundledSignatures: true, MaxFiles: 2}
	ws, err := workspace.BuildSnapshot(fsys, "/mfo", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := initial.SnapshotForRoot("/mfo/game")
	if !snap.Entity("B").HasSymbol || !snap.Entity("C").HasSymbol {
		t.Fatal("initial b,c files not indexed")
	}
	aID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/mfo/game"}, Path: "app/a.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, aID, []byte("class A; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/mfo/game")
	if !snap.Entity("A").HasSymbol || !snap.Entity("B").HasSymbol || snap.Entity("C").HasSymbol {
		t.Fatalf("MaxFiles order mismatch after adding a.rb: A=%v B=%v C=%v limits=%+v", snap.Entity("A").HasSymbol, snap.Entity("B").HasSymbol, snap.Entity("C").HasSymbol, snap.Limits())
	}
	if fs := snap.FileByPath("app/c.rb"); fs.File.Status != FileNotIndexed || fs.File.ParseStatus != "limit-exceeded" {
		t.Fatalf("demoted c.rb summary = %+v", fs.File)
	}
	freshFS := workspace.NewMapFS()
	for _, d := range []string{"/mfo", "/mfo/game", "/mfo/game/app"} {
		freshFS.AddDir(d)
	}
	freshFS.AddFile("/mfo/game/app/a.rb", "class A; end\n")
	freshFS.AddFile("/mfo/game/app/b.rb", "class B; end\n")
	freshFS.AddFile("/mfo/game/app/c.rb", "class C; end\n")
	freshFS.AddFile("/mfo/game/app/main.rb", "")
	fresh, err := BuildWorkspace(ctx, freshFS, "/mfo", opts)
	if err != nil {
		t.Fatal(err)
	}
	freshSnap := fresh.Snapshots()[0]
	if freshSnap.Entity("A").HasSymbol != snap.Entity("A").HasSymbol || freshSnap.Entity("B").HasSymbol != snap.Entity("B").HasSymbol || freshSnap.Entity("C").HasSymbol != snap.Entity("C").HasSymbol {
		t.Fatalf("merged/fresh MaxFiles selection differ")
	}
}

func TestDeclarationTieOrderMatchesFresh(t *testing.T) {
	ctx := context.Background()
	inline := `# rbs_inline: enabled
class Svc
  #: (Integer) -> Integer
  def work(x)
    x
  end
end
`
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/tie", "/tie/game", "/tie/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/tie/game/app/main.rb", inline)
	fsys.AddFile("/tie/game/app/other.rb", "")
	opts := Options{SkipBundledSignatures: true}
	ws, err := workspace.BuildSnapshot(fsys, "/tie", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	mgr.SetOptions(Options{SkipBundledSignatures: true, MaxDeclarations: 2})
	otherID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/tie/game"}, Path: "app/other.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, otherID, []byte(""))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/tie/game")
	work := snap.Entity("Svc#work")
	var sources []SourceKind
	for _, d := range work.Declarations {
		sources = append(sources, d.Source)
	}
	if len(sources) == 0 || sources[0] != SourceRuby {
		t.Fatalf("declaration tie did not retain Ruby fallback: %v", sources)
	}
	hasInline := false
	for _, s := range sources {
		if s == SourceInlineRBS {
			hasInline = true
		}
	}
	if hasInline {
		t.Fatalf("declaration tie retained inline-rbs in place of Ruby: %v", sources)
	}
	// Fresh build with the same limits.
	freshFS := workspace.NewMapFS()
	for _, d := range []string{"/tie", "/tie/game", "/tie/game/app"} {
		freshFS.AddDir(d)
	}
	freshFS.AddFile("/tie/game/app/main.rb", inline)
	freshFS.AddFile("/tie/game/app/other.rb", "")
	fresh, err := BuildWorkspace(ctx, freshFS, "/tie", Options{SkipBundledSignatures: true, MaxDeclarations: 2})
	if err != nil {
		t.Fatal(err)
	}
	freshWork := fresh.Snapshots()[0].Entity("Svc#work")
	if len(freshWork.Declarations) == 0 || freshWork.Declarations[0].Source != SourceRuby {
		t.Fatalf("fresh declaration tie set = %+v", freshWork.Declarations)
	}
	if !reflect.DeepEqual(snap.Limits(), fresh.Snapshots()[0].Limits()) {
		t.Fatalf("declaration tie limits differ: merged=%+v fresh=%+v", snap.Limits(), fresh.Snapshots()[0].Limits())
	}
}

func TestBuildMethodContextPrecedence(t *testing.T) {
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/ctxws", "/ctxws/game", "/ctxws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/ctxws/game/app/main.rb", "class A; end\n")
	ws, err := workspace.BuildSnapshot(fsys, "/ctxws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts := Options{
		SkipBundledSignatures: true,
		LoadGraphOptions:      loadgraph.Options{Context: context.Background()},
	}
	if _, err := Build(ctx, fsys, ws, nil, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("Build did not honor method context over LoadGraphOptions.Context: %v", err)
	}
}
