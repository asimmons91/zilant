package index

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

func TestCanonicalIDGrammarAndValidation(t *testing.T) {
	cases := []struct {
		got, want string
	}{
		{CanonicalNamespace("::Foo::::Bar::"), "Foo::Bar"},
		{CanonicalNamespaceID("", "::Foo::Bar", true), "Foo::Bar"},
		{CanonicalNamespaceID("Game", "Player", false), "Game::Player"},
		{CanonicalNamespaceID("Game", "Other::Player", false), "Other::Player"},
		{CanonicalMethodID("Game::Player", SymbolInstanceMethod, "run"), "Game::Player#run"},
		{CanonicalMethodID("Game::Player", SymbolSingletonMethod, "build"), "Game::Player.build"},
		{CanonicalMethodID("Game::Util", SymbolModuleFunction, "unit"), "Game::Util#unit"},
		{CanonicalAliasID("Game::Player", SymbolInstanceMethod, "old"), "Game::Player#old"},
		{CanonicalConstantID("Game::Player", "MAX", false), "Game::Player::MAX"},
		{CanonicalConstantID("", "$global", false), "$global"},
		{CanonicalRenderTargetID("scene"), "render-target:scene"},
		{MethodAlternateID("Game::Util#unit"), "Game::Util.unit"},
		{MethodAlternateID("Game::Util.unit"), "Game::Util#unit"},
		{OwnerOf("Game::Player#run"), "Game::Player"},
		{OwnerOf("Game::Player::MAX"), "Game::Player"},
		{SimpleName("Game::Player#run"), "run"},
		{SimpleName("Game::Player::MAX"), "MAX"},
		{SimpleName("$global"), "global"},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("canonical id = %q want %q", tc.got, tc.want)
		}
	}
	owner, name, singleton, ok := SplitMethodID("Owner#m")
	if !ok || owner != "Owner" || name != "m" || singleton {
		t.Fatalf("SplitMethodID(#) = %q %q %v %v", owner, name, singleton, ok)
	}
	owner, name, singleton, ok = SplitMethodID("Owner.m")
	if !ok || owner != "Owner" || name != "m" || !singleton {
		t.Fatalf("SplitMethodID(.) = %q %q %v %v", owner, name, singleton, ok)
	}
	if _, _, _, ok := SplitMethodID("Owner::Nested"); ok {
		t.Fatal("namespace split as method")
	}
	for _, bad := range []string{"", "has space", "::Leading", "Trailing::", "A::::B", "A##b", "#start", "end#"} {
		if err := ValidateSymbolID(bad); err == nil {
			t.Errorf("ValidateSymbolID(%q) unexpectedly ok", bad)
		}
	}
	for _, good := range []string{"Foo", "Foo::Bar", "Foo#bar", "Foo.bar", "Foo#bar=", "Foo#[]", "$global", "Foo@ivar", "Foo.@kind", "render-target:scene", "mixin:Foo:include:Bar"} {
		if err := ValidateSymbolID(good); err != nil {
			t.Errorf("ValidateSymbolID(%q) = %v", good, err)
		}
	}
	if DetermineMethodKind("A.b", SymbolInstanceMethod) != SymbolSingletonMethod {
		t.Fatal("DetermineMethodKind singleton")
	}
	if DetermineMethodKind("A#b", SymbolModuleFunction) != SymbolModuleFunction {
		t.Fatal("DetermineMethodKind module function")
	}
}

