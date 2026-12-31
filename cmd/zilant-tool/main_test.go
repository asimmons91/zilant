package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsInsideMainPathResolvesSymlinks(t *testing.T) {
	base := t.TempDir()
	sdk := filepath.Join(base, "sdk")
	if err := os.MkdirAll(filepath.Join(sdk, "reports"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link-to-sdk")
	if err := os.Symlink(sdk, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if !isInsideMainPath(sdk, filepath.Join(link, "reports", "out.json")) {
		t.Fatal("symlink path into SDK was not detected")
	}
	if isInsideMainPath(sdk, filepath.Join(base, "outside.json")) {
		t.Fatal("outside path flagged as inside SDK")
	}
	dangling := filepath.Join(base, "dangling.json")
	if err := os.Symlink(filepath.Join(sdk, "new.json"), dangling); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if !isInsideMainPath(sdk, dangling) {
		t.Fatal("dangling symlink into SDK was not detected")
	}
	sub := filepath.Join(sdk, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(base, "link-dir")
	if err := os.Symlink(sub, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	symlinkDotDot := linkDir + string(filepath.Separator) + ".." + string(filepath.Separator) + "inside.json"
	if !isInsideMainPath(sdk, symlinkDotDot) {
		t.Fatal("symlink followed by .. into SDK was not detected")
	}
}
