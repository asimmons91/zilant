package loadgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/workspace"
)

func benchmarkLoadGraphProjectFiles() map[string]string {
	var main strings.Builder
	main.WriteString("# synthetic ~1000-line multi-file DragonRuby benchmark fixture (original MIT)\n")
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&main, "require 'app/part%02d'\n", i)
	}
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&main, "require_relative 'part%02d'\n", i%12)
	}
	files := map[string]string{"/ws/game/app/main.rb": main.String()}
	for i := 0; i < 12; i++ {
		var b strings.Builder
		fmt.Fprintf(&b, "# synthetic part %02d (original MIT)\n", i)
		fmt.Fprintf(&b, "class BenchPart%02d\n", i)
		lines := 2
		for j := 0; lines < 84; j++ {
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
		files[fmt.Sprintf("/ws/game/app/part%02d.rb", i)] = b.String()
	}
	return files
}

func benchmarkLoadGraphWorkspace(b *testing.B) (*workspace.MapFS, workspace.Snapshot) {
	b.Helper()
	files := benchmarkLoadGraphProjectFiles()
	fsys := workspace.NewMapFS()
	for i := 0; i < 12; i++ {
		p := fmt.Sprintf("/ws/game/app/part%02d.rb", i)
		fsys.AddFile(p, files[p])
	}
	fsys.AddFile("/ws/game/app/main.rb", files["/ws/game/app/main.rb"])
	ws, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{})
	if err != nil {
		b.Fatal(err)
	}
	return fsys, ws
}

func TestBenchmarkLoadGraphFixtureShape(t *testing.T) {
	files := benchmarkLoadGraphProjectFiles()
	lines := 0
	for _, src := range files {
		lines += strings.Count(src, "\n")
	}
	if len(files) != 13 || lines < 950 || lines > 1250 {
		t.Fatalf("benchmark fixture shape = %d files %d lines", len(files), lines)
	}
	fsys, ws := benchmarkLoadGraphWorkspace(&testing.B{})
	snap, err := Build(context.Background(), fsys, ws, Options{})
	if err != nil {
		t.Fatal(err)
	}
	g := snap.Graphs()[0]
	if !g.BootRoot().HasSelected || len(g.BootReachable()) != 13 {
		t.Fatalf("benchmark graph reachable=%d boot=%+v", len(g.BootReachable()), g.BootRoot())
	}
}

func BenchmarkLoadGraphBuild1000Line(b *testing.B) {
	fsys, ws := benchmarkLoadGraphWorkspace(b)
	opts := Options{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap, err := Build(context.Background(), fsys, ws, opts)
		if err != nil || snap.GraphCount() != 1 || len(snap.Graphs()[0].BootReachable()) != 13 {
			b.Fatalf("build failed/fixture changed: err=%v", err)
		}
	}
}

func BenchmarkLoadGraphUpdate1000Line(b *testing.B) {
	fsys, ws := benchmarkLoadGraphWorkspace(b)
	ctx := context.Background()
	mgr := NewManager(fsys, Options{})
	if _, err := mgr.Build(ctx, ws); err != nil {
		b.Fatal(err)
	}
	changed := "/ws/game/app/part00.rb"
	base, _ := fsys.ReadFile(changed)
	events := []workspace.Event{{Kind: workspace.EventFileModified, Path: changed, Scope: string(workspace.ScopeGameRoot)}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		content := append(append([]byte(nil), base...), []byte(fmt.Sprintf("# update %d\n", i))...)
		fsys.SetFile(changed, string(content))
		wsNext, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{})
		if err != nil {
			b.Fatal(err)
		}
		snap, _, err := mgr.Update(ctx, wsNext, events)
		if err != nil || snap.GraphCount() != 1 {
			b.Fatalf("update failed: %v", err)
		}
	}
}

func BenchmarkRequireResolve(b *testing.B) {
	indexed := []string{"app/foo.rb", "app/foo.rbc", "lib/bar.rb", "app/sub/x.rb"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := ResolveRequire("app/foo", CalleeRequire, "", indexed)
		if res.Status != TargetCompiledTarget {
			b.Fatalf("unexpected resolution: %+v", res)
		}
	}
}

func TestCommittedLoadGraphBenchmarkBaselines(t *testing.T) {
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
		"github.com/asimmons91/zilant/internal/loadgraph/BenchmarkLoadGraphBuild1000Line":  "loadgraph-1000-line-multi-file",
		"github.com/asimmons91/zilant/internal/loadgraph/BenchmarkLoadGraphUpdate1000Line": "loadgraph-1000-line-multi-file-update",
		"github.com/asimmons91/zilant/internal/loadgraph/BenchmarkRequireResolve":          "loadgraph-require-resolve",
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
			t.Errorf("missing committed F18 benchmark baseline %s", id)
		}
	}
}
