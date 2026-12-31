// Package reference implements the maintainer-only F08 reference mRuby
// reconstruction workflow. It is never used by required CI, shipped binaries,
// or runtime; it fetches/builds pinned upstream mRuby only in an external
// workspace explicitly supplied by a maintainer.
package reference

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/asimmons91/zilant/internal/conformance"
	"github.com/asimmons91/zilant/internal/tooling"
)

type Config struct {
	SDKPath     string
	Workdir     string
	RepoRoot    string
	Runner      tooling.Runner
	Fetcher     func(url string) ([]byte, error)
	Write       bool // explicit --write updates reviewed derived coverage report
	KeepWorkdir bool // skip cleanup after successful run
	Loaded      *conformance.Loaded
	HTTPTimeout time.Duration
}

type Outcome struct {
	FixtureID string `json:"fixtureId"`
	Path      string `json:"path"`
	Tag       string `json:"tag"`
	Expected  string `json:"expected"`
	Actual    string `json:"actual"`
	Match     bool   `json:"match"`
}

type Result struct {
	Workdir          string    `json:"-"`
	Capabilities     []string  `json:"capabilities"`
	PatchesVerified  []string  `json:"patchesVerified"`
	PatchesApplied   []string  `json:"patchesApplied"`
	PatchesSkipped   []string  `json:"patchesSkipped,omitempty"`
	ArchiveSHA256    string    `json:"archiveSha256"`
	SourceTreeSHA256 string    `json:"sourceTreeSha256"`
	Outcomes         []Outcome `json:"outcomes"`
	Mismatches       []string  `json:"mismatches,omitempty"`
	CoveragePath     string    `json:"coveragePath,omitempty"`
	Written          bool      `json:"written"`
}

const defaultWorkdirName = "zilant-reference"

