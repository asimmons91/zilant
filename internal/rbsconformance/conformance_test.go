package rbsconformance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommittedCorpusLoadsAndPasses(t *testing.T) {
	loaded, res, err := LoadAndVerify(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failures) > 0 {
		t.Fatalf("F13 conformance failures:\n%s", strings.Join(res.Failures, "\n"))
	}
	if res.Checks == 0 || len(loaded.Corpus.RequiredFeatures) == 0 {
		t.Fatal("no conformance checks/features")
	}
	cov := BuildCoverage(loaded)
	if !cov.AllFeaturesCovered || cov.FixtureCount != len(loaded.Corpus.Fixtures) {
		t.Fatalf("coverage = %+v", cov)
	}
	data, err := MarshalCoverage(cov)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(filepath.Join("..", "..", "docs", "research", "f13", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(committed) != string(data) {
		t.Fatal("committed F13 coverage report is out of date")
	}
}

func TestLoadRejectsUncoveredFeatureAndBadFixture(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "testdata", "fixtures", "f13")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.rbs", "class A\nend\n")
	write("manifest.yaml", "schema-version: 1\nfixtures:\n  - path: corpus.json\n    kind: corpus-manifest\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n  - path: a.rbs\n    kind: rbs\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n")
	write("corpus.json", `{"schemaVersion":1,"profileId":"rbs-4.4.1","inlineDialect":"zilant-inline-rbs-v1","requiredFeatures":["feature-a","feature-b"],"fixtures":[{"id":"F13-A","path":"a.rbs","kind":"rbs","features":["feature-a"],"expected":{"outcome":"accepted","fullyParsed":true,"diagnostics":[]}}]}`)
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "uncovered required features") {
		t.Fatalf("uncovered feature error = %v", err)
	}
	// Unknown field must fail strict decode.
	bad := strings.Replace(`{"schemaVersion":1,"profileId":"rbs-4.4.1","inlineDialect":"zilant-inline-rbs-v1","requiredFeatures":["feature-a"],"fixtures":[]}`, `"fixtures":[]`, `"fixtures":[],"bogus":1`, 1)
	write("corpus.json", bad)
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("strict decode error = %v", err)
	}
}

func TestVerifyDetectsTamperedFixtureExpectation(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "testdata", "fixtures", "f13")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.rbs", "type broken =\n")
	write("manifest.yaml", "schema-version: 1\nfixtures:\n  - path: corpus.json\n    kind: corpus-manifest\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n  - path: a.rbs\n    kind: rbs\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n")
	write("corpus.json", `{"schemaVersion":1,"profileId":"rbs-4.4.1","inlineDialect":"zilant-inline-rbs-v1","requiredFeatures":["f"],"fixtures":[{"id":"F13-A","path":"a.rbs","kind":"rbs","features":["f"],"expected":{"outcome":"rejected","fullyParsed":false,"diagnostics":[{"code":"rbs/unexpected-token","provider":"rbs","severity":"error","startLine":1,"startColumn":1,"endLine":1,"endColumn":1,"startOffset":0,"endOffset":0}]}}]}`)
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	res := Verify(loaded)
	if len(res.Failures) == 0 {
		t.Fatal("wrong expected diagnostic should fail verify")
	}
}

func TestVerifyRejectsEmptiedInlineFixture(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "testdata", "fixtures", "f13")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("empty.rb", "\n")
	write("manifest.yaml", "schema-version: 1\nfixtures:\n  - path: corpus.json\n    kind: corpus-manifest\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n  - path: empty.rb\n    kind: ruby\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n")
	write("corpus.json", `{"schemaVersion":1,"profileId":"rbs-4.4.1","inlineDialect":"zilant-inline-rbs-v1","requiredFeatures":["f"],"fixtures":[{"id":"F13-INLINE-TAMPER","path":"empty.rb","kind":"ruby-inline","features":["f"],"expected":{"outcome":"accepted","fullyParsed":true,"enabled":true,"declarations":["ExpectedClass"]}}]}`)
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if res := Verify(loaded); len(res.Failures) == 0 {
		t.Fatal("empty fixture missing expected declaration should fail verification")
	}
	// Manifest/corpus kind mismatch must fail loading.
	write("manifest.yaml", "schema-version: 1\nfixtures:\n  - path: corpus.json\n    kind: corpus-manifest\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n  - path: empty.rb\n    kind: rbs\n    source: original\n    revision: null\n    license: MIT\n    origin: test\n    purpose: test\n")
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "manifest kind") {
		t.Fatalf("manifest kind mismatch error = %v", err)
	}
}
