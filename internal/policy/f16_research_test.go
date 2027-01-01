package policy

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestF16ResearchArtifactsValidate(t *testing.T) {
	if err := VerifyF16Research(repoRoot()); err != nil {
		t.Fatalf("F16 research artifacts failed: %v", err)
	}
}

func TestF16ManifestValidationRejectsMalformedShapes(t *testing.T) {
	base := []byte(`schema-version: 1
captured: 2027-01-01
scope: "test"
branch: docs/test
base_commit: 250e8bd539e9f01652021445e876353c1684f549
source_kind: local-dragonruby-sdk
sdk_root: dragonruby-pro-linux-amd64/dragonruby-linux-amd64
sdk_gitignored: true
sdk_release_version: "7.25"
sdk_build_date: "Sun Oct 25 14:58:00 CDT 2026"
sdk_git_sha: "3b429fe123106ef067a09ff7823ce346ef2061f7a"
sdk_platform: linux-amd64
sdk_license_tier_observed: pro
sdk_file_hashes:
  docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f
repo_file_hashes:
  docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f
external_sources: []
approved_probes: []
fixture_provenance: []
`)
	if _, err := parseF16SourceManifest(base); err != nil {
		t.Fatalf("base manifest should parse: %v", err)
	}
	cases := []struct {
		name string
		data string
	}{
		{"bad schema", strings.Replace(string(base), "schema-version: 1", "schema-version: 2", 1)},
		{"unknown key", strings.Replace(string(base), "captured: 2027-01-01", "captured: 2027-01-01\nbogus: x", 1)},
		{"duplicate top-level key", strings.Replace(string(base), "captured: 2027-01-01", "captured: 2027-01-01\ncaptured: 2027-01-02", 1)},
		{"unsorted hashes", strings.Replace(string(base), "  docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f\n", "  docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f\n  A.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f\n", 1)},
		{"indented outside section", strings.Replace(string(base), "sdk_file_hashes:\n", "sdk_file_hashes:\n", 1) + "  x: y\n"},
		{"duplicate hash path", strings.Replace(string(base), "  docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f\n", "  docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f\n  docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f\n", 1)},
		{"duplicate list field", strings.Replace(string(base), "external_sources: []\n", "external_sources:\n  - url: \"https://example.com\"\n    url: \"https://example.com/2\"\n    revision: \"r1\"\n    license: \"MIT\"\n    accessed: 2027-01-01\n    provenance: \"test\"\n", 1)},
		{"bad hash", strings.Replace(string(base), "docs/version.txt: d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f", "docs/version.txt: not-a-hash", 1)},
	}
	for _, tc := range cases {
		if tc.name == "bad hash" {
			m, err := parseF16SourceManifest([]byte(tc.data))
			if err != nil {
				continue
			}
			if err := validateF16SourceManifest(repoRoot(), m); err == nil {
				t.Errorf("%s: expected validation rejection", tc.name)
			}
			continue
		}
		if _, err := parseF16SourceManifest([]byte(tc.data)); err == nil {
			t.Errorf("%s: expected parse rejection", tc.name)
		}
	}
}

func syntheticF16GapRows() string {
	var b strings.Builder
	b.WriteString("| ID | Topic | Evidence | Affected | Owner | Blocking | Resolution |\n")
	b.WriteString("|---|---|---|---|---|---|---|\n")
	for i := 1; i <= 39; i++ {
		fmt.Fprintf(&b, "| M3-GAP-%03d | topic %d | open | F18-R1 | F18 | deferred-conservative | conservative |\n", i, i)
	}
	return b.String()
}

