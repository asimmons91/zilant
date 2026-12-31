package rbsparser

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func benchmarkRBS1000LineSource() []byte {
	var b strings.Builder
	b.WriteString("# synthetic ~1000-line RBS benchmark fixture (original MIT)\n")
	b.WriteString("class BenchEntity[T] < Entity\n")
	i := 0
	for strings.Count(b.String(), "\n") < 950 {
		fmt.Fprintf(&b, "  @value_%04d: T\n", i)
		fmt.Fprintf(&b, "  def method_%04d: (T value, ?Integer offset, *String rest, key: bool) { (T) -> void } -> Array[T]\n", i)
		fmt.Fprintf(&b, "  attr_reader field_%04d: Integer | String\n", i)
		i++
	}
	b.WriteString("end\n")
	return []byte(b.String())
}

func benchmarkRBSLargeFlatSource() []byte {
	var b strings.Builder
	b.WriteString("# large flat synthetic RBS input (original MIT)\n")
	for i := 0; strings.Count(b.String(), "\n") < 5000; i++ {
		fmt.Fprintf(&b, "type alias_%05d = Array[Hash[Symbol, Integer | String?]]\n", i)
	}
	return []byte(b.String())
}

func benchmarkRBSMalformedSource() []byte {
	var b strings.Builder
	b.WriteString("# malformed RBS recovery benchmark fixture (original MIT)\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&b, "class Broken%04d\n  def x%04d: (Integer ->\n  attr_reader :\"unterminated_%d\n  ???\n", i, i, i)
	}
	return []byte(b.String())
}

func TestRBSBenchmarkFixturesShapeAndDeterminism(t *testing.T) {
	for name, src := range map[string][]byte{
		"1000-line":  benchmarkRBS1000LineSource(),
		"large-flat": benchmarkRBSLargeFlatSource(),
		"malformed":  benchmarkRBSMalformedSource(),
	} {
		if len(src) == 0 {
			t.Fatalf("%s empty", name)
		}
		res, err := Parse(context.Background(), src, Options{})
		if err != nil {
			t.Fatalf("%s parse error: %v", name, err)
		}
		if res.Tree.Reconstruct() != string(src) {
			t.Fatalf("%s not lossless", name)
		}
		if name != "malformed" && !res.FullyParsed {
			t.Fatalf("%s expected accepted; diags=%+v", name, res.Diagnostics)
		}
		if name == "malformed" && res.FullyParsed {
			t.Fatalf("%s expected malformed", name)
		}
	}
	if string(benchmarkRBS1000LineSource()) != string(benchmarkRBS1000LineSource()) || string(benchmarkRBSLargeFlatSource()) != string(benchmarkRBSLargeFlatSource()) || string(benchmarkRBSMalformedSource()) != string(benchmarkRBSMalformedSource()) {
		t.Fatal("benchmark fixtures are not deterministic")
	}
	if lines := strings.Count(string(benchmarkRBS1000LineSource()), "\n"); lines < 950 || lines > 1100 {
		t.Fatalf("1000-line fixture lines = %d", lines)
	}
	if lines := strings.Count(string(benchmarkRBSLargeFlatSource()), "\n"); lines < 5000 || lines > 5050 {
		t.Fatalf("large-flat fixture lines = %d", lines)
	}
}

func BenchmarkRBSParse1000Line(b *testing.B) {
	src := benchmarkRBS1000LineSource()
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Parse(context.Background(), src, Options{})
		if err != nil || !res.FullyParsed {
			b.Fatalf("parse failed: err=%v diags=%+v", err, res.Diagnostics)
		}
	}
}

func BenchmarkRBSParseLargeFlat(b *testing.B) {
	src := benchmarkRBSLargeFlatSource()
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Parse(context.Background(), src, Options{})
		if err != nil || !res.FullyParsed {
			b.Fatalf("parse failed: err=%v diags=%+v", err, res.Diagnostics)
		}
	}
}

func BenchmarkRBSParseMalformedRecovery(b *testing.B) {
	src := benchmarkRBSMalformedSource()
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Parse(context.Background(), src, Options{})
		if err != nil || res.FullyParsed || res.Tree == nil || res.Tree.Reconstruct() != string(src) {
			b.Fatalf("recovery invariant failed: err=%v", err)
		}
	}
}
