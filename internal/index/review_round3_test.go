package index

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/workspace"
)

func TestOSFSEmptySourceFiles(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "game")
	if err := os.MkdirAll(filepath.Join(game, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(game, "sig"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(game, "app", "main.rb"), []byte("class Main; end\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(game, "app", "empty.rb"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(game, "sig", "empty.rbs"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	set, err := BuildWorkspace(context.Background(), workspace.OSFS{}, root, Options{Engine: fixtureEngine(), SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	for _, path := range []string{"app/empty.rb", "sig/empty.rbs"} {
		fs := snap.FileByPath(path)
		if !fs.Found || fs.File.Status != FileIndexed || fs.File.ParseStatus != "parsed" {
			t.Fatalf("empty file %s summary = %+v", path, fs.File)
		}
	}
	if !snap.Entity("Main").HasSymbol || snap.Partial() {
		t.Fatalf("OSFS empty-file build state: symbol=%v partial=%v limits=%+v", snap.Entity("Main").HasSymbol, snap.Partial(), snap.Limits())
	}
}

func TestUpdateFileSyntaxPreservesF18RoleRawPathAndRequires(t *testing.T) {
	ctx := context.Background()
	files := loadFixtureTree(t)
	fsys := fixtureFS(files)
	opts := fixtureOptions(t, files)
	opts.SkipBundledSignatures = true
	ws, lg := fixtureWorkspaceAndLoadGraph(t, fsys, opts)
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, lg)
	if err != nil {
		t.Fatal(err)
	}
	root := fixturePrefix + "/workspace/game-a"
	initialGA, _ := initial.SnapshotForRoot(root)

	// Explicit-test contextual role must survive a syntax update.
	testID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: root}, Path: "tests/foo_tests.rb"}
	beforeTest := initialGA.FileSummary(testID)
	if beforeTest.File.Role != workspace.RoleExplicitTest {
		t.Fatalf("fixture explicit-test role = %s", beforeTest.File.Role)
	}
	testContent := files["workspace/game-a/tests/foo_tests.rb"]
	set, err := mgr.UpdateFileSyntax(ctx, testID, testContent)
	if err != nil {
		t.Fatal(err)
	}
	ga, _ := set.SnapshotForRoot(root)
	afterTest := ga.FileSummary(testID)
	if afterTest.File.Role != workspace.RoleExplicitTest || afterTest.File.RawPath != beforeTest.File.RawPath {
		t.Fatalf("syntax update overwrote F18 role/rawpath: before=%+v after=%+v", beforeTest.File, afterTest.File)
	}
	if len(ga.FilesByRole(workspace.RoleExplicitTest)) != 1 || !reflect.DeepEqual(afterTest.File.ExplicitTestRoots, beforeTest.File.ExplicitTestRoots) {
		t.Fatal("explicit-test role/roots lost after syntax update")
	}

	// F18 require references must survive syntax updates for an existing file.
	mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: root}, Path: "app/main.rb"}
	requireKeys := func(snap *IndexSnapshot) []string {
		var out []string
		for _, r := range snap.ReferencesForFile(mainID) {
			if r.Kind != ReferenceRequire {
				continue
			}
			out = append(out, r.ID+"|"+r.Name+"|"+string(r.Status)+"|"+r.TargetID)
		}
		return out
	}
	beforeRequires := requireKeys(initialGA)
	if len(beforeRequires) == 0 {
		t.Fatal("fixture main.rb missing require references")
	}
	mainContent := files["workspace/game-a/app/main.rb"]
	set, err = mgr.UpdateFileSyntax(ctx, mainID, mainContent)
	if err != nil {
		t.Fatal(err)
	}
	ga, _ = set.SnapshotForRoot(root)
	afterRequires := requireKeys(ga)
	if !reflect.DeepEqual(afterRequires, beforeRequires) {
		t.Fatalf("syntax update changed require refs:\nbefore=%v\nafter=%v", beforeRequires, afterRequires)
	}
}

