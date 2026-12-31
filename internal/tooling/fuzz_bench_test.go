package tooling

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	responses map[string]fakeResponse
	calls     []string
}

type fakeResponse struct {
	stdout []byte
	stderr []byte
	err    error
	delay  time.Duration
}

func (f *fakeRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, []byte, error) {
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	resp, ok := f.responses[key]
	if !ok {
		// Fallback by prefix for fuzz commands.
		for k, v := range f.responses {
			if strings.HasPrefix(key, k) {
				resp = v
				ok = true
				break
			}
		}
	}
	if !ok {
		return nil, []byte("unexpected command: " + key), errors.New("exit 1")
	}
	if resp.delay > 0 {
		select {
		case <-ctx.Done():
			return nil, resp.stderr, ctx.Err()
		case <-time.After(resp.delay):
		}
	}
	return resp.stdout, resp.stderr, resp.err
}

func TestDiscoverFuzzTargetsAndSmokeDefaults(t *testing.T) {
	r := &fakeRunner{responses: map[string]fakeResponse{
		"go list ./...":                                                  {stdout: []byte("example.com/m/a\nexample.com/m/b\n")},
		"go test -list ^Fuzz example.com/m/a":                            {stdout: []byte("FuzzAlpha\nFuzzBeta\nok\texample.com/m/a\t0.01s\n")},
		"go test -list ^Fuzz example.com/m/b":                            {stdout: []byte("?   \texample.com/m/b\t[no test files]\n")},
		"go test -run=^$ -fuzz=^FuzzAlpha$ -fuzztime=5s example.com/m/a": {stdout: []byte("ok")},
		"go test -run=^$ -fuzz=^FuzzBeta$ -fuzztime=5s example.com/m/a":  {stdout: []byte("ok")},
	}}
	targets, err := DiscoverFuzzTargets(context.Background(), r, "/repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 || targets[0].Name != "FuzzAlpha" || targets[1].Name != "FuzzBeta" {
		t.Fatalf("targets = %+v", targets)
	}
	report := RunFuzzSmoke(context.Background(), r, "/repo", targets, FuzzConfig{})
	if report.NoTargets || report.Failure != nil || len(report.Executed) != 2 {
		t.Fatalf("smoke report = %+v", report)
	}
	// Ensure 5s default appears in commands.
	found5s := false
	for _, c := range r.calls {
		if strings.Contains(c, "-fuzztime=5s") {
			found5s = true
		}
	}
	if !found5s {
		t.Fatalf("default fuzztime not 5s: %v", r.calls)
	}
}

func TestFuzzNoTargetsExplicitAndFailureArtifactCapture(t *testing.T) {
	report := RunFuzzSmoke(context.Background(), &fakeRunner{}, "/repo", nil, FuzzConfig{})
	if !report.NoTargets || report.Failure != nil || len(report.Executed) != 0 {
		t.Fatalf("no-target report = %+v", report)
	}
	r := &fakeRunner{responses: map[string]fakeResponse{
		"go test -run=^$ -fuzz=^FuzzCrash$ -fuzztime=5s pkg": {stderr: []byte("panic input\n"), err: errors.New("exit 2")},
	}}
	var captured string
	report = RunFuzzSmoke(context.Background(), r, "/repo", []FuzzTarget{{Package: "pkg", Name: "FuzzCrash"}}, FuzzConfig{
		CaptureArtifacts: func(dir string, target FuzzTarget, stderr []byte) (string, error) {
			captured = "artifact-" + target.Name
			return captured, nil
		},
	})
	if report.Failure == nil || report.Failure.Artifact != "artifact-FuzzCrash" || captured == "" || report.Failure.Error == "" {
		t.Fatalf("failure report = %+v", report)
	}
	// Timeout propagation: runner honors context deadline with tiny per-target timeout.
	slow := &fakeRunner{responses: map[string]fakeResponse{
		"go test -run=^$ -fuzz=^FuzzHang$ -fuzztime=5s pkg": {delay: 5 * time.Second, err: context.DeadlineExceeded},
	}}
	report = RunFuzzSmoke(context.Background(), slow, "/repo", []FuzzTarget{{Package: "pkg", Name: "FuzzHang"}}, FuzzConfig{PerTargetTimeout: 10 * time.Millisecond})
	if report.Failure == nil || !report.Failure.TimedOut {
		t.Fatalf("timeout report = %+v", report)
	}
}

