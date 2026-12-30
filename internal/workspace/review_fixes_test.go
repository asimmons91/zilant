package workspace

import (
	"runtime"
	"sync"
	"testing"
)

func TestGitignoreParentExclusionTrailingDoubleStarAndAncestorRules(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/ws/.gitignore", "mygame/ignored/\n")
	fsys.AddFile("/ws/mygame/app/main.rb", "")
	fsys.AddFile("/ws/mygame/foo/keep.rb", "")
	fsys.AddFile("/ws/mygame/foo/other.rb", "")
	fsys.AddFile("/ws/mygame/abc/keep.rb", "")
	fsys.AddFile("/ws/mygame/ignored/foo.rb", "")
	fsys.AddFile("/ws/mygame/.gitignore", "foo/\n!foo/keep.rb\nabc/**\n!abc/keep.rb\n")

	recs, skipped, err := Discover(fsys, "/ws/mygame", DiscoveryOptions{
		PatternRoot:     "/ws/mygame",
		IgnoreRoot:      "/ws",
		IncludePatterns: []string{"foo/other.rb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range recs {
		got[r.RawPath] = true
	}
	for _, want := range []string{"app/main.rb", "foo/other.rb", "abc/keep.rb"} {
		if !got[want] {
			t.Errorf("missing expected %q in %v", want, got)
		}
	}
	for _, notWant := range []string{"foo/keep.rb", "ignored/foo.rb"} {
		if got[notWant] {
			t.Errorf("unexpectedly discovered %q", notWant)
		}
	}
	reasons := map[string]string{}
	for _, s := range skipped {
		reasons[s.Path] = s.Reason
	}
	if reasons["foo/keep.rb"] != "gitignore" || reasons["ignored"] != "gitignore" {
		t.Fatalf("skips = %+v", skipped)
	}
}

func TestFindGameRootSDKDescendantsDoNotInheritMygame(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/sdk/VERSION.txt", "date: x\ngit: y\n")
	fsys.AddFile("/sdk/.dragonruby/state", "")
	fsys.AddFile("/sdk/docs/version.txt", "7.25\n")
	fsys.AddFile("/sdk/docs/oss/dragon/core.rb", "")
	fsys.AddFile("/sdk/mygame/app/main.rb", "")

	for _, start := range []string{"/sdk/docs", "/sdk/docs/oss", "/sdk/docs/oss/dragon/core.rb"} {
		if gr, err := FindGameRoot(fsys, start); err != nil || gr != nil {
			t.Errorf("FindGameRoot(%q) = %+v, %v; want nil", start, gr, err)
		}
	}
	gr, err := FindGameRoot(fsys, "/sdk")
	if err != nil || gr == nil || gr.Root != "/sdk/mygame" || gr.SDKRoot != "/sdk" {
		t.Fatalf("FindGameRoot(/sdk) = %+v, %v", gr, err)
	}
	gr, err = FindGameRoot(fsys, "/sdk/mygame/app/main.rb")
	if err != nil || gr == nil || gr.Root != "/sdk/mygame" || gr.SDKRoot != "/sdk" {
		t.Fatalf("FindGameRoot(mygame) = %+v, %v", gr, err)
	}
}

func TestImplicitMarkerSymlinkOutsideScopeRejected(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/outside/main.rb", "puts 1\n")
	fsys.AddSymlink("/ws/app/main.rb", "/outside/main.rb")
	if gr, err := FindGameRoot(fsys, "/ws"); err != nil || gr != nil {
		t.Fatalf("out-of-scope marker symlink accepted: %+v %v", gr, err)
	}
	fsys2 := NewMapFS()
	fsys2.AddFile("/ws/real.rb", "puts 1\n")
	fsys2.AddSymlink("/ws/app/main.rb", "/ws/real.rb")
	if gr, err := FindGameRoot(fsys2, "/ws"); err != nil || gr == nil || gr.Root != "/ws" {
		t.Fatalf("in-scope marker symlink rejected: %+v %v", gr, err)
	}
}

func TestResolveOperandPathForWindowsRootedWithoutDrive(t *testing.T) {
	if got := ResolveOperandPathFor("C:/repo", "/foo/bar.rb", "windows"); got != "C:/foo/bar.rb" {
		t.Fatalf("windows /foo = %q", got)
	}
	if got := ResolveOperandPathFor("C:/repo", `\foo\bar.rb`, "windows"); got != "C:/foo/bar.rb" {
		t.Fatalf("windows \\foo = %q", got)
	}
	if got := ResolveOperandPathFor("C:/repo", `\\server\share\x`, "windows"); got != "//server/share/x" {
		t.Fatalf("windows UNC = %q", got)
	}
	if got := ResolveOperandPathFor("C:/repo", "app/main.rb", "windows"); got != "C:/repo/app/main.rb" {
		t.Fatalf("windows relative = %q", got)
	}
	if got := ResolveOperandPathFor("/repo", "/foo/bar.rb", "linux"); got != "/foo/bar.rb" {
		t.Fatalf("linux rooted = %q", got)
	}
	rec, err := ResolveStdinVirtualPathForPlatform("C:/repo", "/workspace/app/main.rb", "windows")
	if err != nil || rec.AbsPath != "C:/workspace/app/main.rb" {
		t.Fatalf("windows stdin virtual = %+v, %v", rec, err)
	}
}

func TestWorkspaceManagerConcurrentRefreshAndRootUpdates(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/ws/game/app/main.rb", "")
	mgr := NewWorkspaceManager(fsys, []string{"/ws"}, DiscoveryOptions{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _, _ = mgr.Refresh()
				mgr.NoteWatchPaths([]string{"/ws/game/app/main.rb"})
				_ = mgr.PendingCount()
				_ = mgr.Snapshot()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		fsys.AddFile("/ws/game2/app/main.rb", "")
		for j := 0; j < 10; j++ {
			_, _, _ = mgr.SetWorkspaceRoots([]string{"/ws"})
			_, _, _ = mgr.SetWorkspaceRoots([]string{"/ws", "/ws/game2"})
		}
	}()
	wg.Wait()
	if snap := mgr.Snapshot(); snap.Revision == "" || snap.WorkspaceRoot == "" {
		t.Fatalf("snapshot after concurrent updates = %+v", snap)
	}
}

func TestDiscoverSkipsSymlinkedGitignoreOutsideScope(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/outside/ignore", "app/main.rb\n")
	fsys.AddFile("/ws/app/main.rb", "")
	fsys.AddSymlink("/ws/.gitignore", "/outside/ignore")
	recs, _, err := Discover(fsys, "/ws", DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range recs {
		if r.RawPath == "app/main.rb" {
			found = true
		}
	}
	if !found {
		t.Fatalf("out-of-scope .gitignore symlink was followed: %+v", recs)
	}
}

func TestUNCJoinsPreserveSharePrefixAndRejectSymlinkDirs(t *testing.T) {
	if got := ResolveOperandPathFor("//server/share/ws", "app/main.rb", "windows"); got != "//server/share/ws/app/main.rb" {
		t.Fatalf("UNC relative join = %q", got)
	}
	if got := joinCanonicalPath("//server/share/ws", "app"); got != "//server/share/ws/app" {
		t.Fatalf("UNC canonical join = %q", got)
	}
	if got := parentCanonical("//server/share/ws/app"); got != "//server/share/ws" {
		t.Fatalf("UNC parent = %q", got)
	}
	if got := parentCanonical("//server/share"); got != "//server/share" {
		t.Fatalf("UNC share parent = %q", got)
	}
	fsys := NewMapFS()
	fsys.AddFile("//server/share/ws/app/main.rb", "")
	fsys.AddFile("//server/share/ws/ignored/foo.rb", "")
	fsys.AddFile("//server/share/ws/.gitignore", "ignored/\n")
	fsys.AddFile("//server/share/outside/leak.rb", "")
	fsys.AddSymlink("//server/share/ws/linkdir", "//server/share/outside")
	fsys.AddSymlink("//server/share/ws/app/rel-link.rb", "main.rb")
	recs, skipped, err := Discover(fsys, "//server/share/ws", DiscoveryOptions{StartPrefix: "app"})
	if err != nil || len(recs) != 1 || recs[0].RawPath != "app/main.rb" {
		t.Fatalf("UNC Discover StartPrefix = %+v %+v %v", recs, skipped, err)
	}
	dupSkipped := false
	for _, s := range skipped {
		if s.Path == "app/rel-link.rb" && s.Reason == "symlink-duplicate" {
			dupSkipped = true
		}
	}
	if !dupSkipped {
		t.Fatalf("UNC relative symlink duplicate not recorded: %+v", skipped)
	}
	recs, skipped, err = Discover(fsys, "//server/share/ws", DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.RawPath == "ignored/foo.rb" || r.RawPath == "app/rel-link.rb" {
			t.Fatalf("UNC discover included excluded/duplicate %q: %+v", r.RawPath, recs)
		}
	}
	if link, ok := SymlinkDirectoryInPath(fsys, "//server/share/ws/linkdir", []string{"//server/share/ws"}, "//server/share/ws"); !ok || link != "//server/share/ws/linkdir" {
		t.Fatalf("UNC symlink dir check = %q %v", link, ok)
	}
	if link, ok := SymlinkDirectoryInPath(fsys, "//server/share/ws/app", []string{"//server/share/ws"}, "//server/share/ws"); ok {
		t.Fatalf("UNC clean path flagged: %q", link)
	}
	rec, err := ResolveStdinVirtualPathForPlatform("C:/repo", `\\server\share\app\main.rb`, "windows")
	if err != nil || rec.ID.Scope.Root != "//server/share/app" {
		t.Fatalf("UNC stdin virtual scope = %+v err=%v", rec, err)
	}
}

func TestPathComparisonKeyCaseInsensitiveHosts(t *testing.T) {
	a := "/Users/me/Proj/app/REAL.rb"
	b := "/Users/me/proj/app/real.rb"
	if pathComparisonKeyFor(a, true) != pathComparisonKeyFor(b, true) {
		t.Fatal("case-insensitive comparison keys should fold case")
	}
	if pathComparisonKeyFor(a, false) == pathComparisonKeyFor(b, false) {
		t.Fatal("exact-case comparison keys must stay exact-case")
	}
	if fsIsCaseInsensitive(NewMapFS()) {
		t.Fatal("MapFS must remain case-sensitive on every host")
	}
	if fsIsCaseInsensitive(OSFS{}) != (runtime.GOOS == "windows" || runtime.GOOS == "darwin") {
		t.Fatal("OSFS case-sensitivity capability mismatch")
	}
}
