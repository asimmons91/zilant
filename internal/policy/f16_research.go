package policy

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const f16ResearchDir = "docs/research/m3"

var (
	f16RequiredResearchFiles = []string{
		"README.md",
		"load-graph-facts.md",
		"metadata-contract-inventory.md",
		"provider-facts.md",
		"formatter-edge-cases.md",
		"gap-register.md",
		"source-manifest.yaml",
	}
	f16AllowedResearchExt     = map[string]bool{".md": true, ".yaml": true}
	f16DateRe                 = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	f16CommitRe               = regexp.MustCompile(`^[0-9a-f]{40}$`)
	f16GitValueRe             = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	f16HashRe                 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	f16SDKPathRe              = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
	f16SDKCitationRe          = regexp.MustCompile(`\$SDK/([A-Za-z0-9_./-]+)`)
	f16GapIDRe                = regexp.MustCompile(`\bM3-GAP-\d{3}\b`)
	f16LoadFactIDRe           = regexp.MustCompile(`\bM3-LG-\d{3}\b`)
	f16AllowedFixtureLicenses = map[string]bool{
		"MIT": true, "BSD-2-Clause": true, "BSD-3-Clause": true, "ISC": true,
		"0BSD": true, "Zlib": true, "BSL-1.0": true, "Apache-2.0": true,
		"Unlicense": true, "CC0-1.0": true,
	}
)

type f16SourceManifest struct {
	SchemaVersion   int
	Fields          map[string]string
	SDKFileHashes   map[string]string
	RepoFileHashes  map[string]string
	ExternalSources []map[string]string
	ApprovedProbes  []map[string]string
	FixtureSources  []map[string]string
}

var f16RequiredManifestFields = []string{
	"captured", "scope", "branch", "base_commit", "source_kind", "sdk_root",
	"sdk_gitignored", "sdk_release_version", "sdk_build_date", "sdk_git_sha",
	"sdk_platform", "sdk_license_tier_observed",
}

