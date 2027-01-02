package index

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

func buildSimpleManager(t *testing.T, files map[string]string, opts Options) (*Manager, *workspace.MapFS, workspace.Snapshot) {
	t.Helper()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/limws")
	fsys.AddDir("/limws/game")
	fsys.AddDir("/limws/game/app")
	for p, content := range files {
		fsys.AddFile(p, content)
	}
	ws, err := workspace.BuildSnapshot(fsys, "/limws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	if _, err := mgr.Build(context.Background(), fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	return mgr, fsys, ws
}

func TestUpdateFileSyntaxScopeValidationAndNilContext(t *testing.T) {
	mgr, _, _ := buildSimpleManager(t, map[string]string{
		"/limws/game/app/main.rb": "class A\n  def run; 1; end\nend\n",
	}, Options{SkipBundledSignatures: true})
	ctx := context.Background()
	fileID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app/main.rb"}
	updated, err := mgr.UpdateFileSyntax(nil, fileID, []byte("class A\n  def changed; 2; end\nend\n"))
	if err != nil {
		t.Fatalf("nil-context UpdateFileSyntax failed: %v", err)
	}
	snap, _ := updated.SnapshotForRoot("/limws/game")
	if !snap.Entity("A#changed").HasSymbol || snap.Entity("A#run").HasSymbol {
		t.Fatalf("syntax update did not replace declarations")
	}
	before := mgr.Current()
	// Wrong root must not fall back to the single snapshot.
	if _, err := mgr.UpdateFileSyntax(ctx, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/other"}, Path: "app/main.rb"}, []byte("class B; end\n")); err == nil {
		t.Fatal("cross-root UpdateFileSyntax accepted")
	}
	// Absolute path outside the snapshot root.
	if _, err := mgr.UpdateFileSyntax(ctx, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "/outside/escape.rb"}, []byte("class B; end\n")); err == nil {
		t.Fatal("out-of-root absolute UpdateFileSyntax accepted")
	}
	// Relative path escaping the snapshot root.
	if _, err := mgr.UpdateFileSyntax(ctx, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "../escape.rb"}, []byte("class B; end\n")); err == nil {
		t.Fatal("relative-escaping UpdateFileSyntax accepted")
	}
	// Mismatched Scope.Kind for an existing path.
	if _, err := mgr.UpdateFileSyntax(ctx, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: "/limws/game"}, Path: "app/main.rb"}, []byte("class B; end\n")); err == nil {
		t.Fatal("mismatched scope kind accepted")
	}
	// Non-canonical backslash path.
	if _, err := mgr.UpdateFileSyntax(ctx, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app\\other.rb"}, []byte("class B; end\n")); err == nil {
		t.Fatal("backslash path accepted")
	}
	if mgr.Current() != before {
		t.Fatal("failed syntax update swapped current snapshot")
	}
	// Scope root omitted with a single snapshot is allowed and resolves to the
	// canonical existing FileID.
	updated, err = mgr.UpdateFileSyntax(ctx, workspace.FileID{Path: "app/main.rb"}, []byte("class A\n  def viaDefaultRoot; end\nend\n"))
	if err != nil {
		t.Fatalf("scope-root-omitted update failed: %v", err)
	}
	snap, _ = updated.SnapshotForRoot("/limws/game")
	if !snap.Entity("A#viaDefaultRoot").HasSymbol || snap.FileByPath("app/main.rb").File.ID != fileID {
		t.Fatal("omitted-root update did not preserve canonical file identity")
	}
	newID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app/new_file.rb"}
	updated, err = mgr.UpdateFileSyntax(ctx, newID, []byte("class NewFile; end\n"))
	if err != nil {
		t.Fatalf("new-file syntax update failed: %v", err)
	}
	snap, _ = updated.SnapshotForRoot("/limws/game")
	if fs := snap.FileByPath("app/new_file.rb"); !fs.Found || fs.File.Reachability != loadgraph.ReachabilityUnindexed {
		t.Fatalf("new Ruby file reachability = %+v", fs.File)
	}
	if got := snap.Reachability(newID).Status; got != loadgraph.ReachabilityUnindexed {
		t.Fatalf("new Ruby file snapshot reachability = %s", got)
	}
	singleSet, err := BuildSingleFile(ctx, newID, []byte("class NewFile; end\n"), Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatalf("BuildSingleFile game-root scope failed: %v", err)
	}
	if single := singleSet.Snapshots()[0]; single.ContextStatus() != ContextSingleFile || single.FileByPath("app/new_file.rb").File.Reachability != loadgraph.ReachabilityUnknown {
		t.Fatalf("single-file game-root reachability = %+v", single.FileByPath("app/new_file.rb").File)
	}
	// Options.Context cancellation is honored for nil method context.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceledOpts := Options{SkipBundledSignatures: true, Context: canceledCtx}
	mgr.SetOptions(canceledOpts)
	prevSet := mgr.Current()
	if _, err := mgr.UpdateFileSyntax(nil, fileID, []byte("class Nope; end\n")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Options.Context err = %v", err)
	}
	if mgr.Current() != prevSet {
		t.Fatal("canceled syntax update swapped current snapshot")
	}
}

