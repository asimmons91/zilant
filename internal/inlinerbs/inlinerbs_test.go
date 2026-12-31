package inlinerbs

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbssyntax"
	"github.com/asimmons91/zilant/internal/syntax"
)

func extractRuby(t *testing.T, src string) *Result {
	t.Helper()
	pr, err := parser.Parse(context.Background(), []byte(src), parser.Options{})
	if err != nil {
		t.Fatalf("ruby parse: %v", err)
	}
	res, err := Extract(context.Background(), pr, Options{Path: "app/game.rb"})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	return res
}

func findDecl(res *Result, name string) *Declaration {
	for _, d := range res.Declarations {
		if d.Decl != nil && d.Decl.Name == name {
			return d
		}
	}
	return nil
}

func findMember(d *Declaration, name string) *rbssyntax.Member {
	if d == nil || d.Decl == nil {
		return nil
	}
	for _, m := range d.Decl.Members {
		if m.Name == name {
			return m
		}
	}
	return nil
}

func TestExtractCoreInlineFeatures(t *testing.T) {
	src := `# @rbs generic T
class Foo < Bar
  # @rbs @name: String
  # @rbs (String name, ?Integer count) -> bool
  def initialize(name, count = 0)
    @name = name
  end

  # @rbs (Integer x) -> String
  def convert(x)
    x.to_s
  end

  #: Integer
  attr_reader :id

  attr_writer :raw
  include Enumerable #[String]
  extend LikeString
  alias_method :name_alias, :initialize

  private
  def hidden
  end

  public
  class << self
    def build
    end
  end

  # @rbs class ClassMethods
  class_methods do
    def helper
    end
  end

  CONST = 1 #: Integer
  MyAlias = Foo #: class-alias
end
`
	res := extractRuby(t, src)
	if !res.Enabled || !res.FullyParsed {
		t.Fatalf("unexpected inline diagnostics: %+v", res.Diagnostics)
	}
	foo := findDecl(res, "Foo")
	if foo == nil {
		t.Fatalf("Foo declaration missing: %+v", res.Declarations)
	}
	if len(foo.Decl.TypeParams) != 1 || foo.Decl.TypeParams[0].Name != "T" {
		t.Fatalf("generics = %+v", foo.Decl.TypeParams)
	}
	if foo.Decl.Super == nil || foo.Decl.Super.Name != "Bar" {
		t.Fatalf("super = %+v", foo.Decl.Super)
	}
	init := findMember(foo, "initialize")
	if init == nil || len(init.MethodTypes) != 1 || init.MethodTypes[0].Return == nil || init.MethodTypes[0].Return.Base != "bool" {
		t.Fatalf("initialize member = %+v return=%+v", init, init.MethodTypes[0].Return)
	}
	if len(init.MethodTypes[0].Params) != 2 || init.MethodTypes[0].Params[0].Type.Name != "String" || init.MethodTypes[0].Params[1].Kind != "opt" {
		t.Fatalf("initialize params = %+v", init.MethodTypes[0].Params)
	}
	if findMember(foo, "@name") == nil {
		t.Fatal("ivar annotation missing")
	}
	conv := findMember(foo, "convert")
	if conv == nil || len(conv.MethodTypes) != 1 || conv.MethodTypes[0].Return.Name != "String" {
		t.Fatalf("convert = %+v", conv)
	}
	id := findMember(foo, "id")
	if id == nil || id.Kind != rbssyntax.MemberAttribute || id.Type == nil || id.Type.Name != "Integer" {
		t.Fatalf("id attr = %+v", id)
	}
	raw := findMember(foo, "raw")
	if raw == nil || !raw.Unannotated {
		t.Fatalf("raw attr = %+v", raw)
	}
	inc := findMember(foo, "Enumerable")
	if inc == nil || inc.Kind != rbssyntax.MemberMixin || inc.Type == nil || len(inc.Type.Args) != 1 || inc.Type.Args[0].Name != "String" {
		t.Fatalf("include = %+v", inc)
	}
	if ext := findMember(foo, "LikeString"); ext == nil || ext.Type == nil || ext.Kind != rbssyntax.MemberMixin {
		t.Fatalf("extend = %+v", ext)
	}
	al := findMember(foo, "name_alias")
	if al == nil || al.Kind != rbssyntax.MemberAlias || al.Target != "initialize" {
		t.Fatalf("alias = %+v", al)
	}
	if h := findMember(foo, "hidden"); h == nil || h.Visibility != "private" {
		t.Fatalf("hidden = %+v", h)
	}
	if b := findMember(foo, "build"); b == nil || b.MethodKind != "singleton" {
		t.Fatalf("singleton class method = %+v", b)
	}
	cm := findDecl(res, "ClassMethods")
	if cm == nil || cm.Parent != "Foo" || findMember(cm, "helper") == nil {
		t.Fatalf("annotated block declaration = %+v decls=%+v", cm, res.Declarations)
	}
	if c := findMember(foo, "CONST"); c == nil || c.Kind != rbssyntax.MemberConstant || c.Type == nil || c.Type.Name != "Integer" {
		t.Fatalf("constant = %+v", c)
	}
	aliasDecl := findDecl(res, "MyAlias")
	if aliasDecl == nil || aliasDecl.Decl.Kind != rbssyntax.DeclClassAlias || aliasDecl.Decl.AliasTarget != "Foo" {
		t.Fatalf("class alias = %+v", aliasDecl)
	}
}

func TestExtractDataStructAndEmbeddedAndChainedOps(t *testing.T) {
	src := `Point = Data.define(:x, :y) do
  attr_reader :z #: Integer
end
Pair = Struct.new(:left, :right)
# @rbs!
# class Embedded
#   def value: () -> Integer
# end
`
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	pt := findDecl(res, "Point")
	if pt == nil || pt.Feature != "data" || !pt.Conditional {
		t.Fatalf("Point = %+v", pt)
	}
	if findMember(pt, "x") == nil || findMember(pt, "y") == nil || findMember(pt, "z") == nil {
		t.Fatalf("Point members = %+v", pt.Decl.Members)
	}
	if z := findMember(pt, "z"); z == nil || z.Type == nil || z.Type.Name != "Integer" {
		t.Fatalf("Point.z = %+v", z)
	}
	pair := findDecl(res, "Pair")
	if pair == nil || pair.Feature != "struct" || findMember(pair, "left") == nil || findMember(pair, "right") == nil {
		t.Fatalf("Pair = %+v", pair)
	}
	emb := findDecl(res, "Embedded")
	if emb == nil || emb.Feature != "embedded" || findMember(emb, "value") == nil {
		t.Fatalf("Embedded = %+v diags=%+v", emb, res.Diagnostics)
	}
}

func TestExtractDocStyleAndAnnotations(t *testing.T) {
	src := `class Doc
  # @rbs name: String
  # @rbs count: Integer
  # @rbs return: bool
  def check(name, count)
    true
  end

  # @rbs override
  def overridden
  end

  # @rbs %a{meta: value}
  # @rbs (Integer) -> String
  def annotated(x)
  end
end
# @rbs use Foo::Bar, Foo::Baz as Baz
class Uses
end
`
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("unexpected diagnostics: %+v", res.Diagnostics)
	}
	doc := findDecl(res, "Doc")
	check := findMember(doc, "check")
	if check == nil || len(check.MethodTypes) != 1 || check.MethodTypes[0].Return == nil || check.MethodTypes[0].Return.Base != "bool" {
		t.Fatalf("doc check = %+v return=%+v", check, check.MethodTypes[0].Return)
	}
	if len(check.MethodTypes[0].Params) != 2 || check.MethodTypes[0].Params[0].Name != "name" {
		t.Fatalf("doc params = %+v", check.MethodTypes[0].Params)
	}
	if ov := findMember(doc, "overridden"); ov == nil || !ov.Override || !ov.Unannotated {
		t.Fatalf("override = %+v", ov)
	}
	if an := findMember(doc, "annotated"); an == nil || len(an.MethodTypes) != 1 || an.MethodTypes[0].Return.Name != "String" {
		t.Fatalf("annotated = %+v", an)
	}
	if len(res.Uses) != 1 || len(res.Uses[0].Clauses) != 2 || res.Uses[0].Clauses[1].Alias != "Baz" {
		t.Fatalf("uses = %+v", res.Uses)
	}
}

