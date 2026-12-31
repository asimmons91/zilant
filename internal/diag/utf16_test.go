package diag

import "testing"

func TestConvertRangeToUTF16BOMCRLFAndAstral(t *testing.T) {
	src := []byte("\xef\xbb\xbf😀x\r\nz")
	r := Range{Start: Pos{Line: 1, Column: 1}, End: Pos{Line: 1, Column: 3}}
	got := ConvertRangeToUTF16(r, src)
	if got.Start.Column != 1 || got.End.Column != 4 {
		t.Fatalf("astral BOM UTF16 range = %+v (want cols 1..4)", got)
	}
	r2 := Range{Start: Pos{Line: 2, Column: 1}, End: Pos{Line: 2, Column: 2}}
	got2 := ConvertRangeToUTF16(r2, src)
	if got2.Start.Line != 2 || got2.Start.Column != 1 || got2.End.Column != 2 {
		t.Fatalf("line2 UTF16 range = %+v", got2)
	}
}
