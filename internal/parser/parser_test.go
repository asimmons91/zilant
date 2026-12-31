package parser

import (
	"context"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/syntax"
)

func exactProfile() syntax.Profile {
	return syntax.Profile{
		ID: "dragonruby-7.25", ReleaseVersion: "7.25", MRubyVersion: "3.0.0",
		GrammarVersion: "test-grammar", Confidence: "exact", Exact: true, VersionSensitive: true,
		DivergentSyntax: []syntax.DivergentConstruct{
			{ID: "DR725-HASH-VALUE-OMISSION", Construct: "hash-value-omission", Description: "hash value omission is not supported by DragonRuby 7.25 / mRuby 3.0.0", Diagnostic: "mruby/unsupported-syntax", Severity: "error", ExactProfileOnly: true},
			{ID: "DR725-ANONYMOUS-BLOCK-FORWARDING", Construct: "anonymous-block-forwarding", Description: "anonymous block forwarding is not supported by DragonRuby 7.25 / mRuby 3.0.0", Diagnostic: "mruby/unsupported-syntax", Severity: "error", ExactProfileOnly: true},
		},
	}
}

func fallbackProfile() syntax.Profile {
	p := exactProfile()
	p.Confidence = "fallback"
	p.Exact = false
	p.VersionSensitive = false
	return p
}

func parseOK(t *testing.T, src string, profile syntax.Profile) *Result {
	t.Helper()
	res, err := Parse(context.Background(), []byte(src), Options{Profile: profile})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if string(res.Tree.Reconstruct()) != src {
		t.Fatalf("lossless reconstruction mismatch:\n got %q\nwant %q", res.Tree.Reconstruct(), src)
	}
	if !res.FullyParsed {
		t.Fatalf("expected FullyParsed for %q; diags=%+v", src, res.Diagnostics)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics for %q: %+v", src, res.Diagnostics)
	}
	return res
}

func TestParseAcceptedBasics(t *testing.T) {
	cases := []string{
		"",
		"puts 1\n",
		"x = 1 + 2 * 3\n",
		"def foo(a, b = 2, *rest, key:, **opts, &block)\n  a + b\nend\n",
		"class Player < Entity\n  def initialize(x)\n    @x = x\n  end\nend\n",
		"module Game\n  CONST = 1\nend\n",
		"if x > 0 then y = 1 elsif x == 0 y = 2 else y = 3 end\n",
		"unless x\n  y\nend\n",
		"while x < 10 do x += 1 end\n",
		"for i in 1..10\n sum += i\nend\n",
		"case x\nwhen 1, 2\n  :a\nwhen *odds\n  :b\nelse\n  :c\nend\n",
		"begin\n  risky\nrescue StandardError => e\n  handle(e)\nensure\n  cleanup\nend\n",
		"arr.map { |x| x * 2 }.select do |v|\n  v > 2\nend\n",
		"->(x) { x + 1 }.call(2)\n",
		"h = { key: \"value\", other: 2, **base }\n",
		"a, b = 1, 2\n",
		"require 'app/player'\nrequire_relative(\"app/util\")\n",
		"puts %w[a b]\ns = <<~TXT\n  hello\nTXT\n",
		"x = /abc/i\n",
		"def foo = 1\n",
		"items.each { it * 2 }\n",
		"alias foo bar\nundef baz, qux\n",
		"return 1 if x\n",
		"x = if cond\n  1\nelse\n  2\nend\n",
		"__END__\nthis is data\n",
		"x = 1 # comment\n# next\n",
		"x = (foo rescue bar)\n",
		"foo(bar rescue baz)\n",
		"x = (1 if cond)\n",
		"value = open_file rescue nil\n",
		"def collect(*args)\n  return *args\nend\n",
		"def emit(&block)\n  yield *args, &block\nend\n",
	}
	for _, src := range cases {
		parseOK(t, src, exactProfile())
	}
}

func TestParseDivergentExactAndFallback(t *testing.T) {
	for _, src := range []string{
		"h = { key: }\n",
		"foo(key:)\n",
		"def foo(&)\nend\n",
		"foo(&)\n",
	} {
		res, err := Parse(context.Background(), []byte(src), Options{Profile: exactProfile()})
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, d := range res.Diagnostics {
			if d.Code == "mruby/unsupported-syntax" {
				found = true
			}
			if d.Code == "syntax/unexpected-token" || d.Code == "syntax/expected-token" {
				t.Fatalf("duplicate generic diagnostic for %q: %+v", src, res.Diagnostics)
			}
		}
		if !found || res.FullyParsed {
			t.Fatalf("expected targeted unsupported diagnostic for %q: parsed=%v diags=%+v", src, res.FullyParsed, res.Diagnostics)
		}
		if string(res.Tree.Reconstruct()) != src {
			t.Fatalf("lossless failed for %q", src)
		}

		fb, err := Parse(context.Background(), []byte(src), Options{Profile: fallbackProfile()})
		if err != nil {
			t.Fatal(err)
		}
		if fb.FullyParsed {
			t.Fatalf("fallback must not be FullyParsed for %q", src)
		}
		for _, d := range fb.Diagnostics {
			if d.Code == "mruby/unsupported-syntax" {
				t.Fatalf("fallback must suppress targeted classification for %q: %+v", src, fb.Diagnostics)
			}
		}
		if string(fb.Tree.Reconstruct()) != src {
			t.Fatalf("fallback lossless failed for %q", src)
		}
	}
}