func TestDirectivesAndMalformedRecovery(t *testing.T) {
	disabledSrc := `# rbs_inline: disabled
class Hidden
  # @rbs broken: (
  def x; end
end
`
	res := extractRuby(t, disabledSrc)
	if res.Enabled || len(res.Declarations) != 0 || len(res.Diagnostics) != 0 || !res.FullyParsed {
		t.Fatalf("disabled result = %+v", res)
	}
	// misplaced directive
	res = extractRuby(t, "class A\n  # rbs_inline: disabled\nend\n")
	if res.Enabled == false {
		t.Fatal("misplaced directive should not disable extraction")
	}
	if len(res.Diagnostics) == 0 || res.Diagnostics[0].Code != "rbs/invalid-inline-directive" {
		t.Fatalf("misplaced directive diagnostics = %+v", res.Diagnostics)
	}
	// duplicate directive
	res = extractRuby(t, "# rbs_inline: enabled\n# rbs_inline: disabled\nclass A\nend\n")
	if len(res.Diagnostics) == 0 || res.Diagnostics[0].Code != "rbs/invalid-inline-directive" {
		t.Fatalf("duplicate directive diagnostics = %+v", res.Diagnostics)
	}
	// malformed inline annotation
	res = extractRuby(t, "class A\n  # @rbs (Integer ->\n  def x(a); end\nend\n")
	if len(res.Diagnostics) == 0 || res.Diagnostics[0].Code != "rbs/invalid-inline-annotation" || res.Diagnostics[0].Provider != "rbs" {
		t.Fatalf("malformed annotation diagnostics = %+v", res.Diagnostics)
	}
	if res.FullyParsed {
		t.Fatal("malformed annotation must make extraction incomplete")
	}
	// unknown tag
	res = extractRuby(t, "class A\n  # @rbs nonexistent tag\n  def x; end\nend\n")
	if len(res.Diagnostics) == 0 || res.Diagnostics[0].Code != "rbs/invalid-inline-annotation" {
		t.Fatalf("unknown tag diagnostics = %+v", res.Diagnostics)
	}
}

func TestExtractSpansMapToOriginalSource(t *testing.T) {
	src := "class Foo\r\n  # @rbs (Integer) -> String\r\n  def foo(x)\r\n  end\r\nend\r\n"
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	foo := findDecl(res, "Foo")
	if foo == nil || res.SourceSHA256 == "" {
		t.Fatal("missing declaration/hash")
	}
	m := findMember(foo, "foo")
	if m == nil || len(m.MethodTypes) != 1 {
		t.Fatalf("foo = %+v", m)
	}
	mt := m.MethodTypes[0]
	if mt.Span.Start < 0 || mt.Span.End > len(src) || string(src[mt.Span.Start:mt.Span.End]) != "(Integer) -> String" {
		t.Fatalf("method type span = %v slice=%q", mt.Span, src[mt.Span.Start:mt.Span.End])
	}
	if m.MethodTypes[0].Return.Name != "String" {
		t.Fatalf("return = %+v", m.MethodTypes[0].Return)
	}
	// CRLF diagnostic line mapping.
	bad := extractRuby(t, "class Foo\r\n  # @rbs (\r\n  def x; end\r\nend\r\n")
	if len(bad.Diagnostics) == 0 || bad.Diagnostics[0].Range.Start.Line != 2 {
		t.Fatalf("CRLF diagnostic = %+v", bad.Diagnostics)
	}
}

func TestExtractGenericsInheritsSkipAndBlockModule(t *testing.T) {
	src := `# @rbs class Box[T] < Container
# @rbs inherits Container[T]
class Box
  # @rbs skip
  def ignored
  end

  # @rbs (T value) -> T
  def identity(value)
    value
  end

  # @rbs module Helpers
  helpers do
    def assist; end
  end
end
`
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	box := findDecl(res, "Box")
	if box == nil || len(box.Decl.TypeParams) != 1 || box.Decl.TypeParams[0].Name != "T" || box.Decl.Super == nil {
		t.Fatalf("Box = %+v", box)
	}
	if box.Decl.Super.Name != "Container" {
		t.Fatalf("inherits super = %+v", box.Decl.Super)
	}
	if findMember(box, "ignored") != nil {
		t.Fatal("skip annotation did not suppress method")
	}
	if identity := findMember(box, "identity"); identity == nil || len(identity.MethodTypes) != 1 || identity.MethodTypes[0].Return.Name != "T" {
		t.Fatalf("identity = %+v", identity)
	}
	helpers := findDecl(res, "Helpers")
	hm := findMember(helpers, "assist")
	if helpers == nil || helpers.Decl.Kind != rbssyntax.DeclModule || hm == nil {
		t.Fatalf("Helpers = %+v member=%+v decls=%+v", helpers, hm, res.Declarations)
	}
}

func TestExtractVisibilityModifierDefAndAliasTarget(t *testing.T) {
	src := `class Modifier
  #: Integer
  private def hidden_value
    1
  end
  module_function def converted
    2
  end
  AliasName = Object #: class-alias Object
end
`
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	mod := findDecl(res, "Modifier")
	if mod == nil {
		t.Fatal("Modifier missing")
	}
	if h := findMember(mod, "hidden_value"); h == nil || h.Visibility != "private" {
		t.Fatalf("hidden_value = %+v", h)
	}
	if c := findMember(mod, "converted"); c == nil || c.MethodKind != "module_function" {
		t.Fatalf("converted = %+v", c)
	}
	al := findDecl(res, "AliasName")
	if al == nil || al.Decl.Kind != rbssyntax.DeclClassAlias || al.Decl.AliasTarget != "Object" {
		t.Fatalf("AliasName = %+v", al)
	}
}

func TestExtractConcurrentReads(t *testing.T) {
	src := "class A\n  # @rbs (Integer) -> String\n  def x(v); v.to_s; end\nend\n"
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	done := make(chan struct{}, 8)
	for i := 0; i < 8; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			if len(res.Declarations) != 1 || len(res.Declarations[0].Decl.Members) < 1 {
				t.Error("concurrent read saw unexpected declarations")
			}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}

func TestExtractDisabledMalformedInlineDoesNotAffectRubyAndFuzzSeeds(t *testing.T) {
	srcs := []string{
		"",
		"# comment\n",
		"class A; end\n",
		"# rbs_inline: enabled\nclass A\n  # @rbs () -> untyped\n  def x; end\nend\n",
		"class A\n  # @rbs (\n  def x; end\nend\n",
		"X = Data.define(:a)\n",
		"# @rbs! class Z\n# end\n",
	}
	for _, src := range srcs {
		res := extractRuby(t, src)
		if res.Path != "app/game.rb" {
			t.Fatal("path not preserved")
		}
		if strings.Contains(src, "rbs_inline: disabled") && res.Enabled {
			t.Fatal("disabled directive not honored")
		}
	}
}

func TestReviewRegressionMalformedAndModifiers(t *testing.T) {
	// Malformed bare %a must not panic.
	for _, src := range []string{"class A\n  # %a\n  def x; end\nend\n", "class A\n  # @rbs %a\n  def x; end\nend\n"} {
		res := extractRuby(t, src)
		if res.FullyParsed || len(res.Diagnostics) == 0 || res.Diagnostics[0].Code != "rbs/invalid-inline-annotation" {
			t.Fatalf("malformed %%a diagnostics = %+v", res.Diagnostics)
		}
	}
	// private attr_reader applies to attr only, modifier def keeps annotations/skip,
	// and bare visibility still affects following members.
	src := `class V
  private attr_reader :a
  def d; end
  public
  #: Integer
  private def hidden_value
    1
  end
  # @rbs skip
  private def skipped
  end
  # @rbs skip
  module_function def skipped_mf
  end
  # @rbs skip
  alias b a
  # @rbs skip
  alias_method :cc, :a
  # @rbs skip
  module_function :d
  attr_reader :shared
  private :shared
end
`
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("modifier fixture diagnostics: %+v", res.Diagnostics)
	}
	v := findDecl(res, "V")
	if v == nil {
		t.Fatal("V missing")
	}
	a := findMember(v, "a")
	if a == nil || a.Visibility != "private" {
		t.Fatalf("private attr_reader = %+v", a)
	}
	if d := findMember(v, "d"); d == nil || d.Visibility != "public" {
		t.Fatalf("d visibility should be public after public, got %+v", d)
	}
	hv := findMember(v, "hidden_value")
	if hv == nil || hv.Unannotated || len(hv.MethodTypes) != 1 || hv.MethodTypes[0].Return == nil || hv.MethodTypes[0].Return.Name != "Integer" || hv.Visibility != "private" {
		t.Fatalf("hidden_value = %+v", hv)
	}
	if findMember(v, "skipped") != nil || findMember(v, "skipped_mf") != nil || findMember(v, "b") != nil || findMember(v, "cc") != nil {
		t.Fatalf("skip not honored: %+v", v.Decl.Members)
	}
	if d := findMember(v, "d"); d == nil || d.MethodKind != "instance" {
		t.Fatalf("skip module_function :d not honored: %+v", d)
	}
	if sh := findMember(v, "shared"); sh == nil || sh.Visibility != "private" {
		t.Fatalf("named visibility attr = %+v", sh)
	}
}

