package inlinerbs

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/parser"
)

func FuzzRBSInline(f *testing.F) {
	seeds := []string{
		"",
		"# comment\n",
		"class A\nend\n",
		"# rbs_inline: enabled\nclass A\n  # @rbs () -> Integer\n  def x; end\nend\n",
		"# rbs_inline: disabled\nclass A\n  # @rbs (broken\n  def x; end\nend\n",
		"class A\n  # @rbs (\n  def x; end\nend\n",
		"# @rbs generic T\nclass Stack[T]\n  # @rbs @items: Array[T]\n  # @rbs (T item) -> void\n  def push(item); end\nend\n",
		"X = Data.define(:a, :b)\nY = Struct.new(:c)\n",
		"# @rbs!\n# class Z\n#   def value: () -> Integer\n# end\n",
		"class A\n  # @rbs (Integer x) -> String\n  def x(v); v.to_s; end\n  attr_reader :y #: Integer\nend\n",
		"class A\n  class << self\n    def x; end\n  end\n  # @rbs class M\n  class_methods do\n    def y; end\n  end\nend\n",
		"\xef\xbb\xbf# CRLF\r\nclass Crlf\r\n  #: String\r\n  def x; end\r\nend\r\n",
		"class A\n  # @rbs %a{bad\n  def x; end\nend\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		if len(src) > 1<<15 {
			t.Skip()
		}
		pr, err := parser.Parse(context.Background(), src, parser.Options{})
		if err != nil {
			t.Fatalf("Ruby Parse error: %v", err)
		}
		res, err := Extract(context.Background(), pr, Options{Path: "fuzz.rb"})
		if err != nil {
			t.Fatalf("Extract error: %v", err)
		}
		if res == nil {
			t.Fatal("nil result")
		}
		if len(res.Diagnostics) > 100 {
			t.Fatalf("diagnostics unbounded: %d", len(res.Diagnostics))
		}
		norm := diag.Normalize(append([]diag.Diagnostic(nil), res.Diagnostics...))
		if len(norm) != len(res.Diagnostics) {
			t.Fatal("diagnostics not normalized")
		}
		for _, d := range res.Diagnostics {
			if d.Provider != "rbs" || d.Range.Start.Line < 1 || d.Range.StartOffset < 0 || d.Range.EndOffset < d.Range.StartOffset || d.Range.EndOffset > len(src) {
				t.Fatalf("invalid inline diagnostic: %+v", d)
			}
		}
		// Determinism and no mutation of the Ruby source/result bytes.
		pr2, err := parser.Parse(context.Background(), src, parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		res2, err := Extract(context.Background(), pr2, Options{Path: "fuzz.rb"})
		if err != nil {
			t.Fatal(err)
		}
		if res.SourceSHA256 != res2.SourceSHA256 || len(res.Diagnostics) != len(res2.Diagnostics) || len(res.Declarations) != len(res2.Declarations) {
			t.Fatal("inline extraction nondeterministic")
		}
		if !bytes.Equal(pr.Source, pr2.Source) || pr.Tree.Reconstruct() != string(src) {
			t.Fatal("Ruby source mutated")
		}
		for _, d := range res.Declarations {
			if d.RubySpan.Start < 0 || d.RubySpan.End > len(src) || d.RubySpan.End < d.RubySpan.Start {
				t.Fatalf("declaration span out of source: %+v", d.RubySpan)
			}
		}
	})
}

func benchmarkInlineRubySource() []byte {
	var b strings.Builder
	b.WriteString("# synthetic inline RBS benchmark fixture (original MIT)\nclass Bench\n")
	i := 0
	for strings.Count(b.String(), "\n") < 950 {
		fmt.Fprintf(&b, "  # @rbs (Integer x) -> String\n  def method_%04d(x)\n    x.to_s\n  end\n", i)
		fmt.Fprintf(&b, "  attr_reader :value_%04d #: Integer\n", i)
		i++
	}
	b.WriteString("end\n")
	return []byte(b.String())
}

func TestInlineBenchmarkFixture(t *testing.T) {
	src := benchmarkInlineRubySource()
	pr, err := parser.Parse(context.Background(), src, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Extract(context.Background(), pr, Options{Path: "bench.rb"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.FullyParsed || len(res.Declarations) == 0 || len(res.Declarations[0].Decl.Members) < 10 {
		t.Fatalf("inline benchmark fixture failed: diags=%+v decls=%d", res.Diagnostics, len(res.Declarations))
	}
}

func BenchmarkRBSInlineExtract(b *testing.B) {
	src := benchmarkInlineRubySource()
	opts := parser.Options{}
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pr, err := parser.Parse(context.Background(), src, opts)
		if err != nil {
			b.Fatal(err)
		}
		res, err := Extract(context.Background(), pr, Options{Path: "bench.rb"})
		if err != nil || !res.FullyParsed {
			b.Fatalf("extract failed: err=%v diags=%+v", err, res.Diagnostics)
		}
	}
}
