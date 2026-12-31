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
	// Use a temp repo root with the synthetic RBS overlay matching mini-SDK API facts.
	miniRepo := t.TempDir()
	ovDst := filepath.Join(miniRepo, "internal", "metadata", "overlays")
	if err := os.MkdirAll(ovDst, 0o755); err != nil {
		t.Fatal(err)
	}
	ovSrc := filepath.Join(repoRootForTooling(), "internal", "metadata", "overlays")
	entries, err := os.ReadDir(ovSrc)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == "rbs.json" {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(ovSrc, e.Name()))
		if rerr != nil {
			t.Fatal(rerr)
		}
		if werr := os.WriteFile(filepath.Join(ovDst, e.Name()), b, 0o644); werr != nil {
			t.Fatal(werr)
		}
	}
	rbsSyn, rerr := os.ReadFile(filepath.Join(repoRootForTooling(), "testdata", "fixtures", "f05", "rbs-synthetic-overlay.json"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if werr := os.WriteFile(filepath.Join(ovDst, "rbs.json"), rbsSyn, 0o644); werr != nil {
		t.Fatal(werr)
	}
	mini := filepath.Join(repoRootForTooling(), "testdata", "fixtures", "f05", "mini-sdk")
	sum, err = RunSDKVerify(map[string]string{"ZILANT_DRAGONRUBY_PATH": mini}, miniRepo, out)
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
