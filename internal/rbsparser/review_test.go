package rbsparser

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

func TestReviewChainDepthAndCaps(t *testing.T) {
	chain := "type x = Integer" + strings.Repeat("?", 2000) + "\n"
	res, err := Parse(context.Background(), []byte(chain), Options{MaxNestingDepth: 5})
	if err != nil {
		t.Fatal(err)
	}
	if res.FullyParsed || !res.LimitExceeded() || !hasRBSCode(res, "rbs/limit-exceeded") {
		t.Fatalf("optional chain limit: fully=%v limit=%v diags=%+v", res.FullyParsed, res.LimitExceeded(), res.Diagnostics)
	}
	// Diagnostics/error caps must be bounded and include one limit-exceeded diagnostic.
	many := strings.Repeat("end\n", 300)
	res = parseRBS(t, many, Options{})
	if res.FullyParsed || !res.LimitExceeded() || len(res.Diagnostics) > DefaultMaxDiagnostics {
		t.Fatalf("default cap: fully=%v limit=%v n=%d", res.FullyParsed, res.LimitExceeded(), len(res.Diagnostics))
	}
	limitCount := 0
	for _, d := range res.Diagnostics {
		if d.Code == "rbs/limit-exceeded" {
			limitCount++
		}
	}
	if limitCount != 1 {
		t.Fatalf("limit diagnostic count = %d diags=%+v", limitCount, res.Diagnostics)
	}
	for _, opts := range []Options{{MaxDiagnostics: 5, MaxErrors: 100}, {MaxErrors: 1}, {MaxDiagnostics: 3}} {
		r := parseRBS(t, many, opts)
		max := opts.MaxDiagnostics
		if max == 0 {
			max = DefaultMaxDiagnostics
		}
		if len(r.Diagnostics) > max || !r.LimitExceeded() || !hasRBSCode(r, "rbs/limit-exceeded") {
			t.Fatalf("caps %+v: n=%d limit=%v diags=%+v", opts, len(r.Diagnostics), r.LimitExceeded(), r.Diagnostics)
		}
		cnt := 0
		for _, d := range r.Diagnostics {
			if d.Code == "rbs/limit-exceeded" {
				cnt++
			}
		}
		if cnt != 1 {
			t.Fatalf("caps %+v duplicate/missing limit diag: %+v", opts, r.Diagnostics)
		}
	}
	// Control bytes must not hang or create unbounded diagnostics.
	start := time.Now()
	res = parseRBS(t, strings.Repeat("\x01", 20000), Options{})
	if time.Since(start) > 3*time.Second {
		t.Fatalf("control byte input too slow: %v", time.Since(start))
	}
	if res.FullyParsed || !res.LimitExceeded() || len(res.Diagnostics) > DefaultMaxDiagnostics || !hasRBSCode(res, "rbs/limit-exceeded") {
		t.Fatalf("control byte result: fully=%v limit=%v n=%d", res.FullyParsed, res.LimitExceeded(), len(res.Diagnostics))
	}
}

func hasRBSCode(res *Result, code string) bool {
	for _, d := range res.Diagnostics {
		if d.Code == code {
			return true
		}
	}
	return false
}

type cancelAfterCtx struct {
	calls int
	limit int
	done  chan struct{}
}

func (c *cancelAfterCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *cancelAfterCtx) Done() <-chan struct{}       { return c.done }
func (c *cancelAfterCtx) Value(any) any               { return nil }
func (c *cancelAfterCtx) Err() error {
	c.calls++
	if c.calls >= c.limit {
		return context.Canceled
	}
	return nil
}

func TestReviewCancellationDuringParse(t *testing.T) {
	ctx := &cancelAfterCtx{limit: 40, done: make(chan struct{})}
	src := []byte("type x = " + strings.Repeat("Integer | ", 500) + "Integer\n")
	_, err := Parse(ctx, src, Options{})
	if err != context.Canceled {
		t.Fatalf("mid-parse cancellation err = %v (calls=%d)", err, ctx.calls)
	}
	// Empty fragments must not report success with nil models.
	for name, fn := range map[string]func(context.Context, []byte, Options) (*Result, error){
		"type":         ParseType,
		"method type":  ParseMethodType,
		"type params":  ParseTypeParams,
		"method tpars": ParseMethodTypeParams,
	} {
		r, err := fn(context.Background(), []byte("  \n"), Options{})
		if err != nil {
			t.Fatalf("%s empty err: %v", name, err)
		}
		if r.FullyParsed || len(r.Diagnostics) == 0 {
			t.Fatalf("%s empty fragment accepted: fully=%v diags=%+v", name, r.FullyParsed, r.Diagnostics)
		}
	}
}

