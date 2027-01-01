package cli

import (
	"path/filepath"
	"testing"

	"github.com/asimmons91/zilant/internal/golden"
	"github.com/asimmons91/zilant/internal/workspace"
)

func TestF15GoldenLintTypeAndRBSReports(t *testing.T) {
	restore := setFixedBuildinfo(t)
	defer restore()

	r := runMap(t, []string{"lint", "mygame/app/main.rb"}, f15GameSetup("warning"), nil)
	if r.code != 1 {
		t.Fatalf("warning lint code=%d stderr=%q", r.code, r.stderr)
	}
	golden.Assert(t, filepath.Join(goldenDir(), "f15-lint-text-types-warning.txt"), []byte(r.stdout))

	// --fail-on threshold affects only exit status; warning output is identical.
	r2 := runMap(t, []string{"lint", "--fail-on", "error", "mygame/app/main.rb"}, f15GameSetup("warning"), nil)
	if r2.code != 0 || r2.stdout != r.stdout {
		t.Fatalf("fail-on error warning: code=%d stdout=%q", r2.code, r2.stdout)
	}

	r = runMap(t, []string{"lint", "--format", "json", "--provider", "types", "mygame/app/main.rb"}, f15GameSetup("error"), nil)
	if r.code != 1 {
		t.Fatalf("json filter lint code=%d stderr=%q", r.code, r.stderr)
	}
	golden.Assert(t, filepath.Join(goldenDir(), "f15-lint-json-types.json"), []byte(r.stdout))

	r = runMap(t, []string{"lint", "--format", "sarif", "mygame/app/main.rb"}, f15GameSetup("error"), nil)
	if r.code != 1 {
		t.Fatalf("sarif lint code=%d stderr=%q", r.code, r.stderr)
	}
	golden.Assert(t, filepath.Join(goldenDir(), "f15-lint-sarif-types.sarif"), []byte(r.stdout))

	badRBS := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/main.rb", "puts 1\n")
		f.AddFile("/ws/sig/bad.rbs", "class Bad\n  def x: (:\nend\n")
	}
	r = runMap(t, []string{"lint", "sig/bad.rbs"}, badRBS, nil)
	if r.code != 1 {
		t.Fatalf("malformed rbs lint code=%d stderr=%q", r.code, r.stderr)
	}
	golden.Assert(t, filepath.Join(goldenDir(), "f15-lint-text-rbs-malformed.txt"), []byte(r.stdout))
}
