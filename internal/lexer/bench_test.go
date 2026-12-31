package lexer

import (
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/syntax"
)

func BenchmarkLexer1000Line(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("# synthetic 1000-line lexer benchmark fixture (original MIT)\n")
	for strings.Count(sb.String(), "\n") < 1000 {
		fmt.Fprintf(&sb, "value_%04d = \"text\" + 42 # comment\n", sb.Len())
	}
	src := []byte(sb.String())
	profile := syntax.Profile{}
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := Lex(src, profile, Options{})
		if res.Err != nil || reconstruct(res) != string(src) {
			b.Fatalf("lexer invariant failed")
		}
	}
}
