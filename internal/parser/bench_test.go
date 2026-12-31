package parser

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func benchmark1000LineSource() []byte {
	var b strings.Builder
	b.WriteString("# synthetic ~1000-line DragonRuby-style benchmark fixture (original MIT)\n")
	b.WriteString("class BenchEntity\n")
	i := 0
	for strings.Count(b.String(), "\n") < 970 {
		fmt.Fprintf(&b, "  def method_%04d(value, offset = %d, *rest)\n", i, i)
		b.WriteString("    @value = value + offset\n")
		b.WriteString("    result = @value > 0 ? @value : -@value\n")
		b.WriteString("    result\n")
		b.WriteString("  end\n")
		fmt.Fprintf(&b, "  def conditional_%04d(x)\n", i)
		b.WriteString("    if x > 0\n")
		b.WriteString("      x\n")
		b.WriteString("    else\n")
		b.WriteString("      -x\n")
		b.WriteString("    end\n")
		b.WriteString("  end\n")
		i++
	}
	// Pad to ~1000 lines with assignments while remaining valid Ruby.
	for strings.Count(b.String(), "\n") < 998 {
		fmt.Fprintf(&b, "  constant_%04d = %d\n", i, i)
		i++
	}
	b.WriteString("end\n")
	return []byte(b.String())
}
func benchmarkLargeFlatSource() []byte {
	var b strings.Builder
	b.WriteString("# large flat synthetic input (original MIT)\n")
	for i := 0; strings.Count(b.String(), "\n") < 10000; i++ {
		fmt.Fprintf(&b, "value_%05d = %d + %d\n", i, i%97, i%13)
	}
	return []byte(b.String())
}

func benchmarkMalformedRecoverySource() []byte {
	var b strings.Builder
	b.WriteString("# malformed recovery benchmark fixture (original MIT)\n")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, "def broken_%04d(\n  values = [1, %d\n  if x\n    \"unterminated_%d\n", i, i, i)
	}
	return []byte(b.String())
}

func TestBenchmarkFixturesShapeAndDeterminism(t *testing.T) {
	src := benchmark1000LineSource()
	lines := strings.Count(string(src), "\n")
	if lines < 950 || lines > 1100 {
		t.Fatalf("1000-line fixture lines = %d", lines)
	}
	if string(src) != string(benchmark1000LineSource()) {
		t.Fatal("1000-line fixture not deterministic")
	}
	if got := strings.Count(string(benchmarkLargeFlatSource()), "\n"); got < 10000 || got > 10050 {
		t.Fatalf("large-flat fixture lines = %d", got)
	}
	if len(benchmarkMalformedRecoverySource()) == 0 {
		t.Fatal("empty malformed fixture")
	}
	// Both deterministic fixtures must parse cleanly under exact profile.
	for name, s := range map[string][]byte{"1000-line": src, "large-flat": benchmarkLargeFlatSource()} {
		res, err := Parse(context.Background(), s, Options{Profile: exactProfile()})
		if err != nil || !res.FullyParsed {
			t.Fatalf("%s fixture failed to parse: err=%v diags=%v", name, err, res.Diagnostics)
		}
		if res.Tree.Reconstruct() != string(s) {
			t.Fatalf("%s fixture not lossless", name)
		}
	}
}

func BenchmarkParse1000Line(b *testing.B) {
	src := benchmark1000LineSource()
	profile := exactProfile()
	opts := Options{Profile: profile}
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Parse(context.Background(), src, opts)
		if err != nil || !res.FullyParsed {
			b.Fatalf("parse failed: err=%v diags=%v", err, res.Diagnostics)
		}
	}
}

func BenchmarkParseLargeFlat(b *testing.B) {
	src := benchmarkLargeFlatSource()
	opts := Options{Profile: exactProfile()}
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Parse(context.Background(), src, opts)
		if err != nil || !res.FullyParsed {
			b.Fatalf("parse failed: err=%v diags=%v", err, res.Diagnostics)
		}
	}
}

func BenchmarkParseMalformedRecovery(b *testing.B) {
	src := benchmarkMalformedRecoverySource()
	opts := Options{Profile: exactProfile()}
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Parse(context.Background(), src, opts)
		if err != nil || res.FullyParsed || res.Tree == nil || res.Tree.Reconstruct() != string(src) {
			b.Fatalf("recovery benchmark invariant failed: err=%v", err)
		}
	}
}
