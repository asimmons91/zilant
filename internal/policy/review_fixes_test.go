package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifySDKFreeDetectsUntrackedGitWorktreeAndLargeBinary(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "dragonruby-pro-linux-amd64", "eula.txt")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("license\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySDKFree(dir); err == nil || !strings.Contains(err.Error(), "dragonruby-pro") {
		t.Fatalf("untracked SDK in git worktree err = %v", err)
	}

	dir2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir2, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 4<<20+1)
	copy(big, []byte{0x7f, 'E', 'L', 'F'})
	if err := os.WriteFile(filepath.Join(dir2, "big.dat"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySDKFree(dir2); err == nil || !strings.Contains(err.Error(), "binary executable") {
		t.Fatalf("large ELF err = %v", err)
	}
}

func TestReleaseWorkflowRejectsClobberAndRequiresDraftCheck(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(repoRoot(), ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateReleaseWorkflow(string(src)); err != nil {
		t.Fatalf("committed release workflow invalid: %v", err)
	}
	clobber := strings.Replace(string(src), "gh release upload", "gh release upload --clobber", 1)
	if err := ValidateReleaseWorkflow(clobber); err == nil {
		t.Fatal("--clobber upload should be forbidden")
	}
	noDraft := strings.ReplaceAll(string(src), "isDraft", "draftState")
	if err := ValidateReleaseWorkflow(noDraft); err == nil {
		t.Fatal("missing draft guard should be forbidden")
	}
}