func TestBenchmarkSmokeParseAndCompare(t *testing.T) {
	jsonOut := strings.Join([]string{
		`{"Action":"run","Package":"example.com/m/p","Test":"BenchmarkParse"}`,
		`{"Action":"output","Package":"example.com/m/p","Test":"BenchmarkParse","Output":"BenchmarkParse-8         1   120.5 ns/op   64 B/op   2 allocs/op\n"}`,
		`{"Action":"output","Package":"example.com/m/p","Test":"BenchmarkParse","Output":"PASS\n"}`,
	}, "\n") + "\n"
	env := BenchEnvironment{GOOS: "linux", GOARCH: "amd64", GoVersion: "go1.27.5", RunnerClass: "ci-linux"}
	samples, err := ParseBenchmarkJSON(strings.NewReader(jsonOut), env, "abc", "2026-12-30")
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 1 || samples[0].NsPerOp != 120.5 || samples[0].BytesPerOp != 64 || samples[0].AllocsPerOp != 2 || !samples[0].Provisional || samples[0].ID != "example.com/m/p/BenchmarkParse-8" {
		t.Fatalf("samples = %+v", samples)
	}
	r := &fakeRunner{responses: map[string]fakeResponse{
		"go test -run=^$ -bench=. -benchmem -benchtime=1x -json ./...": {stdout: []byte(jsonOut)},
	}}
	report, err := RunBenchSmoke(context.Background(), r, "/repo", env, "abc", "2026-12-30")
	if err != nil || !report.Provisional || len(report.Samples) != 1 || report.SchemaVersion != 1 {
		t.Fatalf("smoke report = %+v err=%v", report, err)
	}

	// Benchmark lines with SetBytes include an intermediate MB/s metric; parse
	// bytes/allocations after it as well.
	withRate := `{"Action":"output","Package":"p","Test":"BenchmarkParse","Output":"BenchmarkParse-16 1 6607263 ns/op 2.69 MB/s 11292798 B/op 63120 allocs/op\n"}` + "\n"
	rateSamples, rerr := ParseBenchmarkJSON(strings.NewReader(withRate), env, "abc", "2026-12-31")
	if rerr != nil || len(rateSamples) != 1 || rateSamples[0].NsPerOp != 6607263 || rateSamples[0].BytesPerOp != 11292798 || rateSamples[0].AllocsPerOp != 63120 {
		t.Fatalf("SetBytes benchmark parse = %+v err=%v", rateSamples, rerr)
	}

	id := samples[0].ID
	base := BenchmarkBaseline{
		ID: id, GOOS: "linux", GOARCH: "amd64", GoVersion: "go1.27.5", RunnerClass: "ci-linux",
		NsPerOp: 100, BytesPerOp: 64, AllocsPerOp: 2, Samples: 5, TolerancePct: 20, MemoryGated: true, Commit: "base", Date: "2026-12-29",
	}
	meas := func(ns, bytes, allocs float64) []Measurement {
		return []Measurement{{ns, bytes, allocs}, {ns + 1, bytes, allocs}, {ns - 1, bytes, allocs}, {ns, bytes, allocs}, {ns, bytes, allocs}}
	}
	// Within tolerance passes.
	cr := CompareBenchmarks([]BenchmarkBaseline{base}, map[string][]Measurement{id: meas(115, 64, 2)}, env, "cur")
	if cr.Failed || cr.Results[0].Status != "pass" {
		t.Fatalf("within tolerance = %+v", cr)
	}
	// >20% ns regression fails.
	cr = CompareBenchmarks([]BenchmarkBaseline{base}, map[string][]Measurement{id: meas(125, 64, 2)}, env, "cur")
	if !cr.Failed || cr.Results[0].Status != "fail" || cr.Results[0].Metric != "ns/op" {
		t.Fatalf("ns regression = %+v", cr)
	}
	// >20% memory-gated bytes regression fails.
	cr = CompareBenchmarks([]BenchmarkBaseline{base}, map[string][]Measurement{id: meas(100, 80, 2)}, env, "cur")
	if !cr.Failed || cr.Results[0].Metric != "bytes/op" {
		t.Fatalf("bytes regression = %+v", cr)
	}
	// Memory metrics ignored when not memory-gated.
	nonMem := base
	nonMem.MemoryGated = false
	cr = CompareBenchmarks([]BenchmarkBaseline{nonMem}, map[string][]Measurement{id: meas(100, 999, 99)}, env, "cur")
	if cr.Failed {
		t.Fatalf("non-memory gate failed: %+v", cr)
	}
	// Provisional baseline never fails.
	prov := base
	prov.Provisional = true
	cr = CompareBenchmarks([]BenchmarkBaseline{prov}, map[string][]Measurement{id: meas(999, 999, 99)}, env, "cur")
	if cr.Failed || cr.Results[0].Status != "provisional" {
		t.Fatalf("provisional baseline failed: %+v", cr)
	}
	// Platform mismatch skipped/not failing.
	otherEnv := env
	otherEnv.GOARCH = "arm64"
	cr = CompareBenchmarks([]BenchmarkBaseline{base}, map[string][]Measurement{id: meas(999, 999, 99)}, otherEnv, "cur")
	if cr.Failed || cr.Results[0].Status != "skipped" {
		t.Fatalf("platform mismatch = %+v", cr)
	}
	// No baseline/sample report-only.
	cr = CompareBenchmarks(nil, map[string][]Measurement{id: meas(100, 64, 2)}, env, "cur")
	if cr.Failed || len(cr.Results) != 0 {
		t.Fatalf("no baselines = %+v", cr)
	}
}

