package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/syntax"
)

func TestDecodeStringLiteralStaticHelper(t *testing.T) {
	cases := []struct {
		lex  string
		want string
		ok   bool
	}{
		{`"app/main.rb"`, "app/main.rb", true},
		{`'app/foo'`, "app/foo", true},
		{`"a\nb"`, "a\nb", true},
		{`'a\\b'`, `a\b`, true},
		{`"a#{b}"`, "", false},
		{`"a#@b"`, "", false},
		{`"a#$b"`, "", false},
		{"`cmd`", "", false},
		{`"unterminated`, "", false},
	}
	for _, tc := range cases {
		got, ok := DecodeStringLiteral(tc.lex)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("DecodeStringLiteral(%q) = %q,%v want %q,%v", tc.lex, got, ok, tc.want, tc.ok)
		}
	}
}

func TestRangeBOMCRLFTabAstralAndStandaloneCR(t *testing.T) {
	src := "\xef\xbb\xbfx = \"😀\"\r\n\ty = 1\n\rz = 2\n"
	res, err := Parse(context.Background(), []byte(src), Options{Profile: exactProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if !res.FullyParsed {
		t.Fatalf("expected accepted BOM/CRLF/tab/CR input: %+v", res.Diagnostics)
	}
	// BOM is explicit leading trivia [0,3), excluded from line-1 columns.
	tok := res.Tokens[0]
	if tok.Kind != syntax.TokenBOM || tok.Span.Start != 0 || tok.Span.End != 3 || !tok.IsTrivia() {
		t.Fatalf("BOM token = %+v", tok)
	}
	if r := res.Range(tok.Span); r.Start.Line != 1 || r.Start.Column != 1 || r.End.Line != 1 || r.End.Column != 1 || r.StartOffset != 0 || r.EndOffset != 3 {
		t.Fatalf("BOM range = %+v", r)
	}
	// Identifier x starts at physical offset 3 but line 1 column 1.
	xTok := res.TokenAt(3)
	if xTok == nil || xTok.Lexeme != "x" {
		t.Fatalf("TokenAt(3) = %+v", xTok)
	}
	xr := res.Range(xTok.Span)
	if xr.Start.Line != 1 || xr.Start.Column != 1 || xr.StartOffset != 3 || xr.EndOffset != 4 {
		t.Fatalf("x range = %+v", xr)
	}
	// Find y token on line 2 after a tab (tab counts one code-point column).
	var yTok *syntax.Token
	for i := range res.Tokens {
		if res.Tokens[i].Lexeme == "y" {
			yTok = &res.Tokens[i]
			break
		}
	}
	if yTok == nil {
		t.Fatal("y token not found")
	}
	yr := res.Range(yTok.Span)
	if yr.Start.Line != 2 || yr.Start.Column != 2 {
		t.Fatalf("tab column y = %+v", yr)
	}
	// Standalone CR is whitespace and does not increment line; z remains line 2.
	var zTok *syntax.Token
	for i := range res.Tokens {
		if res.Tokens[i].Lexeme == "z" {
			zTok = &res.Tokens[i]
			break
		}
	}
	if zTok == nil {
		t.Fatal("z token not found")
	}
	zr := res.Range(zTok.Span)
	if zr.Start.Line != 3 || zr.Start.Column != 2 {
		t.Fatalf("standalone CR position: z=%+v (want line3 col2)", zr)
	}
	// Astral emoji string span end column counts each rune as one column.
	var strTok *syntax.Token
	for i := range res.Tokens {
		if res.Tokens[i].Kind == syntax.TokenString {
			strTok = &res.Tokens[i]
			break
		}
	}
	sr := res.Range(strTok.Span)
	if sr.Start.Line != 1 || sr.Start.Column != 5 || sr.End.Column != 8 {
		t.Fatalf("astral string range = %+v (want line1 col5..8)", sr)
	}
}

func TestResultOwnershipImmutabilityAndConcurrentReads(t *testing.T) {
	src := []byte("def run(x)\n  x + 1\nend\n")
	orig := string(src)
	res, err := Parse(context.Background(), src, Options{Profile: exactProfile()})
	if err != nil {
		t.Fatal(err)
	}
	for i := range src {
		src[i] = 'X'
	}
	if string(res.Source) != orig || res.Tree.Reconstruct() != orig {
		t.Fatal("result source/tokens were corrupted by caller mutation")
	}
	// Concurrent parses sharing the immutable profile must be race-free and deterministic.
	profile := exactProfile()
	const n = 8
	var wg sync.WaitGroup
	outputs := make([][]byte, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := Parse(context.Background(), []byte(orig), Options{Profile: profile})
			if err != nil {
				t.Errorf("concurrent parse: %v", err)
				return
			}
			b, err := r.SerializeJSON(true)
			if err != nil {
				t.Errorf("serialize: %v", err)
				return
			}
			outputs[i] = b
		}(i)
	}
	wg.Wait()
	for i := 1; i < n; i++ {
		if !bytes.Equal(outputs[0], outputs[i]) {
			t.Fatalf("concurrent serialized output differed at %d", i)
		}
	}
}

func TestQueriesVisitorsSerializerAndRequires(t *testing.T) {
	src := "# leading\nrequire 'app/a'\nrequire path\nrequire()\nrequire 'a', 'b'\nKernel.require_relative(\"b\")\nfoo(1) # trailing\n# dangling\n"
	res := parseOK(t, src, exactProfile())
	reqs := res.RequireCalls()
	if len(reqs) != 5 {
		t.Fatalf("require facts count=%d: %+v", len(reqs), reqs)
	}
	want := []struct {
		callee, kind string
		receiver     string
		argCount     int
		value        string
	}{
		{"require", "literal", "", 1, "app/a"},
		{"require", "dynamic", "", 1, ""},
		{"require", "missing", "", 0, ""},
		{"require", "literal", "", 2, "a"},
		{"require_relative", "literal", "Kernel", 1, "b"},
	}
	for i, w := range want {
		r := reqs[i]
		if r.Callee != w.callee || r.FirstArgKind != w.kind || r.Receiver != w.receiver || r.ArgCount != w.argCount || r.FirstArgValue != w.value {
			t.Errorf("require[%d] = %+v want %+v", i, r, w)
		}
		if r.FirstArgKind != "missing" && r.FirstArgSpan.End <= r.FirstArgSpan.Start {
			t.Errorf("require[%d] missing first arg span", i)
		}
	}
	fooOffset := strings.Index(src, "foo(")
	tok := res.TokenAt(fooOffset)
	if tok == nil || tok.Lexeme != "foo" {
		t.Fatalf("TokenAt foo = %+v", tok)
	}
	node := res.NodeAt(fooOffset + 1)
	if node == nil {
		t.Fatal("NodeAt returned nil")
	}
	var visited int
	visitor := &countVisitor{n: &visited}
	syntax.Walk(res.Program.Root, visitor)
	if visited == 0 {
		t.Fatal("visitor did not traverse AST")
	}
	comments := res.Comments()
	if len(comments) != 3 {
		t.Fatalf("comments = %+v", comments)
	}
	atts := res.CommentAttachments()
	if len(atts) != 3 || atts[0].Kind != "leading" || atts[1].Kind != "trailing" || atts[2].Kind != "dangling" {
		t.Fatalf("attachments = %+v", atts)
	}
	if atts[0].NodeSpan == nil || len(res.LeadingComments(*atts[0].NodeSpan)) == 0 {
		t.Fatal("LeadingComments query empty")
	}
	pretty, err := res.SerializeJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pretty, []byte("{\n  \"schemaVersion\": 1,\n  \"serializerVersion\": 1,")) || !bytes.HasSuffix(pretty, []byte("\n")) || bytes.Contains(pretty, []byte("\r")) {
		t.Fatalf("serializer format = %q", pretty[:minInt(len(pretty), 120)])
	}
	var doc map[string]any
	if err := json.Unmarshal(pretty, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["profileId"] != "dragonruby-7.25" || doc["profileConfidence"] != "exact" {
		t.Fatalf("serialized profile = %v %v", doc["profileId"], doc["profileConfidence"])
	}
	compact, err := res.SerializeJSON(false)
	if err != nil || bytes.Contains(compact, []byte("\n  ")) {
		t.Fatalf("compact serializer: %v", err)
	}
	// Source hash helper.
	if len(res.SourceSHA256) != 64 || !strings.Contains(string(pretty), res.SourceSHA256) {
		t.Fatalf("missing content hash %q", res.SourceSHA256)
	}
}

type countVisitor struct{ n *int }

func (v *countVisitor) VisitNode(n *syntax.Node) bool   { *v.n++; return true }
func (v *countVisitor) VisitToken(t *syntax.Token) bool { *v.n++; return true }

func TestCommentsRawDirectivePreservationAndMagicWarning(t *testing.T) {
	src := "\xef\xbb\xbf# encoding: Shift_JIS\r\n# @rbs return: String\r\n#:\r\n# @rbs! extend Foo\r\n# zilant:disable all\r\ndef f\r\n  \"ok\" # trailing\r\nend\r\n"
	res, err := Parse(context.Background(), []byte(src), Options{Profile: exactProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if !res.FullyParsed || len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "syntax/non-utf8-encoding-declaration" || res.Diagnostics[0].Severity != diag.SeverityWarning {
		t.Fatalf("warning-only result = parsed:%v diags:%+v", res.FullyParsed, res.Diagnostics)
	}
	comments := res.Comments()
	if len(comments) != 6 {
		t.Fatalf("comments len=%d: %+v", len(comments), comments)
	}
	if !comments[0].Magic || !strings.Contains(comments[0].Text, "Shift_JIS") {
		t.Fatalf("magic comment = %+v", comments[0])
	}
	for _, want := range []string{"# @rbs return: String", "#:", "# @rbs! extend Foo", "# zilant:disable all"} {
		found := false
		for _, c := range comments {
			if c.Text == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("raw comment %q not preserved verbatim: %+v", want, comments)
		}
	}
	if res.Tree.Reconstruct() != src {
		t.Fatal("comments/CRLF/BOM not lossless")
	}
}

func TestLimitsErrorsCancellationAndInvalidOptions(t *testing.T) {
	// Input-size limit: minimal raw error root at 1:1.
	res, err := Parse(context.Background(), []byte("12345678"), Options{Profile: exactProfile(), MaxInputBytes: 4})
	if err != nil {
		t.Fatal(err)
	}
	if res.FullyParsed || !res.LimitExceeded() || len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "syntax/limit-exceeded" || res.Diagnostics[0].Range.Start.Line != 1 || res.Diagnostics[0].Range.Start.Column != 1 {
		t.Fatalf("input limit = %+v %+v", res.FullyParsed, res.Diagnostics)
	}
	if res.Tree.Reconstruct() != "12345678" {
		t.Fatal("input limit not lossless")
	}
	// Token limit.
	res, err = Parse(context.Background(), []byte("x = [1, 2, 3, 4, 5]\n"), Options{Profile: exactProfile(), MaxTokens: 2})
	if err != nil || !res.LimitExceeded() || res.FullyParsed || res.Tree.Reconstruct() != "x = [1, 2, 3, 4, 5]\n" {
		t.Fatalf("token limit res=%+v err=%v", res, err)
	}
	// Diagnostic/error caps keep count bounded with explicit limit diagnostic.
	many := strings.Repeat("end\n", 20)
	res, err = Parse(context.Background(), []byte(many), Options{Profile: exactProfile(), MaxDiagnostics: 4, MaxErrors: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) > 4 || res.FullyParsed {
		t.Fatalf("diag cap len=%d parsed=%v", len(res.Diagnostics), res.FullyParsed)
	}
	foundLimit := false
	for _, d := range res.Diagnostics {
		if d.Code == "syntax/limit-exceeded" {
			foundLimit = true
		}
	}
	if !foundLimit || res.Tree.Reconstruct() != many {
		t.Fatalf("diag cap missing limit/lossless: %+v", res.Diagnostics)
	}
	// Deep nesting must stop cleanly at the configured/recursive default bound.
	deep := strings.Repeat("(", 1000) + "1" + strings.Repeat(")", 1000)
	res, err = Parse(context.Background(), []byte(deep), Options{Profile: exactProfile()})
	if err != nil || res.FullyParsed || !res.LimitExceeded() || res.Tree.Reconstruct() != deep {
		t.Fatalf("recursive depth guard failed: err=%v parsed=%v limit=%v", err, res.FullyParsed, res.LimitExceeded())
	}
	// Cancellation returns context errors, not syntax diagnostics/results.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, []byte("x = 1\n"), Options{Profile: exactProfile()}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
	// Invalid options are programmer errors.
	if _, err := Parse(context.Background(), []byte("x"), Options{MaxTokens: -1}); err == nil {
		t.Fatal("negative limit accepted")
	}
}

func TestLexicalErrorASTNodesAndItRestrictions(t *testing.T) {
	for _, src := range []string{"=begin\nunterminated\n", "s = <<~TXT\nhello\n", "items.each { it = 1 }\n", "def foo=(x) = 1\n"} {
		res, err := Parse(context.Background(), []byte(src), Options{Profile: exactProfile()})
		if err != nil {
			t.Fatal(err)
		}
		if res.FullyParsed {
			t.Fatalf("%q marked FullyParsed", src)
		}
		if !hasAnyErrorNode(res.Program.Root) || !hasAnyErrorNode(res.Tree.Root) {
			t.Fatalf("%q missing explicit error node in AST/CST", src)
		}
		if res.Tree.Reconstruct() != src {
			t.Fatalf("%q not lossless", src)
		}
	}
	// Top-level `it` and ordinary def parameter names remain valid identifiers.
	parseOK(t, "it = 1\n", exactProfile())
	parseOK(t, "def foo(it)\n  it\nend\n", exactProfile())
}

func hasAnyErrorNode(n *syntax.Node) bool {
	if n == nil {
		return false
	}
	if n.Kind == syntax.NodeErrorNode || n.Flags&(syntax.NodeFlagError|syntax.NodeFlagMissing|syntax.NodeFlagUnsupported) != 0 {
		return true
	}
	if n.Token != nil && n.Token.Flags&(syntax.TokenFlagError|syntax.TokenFlagMissing) != 0 {
		return true
	}
	for _, c := range n.Children {
		if hasAnyErrorNode(c) {
			return true
		}
	}
	return false
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		"", "puts 1\n", "\xef\xbb\xbfputs 1\r\n", "# encoding: Shift_JIS\nputs 1\n",
		"foo(1, 2)\n", "a, b = 1, 2\n", "def foo(a, b = 1, *r, k:, **o, &b)\n a + b\nend\n",
		"class A < B\n def x = 1\nend\n", "items.map { it * 2 }\n", "s = <<~TXT\nhi\nTXT\n",
		"r = /a[b/]+/i\n", "%w[a b]\n", "=begin\nblock\n=end\n", "__END__\ndata\n",
		"x = \"unterminated", "x = [1, 2", "end\n", "{ key: }\n", "foo(&)\n", "0x\n",
		"\xff", "x\000y", strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300),
		"def f\n=begin\nunterminated\n", "def f\n=begin\nhello\n=end\n", "def f\ns = <<~TXT\nhello\n",
		"class A\n=begin\nx\n", "def broken(\n  if x\n    [1, 2\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	// Seed from committed corpus fixtures (MIT/verified-permissive).
	root := filepath.Join("..", "..", "testdata", "fixtures", "f08")
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".rb") {
			return nil
		}
		if b, rerr := os.ReadFile(path); rerr == nil && len(b) < 64<<10 {
			f.Add(b)
		}
		return nil
	})
	f.Fuzz(func(t *testing.T, data []byte) {
		opts := Options{
			Profile: exactProfile(), MaxInputBytes: 64 << 10, MaxTokens: 4096,
			MaxNestingDepth: 64, MaxDiagnostics: 40, MaxErrors: 40,
		}
		res, err := Parse(context.Background(), data, opts)
		if err != nil {
			t.Fatalf("unexpected Go error: %v", err)
		}
		if res.Tree == nil || res.Tree.Root == nil || res.Program == nil || res.Program.Root == nil {
			t.Fatal("nil tree/program")
		}
		if got := res.Tree.Reconstruct(); got != string(data) {
			t.Fatalf("lossless mismatch: got %q want %q", got, string(data))
		}
		if err := CheckSpanInvariants(res.Program.Root); err != nil {
			t.Fatalf("AST span invariant: %v", err)
		}
		if err := CheckSpanInvariants(res.Tree.Root); err != nil {
			t.Fatalf("CST span invariant: %v", err)
		}
		if err := CheckCSTTokens(res.Tree.Root, res.Tokens); err != nil {
			t.Fatalf("CST token invariant: %v", err)
		}
		if len(res.Diagnostics) > opts.MaxDiagnostics {
			t.Fatalf("diagnostics %d exceed cap %d", len(res.Diagnostics), opts.MaxDiagnostics)
		}
		prev := ""
		for i, d := range res.Diagnostics {
			if d.Provider != "syntax" {
				t.Fatalf("diag provider = %q", d.Provider)
			}
			spec, ok := syntax.DiagnosticSpecFor(d.Code)
			if !ok || d.Message == "" || d.Fix != nil {
				t.Fatalf("invalid catalog diagnostic %+v", d)
			}
			if string(d.Severity) != spec.DefaultSeverity {
				t.Fatalf("severity mismatch for %s: %s", d.Code, d.Severity)
			}
			if d.Range.StartOffset < 0 || d.Range.EndOffset < d.Range.StartOffset || d.Range.EndOffset > len(data) {
				t.Fatalf("invalid byte range %+v for len %d", d.Range, len(data))
			}
			if d.Range.Start.Line < 1 || d.Range.Start.Column < 1 || d.Range.End.Line < d.Range.Start.Line {
				t.Fatalf("invalid line/col range %+v", d.Range)
			}
			key := res.Range(syntax.Span{Start: d.Range.StartOffset, End: d.Range.EndOffset})
			_ = key
			cur := d.Code + "|" + string(d.Severity) + "|" + d.Message
			if i > 0 && prev == cur && res.Diagnostics[i-1].Range == d.Range {
				t.Fatalf("duplicate adjacent diagnostic %s", d.Code)
			}
			prev = cur
		}
		// Sorting invariant on ranges/codes.
		for i := 1; i < len(res.Diagnostics); i++ {
			a, b := res.Diagnostics[i-1], res.Diagnostics[i]
			if c := a.Range.Compare(b.Range); c > 0 {
				t.Fatalf("diagnostics not sorted: %+v before %+v", a, b)
			}
		}
		if res.FullyParsed {
			if res.Program.Root.HasErrors() || res.Tree.Root.HasErrors() {
				t.Fatal("FullyParsed true with error nodes/tokens")
			}
			for _, d := range res.Diagnostics {
				if d.Severity == diag.SeverityError {
					t.Fatalf("FullyParsed true with error diagnostic %s", d.Code)
				}
			}
		}
		if res.CanFormat != res.FullyParsed {
			t.Fatal("CanFormat mismatch")
		}
		if res.LimitExceeded() {
			found := false
			for _, d := range res.Diagnostics {
				if d.Code == "syntax/limit-exceeded" {
					found = true
				}
			}
			if !found || res.FullyParsed {
				t.Fatal("limit exceeded without limit diagnostic/FullyParsed false")
			}
		}
		// Determinism across repeated parse + serialization.
		res2, err := Parse(context.Background(), data, opts)
		if err != nil {
			t.Fatal(err)
		}
		b1, err := res.SerializeJSON(true)
		if err != nil {
			t.Fatal(err)
		}
		b2, err := res2.SerializeJSON(true)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b1, b2) {
			t.Fatal("non-deterministic serialized output")
		}
	})
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestRejectsInvalidStatementForms(t *testing.T) {
	for _, src := range []string{
		"a, b\n",
		"def foo a b\nend\n",
		"x = 1 y = 2\n",
	} {
		res, err := Parse(context.Background(), []byte(src), Options{Profile: exactProfile()})
		if err != nil {
			t.Fatal(err)
		}
		if res.FullyParsed {
			t.Errorf("invalid form %q marked FullyParsed", src)
		}
		if len(res.Diagnostics) == 0 {
			t.Errorf("invalid form %q produced no diagnostics", src)
		}
		if res.Tree.Reconstruct() != src {
			t.Errorf("invalid form %q not lossless", src)
		}
	}
}

func TestRawErrorRootInvariants(t *testing.T) {
	cases := []struct {
		src  []byte
		opts Options
	}{
		{[]byte("\xef\xbb\xbfok\xff"), Options{Profile: exactProfile()}},
		{[]byte("1234567890"), Options{Profile: exactProfile(), MaxInputBytes: 4}},
		{[]byte("x = [1, 2, 3, 4, 5]\n"), Options{Profile: exactProfile(), MaxTokens: 2}},
	}
	for _, tc := range cases {
		res, err := Parse(context.Background(), tc.src, tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		if res.FullyParsed || res.CanFormat {
			t.Fatalf("raw error root marked parsable for %q", tc.src)
		}
		if res.Tree.Reconstruct() != string(tc.src) {
			t.Fatalf("raw error root not lossless for %q", tc.src)
		}
		if err := CheckSpanInvariants(res.Program.Root); err != nil {
			t.Fatalf("raw AST span invariant: %v", err)
		}
		if err := CheckSpanInvariants(res.Tree.Root); err != nil {
			t.Fatalf("raw CST span invariant: %v", err)
		}
		if err := CheckCSTTokens(res.Tree.Root, res.Tokens); err != nil {
			t.Fatalf("raw CST token invariant: %v", err)
		}
	}
}
