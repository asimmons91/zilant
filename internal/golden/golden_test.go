package golden

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckDoesNotAutoUpdateWithoutOptIn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "golden.txt")
	if ok, err := Check(path, []byte("first\n"), false); ok || err == nil {
		t.Fatal("missing golden must fail without update")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("normal check created golden file")
	}
	if ok, err := Check(path, []byte("first\n"), true); !ok || err != nil {
		t.Fatalf("explicit update failed: %v", err)
	}
	if ok, err := Check(path, []byte("first\n"), false); !ok || err != nil {
		t.Fatalf("matching golden failed: %v", err)
	}
	if ok, err := Check(path, []byte("second\n"), false); ok || err == nil {
		t.Fatal("mismatched golden must fail without update")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "first\n" {
		t.Fatal("mismatch modified golden without update")
	}
	// Explicit update with identical content does not rewrite mtime-sensitive file.
	info1, _ := os.Stat(path)
	if _, err := Check(path, []byte("first\n"), true); err != nil {
		t.Fatal(err)
	}
	info2, _ := os.Stat(path)
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatal("identical golden update rewrote file")
	}
	// Explicit update changes content.
	if _, err := Check(path, []byte("second\n"), true); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != "second\n" {
		t.Fatal("explicit update did not write")
	}
}