func TestReviewOperatorsLiteralsAndSymbols(t *testing.T) {
	src := `class Ops
  def <=>: (Integer, Integer) -> Integer
  def ===: (untyped) -> bool
  def =~: (untyped) -> Integer
  def !~: (untyped) -> bool
end
`
	res := parseRBS(t, src, Options{})
	if !res.FullyParsed {
		t.Fatalf("operator methods rejected: %+v", res.Diagnostics)
	}
	nums := parseRBS(t, "type x = +42 | -42 | 1_000 | -1_000\n", Options{})
	if !nums.FullyParsed {
		t.Fatalf("numeric literals rejected: %+v", nums.Diagnostics)
	}
	spaced := parseRBS(t, "type x = - 42\n", Options{})
	if spaced.FullyParsed {
		t.Fatal("spaced sign accepted")
	}
	str := parseRBS(t, "type x = \"line1\nline2\" | \"\\u0123\\n\" | :$LOAD_PATH | :@foo | :@@bar | :`quoted`\n", Options{})
	if !str.FullyParsed {
		t.Fatalf("strings/symbols rejected: %+v", str.Diagnostics)
	}
	// Verify \u escape decoded to actual UTF-8 character.
	foundDecoded := false
	for _, d := range str.Declarations {
		if d.Kind == rbssyntax.DeclTypeAlias && d.Type != nil {
			var walk func(*rbssyntax.Type)
			walk = func(ty *rbssyntax.Type) {
				if ty == nil {
					return
				}
				if ty.Kind == rbssyntax.TypeLiteral && ty.Value == "ģ\n" {
					foundDecoded = true
				}
				walk(ty.Left)
				walk(ty.Right)
			}
			walk(d.Type)
		}
	}
	if !foundDecoded {
		t.Fatal("unicode escape not decoded")
	}
	for _, bad := range []string{"type x = \"\\u12\"\n", "type x = \"\\xZZ\"\n"} {
		r := parseRBS(t, bad, Options{})
		if r.FullyParsed || !hasRBSCode(r, "rbs/invalid-literal") {
			t.Fatalf("bad escape accepted: %s diags=%+v", bad, r.Diagnostics)
		}
	}
	if r := parseRBS(t, "type x = Foo[]\n", Options{}); r.FullyParsed || !hasRBSCode(r, "rbs/expected-token") {
		t.Fatalf("empty type args accepted: %+v", r.Diagnostics)
	}
	if r := parseRBS(t, "use ::*\n", Options{}); !r.FullyParsed {
		t.Fatalf("use ::* rejected: %+v", r.Diagnostics)
	}
}

func TestReviewGenericsAndContextValidation(t *testing.T) {
	bad := []string{
		"class A[T, T]\nend\n",
		"class A[]\nend\n",
		"def x: [] () -> void\n",
		"def f: [T = Integer] (T) -> T\n",
		"class A[T = Integer, U]\nend\n",
		"class A < 123\nend\n",
		"module M : 123\nend\n",
		"module M : Integer | String\nend\n",
		"class A\n  include 123\nend\n",
		"class A\n  extend A | B\nend\n",
		"interface _I\n  attr_reader x: Integer\nend\n",
		"interface _I\n  @x: Integer\nend\n",
		"interface _I\n  extend Foo\nend\n",
		"class A = bar\n",
		"type x = singleton(foo)\n",
		"Foo::bar: Integer\n",
		"$: Integer\n",
		"class A\n  public def self?.f: () -> void\nend\n",
		"type é = Integer\n",
		"type x = 日本語\n",
	}
	for _, src := range bad {
		res := parseRBS(t, src, Options{})
		if res.FullyParsed || len(res.Diagnostics) == 0 {
			t.Errorf("invalid RBS accepted: %q", src)
		}
	}
	// Method-type self binding without a parameter list.
	res := parseRBS(t, "class A\n  def x: [self: String] -> void\nend\n", Options{})
	if !res.FullyParsed {
		t.Fatalf("self binding without params rejected: %+v", res.Diagnostics)
	}
	m := res.Declarations[0].Members[0]
	if len(m.MethodTypes) != 1 || m.MethodTypes[0].SelfBinding == nil || m.MethodTypes[0].SelfBinding.Name != "String" {
		t.Fatalf("self binding = %+v", m.MethodTypes)
	}
}

