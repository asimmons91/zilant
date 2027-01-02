package index

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

func TestTypeJoinGlobalLookup(t *testing.T) {
	// Local indexed global symbol path.
	set, files, _ := buildFixtureSet(t)
	_ = files
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	tj := ga.TypeJoin("$game_global")
	if !tj.Known || tj.Status != "known" || !tj.HasConstant || tj.Constant == nil {
		t.Fatalf("TypeJoin global = %+v", tj)
	}

	// Direct F15 environment fallback when the snapshot has no local symbol.
	rbs := "$direct_global: Integer\n"
	env, err := typecheck.Build(context.Background(), typecheck.Options{
		ProfileID: "dragonruby-7.25",
		RBSFiles:  []typecheck.File{{Path: "other/global.rbs", Content: []byte(rbs)}},
		RubyFiles: []typecheck.File{{Path: "app/main.rb", Content: []byte("class Root; end\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/globws", "/globws/game", "/globws/game/app", "/globws/game/other"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/globws/game/app/main.rb", "class Root; end\n")
	// Inventory includes the RBS path (unconfigured so not indexed as symbols),
	// allowing the F15 direct-environment global lookup path within scope.
	fsys.AddFile("/globws/game/other/global.rbs", rbs)
	set2, err := BuildWorkspace(context.Background(), fsys, "/globws", Options{Engine: fixtureEngine(), TypeEnvironment: env, SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	direct := set2.Snapshots()[0].TypeJoin("$direct_global")
	if !direct.Known || direct.Status != "known" || !direct.HasConstant || direct.Constant == nil {
		t.Fatalf("direct TypeJoin global = %+v", direct)
	}
}

func TestLambdaBodyIndexing(t *testing.T) {
	src := `class L
  def run
    f = ->(x) {
      DR.read_file("x")
      outputs[:scene] = []
      y = x
    }
  end
end
`
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/lamws", "/lamws/game", "/lamws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/lamws/game/app/main.rb", src)
	set, err := BuildWorkspace(context.Background(), fsys, "/lamws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	fileID := mustFileID(t, snap, "app/main.rb")
	foundRef := false
	for _, ref := range snap.ReferencesForFile(fileID) {
		if ref.Name == "read_file" && ref.Receiver == "DR" {
			foundRef = true
		}
	}
	if !foundRef {
		t.Fatalf("lambda method reference missing: %+v", snap.ReferencesForFile(fileID))
	}
	if rt := snap.RenderTarget("scene"); !rt.Found || len(rt.Target.Declarations) != 1 {
		t.Fatalf("lambda render target = %+v", rt)
	}
	offset := strings.Index(src, "y = x") + 1
	enc := snap.EnclosingScope(fileID, offset)
	locals := map[string]bool{}
	for _, lb := range enc.LocalBindings {
		locals[lb.Name] = true
	}
	if !locals["x"] || !locals["y"] {
		t.Fatalf("lambda locals = %+v", enc.LocalBindings)
	}
}

func TestModifierVisibilityWrappedDeclarations(t *testing.T) {
	src := `class A
  private def hidden; 1; end
  private attr_reader :secret
  private_class_method def self.x; 2; end
end
module M
  module_function def unit; 3; end
end
`
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/modws", "/modws/game", "/modws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/modws/game/app/main.rb", src)
	set, err := BuildWorkspace(context.Background(), fsys, "/modws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	check := func(id string, kind SymbolKind) {
		t.Helper()
		ent := snap.Entity(id)
		if !ent.HasSymbol || ent.Symbol.Kind != kind {
			t.Fatalf("%s entity = %+v", id, ent)
		}
		if len(ent.Declarations) == 0 {
			t.Fatalf("%s has no declarations", id)
		}
		if vis := ent.Declarations[0].Visibility; vis != "private" {
			t.Fatalf("%s visibility = %q", id, vis)
		}
	}
	check("A#hidden", SymbolInstanceMethod)
	check("A#secret", SymbolAttribute)
	check("A.x", SymbolSingletonMethod)
	unit := snap.Entity("M#unit")
	if !unit.HasSymbol || unit.Symbol.Kind != SymbolModuleFunction {
		t.Fatalf("module_function wrapped def = %+v", unit)
	}
	for _, amb := range snap.Ambiguities() {
		if amb.Reason == "dynamic-visibility-name" {
			t.Fatalf("wrapped declarations produced dynamic visibility ambiguity: %+v", amb)
		}
	}
}

func TestUpdateFileSyntaxUnmappedRBSAndNonSourceStatuses(t *testing.T) {
	ctx := context.Background()
	files := loadFixtureTree(t)
	fsys := fixtureFS(files)
	opts := fixtureOptions(t, files)
	opts.SkipBundledSignatures = true
	ws, lg := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, lg); err != nil {
		t.Fatal(err)
	}
	root := fixturePrefix + "/workspace/game-a"
	unmappedID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: root}, Path: "other/unmapped.rbs"}
	set, err := mgr.UpdateFileSyntax(ctx, unmappedID, []byte("class ShouldStayUnmapped\nend\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot(root)
	if fs := snap.FileByPath("other/unmapped.rbs"); !fs.Found || fs.File.Status != FileNotApplicable || fs.File.ParseStatus != "not-configured-rbs" {
		t.Fatalf("unmapped RBS update status = %+v", fs.File)
	}
	if snap.Entity("ShouldStayUnmapped").HasSymbol || snap.Entity("UnmappedRBS").HasSymbol {
		t.Fatal("unmapped RBS update indexed declarations")
	}
	compiledID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: root}, Path: "app/compiled.rbc"}
	set, err = mgr.UpdateFileSyntax(ctx, compiledID, []byte("not ruby source"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot(root)
	if fs := snap.FileByPath("app/compiled.rbc"); !fs.Found || fs.File.Status != FileCompiled || fs.File.ParseStatus != "compiled-target" {
		t.Fatalf("compiled rbc update status = %+v", fs.File)
	}

	// Asset/non-source file in a fresh snapshot stays not-applicable.
	fsys2 := workspace.NewMapFS()
	for _, d := range []string{"/nsrc", "/nsrc/game", "/nsrc/game/app", "/nsrc/game/assets"} {
		fsys2.AddDir(d)
	}
	fsys2.AddFile("/nsrc/game/app/main.rb", "class A; end\n")
	fsys2.AddFile("/nsrc/game/assets/logo.png", "synthetic")
	ws2, err := workspace.BuildSnapshot(fsys2, "/nsrc", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr2 := NewManager(Options{SkipBundledSignatures: true})
	if _, err := mgr2.Build(ctx, fsys2, ws2, nil); err != nil {
		t.Fatal(err)
	}
	assetID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/nsrc/game"}, Path: "assets/logo.png"}
	set2, err := mgr2.UpdateFileSyntax(ctx, assetID, []byte("changed bytes"))
	if err != nil {
		t.Fatal(err)
	}
	snap2, _ := set2.SnapshotForRoot("/nsrc/game")
	if fs := snap2.FileByPath("assets/logo.png"); !fs.Found || fs.File.Status != FileNotApplicable {
		t.Fatalf("asset syntax update status = %+v", fs.File)
	}
}

func TestFileByPathAbsoluteOutsideRoot(t *testing.T) {
	set, _, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if ga.FileByPath("/app/main.rb").Found {
		t.Fatal("FileByPath matched absolute path outside root as root-relative")
	}
	if ga.FileByPath(fixturePrefix + "/workspace/game-b/app/main.rb").Found {
		t.Fatal("FileByPath matched file from another root")
	}
	if fs := ga.FileByPath(fixturePrefix + "/workspace/game-a/app/main.rb"); !fs.Found || fs.File.Path != "app/main.rb" {
		t.Fatalf("FileByPath in-root absolute = %+v", fs)
	}
}

func TestMaxFilesSharedWithBundledSignaturesAndNilMeta(t *testing.T) {
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/capws", "/capws/game", "/capws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/capws/game/app/main.rb", "class A; end\n")
	set, err := BuildWorkspace(context.Background(), fsys, "/capws", Options{MaxFiles: 1, Engine: fixtureEngine()})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	if snap.Coverage().BundledSigFiles != 0 {
		t.Fatalf("MaxFiles=1 bundled signature files = %d", snap.Coverage().BundledSigFiles)
	}
	if snap.Entity("Array").HasSymbol {
		t.Fatal("profile signatures materialized beyond shared MaxFiles budget")
	}
	foundLimit := false
	for _, l := range snap.Limits() {
		if l.Kind == "files" {
			foundLimit = true
		}
	}
	if !foundLimit || !snap.Partial() {
		t.Fatalf("shared MaxFiles limit missing: limits=%+v partial=%v", snap.Limits(), snap.Partial())
	}
	var nilSnap *IndexSnapshot
	if nilSnap.Meta() != (ResultMeta{}) {
		t.Fatalf("nil Meta = %+v", nilSnap.Meta())
	}
}

func TestExplicitRBSNestedRootIsolation(t *testing.T) {
	files := loadFixtureTree(t)
	opts := fixtureOptions(t, files)
	opts.SkipBundledSignatures = true
	opts.RBSFiles = []RBSInput{
		{Root: fixturePrefix + "/workspace/game-a", Path: "nested/sig/extra.rbs", Content: []byte("class NestedLeak\nend\n")},
		{Root: fixturePrefix + "/workspace/game-a/nested", Path: "sig/extra.rbs", Content: []byte("class NestedAllowed\nend\n")},
	}
	set, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace", opts)
	if err != nil {
		t.Fatal(err)
	}
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	gn, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a/nested")
	if ga.Entity("NestedLeak").HasSymbol {
		t.Fatal("explicit RBS input leaked nested-root file into parent snapshot")
	}
	if !gn.Entity("NestedAllowed").HasSymbol || ga.Entity("NestedAllowed").HasSymbol || gn.Entity("NestedLeak").HasSymbol {
		t.Fatalf("explicit RBS scoping across nested roots incorrect: gaLeak=%v gnAllowed=%v gaAllowed=%v gnLeak=%v", ga.Entity("NestedLeak").HasSymbol, gn.Entity("NestedAllowed").HasSymbol, ga.Entity("NestedAllowed").HasSymbol, gn.Entity("NestedLeak").HasSymbol)
	}
}

func TestUnknownEventKindDirtiesAllRoots(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/evws", "/evws/game-a", "/evws/game-a/app", "/evws/game-b", "/evws/game-b/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/evws/game-a/app/main.rb", "class RootA; end\n")
	fsys.AddFile("/evws/game-b/app/main.rb", "class RootB; end\n")
	ws, err := workspace.BuildSnapshot(fsys, "/evws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(Options{SkipBundledSignatures: true})
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	_, rebuilt, err := mgr.Update(ctx, fsys, ws, nil, []workspace.Event{{Kind: workspace.EventKind("unknown"), Path: "/evws/game-a/app/main.rb"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rebuilt) != 2 || rebuilt[0] != "/evws/game-a" || rebuilt[1] != "/evws/game-b" {
		t.Fatalf("unknown event rebuilt roots = %v", rebuilt)
	}
}

type readErrorFS struct {
	*workspace.MapFS
	badPrefix string
	badRead   string
}

func (f *readErrorFS) ReadFile(p string) ([]byte, error) {
	if p == f.badRead {
		return nil, errors.New("simulated read error")
	}
	return f.MapFS.ReadFile(p)
}

func (f *readErrorFS) ReadPrefix(p string, maxBytes int) ([]byte, error) {
	if p == f.badPrefix {
		return nil, errors.New("simulated read error")
	}
	return f.MapFS.ReadPrefix(p, maxBytes)
}

func TestUpdateFileSyntaxSourceBudgetIgnoresUnreadableFile(t *testing.T) {
	ctx := context.Background()
	base := workspace.NewMapFS()
	for _, d := range []string{"/berr", "/berr/game", "/berr/game/app"} {
		base.AddDir(d)
	}
	base.AddFile("/berr/game/app/a_bad.rb", "class Bad; end\n")
	base.AddFile("/berr/game/app/main.rb", "class A; end\n")
	wrapped := &readErrorFS{MapFS: base, badRead: "/berr/game/app/a_bad.rb", badPrefix: "/berr/game/app/a_bad.rb"}
	ws, err := workspace.BuildSnapshot(wrapped, "/berr", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{SkipBundledSignatures: true, MaxFiles: 1}
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, wrapped, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := initial.SnapshotForRoot("/berr/game")
	if fs := snap.FileByPath("app/a_bad.rb"); !fs.Found || fs.File.Status != FileError || fs.File.ParseStatus != "read-error" {
		t.Fatalf("unreadable summary = %+v", fs.File)
	}
	if fs := snap.FileByPath("app/main.rb"); !fs.Found || fs.File.Status != FileIndexed {
		t.Fatalf("readable summary = %+v", fs.File)
	}
	mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/berr/game"}, Path: "app/main.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, mainID, []byte("class A\n  def updated; end\nend\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/berr/game")
	if !snap.Entity("A#updated").HasSymbol {
		t.Fatal("readable file update was wrongly rejected by unreadable-file source budget")
	}
	if fs := snap.FileByPath("app/main.rb"); fs.File.Status != FileSyntaxOnly {
		t.Fatalf("updated status = %+v", fs.File)
	}
	for _, l := range snap.Limits() {
		if l.Kind == "files" {
			t.Fatalf("unexpected files limit: %+v", snap.Limits())
		}
	}
}

func TestMetadataAndRBSJoinImmutability(t *testing.T) {
	set, _, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	data := ga.MetadataJoin("Data")
	if data.CoreAvailability == nil || len(data.CoreAvailability.Evidence) == 0 {
		t.Fatalf("Data join missing core evidence: %+v", data)
	}
	origRef := data.CoreAvailability.Evidence[0].Ref
	data.CoreAvailability.Evidence[0].Ref = "mutated"
	if again := ga.MetadataJoin("Data"); again.CoreAvailability == nil || again.CoreAvailability.Evidence[0].Ref != origRef {
		t.Fatalf("MetadataJoin evidence mutation leaked: %+v", again.CoreAvailability)
	}
	hlsl := ga.HLSLJoin()
	if len(hlsl.Profile.Provenance) > 0 {
		orig := hlsl.Profile.Provenance[0]
		hlsl.Profile.Provenance[0] = "mutated"
		if again := ga.HLSLJoin(); again.Profile.Provenance[0] != orig {
			t.Fatal("HLSLJoin profile mutation leaked")
		}
	}
	rj := ga.RBSJoin("Array#length")
	if len(rj.Declarations) == 0 {
		t.Fatal("RBSJoin Array#length missing declarations")
	}
	origPath := rj.Declarations[0].Location.Path
	rj.Declarations[0].Location.Path = "mutated"
	if again := ga.RBSJoin("Array#length"); again.Declarations[0].Location.Path != origPath {
		t.Fatal("RBSJoin declaration mutation leaked")
	}
}

type trackingPrefixFS struct {
	*workspace.MapFS
	hugePath    string
	prefixCalls int
	readFileHit int
}

func (f *trackingPrefixFS) ReadPrefix(p string, maxBytes int) ([]byte, error) {
	if p == f.hugePath {
		f.prefixCalls++
		if maxBytes <= 0 {
			maxBytes = 1
		}
		return make([]byte, maxBytes), nil
	}
	return f.MapFS.ReadPrefix(p, maxBytes)
}

func (f *trackingPrefixFS) ReadFile(p string) ([]byte, error) {
	if p == f.hugePath {
		f.readFileHit++
		return nil, errors.New("full ReadFile must not be called")
	}
	return f.MapFS.ReadFile(p)
}

func TestBoundedReadRejectsOversizeWithoutFullRead(t *testing.T) {
	base := workspace.NewMapFS()
	for _, d := range []string{"/bigws", "/bigws/game", "/bigws/game/app"} {
		base.AddDir(d)
	}
	huge := strings.Repeat("x", 200)
	base.AddFile("/bigws/game/app/main.rb", "class A; end\n")
	base.AddFile("/bigws/game/app/huge.rb", huge)
	ws, err := workspace.BuildSnapshot(base, "/bigws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	lg, err := loadgraph.Build(context.Background(), base, ws, loadgraph.Options{})
	if err != nil {
		t.Fatal(err)
	}
	fsys := &trackingPrefixFS{MapFS: base, hugePath: "/bigws/game/app/huge.rb"}
	opts := Options{SkipBundledSignatures: true, MaxTotalBytes: 20}
	set, err := Build(context.Background(), fsys, ws, lg, opts)
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	fs := snap.FileByPath("app/huge.rb")
	if !fs.Found || fs.File.Status != FileNotIndexed {
		t.Fatalf("oversize summary = %+v", fs.File)
	}
	if fsys.readFileHit != 0 {
		t.Fatalf("oversize file triggered full ReadFile %d times", fsys.readFileHit)
	}
	if fsys.prefixCalls == 0 {
		t.Fatal("bounded ReadPrefix was not used")
	}
	found := false
	for _, l := range snap.Limits() {
		if l.Kind == "bytes" {
			found = true
		}
	}
	if !found {
		t.Fatalf("bytes limit missing: %+v", snap.Limits())
	}
}
