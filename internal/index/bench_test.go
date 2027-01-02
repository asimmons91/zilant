package index

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/workspace"
)

func benchmarkIndexProjectFiles() map[string]string {
	files := map[string]string{}
	var main strings.Builder
	main.WriteString("# synthetic ~1000-line multi-file DragonRuby benchmark fixture (original MIT)\n")
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&main, "require 'app/part%02d'\n", i)
	}
	main.WriteString("require 'app/inline'\n")
	main.WriteString("class BenchGame\n  attr_reader :name\n  def initialize\n    @name = 'bench'\n  end\n  def render\n    outputs[:bench] = []\n    args.outputs[:bench] << 1\n    BenchPart00.new(1).value_00(1)\n    DR.read_file('bench.txt')\n  end\nend\n")
	files["/bench/game/app/main.rb"] = main.String()
	for i := 0; i < 10; i++ {
		var b strings.Builder
		fmt.Fprintf(&b, "# synthetic part %02d (original MIT)\n", i)
		fmt.Fprintf(&b, "class BenchPart%02d\n", i)
		b.WriteString("  attr_accessor :value\n")
		b.WriteString("  def initialize(value)\n    @value = value\n  end\n")
		lines := 8
		for j := 0; lines < 90; j++ {
			fmt.Fprintf(&b, "  def value_%02d(x)\n", j)
			fmt.Fprintf(&b, "    if x > %d\n", j)
			b.WriteString("      x + 1\n")
			b.WriteString("    else\n")
			b.WriteString("      x - 1\n")
			b.WriteString("    end\n")
			b.WriteString("  end\n")
			lines += 7
		}
		b.WriteString("end\n")
		files[fmt.Sprintf("/bench/game/app/part%02d.rb", i)] = b.String()
	}
	var rbs strings.Builder
	rbs.WriteString("# synthetic benchmark project RBS (original MIT)\n")
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&rbs, "class BenchPart%02d\n", i)
		for j := 0; j < 16; j++ {
			fmt.Fprintf(&rbs, "  def value_%02d: (Integer) -> Integer\n", j)
		}
		rbs.WriteString("end\n")
	}
	files["/bench/game/sig/bench.rbs"] = rbs.String()
	files["/bench/game/app/inline.rb"] = `# synthetic inline RBS benchmark fixture (original MIT)
# rbs_inline: enabled
class BenchInline
  #: (String) -> Integer
  def annotated(value)
    value.length
  end

  def plain(x)
    x
  end
end
`
	return files
}

func benchmarkIndexWorkspace(b *testing.B) (*workspace.MapFS, workspace.Snapshot, *loadgraph.Snapshot) {
	b.Helper()
	// Preload immutable embedded metadata/signature packs outside timed loops so
	// benchmark measurements reflect per-build/update work rather than one-time
	// process startup validation.
	if _, err := metadata.Default(); err != nil {
		b.Fatal(err)
	}
	if _, err := rbssigs.Default(); err != nil {
		b.Fatal(err)
	}
	files := benchmarkIndexProjectFiles()
	fsys := workspace.NewMapFS()
	fsys.AddDir("/bench")
	fsys.AddDir("/bench/game")
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		fsys.AddFile(k, files[k])
	}
	ws, err := workspace.BuildSnapshot(fsys, "/bench", workspace.DiscoveryOptions{})
	if err != nil {
		b.Fatal(err)
	}
	lg, err := loadgraph.Build(context.Background(), fsys, ws, loadgraph.Options{})
	if err != nil {
		b.Fatal(err)
	}
	return fsys, ws, lg
}

func sortStrings(in []string) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j] < in[j-1]; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}