func TestReviewFragmentSpansAndASTInvariants(t *testing.T) {
	parent := []byte("prefix\ntype x = Integer\nclass Foo = Bar\nmodule M = Kernel\nCONST: Integer\n")
	frag := []byte("type x = Integer\nclass Foo = Bar\nmodule M = Kernel\nCONST: Integer\n")
	base := len("prefix\n")
	res, err := ParseDeclarations(context.Background(), frag, Options{Path: "f.rbs", ParentSource: parent, BaseOffset: base})
	if err != nil || !res.FullyParsed {
		t.Fatalf("fragment parse: %v diags=%+v", err, res.Diagnostics)
	}
	for _, d := range res.Declarations {
		if got := string(parent[d.NameSpan.Start:d.NameSpan.End]); got != d.Name {
			t.Errorf("NameSpan mismatch for %s: got %q span=%v", d.Name, got, d.NameSpan)
		}
		if d.Kind == rbssyntax.DeclClassAlias || d.Kind == rbssyntax.DeclModuleAlias {
			if got := string(parent[d.AliasSpan.Start:d.AliasSpan.End]); got != d.AliasTarget {
				t.Errorf("AliasSpan mismatch for %s: got %q span=%v", d.Name, got, d.AliasSpan)
			}
		}
	}
	// BaseOffset without ParentSource should still produce valid ranges.
	bres, err := ParseDeclarations(context.Background(), []byte("type x = Integer\n"), Options{Path: "f.rbs", BaseOffset: 10})
	if err != nil || !bres.FullyParsed {
		t.Fatalf("base offset parse: %v diags=%+v", err, bres.Diagnostics)
	}
	if r := bres.Range(bres.Declarations[0].Span); r.StartOffset != 10 || r.EndOffset != 26 {
		t.Fatalf("base offset range = %+v", r)
	}
	// Recovered spans must be ordered and contain all children/tokens.
	for _, src := range []string{"[T, , U]", "( , Integer) -> void", "class A\n ???\nend\n", "%a{meta}\nclass B\nend\n"} {
		r := parseRBS(t, src, Options{})
		checkNodeSpans(t, r.Program.Root, r.Program.Root.Span)
		for _, tok := range r.Tokens {
			if tok.Span.Start > tok.Span.End {
				t.Fatalf("inverted token span %+v for %q", tok, src)
			}
		}
		if r.NodeAt(0) == nil {
			t.Fatalf("NodeAt nil for %q", src)
		}
	}
	// Error node reachable via NodeAt inside class.
	errRes := parseRBS(t, "class A\n ???\nend\n", Options{})
	off := strings.Index("class A\n ???\nend\n", "???")
	if n := errRes.NodeAt(off); n == nil || !n.HasErrors() {
		t.Fatalf("NodeAt did not reach error node: %+v", n)
	}
}

func checkNodeSpans(t *testing.T, n *rbssyntax.Node, root rbssyntax.Span) {
	t.Helper()
	if n == nil {
		return
	}
	if n.Span.Start > n.Span.End {
		t.Fatalf("inverted node span: %+v", n.Span)
	}
	if n.Span.Start < root.Start || n.Span.End > root.End {
		t.Fatalf("node %s span %+v outside root %+v", n.Kind, n.Span, root)
	}
	for _, c := range n.Children {
		checkNodeSpans(t, c, root)
		if c.Span.Start < n.Span.Start || c.Span.End > n.Span.End {
			t.Fatalf("child %s span %+v outside parent %s %+v", c.Kind, c.Span, n.Kind, n.Span)
		}
	}
}

func TestReviewSerializerFlagsAndTypedModel(t *testing.T) {
	res := parseRBS(t, "class A\n  def x: (Integer) -> String\nend\n", Options{})
	out, err := res.SerializeJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{`"canFormat": true`, `"file": {`, `"declarations": [`, `"limitExceeded"`} {
		if want == `"limitExceeded"` {
			// limitExceeded is omitempty; validate via limited result below.
			continue
		}
		if !strings.Contains(s, want) {
			t.Fatalf("serializer missing %s:\n%s", want, s[:min(len(s), 400)])
		}
	}
	lim := parseRBS(t, "class A\nend", Options{MaxInputBytes: 3})
	lout, err := lim.SerializeJSON(false)
	if err != nil || !strings.Contains(string(lout), `"limitExceeded":true`) {
		t.Fatalf("limited serializer = %v %s", err, lout)
	}
}

