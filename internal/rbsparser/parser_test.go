package rbsparser

import (
	"context"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

func parseRBS(t *testing.T, src string, opts Options) *Result {
	t.Helper()
	res, err := Parse(context.Background(), []byte(src), opts)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if res.Tree == nil || res.Program == nil {
		t.Fatalf("nil tree/program: %+v", res)
	}
	if res.Tree.Reconstruct() != src {
		t.Fatalf("lossless mismatch:\n got %q\nwant %q", res.Tree.Reconstruct(), src)
	}
	return res
}

func TestParseAcceptedFullGrammar(t *testing.T) {
	cases := []string{
		"",
		"# comment only\n",
		"use RBS::Namespace, RBS::TypeName as TN, RBS::AST::*\n\nclass Foo\nend\n",
		"class Foo[A, unchecked out B < Bar, C > Baz = untyped] < Bar[String]\n  def initialize: (String name, ?Integer count, *Symbol rest, key: bool, ?name: String?, **untyped opts) -> void\n  def self.create: () -> Foo\n  def self?.sqrt: (Numeric) -> Numeric\n  def +: (Float) -> Float\n       | (Integer) -> Integer\n  def plus: [X] (X) { (X) -> X } -> X\n  private def hidden: () -> void\n  public\n  attr_reader id: Integer\n  attr_writer name (@raw_name) : String\n  private attr_accessor people (): Array[Person]\n  attr_reader self.kind: Symbol\n  @name: String\n  self.@value: Hash[Symbol, Key]\n  @@instances: Array[instance]\n  include Enumerable[String]\n  extend _LikeString\n  prepend Comparable\n  alias collect map\n  alias self.new self.create\nend\n",
		"module Enumerable[A, B] : _Each[A, B], singleton(Model)\n  def each: { (A) -> void } -> B\nend\n",
		"interface _Each[A, B]\n  def each: { (A) -> void } -> B\n  alias collect map\nend\n",
		"type subject = Attendee | Speaker\ntype list[out T] = [T, list[T]] | nil\ntype JSON::t = Integer | TrueClass | FalseClass | String | Hash[Symbol, t] | Array[t]\n",
		"module Foo = Kernel\nclass Bar = Array\n",
		"Person::DefaultEmailAddress: String\n$LOAD_PATH: Array[String]\n",
		"type base = bool | boolish | bot | top | untyped | nil | void\n",
		"type literals = \"hello\" | :to_s | 123 | -42 | true | false\n",
		"type collections = { id: Integer, name: String, ?extra: Symbol? } | [] | [String] | [Integer, String]\n",
		"type procs = ^(Integer, ?String size, key: bool) [self: String] { (Symbol) [self: bool] -> void } -> Array[String]\n",
		"type single = singleton(String) | singleton(::Hash)[Hash[Symbol, String]]\n",
		"type calls = Foo[Bar, Baz] | ::Top::Nested[Integer] | _ToS | ::Enumerator::_Each[String] | name | ::JSON::t\n",
		"class X\n  %a{foo: bar}\n  %a(bar)\n  %a[baz]\n  %a|qux|\n  %a<quux>\n  def foo: %a{meta} () -> (Integer | String)\n  def bar: () -> A | () -> B\n  def baz: () -> A\n       | ...\nend\n",
		"\xef\xbb\xbf# BOM + comment\r\nclass Crlf\r\n  def x: () -> void\r\nend\r\n",
		"def interface_like_quoted_not_top\n",
	}
	// Remove the intentionally invalid last case from accepted list.
	cases = cases[:len(cases)-1]
	cases = append(cases, "class Ops\n  def `weird name`: () -> void\n  def []: (Integer) -> String\n  def []=: (Integer, String) -> String\n  def +@: () -> self\nend\n")
	for _, src := range cases {
		res := parseRBS(t, src, Options{Path: "test.rbs"})
		if !res.FullyParsed || len(res.Diagnostics) != 0 {
			t.Errorf("expected accepted RBS:\n%s\ndiags=%+v", src, res.Diagnostics)
		}
	}
}

func TestParseDeclarationsAndTypes(t *testing.T) {
	res := parseRBS(t, "class Foo[T] < Bar\n  def x: (T) -> T\n  attr_reader y: Array[T]\nend\n", Options{})
	if len(res.Declarations) != 1 {
		t.Fatalf("declarations = %d", len(res.Declarations))
	}
	d := res.Declarations[0]
	if d.Kind != rbssyntax.DeclClass || d.Name != "Foo" || len(d.TypeParams) != 1 || d.TypeParams[0].Name != "T" || d.Super == nil || d.Super.Name != "Bar" {
		t.Fatalf("class model = %+v", d)
	}
	if len(d.Members) != 2 || d.Members[0].Kind != rbssyntax.MemberMethod || len(d.Members[0].MethodTypes) != 1 {
		t.Fatalf("members = %+v", d.Members)
	}
	mt := d.Members[0].MethodTypes[0]
	if len(mt.Params) != 1 || mt.Params[0].Type == nil || mt.Params[0].Type.Name != "T" || mt.Return == nil || mt.Return.Name != "T" {
		t.Fatalf("method type = %+v", mt)
	}

	tres, err := ParseType(context.Background(), []byte("Hash[Symbol, String?] | Array[Integer]"), Options{})
	if err != nil || !tres.FullyParsed || tres.Type == nil {
		t.Fatalf("ParseType failed: res=%+v err=%v", tres, err)
	}
	if tres.Type.Kind != rbssyntax.TypeUnion || tres.Type.Left == nil || tres.Type.Left.Kind != rbssyntax.TypeClass || len(tres.Type.Left.Args) != 2 {
		t.Fatalf("type model = %+v", tres.Type)
	}
	if tres.Type.Left.Args[1].Kind != rbssyntax.TypeOptional {
		t.Fatalf("optional arg = %+v", tres.Type.Left.Args[1])
	}

	mres, err := ParseMethodType(context.Background(), []byte("(Integer, ?String) { (Symbol) -> void } -> String"), Options{})
	if err != nil || !mres.FullyParsed || mres.MethodType == nil || len(mres.MethodType.Params) != 2 || mres.MethodType.Block == nil || mres.MethodType.Return == nil {
		t.Fatalf("ParseMethodType failed: res=%+v err=%v", mres, err)
	}
}

func TestParseFragmentsOffsetMapping(t *testing.T) {
	parent := []byte("abc\n  () -> void\n")
	frag := []byte("() -> void")
	res, err := ParseMethodType(context.Background(), frag, Options{Path: "x.rb", ParentSource: parent, BaseOffset: 6})
	if err != nil {
		t.Fatal(err)
	}
	if !res.FullyParsed || res.MethodType == nil {
		t.Fatalf("fragment failed: %+v", res.Diagnostics)
	}
	if res.MethodType.Span.Start != 6 || res.MethodType.Span.End != 16 || res.MethodType.Return == nil {
		t.Fatalf("fragment span = %+v", res.MethodType.Span)
	}
}

func TestParseRejectedAndRecovery(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code string
	}{
		{"unterminated string", "type x = \"abc\n", "rbs/unterminated-construct"},
		{"unterminated annotation", "class A\n  %a{unterminated\nend\n", "rbs/unterminated-construct"},
		{"missing end", "class A\n  def x: () -> void\n", "rbs/expected-token"},
		{"unexpected token", "class A\n  ???\nend\n", "rbs/unexpected-token"},
		{"invalid literal", "type x = 12abc\n", "rbs/invalid-literal"},
		{"missing type", "type x =\n", "rbs/expected-token"},
		{"invalid interface", "interface _A\n  def self.x: () -> void\nend\n", "rbs/unexpected-token"},
		{"invalid interface include", "interface _A\n  include Foo\nend\n", "rbs/unexpected-token"},
		{"visibility same line", "class A\n  private def x: () -> void\n\n  private alias y x\nend\n", "rbs/unexpected-token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := parseRBS(t, tc.src, Options{Path: "bad.rbs"})
			if res.FullyParsed {
				t.Fatalf("expected rejected input; parsed ok")
			}
			found := false
			for _, d := range res.Diagnostics {
				if d.Code == tc.code {
					found = true
					if d.Provider != "rbs" || d.Range.Start.Line < 1 {
						t.Fatalf("bad diagnostic: %+v", d)
					}
				}
			}
			if !found {
				t.Fatalf("missing code %s; diags=%+v", tc.code, res.Diagnostics)
			}
		})
	}
}

