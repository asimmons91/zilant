package typecheck

import (
	"context"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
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
	if codes["types/argument-type-mismatch"] != 6 || codes["types/assignment-type-mismatch"] != 1 {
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
