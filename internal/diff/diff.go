// Package diff renders deterministic unified diffs for F03 formatter output.
package diff

import (
	"fmt"
	"strings"
)

type line struct {
	text  string // line content without '\n' (may retain '\r' for comparison)
	hasNL bool
}

func splitLines(b []byte) []line {
	if len(b) == 0 {
		return nil
	}
	var out []line
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			out = append(out, line{text: string(b[start:i]), hasNL: true})
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, line{text: string(b[start:]), hasNL: false})
	}
	return out
}

func lineEqual(a, b line) bool {
	return a.text == b.text && a.hasNL == b.hasNL
}

type opKind int

const (
	opEqual opKind = iota
	opDelete
	opInsert
)

type op struct {
	kind opKind
	old  line
	new  line
}

// myers computes a shortest edit script (deterministic insertion before deletion
// ordering where ties arise).
func myers(a, b []line) []op {
	n, m := len(a), len(b)
	max := n + m
	if max == 0 {
		return nil
	}
	offset := max
	v := make([]int, 2*max+1)
	trace := make([][]int, 0, max+1)
	for d := 0; d <= max; d++ {
		trace = append(trace, append([]int(nil), v...))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && lineEqual(a[x], b[y]) {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				return backtrack(trace, a, b, offset, d)
			}
		}
	}
	return nil
}

func backtrack(trace [][]int, a, b []line, offset, d int) []op {
	var rev []op
	x, y := len(a), len(b)
	for d > 0 {
		v := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := v[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			rev = append(rev, op{kind: opEqual, old: a[x-1], new: b[y-1]})
			x--
			y--
		}
		if x == prevX {
			// insertion from b
			rev = append(rev, op{kind: opInsert, new: b[y-1]})
			y--
		} else {
			rev = append(rev, op{kind: opDelete, old: a[x-1]})
			x--
		}
		d--
	}
	for x > 0 && y > 0 {
		rev = append(rev, op{kind: opEqual, old: a[x-1], new: b[y-1]})
		x--
		y--
	}
	reverseOps(rev)
	return rev
}

func reverseOps(ops []op) {
	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
}

// Changed reports whether old and new differ bytewise.
func Changed(old, new []byte) bool {
	return string(old) != string(new)
}

// Color roles for unified diff rendering.
type Palette struct {
	Enabled bool
}

func (p Palette) paint(code, s string) string {
	if !p.Enabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// Unified renders a deterministic unified diff with 3 context lines. It returns
// an empty string when old and new are equal.
func Unified(old, new []byte, displayPath string, palette Palette) string {
	if string(old) == string(new) {
		return ""
	}
	a := splitLines(old)
	b := splitLines(new)
	ops := myers(a, b)
	if len(ops) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(palette.paint("1", "--- a/"+displayPath) + "\n")
	sb.WriteString(palette.paint("1", "+++ b/"+displayPath) + "\n")
	const context = 3
	// Identify indices of changed ops.
	n := len(ops)
	i := 0
	for i < n {
		if ops[i].kind == opEqual {
			i++
			continue
		}
		start := i - context
		if start < 0 {
			start = 0
		}
		end := i
		for end < n {
			if ops[end].kind != opEqual {
				end++
				continue
			}
			// Include up to 2*context equal lines only if a change follows.
			eqRun := 0
			j := end
			for j < n && ops[j].kind == opEqual {
				eqRun++
				j++
			}
			if j < n && eqRun <= 2*context {
				end = j
				continue
			}
			break
		}
		trailing := context
		for end < n && trailing > 0 && ops[end].kind == opEqual {
			end++
			trailing--
		}
		// Count old/new lines before start.
		oldBefore, newBefore := 0, 0
		for k := 0; k < start; k++ {
			switch ops[k].kind {
			case opEqual:
				oldBefore++
				newBefore++
			case opDelete:
				oldBefore++
			case opInsert:
				newBefore++
			}
		}
		oldCount, newCount := 0, 0
		for k := start; k < end; k++ {
			switch ops[k].kind {
			case opEqual:
				oldCount++
				newCount++
			case opDelete:
				oldCount++
			case opInsert:
				newCount++
			}
		}
		oldStart := oldBefore + 1
		newStart := newBefore + 1
		if oldCount == 0 {
			oldStart = oldBefore
		}
		if newCount == 0 {
			newStart = newBefore
		}
		hunkHeader := fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, oldCount, newStart, newCount)
		sb.WriteString(palette.paint("36", hunkHeader) + "\n")
		for k := start; k < end; k++ {
			o := ops[k]
			switch o.kind {
			case opEqual:
				sb.WriteString(" " + cleanText(o.old.text) + "\n")
				if !o.old.hasNL {
					sb.WriteString("\\ No newline at end of file\n")
				}
			case opDelete:
				sb.WriteString(palette.paint("31", "-"+cleanText(o.old.text)) + "\n")
				if !o.old.hasNL {
					sb.WriteString("\\ No newline at end of file\n")
				}
			case opInsert:
				sb.WriteString(palette.paint("32", "+"+cleanText(o.new.text)) + "\n")
				if !o.new.hasNL {
					sb.WriteString("\\ No newline at end of file\n")
				}
			}
		}
		i = end
	}
	return sb.String()
}

// cleanText removes a trailing CR for display so diff framing stays LF-only
// (comparison still accounts for CRLF differences).
func cleanText(s string) string {
	return strings.TrimSuffix(s, "\r")
}

// PlainUnified renders a unified diff without ANSI color.
func PlainUnified(old, new []byte, displayPath string) string {
	return Unified(old, new, displayPath, Palette{Enabled: false})
}
