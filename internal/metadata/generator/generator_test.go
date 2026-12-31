package generator

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot() string {
	return filepath.Join("..", "..", "..")
}

func miniSDK() string {
	return filepath.Join(repoRoot(), "testdata", "fixtures", "f05", "mini-sdk")
}

func overlayDir() string {
	return filepath.Join(repoRoot(), "internal", "metadata", "overlays")
}

func TestGenerateDeterministicAndExtractsSyntheticFacts(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "packs")
	cov := filepath.Join(t.TempDir(), "coverage.json")
	opts := Options{SDKPath: miniSDK(), OverlayDir: syntheticOverlayDir(t), OutDir: outDir, CoverageOut: cov}
	res, err := Generate(opts)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !res.Changed {
		t.Fatal("expected first generation to write pack")
	}
	first, err := os.ReadFile(res.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(first, []byte("\n")) || !bytes.Contains(first, []byte(`"profileId": "dragonruby-7.25"`)) {
		t.Fatal("unexpected generated pack bytes")
	}
	foundPing := false
	for _, e := range res.Pack.API.Entities {
		if e.ID == "GTK::Synthetic#ping" {
			foundPing = true
			if e.Confidence != "oss-verified" || e.Reviewer == "" {
				t.Fatalf("extracted entity missing metadata: %+v", e)
			}
		}
	}
	if !foundPing {
		t.Fatal("synthetic OSS entity GTK::Synthetic#ping not extracted")
	}
	foundKind := false
	for _, e := range res.Pack.API.Entities {
		if e.ID == "GTK::Synthetic.kind" {
			foundKind = true
		}
	}
	if !foundKind {
		t.Fatal("synthetic class method GTK::Synthetic.kind not extracted")
	}
	foundMapping := false
	for _, m := range res.Pack.API.Mappings {
		if len(m.Targets) == 1 && m.Targets[0] == "GTK::Synthetic#ping" && m.Status == "concept" {
			foundMapping = true
		}
	}
	if !foundMapping {
		t.Fatal("advisory docs candidate mapping not extracted")
	}
	if res.Pack.Build.GitSHA != "0123456789abcdef0123456789abcdef01234567" || res.Pack.Build.BuildDate != "2026-12-30" {
		t.Fatalf("build provenance = %+v", res.Pack.Build)
	}
	if res.Pack.Build.SourceHashes["docs/version.txt"] == "" {
		t.Fatal("source hashes missing")
	}

	// Second run must be byte-identical and not rewrite.
	info1, _ := os.Stat(res.OutputPath)
	res2, err := Generate(opts)
	if err != nil {
		t.Fatalf("second Generate: %v", err)
	}
	if res2.Changed {
		t.Fatal("second deterministic generation should not rewrite pack")
	}
	second, _ := os.ReadFile(res2.OutputPath)
	if !bytes.Equal(first, second) {
		t.Fatal("repeat generation not byte-identical")
	}
	info2, _ := os.Stat(res2.OutputPath)
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatal("unchanged pack mtime churn")
	}
	// Check mode succeeds.
	if _, err := Generate(Options{SDKPath: miniSDK(), OverlayDir: opts.OverlayDir, OutDir: outDir, CoverageOut: cov, Check: true}); err != nil {
		t.Fatalf("check mode failed: %v", err)
	}
	// Corruption triggers check failure.
	if err := os.WriteFile(res.OutputPath, append([]byte("corrupt\n"), first...), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(Options{SDKPath: miniSDK(), OverlayDir: opts.OverlayDir, OutDir: outDir, CoverageOut: cov, Check: true}); err == nil {
		t.Fatal("check mode should fail on corrupt pack")
	}
}

