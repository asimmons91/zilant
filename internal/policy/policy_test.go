package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot() string { return filepath.Join("..", "..") }

func TestCommittedWorkflowsGoreleaserAndPoliciesPass(t *testing.T) {
	if err := VerifyWorkflows(repoRoot()); err != nil {
		t.Fatalf("workflows policy failed: %v", err)
	}
	if err := VerifyGoreleaserConfig(repoRoot()); err != nil {
		t.Fatalf("goreleaser policy failed: %v", err)
	}
	if err := VerifyRepository(repoRoot()); err != nil {
		t.Fatalf("repository policy failed: %v", err)
	}
}

func TestWorkflowViolationsRejected(t *testing.T) {
	ci, err := os.ReadFile(filepath.Join(repoRoot(), ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	baseCI := string(ci)
	if err := ValidateCIWorkflow(baseCI); err != nil {
		t.Fatalf("base CI invalid: %v", err)
	}
	violations := []struct {
		name string
		text string
	}{
		{"unpinned action", strings.Replace(baseCI, "actions/checkout@11d5960a326750d5838078e36cf38b85af677262", "actions/checkout@v4", 1)},
		{"arm64 dropped", strings.Replace(baseCI, "ubuntu-24.04-arm", "ubuntu-24.04", 1)},
		{"allow failure", strings.Replace(baseCI, "timeout-minutes: 20", "timeout-minutes: 20\n    continue-on-error: true", 1)},
		{"self hosted in public", strings.Replace(baseCI, "runs-on: ubuntu-24.04", "runs-on: self-hosted", 1)},
		{"ubuntu-latest", strings.Replace(baseCI, "runs-on: ubuntu-24.04", "runs-on: ubuntu-latest", 1)},
		{"secrets in CI", strings.Replace(baseCI, "permissions:\n  contents: read", "permissions:\n  contents: read\n  # secrets.TOKEN", 1)},
		{"fuzz timeout missing", strings.Replace(baseCI, "timeout-minutes: 5", "timeout-minutes: 10", 1)},
	}
	for _, v := range violations {
		if err := ValidateCIWorkflow(v.text); err == nil {
			t.Errorf("%s: expected CI policy rejection", v.name)
		}
	}
	if err := ValidateActionsPinned("uses: actions/checkout@v4\n"); err == nil {
		t.Fatal("unpinned action should fail")
	}
	if err := ValidateActionsPinned("uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262 # v4\n"); err != nil {
		t.Fatalf("pinned action failed: %v", err)
	}
	if err := ValidateActionsPinned("on: pull_request_target\nuses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262\n"); err == nil {
		t.Fatal("pull_request_target should fail")
	}

	sdk, _ := os.ReadFile(filepath.Join(repoRoot(), ".github", "workflows", "sdk-corpus.yml"))
	baseSDK := string(sdk)
	if err := ValidateSDKWorkflow(baseSDK); err != nil {
		t.Fatalf("base SDK workflow invalid: %v", err)
	}
	for _, tc := range []struct {
		name string
		text string
	}{
		{"fork PR trigger", strings.Replace(baseSDK, "workflow_dispatch:", "pull_request:\n  workflow_dispatch:", 1)},
		{"cache enabled", strings.Replace(baseSDK, "cache: false", "cache: true", 1)},
		{"write permissions", strings.Replace(baseSDK, "contents: read", "contents: write", 1)},
		{"no approval ref", strings.Replace(baseSDK, "if: github.ref_protected == true", "if: true", 1)},
		{"no cleanup", strings.Replace(baseSDK, "rm -rf", "true", 1)},
		{"sdk upload", strings.Replace(baseSDK, "path: ${{ runner.temp }}/zilant-sdk-summary.json", "path: ${{ github.workspace }}/dragonruby-pro-linux-amd64", 1)},
	} {
		if err := ValidateSDKWorkflow(tc.text); err == nil {
			t.Errorf("SDK workflow %s should fail", tc.name)
		}
	}

	rel, _ := os.ReadFile(filepath.Join(repoRoot(), ".github", "workflows", "release.yml"))
	baseRel := string(rel)
	if err := ValidateReleaseWorkflow(baseRel); err != nil {
		t.Fatalf("base release workflow invalid: %v", err)
	}
	for _, tc := range []struct {
		name string
		text string
	}{
		{"PR trigger", strings.Replace(baseRel, "tags:", "pull_request:\n  tags:", 1)},
		{"no environment", strings.Replace(baseRel, "environment: release", "environment: none", 1)},
		{"no postflight", strings.Replace(baseRel, "release postflight", "true", 1)},
		{"signing secret", strings.Replace(baseRel, "GITHUB_TOKEN: ${{ github.token }}", "secrets.APPLE_ID: x", 1)},
		{"self hosted", strings.Replace(baseRel, "runs-on: ubuntu-24.04", "runs-on: self-hosted", 1)},
	} {
		if err := ValidateReleaseWorkflow(tc.text); err == nil {
			t.Errorf("release workflow %s should fail", tc.name)
		}
	}
}

func TestSDKFreeScanRejectsTrackedSDKAndBinaries(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySDKFree(dir); err != nil {
		t.Fatalf("clean dir failed: %v", err)
	}
	// Licensed SDK path.
	sdkDir := filepath.Join(dir, "dragonruby-pro-linux-amd64")
	if err := os.MkdirAll(sdkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdkDir, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySDKFree(dir); err == nil {
		t.Fatal("tracked SDK path should fail scan")
	}
	os.RemoveAll(sdkDir)
	// Binary executable magic.
	bin := filepath.Join(dir, "tool")
	if err := os.WriteFile(bin, []byte{0x7f, 'E', 'L', 'F', 0}, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifySDKFree(dir); err == nil {
		t.Fatal("ELF binary should fail scan")
	}
	os.Remove(bin)
	// Forbidden archive extension.
	if err := os.WriteFile(filepath.Join(dir, "something.zip"), []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySDKFree(dir); err == nil {
		t.Fatal("archive should fail scan")
	}
}
