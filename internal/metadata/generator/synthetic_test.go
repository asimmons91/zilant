package generator

import (
	"os"
	"path/filepath"
	"testing"
)

// syntheticOverlayDir copies committed overlays and replaces the RBS overlay
// with the mini-SDK fixture's synthetic catalog.
func syntheticOverlayDir(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	realDir := overlayDir()
	entries, err := os.ReadDir(realDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == "rbs.json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(realDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot(), "testdata", "fixtures", "f05", "rbs-synthetic-overlay.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "rbs.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}