func TestFixtureMultiRootIsolationRolesAndReachability(t *testing.T) {
	set, _, _ := buildFixtureSet(t)
	if set.SnapshotCount() != 3 {
		t.Fatalf("snapshots = %d want 3 (fallback is not a game root)", set.SnapshotCount())
	}
	ga, ok := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if !ok {
		t.Fatal("missing game-a snapshot")
	}
	gb, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-b")
	gn, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a/nested")
	if gb == nil || gn == nil {
		t.Fatal("missing game-b/nested snapshots")
	}
	// Entity isolation.
	if !ga.Entity("Game::Runner").HasSymbol || !gb.Entity("SharedName").HasSymbol || !gn.Entity("NestedGame").HasSymbol {
		t.Fatal("expected root symbols missing")
	}
	if ga.Entity("SharedName").HasSymbol || gb.Entity("Game::Runner").HasSymbol || gb.Entity("NestedGame").HasSymbol {
		t.Fatal("cross-root symbol leakage detected")
	}
	if ga.Entity("Game::Runner#nested_only").HasSymbol {
		t.Fatal("nested method leaked into outer root")
	}
	if !gn.Entity("Game::Runner#nested_only").HasSymbol {
		t.Fatal("nested method missing in nested root")
	}
	if ga.Entity("SharedName").Fallback != nil {
		t.Fatal("unexpected API fallback for project-only identifier")
	}
	// File role/status/reachability checks.
	files := map[string]FileSummary{}
	for _, f := range ga.Files() {
		files[f.Path] = f
	}
	checkFile := func(path string, role workspace.Role, status FileStatus, parse string, reach string, boot bool, explicit []string, cond bool) {
		t.Helper()
		f, ok := files[path]
		if !ok {
			t.Fatalf("missing file summary %s", path)
		}
		if f.Role != role || f.Status != status || f.ParseStatus != parse || string(f.Reachability) != reach || f.BootReachable != boot || f.ConditionalCandidate != cond || !reflect.DeepEqual(f.ExplicitTestRoots, explicit) {
			t.Fatalf("file %s = role=%s status=%s parse=%s reach=%s boot=%v explicit=%v cond=%v", path, f.Role, f.Status, f.ParseStatus, f.Reachability, f.BootReachable, f.ExplicitTestRoots, f.ConditionalCandidate)
		}
	}
	checkFile("app/main.rb", workspace.RoleBootEntry, FileIndexed, "parsed", "reachable", true, nil, false)
	checkFile("app/helper.rb", workspace.RoleOrdinary, FileIndexed, "parsed", "reachable", true, []string{"explicit-test:tests/foo_tests.rb"}, false)
	checkFile("app/conditional.rb", workspace.RoleOrdinary, FileIndexed, "parsed", "conditional-candidate", false, nil, true)
	checkFile("app/repl.rb", workspace.RoleConditionalSpecial, FileIndexed, "parsed", "not-reachable", false, nil, false)
	checkFile("app/malformed.rb", workspace.RoleOrdinary, FilePartial, "malformed", "unknown", false, nil, false)
	checkFile("app/invalid_utf8.rb", workspace.RoleOrdinary, FileError, "invalid-utf8", "unknown", false, nil, false)
	checkFile("app/compiled.rbc", workspace.RoleUnknown, FileCompiled, "compiled-target", "reachable", true, nil, false)
	checkFile("tests/foo_tests.rb", workspace.RoleExplicitTest, FileIndexed, "parsed", "reachable", false, []string{"explicit-test:tests/foo_tests.rb"}, false)
	checkFile("sig/game.rbs", workspace.RoleRBS, FileIndexed, "parsed", "not-applicable", false, nil, false)
	checkFile("custom_rbs/extra.rbs", workspace.RoleRBS, FileIndexed, "parsed", "not-applicable", false, nil, false)
	checkFile("other/unmapped.rbs", workspace.RoleRBS, FileNotApplicable, "not-configured-rbs", "not-applicable", false, nil, false)
	// All .rb files are indexed regardless of reachability.
	if len(ga.FilesByRole(workspace.RoleExplicitTest)) != 1 {
		t.Fatal("explicit-test role not preserved")
	}
	if !ga.Entity("Unreached").HasSymbol {
		t.Fatal("unreachable ordinary .rb not indexed")
	}
	if !ga.Entity("ReplOnly").HasSymbol {
		t.Fatal("conditional-special .rb not indexed")
	}
	// Reachability queries and F18 load graph pass-through.
	if _, ok := ga.LoadGraph(); !ok {
		t.Fatal("load graph unavailable")
	}
	if ga.BootRoot().Status != "confirmed" || ga.BootRoot().Selected.Path != "app/main.rb" {
		t.Fatalf("boot root = %+v", ga.BootRoot())
	}
	bootReach := ga.BootReachableFiles()
	bootPaths := map[string]bool{}
	for _, id := range bootReach {
		bootPaths[id.Path] = true
	}
	if !bootPaths["app/main.rb"] || !bootPaths["app/helper.rb"] || bootPaths["app/conditional.rb"] || bootPaths["tests/foo_tests.rb"] {
		t.Fatalf("boot reachability = %v", bootPaths)
	}
	explicit, ok := ga.ExplicitTestReachableFiles("explicit-test:tests/foo_tests.rb")
	if !ok || len(explicit) == 0 {
		t.Fatalf("explicit test reachability = %v %v", explicit, ok)
	}
	if info := ga.Reachability(mustFileID(t, ga, "app/conditional.rb")); info.Status != "conditional-candidate" || !info.Conditional {
		t.Fatalf("conditional reachability = %+v", info)
	}
	if info := ga.Reachability(mustFileID(t, ga, "tests/foo_tests.rb")); info.BootReachable || len(info.ExplicitRoots) == 0 {
		t.Fatalf("explicit test reachability gating = %+v", info)
	}
	// Missing require target is status-only and does not fabricate a symbol.
	calls := ga.CallsForFile(mustFileID(t, ga, "app/main.rb"))
	foundMissing := false
	for _, c := range calls {
		if c.RawPath == "app/missing" {
			foundMissing = true
			if c.Status != "extracted" || c.Resolution == nil || c.Resolution.Status != "missing-target" {
				t.Fatalf("missing require call = %+v", c)
			}
		}
	}
	if !foundMissing {
		t.Fatal("missing require call not joined from F18")
	}
	// Path/root lookup helpers.
	if snap, ok := set.SnapshotForFile(workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: fixturePrefix + "/workspace/game-a"}, Path: "app/main.rb"}); !ok || snap != ga {
		t.Fatal("SnapshotForFile failed")
	}
	if snap, ok := set.SnapshotForPath(fixturePrefix + "/workspace/game-a/nested/app/main.rb"); !ok || snap != gn {
		t.Fatal("SnapshotForPath nested selection failed")
	}
	if fs := ga.FileByPath("app/helper.rb"); !fs.Found || fs.File.Path != "app/helper.rb" {
		t.Fatalf("FileByPath failed: %+v", fs)
	}
	if fs := ga.FileByPath("missing.rb"); fs.Found {
		t.Fatal("FileByPath found missing path")
	}
}

