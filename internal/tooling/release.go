package tooling

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	zbuildinfo "github.com/asimmons91/zilant/internal/buildinfo"
)

type Target struct {
	GOOS   string
	GOARCH string
}

var ReleaseTargets = []Target{
	{GOOS: "linux", GOARCH: "amd64"},
	{GOOS: "linux", GOARCH: "arm64"},
	{GOOS: "darwin", GOARCH: "arm64"},
	{GOOS: "darwin", GOARCH: "amd64"},
	{GOOS: "windows", GOARCH: "amd64"},
}

var strictTagRe = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var strictVersionRe = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var versionHeadingRe = regexp.MustCompile(`^## \[([0-9]+\.[0-9]+\.[0-9]+)\] - ([0-9]{4}-[0-9]{2}-[0-9]{2})$`)
var unreleasedHeading = "## [Unreleased]"

// ParseReleaseTag validates strict SemVer 2.0 stable tags vMAJOR.MINOR.PATCH.
func ParseReleaseTag(tag string) (string, error) {
	m := strictTagRe.FindStringSubmatch(tag)
	if m == nil {
		return "", fmt.Errorf("release tag %q must be strict stable SemVer vMAJOR.MINOR.PATCH", tag)
	}
	return m[1] + "." + m[2] + "." + m[3], nil
}

func ValidateVersion(version string) error {
	if !strictVersionRe.MatchString(version) {
		return fmt.Errorf("version %q must be strict stable SemVer MAJOR.MINOR.PATCH", version)
	}
	return nil
}

func ArchiveName(version string, t Target) string {
	ext := ".tar.gz"
	if t.GOOS == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("zilant_%s_%s_%s%s", version, t.GOOS, t.GOARCH, ext)
}

func ChecksumFileName(version string) string {
	return fmt.Sprintf("zilant_%s_checksums.txt", version)
}

func BinaryName(t Target) string {
	if t.GOOS == "windows" {
		return "zilant.exe"
	}
	return "zilant"
}

// ChangelogSection represents one parsed Keep-a-Changelog section.
type ChangelogSection struct {
	Version    string
	Date       string
	Unreleased bool
	Body       string
}

// ParseChangelog parses Keep-a-Changelog headings and validates ordering.
func ParseChangelog(data []byte) ([]ChangelogSection, error) {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n"), "\n")
	type acc struct {
		version    string
		date       string
		unreleased bool
		lines      []string
	}
	var accs []acc
	var curAcc *acc
	flushAcc := func() {
		if curAcc != nil {
			accs = append(accs, *curAcc)
			curAcc = nil
		}
	}
	for i, line := range lines {
		if strings.HasPrefix(line, "## ") || line == "##" {
			flushAcc()
			if line == unreleasedHeading {
				curAcc = &acc{unreleased: true}
				continue
			}
			m := versionHeadingRe.FindStringSubmatch(line)
			if m == nil {
				return nil, fmt.Errorf("changelog line %d: invalid heading %q (expected ## [Unreleased] or ## [X.Y.Z] - YYYY-MM-DD)", i+1, line)
			}
			if _, err := time.Parse("2006-01-02", m[2]); err != nil {
				return nil, fmt.Errorf("changelog line %d: invalid release date %q", i+1, m[2])
			}
			curAcc = &acc{version: m[1], date: m[2]}
			continue
		}
		if curAcc != nil {
			curAcc.lines = append(curAcc.lines, line)
		}
	}
	flushAcc()
	if len(accs) == 0 {
		return nil, fmt.Errorf("changelog has no release sections")
	}
	var out []ChangelogSection
	seenVersions := map[string]bool{}
	for idx, a := range accs {
		sec := ChangelogSection{Version: a.version, Date: a.date, Unreleased: a.unreleased}
		var bodyLines []string
		for _, l := range a.lines {
			bodyLines = append(bodyLines, l)
		}
		sec.Body = strings.TrimSpace(strings.Join(bodyLines, "\n"))
		if a.unreleased {
			if idx != 0 {
				return nil, fmt.Errorf("changelog [Unreleased] must be first")
			}
		} else {
			if seenVersions[sec.Version] {
				return nil, fmt.Errorf("duplicate changelog version %q", sec.Version)
			}
			seenVersions[sec.Version] = true
		}
		out = append(out, sec)
	}
	// Newest-first order among released versions (by semantic components).
	var prev string
	for _, sec := range out {
		if sec.Unreleased {
			continue
		}
		if prev != "" {
			if compareSemver(sec.Version, prev) >= 0 {
				return nil, fmt.Errorf("changelog sections must be newest-first (%s after %s)", sec.Version, prev)
			}
		}
		prev = sec.Version
	}
	return out, nil
}