// Run executes fetch→verify→patch→build→reference-corpus verification in an
// external workspace. It never auto-commits, pushes, or uploads.
func Run(ctx context.Context, cfg Config) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.Runner == nil {
		cfg.Runner = tooling.ExecRunner{}
	}
	if cfg.Fetcher == nil {
		timeout := cfg.HTTPTimeout
		if timeout <= 0 {
			timeout = 2 * time.Minute
		}
		client := &http.Client{Timeout: timeout}
		cfg.Fetcher = func(url string) ([]byte, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return nil, err
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
			}
			return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		}
	}
	repoRoot, err := filepath.Abs(cfg.RepoRoot)
	if err != nil {
		return nil, err
	}
	if cfg.RepoRoot == "" {
		repoRoot, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	if cfg.SDKPath == "" {
		return nil, fmt.Errorf("reference workflow requires --sdk pointing to a local licensed DragonRuby SDK (read-only)")
	}
	sdkPath, err := filepath.Abs(cfg.SDKPath)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(sdkPath); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("reference workflow prerequisite missing: SDK directory %s is not readable", sdkPath)
	}
	workdir := cfg.Workdir
	if workdir == "" {
		workdir = filepath.Join(os.TempDir(), defaultWorkdirName)
	}
	workdir, err = SafeWorkdir(workdir, repoRoot, sdkPath)
	if err != nil {
		return nil, err
	}
	loaded := cfg.Loaded
	if loaded == nil {
		loaded, err = conformance.Load(repoRoot)
		if err != nil {
			return nil, fmt.Errorf("load derived F08 manifests/corpus: %w", err)
		}
	}
	dm := loaded.Deltas
	if dm.Upstream.Commit == "" || dm.Upstream.ArchiveSHA256 == "" || dm.Upstream.SourceTreeSHA256 == "" {
		return nil, fmt.Errorf("reference manifest lacks pinned upstream commit/archive/tree hashes")
	}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, err
	}
	res := &Result{Workdir: workdir}
	// 1. Verify local SDK patches read-only and write normalized copies into external workdir.
	patchDir := filepath.Join(workdir, "patches")
	if err := os.MkdirAll(patchDir, 0o755); err != nil {
		return nil, err
	}
	var lastNorm []byte
	var lastNormName string
	for i, p := range dm.PatchSeries {
		if p.Order != i+1 {
			return nil, fmt.Errorf("reference patch order invalid at index %d (order %d)", i, p.Order)
		}
		expectedName := fmt.Sprintf("dragonruby-mruby-%d.patch", i+1)
		if p.Name != expectedName {
			return nil, fmt.Errorf("reference patch order mismatch: expected %s, manifest has %s", expectedName, p.Name)
		}
		origPath := filepath.Join(sdkPath, "docs", "oss", "mruby", p.Name)
		raw, rerr := readBounded(origPath, 8<<20)
		if rerr != nil {
			return nil, fmt.Errorf("read SDK patch %s (required host prerequisite: local licensed SDK docs/oss/mruby): %w", p.Name, rerr)
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != p.SHA256 {
			return nil, fmt.Errorf("SDK patch %s SHA-256 mismatch (got %s want %s)", p.Name, hex.EncodeToString(sum[:]), p.SHA256)
		}
		res.PatchesVerified = append(res.PatchesVerified, p.Name)
		norm := NormalizePatch(p.Name, raw)
		if lastNorm != nil && bytes.Equal(patchBody(norm), patchBody(lastNorm)) {
			res.PatchesSkipped = append(res.PatchesSkipped, fmt.Sprintf("%s (identical diff hunks to %s in SDK snapshot)", p.Name, lastNormName))
			continue
		}
		normPath := filepath.Join(patchDir, fmt.Sprintf("p%02d.patch", p.Order))
		if err := os.WriteFile(normPath, norm, 0o644); err != nil {
			return nil, err
		}
		lastNorm = norm
		lastNormName = p.Name
	}
	// 2. Fetch/verify pinned upstream archive and tree into external workdir.
	upstreamRoot := filepath.Join(workdir, "upstream", "mruby-"+dm.Upstream.Commit)
	archivePath := filepath.Join(workdir, "archives", "mruby-"+dm.Upstream.Tag+"-"+dm.Upstream.Commit+".tar.gz")
	if _, statErr := os.Stat(filepath.Join(upstreamRoot, ".verified")); statErr != nil {
		_ = os.RemoveAll(upstreamRoot)
		archive, ferr := cfg.Fetcher(dm.Upstream.ArchiveURL)
		if ferr != nil {
			return nil, fmt.Errorf("reference workflow prerequisite: fetch pinned upstream mruby %s (%s): %w", dm.Upstream.Tag, dm.Upstream.ArchiveURL, ferr)
		}
		asum := sha256.Sum256(archive)
		if hex.EncodeToString(asum[:]) != dm.Upstream.ArchiveSHA256 {
			return nil, fmt.Errorf("upstream archive SHA-256 mismatch (got %s want %s)", hex.EncodeToString(asum[:]), dm.Upstream.ArchiveSHA256)
		}
		res.ArchiveSHA256 = hex.EncodeToString(asum[:])
		if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(archivePath, archive, 0o644); err != nil {
			return nil, err
		}
		tmpDir := filepath.Join(workdir, "upstream", ".extract-tmp")
		_ = os.RemoveAll(tmpDir)
		if err := ExtractTarGz(archive, tmpDir); err != nil {
			return nil, fmt.Errorf("extract pinned upstream mruby archive: %w", err)
		}
		// GitHub archives contain one top-level directory; move it into place.
		entries, eerr := os.ReadDir(tmpDir)
		if eerr != nil || len(entries) != 1 || !entries[0].IsDir() {
			_ = os.RemoveAll(tmpDir)
			return nil, fmt.Errorf("upstream archive must contain exactly one top-level directory")
		}
		if err := os.MkdirAll(filepath.Dir(upstreamRoot), 0o755); err != nil {
			return nil, err
		}
		_ = os.RemoveAll(upstreamRoot)
		if err := os.Rename(filepath.Join(tmpDir, entries[0].Name()), upstreamRoot); err != nil {
			return nil, err
		}
		_ = os.RemoveAll(tmpDir)
		treeHash, terr := TreeSHA256(upstreamRoot)
		if terr != nil {
			return nil, terr
		}
		if treeHash != dm.Upstream.SourceTreeSHA256 {
			_ = os.RemoveAll(upstreamRoot)
			return nil, fmt.Errorf("upstream source tree SHA-256 mismatch (got %s want %s)", treeHash, dm.Upstream.SourceTreeSHA256)
		}
		if err := os.WriteFile(filepath.Join(upstreamRoot, ".verified"), []byte(dm.Upstream.SourceTreeSHA256+"\n"), 0o644); err != nil {
			return nil, err
		}
		res.SourceTreeSHA256 = treeHash
	} else {
		marker, merr := os.ReadFile(filepath.Join(upstreamRoot, ".verified"))
		if merr != nil || strings.TrimSpace(string(marker)) != dm.Upstream.SourceTreeSHA256 {
			return nil, fmt.Errorf("cached reference workspace verification marker drifted from manifest; run reference cleanup")
		}
		res.SourceTreeSHA256 = dm.Upstream.SourceTreeSHA256
		res.ArchiveSHA256 = dm.Upstream.ArchiveSHA256
	}
	// 3. Apply verified/normalized patches in order via git apply (fakeable runner).
	appliedMarker := filepath.Join(workdir, ".patches-applied")
	var digestBuilder strings.Builder
	for _, p := range dm.PatchSeries {
		fmt.Fprintf(&digestBuilder, "%d:%s:%s\n", p.Order, p.Name, p.SHA256)
	}
	fmt.Fprintf(&digestBuilder, "upstream:%s:%s\n", dm.Upstream.Commit, dm.Upstream.SourceTreeSHA256)
	patchDigestSum := sha256.Sum256([]byte(digestBuilder.String()))
	patchDigest := hex.EncodeToString(patchDigestSum[:])
	if markerDigest, merr := os.ReadFile(appliedMarker); merr == nil {
		if strings.TrimSpace(string(markerDigest)) != patchDigest {
			return nil, fmt.Errorf("cached external reference workspace patch set drifted from manifest; run reference cleanup")
		}
	}
	if _, statErr := os.Stat(appliedMarker); statErr != nil {
		for i, p := range dm.PatchSeries {
			normPath := filepath.Join(patchDir, fmt.Sprintf("p%02d.patch", i+1))
			if _, err := os.Stat(normPath); err != nil {
				continue // identical duplicate skipped earlier
			}
			if _, _, err := cfg.Runner.Run(ctx, upstreamRoot, nil, "git", "apply", "--check", normPath); err != nil {
				return nil, fmt.Errorf("git apply --check failed for %s (prerequisite: Git and a clean external workspace; try reference cleanup): %w", p.Name, err)
			}
			if _, _, err := cfg.Runner.Run(ctx, upstreamRoot, nil, "git", "apply", normPath); err != nil {
				return nil, fmt.Errorf("git apply failed for %s: %w", p.Name, err)
			}
			res.PatchesApplied = append(res.PatchesApplied, p.Name)
		}
		if err := os.WriteFile(appliedMarker, []byte(patchDigest+"\n"), 0o644); err != nil {
			return nil, err
		}
	} else {
		res.PatchesApplied = append(res.PatchesApplied, "(cached external workspace)")
	}
	// 4. Build upstream mRuby reference harness with documented host prerequisites.
	if _, _, berr := cfg.Runner.Run(ctx, upstreamRoot, []string{"MRUBY_CONFIG=build_config.rb"}, "rake"); berr != nil {
		return nil, fmt.Errorf("build reference mruby failed (prerequisites: Ruby + rake, C toolchain, Git; see docs/contributing.md): %w", berr)
	}
	bin := filepath.Join(upstreamRoot, "build", "host", "bin", "mruby")
	if info, err := os.Stat(bin); err != nil || info.IsDir() {
		return nil, fmt.Errorf("reference build did not produce %s (prerequisites: Ruby + rake, C toolchain)", bin)
	}
	// 5. Run reference parser over reference-tagged corpus fixtures.
	corpusTmp := filepath.Join(workdir, "corpus-input")
	_ = os.RemoveAll(corpusTmp)
	if err := os.MkdirAll(corpusTmp, 0o755); err != nil {
		return nil, err
	}
	for _, fx := range loaded.Corpus.Fixtures {
		tag := ""
		if hasTag(fx.Tags, "reference-accept") {
			tag = "reference-accept"
		} else if hasTag(fx.Tags, "reference-reject") && !hasTag(fx.Tags, "divergent") {
			tag = "reference-reject"
		}
		if tag == "" {
			continue
		}
		src, rerr := os.ReadFile(filepath.Join(loaded.FixtureRoot, filepath.FromSlash(fx.Path)))
		if rerr != nil {
			return nil, rerr
		}
		inPath := filepath.Join(corpusTmp, strings.ReplaceAll(fx.ID, "/", "_")+".rb")
		if err := os.WriteFile(inPath, src, 0o644); err != nil {
			return nil, err
		}
		_, _, perr := cfg.Runner.Run(ctx, upstreamRoot, nil, bin, "-c", inPath)
		actual := "accepted"
		if perr != nil {
			actual = "rejected"
		}
		want := "accepted"
		if tag == "reference-reject" {
			want = "rejected"
		}
		match := actual == want
		res.Outcomes = append(res.Outcomes, Outcome{FixtureID: fx.ID, Path: fx.Path, Tag: tag, Expected: want, Actual: actual, Match: match})
		if !match {
			res.Mismatches = append(res.Mismatches, fmt.Sprintf("%s (%s): reference expected %s got %s", fx.ID, fx.Path, want, actual))
		}
	}
	if len(res.Mismatches) > 0 {
		return res, fmt.Errorf("reference parser mismatches (%d): %s", len(res.Mismatches), strings.Join(res.Mismatches, "; "))
	}
	// 6. Derived coverage report check/write (explicit --write only).
	cov := conformance.BuildCoverage(loaded)
	covBytes, cerr := conformance.MarshalCoverage(cov)
	if cerr != nil {
		return nil, cerr
	}
	covPath := filepath.Join(repoRoot, "docs", "research", "f08", "coverage.json")
	res.CoveragePath = covPath
	if cfg.Write {
		if err := os.MkdirAll(filepath.Dir(covPath), 0o755); err != nil {
			return nil, err
		}
		existing, _ := os.ReadFile(covPath)
		if !bytes.Equal(existing, covBytes) {
			if err := os.WriteFile(covPath, covBytes, 0o644); err != nil {
				return nil, err
			}
		}
		res.Written = true
	} else {
		existing, rerr := os.ReadFile(covPath)
		if rerr != nil {
			return nil, fmt.Errorf("derived coverage report %s missing; run maintainer reference with explicit --write (prerequisite: local reference workspace): %w", covPath, rerr)
		}
		if !bytes.Equal(existing, covBytes) {
			return nil, fmt.Errorf("derived coverage report %s is out of date; review and run maintainer reference with explicit --write", covPath)
		}
	}
	if !cfg.KeepWorkdir {
		if err := Cleanup(workdir, repoRoot, sdkPath); err != nil {
			return res, err
		}
	}
	return res, nil
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}

