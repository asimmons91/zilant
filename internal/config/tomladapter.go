package config

import (
	"bytes"
	"fmt"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/diag"
	zencoding "github.com/asimmons91/zilant/internal/encoding"
	"github.com/pelletier/go-toml/v2"
	tomlunstable "github.com/pelletier/go-toml/v2/unstable"
)

// maxConfigBytes bounds untrusted config parsing.
const maxConfigBytes = 1 << 20

// keyEntry records adapter-decoded source ranges for a key/value path.
type keyEntry struct {
	KeyRange   diag.Range
	ValueRange diag.Range
	KeyRaw     string
	ValueRaw   string
	Kind       string
	Table      bool
}

type document struct {
	Root    map[string]any
	Entries map[string]keyEntry
	Tables  map[string]diag.Range
	BOM     int
}

type adapterError struct {
	Message string
	Range   diag.Range
}

func (e *adapterError) Error() string { return e.Message }

// decodeTOML isolates the pinned go-toml/v2 low-level AST behind this adapter
// and returns decoded values plus exact key/value/table source ranges.
func decodeTOML(data []byte) (*document, *adapterError) {
	if len(data) > maxConfigBytes {
		return nil, &adapterError{
			Message: fmt.Sprintf("zilant.toml exceeds maximum size (%d bytes)", maxConfigBytes),
			Range:   diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}},
		}
	}
	bom := 0
	parseData := data
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		bom = 3
		parseData = data[3:]
	}
	if line, col, off, ok := zencoding.FirstInvalidUTF8(parseData); !ok {
		physicalOff := off + bom
		endOff := physicalOff + 1
		if endOff > len(data) {
			endOff = len(data)
		}
		return nil, &adapterError{
			Message: "invalid UTF-8 in zilant.toml",
			Range: diag.Range{
				Start:       diag.Pos{Line: line, Column: col},
				End:         diag.Pos{Line: line, Column: col + 1},
				StartOffset: physicalOff,
				EndOffset:   endOff,
			},
		}
	}
	var root map[string]any
	if err := toml.Unmarshal(parseData, &root); err != nil {
		line, byteCol := 1, 1
		if de, ok := err.(*toml.DecodeError); ok {
			line, byteCol = de.Position()
		}
		off := byteOffsetForTOMLPos(parseData, line, byteCol)
		return nil, &adapterError{
			Message: "invalid TOML syntax",
			Range:   offsetRange(parseData, off, off, bom),
		}
	}
	if root == nil {
		root = map[string]any{}
	}
	doc := &document{
		Root:    root,
		Entries: map[string]keyEntry{},
		Tables:  map[string]diag.Range{},
		BOM:     bom,
	}
	var p tomlunstable.Parser
	p.Reset(parseData)
	tablePath := ""
	for p.NextExpression() {
		n := p.Expression()
		switch n.Kind {
		case tomlunstable.Table, tomlunstable.ArrayTable:
			segs, keyStart, keyEnd := keySegments(n)
			if len(segs) == 0 {
				continue
			}
			tablePath = joinPath(segs)
			hs, he := tableHeaderSpan(parseData, keyStart, keyEnd, n.Kind == tomlunstable.ArrayTable)
			kr := offsetRange(parseData, hs, he, bom)
			doc.Tables[tablePath] = kr
			doc.Entries[tablePath] = keyEntry{
				KeyRange: kr,
				KeyRaw:   sliceString(parseData, hs, he),
				Kind:     "table",
				Table:    true,
			}
		case tomlunstable.KeyValue:
			segs, keyStart, keyEnd := keySegments(n)
			full := append(splitPath(tablePath), segs...)
			doc.collectKeyValue(parseData, bom, joinPath(full), n, keyStart, keyEnd)
		}
	}
	if err := p.Error(); err != nil {
		return nil, &adapterError{
			Message: "invalid TOML syntax",
			Range:   offsetRange(parseData, 0, 0, bom),
		}
	}
	return doc, nil
}

func (d *document) collectKeyValue(data []byte, bom int, path string, n *tomlunstable.Node, keyStart, keyEnd int) {
	valueNode := n.Value()
	exprStart := int(n.Raw.Offset)
	exprEnd := exprStart + int(n.Raw.Length)
	if n.Raw.Length == 0 || exprEnd > len(data) {
		exprEnd = len(data)
	}
	valueStart, valueEnd := valueSpan(data, exprStart, exprEnd, keyEnd, valueNode)
	kr := offsetRange(data, keyStart, keyEnd, bom)
	vr := offsetRange(data, valueStart, valueEnd, bom)
	d.Entries[path] = keyEntry{
		KeyRange:   kr,
		ValueRange: vr,
		KeyRaw:     sliceString(data, keyStart, keyEnd),
		ValueRaw:   sliceString(data, valueStart, valueEnd),
		Kind:       valueNode.Kind.String(),
	}
	if valueNode.Kind == tomlunstable.InlineTable {
		it := valueNode.Children()
		for it.Next() {
			child := it.Node()
			if child.Kind != tomlunstable.KeyValue {
				continue
			}
			segs, ks, ke := keySegments(child)
			if len(segs) == 0 {
				continue
			}
			d.collectKeyValue(data, bom, path+"."+joinPath(segs), child, ks, ke)
		}
	}
}

