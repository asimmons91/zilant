package index

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/workspace"
)

func fuzzIndexOptions() Options {
	return Options{
		SkipBundledSignatures: true,
		Parser: parser.Options{
			MaxInputBytes: 8 << 10, MaxNestingDepth: 16,
			MaxTokens: 4096, MaxDiagnostics: 20, MaxErrors: 20,
		},
		MaxFiles: 24, MaxTotalBytes: 128 << 10, MaxSymbols: 1000,
		MaxDeclarations: 1000, MaxReferences: 1000, MaxRelations: 500,
		MaxDiagnostics: 30, MaxNestingDepth: 24, MaxQueryResults: 50,
		MaxRenderTargets: 100, ConfigRBSPaths: []string{"custom/*.rbs"},
	}
}

func fuzzIndexFS(mainSrc, helperSrc, rbsSrc, extraSrc string, mode uint8) *workspace.MapFS {
	fsys := workspace.NewMapFS()
	fsys.AddDir("/fuzz")
	fsys.AddDir("/fuzz/ws")
	for _, d := range []string{"game-a", "game-a/app", "game-a/sig", "game-a/custom", "game-a/tests", "game-a/nested/app", "game-b/app"} {
		fsys.AddDir("/fuzz/ws/" + d)
	}
	fsys.AddFile("/fuzz/ws/game-a/app/main.rb", mainSrc)
	fsys.AddFile("/fuzz/ws/game-a/app/helper.rb", helperSrc)
	fsys.AddFile("/fuzz/ws/game-a/sig/game.rbs", rbsSrc)
	fsys.AddFile("/fuzz/ws/game-a/custom/extra.rbs", extraSrc)
	fsys.AddFile("/fuzz/ws/game-a/app/repl.rb", "class ReplFuzz\n  def repl; 1; end\nend\n")
	fsys.AddFile("/fuzz/ws/game-a/tests/foo_tests.rb", "require_relative '../app/helper'\nclass FuzzTest\n  def ok; true; end\nend\n")
	if mode&8 != 0 {
		fsys.AddFile("/fuzz/ws/game-a/app/main.rbc", "compiled")
	}
	if mode&16 != 0 {
		fsys.AddFile("/fuzz/ws/game-a/nested/app/main.rb", "class NestedFuzz\n  def nested; 2; end\nend\n")
	}
	if mode&32 != 0 {
		fsys.AddFile("/fuzz/ws/game-b/app/main.rb", "class OtherFuzz\n  def other; 3; end\nend\n")
	}
	return fsys
}

