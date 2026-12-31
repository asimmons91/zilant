package tooling

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type BenchmarkBaseline struct {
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
	Commit       string  `json:"commit"`
	Date         string  `json:"date"`
	Provisional  bool    `json:"provisional"`
}

type BaselineFile struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Baselines     []BenchmarkBaseline `json:"baselines"`
}

type BenchmarkSample struct {
	ID          string  `json:"id"`
	Package     string  `json:"package,omitempty"`
	Fixture     string  `json:"fixture,omitempty"`
	GOOS        string  `json:"goos"`
	GOARCH      string  `json:"goarch"`
	GoVersion   string  `json:"goVersion"`
	RunnerClass string  `json:"runnerClass"`
	NsPerOp     float64 `json:"nsPerOp"`
	BytesPerOp  float64 `json:"bytesPerOp"`
	AllocsPerOp float64 `json:"allocsPerOp"`
	Samples     int     `json:"samples"`
	Commit      string  `json:"commit"`
	Date        string  `json:"date"`
	Provisional bool    `json:"provisional"`
}

type BenchSmokeReport struct {
	SchemaVersion int               `json:"schemaVersion"`
	Provisional   bool              `json:"provisional"`
	Command       []string          `json:"command"`
	Environment   BenchEnvironment  `json:"environment"`
	Samples       []BenchmarkSample `json:"samples"`
}

type BenchEnvironment struct {
	GOOS        string `json:"goos"`
	GOARCH      string `json:"goarch"`
	GoVersion   string `json:"goVersion"`
	RunnerClass string `json:"runnerClass"`
}

type benchEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
	Output  string `json:"Output"`
}

var benchMetricRe = regexp.MustCompile(`^(Benchmark[^\s]+)\s+\d+\s+([0-9.]+)\s+ns/op(?:\s+([0-9.]+)\s+MB/s)?(?:\s+([0-9.]+)\s+B/op)?(?:\s+([0-9.]+)\s+allocs/op)?`)