func TestFixtureRenderTargetsSkipsAndNoBuiltins(t *testing.T) {
	set, _, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if len(ga.RenderTargets()) != 3 {
		t.Fatalf("render targets = %+v", ga.RenderTargets())
	}
	for _, builtin := range []string{"solid", "pixel", "screenshots", "tests", "debug", "sprites"} {
		if res := ga.RenderTarget(builtin); res.Found {
			t.Errorf("invented builtin render target %q: %+v", builtin, res)
		}
	}
	scene := ga.RenderTarget(":scene")
	if !scene.Found || scene.Status != StatusDefinitive || scene.Target.ID != "render-target:scene" {
		t.Fatalf("scene query = %+v", scene)
	}
	if len(scene.Target.Declarations) != 1 || len(scene.Target.Occurrences) != 4 || len(scene.Target.Locations) != 5 {
		t.Fatalf("scene counts = decl:%d occ:%d loc:%d", len(scene.Target.Declarations), len(scene.Target.Occurrences), len(scene.Target.Locations))
	}
	if len(ga.RenderTargetDeclarations("scene")) != 1 || len(ga.RenderTargetOccurrences("scene")) != 4 {
		t.Fatal("render target declaration/occurrence query mismatch")
	}
	// Duplicate occurrences/locations retained with distinct occurrence IDs.
	seenIDs := map[string]bool{}
	for _, occ := range scene.Target.Locations {
		if occ.ID == "" || seenIDs[occ.ID] {
			t.Fatalf("duplicate/empty occurrence ID %q", occ.ID)
		}
		seenIDs[occ.ID] = true
	}
	// Skips are explicit and deterministic.
	skips := ga.RenderTargetSkips()
	kinds := []RenderTargetSkipKind{}
	for _, s := range skips {
		kinds = append(kinds, s.Kind)
	}
	wantKinds := []RenderTargetSkipKind{RenderTargetSkipNonSymbol, RenderTargetSkipDynamic, RenderTargetSkipMultiArg}
	if !reflect.DeepEqual(kinds, wantKinds) {
		t.Fatalf("render skips = %v want %v", kinds, wantKinds)
	}
	if len(ga.RenderTargetSkipsForFile(mustFileID(t, ga, "app/main.rb"))) != 3 {
		t.Fatal("render skips for file mismatch")
	}
	// Isolation of render targets across roots.
	gb, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-b")
	gn, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a/nested")
	if gb.RenderTarget("nested").Found || gn.RenderTarget("scene").Found || !gn.RenderTarget("nested").Found {
		t.Fatal("render target leakage across roots")
	}
	if rt := gb.RenderTarget("scene"); !rt.Found || len(rt.Target.Declarations) != 1 || len(rt.Target.Locations) != 1 {
		t.Fatalf("game-b scene = %+v", rt)
	}
	comp := ga.RenderTargetCompletionCandidates("", 10)
	names := []string{}
	for _, c := range comp {
		names = append(names, c.Name)
		if c.Insert != ":"+c.Name {
			t.Fatalf("completion insert = %+v", c)
		}
	}
	if !reflect.DeepEqual(names, []string{"bom", "scene", "ui"}) {
		t.Fatalf("completion names = %v", names)
	}
	if unknown := ga.RenderTarget("unknown"); unknown.Found || unknown.Status != StatusUnknown {
		t.Fatalf("unknown render target = %+v", unknown)
	}
}

func TestFixtureQueryCapsImmutabilityAndNilSafety(t *testing.T) {
	set, files, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	// Mutating query results must not affect snapshot state.
	filesOut := ga.Files()
	if len(filesOut) == 0 {
		t.Fatal("no files")
	}
	origPath := filesOut[0].Path
	filesOut[0].Path = "mutated"
	if ga.Files()[0].Path != origPath {
		t.Fatal("FileSummary query returned shared mutable data")
	}
	ent := ga.Entity("Reopened")
	ent.Symbol.Declarations[0].Location.Path = "mutated"
	if ga.Entity("Reopened").Symbol.Declarations[0].Location.Path == "mutated" {
		t.Fatal("Entity query returned shared mutable data")
	}
	syms := ga.SearchSymbols(SymbolSearchQuery{Name: "Reopened"})
	if len(syms.Symbols) == 0 {
		t.Fatal("search failed")
	}
	syms.Symbols[0].Name = "mutated"
	if ga.Entity("Reopened").Symbol.Name == "mutated" {
		t.Fatal("SearchSymbols returned shared mutable data")
	}
	refs := ga.References("DR.read_file")
	if len(refs.References) != 2 {
		t.Fatalf("DR refs = %+v", refs)
	}
	refs.References[0].Name = "mutated"
	if ga.References("DR.read_file").References[0].Name == "mutated" {
		t.Fatal("References returned shared mutable data")
	}
	// Result metadata carries revision/generation and stale checks work.
	meta := ga.Meta()
	if meta.Revision != ga.Revision() || meta.Generation != ga.Generation() || meta.ContextStatus != ga.ContextStatus() {
		t.Fatalf("ResultMeta = %+v", meta)
	}
	if err := ga.EnsureCurrent(ga.Revision(), ga.Generation()); err != nil {
		t.Fatalf("current snapshot rejected: %v", err)
	}
	if !errors.Is(ga.EnsureCurrent("idx1:old", 0), ErrStaleResult) {
		t.Fatal("stale snapshot not rejected")
	}
	if !errors.Is(set.EnsureCurrent("idx1:old", 0), ErrStaleResult) {
		t.Fatal("stale set not rejected")
	}
	// Result caps via MaxQueryResults.
	capped, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace", withOption(fixtureOptions(t, files), func(o *Options) {
		o.MaxQueryResults = 1
		o.SkipBundledSignatures = true
	}))
	if err != nil {
		t.Fatal(err)
	}
	cs, _ := capped.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	search := cs.SearchSymbols(SymbolSearchQuery{Query: "Game"})
	if !search.Truncated || len(search.Symbols) != 1 || search.Total <= 1 {
		t.Fatalf("capped search = %+v", search)
	}
	if members := cs.Members("Game::Runner"); len(members) > 1 {
		t.Fatalf("Members cap = %d", len(members))
	}
	comp := cs.RenderTargetCompletionCandidates("", 10)
	if len(comp) != 1 {
		t.Fatalf("completion cap = %d", len(comp))
	}
	refsCapped := cs.References("DR.read_file")
	if refsCapped.Limit != 1 || len(refsCapped.References) > 1 || !refsCapped.Truncated {
		t.Fatalf("references cap = %+v", refsCapped)
	}
	if locs := cs.Locations("Reopened"); !locs.Truncated || len(locs.Locations) != 1 || locs.Total != 3 {
		t.Fatalf("locations cap = %+v", locs)
	}
	// Nil snapshot safety.
	var nilSnap *IndexSnapshot
	var nilSet *IndexSet
	if nilSnap.Coverage().Files != 0 || nilSnap.Metadata().SchemaVersion != 0 || nilSnap.Limits() != nil ||
		nilSnap.Files() != nil || nilSnap.Diagnostics() != nil || nilSnap.Entity("x").Found ||
		nilSnap.References("x").Found || nilSnap.SearchSymbols(SymbolSearchQuery{}).Total != 0 ||
		nilSnap.RenderTarget("x").Found || nilSnap.MetadataJoin("x").Known ||
		nilSnap.RBSJoin("x").Known || nilSnap.TypeJoin("x").Known || nilSnap.FallbackEntity("x").Found ||
		nilSnap.Capabilities().Symbols || nilSet.SnapshotCount() != 0 || nilSet.Revision() != "" ||
		nilSnap.EnsureCurrent("", 0) == nil {
		t.Fatal("nil snapshot safety contract violated")
	}
	if res := nilSnap.TypeJoin("x"); res.Status != "unknown" {
		t.Fatalf("nil type join = %+v", res)
	}
	if res := nilSnap.FallbackEntity("x"); res.Status != "unknown" {
		t.Fatalf("nil fallback = %+v", res)
	}
}

