package typecheck

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/rbssyntax"
	"github.com/asimmons91/zilant/internal/rbstypes"
)

func buildReviewEnv(t *testing.T, rbs, ruby string, mutate func(*Options)) *Environment {
	t.Helper()
	opts := Options{ProfileID: "dragonruby-7.25"}
	if rbs != "" {
		opts.RBSFiles = []File{{Path: "sig/app.rbs", Content: []byte(rbs)}}
	}
	if ruby != "" {
		opts.RubyFiles = []File{{Path: "app/app.rb", Content: []byte(ruby)}}
	}
	if mutate != nil {
		mutate(&opts)
	}
	env, err := Build(context.Background(), opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return env
}

func checkReviewRuby(t *testing.T, env *Environment, src string, sev diag.Severity) []diag.Diagnostic {
	t.Helper()
	if sev == "" {
		sev = diag.SeverityError
	}
	ds, err := Check(context.Background(), env, []byte(src), CheckOptions{Path: "app/check.rb", Severity: sev})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return ds
}

func diagCodes(ds []diag.Diagnostic) map[string]int {
	out := map[string]int{}
	for _, d := range ds {
		out[d.Code]++
	}
	return out
}

func hasDiag(ds []diag.Diagnostic, code string, substr string) bool {
	for _, d := range ds {
		if d.Code == code && strings.Contains(d.Message, substr) {
			return true
		}
	}
	return false
}

func TestReviewEmbeddedDeclarationsNotDuplicated(t *testing.T) {
	src := "# @rbs!\n# type foo = Integer\n# class TopEmbedded\n# end\nclass A\n  # @rbs!\n  # class Inner\n  # end\nend\n"
	env := buildReviewEnv(t, "", src, nil)
	for _, d := range env.Diagnostics() {
		t.Fatalf("unexpected environment diagnostic: %+v", d)
	}
	if _, ok := env.ResolveAlias("foo", nil); !ok {
		t.Fatalf("embedded alias foo missing")
	}
	if !env.HasClass("TopEmbedded") || !env.HasClass("A::Inner") {
		t.Fatalf("embedded classes missing: %v", env.ClassNames())
	}
	if env.HasClass("Inner") {
		t.Fatalf("embedded nested class leaked to top-level: %v", env.ClassNames())
	}
}

func TestReviewCrossLayerSuperclassOverride(t *testing.T) {
	env := buildReviewEnv(t, "class A\nend\nclass C < A\nend\n", "class C < B\nend\nclass B\nend\n", nil)
	for _, d := range env.Diagnostics() {
		if d.Code == "rbs/conflicting-declaration" {
			t.Fatalf("cross-layer superclass override diagnosed conflict: %+v", d)
		}
	}
	sup, ok := env.Superclass("C")
	if !ok || sup != "B" {
		t.Fatalf("Superclass(C) = %q/%v; want higher-precedence inline B", sup, ok)
	}
}

func TestReviewSameLayerKindGenericsAndModuleSelfConflicts(t *testing.T) {
	env := buildReviewEnv(t, "", "", func(o *Options) {
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("class Clash\nend\nclass Generic[T]\nend\nclass SelfA\nend\nclass SelfB\nend\nmodule Mod : SelfA\nend\n")},
			{Path: "sig/b.rbs", Content: []byte("module Clash\nend\nclass Generic\nend\nmodule Mod : SelfB\nend\n")},
		}
	})
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "kind for Clash") {
		t.Fatalf("missing kind conflict diagnostics: %+v", ds)
	}
	if !hasDiag(ds, "rbs/conflicting-declaration", "type parameters for Generic") {
		t.Fatalf("missing generic conflict diagnostics: %+v", ds)
	}
	if !hasDiag(ds, "rbs/conflicting-declaration", "module self type for Mod") {
		t.Fatalf("missing module self conflict diagnostics: %+v", ds)
	}
}

func TestReviewEnvironmentLimitsDeclarationsAndNesting(t *testing.T) {
	env := buildReviewEnv(t, "", "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.MaxDeclarations = 1
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("class A\nend\n")},
			{Path: "sig/b.rbs", Content: []byte("class B\nend\n")},
			{Path: "sig/c.rbs", Content: []byte("class C\nend\n")},
		}
	})
	if !env.LimitExceeded() {
		t.Fatalf("declaration limit not reported")
	}
	if !hasDiag(env.Diagnostics(), "rbs/limit-exceeded", "limit") {
		t.Fatalf("missing limit diagnostic: %+v", env.Diagnostics())
	}
	if !env.HasClass("A") || env.HasClass("C") {
		t.Fatalf("partial environment wrong: %v", env.ClassNames())
	}

	nest := buildReviewEnv(t, "", "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.MaxNestingDepth = 1
		o.RBSFiles = []File{{Path: "sig/nest.rbs", Content: []byte("class Outer\n  class Inner\n    class Deep\n    end\n  end\nend\n")}}
	})
	if !nest.LimitExceeded() || !hasDiag(nest.Diagnostics(), "rbs/limit-exceeded", "limit") {
		t.Fatalf("nesting limit not reported: %+v", nest.Diagnostics())
	}
	if !nest.HasClass("Outer::Inner") || nest.HasClass("Outer::Inner::Deep") {
		t.Fatalf("nesting partial environment wrong: %v", nest.ClassNames())
	}
}

func TestReviewInlineConstantsAndTopLevelMembers(t *testing.T) {
	src := "TOP = 1 #: Integer\nclass C\n  MAX = \"bad\" #: Integer\nend\n"
	env := buildReviewEnv(t, "", src, nil)
	if _, ok := env.ResolveAlias("TOP", nil); ok {
		// Constants are stored as constants, not aliases.
		t.Fatalf("constant stored as alias")
	}
	if typ, ok := env.LookupConstant("", "TOP"); !ok || typ.Render() != "Integer" {
		t.Fatalf("top-level inline constant = %s/%v", typ.Render(), ok)
	}
	if typ, ok := env.LookupConstant("C", "MAX"); !ok || typ.Render() != "Integer" {
		t.Fatalf("class inline constant = %s/%v", typ.Render(), ok)
	}
	ds := checkReviewRuby(t, env, src, "")
	if len(ds) != 1 || ds[0].Code != "types/assignment-type-mismatch" {
		t.Fatalf("inline constant assignment check = %+v", ds)
	}
}

func TestReviewUnknownNamesSuperclassAndAliases(t *testing.T) {
	env := buildReviewEnv(t, "class Child < UndefinedSuperX\nend\nclass Alias1 = UndefinedAliasY\n", "", nil)
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/unknown-name", "UndefinedSuperX") {
		t.Fatalf("missing superclass unknown-name: %+v", ds)
	}
	if !hasDiag(ds, "rbs/unknown-name", "UndefinedAliasY") {
		t.Fatalf("missing class alias target unknown-name: %+v", ds)
	}
}

func TestReviewOverloadInheritSingletonAttrAndAliasTwoPass(t *testing.T) {
	rbs := `class Base
  def m: (Integer) -> void
end
class Child < Base
  def m: (String) -> void | ...
end
class Sing
  attr_reader self.count: Integer
  def count: () -> String
  alias a b
  def b: () -> Integer
end
`
	env := buildReviewEnv(t, rbs, "class Child\n  def run\n    m(1)\n  end\nend\n", nil)
	for _, d := range env.Diagnostics() {
		if d.Code == "rbs/conflicting-declaration" {
			t.Fatalf("unexpected rbs conflict: %+v", d)
		}
	}
	childM := env.LookupMethod("Child", "m", "instance-method")
	if childM == nil || !childM.Sig.UntypedArgs {
		t.Fatalf("overload-inheriting method not conservative unknown: %+v", childM)
	}
	orig := rbstypes.FormatMethod(childM.Sig)
	childM.Sig.Return = rbstypes.Named("String")
	childM.Sig.UntypedArgs = false
	again := env.LookupMethod("Child", "m", "instance-method")
	if rbstypes.FormatMethod(again.Sig) != orig {
		t.Fatalf("LookupMethod exposed mutable environment state: %s vs %s", rbstypes.FormatMethod(again.Sig), orig)
	}
	if sig := env.LookupMethod("Sing", "count", "singleton-method"); sig == nil || sig.Sig.Return.Render() != "Integer" {
		t.Fatalf("singleton attr lookup = %+v", sig)
	}
	if sig := env.LookupMethod("Sing", "count", "instance-method"); sig == nil || sig.Sig.Return.Render() != "String" {
		t.Fatalf("instance method lookup = %+v", sig)
	}
	if sig := env.LookupMethod("Sing", "a", "instance-method"); sig == nil || sig.Sig.Return.Render() != "Integer" {
		t.Fatalf("forward alias resolution = %+v", sig)
	}
	ds := checkReviewRuby(t, env, "class Child\n  def run\n    m(1)\n  end\nend\n", "")
	if len(ds) != 0 {
		t.Fatalf("overload inherited call reported false mismatch: %+v", ds)
	}
}

func TestReviewAliasExpansionAndCycleDiagnostics(t *testing.T) {
	rbs := `type count = Integer
class C
  def takes: (count) -> void
end
class D
  def takes_loop: (loop_a) -> void
end
type loop_a = loop_b
type loop_b = loop_a
`
	ruby := "class C\n  def run\n    takes(\"bad\")\n  end\nend\nclass D\n  def run\n    takes_loop(\"anything\")\n  end\nend\n"
	env := buildReviewEnv(t, rbs, ruby, nil)
	envDiags := env.Diagnostics()
	if !hasDiag(envDiags, "rbs/conflicting-declaration", "recursive type alias") {
		t.Fatalf("missing recursive alias diagnostic: %+v", envDiags)
	}
	ds := checkReviewRuby(t, env, ruby, "")
	if len(ds) != 1 {
		t.Fatalf("alias check diagnostics = %+v", ds)
	}
	if ds[0].Code != "types/argument-type-mismatch" || !strings.Contains(ds[0].Message, "expected count, got String") {
		t.Fatalf("alias mismatch diagnostic = %+v", ds[0])
	}
}

func TestReviewCheckerControlFlowElseEnsure(t *testing.T) {
	rbs := `class Flow
  def takes_integer: (Integer) -> Integer
  def while_bad: () -> void
  def while_return_bad: () -> Integer
  def for_bad: () -> void
  def case_bad: () -> void
  def begin_bad: () -> void
  def if_else_bad: () -> void
  def ensure_ok: () -> Integer
end
`
	ruby := `class Flow
  def while_bad
    while true
      takes_integer("bad")
    end
  end

  def while_return_bad
    while true
      return "bad"
    end
  end

  def for_bad
    for x in [1]
      takes_integer("bad")
    end
  end

  def case_bad
    case value
    when 1
      takes_integer("bad")
    else
      takes_integer("bad2")
    end
  end

  def begin_bad
    begin
      takes_integer("bad")
    rescue
      takes_integer("bad2")
    end
  end

  def if_else_bad
    if true
      1
    else
      takes_integer("bad")
    end
  end

  def ensure_ok
    begin
      1
    ensure
      "bad"
    end
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/argument-type-mismatch"] != 7 || codes["types/return-type-mismatch"] != 1 {
		t.Fatalf("control-flow diagnostics = %d arg / %d ret: %+v", codes["types/argument-type-mismatch"], codes["types/return-type-mismatch"], ds)
	}
	for _, d := range ds {
		if strings.Contains(d.Message, "ensure") {
			t.Fatalf("unexpected ensure diagnostic: %+v", d)
		}
	}
}

func TestReviewCheckerInferenceFalsePositives(t *testing.T) {
	rbs := `class Infer
  @mask: Integer
  @bits: Integer
  def takes_syms: (Array[Symbol]) -> void
  def takes_sym: (Symbol) -> void
  def takes_strings: (Array[String]) -> void
  def takes_regexp: (Regexp) -> void
  def set: () -> void
  def calls: () -> void
end
`
	ruby := `class Infer
  def set
    @mask = 0x1e
    @bits = ~1
  end

  def calls
    takes_syms(%i[a b])
    takes_syms(%I[c d])
    takes_sym(%s(foo))
    takes_strings(%w[a b])
    takes_regexp(%r{x})
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := checkReviewRuby(t, env, ruby, "")
	if len(ds) != 0 {
		t.Fatalf("inference false positives: %+v", ds)
	}
}

