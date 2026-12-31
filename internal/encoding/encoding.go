// Package encoding implements shared UTF-8 validation and source-position rules.
package encoding

import (
	"sort"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/diag"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// HasBOM reports whether data starts with a UTF-8 BOM.
func HasBOM(data []byte) bool {
	return len(data) >= 3 && data[0] == utf8BOM[0] && data[1] == utf8BOM[1] && data[2] == utf8BOM[2]
}

// LineIndex is an immutable, deterministic byte-offset to line/code-point
// column mapper. Positions are 1-based; physical offsets include any leading
// UTF-8 BOM, while line-1 columns exclude the BOM. LF and CRLF increment lines;
// the CR of CRLF adds no column; standalone CR counts as one code-point column;
// tabs and every valid UTF-8 code point count as one column.
type LineIndex struct {
	src        []byte
	lineStarts []int
	bomLen     int
}

// NewLineIndex builds a line index over immutable source bytes.
func NewLineIndex(src []byte) *LineIndex {
	idx := &LineIndex{src: src}
	if HasBOM(src) {
		idx.bomLen = 3
	}
	idx.lineStarts = append(idx.lineStarts, 0)
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			idx.lineStarts = append(idx.lineStarts, i+1)
		}
	}
	return idx
}

// Position converts a physical byte offset into a 1-based line and Unicode
// code-point column. Offsets outside the source are clamped.
func (idx *LineIndex) Position(offset int) (line, column int) {
	if idx == nil {
		return 1, 1
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(idx.src) {
		offset = len(idx.src)
	}
	li := sort.Search(len(idx.lineStarts), func(i int) bool { return idx.lineStarts[i] > offset }) - 1
	if li < 0 {
		li = 0
	}
	start := idx.lineStarts[li]
	if li == 0 && start < idx.bomLen {
		start = idx.bomLen
	}
	if start > offset {
		start = offset
	}
	col := 1
	for i := start; i < offset; {
		if idx.src[i] == '\r' && i+1 < len(idx.src) && idx.src[i+1] == '\n' {
			// CR of CRLF is line-ending bytes and contributes no column.
			i++
			continue
		}
		if idx.src[i] == '\r' {
			// Standalone CR counts as one code-point column (F09-Q4).
			col++
			i++
			continue
		}
		r, size := utf8.DecodeRune(idx.src[i:offset])
		if r == utf8.RuneError && size == 1 {
			col++
			i++
			continue
		}
		if size <= 0 {
			size = 1
		}
		col++
		i += size
	}
	return li + 1, col
}

// OffsetToPosition is an alias for Position.
func (idx *LineIndex) OffsetToPosition(offset int) (line, column int) {
	return idx.Position(offset)
}

// LineStart returns the physical byte offset where a 1-based line begins.
func (idx *LineIndex) LineStart(line int) int {
	if idx == nil || line < 1 || line > len(idx.lineStarts) {
		return 0
	}
	off := idx.lineStarts[line-1]
	if line == 1 && off < idx.bomLen {
		off = idx.bomLen
	}
	return off
}

// LineCount returns the number of physical lines (at least 1).
func (idx *LineIndex) LineCount() int {
	if idx == nil {
		return 1
	}
	return len(idx.lineStarts)
}

// Range converts a half-open physical byte span into the shared diag.Range
// with 1-based code-point positions and physical start/end offsets.
func (idx *LineIndex) Range(start, end int) diag.Range {
	if idx == nil {
		return diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}}
	}
	if start < 0 {
		start = 0
	}
	if start > len(idx.src) {
		start = len(idx.src)
	}
	if end < start {
		end = start
	}
	if end > len(idx.src) {
		end = len(idx.src)
	}
	sl, sc := idx.Position(start)
	el, ec := idx.Position(end)
	return diag.Range{
		Start:       diag.Pos{Line: sl, Column: sc},
		End:         diag.Pos{Line: el, Column: ec},
		StartOffset: start,
		EndOffset:   end,
	}
}

// FirstInvalidUTF8 returns the first invalid byte offset and its BOM-aware
// 1-based line/Unicode code-point column; ok is true when data is valid UTF-8.
// Leading UTF-8 BOM is accepted and excluded from line-1 columns; physical
// offsets include it.
func FirstInvalidUTF8(data []byte) (line, column, offset int, ok bool) {
	idx := NewLineIndex(data)
	start := 0
	if HasBOM(data) {
		start = 3
	}
	for i := start; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			l, c := idx.Position(i)
			return l, c, i, false
		}
		i += size
	}
	return 0, 0, -1, true
}

// LineColFromOffset converts a byte offset in data to a 1-based line and
// Unicode code-point column using the shared BOM/CRLF/tab rules.
func LineColFromOffset(data []byte, offset int) (int, int) {
	return NewLineIndex(data).Position(offset)
}

// Valid reports whether data is valid UTF-8.
func Valid(data []byte) bool { return utf8.Valid(data) }
