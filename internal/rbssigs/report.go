package rbssigs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"

	"github.com/asimmons91/zilant/internal/metadata"
)

type FileCoverage struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type LayerCoverage struct {
	ID            string                      `json:"id"`
	Order         int                         `json:"order"`
	ContentSHA256 string                      `json:"contentSha256"`
	FileCount     int                         `json:"fileCount"`
	Bytes         int                         `json:"bytes"`
	Files         []FileCoverage              `json:"files"`
	Counts        metadata.RBSSignatureCounts `json:"counts"`
}

type PackCoverage struct {
	ID                    string                    `json:"id"`
	Version               string                    `json:"version"`
	SchemaVersion         int                       `json:"schemaVersion"`
	EngineProfileID       string                    `json:"engineProfileId"`
	ParserLanguage        string                    `json:"parserLanguage"`
	ParserSchemaVersion   int                       `json:"parserSchemaVersion"`
	CombinedContentSHA256 string                    `json:"combinedContentSha256"`
	EmbeddedAsset         string                    `json:"embeddedAsset"`
	ManifestBytes         int                       `json:"manifestBytes"`
	SourceBytes           int                       `json:"sourceBytes"`
	FileCount             int                       `json:"fileCount"`
	Layers                []LayerCoverage           `json:"layers"`
	Attribution           []metadata.RBSAttribution `json:"attribution"`
	Provenance            []string                  `json:"provenance"`
}

type CoverageReport struct {
	SchemaVersion            int                          `json:"schemaVersion"`
	ProfileID                string                       `json:"profileId"`
	ReleaseVersion           string                       `json:"releaseVersion"`
	MRubyVersion             string                       `json:"mrubyVersion"`
	MRubyCommit              string                       `json:"mrubyCommit"`
	PatchSeries              []metadata.LanguagePatchRef  `json:"patchSeries"`
	UpstreamArchiveSHA256    string                       `json:"upstreamArchiveSha256"`
	UpstreamSourceTreeSHA256 string                       `json:"upstreamSourceTreeSha256"`
	PatchedSourceTreeSHA256  string                       `json:"patchedSourceTreeSha256"`
	PatchedSourceTreeFiles   int                          `json:"patchedSourceTreeFiles"`
	Availability             metadata.CoreProfileCoverage `json:"availability"`
	UncertainEntities        []string                     `json:"uncertainEntities"`
	AbsentEntities           []string                     `json:"absentEntities"`
	PatchChanged             []metadata.PatchChangedAPI   `json:"patchChanged"`
	SignatureCoverage        metadata.RBSSignatureCounts  `json:"signatureCoverage"`
	JoinCoverage             metadata.RBSJoinCoverage     `json:"joinCoverage"`
	Packs                    []PackCoverage               `json:"packs"`
	Excluded                 []string                     `json:"excluded"`
	Provenance               []string                     `json:"provenance"`
}

