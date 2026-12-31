// Package rbsprofile implements the maintainer-only F14 mRuby core profile
// and signature-pack extraction/generation workflow. It is never imported by
// the shipped zilant binary and never required by offline CI.
package rbsprofile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/asimmons91/zilant/internal/reference"
	"github.com/asimmons91/zilant/internal/tooling"
)

const (
	DefaultPatchedTreeSHA256 = "bbfdbbe623532d022afcca8d7834393d6081c679ad15765f10e3d1a02ee422a0"
	DefaultPatchedTreeFiles  = 454
	defaultWorkdirName       = "zilant-f14-reference"
)

type PatchPin struct {
	Order  int    `json:"order"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

type Pins struct {
	Upstream struct {
		Repository       string `json:"repository"`
		Tag              string `json:"tag"`
		Commit           string `json:"commit"`
		ArchiveURL       string `json:"archiveUrl"`
		ArchiveSHA256    string `json:"archiveSha256"`
		SourceTreeSHA256 string `json:"sourceTreeSha256"`
		License          string `json:"license"`
		Copyright        string `json:"copyright"`
	} `json:"upstream"`
	PatchSeries []PatchPin `json:"patchSeries"`
	// F14 facts (docs/research/f14/mruby-core-profile-facts.md) pin the
	// reconstructed patched tree digest and file count.
	PatchedTreeSHA256 string `json:"patchedTreeSha256"`
	PatchedTreeFiles  int    `json:"patchedTreeFiles"`
}

// LoadDefaultPins loads the pinned upstream/patch facts from the F08 delta
// manifest and the F14 patched-tree fact sheet values.
func LoadDefaultPins(repoRoot string) (Pins, error) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "docs", "research", "f08", "delta-manifest.json"))
	if err != nil {
		return Pins{}, fmt.Errorf("read F08 delta manifest: %w", err)
	}
	var doc struct {
		Upstream struct {
			Repository       string `json:"repository"`
			Tag              string `json:"tag"`
			Commit           string `json:"commit"`
			ArchiveURL       string `json:"archiveUrl"`
			ArchiveSHA256    string `json:"archiveSha256"`
			SourceTreeSHA256 string `json:"sourceTreeSha256"`
			License          string `json:"license"`
			Copyright        string `json:"copyright"`
		} `json:"upstream"`
		PatchSeries []PatchPin `json:"patchSeries"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Pins{}, fmt.Errorf("decode F08 delta manifest: %w", err)
	}
	if doc.Upstream.Commit == "" || doc.Upstream.ArchiveSHA256 == "" || doc.Upstream.SourceTreeSHA256 == "" {
		return Pins{}, fmt.Errorf("delta manifest lacks pinned upstream commit/archive/tree hashes")
	}
	if len(doc.PatchSeries) != 10 {
		return Pins{}, fmt.Errorf("delta manifest patch series has %d entries (expected 10)", len(doc.PatchSeries))
	}
	return Pins{
		Upstream:          doc.Upstream,
		PatchSeries:       doc.PatchSeries,
		PatchedTreeSHA256: DefaultPatchedTreeSHA256,
		PatchedTreeFiles:  DefaultPatchedTreeFiles,
	}, nil
}

func mrubyReferenceBinaryName() string {
	if runtime.GOOS == "windows" {
		return "mruby.exe"
	}
	return "mruby"
}

type ReconstructConfig struct {
	SDKPath        string
	Workdir        string
	RepoRoot       string
	Pins           Pins
	Runner         tooling.Runner
	Fetcher        func(url string) ([]byte, error)
	HTTPTimeout    time.Duration
	ReferenceBuild bool
}