func TestReviewRound2Fixes(t *testing.T) {
	// Fragment diagnostics must be mapped exactly once with BaseOffset.
	parent := []byte("xxxxxxxxxx\nclass A < 123\nend\n")
	frag := []byte("class A < 123\nend\n")
	res, err := ParseDeclarations(context.Background(), frag, Options{Path: "f.rbs", ParentSource: parent, BaseOffset: 11})
	if err != nil {
		t.Fatal(err)
	}
	if res.FullyParsed || len(res.Diagnostics) == 0 {
		t.Fatalf("expected superclass diagnostic: %+v", res.Diagnostics)
	}
	d := res.Diagnostics[0]
	if d.Range.StartOffset < 11 || d.Range.EndOffset > len(parent) || string(parent[d.Range.StartOffset:d.Range.EndOffset]) != "123" {
		t.Fatalf("fragment diagnostic range not mapped once: %+v slice=%q", d.Range, parent[max0(d.Range.StartOffset):d.Range.EndOffset])
	}
	checkNodeSpans(t, res.Program.Root, res.Program.Root.Span)
	// NodeAt uses half-open spans.
	nres := parseRBS(t, "%a{a}%a{b}\nclass A\nend\n", Options{})
	n := nres.NodeAt(5)
	if n == nil || n.Extra != "%a{b}" {
		t.Fatalf("NodeAt boundary = %+v", n)
	}
	// Standalone CR is whitespace, not a line break; same-line visibility+alias is invalid.
	crRes, err := Parse(context.Background(), []byte("type x = Integer\rtype y = String\n"), Options{})
	if err != nil || !crRes.FullyParsed {
		t.Fatalf("CR RBS parse: %v %+v", err, crRes.Diagnostics)
	}
	foundWS := false
	for _, tok := range crRes.Tokens {
		if tok.Span.Start == 16 && tok.Kind == rbssyntax.TokenWhitespace && tok.Lexeme == "\r" {
			foundWS = true
		}
	}
	if !foundWS {
		t.Fatalf("standalone CR not lexed as whitespace: %+v", crRes.Tokens)
	}
	visRes := parseRBS(t, "class A\r  private\r  alias y x\nend\n", Options{})
	if visRes.FullyParsed {
		t.Fatal("standalone CR counted as newline for visibility member")
	}
	// NUL in quoted symbol is rejected.
	nulRes := parseRBS(t, "type x = :\"a\x00b\"\n", Options{})
	if nulRes.FullyParsed || !hasRBSCode(nulRes, "rbs/invalid-literal") {
		t.Fatalf("NUL quoted symbol accepted: %+v", nulRes.Diagnostics)
	}
	// Two-character interface names are valid.
	if r := parseRBS(t, "interface _A\nend\n", Options{}); !r.FullyParsed {
		t.Fatalf("interface _A rejected: %+v", r.Diagnostics)
	}
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func TestReviewRound3Fixes(t *testing.T) {
	// Nested declarations are represented in the parent declaration model.
	nested := parseRBS(t, "module Outer\n  class Inner\n    def x: () -> void\n  end\nend\n", Options{})
	if !nested.FullyParsed || len(nested.Declarations) != 1 || len(nested.Declarations[0].Nested) != 1 || nested.Declarations[0].Nested[0].Name != "Inner" {
		t.Fatalf("nested declaration parse: fully=%v diags=%+v decls=%+v", nested.FullyParsed, nested.Diagnostics, nested.Declarations)
	}
	// Bare CR stays inside comments (does not terminate them).
	crComment := parseRBS(t, "# c\rtype x = Integer\n", Options{})
	if !crComment.FullyParsed || len(crComment.Declarations) != 0 {
		t.Fatalf("bare CR comment parse: fully=%v decls=%+v diags=%+v", crComment.FullyParsed, crComment.Declarations, crComment.Diagnostics)
	}
	// Single-quoted strings/symbols treat \\x/\\u literally.
	if r := parseRBS(t, "type x = 'a\\x' | :'a\\u12'\n", Options{}); !r.FullyParsed {
		t.Fatalf("single quoted escapes rejected: %+v", r.Diagnostics)
	}
	// Parameter grammar: keyword parameter names can be keywords; duplicates and (?) with block reject.
	if r := parseRBS(t, "class A\n  def f: (type: Integer, nil: String, return: bool) -> void\nend\n", Options{}); !r.FullyParsed {
		t.Fatalf("keyword param names rejected: %+v", r.Diagnostics)
	}
	for _, src := range []string{
		"class A\n  def f: (a: Integer, a: String) -> void\nend\n",
		"class A\n  def f: (?) { () -> void } -> void\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid params accepted:\n%s", src)
		}
	}
	// Generic parameter names must be uppercase type variables.
	for _, src := range []string{"class A[t]\nend\n", "class A[_I]\nend\n"} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid generic param name accepted: %q", src)
		}
	}
	// skip/return are valid alias names/references per pinned parser.
	aliasSkip := parseRBS(t, "type skip = Integer\ntype return = String\ntype x = skip | return\n", Options{})
	if !aliasSkip.FullyParsed {
		t.Fatalf("skip/return aliases rejected: %+v", aliasSkip.Diagnostics)
	}
	// singleton module self type arguments are forbidden.
	if r := parseRBS(t, "module M : singleton(Model)[Model]\nend\n", Options{}); r.FullyParsed {
		t.Fatal("singleton module self args accepted")
	}
	// Annotations on variable and visibility members are invalid.
	for _, src := range []string{
		"class A\n  %a{x}\n  @x: Integer\nend\n",
		"class A\n  %a{x}\n  private\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("annotated variable/visibility accepted:\n%s", src)
		}
	}
	// Interface self-alias and mixed self aliases rejected.
	for _, src := range []string{
		"interface _I\n  alias self.a self.b\nend\n",
		"class A\n  alias self.a b\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid alias form accepted:\n%s", src)
		}
	}
	// Record literal => keys and duplicate keys.
	if r := parseRBS(t, "type t = { :a => Integer, \"b\" => String }\n", Options{}); !r.FullyParsed {
		t.Fatalf("record => keys rejected: %+v", r.Diagnostics)
	}
	if r := parseRBS(t, "type t = { a: Integer, a: String }\n", Options{}); r.FullyParsed {
		t.Fatal("duplicate record keys accepted")
	}
	// @rbs ivar and special globals; invalid quoted method names.
	if r := parseRBS(t, "class A\n  @rbs: String\n  self.@rbs: Integer\n  attr_reader x (@rbs): String\n  def x: () -> void\nend\n$0: Integer\n$1: Integer\n$-w: bool\n$~: untyped\n", Options{}); !r.FullyParsed {
		t.Fatalf("@rbs ivar/special globals rejected: %+v", r.Diagnostics)
	}
	for _, src := range []string{"class A\n  def ``: () -> void\nend\n", "class A\n  def ` `: () -> void\nend\n", "class A\n  def `:x`: () -> void\nend\n"} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid quoted method accepted: %q", src)
		}
	}
}

