package rbsparser

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/rbssyntax"
)

func FuzzRBSParse(f *testing.F) {
	seeds := []string{
		"",
		"# comment\n",
		"class Foo[T] < Bar\n  def x: (Integer) -> String\n  attr_reader y: Array[T]\n  include Enumerable[String]\nend\n",
		"type x = Hash[Symbol, String?] | Array[Integer]\n",
		"module M : _Each[String], singleton(Foo)\n  def each: { (String) -> void } -> void\nend\n",
		"interface _I[A]\n  def x: [T] (?A, *T, key: bool) ?{ (Integer) -> void } -> (A | T)\nend\n",
		"use RBS::Namespace as NS, RBS::AST::*\n%a{meta}\nclass A = B\nCONST: Integer\n$g: String\n",
		"\xef\xbb\xbf# CRLF\r\nclass Crlf\r\n  def x: () -> void\r\nend\r\n",
		"class Broken\n  ???\n  def x: (Integer ->\n",
		"type x = \"unterminated\n",
		"type x = 12abc\n",
		"type x = " + "((((Integer))))" + "\n",
		"%a{unterminated\n",
		"class A\n  private\n  def x: () -> void\nend\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		if len(src) > 1<<16 {
			t.Skip()
		}
		before := append([]byte(nil), src...)
		res, err := Parse(context.Background(), src, Options{Path: "fuzz.rbs"})
		if err != nil {
			t.Fatalf("Parse returned unexpected error: %v", err)
		}
		if !bytes.Equal(before, src) {
			t.Fatal("Parse mutated input source bytes")
		}
		if res == nil || res.Tree == nil || res.Program == nil {
			t.Fatal("nil result/tree/program")
		}
		if res.Tree.Reconstruct() != string(src) {
			t.Fatalf("lossless reconstruction failed: len=%d", len(src))
		}
		if len(res.Diagnostics) > DefaultMaxDiagnostics {
			t.Fatalf("diagnostics not bounded: %d", len(res.Diagnostics))
		}
		norm := diag.Normalize(append([]diag.Diagnostic(nil), res.Diagnostics...))
		if !reflect.DeepEqual(norm, res.Diagnostics) {
			t.Fatalf("diagnostics not normalized/sorted/deduped")
		}
		for _, d := range res.Diagnostics {
			if d.Provider != "rbs" && d.Provider != "syntax" {
				t.Fatalf("unexpected provider %q", d.Provider)
			}
			if d.Range.Start.Line < 1 || d.Range.End.Line < d.Range.Start.Line || d.Range.StartOffset < 0 || d.Range.EndOffset < d.Range.StartOffset || d.Range.EndOffset > len(src) {
				t.Fatalf("invalid diagnostic range: %+v", d)
			}
			if d.Code == "syntax/invalid-utf8" {
				if d.Provider != "syntax" {
					t.Fatalf("invalid UTF-8 diagnostic provider = %q", d.Provider)
				}
			} else if _, ok := rbssyntax.DiagnosticSpecs[d.Code]; !ok {
				t.Fatalf("diagnostic code %q missing from catalog", d.Code)
			}
		}
		if res.FullyParsed {
			for _, d := range res.Diagnostics {
				if d.Severity == diag.SeverityError {
					t.Fatalf("FullyParsed with error diagnostic %+v", d)
				}
			}
			if res.Tree.Root.HasErrors() {
				t.Fatal("FullyParsed tree has error nodes")
			}
		}
		if res.LimitExceeded() && !hasRBSCode(res, "rbs/limit-exceeded") {
			t.Fatal("LimitExceeded without rbs/limit-exceeded diagnostic")
		}
		checkNodeSpans(t, res.Program.Root, res.Program.Root.Span)
		a, err1 := res.SerializeJSON(false)
		b, err2 := res.SerializeJSON(false)
		if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
			t.Fatalf("serializer nondeterminism: %v %v", err1, err2)
		}
	})
}
