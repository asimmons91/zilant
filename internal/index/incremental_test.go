package index

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"

	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/workspace"
)

func fixtureWorkspaceAndLoadGraph(t *testing.T, fsys workspace.FileSystem, opts Options) (workspace.Snapshot, *loadgraph.Snapshot) {
	t.Helper()
	reg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	layout := workspace.LayoutFromRegistry(reg)
	ws, err := workspace.BuildSnapshot(fsys, fixturePrefix+"/workspace", workspace.DiscoveryOptions{Layout: &layout})
	if err != nil {
		t.Fatal(err)
	}
	lg, err := loadgraph.Build(context.Background(), fsys, ws, loadgraph.Options{
		Registry: reg, Engine: opts.Engine, Layout: &layout,
		ExplicitTests: opts.LoadGraphOptions.ExplicitTests,
	})
	if err != nil {
		t.Fatal(err)
	}
	return ws, lg
}

func assertSetEquivalentFresh(t *testing.T, ctx context.Context, fsys workspace.FileSystem, ws workspace.Snapshot, lg *loadgraph.Snapshot, opts Options, got *IndexSet) {
	t.Helper()
	fresh, err := Build(ctx, fsys, ws, lg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got.SnapshotCount() != fresh.SnapshotCount() {
		t.Fatalf("snapshot count = %d want %d", got.SnapshotCount(), fresh.SnapshotCount())
	}
	for i, snap := range got.Snapshots() {
		fs := fresh.Snapshots()[i]
		if snap.Root() != fs.Root() || snap.Revision() != fs.Revision() || snap.Fingerprint() != fs.Fingerprint() {
			t.Fatalf("snapshot %s mismatch: rev %s vs %s", snap.Root(), snap.Revision(), fs.Revision())
		}
		if !reflect.DeepEqual(snap.Coverage(), fs.Coverage()) {
			t.Fatalf("snapshot %s coverage mismatch", snap.Root())
		}
		if !reflect.DeepEqual(snap.Metadata().Partial, fs.Metadata().Partial) {
			t.Fatalf("snapshot %s partial mismatch", snap.Root())
		}
	}
}

func TestManagerIncrementalFixtureEventsEquivalenceAndReopenings(t *testing.T) {
	ctx := context.Background()
	files := loadFixtureTree(t)
	fsys := fixtureFS(files)
	opts := fixtureOptions(t, files)
	ws, lg := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, lg)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Generation() != 1 || initial.SnapshotCount() != 3 {
		t.Fatalf("initial set = gen %d count %d", initial.Generation(), initial.SnapshotCount())
	}
	oldGA, _ := initial.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	oldMeta := oldGA.Meta()

	// Delete helper.rb: root stays indexed from app/main.rb; reopened Reopened
	// keeps main/RBS declarations while helper-only symbols disappear.
	goldenRemoveMapFile(fsys, fixturePrefix+"/workspace/game-a/app/helper.rb")
	ws1, lg1 := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	events := []workspace.Event{{Kind: workspace.EventFileDeleted, Path: fixturePrefix + "/workspace/game-a/app/helper.rb", Scope: string(workspace.ScopeGameRoot)}}
	set1, rebuilt, err := mgr.Update(ctx, fsys, ws1, lg1, events)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{fixturePrefix + "/workspace/game-a"}) {
		t.Fatalf("rebuilt after delete = %v", rebuilt)
	}
	if set1.Generation() != 2 {
		t.Fatalf("generation = %d", set1.Generation())
	}
	if !errors.Is(mgr.EnsureCurrent(oldMeta.Revision, oldMeta.Generation), ErrStaleResult) {
		t.Fatal("old result not rejected as stale")
	}
	if err := mgr.EnsureCurrent(set1.Revision(), set1.Generation()); err != nil {
		t.Fatalf("new set rejected: %v", err)
	}
	ga1, _ := set1.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if ga1.FileByPath("app/helper.rb").Found {
		t.Fatal("deleted file summary still present")
	}
	reopened := ga1.Entity("Reopened")
	if !reopened.HasSymbol || len(reopened.Declarations) != 2 {
		t.Fatalf("reopened after delete = %+v", reopened)
	}
	paths := map[string]bool{}
	for _, d := range reopened.Declarations {
		paths[d.Location.Path] = true
	}
	if len(paths) != 2 || !paths["app/main.rb"] || !paths["sig/game.rbs"] {
		t.Fatalf("surviving reopen locations = %v", paths)
	}
	if ga1.Entity("Reopened#second").HasSymbol {
		t.Fatal("deleted file declaration survived")
	}
	if ga1.Entity("DynamicCases").HasSymbol || ga1.Entity("Game::Runner#hidden").HasSymbol {
		t.Fatal("deleted helper symbols survived")
	}
	if !ga1.Entity("Game::Runner#run").HasSymbol {
		t.Fatal("surviving reopened Runner method lost")
	}
	// References from deleted file are removed; remaining resolved references intact.
	for _, ref := range ga1.references {
		if ref.Location.Path == "app/helper.rb" {
			t.Fatalf("stale reference from deleted file: %+v", ref)
		}
	}
	if refs := ga1.References("DR.read_file"); refs.Total != 1 {
		t.Fatalf("DR refs after delete = %d want 1", refs.Total)
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws1, lg1, opts, set1)

	// Rename lib/unreached.rb -> lib/renamed.rb.
	goldenRemoveMapFile(fsys, fixturePrefix+"/workspace/game-a/lib/unreached.rb")
	fsys.AddFile(fixturePrefix+"/workspace/game-a/lib/renamed.rb", "class RenamedFile\n  def renamed; :ok; end\nend\n")
	ws2, lg2 := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	set2, rebuilt, err := mgr.Update(ctx, fsys, ws2, lg2, []workspace.Event{{
		Kind:    workspace.EventFileRenamed,
		Path:    fixturePrefix + "/workspace/game-a/lib/renamed.rb",
		OldPath: fixturePrefix + "/workspace/game-a/lib/unreached.rb",
		Scope:   string(workspace.ScopeGameRoot),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{fixturePrefix + "/workspace/game-a"}) {
		t.Fatalf("rename rebuilt = %v", rebuilt)
	}
	ga2, _ := set2.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if ga2.Entity("Unreached").HasSymbol || !ga2.Entity("RenamedFile#renamed").HasSymbol {
		t.Fatal("rename did not move identity/file locations")
	}
	if loc := ga2.Entity("RenamedFile#renamed").Symbol.Declarations[0].Location; loc.Path != "lib/renamed.rb" {
		t.Fatalf("renamed location = %+v", loc)
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws2, lg2, opts, set2)

	// Create file + event.
	fsys.AddFile(fixturePrefix+"/workspace/game-a/app/created.rb", "class CreatedFile\n  def value; 1; end\nend\n")
	ws3, lg3 := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	set3, _, err := mgr.Update(ctx, fsys, ws3, lg3, []workspace.Event{{Kind: workspace.EventFileCreated, Path: fixturePrefix + "/workspace/game-a/app/created.rb"}})
	if err != nil {
		t.Fatal(err)
	}
	ga3, _ := set3.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if !ga3.Entity("CreatedFile#value").HasSymbol {
		t.Fatal("created file symbol missing")
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws3, lg3, opts, set3)

	// Config event affecting game-a only reuses game-b/nested snapshots.
	beforeGB, _ := set3.SnapshotForRoot(fixturePrefix + "/workspace/game-b")
	set4, rebuilt, err := mgr.Update(ctx, fsys, ws3, lg3, []workspace.Event{{Kind: workspace.EventConfigChanged, Path: fixturePrefix + "/workspace/game-a/zilant.toml"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{fixturePrefix + "/workspace/game-a"}) {
		t.Fatalf("config rebuilt = %v", rebuilt)
	}
	afterGB, _ := set4.SnapshotForRoot(fixturePrefix + "/workspace/game-b")
	if beforeGB.Revision() != afterGB.Revision() {
		t.Fatalf("game-b revision changed on isolated config update: %s -> %s", beforeGB.Revision(), afterGB.Revision())
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws3, lg3, opts, set4)

	// Canceled update returns promptly without swapping current snapshot.
	prev := mgr.Current()
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := mgr.Update(cctx, fsys, ws3, lg3, []workspace.Event{{Kind: workspace.EventFileModified, Path: fixturePrefix + "/workspace/game-a/app/created.rb"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled update err = %v", err)
	}
	if mgr.Current() != prev {
		t.Fatal("canceled update swapped current snapshot")
	}
	// Canceled syntax update also leaves current snapshot intact.
	if _, err := mgr.UpdateFileSyntax(cctx, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/created.rb"}, []byte("class Nope\nend\n")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled syntax update err = %v", err)
	}
	if mgr.Current() != prev {
		t.Fatal("canceled syntax update swapped current snapshot")
	}
}

func TestManagerImmediateSyntaxUpdateAndRecovery(t *testing.T) {
	ctx := context.Background()
	files := loadFixtureTree(t)
	fsys := fixtureFS(files)
	opts := fixtureOptions(t, files)
	ws, lg := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, lg)
	if err != nil {
		t.Fatal(err)
	}
	fileID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/helper.rb"}
	updated := []byte("class Immediate\n  def quick\n    Helper.new\n  end\nend\nclass ImmediateRef\n  def call; DR.read_file('x'); end\nend\n")
	syntaxSet, err := mgr.UpdateFileSyntax(ctx, fileID, updated)
	if err != nil {
		t.Fatal(err)
	}
	if syntaxSet.Generation() != initial.Generation()+1 {
		t.Fatalf("syntax generation = %d", syntaxSet.Generation())
	}
	oldSnap, _ := initial.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if !syntaxSet.Snapshots()[0].IsStale(initial.Revision(), initial.Generation()) {
		t.Fatal("old set snapshot not stale")
	}
	if oldSnap.EnsureCurrent(oldSnap.Revision(), oldSnap.Generation()) != nil {
		t.Fatal("old immutable snapshot lost self-consistency")
	}
	ga, _ := syntaxSet.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if !ga.Partial() || ga.ContextStatus() != ContextFullProject {
		t.Fatalf("syntax snapshot partial/context = %v/%s", ga.Partial(), ga.ContextStatus())
	}
	if !ga.Entity("Immediate").HasSymbol || !ga.Entity("Immediate#quick").HasSymbol || !ga.Entity("ImmediateRef#call").HasSymbol {
		t.Fatal("immediate syntax symbols missing")
	}
	if ga.Entity("DynamicCases").HasSymbol {
		t.Fatal("replaced file symbols survived syntax update")
	}
	if !ga.Entity("Reopened#first").HasSymbol || !ga.Entity("Game::Runner#run").HasSymbol {
		t.Fatal("other files' declarations lost in syntax update")
	}
	fs := ga.FileByPath("app/helper.rb")
	if !fs.Found || fs.File.Status != FileSyntaxOnly {
		t.Fatalf("syntax-only file status = %+v", fs)
	}
	// References from changed file re-resolved against merged symbols/fallback.
	refs := ga.ReferencesForFile(fileID)
	found := false
	for _, r := range refs {
		if r.Name == "read_file" && r.Receiver == "DR" && r.Status == RefResolved && r.TargetID == "DR.read_file" {
			found = true
		}
	}
	if !found {
		t.Fatalf("syntax update references not resolved/fallback: %+v", refs)
	}
	// Persist and run full Update; pending root rebuild restores indexed status and fresh equivalence.
	fsys.SetFile(fixturePrefix+"/workspace/game-a/app/helper.rb", string(updated))
	ws2, lg2 := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	set2, rebuilt, err := mgr.Update(ctx, fsys, ws2, lg2, []workspace.Event{{Kind: workspace.EventFileModified, Path: fixturePrefix + "/workspace/game-a/app/helper.rb", Scope: string(workspace.ScopeGameRoot)}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{fixturePrefix + "/workspace/game-a"}) {
		t.Fatalf("post-syntax rebuilt = %v", rebuilt)
	}
	ga2, _ := set2.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if fs := ga2.FileByPath("app/helper.rb"); !fs.Found || fs.File.Status != FileIndexed {
		t.Fatalf("post-syntax file status = %+v", fs)
	}
	if !ga2.Entity("Immediate#quick").HasSymbol || ga2.Entity("DynamicCases").HasSymbol {
		t.Fatal("full update after syntax update lost/kept wrong symbols")
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws2, lg2, opts, set2)
	// Explicit Refresh builds fresh from current snapshots and matches full Build.
	refreshed, err := mgr.Refresh(ctx, fsys, ws2, lg2)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Generation() != set2.Generation()+1 {
		t.Fatalf("refresh generation = %d", refreshed.Generation())
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws2, lg2, opts, refreshed)
	// Recover a malformed file when fixed by a later update.
	fsys.SetFile(fixturePrefix+"/workspace/game-a/app/malformed.rb", "class FixedNow\n  def ok; 1; end\nend\n")
	ws3, lg3 := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	set3, _, err := mgr.Update(ctx, fsys, ws3, lg3, []workspace.Event{{Kind: workspace.EventFileModified, Path: fixturePrefix + "/workspace/game-a/app/malformed.rb"}})
	if err != nil {
		t.Fatal(err)
	}
	ga3, _ := set3.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if ga3.FileByPath("app/malformed.rb").File.Status != FileIndexed || !ga3.Entity("FixedNow").HasSymbol {
		t.Fatal("malformed file did not recover to indexed")
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws3, lg3, opts, set3)
}

func TestManagerBuildsLoadGraphWhenNilAndSupportsSetOptions(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/inc")
	fsys.AddDir("/inc/ws")
	fsys.AddDir("/inc/ws/game-a")
	fsys.AddFile("/inc/ws/game-a/app/main.rb", "class RootA\n  def run; 1; end\nend\n")
	opts := Options{Engine: fixtureEngine()}
	ws, err := workspace.BuildSnapshot(fsys, "/inc/ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(opts)
	set, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	if set.SnapshotCount() != 1 {
		t.Fatalf("snapshots = %d", set.SnapshotCount())
	}
	snap := set.Snapshots()[0]
	if snap.Tier() != "indie" || !snap.ExactProfile() {
		t.Fatalf("profile metadata = %+v", snap.Metadata())
	}
	// SetOptions changes profile context and marks roots for rebuild.
	changed := fixtureEngine()
	changed.Confidence = "fallback"
	changed.MatchKind = "floor"
	changed.Tier = "standard"
	changed.TierSource = "config"
	mgr.SetOptions(Options{Engine: changed})
	set2, rebuilt, err := mgr.Update(ctx, fsys, ws, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{"/inc/ws/game-a"}) {
		t.Fatalf("SetOptions rebuilt = %v", rebuilt)
	}
	md := set2.Snapshots()[0].Metadata()
	if md.ProfileConfidence != "fallback" || md.ExactProfile || md.Tier != "standard" {
		t.Fatalf("profile changed metadata = %+v", md)
	}
	if set2.Generation() != 2 {
		t.Fatalf("generation = %d", set2.Generation())
	}
	// Update with lg=nil also works for subsequent event.
	fsys.SetFile("/inc/ws/game-a/app/extra.rb", "class Extra; end\n")
	ws2, err := workspace.BuildSnapshot(fsys, "/inc/ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	set3, _, err := mgr.Update(ctx, fsys, ws2, nil, []workspace.Event{{Kind: workspace.EventFileCreated, Path: "/inc/ws/game-a/app/extra.rb"}})
	if err != nil {
		t.Fatal(err)
	}
	ga, _ := set3.SnapshotForRoot("/inc/ws/game-a")
	if !ga.Entity("Extra").HasSymbol {
		t.Fatal("update with nil lg failed to index new file")
	}
}

func TestManagerAtomicConcurrentReadersAndWriters(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/race")
	fsys.AddDir("/race/ws")
	fsys.AddDir("/race/ws/game-a")
	fsys.AddFile("/race/ws/game-a/app/main.rb", "class RaceRoot\n  def run; 0; end\nend\n")
	ws, err := workspace.BuildSnapshot(fsys, "/race/ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Engine: fixtureEngine(), SkipBundledSignatures: true}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for i := 0; i < 8; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			var lastRev string
			for {
				select {
				case <-stop:
					return
				default:
				}
				set := mgr.Current()
				if set == nil {
					continue
				}
				_ = set.Revision()
				for _, snap := range set.Snapshots() {
					_ = snap.Coverage()
					_ = snap.Files()
					_ = snap.Entity("RaceRoot")
					_ = snap.References("RaceRoot#run")
					_ = snap.Metadata()
					_ = snap.Capabilities()
				}
				if lastRev != "" && set.Revision() < lastRev {
					// revision monotonicity is not required lexicographically; just
					// ensure each observed pointer is complete/queryable.
				}
				lastRev = set.Revision()
			}
		}()
	}
	prev := mgr.Current()
	for i := 0; i < 15; i++ {
		fsys.SetFile("/race/ws/game-a/app/helper.rb", fmt.Sprintf("class Helper%d\n  def work; %d; end\nend\n", i, i))
		wsNext, err := workspace.BuildSnapshot(fsys, "/race/ws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		next, rebuilt, err := mgr.Update(ctx, fsys, wsNext, nil, []workspace.Event{{Kind: workspace.EventFileModified, Path: "/race/ws/game-a/app/helper.rb"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(rebuilt) != 1 || rebuilt[0] != "/race/ws/game-a" {
			t.Fatalf("rebuilt = %v", rebuilt)
		}
		if next.Generation() != prev.Generation()+1 {
			t.Fatalf("generation %d -> %d", prev.Generation(), next.Generation())
		}
		ga, _ := next.SnapshotForRoot("/race/ws/game-a")
		if !ga.Entity(fmt.Sprintf("Helper%d", i)).HasSymbol {
			t.Fatalf("missing new helper symbol %d", i)
		}
		if i > 0 && ga.Entity(fmt.Sprintf("Helper%d", i-1)).HasSymbol {
			t.Fatalf("stale helper symbol %d", i-1)
		}
		prev = next
	}
	close(stop)
	done := make(chan struct{})
	go func() {
		readers.Wait()
		close(done)
	}()
	<-done
	// Verify the previous immutable pointer remained queryable/coherent after swap.
	if prev.Generation() == 0 || len(prev.Snapshots()) != 1 {
		t.Fatal("final snapshot incoherent")
	}
}

func TestManagerEventPathEdgeCasesAndIsolation(t *testing.T) {
	ctx := context.Background()
	files := loadFixtureTree(t)
	fsys := fixtureFS(files)
	opts := fixtureOptions(t, files)
	ws, lg := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	mgr := NewManager(opts)
	set, err := mgr.Build(ctx, fsys, ws, lg)
	if err != nil {
		t.Fatal(err)
	}
	// Unknown/unmapped event path conservatively rebuilds all roots.
	set2, rebuilt, err := mgr.Update(ctx, fsys, ws, lg, []workspace.Event{{Kind: workspace.EventFileModified, Path: "/outside/path.rb"}})
	if err != nil {
		t.Fatal(err)
	}
	var wantRoots []string
	for _, snap := range set.Snapshots() {
		wantRoots = append(wantRoots, snap.Root())
	}
	sort.Strings(wantRoots)
	sort.Strings(rebuilt)
	if !reflect.DeepEqual(rebuilt, wantRoots) {
		t.Fatalf("unmapped event rebuilt = %v want %v", rebuilt, wantRoots)
	}
	// Workspace-changed event rebuilds all roots.
	set3, rebuilt, err := mgr.Update(ctx, fsys, ws, lg, []workspace.Event{{Kind: workspace.EventWorkspaceChanged, Path: fixturePrefix + "/workspace"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rebuilt) != len(wantRoots) {
		t.Fatalf("workspace event rebuilt = %v", rebuilt)
	}
	assertSetEquivalentFresh(t, ctx, fsys, ws, lg, opts, set3)
	// Nested/multi-root isolation remains intact across repeated updates.
	ga, _ := set3.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	gb, _ := set3.SnapshotForRoot(fixturePrefix + "/workspace/game-b")
	gn, _ := set3.SnapshotForRoot(fixturePrefix + "/workspace/game-a/nested")
	if ga.Entity("SharedName").HasSymbol || gb.Entity("NestedGame").HasSymbol || gn.Entity("SharedName").HasSymbol {
		t.Fatal("cross-root leakage after updates")
	}
	if !gb.Entity("SharedName").HasSymbol || !gn.Entity("NestedGame").HasSymbol {
		t.Fatal("root-local symbol missing after updates")
	}
	_ = set2
}