func TestReviewRound4Fixes(t *testing.T) {
	// ParseMethodTypes rejects a trailing `|` and builds method-type nodes.
	r, err := ParseMethodTypes(context.Background(), []byte("(Integer) -> String |"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.FullyParsed || len(r.MethodTypes) != 1 {
		t.Fatalf("trailing | accepted: fully=%v mts=%d diags=%+v", r.FullyParsed, len(r.MethodTypes), r.Diagnostics)
	}
	list, err := ParseMethodTypes(context.Background(), []byte("(Integer) -> String | ..."), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !list.FullyParsed || !list.OverloadInherit || list.Program == nil || list.Program.Root == nil || len(list.Program.Root.Children) == 0 {
		t.Fatalf("method types program: %+v", list.Program)
	}
	if list.Program.Root.Extra != "overload-inherit" {
		t.Fatalf("overload inherit extra = %q", list.Program.Root.Extra)
	}
	foundMethodType := false
	for _, child := range list.Program.Root.Children {
		if child.Field == "methodType" && child.Kind == rbssyntax.NodeMethodType {
			foundMethodType = true
		}
	}
	if !foundMethodType {
		t.Fatalf("program method-type nodes missing: %+v", list.Program.Root.Children)
	}
	if n := list.NodeAt(1); n == nil || n == list.Program.Root {
		t.Fatalf("NodeAt method type = %+v", n)
	}
	// NUL in quoted literals rejected even through escape paths.
	for _, src := range []string{
		"type x = \"\\\x00\"\n",
		"type x = \"\\x00\"\n",
		"type x = \"\\u0000\"\n",
		"type x = \"\\0\"\n",
		"type x = '\\\x00'\n",
		"type x = :\"\\x00\"\n",
		"type x = :'\\\x00'\n",
	} {
		if rr := parseRBS(t, src, Options{}); rr.FullyParsed || !hasRBSCode(rr, "rbs/invalid-literal") {
			t.Errorf("escaped NUL accepted: %q -> %+v", src, rr.Diagnostics)
		}
	}
	// Special globals and $-, backtick operator names.
	if rr := parseRBS(t, "$$: Integer\n$.: Integer\n$\\: Integer\n$-w: bool\n", Options{}); !rr.FullyParsed {
		t.Fatalf("special globals rejected: %+v", rr.Diagnostics)
	}
	if rr := parseRBS(t, "$-: Integer\n", Options{}); rr.FullyParsed {
		t.Fatal("invalid $- global accepted")
	}
	if rr := parseRBS(t, "class A\n  def `: () -> String\n  def `a b`: () -> void\nend\n", Options{}); !rr.FullyParsed {
		t.Fatalf("backtick operator rejected: %+v", rr.Diagnostics)
	}
	// Record separators and normalized duplicate detection.
	validRecord := parseRBS(t, "type t = { a: Integer, \"b\" => String, :c => Symbol, 1 => Integer }\n", Options{})
	if !validRecord.FullyParsed {
		t.Fatalf("valid record rejected: %+v", validRecord.Diagnostics)
	}
	for _, src := range []string{
		"type t = { \"a\": Integer }\n",
		"type t = { a => Integer }\n",
		"type t = { :a: Integer }\n",
		"type t = { a: Integer, :a => String }\n",
		"type t = { a: Integer, \"a\" => String }\n",
	} {
		if rr := parseRBS(t, src, Options{}); rr.FullyParsed {
			t.Errorf("invalid record accepted: %s", src)
		}
	}
	// __todo__ base type.
	if rr := parseRBS(t, "type x = __todo__\nclass A\n  def x: () -> __todo__\nend\n", Options{}); !rr.FullyParsed {
		t.Fatalf("__todo__ rejected: %+v", rr.Diagnostics)
	}
}

func TestReviewRound5Fixes(t *testing.T) {
	// Pinned quoted-method lexing: bare backticks remain operators.
	if r := parseRBS(t, "class A\n  alias ` `\nend\n", Options{}); !r.FullyParsed {
		t.Fatalf("backtick alias operators rejected: %+v", r.Diagnostics)
	}
	if r := parseRBS(t, "class A\n  def `: () -> void # comment with `\nend\n", Options{}); !r.FullyParsed {
		t.Fatalf("backtick method with comment backtick rejected: %+v", r.Diagnostics)
	}
	// Integer record keys normalize before duplicate checks.
	for _, src := range []string{
		"type x = { 1 => Integer, +1 => Integer }\n",
		"type x = { 1_0 => Integer, 10 => Integer }\n",
		"type x = { 0 => Integer, -0 => Integer }\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("duplicate normalized integer record key accepted: %s", src)
		}
	}
	// A lexer error token already diagnosed by the parser yields one diagnostic.
	for _, src := range []string{"$\n", "$-\n"} {
		r := parseRBS(t, src, Options{})
		if r.FullyParsed || len(r.Diagnostics) != 1 {
			t.Errorf("duplicate/cascading lexer diagnostics for %q: fully=%v diags=%+v", src, r.FullyParsed, r.Diagnostics)
		}
	}
}

func TestReviewRound6Fixes(t *testing.T) {
	// Contextual base-type restrictions match pinned RBS.
	for _, src := range []string{
		"type x = void\n",
		"type x = self\n",
		"type x = instance\n",
		"type x = class\n",
		"$g: void\n",
		"G: void\n",
		"class A[T < void]\nend\n",
		"class A\n  @x: void\nend\n",
		"class A\n  attr_reader x: void\nend\n",
		"class A\n  def f: (void) -> void\nend\n",
		"module M : void\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("contextual base accepted:\n%s", src)
		}
	}
	for _, src := range []string{
		"class A\n  def f: () -> void\n  def g: () -> self\n  def self.h: () -> class\n  def i: () -> instance\nend\n",
		"class A\n  def f: () { (Integer) -> void } -> void\nend\n",
		"class A\n  def f: () -> ^() -> void\nend\n",
		"class A[T = void]\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); !r.FullyParsed {
			t.Errorf("valid contextual base rejected:\n%s\n%+v", src, r.Diagnostics)
		}
	}
	// Method/block/proc returns are optional simple types; unions/intersections need parentheses.
	for _, src := range []string{
		"class A\n  def f: () -> Integer & String\nend\n",
		"class A\n  def f: () { () -> A | B } -> void\nend\n",
		"type x = ^() -> A & B\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			// ^() -> A & B is valid as intersection(proc, B), so check AST below instead.
			if src != "type x = ^() -> A & B\n" {
				t.Errorf("unparenthesized return intersection/union accepted:\n%s", src)
			}
		}
	}
	unionProc := parseRBS(t, "type x = ^() -> A | B\n", Options{})
	if !unionProc.FullyParsed || unionProc.Declarations[0].Type == nil || unionProc.Declarations[0].Type.Kind != rbssyntax.TypeUnion {
		t.Fatalf("proc union precedence: %+v", unionProc.Declarations[0].Type)
	}
	u := unionProc.Declarations[0].Type
	if u.Left == nil || u.Left.Kind != rbssyntax.TypeProc || u.Right == nil || u.Right.Name != "B" {
		t.Fatalf("proc union precedence left/right: %+v", u)
	}
	interProc := parseRBS(t, "type x = ^() -> A & B\n", Options{})
	if !interProc.FullyParsed || interProc.Declarations[0].Type == nil || interProc.Declarations[0].Type.Kind != rbssyntax.TypeIntersection {
		t.Fatalf("proc intersection precedence: %+v", interProc.Declarations[0].Type)
	}
	// MaxErrors also bounds lexer-only diagnostics and reports limit-exceeded.
	manyLex := []byte("type x = \"\\x00\"\n")
	for i := 0; i < 4; i++ {
		manyLex = append(manyLex, []byte("type x = \"\\x00\"\n")...)
	}
	capRes, err := Parse(context.Background(), manyLex, Options{MaxErrors: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !capRes.LimitExceeded() || len(capRes.Diagnostics) > 2 || !hasRBSCode(capRes, "rbs/limit-exceeded") {
		t.Fatalf("MaxErrors lexer cap: limit=%v diags=%+v", capRes.LimitExceeded(), capRes.Diagnostics)
	}
	// Quoted-method lexing never consumes comment text or crosses lines.
	for _, src := range []string{
		"class A\n  def `foo: () -> void # comment `\nend\n",
		"class A\n  def `foo: () -> void\n  def bar: () -> void\nend\n# comment `\n",
	} {
		r, _ := Parse(context.Background(), []byte(src), Options{})
		for _, tok := range r.Tokens {
			if tok.Kind == rbssyntax.TokenQuotedMethod && strings.Contains(tok.Lexeme, "#") {
				t.Errorf("quoted method consumed comment: %+v", tok)
			}
			if tok.Kind == rbssyntax.TokenQuotedMethod && strings.Contains(tok.Lexeme, "\n") {
				t.Errorf("quoted method crossed line: %+v", tok)
			}
		}
	}
	// Pinned global/annotated symbol literals.
	for _, src := range []string{"type x = :$0\n", "type x = :$~\n", "type x = :@foo!\n", "type x = :@@bar?\n"} {
		if r := parseRBS(t, src, Options{}); !r.FullyParsed {
			t.Errorf("valid symbol rejected: %q %+v", src, r.Diagnostics)
		}
	}
	// Invalid multi-suffix method names rejected.
	for _, src := range []string{
		"class A\n  def foo?=: () -> void\nend\n",
		"class A\n  def foo!=: () -> void\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid method suffix combination accepted: %q", src)
		}
	}
}

