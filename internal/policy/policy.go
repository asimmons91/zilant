// Package policy implements repository, workflow, workflow-hardening, and
// release artifact policy checks for F02.
package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/conformance"
	"github.com/asimmons91/zilant/internal/fixtures"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbsconformance"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/tooling"
)

var actionUseRe = regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*([^\s#]+)`)
var pinnedActionRe = regexp.MustCompile(`^[^@\s]+@[0-9a-f]{40}$`)

// VerifyRepository runs all repository policy checks.
func VerifyRepository(repoRoot string) error {
	if err := fixtures.ValidateAll(repoRoot); err != nil {
		return fmt.Errorf("fixture policy: %w", err)
	}
	if _, err := conformance.Load(repoRoot); err != nil {
		return fmt.Errorf("F08 conformance manifest/corpus policy: %w", err)
	}
	rbsLoaded, rbsRes, err := rbsconformance.LoadAndVerify(repoRoot)
	if err != nil {
		return fmt.Errorf("F13 RBS/inline corpus policy: %w", err)
	}
	if len(rbsRes.Failures) > 0 {
		return fmt.Errorf("F13 RBS/inline conformance: %s", strings.Join(rbsRes.Failures, "; "))
	}
	wantCov, err := rbsconformance.MarshalCoverage(rbsconformance.BuildCoverage(rbsLoaded))
	if err != nil {
		return err
	}
	gotCov, err := os.ReadFile(filepath.Join(repoRoot, "docs", "research", "f13", "coverage.json"))
	if err != nil || !bytes.Equal(gotCov, wantCov) {
		return fmt.Errorf("F13 RBS/inline coverage report is missing or out of date; run zilant-tool rbs-coverage")
	}
	if err := rbssigs.VerifyCommitted(repoRoot); err != nil {
		return fmt.Errorf("F14 RBS core-profile/signature-pack policy: %w", err)
	}
	if err := VerifyF15Coverage(repoRoot); err != nil {
		return err
	}
	if err := VerifyF16Research(repoRoot); err != nil {
		return err
	}
	if err := metadata.VerifyCommittedOffline(repoRoot); err != nil {
		return err
	}
	if err := verifyTrackedSDKFree(repoRoot); err != nil {
		return err
	}
	if err := VerifyWorkflows(repoRoot); err != nil {
		return err
	}
	if err := VerifyGoreleaserConfig(repoRoot); err != nil {
		return err
	}
	if err := VerifyRequiredFiles(repoRoot); err != nil {
		return err
	}
	return nil
}

// VerifyRequiredFiles checks required project/licensing/docs files exist.
func VerifyRequiredFiles(repoRoot string) error {
	license, err := os.ReadFile(filepath.Join(repoRoot, "LICENSE"))
	if err != nil || !strings.Contains(string(license), "MIT License") {
		return fmt.Errorf("LICENSE missing or not MIT")
	}
	notice, err := os.ReadFile(filepath.Join(repoRoot, "NOTICE"))
	if err != nil || !strings.Contains(string(notice), "third-party notices") {
		return fmt.Errorf("NOTICE missing or lacks third-party notice mechanism")
	}
	changelog, err := os.ReadFile(filepath.Join(repoRoot, "CHANGELOG.md"))
	if err != nil {
		return fmt.Errorf("CHANGELOG.md missing")
	}
	if _, err := tooling.ParseChangelog(changelog); err != nil {
		return fmt.Errorf("CHANGELOG.md invalid: %w", err)
	}
	for _, rel := range []string{
		"README.md", "docs/contributing.md", "docs/ci.md", "docs/release.md", "docs/dependencies.md",
		"docs/cli.md", "docs/config.md", "docs/metadata.md", "docs/discovery.md", "docs/engine.md",
		"docs/rbs.md", "docs/rbs-coverage.json",
		"docs/schemas/lint-json-v1.schema.json",
		"benchmarks/schema.json", "benchmarks/baselines.json",
	} {
		if info, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(rel))); err != nil || info.IsDir() {
			return fmt.Errorf("required documentation/config file missing: %s", rel)
		}
	}
	// Benchmark schema/baseline JSON must be valid.
	for _, rel := range []string{"benchmarks/schema.json", "benchmarks/baselines.json"} {
		b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			return fmt.Errorf("%s invalid JSON: %w", rel, err)
		}
	}
	// No vendor directory / vendoring.
	if info, err := os.Stat(filepath.Join(repoRoot, "vendor")); err == nil && info.IsDir() {
		return fmt.Errorf("vendor/ directory is forbidden (no vendoring policy)")
	}
	gi, err := os.ReadFile(filepath.Join(repoRoot, ".gitignore"))
	if err != nil {
		return fmt.Errorf("read .gitignore: %w", err)
	}
	for _, want := range []string{"/dragonruby-pro-*/", "/dragonruby-pro-*.zip"} {
		if !strings.Contains(string(gi), want) {
			return fmt.Errorf(".gitignore missing SDK ignore pattern %q", want)
		}
	}
	goMod, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		return fmt.Errorf("go.mod missing")
	}
	if strings.Contains(string(goMod), "gopkg.in/yaml") {
		return fmt.Errorf("F05 metadata policy forbids a YAML dependency")
	}
	if !strings.Contains(string(goMod), "go 1.27.5") {
		return fmt.Errorf("go.mod must pin Go toolchain version 1.27.5")
	}
	return nil
}

