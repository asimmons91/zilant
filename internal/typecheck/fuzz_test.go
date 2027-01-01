package typecheck

import (
	"context"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
)

func FuzzTypeCheck(f *testing.F) {
	f.Add([]byte("x = 1\n"))
	f.Add([]byte("# @rbs (Integer) -> String\ndef f(x)\n  x\nend\n"))
	f.Add([]byte("class A\n  def x\n    send(:y)\n  end\nend\n"))
	f.Add([]byte("class A\n  # @rbs () -> Integer\n  def bad\n    \"x\"\n  end\nend\n"))
	f.Fuzz(func(t *testing.T, src []byte) {
		if len(src) > 32<<10 {
			return
		}
		env, err := Build(context.Background(), Options{
			ProfileID: "dragonruby-7.25", SkipEmbeddedPacks: true,
			RubyFiles: []File{{Path: "f.rb", Content: src}},
		})
		if err != nil {
			return
		}
		ds, err := Check(context.Background(), env, src, CheckOptions{Path: "f.rb"})
		if err != nil {
			return
		}
		norm := diag.Normalize(ds)
		if len(norm) != len(ds) {
			t.Fatalf("diagnostics not normalized")
		}
		for _, d := range norm {
			if d.Provider != "types" && d.Provider != "rbs" && d.Provider != "syntax" {
				t.Fatalf("unexpected provider %q", d.Provider)
			}
			if d.Range.Start.Line < 1 || d.Range.Start.Column < 1 || d.Range.End.Line < d.Range.Start.Line {
				t.Fatalf("invalid range: %+v", d.Range)
			}
		}
	})
}