func compareSemver(a, b string) int {
	parse := func(s string) [3]int {
		parts := strings.Split(s, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	aa, bb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if aa[i] < bb[i] {
			return -1
		}
		if aa[i] > bb[i] {
			return 1
		}
	}
	return 0
}

// ExtractChangelogSection returns the non-empty changelog section for version.
func ExtractChangelogSection(data []byte, version string) (string, error) {
	if err := ValidateVersion(version); err != nil {
		return "", err
	}
	sections, err := ParseChangelog(data)
	if err != nil {
		return "", err
	}
	for _, s := range sections {
		if s.Version == version {
			if strings.TrimSpace(s.Body) == "" {
				return "", fmt.Errorf("changelog section for %s is empty", version)
			}
			return s.Body + "\n", nil
		}
	}
	return "", fmt.Errorf("changelog has no section for version %s", version)
}

type BuildMeta struct {
	Version   string
	Commit    string
	BuildDate string
	Dirty     bool
}

func escapeLDFlagValue(v string) string {
	if strings.ContainsAny(v, " \t\"'") {
		return strconv.Quote(v)
	}
	return v
}

func BuildLDFlags(meta BuildMeta) string {
	parts := []string{
		"-s", "-w",
		"-X", "github.com/asimmons91/zilant/internal/buildinfo.Version=" + escapeLDFlagValue(meta.Version),
		"-X", "github.com/asimmons91/zilant/internal/buildinfo.Commit=" + escapeLDFlagValue(meta.Commit),
		"-X", "github.com/asimmons91/zilant/internal/buildinfo.BuildDate=" + escapeLDFlagValue(meta.BuildDate),
		"-X", "github.com/asimmons91/zilant/internal/buildinfo.Marker=" + escapeLDFlagValue(zbuildinfo.BuildMarker(meta.Version, meta.Commit, meta.BuildDate)),
	}
	if meta.Dirty {
		parts = append(parts, "-X", "github.com/asimmons91/zilant/internal/buildinfo.Dirty=true")
	}
	return strings.Join(parts, " ")
}

func ResolveBuildEpoch(env map[string]string, commitEpoch int64) int64 {
	if raw, ok := env["SOURCE_DATE_EPOCH"]; ok && strings.TrimSpace(raw) != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && n >= 0 {
			return n
		}
	}
	if commitEpoch > 0 {
		return commitEpoch
	}
	return 0
}

func FormatBuildDate(epoch int64) string {
	if epoch <= 0 {
		return "unknown"
	}
	return time.Unix(epoch, 0).UTC().Format(time.RFC3339)
}

// ArchiveEntry is one flat archive member.
type ArchiveEntry struct {
	Name string
	Data []byte
	Mode fs.FileMode
}

