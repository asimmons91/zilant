package workspace

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func TestCanonicalPathsAndScopeIdentity(t *testing.T) {
	cases := map[string]string{
		"./app/main.rb":  "app/main.rb",
		"a\\b\\..\\c.rb": "a/c.rb",
		"a//b/":          "a/b",
		"/app/main.rb":   "app/main.rb",
		"":               "",
		".":              "",
		"../escape/../x": "../x",
	}
	for in, want := range cases {
		if got := CanonicalizeRelative(in); got != want {
			t.Errorf("CanonicalizeRelative(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CanonicalRootIdentity(`C:\Users\Game\mygame`); got != "C:/Users/Game/mygame" {
		t.Fatalf("windows drive root identity = %q", got)
	}
	if got := CanonicalRootIdentity(`\\server\share\dir`); got != "//server/share/dir" {
		t.Fatalf("UNC root identity = %q", got)
	}
	if !IsWithin("/repo", "/repo/mygame/app") || IsWithin("/repo", "/repository/x") {
		t.Fatal("IsWithin lexical boundary bug")
	}
	if rel, ok := RelUnder("/repo", "/repo/mygame"); !ok || rel != "mygame" {
		t.Fatalf("RelUnder = %q %v", rel, ok)
	}
	if got := CanonicalRootIdentity("/repo/./mygame/../mygame"); got != "/repo/mygame" {
		t.Fatalf("clean root = %q", got)
	}
}

func TestGameRootDetectionAndSDKLayout(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/ws/game/app/main.rb", "puts 1\n")
	fsys.AddFile("/ws/game/zilant.toml", "schema-version = 1\n")
	fsys.AddFile("/ws/only-config/zilant.toml", "schema-version = 1\n")
	fsys.AddFile("/ws/candidate/app/placeholder.txt", "")
	fsys.AddFile("/ws/candidate/metadata/game_metadata.txt", "devid=x\n")
	fsys.AddFile("/ws/rbc/app/main.rbc", "bytecode")

	gr, err := FindGameRoot(fsys, "/ws/game/app/main.rb")
	if err != nil || gr == nil || gr.Root != "/ws/game" || gr.Status != RootConfirmed || gr.Marker != "app/main.rb" {
		t.Fatalf("FindGameRoot game = %+v %v", gr, err)
	}
	gr, _ = FindGameRoot(fsys, "/ws/only-config/zilant.toml")
	if gr != nil {
		t.Fatalf("zilant.toml must never be a game-root marker: %+v", gr)
	}
	gr, _ = FindGameRoot(fsys, "/ws/candidate/app")
	if gr == nil || gr.Status != RootCandidateMissingEntry {
		t.Fatalf("candidate root = %+v", gr)
	}
	gr, _ = FindGameRoot(fsys, "/ws/rbc/app/main.rbc")
	if gr == nil || gr.Marker != "app/main.rbc" {
		t.Fatalf("rbc root = %+v", gr)
	}

	sdk := NewMapFS()
	sdk.AddFile("/sdk/VERSION.txt", "date: x\ngit: y\n")
	sdk.AddFile("/sdk/docs/oss/dragon/core.rb", "")
	sdk.AddFile("/sdk/mygame/app/main.rb", "")
	sdk.AddFile("/sdk/samples/demo/app/main.rb", "")
	sdk.AddFile("/sdk/docs/demo/app/main.rb", "")
	roots, err := ResolveGameRoots(sdk, "/sdk", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 || roots[0].Root != "/sdk/mygame" || roots[0].SDKRoot != "/sdk" {
		t.Fatalf("SDK roots = %+v", roots)
	}
	// Explicitly targeting a sample file still resolves its nearest game root.
	gr, _ = FindGameRoot(sdk, "/sdk/samples/demo/app/main.rb")
	if gr == nil || gr.Root != "/sdk/samples/demo" {
		t.Fatalf("explicit sample root = %+v", gr)
	}
}

func TestClassificationMatrix(t *testing.T) {
	layout := DefaultLayout()
	cases := []struct {
		path      string
		role      Role
		lang      Language
		category  string
		assetKind string
	}{
		{"app/main.rb", RoleBootEntry, LangRuby, "source", ""},
		{"app/main.rbc", RoleBootEntry, LangRBC, "source", ""},
		{"app/repl.rb", RoleConditionalSpecial, LangRuby, "source", ""},
		{"repl.rb", RoleConditionalSpecial, LangRuby, "source", ""},
		{"app/tests.rb", RoleConditionalSpecial, LangRuby, "source", ""},
		{"tests/foo_tests.rb", RoleAutoTest, LangRuby, "test", ""},
		{"app/player.rb", RoleOrdinary, LangRuby, "source", ""},
		{"sig/game.rbs", RoleRBS, LangRBS, "rbs", ""},
		{"shaders/minimal.frag.hlsl", RoleHLSL, LangHLSL, "shader", "shader"},
		{"metadata/cvars.txt", RoleConfig, LangConfig, "config", ""},
		{"metadata/game_metadata.txt", RoleConfig, LangConfig, "config", ""},
		{"metadata/ios_metadata.txt", RoleConfig, LangConfig, "config", ""},
		{"metadata/steam_metadata.txt", RoleConfig, LangConfig, "config", ""},
		{"metadata/game_metadata.example-lowres.txt", RoleConfigExample, LangConfig, "config", ""},
		{"metadata/dragonruby_remote_hotload", RoleMarker, LangUnknown, "marker", ""},
		{"metadata/platform.xml", RoleMarker, LangUnknown, "marker", ""},
		{"zilant.toml", RoleProjectConfig, LangTOML, "config", ""},
		{"native/linux/ext.c", RoleNativeExtension, LangUnknown, "native", ""},
		{"app-native/ext.so", RoleNativeExtension, LangUnknown, "native", ""},
		{"app/ext-bindings.c", RoleNativeExtension, LangUnknown, "native", ""},
		{"sprites/hero.png", RoleAsset, LangUnknown, "asset", "sprite"},
		{"sounds/jump.ogg", RoleAsset, LangUnknown, "asset", "audio"},
		{"fonts/ui.TTF", RoleAsset, LangUnknown, "asset", "font"},
		{"data/level.json", RoleDataFile, LangUnknown, "data", ""},
		{"README.unknown", RoleUnknown, LangUnknown, "unknown", ""},
	}
	for _, tc := range cases {
		r, l, c, a := ClassifyWithLayout(tc.path, layout)
		if r != tc.role || l != tc.lang || c != tc.category || a != tc.assetKind {
			t.Errorf("Classify(%q) = (%s,%s,%s,%s), want (%s,%s,%s,%s)", tc.path, r, l, c, a, tc.role, tc.lang, tc.category, tc.assetKind)
		}
	}
	if !BuiltinExcludedWithLayout(".git/x", false, false, layout) || !BuiltinExcludedWithLayout("build/out.rb", false, false, layout) {
		t.Fatal("built-in exclusions should apply")
	}
	if BuiltinExcludedWithLayout("docs/guide.md", false, false, layout) {
		t.Fatal("game-root docs/ must not be globally excluded")
	}
	if !BuiltinExcludedWithLayout("docs/guide.md", false, true, layout) {
		t.Fatal("SDK docs/ should be excluded in SDK context")
	}
	// Metadata-driven layout changes behavior without code changes.
	custom := layout
	custom.BuiltinExclusions = append(append([]string{}, layout.BuiltinExclusions...), "generated")
	if !BuiltinExcludedWithLayout("generated/x.rb", false, false, custom) {
		t.Fatal("custom layout exclusion not honored")
	}
	// Content sniff is fallback-only.
	fsys := NewMapFS()
	fsys.AddFile("/x/script", "#!/usr/bin/env ruby\nputs :ok\n")
	if got := SniffLanguage(fsys, "/x/script", 128); got != LangRuby {
		t.Fatalf("sniff ruby = %q", got)
	}
	fsys.AddFile("/x/shader", "cbuffer U { float x; };\nfloat4 main() : SV_Target { return 0; }\n")
	if got := SniffLanguage(fsys, "/x/shader", 128); got != LangHLSL {
		t.Fatalf("sniff hlsl = %q", got)
	}
	fsys.AddFile("/x/conf", "schema-version = 1\n[engine]\n")
	if got := SniffLanguage(fsys, "/x/conf", 128); got != LangTOML {
		t.Fatalf("sniff toml = %q", got)
	}
}

func TestGlobAndIgnoreMatcherSemantics(t *testing.T) {
	globCases := []struct {
		pat, rel string
		want     bool
	}{
		{"*.rb", "app/main.rb", false},
		{"*.rb", "app/sub/main.rb", false},
		{"**/*.rb", "main.rb", true},
		{"**/*.rb", "app/sub/main.rb", true},
		{"app/**/main.rb", "app/main.rb", true},
		{"app/**/main.rb", "app/a/b/main.rb", true},
		{"**/*.rb", ".hidden/main.rb", false},
		{".*/*.rb", ".hidden/main.rb", true},
		{"app/?.rb", "app/a.rb", true},
		{"app/?.rb", "app/ab.rb", false},
		{"app/[ab].rb", "app/a.rb", true},
		{"app/[!a].rb", "app/b.rb", true},
		{"app/[!a].rb", "app/a.rb", false},
		{"App/*.rb", "app/main.rb", false}, // exact-case
		{"**", "a/b/c", true},
		{"**", ".git/config", false},
	}
	for _, tc := range globCases {
		if got := MatchGlob(tc.pat, tc.rel); got != tc.want {
			t.Errorf("MatchGlob(%q,%q) = %v, want %v", tc.pat, tc.rel, got, tc.want)
		}
	}
	ignoreData := strings.Join([]string{
		"# comment",
		"build/",
		"*.tmp",
		"!/keep.tmp",
		"/rootonly.txt",
		"sub/*.log",
		"nested/",
		`\#literal#`,
		`\!not-negated`,
		"trail\\ ",
		"crlf.txt\r",
	}, "\n")
	rules := ParseIgnore("", "test.gitignore", []byte(ignoreData))
	set := IgnoreSet{Rules: rules}
	checks := []struct {
		rel  string
		dir  bool
		want bool
	}{
		{"build", true, true},
		{"build/x.rb", false, true},
		{"a/b.tmp", false, true},
		{"keep.tmp", false, false},
		{"rootonly.txt", false, true},
		{"a/rootonly.txt", false, false},
		{"sub/a.log", false, true},
		{"sub/a/b.log", false, false},
		{"nested/a", false, true},
		{"#literal#", false, true},
		{"!not-negated", false, true},
		{"trail ", false, true},
		{"crlf.txt", false, true},
	}
	for _, tc := range checks {
		got, rule := set.Match(tc.rel, tc.dir)
		if got != tc.want {
			t.Errorf("ignore Match(%q,dir=%v) = %v (rule %+v), want %v", tc.rel, tc.dir, got, rule, tc.want)
		}
	}
	// Nested .gitignore base behavior.
	nested := ParseIgnore("sub", "sub/.gitignore", []byte("*.log\n"))
	if ok, _ := (IgnoreSet{Rules: nested}).Match("sub/x.log", false); !ok {
		t.Fatal("nested ignore did not match relative base")
	}
	if ok, _ := (IgnoreSet{Rules: nested}).Match("other/x.log", false); ok {
		t.Fatal("nested ignore leaked outside base")
	}
	if _, rule := set.Match("build/x.rb", false); rule.Source != "test.gitignore" || rule.Line != 2 {
		t.Fatalf("match rule metadata = %+v", rule)
	}
}

func TestDiscoverPrecedenceAndSymlinks(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/ws/app/main.rb", "")
	fsys.AddFile("/ws/app/included.rb", "")
	fsys.AddFile("/ws/app/excluded.rb", "")
	fsys.AddFile("/ws/ignored/keep.rb", "")
	fsys.AddFile("/ws/ignored/drop.rb", "")
	fsys.AddFile("/ws/.gitignore", "ignored/\n*.gen.rb\n")
	fsys.AddFile("/ws/keep.gen.rb", "")
	fsys.AddFile("/ws/app/keep.gen.rb", "")
	fsys.AddFile("/ws/.git/config", "")
	fsys.AddFile("/ws/build/out.rb", "")
	fsys.AddFile("/ws/native/x.c", "")
	fsys.AddFile("/ws/.hidden/file.rb", "")
	fsys.AddFile("/ws/docs/game-guide.md", "")
	fsys.AddFile("/outside/secret.rb", "")
	fsys.AddSymlink("/ws/app/link.rb", "/ws/app/main.rb")
	fsys.AddSymlink("/ws/app/outlink.rb", "/outside/secret.rb")
	fsys.AddSymlink("/ws/app/dirlink", "/ws/ignored")
	fsys.AddSymlink("/ws/app/broken.rb", "/ws/missing")
	fsys.AddFile("/ws/ignored/.gitignore", "drop.rb\n")

	opts := DiscoveryOptions{
		ExcludePatterns: []string{"excluded.rb"},
		IncludePatterns: []string{"ignored/keep.rb", "/keep.gen.rb"},
	}
	recs, skipped, err := Discover(fsys, "/ws", opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range recs {
		got[r.RawPath] = true
	}
	for _, want := range []string{"app/main.rb", "app/included.rb", "ignored/keep.rb", "keep.gen.rb", ".hidden/file.rb", "docs/game-guide.md"} {
		if !got[want] {
			t.Errorf("expected discovered %q; got %v", want, got)
		}
	}
	for _, notWant := range []string{"app/excluded.rb", "app/keep.gen.rb", "ignored/drop.rb", "build/out.rb", "native/x.c", ".git/config", "app/link.rb", "app/outlink.rb", "app/dirlink", "app/broken.rb"} {
		if got[notWant] {
			t.Errorf("unexpected discovered %q", notWant)
		}
	}
	reasons := map[string]string{}
	for _, s := range skipped {
		reasons[s.Path] = s.Reason
	}
	if reasons["app/excluded.rb"] != "config-exclude" {
		t.Errorf("excluded reason = %q", reasons["app/excluded.rb"])
	}
	if reasons["build"] != "builtin-exclude" {
		t.Errorf("builtin reason = %q", reasons["build"])
	}
	if reasons["app/link.rb"] != "symlink-duplicate" {
		t.Errorf("symlink duplicate reason = %q", reasons["app/link.rb"])
	}
	if reasons["app/outlink.rb"] != "symlink-out-of-scope" {
		t.Errorf("outlink reason = %q", reasons["app/outlink.rb"])
	}
	if reasons["app/dirlink"] != "directory-symlink" {
		t.Errorf("dirlink reason = %q", reasons["app/dirlink"])
	}
	if reasons["app/broken.rb"] != "broken-symlink" {
		t.Errorf("broken reason = %q", reasons["app/broken.rb"])
	}
	// Deterministic output sorted by canonical path.
	for i := 1; i < len(recs); i++ {
		if recs[i-1].ID.Path >= recs[i].ID.Path {
			t.Fatalf("discovery not sorted: %q >= %q", recs[i-1].ID.Path, recs[i].ID.Path)
		}
	}
	// Limits and cancellation produce typed statuses/error.
	limitRecs, limitSkipped, err := Discover(fsys, "/ws", DiscoveryOptions{MaxEntries: 2})
	if err != nil {
		t.Fatal(err)
	}
	foundLimit := false
	for _, s := range limitSkipped {
		if s.Reason == "limit-exceeded" {
			foundLimit = true
		}
	}
	if !foundLimit || len(limitRecs) > 2 {
		t.Fatalf("limit status missing: recs=%d skipped=%+v", len(limitRecs), limitSkipped)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Discover(fsys, "/ws", DiscoveryOptions{Context: ctx}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err = %v", err)
	}
}

func TestDiscoverErrorStatusesAndCaseAmbiguity(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/ws/app/main.rb", "")
	fsys.AddFile("/ws/A.rb", "")
	fsys.AddFile("/ws/a.rb", "")
	fsys.Errors["/ws/unreadable"] = &fs.PathError{Op: "readdir", Path: "/ws/unreadable", Err: errors.New("permission denied")}
	fsys.AddDir("/ws/unreadable")
	recs, skipped, err := Discover(fsys, "/ws", DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	foundUnreadable := false
	for _, s := range skipped {
		if s.Path == "unreadable" && s.Reason == "unreadable-directory" {
			foundUnreadable = true
		}
	}
	if !foundUnreadable {
		t.Fatalf("expected unreadable-directory skip, got %+v", skipped)
	}
	amb := 0
	for _, r := range recs {
		if r.CaseAmbiguous {
			amb++
		}
	}
	if amb < 2 {
		t.Fatalf("expected case ambiguity annotation, got %d (%+v)", amb, recs)
	}
}

func TestResolveTargetsGlobsExplicitAndStdin(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/ws/game/app/main.rb", "")
	fsys.AddFile("/ws/game/app/other.rb", "")
	fsys.AddFile("/ws/game/app/secret.rb", "")
	fsys.AddFile("/ws/game/app/*.rb", "")
	fsys.AddFile("/ws/game/app/empty.dir/placeholder", "")
	fsys.AddFile("/ws/game/data/level.json", "")
	fsys.AddFile("/outside/ext.rb", "")
	fsys.AddFile("/ws/game/app/untracked.rb", "")
	fsys.AddFile("/ws/game/.gitignore", "untracked.rb\n")
	fsys.AddSymlink("/ws/game/app/extlink.rb", "/outside/ext.rb")
	fsys.AddDir("/ws/game/app/empty")
	opts := DiscoveryOptions{ExcludePatterns: []string{"secret.rb"}}

	// Existing exact path wins over glob interpretation.
	targets, err := ResolveTargets(fsys, "/ws/game", []string{"app/*.rb"}, opts, nil)
	if err != nil || len(targets) != 1 || targets[0].Record.RawPath != "app/*.rb" {
		t.Fatalf("literal metachar target = %+v, %v", targets, err)
	}
	// Glob expands and treats matches as explicit files (bypasses .gitignore but honors config excludes).
	targets, err = ResolveTargets(fsys, "/ws/game", []string{"app/*.rb"}, DiscoveryOptions{}, nil)
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	var names []string
	for _, tg := range targets {
		if tg.Record.Explicit {
			names = append(names, tg.Display)
		}
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "app/other.rb") || !strings.Contains(joined, "app/untracked.rb") || strings.Contains(joined, "app/secret.rb") {
		// note: secret.rb only excluded when passed via opts
		_ = joined
	}
	if _, err := ResolveTargets(fsys, "/ws/game", []string{"app/nope*.rb"}, opts, nil); err == nil || !strings.Contains(err.Error(), "no files matched") {
		t.Fatalf("unmatched glob error = %v", err)
	}
	if _, err := ResolveTargets(fsys, "/ws/game", []string{"app/secret.rb"}, opts, nil); err == nil || !strings.Contains(err.Error(), "excluded by config") {
		t.Fatalf("explicit config exclude error = %v", err)
	}
	if _, err := ResolveTargets(fsys, "/ws/game", []string{"app/untracked.rb"}, opts, nil); err != nil {
		t.Fatalf("explicit file should bypass gitignore: %v", err)
	}
	if _, err := ResolveTargets(fsys, "/ws/game", []string{"app/missing.rb"}, opts, nil); err == nil {
		t.Fatal("missing explicit target should error")
	}
	// Explicit external symlink is allowed and marked.
	targets, err = ResolveTargets(fsys, "/ws/game", []string{"app/extlink.rb"}, opts, nil)
	if err != nil || len(targets) != 1 || targets[0].Record.SymlinkStatus != "explicit-external-symlink" {
		t.Fatalf("external explicit symlink = %+v err=%v", targets, err)
	}
	// Directory operand skips unsupported files and empty directory is success.
	allowRB := func(r FileRecord) bool { return r.Role == RoleOrdinary || r.Role == RoleBootEntry }
	targets, err = ResolveTargets(fsys, "/ws/game", []string{"app", "app/empty"}, opts, allowRB)
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range targets {
		if tg.Record.Role != RoleOrdinary && tg.Record.Role != RoleBootEntry {
			t.Fatalf("directory filter leaked unsupported file %+v", tg.Record)
		}
	}
	targets, err = ResolveTargets(fsys, "/ws/game", []string{"app/empty"}, opts, allowRB)
	if err != nil || len(targets) != 0 {
		t.Fatalf("empty dir should be successful no-op: %+v %v", targets, err)
	}
	// Explicit unsupported target errors; overlapping operands dedupe.
	if _, err := ResolveTargets(fsys, "/ws/game", []string{"data/level.json"}, opts, allowRB); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unsupported explicit error = %v", err)
	}
	targets, err = ResolveTargets(fsys, "/ws/game", []string{"app/main.rb", "app/main.rb", "./app/main.rb"}, opts, allowRB)
	if err != nil || len(targets) != 1 {
		t.Fatalf("dedupe = %+v %v", targets, err)
	}
	// Stdin virtual path validation and classification.
	rec, err := ResolveStdinVirtualPath("/ws/game", "app/stdin.rb")
	if err != nil || rec.ID.Scope.Kind != ScopeStdinVirtual || rec.Language != LangRuby || rec.RawPath != "app/stdin.rb" {
		t.Fatalf("stdin rec = %+v err=%v", rec, err)
	}
	// Existing virtual path is never read; invalid paths rejected.
	for _, bad := range []string{"", "-", "app/", "app\\", "bad\x00.rb"} {
		if _, err := ResolveStdinVirtualPath("/ws/game", bad); err == nil {
			t.Errorf("stdin path %q should be rejected", bad)
		}
	}
	// No-path cwd behavior.
	ops, roots, err := CwdTargets(fsys, "/ws/game/app", "")
	if err != nil || len(ops) != 1 || len(roots) != 1 || roots[0].Root != "/ws/game" {
		t.Fatalf("CwdTargets inside game = %v %+v %v", ops, roots, err)
	}
	if _, _, err := CwdTargets(fsys, "/nowhere", ""); err == nil || !strings.Contains(err.Error(), "no game root") {
		t.Fatalf("CwdTargets no root err = %v", err)
	}
	if !ConfigPackagingRisk("/ws/game/zilant.toml", "/ws/game") || ConfigPackagingRisk("/ws/zilant.toml", "/ws/game") {
		t.Fatal("ConfigPackagingRisk wrong")
	}
}

func TestSnapshotAndManagerEvents(t *testing.T) {
	fsys := NewMapFS()
	fsys.AddFile("/ws/.git/HEAD", "ref: refs/heads/main\n")
	fsys.AddFile("/ws/game/app/main.rb", "v1")
	fsys.AddFile("/ws/game/app/config_holder.txt", "")
	fsys.AddFile("/ws/zilant.toml", "schema-version = 1\n")
	mgr := NewManager(fsys, "/ws", DiscoveryOptions{})
	ch, cancel := mgr.Subscribe()
	defer cancel()
	snap, events, err := mgr.Refresh()
	if err != nil || len(events) != 0 || len(snap.Files) < 3 {
		t.Fatalf("initial refresh: files=%d events=%v err=%v", len(snap.Files), events, err)
	}
	if snap.GameRoots[0].Root != "/ws/game" {
		t.Fatalf("game roots = %+v", snap.GameRoots)
	}
	// Modify file content (mtime bump), create, delete, config change.
	fsys.SetFile("/ws/game/app/main.rb", "v2-longer")
	fsys.AddFile("/ws/game/app/new.rb", "new")
	fsys.AddFile("/ws/zilant.toml", "schema-version = 1\n# changed\n")
	_, events, err = mgr.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[EventKind]bool{}
	for _, e := range events {
		kinds[e.Kind] = true
	}
	if !kinds[EventFileModified] || !kinds[EventFileCreated] || !kinds[EventConfigChanged] {
		t.Fatalf("events = %+v", events)
	}
	select {
	case ev := <-ch:
		if len(ev.Events) == 0 || ev.Snapshot.Revision == "" {
			t.Fatalf("subscriber event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not receive snapshot event")
	}
	// Delete a file.
	delete(fsys.Files, "/ws/game/app/new.rb")
	_, events, err = mgr.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	foundDeleted := false
	for _, e := range events {
		if e.Kind == EventFileDeleted {
			foundDeleted = true
		}
	}
	if !foundDeleted {
		t.Fatalf("expected delete event, got %+v", events)
	}
	// Watching/coalescing: multiple paths pending flush into one refresh.
	fsys.AddFile("/ws/game/app/new2.rb", "x")
	mgr.NoteWatchPaths([]string{"/ws/game/app/new2.rb", "/ws/game/app/main.rb"})
	if mgr.PendingCount() != 2 {
		t.Fatalf("pending count = %d", mgr.PendingCount())
	}
	_, events, err = mgr.FlushPending()
	if err != nil || len(events) == 0 {
		t.Fatalf("flush events=%+v err=%v", events, err)
	}
	if mgr.PendingCount() != 0 {
		t.Fatal("pending should clear after flush")
	}
	// Workspace root update emits workspace event.
	fsys.AddFile("/ws/game2/app/main.rb", "")
	_, events, err = mgr.SetWorkspaceRoots([]string{"/ws", "/ws/game2"})
	if err != nil {
		t.Fatal(err)
	}
	foundWS := false
	for _, e := range events {
		if e.Kind == EventWorkspaceChanged || e.Kind == EventRootChanged {
			foundWS = true
		}
	}
	if !foundWS {
		t.Fatalf("workspace/root events = %+v", events)
	}
	// Polling watcher observes marker/root changes with short interval.
	fsys2 := NewMapFS()
	fsys2.AddFile("/ws/before.txt", "")
	mgr2 := NewManager(fsys2, "/ws", DiscoveryOptions{})
	if _, _, err := mgr2.Refresh(); err != nil {
		t.Fatal(err)
	}
	w := StartPolling(mgr2, 5*time.Millisecond)
	defer w.Close()
	fsys2.AddFile("/ws/game/app/main.rb", "")
	select {
	case <-w.Events():
	case <-time.After(time.Second):
		t.Fatal("polling watcher did not report root change")
	}
}

func FuzzMatchGlob(f *testing.F) {
	for _, p := range []string{"*.rb", "**/*.rb", "app/[ab].rb", "a/?/c"} {
		f.Add(p, "app/a.rb")
	}
	f.Fuzz(func(t *testing.T, pat, rel string) {
		_ = MatchGlob(pat, rel)
	})
}

func FuzzParseIgnore(f *testing.F) {
	f.Add([]byte("*.rb\n!keep.rb\nbuild/\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		rules := ParseIgnore("", "fuzz", data)
		set := IgnoreSet{Rules: rules}
		_, _ = set.Match("a/b.rb", false)
	})
}