func withOption(opts Options, mutate func(*Options)) Options {
	mutate(&opts)
	return opts
}

func TestFixtureLimitsDeterminismAndCancellation(t *testing.T) {
	files := loadFixtureTree(t)
	baseOpts := fixtureOptions(t, files)
	baseOpts.SkipBundledSignatures = true
	run := func(mutate func(*Options)) *IndexSet {
		t.Helper()
		opts := baseOpts
		mutate(&opts)
		set, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace", opts)
		if err != nil {
			t.Fatal(err)
		}
		return set
	}
	hasLimit := func(snap *IndexSnapshot, kind string) bool {
		for _, l := range snap.Limits() {
			if l.Kind == kind {
				return true
			}
		}
		return false
	}
	// MaxFiles.
	s1 := run(func(o *Options) { o.MaxFiles = 2 })
	ga, _ := s1.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if !hasLimit(ga, "files") || !ga.Partial() || len(ga.FilesByStatus(FileNotIndexed)) == 0 {
		t.Fatalf("MaxFiles limit not reported: limits=%+v partial=%v", ga.Limits(), ga.Partial())
	}
	// MaxTotalBytes.
	s2 := run(func(o *Options) { o.MaxTotalBytes = 200 })
	ga2, _ := s2.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if !hasLimit(ga2, "bytes") || !ga2.Partial() {
		t.Fatalf("MaxTotalBytes limit not reported: %+v", ga2.Limits())
	}
	// Each remaining bounded dimension reports its typed limit.
	limitCases := []struct {
		kind   string
		mutate func(*Options)
		check  func(*IndexSnapshot) bool
	}{
		{"symbols", func(o *Options) { o.MaxSymbols = 1 }, func(s *IndexSnapshot) bool { return len(s.symbols) <= 1 }},
		{"declarations", func(o *Options) { o.MaxDeclarations = 1 }, func(s *IndexSnapshot) bool { return s.Coverage().Declarations <= 1 }},
		{"references", func(o *Options) { o.MaxReferences = 1 }, func(s *IndexSnapshot) bool { return len(s.references) <= 1 }},
		{"relations", func(o *Options) { o.MaxRelations = 1 }, func(s *IndexSnapshot) bool { return len(s.relations) <= 1 }},
		{"render-targets", func(o *Options) { o.MaxRenderTargets = 1 }, func(s *IndexSnapshot) bool { return len(s.renderTargets) <= 1 }},
		{"diagnostics", func(o *Options) { o.MaxDiagnostics = 1 }, func(s *IndexSnapshot) bool { return len(s.Diagnostics()) <= 1 }},
		{"nesting", func(o *Options) { o.MaxNestingDepth = 1; o.Parser.MaxNestingDepth = 1 }, func(s *IndexSnapshot) bool { return s.Partial() }},
	}
	for _, tc := range limitCases {
		set := run(tc.mutate)
		snap, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
		if !hasLimit(snap, tc.kind) {
			// Nesting may be reported as parse-limit by the parser instead.
			if tc.kind == "nesting" && (hasLimit(snap, "parse-limit") || hasLimit(snap, "nesting")) {
				continue
			}
			t.Errorf("missing typed limit %q: %+v", tc.kind, snap.Limits())
		}
		if !tc.check(snap) || !snap.Partial() {
			t.Errorf("limit %q not enforced deterministically: limits=%+v partial=%v", tc.kind, snap.Limits(), snap.Partial())
		}
	}
	// Limit determinism repeated builds.
	a := run(func(o *Options) { o.MaxFiles = 2 })
	b := run(func(o *Options) { o.MaxFiles = 2 })
	aa, _ := a.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	bb, _ := b.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	if a.Revision() != b.Revision() || aa.Revision() != bb.Revision() || !reflect.DeepEqual(aa.Limits(), bb.Limits()) {
		t.Fatal("limit builds are not deterministic")
	}
	// Cancellation before build and via Options.Context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildWorkspace(ctx, fixtureFS(files), fixturePrefix+"/workspace", baseOpts); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled BuildWorkspace err = %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, err := BuildFileSyntax(ctx2, workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeSingleFile, Root: "/ws/game"}, Path: "app/x.rb"}, []byte("class X\nend\n"), baseOpts); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled BuildFileSyntax err = %v", err)
	}
	if _, err := Build(context.Background(), fixtureFS(files), workspace.Snapshot{}, nil, Options{Context: ctx2}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Options.Context cancellation err = %v", err)
	}
	// BuildWorkspace does not mutate the virtual filesystem (no writes/cache).
	fsys := fixtureFS(files)
	before := len(fsys.Files)
	set, err := BuildWorkspace(context.Background(), fsys, fixturePrefix+"/workspace", baseOpts)
	if err != nil || set.SnapshotCount() != 3 {
		t.Fatalf("build failed: %v count=%d", err, set.SnapshotCount())
	}
	if len(fsys.Files) != before {
		t.Fatalf("build mutated filesystem: %d -> %d", before, len(fsys.Files))
	}
	for rel := range files {
		fsPath := workspace.CanonicalAbsolute(fixturePrefix + "/" + rel)
		if _, ok := fsys.Files[fsPath]; !ok {
			t.Fatalf("build removed fixture file %s", rel)
		}
	}
}