func TestReviewRound7ContextsAndQuoting(t *testing.T) {
	for _, src := range []string{
		"class A\n  def f: () -> void?\nend\n",
		"class A\n  def f: () -> (void | Integer)\nend\n",
		"class A\n  def f: () -> (Integer | void)\nend\n",
		"class A\n  def f: () -> [void]\nend\n",
		"class A\n  def f: () -> { a: void }\nend\n",
		"class A[T = void?]\nend\n",
		"class A\n  def f: () { () -> void? } -> void\nend\n",
		"class A\n  def f: () -> ^() -> void?\nend\n",
		"interface _I\n  include _J[class]\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid contextual type accepted:\n%s", src)
		}
	}
	for _, src := range []string{
		"type x = Array[self]\n",
		"type x = Array[void]\n",
		"type x = singleton(Foo)[void]\n",
		"class A < Base[void]\nend\n",
		"class A\n  include Mixin[void]\nend\n",
		"class A\n  include Mixin[class]\nend\n",
		"interface _I\n  include _J[void]\nend\n",
		"class A\n  def f: () -> (void)\nend\n",
		"class A\n  def f: () -> void\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); !r.FullyParsed {
			t.Errorf("pinned-valid contextual type rejected:\n%s\n%+v", src, r.Diagnostics)
		}
	}
	for _, src := range []string{
		"class A\n  def `a # b`: () -> void\nend\n",
		"class A\n  def `a\t#b`: () -> void\nend\n",
	} {
		if r := parseRBS(t, src, Options{}); !r.FullyParsed {
			t.Errorf("quoted method with # rejected: %q %+v", src, r.Diagnostics)
		}
	}
}