func TestUpdateFileSyntaxEnforcesLimits(t *testing.T) {
	ctx := context.Background()
	initial := map[string]string{"/limws/game/app/main.rb": "class A; end\n"}
	helperID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app/helper.rb"}
	hasLimit := func(snap *IndexSnapshot, kind string) bool {
		for _, l := range snap.Limits() {
			if l.Kind == kind {
				return true
			}
		}
		return false
	}
	t.Run("declarations", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, initial, Options{SkipBundledSignatures: true, MaxFiles: 2, MaxSymbols: 10, MaxDeclarations: 1})
		set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("class B\n  def work; end\nend\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		if snap.Coverage().Declarations > 1 || !hasLimit(snap, "declarations") || !snap.Partial() {
			t.Fatalf("declaration cap not enforced: decls=%d limits=%+v", snap.Coverage().Declarations, snap.Limits())
		}
	})
	t.Run("symbols", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, initial, Options{SkipBundledSignatures: true, MaxFiles: 2, MaxSymbols: 1, MaxDeclarations: 10})
		set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("class B\n  def work; end\nend\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		if len(snap.symbols) > 1 || !hasLimit(snap, "symbols") || !snap.Partial() {
			t.Fatalf("symbol cap not enforced: symbols=%d limits=%+v", len(snap.symbols), snap.Limits())
		}
	})
	t.Run("references", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, initial, Options{SkipBundledSignatures: true, MaxFiles: 2, MaxReferences: 1})
		set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("class B\n  def work\n    DR.read_file('a')\n    DR.write_file('b')\n  end\nend\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		if len(snap.references) > 1 || !hasLimit(snap, "references") {
			t.Fatalf("reference cap not enforced: refs=%d limits=%+v", len(snap.references), snap.Limits())
		}
	})
	t.Run("relations", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, initial, Options{SkipBundledSignatures: true, MaxFiles: 2, MaxRelations: 1})
		set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("class B\n  include M1\n  include M2\nend\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		if len(snap.relations) > 1 || !hasLimit(snap, "relations") {
			t.Fatalf("relation cap not enforced: rels=%d limits=%+v", len(snap.relations), snap.Limits())
		}
	})
	t.Run("render targets", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, initial, Options{SkipBundledSignatures: true, MaxFiles: 2, MaxRenderTargets: 1})
		set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("class B\n  def work\n    outputs[:one] = []\n    outputs[:two] = []\n  end\nend\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		total := 0
		for _, rt := range snap.renderTargets {
			total += len(rt.Locations)
		}
		if total > 1 || !hasLimit(snap, "render-targets") {
			t.Fatalf("render target cap not enforced: occurrences=%d limits=%+v", total, snap.Limits())
		}
	})
	t.Run("files", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, initial, Options{SkipBundledSignatures: true, MaxFiles: 1})
		laterID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app/zz_helper.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, laterID, []byte("class B; end\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		fs := snap.FileByPath("app/zz_helper.rb")
		if !fs.Found || fs.File.Status != FileNotIndexed || fs.File.ParseStatus != "limit-exceeded" || !hasLimit(snap, "files") {
			t.Fatalf("file cap not enforced: summary=%+v limits=%+v", fs.File, snap.Limits())
		}
		if snap.Entity("B").HasSymbol {
			t.Fatal("file-capped syntax update leaked declarations")
		}
	})
	t.Run("bytes", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, initial, Options{SkipBundledSignatures: true, MaxFiles: 2, MaxTotalBytes: 40})
		set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("class B\n  def work; 1; end\nend\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		fs := snap.FileByPath("app/helper.rb")
		if !fs.Found || fs.File.Status != FileNotIndexed || !hasLimit(snap, "bytes") || snap.Entity("B").HasSymbol {
			t.Fatalf("byte cap not enforced: summary=%+v limits=%+v", fs.File, snap.Limits())
		}
	})
	t.Run("diagnostics", func(t *testing.T) {
		mgr, _, _ := buildSimpleManager(t, map[string]string{"/limws/game/app/main.rb": "\xff"}, Options{SkipBundledSignatures: true, MaxFiles: 2, MaxDiagnostics: 1})
		set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("\xff"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		if len(snap.Diagnostics()) > 1 || !hasLimit(snap, "diagnostics") {
			t.Fatalf("diagnostic cap not enforced: diags=%d limits=%+v", len(snap.Diagnostics()), snap.Limits())
		}
		perFile := 0
		for _, f := range snap.files {
			perFile += len(f.Diagnostics)
		}
		if perFile > 1 {
			t.Fatalf("per-file diagnostics exceed cap: %d", perFile)
		}
	})
}

