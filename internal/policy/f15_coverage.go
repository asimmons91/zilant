package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type f15CorpusCoverageDoc struct {
	ProfileID string `json:"profileId"`
	Fixtures  []struct {
		Features []string          `json:"features"`
		Expected []json.RawMessage `json:"expected"`
	} `json:"fixtures"`
}

type f15CoverageDoc struct {
	SchemaVersion     int      `json:"schemaVersion"`
	ProfileID         string   `json:"profileId"`
	Source            string   `json:"source"`
	Features          []string `json:"features"`
	AcceptedFixtures  int      `json:"acceptedFixtures"`
	NegativeFixtures  int      `json:"negativeFixtures"`
	FalsePositiveGate string   `json:"falsePositiveGate"`
}

const f15FalsePositiveGate = "zero provider-types diagnostics on accepted corpus with type-diagnostics enabled; exact code/path/provider/severity/count/range expectations on error fixtures"

func BuildF15Coverage(repoRoot string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "testdata", "fixtures", "f15", "corpus.json"))
	if err != nil {
		return nil, fmt.Errorf("read F15 corpus: %w", err)
	}
	var corpus f15CorpusCoverageDoc
	if err := json.Unmarshal(raw, &corpus); err != nil {
		return nil, fmt.Errorf("decode F15 corpus: %w", err)
	}
	features := map[string]bool{}
	accepted, negative := 0, 0
	for _, fx := range corpus.Fixtures {
		for _, f := range fx.Features {
			features[f] = true
		}
		if len(fx.Expected) == 0 {
			accepted++
		} else {
			negative++
		}
	}
	list := make([]string, 0, len(features))
	for f := range features {
		list = append(list, f)
	}
	sort.Strings(list)
	doc := f15CoverageDoc{
		SchemaVersion: 1, ProfileID: corpus.ProfileID,
		Source: "testdata/fixtures/f15/corpus.json", Features: list,
		AcceptedFixtures: accepted, NegativeFixtures: negative,
		FalsePositiveGate: f15FalsePositiveGate,
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func VerifyF15Coverage(repoRoot string) error {
	want, err := BuildF15Coverage(repoRoot)
	if err != nil {
		return err
	}
	got, err := os.ReadFile(filepath.Join(repoRoot, "docs", "research", "f15", "coverage.json"))
	if err != nil || !bytes.Equal(got, want) {
		return fmt.Errorf("F15 type-checker coverage report is missing or out of date; run zilant-tool f15-coverage to regenerate docs/research/f15/coverage.json")
	}
	return nil
}

func WriteF15Coverage(repoRoot, out string) error {
	b, err := BuildF15Coverage(repoRoot)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, b, 0o644)
}