func TestReviewRound8UseAndQuotedComments(t *testing.T) {
	for _, src := range []string{
		"use Foo as bar\n",
		"use bar as Baz\n",
		"use _I as Foo\n",
		"use Foo as Bar::Baz\n",
		"use Foo,\n",
		"use Foo::bar::*\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid use clause accepted: %q", src)
		}
	}
	for _, src := range []string{
		"use Foo as Bar\n",
		"use bar as baz\n",
		"use _I as _J\n",
		"use Foo::Bar as Baz\n",
		"use Foo::t as x\n",
		"use Foo::*\n",
		"use ::*\n",
		"use skip\n",
		"use Foo::return\n",
		"use skip as next\n",
	} {
		if r := parseRBS(t, src, Options{}); !r.FullyParsed {
			t.Errorf("valid use clause rejected: %q %+v", src, r.Diagnostics)
		}
	}
	validHash := parseRBS(t, "class A\n  def `a # b`\n  : () -> void\nend\n", Options{})
	if !validHash.FullyParsed {
		t.Fatalf("quoted method with hash across newline rejected: %+v", validHash.Diagnostics)
	}
	for _, src := range []string{
		"class A\n  def `foo: () -> void # comment `\nend\n",
		"class A\n  def `foo: () -> void#comment `\nend\n",
		"class A\n  def `foo: () -> void#comment ` more\nend\n",
	} {
		r, _ := Parse(context.Background(), []byte(src), Options{})
		for _, tok := range r.Tokens {
			if tok.Kind == rbssyntax.TokenQuotedMethod && strings.Contains(tok.Lexeme, "#") {
				t.Errorf("comment text consumed as quoted method for %q: %+v", src, tok)
			}
		}
	}
}

func TestReviewRound9QuotedAliasAndBracketAdjacency(t *testing.T) {
	r := parseRBS(t, "class A\n  alias `a # b` foo\nend\n", Options{})
	if !r.FullyParsed {
		t.Fatalf("hash quoted alias rejected: %+v", r.Diagnostics)
	}
	decl := r.Declarations[0]
	if len(decl.Members) != 1 || decl.Members[0].Kind != rbssyntax.MemberAlias || decl.Members[0].Name != "a # b" || decl.Members[0].Target != "foo" {
		t.Fatalf("hash quoted alias parsed as: %+v", decl.Members)
	}
	if r := parseRBS(t, "class A\n  def [ ]: () -> void\nend\n", Options{}); r.FullyParsed {
		t.Fatal("non-adjacent [] method name accepted")
	}
}

func TestReviewRound10Fixes(t *testing.T) {
	// Malformed trailing use clauses are diagnosed.
	for _, src := range []string{
		"use Foo, 123\nclass A\nend\n",
		"use Foo,,\n",
		"use Foo, ::\n",
		"use ::\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("malformed use clause accepted: %q", src)
		}
	}
	for _, frag := range []string{"Foo, 123", "Foo,,"} {
		r, err := ParseUseClauses(context.Background(), []byte(frag), Options{})
		if err != nil {
			t.Fatal(err)
		}
		if r.FullyParsed {
			t.Errorf("malformed use fragment accepted: %q", frag)
		}
	}
	// Fragment diagnostics around void union/intersection map once.
	parent := []byte("0123456789(void | Integer)xxxx")
	r, err := ParseType(context.Background(), []byte("(void | Integer)"), Options{Path: "p", ParentSource: parent, BaseOffset: 10})
	if err != nil {
		t.Fatal(err)
	}
	if r.FullyParsed || len(r.Diagnostics) == 0 || r.Diagnostics[0].Range.StartOffset != 11 || r.Diagnostics[0].Range.EndOffset != 15 {
		t.Fatalf("fragment void range = %+v", r.Diagnostics)
	}
	// Qualified type name validation and qualified skip/return aliases.
	for _, src := range []string{
		"type x = foo::Bar\n",
		"type x = é::Foo\n",
		"type x = _I::Foo\n",
	} {
		if r := parseRBS(t, src, Options{}); r.FullyParsed {
			t.Errorf("invalid qualified type name accepted: %q", src)
		}
	}
	for _, src := range []string{
		"type x = Foo::skip\n",
		"type Foo::skip = Integer\n",
		"type x = Foo::Bar\n",
		"type x = Foo::_I\n",
		"type x = Foo::t\n",
	} {
		if r := parseRBS(t, src, Options{}); !r.FullyParsed {
			t.Errorf("valid qualified type name rejected: %q %+v", src, r.Diagnostics)
		}
	}
	// Hash-containing quoted names with punctuation remain valid in alias context.
	for _, name := range []string{"a # b: c", "a # b>c"} {
		src := "class A\n  alias `" + name + "` foo\nend\n"
		r := parseRBS(t, src, Options{})
		if !r.FullyParsed || len(r.Declarations) == 0 || len(r.Declarations[0].Members) != 1 || r.Declarations[0].Members[0].Name != name {
			t.Errorf("quoted alias %q failed: %+v", name, r.Diagnostics)
		}
	}
	// NodeAt falls back to CST for comment offsets.
	commentRes := parseRBS(t, "# comment\nclass A\nend\n", Options{})
	if n := commentRes.NodeAt(1); n == nil || n.Kind == rbssyntax.NodeProgram {
		t.Fatalf("NodeAt comment fallback = %+v", n)
	}
}

