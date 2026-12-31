package lexer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/syntax"
)

func lex(src string, opts Options) Result {
	return Lex([]byte(src), syntax.Profile{}, opts)
}

func reconstruct(res Result) string {
	var b strings.Builder
	for _, t := range res.Tokens {
		b.WriteString(t.Lexeme)
	}
	return b.String()
}

func TestLexLosslessAndTokenClasses(t *testing.T) {
	src := "\xef\xbb\xbf#!/usr/bin/env ruby\r\n# coding: utf-8\r\n" +
		"class Foo < Bar\r\n  def run(a = 1, *rest, key:, &blk)\r\n    @x = %w[a b]\r\n    $g = @@c = 0xFF + 1.2e3\r\n    sym = :name\r\n    s = 'single' + \"double #{a}\" + `cmd`\r\n    r = /ab+c/i\r\n    c = ?z\r\n    return s if a != nil\r\n  end\r\nend\r\n"
	// Command-argument character literal after an identifier is recognized.
	cq := lex("puts ?a\n", Options{})
	if reconstruct(cq) != "puts ?a\n" || len(cq.Diagnostics) != 0 {
		t.Fatalf("command char literal lex = %+v", cq.Diagnostics)
	}
	foundChar := false
	for _, tok := range cq.Tokens {
		if tok.Kind == syntax.TokenCharacter {
			foundChar = true
		}
	}
	if !foundChar {
		t.Fatal("puts ?a did not produce TokenCharacter")
	}
	res := lex(src, Options{})
	if res.Err != nil || res.LimitExceeded {
		t.Fatalf("lex error=%v limit=%v", res.Err, res.LimitExceeded)
	}
	if got := reconstruct(res); got != src {
		t.Fatalf("lossless mismatch:\n%q\n%q", got, src)
	}
	kinds := map[syntax.TokenKind]bool{}
	var bom, shebang, magic *syntax.Token
	for i := range res.Tokens {
		tok := &res.Tokens[i]
		kinds[tok.Kind] = true
		if tok.Kind == syntax.TokenBOM {
			bom = tok
		}
		if tok.Flags&syntax.TokenFlagShebang != 0 {
			shebang = tok
		}
		if tok.Flags&syntax.TokenFlagMagicEncoding != 0 {
			magic = tok
		}
	}
	if bom == nil || bom.Span.Start != 0 || bom.Span.End != 3 || !bom.IsTrivia() {
		t.Fatalf("BOM token = %+v", bom)
	}
	if shebang == nil || !strings.HasPrefix(shebang.Lexeme, "#!") {
		t.Fatalf("shebang = %+v", shebang)
	}
	if magic == nil || res.MagicEncoding != "utf-8" {
		t.Fatalf("magic = %+v value=%q", magic, res.MagicEncoding)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", res.Diagnostics)
	}
	for _, want := range []syntax.TokenKind{
		syntax.TokenKeyword, syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenInteger, syntax.TokenFloat,
		syntax.TokenString, syntax.TokenSymbol, syntax.TokenRegexp, syntax.TokenPercentLiteral, syntax.TokenCharacter,
		syntax.TokenIVar, syntax.TokenCVar, syntax.TokenGVar, syntax.TokenOperator, syntax.TokenNewline,
		syntax.TokenWhitespace, syntax.TokenComment, syntax.TokenEOF,
	} {
		if !kinds[want] {
			t.Errorf("missing token kind %s", want)
		}
	}
}

func TestMagicCommentsAndRawPreservation(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		warn      bool
		warnLine  int
		warnValue string
	}{
		{"encoding utf-8", "# encoding: utf-8\nputs 1\n", false, 0, ""},
		{"coding alias", "# coding: UTF8\nputs 1\n", false, 0, ""},
		{"emacs form", "# -*- coding: utf-8 -*-\nputs 1\n", false, 0, ""},
		{"shebang then coding", "#!/usr/bin/env ruby\n# coding: utf-8\nputs 1\n", false, 0, ""},
		{"non-utf8 warning", "# encoding: Shift_JIS\nputs 1\n", true, 1, "Shift_JIS"},
		{"line2 warning", "#!/usr/bin/env ruby\n# coding: latin1\nputs 1\n", true, 2, "latin1"},
		{"inline ignored", "puts 1 # encoding: Shift_JIS\n", false, 0, ""},
		{"later line ignored", "\n\n# encoding: Shift_JIS\nputs 1\n", false, 0, ""},
		{"rbs and directive raw", "# @rbs return: String\n#: nodoc:\n# @rbs! extend Foo\n# zilant:disable all\nputs 1\n", false, 0, ""},
		{"embdoc not magic", "=begin\n# encoding: Shift_JIS\n=end\nputs 1\n", false, 0, ""},
		{"multiline interpolation not magic", "x = \"#{1 +\n2}\"\n# encoding: Shift_JIS\nputs 1\n", false, 0, ""},
		{"escaped newline not magic", "x = \"a\\\nb\"\n# encoding: Shift_JIS\nputs 1\n", false, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := lex(tc.src, Options{})
			if reconstruct(res) != tc.src {
				t.Fatalf("not lossless")
			}
			var found []Diagnostic
			for _, d := range res.Diagnostics {
				if d.Code == "syntax/non-utf8-encoding-declaration" {
					found = append(found, d)
				}
			}
			if tc.warn {
				if len(found) != 1 || found[0].Severity != "warning" || !strings.Contains(found[0].Message, tc.warnValue) {
					t.Fatalf("warnings = %+v", found)
				}
				line, _ := lineCol([]byte(tc.src), found[0].Span.Start)
				if line != tc.warnLine {
					t.Fatalf("warning line = %d want %d", line, tc.warnLine)
				}
			} else if len(found) != 0 {
				t.Fatalf("unexpected magic warnings: %+v", found)
			}
		})
	}
}