func TestRescueElseEnsureClausesIndexed(t *testing.T) {
	src := `class Recoverable
  def tick
    work
  rescue => err
    recover(err)
    outputs[:error] = []
  else
    outputs[:else_ok] = []
  ensure
    outputs[:ensured] = []
  end
end
`
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/resws", "/resws/game", "/resws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/resws/game/app/main.rb", src)
	set, err := BuildWorkspace(context.Background(), fsys, "/resws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	fileID := mustFileID(t, snap, "app/main.rb")
	foundRecover := false
	for _, ref := range snap.ReferencesForFile(fileID) {
		if ref.Name == "recover" {
			foundRecover = true
		}
	}
	if !foundRecover {
		t.Fatalf("rescue method reference missing: %+v", snap.ReferencesForFile(fileID))
	}
	for _, name := range []string{"error", "else_ok", "ensured"} {
		rt := snap.RenderTarget(name)
		if !rt.Found || len(rt.Target.Declarations) == 0 {
			t.Fatalf("clause render target %q missing: %+v", name, rt)
		}
	}
}

func TestUpdateFileSyntaxBundledSignatureMaxFilesBudget(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/bgws", "/bgws/game", "/bgws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/bgws/game/app/main.rb", "class A; end\n")
	ws, err := workspace.BuildSnapshot(fsys, "/bgws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{MaxFiles: 2, Engine: fixtureEngine()}
	mgr := NewManager(opts)
	initial, err := mgr.Build(ctx, fsys, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := initial.SnapshotForRoot("/bgws/game")
	if snap.Coverage().BundledSigFiles != 1 || !snap.Entity("Array").HasSymbol {
		t.Fatalf("initial MaxFiles=2 bundled signatures = %d Array=%v limits=%+v", snap.Coverage().BundledSigFiles, snap.Entity("Array").HasSymbol, snap.Limits())
	}
	helperID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/bgws/game"}, Path: "app/helper.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, helperID, []byte("class B; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ = set.SnapshotForRoot("/bgws/game")
	if snap.Coverage().BundledSigFiles != 0 || snap.Entity("Array").HasSymbol || !snap.Entity("B").HasSymbol {
		t.Fatalf("updated MaxFiles=2 snapshot retained bundled declarations: bundled=%d Array=%v B=%v limits=%+v", snap.Coverage().BundledSigFiles, snap.Entity("Array").HasSymbol, snap.Entity("B").HasSymbol, snap.Limits())
	}
	foundFilesLimit := false
	for _, l := range snap.Limits() {
		if l.Kind == "files" {
			foundFilesLimit = true
		}
	}
	if !foundFilesLimit {
		t.Fatalf("budget trim missing files limit: %+v", snap.Limits())
	}
	// Compare against a fresh build with both source files.
	fsys2 := workspace.NewMapFS()
	for _, d := range []string{"/bgws", "/bgws/game", "/bgws/game/app"} {
		fsys2.AddDir(d)
	}
	fsys2.AddFile("/bgws/game/app/main.rb", "class A; end\n")
	fsys2.AddFile("/bgws/game/app/helper.rb", "class B; end\n")
	fresh, err := BuildWorkspace(ctx, fsys2, "/bgws", opts)
	if err != nil {
		t.Fatal(err)
	}
	freshSnap := fresh.Snapshots()[0]
	if freshSnap.Coverage().BundledSigFiles != 0 || freshSnap.Entity("Array").HasSymbol {
		t.Fatal("fresh MaxFiles=2 build unexpectedly retained bundled signatures")
	}
}

func TestUpdateFileSyntaxClearsStaleLimits(t *testing.T) {
	ctx := context.Background()
	hasLimit := func(snap *IndexSnapshot, kind string) bool {
		for _, l := range snap.Limits() {
			if l.Kind == kind {
				return true
			}
		}
		return false
	}
	t.Run("bytes", func(t *testing.T) {
		mgr, fsys, _ := buildSimpleManager(t, map[string]string{"/limws/game/app/main.rb": "class A; end\n"}, Options{SkipBundledSignatures: true, MaxTotalBytes: 100})
		fileID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app/main.rb"}
		big := bytes.Repeat([]byte("x"), 150)
		set, err := mgr.UpdateFileSyntax(ctx, fileID, big)
		if err != nil {
			t.Fatal(err)
		}
		snap, _ := set.SnapshotForRoot("/limws/game")
		fs := snap.FileByPath("app/main.rb").File
		if fs.Status != FileNotIndexed || fs.ParseStatus != "limit-exceeded" || fs.SourceSHA256 != "" || !hasLimit(snap, "bytes") {
			t.Fatalf("bytes-limited summary = %+v limits=%+v", fs, snap.Limits())
		}
		// Compare summary shape against a fresh build of the same oversize file.
		a := workspace.NewMapFS()
		for _, d := range []string{"/limws", "/limws/game", "/limws/game/app"} {
			a.AddDir(d)
		}
		a.AddFile("/limws/game/app/main.rb", string(big))
		freshSet, err := BuildWorkspace(ctx, a, "/limws", Options{SkipBundledSignatures: true, MaxTotalBytes: 100, Engine: fixtureEngine()})
		if err != nil {
			t.Fatal(err)
		}
		freshFS := freshSet.Snapshots()[0].FileByPath("app/main.rb").File
		if fs.Status != freshFS.Status || fs.ParseStatus != freshFS.ParseStatus || fs.SourceSHA256 != freshFS.SourceSHA256 || fs.SourceBytes != freshFS.SourceBytes || len(fs.Diagnostics) != len(freshFS.Diagnostics) {
			t.Fatalf("merged limited summary differs from fresh: merged=%+v fresh=%+v", fs, freshFS)
		}
		_ = fsys
		clean := []byte("class A\n  def ok; end\nend\n")
		set, err = mgr.UpdateFileSyntax(ctx, fileID, clean)
		if err != nil {
			t.Fatal(err)
		}
		snap, _ = set.SnapshotForRoot("/limws/game")
		if hasLimit(snap, "bytes") || !snap.Entity("A#ok").HasSymbol || snap.FileByPath("app/main.rb").File.Status != FileSyntaxOnly {
			t.Fatalf("stale bytes limit after fix: limits=%+v summary=%+v", snap.Limits(), snap.FileByPath("app/main.rb").File)
		}
	})
	t.Run("parse-limit", func(t *testing.T) {
		deep := strings.Repeat("(", 400) + "1" + strings.Repeat(")", 400)
		mgr, _, _ := buildSimpleManager(t, map[string]string{"/limws/game/app/main.rb": deep}, Options{SkipBundledSignatures: true})
		fileID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app/main.rb"}
		initial := mgr.Current()
		snap, _ := initial.SnapshotForRoot("/limws/game")
		if !hasLimit(snap, "parse-limit") {
			t.Fatalf("deep input did not produce parse-limit: %+v status=%+v", snap.Limits(), snap.FileByPath("app/main.rb").File)
		}
		set, err := mgr.UpdateFileSyntax(ctx, fileID, []byte("class DeepFixed; end\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ = set.SnapshotForRoot("/limws/game")
		if hasLimit(snap, "parse-limit") || !snap.Entity("DeepFixed").HasSymbol {
			t.Fatalf("stale parse-limit after fix: limits=%+v symbol=%v", snap.Limits(), snap.Entity("DeepFixed").HasSymbol)
		}
	})
	t.Run("diagnostics", func(t *testing.T) {
		fsys := workspace.NewMapFS()
		for _, d := range []string{"/limws", "/limws/game", "/limws/game/app"} {
			fsys.AddDir(d)
		}
		fsys.AddFile("/limws/game/app/main.rb", "\xff")
		fsys.AddFile("/limws/game/app/helper.rb", "\xff")
		ws, err := workspace.BuildSnapshot(fsys, "/limws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(Options{SkipBundledSignatures: true, MaxDiagnostics: 1, MaxFiles: 2})
		if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
			t.Fatal(err)
		}
		initial := mgr.Current()
		snap, _ := initial.SnapshotForRoot("/limws/game")
		if !hasLimit(snap, "diagnostics") {
			t.Fatalf("initial diagnostics limit missing: %+v", snap.Limits())
		}
		mainID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/limws/game"}, Path: "app/main.rb"}
		set, err := mgr.UpdateFileSyntax(ctx, mainID, []byte("class A; end\n"))
		if err != nil {
			t.Fatal(err)
		}
		snap, _ = set.SnapshotForRoot("/limws/game")
		if hasLimit(snap, "diagnostics") || !snap.Entity("A").HasSymbol {
			t.Fatalf("stale diagnostics limit after fix: limits=%+v symbol=%v", snap.Limits(), snap.Entity("A").HasSymbol)
		}
	})
}

func TestUpdateFileSyntaxLimitOrderingMatchesFresh(t *testing.T) {
	ctx := context.Background()
	fsys := workspace.NewMapFS()
	for _, d := range []string{"/ordws", "/ordws/game", "/ordws/game/app"} {
		fsys.AddDir(d)
	}
	fsys.AddFile("/ordws/game/app/a.rb", "")
	fsys.AddFile("/ordws/game/app/b.rb", "class A; end\n")
	fsys.AddFile("/ordws/game/app/main.rb", "class Root; end\n")
	ws, err := workspace.BuildSnapshot(fsys, "/ordws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{SkipBundledSignatures: true, MaxDeclarations: 1, MaxFiles: 3}
	mgr := NewManager(opts)
	if _, err := mgr.Build(ctx, fsys, ws, nil); err != nil {
		t.Fatal(err)
	}
	aID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/ordws/game"}, Path: "app/a.rb"}
	set, err := mgr.UpdateFileSyntax(ctx, aID, []byte("class Z; end\n"))
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot("/ordws/game")
	// Fresh build with the same updated inputs: a.rb (Z) before b.rb (A).
	fsys2 := workspace.NewMapFS()
	for _, d := range []string{"/ordws", "/ordws/game", "/ordws/game/app"} {
		fsys2.AddDir(d)
	}
	fsys2.AddFile("/ordws/game/app/a.rb", "class Z; end\n")
	fsys2.AddFile("/ordws/game/app/b.rb", "class A; end\n")
	fsys2.AddFile("/ordws/game/app/main.rb", "class Root; end\n")
	fresh, err := BuildWorkspace(ctx, fsys2, "/ordws", opts)
	if err != nil {
		t.Fatal(err)
	}
	freshSnap := fresh.Snapshots()[0]
	if snap.Entity("Z").HasSymbol != freshSnap.Entity("Z").HasSymbol || snap.Entity("A").HasSymbol != freshSnap.Entity("A").HasSymbol {
		t.Fatalf("limit truncation mismatch: merged Z=%v A=%v fresh Z=%v A=%v", snap.Entity("Z").HasSymbol, snap.Entity("A").HasSymbol, freshSnap.Entity("Z").HasSymbol, freshSnap.Entity("A").HasSymbol)
	}
	if !reflect.DeepEqual(snap.Limits(), freshSnap.Limits()) {
		t.Fatalf("limit statuses differ: merged=%+v fresh=%+v", snap.Limits(), freshSnap.Limits())
	}
}

func TestQueryAPIsRespectMaxQueryResults(t *testing.T) {
	files := loadFixtureTree(t)
	opts := fixtureOptions(t, files)
	opts.SkipBundledSignatures = true
	opts.MaxQueryResults = 1
	set, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace", opts)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if len(snap.Files()) != 1 || len(snap.FilesByRole(workspace.RoleOrdinary)) > 1 || len(snap.FilesByStatus(FileIndexed)) > 1 || len(snap.Diagnostics()) > 1 {
		t.Fatalf("query caps not enforced: files=%d role=%d status=%d diags=%d", len(snap.Files()), len(snap.FilesByRole(workspace.RoleOrdinary)), len(snap.FilesByStatus(FileIndexed)), len(snap.Diagnostics()))
	}
	rt := snap.RenderTarget("scene")
	if !rt.Found || !rt.Truncated || rt.Limit != 1 || len(rt.Target.Declarations) > 1 || len(rt.Target.Occurrences) > 1 || len(rt.Target.Locations) > 1 || rt.TotalLocations <= 1 {
		t.Fatalf("render target query cap = %+v", rt)
	}
	if len(snap.RenderTargetDeclarations("scene")) > 1 || len(snap.RenderTargetOccurrences("scene")) > 1 {
		t.Fatal("render target declaration/occurrence cap not enforced")
	}
}