func TestEncodingMalformedPartialAndRBSRecovery(t *testing.T) {
	files := loadFixtureTree(t)
	fsys := fixtureFS(files)
	// Add a malformed RBS file and a configured extra file outside root scope.
	fsys.AddFile(fixturePrefix+"/workspace/game-a/sig/bad.rbs", "class GoodRBS\nend\nclass \n")
	opts := fixtureOptions(t, files)
	opts.ConfigRBSPaths = append(opts.ConfigRBSPaths, "custom_rbs/*.rbs")
	opts.RBSFiles = []RBSInput{
		{Root: fixturePrefix + "/workspace/game-a", Path: "extra_scope/added.rbs", Content: []byte("class ExtraScoped\nend\n")},
		{Root: fixturePrefix + "/workspace/game-b", Path: "../escape.rbs", Content: []byte("class Escaped\nend\n")},
	}
	set, err := BuildWorkspace(context.Background(), fsys, fixturePrefix+"/workspace", opts)
	if err != nil {
		t.Fatal(err)
	}
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	// BOM/CRLF positions and class indexing.
	bomEnt := ga.Entity("BomClass#value")
	if !bomEnt.HasSymbol {
		t.Fatal("BOM class method missing")
	}
	loc := bomEnt.Symbol.Declarations[0].Location
	if loc.Path != "app/bom_crlf.rb" || loc.Range.Start.Line != 3 || loc.Range.End.Line != 6 {
		t.Fatalf("BOM/CRLF range = %+v", loc)
	}
	// Invalid UTF-8: shared syntax diagnostic and no declarations.
	inv := ga.FileSummary(mustFileID(t, ga, "app/invalid_utf8.rb"))
	if !inv.Found || inv.File.Status != FileError || inv.File.ParseStatus != "invalid-utf8" || len(inv.File.Diagnostics) == 0 || inv.File.Diagnostics[0].Code != "syntax/invalid-utf8" {
		t.Fatalf("invalid utf8 summary = %+v", inv)
	}
	if ga.Entity("Bad").HasSymbol {
		t.Fatal("invalid UTF-8 file fabricated declarations")
	}
	// Malformed Ruby best effort: valid declarations retained, broken def not fabricated.
	if !ga.Entity("Recovered").HasSymbol || !ga.Entity("Recovered#good").HasSymbol {
		t.Fatal("malformed Ruby recovery lost valid declarations")
	}
	// Malformed RBS: partial file with valid class retained, broken declaration skipped.
	badRBS := ga.FileSummary(mustFileID(t, ga, "sig/bad.rbs"))
	if !badRBS.Found || badRBS.File.Status != FilePartial || badRBS.File.ParseStatus != "malformed" || len(badRBS.File.Diagnostics) == 0 {
		t.Fatalf("malformed RBS summary = %+v", badRBS)
	}
	if !ga.Entity("GoodRBS").HasSymbol {
		t.Fatal("malformed RBS lost valid declaration")
	}
	if ga.Entity("Broken").HasSymbol || ga.Entity("123Bad").HasSymbol {
		t.Fatal("malformed RBS fabricated broken declaration")
	}
	// Scoped explicit RBS input only affects the target root; path escape skipped.
	if !ga.Entity("ExtraScoped").HasSymbol {
		t.Fatal("scoped RBSInput not indexed")
	}
	gb, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-b")
	if gb.Entity("ExtraScoped").HasSymbol {
		t.Fatal("RBSInput leaked across roots")
	}
	if ga.Entity("Escaped").HasSymbol || gb.Entity("Escaped").HasSymbol {
		t.Fatal("path-escaping RBSInput accepted")
	}
	// Relative RBSInput without Root in multi-root build is ignored to avoid leakage.
	opts.RBSFiles = []RBSInput{{Path: "shared.rbs", Content: []byte("class SharedExtra\nend\n")}}
	multi, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace", opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, snap := range multi.Snapshots() {
		if snap.Entity("SharedExtra").HasSymbol {
			t.Fatalf("unscoped multi-root RBSInput leaked into %s", snap.Root())
		}
	}
	// Single-root relative RBSInput applies.
	singleOpts := opts
	singleOpts.RBSFiles = []RBSInput{{Path: "shared.rbs", Content: []byte("class SharedExtra\nend\n")}}
	single, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace/game-b", singleOpts)
	if err != nil {
		t.Fatal(err)
	}
	if snap := single.Snapshots()[0]; !snap.Entity("SharedExtra").HasSymbol {
		t.Fatal("single-root relative RBSInput not applied")
	}
}