func TestParseRecoveryAndLimits(t *testing.T) {
	bad := []string{
		"def foo(\n",
		"if x\n  1\n",
		"x = [1, 2\n",
		"x = { a: 1\n",
		"x = \"unterminated\n",
		"x =\n",
		"end\n",
		"foo(1,,2)\n",
		"def foo(&\nend\n",
	}
	for _, src := range bad {
		res, err := Parse(context.Background(), []byte(src), Options{Profile: exactProfile()})
		if err != nil {
			t.Fatal(err)
		}
		if res.FullyParsed {
			t.Fatalf("malformed input %q marked FullyParsed", src)
		}
		if len(res.Diagnostics) == 0 {
			t.Fatalf("malformed input %q produced no diagnostics", src)
		}
		if string(res.Tree.Reconstruct()) != src {
			t.Fatalf("malformed input not lossless: %q", src)
		}
		if res.Program == nil || res.Program.Root == nil || res.Tree == nil || res.Tree.Root == nil {
			t.Fatalf("nil tree for %q", src)
		}
	}
	// Depth limit.
	deep := strings.Repeat("(", 400) + "1" + strings.Repeat(")", 400)
	res, err := Parse(context.Background(), []byte(deep), Options{Profile: exactProfile(), MaxNestingDepth: 64})
	if err != nil {
		t.Fatal(err)
	}
	if res.FullyParsed || !res.LimitExceeded() {
		t.Fatalf("depth limit not enforced: parsed=%v limit=%v diags=%+v", res.FullyParsed, res.LimitExceeded(), res.Diagnostics)
	}
	hasLimit := false
	for _, d := range res.Diagnostics {
		if d.Code == "syntax/limit-exceeded" {
			hasLimit = true
		}
	}
	if !hasLimit || string(res.Tree.Reconstruct()) != deep {
		t.Fatalf("depth limit diag/lossless issue: %+v", res.Diagnostics)
	}
}

func TestParseCancelAndInvalidUTF8(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, []byte("x = 1\n"), Options{Profile: exactProfile()}); err == nil {
		t.Fatal("canceled context should return error")
	}
	res, err := Parse(context.Background(), []byte("\xef\xbb\xbfok\n\xff"), Options{Profile: exactProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if res.FullyParsed || len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "syntax/invalid-utf8" {
		t.Fatalf("invalid utf8 result: %+v", res.Diagnostics)
	}
	if res.Diagnostics[0].Range.Start.Line != 2 || res.Diagnostics[0].Range.Start.Column != 1 {
		t.Fatalf("BOM-aware invalid utf8 range: %+v", res.Diagnostics[0].Range)
	}
}

func TestParseRequireAndComments(t *testing.T) {
	src := "# leading\nrequire 'app/a'\nKernel.require_relative(\"b\")\nfoo = 1 # trailing\n# dangling\n"
	res := parseOK(t, src, exactProfile())
	reqs := res.RequireCalls()
	if len(reqs) != 2 {
		t.Fatalf("require calls = %+v", reqs)
	}
	if reqs[0].Callee != "require" || reqs[0].ArgCount != 1 || reqs[0].FirstArgKind != "literal" || reqs[0].FirstArgValue != "app/a" || reqs[0].HasReceiver {
		t.Fatalf("require[0] = %+v", reqs[0])
	}
	if reqs[1].Callee != "require_relative" || reqs[1].Receiver != "Kernel" || !reqs[1].HasReceiver || reqs[1].FirstArgValue != "b" {
		t.Fatalf("require[1] = %+v", reqs[1])
	}
	comments := res.Comments()
	if len(comments) != 3 {
		t.Fatalf("comments = %+v", comments)
	}
	atts := res.CommentAttachments()
	if len(atts) != 3 {
		t.Fatalf("attachments = %+v", atts)
	}
	if atts[0].Kind != "leading" || atts[1].Kind != "trailing" || atts[2].Kind != "dangling" {
		t.Fatalf("attachment kinds = %+v", atts)
	}
}

func TestAdditionalSharedSyntaxForms(t *testing.T) {
	parseOK(t, "a, *rest = [1, 2, 3]\n", exactProfile())
	parseOK(t, "*head, tail = [1, 2, 3]\n", exactProfile())
	parseOK(t, "alias foo= bar=\nundef baz=\n", exactProfile())
	parseOK(t, "def +@ = self\ndef -@(x) = -x\n", exactProfile())
	parseOK(t, "syms = [:==, :[], :[]=, :+@, :<=>]\n", exactProfile())
	parseOK(t, "text = <<~lower\n  body\nlower\n", exactProfile())
	parseOK(t, "obj = Object.new\ndef obj.call(x) = x\n", exactProfile())
	parseOK(t, "items.each_with_object({}) { |(item, acc), memo| memo[item] = acc }\n", exactProfile())
}