func visibilityForPath(snap *IndexSnapshot, entityID, path string) string {
	ent := snap.Entity(entityID)
	for _, d := range ent.Declarations {
		if d.Location.Path == path {
			return d.Visibility
		}
	}
	return ""
}

func TestUpdateFileSyntaxVisibilityOverridesAcrossFiles(t *testing.T) {
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/visws", "/visws/game", "/visws/game/app"} {
		fsys.AddDir(d)
	}
	mainPath := "/visws/game/app/main.rb"
	dirPath := "/visws/game/app/directives.rb"
	fsys.AddFile(mainPath, "class Foo\n  def a; 1; end\nend\n")
	fsys.AddFile(dirPath, "class Foo\n  private :a\nend\n")
	ws, err := workspace.BuildSnapshot(fsys, "/visws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{SkipBundledSignatures: true}
	mgr := NewManager(opts)
	initial, err := mgr.Build(context.Background(), fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := initial.SnapshotForRoot("/visws/game")
	if vis := visibilityForPath(snap, "Foo#a", "app/main.rb"); vis != "private" {
		t.Fatalf("initial cross-file visibility = %q", vis)
	}
	mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/visws/game"}, Path: "app/main.rb"}
	dirID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/visws/game"}, Path: "app/directives.rb"}
	set, err := mgr.UpdateFileSyntax(context.Background(), mainID, []byte("class Foo\n  def a; 2; end\nend\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/visws/game")
	if vis := visibilityForPath(snap, "Foo#a", "app/main.rb"); vis != "private" {
		t.Fatalf("visibility override lost after updating target file: %q", vis)
	}
	set, err = mgr.UpdateFileSyntax(context.Background(), dirID, []byte("class Foo\nend\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/visws/game")
	if vis := visibilityForPath(snap, "Foo#a", "app/main.rb"); vis != "public" {
		t.Fatalf("removed directive did not restore raw visibility: %q", vis)
	}
	set, err = mgr.UpdateFileSyntax(context.Background(), dirID, []byte("class Foo\n  private :a\nend\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/visws/game")
	if vis := visibilityForPath(snap, "Foo#a", "app/main.rb"); vis != "private" {
		t.Fatalf("re-added directive not applied to reopened declaration: %q", vis)
	}
}

func TestExplicitRBSFilesOverrideInventory(t *testing.T) {
	files := loadFixtureTree(t)
	opts := fixtureOptions(t, files)
	opts.SkipBundledSignatures = true
	opts.RBSFiles = []RBSInput{
		{Root: fixturePrefix + "/workspace/game-a", Path: "other/unmapped.rbs", Content: []byte("class ExplicitUnmapped\nend\n")},
		{Root: fixturePrefix + "/workspace/game-a", Path: "sig/game.rbs", Content: []byte("class ReplacedRBS\n  def value: () -> Integer\nend\n")},
	}
	set, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace/game-a", opts)
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	if !snap.Entity("ExplicitUnmapped").HasSymbol || snap.Entity("UnmappedRBS").HasSymbol {
		t.Fatal("explicit RBS override did not replace unmapped inventory file")
	}
	if fs := snap.FileByPath("other/unmapped.rbs"); !fs.Found || fs.File.Status != FileIndexed || fs.File.ParseStatus != "parsed" {
		t.Fatalf("overridden unmapped RBS summary = %+v", fs.File)
	}
	if !snap.Entity("ReplacedRBS#value").HasSymbol || snap.Entity("ExternalBase").HasSymbol || snap.Entity("Reopened#fourth").HasSymbol {
		t.Fatal("explicit RBS override did not replace configured inventory file declarations")
	}
	if fs := snap.FileByPath("sig/game.rbs"); !fs.Found || fs.File.Status != FileIndexed {
		t.Fatalf("overridden configured RBS summary = %+v", fs.File)
	}
	if got := len(snap.Entity("Reopened").Declarations); got != 2 {
		t.Fatalf("overridden RBS left duplicate Reopened declarations: %d", got)
	}
}

func TestRenderTargetQueryFormsAndTypedSkips(t *testing.T) {
	mgrSrc := `class RT
  def run
    outputs[:scene, *extra]
    outputs[*keys]
    $gtk.outputs[:bad]
    outputs[:ok] = []
    outputs[:ok] << 1
  end
end
`
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/rtws", "/rtws/game", "/rtws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/rtws/game/app/main.rb", mgrSrc)
	set, err := BuildWorkspace(context.Background(), fsys, "/rtws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	if snap.RenderTarget("scene").Found || snap.RenderTarget("bad").Found {
		t.Fatal("multi-arg/splat or bad-receiver render target fabricated")
	}
	for _, q := range []string{"ok", ":ok", "render-target:ok"} {
		res := snap.RenderTarget(q)
		if !res.Found || len(res.Target.Declarations) != 1 || len(res.Target.Occurrences) != 1 || len(res.Target.Locations) != 2 {
			t.Fatalf("render target query %q = %+v", q, res)
		}
		if len(snap.RenderTargetDeclarations(q)) != 1 || len(snap.RenderTargetOccurrences(q)) != 1 {
			t.Fatalf("render target declaration/occurrence query %q mismatch", q)
		}
	}
	counts := map[RenderTargetSkipKind]int{}
	for _, skip := range snap.RenderTargetSkips() {
		counts[skip.Kind]++
	}
	if counts[RenderTargetSkipMultiArg] != 2 || counts[RenderTargetSkipBadReceiver] != 1 {
		t.Fatalf("render target skip kinds = %+v", counts)
	}
}

func TestRBSBoundTypeParamsNotEntityReferences(t *testing.T) {
	mainSrc := "class Root; end\n"
	rbsSrc := `class T; end
class U; end
class Box[T] < Array[T]
  def get: () -> T
  def wrap: [U] (T x, U y) -> U
end
type pair[T] = [T, T]
`
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/typews", "/typews/game", "/typews/game/app", "/typews/game/sig"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/typews/game/app/main.rb", mainSrc)
	fsys.AddFile("/typews/game/sig/types.rbs", rbsSrc)
	set, err := BuildWorkspace(context.Background(), fsys, "/typews", Options{Engine: fixtureEngine(), SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	if !snap.Entity("Box#get").HasSymbol || !snap.Entity("pair").HasSymbol {
		t.Fatal("expected RBS declarations missing")
	}
	rbsID := mustFileID(t, snap, "sig/types.rbs")
	names := map[string]int{}
	for _, ref := range snap.ReferencesForFile(rbsID) {
		names[ref.Name]++
	}
	if names["T"] != 0 || names["U"] != 0 {
		t.Fatalf("bound type parameters indexed as entity refs: %+v", names)
	}
	if names["Array"] == 0 {
		t.Fatalf("unbound Array ref missing: %+v", names)
	}
}

func TestRBSAbsoluteMixinAndClassAliasesResolved(t *testing.T) {
	mainSrc := "class Root; end\n"
	rbsSrc := `class Mixin
end
class Helper
  def work: () -> Integer
end
class AliasHelper = Helper
class Outer
  class Mixin
  end
  include ::Mixin
end
class Child < AliasHelper
  def get: () -> AliasHelper
end
`
	env, err := typecheck.Build(context.Background(), typecheck.Options{
		ProfileID: "dragonruby-7.25",
		RBSFiles:  []typecheck.File{{Path: "sig/alias.rbs", Content: []byte(rbsSrc)}},
		RubyFiles: []typecheck.File{{Path: "app/main.rb", Content: []byte(mainSrc)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/aliasws", "/aliasws/game", "/aliasws/game/app", "/aliasws/game/sig"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/aliasws/game/app/main.rb", mainSrc)
	fsys.AddFile("/aliasws/game/sig/alias.rbs", rbsSrc)
	set, err := BuildWorkspace(context.Background(), fsys, "/aliasws", Options{Engine: fixtureEngine(), TypeEnvironment: env, SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	var includeRel *Relation
	for _, rel := range snap.Relations("Outer") {
		if rel.Kind == RelationInclude {
			r := rel
			includeRel = &r
		}
	}
	if includeRel == nil || includeRel.TargetID != "Mixin" || includeRel.Status != RefResolved {
		t.Fatalf("absolute mixin relation = %+v", includeRel)
	}
	if snap.Entity("Outer::Mixin").HasSymbol == false || snap.Entity("Mixin").HasSymbol == false {
		t.Fatal("mixin/root namespace symbols missing")
	}
	if mix := snap.Entity("mixin:Outer:include:Mixin"); !mix.HasSymbol {
		t.Fatalf("mixin pseudo-entity missing: %+v", mix)
	}
	child := snap.Entity("Child")
	if !child.HasSymbol || child.Symbol.Superclass != "Helper" {
		t.Fatalf("class alias superclass not resolved: %+v", child.Symbol)
	}
	rbsID := mustFileID(t, snap, "sig/alias.rbs")
	foundAliasRef := false
	for _, ref := range snap.ReferencesForFile(rbsID) {
		if ref.Kind == ReferenceType && ref.Name == "AliasHelper" {
			foundAliasRef = true
			if ref.TargetID != "Helper" || ref.Status != RefResolved {
				t.Fatalf("alias type reference not resolved: %+v", ref)
			}
		}
	}
	if !foundAliasRef {
		t.Fatal("alias type reference missing")
	}
	if aj := snap.Entity("AliasHelper"); !aj.HasSymbol || aj.Symbol.AliasTarget != "Helper" {
		t.Fatalf("alias symbol target = %+v", aj.Symbol)
	}
	tj := snap.TypeJoin("AliasHelper")
	if !tj.Known || tj.Status != "known" || (tj.ClassName != "Helper" && tj.ResolvedClassName != "Helper") {
		t.Fatalf("alias TypeJoin = %+v", tj)
	}
}

func TestAmbiguousSimpleNameDeclarationCopies(t *testing.T) {
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/copyws", "/copyws/game", "/copyws/game/app", "/copyws/game/sig"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/copyws/game/app/main.rb", "class Root; end\n")
	fsys.AddFile("/copyws/game/sig/copy.rbs", `module One
  class Twin[T]
    def get: (T x) -> T
  end
end
module Two
  class Twin[T]
    def get: (T x) -> T
  end
end
`)
	set, err := BuildWorkspace(context.Background(), fsys, "/copyws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	twin := snap.Entity("Twin")
	if !twin.Found || twin.Status != StatusAmbiguous || len(twin.Declarations) < 2 {
		t.Fatalf("ambiguous Twin = %+v", twin)
	}
	for i := range twin.Declarations {
		if len(twin.Declarations[i].Provenance) > 0 {
			twin.Declarations[i].Provenance[0] = "mutated"
		}
		if len(twin.Declarations[i].TypeParams) > 0 {
			twin.Declarations[i].TypeParams[0] = "MUT"
		}
	}
	one := snap.Entity("One::Twin")
	if len(one.Declarations) == 0 || one.Declarations[0].Provenance[0] == "mutated" || one.Declarations[0].TypeParams[0] != "T" {
		t.Fatalf("ambiguous declaration mutation leaked: %+v", one.Declarations)
	}
	get := snap.Entity("get")
	if !get.Found || get.Status != StatusAmbiguous || len(get.Declarations) < 2 {
		t.Fatalf("ambiguous get = %+v", get)
	}
	mutatedSig := false
	for i := range get.Declarations {
		if get.Declarations[i].Signature != nil && len(get.Declarations[i].Signature.ParamNames) > 0 {
			get.Declarations[i].Signature.ParamNames[0] = "MUT"
			mutatedSig = true
		}
		if len(get.Declarations[i].Provenance) > 0 {
			get.Declarations[i].Provenance[0] = "mutated"
		}
	}
	if !mutatedSig {
		t.Fatal("ambiguous method declarations missing signature params")
	}
	oneGet := snap.Entity("One::Twin#get")
	if len(oneGet.Declarations) == 0 || oneGet.Declarations[0].Signature == nil || oneGet.Declarations[0].Signature.ParamNames[0] != "x" || oneGet.Declarations[0].Provenance[0] == "mutated" {
		t.Fatalf("ambiguous signature mutation leaked: %+v", oneGet.Declarations)
	}
}

func TestFileDiagnosticsAndSkipBundledAvailability(t *testing.T) {
	set, files, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	invID := mustFileID(t, ga, "app/invalid_utf8.rb")
	summaryDiags := ga.FileSummary(invID).File.Diagnostics
	fileDiags := ga.FileDiagnostics(invID)
	if len(summaryDiags) == 0 || len(fileDiags) != len(summaryDiags) || fileDiags[0].Code != summaryDiags[0].Code {
		t.Fatalf("FileDiagnostics mismatch: summary=%+v file=%+v", summaryDiags, fileDiags)
	}
	malID := mustFileID(t, ga, "app/malformed.rb")
	if len(ga.FileDiagnostics(malID)) == 0 {
		t.Fatal("malformed FileDiagnostics empty")
	}

	opts := fixtureOptions(t, files)
	opts.SkipBundledSignatures = true
	set2, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace/game-a", opts)
	if err != nil {
		t.Fatal(err)
	}
	snap := set2.Snapshots()[0]
	view, err := rbssigs.Load("dragonruby-7.25")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	candidate := ""
	joins := view.Joins()
	for _, owner := range joins.Owners {
		id := owner.Name
		if owner.Availability != "available" || id == "" {
			continue
		}
		if _, _, ok := reg.ResolveAlias(id); ok {
			continue
		}
		if _, ok := reg.Entity(id); ok {
			continue
		}
		if _, ok := reg.RBSCoreAvailability(id); ok {
			continue
		}
		if _, ok := reg.AbsenceJoin(id); ok {
			continue
		}
		candidate = id
		break
	}
	for _, row := range joins.Rows {
		if candidate != "" {
			break
		}
		id := row.TargetID
		if row.Availability != "available" || id == "" {
			if row.SourceID != "" && row.Availability == "available" {
				id = row.SourceID
			} else {
				continue
			}
		}
		if _, _, ok := reg.ResolveAlias(id); ok {
			continue
		}
		if _, ok := reg.Entity(id); ok {
			continue
		}
		if _, ok := reg.RBSCoreAvailability(id); ok {
			continue
		}
		if _, ok := reg.AbsenceJoin(id); ok {
			continue
		}
		candidate = id
		break
	}
	if candidate == "" {
		t.Skip("no signature-pack-only available join candidate found")
	}
	fb := snap.FallbackEntity(candidate)
	if !fb.Found || !fb.Eligible || fb.Status != "available" {
		t.Fatalf("SkipBundledSignatures FallbackEntity(%q) = %+v (RBSJoin=%+v)", candidate, fb, snap.RBSJoin(candidate))
	}
}

func TestInlineRBSLimitParseStatus(t *testing.T) {
	var b strings.Builder
	b.WriteString("class Many\n")
	for i := 0; i < 10; i++ {
		b.WriteString("  # @rbs (\n  def x")
		b.WriteString(string(rune('a' + i)))
		b.WriteString("; end\n")
	}
	b.WriteString("end\n")
	fs, err := BuildFileSyntax(context.Background(), workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: "/ws/game"}, Path: "app/many.rb"}, []byte(b.String()), Options{MaxDiagnostics: 1})
	if err != nil {
		t.Fatal(err)
	}
	if fs.File.ParseStatus != "limit-exceeded" || !fs.Partial {
		t.Fatalf("inline limit syntax summary = status=%q partial=%v limits=%+v", fs.File.ParseStatus, fs.Partial, fs.Limits)
	}
	found := false
	for _, l := range fs.Limits {
		if l.Kind == "parse-limit" && l.Phase == "inline-rbs" {
			found = true
		}
	}
	if !found {
		t.Fatalf("inline limit missing typed limit: %+v", fs.Limits)
	}
}

func TestOwnerOfSimpleNameFieldHelpers(t *testing.T) {
	cases := []struct {
		id, owner, simple string
	}{
		{"ExternalBase@ivar", "ExternalBase", "@ivar"},
		{"ExternalBase@@count", "ExternalBase", "@@count"},
		{"ExternalBase.@kind", "ExternalBase", "@kind"},
		{"Foo::Bar@ivar", "Foo::Bar", "@ivar"},
		{"render-target:scene", "", "scene"},
	}
	for _, tc := range cases {
		if got := OwnerOf(tc.id); got != tc.owner {
			t.Errorf("OwnerOf(%q) = %q want %q", tc.id, got, tc.owner)
		}
		if got := SimpleName(tc.id); got != tc.simple {
			t.Errorf("SimpleName(%q) = %q want %q", tc.id, got, tc.simple)
		}
	}
}
