// Package golden provides explicit, reviewable golden snapshot checks.
// Normal test/CI runs never update goldens; set UPDATE_GOLDENS=1 intentionally.
package golden

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// UpdateEnabled reports whether explicit golden updates were requested.
func UpdateEnabled() bool { return os.Getenv("UPDATE_GOLDENS") == "1" }

// Check compares got with the golden file path, optionally updating it when
// update is true. It returns (matched, error).
func Check(path string, got []byte, update bool) (bool, error) {
	if update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return false, err
		}
		if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, got) {
			return true, nil
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			return false, err
		}
		return true, nil
	}
	want, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("golden %s missing (%v); review and run with UPDATE_GOLDENS=1 to create", path, err)
	}
	if !bytes.Equal(want, got) {
		return false, fmt.Errorf("golden %s mismatch; review diff and run with UPDATE_GOLDENS=1 to update", path)
	}
	return true, nil
}

// Assert checks a golden file using the explicit UPDATE_GOLDENS environment
// opt-in. It never auto-updates silently during normal test runs.
func Assert(t testing.TB, path string, got []byte) {
	t.Helper()
	ok, err := Check(path, got, UpdateEnabled())
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatalf("golden %s mismatch", path)
	}
}