func TestF16GapRegisterValidation(t *testing.T) {
	valid := syntheticF16GapRows()
	gaps, err := validateF16GapRegister(valid)
	if err != nil || len(gaps) != 39 {
		t.Fatalf("valid gap register rejected: %v (%d gaps)", err, len(gaps))
	}
	if _, err := validateF16GapRegister(strings.Replace(valid, "| M3-GAP-039 |", "| M3-GAP-038 |", 1)); err == nil {
		t.Fatal("duplicate gap ID should fail")
	}
	if _, err := validateF16GapRegister(valid + "| M3-GAP-040 | x | open | F18 | F18 | deferred-conservative | x |\n"); err == nil {
		t.Fatal("out-of-range gap ID should fail")
	}
	if _, err := validateF16GapRegister(valid + "| M3-GAP-0010 | x | open | F18 | F18 | deferred-conservative | x |\n"); err == nil {
		t.Fatal("four-digit gap ID should fail")
	}
	if _, err := validateF16GapRegister(strings.Replace(valid, "| M3-GAP-039 | topic 39 | open | F18-R1 | F18 | deferred-conservative | conservative |\n", "", 1)); err == nil {
		t.Fatal("missing gap row should fail")
	}
	if _, err := validateF16GapRegister(strings.Replace(valid, "| deferred-conservative | conservative |", "| unknown | conservative |", 1)); err == nil {
		t.Fatal("gap without blocking/deferred classification should fail")
	}
	if f16GapIDRe.MatchString("M3-GAP-0010") {
		t.Fatal("gap regex matched a four-digit suffix")
	}
	if !f16GapIDRe.MatchString("M3-GAP-001") {
		t.Fatal("gap regex failed to match a valid ID")
	}
	if f16LoadFactIDRe.MatchString("M3-LG-0010") {
		t.Fatal("load-fact regex matched a four-digit suffix")
	}
}

func TestF16CleanRelativePathRejectsMalformedPaths(t *testing.T) {
	for _, p := range []string{
		"", "/abs/path", "../escape", "docs//double", "docs/./dot",
		"docs/a b.rb", "docs/a:b.rb", "docs/a\nb.rb", "docs\\backslash.rb",
	} {
		if err := cleanF16RelativePath(p); err == nil {
			t.Errorf("cleanF16RelativePath(%q) should fail", p)
		}
	}
	if err := cleanF16RelativePath("docs/research/m3/source-manifest.yaml"); err != nil {
		t.Fatalf("valid relative path rejected: %v", err)
	}
}

func syntheticF16Repo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("docs/version.txt", "test\n")
	var gapRefs strings.Builder
	for i := 1; i <= 39; i++ {
		fmt.Fprintf(&gapRefs, "M3-GAP-%03d\n", i)
	}
	var lg strings.Builder
	lg.WriteString("# Load graph\n\nM3-GAP-001 M3-GAP-002 M3-GAP-003 M3-GAP-004 M3-GAP-005 M3-GAP-006\n\n")
	lg.WriteString("| ID | Status | Fact | Source |\n|---|---|---|---|\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&lg, "| M3-LG-%03d | confirmed-source | synthetic | `$SDK/docs/version.txt:1` |\n", i)
	}
	write("docs/research/m3/load-graph-facts.md", lg.String())
	write("docs/research/m3/metadata-contract-inventory.md", "# Metadata\n\ninternal/metadata/packs/dragonruby-7.25.json\n\n"+gapRefs.String())
	write("docs/research/m3/provider-facts.md", "# Provider\n\ndocs/research/f01/07-hlsl.md\n\n"+gapRefs.String())
	write("docs/research/m3/formatter-edge-cases.md", "# Formatter\n\ndocs/parser.md\n\n"+gapRefs.String())
	write("docs/research/m3/gap-register.md", "# Gap register\n\n"+syntheticF16GapRows())
	write("docs/research/m3/README.md", "load-graph-facts.md metadata-contract-inventory.md provider-facts.md formatter-edge-cases.md gap-register.md source-manifest.yaml F16-R1 F16-R8 M3-GAP-001 M3-GAP-039\n")
	versionHash := fmt.Sprintf("%x", sha256.Sum256([]byte("test\n")))
	write("docs/research/m3/source-manifest.yaml", fmt.Sprintf(`schema-version: 1
captured: 2027-01-01
scope: "test"
branch: docs/test
base_commit: 250e8bd539e9f01652021445e876353c1684f549
source_kind: local-dragonruby-sdk
sdk_root: dragonruby-pro-linux-amd64/dragonruby-linux-amd64
sdk_gitignored: true
sdk_release_version: "7.25"
sdk_build_date: "Sun Oct 25 14:58:00 CDT 2026"
sdk_git_sha: "3b429fe123106ef067a09ff7823ce346ef2061f7a"
sdk_platform: linux-amd64
sdk_license_tier_observed: pro
sdk_file_hashes:
  docs/version.txt: %s
repo_file_hashes:
  docs/version.txt: %s
external_sources: []
approved_probes: []
fixture_provenance:
  - path: docs/research/m3/formatter-edge-cases.md
    license: MIT
    provenance: "synthetic test"
`, versionHash, versionHash))
	write("docs/requirements/milestone-3-traceability.md", "F16-R1 F16-R2 F16-R3 F16-R4 F16-R5 F16-R6 F16-R7 F16-R8 M3-D22 M3-GAP-001 M3-GAP-039\n")
	write("docs/requirements/f18-synthetic.md", "M3-GAP-001\n")
	return root
}

