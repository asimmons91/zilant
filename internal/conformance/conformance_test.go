package conformance

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "..", "..")
}

func TestCommittedCorpusConformance(t *testing.T) {
	loaded, err := Load(repoRoot(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	res := Verify(loaded)
	if len(res.Failures) > 0 {
		t.Fatalf("conformance failures (%d):\n%s", len(res.Failures), strings.Join(res.Failures, "\n"))
	}
	if res.Checked != len(loaded.Corpus.Fixtures) || res.Accepted == 0 || res.Rejected == 0 || res.Fallback < 2 {
		t.Fatalf("unexpected coverage summary: %+v", res)
	}
	if res.Checked < 30 {
		t.Fatalf("expected at least 30 corpus fixtures, got %d", res.Checked)
	}
}

func TestCoverageMapsEveryDeltaAndIsDeterministic(t *testing.T) {
	loaded, err := Load(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	rep := BuildCoverage(loaded)
	for _, d := range rep.Deltas {
		if len(d.Fixtures) == 0 {
			t.Errorf("delta %s has no fixture coverage", d.ID)
		}
	}
	if len(rep.Deltas) != len(loaded.Deltas.Deltas) {
		t.Fatalf("coverage delta count = %d want %d", len(rep.Deltas), len(loaded.Deltas.Deltas))
	}
	a, err := MarshalCoverage(rep)
	if err != nil {
		t.Fatal(err)
	}
	rep2 := BuildCoverage(loaded)
	b, _ := MarshalCoverage(rep2)
	if !bytes.Equal(a, b) || !bytes.HasSuffix(a, []byte("\n")) || bytes.Contains(a, []byte("\r")) {
		t.Fatal("coverage report is not deterministic LF JSON")
	}
	if len(rep.Unresolved) != 0 {
		t.Fatalf("unexpected unresolved facts: %v", rep.Unresolved)
	}
}

func copyRepoSubset(t *testing.T) string {
	t.Helper()
	src := repoRoot(t)
	dst := t.TempDir()
	for _, rel := range []string{
		"testdata/fixtures/f08",
		"docs/research/f08",
	} {
		if err := copyTree(filepath.Join(src, filepath.FromSlash(rel)), filepath.Join(dst, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func TestTamperedCorpusAndManifestRejected(t *testing.T) {
	root := copyRepoSubset(t)
	corpusPath := filepath.Join(root, "testdata", "fixtures", "f08", "corpus.json")
	raw, _ := os.ReadFile(corpusPath)
	var c Corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	// Wrong expectation outcome/range.
	c.Fixtures[0].Expected.Diagnostics = append(c.Fixtures[0].Expected.Diagnostics, ExpectedDiagnostic{
		Code: "syntax/unexpected-token", Severity: "error", StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 1,
	})
	if err := metadataWrite(corpusPath, c); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "F08-CORE-001") {
		t.Fatalf("tampered expectation not rejected: %v", err)
	}

	// Tamper delta manifest: record coverage drop by removing fixture delta mapping.
	root = copyRepoSubset(t)
	corpusPath = filepath.Join(root, "testdata", "fixtures", "f08", "corpus.json")
	raw, _ = os.ReadFile(corpusPath)
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	for i := range c.Fixtures {
		var kept []string
		for _, d := range c.Fixtures[i].DeltaIDs {
			if d != "LANG-DELTA-003" {
				kept = append(kept, d)
			}
		}
		c.Fixtures[i].DeltaIDs = kept
	}
	if err := metadataWrite(corpusPath, c); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "not covered") {
		t.Fatalf("uncovered delta not rejected: %v", err)
	}

	// Tamper delta manifest patch hash.
	root = copyRepoSubset(t)
	deltaPath := filepath.Join(root, "docs", "research", "f08", "delta-manifest.json")
	draw, _ := os.ReadFile(deltaPath)
	var dm DeltaManifest
	if err := json.Unmarshal(draw, &dm); err != nil {
		t.Fatal(err)
	}
	dm.PatchSeries[0].SHA256 = strings.Repeat("0", 64)
	db, _ := json.MarshalIndent(dm, "", "  ")
	db = append(db, '\n')
	if err := os.WriteFile(deltaPath, db, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "patch") {
		t.Fatalf("tampered patch hash not rejected: %v", err)
	}

	// Unknown delta id in fixture.
	root = copyRepoSubset(t)
	corpusPath = filepath.Join(root, "testdata", "fixtures", "f08", "corpus.json")
	raw, _ = os.ReadFile(corpusPath)
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	c.Fixtures[0].DeltaIDs = []string{"LANG-DELTA-999"}
	if err := metadataWrite(corpusPath, c); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "unknown delta") {
		t.Fatalf("unknown delta id not rejected: %v", err)
	}
}

func metadataWrite(path string, c Corpus) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func TestFixtureArtifactsCoverRequiresCommentsAndDeltas(t *testing.T) {
	loaded, err := Load(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Deltas.Deltas) < 12 || len(loaded.Deltas.DivergentSyntax) != 2 {
		t.Fatalf("unexpected delta inventory: %d deltas, %d divergent", len(loaded.Deltas.Deltas), len(loaded.Deltas.DivergentSyntax))
	}
	if loaded.Deltas.PrismCrossCheck.Vendored {
		t.Fatal("Prism must not be vendored")
	}
	for _, fx := range loaded.Corpus.Fixtures {
		if fx.Source == "verified-permissive" {
			if fx.Copyright == "" || fx.Attribution == "" || fx.Revision != loaded.Deltas.Upstream.Commit {
				t.Fatalf("verified-permissive fixture %s lacks full provenance", fx.ID)
			}
		}
	}
}
