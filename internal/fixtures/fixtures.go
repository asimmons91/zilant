// Package fixtures validates committed fixture manifests and provenance.
package fixtures

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type Fixture struct {
	Path     string
	Kind     string
	Source   string
	Revision string
	License  string
	Origin   string
	Purpose  string
}

type Manifest struct {
	SchemaVersion int
	Fixtures      []Fixture
}

var (
	allowedLicenses = map[string]bool{
		"MIT": true, "BSD-2-Clause": true, "BSD-3-Clause": true, "ISC": true,
		"0BSD": true, "Zlib": true, "BSL-1.0": true, "Apache-2.0": true,
		"Unlicense": true, "CC0-1.0": true,
	}
	requiredFields = []string{"path", "kind", "source", "revision", "license", "origin", "purpose"}
)

// ParseManifest parses the restricted fixture-manifest YAML shape (top-level
// schema-version and a fixtures list of flat key/value records). It rejects
// unsupported YAML features rather than guessing.
func ParseManifest(data []byte) (Manifest, error) {
	var m Manifest
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff")))
	lineNo := 0
	inFixtures := false
	var cur *Fixture
	seenTop := map[string]bool{}
	flush := func() error {
		if cur == nil {
			return nil
		}
		m.Fixtures = append(m.Fixtures, *cur)
		cur = nil
		return nil
	}
	for sc.Scan() {
		lineNo++
		raw := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(raw) == "" || strings.HasPrefix(strings.TrimSpace(raw), "#") {
			continue
		}
		trimmed := strings.TrimSpace(raw)
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent == 0 {
			if err := flush(); err != nil {
				return m, err
			}
			colon := strings.IndexByte(trimmed, ':')
			if colon <= 0 {
				return m, fmt.Errorf("manifest line %d: expected top-level key: value", lineNo)
			}
			key := strings.TrimSpace(trimmed[:colon])
			val := strings.TrimSpace(trimmed[colon+1:])
			switch key {
			case "schema-version":
				n, err := strconv.Atoi(unquoteScalar(val))
				if err != nil {
					return m, fmt.Errorf("manifest line %d: invalid schema-version", lineNo)
				}
				m.SchemaVersion = n
				seenTop[key] = true
			case "fixtures":
				if val != "" {
					return m, fmt.Errorf("manifest line %d: fixtures must be a list", lineNo)
				}
				inFixtures = true
				seenTop[key] = true
			default:
				return m, fmt.Errorf("manifest line %d: unknown top-level key %q", lineNo, key)
			}
			continue
		}
		if !inFixtures {
			return m, fmt.Errorf("manifest line %d: indented content outside fixtures", lineNo)
		}
		if strings.HasPrefix(trimmed, "- ") {
			if err := flush(); err != nil {
				return m, err
			}
			cur = &Fixture{}
			rest := strings.TrimSpace(trimmed[2:])
			if err := setField(cur, rest, lineNo); err != nil {
				return m, err
			}
			continue
		}
		if cur == nil {
			return m, fmt.Errorf("manifest line %d: fixture field without list item", lineNo)
		}
		if err := setField(cur, trimmed, lineNo); err != nil {
			return m, err
		}
	}
	if err := sc.Err(); err != nil {
		return m, err
	}
	if err := flush(); err != nil {
		return m, err
	}
	if !seenTop["schema-version"] || !seenTop["fixtures"] {
		return m, fmt.Errorf("manifest must define schema-version and fixtures")
	}
	if m.SchemaVersion != 1 {
		return m, fmt.Errorf("unsupported fixture manifest schema-version %d", m.SchemaVersion)
	}
	return m, nil
}

func setField(f *Fixture, text string, line int) error {
	colon := strings.IndexByte(text, ':')
	if colon <= 0 {
		return fmt.Errorf("manifest line %d: invalid fixture field", line)
	}
	key := strings.TrimSpace(text[:colon])
	val := strings.TrimSpace(text[colon+1:])
	val = unquoteScalar(val)
	switch key {
	case "path":
		f.Path = val
	case "kind":
		f.Kind = val
	case "source":
		f.Source = val
	case "revision":
		if val == "null" || val == "~" || val == "" {
			f.Revision = ""
		} else {
			f.Revision = val
		}
	case "license":
		f.License = val
	case "origin":
		f.Origin = val
	case "purpose":
		f.Purpose = val
	default:
		return fmt.Errorf("manifest line %d: unknown fixture field %q", line, key)
	}
	return nil
}