// VerifyF16Research validates the F16 M3 fact-pin research artifacts,
// source manifest/citations, and consolidated gap register offline.
func VerifyF16Research(repoRoot string) error {
	researchDir := filepath.Join(repoRoot, filepath.FromSlash(f16ResearchDir))
	entries, err := os.ReadDir(researchDir)
	if err != nil {
		return fmt.Errorf("F16 M3 research artifacts missing: %w", err)
	}
	present := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("F16 M3 research directory contains unsupported entry %q", e.Name())
		}
		ext := filepath.Ext(e.Name())
		if !f16AllowedResearchExt[ext] {
			return fmt.Errorf("F16 M3 research contains unsupported file type %q (only Markdown/YAML provenance allowed)", e.Name())
		}
		present[e.Name()] = true
		info, err := e.Info()
		if err != nil {
			return err
		}
		if info.Size() == 0 || info.Size() > 1<<20 {
			return fmt.Errorf("F16 M3 research file %q has unexpected size %d", e.Name(), info.Size())
		}
		full := filepath.Join(researchDir, e.Name())
		data, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) {
			return fmt.Errorf("F16 M3 research file %q is not valid UTF-8", e.Name())
		}
		if len(data) >= 4 && isBinaryMagic(data[:4]) {
			return fmt.Errorf("F16 M3 research file %q has binary/executable magic", e.Name())
		}
	}
	for _, name := range f16RequiredResearchFiles {
		if !present[name] {
			return fmt.Errorf("F16 M3 research required artifact missing: %s/%s", f16ResearchDir, name)
		}
	}

	manifestRaw, err := os.ReadFile(filepath.Join(researchDir, "source-manifest.yaml"))
	if err != nil {
		return fmt.Errorf("read F16 source manifest: %w", err)
	}
	manifest, err := parseF16SourceManifest(manifestRaw)
	if err != nil {
		return fmt.Errorf("F16 source-manifest.yaml: %w", err)
	}
	if err := validateF16SourceManifest(repoRoot, manifest); err != nil {
		return fmt.Errorf("F16 source-manifest.yaml: %w", err)
	}

	mdFiles := []string{}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".md") {
			mdFiles = append(mdFiles, filepath.Join(researchDir, e.Name()))
		}
	}
	sort.Strings(mdFiles)
	allDocs := map[string]string{}
	for _, path := range mdFiles {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		allDocs[filepath.Base(path)] = string(b)
	}

	// Every $SDK/<path> citation must map to a hashed SDK file in the manifest.
	for name, text := range allDocs {
		for _, m := range f16SDKCitationRe.FindAllStringSubmatch(text, -1) {
			p := strings.TrimRight(m[1], ".,;:")
			if p == "" || p == "..." || p == "." {
				continue
			}
			if _, ok := manifest.SDKFileHashes[p]; !ok {
				return fmt.Errorf("F16 %s cites $SDK/%s without a source-manifest SHA-256 entry", name, p)
			}
		}
	}

	gapSet, err := validateF16GapRegister(allDocs["gap-register.md"])
	if err != nil {
		return err
	}
	if err := validateF16FactSheets(allDocs, gapSet); err != nil {
		return err
	}

	// Every gap ID referenced by research or requirement docs must be registered.
	citationDirs := []string{
		researchDir,
		filepath.Join(repoRoot, "docs", "requirements"),
	}
	seenGapRefs := map[string]bool{}
	for _, dir := range citationDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			isReq := strings.HasPrefix(e.Name(), "f1") || strings.HasPrefix(e.Name(), "f2") ||
				strings.HasPrefix(e.Name(), "f3") || strings.HasPrefix(e.Name(), "milestone-3-")
			if dir == researchDir || isReq {
				b, err := os.ReadFile(filepath.Join(dir, e.Name()))
				if err != nil {
					return err
				}
				for _, id := range f16GapIDRe.FindAllString(string(b), -1) {
					seenGapRefs[id] = true
					if !gapSet[id] {
						return fmt.Errorf("F16 unknown gap reference %s in %s", id, e.Name())
					}
				}
			}
		}
	}
	if len(seenGapRefs) == 0 {
		return fmt.Errorf("F16 no M3-GAP references found")
	}

	// Traceability support must exist and cover F16-R1..F16-R8.
	tracePath := filepath.Join(repoRoot, "docs", "requirements", "milestone-3-traceability.md")
	traceRaw, err := os.ReadFile(tracePath)
	if err != nil {
		return fmt.Errorf("F16 traceability document missing: %w", err)
	}
	traceText := string(traceRaw)
	for _, token := range []string{
		"F16-R1", "F16-R2", "F16-R3", "F16-R4", "F16-R5", "F16-R6", "F16-R7", "F16-R8",
		"M3-D22", "M3-GAP-001", "M3-GAP-039",
	} {
		if !strings.Contains(traceText, token) {
			return fmt.Errorf("F16 traceability document missing required evidence token %q", token)
		}
	}
	for _, id := range f16GapIDRe.FindAllString(traceText, -1) {
		if !gapSet[id] {
			return fmt.Errorf("F16 traceability document references unknown gap %s", id)
		}
	}
	return nil
}