func TestReviewCheckerConstructorBlocksShadowsNestedAndCascade(t *testing.T) {
	rbs := `class Foo
  def initialize: (Integer) -> void
  def self.new: (String) -> Foo
  def label: () -> Integer
end
class Runner
  @x: Integer
  def each: () { (Integer) -> String } -> void
  def each_pair: () { (Integer, Integer) -> void } -> void
  def times: (?) -> untyped
  def takes_integer: (Integer) -> void
  def explicit_return: () -> Integer
  def shadow_unknown: () -> void
  def shadow_known: (Integer) -> void
  def nested: () -> void
  def cascade: () -> void
end
class Opt
  def takes: (Integer?) -> void
  def ret: () -> Integer?
end
`
	env := buildReviewEnv(t, rbs, "", nil)

	ctor := `class Foo
  def run_ok
    Foo.new("ok").label
  end

  def run_bad
    Foo.new(1)
  end
end
`
	ds := checkReviewRuby(t, env, ctor, "")
	if len(ds) != 1 || ds[0].Code != "types/argument-type-mismatch" || !strings.Contains(ds[0].Message, "expected String, got Integer") {
		t.Fatalf("constructor explicit new check = %+v", ds)
	}

	blocks := `class Runner
  def explicit_return
    each { |x| return 1 }
  end

  def shadow_unknown
    x = "hello"
    times { |x| takes_integer(x) }
  end

  def shadow_known(x)
    each_pair { |x, y| x = "ok" }
  end

  def nested
    [takes_integer("bad1")]
    {a: takes_integer("bad2")}
    (1..takes_integer("bad3"))
    -> { takes_integer("bad4") }
    unknown_call { takes_integer("bad5") }
    super(takes_integer("bad6"))
  end

  def cascade
    takes_integer(@x = "bad")
  end
end
`
	ds = checkReviewRuby(t, env, blocks, "")
	codes := diagCodes(ds)
	if codes["types/block-type-mismatch"] != 0 || codes["types/return-type-mismatch"] != 0 {
		t.Fatalf("block return/shadow false positives: %+v", ds)
	}
	if codes["types/argument-type-mismatch"] != 6 || codes["types/assignment-type-mismatch"] != 2 {
		t.Fatalf("nested/cascade diagnostics = %+v", ds)
	}
	// Cascade must not emit a duplicate argument mismatch for @x = "bad".
	for _, d := range ds {
		if d.Code == "types/argument-type-mismatch" && strings.Contains(d.Message, "@x") {
			t.Fatalf("cascade duplicate diagnostic: %+v", d)
		}
	}

	opt := `class Opt
  def call_takes
    takes(flag ? 1 : nil)
  end

  def ret
    flag ? 1 : nil
  end
end
`
	if ds := checkReviewRuby(t, env, opt, ""); len(ds) != 0 {
		t.Fatalf("optional/union compatibility false positive: %+v", ds)
	}
}

func TestReviewRound2LambdaAndBlockClauses(t *testing.T) {
	rbs := `class Lam
  def takes_integer: (Integer) -> void
  def ret_lambda: () -> String
  def lam_rescue: () -> void
end
class Blk
  def each: (?) -> untyped
  def each_int: () { () -> Integer } -> void
  def run: (String) -> void
  def block_ret: () -> void
end
`
	ruby := `class Lam
  def ret_lambda
    -> { return 1 }
  end

  def lam_rescue
    fn = -> { 1 rescue takes_integer("bad") }
  end
end

class Blk
  def run(x)
    each do |x|
      x
    rescue
      x = 1
    end
  end

  def block_ret
    each_int do
      1
    rescue
      "bad"
    end
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/return-type-mismatch"] != 0 {
		t.Fatalf("lambda return checked against enclosing method: %+v", ds)
	}
	if codes["types/argument-type-mismatch"] != 1 {
		t.Fatalf("lambda rescue call not traversed: %+v", ds)
	}
	if codes["types/assignment-type-mismatch"] != 0 {
		t.Fatalf("block rescue clause lost block-param shadowing: %+v", ds)
	}
	if codes["types/block-type-mismatch"] != 1 {
		t.Fatalf("block rescue return not joined/checked: %+v", ds)
	}
}

func TestReviewRound2NamespacesUseAndGenerics(t *testing.T) {
	rbs := `module A
  class Foo
  end
  type item = Integer
  class Base
  end
  class Bar < Base
    def make: () -> Foo
    def takes: (item) -> void
    def self.build: () -> Foo
  end
  class AliasFoo = Foo
end
class Sink[in T]
end
class Gen
  def takes: (Sink[Integer]) -> void
  def takes_num: (Sink[Numeric]) -> void
  def make_num: () -> Sink[Numeric]
  def make_int: () -> Sink[Integer]
  def good: () -> void
  def bad: () -> void
  def arity: (Array[Integer, String]) -> void
end
class G[T]
end
class BadGeneric
  def x: (G[Integer, String]) -> void
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	for _, d := range env.Diagnostics() {
		if d.Code == "rbs/unknown-name" {
			t.Fatalf("valid lexical/enclosing namespace emitted unknown-name: %+v", d)
		}
	}
	if sup, ok := env.Superclass("A::Bar"); !ok || sup != "A::Base" {
		t.Fatalf("Superclass(A::Bar) = %q/%v; want A::Base", sup, ok)
	}
	if typ, ok := env.ResolveAlias("A::AliasFoo", nil); !ok || typ.Kind != rbstypes.Class || typ.Name != "A::Foo" {
		t.Fatalf("class alias target not canonicalized: %+v ok=%v", typ, ok)
	}
	if !hasDiag(env.Diagnostics(), "rbs/conflicting-declaration", "wrong number of type arguments for Array: expected 1, got 2") {
		t.Fatalf("missing Array arity diagnostic: %+v", env.Diagnostics())
	}
	if !hasDiag(env.Diagnostics(), "rbs/conflicting-declaration", "wrong number of type arguments for G: expected 1, got 2") {
		t.Fatalf("missing generic class arity diagnostic: %+v", env.Diagnostics())
	}
	ruby := `class A
  class Bar
    def run
      make
      takes("bad")
      A::Bar.build
    end
  end
end
class Gen
  def good
    takes(make_num())
  end
  def bad
    takes_num(make_int())
  end
  def uses_arity
    arity([1])
  end
end
`
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/argument-type-mismatch"] != 2 {
		// One alias mismatch in A::Bar#run and one contravariance-invalid call
		// in Gen#bad; Gen#good must remain compatible.
		t.Fatalf("namespace/variance check diagnostics = %+v", ds)
	}
}

func TestReviewRound2MixinOrderLocalsLeakAndReceiver(t *testing.T) {
	rbs := `module Pre
  def foo: (String) -> void
end
module IncA
  def bar: (String) -> void
end
module IncB
  def bar: (Integer) -> void
end
class C
  prepend Pre
  include IncA
  include IncB
  def foo: (Integer) -> void
  def run: () -> void
end
module Ext
  def build: (Integer) -> void
end
class BaseD
  def self.build: (String) -> void
end
class D < BaseD
  extend Ext
  def self.run: () -> void
end
class B
  def takes_integer: (Integer) -> void
end
class Other
  def self.takes: (String) -> void
end
class Wrap
  def self.takes: (Integer) -> void
end
`
	ruby := `class C
  def run
    foo("ok")
    bar(1)
  end
end
class D
  def self.run
    build(1)
  end
end
class A
  x = "leak"
end
class B
  def run
    takes_integer(x)
  end
end
class Wrap
  def Other.takes
    takes("ok")
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	if m := env.LookupMethod("C", "foo", "instance-method"); m == nil || m.Owner != "Pre" {
		t.Fatalf("prepend did not take precedence: %+v", m)
	}
	if m := env.LookupMethod("C", "bar", "instance-method"); m == nil || m.Owner != "IncB" {
		t.Fatalf("last include did not take precedence: %+v", m)
	}
	if m := env.LookupMethod("D", "build", "singleton-method"); m == nil || m.Owner != "Ext" {
		t.Fatalf("extend did not precede superclass singleton: %+v", m)
	}
	ds := checkReviewRuby(t, env, ruby, "")
	if len(ds) != 0 {
		t.Fatalf("mixin order/locals leak/explicit receiver false positives: %+v", ds)
	}

	// Syntactic fallback must record an explicit constant receiver under that
	// receiver rather than the enclosing class.
	fallback := buildReviewEnv(t, "", "class Other\nend\nclass Wrap\n  def Other.takes\n  end\nend\n", nil)
	if m := fallback.LookupMethod("Other", "takes", "singleton-method"); m == nil {
		t.Fatalf("explicit receiver method not recorded under Other: %v", fallback.ClassNames())
	}
	if m := fallback.LookupMethod("Wrap", "takes", "singleton-method"); m != nil {
		t.Fatalf("explicit receiver method leaked under enclosing Wrap: %+v", m)
	}
}

func TestReviewRound2MethodClausesMalformedAliasMethodAndUseDiagnostics(t *testing.T) {
	rbs := `class Clauses
  def takes: (Integer) -> void
  def m: () -> Integer
  def with_rescue: () -> void
  def with_ensure: () -> void
  def with_lambda: () -> void
end
class AliasMethod
  def old: () -> Integer
end
`
	ruby := `class Clauses
  def m
    1
  rescue
    "bad"
  end
  def with_rescue
    begin
      1
    rescue
      takes("bad1")
    end
  end
  def with_ensure
    1
  ensure
    takes("bad2")
  end
  def with_lambda
    fn = -> { 1 rescue takes("bad3") }
  end
end
class AliasMethod
  alias_method :new_name, :old
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/return-type-mismatch"] != 1 {
		t.Fatalf("method rescue return not checked: %+v", ds)
	}
	if codes["types/argument-type-mismatch"] < 3 {
		t.Fatalf("method/ensure/lambda rescue calls not traversed: %+v", ds)
	}
	if sig := env.LookupMethod("AliasMethod", "new_name", "instance-method"); sig == nil || sig.Sig.Return.Render() != "Integer" {
		t.Fatalf("alias_method call not projected: %+v", sig)
	}

	// Malformed Ruby declarations must not create classes/methods.
	malformed := buildReviewEnv(t, "", "class Broken\n  def x\n", nil)
	if malformed.HasClass("Broken") || malformed.LookupMethod("Broken", "x", "instance-method") != nil {
		t.Fatalf("malformed declaration leaked into environment: %v", malformed.ClassNames())
	}
	sibling := buildReviewEnv(t, "", "class Good\n  def ok\n  end\nend\nclass Broken\n  def x\n", nil)
	if !sibling.HasClass("Good") || sibling.LookupMethod("Good", "ok", "instance-method") == nil {
		t.Fatalf("valid sibling missing near malformed declaration: %v", sibling.ClassNames())
	}
	if sibling.HasClass("Broken") || sibling.LookupMethod("Broken", "x", "instance-method") != nil {
		t.Fatalf("malformed sibling leaked: %v", sibling.ClassNames())
	}

	// Use diagnostics: conflicting/duplicate aliases, missing targets, and
	// ambiguous wildcard matches.
	useEnv := buildReviewEnv(t, `module A
  class Foo
  end
  class Thing
  end
end
module B
  class Foo
  end
  class Thing
  end
end
use A::Foo
use B::Foo
use Missing::Thing
use A::*
use B::*
class C
  def x: (Thing) -> void
end
`, "", nil)
	useDiags := useEnv.Diagnostics()
	if !hasDiag(useDiags, "rbs/conflicting-declaration", "conflicting use alias Foo") {
		t.Fatalf("missing conflicting use alias: %+v", useDiags)
	}
	if !hasDiag(useDiags, "rbs/unknown-name", "unknown use target") {
		t.Fatalf("missing unknown use target: %+v", useDiags)
	}
	ambiguousEnv := buildReviewEnv(t, `module A
  class Thing
  end
end
module B
  class Thing
  end
end
use A::*
use B::*
class C
  def x: (Thing) -> void
end
`, "", nil)
	if !hasDiag(ambiguousEnv.Diagnostics(), "rbs/conflicting-declaration", "ambiguous type name") {
		t.Fatalf("missing ambiguous wildcard diagnostic: %+v", ambiguousEnv.Diagnostics())
	}
	dupEnv := buildReviewEnv(t, `module A
  class Foo
  end
end
use A::Foo
use A::Foo
`, "", nil)
	if !hasDiag(dupEnv.Diagnostics(), "rbs/duplicate-declaration", "duplicate use alias Foo") {
		t.Fatalf("missing duplicate use alias: %+v", dupEnv.Diagnostics())
	}
}

