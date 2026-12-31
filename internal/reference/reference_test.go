package reference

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

	"github.com/asimmons91/zilant/internal/conformance"
)

type fakeRunner struct {
	calls                [][]string
	buildDir             string
	failApply            bool
	failBuild            bool
	acceptRejectMismatch bool
}

func (f *fakeRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, []byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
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
		bin := filepath.Join(dir, "build", "host", "bin", "mruby")
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(bin, []byte("fake-mruby"), 0o755); err != nil {
			return nil, nil, err
		}
		return nil, nil, nil
	default:
		if name != "" && strings.Contains(name, "mruby") && len(args) >= 2 && args[0] == "-c" {
			b, _ := os.ReadFile(args[1])
			if !f.acceptRejectMismatch && strings.Contains(string(b), "INVALID") {
				return nil, []byte("syntax error"), fmt.Errorf("exit 1")
			}
			return nil, nil, nil
		}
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

type fixtureEnv struct {
	repoRoot string
	sdkPath  string
	workdir  string
	loaded   *conformance.Loaded
	archive  []byte
	runner   *fakeRunner
}

func newFixtureEnv(t *testing.T) *fixtureEnv {
	t.Helper()
	base := t.TempDir()
	repoRoot := filepath.Join(base, "repo")
	sdkPath := filepath.Join(base, "sdk")
	workdir := filepath.Join(base, "external-work")
	upstreamFiles := map[string]string{"README.md": "upstream mruby fixture\n", "mrbgems/x.c": "int x;\n"}
	archive := makeTarGz(t, "mruby-commit", upstreamFiles)
	// Compute tree hash for the extracted layout.
	upTmp := filepath.Join(base, "treehash")
	_ = os.MkdirAll(upTmp, 0o755)
	for n, c := range upstreamFiles {
		p := filepath.Join(upTmp, filepath.FromSlash(n))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(c), 0o644)
	}
	treeHash, err := TreeSHA256(upTmp)
	if err != nil {
		t.Fatal(err)
	}
	patch := []byte("diff --git a/README.md b/README.md\n--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-old\n+new\n")
	patchDir := filepath.Join(sdkPath, "docs", "oss", "mruby")
	if err := os.MkdirAll(patchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(patchDir, "dragonruby-mruby-1.patch"), patch, 0o644); err != nil {
		t.Fatal(err)
	}
	fixtureRoot := filepath.Join(repoRoot, "testdata", "fixtures", "f08")
	if err := os.MkdirAll(filepath.Join(fixtureRoot, "syntax"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(fixtureRoot, "syntax", "good.rb"), []byte("puts 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(fixtureRoot, "syntax", "bad.rb"), []byte("INVALID\n"), 0o644)
	dm := conformance.DeltaManifest{
		SchemaVersion: 1, ProfileID: "dragonruby-test", ReleaseVersion: "1.0",
		Upstream: conformance.UpstreamInfo{
			Repository: "https://example.invalid/mruby", Tag: "3.0.0", Commit: "0123456789abcdef0123456789abcdef01234567",
			ArchiveURL: "https://example.invalid/archive.tar.gz", ArchiveSHA256: shaHex(archive),
			SourceTreeSHA256: treeHash, SourceTreeHashMethod: "test", License: "MIT", Copyright: "Copyright test",
		},
		PatchSeries:           []conformance.PatchInfo{{Order: 1, Name: "dragonruby-mruby-1.patch", SHA256: shaHex(patch)}},
		PatchApplicationNotes: []string{"synthetic test patch"},
		Deltas:                []conformance.DeltaFact{{ID: "LANG-DELTA-001", Summary: "s", Classification: "accepted", PatchRefs: []string{"dragonruby-mruby-1.patch"}, Citations: []string{"c"}, Provenance: []string{"p"}, Example: conformance.DeltaExample{Description: "d", Syntax: "x = 1"}, Status: "verified-profile-fact"}},
		Reviewer:              "test",
	}
	corpus := conformance.Corpus{
		SchemaVersion: 1, ProfileID: "dragonruby-test", ReleaseVersion: "1.0",
		Fixtures: []conformance.FixtureSpec{
			{ID: "T-1", Path: "syntax/good.rb", DeltaIDs: []string{"LANG-DELTA-001"}, Features: []string{"core"}, Tags: []string{"reference-accept"}},
			{ID: "T-2", Path: "syntax/bad.rb", DeltaIDs: []string{"LANG-DELTA-001"}, Features: []string{"core"}, Tags: []string{"reference-reject"}},
		},
	}
	loaded := &conformance.Loaded{Root: repoRoot, FixtureRoot: fixtureRoot, Corpus: corpus, Deltas: dm, DeltaByID: map[string]conformance.DeltaFact{"LANG-DELTA-001": dm.Deltas[0]}}
	return &fixtureEnv{repoRoot: repoRoot, sdkPath: sdkPath, workdir: workdir, loaded: loaded, archive: archive, runner: &fakeRunner{}}
}

func (e *fixtureEnv) cfg() Config {
	return Config{
		SDKPath: e.sdkPath, Workdir: e.workdir, RepoRoot: e.repoRoot,
		Runner: e.runner, Fetcher: func(string) ([]byte, error) { return e.archive, nil },
		Loaded: e.loaded, KeepWorkdir: true, Write: true,
	}
}

func TestReferenceWorkflowWriteThenCheckAndCleanup(t *testing.T) {
	e := newFixtureEnv(t)
	res, err := Run(context.Background(), e.cfg())
	if err != nil {
		t.Fatalf("write run: %v", err)
	}
	if len(res.PatchesVerified) != 1 || len(res.PatchesApplied) != 1 || len(res.Outcomes) != 2 || len(res.Mismatches) != 0 || !res.Written {
		t.Fatalf("result = %+v", res)
	}
	covPath := filepath.Join(e.repoRoot, "docs", "research", "f08", "coverage.json")
	if _, err := os.Stat(covPath); err != nil {
		t.Fatalf("write mode did not write coverage: %v", err)
	}
	// check mode succeeds and does not rewrite.
	cfg := e.cfg()
	cfg.Write = false
	res2, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("check run: %v", err)
	}
	if res2.Written {
		t.Fatal("check mode reported wrote")
	}
	// drift detected in check mode.
	if err := os.WriteFile(covPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("drift check error = %v", err)
	}
	// cleanup removes external workdir, refuses unsafe paths.
	if err := Cleanup(e.workdir, e.repoRoot, e.sdkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.workdir); !os.IsNotExist(err) {
		t.Fatalf("workdir not removed: %v", err)
	}
	if _, err := SafeWorkdir(filepath.Join(e.repoRoot, "tmp-ref"), e.repoRoot, e.sdkPath); err == nil {
		t.Fatal("workdir inside repo should be rejected")
	}
	if _, err := SafeWorkdir(filepath.Join(e.sdkPath, "ref"), e.repoRoot, e.sdkPath); err == nil {
		t.Fatal("workdir inside SDK should be rejected")
	}
}

func TestReferenceFailuresAndMismatches(t *testing.T) {
	// Wrong SDK patch hash.
	e := newFixtureEnv(t)
	_ = os.WriteFile(filepath.Join(e.sdkPath, "docs", "oss", "mruby", "dragonruby-mruby-1.patch"), []byte("tampered"), 0o644)
	if _, err := Run(context.Background(), e.cfg()); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("patch hash error = %v", err)
	}
	// Patch order mismatch.
	e = newFixtureEnv(t)
	e.loaded.Deltas.PatchSeries[0].Order = 2
	if _, err := Run(context.Background(), e.cfg()); err == nil || !strings.Contains(err.Error(), "order") {
		t.Fatalf("patch order error = %v", err)
	}
	// Missing SDK path prerequisite.
	e = newFixtureEnv(t)
	e.cfg()
	cfg := e.cfg()
	cfg.SDKPath = filepath.Join(t.TempDir(), "missing")
	if _, err := Run(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "prerequisite") {
		t.Fatalf("missing SDK error = %v", err)
	}
	// Missing --workdir inside SDK/repo rejected.
	e = newFixtureEnv(t)
	cfg = e.cfg()
	cfg.Workdir = filepath.Join(e.repoRoot, "ref")
	if _, err := Run(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "outside the repository") {
		t.Fatalf("unsafe workdir error = %v", err)
	}
	// Fetch checksum mismatch.
	e = newFixtureEnv(t)
	cfg = e.cfg()
	cfg.Fetcher = func(string) ([]byte, error) { return []byte("wrong archive"), nil }
	if _, err := Run(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "archive SHA-256 mismatch") {
		t.Fatalf("archive checksum error = %v", err)
	}
	// Fetch prerequisite error.
	e = newFixtureEnv(t)
	cfg = e.cfg()
	cfg.Fetcher = func(string) ([]byte, error) { return nil, fmt.Errorf("network unavailable") }
	if _, err := Run(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "prerequisite") {
		t.Fatalf("fetch prerequisite error = %v", err)
	}
	// Build failure actionable prerequisites.
	e = newFixtureEnv(t)
	e.runner.failBuild = true
	if _, err := Run(context.Background(), e.cfg()); err == nil || !strings.Contains(err.Error(), "Ruby + rake") {
		t.Fatalf("build failure error = %v", err)
	}
	// Apply failure.
	e = newFixtureEnv(t)
	e.runner.failApply = true
	if _, err := Run(context.Background(), e.cfg()); err == nil || !strings.Contains(err.Error(), "git apply") {
		t.Fatalf("apply failure error = %v", err)
	}
	// Reference parser reject mismatch reported and --write does not emit coverage on mismatch.
	e = newFixtureEnv(t)
	e.runner.acceptRejectMismatch = true
	res, err := Run(context.Background(), e.cfg())
	if err == nil || !strings.Contains(err.Error(), "mismatches") || len(res.Mismatches) != 1 {
		t.Fatalf("mismatch reporting = %v / %+v", err, res)
	}
	if _, statErr := os.Stat(filepath.Join(e.repoRoot, "docs", "research", "f08", "coverage.json")); !os.IsNotExist(statErr) {
		t.Fatal("mismatch run wrote coverage artifact")
	}
	// Cached reference workspace rejects changed patch manifest.
	e = newFixtureEnv(t)
	if _, err := Run(context.Background(), e.cfg()); err != nil {
		t.Fatalf("seed cached workspace: %v", err)
	}
	e.loaded.Deltas.PatchSeries[0].SHA256 = strings.Repeat("a", 64)
	if _, err := Run(context.Background(), e.cfg()); err == nil {
		t.Fatal("drifted cached workspace should fail")
	}
	// No auto-commit/push commands issued.
	for _, c := range e.runner.calls {
		if len(c) > 0 && (c[0] == "git" && len(c) > 1 && (c[1] == "commit" || c[1] == "push")) {
			t.Fatalf("unexpected git mutation command: %v", c)
		}
	}
}

func TestPatchNormalizationAndTarSafety(t *testing.T) {
	raw := []byte("diff --git a/mruby/mrbgems/x.c b/mruby/mrbgems/x.c\n--- a/mruby/mrbgems/x.c\n+++ b/mruby/mrbgems/x.c\n@@ -1 +1 @@\n-a\n+b")
	norm := NormalizePatch("dragonruby-mruby-6.patch", raw)
	if !bytes.Contains(norm, []byte("diff --git a/mrbgems/x.c b/mrbgems/x.c")) || !bytes.Contains(norm, []byte("--- a/mrbgems/x.c")) || !bytes.HasSuffix(norm, []byte("\n")) {
		t.Fatalf("normalized patch = %q", norm)
	}
	// Patch 1 root paths are unchanged.
	if got := NormalizePatch("dragonruby-mruby-1.patch", raw); !bytes.Contains(got, []byte("a/mruby/")) {
		t.Fatalf("patch1 unexpectedly normalized: %q", got)
	}
	// Path traversal tar rejected.
	bad := makeTarGz(t, "top", map[string]string{"../escape.txt": "bad"})
	if err := ExtractTarGz(bad, t.TempDir()); err == nil {
		t.Fatal("path traversal tar accepted")
	}
}

func TestReferenceSkipsIdenticalDuplicatePatchHunks(t *testing.T) {
	e := newFixtureEnv(t)
	// Add a second patch whose diff hunks are identical to patch 1 but whose
	// commit metadata header differs (mirrors local SDK patch 6/7 snapshot).
	origPath := filepath.Join(e.sdkPath, "docs", "oss", "mruby", "dragonruby-mruby-1.patch")
	orig, _ := os.ReadFile(origPath)
	dup := append([]byte("commit 1111111111111111111111111111111111111111\nAuthor: Test\n\n"), patchBody(orig)...)
	dupPath := filepath.Join(e.sdkPath, "docs", "oss", "mruby", "dragonruby-mruby-2.patch")
	if err := os.WriteFile(dupPath, dup, 0o644); err != nil {
		t.Fatal(err)
	}
	e.loaded.Deltas.PatchSeries = append(e.loaded.Deltas.PatchSeries, conformance.PatchInfo{Order: 2, Name: "dragonruby-mruby-2.patch", SHA256: shaHex(dup)})
	res, err := Run(context.Background(), e.cfg())
	if err != nil {
		t.Fatalf("duplicate patch run: %v", err)
	}
	if len(res.PatchesVerified) != 2 || len(res.PatchesApplied) != 1 || len(res.PatchesSkipped) != 1 {
		t.Fatalf("duplicate patch result = %+v", res)
	}
}