func parseF16SourceManifest(data []byte) (f16SourceManifest, error) {
	m := f16SourceManifest{
		Fields:         map[string]string{},
		SDKFileHashes:  map[string]string{},
		RepoFileHashes: map[string]string{},
	}
	scalarKeys := map[string]bool{}
	for _, k := range f16RequiredManifestFields {
		scalarKeys[k] = true
	}
	section := ""
	var currentList *[]map[string]string
	var currentItem map[string]string
	flushItem := func() {
		if currentItem != nil && currentList != nil {
			*currentList = append(*currentList, currentItem)
			currentItem = nil
		}
	}
	setScalar := func(key, val string) error {
		val = unquoteYAMLScalar(val)
		if key == "schema-version" {
			n, err := strconv.Atoi(val)
			if err != nil {
				return fmt.Errorf("invalid schema-version %q", val)
			}
			m.SchemaVersion = n
			return nil
		}
		if !scalarKeys[key] {
			return fmt.Errorf("unknown top-level key %q", key)
		}
		m.Fields[key] = val
		return nil
	}
	parseKeyValue := func(text string) (string, string, error) {
		colon := strings.Index(text, ":")
		if colon <= 0 {
			return "", "", fmt.Errorf("expected key: value, got %q", text)
		}
		return strings.TrimSpace(text[:colon]), strings.TrimSpace(text[colon+1:]), nil
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lastHashKey := map[string]string{}
	seenTopKeys := map[string]bool{}
	lineNo := 0
	for sc.Scan() {
		lineNo++
		raw := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(raw) == "" || strings.HasPrefix(strings.TrimSpace(raw), "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		trimmed := strings.TrimSpace(raw)
		if indent == 0 {
			flushItem()
			section = ""
			currentList = nil
			key, val, err := parseKeyValue(trimmed)
			if err != nil {
				return m, fmt.Errorf("line %d: %w", lineNo, err)
			}
			if seenTopKeys[key] {
				return m, fmt.Errorf("line %d: duplicate top-level key %q", lineNo, key)
			}
			seenTopKeys[key] = true
			switch key {
			case "schema-version":
				if err := setScalar(key, val); err != nil {
					return m, fmt.Errorf("line %d: %w", lineNo, err)
				}
			case "sdk_file_hashes", "repo_file_hashes", "external_sources", "approved_probes", "fixture_provenance":
				if val == "[]" {
					section = key + "[]"
					continue
				}
				if val != "" {
					return m, fmt.Errorf("line %d: %s must be a mapping/list or []", lineNo, key)
				}
				section = key
			default:
				if err := setScalar(key, val); err != nil {
					return m, fmt.Errorf("line %d: %w", lineNo, err)
				}
			}
			continue
		}
		if section == "" || strings.HasSuffix(section, "[]") {
			return m, fmt.Errorf("line %d: unexpected indented content", lineNo)
		}
		switch section {
		case "sdk_file_hashes", "repo_file_hashes":
			if indent != 2 {
				return m, fmt.Errorf("line %d: hash mapping entries must be indented two spaces", lineNo)
			}
			key, val, err := parseKeyValue(trimmed)
			if err != nil {
				return m, fmt.Errorf("line %d: %w", lineNo, err)
			}
			if key == "" || val == "" {
				return m, fmt.Errorf("line %d: empty hash path/value", lineNo)
			}
			val = unquoteYAMLScalar(val)
			dest := m.SDKFileHashes
			if section == "repo_file_hashes" {
				dest = m.RepoFileHashes
			}
			if _, exists := dest[key]; exists {
				return m, fmt.Errorf("line %d: duplicate hash path %q", lineNo, key)
			}
			if prev := lastHashKey[section]; prev != "" && key < prev {
				return m, fmt.Errorf("line %d: hash mappings must be sorted deterministically (%q after %q)", lineNo, key, prev)
			}
			lastHashKey[section] = key
			dest[key] = val
		case "external_sources", "approved_probes", "fixture_provenance":
			var dest *[]map[string]string
			switch section {
			case "external_sources":
				dest = &m.ExternalSources
			case "approved_probes":
				dest = &m.ApprovedProbes
			default:
				dest = &m.FixtureSources
			}
			currentList = dest
			if strings.HasPrefix(trimmed, "- ") {
				flushItem()
				currentItem = map[string]string{}
				trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				if trimmed == "" {
					continue
				}
			}
			if currentItem == nil {
				return m, fmt.Errorf("line %d: list field outside entry", lineNo)
			}
			key, val, err := parseKeyValue(trimmed)
			if err != nil {
				return m, fmt.Errorf("line %d: %w", lineNo, err)
			}
			if key == "" {
				return m, fmt.Errorf("line %d: empty list field key", lineNo)
			}
			if _, exists := currentItem[key]; exists {
				return m, fmt.Errorf("line %d: duplicate list field %q", lineNo, key)
			}
			currentItem[key] = unquoteYAMLScalar(val)
		}
	}
	if err := sc.Err(); err != nil {
		return m, err
	}
	flushItem()
	if m.SchemaVersion != 1 {
		return m, fmt.Errorf("unsupported schema-version %d", m.SchemaVersion)
	}
	return m, nil
}

func unquoteYAMLScalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func cleanF16RelativePath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.Contains(p, "\x00") {
		return fmt.Errorf("invalid relative path %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid path segment in %q", p)
		}
	}
	if !f16SDKPathRe.MatchString(p) {
		return fmt.Errorf("invalid path characters in %q", p)
	}
	return nil
}