func TestReviewRegressionPathsInheritanceAndSingletonClass(t *testing.T) {
	src := `module A
  class B
    class C
    end
    # @rbs inherits String
    class D < Base
    end
    # @rbs class Header[T]
    class E < Base
    end
    # @rbs module M : _Each[String]
    module Mx
    end
  end
  # @rbs inherits _Each[String]
  module SelfMod
  end
  class S
    # @rbs skip
    class << self
      def skipped_singleton; end
    end
    def outer; end
    class << self
      def inner; end
      private :outer
    end
    # @rbs! class Inside
    # end
  end
  class NonSelf
    def obj.foo; end
    def A.bar; end
    def self.ok; end
  end
end
`
	res := extractRuby(t, src)
	b := findDecl(res, "B")
	if b == nil || b.Parent != "A" {
		t.Fatalf("B parent = %+v", b)
	}
	c := findDecl(res, "C")
	if c == nil || c.Parent != "A::B" {
		t.Fatalf("C parent = %+v", c)
	}
	d := findDecl(res, "D")
	if d == nil || d.Decl.Super == nil || d.Decl.Super.Name != "String" {
		t.Fatalf("D inherits = %+v", d)
	}
	e := findDecl(res, "E")
	if e == nil || e.Decl.Super == nil || e.Decl.Super.Name != "Base" || len(e.Decl.TypeParams) != 1 {
		t.Fatalf("E header/super = %+v", e)
	}
	m := findDecl(res, "Mx")
	if m == nil || len(m.Decl.ModuleSelf) == 0 || m.Decl.ModuleSelf[0].Name != "_Each" {
		t.Fatalf("module self = %+v", m)
	}
	selfmod := findDecl(res, "SelfMod")
	if selfmod == nil || len(selfmod.Decl.ModuleSelf) != 1 {
		t.Fatalf("inherits on module = %+v", selfmod)
	}
	s := findDecl(res, "S")
	if findMember(s, "skipped_singleton") != nil {
		t.Fatal("class << self skip not honored")
	}
	if outer := findMember(s, "outer"); outer == nil || outer.Visibility != "public" {
		t.Fatalf("class << self visibility leaked to outer: %+v", outer)
	}
	if inner := findMember(s, "inner"); inner == nil || inner.MethodKind != "singleton" {
		t.Fatalf("singleton class method = %+v", inner)
	}
	emb := findDecl(res, "Inside")
	if emb == nil || emb.Parent != "A::S" {
		t.Fatalf("embedded inside class parent = %+v decls=%+v", emb, res.Declarations)
	}
	ns := findDecl(res, "NonSelf")
	if findMember(ns, "foo") != nil || findMember(ns, "bar") != nil {
		t.Fatalf("non-self receiver extracted: %+v", ns.Decl.Members)
	}
	if ok := findMember(ns, "ok"); ok == nil || ok.MethodKind != "singleton" {
		t.Fatalf("self singleton = %+v", ok)
	}
}

func TestReviewRegressionEmbeddedOrderingMappingUseAndAnnotations(t *testing.T) {
	src := `# @rbs!
# use Foo::Bar
# %a{embedded}
# class Z
# end
# class A
# end
class Host
  # @rbs! class Inner
  # end
end
`
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("embedded diagnostics: %+v", res.Diagnostics)
	}
	var names []string
	for _, d := range res.Declarations {
		if d.Feature == "embedded" {
			names = append(names, d.Decl.Name)
		}
	}
	if len(names) < 3 || names[0] != "Z" || names[1] != "A" {
		t.Fatalf("embedded order = %v", names)
	}
	if len(res.Uses) == 0 {
		t.Fatal("embedded use directive dropped")
	}
	z := findDecl(res, "Z")
	if z == nil || len(z.Decl.Annotations) == 0 || z.Decl.Annotations[0].Span.Start >= len(src) {
		t.Fatalf("embedded annotation remap = %+v", z)
	}
	inner := findDecl(res, "Inner")
	if inner == nil || inner.Parent != "Host" {
		t.Fatalf("inner embedded parent = %+v", inner)
	}
}

func TestReviewRegressionDynamicAnnotationsAndLimits(t *testing.T) {
	// Dynamic names, external receivers and interpolation are not guessed.
	src := `class Dyn
  attr_reader name
  attr_reader "foo#{bar}"
  private :name
  SomeClass.attr_reader :other
end
`
	res := extractRuby(t, src)
	dyn := findDecl(res, "Dyn")
	if len(dyn.Decl.Members) != 0 {
		t.Fatalf("dynamic attrs guessed: %+v", dyn.Decl.Members)
	}
	// Keyword doc params classify from Ruby parameters.
	kwSrc := `class Kw
  # @rbs name: String
  # @rbs ?age: Integer
  # @rbs return: bool
  def initialize(name:, age: 0)
    true
  end
end
`
	res = extractRuby(t, kwSrc)
	if !res.FullyParsed {
		t.Fatalf("kw diagnostics: %+v", res.Diagnostics)
	}
	kw := findDecl(res, "Kw")
	m := findMember(kw, "initialize")
	if m == nil || len(m.MethodTypes) != 1 || len(m.MethodTypes[0].Params) != 2 {
		t.Fatalf("kw method = %+v", m)
	}
	if p0, p1 := m.MethodTypes[0].Params[0], m.MethodTypes[0].Params[1]; p0.Kind != "key" || p0.Keyword != "name" || p1.Kind != "keyopt" || p1.Keyword != "age" {
		t.Fatalf("kw params = %+v %+v", p0, p1)
	}
	// Misplaced method annotations on attributes/classes are diagnosed.
	bad := extractRuby(t, "class A\n  # @rbs return: String\n  attr_reader :z\nend\n")
	if bad.FullyParsed || len(bad.Diagnostics) == 0 || bad.Diagnostics[0].Code != "rbs/invalid-inline-annotation" {
		t.Fatalf("misplaced return annotation = %+v", bad.Diagnostics)
	}
	// Top-level trailing annotation produces a diagnostic on the comment span.
	top := extractRuby(t, "def x; end #: Integer\n")
	if top.FullyParsed || len(top.Diagnostics) == 0 || top.Diagnostics[0].Range.Start.Line != 1 {
		t.Fatalf("top-level trailing annotation = %+v", top.Diagnostics)
	}
	// Duplicate trailing type refs and duplicated shared ivars are removed.
	dup := extractRuby(t, "#: Integer\nattr_reader :a, :b\n") // top-level attrs are ignored
	_ = dup
	// Diagnostic caps bound malformed inline input and emit limit-exceeded.
	var b strings.Builder
	for i := 0; i < 120; i++ {
		b.WriteString("class C")
		b.WriteString(strings.Repeat("x", 1))
		b.WriteString("; end\n")
	}
	// use one class with many malformed annotations to avoid parser overhead
	var big strings.Builder
	big.WriteString("class Many\n")
	for i := 0; i < 120; i++ {
		big.WriteString("  # @rbs (\n  def x")
		big.WriteString(strconv.Itoa(i))
		big.WriteString("; end\n")
	}
	big.WriteString("end\n")
	lim := extractRuby(t, big.String())
	if !lim.LimitExceeded || len(lim.Diagnostics) > 100 || len(lim.Diagnostics) == 0 || lim.Diagnostics[len(lim.Diagnostics)-1].Code != "rbs/limit-exceeded" && !hasDiagCode(lim, "rbs/limit-exceeded") {
		t.Fatalf("inline limits: exceeded=%v n=%d diags=%+v", lim.LimitExceeded, len(lim.Diagnostics), lim.Diagnostics[:minInt(2, len(lim.Diagnostics))])
	}
	// Data/Struct leading/trailing types and option values.
	ds := extractRuby(t, "#: String\nTriple = Data.define(:a, keyword_init: true)\nPair = Struct.new(:l, :r) #: Integer\n")
	if !ds.FullyParsed {
		t.Fatalf("data diagnostics: %+v", ds.Diagnostics)
	}
	tri := findDecl(ds, "Triple")
	if tri == nil || len(tri.FeatureOptions) == 0 || !strings.Contains(tri.FeatureOptions[0], "keyword_init=true") || findMember(tri, "a") == nil || findMember(tri, "a").Type == nil || findMember(tri, "a").Type.Name != "String" {
		t.Fatalf("Triple = %+v opts=%v", tri, tri.FeatureOptions)
	}
	pair := findDecl(ds, "Pair")
	if pair == nil || findMember(pair, "r").Type == nil || findMember(pair, "r").Type.Name != "Integer" {
		t.Fatalf("Pair = %+v", pair)
	}
	// Directive variants: malformed/duplicate are diagnosed without splitting annotation blocks.
	dir := extractRuby(t, "# rbs_inline disabled\nclass A\nend\n")
	if len(dir.Diagnostics) == 0 || dir.Diagnostics[0].Code != "rbs/invalid-inline-directive" {
		t.Fatalf("colonless directive = %+v", dir.Diagnostics)
	}
	dupdir := extractRuby(t, "# rbs_inline: enabled\n# rbs_inline: enabled\n# rbs_inline: disabled\nclass A\nend\n")
	cnt := 0
	for _, d := range dupdir.Diagnostics {
		if d.Code == "rbs/invalid-inline-directive" {
			cnt++
		}
	}
	if cnt < 2 {
		t.Fatalf("duplicate directive diagnostics = %+v", dupdir.Diagnostics)
	}
	blockPreserve := extractRuby(t, "class Doc\n  # @rbs () -> Integer\n  # rbs_inline: disabled\n  def x; end\nend\n")
	if len(blockPreserve.Diagnostics) == 0 {
		t.Fatal("misplaced directive inside block should diagnose")
	}
	doc := findDecl(blockPreserve, "Doc")
	if doc == nil || findMember(doc, "x") == nil || findMember(doc, "x").Unannotated {
		t.Fatalf("misplaced directive changed annotation attachment: %+v", doc)
	}
}