// BuildCoverageReport builds the deterministic versioned F14 coverage report.
// files maps pack-relative paths (including "manifest.json") to file bytes.
func BuildCoverageReport(cp metadata.CoreProfileMetadata, pack metadata.RBSSignaturePack, joins metadata.RBSJoins, files map[string][]byte) (*CoverageReport, []byte, error) {
	report := &CoverageReport{
		SchemaVersion:            1,
		ProfileID:                cp.EngineProfileID,
		ReleaseVersion:           cp.ReleaseVersion,
		MRubyVersion:             cp.MRubyVersion,
		MRubyCommit:              cp.MRubyCommit,
		PatchSeries:              append([]metadata.LanguagePatchRef(nil), cp.PatchSeries...),
		UpstreamArchiveSHA256:    cp.UpstreamArchiveSHA256,
		UpstreamSourceTreeSHA256: cp.UpstreamSourceTreeSHA256,
		PatchedSourceTreeSHA256:  cp.PatchedSourceTreeSHA256,
		PatchedSourceTreeFiles:   cp.PatchedSourceTreeFiles,
		Availability:             cp.Coverage,
		PatchChanged:             append([]metadata.PatchChangedAPI(nil), cp.PatchChanged...),
		SignatureCoverage:        pack.Counts,
		JoinCoverage:             joins.Coverage,
		Excluded: []string{
			"CRuby 4.1-only classes/methods/overloads are excluded from bundled signature layers",
			"absent/uncertain core profile entities are excluded from available bundled signature layers",
		},
		Provenance: []string{
			"generated deterministically from embedded metadata and signature packs; no timestamps or host paths",
			"docs/requirements/f14-mruby-core-profile-and-signature-packs.md",
		},
	}
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			switch e.Status {
			case "uncertain":
				report.UncertainEntities = append(report.UncertainEntities, e.ID)
			case "absent":
				report.AbsentEntities = append(report.AbsentEntities, e.ID)
			}
		}
	}
	sort.Strings(report.UncertainEntities)
	sort.Strings(report.AbsentEntities)
	var totalSourceBytes, totalFiles int
	layers := append([]metadata.RBSSignatureLayer(nil), pack.Layers...)
	sort.Slice(layers, func(i, j int) bool {
		if layers[i].Order != layers[j].Order {
			return layers[i].Order < layers[j].Order
		}
		return layers[i].ID < layers[j].ID
	})
	pc := PackCoverage{
		ID: pack.ID, Version: pack.Version, SchemaVersion: pack.SchemaVersion,
		EngineProfileID: pack.EngineProfileID, ParserLanguage: pack.ParserLanguage,
		ParserSchemaVersion: pack.ParserSchemaVersion, CombinedContentSHA256: pack.CombinedContentSHA256,
		EmbeddedAsset: pack.EmbeddedAsset, ManifestBytes: len(files["manifest.json"]),
		Attribution: append([]metadata.RBSAttribution(nil), pack.Attribution...),
		Provenance:  append([]string(nil), pack.Provenance...),
	}
	for _, layer := range layers {
		lc := LayerCoverage{ID: layer.ID, Order: layer.Order, ContentSHA256: layer.ContentSHA256, Counts: layer.Counts}
		sf := append([]metadata.RBSFileHash(nil), layer.SourceFiles...)
		sort.Slice(sf, func(i, j int) bool { return sf[i].Path < sf[j].Path })
		for _, fh := range sf {
			b, ok := files[fh.Path]
			if !ok {
				return nil, nil, fmt.Errorf("coverage report missing signature source %q", fh.Path)
			}
			sum := sha256.Sum256(b)
			h := hex.EncodeToString(sum[:])
			if h != fh.SHA256 {
				return nil, nil, fmt.Errorf("coverage report source %q hash mismatch", fh.Path)
			}
			lc.Files = append(lc.Files, FileCoverage{Path: fh.Path, Bytes: len(b), SHA256: h})
			lc.Bytes += len(b)
			lc.FileCount++
			totalSourceBytes += len(b)
			totalFiles++
		}
		pc.Layers = append(pc.Layers, lc)
	}
	pc.SourceBytes = totalSourceBytes
	pc.FileCount = totalFiles
	report.Packs = []PackCoverage{pc}
	out, err := metadata.CanonicalJSON(report, true)
	if err != nil {
		return nil, nil, err
	}
	return report, append(out, '\n'), nil
}

// EmbeddedCoverageBytes builds the coverage report for an embedded profile.
func EmbeddedCoverageBytes(profileID string) ([]byte, error) {
	view, err := Load(profileID)
	if err != nil {
		return nil, err
	}
	metaReg, err := metadata.Default()
	if err != nil {
		return nil, err
	}
	mp, ok := metaReg.ProfileByID(profileID)
	if !ok {
		return nil, fmt.Errorf("unknown metadata profile %q", profileID)
	}
	sub, err := fs.Sub(embeddedPacks, "packs")
	if err != nil {
		return nil, err
	}
	files, err := readEmbeddedPackFiles(sub, view)
	if err != nil {
		return nil, err
	}
	_, b, err := BuildCoverageReport(mp.RBS.CoreProfile, view.pack, mp.RBS.Joins, files)
	return b, err
}

