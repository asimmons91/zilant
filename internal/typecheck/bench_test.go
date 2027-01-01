package typecheck

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func syntheticTypeBenchInputs(lines int) ([]byte, []File) {
	var rb strings.Builder
	var rbs strings.Builder
	rbs.WriteString("class Integer\nend\nclass Bench\n")
	rb.WriteString("class Bench\n")
	for i := 0; i < lines/8; i++ {
		fmt.Fprintf(&rbs, "  def m%d: (Integer x) -> Integer\n", i)
		fmt.Fprintf(&rb, "  # @rbs (Integer x) -> Integer\n  def m%d(x)\n    y = x\n    y\n  end\n", i)
	}
	rbs.WriteString("end\n")
	rb.WriteString("end\n")
	return []byte(rb.String()), []File{{Path: "sig/bench.rbs", Content: []byte(rbs.String())}}
}

func BenchmarkEnvironmentBuildProjectRBSInline(b *testing.B) {
	rb, rbs := syntheticTypeBenchInputs(1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Build(context.Background(), Options{
			ProfileID: "dragonruby-7.25", RBSFiles: rbs,
			RubyFiles: []File{{Path: "bench.rb", Content: rb}},
		}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTypeCheck1000LineRuby(b *testing.B) {
	rb, rbs := syntheticTypeBenchInputs(1000)
	env, err := Build(context.Background(), Options{
		ProfileID: "dragonruby-7.25", SkipEmbeddedPacks: true, RBSFiles: rbs,
		RubyFiles: []File{{Path: "bench.rb", Content: rb}},
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Check(context.Background(), env, rb, CheckOptions{Path: "bench.rb"}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSynthetic1000LineEnvelope(t *testing.T) {
	rb, rbs := syntheticTypeBenchInputs(1000)
	env, err := Build(context.Background(), Options{
		ProfileID: "dragonruby-7.25", RBSFiles: rbs,
		RubyFiles: []File{{Path: "bench.rb", Content: rb}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(env.Diagnostics()) != 0 || env.LimitExceeded() {
		t.Fatalf("benchmark environment diagnostics=%+v limit=%v", env.Diagnostics(), env.LimitExceeded())
	}
	if _, err := Check(context.Background(), env, rb, CheckOptions{Path: "bench.rb"}); err != nil {
		t.Fatal(err)
	}
}