func FuzzIndex(f *testing.F) {
	type seed struct {
		mainSrc, helperSrc, rbsSrc, extraSrc string
		mode                                 uint8
	}
	seeds := []seed{
		{
			mainSrc:   "require_relative 'helper'\nmodule M\n  class C < Base\n    include Mix\n    attr_reader :name\n    def run(x)\n      helper = Helper.new\n      outputs[:scene] = []\n      args.outputs[:scene] << 1\n      outputs[\"str\"]\n      outputs[:scene, :extra]\n    end\n  end\nend\n",
			helperSrc: "# rbs_inline: enabled\nclass Helper\n  #: (String) -> Integer\n  def work(v)\n    v.length\n  end\n  attr_reader :plain\nend\n",
			rbsSrc:    "class Helper\n  def work: (String) -> Integer\nend\ntype pair = [Integer, String]\n$glob: Integer\n",
			extraSrc:  "class Extra\n  def call: () -> void\nend\n",
			mode:      0,
		},
		{
			mainSrc:   "\xef\xbb\xbfclass Bom\r\n  def run\r\n    args.outputs[:bom] = []\r\n  end\r\nend\r\n",
			helperSrc: "class Dyn\n  define_method(:made) { 1 }\n  class_eval do\n    def inner; 2; end\n  end\n  const_get(:X)\n  attr_reader dynamic_names\nend\n",
			rbsSrc:    "class Broken(\n",
			extraSrc:  "interface _I\n  def x: () -> void\nend\n",
			mode:      1 | 2 | 4,
		},
		{
			mainSrc:   "class Bad\n  \xff\nend\n",
			helperSrc: "class X\n  def y(\n",
			rbsSrc:    "class Good\nend\nclass \n",
			extraSrc:  "\xff",
			mode:      4 | 8 | 16 | 32,
		},
		{
			mainSrc:   strings.Repeat("(", 80) + "1" + strings.Repeat(")", 80),
			helperSrc: "class Empty\n  module_function\n  def unit(x); x; end\n  alias_method :u, :unit\nend\n",
			rbsSrc:    "",
			extraSrc:  "",
			mode:      1 | 4,
		},
		{
			mainSrc:   "",
			helperSrc: "",
			rbsSrc:    "",
			extraSrc:  "",
			mode:      0,
		},
	}
	for _, s := range seeds {
		f.Add(s.mainSrc, s.helperSrc, s.rbsSrc, s.extraSrc, s.mode)
	}
	f.Fuzz(func(t *testing.T, mainSrc, helperSrc, rbsSrc, extraSrc string, mode uint8) {
		opts := fuzzIndexOptions()
		if mode&4 != 0 {
			opts.MaxFiles = 2
			opts.MaxSymbols = 3
			opts.MaxReferences = 3
			opts.MaxRenderTargets = 2
			opts.MaxQueryResults = 2
		}
		fsys := fuzzIndexFS(mainSrc, helperSrc, rbsSrc, extraSrc, mode)
		ctx := context.Background()
		if mode&64 != 0 {
			cctx, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := BuildWorkspace(cctx, fsys, "/fuzz/ws", opts); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled build err = %v", err)
			}
			return
		}
		set, err := BuildWorkspace(ctx, fsys, "/fuzz/ws", opts)
		if err != nil {
			t.Fatalf("build workspace: %v", err)
		}
		if set.SnapshotCount() == 0 {
			t.Fatal("empty snapshot set")
		}
		// Deterministic repeated build and canonical ordering.
		set2, err := BuildWorkspace(ctx, fuzzIndexFS(mainSrc, helperSrc, rbsSrc, extraSrc, mode), "/fuzz/ws", opts)
		if err != nil {
			t.Fatalf("repeat build: %v", err)
		}
		if set.Revision() != set2.Revision() {
			t.Fatalf("nondeterministic set revision: %s vs %s", set.Revision(), set2.Revision())
		}
		for i, snap := range set.Snapshots() {
			verifyFuzzSnapshot(t, snap, mode, mainSrc, helperSrc, rbsSrc, extraSrc)
			other := set2.Snapshots()[i]
			if snap.Fingerprint() != other.Fingerprint() {
				t.Fatalf("nondeterministic fingerprint: %s vs %s", snap.Fingerprint(), other.Fingerprint())
			}
		}
		if mode&1 != 0 {
			// Incremental update equivalence and stale rejection.
			ws, err := workspace.BuildSnapshot(fsys, "/fuzz/ws", workspace.DiscoveryOptions{})
			if err != nil {
				t.Fatal(err)
			}
			lg, err := loadgraph.Build(ctx, fsys, ws, loadgraph.Options{
				Parser: opts.Parser, ExplicitTests: []string{"tests/foo_tests.rb"},
				MaxFiles: 24, MaxCalls: 100, MaxEdges: 100, MaxReachabilityDepth: 16, MaxParseErrors: 10,
			})
			if err != nil {
				t.Fatal(err)
			}
			mgr := NewManager(opts)
			prev, err := mgr.Build(ctx, fsys, ws, lg)
			if err != nil {
				t.Fatal(err)
			}
			oldMeta := prev.Snapshots()[0].Meta()
			updatedHelper := helperSrc + "\nclass FuzzAdded\n  def added; 1; end\nend\n"
			fsys.SetFile("/fuzz/ws/game-a/app/helper.rb", updatedHelper)
			ws2, err := workspace.BuildSnapshot(fsys, "/fuzz/ws", workspace.DiscoveryOptions{})
			if err != nil {
				t.Fatal(err)
			}
			lg2, err := loadgraph.Build(ctx, fsys, ws2, loadgraph.Options{
				Parser: opts.Parser, ExplicitTests: []string{"tests/foo_tests.rb"},
				MaxFiles: 24, MaxCalls: 100, MaxEdges: 100, MaxReachabilityDepth: 16, MaxParseErrors: 10,
			})
			if err != nil {
				t.Fatal(err)
			}
			next, _, err := mgr.Update(ctx, fsys, ws2, lg2, []workspace.Event{{
				Kind: workspace.EventFileModified, Path: "/fuzz/ws/game-a/app/helper.rb",
			}})
			if err != nil {
				t.Fatal(err)
			}
			if mgr.EnsureCurrent(oldMeta.Revision, oldMeta.Generation) == nil {
				t.Fatal("stale result accepted after incremental update")
			}
			fresh, err := Build(ctx, fsys, ws2, lg2, opts)
			if err != nil {
				t.Fatal(err)
			}
			if next.Revision() != fresh.Revision() {
				t.Fatalf("incremental update revision %s != fresh %s", next.Revision(), fresh.Revision())
			}
			for i := range next.Snapshots() {
				if next.Snapshots()[i].Fingerprint() != fresh.Snapshots()[i].Fingerprint() {
					t.Fatal("incremental snapshot not equivalent to fresh build")
				}
			}
			// Queries must remain safe on the updated snapshot.
			for _, snap := range next.Snapshots() {
				verifyFuzzQueries(t, snap)
			}
		}
	})
}