func readBounded(path string, max int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() || info.Size() > max {
		return nil, fmt.Errorf("file missing/dir/oversized (%d bytes)", info.Size())
	}
	return os.ReadFile(path)
}

// SafeWorkdir validates that the external reference workspace is outside the
// repository and SDK, is not filesystem root, and has no symlinked escape.
func SafeWorkdir(workdir, repoRoot, sdkPath string) (string, error) {
	wd, err := filepath.Abs(workdir)
	if err != nil {
		return "", err
	}
	wd = filepath.Clean(wd)
	if wd == string(filepath.Separator) || wd == "." || wd == "" {
		return "", fmt.Errorf("reference workdir must not be filesystem root/current directory")
	}
	repoAbs, _ := filepath.Abs(repoRoot)
	wdChecks := []string{wd, evalSymlinksPath(wd)}
	repoChecks := []string{repoAbs, evalSymlinksPath(repoAbs)}
	for _, w := range wdChecks {
		for _, r := range repoChecks {
			if w == r || isInside(r, w) {
				return "", fmt.Errorf("reference workdir %s must be outside the repository checkout", wd)
			}
			if isInside(w, r) {
				return "", fmt.Errorf("reference workdir %s must not contain the repository checkout", wd)
			}
		}
	}
	if sdkPath != "" {
		sdkAbs, _ := filepath.Abs(sdkPath)
		sdkChecks := []string{sdkAbs, evalSymlinksPath(sdkAbs)}
		for _, w := range wdChecks {
			for _, sd := range sdkChecks {
				if w == sd || isInside(sd, w) {
					return "", fmt.Errorf("reference workdir %s must be outside the SDK directory", wd)
				}
				if isInside(w, sd) {
					return "", fmt.Errorf("reference workdir %s must not contain the SDK directory", wd)
				}
			}
		}
	}
	return wd, nil
}

