package rbsprofile

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/reference"
)

type fakeReconstructRunner struct {
	calls       [][]string
	failApply   bool
	failBuild   bool
	createBuild bool
}

func (f *fakeReconstructRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, []byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	switch {
	case strings.HasSuffix(name, "mruby") || name == "mruby":
		return []byte("F14MODULE\tObject\tclass\nF14METHOD\tObject#to_s\nF14SMETHOD\tObject.new\n"), nil, nil
	}
	switch name {
	case "git":
		if f.failApply {
			return nil, []byte("apply failed"), fmt.Errorf("exit 1")
		}
		return nil, nil, nil
	case "rake":
		if f.failBuild {
			return nil, []byte("rake missing"), fmt.Errorf("exit 1")
		}
		if f.createBuild {
			bin := filepath.Join(dir, "build", "host", "bin", "mruby")
			if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
				return nil, nil, err
			}
			if err := os.WriteFile(bin, []byte("fake-mruby"), 0o755); err != nil {
				return nil, nil, err
			}
		}
		return nil, nil, nil
	}
	return nil, nil, nil
}

func makeTarGz(t *testing.T, top string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		data := []byte(content)
		hdr := &tar.Header{Name: top + "/" + name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type reconstructEnv struct {
	base     string
	repoRoot string
	sdkPath  string
	workdir  string
	pins     Pins
	archive  []byte
	patch    []byte
	fetchCnt int
	runner   *fakeReconstructRunner
}

func newReconstructEnv(t *testing.T) *reconstructEnv {
	t.Helper()
	base := t.TempDir()
	repoRoot := filepath.Join(base, "repo")
	sdkPath := filepath.Join(base, "sdk")
	workdir := filepath.Join(base, "external")
	if err := os.MkdirAll(repoRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"src/core.c":     "int core;\n",
		"mrblib/core.rb": "class X\nend\n",
	}
	archive := makeTarGz(t, "mruby-commit", files)
	treeTmp := filepath.Join(base, "treehash")
	for name, content := range files {
		p := filepath.Join(treeTmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	treeHash, err := reference.TreeSHA256(treeTmp)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(treeTmp)
	patch := []byte("diff --git a/src/core.c b/src/core.c\n--- a/src/core.c\n+++ b/src/core.c\n@@ -1 +1 @@\n-old\n+new\n")
	patchDir := filepath.Join(sdkPath, "docs", "oss", "mruby")
	if err := os.MkdirAll(patchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(patchDir, "dragonruby-mruby-1.patch"), patch, 0o644); err != nil {
		t.Fatal(err)
	}
	pins := Pins{
		PatchSeries:       []PatchPin{{Order: 1, Name: "dragonruby-mruby-1.patch", SHA256: shaHex(patch)}},
		PatchedTreeSHA256: treeHash,
		PatchedTreeFiles:  len(files),
	}
	pins.Upstream.Commit = "0123456789abcdef0123456789abcdef01234567"
	pins.Upstream.Tag = "3.0.0"
	pins.Upstream.ArchiveURL = "https://example.invalid/archive.tar.gz"
	pins.Upstream.ArchiveSHA256 = shaHex(archive)
	pins.Upstream.SourceTreeSHA256 = treeHash
	return &reconstructEnv{
		base: base, repoRoot: repoRoot, sdkPath: sdkPath, workdir: workdir,
		pins: pins, archive: archive, patch: patch, runner: &fakeReconstructRunner{},
	}
}

func (e *reconstructEnv) cfg() ReconstructConfig {
	return ReconstructConfig{
		SDKPath: e.sdkPath, Workdir: e.workdir, RepoRoot: e.repoRoot, Pins: e.pins,
		Runner: e.runner,
		Fetcher: func(string) ([]byte, error) {
			e.fetchCnt++
			return e.archive, nil
		},
	}
}

func TestReconstructVerifiesAppliesCachesAndOptionalBuild(t *testing.T) {
	e := newReconstructEnv(t)
	if err := os.MkdirAll(filepath.Join(e.workdir, "patches"), 0o755); err != nil {
		t.Fatal(err)
	}
	stalePatch := filepath.Join(e.workdir, "patches", "p02.patch")
	if err := os.WriteFile(stalePatch, []byte("stale patch"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Reconstruct(context.Background(), e.cfg())
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	if len(res.PatchesVerified) != 1 || len(res.PatchesApplied) != 1 || len(res.PatchesSkipped) != 0 {
		t.Fatalf("patch result = %+v", res)
	}
	if res.PatchedTreeSHA256 != e.pins.PatchedTreeSHA256 || res.PatchedTreeFiles != e.pins.PatchedTreeFiles {
		t.Fatalf("tree hash result = %+v", res)
	}
	if res.BuildStatus == "" || !strings.Contains(res.BuildStatus, "skipped") {
		t.Fatalf("build status = %q", res.BuildStatus)
	}
	if len(res.PatchTouched["src/core.c"]) != 1 || res.PatchTouched["src/core.c"][0] != "dragonruby-mruby-1.patch" {
		t.Fatalf("patch touched = %+v", res.PatchTouched)
	}
	if _, err := os.Stat(stalePatch); !os.IsNotExist(err) {
		t.Fatalf("stale normalized patch was not cleared: %v", err)
	}
	if e.fetchCnt != 1 {
		t.Fatalf("fetch count = %d", e.fetchCnt)
	}
	if _, err := os.Stat(filepath.Join(res.TreeRoot, "src", "core.c")); err != nil {
		t.Fatal(err)
	}
	// Second run uses cached external workspace and skips apply/fetch.
	applyCalls := len(e.runner.calls)
	res2, err := Reconstruct(context.Background(), e.cfg())
	if err != nil {
		t.Fatalf("cached Reconstruct: %v", err)
	}
	if e.fetchCnt != 1 {
		t.Fatalf("cached run refetched archive: %d", e.fetchCnt)
	}
	if len(e.runner.calls) != applyCalls {
		t.Fatalf("cached run re-applied patches: %v", e.runner.calls[applyCalls:])
	}
	if len(res2.PatchesApplied) != 1 || res2.PatchesApplied[0] != "(cached external workspace)" {
		t.Fatalf("cached result = %+v", res2)
	}
	// Optional reference build in isolated tree.
	e2 := newReconstructEnv(t)
	e2.runner.createBuild = true
	e2.pins.PatchedTreeSHA256 = e2.pins.Upstream.SourceTreeSHA256
	cfg2 := e2.cfg()
	cfg2.ReferenceBuild = true
	res3, err := Reconstruct(context.Background(), cfg2)
	if err != nil {
		t.Fatalf("reference build Reconstruct: %v", err)
	}
	if !strings.Contains(res3.BuildStatus, "reference-build completed") {
		t.Fatalf("build status = %q", res3.BuildStatus)
	}
	if res3.ReferenceEnumerationClasses != 1 || res3.ReferenceEnumerationMethods != 2 || res3.ReferenceEnumerationPath == "" {
		t.Fatalf("reference enumeration result = %+v", res3)
	}
	enumRaw, err := os.ReadFile(res3.ReferenceEnumerationPath)
	if err != nil || !strings.Contains(string(enumRaw), `"Object"`) {
		t.Fatalf("reference enumeration report = %s err=%v", enumRaw, err)
	}
	// Build failure reports actionable prerequisites.
	e3 := newReconstructEnv(t)
	e3.runner.failBuild = true
	cfg3 := e3.cfg()
	cfg3.ReferenceBuild = true
	if _, err := Reconstruct(context.Background(), cfg3); err == nil || !strings.Contains(err.Error(), "prerequisites") {
		t.Fatalf("build failure err = %v", err)
	}
}

func TestReconstructRejectsHashOrderAndWorkspaceDrift(t *testing.T) {
	// Patch hash mismatch.
	e := newReconstructEnv(t)
	if err := os.WriteFile(filepath.Join(e.sdkPath, "docs", "oss", "mruby", "dragonruby-mruby-1.patch"), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Reconstruct(context.Background(), e.cfg()); err == nil || !strings.Contains(err.Error(), "patch") || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("patch mismatch err = %v", err)
	}
	// Patch order/name mismatch.
	e2 := newReconstructEnv(t)
	e2.pins.PatchSeries[0].Name = "dragonruby-mruby-2.patch"
	if _, err := Reconstruct(context.Background(), e2.cfg()); err == nil || !strings.Contains(err.Error(), "patch order") {
		t.Fatalf("patch order err = %v", err)
	}
	// Archive hash mismatch.
	e3 := newReconstructEnv(t)
	e3.archive = append([]byte(nil), e3.archive...)
	e3.archive = append(e3.archive, 'x')
	cfg := e3.cfg()
	cfg.Pins.Upstream.ArchiveSHA256 = strings.Repeat("0", 64)
	if _, err := Reconstruct(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "archive SHA-256 mismatch") {
		t.Fatalf("archive mismatch err = %v", err)
	}
	// Patched tree digest mismatch.
	e4 := newReconstructEnv(t)
	e4.pins.PatchedTreeSHA256 = strings.Repeat("f", 64)
	if _, err := Reconstruct(context.Background(), e4.cfg()); err == nil || !strings.Contains(err.Error(), "patched source tree verification failed") {
		t.Fatalf("patched tree mismatch err = %v", err)
	}
	// Workdir inside repository rejected.
	e5 := newReconstructEnv(t)
	cfg5 := e5.cfg()
	cfg5.Workdir = filepath.Join(e5.repoRoot, "tmp-ref")
	if _, err := Reconstruct(context.Background(), cfg5); err == nil || !strings.Contains(err.Error(), "outside the repository") {
		t.Fatalf("unsafe workdir err = %v", err)
	}
	// Missing SDK directory actionable prerequisite.
	e6 := newReconstructEnv(t)
	cfg6 := e6.cfg()
	cfg6.SDKPath = filepath.Join(e6.base, "missing-sdk")
	if _, err := Reconstruct(context.Background(), cfg6); err == nil || !strings.Contains(err.Error(), "prerequisite") {
		t.Fatalf("missing sdk err = %v", err)
	}
}