func TestBenchmarkIndexFixtureShape(t *testing.T) {
	files := benchmarkIndexProjectFiles()
	rubyLines, rbsLines := 0, 0
	for path, src := range files {
		if strings.HasSuffix(path, ".rb") {
			rubyLines += strings.Count(src, "\n")
		} else {
			rbsLines += strings.Count(src, "\n")
		}
	}
	if len(files) != 13 || rubyLines < 900 || rubyLines > 1400 || rbsLines < 100 || rbsLines > 300 {
		t.Fatalf("benchmark fixture shape = %d files ruby=%d rbs=%d", len(files), rubyLines, rbsLines)
	}
	fsys, ws, lg := benchmarkIndexWorkspace(&testing.B{})
	set, err := Build(context.Background(), fsys, ws, lg, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if set.SnapshotCount() != 1 {
		t.Fatalf("snapshots = %d", set.SnapshotCount())
	}
	snap := set.Snapshots()[0]
	if !snap.Entity("BenchGame#render").HasSymbol || !snap.Entity("BenchPart09#value_00").HasSymbol {
		t.Fatal("benchmark fixture symbols missing")
	}
	if rt := snap.RenderTarget("bench"); !rt.Found || len(rt.Target.Declarations) != 1 || len(rt.Target.Occurrences) != 1 {
		t.Fatalf("benchmark render target = %+v", rt)
	}
	if rj := snap.RBSJoin("BenchPart00#value_00"); !rj.Known || rj.Availability != "local" {
		t.Fatalf("benchmark project RBS join = %+v", rj)
	}
	if rj := snap.RBSJoin("Array#length"); !rj.Known || rj.Availability != "available" {
		t.Fatalf("benchmark profile RBS join = %+v", rj)
	}
}

func BenchmarkIndexBuild1000Line(b *testing.B) {
	fsys, ws, lg := benchmarkIndexWorkspace(b)
	opts := Options{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		set, err := Build(context.Background(), fsys, ws, lg, opts)
		if err != nil || set.SnapshotCount() != 1 || !set.Snapshots()[0].Entity("BenchGame#render").HasSymbol {
			b.Fatalf("build failed: %v", err)
		}
	}
}

func BenchmarkIndexUpdate1000Line(b *testing.B) {
	fsys, ws, lg := benchmarkIndexWorkspace(b)
	ctx := context.Background()
	mgr := NewManager(Options{})
	if _, err := mgr.Build(ctx, fsys, ws, lg); err != nil {
		b.Fatal(err)
	}
	changed := "/bench/game/app/part00.rb"
	base, _ := fsys.ReadFile(changed)
	events := []workspace.Event{{Kind: workspace.EventFileModified, Path: changed, Scope: string(workspace.ScopeGameRoot)}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		content := append(append([]byte(nil), base...), []byte(fmt.Sprintf("# update %d\n", i))...)
		fsys.SetFile(changed, string(content))
		set, _, err := mgr.Update(ctx, fsys, ws, lg, events)
		if err != nil || set.SnapshotCount() != 1 {
			b.Fatalf("update failed: %v", err)
		}
	}
}

func BenchmarkIndexSyntaxUpdate1000Line(b *testing.B) {
	fsys, ws, lg := benchmarkIndexWorkspace(b)
	ctx := context.Background()
	mgr := NewManager(Options{})
	if _, err := mgr.Build(ctx, fsys, ws, lg); err != nil {
		b.Fatal(err)
	}
	changed := "/bench/game/app/part00.rb"
	base, _ := fsys.ReadFile(changed)
	fileID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/bench/game"}, Path: "app/part00.rb"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		content := append(append([]byte(nil), base...), []byte(fmt.Sprintf("# syntax %d\n", i))...)
		set, err := mgr.UpdateFileSyntax(ctx, fileID, content)
		if err != nil || set.SnapshotCount() != 1 {
			b.Fatalf("syntax update failed: %v", err)
		}
	}
}

func benchmarkIndexQuerySnapshot(b *testing.B) (*IndexSnapshot, workspace.FileID) {
	b.Helper()
	fsys, ws, lg := benchmarkIndexWorkspace(b)
	set, err := Build(context.Background(), fsys, ws, lg, Options{})
	if err != nil {
		b.Fatal(err)
	}
	snap := set.Snapshots()[0]
	fileID := snap.Files()[0].ID
	for _, f := range snap.Files() {
		if f.Path == "app/part00.rb" {
			fileID = f.ID
		}
	}
	return snap, fileID
}

func BenchmarkIndexQueryLookup(b *testing.B) {
	snap, _ := benchmarkIndexQuerySnapshot(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ent := snap.Entity("BenchPart05#value_01")
		if !ent.HasSymbol || ent.Status != StatusDefinitive {
			b.Fatal("lookup failed")
		}
	}
}

func BenchmarkIndexQueryReferences(b *testing.B) {
	snap, _ := benchmarkIndexQuerySnapshot(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		refs := snap.References("BenchPart00#value_00")
		if !refs.Found {
			b.Fatal("references failed")
		}
	}
}