func lineCol(src []byte, off int) (int, int) {
	line, col := 1, 1
	for i := 0; i < off && i < len(src); i++ {
		if src[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

func TestLineEndingsBOMAndStandaloneCR(t *testing.T) {
	src := "\xef\xbb\xbfa\r\nb\nc\rd"
	res := lex(src, Options{})
	if reconstruct(res) != src {
		t.Fatal("lossless line-ending mismatch")
	}
	var newlines, whitespace int
	for _, tok := range res.Tokens {
		if tok.Kind == syntax.TokenNewline {
			newlines++
			if tok.Lexeme != "\r\n" && tok.Lexeme != "\n" {
				t.Fatalf("newline lexeme = %q", tok.Lexeme)
			}
		}
		if tok.Kind == syntax.TokenWhitespace && strings.Contains(tok.Lexeme, "\r") {
			whitespace++
			if tok.Lexeme != "\r" {
				t.Fatalf("standalone CR lexeme = %q", tok.Lexeme)
			}
		}
	}
	if newlines != 2 || whitespace != 1 {
		t.Fatalf("newlines=%d standaloneCR=%d", newlines, whitespace)
	}
}

func TestInvalidUTF8AndControlBytes(t *testing.T) {
	for _, src := range [][]byte{
		{0xff},
		[]byte("ok\n\xff"),
		append([]byte{0xEF, 0xBB, 0xBF}, []byte("ok\n\xff")...),
		[]byte("a\xc3\x28b"),
	} {
		res := Lex(src, syntax.Profile{}, Options{})
		if len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "syntax/invalid-utf8" {
			t.Fatalf("invalid utf8 %q diagnostics = %+v", src, res.Diagnostics)
		}
		if string([]byte(reconstruct(res))) != string(src) {
			t.Fatalf("invalid utf8 not lossless")
		}
		if res.Tokens[0].Kind != syntax.TokenError || res.Tokens[0].Flags&syntax.TokenFlagError == 0 {
			t.Fatalf("invalid utf8 raw error token = %+v", res.Tokens[0])
		}
	}
	// NUL is valid UTF-8; lexer emits an error token rather than an encoding error.
	res := Lex([]byte("a\x00b"), syntax.Profile{}, Options{})
	if res.Diagnostics[0].Code == "syntax/invalid-utf8" {
		t.Fatal("NUL misclassified as invalid UTF-8")
	}
	if reconstruct(res) != "a\x00b" {
		t.Fatal("NUL input not lossless")
	}
}

func TestLexerLimitsCancellationAndMalformedLiterals(t *testing.T) {
	src := "x = [1, 2, 3, 4, 5]\n"
	res := Lex([]byte(src), syntax.Profile{}, Options{MaxTokens: 3})
	if reconstruct(res) != src {
		t.Fatal("token limit lost bytes")
	}
	if !res.LimitExceeded || len(res.Diagnostics) == 0 || res.Diagnostics[len(res.Diagnostics)-1].Code != "syntax/limit-exceeded" {
		t.Fatalf("token limit result = %+v", res)
	}
	res = Lex([]byte("1234567890"), syntax.Profile{}, Options{MaxInputBytes: 4})
	if !res.LimitExceeded || res.Diagnostics[0].Code != "syntax/limit-exceeded" || reconstruct(res) != "1234567890" {
		t.Fatalf("input limit result = %+v", res)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res = LexContext(ctx, []byte("x = 1\n"), syntax.Profile{}, Options{})
	if res.Err == nil {
		t.Fatal("canceled context returned no error")
	}
	for _, bad := range []string{`x = "unterminated`, "x = 0x", "x = 0xG", "x = 0b102", "x = 0o89", "x = 08", "x = /abc", "x = %w[a b", "s = <<~TXT\nhello\n", "=begin\nhello\n"} {
		r := lex(bad, Options{})
		if reconstruct(r) != bad {
			t.Fatalf("malformed %q not lossless", bad)
		}
		if len(r.Diagnostics) == 0 {
			t.Fatalf("malformed %q produced no diagnostics", bad)
		}
		if r.Diagnostics[0].Code != "syntax/invalid-literal" && (strings.HasPrefix(bad, "x = 0") || strings.HasPrefix(bad, "mask")) {
			if strings.Contains(bad, "0") {
				t.Fatalf("malformed literal %q code = %s", bad, r.Diagnostics[0].Code)
			}
		}
	}
	valid := lex("a = 0xFF; b = 0b1010; c = 0o755; d = 0755; e = 0.5; f = 0e3; g = 0\n", Options{})
	if len(valid.Diagnostics) != 0 || reconstruct(valid) != "a = 0xFF; b = 0b1010; c = 0o755; d = 0755; e = 0.5; f = 0e3; g = 0\n" {
		t.Fatalf("valid numeric forms rejected: %+v", valid.Diagnostics)
	}
}

func TestLexerCorpusFixturesLossless(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "fixtures", "f08")
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".rb") {
			return err
		}
		files = append(files, path)
		return nil
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("walk fixtures: %v (%d files)", err, len(files))
	}
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		res := Lex(src, syntax.Profile{}, Options{})
		if res.Err != nil {
			t.Fatalf("%s: %v", path, res.Err)
		}
		if got := []byte(reconstruct(res)); string(got) != string(src) {
			t.Fatalf("%s: lexer not lossless", path)
		}
	}
}

