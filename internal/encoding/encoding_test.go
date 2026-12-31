package encoding

import "testing"

func TestUTF8ValidationAndPositions(t *testing.T) {
	if ok := Valid([]byte("héllo 😀\t\r\nline2\n")); !ok {
		t.Fatal("valid UTF-8 rejected")
	}
	line, col, off, ok := FirstInvalidUTF8([]byte("ok\n😀x\xffy"))
	if ok || line != 2 || off != len("ok\n")+len("😀x") {
		t.Fatalf("invalid position line=%d col=%d off=%d ok=%v", line, col, off, ok)
	}
	if col != 3 { // emoji is one code point, x second, invalid byte third
		t.Fatalf("invalid column = %d", col)
	}
	if l, c, _, ok := FirstInvalidUTF8([]byte("a\tb\r\nc")); !ok || l != 0 {
		t.Fatalf("valid result = %d %d %v", l, c, ok)
	}
	l, c := LineColFromOffset([]byte("ab\tcd\r\nef"), 7)
	if l != 2 || c != 1 {
		t.Fatalf("LineColFromOffset CRLF = %d:%d", l, c)
	}
	l, c = LineColFromOffset([]byte("😀x"), len("😀x"))
	if l != 1 || c != 3 {
		t.Fatalf("LineColFromOffset astral = %d:%d", l, c)
	}
}

func FuzzFirstInvalidUTF8(f *testing.F) {
	f.Add([]byte("hello"))
	f.Add([]byte{0xff, 0xfe})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _, _ = FirstInvalidUTF8(data)
		_, _ = LineColFromOffset(data, len(data))
	})
}

func TestLineIndexBOMCRLFStandaloneCRAndRange(t *testing.T) {
	src := []byte("\xef\xbb\xbfx\r\n\ty\rz")
	idx := NewLineIndex(src)
	if l, c := idx.Position(0); l != 1 || c != 1 {
		t.Fatalf("BOM start = %d:%d", l, c)
	}
	if l, c := idx.Position(3); l != 1 || c != 1 {
		t.Fatalf("x after BOM = %d:%d", l, c)
	}
	if l, c := idx.Position(4); l != 1 || c != 2 {
		t.Fatalf("x end = %d:%d", l, c)
	}
	if l, c := idx.Position(6); l != 2 || c != 1 {
		t.Fatalf("line2 start = %d:%d", l, c)
	}
	if l, c := idx.Position(7); l != 2 || c != 2 {
		t.Fatalf("after tab = %d:%d", l, c)
	}
	if l, c := idx.Position(8); l != 2 || c != 3 {
		t.Fatalf("standalone CR before = %d:%d", l, c)
	}
	if l, c := idx.Position(9); l != 2 || c != 4 {
		t.Fatalf("standalone CR after = %d:%d", l, c)
	}
	if l, c := idx.Position(10); l != 2 || c != 5 {
		t.Fatalf("z after CR = %d:%d", l, c)
	}
	r := idx.Range(7, 9)
	if r.Start.Line != 2 || r.Start.Column != 2 || r.End.Line != 2 || r.End.Column != 4 || r.StartOffset != 7 || r.EndOffset != 9 {
		t.Fatalf("range = %+v", r)
	}
	if idx.LineCount() != 2 || idx.LineStart(1) != 3 || idx.LineStart(2) != 6 {
		t.Fatalf("line index metadata = count %d starts %d/%d", idx.LineCount(), idx.LineStart(1), idx.LineStart(2))
	}
}

func TestFirstInvalidUTF8BOMAndPositions(t *testing.T) {
	line, col, off, ok := FirstInvalidUTF8([]byte("\xef\xbb\xbfok\r\n\xff"))
	if ok || line != 2 || col != 1 || off != 7 {
		t.Fatalf("BOM invalid = %d:%d off=%d ok=%v", line, col, off, ok)
	}
	line, col, off, ok = FirstInvalidUTF8([]byte("\xef\xbb\xbf\xff"))
	if ok || line != 1 || col != 1 || off != 3 {
		t.Fatalf("BOM immediate invalid = %d:%d off=%d ok=%v", line, col, off, ok)
	}
	if !Valid([]byte("\xef\xbb\xbf")) {
		t.Fatal("BOM-only not valid")
	}
}
