package tooling

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/metadata/generator"
	"github.com/asimmons91/zilant/internal/sdkhelp"
)

type SDKVerifySummary struct {
	Status          string         `json:"status"` // ok | diff | skipped | error
	Reason          string         `json:"reason,omitempty"`
	SDKVersion      string         `json:"sdkVersion,omitempty"`
	ProfileID       string         `json:"profileId,omitempty"`
	CommittedExists bool           `json:"committedExists"`
	ByteEqual       bool           `json:"byteEqual"`
	GeneratedSHA256 string         `json:"generatedSha256,omitempty"`
	CommittedSHA256 string         `json:"committedSha256,omitempty"`
	Counts          map[string]int `json:"counts,omitempty"`
	CoverageMatches bool           `json:"coverageMatches"`
}

// RunSDKVerify performs maintainer-only regeneration against a local licensed
// SDK into a temporary directory and compares against committed canonical
// metadata. Output summary contains only sanitized counts/hashes/status.
func RunSDKVerify(env map[string]string, repoRoot, outPath string) (SDKVerifySummary, error) {
	sum := SDKVerifySummary{Status: "error"}
	loc := sdkhelp.Locate(env)
	if loc.Skip {
		sum.Status = "skipped"
		sum.Reason = loc.Reason
		_ = writeJSON(outPath, sum)
		return sum, nil
	}
	if loc.Reason != "" {
		sum.Status = "error"
		sum.Reason = loc.Reason
		_ = writeJSON(outPath, sum)
		return sum, fmt.Errorf("%s", loc.Reason)
	}
	tmp, err := os.MkdirTemp("", "zilant-sdk-verify-")
	if err != nil {
		return sum, err
	}
	defer os.RemoveAll(tmp)
	outDir := filepath.Join(tmp, "packs")
	covPath := filepath.Join(tmp, "coverage.json")
	res, gerr := generator.Generate(generator.Options{
		SDKPath:     loc.Path,
		OverlayDir:  filepath.Join(repoRoot, "internal", "metadata", "overlays"),
		OutDir:      outDir,
		CoverageOut: covPath,
	})
	if gerr != nil {
		sum.Status = "error"
		sum.Reason = gerr.Error()
		_ = writeJSON(outPath, sum)
		return sum, gerr
	}
	gen, err := os.ReadFile(res.OutputPath)
	if err != nil {
		return sum, err
	}
	sum.SDKVersion = res.Pack.ReleaseVersion
	sum.ProfileID = res.Pack.ProfileID
	sum.GeneratedSHA256 = sha256Hex(gen)
	committedPath := filepath.Join(repoRoot, "internal", "metadata", "packs", res.Pack.ProfileID+".json")
	if existing, err := os.ReadFile(committedPath); err == nil {
		sum.CommittedExists = true
		sum.CommittedSHA256 = sha256Hex(existing)
		sum.ByteEqual = bytes.Equal(existing, gen)
	}
	committedCov := filepath.Join(repoRoot, "docs", "metadata-coverage.json")
	if existing, err := os.ReadFile(committedCov); err == nil {
		genCov, _ := os.ReadFile(covPath)
		sum.CoverageMatches = bytes.Equal(existing, genCov)
	}
	counts := map[string]int{
		"entities": len(res.Pack.API.Entities), "rules": len(res.Pack.Rules),
		"configSchemas": len(res.Pack.ConfigSchemas), "tiers": len(res.Pack.Tiers),
	}
	sum.Counts = counts
	if sum.ByteEqual && sum.CoverageMatches {
		sum.Status = "ok"
	} else {
		sum.Status = "diff"
		sum.Reason = "committed metadata pack or coverage differs from regeneration; review and regenerate explicitly"
	}
	if err := writeJSON(outPath, sum); err != nil {
		return sum, err
	}
	if sum.Status == "diff" {
		return sum, fmt.Errorf("metadata regeneration diff detected")
	}
	return sum, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func writeJSON(path string, v any) error {
	if path == "" {
		return nil
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

var _ = metadata.SchemaVersion