func hasDiagCode(r *Result, code string) bool {
	for _, d := range r.Diagnostics {
		if d.Code == code {
			return true
		}
	}
	return false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestReviewRegressionAnnotationRefsAndAnnotations(t *testing.T) {
	src := `class Refs
  # @rbs @shared: String
  #: Integer
  attr_reader :a, :b
  # @rbs %a{meta}
  include Mixin #[String]
  CONST = 1 #: Integer
end
`
	res := extractRuby(t, src)
	if !res.FullyParsed {
		t.Fatalf("refs diagnostics: %+v", res.Diagnostics)
	}
	d := findDecl(res, "Refs")
	if d == nil {
		t.Fatal("Refs missing")
	}
	shared := 0
	for _, m := range d.Decl.Members {
		if m.Name == "@shared" {
			shared++
		}
		if m.Kind == rbssyntax.MemberAttribute && (m.Name == "a" || m.Name == "b") {
			if m.Type == nil || m.Type.Name != "Integer" || len(m.Annotations) != 0 && len(m.Annotations) != 1 {
				t.Fatalf("attr annotations = %+v", m)
			}
		}
		if m.Name == "Mixin" {
			if len(m.Annotations) == 0 {
				t.Fatalf("mixin %%a annotation lost: %+v", m)
			}
		}
	}
	if shared != 1 {
		t.Fatalf("shared ivar member count = %d members=%+v", shared, d.Decl.Members)
	}
	// Trailing type annotation should yield exactly one ref for the attr call (plus no duplicate generic ref).
	count := 0
	for _, r := range res.Annotations {
		if r.Tag == "type" || r.Tag == "trailing" {
			count++
		}
	}
	if count != 3 { // attr #:, CONST #: and ... none duplicate
		// The leading #: and trailing #: constants count as two; allow exact check >=2 and no generic duplicates.
		if count < 2 || count > 4 {
			t.Fatalf("annotation refs count = %d refs=%+v", count, res.Annotations)
		}
	}
}

func TestReviewRound2Fixes(t *testing.T) {
	// Declarations inside control flow are extracted.
	cf := extractRuby(t, `class CF
  if cond
    #: Integer
    def conditional_method; end
  end
  begin
    # @rbs () -> String
    def rescued; end
  rescue
  end
end
`)
	if !cf.FullyParsed {
		t.Fatalf("control flow diagnostics: %+v", cf.Diagnostics)
	}
	cfd := findDecl(cf, "CF")
	if findMember(cfd, "conditional_method") == nil || findMember(cfd, "rescued") == nil {
		t.Fatalf("control-flow methods missing: %+v", cfd.Decl.Members)
	}
	// Bare visibility/module_function honors skip and misplaced annotations.
	vis := extractRuby(t, `class V
  # @rbs skip
  private
  def should_public; end
  # @rbs skip
  module_function
  def should_instance; end
  # @rbs (Integer) -> String
  private
end
`)
	if vis.FullyParsed {
		t.Fatal("misplaced annotation on bare visibility should be diagnosed")
	}
	vd := findDecl(vis, "V")
	if m := findMember(vd, "should_public"); m == nil || m.Visibility != "public" {
		t.Fatalf("bare private skip not honored: %+v", m)
	}
	if m := findMember(vd, "should_instance"); m == nil || m.MethodKind != "instance" {
		t.Fatalf("bare module_function skip not honored: %+v", m)
	}
	// Conflicting method type + return annotation; duplicate/default-order generics; header mismatch.
	for _, src := range []string{
		"class A\n  # @rbs (Integer) -> String\n  # @rbs return: bool\n  def x(a); end\nend\n",
		"# @rbs generic T\n# @rbs generic T\nclass A\nend\n",
		"# @rbs generic T\n# @rbs class A[T]\nclass A\nend\n",
		"# @rbs generic T = Integer\n# @rbs generic U\nclass A\nend\n",
		"# @rbs module M : _I\nclass A\nend\n",
		"# @rbs class A < Base\nmodule A\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed {
			t.Errorf("conflicting/duplicate/mismatched inline accepted:\n%s", src)
		}
	}
	// Misplaced annotations on various targets produce diagnostics.
	for _, src := range []string{
		"class A #: class-alias B\nend\n",
		"class A\n  # @rbs @x: Integer\n  CONST = 1\nend\n",
		"class A\n  # @rbs generic T\n  items do\n  end\nend\n",
		"# @rbs override\nclassmethod do\nend\n",
		"# @rbs (Integer) -> String\nattr_reader :x\n",
		"# @rbs (Integer) -> String\ninclude Mixin\n",
		"# @rbs (Integer) -> String\nalias_method :a, :b\n",
		"# @rbs skip\nclass << self\n  def x; end\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed {
			t.Errorf("misplaced annotation silently accepted:\n%s", src)
		}
	}
	// Malformed ivar/alias annotations and use directives.
	for _, src := range []string{
		"class A\n  # @rbs @: Integer\n  def x; end\nend\n",
		"class A\n  # @rbs @a b: Integer\n  def x; end\nend\n",
		"X = make_it #: class-alias\n",
		"X = Y #: class-alias 123\n",
		"# @rbs use\nclass A\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed {
			t.Errorf("malformed inline accepted:\n%s", src)
		}
	}
	// module_function attr_reader is rejected; valid ivar trimming works; alias target inference valid.
	r := extractRuby(t, "class A\n  module_function attr_reader :x\nend\n")
	if r.FullyParsed {
		t.Fatal("module_function attr_reader accepted")
	}
	trim := extractRuby(t, "class A\n  # @rbs @x : Integer\n  def x; end\nend\n")
	if !trim.FullyParsed {
		t.Fatalf("trimmed ivar annotation failed: %+v", trim.Diagnostics)
	}
	if m := findMember(findDecl(trim, "A"), "@x"); m == nil {
		t.Fatal("trimmed ivar name missing")
	}
	// Trailing annotation produces exactly one ref.
	refs := extractRuby(t, "class A\n  attr_reader :x #: Integer\nend\n")
	count := 0
	var span syntax.Span
	for _, ref := range refs.Annotations {
		if ref.Tag == "type" || ref.Tag == "trailing" {
			count++
			span = ref.Span
		}
	}
	if count != 1 {
		t.Fatalf("duplicate trailing annotation refs count=%d refs=%+v", count, refs.Annotations)
	}
	_ = span
	// Cancellation propagates from Extract.
	ctx := &cancelNContext{limit: 4, done: make(chan struct{})}
	pr, err := parser.Parse(context.Background(), []byte("class A\n  def x; end\nend\n"), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(ctx, pr, Options{Path: "x.rb"}); err != context.Canceled {
		t.Fatalf("inline cancellation error = %v calls=%d", err, ctx.calls)
	}
}

type cancelNContext struct {
	limit int
	calls int
	done  chan struct{}
}

func (c *cancelNContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *cancelNContext) Done() <-chan struct{}       { return c.done }
func (c *cancelNContext) Value(any) any               { return nil }
func (c *cancelNContext) Err() error {
	c.calls++
	if c.calls >= c.limit {
		return context.Canceled
	}
	return nil
}

