// Command zilant-tool provides cross-platform F02 developer/release tooling.
// It is a dev/release-only Go tool, never embedded in or required by zilant.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/asimmons91/zilant/internal/conformance"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/metadata/generator"
	"github.com/asimmons91/zilant/internal/policy"
	"github.com/asimmons91/zilant/internal/rbsconformance"
	"github.com/asimmons91/zilant/internal/rbsprofile"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/rbssyntaxgen"
	"github.com/asimmons91/zilant/internal/reference"
	"github.com/asimmons91/zilant/internal/syntaxgen"
	"github.com/asimmons91/zilant/internal/tooling"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "zilant-tool: error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usageError()
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Print(usageText())
		return nil
	case "build":
		return cmdBuild(args[1:])
	case "fmt-check":
		return cmdFmtCheck(args[1:])
	case "test":
		return cmdExec(args[1:], "go", "test", "./...")
	case "race":
		return cmdExec(args[1:], "go", "test", "-race", "./...")
	case "vet":
		return cmdExec(args[1:], "go", "vet", "./...")
	case "verify":
		return cmdVerify(args[1:])
	case "coverage":
		return cmdCoverage(args[1:])
	case "verify-policy":
		return cmdVerifyPolicy(args[1:])
	case "licenses":
		return cmdLicenses(args[1:])
	case "fuzz-smoke":
		return cmdFuzzSmoke(args[1:])
	case "bench-smoke":
		return cmdBenchSmoke(args[1:])
	case "release":
		return cmdRelease(args[1:])
	case "sdk-verify":
		return cmdSDKVerify(args[1:])
	case "metadata-gen":
		return cmdMetadataGen(args[1:])
	case "syntax-gen":
		return cmdSyntaxGen(args[1:])
	case "f08-coverage":
		return cmdF08Coverage(args[1:])
	case "rbs-coverage":
		return cmdRBSCoverage(args[1:])
	case "f15-coverage":
		return cmdF15Coverage(args[1:])
	case "rbs-profile":
		return cmdRBSProfile(args[1:])
	case "rbs-packs":
		return cmdRBSPacks(args[1:])
	case "reference":
		return cmdReference(args[1:])
	default:
		return fmt.Errorf("unknown subcommand %q\n%s", args[0], usageText())
	}
}

func usageError() error {
	return fmt.Errorf("subcommand required\n%s", usageText())
}

func usageText() string {
	return `Usage: zilant-tool <command> [flags]

Commands:
  build           build one target (CGO_ENABLED=0, -trimpath, injected build info)
  fmt-check       check Go formatting without modifying files
  test            go test ./...
  race            go test -race ./...
  vet             go vet ./...
  verify          format/vet/test/policy verification pipeline
  coverage        run tests with coverage profile and print function summary
  verify-policy   repository, fixture, workflow, license, and SDK-free checks
  licenses        dependency/license inventory and NOTICE generation/check
  fuzz-smoke      discover and run Fuzz* targets for bounded fuzz time
  bench-smoke     run provisional benchmark smoke and emit JSON report
  release         snapshot/normalize/verify/preflight/postflight release operations
  sdk-verify      maintainer-only licensed SDK metadata regeneration check
  metadata-gen    metadata pack generator hook
  syntax-gen      maintainer-only strict JSON syntax schema codegen/--check
  f08-coverage    generate/check deterministic F08 delta/fixture coverage report
  rbs-coverage    generate/check deterministic F13 RBS/inline feature coverage report
  f15-coverage    generate/check deterministic F15 corpus/feature coverage report
  rbs-profile     maintainer-only F14 core-profile/signature-pack workflow (check/write/cleanup/reconcile)
  rbs-packs       offline validate embedded F14 signature packs/overlay/coverage report
  reference       maintainer-only pinned mRuby reference reconstruction workflow
  help            show this help
`
}

func repoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return wd, nil
}

func cmdExec(args []string, name string, fixed ...string) error {
	_, stderr, err := (tooling.ExecRunner{}).Run(context.Background(), ".", nil, name, fixed...)
	if len(stderr) > 0 {
		fmt.Fprint(os.Stderr, string(stderr))
	}
	if err != nil {
		return err
	}
	return nil
}

func cmdBuild(args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	target := fs.String("target", runtime.GOOS+"/"+runtime.GOARCH, "GOOS/GOARCH target")
	out := fs.String("out", filepath.Join("dist", "zilant"), "output path")
	version := fs.String("version", "0.0.0-dev", "injected version")
	commit := fs.String("commit", "unknown", "injected commit")
	buildDate := fs.String("build-date", "unknown", "injected build date")
	dirty := fs.Bool("dirty", false, "dirty build marker")
	if err := fs.Parse(args); err != nil {
		return err
	}
	t, err := parseTarget(*target)
	if err != nil {
		return err
	}
	outPath := *out
	if t.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(outPath), ".exe") {
		outPath += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	meta := tooling.BuildMeta{Version: *version, Commit: *commit, BuildDate: *buildDate, Dirty: *dirty}
	if err := tooling.BuildTarget(context.Background(), tooling.ExecRunner{}, ".", t, meta, outPath); err != nil {
		return err
	}
	fmt.Printf("built %s (%s/%s)\n", outPath, t.GOOS, t.GOARCH)
	return nil
}

func parseTarget(s string) (tooling.Target, error) {
	parts := strings.Split(s, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return tooling.Target{}, fmt.Errorf("target must be GOOS/GOARCH")
	}
	return tooling.Target{GOOS: parts[0], GOARCH: parts[1]}, nil
}

func cmdFmtCheck(args []string) error {
	_, err := fmtCheckRepo(".")
	if err != nil {
		return err
	}
	fmt.Println("gofmt check: OK")
	return nil
}

