package cli

import (
	"path/filepath"
	"testing"

	"github.com/asimmons91/zilant/internal/buildinfo"
	"github.com/asimmons91/zilant/internal/golden"
	"github.com/asimmons91/zilant/internal/workspace"
)

func goldenDir() string { return filepath.Join("..", "..", "testdata", "goldens", "cli") }

func setFixedBuildinfo(t *testing.T) func() {
	t.Helper()
	oldV, oldC, oldD, oldDirty := buildinfo.Version, buildinfo.Commit, buildinfo.BuildDate, buildinfo.Dirty
	buildinfo.Version = "1.2.3"
	buildinfo.Commit = "0123456789abcdef0123456789abcdef01234567"
	buildinfo.BuildDate = "2026-12-30T00:00:00Z"
	buildinfo.Dirty = ""
	return func() {
		buildinfo.Version, buildinfo.Commit, buildinfo.BuildDate, buildinfo.Dirty = oldV, oldC, oldD, oldDirty
	}
}

func TestGoldenHelpVersionDoctorJSONSARIFAndDiff(t *testing.T) {
	restore := setFixedBuildinfo(t)
	defer restore()

	r := runMap(t, []string{"--help"}, nil, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "help-top.txt"), []byte(r.stdout))
	r = runMap(t, []string{"--help", "lint"}, nil, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "help-lint.txt"), []byte(r.stdout))
	r = runMap(t, []string{"--help", "fmt"}, nil, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "help-fmt.txt"), []byte(r.stdout))

	r = runMap(t, []string{"version"}, nil, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "version.txt"), []byte(r.stdout))

	// JSON and SARIF goldens.
	badSetup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/bad.rb", string([]byte{'o', 'k', '\n', 0xff, '\n'}))
	}
	r = runMap(t, []string{"lint", "--format", "json", "app/bad.rb"}, badSetup, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "lint-json-invalid-utf8.json"), []byte(r.stdout))
	r = runMap(t, []string{"lint", "--format", "sarif", "app/bad.rb"}, badSetup, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "lint-sarif-invalid-utf8.json"), []byte(r.stdout))

	// Syntax/profile diagnostic JSON, SARIF, and warning text goldens.
	syntaxSetup := func(f *workspace.MapFS) {
		f.AddFile("/ws/app/hash.rb", "x = { key: }\n")
		f.AddFile("/ws/app/warn.rb", "# encoding: Shift_JIS\nputs 1\n")
	}
	r = runMap(t, []string{"lint", "--engine-version", "7.25", "--format", "json", "app/hash.rb"}, syntaxSetup, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "lint-json-unsupported-syntax.json"), []byte(r.stdout))
	r = runMap(t, []string{"lint", "--engine-version", "7.25", "--format", "sarif", "app/hash.rb"}, syntaxSetup, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "lint-sarif-unsupported-syntax.json"), []byte(r.stdout))
	r = runMap(t, []string{"lint", "app/warn.rb"}, syntaxSetup, nil)
	golden.Assert(t, filepath.Join(goldenDir(), "lint-text-magic-warning.txt"), []byte(r.stdout))

	// Unified diff golden.
	r = runMapWith(t, func() *workspace.MapFS {
		f := workspace.NewMapFS()
		f.AddDir("/ws")
		f.AddFile("/ws/app/main.rb", "puts 1   \n")
		return f
	}(), []string{"fmt", "--diff", "app/main.rb"}, func(o *RunOptions) { o.Formatter = trimFormatter{} }, "")
	golden.Assert(t, filepath.Join(goldenDir(), "fmt-diff.txt"), []byte(r.stdout))

	// Doctor healthy golden.
	r = runMap(t, []string{"doctor"}, func(f *workspace.MapFS) {
		f.AddFile("/repo/.git/HEAD", "ref: refs/heads/main\n")
		f.AddFile("/repo/mygame/app/main.rb", "")
		f.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \"7.25\"\n")
	}, func(o *RunOptions) { o.CWD = "/repo" })
	if r.code != 0 {
		t.Fatalf("doctor golden fixture code=%d stderr=%q stdout=%s", r.code, r.stderr, r.stdout)
	}
	golden.Assert(t, filepath.Join(goldenDir(), "doctor-healthy.txt"), []byte(r.stdout))
}