func validateF16SourceManifest(repoRoot string, m f16SourceManifest) error {
	for _, key := range f16RequiredManifestFields {
		if strings.TrimSpace(m.Fields[key]) == "" {
			return fmt.Errorf("missing required field %q", key)
		}
	}
	if !f16DateRe.MatchString(m.Fields["captured"]) {
		return fmt.Errorf("captured %q is not YYYY-MM-DD", m.Fields["captured"])
	}
	if m.Fields["source_kind"] != "local-dragonruby-sdk" {
		return fmt.Errorf("unexpected source_kind %q", m.Fields["source_kind"])
	}
	if m.Fields["sdk_gitignored"] != "true" {
		return fmt.Errorf("sdk_gitignored must be true")
	}
	if !f16CommitRe.MatchString(m.Fields["base_commit"]) {
		return fmt.Errorf("base_commit must be 40 lowercase hex characters")
	}
	// The pinned SDK VERSION.txt labels its build git value directly; F01's
	// source manifest preserves that 41-hex-character value verbatim.
	if !f16GitValueRe.MatchString(m.Fields["sdk_git_sha"]) {
		return fmt.Errorf("sdk_git_sha must be a lowercase hex git value")
	}
	if err := cleanF16RelativePath(m.Fields["sdk_root"]); err != nil {
		return fmt.Errorf("sdk_root: %w", err)
	}
	if len(m.SDKFileHashes) == 0 || len(m.RepoFileHashes) == 0 {
		return fmt.Errorf("sdk_file_hashes and repo_file_hashes must be non-empty")
	}
	checkHashes := func(kind string, m map[string]string) error {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if err := cleanF16RelativePath(k); err != nil {
				return fmt.Errorf("%s %w", kind, err)
			}
			if !f16HashRe.MatchString(m[k]) {
				return fmt.Errorf("%s %q has invalid SHA-256 %q", kind, k, m[k])
			}
		}
		return nil
	}
	if err := checkHashes("sdk_file_hashes", m.SDKFileHashes); err != nil {
		return err
	}
	if err := checkHashes("repo_file_hashes", m.RepoFileHashes); err != nil {
		return err
	}
	for p, want := range m.RepoFileHashes {
		full := filepath.Join(repoRoot, filepath.FromSlash(p))
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("repo_file_hashes path %q missing or not a regular file", p)
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return fmt.Errorf("repo_file_hashes path %q: %w", p, err)
		}
		got := fmt.Sprintf("%x", sha256.Sum256(data))
		if got != want {
			return fmt.Errorf("repo_file_hashes path %q hash mismatch: manifest %s, actual %s", p, want, got)
		}
	}
	for i, src := range m.ExternalSources {
		for _, key := range []string{"url", "revision", "license", "accessed", "provenance"} {
			if strings.TrimSpace(src[key]) == "" {
				return fmt.Errorf("external_sources[%d] missing %s", i, key)
			}
		}
		if !strings.HasPrefix(src["url"], "https://") && !strings.HasPrefix(src["url"], "http://") {
			return fmt.Errorf("external_sources[%d] invalid url %q", i, src["url"])
		}
		if !f16DateRe.MatchString(src["accessed"]) {
			return fmt.Errorf("external_sources[%d] accessed must be YYYY-MM-DD", i)
		}
	}
	for i, probe := range m.ApprovedProbes {
		for _, key := range []string{"approval", "date", "command", "result", "cleanup"} {
			if strings.TrimSpace(probe[key]) == "" {
				return fmt.Errorf("approved_probes[%d] missing %s", i, key)
			}
		}
	}
	for i, fx := range m.FixtureSources {
		for _, key := range []string{"path", "license", "provenance"} {
			if strings.TrimSpace(fx[key]) == "" {
				return fmt.Errorf("fixture_provenance[%d] missing %s", i, key)
			}
		}
		if !f16AllowedFixtureLicenses[fx["license"]] {
			return fmt.Errorf("fixture_provenance[%d] license %q is not an approved permissive license", i, fx["license"])
		}
		if err := cleanF16RelativePath(fx["path"]); err != nil {
			return fmt.Errorf("fixture_provenance[%d] path: %w", i, err)
		}
		if !strings.HasPrefix(fx["path"], "docs/research/m3/") && !strings.HasPrefix(fx["path"], "testdata/fixtures/") {
			return fmt.Errorf("fixture_provenance[%d] path %q is outside allowed research/fixture locations", i, fx["path"])
		}
		full := filepath.Join(repoRoot, filepath.FromSlash(fx["path"]))
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("fixture_provenance[%d] path %q missing or not a regular file", i, fx["path"])
		}
	}
	return nil
}

