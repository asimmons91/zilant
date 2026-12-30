package tooling

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSDKVerifySkipAndSyntheticDiffSanitized(t *testing.T) {
	out := filepath.Join(t.TempDir(), "summary.json")
	sum, err := RunSDKVerify(map[string]string{}, repoRootForTooling(), out)
	if err != nil || sum.Status != "skipped" {
		t.Fatalf("skip summary = %+v err=%v", sum, err)
	}
	b, _ := os.ReadFile(out)
	if !strings.Contains(string(b), `"status": "skipped"`) {
		t.Fatalf("skip summary file = %s", b)
	}
	// Configured invalid SDK fails.
	_, err = RunSDKVerify(map[string]string{"ZILANT_DRAGONRUBY_PATH": t.TempDir()}, repoRootForTooling(), out)
	if err == nil {
		t.Fatal("invalid configured SDK should fail")
	}
	// Synthetic mini-SDK produces a sanitized diff summary without copying prose.
	mini := filepath.Join(repoRootForTooling(), "testdata", "fixtures", "f05", "mini-sdk")
	sum, err = RunSDKVerify(map[string]string{"ZILANT_DRAGONRUBY_PATH": mini}, repoRootForTooling(), out)
	if err == nil || sum.Status != "diff" || sum.ProfileID != "dragonruby-7.25" || sum.ByteEqual {
		t.Fatalf("mini SDK verify = %+v err=%v", sum, err)
	}
	b, _ = os.ReadFile(out)
	if strings.Contains(string(b), "synthetic test fixture") || strings.Contains(string(b), "Synthetic") {
		t.Fatalf("summary leaked SDK/fixture text: %s", b)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("summary invalid JSON: %v", err)
	}
}

func repoRootForTooling() string { return filepath.Join("..", "..") }