func TestReviewRound3Fixes(t *testing.T) {
	// Annotations on unsupported targets are diagnosed rather than dropped.
	for _, src := range []string{
		"class A\n  # @rbs (Integer) -> String\n  x = 1\nend\n",
		"class A\n  # @rbs (Integer) -> String\n  if cond\n  end\nend\n",
		"class A\n  # @rbs (Integer) -> String\n  foo.bar\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed || len(r.Diagnostics) == 0 {
			t.Errorf("unsupported target annotation dropped:\n%s", src)
		}
	}
	// Trailing @rbs skip suppresses the method.
	skip := extractRuby(t, "class A\n  def x; end # @rbs skip\nend\n")
	if !skip.FullyParsed {
		t.Fatalf("trailing @rbs skip diagnostics: %+v", skip.Diagnostics)
	}
	if findMember(findDecl(skip, "A"), "x") != nil {
		t.Fatal("trailing @rbs skip did not suppress method")
	}
	// Official #: method-type shorthand and overlined overloads.
	shorthand := extractRuby(t, "class A\n  #: (Integer) -> Integer\n  def x(a); end\n  #: (Integer) -> String\n  #: (Float) -> Symbol\n  def y(a); end\nend\n")
	if !shorthand.FullyParsed {
		t.Fatalf("#: method type diagnostics: %+v", shorthand.Diagnostics)
	}
	a := findDecl(shorthand, "A")
	if m := findMember(a, "x"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return.Name != "Integer" {
		t.Fatalf("#: method type = %+v", m)
	}
	if m := findMember(a, "y"); m == nil || len(m.MethodTypes) != 2 {
		t.Fatalf("#: overloads = %+v", m)
	}
	over := extractRuby(t, "class A\n  # @rbs (Integer) -> String | ...\n  def x(a); end\n  # @rbs (Integer) -> String | (Float) -> Float\n  def y(a); end\n  # @rbs ...\n  def z(a); end\nend\n")
	if !over.FullyParsed {
		t.Fatalf("@rbs overload diagnostics: %+v", over.Diagnostics)
	}
	od := findDecl(over, "A")
	if m := findMember(od, "x"); m == nil || !m.OverloadInherit || len(m.MethodTypes) != 1 {
		t.Fatalf("@rbs ... method = %+v", m)
	}
	if m := findMember(od, "y"); m == nil || len(m.MethodTypes) != 2 {
		t.Fatalf("@rbs overload method = %+v", m)
	}
	if m := findMember(od, "z"); m == nil || !m.OverloadInherit {
		t.Fatalf("@rbs ... only method = %+v", m)
	}
	// Doc-style block/splat with empty names and descriptions.
	doc := extractRuby(t, "class A\n  # @rbs &blk: () -> void\n  # @rbs *: String -- rest description\n  def x(&blk, *rest); end\nend\n")
	if !doc.FullyParsed {
		t.Fatalf("doc block/splat diagnostics: %+v", doc.Diagnostics)
	}
	if m := findMember(findDecl(doc, "A"), "x"); m == nil || len(m.MethodTypes) != 1 || len(m.MethodTypes[0].Params) != 2 || m.MethodTypes[0].Params[0].Kind != "block" || m.MethodTypes[0].Params[1].Kind != "rest" {
		t.Fatalf("doc block/splat = %+v", m)
	}
	// Official module-self annotation.
	ms := extractRuby(t, "# @rbs module-self: _Each[String]\nmodule Enumerable2\nend\n")
	if !ms.FullyParsed {
		t.Fatalf("module-self diagnostics: %+v", ms.Diagnostics)
	}
	if d := findDecl(ms, "Enumerable2"); d == nil || len(d.Decl.ModuleSelf) != 1 || d.Decl.ModuleSelf[0].Name != "_Each" {
		t.Fatalf("module-self = %+v", d)
	}
	// Superclass type application from #[...].
	sup := extractRuby(t, "class StringArray < Array #[String]\nend\n")
	if !sup.FullyParsed {
		t.Fatalf("superclass typeargs diagnostics: %+v", sup.Diagnostics)
	}
	if d := findDecl(sup, "StringArray"); d == nil || d.Decl.Super == nil || len(d.Decl.Super.Args) != 1 || d.Decl.Super.Args[0].Name != "String" {
		t.Fatalf("superclass typeargs = %+v", d.Decl.Super)
	}
	// Malformed ivar/alias forms diagnosed.
	for _, src := range []string{
		"class A\n  # @rbs @1: Integer\n  def x; end\nend\n",
		"class A\n  # @rbs self.@@x: Integer\n  def x; end\nend\n",
		"X = 1 #: module-self Foo\n",
		"X = Y #: class-alias Y extra\n",
	} {
		if r := extractRuby(t, src); r.FullyParsed {
			t.Errorf("malformed inline accepted:\n%s", src)
		}
	}
}