func TestReviewRound2Cancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(ctx, Options{ProfileID: "dragonruby-7.25"}); err == nil {
		t.Fatalf("Build with canceled context returned nil error")
	}
	env := buildReviewEnv(t, "class C\n  def x: () -> Integer\nend\n", "", nil)
	if _, err := Check(ctx, env, []byte("class C\n  def x\n    1\n  end\nend\n"), CheckOptions{Path: "app/check.rb"}); err == nil {
		t.Fatalf("Check with canceled context returned nil error")
	}
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	b := &builder{ctx: cctx, opts: Options{MaxDiagnostics: 10, MaxDeclarations: 10}, env: &Environment{classes: map[string]*ClassInfo{}, typeAliases: map[string]rbstypes.Type{}, constants: map[string]rbstypes.Type{}}, seenDiag: map[string]bool{}}
	b.addDeclaration(&rbssyntax.Declaration{Kind: rbssyntax.DeclClass, Name: "A"}, "a.rbs", "a.rbs", "project", 2, true, useSet{}, nil, "", false, rbssyntax.Span{}, nil, 0)
	if b.cancelErr == nil {
		t.Fatalf("addDeclaration swallowed canceled context")
	}
}

func TestReviewRound2ClassClausesTraversed(t *testing.T) {
	rbs := `class ClassClause
  def self.takes: (Integer) -> void
end
`
	ruby := `class ClassClause
  takes("class-body")
rescue
  takes("class-rescue")
ensure
  takes("class-ensure")
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := checkReviewRuby(t, env, ruby, "")
	if len(ds) < 3 {
		t.Fatalf("class body/clause calls not traversed: %+v", ds)
	}
}

func TestReviewRound3NestedClosuresKeywordArgsAndIvars(t *testing.T) {
	rbs := `class Nest
  def each_str: () { () -> String } -> void
  def takes_opts: (Hash[Symbol, Integer]) -> void
  def run: () -> void
  def opts: () -> void
end
class Foo
  @x: Integer
  def self.configure: () -> void
  def inst: () -> void
end
class Bar
  self.@c: Integer
  def self.bad: () -> void
end
`
	ruby := `class Nest
  def run
    each_str do
      unknown_with_block do
        1
      end
      "ok"
    end
    -> { 1 }
  end

  def opts
    takes_opts(x: 1)
  end
end
class Foo
  def self.configure
    @x = "name"
  end
  def inst
    @x = 1
  end
end
class Bar
  def self.bad
    @c = "no"
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/block-type-mismatch"] != 0 {
		t.Fatalf("nested closure inherited outer block return: %+v", ds)
	}
	if codes["types/argument-type-mismatch"] != 0 {
		t.Fatalf("keyword hash to positional parameter false arity error: %+v", ds)
	}
	if codes["types/assignment-type-mismatch"] != 1 {
		t.Fatalf("instance/singleton ivar separation wrong: %+v", ds)
	}
}

func TestReviewRound3MixinCanonicalizationAliasSuperModuleFunctionAndCycles(t *testing.T) {
	rbs := `module A
  module Mix
    def mixed: (Integer) -> void
  end
  class C
    include Mix
    def run: () -> void
  end
end
module Mix
  def mixed: (String) -> void
end
class Base
  def f: (Integer) -> void
end
class Alias = Base
class Child < Alias
  def run: () -> void
end
module Util
  def self?.helper: (Integer) -> Integer
end
class UseUtil
  include Util
  def run: () -> void
end
use X::*
module X
  type loop_a = Y::loop_b
end
module Y
  type loop_b = loop_a
end
`
	ruby := `class A
  class C
    def run
      mixed(1)
    end
  end
end
class Child
  def run
    f("bad")
  end
end
class UseUtil
  def run
    helper("bad2")
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	if !hasDiag(env.Diagnostics(), "rbs/conflicting-declaration", "recursive type alias") {
		t.Fatalf("namespaced/use-imported recursive alias missed: %+v", env.Diagnostics())
	}
	if m := env.LookupMethod("A::C", "mixed", "instance-method"); m == nil || m.Owner != "A::Mix" {
		t.Fatalf("mixin target not canonicalized: %+v", m)
	}
	if sup, ok := env.Superclass("Child"); !ok || sup != "Base" {
		t.Fatalf("class-alias superclass not expanded: %q/%v", sup, ok)
	}
	if m := env.LookupMethod("UseUtil", "helper", "instance-method"); m == nil || m.Sig.Return.Render() != "Integer" {
		t.Fatalf("module_function instance lookup missing: %+v", m)
	}
	if m := env.LookupMethod("Util", "helper", "singleton-method"); m == nil || m.Sig.Return.Render() != "Integer" {
		t.Fatalf("module_function singleton lookup missing: %+v", m)
	}
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/argument-type-mismatch"] != 2 {
		t.Fatalf("mixin/alias-super/module-function diagnostics = %+v", ds)
	}
	// Util.helper("bad") must also resolve the module_function singleton key.
	utilCall := checkReviewRuby(t, env, "class UseUtil\n def run\n  Util.helper(\"bad\")\n end\nend\n", "")
	if len(utilCall) != 1 || utilCall[0].Code != "types/argument-type-mismatch" {
		t.Fatalf("Util.helper singleton call = %+v", utilCall)
	}
}

func TestReviewRound3CheckerConstantLexicalResolutionAndCoverage(t *testing.T) {
	rbs := `class Foo
  def initialize: () -> void
  def val: () -> String
end
module A
  class Foo
    def initialize: () -> void
    def val: () -> Integer
  end
  class Other
    def self.takes: (String) -> void
  end
  class C
    def run: () -> Integer
  end
  class Wrap
    def self.takes: (Integer) -> void
  end
end
`
	ruby := `module A
  class C
    def run
      Foo.new.val
    end
  end
  class Wrap
    def Other.takes
      takes("ok")
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, func(o *Options) { o.ScopeRoot = "game" })
	ds := checkReviewRuby(t, env, ruby, "")
	if len(ds) != 0 {
		t.Fatalf("lexical constant/receiver resolution false positives: %+v", ds)
	}
	cov := env.Coverage()
	if cov.ProfileID != "dragonruby-7.25" || cov.CoreProfileID == "" || cov.PackHash == "" || cov.ScopeRoot != "game" {
		t.Fatalf("coverage profile/scope metadata incomplete: %+v", cov)
	}
	if cov.Available == 0 || cov.Uncertain == 0 || cov.Fingerprint == "" {
		t.Fatalf("coverage availability/fingerprint incomplete: %+v", cov)
	}
	if len(cov.Sources) < 4 {
		t.Fatalf("coverage source provenance incomplete: %+v", cov.Sources)
	}
	seenRoles := map[string]bool{}
	for _, src := range cov.Sources {
		seenRoles[src.Role] = true
		if len(src.SHA256) != 64 || src.Bytes <= 0 {
			t.Fatalf("bad source provenance entry: %+v", src)
		}
	}
	for _, role := range []string{"profile-signature", "project-rbs", "ruby"} {
		if !seenRoles[role] {
			t.Fatalf("missing source role %s: %+v", role, cov.Sources)
		}
	}
	// Fingerprint is deterministic independent of file input ordering and
	// changes when source content changes.
	env2 := buildReviewEnv(t, rbs, ruby, func(o *Options) { o.ScopeRoot = "game" })
	if env2.Coverage().Fingerprint != cov.Fingerprint {
		t.Fatalf("coverage fingerprint not deterministic: %s vs %s", env2.Coverage().Fingerprint, cov.Fingerprint)
	}
	env3 := buildReviewEnv(t, rbs+"\n# changed\n", ruby, func(o *Options) { o.ScopeRoot = "game" })
	if env3.Coverage().Fingerprint == cov.Fingerprint {
		t.Fatalf("coverage fingerprint did not change with source content")
	}
	cov.Sources[0].SHA256 = "mutated"
	cov2 := env.Coverage()
	if cov2.Sources[0].SHA256 == "mutated" {
		t.Fatalf("Coverage exposed mutable source slice")
	}
}

func TestReviewRound4RubyRuntimeAndOperatorFallbacks(t *testing.T) {
	env := buildReviewEnv(t, "", "class Mystery < SomeUnknownEngineClass\n  include UnknownRuntimeMixin\nend\n", nil)
	for _, d := range env.Diagnostics() {
		if d.Provider == "rbs" {
			t.Fatalf("unresolved Ruby superclass/mixin emitted rbs diagnostic: %+v", d)
		}
	}
	annotated := buildReviewEnv(t, "", "# @rbs inherits MissingInlineSuper\nclass X\nend\n", nil)
	if !hasDiag(annotated.Diagnostics(), "rbs/unknown-name", "MissingInlineSuper") {
		t.Fatalf("annotated inline superclass unknown-name missing: %+v", annotated.Diagnostics())
	}

	rbs := `class Ops
  def takes_string: (String) -> void
  def a: () -> void
  def b: () -> void
  def c: () -> void
  def d: () -> void
end
`
	ruby := `class Ops
  def a
    v = nil
    takes_string(v || "fallback")
  end
  def b
    takes_string(nil || "fallback")
  end
  def c
    takes_string("x" || 1)
  end
  def d
    takes_string(true && "x")
  end
end
`
	ops := buildReviewEnv(t, rbs, "", nil)
	if ds := checkReviewRuby(t, ops, ruby, ""); len(ds) != 0 {
		t.Fatalf("truthiness-aware ||/&& fallback false positives: %+v", ds)
	}
}

