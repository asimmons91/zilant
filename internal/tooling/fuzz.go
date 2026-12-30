package tooling

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type FuzzTarget struct {
	Package string
	Name    string
}

var fuzzNameRe = regexp.MustCompile(`^Fuzz[A-Za-z0-9_]+$`)

// DiscoverFuzzTargets enumerates Fuzz* targets across all packages.
func DiscoverFuzzTargets(ctx context.Context, runner Runner, dir string) ([]FuzzTarget, error) {
	if runner == nil {
		runner = ExecRunner{}
	}
	out, stderr, err := runner.Run(ctx, dir, nil, "go", "list", "./...")
	if err != nil {
		return nil, fmt.Errorf("go list ./...: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	var pkgs []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			pkgs = append(pkgs, line)
		}
	}
	sort.Strings(pkgs)
	var targets []FuzzTarget
	for _, pkg := range pkgs {
		out, stderr, err := runner.Run(ctx, dir, nil, "go", "test", "-list", "^Fuzz", pkg)
		if err != nil {
			return nil, fmt.Errorf("list fuzz targets for %s: %w: %s", pkg, err, strings.TrimSpace(string(stderr)))
		}
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if fuzzNameRe.MatchString(line) {
				targets = append(targets, FuzzTarget{Package: pkg, Name: line})
			}
		}
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Package != targets[j].Package {
			return targets[i].Package < targets[j].Package
		}
		return targets[i].Name < targets[j].Name
	})
	return targets, nil
}

type FuzzConfig struct {
	FuzzTime         time.Duration
	PerTargetTimeout time.Duration
	JobTimeout       time.Duration
	ArtifactDir      string
	CaptureArtifacts func(dir string, target FuzzTarget, stderr []byte) (string, error)
}

type FuzzFailure struct {
	Target   FuzzTarget
	Command  []string
	TimedOut bool
	Error    string
	Stderr   string
	Artifact string
}

type FuzzReport struct {
	TargetsTotal int
	Executed     []string
	NoTargets    bool
	Failure      *FuzzFailure
	Duration     time.Duration
}

func FuzzCommand(pkg, name string, fuzzTime time.Duration) []string {
	if fuzzTime <= 0 {
		fuzzTime = 5 * time.Second
	}
	return []string{"test", "-run=^$", "-fuzz=^" + name + "$", "-fuzztime=" + fuzzTime.String(), pkg}
}

// RunFuzzSmoke runs each discovered Fuzz target for FuzzTime defaulting to 5s
// with bounded per-target/job timeouts, stopping immediately on failure and
// capturing a sanitized artifact. No targets yields an explicit NoTargets
// report (never counted as passing fuzz coverage).
func RunFuzzSmoke(parent context.Context, runner Runner, dir string, targets []FuzzTarget, cfg FuzzConfig) FuzzReport {
	if runner == nil {
		runner = ExecRunner{}
	}
	start := time.Now()
	report := FuzzReport{TargetsTotal: len(targets), Executed: []string{}}
	if len(targets) == 0 {
		report.NoTargets = true
		report.Duration = time.Since(start)
		return report
	}
	if cfg.FuzzTime <= 0 {
		cfg.FuzzTime = 5 * time.Second
	}
	if cfg.PerTargetTimeout <= 0 {
		// Leave headroom for `go test` build/startup/teardown in addition to
		// the configured fuzz duration.
		cfg.PerTargetTimeout = cfg.FuzzTime + 30*time.Second
		if cfg.PerTargetTimeout < 60*time.Second {
			cfg.PerTargetTimeout = 60 * time.Second
		}
	}
	if cfg.JobTimeout <= 0 {
		cfg.JobTimeout = 5 * time.Minute
		if total := time.Duration(len(targets))*cfg.PerTargetTimeout + 30*time.Second; total > cfg.JobTimeout {
			cfg.JobTimeout = total
		}
	}
	ctx, cancel := context.WithTimeout(parent, cfg.JobTimeout)
	defer cancel()
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			report.Failure = &FuzzFailure{Target: target, Command: FuzzCommand(target.Package, target.Name, cfg.FuzzTime), TimedOut: errors.Is(err, context.DeadlineExceeded), Error: err.Error()}
			break
		}
		tctx, tcancel := context.WithTimeout(ctx, cfg.PerTargetTimeout)
		args := FuzzCommand(target.Package, target.Name, cfg.FuzzTime)
		_, stderr, err := runner.Run(tctx, dir, nil, "go", args...)
		timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded)
		tcancel()
		if err != nil || timedOut {
			fail := &FuzzFailure{
				Target: target, Command: append([]string{"go"}, args...), TimedOut: timedOut,
				Error: errString(err), Stderr: sanitizeFuzzStderr(string(stderr)),
			}
			if cfg.CaptureArtifacts != nil {
				path, capErr := cfg.CaptureArtifacts(dir, target, stderr)
				if capErr != nil {
					fail.Error += "; artifact capture failed: " + capErr.Error()
				} else {
					fail.Artifact = path
				}
			} else if cfg.ArtifactDir != "" {
				path, capErr := captureDefaultFuzzArtifact(dir, cfg.ArtifactDir, target)
				if capErr == nil {
					fail.Artifact = path
				}
			}
			report.Failure = fail
			break
		}
		report.Executed = append(report.Executed, target.Package+":"+target.Name)
	}
	report.Duration = time.Since(start)
	return report
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func sanitizeFuzzStderr(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var out []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(out) < 40 {
			out = append(out, line)
		}
	}
	res := strings.Join(out, "\n")
	if len(res) > 4000 {
		res = res[:4000]
	}
	return res
}

func captureDefaultFuzzArtifact(dir, artifactDir string, target FuzzTarget) (string, error) {
	if artifactDir == "" {
		return "", nil
	}
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		return "", err
	}
	// Locate package directory via go list? Default capture scans repo for
	// testdata/fuzz/<TargetName> relative to target.Package suffix.
	pkgDir := dir
	if target.Package != "" {
		guess := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(target.Package, "github.com/asimmons91/zilant/")))
		if info, err := os.Stat(guess); err == nil && info.IsDir() {
			pkgDir = guess
		}
	}
	corpusDir := filepath.Join(pkgDir, "testdata", "fuzz", target.Name)
	entries, err := os.ReadDir(corpusDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(corpusDir, e.Name()))
		if rerr != nil {
			continue
		}
		out := filepath.Join(artifactDir, "fuzz-failure-"+target.Name+"-"+sanitizeFileName(e.Name())+".txt")
		if werr := os.WriteFile(out, b, 0o644); werr != nil {
			return "", werr
		}
		return out, nil
	}
	return "", fmt.Errorf("no failing corpus file found in %s", corpusDir)
}

func sanitizeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "input"
	}
	return b.String()
}
