// Package encoding implements shared UTF-8 validation and source-position rules.
package encoding

import "unicode/utf8"

// FirstInvalidUTF8 returns the first invalid byte offset and its 1-based
// line/Unicode code-point column; ok is true when data is valid UTF-8.
func FirstInvalidUTF8(data []byte) (line, column, offset int, ok bool) {
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			l, c := LineColFromOffset(data[:i], i)
			return l, c, i, false
		}
		i += size
	}
	return 0, 0, -1, true
}

// LineColFromOffset converts a byte offset in valid UTF-8 prefix data to a
// 1-based line and Unicode code-point column. CRLF advances one line and adds
// no column; tabs count as one code point; invalid bytes count as one column.
func LineColFromOffset(data []byte, offset int) (int, int) {
	if offset > len(data) {
		offset = len(data)
	}
	line := 1
	lineStart := 0
	for i := 0; i < offset; i++ {
		if data[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	col := 1
	for i := lineStart; i < offset; {
		r, size := utf8.DecodeRune(data[i:offset])
		if r == utf8.RuneError && size == 1 {
			col++
			i++
			continue
		}
		col++
		i += size
	}
	return line, col
}

// Valid reports whether data is valid UTF-8.
func Valid(data []byte) bool { return utf8.Valid(data) }