func TestReviewRound4ExplicitReturnDeflectionUntypedParamsAndLexicalConstants(t *testing.T) {
	rbs := `class Ret
  def each: () { () -> String } -> void
  def with_block: () -> void
  def with_bad: () -> Integer
  def with_ok: () -> Integer
end
class Untyped
  def run: () { (?) -> untyped } -> void
  def block_ret: () { (?) -> Integer } -> void
  def get: (?) -> Integer
  def takes_str: (String) -> void
  def call_get: () -> void
  def call_block: () -> void
end
CONST: String
module A
  CONST: Integer
  class C
    def set: () -> void
  end
end
class B
  def set: () -> void
end
`
	ruby := `class Ret
  def with_block
    each do
      if flag
        return 1
      else
        return 2
      end
    end
  end
  def with_bad
    if flag
      return "bad"
    else
      return 1
    end
  end
  def with_ok
    if flag
      return 7
    else
      return 1
    end
  end
end
class Untyped
  def run
    yield 1, 2
  end
  def call_get
    takes_str(get())
  end
  def call_block
    block_ret { "bad" }
  end
end
module A
  class C
    def set
      CONST = 1
    end
  end
end
class B
  def set
    CONST = 1
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/return-type-mismatch"] != 1 {
		t.Fatalf("explicit return duplicate/leak diagnostics: %+v", ds)
	}
	if codes["types/block-type-mismatch"] != 1 {
		t.Fatalf("block return/untyped yield diagnostics: %+v", ds)
	}
	if codes["types/argument-type-mismatch"] != 1 {
		t.Fatalf("untyped method known-return mismatch missing: %+v", ds)
	}
	if codes["types/assignment-type-mismatch"] != 1 {
		t.Fatalf("lexical constant resolution diagnostics: %+v", ds)
	}
	// Ensure the return mismatch is only at the explicit return value.
	for _, d := range ds {
		if d.Code == "types/return-type-mismatch" && !strings.Contains(d.Message, "expected Integer, got String") {
			t.Fatalf("unexpected return mismatch: %+v", d)
		}
	}
}

func TestReviewRound4CanonicalConflictsLimitGenericAndNamespacedAliases(t *testing.T) {
	a := `use X::Base
use X::val
module X
  class Base
  end
  type val = String
end
class C < Base
  def m: (val) -> void
end
type t = val
`
	b := `use Y::Base
use Y::val
module Y
  class Base
  end
  type val = Integer
end
class C < Base
  def m: (val) -> void
end
type t = val
`
	conflictEnv := buildReviewEnv(t, "", "", func(o *Options) {
		o.RBSFiles = []File{{Path: "sig/a.rbs", Content: []byte(a)}, {Path: "sig/b.rbs", Content: []byte(b)}}
	})
	ds := conflictEnv.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "conflicting superclass for C") {
		t.Fatalf("alias/use-hidden superclass conflict missing: %+v", ds)
	}
	if !hasDiag(ds, "rbs/conflicting-declaration", "conflicting signature for C m") {
		t.Fatalf("use-hidden method signature conflict missing: %+v", ds)
	}
	if !hasDiag(ds, "rbs/conflicting-declaration", "conflicting type alias t") {
		t.Fatalf("alias-hidden type alias conflict missing: %+v", ds)
	}

	limitEnv := buildReviewEnv(t, "", "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.MaxFiles = 1
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("class A\n  def x: () -> B\nend\n")},
			{Path: "sig/b.rbs", Content: []byte("class B\nend\n")},
		}
	})
	if !limitEnv.LimitExceeded() || !hasDiag(limitEnv.Diagnostics(), "rbs/limit-exceeded", "limit") {
		t.Fatalf("limit environment missing limit diagnostic: %+v", limitEnv.Diagnostics())
	}
	for _, d := range limitEnv.Diagnostics() {
		if d.Code == "rbs/unknown-name" {
			t.Fatalf("limit partial environment emitted resolution diagnostic: %+v", d)
		}
	}

	genericRB := `module A
  type item = Integer
  class C
    def takes: (item) -> void
    def run: () -> void
  end
end
module B
  type item = String
  class D
    def takes: (item) -> void
  end
end
class Box[T]
  def get: () -> T
end
class Gen
  def make_box: () -> Box[String]
  def takes_int: (Integer) -> void
  def bad: () -> void
end
`
	genericRuby := `class A
  class C
    def run
      takes("bad")
    end
  end
end
class Gen
  def bad
    b = make_box()
    takes_int(b.get)
  end
end
`
	genv := buildReviewEnv(t, genericRB, "", nil)
	gds := checkReviewRuby(t, genv, genericRuby, "")
	if len(gds) != 2 || diagCodes(gds)["types/argument-type-mismatch"] != 2 {
		t.Fatalf("namespaced alias/generic receiver substitution diagnostics = %+v", gds)
	}
}

func TestReviewRound4MemberAliasChainLinear(t *testing.T) {
	const n = 1000
	var sb strings.Builder
	sb.WriteString("class Chain\n")
	for i := n; i >= 1; i-- {
		fmt.Fprintf(&sb, "  alias m%d m%d\n", i, i-1)
	}
	sb.WriteString("  def m0: () -> Integer\nend\n")
	env := buildReviewEnv(t, sb.String(), "", func(o *Options) { o.SkipEmbeddedPacks = true })
	sig := env.LookupMethod("Chain", fmt.Sprintf("m%d", n), "instance-method")
	if sig == nil || sig.Sig.Return.Render() != "Integer" {
		t.Fatalf("reverse alias chain resolution failed: %+v", sig)
	}
}

func TestReviewRound5TwoPhasePreindexTypeVarsAndMalformedRBS(t *testing.T) {
	// Lexical type alias declared later must win over an earlier global alias.
	rbs := `type b = String
module A
  class C
    def takes: (b) -> void
    def run: () -> void
  end
end
module A
  type b = Integer
end
`
	env := buildReviewEnv(t, rbs, "class A\n  class C\n    def run\n      takes(1)\n    end\n  end\nend\n", nil)
	if !hasDiag(env.Diagnostics(), "rbs/unknown-name", "b") {
		// Resolving to A::b (Integer) is valid; no unknown names expected at all.
		for _, d := range env.Diagnostics() {
			if d.Code == "rbs/unknown-name" {
				t.Fatalf("unexpected unknown-name for later lexical alias: %+v", d)
			}
		}
	}
	if ds := checkReviewRuby(t, env, "class A\n  class C\n    def run\n      takes(1)\n    end\n  end\nend\n", ""); len(ds) != 0 {
		t.Fatalf("later lexical alias bound to earlier global alias: %+v", ds)
	}

	// Generic parameter T must bind before lexical name resolution (A::T exists).
	genRBS := `module A
  class T
    def takes_str: (String) -> void
  end
  class Box[T]
    def get: () -> T
  end
  class Gen
    def make_box: () -> Box[String]
    def takes_int: (Integer) -> void
    def bad: () -> void
  end
end
`
	genRuby := `module A
  class Gen
    def bad
      b = make_box()
      takes_int(b.get)
    end
  end
end
`
	genv := buildReviewEnv(t, genRBS, "", nil)
	if ds := checkReviewRuby(t, genv, genRuby, ""); len(ds) != 1 || diagCodes(ds)["types/argument-type-mismatch"] != 1 || !strings.Contains(ds[0].Message, "expected Integer, got String") {
		t.Fatalf("generic T bound to lexical class A::T instead of variable: %+v", ds)
	}

	// Recovered malformed RBS member must not contribute a real signature.
	malformed := buildReviewEnv(t, "class Bad\n  def broken: (\n  def other: () -> String\nend\n", "", func(o *Options) { o.SkipEmbeddedPacks = true })
	if sig := malformed.LookupMethod("Bad", "broken", "instance-method"); sig != nil && !sig.Sig.UntypedArgs {
		t.Fatalf("malformed RBS member produced a typed signature: %+v", sig)
	}
	ruby := "class Bad\n  def broken\n    1\n  end\nend\n"
	if ds := checkReviewRuby(t, malformed, ruby, ""); len(ds) != 0 {
		t.Fatalf("malformed RBS member caused false type diagnostic: %+v", ds)
	}
}

func TestReviewRound5SameLayerConflictConservativeAndAbsoluteQualification(t *testing.T) {
	env := buildReviewEnv(t, "", "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("type t = String\nFOO: String\nclass C\n  @x: String\n  def takes: (t) -> void\nend\nclass MixinKind\nend\n")},
			{Path: "sig/b.rbs", Content: []byte("type t = Integer\nFOO: Integer\nclass C\n  @x: Integer\nend\nmodule MixinKind\nend\n")},
		}
	})
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "conflicting type alias t") || !hasDiag(ds, "rbs/conflicting-declaration", "conflicting constant declaration FOO") {
		t.Fatalf("same-layer conflict diagnostics missing: %+v", ds)
	}
	if typ, ok := env.ResolveAlias("t", nil); ok && typ.Kind != rbstypes.Unknown {
		t.Fatalf("conflicting alias retained first definition: %+v", typ)
	}
	if typ, ok := env.ResolveConstantReference("C", "FOO"); ok && typ.Kind != rbstypes.Unknown {
		t.Fatalf("conflicting constant retained first definition: %+v", typ)
	}
	if typ, ok := env.LookupIvar("C", "@x", false); ok && typ.Kind != rbstypes.Unknown {
		t.Fatalf("conflicting ivar retained first definition: %+v", typ)
	}
	// Conflict kind class must be conservative for lookups/generics.
	if env.LookupMethod("MixinKind", "anything", "instance-method") != nil {
		t.Fatalf("conflicted entity exposed methods")
	}

	absRBS := `class Foo[T]
end
module A
  class Foo
  end
  class Loose
    def bad: (::Loose) -> void
  end
  class C
    def takes: (::Foo[String]) -> void
  end
end
class ::GlobalClass
end
class User
  def make: () -> GlobalClass
end
`
	absEnv := buildReviewEnv(t, absRBS, "", nil)
	if !hasDiag(absEnv.Diagnostics(), "rbs/unknown-name", "Loose") && !hasDiag(absEnv.Diagnostics(), "rbs/unknown-name", "::Loose") {
		t.Fatalf("absolute root unknown-name missing: %+v", absEnv.Diagnostics())
	}
	for _, d := range absEnv.Diagnostics() {
		if strings.Contains(d.Message, "wrong number of type arguments for Foo") {
			t.Fatalf("absolute ::Foo[String] resolved relative A::Foo: %+v", d)
		}
		if strings.Contains(d.Message, "unknown type name \"GlobalClass\"") {
			t.Fatalf("class ::GlobalClass declaration was not normalized globally: %+v", d)
		}
	}

	// Ruby absolute superclass/mixin must resolve at root, not enclosing module.
	rbs := `class Base
end
module A
  class Base
  end
  class Mix
  end
  class Child
  end
end
class Mix
  def mixed: (Integer) -> void
end
module A
  class Mix
    def mixed: (String) -> void
  end
end
`
	ruby := "module A\n  class Child < ::Base\n    include(::Mix)\n  end\nend\n"
	rbEnv := buildReviewEnv(t, rbs, ruby, nil)
	if sup, ok := rbEnv.Superclass("A::Child"); !ok || sup != "Base" {
		t.Fatalf("absolute Ruby superclass resolved relative: %q/%v", sup, ok)
	}
	if m := rbEnv.LookupMethod("A::Child", "mixed", "instance-method"); m == nil || m.Owner != "Mix" {
		t.Fatalf("absolute Ruby mixin resolved relative: %+v", m)
	}
}

func TestReviewRound5ParamsTrailingClosureLocalsLabelsOverloadAndConditionalNil(t *testing.T) {
	rbs := `class Params
  def takes_str: (String) -> void
  def mixed: (String name, Integer age) -> void
  def named: (String a, Integer b) -> void
  def kw: (x: Integer) -> void
  def run: () -> void
end
class Trailing
  def takes: (Integer, *Symbol, Float) -> void
  def run: () -> void
end
class Cl
  def each: () { (Integer) -> void } -> void
  def takes_str: (String) -> void
  def run1: () -> void
  def run2: () -> void
end
class Base
  def m: () { (String) -> void } -> void
end
class Child < Base
  def m: () { (Integer) -> void } -> void | ...
  def takes_string: (String) -> void
  def run: () -> void
end
class Cond
  def basic: () -> String
  def km: () -> Integer
end
`
	ruby := `class Params
  def run
    mixed("ok", 1)
    named("ok", 1)
    kw("x": 1)
    kw('x': 1)
    kw("x" => 1)
  end
  def mixed(name, age)
    takes_str(name)
  end
  def named(b, a)
    takes_str(b)
  end
end
class Trailing
  def run
    takes(1, 2.0)
    takes(1, :a, :b, 2.0)
  end
end
class Cl
  def run1
    x = 1
    each { |i| x = "ok" }
    takes_str(x)
  end
  def run2
    x = 1
    f = -> { x = "ok" }
    f.call
    takes_str(x)
  end
end
class Child
  def run
    m { |x| takes_string(x) }
  end
end
class Cond
  def basic
    if cond
      return "x"
    end
  end
  def km
    case value
    when 1
      return 1
    end
  end
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/argument-type-mismatch"] != 0 || codes["types/assignment-type-mismatch"] != 0 {
		t.Fatalf("param/trailing/closure-label/overload false positives: %+v", ds)
	}
	if codes["types/return-type-mismatch"] != 2 {
		t.Fatalf("non-exhaustive conditional/case implicit nil checks = %+v", ds)
	}
	for _, d := range ds {
		if d.Code == "types/return-type-mismatch" && !strings.Contains(d.Message, "got nil") {
			t.Fatalf("unexpected return mismatch (expected nil paths): %+v", d)
		}
	}
}