func TestRBSAvailabilityFilteringAndAbsentStatuses(t *testing.T) {
	files := loadFixtureTree(t)
	set, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace/game-a", fixtureOptions(t, files))
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	// Absent/uncertain core entities must not become definitive profile symbols.
	for _, id := range []string{"Data", "Struct", "Data.define", "Struct.new"} {
		ent := snap.Entity(id)
		if ent.HasSymbol {
			t.Fatalf("absent/uncertain entity %s fabricated as symbol: %+v", id, ent)
		}
	}
	if fb := snap.FallbackEntity("Data"); !fb.Found || fb.Eligible || fb.Status != "absent" {
		t.Fatalf("Data fallback = %+v", fb)
	}
	if fb := snap.FallbackEntity("Struct"); !fb.Found || fb.Eligible || fb.Status != "uncertain" {
		t.Fatalf("Struct fallback = %+v", fb)
	}
	// Data/Struct inline feature classes were excluded, constants remain syntactic only.
	if snap.Entity("InlinePoint").Symbol.Kind != SymbolConstant || snap.Entity("InlineRecord").Symbol.Kind != SymbolConstant {
		t.Fatal("Data/Struct inline feature fabricated class declaration")
	}
	// Available core/bundled declarations are present and canonical IDs validate.
	for _, id := range []string{"Array", "Array#length", "Enumerable#map", "Enumerable#collect", "DR.read_file", "GTK::Outputs#shader"} {
		if ent := snap.Entity(id); !ent.HasSymbol {
			t.Fatalf("available profile declaration %s missing", id)
		}
	}
	// Every F14 layer declaration has a semantically available symbol declaration
	// for the currently bundled profile (excluding aliases folded into targets).
	view, err := rbssigs.Load("dragonruby-7.25")
	if err != nil {
		t.Fatal(err)
	}
	for _, layer := range view.Layers() {
		for _, d := range layer.Declarations() {
			ent := snap.Entity(d.ID)
			if !ent.HasSymbol {
				t.Fatalf("manifest declaration %s (%s) missing from index", d.ID, layer.ID())
			}
			foundProfileDecl := false
			for _, decl := range ent.Symbol.Declarations {
				if decl.Source == SourceProfileSignature && decl.Layer == layer.ID() {
					foundProfileDecl = true
				}
			}
			if !foundProfileDecl {
				t.Fatalf("manifest declaration %s has no profile-signature declaration", d.ID)
			}
		}
	}
	// Core aliases are available and queryable.
	if rj := snap.RBSJoin("Enumerable#map"); rj.Availability != "available" || rj.Status != StatusDefinitive {
		t.Fatalf("Enumerable#map alias join = %+v", rj)
	}
	if rj := snap.RBSJoin("Data"); rj.Availability != "absent" || rj.Status != StatusAbsent || !rj.HasCoreEntity || rj.CoreEntity.Status != "absent" {
		t.Fatalf("Data RBS join = %+v", rj)
	}
	if rj := snap.RBSJoin("Struct"); rj.Availability != "uncertain" || rj.Status != StatusUncertain {
		t.Fatalf("Struct RBS join = %+v", rj)
	}
	// Metadata joins cross-validate against F17 query APIs (no hand-coded facts).
	metaReg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	profileReg, _ := metaReg.ForProfile("dragonruby-7.25")
	mj := snap.MetadataJoin("GTK::Outputs#shader")
	if !mj.Known || mj.Contract != nil {
		t.Fatalf("shader metadata join = %+v", mj)
	}
	if _, ok := profileReg.Entity("GTK::Outputs#shader"); !ok {
		t.Fatal("metadata fixture entity missing")
	}
	if q, ok := profileReg.TierAvailability("GTK::Outputs#shader", "standard"); !ok || q.Status != "denied" {
		t.Fatalf("metadata tier query changed: %+v %v", q, ok)
	}
	if metaRegQuery, ok := profileReg.Contract("DR.read_file"); !ok || !metaRegQuery.Authoritative || metaDRContract(snap) != metaRegQuery.Status {
		t.Fatalf("contract join mismatch: %+v %v", metaRegQuery, ok)
	}
	if _, ok := profileReg.AbsenceJoin("Data"); !ok {
		t.Fatal("metadata absence join missing")
	}
	// Engine profile/tier metadata recording with fallback confidence.
	fallbackEngine := fixtureEngine()
	fallbackEngine.Confidence = "fallback"
	fallbackEngine.MatchKind = "floor"
	fallbackEngine.Tier = "standard"
	fallbackOpts := fixtureOptions(t, files)
	fallbackOpts.Engine = fallbackEngine
	fbSet, err := BuildWorkspace(context.Background(), fixtureFS(files), fixturePrefix+"/workspace/game-a", fallbackOpts)
	if err != nil {
		t.Fatal(err)
	}
	md := fbSet.Snapshots()[0].Metadata()
	if md.ProfileConfidence != "fallback" || md.ExactProfile || md.Tier != "standard" {
		t.Fatalf("engine fallback metadata = %+v", md)
	}
}

func metaDRContract(snap *IndexSnapshot) string {
	mj := snap.MetadataJoin("DR.read_file")
	if mj.Contract == nil {
		return ""
	}
	return mj.Contract.Status
}

func TestNoProductionWritesOrExecutionImports(t *testing.T) {
	// Production source must not import CLI/LSP/rule/config packages, os/exec,
	// or network packages; static-only boundary.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{
		`"internal/cli"`, `"internal/lsp"`, `"internal/lint"`, `"internal/analysis"`,
		`"internal/format"`, `"internal/config"`, `"net"`, `"net/http"`, `"os/exec"`, `"plugin"`, `"os"`,
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, bad := range forbidden {
			if strings.Contains(text, bad) {
				t.Errorf("%s imports forbidden boundary package %s", name, bad)
			}
		}
	}
}

func TestConcurrentReadImmutability(t *testing.T) {
	set, _, _ := buildFixtureSet(t)
	ga, _ := set.SnapshotForRoot(fixturePrefix + "/workspace/game-a")
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 20; j++ {
				_ = ga.Coverage()
				_ = ga.Files()
				_ = ga.Metadata()
				_ = ga.Entity("Game::Runner")
				_ = ga.Definitions("Reopened")
				_ = ga.Locations("Reopened")
				_ = ga.References("DR.read_file")
				_ = ga.SearchSymbols(SymbolSearchQuery{Query: "Game"})
				_ = ga.DocumentSymbols(mustFileIDNoT(ga, "app/main.rb"))
				_ = ga.EnclosingScope(mustFileIDNoT(ga, "app/main.rb"), 450)
				_ = ga.RenderTargets()
				_ = ga.RenderTargetSkips()
				_ = ga.Ambiguities()
				_ = ga.RBSJoin("Array#length")
				_ = ga.MetadataJoin("GTK::Outputs#shader")
				_ = ga.TypeJoin("ExternalBase#initialize")
				_ = ga.HLSLJoin()
				_ = ga.ConfigJoin("game_metadata", "devid")
				_ = ga.FallbackEntity("DR.read_file")
				_ = ga.Capabilities()
			}
		}()
	}
	close(start)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("concurrent readers timed out")
	}
}