// ParseBenchmarkJSON parses `go test -bench -benchmem -json` output into
// deterministic sanitized samples.
func ParseBenchmarkJSON(r io.Reader, env BenchEnvironment, commit, date string) ([]BenchmarkSample, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	byID := map[string]*BenchmarkSample{}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev benchEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Action != "output" && ev.Action != "run" && ev.Action != "pass" && ev.Action != "fail" {
			continue
		}
		out := strings.TrimSpace(ev.Output)
		m := benchMetricRe.FindStringSubmatch(out)
		if m == nil {
			continue
		}
		ns, err1 := strconv.ParseFloat(m[2], 64)
		if err1 != nil {
			continue
		}
		bytesOp, _ := strconv.ParseFloat(m[4], 64)
		allocs, _ := strconv.ParseFloat(m[5], 64)
		id := m[1]
		if ev.Package != "" {
			id = ev.Package + "/" + m[1]
		}
		s := BenchmarkSample{
			ID: id, Package: ev.Package, GOOS: env.GOOS, GOARCH: env.GOARCH,
			GoVersion: env.GoVersion, RunnerClass: env.RunnerClass,
			NsPerOp: ns, BytesPerOp: bytesOp, AllocsPerOp: allocs, Samples: 1,
			Commit: commit, Date: date, Provisional: true,
		}
		byID[id] = &s
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := make([]BenchmarkSample, 0, len(byID))
	for _, s := range byID {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func BenchSmokeCommand() []string {
	return []string{"test", "-run=^$", "-bench=.", "-benchmem", "-benchtime=1x", "-json", "./..."}
}

// RunBenchSmoke runs the bounded benchmark smoke command and returns a
// report-only provisional JSON report (no performance gates).
func RunBenchSmoke(ctx context.Context, runner Runner, dir string, env BenchEnvironment, commit, date string) (BenchSmokeReport, error) {
	if runner == nil {
		runner = ExecRunner{}
	}
	args := BenchSmokeCommand()
	out, stderr, err := runner.Run(ctx, dir, nil, "go", args...)
	if err != nil {
		return BenchSmokeReport{}, fmt.Errorf("benchmark smoke failed: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	samples, perr := ParseBenchmarkJSON(strings.NewReader(string(out)), env, commit, date)
	if perr != nil {
		return BenchSmokeReport{}, perr
	}
	return BenchSmokeReport{
		SchemaVersion: 1, Provisional: true, Command: append([]string{"go"}, args...),
		Environment: env, Samples: samples,
	}, nil
}

// Measurement is one benchmark sample for median comparison.
type Measurement struct {
	NsPerOp     float64
	BytesPerOp  float64
	AllocsPerOp float64
}

type CompareResult struct {
	ID       string  `json:"id"`
	Status   string  `json:"status"` // pass | fail | provisional | skipped | no-baseline
	Metric   string  `json:"metric,omitempty"`
	Baseline float64 `json:"baseline,omitempty"`
	Current  float64 `json:"current,omitempty"`
	Percent  float64 `json:"percent,omitempty"`
	Reason   string  `json:"reason,omitempty"`
}

type CompareReport struct {
	Results []CompareResult `json:"results"`
	Failed  bool            `json:"failed"`
}

// CompareBenchmarks compares median samples against same-runner/platform/Go
// baselines. Default tolerance is 20%; provisional or absent baselines never
// fail CI; memory gates apply bytes/allocs only when MemoryGated is true.
func canonicalBenchmarkID(id string) string {
	// Go's testing framework appends a GOMAXPROCS suffix (-N) to benchmark
	// names. Baselines are recorded without the suffix so a matching
	// runner/platform/go baseline still applies when CPU counts differ.
	i := strings.LastIndex(id, "-")
	if i <= 0 || i == len(id)-1 {
		return id
	}
	for _, r := range id[i+1:] {
		if r < '0' || r > '9' {
			return id
		}
	}
	return id[:i]
}

func CompareBenchmarks(baselines []BenchmarkBaseline, samples map[string][]Measurement, env BenchEnvironment, commit string) CompareReport {
	report := CompareReport{Results: []CompareResult{}}
	ids := make([]string, 0, len(baselines))
	byID := map[string]BenchmarkBaseline{}
	for _, b := range baselines {
		ids = append(ids, b.ID)
		byID[b.ID] = b
	}
	sort.Strings(ids)
	// Index measurements by exact and canonical benchmark IDs.
	canonicalSamples := map[string][]Measurement{}
	for id, ms := range samples {
		canonicalSamples[canonicalBenchmarkID(id)] = append(canonicalSamples[canonicalBenchmarkID(id)], ms...)
	}
	for _, id := range ids {
		b := byID[id]
		res := CompareResult{ID: id}
		if b.Provisional {
			res.Status = "provisional"
			res.Reason = "provisional baseline does not gate CI"
			report.Results = append(report.Results, res)
			continue
		}
		if b.GOOS != env.GOOS || b.GOARCH != env.GOARCH || b.GoVersion != env.GoVersion || (b.RunnerClass != "" && b.RunnerClass != env.RunnerClass) {
			res.Status = "skipped"
			res.Reason = "baseline platform/runner/go version does not match"
			report.Results = append(report.Results, res)
			continue
		}
		if b.Commit != "" && commit != "" && b.Commit == commit {
			// same commit comparison is still allowed; only informational
		}
		ms, ok := samples[id]
		if !ok || len(ms) == 0 {
			ms, ok = canonicalSamples[canonicalBenchmarkID(id)]
		}
		if !ok || len(ms) == 0 {
			res.Status = "no-baseline"
			res.Reason = "no current measurement for baseline id"
			report.Results = append(report.Results, res)
			continue
		}
		tol := b.TolerancePct
		if tol <= 0 {
			tol = 20
		}
		curNs := median(len(ms), func(i int) float64 { return ms[i].NsPerOp })
		curBytes := median(len(ms), func(i int) float64 { return ms[i].BytesPerOp })
		curAllocs := median(len(ms), func(i int) float64 { return ms[i].AllocsPerOp })
		res.Status = "pass"
		checkMetric := func(metric string, base, cur float64) {
			if res.Status == "fail" || base == 0 {
				return
			}
			pct := (cur - base) / base * 100
			if pct > tol {
				res.Status = "fail"
				res.Metric = metric
				res.Baseline = base
				res.Current = cur
				res.Percent = pct
				report.Failed = true
			}
		}
		checkMetric("ns/op", b.NsPerOp, curNs)
		if b.MemoryGated {
			checkMetric("bytes/op", b.BytesPerOp, curBytes)
			checkMetric("allocs/op", b.AllocsPerOp, curAllocs)
		}
		report.Results = append(report.Results, res)
	}
	return report
}

func median(n int, pick func(int) float64) float64 {
	if n == 0 {
		return 0
	}
	vals := make([]float64, n)
	for i := 0; i < n; i++ {
		vals[i] = pick(i)
	}
	sort.Float64s(vals)
	if n%2 == 1 {
		return vals[n/2]
	}
	return (vals[n/2-1] + vals[n/2]) / 2
}

func DefaultBenchEnv(runnerClass string) BenchEnvironment {
	return BenchEnvironment{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, GoVersion: runtime.Version(), RunnerClass: runnerClass}
}

var _ = math.Round
var _ = time.Now