func TestReviewRound5EmbeddedOriginUnknownNamesAndLimits(t *testing.T) {
	embedded := "# @rbs!\n# class X\n#   include MissingMod\n# end\n"
	env := buildReviewEnv(t, "", embedded, nil)
	if !hasDiag(env.Diagnostics(), "rbs/unknown-name", "MissingMod") {
		t.Fatalf("embedded mixin target unknown-name missing: %+v", env.Diagnostics())
	}
	nested := "# @rbs!\n# module A\n#   class B < MissingSuper\n#   end\n# end\n"
	env2 := buildReviewEnv(t, "", nested, nil)
	if !hasDiag(env2.Diagnostics(), "rbs/unknown-name", "MissingSuper") {
		t.Fatalf("nested embedded superclass unknown-name missing: %+v", env2.Diagnostics())
	}

	// Parser diagnostic cap marks the environment capped and preserves the
	// single limit diagnostic without resolution/checker false errors.
	var sb strings.Builder
	sb.WriteString("class Cap\n")
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&sb, "  def bad%d: (:\n", i)
	}
	sb.WriteString("end\n")
	limEnv := buildReviewEnv(t, sb.String(), "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.MaxDiagnostics = 2
	})
	if !limEnv.LimitExceeded() || !limEnv.Coverage().LimitExceeded {
		t.Fatalf("parser/truncation cap not reflected: exceeded=%v coverage=%+v diags=%+v", limEnv.LimitExceeded(), limEnv.Coverage(), limEnv.Diagnostics())
	}
	if len(limEnv.Diagnostics()) > 2 || !hasDiag(limEnv.Diagnostics(), "rbs/limit-exceeded", "limit") {
		t.Fatalf("capped diagnostics did not preserve limit diagnostic: %+v", limEnv.Diagnostics())
	}
	if ds, err := Check(context.Background(), limEnv, []byte("class Cap\n  def bad0; 1; end\nend\n"), CheckOptions{Path: "app.rb"}); err != nil || len(ds) != 0 {
		t.Fatalf("capped environment emitted checker diagnostics: %+v err=%v", ds, err)
	}
}

func TestReviewRound6CrossLayerPreindexProjectInlineRuby(t *testing.T) {
	rbs := `class Player
  def value: () -> String
end
class Tester
  def takes_int: (Integer) -> void
end
module Game
  class Factory
    def make: () -> Player
  end
end
`
	ruby := `# @rbs!
# module Game
#   class Player
#     def value: () -> Integer
#   end
# end
module Game
  class Player
    def value
      1
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	for _, d := range env.Diagnostics() {
		if d.Code == "rbs/unknown-name" {
			t.Fatalf("cross-layer preindex unknown-name: %+v", d)
		}
	}
	check := `class Tester
  def run
    f = Game::Factory.new
    takes_int(f.make.value)
  end
end
`
	if ds := checkReviewRuby(t, env, check, ""); len(ds) != 0 {
		t.Fatalf("project RBS return bound top-level Player instead of Game::Player: %+v", ds)
	}
}

func TestReviewRound6ParameterReassignmentUpdatesLocals(t *testing.T) {
	rbs := `class ParamReassign
  def take_int: (Integer) -> void
  def reassign: (Numeric x) -> void
  def unknown_rhs: (Numeric x) -> void
  def compound: (Integer x) -> void
  def mismatch: (Numeric x) -> void
end
`
	ruby := `class ParamReassign
  def reassign(x)
    x = 1
    take_int(x)
  end
  def unknown_rhs(x)
    x = dynamic_value
    take_int(x)
  end
  def compound(x)
    x += 1
    take_int(x)
  end
  def mismatch(x)
    x = "bad"
    take_int(x)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/assignment-type-mismatch"] != 1 || codes["types/argument-type-mismatch"] != 0 {
		t.Fatalf("stale parameter assignment localization failed: %+v", ds)
	}
}

func TestReviewRound6WrappedVisibilityDefinitionsCheckedAndDeclared(t *testing.T) {
	rbs := `class WrappedVisibility
  def takes_int: (Integer) -> void
  def hidden: (Integer) -> void
  def helper: (Integer) -> void
end
class SynWrapped
end
`
	ruby := `class WrappedVisibility
  private def hidden(x)
    takes_int("bad")
  end
  module_function def helper(x)
    takes_int("bad")
  end
end
class SynWrapped
  private def hidden(x)
    1
  end
  module_function def helper(x)
    1
  end
  private attr_reader :name
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	if diagCodes(ds)["types/argument-type-mismatch"] != 2 {
		t.Fatalf("wrapped method bodies not checked: %+v", ds)
	}
	if m := env.LookupMethod("SynWrapped", "hidden", "instance-method"); m == nil {
		t.Fatalf("private def fallback not registered")
	}
	if m := env.LookupMethod("SynWrapped", "helper", "instance-method"); m == nil {
		t.Fatalf("module_function def instance lookup missing")
	}
	if m := env.LookupMethod("SynWrapped", "helper", "singleton-method"); m == nil {
		t.Fatalf("module_function def singleton lookup missing")
	}
	if m := env.LookupMethod("SynWrapped", "name", "instance-method"); m == nil {
		t.Fatalf("private attr_reader fallback not registered")
	}
}

func TestReviewRound6DeadCodeAfterUnconditionalReturn(t *testing.T) {
	rbs := `class DeadCode
  def int_value: () -> Integer
  def nested: (bool flag) -> Integer
  def block_taker: () { () -> Integer } -> void
  def use_block: () -> Integer
end
`
	ruby := `class DeadCode
  def int_value
    return 1
    "dead"
  end
  def nested(flag)
    if flag
      return 1
    else
      return 2
    end
    "dead"
  end
  def use_block
    block_taker do
      return 1
      "dead"
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("dead code after unconditional return caused false diagnostics: %+v", ds)
	}
}

func TestReviewRound6InlineOverrideInheritsSuperSignature(t *testing.T) {
	rbs := `class OverrideBase
  def foo: (Integer) -> String
end
class OverrideChild < OverrideBase
end
class OverrideCaller
  def run: () -> void
end
`
	ruby := `class OverrideBase
  def foo(x)
    "ok"
  end
end
class OverrideChild < OverrideBase
  # @rbs override
  def foo(x)
    x
  end
end
class OverrideCaller
  def run
    OverrideChild.new.foo("bad")
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	sig := env.LookupMethod("OverrideChild", "foo", "instance-method")
	if sig == nil || sig.Sig.UntypedArgs || len(sig.Sig.Params) != 1 || sig.Sig.Return.Name != "String" {
		t.Fatalf("override signature did not inherit superclass: %+v", sig)
	}
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/argument-type-mismatch"] != 1 || codes["types/return-type-mismatch"] != 1 {
		t.Fatalf("override method diagnostics wrong: %+v", ds)
	}
}

func TestReviewRound6TopLevelAndClassBodyControlFlow(t *testing.T) {
	rbs := `class FlowTester
  def takes_string: (String) -> void
end
`
	ruby := `x = "ok"
if true
  x = "ok"
else
  x = 1
end
FlowTester.new.takes_string(x)
class FlowHolder
  x = "ok"
  if true
    x = "ok"
  else
    x = 1
  end
  FlowTester.new.takes_string(x)
  while false
    x = 1
  end
  FlowTester.new.takes_string(x)
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("top-level/class-body branch merge false diagnostics: %+v", ds)
	}
}

func TestReviewRound6SelfBindingsAndMethodTypeParamBounds(t *testing.T) {
	rbs := `class SelfModel
  def foo: () [self: MissingSelf] -> void
  def bar: [T < VisibleMissing] (T) -> T
  def baz: () { () [self: MissingBlockSelf] -> void } -> void
  def qux: () -> ^(Integer) [self: MissingProcSelf] -> String
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := env.Diagnostics()
	for _, name := range []string{"MissingSelf", "VisibleMissing", "MissingBlockSelf", "MissingProcSelf"} {
		if !hasDiag(ds, "rbs/unknown-name", name) {
			t.Fatalf("missing unknown-name for %s: %+v", name, ds)
		}
	}
	foo := env.LookupMethod("SelfModel", "foo", "instance-method")
	if foo == nil || foo.Sig.SelfBinding == nil || foo.Sig.SelfBinding.Name != "MissingSelf" {
		t.Fatalf("method self binding not retained: %+v", foo)
	}
	bar := env.LookupMethod("SelfModel", "bar", "instance-method")
	if bar == nil || len(bar.Sig.TypeParams) != 1 || bar.Sig.TypeParams[0].Upper == nil || bar.Sig.TypeParams[0].Upper.Name != "VisibleMissing" {
		t.Fatalf("method type bounds not retained: %+v", bar)
	}
	baz := env.LookupMethod("SelfModel", "baz", "instance-method")
	if baz == nil || baz.Sig.Block == nil || baz.Sig.Block.SelfBinding == nil || baz.Sig.Block.SelfBinding.Name != "MissingBlockSelf" {
		t.Fatalf("block self binding not retained: %+v", baz)
	}
	qux := env.LookupMethod("SelfModel", "qux", "instance-method")
	if qux == nil || qux.Sig.Return.Kind != rbstypes.Proc || qux.Sig.Return.Proc == nil || qux.Sig.Return.Proc.SelfBinding == nil || qux.Sig.Return.Proc.SelfBinding.Name != "MissingProcSelf" {
		t.Fatalf("proc self binding not retained: %+v", qux)
	}
}

func TestReviewRound6DeclarationCapCountsMembersCancellationAndAliasCoverage(t *testing.T) {
	env := buildReviewEnv(t, `class MemberCap
  def a: () -> void
  def b: () -> void
  def c: () -> void
  def d: () -> void
end
`, "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.MaxDeclarations = 3
	})
	if !env.LimitExceeded() || !hasDiag(env.Diagnostics(), "rbs/limit-exceeded", "limit") {
		t.Fatalf("member declaration cap not enforced: %+v", env.Diagnostics())
	}
	if len(env.classes["MemberCap"].Methods) > 2 {
		t.Fatalf("member cap allowed too many methods: %d", len(env.classes["MemberCap"].Methods))
	}

	conflict := buildReviewEnv(t, "", "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("type t = String\n")},
			{Path: "sig/b.rbs", Content: []byte("type t = Integer\n")},
		}
	})
	cov := conflict.Coverage()
	if cov.TypeAliases != 1 || cov.ByKind["typeAlias"] != 1 {
		t.Fatalf("alias conflict coverage double-counted: %+v", cov)
	}

	many := strings.Builder{}
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&many, "class C%d\nend\n", i)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Build(ctx, Options{ProfileID: "dragonruby-7.25", SkipEmbeddedPacks: true, RBSFiles: []File{{Path: "sig/many.rbs", Content: []byte(many.String())}}})
	if err == nil {
		t.Fatalf("canceled environment build succeeded")
	}
}

func TestReviewRound7ElsifElseFlowAndDeflection(t *testing.T) {
	rbs := `class ElsifFlow
  def takes_string: (String) -> void
  def run: (bool flag, bool other) -> void
  def all_return: (bool flag, bool other) -> Integer
end
`
	ruby := `class ElsifFlow
  def run(flag, other)
    x = if flag
      "a"
    elsif other
      "b"
    else
      "c"
    end
    takes_string(x)
  end
  def all_return(flag, other)
    if flag
      return 1
    elsif other
      return 2
    else
      return 3
    end
    "dead"
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("elsif/else flow false diagnostics: %+v", ds)
	}
}