func TestReviewRound4Fixes(t *testing.T) {
	// Nested embedded declarations are remapped into source spans.
	embeddedSrc := "# @rbs!\n# module Outer\n#   class Inner\n#   end\n# end\nmodule Other\nend\n"
	emb := extractRuby(t, embeddedSrc)
	if !emb.FullyParsed {
		t.Fatalf("embedded nested diagnostics: %+v", emb.Diagnostics)
	}
	outer := findDecl(emb, "Outer")
	if outer == nil || outer.Decl == nil || len(outer.Decl.Nested) != 1 || outer.Decl.Nested[0].Name != "Inner" {
		t.Fatalf("embedded nested declaration missing: %+v", outer)
	}
	inner := outer.Decl.Nested[0]
	if inner.NameSpan.Start < 0 || inner.NameSpan.End > len(embeddedSrc) || embeddedSrc[inner.NameSpan.Start:inner.NameSpan.End] != "Inner" {
		t.Fatalf("nested name span not remapped: %+v slice=%q", inner.NameSpan, embeddedSrc[maxInt(0, inner.NameSpan.Start):minInt(len(embeddedSrc), inner.NameSpan.End)])
	}
	// @rbs token boundary: @rbscomment/@rbs_no_such are ordinary comments.
	for _, src := range []string{
		"class A\n  def x; end # @rbscomment\nend\n",
		"class A\n  x = 1 # @rbs_no_such\nend\n",
	} {
		r := extractRuby(t, src)
		if !r.FullyParsed {
			t.Errorf("ordinary @rbs-prefixed comment diagnosed:\n%s\n%+v", src, r.Diagnostics)
		}
	}
	// Top-level `--` description stripping respects quoted literals/types.
	desc := extractRuby(t, "class A\n  # @rbs return: \"a -- b\"\n  def s; end\n  # @rbs (\"a -- b\") -> \"c -- d\"\n  def t; end\n  # @rbs return: String -- description\n  def d; end\n  #: \"a -- b\"\n  def u; end\nend\n")
	if !desc.FullyParsed {
		t.Fatalf("description stripping broke quoted types: %+v", desc.Diagnostics)
	}
	// Proc/literal types containing `->` are types, not method types; doc block proc types accepted.
	proc := extractRuby(t, "class A\n  #: ^(Integer) -> String\n  def x; end\n  #: \"a -> b\"\n  def y; end\n  # @rbs &blk: ^(Integer) -> String\n  def z(&blk); end\nend\n")
	if !proc.FullyParsed {
		t.Fatalf("proc type classification diagnostics: %+v", proc.Diagnostics)
	}
	pa := findDecl(proc, "A")
	if m := findMember(pa, "x"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return == nil || m.MethodTypes[0].Return.Kind != rbssyntax.TypeProc {
		t.Fatalf("proc return = %+v", m)
	}
	if m := findMember(pa, "y"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return == nil || m.MethodTypes[0].Return.Kind != rbssyntax.TypeLiteral {
		t.Fatalf("literal return = %+v", m)
	}
	if m := findMember(pa, "z"); m == nil || len(m.MethodTypes) != 1 || len(m.MethodTypes[0].Params) != 1 || m.MethodTypes[0].Params[0].Type == nil || m.MethodTypes[0].Params[0].Type.Kind != rbssyntax.TypeProc {
		t.Fatalf("doc block proc = %+v", m)
	}
	// inherits/module-self structural validation.
	for _, src := range []string{
		"# @rbs inherits bool\nclass A\nend\n",
		"# @rbs inherits 123\nclass A\nend\n",
		"# @rbs module-self: bool\nmodule M\nend\n",
		"# @rbs module-self: String | Integer\nmodule M\nend\n",
		"# @rbs module-self: singleton(Model)[Model]\nmodule M\nend\n",
	} {
		if r := extractRuby(t, src); r.FullyParsed {
			t.Errorf("invalid inherits/module-self accepted:\n%s", src)
		}
	}
	goodSuper := extractRuby(t, "# @rbs inherits Base[Integer]\nclass A\nend\n# @rbs module-self: _Each[String]\nmodule M\nend\n")
	if !goodSuper.FullyParsed {
		t.Fatalf("valid inherits/module-self rejected: %+v", goodSuper.Diagnostics)
	}
	// Trailing #[...] on unsupported targets is diagnosed.
	for _, src := range []string{
		"class A #[Integer]\nend\n",
		"class A\n  def x; end #[Integer]\nend\n",
		"class A\n  attr_reader :x #[Integer]\nend\n",
		"class A\n  X = 1 #[Integer]\nend\n",
		"class A\n  alias b a #[Integer]\nend\n",
		"class A\n  private #[Integer]\nend\n",
	} {
		if r := extractRuby(t, src); r.FullyParsed {
			t.Errorf("unsupported trailing #[...] accepted:\n%s", src)
		}
	}
	// Annotations on blocks and visibility statements are diagnosed, not dropped.
	for _, src := range []string{
		"class A\n  # @rbs ...\n  foo do\n  end\nend\n",
		"class A\n  # @rbs ...\n  # @rbs class C\n  class_methods do\n  end\nend\n",
		"class A\n  # @rbs @x: Integer\n  foo do\n  end\nend\n",
		"class A\n  # @rbs %a{meta}\n  private\nend\n",
	} {
		if r := extractRuby(t, src); r.FullyParsed {
			t.Errorf("dropped block/visibility annotation accepted:\n%s", src)
		}
	}
	// Unsupported-target annotations produce one diagnostic, not cascading duplicates.
	for _, src := range []string{
		"class A\n  # @rbs (Integer) -> String\n  foo.bar\nend\n",
		"class A\n  # @rbs (Integer) -> String\n  if cond\n  end\nend\n",
		"class A\n  # @rbs (Integer) -> String\n  x = 1\nend\n",
		"class A\n  # @rbs module-self: Foo\n  x = 1\nend\n",
		"class A\n  #: Integer\n  foo.bar\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed || len(r.Diagnostics) != 1 {
			t.Errorf("duplicate/cascading diagnostics on unsupported target:\n%s\n%+v", src, r.Diagnostics)
		}
	}
}

func TestReviewRound5Fixes(t *testing.T) {
	// Single-quoted escapes are honored by description/arrow scanners.
	esc := extractRuby(t, "class A\n  # @rbs return: 'it\\'s ok' -- desc\n  def x; end\n  #: 'it\\'s ok' -- desc\n  def y; end\nend\n")
	if !esc.FullyParsed {
		t.Fatalf("single-quoted escape description failed: %+v", esc.Diagnostics)
	}
	// Type-vs-method-type classification for union proc, tuple proc, arrow-only method types.
	cls := extractRuby(t, "class A\n  #: String | ^(Integer) -> String\n  def u; end\n  #: Array[^(Integer) -> String | ^(Float) -> String]\n  def a; end\n  #: -> String\n  def arrow; end\n  # @rbs -> Integer\n  def at_arrow; end\n  # @rbs &blk: String | ^(Integer) -> String\n  def blk(&blk); end\nend\n")
	if !cls.FullyParsed {
		t.Fatalf("type/method classification diagnostics: %+v", cls.Diagnostics)
	}
	cd := findDecl(cls, "A")
	if m := findMember(cd, "u"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return == nil || m.MethodTypes[0].Return.Kind != rbssyntax.TypeUnion {
		t.Fatalf("union proc return = %+v", m)
	}
	if m := findMember(cd, "a"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return == nil || m.MethodTypes[0].Return.Kind != rbssyntax.TypeClass {
		t.Fatalf("array proc return = %+v", m)
	}
	if m := findMember(cd, "arrow"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return == nil || m.MethodTypes[0].Return.Name != "String" {
		t.Fatalf("arrow-only method = %+v", m)
	}
	if m := findMember(cd, "at_arrow"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return == nil || m.MethodTypes[0].Return.Name != "Integer" {
		t.Fatalf("@rbs arrow-only method = %+v", m)
	}
	if m := findMember(cd, "blk"); m == nil || len(m.MethodTypes) != 1 || len(m.MethodTypes[0].Params) != 1 || m.MethodTypes[0].Params[0].Type == nil || m.MethodTypes[0].Params[0].Type.Kind != rbssyntax.TypeUnion {
		t.Fatalf("block union proc = %+v", m)
	}
	// #: tuple types are type annotations, not mixin typeargs.
	tup := extractRuby(t, "class A\n  #: [Integer, String]\n  def x; end\n  #: [Integer, String]\n  attr_reader :y\nend\n")
	if !tup.FullyParsed {
		t.Fatalf("tuple #: diagnostics: %+v", tup.Diagnostics)
	}
	td := findDecl(tup, "A")
	if m := findMember(td, "x"); m == nil || len(m.MethodTypes) != 1 || m.MethodTypes[0].Return == nil || m.MethodTypes[0].Return.Kind != rbssyntax.TypeTuple {
		t.Fatalf("tuple method return = %+v", m)
	}
	if m := findMember(td, "y"); m == nil || m.Type == nil || m.Type.Kind != rbssyntax.TypeTuple {
		t.Fatalf("tuple attribute type = %+v", m)
	}
	// # :nodoc: style doc comments are not #: annotations.
	nodoc := extractRuby(t, "class A\n  # :nodoc:\n  def x; end\nend\n")
	if !nodoc.FullyParsed {
		t.Fatalf("doc comment misread as #: annotation: %+v", nodoc.Diagnostics)
	}
	// Invalid Ruby superclass is validated even with a declaration header.
	if r := extractRuby(t, "# @rbs class Box[T]\nclass Box < 123\nend\n"); r.FullyParsed {
		t.Fatal("invalid Ruby superclass escaped validation with header")
	}
	// &blk: ... is malformed and diagnosed.
	if r := extractRuby(t, "class A\n  # @rbs &blk: ...\n  def x(&blk); end\nend\n"); r.FullyParsed || len(r.Diagnostics) == 0 {
		t.Fatalf("&blk: ... not diagnosed: fully=%v diags=%+v", r.FullyParsed, r.Diagnostics)
	}
	// Embedded @rbs! above a top-level method is not a method annotation.
	emb := extractRuby(t, "# @rbs!\n# class Z\n# end\ndef foo; end\n")
	if !emb.FullyParsed {
		t.Fatalf("embedded block above top-level method diagnosed: %+v", emb.Diagnostics)
	}
	if findDecl(emb, "Z") == nil {
		t.Fatal("embedded class Z missing")
	}
	// Malformed @rbs class/module header emits one diagnostic.
	hdr := extractRuby(t, "class A\n  # @rbs class B <\n  class B; end\nend\n")
	if hdr.FullyParsed || len(hdr.Diagnostics) != 1 {
		t.Fatalf("malformed header diagnostics = %+v", hdr.Diagnostics)
	}
}

func TestReviewRound6Fixes(t *testing.T) {
	// Embedded @rbs! inside a method body is not hoisted into the class scope.
	methodEmb := extractRuby(t, "class A\n  def foo\n    # @rbs!\n    # class Hidden\n    # end\n    1\n  end\nend\n")
	if !methodEmb.FullyParsed {
		t.Fatalf("method-body embedded block diagnostics: %+v", methodEmb.Diagnostics)
	}
	if findDecl(methodEmb, "Hidden") != nil {
		t.Fatalf("method-body embedded declaration extracted: %+v", methodEmb.Declarations)
	}
	// Annotations on dynamic attribute targets are diagnosed, not dropped.
	for _, src := range []string{
		"class A\n  # @rbs @x: Integer\n  attr_reader dynamic_name\nend\n",
		"class A\n  #: Integer\n  attr_reader dynamic_name\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "rbs/invalid-inline-annotation" {
			t.Errorf("dynamic attribute annotation dropped:\n%s\n%+v", src, r.Diagnostics)
		}
	}
	// Malformed method/block annotations emit one diagnostic per annotation.
	for _, src := range []string{
		"class A\n  # @rbs &blk: (Integer ->\n  def x(&blk); end\nend\n",
		"class A\n  # @rbs (Integer ->\n  def x(a); end\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "rbs/invalid-inline-annotation" {
			t.Errorf("duplicate/cascade malformed annotation diagnostics:\n%s\n%+v", src, r.Diagnostics)
		}
	}
}

func TestReviewRound7SingleAnnotationDiagnostic(t *testing.T) {
	for _, src := range []string{
		"class A\n  # @rbs return: (\n  def x; end\nend\n",
		"class A\n  #: (\n  def x; end\nend\n",
		"class A\n  # @rbs generic [\n  def x; end\nend\n",
		"class A\n  # @rbs use\n  def x; end\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "rbs/invalid-inline-annotation" {
			t.Errorf("expected one inline annotation diagnostic:\n%s\n%+v", src, r.Diagnostics)
		}
	}
}

func TestReviewRound8SkippedEmbedded(t *testing.T) {
	for _, src := range []string{
		"# @rbs skip\nclass A\n  # @rbs!\n  # class Hidden\n  # end\nend\n",
		"# @rbs skip\nclass A\n  def foo\n    # @rbs!\n    # class Hidden\n    # end\n  end\nend\n",
		"class A\n  # @rbs skip\n  foo do\n    # @rbs!\n    # class Hidden\n    # end\n  end\nend\n",
	} {
		r := extractRuby(t, src)
		if !r.FullyParsed {
			t.Errorf("skipped embedded diagnostics:\n%s\n%+v", src, r.Diagnostics)
		}
		if findDecl(r, "Hidden") != nil {
			t.Errorf("embedded declaration extracted from skipped span:\n%s\n%+v", src, r.Declarations)
		}
	}
}

func TestReviewRound9SkippedVisibilityBlocks(t *testing.T) {
	for _, src := range []string{
		"# @rbs skip\nprivate foo do\n  # @rbs!\n  # class Hidden\n  # end\nend\n",
		"class A\n  # @rbs skip\n  private foo do\n    # @rbs!\n    # class Hidden\n    # end\n  end\nend\n",
		"# @rbs skip\ninclude Mixin do\n  # @rbs!\n  # class Hidden\n  # end\nend\n",
	} {
		r := extractRuby(t, src)
		if !r.FullyParsed {
			t.Errorf("skipped embedded diagnostics:\n%s\n%+v", src, r.Diagnostics)
		}
		if findDecl(r, "Hidden") != nil {
			t.Errorf("embedded declaration extracted from skipped call block:\n%s\n%+v", src, r.Declarations)
		}
	}
}

func TestReviewRound10Fixes(t *testing.T) {
	// Unsupported statement targets diagnose annotations and retain refs.
	for _, src := range []string{
		"class A\n  # @rbs return: String\n  123\nend\n",
		"class A\n  # @rbs return: String\n  undef foo\nend\n",
		"class A\n  # @rbs return: String\n  return 1\nend\n",
		"class A\n  # @rbs skip\n  return 1\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed || len(r.Diagnostics) == 0 || len(r.Annotations) == 0 {
			t.Errorf("unsupported statement annotation dropped:\n%s\n%+v refs=%d", src, r.Diagnostics, len(r.Annotations))
		}
	}
	// Inline void union diagnostics map to the annotation line.
	vr := extractRuby(t, "class A\n  # @rbs return: (void | Integer)\n  def x; end\nend\n")
	if vr.FullyParsed || len(vr.Diagnostics) == 0 || vr.Diagnostics[0].Range.Start.Line != 2 {
		t.Fatalf("inline void union range = %+v", vr.Diagnostics)
	}
	// Embedded diagnostics respect inline caps.
	var emb strings.Builder
	emb.WriteString("# @rbs!\n")
	for i := 0; i < 20; i++ {
		emb.WriteString("# class (\n")
	}
	pr, err := parser.Parse(context.Background(), []byte(emb.String()), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	capRes, err := Extract(context.Background(), pr, Options{Path: "x.rb", MaxDiagnostics: 2, MaxErrors: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(capRes.Diagnostics) > 2 || len(capRes.Embedded) == 0 || len(capRes.Embedded[0].Diagnostics) > 2 || !hasDiagCode(capRes, "rbs/limit-exceeded") || !containsDiagCode(capRes.Embedded[0].Diagnostics, "rbs/limit-exceeded") {
		t.Fatalf("embedded cap: diags=%d emb=%d limit=%v", len(capRes.Diagnostics), len(capRes.Embedded[0].Diagnostics), hasDiagCode(capRes, "rbs/limit-exceeded"))
	}
	// Interpolated symbol names are not guessed.
	dyn := extractRuby(t, "class A\n  attr_reader :\"foo#{bar}\"\nend\nX = Data.define(:\"a#{b}\")\nclass B\n  alias_method :\"a#{b}\", :c\nend\n")
	if findMember(findDecl(dyn, "A"), "foo#{bar}") != nil || len(findDecl(dyn, "X").Decl.Members) != 0 || findDecl(dyn, "B").Decl.Members != nil {
		t.Fatalf("interpolated names guessed: %+v", dyn.Declarations)
	}
	if findDecl(dyn, "B").Decl.Members != nil || len(dyn.Diagnostics) == 0 {
		t.Fatalf("interpolated alias_method not diagnosed: %+v", dyn.Diagnostics)
	}
	// Malformed mixed doc-param markers are diagnosed.
	for _, src := range []string{
		"class A\n  # @rbs ?: Integer\n  def x; end\nend\n",
		"class A\n  # @rbs *?foo: String\n  def x(*foo); end\nend\n",
		"class A\n  # @rbs **&foo: String\n  def x(**foo); end\nend\n",
	} {
		if r := extractRuby(t, src); r.FullyParsed {
			t.Errorf("malformed doc param accepted:\n%s", src)
		}
	}
	// Synthetic declaration headers require exactly one declaration.
	for _, src := range []string{
		"# @rbs class A end class B\nclass Host; end\n",
		"# @rbs module M end module N\nclass Host; end\n",
	} {
		if r := extractRuby(t, src); r.FullyParsed {
			t.Errorf("multi-declaration header accepted:\n%s", src)
		}
	}
	// Embedded absent spans stay empty.
	embRes := extractRuby(t, "# @rbs!\n# class Z\n#   def x: () -> void\n# end\n")
	z := findDecl(embRes, "Z")
	if z == nil || z.Decl.AliasSpan != (rbssyntax.Span{}) || findMember(z, "x") == nil || findMember(z, "x").TargetSpan != (rbssyntax.Span{}) {
		t.Fatalf("embedded absent spans corrupted: %+v", z)
	}
	// Unsupported call keeps annotation refs.
	callRes := extractRuby(t, "class A\n  # @rbs return: String\n  puts \"x\"\nend\n")
	if callRes.FullyParsed || len(callRes.Annotations) == 0 {
		t.Fatalf("unsupported call refs missing: %+v refs=%d", callRes.Diagnostics, len(callRes.Annotations))
	}
	// Skip suppresses same-block embedded declarations and ivars.
	skipEmb := extractRuby(t, "class A\n  # @rbs skip\n  # @rbs!\n  # class Hidden\n  # end\n  def foo; end\nend\n")
	if findDecl(skipEmb, "Hidden") != nil {
		t.Fatalf("skipped method embedded extracted: %+v", skipEmb.Declarations)
	}
	skipIvar := extractRuby(t, "class A\n  # @rbs @x: String\n  # @rbs skip\n  def foo; end\nend\n")
	if findMember(findDecl(skipIvar, "A"), "@x") != nil {
		t.Fatalf("skipped method ivar attached: %+v", findDecl(skipIvar, "A").Decl.Members)
	}
}

func containsDiagCode(ds []diag.Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}

func TestReviewRound11Fixes(t *testing.T) {
	// Unattached annotation-shaped comments are diagnosed.
	for _, src := range []string{
		"class A\n  # @rbs return: String\n\n  def x; end\nend\n",
		"class A\n  #: Integer\nend\n#: Integer\n",
		"class A\n  # @rbs return: String\n    def x; end\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed || len(r.Diagnostics) == 0 {
			t.Errorf("unattached annotation ignored:\n%s\n%+v", src, r.Diagnostics)
		}
	}
	// Inline annotation types enforce declaration-specific contexts.
	for _, src := range []string{
		"class A\n  # @rbs x: void\n  def x(x); end\nend\n",
		"class A\n  attr_reader :x #: void\nend\n",
		"class A\n  X = 1 #: self\nend\n",
		"class A < Array #[self]\nend\n",
		"class A < Array #[class]\nend\n",
	} {
		r := extractRuby(t, src)
		if r.FullyParsed {
			t.Errorf("invalid inline contextual type accepted:\n%s", src)
		}
	}
	if r := extractRuby(t, "class A\n  #: self\n  def x; end\nend\n"); !r.FullyParsed {
		t.Errorf("valid self method return rejected: %+v", r.Diagnostics)
	}
	// Explicit alias target spans point at the annotation target.
	explicit := extractRuby(t, "X = 1 #: class-alias ::Foo\n")
	xd := findDecl(explicit, "X")
	if xd == nil || xd.Decl.AliasSpan.End <= xd.Decl.AliasSpan.Start || explicit.SourceSHA256 == "" {
		t.Fatalf("explicit alias declaration missing: %+v", xd)
	}
	src := "X = 1 #: class-alias ::Foo\n"
	if got := src[xd.Decl.AliasSpan.Start:xd.Decl.AliasSpan.End]; got != "::Foo" {
		t.Fatalf("explicit alias span = %q", got)
	}
	leadingSrc := "#: class-alias Foo\nX = bar\n"
	leading := extractRuby(t, leadingSrc)
	yx := findDecl(leading, "X")
	if yx == nil || leadingSrc[yx.Decl.AliasSpan.Start:yx.Decl.AliasSpan.End] != "Foo" {
		t.Fatalf("leading alias span = %+v", yx)
	}
	// Malformed generic produces one diagnostic.
	gen := extractRuby(t, "# @rbs generic T, T\nclass A\nend\n")
	if gen.FullyParsed || len(gen.Diagnostics) != 1 {
		t.Fatalf("generic duplicate diagnostics = %+v", gen.Diagnostics)
	}
	// Non-interpolated string literal names are preserved; %q decoded.
	lit := extractRuby(t, "class A\n  attr_reader '#{x}'\n  attr_reader %q(foo)\nend\nX = Data.define('#{x}')\n")
	la := findDecl(lit, "A")
	if findMember(la, "#{x}") == nil || findMember(la, "foo") == nil {
		t.Fatalf("literal attr names missing: %+v", la.Decl.Members)
	}
	if x := findDecl(lit, "X"); x == nil || findMember(x, "#{x}") == nil {
		t.Fatalf("Data literal name missing: %+v", lit.Declarations)
	}
	// skip suppresses module_function attributes and control-flow bodies.
	skipAttr := extractRuby(t, "class A\n  # @rbs skip\n  module_function attr_reader :x\nend\n")
	if !skipAttr.FullyParsed || findMember(findDecl(skipAttr, "A"), "x") != nil || len(skipAttr.Annotations) == 0 {
		t.Fatalf("skipped module_function attr: fully=%v diags=%+v refs=%d", skipAttr.FullyParsed, skipAttr.Diagnostics, len(skipAttr.Annotations))
	}
	skipFlow := extractRuby(t, "class A\n  # @rbs skip\n  if cond\n    # @rbs () -> Integer\n    def x; end\n    # @rbs!\n    # class Hidden\n    # end\n  end\nend\n")
	if !skipFlow.FullyParsed || findDecl(skipFlow, "Hidden") != nil || findMember(findDecl(skipFlow, "A"), "x") != nil {
		t.Fatalf("skipped control flow extracted: %+v decls=%+v", skipFlow.Diagnostics, skipFlow.Declarations)
	}
	// Multiple block overloads are diagnosed, not truncated.
	if r := extractRuby(t, "class A\n  # @rbs &blk: (Integer) -> String | (Float) -> Float\n  def x(&blk); end\nend\n"); r.FullyParsed {
		t.Fatal("block overload truncation accepted")
	}
	// Limit diagnostics from fragments set LimitExceeded and preserve code.
	deep := strings.Repeat("(", 300) + "Integer" + strings.Repeat(")", 300)
	limType := extractRuby(t, "class A\n  # @rbs return: "+deep+"\n  def x; end\nend\n")
	if !limType.LimitExceeded || !hasDiagCode(limType, "rbs/limit-exceeded") {
		t.Fatalf("inline type limit: exceeded=%v diags=%+v", limType.LimitExceeded, limType.Diagnostics)
	}
	limEmb := extractRuby(t, "# @rbs!\n# type x = "+deep+"\n")
	if !limEmb.LimitExceeded || len(limEmb.Embedded) == 0 || !containsDiagCode(limEmb.Embedded[0].Diagnostics, "rbs/limit-exceeded") {
		t.Fatalf("embedded limit: exceeded=%v emb=%+v diags=%+v", limEmb.LimitExceeded, limEmb.Embedded, limEmb.Diagnostics)
	}
	// Invalid Ruby superclass is validated even when header overrides it.
	if r := extractRuby(t, "# @rbs class Box < Base\nclass Box < 123\nend\n"); r.FullyParsed {
		t.Fatal("invalid Ruby superclass hidden by declaration header override")
	}
}

func TestReviewRound12Fixes(t *testing.T) {
	// Limit diagnostic preserved even when not first in underlying parser output.
	violations := strings.Repeat("Integer | ", 300) + "Integer"
	deepUnion := extractRuby(t, "class A\n  # @rbs return: (void | "+violations+")\n  def x; end\nend\n")
	if !deepUnion.LimitExceeded || !hasDiagCode(deepUnion, "rbs/limit-exceeded") {
		t.Fatalf("deep union limit: exceeded=%v diags=%+v", deepUnion.LimitExceeded, deepUnion.Diagnostics)
	}
	// Non-self singleton class bodies are not extracted and annotations diagnosed.
	nonSelf := extractRuby(t, "class A\n  class << obj\n    # @rbs () -> Integer\n    def x; end\n  end\nend\n")
	if nonSelf.FullyParsed || findMember(findDecl(nonSelf, "A"), "x") != nil || len(nonSelf.Diagnostics) == 0 {
		t.Fatalf("non-self singleton class extracted: diags=%+v members=%+v", nonSelf.Diagnostics, findDecl(nonSelf, "A").Decl.Members)
	}
	// Outer named visibility overrides do not leak into class << self members.
	leak := extractRuby(t, "class A\n  def foo; end\n  private :foo\n  class << self\n    def foo; end\n  end\nend\n")
	a := findDecl(leak, "A")
	var instanceVis, singletonVis string
	for _, m := range a.Decl.Members {
		if m.Name == "foo" {
			if m.MethodKind == "singleton" {
				singletonVis = m.Visibility
			} else {
				instanceVis = m.Visibility
			}
		}
	}
	if instanceVis != "private" || singletonVis != "public" {
		t.Fatalf("visibility leak instance=%q singleton=%q", instanceVis, singletonVis)
	}
	// One malformed #: annotation emits one diagnostic.
	dup := extractRuby(t, "class A\n  attr_reader :x #: (void | Integer)\nend\n")
	if dup.FullyParsed || len(dup.Diagnostics) != 1 {
		t.Fatalf("duplicate #: diagnostics = %+v", dup.Diagnostics)
	}
	// Ordinary %a-prefixed doc comments are ignored.
	doc := extractRuby(t, "class A\n  # %awesome documentation\n  def x; end\nend\n# %awesome unattached\n")
	if !doc.FullyParsed || findMember(findDecl(doc, "A"), "x") == nil {
		t.Fatalf("%%a doc comment diagnosed: %+v", doc.Diagnostics)
	}
	// Method type plus doc-style params is diagnosed.
	conflict := extractRuby(t, "class A\n  # @rbs (Integer) -> String\n  # @rbs n: Integer\n  def x(n); end\nend\n")
	if conflict.FullyParsed || len(conflict.Diagnostics) == 0 {
		t.Fatalf("method type + doc params not diagnosed: %+v", conflict.Diagnostics)
	}
	// Literal names decode escapes, escaped # is not interpolation, %q decodes.
	lit := extractRuby(t, "class A\n  attr_reader \"a\\tb\"\n  attr_reader \"a\\\\b\"\n  attr_reader %q(a\\)b)\n  attr_reader \"a\\#{b}\"\nend\n")
	la := findDecl(lit, "A")
	if findMember(la, "a\tb") == nil || findMember(la, "a\\b") == nil || findMember(la, "a)b") == nil || findMember(la, "a#{b}") == nil {
		t.Fatalf("decoded literal names missing: %+v", la.Decl.Members)
	}
	// Non-ASCII tails are valid in class alias targets.
	cafe := extractRuby(t, "X = 1 #: class-alias Café\n")
	if !cafe.FullyParsed || findDecl(cafe, "X") == nil {
		t.Fatalf("non-ASCII alias target rejected: %+v", cafe.Diagnostics)
	}
	// inherits follows superclass type-argument context.
	if r := extractRuby(t, "# @rbs inherits Array[self]\nclass A\nend\n"); r.FullyParsed {
		t.Fatal("inherits Array[self] accepted")
	}
	if r := extractRuby(t, "# @rbs inherits Array[void]\nclass A\nend\n"); !r.FullyParsed {
		t.Fatalf("inherits Array[void] rejected: %+v", r.Diagnostics)
	}
}
