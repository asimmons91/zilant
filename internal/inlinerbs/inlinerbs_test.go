package inlinerbs

import (
	"context"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbssyntax"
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