func TestReviewRound7ConditionalReturnReachabilityAndNoDuplicateCheck(t *testing.T) {
	rbs := `class CondReturnFlow
  def takes_int: (Integer) -> void
  def run: (bool flag) -> void
  def value: (bool flag) -> Integer
  def bad: (bool flag) -> Integer
end
`
	ruby := `class CondReturnFlow
  def run(flag)
    return 1 if flag
    takes_int("bad")
  end
  def value(flag)
    return 1 if flag
  end
  def bad(flag)
    return "bad" if flag
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/argument-type-mismatch"] != 1 || codes["types/return-type-mismatch"] != 1 || len(ds) != 2 {
		t.Fatalf("conditional return behavior wrong: %+v", ds)
	}
}

func TestReviewRound7GenericParamsDeepImmutable(t *testing.T) {
	env := buildReviewEnv(t, `class GenBox[T < Integer]
end
`, "", nil)
	params, ok := env.GenericParams("GenBox")
	if !ok || len(params) != 1 || params[0].Upper == nil || params[0].Upper.Name != "Integer" {
		t.Fatalf("generic bounds missing: %+v ok=%v", params, ok)
	}
	params[0].Upper.Name = "Mutated"
	params[0].Variance = "out"
	again, ok := env.GenericParams("GenBox")
	if !ok || again[0].Upper == nil || again[0].Upper.Name != "Integer" || again[0].Variance != "" {
		t.Fatalf("GenericParams leaked mutable metadata: %+v", again)
	}
}

func TestReviewRound7AliasCyclesThroughSelfBindingsAndTypeParamBounds(t *testing.T) {
	rbs := `type self_cycle = ^() [self: self_cycle] -> void
type block_cycle = ^() { () [self: block_cycle] -> void } -> void
`
	env := buildReviewEnv(t, rbs, "", func(o *Options) { o.SkipEmbeddedPacks = true })
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "recursive type alias self_cycle") ||
		!hasDiag(ds, "rbs/conflicting-declaration", "recursive type alias block_cycle") {
		t.Fatalf("self-binding alias cycles not detected: %+v", ds)
	}

	// Direct graph check for proc type-parameter bounds/defaults edges.
	target := rbstypes.Named("t")
	procType := rbstypes.Type{
		Kind: rbstypes.Proc,
		Proc: &rbstypes.Method{
			TypeParams: []rbstypes.TypeParamInfo{{Name: "U", Upper: &target, Default: &target}},
			Return:     rbstypes.UnknownType(),
		},
	}
	b := &builder{
		ctx: context.Background(),
		env: &Environment{typeAliases: map[string]rbstypes.Type{"t": rbstypes.UnknownType()}},
	}
	edges := map[string]bool{}
	b.aliasTypeEdges(procType, aliasMeta{typeAliasNS: "t"}, edges)
	if !edges["t"] {
		t.Fatalf("proc type-param bounds edge missing: %+v", edges)
	}
}

func TestReviewRound7AliasGenericParamConflictsAndCrossLayerCoverage(t *testing.T) {
	env := buildReviewEnv(t, "", "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("type box[T] = T\ntype bounded[T] = T\n")},
			{Path: "sig/b.rbs", Content: []byte("type box[out T] = T\ntype bounded[T < Integer] = T\n")},
		}
	})
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "conflicting type alias box") ||
		!hasDiag(ds, "rbs/conflicting-declaration", "conflicting type alias bounded") {
		t.Fatalf("alias type-parameter conflicts misclassified: %+v", ds)
	}
	for _, name := range []string{"box", "bounded"} {
		if got, ok := env.ResolveAlias(name, nil); ok && got.Kind != rbstypes.Unknown {
			t.Fatalf("conflicting alias %s retained definition: %+v", name, got)
		}
	}
	cov := env.Coverage()
	if cov.TypeAliases != cov.ByKind["typeAlias"] {
		t.Fatalf("alias conflict coverage mismatch: %+v", cov)
	}

	cross := buildReviewEnv(t, `type t = String
FOO: Integer
class CrossCoverage
  def m: () -> Integer
end
`, `# @rbs!
# type t = Integer
# class CrossCoverage
#   def m: () -> String
# end
FOO = "x" #: String
`, nil)
	tdef, ok := cross.ResolveAlias("t", nil)
	if !ok || tdef.Kind != rbstypes.Class || tdef.Name != "Integer" {
		t.Fatalf("cross-layer alias override missing: %+v ok=%v", tdef, ok)
	}
	if m := cross.LookupMethod("CrossCoverage", "m", "instance-method"); m == nil || m.Sig.Return.Name != "String" {
		t.Fatalf("cross-layer method override missing: %+v", m)
	}
	if c, ok := cross.LookupConstant("", "FOO"); !ok || c.Name != "String" {
		t.Fatalf("cross-layer constant override missing: %+v ok=%v", c, ok)
	}
	cc := cross.Coverage()
	if cc.TypeAliases != cc.ByKind["typeAlias"] || cc.Constants != cc.ByKind["constant"] || cc.Classes != cc.ByKind["class"] || cc.Methods != cc.ByKind["method"] {
		t.Fatalf("cross-layer coverage ByKind overcount: %+v", cc)
	}
}

func TestReviewRound8AliasParamBodyBindingAndClassAliasCollision(t *testing.T) {
	env := buildReviewEnv(t, "", "", func(o *Options) {
		o.SkipEmbeddedPacks = true
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("type pair[T, U] = T\n")},
			{Path: "sig/b.rbs", Content: []byte("type pair[T, U] = U\n")},
		}
	})
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "conflicting type alias pair") {
		t.Fatalf("parameter-bound alias body conflict missed: %+v", ds)
	}
	if got, ok := env.ResolveAlias("pair", nil); ok && got.Kind != rbstypes.Unknown {
		t.Fatalf("conflicting parameter-bound alias retained definition: %+v", got)
	}

	collide := buildReviewEnv(t, `class Collide
end
class Collide = Other
class Other
end
`, "", func(o *Options) { o.SkipEmbeddedPacks = true })
	cds := collide.Diagnostics()
	if !hasDiag(cds, "rbs/conflicting-declaration", "Collide") {
		t.Fatalf("same-layer class/class-alias collision not diagnosed: %+v", cds)
	}
	if collide.HasClass("Collide") || collide.Declared("Collide") {
		t.Fatalf("colliding class retained as declared: %v", collide.ClassNames())
	}
	if _, ok := collide.ResolveClassReference("", "Collide"); ok {
		t.Fatalf("colliding class/alias resolved conservatively")
	}
	if got, ok := collide.ResolveAlias("Collide", nil); ok && got.Kind != rbstypes.Unknown {
		t.Fatalf("colliding alias retained definition: %+v", got)
	}
}

func TestReviewRound8RescueElseDiscardsMainBodyResult(t *testing.T) {
	rbs := `class RescueElseFlow
  def g: () -> Integer
  def h: () -> Integer
  def block_taker: () { () -> Integer } -> void
  def use_block: () -> void
end
`
	ruby := `class RescueElseFlow
  def g
    "ignored"
  rescue
    1
  else
    2
  end
  def h
    begin
      "ignored"
    rescue
      1
    else
      2
    end
  end
  def use_block
    block_taker do
      "ignored"
    rescue
      1
    else
      2
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("rescue/else main body result falsely checked: %+v", ds)
	}
}

func TestReviewRound8RescueTargetBindingAndExceptionTraversal(t *testing.T) {
	rbs := `class RescueTargetFlow
  def takes_string: (String) -> void
  def takes_int: (Integer) -> void
  def run: () -> void
  def run_method: () -> void
  def rescue_expr: () -> void
end
`
	ruby := `class RescueTargetFlow
  def run
    e = 1
    begin
      1
    rescue => e
      takes_string(e)
    end
  end
  def run_method
    e = 1
    1
  rescue => e
    takes_string(e)
  end
  def rescue_expr
    begin
      1
    rescue takes_int("bad")
      2
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	if len(ds) != 1 || ds[0].Code != "types/argument-type-mismatch" || !strings.Contains(ds[0].Message, "expected Integer, got String") {
		t.Fatalf("rescue target/exception traversal wrong: %+v", ds)
	}
}

func TestReviewRound8ForLoopVariableUnknownInsideAndAfter(t *testing.T) {
	rbs := `class ForLoopFlow
  def takes_string: (String) -> void
  def run: () -> void
end
`
	ruby := `class ForLoopFlow
  def run
    x = 1
    for x in ["a"]
      takes_string(x)
    end
    takes_string(x)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("for loop target kept stale pre-loop type: %+v", ds)
	}
}

func TestReviewRound8ModuleSelfConflictAfterOmittedConstraint(t *testing.T) {
	rbs := `class BaseA
end
class BaseB
end
module ModSelf
end
module ModSelf : BaseA
end
module ModSelf : BaseB
end
`
	env := buildReviewEnv(t, rbs, "", nil)
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "conflicting module self type for ModSelf") {
		t.Fatalf("module-self conflict after omitted constraint missed: %+v", ds)
	}
	if env.Declared("ModSelf") {
		t.Fatalf("conflicted module retained declared status")
	}
}

func TestReviewRound9MultipleForTargetsUnknown(t *testing.T) {
	rbs := `class MultiForTargets
  def takes_string: (String) -> void
  def run: () -> void
end
`
	ruby := `class MultiForTargets
  def run
    a = 1
    b = 1
    for a, b in [["x", "y"]]
      takes_string(a)
      takes_string(b)
    end
    takes_string(a)
    takes_string(b)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("multiple for targets retained stale types: %+v", ds)
	}
}

func TestReviewRound9ModifierAndShortCircuitLocalFlow(t *testing.T) {
	rbs := `class ModifierLocals
  def takes_string: (String) -> void
  def takes_int: (Integer) -> void
  def run: (bool flag) -> void
  def maybe: (bool flag) -> void
  def known: () -> void
end
`
	ruby := `class ModifierLocals
  def run(flag)
    x = "ok"
    x = 1 if false
    takes_string(x)
    x = 1 unless true
    takes_string(x)
    x = 1 while false
    takes_string(x)
    x = 1 until true
    takes_string(x)
    false && (x = 1)
    takes_string(x)
    true || (x = 1)
    takes_string(x)
    nil && (x = 1)
    takes_string(x)
    "truthy" || (x = 1)
    takes_string(x)
    false || (x = 1)
    takes_int(x)
  end
  def maybe(flag)
    x = "ok"
    x = 1 if flag
    takes_string(x)
  end
  def known
    x = "ok"
    x = 1 if true
    takes_int(x)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("modifier/short-circuit local flow false diagnostics: %+v", ds)
	}
}