// BuildArchive creates deterministic tar.gz or zip bytes for a target.
func BuildArchive(t Target, entries []ArchiveEntry, epoch int64) ([]byte, error) {
	if epoch < 0 {
		return nil, fmt.Errorf("negative archive epoch")
	}
	mod := time.Unix(epoch, 0).UTC()
	sorted := append([]ArchiveEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	seen := map[string]bool{}
	binName := BinaryName(t)
	for _, e := range sorted {
		if e.Name == "" || strings.Contains(e.Name, "/") || strings.Contains(e.Name, "\\") || seen[e.Name] {
			return nil, fmt.Errorf("invalid or duplicate archive entry %q", e.Name)
		}
		seen[e.Name] = true
		if e.Name != binName && e.Name != "LICENSE" && e.Name != "NOTICE" {
			return nil, fmt.Errorf("unexpected archive entry %q (only %s, LICENSE, NOTICE allowed)", e.Name, binName)
		}
	}
	if !seen[binName] || !seen["LICENSE"] || !seen["NOTICE"] {
		return nil, fmt.Errorf("archive must contain %s, LICENSE, and NOTICE", binName)
	}
	normalized := make([]ArchiveEntry, len(sorted))
	for i, e := range sorted {
		mode := fs.FileMode(0o644)
		if e.Name == binName {
			mode = 0o755
		}
		normalized[i] = ArchiveEntry{Name: e.Name, Data: e.Data, Mode: mode}
	}
	if t.GOOS == "windows" {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, e := range normalized {
			h := &zip.FileHeader{Name: e.Name, Method: zip.Deflate, Modified: mod}
			h.SetMode(e.Mode)
			w, err := zw.CreateHeader(h)
			if err != nil {
				return nil, err
			}
			if _, err := w.Write(e.Data); err != nil {
				return nil, err
			}
		}
		if err := zw.Close(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	gz.Header.ModTime = mod
	gz.Header.OS = 255
	tw := tar.NewWriter(gz)
	for _, e := range normalized {
		hdr := &tar.Header{
			Name: e.Name, Mode: int64(e.Mode.Perm()), Size: int64(len(e.Data)),
			ModTime: mod, Typeflag: tar.TypeReg, Uid: 0, Gid: 0, Uname: "", Gname: "",
			Format: tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(e.Data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ArchiveMembers inspects an archive's flat members (name, mode, data).
type ArchiveMember struct {
	Name    string
	Mode    fs.FileMode
	ModTime time.Time
	Data    []byte
}

func ReadArchive(t Target, data []byte) ([]ArchiveMember, error) {
	if t.GOOS == "windows" {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		var out []ArchiveMember
		for _, f := range zr.File {
			if f.FileInfo().IsDir() ||
				strings.Contains(f.Name, "/") || strings.Contains(f.Name, "\\") || strings.HasPrefix(f.Name, "../") {
				return nil, fmt.Errorf("unexpected archive path %q", f.Name)
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
			out = append(out, ArchiveMember{Name: f.Name, Mode: f.Mode(), ModTime: f.Modified, Data: b})
		}
		return out, nil
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var out []ArchiveMember
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("unexpected archive entry type %v for %q", hdr.Typeflag, hdr.Name)
		}
		if strings.Contains(hdr.Name, "/") || strings.Contains(hdr.Name, "\\") || strings.HasPrefix(hdr.Name, "../") {
			return nil, fmt.Errorf("unexpected archive path %q", hdr.Name)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		out = append(out, ArchiveMember{Name: hdr.Name, Mode: fs.FileMode(hdr.Mode), ModTime: hdr.ModTime, Data: b})
	}
	return out, nil
}

// ValidateArtifactArchive verifies exact naming, member allowlist, required
// docs/binary, permissions, and fixed mtime.
func ValidateArtifactArchive(version string, t Target, archivePath string, epoch int64) error {
	wantName := ArchiveName(version, t)
	if filepath.Base(archivePath) != wantName {
		return fmt.Errorf("artifact name %q does not match expected %q", filepath.Base(archivePath), wantName)
	}
	data, err := os.ReadFile(archivePath)
	if err != nil {
		return err
	}
	members, err := ReadArchive(t, data)
	if err != nil {
		return err
	}
	bin := BinaryName(t)
	seen := map[string]ArchiveMember{}
	for _, m := range members {
		lower := strings.ToLower(m.Name)
		for _, forbidden := range []string{"dragonruby", "sample", "docs/", ".c", ".so", ".dll", ".dylib"} {
			if strings.Contains(lower, forbidden) {
				return fmt.Errorf("archive contains forbidden SDK/source artifact %q", m.Name)
			}
		}
		if m.Name != bin && m.Name != "LICENSE" && m.Name != "NOTICE" {
			return fmt.Errorf("archive contains unexpected file %q", m.Name)
		}
		if _, dup := seen[m.Name]; dup {
			return fmt.Errorf("archive contains duplicate member %q", m.Name)
		}
		if m.Name == bin {
			if m.Mode.Perm()&0o111 == 0 && t.GOOS != "windows" {
				return fmt.Errorf("binary loses executable bit in archive")
			}
		} else if m.Mode.Perm() != 0o644 {
			return fmt.Errorf("doc %q permissions = %o, want 0644", m.Name, m.Mode.Perm())
		}
		if epoch > 0 && !m.ModTime.UTC().Equal(time.Unix(epoch, 0).UTC()) {
			return fmt.Errorf("archive member %q mtime %v is not fixed epoch %v", m.Name, m.ModTime.UTC(), time.Unix(epoch, 0).UTC())
		}
		seen[m.Name] = m
	}
	if _, ok := seen[bin]; !ok {
		return fmt.Errorf("archive missing binary %s", bin)
	}
	if _, ok := seen["LICENSE"]; !ok {
		return fmt.Errorf("archive missing LICENSE")
	}
	if _, ok := seen["NOTICE"]; !ok {
		return fmt.Errorf("archive missing NOTICE")
	}
	return nil
}

// BuildChecksums builds sorted lowercase SHA-256 checksum file bytes.
func BuildChecksums(version string, files map[string][]byte, requireAll bool) (string, []byte, error) {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	if requireAll {
		want := map[string]bool{}
		for _, t := range ReleaseTargets {
			want[ArchiveName(version, t)] = true
		}
		for n := range want {
			if _, ok := files[n]; !ok {
				return "", nil, fmt.Errorf("missing release archive %s", n)
			}
		}
		for n := range files {
			if !want[n] {
				return "", nil, fmt.Errorf("unexpected checksum input %s", n)
			}
		}
	}
	var sb strings.Builder
	for _, n := range names {
		sum := sha256.Sum256(files[n])
		sb.WriteString(hex.EncodeToString(sum[:]) + "  " + n + "\n")
	}
	return ChecksumFileName(version), []byte(sb.String()), nil
}

var checksumLineRe = regexp.MustCompile(`^([0-9a-f]{64})  ([A-Za-z0-9._-]+)$`)

// VerifyChecksumsData validates checksum file syntax/order/coverage/hashes.
func VerifyChecksumsData(version string, checksumData []byte, files map[string][]byte, requireAll bool) error {
	if !strings.HasSuffix(string(checksumData), "\n") {
		return fmt.Errorf("checksum file must end with LF")
	}
	lines := strings.Split(strings.TrimSuffix(string(checksumData), "\n"), "\n")
	prev := ""
	seen := map[string]bool{}
	for _, line := range lines {
		if !strings.HasSuffix(line, "") || strings.Contains(line, "\r") {
			return fmt.Errorf("checksum line contains CR")
		}
		m := checksumLineRe.FindStringSubmatch(line)
		if m == nil {
			return fmt.Errorf("invalid checksum line %q", line)
		}
		if m[1] != strings.ToLower(m[1]) {
			return fmt.Errorf("checksum hash must be lowercase")
		}
		if prev != "" && m[2] <= prev {
			return fmt.Errorf("checksum lines not sorted/unique")
		}
		prev = m[2]
		if seen[m[2]] {
			return fmt.Errorf("duplicate checksum entry %s", m[2])
		}
		seen[m[2]] = true
		data, ok := files[m[2]]
		if !ok {
			return fmt.Errorf("checksum references missing file %s", m[2])
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != m[1] {
			return fmt.Errorf("checksum mismatch for %s", m[2])
		}
	}
	if requireAll {
		for _, t := range ReleaseTargets {
			name := ArchiveName(version, t)
			if !seen[name] {
				return fmt.Errorf("checksum file missing %s", name)
			}
		}
	}
	return nil
}

// VerifyReleaseDirChecksums reads artifacts from dir and verifies checksums.
func VerifyReleaseDirChecksums(version, dir string, requireAll bool) error {
	checksumPath := filepath.Join(dir, ChecksumFileName(version))
	data, err := os.ReadFile(checksumPath)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == ChecksumFileName(version) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		files[e.Name()] = b
	}
	return VerifyChecksumsData(version, data, files, requireAll)
}

// BuildTarget compiles cmd/zilant for one target with reproducible flags.
func BuildTarget(ctx context.Context, runner Runner, repoDir string, t Target, meta BuildMeta, outPath string) error {
	if runner == nil {
		runner = ExecRunner{}
	}
	if err := ValidateVersion(meta.Version); err != nil && !strings.HasPrefix(meta.Version, "0.0.0-dev") {
		return err
	}
	env := []string{
		"CGO_ENABLED=0", "GOOS=" + t.GOOS, "GOARCH=" + t.GOARCH,
		"GOTOOLCHAIN=local", "GOFLAGS=",
	}
	args := []string{"build", "-trimpath", "-buildvcs=false", "-ldflags", BuildLDFlags(meta), "-o", outPath, "./cmd/zilant"}
	_, stderr, err := runner.Run(ctx, repoDir, env, "go", args...)
	if err != nil {
		return fmt.Errorf("build %s/%s: %w: %s", t.GOOS, t.GOARCH, err, strings.TrimSpace(string(stderr)))
	}
	return nil
}

// VerifyBinaryBuildInfo checks injected version/commit/go metadata and pure-Go flags.
func VerifyBinaryBuildInfo(data []byte, t Target, meta BuildMeta) error {
	bi, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("read embedded build info: %w", err)
	}
	if bi.GoVersion == "" {
		return fmt.Errorf("binary build info missing Go version")
	}
	settings := map[string]string{}
	for _, s := range bi.Settings {
		settings[s.Key] = s.Value
	}
	if settings["CGO_ENABLED"] != "0" {
		return fmt.Errorf("binary CGO_ENABLED=%q, want 0", settings["CGO_ENABLED"])
	}
	if settings["GOOS"] != t.GOOS || settings["GOARCH"] != t.GOARCH {
		return fmt.Errorf("binary platform %s/%s, want %s/%s", settings["GOOS"], settings["GOARCH"], t.GOOS, t.GOARCH)
	}
	if settings["-trimpath"] != "true" {
		return fmt.Errorf("binary missing -trimpath")
	}
	// Go build info does not record -X variable values; verify the complete
	// injected marker string bytes for cross-platform artifacts.
	marker := zbuildinfo.BuildMarker(meta.Version, meta.Commit, meta.BuildDate)
	if !bytes.Contains(data, []byte(marker)) {
		return fmt.Errorf("binary missing exact injected build marker %q", marker)
	}
	return nil
}

// ExtractBuildMarker scans a binary for the injected build marker for version
// and returns its commit/build-date fields. It is used by verification commands
// when metadata flags are not supplied; callers validating against expected
// metadata should still pass an explicit BuildMeta to VerifyBinaryBuildInfo.
func ExtractBuildMarker(data []byte, version string) (commit, buildDate string, ok bool) {
	prefix := []byte("zilant-buildmeta:" + version + "|")
	idx := bytes.Index(data, prefix)
	if idx < 0 {
		return "", "", false
	}
	rest := data[idx+len(prefix):]
	if len(rest) > 256 {
		rest = rest[:256]
	}
	end := 0
	for end < len(rest) && rest[end] >= 0x20 && rest[end] <= 0x7e {
		end++
	}
	fields := strings.Split(string(rest[:end]), "|")
	if len(fields) != 2 || fields[0] == "" || fields[1] == "" {
		return "", "", false
	}
	return fields[0], fields[1], true
}

// UnsignedReleaseNotice returns the mandatory unsigned-release labeling text.
func UnsignedReleaseNotice(version string) string {
	return fmt.Sprintf("UNSIGNED RELEASE: zilant %s artifacts are published unsigned. macOS Gatekeeper and Windows SmartScreen may warn about unsigned binaries; Zilant does not claim OS trust or code signing/notarization. Verify the mandatory SHA-256 checksums (%s) before use.", version, ChecksumFileName(version))
}

type ProfileFact struct {
	ProfileID      string
	ReleaseVersion string
	SchemaVersion  int
}

// AssembleReleaseNotes builds release notes from curated changelog + metadata
// facts + checksum/verification/unsigned-status instructions.
func AssembleReleaseNotes(version string, meta BuildMeta, changelogSection string, profiles []ProfileFact, checksumName string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# zilant %s\n\n", version))
	sb.WriteString(strings.TrimSpace(changelogSection) + "\n\n")
	sb.WriteString("## Bundled metadata\n\n")
	if len(profiles) == 0 {
		sb.WriteString("- none\n")
	} else {
		for _, p := range profiles {
			sb.WriteString(fmt.Sprintf("- %s (release %s, metadata schema %d)\n", p.ProfileID, p.ReleaseVersion, p.SchemaVersion))
		}
	}
	sb.WriteString("\n## Build metadata\n\n")
	sb.WriteString(fmt.Sprintf("- version: `%s`\n- commit: `%s`\n- build date: `%s`\n- go: pinned toolchain per repository\n- source: tagged source tree; reproducible `CGO_ENABLED=0 -trimpath` build\n", version, meta.Commit, meta.BuildDate))
	sb.WriteString("\n## Verification\n\n")
	sb.WriteString(fmt.Sprintf("1. Verify all archives with the SHA-256 checksum file `%s` (`sha256sum -c %s` on Linux/macOS or `Get-FileHash` on Windows).\n", checksumName, checksumName))
	sb.WriteString("2. Archives contain a flat layout: `zilant` (`zilant.exe` on Windows), `LICENSE`, and `NOTICE`.\n")
	sb.WriteString("\n" + UnsignedReleaseNotice(version) + "\n")
	return sb.String()
}

func ValidateReleaseNotes(version, notes string) error {
	if !strings.Contains(notes, "UNSIGNED") || !strings.Contains(notes, "SHA-256") {
		return fmt.Errorf("release notes missing unsigned-release/checksum labeling")
	}
	if !strings.Contains(notes, ChecksumFileName(version)) {
		return fmt.Errorf("release notes missing checksum filename %s", ChecksumFileName(version))
	}
	if !strings.Contains(notes, version) {
		return fmt.Errorf("release notes missing version %s", version)
	}
	return nil
}

// ValidateRequiredCIJSON validates GitHub check-runs JSON for the named
// required CI jobs on the release commit. Unrelated/optional check runs (such
// as the release workflow itself) are ignored.
func ValidateRequiredCIJSON(data []byte, commit string) error {
	type checkRun struct {
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		HeadSHA    string `json:"head_sha"`
	}
	var payload struct {
		CheckRuns []checkRun `json:"check_runs"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("decode check-runs: %w", err)
	}
	if len(payload.CheckRuns) == 0 {
		return fmt.Errorf("no check runs found for commit")
	}
	required := []string{
		"format-vet-policy",
		"release-snapshot",
		"fuzz-smoke",
		"bench-smoke",
		"test (ubuntu-24.04 amd64)",
		"test (ubuntu-24.04-arm arm64)",
		"test (macos-15 arm64)",
		"test (macos-15-intel amd64)",
		"test (windows-2022 amd64)",
	}
	matchesCommit := func(cr checkRun) bool {
		return commit == "" || cr.HeadSHA == "" || cr.HeadSHA == commit
	}
	nameMatches := func(actual, required string) bool {
		return actual == required || strings.HasSuffix(actual, " / "+required)
	}
	for _, req := range required {
		found := false
		var pending *checkRun
		for i := range payload.CheckRuns {
			cr := payload.CheckRuns[i]
			if !matchesCommit(cr) || !nameMatches(cr.Name, req) {
				continue
			}
			found = true
			if cr.Status == "completed" && cr.Conclusion == "success" {
				pending = nil
				break
			}
			if pending == nil {
				copyCR := cr
				pending = &copyCR
			}
		}
		if !found {
			return fmt.Errorf("missing required CI job %q", req)
		}
		if pending != nil {
			if pending.Status != "completed" {
				return fmt.Errorf("required check %q is not completed (status=%s)", pending.Name, pending.Status)
			}
			return fmt.Errorf("required check %q did not succeed (%s)", pending.Name, pending.Conclusion)
		}
	}
	return nil
}

// VerifyRequiredCI queries GitHub check-runs through the GitHub CLI.
func VerifyRequiredCI(ctx context.Context, runner Runner, repo, commit string) error {
	if runner == nil {
		runner = ExecRunner{}
	}
	out, stderr, err := runner.Run(ctx, "", nil, "gh", "api", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", repo, commit))
	if err != nil {
		return fmt.Errorf("query release commit check-runs: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	return ValidateRequiredCIJSON(out, commit)
}

type PreflightInput struct {
	Tag            string
	Version        string
	Commit         string
	ExpectedCommit string
	Clean          bool
	CIConfirmed    bool
	RequireCI      bool
	Changelog      []byte
}

// Preflight validates release tag/version/changelog/commit/CI agreement.
func Preflight(in PreflightInput) (string, error) {
	ver, err := ParseReleaseTag(in.Tag)
	if err != nil {
		return "", err
	}
	if in.Version != "" && in.Version != ver {
		return "", fmt.Errorf("injected version %q does not match tag %q", in.Version, in.Tag)
	}
	if strings.TrimSpace(in.Commit) == "" {
		return "", fmt.Errorf("release commit is required")
	}
	if !in.Clean {
		return "", fmt.Errorf("release worktree is not clean")
	}
	if in.RequireCI && !in.CIConfirmed {
		return "", fmt.Errorf("required CI status on release commit is not confirmed")
	}
	if in.ExpectedCommit != "" && !strings.HasPrefix(in.Commit, in.ExpectedCommit) && !strings.HasPrefix(in.ExpectedCommit, in.Commit) {
		return "", fmt.Errorf("tag commit %q does not match approved commit %q", in.Commit, in.ExpectedCommit)
	}
	section, err := ExtractChangelogSection(in.Changelog, ver)
	if err != nil {
		return "", err
	}
	return section, nil
}