// VerifySDKFree rejects SDK paths, licensed payloads, binaries, and forbidden
// files anywhere in the worktree, including untracked/ignored files (used by
// the optional SDK workflow post-run checks).
func VerifySDKFree(repoRoot string) error {
	return verifySDKFreeWorktree(repoRoot)
}

// verifyTrackedSDKFree checks tracked repository content (or the whole tree
// when not a git checkout); used by public policy verification.
func verifyTrackedSDKFree(repoRoot string) error {
	var files []string
	if _, err := os.Stat(filepath.Join(repoRoot, ".git")); err == nil {
		if out, err := exec.Command("git", "-C", repoRoot, "ls-files", "-z").Output(); err == nil {
			for _, f := range bytes.Split(out, []byte{0}) {
				if len(f) > 0 {
					files = append(files, filepath.ToSlash(string(f)))
				}
			}
		}
	}
	if len(files) > 0 {
		sort.Strings(files)
		return verifySDKFreeFiles(repoRoot, files)
	}
	return verifySDKFreeWorktree(repoRoot)
}

func verifySDKFreeWorktree(repoRoot string) error {
	err := filepath.WalkDir(repoRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if path != repoRoot && name == ".git" {
				return filepath.SkipDir
			}
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			// Validate directory segments so an untracked SDK directory fails fast.
			lower := strings.ToLower(rel)
			for _, seg := range strings.Split(lower, "/") {
				if strings.HasPrefix(seg, "dragonruby-pro-") {
					return fmt.Errorf("licensed SDK path is present in worktree: %s", rel)
				}
				if seg == "vendor" {
					return fmt.Errorf("vendor directory is present in worktree: %s", rel)
				}
			}
			return nil
		}
		return validateTrackedPath(rel)
	})
	if err != nil {
		return err
	}
	var files []string
	_ = filepath.WalkDir(repoRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != repoRoot && name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(files)
	return verifySDKFreeFiles(repoRoot, files)
}