func TestReviewRound9DestructuredBlockParamsShadowAndStayUnknown(t *testing.T) {
	rbs := `class DestructuredParams
  def takes_string: (String) -> void
  def takes_block: () { (Array[Integer]) -> void } -> void
  def run: () -> void
end
`
	ruby := `class DestructuredParams
  def run
    k = 1
    v = 1
    takes_block do |(k, v)|
      takes_string(k)
      takes_string(v)
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("destructured block params left stale outer types: %+v", ds)
	}
}

func TestReviewRound9RescueClausesUsePreBodyLocals(t *testing.T) {
	rbs := `class RescueBodyLocals
  def takes_string: (String) -> void
  def run: () -> void
  def use_block: () -> void
  def block_taker: () { () -> void } -> void
end
`
	ruby := `class RescueBodyLocals
  def run
    x = "old"
    upstream
    x = 1
  rescue
    takes_string(x)
  end
  def use_block
    x = "old"
    block_taker do
      upstream
      x = 1
    rescue
      takes_string(x)
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("rescue clauses inherited post-body locals: %+v", ds)
	}
}

func TestReviewRound9ConflictingClassAliasesInvalidatedAndUnresolvedNoSuffix(t *testing.T) {
	env := buildReviewEnv(t, "", "", func(o *Options) {
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("class AliasConflict = String\n")},
			{Path: "sig/b.rbs", Content: []byte("class AliasConflict = Integer\n")},
			{Path: "sig/c.rbs", Content: []byte("class AliasUser\n  def takes: (AliasConflict) -> void\n  def run: () -> void\nend\n")},
		}
	})
	ds := env.Diagnostics()
	if !hasDiag(ds, "rbs/conflicting-declaration", "AliasConflict") {
		t.Fatalf("conflicting class aliases not diagnosed: %+v", ds)
	}
	if got, ok := env.ResolveAlias("AliasConflict", nil); ok && got.Kind != rbstypes.Unknown {
		t.Fatalf("conflicting class alias retained definition: %+v", got)
	}
	if _, ok := env.ResolveClassReference("", "AliasConflict"); ok {
		t.Fatalf("conflicting class alias resolved as class")
	}
	ruby := `class AliasUser
  def run
    takes(1)
  end
end
`
	if tds := checkReviewRuby(t, env, ruby, ""); len(tds) != 0 {
		t.Fatalf("conflicting class alias caused false mismatch: %+v", tds)
	}
	// The same collision is order-independent: a dependent declaration between
	// the two conflicting aliases must not retain the first target.
	reordered := buildReviewEnv(t, "", "", func(o *Options) {
		o.RBSFiles = []File{
			{Path: "sig/a.rbs", Content: []byte("class AliasConflict = String\n")},
			{Path: "sig/b.rbs", Content: []byte("class AliasUser\n  def takes: (AliasConflict) -> void\n  def run: () -> void\nend\n")},
			{Path: "sig/c.rbs", Content: []byte("class AliasConflict = Integer\n")},
		}
	})
	if rds := checkReviewRuby(t, reordered, ruby, ""); len(rds) != 0 {
		t.Fatalf("order-dependent conflicting class alias mismatch: %+v", rds)
	}

	unresolved := buildReviewEnv(t, `module A
  type foo = Integer
end
class B
  def takes: (foo) -> void
end
`, "", nil)
	uds := unresolved.Diagnostics()
	if !hasDiag(uds, "rbs/unknown-name", "foo") {
		t.Fatalf("unresolved alias unknown-name missing: %+v", uds)
	}
	if got, ok := unresolved.ResolveAlias("foo", nil); ok && got.Kind != rbstypes.Unknown {
		t.Fatalf("unresolved alias expanded by suffix match: %+v", got)
	}
	if got, ok := unresolved.ResolveAlias("A::foo", nil); !ok || got.Name != "Integer" {
		t.Fatalf("explicit qualified alias failed: %+v ok=%v", got, ok)
	}
	check := `class B
  def run
    takes("str")
  end
end
`
	if tds := checkReviewRuby(t, unresolved, check, ""); len(tds) != 0 {
		t.Fatalf("unresolved alias suffix expansion caused false mismatch: %+v", tds)
	}
}

func TestReviewRound9MethodBlockElseUnreachableAfterDeflection(t *testing.T) {
	rbs := `class ElseAfterReturn
  def g: () -> Integer
  def block_taker: () { () -> Integer } -> void
  def use_block: () -> Integer
end
`
	ruby := `class ElseAfterReturn
  def g
    return 1
  rescue
    return 2
  else
    "bad"
  end
  def use_block
    block_taker do
      return 1
    rescue
      return 2
    else
      "bad"
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("unreachable method/block else result checked after return: %+v", ds)
	}
}

func TestReviewRound9DefaultParameterExpressionsTraversed(t *testing.T) {
	rbs := `class DefaultParams
  def takes_int: (Integer) -> void
  def run: () -> void
  def use_lambda: () -> void
end
`
	ruby := `class DefaultParams
  def run(x = takes_int("bad"))
    x
  end
  def use_lambda
    f = ->(x = takes_int("bad2")) { x }
    f.call
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	if diagCodes(ds)["types/argument-type-mismatch"] != 2 {
		t.Fatalf("default parameter expressions not traversed: %+v", ds)
	}
}

func TestReviewRound9CaseWhenConditionAssignmentsCarryForward(t *testing.T) {
	rbs := `class CaseWhenFlow
  def takes_int: (Integer) -> void
  def run: () -> void
end
`
	ruby := `class CaseWhenFlow
  def run
    y = "ok"
    x = 1
    case x
    when (y = 1)
      1
    when 2
      takes_int(y)
    else
      takes_int(y)
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("case when condition assignments not carried: %+v", ds)
	}
}

func TestReviewRound9EnvironmentConcurrentReaders(t *testing.T) {
	env := buildReviewEnv(t, `type alias_a = String
class GenericEnv[T < Integer]
  def apply: (T) -> T
end
FOO: Integer
class BadRef
  def x: (MissingConcurrentName) -> void
end
`, `class GenericEnv
  def hello
    "hi"
  end
end
`, nil)
	if len(env.Diagnostics()) == 0 {
		t.Fatalf("expected an environment diagnostic for concurrent check")
	}
	if env.Coverage().ProfileID == "" {
		t.Fatalf("missing coverage")
	}
	const workers = 8
	const iterations = 40
	var wg sync.WaitGroup
	errCh := make(chan string, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				alias, ok := env.ResolveAlias("alias_a", nil)
				if !ok || alias.Kind != rbstypes.Class || alias.Name != "String" {
					errCh <- fmt.Sprintf("alias = %+v ok=%v", alias, ok)
					return
				}
				alias.Name = "Mutated"
				again, _ := env.ResolveAlias("alias_a", nil)
				if again.Name != "String" {
					errCh <- fmt.Sprintf("alias leaked mutation: %+v", again)
					return
				}
				sig := env.LookupMethod("GenericEnv", "apply", "instance-method")
				if sig == nil || sig.Sig.Return.Kind != rbstypes.Variable || sig.Sig.Return.Name != "T" {
					errCh <- fmt.Sprintf("method = %+v", sig)
					return
				}
				sig.Sig.Return.Name = "Mutated"
				sig.Sig.Params[0].Type.Name = "Mutated"
				sig2 := env.LookupMethod("GenericEnv", "apply", "instance-method")
				if sig2 == nil || sig2.Sig.Return.Name != "T" || sig2.Sig.Params[0].Type.Name != "T" {
					errCh <- fmt.Sprintf("method leaked mutation: %+v", sig2)
					return
				}
				params, ok := env.GenericParams("GenericEnv")
				if !ok || len(params) != 1 || params[0].Upper == nil || params[0].Upper.Name != "Integer" {
					errCh <- fmt.Sprintf("params = %+v ok=%v", params, ok)
					return
				}
				params[0].Upper.Name = "Mutated"
				params[0].Variance = "out"
				params2, _ := env.GenericParams("GenericEnv")
				if params2[0].Upper == nil || params2[0].Upper.Name != "Integer" || params2[0].Variance != "" {
					errCh <- fmt.Sprintf("params leaked mutation: %+v", params2)
					return
				}
				con, ok := env.LookupConstant("", "FOO")
				if !ok || con.Name != "Integer" {
					errCh <- fmt.Sprintf("constant = %+v ok=%v", con, ok)
					return
				}
				con.Name = "Mutated"
				if con2, _ := env.LookupConstant("", "FOO"); con2.Name != "Integer" {
					errCh <- fmt.Sprintf("constant leaked mutation: %+v", con2)
					return
				}
				cov := env.Coverage()
				if cov.Methods != cov.ByKind["method"] || cov.ProfileID == "" {
					errCh <- fmt.Sprintf("coverage mismatch: %+v", cov)
					return
				}
				cov.ByKind["method"] = 999999
				if cov.ByLayer == nil {
					cov.ByLayer = map[string]SourceCount{}
				}
				cov.ByLayer["project"] = SourceCount{Files: 99}
				cov2 := env.Coverage()
				if cov2.ByKind["method"] == 999999 || cov2.ByLayer["project"].Files == 99 {
					errCh <- fmt.Sprintf("coverage leaked mutation: %+v", cov2)
					return
				}
				diags := env.Diagnostics()
				if len(diags) == 0 {
					errCh <- "diagnostics unexpectedly empty"
					return
				}
				wantMsg := diags[0].Message
				diags[0].Message = "Mutated"
				diags[0].Path = "mutated.rbs"
				diags2 := env.Diagnostics()
				if diags2[0].Message != wantMsg || diags2[0].Path == "mutated.rbs" {
					errCh <- fmt.Sprintf("diagnostics leaked mutation: %+v", diags2[0])
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}
}

func TestReviewRound10RestParamsUnknownAndTrailingAlignment(t *testing.T) {
	rbs := `class RestParams
  def takes_array: (Array[Integer]) -> void
  def takes_int: (Integer) -> void
  def takes_string: (String) -> void
  def yielder: () { (Integer) -> void } -> void
  def trailing: (String, *Integer, Symbol) -> void
  def run: () -> void
  def use_trailing: () -> void
end
`
	ruby := `class RestParams
  def run
    yielder do |*xs|
      takes_array(xs)
    end
  end
  def use_trailing
    a = "ok"
    rest = []
    b = :sym
    takes_string(a)
    takes_array(rest)
    takes_int(b)
  end
  def trailing(a, *rest, b)
    takes_string(a)
    takes_array(rest)
    takes_int(b)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	// use_trailing intentionally passes Symbol to Integer, and the typed
	// method body trailing(a, *rest, b) does too; rest/block splats must not
	// contribute false Array-vs-scalar mismatches.
	if codes["types/argument-type-mismatch"] != 2 {
		t.Fatalf("rest/trailing diagnostics wrong: %+v", ds)
	}
	for _, d := range ds {
		if strings.Contains(d.Message, "takes_array") {
			t.Fatalf("rest parameter was treated as scalar: %+v", d)
		}
	}
}