func TestCompareBenchmarksMatchesSuffixedSamplesToUnsuffixedBaseline(t *testing.T) {
	env := BenchEnvironment{GOOS: "linux", GOARCH: "amd64", GoVersion: "go1.27.5", RunnerClass: "github-actions-linux-amd64"}
	base := BenchmarkBaseline{
		ID:   "github.com/asimmons91/zilant/internal/parser/BenchmarkParse1000Line",
		GOOS: "linux", GOARCH: "amd64", GoVersion: "go1.27.5", RunnerClass: "github-actions-linux-amd64",
		NsPerOp: 1000, BytesPerOp: 100, AllocsPerOp: 10, Samples: 5, TolerancePct: 20, MemoryGated: true, Provisional: false,
	}
	ms := []Measurement{{1050, 105, 11}, {1020, 101, 10}, {1010, 100, 10}, {1005, 99, 10}, {1001, 100, 10}}
	cr := CompareBenchmarks([]BenchmarkBaseline{base}, map[string][]Measurement{
		"github.com/asimmons91/zilant/internal/parser/BenchmarkParse1000Line-16": ms,
	}, env, "cur")
	if cr.Failed || len(cr.Results) != 1 || cr.Results[0].Status != "pass" {
		t.Fatalf("unsuffixed baseline match = %+v", cr)
	}
	bad := []Measurement{{1300, 100, 10}}
	cr = CompareBenchmarks([]BenchmarkBaseline{base}, map[string][]Measurement{
		"github.com/asimmons91/zilant/internal/parser/BenchmarkParse1000Line-4": bad,
	}, env, "cur")
	if !cr.Failed || cr.Results[0].Metric != "ns/op" {
		t.Fatalf("unsuffixed baseline regression = %+v", cr)
	}
}