func readEmbeddedPackFiles(sub fs.FS, view *ProfileView) (map[string][]byte, error) {
	packDir := view.profileID
	files := map[string][]byte{}
	manifestPath := path.Join(packDir, "manifest.json")
	mb, err := fs.ReadFile(sub, manifestPath)
	if err != nil {
		return nil, err
	}
	files["manifest.json"] = mb
	for _, l := range view.Layers() {
		for _, fh := range l.SourceFiles() {
			b, err := fs.ReadFile(sub, path.Join(packDir, fh.Path))
			if err != nil {
				return nil, err
			}
			files[fh.Path] = b
		}
	}
	return files, nil
}

// VerifyCommitted performs offline drift/consistency checks for committed
// metadata overlay, embedded signature packs, and coverage report.
func VerifyCommitted(repoRoot string) error {
	reg, err := LoadEmbedded()
	if err != nil {
		return err
	}
	metaReg, err := metadata.Default()
	if err != nil {
		return err
	}
	// Overlay rbs.json must exactly match the embedded profile's typed RBS section.
	overlayPath := filepath.Join(repoRoot, "internal", "metadata", "overlays", "rbs.json")
	ob, err := os.ReadFile(overlayPath)
	if err != nil {
		return fmt.Errorf("read metadata rbs overlay: %w", err)
	}
	var ov metadata.Overlay
	if err := metadata.DecodeStrict(ob, &ov, false); err != nil {
		return fmt.Errorf("decode metadata rbs overlay: %w", err)
	}
	if ov.RBS == nil {
		return fmt.Errorf("metadata rbs overlay missing rbs section")
	}
	wantOverlay, err := metadata.CanonicalJSON(ov.RBS, false)
	if err != nil {
		return err
	}
	overlayMatched := false
	profileIDs := []string{}
	for _, p := range metaReg.Profiles() {
		profileIDs = append(profileIDs, p.ProfileID)
		gotOverlay, cerr := metadata.CanonicalJSON(p.RBS, false)
		if cerr != nil {
			return cerr
		}
		if bytes.Equal(wantOverlay, gotOverlay) {
			overlayMatched = true
		}
		if _, ok := reg.Profile(p.ProfileID); !ok {
			return fmt.Errorf("embedded signature registry missing %s", p.ProfileID)
		}
		if _, cerr := EmbeddedCoverageBytes(p.ProfileID); cerr != nil {
			return fmt.Errorf("embedded coverage for %s: %w", p.ProfileID, cerr)
		}
	}
	if !overlayMatched {
		return fmt.Errorf("metadata rbs overlay is out of date with all embedded metadata profiles")
	}
	// Committed coverage report must match one embedded metadata profile.
	coveragePath := filepath.Join(repoRoot, "docs", "rbs-coverage.json")
	committed, err := os.ReadFile(coveragePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", coveragePath, err)
	}
	coverageMatched := false
	for _, profileID := range profileIDs {
		reportBytes, cerr := EmbeddedCoverageBytes(profileID)
		if cerr != nil {
			return cerr
		}
		if bytes.Equal(committed, reportBytes) {
			coverageMatched = true
			break
		}
	}
	if !coverageMatched {
		return fmt.Errorf("%s is out of date; run maintainer rbs-profile --write or regenerate from reviewed data", coveragePath)
	}
	return nil
}

// UnmarshalCoverage decodes a coverage report strictly (for tests/tools).
func UnmarshalCoverage(b []byte) (*CoverageReport, error) {
	var r CoverageReport
	if err := metadata.DecodeStrict(b, &r, false); err != nil {
		return nil, err
	}
	return &r, nil
}

var _ = json.Marshal