func mustFileIDNoT(snap *IndexSnapshot, path string) workspace.FileID {
	for _, f := range snap.files {
		if f.ID.Path == path {
			return f.ID
		}
	}
	return workspace.FileID{}
}

func mustFileID(t *testing.T, snap *IndexSnapshot, path string) workspace.FileID {
	t.Helper()
	id := mustFileIDNoT(snap, path)
	if id.Path == "" {
		t.Fatalf("no file %q in snapshot", path)
	}
	return id
}

type cancelAfterChecksCtx struct {
	context.Context
	remaining int32
}

func (c *cancelAfterChecksCtx) Err() error {
	if atomic.AddInt32(&c.remaining, -1) < 0 {
		return context.Canceled
	}
	return nil
}

func TestFinalizeSnapshotHonorsCancellation(t *testing.T) {
	parts := snapshotParts{ctx: context.Background(), root: "/cancel/ws/game", scopeKind: workspace.ScopeGameRoot, contextStatus: ContextFullProject}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	parts.ctx = cctx
	if _, err := finalizeSnapshot(parts); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled finalize err = %v", err)
	}
	// Cancel after initial checks, during sort/index/fingerprint stages.
	parts.ctx = &cancelAfterChecksCtx{Context: context.Background(), remaining: 3}
	if _, err := finalizeSnapshot(parts); !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-finalize canceled err = %v", err)
	}
}

func TestDynamicClassMembersNotDefinitive(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddDir("/dynws")
	fsys.AddDir("/dynws/game")
	fsys.AddFile("/dynws/game/app/main.rb", `class Root
  def build
    class InMethod
      def member; 1; end
    end
    module InMethodModule
      def member2; 2; end
    end
  end
end
`)
	set, err := BuildWorkspace(context.Background(), fsys, "/dynws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	for _, id := range []string{"Root::InMethod", "Root::InMethod#member", "Root::InMethodModule", "Root::InMethodModule#member2"} {
		if snap.Entity(id).HasSymbol {
			t.Fatalf("dynamic class/module member fabricated as definitive symbol: %s", id)
		}
	}
	ambs := snap.Ambiguities()
	seen := map[string]bool{}
	for _, a := range ambs {
		if a.Status == StatusDynamic {
			seen[a.ID] = true
			if a.ID == "" {
				seen[a.Kind] = true
			}
		}
	}
	for _, want := range []string{"Root::InMethod", "Root::InMethod#member", "Root::InMethodModule", "Root::InMethodModule#member2"} {
		if !seen[want] {
			t.Fatalf("missing dynamic ambiguity for %s: %+v", want, ambs)
		}
	}
}