func verifyFuzzSnapshot(t *testing.T, snap *IndexSnapshot, mode uint8, mainSrc, helperSrc, rbsSrc, extraSrc string) {
	t.Helper()
	if snap.Revision() == "" || snap.Fingerprint() == "" || snap.ProfileID() == "" {
		t.Fatal("missing snapshot metadata")
	}
	if err := snap.EnsureCurrent(snap.Revision(), snap.Generation()); err != nil {
		t.Fatal(err)
	}
	// Files sorted by canonical ID.
	files := snap.Files()
	for i := 1; i < len(files); i++ {
		if files[i-1].ID.String() > files[i].ID.String() {
			t.Fatalf("files not sorted at %d", i)
		}
	}
	// Symbols sorted, canonical, unique, spans valid.
	for i, sym := range snap.symbols {
		if i > 0 && snap.symbols[i-1].ID >= sym.ID {
			t.Fatalf("symbols not strictly sorted at %d", i)
		}
		if err := ValidateSymbolID(sym.ID); err != nil {
			t.Fatalf("invalid canonical ID %q: %v", sym.ID, err)
		}
		for _, d := range sym.Declarations {
			if d.Location.Span.Start < 0 || d.Location.Span.End < d.Location.Span.Start {
				t.Fatalf("invalid declaration span: %+v", d.Location)
			}
			srcLen := -1
			if d.Location.FileID.Scope.Root == "/fuzz/ws/game-a" {
				srcLen = fuzzSourceLen(d.Location.FileID.Path, mainSrc, helperSrc, rbsSrc, extraSrc)
			}
			if srcLen >= 0 && d.Location.Span.End > srcLen {
				t.Fatalf("declaration span beyond source: path=%s %+v len=%d sym=%s src=%s", d.Location.Path, d.Location.Span, srcLen, sym.ID, d.Source)
			}
		}
	}
	for _, ref := range snap.references {
		if ref.Location.Span.Start < 0 || ref.Location.Span.End < ref.Location.Span.Start {
			t.Fatalf("invalid reference span: %+v", ref.Location)
		}
		if (ref.Status == RefDynamic || ref.Status == RefUnknown) && ref.TargetID != "" {
			t.Fatalf("dynamic/unknown reference fabricated target: %+v", ref)
		}
		srcLen := -1
		if ref.Location.FileID.Scope.Root == "/fuzz/ws/game-a" {
			srcLen = fuzzSourceLen(ref.Location.FileID.Path, mainSrc, helperSrc, rbsSrc, extraSrc)
		}
		if srcLen >= 0 && ref.Location.Span.End > srcLen {
			t.Fatalf("reference span beyond source: %+v len=%d", ref.Location.Span, srcLen)
		}
	}
	// References sorted deterministically.
	for i := 1; i < len(snap.references); i++ {
		a, b := snap.references[i-1], snap.references[i]
		if locationLess(b.Location, a.Location) {
			t.Fatalf("references not sorted at %d", i)
		}
	}
	// Render targets are static, canonical, with valid occurrence IDs.
	for _, rt := range snap.RenderTargets() {
		if rt.Name == "" || rt.ID != CanonicalRenderTargetID(rt.Name) {
			t.Fatalf("invalid render target symbol: %+v", rt)
		}
		for _, occ := range rt.Locations {
			if occ.ID == "" || occ.Symbol != rt.Name || occ.Location.Span.Start < 0 || occ.Location.Span.End < occ.Location.Span.Start {
				t.Fatalf("invalid render target occurrence: %+v", occ)
			}
		}
	}
	// Limits and partial status coherent.
	if len(snap.Limits()) > 0 && !snap.Partial() {
		t.Fatal("limits present but snapshot not partial")
	}
	if meta := snap.Metadata(); meta.SchemaVersion != SchemaVersion || meta.Revision != snap.Revision() {
		t.Fatalf("metadata mismatch: %+v", meta)
	}
	verifyFuzzQueries(t, snap)
}