func evalSymlinksPath(p string) string {
	p = filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(resolved, filepath.Base(p))
	}
	return p
}

func isInside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// Cleanup removes an external reference workspace after safety validation.
func Cleanup(workdir, repoRoot, sdkPath string) error {
	wd, err := SafeWorkdir(workdir, repoRoot, sdkPath)
	if err != nil {
		return err
	}
	return os.RemoveAll(wd)
}

// patchBody returns the diff portion of a patch starting at the first
// "diff --git" header, ignoring commit-message headers that may differ between
// otherwise identical snapshot patches.
func patchBody(data []byte) []byte {
	idx := bytes.Index(data, []byte("diff --git "))
	if idx < 0 {
		return data
	}
	return data[idx:]
}

// NormalizePatch ensures a trailing newline and strips the observed mruby/
// path prefix from external-workspace patch copies after original hashes have
// been verified. It never mutates SDK files.
func NormalizePatch(name string, data []byte) []byte {
	// SDK patch 1 uses repository-root paths; patches 2-10 in the licensed
	// 7.25 snapshot carry an extra leading mruby/ segment.
	if name != "dragonruby-mruby-1.patch" {
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			switch {
			case strings.HasPrefix(line, "diff --git a/mruby/"):
				if idx := strings.Index(line, " b/mruby/"); idx > 0 {
					line = line[:len("diff --git a/")] + line[len("diff --git a/mruby/"):idx] + " b/" + line[idx+len(" b/mruby/"):]
				}
			case strings.HasPrefix(line, "--- a/mruby/"):
				line = "--- a/" + strings.TrimPrefix(line, "--- a/mruby/")
			case strings.HasPrefix(line, "+++ b/mruby/"):
				line = "+++ b/" + strings.TrimPrefix(line, "+++ b/mruby/")
			}
			lines[i] = line
		}
		data = []byte(strings.Join(lines, "\n"))
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(append([]byte(nil), data...), '\n')
	}
	return data
}

