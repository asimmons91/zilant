package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommittedParserBenchmarkBaselinesAndEnvelope(t *testing.T) {
	path := filepath.Join("..", "..", "benchmarks", "baselines.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		SchemaVersion int `json:"schemaVersion"`
		Baselines     []struct {
			ID           string  `json:"id"`
			Fixture      string  `json:"fixture"`
			GOOS         string  `json:"goos"`
			GOARCH       string  `json:"goarch"`
			GoVersion    string  `json:"goVersion"`
			RunnerClass  string  `json:"runnerClass"`
			NsPerOp      float64 `json:"nsPerOp"`
			BytesPerOp   float64 `json:"bytesPerOp"`
			AllocsPerOp  float64 `json:"allocsPerOp"`
			Samples      int     `json:"samples"`
			TolerancePct float64 `json:"tolerancePct"`
			MemoryGated  bool    `json:"memoryGated"`
			Provisional  bool    `json:"provisional"`
		} `json:"baselines"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 1 || len(doc.Baselines) < 3 {
		t.Fatalf("baseline doc = %+v", doc)
	}
	seen := map[string]bool{}
	for _, bl := range doc.Baselines {
		seen[bl.ID] = true
		if bl.GOOS != "linux" || bl.GOARCH != "amd64" || bl.GoVersion != "go1.27.5" {
			t.Errorf("baseline platform provenance = %+v", bl)
		}
		isM1Parser := strings.Contains(bl.ID, "/BenchmarkParse")
		isM2RBS := strings.Contains(bl.ID, "/BenchmarkRBS")
		isM2Types := strings.Contains(bl.ID, "/internal/typecheck/Benchmark") || strings.Contains(bl.ID, "/internal/cli/Benchmark")
		isF18LoadGraph := strings.Contains(bl.ID, "/internal/loadgraph/Benchmark")
		isF19Index := strings.Contains(bl.ID, "/internal/index/Benchmark")
		if !isM1Parser && !isM2RBS && !isM2Types && !isF18LoadGraph && !isF19Index {
			t.Errorf("baseline id should be canonical benchmark name: %s", bl.ID)
		}
		if strings.HasSuffix(bl.ID, "-16") {
			t.Errorf("baseline id should not include CPU suffix: %s", bl.ID)
		}
		if isM1Parser && (bl.RunnerClass != "github-actions-linux-amd64" || bl.Provisional) {
			t.Errorf("M1 baseline platform/gate provenance = %+v", bl)
		}
		if isM2RBS || isM2Types || isF18LoadGraph || isF19Index {
			switch bl.RunnerClass {
			case "local-dev-linux-amd64":
				if !bl.Provisional {
					t.Errorf("local-dev M2 baseline must remain provisional: %+v", bl)
				}
			case "github-actions-linux-amd64":
				if bl.Provisional {
					t.Errorf("CI M2 baseline should be stable: %+v", bl)
				}
			default:
				t.Errorf("M2 baseline runner class = %+v", bl)
			}
		}
		if bl.Samples < 5 || bl.TolerancePct != 20 || !bl.MemoryGated {
			t.Errorf("baseline gate policy = %+v", bl)
		}
		if bl.NsPerOp <= 0 || bl.BytesPerOp <= 0 || bl.AllocsPerOp <= 0 {
			t.Errorf("baseline metrics = %+v", bl)
		}
	}
	for _, name := range []string{"BenchmarkRBSParse1000Line", "BenchmarkRBSParseLargeFlat", "BenchmarkRBSParseMalformedRecovery", "BenchmarkRBSInlineExtract"} {
		id := "github.com/asimmons91/zilant/internal/rbsparser/" + name
		if name == "BenchmarkRBSInlineExtract" {
			id = "github.com/asimmons91/zilant/internal/inlinerbs/" + name
		}
		if !seen[id] {
			t.Errorf("missing RBS baseline %s", id)
		}
	}
	for _, name := range []string{"BenchmarkEnvironmentBuildProjectRBSInline", "BenchmarkTypeCheck1000LineRuby"} {
		id := "github.com/asimmons91/zilant/internal/typecheck/" + name
		if !seen[id] {
			t.Errorf("missing F15 typecheck baseline %s", id)
		}
	}
	if id := "github.com/asimmons91/zilant/internal/cli/BenchmarkLintWithTypeDiagnostics1000Lines"; !seen[id] {
		t.Errorf("missing F15 combined lint baseline %s", id)
	}
	for _, name := range []string{"BenchmarkLoadGraphBuild1000Line", "BenchmarkLoadGraphUpdate1000Line", "BenchmarkRequireResolve"} {
		if id := "github.com/asimmons91/zilant/internal/loadgraph/" + name; !seen[id] {
			t.Errorf("missing F18 loadgraph baseline %s", id)
		}
	}
	for _, name := range []string{
		"BenchmarkIndexBuild1000Line", "BenchmarkIndexUpdate1000Line",
		"BenchmarkIndexSyntaxUpdate1000Line", "BenchmarkIndexQueryLookup",
		"BenchmarkIndexQueryReferences", "BenchmarkIndexQueryDocumentSymbols",
		"BenchmarkIndexQueryJoins",
	} {
		if id := "github.com/asimmons91/zilant/internal/index/" + name; !seen[id] {
			t.Errorf("missing F19 index baseline %s", id)
		}
	}
	for _, name := range []string{"BenchmarkParse1000Line", "BenchmarkParseLargeFlat", "BenchmarkParseMalformedRecovery"} {
		id := "github.com/asimmons91/zilant/internal/parser/" + name
		if !seen[id] {
			t.Errorf("missing baseline %s", id)
		}
		if name == "BenchmarkParse1000Line" {
			for _, bl := range doc.Baselines {
				if bl.ID == id && bl.NsPerOp > 30e6 {
					t.Errorf("1000-line baseline %v ns exceeds 30 ms envelope", bl.NsPerOp)
				}
			}
		}
	}
	// Near-linear large-flat scaling envelope (10x lines vs ~1000-line fixture).
	var ns1000, nsLarge float64
	for _, bl := range doc.Baselines {
		switch bl.ID {
		case "github.com/asimmons91/zilant/internal/parser/BenchmarkParse1000Line":
			ns1000 = bl.NsPerOp
		case "github.com/asimmons91/zilant/internal/parser/BenchmarkParseLargeFlat":
			nsLarge = bl.NsPerOp
		}
	}
	if ns1000 <= 0 || nsLarge/ns1000 > 25 {
		t.Fatalf("large-flat scaling ratio = %.2f (1000=%v large=%v)", nsLarge/ns1000, ns1000, nsLarge)
	}
}