func splitMarkdownRow(line string) ([]string, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") {
		return nil, false
	}
	raw := strings.Split(line, "|")
	if len(raw) < 3 {
		return nil, false
	}
	cells := make([]string, 0, len(raw)-2)
	for _, c := range raw[1 : len(raw)-1] {
		cells = append(cells, strings.TrimSpace(c))
	}
	return cells, true
}

func validateF16GapRegister(text string) (map[string]bool, error) {
	if text == "" {
		return nil, fmt.Errorf("F16 gap-register.md missing or empty")
	}
	gaps := map[string]bool{}
	rowCount := 0
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "| M3-GAP-") {
			continue
		}
		cells, ok := splitMarkdownRow(line)
		if !ok || len(cells) != 7 {
			return nil, fmt.Errorf("F16 gap-register row has wrong column count: %q", line)
		}
		id := cells[0]
		if !f16GapIDRe.MatchString(id) || len(id) != len("M3-GAP-000") {
			return nil, fmt.Errorf("F16 gap-register invalid ID %q", id)
		}
		n, err := strconv.Atoi(strings.TrimPrefix(id, "M3-GAP-"))
		if err != nil || n < 1 || n > 39 {
			return nil, fmt.Errorf("F16 gap-register ID %s outside registered M3-GAP-001..M3-GAP-039 range", id)
		}
		if gaps[id] {
			return nil, fmt.Errorf("F16 gap-register duplicate ID %s", id)
		}
		for i, c := range cells {
			if c == "" {
				return nil, fmt.Errorf("F16 gap-register %s empty column %d", id, i+1)
			}
		}
		if !strings.Contains(cells[5], "blocking") && !strings.Contains(cells[5], "deferred") {
			return nil, fmt.Errorf("F16 gap-register %s blocking/deferred column lacks classification", id)
		}
		gaps[id] = true
		rowCount++
	}
	if rowCount == 0 {
		return nil, fmt.Errorf("F16 gap-register has no gap rows")
	}
	for i := 1; i <= 39; i++ {
		id := fmt.Sprintf("M3-GAP-%03d", i)
		if !gaps[id] {
			return nil, fmt.Errorf("F16 gap-register missing required gap %s", id)
		}
	}
	if rowCount != 39 {
		return nil, fmt.Errorf("F16 gap-register has %d rows; expected 39", rowCount)
	}
	return gaps, nil
}