func TestGenerateFailsOnVersionMismatchAndMissingInputs(t *testing.T) {
	sdk := t.TempDir()
	mustWrite(t, filepath.Join(sdk, "docs", "version.txt"), "7.25\n")
	mustWrite(t, filepath.Join(sdk, "CHANGELOG-CURR.txt"), "* 7.24\n")
	out := filepath.Join(t.TempDir(), "packs")
	_, err := Generate(Options{SDKPath: sdk, OverlayDir: overlayDir(), OutDir: out})
	if err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected mismatch error, got %v", err)
	}
	_, err = Generate(Options{SDKPath: t.TempDir(), OverlayDir: overlayDir(), OutDir: out})
	if err == nil || !strings.Contains(err.Error(), "docs/version.txt") {
		t.Fatalf("expected missing version error, got %v", err)
	}
}

func TestGenerateRejectsOverlayConflictsAndSDKOutputPath(t *testing.T) {
	ov := t.TempDir()
	mustWrite(t, filepath.Join(ov, "a.json"), `{"layer":"a","reviewer":"r","source":"s","tiers":[{"id":"feature.x","kind":"feature","availability":{"standard":"denied","indie":"allowed","pro":"allowed"},"provenance":"test"}],"tierSignals":[]}`)
	mustWrite(t, filepath.Join(ov, "b.json"), `{"layer":"b","reviewer":"r","source":"s","tiers":[{"id":"feature.x","kind":"feature","availability":{"standard":"denied","indie":"allowed","pro":"allowed"},"provenance":"test"}]}`)
	_, err := Generate(Options{SDKPath: miniSDK(), OverlayDir: ov, OutDir: filepath.Join(t.TempDir(), "packs")})
	if err == nil || !strings.Contains(err.Error(), "duplicate tier") {
		t.Fatalf("expected duplicate overlay conflict, got %v", err)
	}
	// Overlay with unknown field must be rejected by strict decoder.
	ov2 := t.TempDir()
	mustWrite(t, filepath.Join(ov2, "a.json"), `{"layer":"a","reviewer":"r","source":"s","unexpected":true}`)
	_, err = Generate(Options{SDKPath: miniSDK(), OverlayDir: ov2, OutDir: filepath.Join(t.TempDir(), "packs")})
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected strict overlay error, got %v", err)
	}
	// Refuse writing inside the SDK path.
	sdkCopy := t.TempDir()
	for _, name := range []string{"docs/version.txt", "CHANGELOG-CURR.txt"} {
		b, err := os.ReadFile(filepath.Join(miniSDK(), filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		mustWriteBytes(t, filepath.Join(sdkCopy, filepath.FromSlash(name)), b)
	}
	if _, err := Generate(Options{SDKPath: sdkCopy, OverlayDir: syntheticOverlayDir(t), OutDir: filepath.Join(sdkCopy, "packs")}); err == nil || !strings.Contains(err.Error(), "inside SDK path") {
		t.Fatalf("expected refusal to write inside SDK, got %v", err)
	}
}

func TestGenerateRefusesMissingProvenance(t *testing.T) {
	ov := t.TempDir()
	mustWrite(t, filepath.Join(ov, "a.json"), `{"layer":"a","reviewer":"r","source":"s","tiers":[{"id":"feature.x","kind":"feature","availability":{"standard":"denied","indie":"allowed","pro":"allowed"}}],"tierSignals":[]}`)
	_, err := Generate(Options{SDKPath: miniSDK(), OverlayDir: ov, OutDir: filepath.Join(t.TempDir(), "packs")})
	if err == nil || !strings.Contains(err.Error(), "missing provenance") {
		t.Fatalf("expected missing provenance error, got %v", err)
	}
}

func TestGeneratedOutputDoesNotContainFixtureProse(t *testing.T) {
	out := filepath.Join(t.TempDir(), "packs")
	res, err := Generate(Options{SDKPath: miniSDK(), OverlayDir: syntheticOverlayDir(t), OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(res.OutputPath)
	if bytes.Contains(b, []byte("synthetic test fixture")) {
		t.Fatal("generated pack copied docs prose")
	}
	if bytes.Contains(b, []byte("puts ")) {
		t.Fatal("generated pack copied code sample")
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	mustWriteBytes(t, path, []byte(content))
}

func mustWriteBytes(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0644); err != nil {
		t.Fatal(err)
	}
}
