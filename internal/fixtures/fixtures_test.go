package fixtures

import (
	"os"
	"path/filepath"
	"testing"
)

func repoRoot() string { return filepath.Join("..", "..") }

func TestValidateAllCommittedFixtures(t *testing.T) {
	if err := ValidateAll(repoRoot()); err != nil {
		t.Fatalf("committed fixtures invalid: %v", err)
	}
}

func TestManifestRejectsMissingFieldsBadLicenseAndOrphans(t *testing.T) {
	dir := t.TempDir()
	must := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	validItem := `  - path: a.rb
    kind: ruby
    source: original
    revision: null
    license: MIT
    origin: synthetic
    purpose: test
`
	must("a.rb", "puts 1\n")
	must("manifest.yaml", "schema-version: 1\nfixtures:\n"+validItem)
	if _, err := ValidateManifest(dir, filepath.Join(dir, "manifest.yaml")); err != nil {
		t.Fatalf("valid manifest failed: %v", err)
	}
	cases := []struct {
		name     string
		manifest string
	}{
		{"missing purpose", "schema-version: 1\nfixtures:\n  - path: a.rb\n    kind: ruby\n    source: original\n    revision: null\n    license: MIT\n    origin: x\n"},
		{"bad license", "schema-version: 1\nfixtures:\n  - path: a.rb\n    kind: ruby\n    source: original\n    revision: null\n    license: GPL-3.0\n    origin: x\n    purpose: y\n"},
		{"upstream no revision", "schema-version: 1\nfixtures:\n  - path: a.rb\n    kind: ruby\n    source: verified-permissive\n    revision: null\n    license: MIT\n    origin: x\n    purpose: y\n"},
		{"unknown source", "schema-version: 1\nfixtures:\n  - path: a.rb\n    kind: ruby\n    source: scraped\n    revision: null\n    license: MIT\n    origin: x\n    purpose: y\n"},
		{"path escape", "schema-version: 1\nfixtures:\n  - path: ../a.rb\n    kind: ruby\n    source: original\n    revision: null\n    license: MIT\n    origin: x\n    purpose: y\n"},
		{"forbidden sdk path", "schema-version: 1\nfixtures:\n  - path: dragonruby-pro-linux-amd64/x\n    kind: sdk\n    source: original\n    revision: null\n    license: MIT\n    origin: x\n    purpose: y\n"},
		{"missing file", "schema-version: 1\nfixtures:\n  - path: missing.rb\n    kind: ruby\n    source: original\n    revision: null\n    license: MIT\n    origin: x\n    purpose: y\n"},
		{"bad schema version", "schema-version: 2\nfixtures: []\n"},
		{"orphan file", "schema-version: 1\nfixtures: []\n"},
	}
	for _, tc := range cases {
		d := t.TempDir()
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "a.rb"), []byte("puts 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "manifest.yaml"), []byte(tc.manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ValidateManifest(d, filepath.Join(d, "manifest.yaml")); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
	// verified permissive with revision can pass.
	d := t.TempDir()
	mustValid := `schema-version: 1
fixtures:
  - path: a.rb
    kind: ruby
    source: verified-permissive
    revision: abc123
    license: MIT
    origin: "upstream attribution"
    purpose: test
`
	if err := os.WriteFile(filepath.Join(d, "a.rb"), []byte("puts 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "manifest.yaml"), []byte(mustValid), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateManifest(d, filepath.Join(d, "manifest.yaml")); err != nil {
		t.Fatalf("verified-permissive with revision failed: %v", err)
	}
}