func TestAmbiguousSimpleNameAggregatesWithoutWinner(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddDir("/ambws")
	fsys.AddDir("/ambws/game")
	fsys.AddFile("/ambws/game/app/main.rb", `class Alpha
  def run
    Twin.new
  end
end
class Beta
  def run
    Twin.new
  end
end
module One
  class Twin; end
end
module Two
  class Twin; end
end
`)
	set, err := BuildWorkspace(context.Background(), fsys, "/ambws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	ent := snap.Entity("Twin")
	if !ent.Found || ent.HasSymbol || ent.Status != StatusAmbiguous || len(ent.Aliases) != 2 || len(ent.Declarations) != 2 {
		t.Fatalf("ambiguous entity = %+v", ent)
	}
	if ent.Aliases[0] != "One::Twin" || ent.Aliases[1] != "Two::Twin" {
		t.Fatalf("candidate ids = %v", ent.Aliases)
	}
	defs := snap.Definitions("Twin")
	if !defs.Found || defs.Status != StatusAmbiguous || len(defs.Declarations) != 2 {
		t.Fatalf("ambiguous definitions = %+v", defs)
	}
	locs := snap.Locations("Twin")
	if !locs.Found || locs.Status != StatusAmbiguous || locs.Total != 2 || len(locs.Locations) != 2 {
		t.Fatalf("ambiguous locations = %+v", locs)
	}
	// No reference fabricated toward either ambiguous candidate.
	if refs := snap.References("Twin"); !refs.Found || refs.Status != StatusAmbiguous || len(refs.References) != 0 {
		t.Fatalf("ambiguous references = %+v", refs)
	}
}

func TestEmptyWorkspaceFallbackContextIsExplicitlyPartial(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddDir("/empty")
	set, err := BuildWorkspace(context.Background(), fsys, "/empty", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	if set.SnapshotCount() != 1 {
		t.Fatalf("snapshots = %d", set.SnapshotCount())
	}
	snap := set.Snapshots()[0]
	if snap.ContextStatus() != ContextWorkspaceFallback || !snap.Partial() || !snap.Capabilities().MetadataJoins {
		t.Fatalf("empty fallback snapshot = ctx:%s partial:%v caps:%+v", snap.ContextStatus(), snap.Partial(), snap.Capabilities())
	}
	if snap.Entity("Array").HasSymbol {
		t.Fatal("empty fallback fabricated project/profile declarations")
	}
	if fb := snap.FallbackEntity("DR.read_file"); !fb.Found || !fb.Eligible {
		t.Fatalf("empty fallback lost metadata fallback intelligence: %+v", fb)
	}
	if fs := snap.FileByPath("app/main.rb"); fs.Found {
		t.Fatalf("empty fallback found file: %+v", fs)
	}
}

func TestConflictingDeclarationsAggregateWithoutWinner(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddDir("/confws")
	fsys.AddDir("/confws/game")
	fsys.AddDir("/confws/game/app")
	fsys.AddDir("/confws/game/sig")
	fsys.AddFile("/confws/game/app/main.rb", "class SuperA; end\nclass SuperB; end\nclass TargetA; end\nclass TargetB; end\nclass Clash < SuperA\nend\n")
	fsys.AddFile("/confws/game/sig/conf.rbs", `class Clash < SuperB
end
class AliasClash = TargetA
class AliasClash = TargetB
class Both
  def m; end
end
`)
	env, err := typecheck.Build(context.Background(), typecheck.Options{
		ProfileID: "dragonruby-7.25",
		RBSFiles: []typecheck.File{{Path: "sig/conf.rbs", Content: []byte(`class Clash < SuperB
end
class AliasClash = TargetA
class AliasClash = TargetB
class Both
  def m; end
end
`)}},
		RubyFiles: []typecheck.File{{Path: "app/main.rb", Content: []byte("class SuperA; end\nclass SuperB; end\nclass TargetA; end\nclass TargetB; end\nclass Clash < SuperA\nend\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	set, err := BuildWorkspace(context.Background(), fsys, "/confws", Options{SkipBundledSignatures: true, TypeEnvironment: env})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	clash := snap.Entity("Clash")
	if !clash.HasSymbol || clash.Status != StatusAmbiguous || !clash.Symbol.Conflicting || clash.Symbol.Superclass != "" {
		t.Fatalf("conflicting superclass symbol = %+v (status %s)", clash.Symbol, clash.Status)
	}
	if len(clash.Symbol.Declarations) != 2 {
		t.Fatalf("conflicting declarations = %+v", clash.Symbol.Declarations)
	}
	targets := map[string]bool{}
	for _, rel := range snap.Relations("Clash") {
		if rel.Kind == RelationSuperclass {
			targets[rel.TargetID] = true
		}
	}
	if !targets["SuperA"] || !targets["SuperB"] {
		t.Fatalf("conflicting superclass relations = %+v", snap.Relations("Clash"))
	}
	aliased := snap.Entity("AliasClash")
	if !aliased.HasSymbol || aliased.Status != StatusAmbiguous || !aliased.Symbol.Conflicting || aliased.Symbol.AliasTarget != "" {
		t.Fatalf("conflicting alias symbol = %+v", aliased.Symbol)
	}
	// F15 immutable environment remains queryable (including its diagnostics)
	// without F19 re-running inference or merging type diagnostics into snapshot
	// parse diagnostics.
	gotEnv, ok := snap.TypeEnvironment()
	if !ok || gotEnv != env || len(gotEnv.Diagnostics()) == 0 {
		t.Fatalf("F15 environment not preserved: ok=%v diags=%v", ok, gotEnv.Diagnostics())
	}
}

func TestFixtureTraversalAndInsertionOrderIndependence(t *testing.T) {
	files := loadFixtureTree(t)
	opts := fixtureOptions(t, files)
	fs1 := fixtureFS(files)
	fs2 := workspace.NewMapFS()
	for _, d := range []string{fixturePrefix, fixturePrefix + "/workspace", fixturePrefix + "/workspace/game-a", fixturePrefix + "/workspace/game-a/nested", fixturePrefix + "/workspace/game-b", fixturePrefix + "/workspace/fallback"} {
		fs2.AddDir(d)
	}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	for i := len(keys) - 1; i >= 0; i-- {
		k := keys[i]
		fs2.AddFile(fixturePrefix+"/"+k, string(files[k]))
	}
	set1, err := BuildWorkspace(context.Background(), fs1, fixturePrefix+"/workspace", opts)
	if err != nil {
		t.Fatal(err)
	}
	set2, err := BuildWorkspace(context.Background(), fs2, fixturePrefix+"/workspace", opts)
	if err != nil {
		t.Fatal(err)
	}
	if set1.Revision() != set2.Revision() || set1.SnapshotCount() != set2.SnapshotCount() {
		t.Fatalf("order-dependent set revision: %s vs %s", set1.Revision(), set2.Revision())
	}
	for i := range set1.Snapshots() {
		a, b := set1.Snapshots()[i], set2.Snapshots()[i]
		if a.Root() != b.Root() || a.Fingerprint() != b.Fingerprint() ||
			!reflect.DeepEqual(a.Coverage(), b.Coverage()) || !reflect.DeepEqual(a.Files(), b.Files()) {
			t.Fatalf("order-dependent snapshot %s: %s vs %s", a.Root(), a.Fingerprint(), b.Fingerprint())
		}
	}
}

func TestEnclosingScopeLexicalLocalsAndBlocks(t *testing.T) {
	src := `class Lex
  def one(param)
    outer = 1
    [1].each do |blk|
      inner = blk
    end
    param
  end

  def two
    other = 2
  end
end
`
	fsys := workspace.NewMapFS()
	fsys.AddDir("/lexws")
	fsys.AddDir("/lexws/game")
	fsys.AddDir("/lexws/game/app")
	fsys.AddFile("/lexws/game/app/main.rb", src)
	set, err := BuildWorkspace(context.Background(), fsys, "/lexws", Options{SkipBundledSignatures: true})
	if err != nil {
		t.Fatal(err)
	}
	snap := set.Snapshots()[0]
	fileID := mustFileID(t, snap, "app/main.rb")
	names := func(offset int) []string {
		t.Helper()
		res := snap.EnclosingScope(fileID, offset)
		var out []string
		for _, lb := range res.LocalBindings {
			out = append(out, lb.Name)
		}
		sort.Strings(out)
		return out
	}
	if got := names(strings.Index(src, "outer =") - 1); !reflect.DeepEqual(got, []string{"param"}) {
		t.Fatalf("before outer locals = %v", got)
	}
	if got := names(strings.Index(src, "inner = blk")); !reflect.DeepEqual(got, []string{"blk", "inner", "outer", "param"}) {
		t.Fatalf("inside block locals = %v", got)
	}
	if got := names(strings.Index(src, "    param\n") + len("    par")); !reflect.DeepEqual(got, []string{"outer", "param"}) {
		t.Fatalf("after block locals = %v", got)
	}
	if got := names(strings.Index(src, "other = 2")); !reflect.DeepEqual(got, []string{"other"}) {
		t.Fatalf("second method locals = %v", got)
	}
	if got := names(strings.Index(src, "def two")); len(got) != 0 {
		t.Fatalf("class-body locals leaked = %v", got)
	}
}