func validateF16FactSheets(docs map[string]string, gaps map[string]bool) error {
	lg, ok := docs["load-graph-facts.md"]
	if !ok {
		return fmt.Errorf("F16 load-graph-facts.md missing")
	}
	indexed := map[string]bool{}
	for _, line := range strings.Split(lg, "\n") {
		cells, ok := splitMarkdownRow(line)
		if !ok || len(cells) != 4 || !strings.HasPrefix(cells[0], "M3-LG-") {
			continue
		}
		if !f16LoadFactIDRe.MatchString(cells[0]) || len(cells[0]) != len("M3-LG-000") {
			return fmt.Errorf("F16 load-graph fact index invalid ID %q", cells[0])
		}
		n, err := strconv.Atoi(strings.TrimPrefix(cells[0], "M3-LG-"))
		if err != nil || n < 1 || n > 40 {
			return fmt.Errorf("F16 load-graph fact ID %s outside M3-LG-001..M3-LG-040 range", cells[0])
		}
		if indexed[cells[0]] {
			return fmt.Errorf("F16 load-graph fact index duplicate ID %s", cells[0])
		}
		if strings.TrimSpace(cells[1]) == "" || strings.TrimSpace(cells[2]) == "" {
			return fmt.Errorf("F16 load-graph fact %s missing status/summary", cells[0])
		}
		src := cells[3]
		if !strings.Contains(src, "$SDK/") && !strings.Contains(src, "docs/") &&
			!strings.Contains(src, "internal/") && !strings.Contains(src, "https://") &&
			!strings.Contains(src, "M3-D") && !strings.Contains(src, "F01-") {
			return fmt.Errorf("F16 load-graph fact %s lacks citation/open marker", cells[0])
		}
		indexed[cells[0]] = true
	}
	for i := 1; i <= 40; i++ {
		id := fmt.Sprintf("M3-LG-%03d", i)
		if !indexed[id] {
			return fmt.Errorf("F16 load-graph fact/citation index missing %s", id)
		}
	}
	if len(indexed) != 40 {
		return fmt.Errorf("F16 load-graph fact/citation index has %d rows; expected 40", len(indexed))
	}
	// The fact sheet must explicitly map/mention gaps M3-GAP-001..006.
	for i := 1; i <= 6; i++ {
		id := fmt.Sprintf("M3-GAP-%03d", i)
		if !strings.Contains(lg, id) {
			return fmt.Errorf("F16 load-graph-facts.md missing %s reference", id)
		}
		if !gaps[id] {
			return fmt.Errorf("F16 load-graph gap %s missing from gap-register", id)
		}
	}
	// Metadata inventory covers M3-GAP-007..019; provider facts 020..029;
	// formatter edge cases 030..039. Ensure coverage and citation markers.
	checkRange := func(file string, start, end int, requiredCitation string) error {
		text, ok := docs[file]
		if !ok || text == "" {
			return fmt.Errorf("F16 %s missing", file)
		}
		if !strings.Contains(text, requiredCitation) {
			return fmt.Errorf("F16 %s lacks required citation/evidence marker %q", file, requiredCitation)
		}
		for i := start; i <= end; i++ {
			id := fmt.Sprintf("M3-GAP-%03d", i)
			if !strings.Contains(text, id) {
				return fmt.Errorf("F16 %s missing gap %s", file, id)
			}
			if !gaps[id] {
				return fmt.Errorf("F16 gap %s missing from gap-register", id)
			}
		}
		return nil
	}
	if err := checkRange("metadata-contract-inventory.md", 7, 19, "internal/metadata/packs/dragonruby-7.25.json"); err != nil {
		return err
	}
	if err := checkRange("provider-facts.md", 20, 29, "docs/research/f01/07-hlsl.md"); err != nil {
		return err
	}
	if err := checkRange("formatter-edge-cases.md", 30, 39, "docs/parser.md"); err != nil {
		return err
	}
	// README index and evidence checklist must reference all key artifacts/gaps.
	readme, ok := docs["README.md"]
	if !ok || readme == "" {
		return fmt.Errorf("F16 README.md missing")
	}
	for _, token := range []string{
		"load-graph-facts.md", "metadata-contract-inventory.md", "provider-facts.md",
		"formatter-edge-cases.md", "gap-register.md", "source-manifest.yaml",
		"F16-R1", "F16-R8", "M3-GAP-001", "M3-GAP-039",
	} {
		if !strings.Contains(readme, token) {
			return fmt.Errorf("F16 README.md missing required index/evidence token %q", token)
		}
	}
	return nil
}
