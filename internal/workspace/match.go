package workspace

import (
	"path"
	"strings"
)

// ValidateGlobPattern validates supported glob syntax for configuration
// patterns (no braces/tilde/env expansion; rejects malformed character classes).
func ValidateGlobPattern(pattern string) error {
	if pattern == "" {
		return &TargetError{Message: "empty pattern"}
	}
	p := pattern
	if strings.HasPrefix(p, "!") {
		p = p[1:]
	}
	if strings.HasPrefix(p, "/") {
		p = p[1:]
	}
	if strings.HasSuffix(p, "/") {
		p = p[:len(p)-1]
	}
	if p == "" {
		return &TargetError{Message: "empty pattern"}
	}
	if strings.ContainsRune(p, 0) {
		return &TargetError{Message: "pattern contains NUL"}
	}
	if strings.HasPrefix(p, "~") {
		return &TargetError{Message: "tilde expansion is not supported"}
	}
	if strings.Contains(p, "\\") {
		p = strings.ReplaceAll(p, "\\", "/")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "**" {
			continue
		}
		if strings.HasPrefix(seg, "{") || strings.HasSuffix(seg, "}") || strings.Contains(seg, "{") && strings.Contains(seg, "}") {
			return &TargetError{Message: "brace expansion is not supported"}
		}
		// path.Match validates character classes and escapes; use a literal probe.
		if _, err := path.Match(normalizeClassNegation(seg), "probe"); err != nil {
			return &TargetError{Message: "malformed glob segment"}
		}
	}
	return nil
}

// MatchGlob matches a canonical relative path against a Zilant/F03 glob pattern.
// Supported syntax: *, ?, [...], and ** whole-directory segments. Wildcard
// segments do not match a leading-dot path segment unless the pattern segment
// begins with '.'. Matching is case-sensitive and never invokes a shell.
func MatchGlob(pattern, rel string) bool {
	p := CanonicalizeRelative(pattern)
	r := CanonicalizeRelative(rel)
	if p == "" {
		return r == ""
	}
	return matchGlobSegments(strings.Split(p, "/"), strings.Split(r, "/"))
}

func matchGlobSegments(pat, pathSegs []string) bool {
	if len(pat) == 0 {
		return len(pathSegs) == 0
	}
	if pat[0] == "**" {
		if len(pat) == 1 {
			// A trailing '/**' matches contents beneath the parent, not the
			// parent directory itself, and wildcard segments skip dot segments.
			if len(pathSegs) == 0 {
				return false
			}
			for _, seg := range pathSegs {
				if strings.HasPrefix(seg, ".") {
					return false
				}
			}
			return true
		}
		if matchGlobSegments(pat[1:], pathSegs) {
			return true
		}
		if len(pathSegs) > 0 {
			// '**' is a wildcard segment and does not consume dot segments.
			if strings.HasPrefix(pathSegs[0], ".") {
				return false
			}
			return matchGlobSegments(pat, pathSegs[1:])
		}
		return false
	}
	if len(pathSegs) == 0 {
		return false
	}
	if !matchGlobSegment(pat[0], pathSegs[0]) {
		return false
	}
	return matchGlobSegments(pat[1:], pathSegs[1:])
}

func matchGlobSegment(pat, seg string) bool {
	if strings.HasPrefix(seg, ".") && !strings.HasPrefix(pat, ".") {
		return false
	}
	ok, err := path.Match(normalizeClassNegation(pat), seg)
	if err != nil {
		return false
	}
	return ok
}

func normalizeClassNegation(pat string) string {
	// Gitignore/path conventions often use [!...] for negated classes while
	// Go's path.Match expects [^...]. Translate without touching escaped chars.
	if !strings.Contains(pat, "[!") {
		return pat
	}
	var b strings.Builder
	for i := 0; i < len(pat); i++ {
		if pat[i] == '[' && i+1 < len(pat) && pat[i+1] == '!' {
			b.WriteString("[^")
			i++
			continue
		}
		if pat[i] == '\\' && i+1 < len(pat) {
			b.WriteByte(pat[i])
			b.WriteByte(pat[i+1])
			i++
			continue
		}
		b.WriteByte(pat[i])
	}
	return b.String()
}

// IgnoreRule is one gitignore-style pattern with its base directory.
type IgnoreRule struct {
	Base     string // canonical root-relative directory ("" or "sub/dir")
	Pattern  string // normalized pattern after comment/negation/anchor handling
	Negated  bool
	DirOnly  bool
	Anchored bool
	Source   string
	Line     int
}

// IgnoreSet evaluates nested .gitignore-style rules with last-match-wins semantics.
type IgnoreSet struct {
	Rules []IgnoreRule
}

// ParseIgnore parses gitignore-style lines for a base directory relative to scope root.
func ParseIgnore(base, sourceName string, data []byte) []IgnoreRule {
	base = CanonicalizeRelative(base)
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var rules []IgnoreRule
	for i, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		if line == "" || line[0] == '#' {
			continue
		}
		line = trimUnescapedTrailingSpaces(line)
		if line == "" {
			continue
		}
		rule := IgnoreRule{Base: base, Source: sourceName, Line: i + 1}
		if line[0] == '!' {
			rule.Negated = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\!`) {
			line = line[1:]
		} else if strings.HasPrefix(line, `\#`) {
			line = line[1:]
		}
		if strings.HasPrefix(line, "/") {
			rule.Anchored = true
			line = strings.TrimPrefix(line, "/")
		}
		if strings.HasSuffix(line, "/") {
			rule.DirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		line = unescapeIgnore(line)
		rule.Pattern = line
		if line != "" {
			rules = append(rules, rule)
		}
	}
	return rules
}