func verifySDKFreeFiles(repoRoot string, files []string) error {
	for _, rel := range files {
		if err := validateTrackedPath(rel); err != nil {
			return err
		}
		full := filepath.Join(repoRoot, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		if info.Size() > 0 {
			f, oerr := os.Open(full)
			if oerr == nil {
				var magic [4]byte
				n, _ := f.Read(magic[:])
				f.Close()
				if n >= 4 && isBinaryMagic(magic[:]) {
					return fmt.Errorf("binary executable tracked at %s", rel)
				}
			}
		}
	}
	return nil
}

func isBinaryMagic(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	// ELF, PE/MZ, Mach-O 32/64 both endiannesses, and fat/universal Mach-O.
	if b[0] == 0x7f && b[1] == 'E' && b[2] == 'L' && b[3] == 'F' {
		return true
	}
	if b[0] == 'M' && b[1] == 'Z' {
		return true
	}
	switch {
	case b[0] == 0xfe && b[1] == 0xed && b[2] == 0xfa && (b[3] == 0xce || b[3] == 0xcf):
		return true
	case b[0] == 0xce && b[1] == 0xfa && b[2] == 0xed && b[3] == 0xfe:
		return true
	case b[0] == 0xcf && b[1] == 0xfa && b[2] == 0xed && b[3] == 0xfe:
		return true
	case b[0] == 0xca && b[1] == 0xfe && b[2] == 0xba && (b[3] == 0xbe || b[3] == 0xbf):
		return true
	case b[0] == 0xbe && b[1] == 0xba && b[2] == 0xfe && (b[3] == 0xca || b[3] == 0xcf):
		return true
	case b[0] == 0xbf && b[1] == 0xba && b[2] == 0xfe && b[3] == 0xca:
		return true
	}
	return false
}

func validateTrackedPath(rel string) error {
	lower := strings.ToLower(rel)
	for _, seg := range strings.Split(lower, "/") {
		if strings.HasPrefix(seg, "dragonruby-pro-") {
			return fmt.Errorf("tracked licensed SDK path is forbidden: %s", rel)
		}
		if seg == "vendor" {
			return fmt.Errorf("tracked vendor directory is forbidden: %s", rel)
		}
	}
	for _, forbidden := range []string{"eula.txt", "license.key", ".so", ".dll", ".dylib", ".exe", ".zip", ".tar.gz"} {
		if strings.HasSuffix(lower, forbidden) {
			return fmt.Errorf("forbidden file type in repository (%s): %s", forbidden, rel)
		}
	}
	if strings.Contains(lower, "/samples/") && !strings.HasPrefix(rel, "docs/") && !strings.HasPrefix(rel, "testdata/fixtures/") {
		return fmt.Errorf("SDK samples path is forbidden: %s", rel)
	}
	return nil
}

// VerifyWorkflows validates workflow hardening/separation policies.
func VerifyWorkflows(repoRoot string) error {
	dir := filepath.Join(repoRoot, ".github", "workflows")
	required := []string{"ci.yml", "sdk-corpus.yml", "release.yml"}
	texts := map[string]string{}
	for _, name := range required {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("required workflow missing: %s", name)
		}
		texts[name] = string(b)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yml") && !strings.HasSuffix(e.Name(), ".yaml")) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		texts[e.Name()] = string(b)
	}
	for name, text := range texts {
		if err := ValidateActionsPinned(text); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if err := ValidateCIWorkflow(texts["ci.yml"]); err != nil {
		return fmt.Errorf("ci.yml: %w", err)
	}
	if err := ValidateSDKWorkflow(texts["sdk-corpus.yml"]); err != nil {
		return fmt.Errorf("sdk-corpus.yml: %w", err)
	}
	if err := ValidateReleaseWorkflow(texts["release.yml"]); err != nil {
		return fmt.Errorf("release.yml: %w", err)
	}
	return nil
}

func ValidateActionsPinned(text string) error {
	if strings.Contains(text, "pull_request_target") {
		return fmt.Errorf("pull_request_target is forbidden")
	}
	matches := actionUseRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return fmt.Errorf("no pinned action uses found")
	}
	for _, m := range matches {
		ref := strings.Trim(m[1], `"'`)
		if !pinnedActionRe.MatchString(ref) {
			return fmt.Errorf("action %q is not pinned to a full 40-hex commit SHA", ref)
		}
	}
	return nil
}

func ValidateCIWorkflow(text string) error {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if err := ValidateActionsPinned(text); err != nil {
		return err
	}
	required := []string{
		"pull_request:", "push:", "contents: read", "cancel-in-progress: true",
		"ubuntu-24.04-arm", "ubuntu-24.04", "macos-15", "macos-15-intel", "windows-2022",
		"if: github.event_name == 'push'",
		"timeout-minutes:", `go-version: "1.27.5"`, "fmt-check", "go vet ./...",
		"go test ./...", "go test -race ./...", "fuzz-smoke", "bench-smoke",
		"release snapshot", "verify-policy", "licenses",
	}
	for _, want := range required {
		if !strings.Contains(text, want) {
			return fmt.Errorf("required CI policy element missing: %q", want)
		}
	}
	forbidden := []string{
		"pull_request_target", "self-hosted", "secrets.", "continue-on-error",
		"allow-failure", "dragonruby-pro", "ZILANT_DRAGONRUBY_PATH", "ubuntu-latest",
	}
	for _, bad := range forbidden {
		if strings.Contains(text, bad) {
			return fmt.Errorf("forbidden CI policy element present: %q", bad)
		}
	}
	if strings.Count(text, "timeout-minutes:") < 5 {
		return fmt.Errorf("all CI jobs must define bounded timeout-minutes")
	}
	if !strings.Contains(text, "timeout-minutes: 5\n") {
		return fmt.Errorf("fuzz-smoke job must have 5-minute job timeout")
	}
	if !strings.Contains(text, "actions/setup-go@") || strings.Contains(text, "actions/cache@") {
		return fmt.Errorf("unexpected CI cache action usage")
	}
	if !strings.Contains(text, "-fuzztime=5s") && !strings.Contains(text, "--time 5s") {
		return fmt.Errorf("fuzz smoke must run 5s per target")
	}
	return nil
}