func unquoteScalar(s string) string {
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

// ValidateManifest validates one manifest and all fixture files under root.
func ValidateManifest(root, manifestPath string) ([]Fixture, error) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	m, err := ParseManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", manifestPath, err)
	}
	root = filepath.Clean(root)
	listed := map[string]bool{}
	seenPath := map[string]bool{}
	for i, f := range m.Fixtures {
		fields := map[string]string{
			"path": f.Path, "kind": f.Kind, "source": f.Source, "revision": f.Revision,
			"license": f.License, "origin": f.Origin, "purpose": f.Purpose,
		}
		for _, req := range requiredFields {
			if req == "revision" {
				continue
			}
			if strings.TrimSpace(fields[req]) == "" {
				return nil, fmt.Errorf("%s fixture %d: missing required field %q", manifestPath, i, req)
			}
		}
		if !allowedLicenses[f.License] {
			return nil, fmt.Errorf("%s fixture %q: license %q is not in the approved fixture allowlist", manifestPath, f.Path, f.License)
		}
		switch f.Source {
		case "original":
			if f.License != "MIT" && f.License != "CC0-1.0" && f.License != "Unlicense" {
				return nil, fmt.Errorf("%s fixture %q: synthesized fixtures must be MIT/CC0/Unlicense", manifestPath, f.Path)
			}
		case "verified-permissive":
			if strings.TrimSpace(f.Revision) == "" {
				return nil, fmt.Errorf("%s fixture %q: verified-permissive imports require revision/attribution provenance", manifestPath, f.Path)
			}
		default:
			return nil, fmt.Errorf("%s fixture %q: unverified fixture source %q", manifestPath, f.Path, f.Source)
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(f.Path)))
		if clean == "." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || strings.Contains(clean, "/../") || strings.Contains(clean, "\\") {
			return nil, fmt.Errorf("%s fixture %q: path escapes fixture root", manifestPath, f.Path)
		}
		lower := strings.ToLower(clean)
		for _, forbidden := range []string{"dragonruby-pro-", "eula", ".so", ".dll", ".dylib", ".exe", "license.key"} {
			if strings.Contains(lower, forbidden) {
				return nil, fmt.Errorf("%s fixture %q: forbidden SDK/binary path pattern %q", manifestPath, f.Path, forbidden)
			}
		}
		if seenPath[clean] {
			return nil, fmt.Errorf("%s fixture %q: duplicate manifest path", manifestPath, f.Path)
		}
		seenPath[clean] = true
		listed[clean] = true
		full := filepath.Join(root, filepath.FromSlash(clean))
		info, statErr := os.Stat(full)
		if statErr != nil || info.IsDir() {
			return nil, fmt.Errorf("%s fixture %q: file missing or not a regular file", manifestPath, f.Path)
		}
		if info.Size() > 2<<20 {
			return nil, fmt.Errorf("%s fixture %q: file exceeds fixture size limit", manifestPath, f.Path)
		}
	}
	// Every file under the fixture root must be manifested (manifest itself excluded).
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || path == manifestPath {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if !listed[rel] {
			return fmt.Errorf("%s: fixture file %q lacks manifest provenance", manifestPath, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return m.Fixtures, nil
}

// ValidateAll validates every testdata/fixtures/*/manifest.yaml under repoRoot.
func ValidateAll(repoRoot string) error {
	base := filepath.Join(repoRoot, "testdata", "fixtures")
	entries, err := os.ReadDir(base)
	if err != nil {
		return fmt.Errorf("read fixture roots: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	found := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		root := filepath.Join(base, e.Name())
		manifest := filepath.Join(root, "manifest.yaml")
		if _, err := os.Stat(manifest); err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("fixture root %s has no manifest.yaml", e.Name())
			}
			return err
		}
		if _, err := ValidateManifest(root, manifest); err != nil {
			return err
		}
		found++
	}
	if found == 0 {
		return fmt.Errorf("no fixture manifests found under %s", base)
	}
	return nil
}

// ManifestPaths returns sorted fixture path strings from a parsed manifest.
func ManifestPaths(m Manifest) []string {
	out := make([]string, 0, len(m.Fixtures))
	for _, f := range m.Fixtures {
		out = append(out, f.Path)
	}
	sort.Strings(out)
	return out
}