type ReconstructResult struct {
	Workdir                     string              `json:"-"`
	TreeRoot                    string              `json:"-"`
	PatchesVerified             []string            `json:"patchesVerified"`
	PatchesApplied              []string            `json:"patchesApplied"`
	PatchesSkipped              []string            `json:"patchesSkipped,omitempty"`
	ArchiveSHA256               string              `json:"archiveSha256"`
	SourceTreeSHA256            string              `json:"sourceTreeSha256"`
	PatchedTreeSHA256           string              `json:"patchedTreeSha256"`
	PatchedTreeFiles            int                 `json:"patchedTreeFiles"`
	PatchTouched                map[string][]string `json:"-"`
	BuildStatus                 string              `json:"buildStatus,omitempty"`
	ReferenceEnumerationPath    string              `json:"referenceEnumerationPath,omitempty"`
	ReferenceEnumerationClasses int                 `json:"referenceEnumerationClasses,omitempty"`
	ReferenceEnumerationMethods int                 `json:"referenceEnumerationMethods,omitempty"`
}

// Reconstruct verifies pinned SDK patches read-only, fetches/verifies the
// pinned upstream archive into an external workdir, applies normalized patch
// copies, and verifies the patched tree hash. It never mutates the SDK or
// repository and never runs project/engine code.
func Reconstruct(ctx context.Context, cfg ReconstructConfig) (*ReconstructResult, error) {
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
	if strings.TrimSpace(cfg.SDKPath) == "" {
		return nil, fmt.Errorf("rbs profile workflow requires --sdk pointing to a local licensed DragonRuby SDK (read-only)")
	}
	sdkPath, err := filepath.Abs(cfg.SDKPath)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(sdkPath); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("prerequisite missing: SDK directory %s is not readable", sdkPath)
	}
	repoRoot := cfg.RepoRoot
	if repoRoot == "" {
		repoRoot, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	repoRoot, err = filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	pins := cfg.Pins
	if pins.Upstream.Commit == "" || len(pins.PatchSeries) == 0 {
		pins, err = LoadDefaultPins(repoRoot)
		if err != nil {
			return nil, err
		}
	}
	if pins.PatchedTreeSHA256 == "" {
		pins.PatchedTreeSHA256 = DefaultPatchedTreeSHA256
	}
	if pins.PatchedTreeFiles == 0 {
		pins.PatchedTreeFiles = DefaultPatchedTreeFiles
	}
	workdir := cfg.Workdir
	if workdir == "" {
		workdir = filepath.Join(os.TempDir(), defaultWorkdirName)
	}
	workdir, err = reference.SafeWorkdir(workdir, repoRoot, sdkPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, err
	}
	res := &ReconstructResult{Workdir: workdir, SourceTreeSHA256: pins.Upstream.SourceTreeSHA256, ArchiveSHA256: pins.Upstream.ArchiveSHA256}

	// 1. Verify SDK patches read-only; normalize copies only in external workdir.
	patchDir := filepath.Join(workdir, "patches")
	_ = os.RemoveAll(patchDir)
	if err := os.MkdirAll(patchDir, 0o755); err != nil {
		return nil, err
	}
	res.PatchTouched = map[string][]string{}
	var lastBody []byte
	dirtyDigest := sha256.New()
	for i, p := range pins.PatchSeries {
		if p.Order != i+1 {
			return nil, fmt.Errorf("patch order invalid at index %d (order %d)", i, p.Order)
		}
		expectedName := fmt.Sprintf("dragonruby-mruby-%d.patch", i+1)
		if p.Name != expectedName {
			return nil, fmt.Errorf("patch order mismatch: expected %s, manifest has %s", expectedName, p.Name)
		}
		raw, rerr := readBounded(filepath.Join(sdkPath, "docs", "oss", "mruby", p.Name), 8<<20)
		if rerr != nil {
			return nil, fmt.Errorf("read SDK patch %s (prerequisite: local licensed SDK docs/oss/mruby): %w", p.Name, rerr)
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != p.SHA256 {
			return nil, fmt.Errorf("SDK patch %s SHA-256 mismatch (got %s want %s)", p.Name, hex.EncodeToString(sum[:]), p.SHA256)
		}
		res.PatchesVerified = append(res.PatchesVerified, p.Name)
		fmt.Fprintf(dirtyDigest, "%d:%s:%s\n", p.Order, p.Name, p.SHA256)
		touched := parsePatchTouchedPaths(raw)
		for _, rel := range touched {
			res.PatchTouched[rel] = appendUnique(res.PatchTouched[rel], p.Name)
		}
		norm := reference.NormalizePatch(p.Name, raw)
		body := patchBody(norm)
		if lastBody != nil && bytes.Equal(body, lastBody) {
			res.PatchesSkipped = append(res.PatchesSkipped, fmt.Sprintf("%s (identical diff hunks to previous snapshot patch)", p.Name))
			continue
		}
		if err := os.WriteFile(filepath.Join(patchDir, fmt.Sprintf("p%02d.patch", p.Order)), norm, 0o644); err != nil {
			return nil, err
		}
		lastBody = append([]byte(nil), body...)
	}
	fmt.Fprintf(dirtyDigest, "upstream:%s:%s\n", pins.Upstream.Commit, pins.Upstream.SourceTreeSHA256)
	patchDigest := hex.EncodeToString(dirtyDigest.Sum(nil))

	// 2. Fetch/verify upstream source tree into external workdir.
	upstreamRoot := filepath.Join(workdir, "upstream", "mruby-"+pins.Upstream.Commit)
	verifiedMarker := filepath.Join(upstreamRoot, ".verified")
	if marker, merr := os.ReadFile(verifiedMarker); merr != nil || strings.TrimSpace(string(marker)) != pins.Upstream.SourceTreeSHA256 {
		_ = os.RemoveAll(upstreamRoot)
		archive, ferr := cfg.Fetcher(pins.Upstream.ArchiveURL)
		if ferr != nil {
			return nil, fmt.Errorf("prerequisite: fetch pinned upstream mruby %s (%s): %w", pins.Upstream.Tag, pins.Upstream.ArchiveURL, ferr)
		}
		asum := sha256.Sum256(archive)
		if hex.EncodeToString(asum[:]) != pins.Upstream.ArchiveSHA256 {
			return nil, fmt.Errorf("upstream archive SHA-256 mismatch (got %s want %s)", hex.EncodeToString(asum[:]), pins.Upstream.ArchiveSHA256)
		}
		res.ArchiveSHA256 = hex.EncodeToString(asum[:])
		if err := os.MkdirAll(filepath.Dir(filepath.Join(workdir, "archives")), 0o755); err != nil {
			return nil, err
		}
		tmpDir := filepath.Join(workdir, "upstream", ".extract-tmp")
		_ = os.RemoveAll(tmpDir)
		if err := reference.ExtractTarGz(archive, tmpDir); err != nil {
			return nil, fmt.Errorf("extract pinned upstream mruby archive: %w", err)
		}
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
		treeHash, terr := reference.TreeSHA256(upstreamRoot)
		if terr != nil {
			return nil, terr
		}
		if treeHash != pins.Upstream.SourceTreeSHA256 {
			_ = os.RemoveAll(upstreamRoot)
			return nil, fmt.Errorf("upstream source tree SHA-256 mismatch (got %s want %s)", treeHash, pins.Upstream.SourceTreeSHA256)
		}
		if err := os.WriteFile(verifiedMarker, []byte(treeHash+"\n"), 0o644); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(upstreamRoot); err != nil {
		return nil, fmt.Errorf("cached external reference workspace missing tree; run rbs-profile cleanup")
	}

	// 3. Apply verified/normalized patches in order.
	appliedMarker := filepath.Join(workdir, ".zilant-f14-patches")
	if marker, merr := os.ReadFile(appliedMarker); merr != nil || strings.TrimSpace(string(marker)) != patchDigest {
		// Reset to a clean verified tree if the cached patch marker drifted.
		if _, serr := os.Stat(upstreamRoot); serr != nil {
			return nil, fmt.Errorf("cached external reference workspace missing tree; run rbs-profile cleanup")
		}
		// Tree must still match upstream hash before applying.
		if treeHash, terr := reference.TreeSHA256(upstreamRoot); terr != nil || treeHash != pins.Upstream.SourceTreeSHA256 {
			return nil, fmt.Errorf("cached external reference workspace drifted from pinned upstream tree; run rbs-profile cleanup")
		}
		for i, p := range pins.PatchSeries {
			normPath := filepath.Join(patchDir, fmt.Sprintf("p%02d.patch", i+1))
			if _, err := os.Stat(normPath); err != nil {
				continue
			}
			if _, _, err := cfg.Runner.Run(ctx, upstreamRoot, nil, "git", "apply", "--check", normPath); err != nil {
				return nil, fmt.Errorf("git apply --check failed for %s (prerequisite: Git and a clean external workspace; try rbs-profile cleanup): %w", p.Name, err)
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
	patchedTree, fileCount, err := treeSHA256WithCount(upstreamRoot)
	if err != nil {
		return nil, err
	}
	if patchedTree != pins.PatchedTreeSHA256 || fileCount != pins.PatchedTreeFiles {
		return nil, fmt.Errorf("patched source tree verification failed (got %s with %d files, want %s with %d files)", patchedTree, fileCount, pins.PatchedTreeSHA256, pins.PatchedTreeFiles)
	}
	res.PatchedTreeSHA256 = patchedTree
	res.PatchedTreeFiles = fileCount
	res.TreeRoot = upstreamRoot
	if cfg.ReferenceBuild {
		buildRoot := filepath.Join(workdir, "build-tree")
		_ = os.RemoveAll(buildRoot)
		if err := copyTree(upstreamRoot, buildRoot); err != nil {
			return nil, fmt.Errorf("copy patched tree for optional reference build: %w", err)
		}
		if _, _, berr := cfg.Runner.Run(ctx, buildRoot, []string{"MRUBY_CONFIG=build_config.rb"}, "rake"); berr != nil {
			return nil, fmt.Errorf("optional reference mruby build failed (prerequisites: Ruby + rake, C toolchain, Git; omit --reference-build for static-only extraction): %w", berr)
		}
		bin := filepath.Join(buildRoot, "build", "host", "bin", mrubyReferenceBinaryName())
		if info, err := os.Stat(bin); err != nil || info.IsDir() {
			return nil, fmt.Errorf("optional reference build did not produce %s (prerequisites: Ruby + rake, C toolchain)", bin)
		}
		res.BuildStatus = "reference-build completed in isolated external build tree"
		// Optional reference enumeration harness: run only the upstream mRuby
		// reference binary built above in the external workspace. It never runs
		// DragonRuby, project code, or SDK binaries.
		enumOut, enumErr, rerr := cfg.Runner.Run(ctx, buildRoot, nil, bin, "-e", referenceEnumerationScript())
		if rerr != nil {
			return nil, fmt.Errorf("optional reference enumeration failed (built mruby could not execute enumeration script): %w: %s", rerr, strings.TrimSpace(string(enumErr)))
		}
		report, perr := parseReferenceEnumeration(enumOut)
		if perr != nil {
			return nil, fmt.Errorf("optional reference enumeration parse: %w", perr)
		}
		reportPath := filepath.Join(workdir, "reference-enumeration.json")
		rb, jerr := json.MarshalIndent(report, "", "  ")
		if jerr != nil {
			return nil, jerr
		}
		if err := os.WriteFile(reportPath, append(rb, '\n'), 0o644); err != nil {
			return nil, err
		}
		res.ReferenceEnumerationPath = reportPath
		res.ReferenceEnumerationClasses = len(report.Modules)
		res.ReferenceEnumerationMethods = len(report.Methods)
	} else {
		res.BuildStatus = "skipped (static extraction selected)"
	}
	return res, nil
}

func referenceEnumerationScript() string {
	return `begin
  ObjectSpace.each_object(Module) do |m|
    name = m.to_s
    next if name.nil? || name == ""
    puts "F14MODULE\t#{name}\t#{m.class == Module ? "module" : "class"}"
    if m.respond_to?(:instance_methods)
      m.instance_methods(false).each { |meth| puts "F14METHOD\t#{name}##{meth}" }
    end
    if m.respond_to?(:singleton_methods)
      m.singleton_methods(false).each { |meth| puts "F14SMETHOD\t#{name}.#{meth}" }
    end
  end
rescue => e
  puts "F14ERROR\t#{e.class}"
end`
}

type referenceEnumerationReport struct {
	SchemaVersion int      `json:"schemaVersion"`
	Modules       []string `json:"modules"`
	Methods       []string `json:"methods"`
	Provenance    []string `json:"provenance"`
}

func parseReferenceEnumeration(raw []byte) (*referenceEnumerationReport, error) {
	modules := map[string]bool{}
	methods := map[string]bool{}
	moduleSeen := false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		switch parts[0] {
		case "F14ERROR":
			return nil, fmt.Errorf("reference enumeration script error: %s", strings.Join(parts[1:], " "))
		case "F14MODULE":
			if len(parts) < 2 || parts[1] == "" {
				return nil, fmt.Errorf("malformed F14MODULE line")
			}
			moduleSeen = true
			modules[parts[1]] = true
		case "F14METHOD", "F14SMETHOD":
			if len(parts) < 2 || parts[1] == "" {
				return nil, fmt.Errorf("malformed %s line", parts[0])
			}
			methods[parts[1]] = true
		}
	}
	if !moduleSeen {
		return nil, fmt.Errorf("reference enumeration produced no module/class entries")
	}
	rep := &referenceEnumerationReport{SchemaVersion: 1, Provenance: []string{"optional maintainer reference-build enumeration in external workspace; sanitized derived IDs only"}}
	for m := range modules {
		rep.Modules = append(rep.Modules, m)
	}
	for m := range methods {
		rep.Methods = append(rep.Methods, m)
	}
	sort.Strings(rep.Modules)
	sort.Strings(rep.Methods)
	return rep, nil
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

func patchBody(data []byte) []byte {
	idx := bytes.Index(data, []byte("diff --git "))
	if idx < 0 {
		return data
	}
	return data[idx:]
}

func parsePatchTouchedPaths(raw []byte) []string {
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		var rel string
		switch {
		case strings.HasPrefix(line, "diff --git a/"):
			parts := strings.Fields(line)
			if len(parts) >= 4 {
				rel = strings.TrimPrefix(parts[2], "a/")
				if fields := strings.SplitN(line, " b/", 2); len(fields) == 2 {
					rel = fields[1]
				}
			}
		case strings.HasPrefix(line, "+++ b/"):
			rel = strings.TrimPrefix(line, "+++ b/")
		case strings.HasPrefix(line, "--- a/"):
			rel = strings.TrimPrefix(line, "--- a/")
		}
		if rel == "" || rel == "/dev/null" {
			continue
		}
		rel = strings.TrimPrefix(rel, "mruby/")
		rel = filepath.ToSlash(filepath.Clean(rel))
		if rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	return out
}

func appendUnique(xs []string, v string) []string {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

func treeSHA256WithCount(root string) (string, int, error) {
	// reference.TreeSHA256 excludes .verified markers and returns sorted hash.
	hash, err := reference.TreeSHA256(root)
	if err != nil {
		return "", 0, err
	}
	count := 0
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if d.Name() == ".git" && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		if filepath.ToSlash(rel) == ".verified" {
			return nil
		}
		count++
		return nil
	})
	return hash, count, err
}

// CopyTree copies a small tree (used only in tests/fixtures). It rejects
// symlinks and paths escaping root.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in fixture tree: %s", rel)
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, b, 0o644)
	})
}