// ExtractTarGz safely extracts a .tar.gz archive into dest, rejecting path
// traversal, absolute paths, symlinks, device files, and oversized members.
func ExtractTarGz(archive []byte, dest string) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		rawName := strings.ReplaceAll(hdr.Name, "\\", "/")
		for _, seg := range strings.Split(rawName, "/") {
			if seg == ".." {
				return fmt.Errorf("archive member %q escapes target directory", hdr.Name)
			}
		}
		name := filepath.Clean(filepath.FromSlash(hdr.Name))
		if name == "." || filepath.IsAbs(name) || strings.HasPrefix(name, ".."+string(filepath.Separator)) || name == ".." {
			return fmt.Errorf("archive member %q escapes target directory", hdr.Name)
		}
		target := filepath.Join(dest, name)
		switch hdr.Typeflag {
		case tar.TypeXGlobalHeader, tar.TypeXHeader:
			// PAX metadata headers carry extended attributes; no filesystem entry.
			continue
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			total += hdr.Size
			if hdr.Size < 0 || total > 128<<20 {
				return fmt.Errorf("archive exceeds size bound")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			if _, err := io.CopyN(f, tr, hdr.Size); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported archive member type %d for %q", hdr.Typeflag, hdr.Name)
		}
	}
	return nil
}

// TreeSHA256 computes the deterministic source-tree hash recorded in the
// derived manifest: SHA-256 over sorted "<file-sha256>  ./<path>\n" records in
// bytewise path order, excluding the .verified cache marker.
func TreeSHA256(root string) (string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if rel == ".verified" {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("unexpected symlink in source tree: %s", rel)
		}
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, rel := range paths {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(b)
		fmt.Fprintf(h, "%s  ./%s\n", hex.EncodeToString(sum[:]), rel)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