func ValidateSDKWorkflow(text string) error {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if err := ValidateActionsPinned(text); err != nil {
		return err
	}
	// Trigger block must only allow workflow_dispatch (no PR/push/tag triggers).
	if !strings.Contains(text, "workflow_dispatch:") {
		return fmt.Errorf("optional SDK workflow must use workflow_dispatch")
	}
	for _, bad := range []string{"pull_request", "push:", "tags:", "schedule:"} {
		if strings.Contains(text, bad) {
			return fmt.Errorf("optional SDK workflow must not have trigger %q", bad)
		}
	}
	required := []string{
		"self-hosted", "environment: sdk-corpus", "contents: read", "cache: false",
		"github.ref_protected", "sdk-verify", "verify-policy --sdk-free", "rm -rf",
		"sdk-corpus-summary", "upload-artifact@",
	}
	for _, want := range required {
		if !strings.Contains(text, want) {
			return fmt.Errorf("optional SDK workflow missing %q", want)
		}
	}
	forbidden := []string{
		"contents: write", "actions/cache@", "cache: true", "continue-on-error",
		"allow-failure", "secrets.", "pull_request_target",
	}
	for _, bad := range forbidden {
		if strings.Contains(text, bad) {
			return fmt.Errorf("optional SDK workflow forbidden element: %q", bad)
		}
	}
	// Artifact upload may only reference the sanitized summary file.
	idx := strings.Index(text, "upload-artifact@")
	if idx >= 0 {
		tail := text[idx:]
		if end := strings.Index(tail, "\n      - name:"); end > 0 {
			tail = tail[:end]
		}
		if strings.Contains(tail, "path: .") || strings.Contains(tail, "path: ${{ github.workspace") {
			return fmt.Errorf("optional SDK workflow may only upload allowlisted sanitized summary artifact")
		}
		if !strings.Contains(tail, "sdk-summary") && !strings.Contains(tail, "sdk-corpus-summary") {
			return fmt.Errorf("optional SDK workflow artifact must be the sanitized summary")
		}
	}
	return nil
}

func ValidateReleaseWorkflow(text string) error {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if err := ValidateActionsPinned(text); err != nil {
		return err
	}
	required := []string{
		"tags:", "v*.*.*", "workflow_dispatch:", "environment: release", "contents: write",
		"contents: read", "release preflight", "--require-ci", "release normalize", "--source-date-epoch",
		"release postflight", "gh release upload", "gh release delete-asset",
		"isDraft", "refusing to modify published release",
		"goreleaser-action@", `version: "v2.20.7"`, "release --clean --release-notes=release-notes.md",
		"--notes release-notes.md", "UNSIGNED", "draft",
	}
	for _, want := range required {
		if !strings.Contains(text, want) && !(want == "UNSIGNED" && strings.Contains(text, "unsigned")) {
			return fmt.Errorf("release workflow missing %q", want)
		}
	}
	for _, bad := range []string{
		"pull_request", "self-hosted", "continue-on-error", "notarize", "APPLE_ID",
		"WINDOWS_CERT", "SIGNING", "signing-key", "secrets.APPLE", "secrets.WINDOWS",
		"--clobber",
	} {
		if strings.Contains(text, bad) {
			return fmt.Errorf("release workflow forbidden element: %q", bad)
		}
	}
	if !strings.Contains(text, "Draft release created") {
		return fmt.Errorf("release workflow must keep draft publication manual")
	}
	return nil
}

// VerifyGoreleaserConfig validates .goreleaser.yaml policy surface.
func VerifyGoreleaserConfig(repoRoot string) error {
	b, err := os.ReadFile(filepath.Join(repoRoot, ".goreleaser.yaml"))
	if err != nil {
		return fmt.Errorf("read .goreleaser.yaml: %w", err)
	}
	text := string(b)
	required := []string{
		"version: 2", "main: ./cmd/zilant", "CGO_ENABLED=0", "GOTOOLCHAIN=local",
		"-trimpath", "-buildvcs=false", "mod_timestamp:", "buildinfo.Marker=", "name_template: \"zilant_{{ .Version }}_{{ .Os }}_{{ .Arch }}\"",
		"format_overrides:", "- zip", "- LICENSE", "- NOTICE",
		"checksum:", "name_template: \"zilant_{{ .Version }}_checksums.txt\"", "algorithm: sha256",
		"draft: true", "prerelease: false",
	}
	for _, want := range required {
		if !strings.Contains(text, want) {
			return fmt.Errorf(".goreleaser.yaml missing %q", want)
		}
	}
	for _, bad := range []string{"disable: true", "goreleaser-pro", "signs:", "notarize:", "cosign", "pro: true"} {
		if strings.Contains(text, bad) {
			return fmt.Errorf(".goreleaser.yaml forbidden setting: %q", bad)
		}
	}
	return nil
}
