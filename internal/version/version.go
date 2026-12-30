// Package version implements DragonRuby's canonical dotted-numeric version grammar.
package version

import (
	"fmt"
	"strconv"
	"strings"
)

type Version struct {
	Raw   string
	Parts []int
}

// Parse trims surrounding whitespace/newline and requires strict dotted numeric
// form with ASCII decimal components and no leading zeros (except "0").
func Parse(raw string) (Version, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Version{}, fmt.Errorf("empty or whitespace-only version")
	}
	if strings.HasPrefix(trimmed, "v") || strings.HasPrefix(trimmed, "V") {
		return Version{}, fmt.Errorf("leading v prefix is not allowed")
	}
	if strings.ContainsAny(trimmed, "-+") {
		return Version{}, fmt.Errorf("prerelease or build suffix is not allowed")
	}
	for _, r := range trimmed {
		if !((r >= '0' && r <= '9') || r == '.') {
			return Version{}, fmt.Errorf("invalid character in version")
		}
	}
	partsStr := strings.Split(trimmed, ".")
	if len(partsStr) == 0 {
		return Version{}, fmt.Errorf("missing version components")
	}
	parts := make([]int, 0, len(partsStr))
	for _, p := range partsStr {
		if p == "" {
			return Version{}, fmt.Errorf("empty version component")
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return Version{}, fmt.Errorf("invalid character in version")
			}
		}
		if len(p) > 1 && p[0] == '0' {
			return Version{}, fmt.Errorf("leading zero in version component")
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, fmt.Errorf("invalid version component")
		}
		parts = append(parts, n)
	}
	return Version{Raw: trimmed, Parts: parts}, nil
}

// Compare returns -1, 0, or 1 using numeric component comparison with missing
// trailing components treated as zero.
func (v Version) Compare(o Version) int {
	n := len(v.Parts)
	if len(o.Parts) > n {
		n = len(o.Parts)
	}
	for i := 0; i < n; i++ {
		a, b := 0, 0
		if i < len(v.Parts) {
			a = v.Parts[i]
		}
		if i < len(o.Parts) {
			b = o.Parts[i]
		}
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
	}
	return 0
}

func (v Version) Equal(o Version) bool { return v.Compare(o) == 0 }
func (v Version) String() string       { return v.Raw }
