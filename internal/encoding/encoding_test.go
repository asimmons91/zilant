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