func trimUnescapedTrailingSpaces(s string) string {
	// Remove trailing spaces not preceded by an odd number of backslashes.
	for len(s) > 0 && s[len(s)-1] == ' ' {
		backslashes := 0
		for i := len(s) - 2; i >= 0 && s[i] == '\\'; i-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			break
		}
		s = s[:len(s)-1]
	}
	return s
}

func unescapeIgnore(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			next := s[i+1]
			switch next {
			case '#', '!', ' ', '\\':
				b.WriteByte(next)
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

var _ = path.Base

// Match returns the effective last-match-wins result and matched rule.
// Per gitignore semantics, a file under an excluded parent directory cannot be
// re-included by a negation rule unless the parent directory itself is no longer
// excluded.
func (s IgnoreSet) Match(rel string, isDir bool) (matched bool, rule IgnoreRule) {
	c := CanonicalizeRelative(rel)
	if c == "" {
		return false, IgnoreRule{}
	}
	segs := strings.Split(c, "/")
	for i := 1; i < len(segs); i++ {
		anc := strings.Join(segs[:i], "/")
		if m, r := s.matchDirect(anc, true); m {
			return true, r
		}
	}
	return s.matchDirect(c, isDir)
}

func (s IgnoreSet) matchDirect(c string, isDir bool) (bool, IgnoreRule) {
	found := false
	var rule IgnoreRule
	for _, r := range s.Rules {
		if r.matchDirect(c, isDir) {
			found = !r.Negated
			rule = r
		}
	}
	return found, rule
}

// MatchInfo returns match status plus detailed rule info (pattern/source/line).
func (s IgnoreSet) MatchInfo(rel string, isDir bool) (bool, IgnoreRule) {
	return s.Match(rel, isDir)
}

func (r IgnoreRule) match(rel string, isDir bool) bool {
	return r.matchDirect(CanonicalizeRelative(rel), isDir)
}

// matchDirect evaluates a rule against rel itself (not ancestors); IgnoreSet.Match
// evaluates ancestor directories separately to implement parent exclusion.
func (r IgnoreRule) matchDirect(rel string, isDir bool) bool {
	if rel == "" {
		return false
	}
	if r.Base != "" {
		if rel == r.Base {
			return false
		}
		if !strings.HasPrefix(rel, r.Base+"/") {
			return false
		}
		rel = strings.TrimPrefix(rel, r.Base+"/")
	}
	if r.DirOnly && !isDir {
		return false
	}
	return r.matchPath(rel)
}

func (r IgnoreRule) matchPath(rel string) bool {
	pat := r.Pattern
	if pat == "" {
		return false
	}
	if !strings.Contains(pat, "/") && !r.Anchored {
		// Basename pattern matches at any depth.
		seg := path.Base(rel)
		ok, err := path.Match(normalizeClassNegation(pat), seg)
		if err != nil {
			return false
		}
		if ok {
			return true
		}
		if strings.Contains(pat, "**") {
			return MatchGlob(pat, rel)
		}
		return false
	}
	return MatchGlob(pat, rel)
}

// CouldMatchDescendant reports whether a pattern could possibly match rel or a
// descendant path; used to decide whether traversal may enter an ignored directory.
func (r IgnoreRule) CouldMatchDescendant(rel string) bool {
	if r.Negated {
		return false
	}
	pat := r.Pattern
	if pat == "" {
		return false
	}
	if r.Base != "" {
		if rel == r.Base {
			return true
		}
		if !strings.HasPrefix(rel, r.Base+"/") {
			return false
		}
		rel = strings.TrimPrefix(rel, r.Base+"/")
		pat = strings.TrimPrefix(pat, r.Base+"/")
	}
	if r.matchPath(rel) {
		return true
	}
	if !strings.Contains(pat, "/") {
		// A basename pattern can match at any depth under rel.
		return true
	}
	// Literal prefix before wildcard can be compared with rel path segments.
	patSegs := strings.Split(pat, "/")
	relSegs := strings.Split(rel, "/")
	for i := 0; i < len(patSegs) && i < len(relSegs); i++ {
		if patSegs[i] == "**" {
			return true
		}
		if strings.ContainsAny(patSegs[i], "*?[") {
			return true
		}
		if patSegs[i] != relSegs[i] {
			if i == len(relSegs)-1 {
				return false
			}
			return false
		}
	}
	return true
}

// IgnoreSetCouldInclude reports whether any include rule might match under rel.
func (s IgnoreSet) CouldInclude(rel string, isDir bool) bool {
	for _, r := range s.Rules {
		if r.Negated {
			continue
		}
		if r.match(CanonicalizeRelative(rel), isDir) || (isDir && r.CouldMatchDescendant(CanonicalizeRelative(rel))) {
			return true
		}
	}
	return false
}