func keySegments(n *tomlunstable.Node) (segs []string, start, end int) {
	start, end = -1, -1
	it := n.Key()
	for it.Next() {
		k := it.Node()
		off := int(k.Raw.Offset)
		ln := int(k.Raw.Length)
		if start < 0 || off < start {
			start = off
		}
		if off+ln > end {
			end = off + ln
		}
		segs = append(segs, string(k.Data))
	}
	if start < 0 {
		start = int(n.Raw.Offset)
		end = start
	}
	return segs, start, end
}

func valueSpan(data []byte, exprStart, exprEnd, keyEnd int, valueNode *tomlunstable.Node) (int, int) {
	eq := -1
	for i := keyEnd; i < exprEnd && i < len(data); i++ {
		if data[i] == '=' {
			eq = i
			break
		}
	}
	if eq < 0 {
		return keyEnd, exprEnd
	}
	start := eq + 1
	for start < exprEnd && start < len(data) && (data[start] == ' ' || data[start] == '\t') {
		start++
	}
	if valueNode != nil && valueNode.Raw.Length > 0 {
		vk := valueNode.Kind
		if vk != tomlunstable.Array && vk != tomlunstable.InlineTable {
			s := int(valueNode.Raw.Offset)
			e := s + int(valueNode.Raw.Length)
			if s >= start && e <= len(data) {
				return s, e
			}
		}
	}
	return start, scanContainerEnd(data, start, exprEnd)
}

func scanContainerEnd(data []byte, start, limit int) int {
	if start >= limit || start >= len(data) {
		return limit
	}
	open := data[start]
	var close byte
	switch open {
	case '[':
		close = ']'
	case '{':
		close = '}'
	default:
		end := limit
		for end > start && (data[end-1] == ' ' || data[end-1] == '\t' || data[end-1] == '\r') {
			end--
		}
		return end
	}
	depth := 0
	var quote byte
	triple := false
	for i := start; i < limit && i < len(data); i++ {
		c := data[i]
		if quote != 0 {
			if quote == '"' && c == '\\' {
				i++
				continue
			}
			if triple {
				if i+2 < limit && data[i] == quote && data[i+1] == quote && data[i+2] == quote {
					i += 2
					quote = 0
					triple = false
				}
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '#' {
			for i < limit && data[i] != '\n' {
				i++
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			if i+2 < limit && data[i+1] == c && data[i+2] == c {
				triple = true
				i += 2
			}
			continue
		}
		if c == open {
			depth++
		} else if c == close {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return limit
}

func joinPath(segs []string) string {
	out := ""
	for i, s := range segs {
		if i > 0 {
			out += "."
		}
		out += s
	}
	return out
}

func splitPath(p string) []string {
	if p == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(p); i++ {
		if p[i] == '.' {
			out = append(out, p[start:i])
			start = i + 1
		}
	}
	out = append(out, p[start:])
	return out
}

func sliceString(data []byte, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(data) {
		end = len(data)
	}
	if start > end {
		return ""
	}
	return string(data[start:end])
}

// tableHeaderSpan expands a table key span to the surrounding [ ... ] or
// [[ ... ]] header itself for precise table diagnostics.
func tableHeaderSpan(data []byte, keyStart, keyEnd int, array bool) (int, int) {
	start := keyStart
	for start > 0 && data[start-1] != '\n' && data[start-1] != '[' {
		start--
	}
	if start > 0 && data[start-1] == '[' {
		start--
		if array && start > 0 && data[start-1] == '[' {
			start--
		}
	}
	end := keyEnd
	for end < len(data) && data[end] != ']' && data[end] != '\n' {
		end++
	}
	if end < len(data) && data[end] == ']' {
		end++
		if array && end < len(data) && data[end] == ']' {
			end++
		}
	}
	return start, end
}

// byteOffsetForTOMLPos converts go-toml's 1-based line and byte column into a
// byte offset within data (clamped to the line).
func byteOffsetForTOMLPos(data []byte, line, byteCol int) int {
	if line < 1 {
		line = 1
	}
	if byteCol < 1 {
		byteCol = 1
	}
	start := 0
	curLine := 1
	for curLine < line && start < len(data) {
		idx := bytes.IndexByte(data[start:], '\n')
		if idx < 0 {
			start = len(data)
			break
		}
		start += idx + 1
		curLine++
	}
	lineEnd := len(data)
	if idx := bytes.IndexByte(data[start:], '\n'); idx >= 0 {
		lineEnd = start + idx
	}
	off := start + byteCol - 1
	if off > lineEnd {
		off = lineEnd
	}
	if off < start {
		off = start
	}
	return off
}

func offsetRange(data []byte, start, end, bom int) diag.Range {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if end > len(data) {
		end = len(data)
	}
	sl, sc := offsetToLineCol(data, start)
	el, ec := offsetToLineCol(data, end)
	return diag.Range{
		Start:       diag.Pos{Line: sl, Column: sc},
		End:         diag.Pos{Line: el, Column: ec},
		StartOffset: start + bom,
		EndOffset:   end + bom,
	}
}

func offsetToLineCol(data []byte, offset int) (int, int) {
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
	col := utf8.RuneCount(data[lineStart:offset]) + 1
	return line, col
}