func BenchmarkIndexQueryDocumentSymbols(b *testing.B) {
	snap, fileID := benchmarkIndexQuerySnapshot(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc := snap.DocumentSymbols(fileID)
		if !doc.Found || len(doc.Symbols) == 0 {
			b.Fatal("document symbols failed")
		}
	}
}

func BenchmarkIndexQueryJoins(b *testing.B) {
	snap, _ := benchmarkIndexQuerySnapshot(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !snap.MetadataJoin("DR.read_file").Known {
			b.Fatal("metadata join failed")
		}
		if !snap.RBSJoin("BenchPart00#value_00").Known {
			b.Fatal("rbs join failed")
		}
		_ = snap.TypeJoin("BenchPart00#value_00")
		_ = snap.HLSLJoin()
		_ = snap.ConfigJoin("game_metadata", "devid")
	}
}

func TestCommittedIndexBenchmarkBaselines(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "benchmarks", "baselines.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		SchemaVersion int `json:"schemaVersion"`
		Baselines     []struct {
			ID          string  `json:"id"`
			Fixture     string  `json:"fixture"`
			GOOS        string  `json:"goos"`
			GOARCH      string  `json:"goarch"`
			GoVersion   string  `json:"goVersion"`
			RunnerClass string  `json:"runnerClass"`
			NsPerOp     float64 `json:"nsPerOp"`
			BytesPerOp  float64 `json:"bytesPerOp"`
			AllocsPerOp float64 `json:"allocsPerOp"`
			Samples     int     `json:"samples"`
			Tolerance   float64 `json:"tolerancePct"`
			MemoryGated bool    `json:"memoryGated"`
			Provisional bool    `json:"provisional"`
		} `json:"baselines"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"github.com/asimmons91/zilant/internal/index/BenchmarkIndexBuild1000Line":        "index-1000-line-multi-file",
		"github.com/asimmons91/zilant/internal/index/BenchmarkIndexUpdate1000Line":       "index-1000-line-multi-file-update",
		"github.com/asimmons91/zilant/internal/index/BenchmarkIndexSyntaxUpdate1000Line": "index-1000-line-syntax-update",
		"github.com/asimmons91/zilant/internal/index/BenchmarkIndexQueryLookup":          "index-query-lookup",
		"github.com/asimmons91/zilant/internal/index/BenchmarkIndexQueryReferences":      "index-query-references",
		"github.com/asimmons91/zilant/internal/index/BenchmarkIndexQueryDocumentSymbols": "index-query-document-symbols",
		"github.com/asimmons91/zilant/internal/index/BenchmarkIndexQueryJoins":           "index-query-joins",
	}
	found := map[string]bool{}
	for _, bl := range doc.Baselines {
		fixture, ok := want[bl.ID]
		if !ok {
			continue
		}
		found[bl.ID] = true
		if bl.Fixture != fixture {
			t.Errorf("baseline %s fixture = %q want %q", bl.ID, bl.Fixture, fixture)
		}
		if bl.GOOS != "linux" || bl.GOARCH != "amd64" || bl.GoVersion != "go1.27.5" {
			t.Errorf("baseline %s platform provenance = %+v", bl.ID, bl)
		}
		if bl.RunnerClass != "local-dev-linux-amd64" || !bl.Provisional {
			t.Errorf("baseline %s runner/provisional = %q/%v", bl.ID, bl.RunnerClass, bl.Provisional)
		}
		if bl.Samples < 5 || bl.Tolerance != 20 || !bl.MemoryGated {
			t.Errorf("baseline %s gate policy = %+v", bl.ID, bl)
		}
		if bl.NsPerOp <= 0 || bl.BytesPerOp <= 0 || bl.AllocsPerOp <= 0 {
			t.Errorf("baseline %s metrics = %+v", bl.ID, bl)
		}
		if strings.Contains(bl.ID, "1000Line") && bl.NsPerOp > 150e6 {
			t.Errorf("baseline %s exceeds DESIGN 1.8 150ms readiness envelope: %v ns", bl.ID, bl.NsPerOp)
		}
	}
	for id := range want {
		if !found[id] {
			t.Errorf("missing committed F19 index benchmark baseline %s", id)
		}
	}
}