func TestF16VerifyRejectsResearchViolations(t *testing.T) {
	root := syntheticF16Repo(t)
	if err := VerifyF16Research(root); err != nil {
		t.Fatalf("synthetic F16 repo should validate: %v", err)
	}
	edit := func(t *testing.T, root, rel, old, new string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		b, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		if old == "" {
			b = append(b, []byte(new)...)
		} else {
			b = []byte(strings.Replace(string(b), old, new, 1))
		}
		if err := os.WriteFile(full, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name   string
		mutate func(t *testing.T, root string)
	}{
		{"missing required artifact", func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "docs", "research", "m3", "README.md")); err != nil {
				t.Fatal(err)
			}
		}},
		{"unsupported research file type", func(t *testing.T, root string) {
			if err := os.WriteFile(filepath.Join(root, "docs", "research", "m3", "fixture.rb"), []byte("puts :synthetic\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"unhashed SDK citation", func(t *testing.T, root string) {
			edit(t, root, "docs/research/m3/provider-facts.md", "", "\nSee `$SDK/docs/not-hashed.rb:1`.\n")
		}},
		{"unknown gap reference", func(t *testing.T, root string) {
			edit(t, root, "docs/requirements/f18-synthetic.md", "", "\nM3-GAP-999\n")
		}},
		{"missing traceability requirement", func(t *testing.T, root string) {
			edit(t, root, "docs/requirements/milestone-3-traceability.md", "F16-R8", "F16-RX")
		}},
		{"fixture provenance path missing", func(t *testing.T, root string) {
			edit(t, root, "docs/research/m3/source-manifest.yaml", "path: docs/research/m3/formatter-edge-cases.md", "path: docs/research/m3/missing.md")
		}},
		{"fixture provenance proprietary license", func(t *testing.T, root string) {
			edit(t, root, "docs/research/m3/source-manifest.yaml", "license: MIT", "license: Proprietary")
		}},
		{"fixture provenance outside allowed locations", func(t *testing.T, root string) {
			edit(t, root, "docs/research/m3/source-manifest.yaml", "path: docs/research/m3/formatter-edge-cases.md", "path: docs/version.txt")
		}},
		{"repository hash mismatch", func(t *testing.T, root string) {
			edit(t, root, "docs/version.txt", "test\n", "tampered\n")
		}},
		{"malformed manifest path", func(t *testing.T, root string) {
			edit(t, root, "docs/research/m3/source-manifest.yaml", "docs/version.txt: ", "docs/bad path.txt: ")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := syntheticF16Repo(t)
			tc.mutate(t, root)
			if err := VerifyF16Research(root); err == nil {
				t.Fatalf("%s: expected validation failure", tc.name)
			}
		})
	}
}

func TestF16ResearchRejectsUnhashedSDKCitationLookup(t *testing.T) {
	manifest := map[string]string{"docs/version.txt": "d9d26f1e432945d33e0fc2d9fe6f4e14661555869c5a4c3ffb9a0b32e172896f"}
	refs := f16SDKCitationRe.FindAllStringSubmatch("See `$SDK/docs/oss/dragon/runtime/require.rb:1-2`.", -1)
	if len(refs) != 1 {
		t.Fatalf("citation regex failed: %#v", refs)
	}
	if _, ok := manifest[strings.TrimRight(refs[0][1], ".,;:")]; ok {
		t.Fatal("unhashed SDK citation incorrectly found")
	}
}
