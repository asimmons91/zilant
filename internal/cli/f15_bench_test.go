package cli

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/workspace"
)

func syntheticLintBenchFS() *workspace.MapFS {
	fsys := workspace.NewMapFS()
	fsys.AddDir("/ws")
	fsys.AddFile("/ws/zilant.toml", "schema-version = 1\n[rbs]\ntype-diagnostics = \"warning\"\n")
	var rb, rbs strings.Builder
	rb.WriteString("class Bench\n")
	rbs.WriteString("class Bench\n")
	for i := 0; i < 125; i++ {
		fmt.Fprintf(&rbs, "  def m%d: (Integer x) -> Integer\n", i)
		fmt.Fprintf(&rb, "  # @rbs (Integer x) -> Integer\n  def m%d(x)\n    y = x\n    y\n  end\n", i)
	}
	rb.WriteString("end\n")
	rbs.WriteString("end\n")
	fsys.AddFile("/ws/mygame/app/main.rb", rb.String())
	fsys.AddFile("/ws/sig/bench.rbs", rbs.String())
	return fsys
}

func BenchmarkLintWithTypeDiagnostics1000Lines(b *testing.B) {
	fsys := syntheticLintBenchFS()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var out, errBuf bytes.Buffer
		code := Run(RunOptions{
			Args: []string{"lint", "mygame/app/main.rb"}, Stdin: strings.NewReader(""),
			Stdout: &out, Stderr: &errBuf, FS: fsys, Env: map[string]string{}, CWD: "/ws",
			Platform: "linux", Capabilities: TerminalCapabilities{},
		})
		if code != 0 {
			b.Fatalf("lint code=%d stdout=%s stderr=%s", code, out.String(), errBuf.String())
		}
	}
}