func TestReviewRound10ModifierResultAndDeflection(t *testing.T) {
	rbs := `class ModifierResult
  def return_true: () -> String
  def skipped_if: () -> nil
  def skipped_unless: () -> nil
  def skipped_while: () -> nil
  def skipped_until: () -> nil
  def conditional_value: (bool flag) -> void
  def takes_string: (String) -> void
end
`
	ruby := `class ModifierResult
  def return_true
    return "ok" if true
    1
  end
  def skipped_if
    1 if false
  end
  def skipped_unless
    1 unless true
  end
  def skipped_while
    1 while false
  end
  def skipped_until
    1 until true
  end
  def conditional_value(flag)
    return 1 if flag
    x = "ok"
    takes_string(x)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("modifier result/deflection diagnostics: %+v", ds)
	}
}

func TestReviewRound10ClassAliasConflictOrderIndependentState(t *testing.T) {
	build := func(files []File) *Environment {
		return buildReviewEnv(t, "", "", func(o *Options) { o.RBSFiles = files })
	}
	env1 := build([]File{
		{Path: "sig/a.rbs", Content: []byte("class Foo\nend\n")},
		{Path: "sig/b.rbs", Content: []byte("class Foo = String\n")},
	})
	env2 := build([]File{
		{Path: "sig/a.rbs", Content: []byte("class Foo = String\n")},
		{Path: "sig/b.rbs", Content: []byte("class Foo\nend\n")},
	})
	for _, env := range []*Environment{env1, env2} {
		cov := env.Coverage()
		if cov.TypeAliases != 1 || cov.ByKind["typeAlias"] != 1 {
			t.Fatalf("class/alias conflict state not retained consistently: %+v", cov)
		}
		if !env.HasType("Foo") {
			t.Fatalf("conflicted class/alias type missing")
		}
		if got, ok := env.ResolveAlias("Foo", nil); !ok || got.Kind != rbstypes.Unknown {
			t.Fatalf("conflicted alias not unknown: %+v ok=%v", got, ok)
		}
		if _, ok := env.ResolveClassReference("", "Foo"); ok {
			t.Fatalf("conflicted class resolved")
		}
	}
	c1, c2 := env1.Coverage(), env2.Coverage()
	if c1.TypeAliases != c2.TypeAliases || c1.ByKind["typeAlias"] != c2.ByKind["typeAlias"] || c1.Classes != c2.Classes ||
		c1.Methods != c2.Methods || c1.Constants != c2.Constants || c1.Diagnostics != c2.Diagnostics {
		t.Fatalf("class/alias order-dependent coverage: %+v vs %+v", c1, c2)
	}
	// Fingerprint remains deterministic for the same file mapping even if file
	// input order changes (source hashes legitimately differ when content is
	// moved between different file paths).
	env1Reordered := build([]File{
		{Path: "sig/b.rbs", Content: []byte("class Foo = String\n")},
		{Path: "sig/a.rbs", Content: []byte("class Foo\nend\n")},
	})
	if env1Reordered.Coverage().Fingerprint != c1.Fingerprint {
		t.Fatalf("fingerprint changed with file input order")
	}
	d1, d2 := env1.Diagnostics(), env2.Diagnostics()
	if len(d1) != 1 || len(d2) != 1 || d1[0].Code != "rbs/conflicting-declaration" || d2[0].Code != d1[0].Code || d1[0].Path != d2[0].Path {
		t.Fatalf("class/alias conflict diagnostics order-dependent: %+v vs %+v", d1, d2)
	}
}

func TestReviewRound10BlockParamsDeclaredAndEnsurePreBodyLocals(t *testing.T) {
	rbs := `class BlockDeclaredEnsure
  def takes_string: (String) -> void
  def takes_block: () { (Integer) -> void } -> void
  def block_bad: () -> void
  def method_ensure: () -> void
  def begin_ensure: () -> void
end
`
	ruby := `class BlockDeclaredEnsure
  def block_bad
    takes_block do |x|
      x = "bad"
    end
  end
  def method_ensure
    x = "ok"
    risky
    x = 1
  ensure
    takes_string(x)
  end
  def begin_ensure
    x = "ok"
    begin
      risky
      x = 1
    ensure
      takes_string(x)
    end
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	codes := diagCodes(ds)
	if codes["types/assignment-type-mismatch"] != 1 || codes["types/argument-type-mismatch"] != 0 {
		t.Fatalf("block declared/ensure pre-body locals wrong: %+v", ds)
	}
}

func TestReviewRound10CompatibilityUnionNilAndNilBoolLiteral(t *testing.T) {
	if ok, known := rbstypes.Compatible(rbstypes.UnionType(rbstypes.Named("String"), rbstypes.Named("Integer")), rbstypes.BaseType("nil"), nil); !known || ok {
		t.Fatalf("nil compatible with String | Integer = ok=%v known=%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.BaseType("nil"), rbstypes.LiteralType("boolean", "true"), nil); !known || ok {
		t.Fatalf("true compatible with nil = ok=%v known=%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.OptionalType(rbstypes.BaseType("bool")), rbstypes.BaseType("bool"), nil); !known || !ok {
		t.Fatalf("bool compatible with bool? = ok=%v known=%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.UnionType(rbstypes.Named("String"), rbstypes.BaseType("bool")), rbstypes.BaseType("bool"), nil); !known || !ok {
		t.Fatalf("bool compatible with String | bool = ok=%v known=%v", ok, known)
	}

	rbs := `class CompatEdges
  def takes_union: (String | Integer) -> void
  def takes_nil: (nil) -> void
  def run: () -> void
end
`
	ruby := `class CompatEdges
  def run
    takes_union(nil)
    takes_nil(true)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	if diagCodes(ds)["types/argument-type-mismatch"] != 2 {
		t.Fatalf("union-nil / nil-bool compatibility diagnostics missing: %+v", ds)
	}
}

func TestReviewFixOptionalNilClassCompatibility(t *testing.T) {
	if ok, known := rbstypes.Compatible(rbstypes.OptionalType(rbstypes.Named("String")), rbstypes.Named("NilClass"), nil); !known || !ok {
		t.Fatalf("String? vs NilClass = ok=%v known=%v", ok, known)
	}
	rbs := `class OptNilClass
  def maybe: () -> NilClass
  def takes: (String?) -> void
  def run: () -> void
end
`
	ruby := `class OptNilClass
  def run
    takes(maybe())
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	if ds := checkReviewRuby(t, env, ruby, ""); len(ds) != 0 {
		t.Fatalf("optional/NilClass false diagnostics: %+v", ds)
	}
}

func TestReviewFixUnresolvedGenericSuffixAndShadowedMethodTypeParam(t *testing.T) {
	suffixRBS := `module A
  class Box[in T]
  end
end
class User
  def takes: (Box[String]) -> void
  def make: () -> Box[Integer]
  def run: () -> void
end
`
	suffixRuby := `class User
  def run
    takes(make())
  end
end
`
	suffixEnv := buildReviewEnv(t, suffixRBS, suffixRuby, nil)
	if !hasDiag(suffixEnv.Diagnostics(), "rbs/unknown-name", "Box") {
		t.Fatalf("unresolved Box unknown-name missing: %+v", suffixEnv.Diagnostics())
	}
	if ds := checkReviewRuby(t, suffixEnv, suffixRuby, ""); len(ds) != 0 {
		t.Fatalf("unresolved generic suffix caused false diagnostics: %+v", ds)
	}

	shadowRBS := `class Box[T]
  def use: (Integer) -> void
end
class User
  def make: () -> Box[Integer]
  def run: () -> void
end
`
	shadowRuby := `class User
  def run
    make().use("str")
  end
end
`
	shadowEnv := buildReviewEnv(t, shadowRBS, shadowRuby, nil)
	shadowDS := checkReviewRuby(t, shadowEnv, shadowRuby, "")
	if len(shadowDS) != 1 || shadowDS[0].Code != "types/argument-type-mismatch" || !strings.Contains(shadowDS[0].Message, "expected Integer, got String") {
		t.Fatalf("class generic substitution broken: %+v", shadowDS)
	}
	methodRBS := `class Box[T]
  def map: [T] (T) -> T
end
class User
  def make: () -> Box[Integer]
  def run: () -> void
end
`
	methodRuby := `class User
  def run
    make().map("str")
  end
end
`
	methodEnv := buildReviewEnv(t, methodRBS, methodRuby, nil)
	if ds := checkReviewRuby(t, methodEnv, methodRuby, ""); len(ds) != 0 {
		t.Fatalf("shadowed method type param substituted with class arg: %+v", ds)
	}
}

func TestReviewFixSetterAssignmentChecksRHSAndReceiver(t *testing.T) {
	rbs := `class SetterBox
  attr_writer x: Integer
  def takes_int: (Integer) -> void
  def run: () -> void
end
`
	ruby := `class SetterBox
  def run
    self.x = "bad"
    self.x = 1
    b = SetterBox.new
    b.x = "bad2"
    y = (self.x = "bad3")
    takes_int(y)
  end
end
`
	env := buildReviewEnv(t, rbs, ruby, nil)
	ds := checkReviewRuby(t, env, ruby, "")
	if len(ds) != 3 {
		t.Fatalf("setter assignment diagnostics = %+v", ds)
	}
	for _, d := range ds {
		if d.Code != "types/argument-type-mismatch" || !strings.Contains(d.Message, "x=") || !strings.Contains(d.Message, "expected Integer, got String") {
			t.Fatalf("unexpected setter diagnostic: %+v", d)
		}
	}
}

func TestReviewFixGenericDefaultsAndIndexedMethodChecks(t *testing.T) {
	genericRBS := `class PairBox[T, U = Integer]
  def make: () -> PairBox[String]
  def take: (PairBox[String]) -> void
  def run: () -> void
end
type PairAlias[T, U = String] = Array[T]
class AliasUser
  def get: () -> PairAlias[Integer]
end
class DefaultBox[T, U = Integer]
  def get_u: () -> U
  def takes_string: (String) -> void
  def run: () -> void
end
class DefaultUser
  def make: () -> DefaultBox[String]
  def run: () -> void
end
`
	genericRuby := `class DefaultUser
  def run
    make().takes_string(make().get_u)
  end
end
`
	genEnv := buildReviewEnv(t, genericRBS, genericRuby, nil)
	for _, d := range genEnv.Diagnostics() {
		if d.Code == "rbs/conflicting-declaration" && (strings.Contains(d.Message, "PairBox") || strings.Contains(d.Message, "PairAlias")) {
			t.Fatalf("defaulted generic arity rejected: %+v", d)
		}
	}
	gds := checkReviewRuby(t, genEnv, genericRuby, "")
	if len(gds) != 1 || gds[0].Code != "types/argument-type-mismatch" || !strings.Contains(gds[0].Message, "expected String, got Integer") {
		t.Fatalf("generic default substitution diagnostic = %+v", gds)
	}

	idxRBS := `class IndexedOps
  def []: (Integer) -> String
  def []=: (Integer, String) -> void
  def takes_int: (Integer) -> void
  def run: () -> void
end
`
	idxRuby := `class IndexedOps
  def run
    x = self[0]
    takes_int(x)
    self[0] = 1
    self[0] = "ok"
    self["bad"]
  end
end
`
	idxEnv := buildReviewEnv(t, idxRBS, idxRuby, nil)
	ids := checkReviewRuby(t, idxEnv, idxRuby, "")
	if len(ids) != 3 || diagCodes(ids)["types/argument-type-mismatch"] != 3 {
		t.Fatalf("indexed method checks = %+v", ids)
	}
	hasTakes, hasWrite, hasRead := false, false, false
	for _, d := range ids {
		switch {
		case strings.Contains(d.Message, "takes_int") && strings.Contains(d.Message, "expected Integer, got String"):
			hasTakes = true
		case strings.Contains(d.Message, "[]=") && strings.Contains(d.Message, "argument 2") && strings.Contains(d.Message, "expected String, got Integer"):
			hasWrite = true
		case strings.Contains(d.Message, "[]") && !strings.Contains(d.Message, "[]=") && strings.Contains(d.Message, "expected Integer, got String"):
			hasRead = true
		}
	}
	if !hasTakes || !hasWrite || !hasRead {
		t.Fatalf("indexed read/write diagnostics missing: %+v", ids)
	}
}