func fuzzSourceLen(path, mainSrc, helperSrc, rbsSrc, extraSrc string) int {
	switch path {
	case "app/main.rb":
		return len(mainSrc)
	case "app/helper.rb":
		return len(helperSrc)
	case "sig/game.rbs":
		return len(rbsSrc)
	case "custom/extra.rbs":
		return len(extraSrc)
	default:
		return -1
	}
}

func verifyFuzzQueries(t *testing.T, snap *IndexSnapshot) {
	t.Helper()
	_ = snap.Coverage()
	_ = snap.Capabilities()
	_ = snap.Entity("C")
	_ = snap.Definitions("C#run")
	_ = snap.Locations("C")
	_ = snap.References("C#run")
	_ = snap.SearchSymbols(SymbolSearchQuery{Query: "C", Limit: 10})
	_ = snap.DocumentSymbols(workspace.FileID{})
	_ = snap.EnclosingScope(workspace.FileID{}, 0)
	_ = snap.RenderTargets()
	_ = snap.RenderTarget("scene")
	_ = snap.RenderTarget("scene,extra")
	_ = snap.RenderTargetSkips()
	_ = snap.Ambiguities()
	j1 := snap.MetadataJoin("DR.read_file")
	j2 := snap.RBSJoin("DR.read_file")
	j3 := snap.TypeJoin("Array")
	j4 := snap.HLSLJoin()
	j5 := snap.ConfigJoin("game_metadata", "devid")
	fb := snap.FallbackEntity("DR.read_file")
	b1, _ := json.Marshal(j1)
	b2, _ := json.Marshal(j2)
	b3, _ := json.Marshal(j3)
	b4, _ := json.Marshal(j4)
	b5, _ := json.Marshal(j5)
	if len(b1) == 0 || len(b2) == 0 || len(b3) == 0 || len(b4) == 0 || len(b5) == 0 {
		t.Fatal("join serialization failed")
	}
	_ = fb
	// Same query twice produces identical result.
	ent1 := snap.Entity("C")
	ent2 := snap.Entity("C")
	if !reflect.DeepEqual(ent1, ent2) {
		t.Fatal("query nondeterministic")
	}
}