func fmtCheckRepo(root string) ([]string, error) {
	var bad []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == ".git" || name == "vendor" || name == "dist" || name == "tmp" || name == "logs" || strings.HasPrefix(name, "dragonruby-pro-")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		formatted, err := format.Source(b)
		if err != nil {
			rel, _ := filepath.Rel(root, path)
			bad = append(bad, filepath.ToSlash(rel))
			return nil
		}
		if string(formatted) != string(b) {
			rel, _ := filepath.Rel(root, path)
			bad = append(bad, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(bad) > 0 {
		return bad, fmt.Errorf("files not gofmt-formatted: %s", strings.Join(bad, ", "))
	}
	return nil, nil
}

func cmdVerify(args []string) error {
	if _, err := fmtCheckRepo("."); err != nil {
		return err
	}
	for _, step := range []func() error{
		func() error { return cmdSyntaxGen([]string{"--check"}) },
		func() error {
			return rbssyntaxgen.Check("internal/rbssyntax/schema", "internal/rbssyntax/generated.go")
		},
		func() error { return cmdF08Coverage([]string{"--check"}) },
		func() error { return cmdRBSCoverage([]string{"--check"}) },
		func() error { return cmdRBSPacks([]string{"--check"}) },
		func() error { return cmdExec(nil, "go", "vet", "./...") },
		func() error { return cmdExec(nil, "go", "test", "./...") },
		func() error { return cmdVerifyPolicy(nil) },
		func() error { return cmdLicenses([]string{"--check"}) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	fmt.Println("verify: OK")
	return nil
}

func cmdCoverage(args []string) error {
	profile := "coverage.out"
	if err := cmdExec(nil, "go", "test", "-coverprofile="+profile, "./..."); err != nil {
		return err
	}
	min := "0"
	if len(args) > 0 {
		min = args[0]
	}
	stdout, stderr, err := (tooling.ExecRunner{}).Run(context.Background(), ".", nil, "go", "tool", "cover", "-func="+profile)
	if len(stderr) > 0 {
		fmt.Fprint(os.Stderr, string(stderr))
	}
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSpace(string(stdout)), "\n")
	if len(lines) > 0 {
		fmt.Println(lines[len(lines)-1])
	}
	fmt.Printf("coverage profile written to %s (use `go tool cover -func=%s` for details; gate parameter %s)\n", profile, profile, min)
	return nil
}

func cmdVerifyPolicy(args []string) error {
	fs := flag.NewFlagSet("verify-policy", flag.ContinueOnError)
	sdkFreeOnly := fs.Bool("sdk-free", false, "only verify repository/worktree is SDK-free")
	if err := fs.Parse(args); err != nil {
		return err
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	if *sdkFreeOnly {
		if err := policy.VerifySDKFree(root); err != nil {
			return err
		}
		fmt.Println("sdk-free policy: OK")
		return nil
	}
	if err := policy.VerifyRepository(root); err != nil {
		return err
	}
	fmt.Println("repository policy: OK")
	return nil
}

func cmdLicenses(args []string) error {
	fs := flag.NewFlagSet("licenses", flag.ContinueOnError)
	check := fs.Bool("check", false, "check allowlist and committed NOTICE")
	writeNotice := fs.Bool("write-notice", false, "write NOTICE for linked modules")
	out := fs.String("out", "NOTICE", "NOTICE output path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	mods, err := tooling.InventoryModules(context.Background(), tooling.ExecRunner{}, ".")
	if err != nil {
		return err
	}
	if err := tooling.CheckInventory(mods); err != nil {
		return err
	}
	notice := tooling.GenerateNotice(mods)
	if *writeNotice {
		if err := os.WriteFile(*out, []byte(notice), 0o644); err != nil {
			return err
		}
		fmt.Printf("wrote %s (%d modules in graph, linked modules included)\n", *out, len(mods))
		return nil
	}
	if *check {
		existing, err := os.ReadFile(*out)
		if err != nil {
			return fmt.Errorf("read %s: %w", *out, err)
		}
		if string(existing) != notice {
			return fmt.Errorf("%s is out of date; run zilant-tool licenses --write-notice", *out)
		}
		linked := 0
		for _, m := range mods {
			if m.LinkedInBinary {
				linked++
			}
		}
		fmt.Printf("license inventory: OK (%d modules in graph, %d linked)\n", len(mods), linked)
		return nil
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(mods)
}

func cmdFuzzSmoke(args []string) error {
	fs := flag.NewFlagSet("fuzz-smoke", flag.ContinueOnError)
	fuzzTime := fs.Duration("time", 5*time.Second, "fuzz time per target")
	artifactDir := fs.String("artifact-dir", "", "directory for sanitized failing fuzz artifacts")
	if err := fs.Parse(args); err != nil {
		return err
	}
	targets, err := tooling.DiscoverFuzzTargets(context.Background(), tooling.ExecRunner{}, ".")
	if err != nil {
		return err
	}
	report := tooling.RunFuzzSmoke(context.Background(), tooling.ExecRunner{}, ".", targets, tooling.FuzzConfig{FuzzTime: *fuzzTime, ArtifactDir: *artifactDir})
	if report.NoTargets {
		return fmt.Errorf("no Fuzz targets discovered; fuzz coverage NOT satisfied (explicit no-target report)")
	}
	fmt.Printf("fuzz-smoke: %d target(s), %d executed in %s\n", report.TargetsTotal, len(report.Executed), report.Duration.Round(time.Millisecond))
	if report.Failure != nil {
		f := report.Failure
		fmt.Fprintf(os.Stderr, "fuzz failure: %s:%s timed_out=%v error=%s\n", f.Target.Package, f.Target.Name, f.TimedOut, f.Error)
		if f.Stderr != "" {
			fmt.Fprintln(os.Stderr, f.Stderr)
		}
		if f.Artifact != "" {
			fmt.Fprintf(os.Stderr, "fuzz artifact: %s\n", f.Artifact)
		}
		return fmt.Errorf("fuzz target %s failed", f.Target.Name)
	}
	fmt.Println("fuzz-smoke: OK (all discovered Fuzz* targets executed; seeds also run in normal go test)")
	return nil
}

func cmdBenchSmoke(args []string) error {
	fs := flag.NewFlagSet("bench-smoke", flag.ContinueOnError)
	out := fs.String("out", "bench-report.json", "JSON report output path")
	runnerClass := fs.String("runner-class", "github-actions-"+runtime.GOOS+"-"+runtime.GOARCH, "runner class label")
	if err := fs.Parse(args); err != nil {
		return err
	}
	env := tooling.DefaultBenchEnv(*runnerClass)
	commit := os.Getenv("GITHUB_SHA")
	if commit == "" {
		commit = "unknown"
	}
	date := "unknown"
	if epochRaw := os.Getenv("SOURCE_DATE_EPOCH"); epochRaw != "" {
		date = tooling.FormatBuildDate(tooling.ResolveBuildEpoch(map[string]string{"SOURCE_DATE_EPOCH": epochRaw}, 0))
	}
	report, err := tooling.RunBenchSmoke(context.Background(), tooling.ExecRunner{}, ".", env, commit, date)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("bench-smoke: provisional=%v samples=%d report=%s\n", report.Provisional, len(report.Samples), *out)
	return nil
}

func cmdRBSCoverage(args []string) error {
	fs := flag.NewFlagSet("rbs-coverage", flag.ContinueOnError)
	out := fs.String("out", "docs/research/f13/coverage.json", "deterministic F13 feature coverage report path")
	check := fs.Bool("check", false, "verify committed coverage report is up to date without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	loaded, res, err := rbsconformance.LoadAndVerify(".")
	if err != nil {
		return err
	}
	if len(res.Failures) > 0 {
		return fmt.Errorf("offline F13 conformance failures (%d): %s", len(res.Failures), strings.Join(res.Failures, "; "))
	}
	b, err := rbsconformance.MarshalCoverage(rbsconformance.BuildCoverage(loaded))
	if err != nil {
		return err
	}
	if *check {
		existing, rerr := os.ReadFile(*out)
		if rerr != nil {
			return fmt.Errorf("read %s: %w", *out, rerr)
		}
		if string(existing) != string(b) {
			return fmt.Errorf("%s is out of date; run zilant-tool rbs-coverage", *out)
		}
		fmt.Printf("rbs coverage: OK (%s)\n", *out)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", *out)
	return nil
}

func cmdF15Coverage(args []string) error {
	fs := flag.NewFlagSet("f15-coverage", flag.ContinueOnError)
	check := fs.Bool("check", false, "verify committed coverage report is up to date without writing")
	out := fs.String("out", "docs/research/f15/coverage.json", "deterministic F15 corpus/feature coverage report path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	if *check {
		if err := policy.VerifyF15Coverage(root); err != nil {
			return err
		}
		fmt.Printf("f15 coverage: OK (%s)\n", *out)
		return nil
	}
	outPath := *out
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(root, outPath)
	}
	if err := policy.WriteF15Coverage(root, outPath); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", *out)
	return nil
}

func cmdRBSPacks(args []string) error {
	fs := flag.NewFlagSet("rbs-packs", flag.ContinueOnError)
	check := fs.Bool("check", false, "verify committed generated F14 artifacts (default)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_ = check
	root, err := repoRoot()
	if err != nil {
		return err
	}
	if err := rbssigs.VerifyCommitted(root); err != nil {
		return err
	}
	view, err := rbssigs.Load(metadata.ProfileID725)
	if err != nil {
		return err
	}
	cp := view.CoreProfile()
	sp := view.SignaturePack()
	joins := view.Joins()
	fmt.Printf("rbs-packs: OK (%s: core entities=%d available=%d uncertain=%d absent=%d; signatures declarations=%d methods=%d signed=%d untyped=%d; joins=%d/%d)\n",
		view.ProfileID(), cp.Coverage.Total, cp.Coverage.Available, cp.Coverage.Uncertain, cp.Coverage.Absent,
		sp.Counts.Declarations, sp.Counts.Methods, sp.Counts.Signed, sp.Counts.Untyped, joins.Coverage.Joined, joins.Coverage.Total)
	return nil
}

func resolveBoundaryPath(p string) string {
	raw := p
	if !filepath.IsAbs(raw) {
		if wd, err := os.Getwd(); err == nil {
			raw = strings.TrimSuffix(wd, string(filepath.Separator)) + string(filepath.Separator) + raw
		}
	}
	return resolveBoundaryComponents(raw, 0)
}

func normalizeBoundarySeparators(raw, goos string) string {
	if goos == "windows" {
		return strings.ReplaceAll(raw, "/", "\\")
	}
	return raw
}

func resolveBoundaryComponents(raw string, depth int) string {
	if depth > 40 {
		return raw
	}
	raw = normalizeBoundarySeparators(raw, runtime.GOOS)
	vol := filepath.VolumeName(raw)
	rest := strings.TrimPrefix(raw, vol)
	parts := strings.Split(rest, string(filepath.Separator))
	cur := ""
	if strings.HasPrefix(rest, string(filepath.Separator)) {
		cur = vol + string(filepath.Separator)
	} else if vol != "" {
		cur = vol
	} else {
		cur = "."
	}
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, part)
		if info, lerr := os.Lstat(next); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			if target, rerr := os.Readlink(next); rerr == nil {
				if !filepath.IsAbs(target) {
					if strings.HasSuffix(cur, string(filepath.Separator)) {
						target = cur + target
					} else {
						target = cur + string(filepath.Separator) + target
					}
				}
				next = resolveBoundaryComponents(target, depth+1)
			}
		}
		cur = next
	}
	return cur
}

func isInsideMainPath(root, target string) bool {
	r := resolveBoundaryPath(root)
	t := resolveBoundaryPath(target)
	rel, err := filepath.Rel(r, t)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func copyFileMain(dst, src string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".zilant-copy-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, dst); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func copyOverlayDirForStage(srcDir, dstDir string, replacement []byte) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == "rbs.json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(srcDir, e.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dstDir, e.Name()), b, 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dstDir, "rbs.json"), replacement, 0o644)
}

func cmdRBSProfile(args []string) error {
	if len(args) > 0 && args[0] == "reconcile" {
		fs := flag.NewFlagSet("rbs-profile reconcile", flag.ContinueOnError)
		probePath := fs.String("probe", "", "sanitized maintainer probe report JSON (advisory input)")
		outPath := fs.String("out", "", "optional advisory reconciliation report output path")
		profileID := fs.String("profile", metadata.ProfileID725, "profile id")
		sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "local SDK path (write-boundary check only)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *probePath == "" {
			return fmt.Errorf("--probe is required")
		}
		reg, err := metadata.Default()
		if err != nil {
			return err
		}
		mp, ok := reg.ProfileByID(*profileID)
		if !ok {
			return fmt.Errorf("unknown metadata profile %q", *profileID)
		}
		raw, err := os.ReadFile(*probePath)
		if err != nil {
			return fmt.Errorf("read probe report: %w", err)
		}
		probe, err := rbsprofile.DecodeProbeReport(raw)
		if err != nil {
			return fmt.Errorf("decode sanitized probe report: %w", err)
		}
		rec, err := rbsprofile.ReconcileProbe(mp.RBS.CoreProfile, *probe)
		if err != nil {
			return err
		}
		b, err := rbsprofile.MarshalReconciliation(rec)
		if err != nil {
			return err
		}
		if *outPath != "" {
			if strings.TrimSpace(*sdkPath) != "" && isInsideMainPath(*sdkPath, *outPath) {
				return fmt.Errorf("refusing to write reconciliation report inside SDK path: %s", *outPath)
			}
			if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(*outPath, b, 0o644); err != nil {
				return err
			}
			fmt.Printf("rbs-profile reconcile: advisory report written to %s (matched=%d differences=%d unknown=%d)\n", *outPath, rec.Matched, len(rec.Differences), len(rec.UnknownProbe))
		} else {
			fmt.Print(string(b))
		}
		return nil
	}
	if len(args) > 0 && args[0] == "cleanup" {
		fs := flag.NewFlagSet("rbs-profile cleanup", flag.ContinueOnError)
		workdir := fs.String("workdir", filepath.Join(os.TempDir(), "zilant-f14-reference"), "external reference workspace to remove")
		sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "local SDK path (safety boundary only)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		root, err := repoRoot()
		if err != nil {
			return err
		}
		if err := reference.Cleanup(*workdir, root, *sdkPath); err != nil {
			return err
		}
		fmt.Printf("rbs-profile cleanup: removed external workspace %s\n", *workdir)
		return nil
	}
	action := ""
	rest := args
	if len(args) > 0 && (args[0] == "run" || args[0] == "verify" || args[0] == "check" || args[0] == "write") {
		action = args[0]
		rest = args[1:]
	}
	fs := flag.NewFlagSet("rbs-profile", flag.ContinueOnError)
	sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "local licensed DragonRuby SDK path (read-only)")
	workdir := fs.String("workdir", filepath.Join(os.TempDir(), "zilant-f14-reference"), "external reference workspace outside checkout/SDK")
	write := fs.Bool("write", action == "write", "explicitly write reviewed derived profile/packs/overlay/coverage")
	check := fs.Bool("check", action == "check" || action == "verify", "check-only mode (default)")
	referenceBuild := fs.Bool("reference-build", false, "optional maintainer reference mruby build in isolated external tree (requires Ruby+rake+C toolchain)")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *write && *check {
		return fmt.Errorf("--write and --check are mutually exclusive")
	}
	doWrite := *write
	if action == "write" {
		doWrite = true
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	pins, err := rbsprofile.LoadDefaultPins(root)
	if err != nil {
		return err
	}
	rec, err := rbsprofile.Reconstruct(context.Background(), rbsprofile.ReconstructConfig{
		SDKPath: *sdkPath, Workdir: *workdir, RepoRoot: root, Pins: pins, ReferenceBuild: *referenceBuild,
	})
	if err != nil {
		return err
	}
	fmt.Printf("rbs-profile: patches verified=%d applied=%d skipped=%d patched tree=%s (%d files) build=%s\n",
		len(rec.PatchesVerified), len(rec.PatchesApplied), len(rec.PatchesSkipped), rec.PatchedTreeSHA256, rec.PatchedTreeFiles, rec.BuildStatus)
	if rec.ReferenceEnumerationPath != "" {
		fmt.Printf("rbs-profile: reference enumeration classes=%d methods=%d report=%s\n",
			rec.ReferenceEnumerationClasses, rec.ReferenceEnumerationMethods, rec.ReferenceEnumerationPath)
	}
	profileID := metadata.ProfileID725
	out, err := rbsprofile.Generate(context.Background(), rbsprofile.GenerateConfig{
		TreeRoot: rec.TreeRoot, Pins: pins, PatchTouched: rec.PatchTouched,
		ProfileID: profileID, ReleaseVersion: "7.25", MRubyVersion: "3.0.0",
		PatchedTreeSHA256: rec.PatchedTreeSHA256, PatchedTreeFiles: rec.PatchedTreeFiles,
		OverlayPath:      filepath.Join(root, "internal", "rbssigs", "overlays", profileID+".json"),
		MetadataPackPath: filepath.Join(root, "internal", "metadata", "packs", profileID+".json"),
	})
	if err != nil {
		return err
	}
	if doWrite {
		// Validate the complete regenerated metadata pack in a staging directory
		// before mutating any committed artifacts.
		stage, err := os.MkdirTemp("", "zilant-rbs-stage-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		stageOverlay := filepath.Join(stage, "overlays")
		if err := copyOverlayDirForStage(filepath.Join(root, "internal", "metadata", "overlays"), stageOverlay, out.OverlayBytes); err != nil {
			return err
		}
		stagePacks := filepath.Join(stage, "packs")
		stageCov := filepath.Join(stage, "coverage.json")
		res, err := generator.Generate(generator.Options{
			SDKPath: *sdkPath, OverlayDir: stageOverlay, OutDir: stagePacks, CoverageOut: stageCov, Check: false,
		})
		if err != nil {
			return fmt.Errorf("staged metadata generation/validation failed (no committed artifacts written): %w", err)
		}
		if err := rbsprofile.WriteOutputs(root, out); err != nil {
			return err
		}
		if err := copyFileMain(filepath.Join(root, "internal", "metadata", "packs", out.ProfileID+".json"), res.OutputPath); err != nil {
			return err
		}
		if err := copyFileMain(filepath.Join(root, "docs", "metadata-coverage.json"), stageCov); err != nil {
			return err
		}
		fmt.Printf("rbs-profile: wrote profile/packs/overlay/coverage and regenerated metadata pack\n")
		return nil
	}
	if err := rbsprofile.CheckOutputs(root, out); err != nil {
		return err
	}
	if _, err := generator.Generate(generator.Options{
		SDKPath: *sdkPath, OverlayDir: filepath.Join(root, "internal", "metadata", "overlays"),
		OutDir:      filepath.Join(root, "internal", "metadata", "packs"),
		CoverageOut: filepath.Join(root, "docs", "metadata-coverage.json"), Check: true,
	}); err != nil {
		return err
	}
	fmt.Printf("rbs-profile: check OK (%s)\n", profileID)
	return nil
}

func cmdRelease(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("release subcommand required (snapshot|verify|preflight|postflight)")
	}
	switch args[0] {
	case "snapshot":
		return cmdReleaseSnapshot(args[1:])
	case "normalize":
		return cmdReleaseNormalize(args[1:])
	case "verify":
		return cmdReleaseVerify(args[1:])
	case "preflight":
		return cmdReleasePreflight(args[1:])
	case "postflight":
		return cmdReleasePostflight(args[1:])
	default:
		return fmt.Errorf("unknown release subcommand %q", args[0])
	}
}

func cmdReleaseSnapshot(args []string) error {
	fs := flag.NewFlagSet("release snapshot", flag.ContinueOnError)
	version := fs.String("version", "0.0.0-dev", "snapshot version label")
	commit := fs.String("commit", "unknown", "commit identity")
	buildDate := fs.String("build-date", "", "build date (defaults from SOURCE_DATE_EPOCH or unknown)")
	outDir := fs.String("out", "dist", "output directory")
	verifyRepro := fs.Bool("verify-repro", false, "build one target twice and compare binary/archive bytes")
	epochFlag := fs.Int64("source-date-epoch", -1, "fixed mtime epoch (defaults SOURCE_DATE_EPOCH or build-date)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	epoch := int64(0)
	if *epochFlag >= 0 {
		epoch = *epochFlag
	} else if env := tooling.ResolveBuildEpoch(map[string]string{"SOURCE_DATE_EPOCH": os.Getenv("SOURCE_DATE_EPOCH")}, 0); env > 0 {
		epoch = env
	} else if *buildDate != "" && *buildDate != "unknown" {
		if t, err := time.Parse(time.RFC3339, *buildDate); err == nil {
			epoch = t.Unix()
		}
	}
	bd := *buildDate
	if bd == "" {
		bd = tooling.FormatBuildDate(epoch)
	}
	meta := tooling.BuildMeta{Version: *version, Commit: *commit, BuildDate: bd}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	licenseData, err := os.ReadFile(filepath.Join(root, "LICENSE"))
	if err != nil {
		return err
	}
	noticeData, err := os.ReadFile(filepath.Join(root, "NOTICE"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp("", "zilant-snapshot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	files := map[string][]byte{}
	for _, t := range tooling.ReleaseTargets {
		binName := tooling.BinaryName(t)
		binPath := filepath.Join(tmpDir, t.GOOS+"-"+t.GOARCH+"-"+binName)
		if err := tooling.BuildTarget(context.Background(), tooling.ExecRunner{}, root, t, meta, binPath); err != nil {
			return err
		}
		binData, err := os.ReadFile(binPath)
		if err != nil {
			return err
		}
		if err := tooling.VerifyBinaryBuildInfo(binData, t, meta); err != nil {
			return fmt.Errorf("snapshot %s/%s: %w", t.GOOS, t.GOARCH, err)
		}
		entries := []tooling.ArchiveEntry{
			{Name: binName, Data: binData, Mode: 0o755},
			{Name: "LICENSE", Data: licenseData, Mode: 0o644},
			{Name: "NOTICE", Data: noticeData, Mode: 0o644},
		}
		archive, err := tooling.BuildArchive(t, entries, epoch)
		if err != nil {
			return err
		}
		archiveName := tooling.ArchiveName(*version, t)
		archivePath := filepath.Join(*outDir, archiveName)
		if err := os.WriteFile(archivePath, archive, 0o644); err != nil {
			return err
		}
		if err := tooling.ValidateArtifactArchive(*version, t, archivePath, epoch); err != nil {
			return err
		}
		files[archiveName] = archive
	}
	checksumName, checksumData, err := tooling.BuildChecksums(*version, files, true)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*outDir, checksumName), checksumData, 0o644); err != nil {
		return err
	}
	if err := tooling.VerifyReleaseDirChecksums(*version, *outDir, true); err != nil {
		return err
	}
	if *verifyRepro {
		t := tooling.ReleaseTargets[0]
		binName := tooling.BinaryName(t)
		p1 := filepath.Join(tmpDir, "repro1-"+binName)
		p2 := filepath.Join(tmpDir, "repro2-"+binName)
		if err := tooling.BuildTarget(context.Background(), tooling.ExecRunner{}, root, t, meta, p1); err != nil {
			return err
		}
		if err := tooling.BuildTarget(context.Background(), tooling.ExecRunner{}, root, t, meta, p2); err != nil {
			return err
		}
		b1, _ := os.ReadFile(p1)
		b2, _ := os.ReadFile(p2)
		if string(b1) != string(b2) {
			return fmt.Errorf("reproducibility check failed: binary differs across repeated builds of %s/%s", t.GOOS, t.GOARCH)
		}
		e := []tooling.ArchiveEntry{{Name: binName, Data: b1, Mode: 0o755}, {Name: "LICENSE", Data: licenseData}, {Name: "NOTICE", Data: noticeData}}
		a1, _ := tooling.BuildArchive(t, e, epoch)
		a2, _ := tooling.BuildArchive(t, e, epoch)
		if string(a1) != string(a2) {
			return fmt.Errorf("reproducibility check failed: archive differs across repeated builds")
		}
		fmt.Printf("reproducibility check: OK (%s/%s binary+archive byte-identical)\n", t.GOOS, t.GOARCH)
	}
	fmt.Printf("release snapshot: OK (%d archives, %s) — %s\n", len(files), checksumName, tooling.UnsignedReleaseNotice(*version))
	return nil
}

// cmdReleaseNormalize post-processes GoReleaser OSS archives (which cannot
// normalize extra-file owner/mtime/mode) into deterministic flat archives and
// rebuilds sorted checksums before draft publication.
func cmdReleaseNormalize(args []string) error {
	fs := flag.NewFlagSet("release normalize", flag.ContinueOnError)
	version := fs.String("version", "", "release version")
	dir := fs.String("dir", "dist", "artifact directory")
	epoch := fs.Int64("source-date-epoch", -1, "fixed archive mtime epoch (defaults SOURCE_DATE_EPOCH or 0)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version == "" {
		return fmt.Errorf("--version is required")
	}
	ep := *epoch
	if ep < 0 {
		ep = 0
		if env := tooling.ResolveBuildEpoch(map[string]string{"SOURCE_DATE_EPOCH": os.Getenv("SOURCE_DATE_EPOCH")}, 0); env > 0 {
			ep = env
		}
	}
	files := map[string][]byte{}
	for _, t := range tooling.ReleaseTargets {
		archivePath := filepath.Join(*dir, tooling.ArchiveName(*version, t))
		data, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		members, err := tooling.ReadArchive(t, data)
		if err != nil {
			return fmt.Errorf("%s: %w", archivePath, err)
		}
		binName := tooling.BinaryName(t)
		var bin, license, notice []byte
		var haveBin, haveLicense, haveNotice bool
		for _, m := range members {
			switch m.Name {
			case binName:
				bin, haveBin = m.Data, true
			case "LICENSE":
				license, haveLicense = m.Data, true
			case "NOTICE":
				notice, haveNotice = m.Data, true
			default:
				return fmt.Errorf("%s contains unexpected member %q", archivePath, m.Name)
			}
		}
		if !haveBin || !haveLicense || !haveNotice {
			return fmt.Errorf("%s missing required binary/LICENSE/NOTICE member", archivePath)
		}
		entries := []tooling.ArchiveEntry{
			{Name: binName, Data: bin, Mode: 0o755},
			{Name: "LICENSE", Data: license, Mode: 0o644},
			{Name: "NOTICE", Data: notice, Mode: 0o644},
		}
		normalized, err := tooling.BuildArchive(t, entries, ep)
		if err != nil {
			return err
		}
		again, err := tooling.BuildArchive(t, entries, ep)
		if err != nil || string(again) != string(normalized) {
			return fmt.Errorf("%s normalization was not deterministic", archivePath)
		}
		if err := os.WriteFile(archivePath, normalized, 0o644); err != nil {
			return err
		}
		if err := tooling.ValidateArtifactArchive(*version, t, archivePath, ep); err != nil {
			return err
		}
		files[filepath.Base(archivePath)] = normalized
	}
	checksumName, checksumData, err := tooling.BuildChecksums(*version, files, true)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*dir, checksumName), checksumData, 0o644); err != nil {
		return err
	}
	if err := tooling.VerifyReleaseDirChecksums(*version, *dir, true); err != nil {
		return err
	}
	fmt.Printf("release normalize: OK (deterministic archives/checksums, epoch=%d; GoReleaser OSS extra-file metadata normalized)\n", ep)
	return nil
}

func cmdReleaseVerify(args []string) error {
	fs := flag.NewFlagSet("release verify", flag.ContinueOnError)
	version := fs.String("version", "", "release version")
	dir := fs.String("dir", "dist", "artifact directory")
	epoch := fs.Int64("source-date-epoch", 0, "expected archive epoch (0 skips mtime check)")
	commit := fs.String("commit", "", "expected injected commit (inferred from marker when omitted)")
	buildDate := fs.String("build-date", "", "expected injected build date (inferred from marker when omitted)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version == "" {
		return fmt.Errorf("--version is required")
	}
	if err := tooling.VerifyReleaseDirChecksums(*version, *dir, true); err != nil {
		return err
	}
	for _, t := range tooling.ReleaseTargets {
		archivePath := filepath.Join(*dir, tooling.ArchiveName(*version, t))
		if err := tooling.ValidateArtifactArchive(*version, t, archivePath, *epoch); err != nil {
			return err
		}
		data, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		members, err := tooling.ReadArchive(t, data)
		if err != nil {
			return err
		}
		binName := tooling.BinaryName(t)
		var bin []byte
		for _, m := range members {
			if m.Name == binName {
				bin = m.Data
			}
		}
		commitVal, buildDateVal := *commit, *buildDate
		if commitVal == "" || buildDateVal == "" {
			inferredCommit, inferredDate, ok := tooling.ExtractBuildMarker(bin, *version)
			if !ok {
				return fmt.Errorf("%s: binary missing complete injected build marker for version %s", archivePath, *version)
			}
			if commitVal == "" {
				commitVal = inferredCommit
			}
			if buildDateVal == "" {
				buildDateVal = inferredDate
			}
		}
		meta := tooling.BuildMeta{Version: *version, Commit: commitVal, BuildDate: buildDateVal}
		if err := tooling.VerifyBinaryBuildInfo(bin, t, meta); err != nil {
			return fmt.Errorf("%s: %w", archivePath, err)
		}
	}
	fmt.Printf("release verify: OK (%d archives + checksums + build metadata verified)\n", len(tooling.ReleaseTargets))
	return nil
}

func cmdReleasePreflight(args []string) error {
	fs := flag.NewFlagSet("release preflight", flag.ContinueOnError)
	tag := fs.String("tag", "", "strict release tag vMAJOR.MINOR.PATCH")
	repo := fs.String("repo", ".", "repository directory")
	changelogPath := fs.String("changelog", "CHANGELOG.md", "changelog path")
	notesPath := fs.String("notes", "release-notes.md", "release notes output path")
	requireCI := fs.Bool("require-ci", false, "require confirmed required CI on commit")
	ciRepo := fs.String("ci-repo", "", "GitHub owner/repo for CI status query")
	ciCommit := fs.String("ci-commit", "", "release commit SHA for CI status query")
	skipTagCheck := fs.Bool("skip-tag-check", false, "skip local git tag presence check (tests only)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tag == "" {
		return fmt.Errorf("--tag is required")
	}
	runner := tooling.ExecRunner{}
	commitOut, stderr, err := runner.Run(context.Background(), *repo, nil, "git", "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("git rev-parse HEAD: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	commit := strings.TrimSpace(string(commitOut))
	statusOut, serr, serr2 := runner.Run(context.Background(), *repo, nil, "git", "status", "--porcelain")
	if serr2 != nil {
		return fmt.Errorf("git status: %w: %s", serr2, strings.TrimSpace(string(serr)))
	}
	clean := strings.TrimSpace(string(statusOut)) == ""
	if !*skipTagCheck {
		tagCommitOut, terr, _ := runner.Run(context.Background(), *repo, nil, "git", "rev-parse", *tag+"^{commit}")
		if terr != nil || strings.TrimSpace(string(tagCommitOut)) != commit {
			return fmt.Errorf("release tag %s does not point to HEAD commit %s", *tag, commit)
		}
		typeOut, tyerr, _ := runner.Run(context.Background(), *repo, nil, "git", "cat-file", "-t", "refs/tags/"+*tag)
		if tyerr != nil || strings.TrimSpace(string(typeOut)) != "tag" {
			return fmt.Errorf("release tag %s must be an annotated tag", *tag)
		}
	}
	changelog, err := os.ReadFile(filepath.Join(*repo, filepath.FromSlash(*changelogPath)))
	if err != nil {
		return err
	}
	ciConfirmed := true
	if *requireCI {
		ciConfirmed = false
		if *ciRepo == "" || *ciCommit == "" {
			return fmt.Errorf("--require-ci needs --ci-repo and --ci-commit")
		}
		if err := tooling.VerifyRequiredCI(context.Background(), runner, *ciRepo, *ciCommit); err != nil {
			return err
		}
		ciConfirmed = true
	}
	parsedVersion, err := tooling.ParseReleaseTag(*tag)
	if err != nil {
		return err
	}
	section, err := tooling.Preflight(tooling.PreflightInput{
		Tag: *tag, Version: parsedVersion, Commit: commit, ExpectedCommit: commit,
		Clean: clean, CIConfirmed: ciConfirmed, RequireCI: *requireCI, Changelog: changelog,
	})
	if err != nil {
		return err
	}
	reg, err := metadata.Default()
	if err != nil {
		return err
	}
	var facts []tooling.ProfileFact
	for _, p := range reg.Profiles() {
		facts = append(facts, tooling.ProfileFact{ProfileID: p.ProfileID, ReleaseVersion: p.ReleaseVersion, SchemaVersion: p.MetadataSchemaVersion})
	}
	buildDate := "unknown"
	if dateOut, _, derr := runner.Run(context.Background(), *repo, nil, "git", "show", "-s", "--format=%cI", "HEAD"); derr == nil {
		if s := strings.TrimSpace(string(dateOut)); s != "" {
			buildDate = s
		}
	}
	meta := tooling.BuildMeta{Version: parsedVersion, Commit: commit, BuildDate: buildDate}
	notes := tooling.AssembleReleaseNotes(parsedVersion, meta, section, facts, tooling.ChecksumFileName(parsedVersion))
	if err := tooling.ValidateReleaseNotes(parsedVersion, notes); err != nil {
		return err
	}
	if err := os.WriteFile(*notesPath, []byte(notes), 0o644); err != nil {
		return err
	}
	fmt.Printf("release preflight: OK (%s commit %s, notes %s)\n", *tag, commit, *notesPath)
	return nil
}

func cmdReleasePostflight(args []string) error {
	fs := flag.NewFlagSet("release postflight", flag.ContinueOnError)
	version := fs.String("version", "", "release version")
	dir := fs.String("dir", "dist", "artifact directory")
	notesPath := fs.String("notes", "", "release notes path")
	commit := fs.String("commit", "", "expected release commit")
	epoch := fs.Int64("source-date-epoch", 0, "expected archive epoch (0 skips mtime check)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *version == "" {
		return fmt.Errorf("--version is required")
	}
	if *notesPath != "" {
		notes, err := os.ReadFile(*notesPath)
		if err != nil {
			return err
		}
		if err := tooling.ValidateReleaseNotes(*version, string(notes)); err != nil {
			return err
		}
	}
	if err := tooling.VerifyReleaseDirChecksums(*version, *dir, true); err != nil {
		return err
	}
	meta := tooling.BuildMeta{Version: *version, Commit: *commit, BuildDate: tooling.FormatBuildDate(*epoch)}
	for _, t := range tooling.ReleaseTargets {
		archivePath := filepath.Join(*dir, tooling.ArchiveName(*version, t))
		if err := tooling.ValidateArtifactArchive(*version, t, archivePath, *epoch); err != nil {
			return err
		}
		data, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		members, err := tooling.ReadArchive(t, data)
		if err != nil {
			return err
		}
		binName := tooling.BinaryName(t)
		var bin []byte
		for _, m := range members {
			if m.Name == binName {
				bin = m.Data
			}
		}
		if err := tooling.VerifyBinaryBuildInfo(bin, t, meta); err != nil {
			return fmt.Errorf("%s: %w", archivePath, err)
		}
	}
	fmt.Printf("release postflight: OK (%d archives, checksums, notices, build metadata, unsigned label verified)\n", len(tooling.ReleaseTargets))
	return nil
}

func cmdSDKVerify(args []string) error {
	fs := flag.NewFlagSet("sdk-verify", flag.ContinueOnError)
	out := fs.String("out", "", "sanitized summary output path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			env[kv[:i]] = kv[i+1:]
		}
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	sum, verr := tooling.RunSDKVerify(env, root, *out)
	if sum.Status == "skipped" {
		fmt.Printf("sdk-verify: skipped (%s)\n", sum.Reason)
		return nil
	}
	if verr != nil {
		return verr
	}
	fmt.Printf("sdk-verify: %s (profile %s, byteEqual=%v)\n", sum.Status, sum.ProfileID, sum.ByteEqual)
	return nil
}

func cmdMetadataGen(args []string) error {
	fs := flag.NewFlagSet("metadata-gen", flag.ContinueOnError)
	sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "path to local licensed SDK (read-only)")
	overlayDir := fs.String("overlay", "internal/metadata/overlays", "overlay directory")
	outDir := fs.String("out", "internal/metadata/packs", "output directory")
	coverageOut := fs.String("coverage-out", "docs/metadata-coverage.json", "coverage output path")
	check := fs.Bool("check", false, "verify committed outputs up to date")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := generator.Generate(generator.Options{SDKPath: *sdkPath, OverlayDir: *overlayDir, OutDir: *outDir, CoverageOut: *coverageOut, Check: *check})
	if err != nil {
		return err
	}
	fmt.Println("metadata-gen:", res.OutputPath)
	return nil
}

var _ = errors.Is
var _ = exec.Command

func cmdSyntaxGen(args []string) error {
	fs := flag.NewFlagSet("syntax-gen", flag.ContinueOnError)
	schemaDir := fs.String("schema", "internal/syntax/schema", "syntax schema directory")
	out := fs.String("out", "internal/syntax/generated.go", "generated Go file")
	check := fs.Bool("check", false, "verify generated file is up to date without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *check {
		if err := syntaxgen.Check(*schemaDir, *out); err != nil {
			return err
		}
		fmt.Printf("syntax schema generated code up to date: %s\n", *out)
		return nil
	}
	if err := syntaxgen.Write(*schemaDir, *out); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", *out)
	return nil
}

func cmdF08Coverage(args []string) error {
	fs := flag.NewFlagSet("f08-coverage", flag.ContinueOnError)
	out := fs.String("out", "docs/research/f08/coverage.json", "deterministic F08 coverage report path")
	check := fs.Bool("check", false, "verify committed coverage report is up to date without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	loaded, err := conformance.Load(".")
	if err != nil {
		return err
	}
	if res := conformance.Verify(loaded); len(res.Failures) > 0 {
		return fmt.Errorf("offline F08 conformance failures (%d): %s", len(res.Failures), strings.Join(res.Failures, "; "))
	}
	b, err := conformance.MarshalCoverage(conformance.BuildCoverage(loaded))
	if err != nil {
		return err
	}
	if *check {
		existing, rerr := os.ReadFile(*out)
		if rerr != nil {
			return fmt.Errorf("read %s: %w", *out, rerr)
		}
		if string(existing) != string(b) {
			return fmt.Errorf("%s is out of date; run zilant-tool f08-coverage", *out)
		}
		fmt.Printf("f08 coverage: OK (%s)\n", *out)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", *out)
	return nil
}

func cmdReference(args []string) error {
	if len(args) > 0 && args[0] == "cleanup" {
		fs := flag.NewFlagSet("reference cleanup", flag.ContinueOnError)
		workdir := fs.String("workdir", filepath.Join(os.TempDir(), "zilant-reference"), "external reference workspace to remove")
		sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "local SDK path (safety boundary only)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		root, err := repoRoot()
		if err != nil {
			return err
		}
		if err := reference.Cleanup(*workdir, root, *sdkPath); err != nil {
			return err
		}
		fmt.Printf("reference cleanup: removed external workspace %s\n", *workdir)
		return nil
	}
	if len(args) > 0 && (args[0] == "run" || args[0] == "verify" || args[0] == "check" || args[0] == "write") {
		action := args[0]
		args = args[1:]
		fs := flag.NewFlagSet("reference", flag.ContinueOnError)
		sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "local licensed DragonRuby SDK path (read-only)")
		workdir := fs.String("workdir", filepath.Join(os.TempDir(), "zilant-reference"), "external reference workspace outside checkout/SDK")
		write := fs.Bool("write", action == "write", "explicitly write reviewed derived coverage artifact (otherwise check-only)")
		check := fs.Bool("check", action == "check" || action == "verify", "check-only mode (default)")
		keep := fs.Bool("keep-workdir", false, "keep external workspace after successful run for inspection")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *write && *check {
			return fmt.Errorf("--write and --check are mutually exclusive")
		}
		root, err := repoRoot()
		if err != nil {
			return err
		}
		res, err := reference.Run(context.Background(), reference.Config{
			SDKPath: *sdkPath, Workdir: *workdir, RepoRoot: root,
			Write: *write, KeepWorkdir: *keep,
		})
		if res != nil {
			fmt.Printf("reference: patches verified=%d applied=%d outcomes=%d mismatches=%d written=%v\n",
				len(res.PatchesVerified), len(res.PatchesApplied), len(res.Outcomes), len(res.Mismatches), res.Written)
		}
		return err
	}
	fs := flag.NewFlagSet("reference", flag.ContinueOnError)
	sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "local licensed DragonRuby SDK path (read-only)")
	workdir := fs.String("workdir", filepath.Join(os.TempDir(), "zilant-reference"), "external reference workspace outside checkout/SDK")
	write := fs.Bool("write", false, "explicitly write reviewed derived coverage artifact")
	check := fs.Bool("check", false, "check-only mode (default)")
	keep := fs.Bool("keep-workdir", false, "keep external workspace after successful run")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *write && *check {
		return fmt.Errorf("--write and --check are mutually exclusive")
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	res, err := reference.Run(context.Background(), reference.Config{
		SDKPath: *sdkPath, Workdir: *workdir, RepoRoot: root,
		Write: *write, KeepWorkdir: *keep,
	})
	if res != nil {
		fmt.Printf("reference: patches verified=%d applied=%d outcomes=%d mismatches=%d written=%v\n",
			len(res.PatchesVerified), len(res.PatchesApplied), len(res.Outcomes), len(res.Mismatches), res.Written)
	}
	return err
}