func FuzzLexer(f *testing.F) {
	seeds := [][]byte{
		[]byte("puts 1\n"), []byte(""), []byte("\xef\xbb\xbfputs 1\r\n"),
		[]byte("# encoding: Shift_JIS\nputs 1\n"), []byte("x = \"unterminated"),
		[]byte("s = <<~TXT\nhi\nTXT\n"), []byte("r = /a[b/]+/i\n"), []byte("%w[a b]\n"),
		[]byte("x = 0x\n"), []byte{0xff, 0xfe}, []byte("=begin\nblock\n=end\n"),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		res := Lex(data, syntax.Profile{}, Options{MaxInputBytes: 1 << 20, MaxTokens: 10000, MaxDiagnostics: 50})
		if res.Err != nil {
			return
		}
		// Lossless reconstruction invariant for every accepted/limited input.
		if got := []byte(reconstruct(res)); string(got) != string(data) {
			t.Fatalf("lossless mismatch for %q: got %q", data, got)
		}
		if len(res.Diagnostics) > 50 {
			t.Fatalf("diagnostics exceed cap: %d", len(res.Diagnostics))
		}
		for _, d := range res.Diagnostics {
			if d.Span.Start < 0 || d.Span.End < d.Span.Start || d.Span.End > len(data) {
				t.Fatalf("invalid diagnostic span %v for len %d", d.Span, len(data))
			}
			if d.Code == "" || (d.Severity != "error" && d.Severity != "warning") {
				t.Fatalf("invalid diagnostic %+v", d)
			}
		}
	})
}

func TestScannerStreamModesPushbackAndLookahead(t *testing.T) {
	var transitions []string
	sc, err := NewScanner(context.Background(), []byte("x = 1\n"), syntax.Profile{}, Options{}, ModeCallbacks{
		OnMode: func(from, to Mode) { transitions = append(transitions, string(from)+"->"+string(to)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Mode() != ModeExprBeg {
		t.Fatalf("initial mode = %s", sc.Mode())
	}
	first, ok := sc.Peek()
	if !ok || first.Lexeme != "x" {
		t.Fatalf("Peek = %+v %v", first, ok)
	}
	got, _ := sc.Next()
	if got.Lexeme != "x" {
		t.Fatalf("Next = %+v", got)
	}
	sc.Pushback(got)
	again, _ := sc.Next()
	if again.Lexeme != "x" {
		t.Fatal("Pushback did not restore token")
	}
	sc.SetMode(ModeRegex)
	if sc.Mode() != ModeRegex {
		t.Fatal("SetMode did not update mode")
	}
	if len(transitions) == 0 {
		t.Fatal("mode callback not invoked")
	}
	// Consume to EOF deterministically.
	for {
		tok, ok := sc.Next()
		if !ok {
			break
		}
		if tok.Kind == syntax.TokenEOF {
			break
		}
	}
	if len(sc.Diagnostics()) != 0 || sc.MagicEncoding() != "" || sc.LimitExceeded() {
		t.Fatal("unexpected scanner metadata")
	}
}