func TestReviewRound11Fixes(t *testing.T) {
	// ParseType/ParseMethodType default contexts reject contextual bases.
	for _, frag := range []string{"void", "self", "instance", "class"} {
		if r, err := ParseType(context.Background(), []byte(frag), Options{}); err != nil || r.FullyParsed {
			t.Errorf("ParseType(%q) accepted contextual base: err=%v diags=%+v", frag, err, r.Diagnostics)
		}
	}
	if r, err := ParseMethodType(context.Background(), []byte("() -> void"), Options{}); err != nil || !r.FullyParsed {
		t.Errorf("valid method type rejected: err=%v diags=%+v", err, r.Diagnostics)
	}
	if r, err := ParseMethodType(context.Background(), []byte("(void) -> void"), Options{}); err != nil || r.FullyParsed {
		t.Errorf("method type void parameter accepted: err=%v diags=%+v", err, r.Diagnostics)
	}
	// Valid skip/return type-alias use clauses.
	for _, src := range []string{
		"type skip = Integer\nuse skip\n",
		"type Foo::return = Integer\nuse Foo::return\n",
	} {
		if r := parseRBS(t, src, Options{}); !r.FullyParsed {
			t.Errorf("valid skip/return use clause rejected:\n%s\n%+v", src, r.Diagnostics)
		}
	}
	// Unbracketed generic parameters reject a trailing comma.
	if r, err := ParseTypeParams(context.Background(), []byte("T,"), Options{}); err != nil || r.FullyParsed {
		t.Errorf("trailing comma unbracketed params accepted: err=%v diags=%+v", err, r.Diagnostics)
	}
	// Quoted alias second target with punctuation.
	r := parseRBS(t, "class A\n  alias foo `a:b # c`\nend\n", Options{})
	if !r.FullyParsed || len(r.Declarations) == 0 || len(r.Declarations[0].Members) != 1 || r.Declarations[0].Members[0].Name != "foo" || r.Declarations[0].Members[0].Target != "a:b # c" {
		t.Fatalf("quoted alias second target failed: %+v members=%+v", r.Diagnostics, r.Declarations[0].Members)
	}
}

func TestReviewRound12Fixes(t *testing.T) {
	// Nested declarations obey MaxNestingDepth.
	deepClasses := strings.Repeat("class A\n", 20) + strings.Repeat("end\n", 20)
	r := parseRBS(t, deepClasses, Options{MaxNestingDepth: 5})
	if r.FullyParsed || !r.LimitExceeded() || !hasRBSCode(r, "rbs/limit-exceeded") {
		t.Fatalf("nested declaration depth: fully=%v limit=%v diags=%+v", r.FullyParsed, r.LimitExceeded(), r.Diagnostics)
	}
	// Quoted alias names starting with self. are not self-receiver aliases.
	selfQuote := parseRBS(t, "class A\n  alias `self.foo` bar\nend\n", Options{})
	if !selfQuote.FullyParsed || len(selfQuote.Declarations[0].Members) != 1 || selfQuote.Declarations[0].Members[0].Name != "self.foo" {
		t.Fatalf("quoted self-prefixed alias rejected: %+v", selfQuote.Diagnostics)
	}
	// Lexer limit diagnostics preserve their specific messages.
	inSize, err := Parse(context.Background(), []byte("class A\nend\n"), Options{MaxInputBytes: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(inSize.Diagnostics) == 0 || !strings.Contains(inSize.Diagnostics[0].Message, "exceeds maximum input size") {
		t.Fatalf("input size limit message = %+v", inSize.Diagnostics)
	}
	tokLimit, err := Parse(context.Background(), []byte("class A\n  def x: () -> void\nend\n"), Options{MaxTokens: 2})
	if err != nil {
		t.Fatal(err)
	}
	foundTokenLimit := false
	for _, d := range tokLimit.Diagnostics {
		if d.Code == "rbs/limit-exceeded" && strings.Contains(d.Message, "token limit exceeded") {
			foundTokenLimit = true
		}
	}
	if !foundTokenLimit {
		t.Fatalf("token limit message = %+v", tokLimit.Diagnostics)
	}
}