func TestParseInvalidUTF8AndLimits(t *testing.T) {
	res, err := Parse(context.Background(), []byte("type x = \xff\n"), Options{Path: "bad.rbs"})
	if err != nil {
		t.Fatal(err)
	}
	if res.FullyParsed || len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "syntax/invalid-utf8" || res.Diagnostics[0].Provider != "syntax" {
		t.Fatalf("invalid utf8 result = %+v", res.Diagnostics)
	}
	if res.Tree.Reconstruct() != "type x = \xff\n" {
		t.Fatal("invalid utf8 source not preserved")
	}
	lim, err := Parse(context.Background(), []byte("type x = Integer\n"), Options{MaxInputBytes: 3})
	if err != nil {
		t.Fatal(err)
	}
	if lim.FullyParsed || !lim.LimitExceeded() || len(lim.Diagnostics) == 0 || lim.Diagnostics[0].Code != "rbs/limit-exceeded" {
		t.Fatalf("limit result = %+v", lim.Diagnostics)
	}
	nest, err := Parse(context.Background(), []byte("type x = "+strings.Repeat("(", 20)+"Integer"+strings.Repeat(")", 20)+"\n"), Options{MaxNestingDepth: 5})
	if err != nil {
		t.Fatal(err)
	}
	if nest.FullyParsed || !nest.LimitExceeded() {
		t.Fatalf("nesting limit result = %+v", nest.Diagnostics)
	}
}

func TestParseCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, []byte("type x = Integer\n"), Options{}); err == nil {
		t.Fatal("expected cancellation error")
	}
}

func TestNodeAtTokenAtAndConcurrentReads(t *testing.T) {
	res := parseRBS(t, "class A\n  def x: (Integer) -> String\nend\n", Options{})
	if tok := res.TokenAt(strings.Index("class A\n  def x: (Integer) -> String\nend\n", "Integer")); tok == nil || tok.Kind != rbssyntax.TokenConstant || tok.Lexeme != "Integer" {
		t.Fatalf("TokenAt = %+v", tok)
	}
	if n := res.NodeAt(strings.Index("class A\n  def x: (Integer) -> String\nend\n", "Integer")); n == nil {
		t.Fatal("NodeAt nil")
	}
	done := make(chan struct{}, 8)
	for i := 0; i < 8; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			if res.Tree.Reconstruct() != "class A\n  def x: (Integer) -> String\nend\n" {
				t.Error("concurrent reconstruct mismatch")
			}
			if _, err := res.SerializeJSON(false); err != nil {
				t.Error(err)
			}
			if res.NodeAt(10) == nil {
				t.Error("concurrent NodeAt nil")
			}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}

func TestSerializerDeterminism(t *testing.T) {
	res := parseRBS(t, "class A\n  def x: (Integer) -> String\nend\n", Options{})
	a, err := res.SerializeJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := res.SerializeJSON(true)
	if err != nil || string(a) != string(b) {
		t.Fatalf("serializer nondeterministic: %v", err)
	}
	s := string(a)
	if !strings.Contains(s, `"serializerVersion": 1`) || !strings.Contains(s, `"schemaVersion": 1`) || !strings.Contains(s, `"contentSha256"`) {
		t.Fatalf("serializer fields missing: %s", s[:200])
	}
}
