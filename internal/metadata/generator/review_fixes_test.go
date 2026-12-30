package generator

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVersionFromSDKAcceptsBOM(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(miniSDK(), "docs", "version.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "version.txt"), append([]byte{0xEF, 0xBB, 0xBF}, raw...), 0o644); err != nil {
		t.Fatal(err)
	}
	changelog, err := os.ReadFile(filepath.Join(miniSDK(), "CHANGELOG-CURR.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CHANGELOG-CURR.txt"), changelog, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := versionFromSDK(dir); err != nil {
		t.Fatalf("BOM docs/version.txt rejected: %v", err)
	}
}
