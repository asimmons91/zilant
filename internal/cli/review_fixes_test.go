package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

type appendXFormatter struct{}

func (appendXFormatter) Format(path string, content []byte) ([]byte, []diag.Diagnostic, error) {
	if bytes.HasSuffix(content, []byte("\n")) {
		return append(append([]byte(nil), content...), 'X'), nil, nil
	}
	return content, nil, nil
}

func TestDirectoryOperandsUseEnclosingGameRootScope(t *testing.T) {
	root := t.TempDir()
	writeOSFile(t, root, "zilant.toml", "schema-version = 1\n", 0o644)
	writeOSFile(t, root, ".gitignore", "mygame/ignored/\n", 0o644)
	writeOSFile(t, root, "mygame/app/main.rb", "puts 1\n", 0o644)
	writeOSFile(t, root, "mygame/native/wrap.rb", "puts 2\n", 0o644)
	writeOSFile(t, root, "mygame/build/gen.rb", "puts 3\n", 0o644)
	writeOSFile(t, root, "mygame/metadata/game_metadata.txt", "devid=x\n", 0o644)
	writeOSFile(t, root, "mygame/ignored/foo.rb", "puts 4\n", 0o644)

	if r := runOS(t, root, []string{"lint", "--format", "json", "mygame/app"}, "", nil); r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("app directory = %+v", r)
	}
	for _, dir := range []string{"mygame/native", "mygame/build"} {
		if r := runOS(t, root, []string{"lint", "--format", "json", dir}, "", nil); r.code != 2 || !strings.Contains(r.stderr, "excluded by built-in rules") {
			t.Errorf("%s directory = %+v", dir, r)
		}
	}
	if r := runOS(t, root, []string{"lint", "--format", "json", "mygame/app", "mygame/app/main.rb"}, "", nil); r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("dedupe directory+file = %+v", r)
	}
	if r := runOS(t, root, []string{"lint", "--format", "json", "mygame/build/*.rb"}, "", nil); r.code != 2 || !strings.Contains(r.stderr, "excluded by built-in rules") {
		t.Fatalf("glob excluded match = %+v", r)
	}
	// Ancestor workspace .gitignore applies from repo root; ignored file is skipped.
	if r := runOS(t, root, []string{"lint", "--format", "json"}, "", nil); r.code != 0 || !strings.Contains(r.stdout, `"files":2`) {
		t.Fatalf("repo-root walk with ancestor .gitignore = %+v", r)
	}
	// Stdin virtual path classifies relative to game root using metadata layout.
	r := runOS(t, root, []string{"lint", "--format", "json", "-", "--stdin-filepath", "mygame/metadata/game_metadata.txt"}, "devid=x\n", nil)
	if r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("stdin metadata classification = %+v", r)
	}
}

func TestBooleanFlagsRejectEqualsValues(t *testing.T) {
	cases := [][]string{
		{"lint", "--fix=false", "app/main.rb"},
		{"lint", "--unsafe-fixes=true", "app/main.rb"},
		{"fmt", "--check=false", "app/main.rb"},
		{"fmt", "--diff=true", "app/main.rb"},
		{"--help=false"},
		{"-h=false"},
		{"--quiet=true", "version"},
		{"--verbose=yes", "version"},
		{"--version=0"},
	}
	for _, args := range cases {
		r := runMap(t, args, func(f *workspace.MapFS) { f.AddFile("/ws/app/main.rb", "puts 1\n") }, nil)
		if r.code != 2 || !strings.Contains(r.stderr, "does not take a value") {
			t.Errorf("boolean flag value %v = %+v", args, r)
		}
	}
}

func TestSymlinkWritesExternalRefusedInScopePreserved(t *testing.T) {
	root := t.TempDir()
	writeOSFile(t, root, "app/main.rb", "puts 1\n", 0o644)
	outsideDir := t.TempDir()
	outside := writeOSFile(t, outsideDir, "ext.rb", "old\n", 0o640)
	if err := os.Symlink(outside, filepath.Join(root, "app", "ext.rb")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeOSFile(t, root, "app/real.rb", "old\n", 0o640)
	if err := os.Symlink(filepath.Join(root, "app", "real.rb"), filepath.Join(root, "app", "link.rb")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	mutate := func(o *RunOptions) { o.Formatter = appendXFormatter{} }
	r := runOS(t, root, []string{"fmt", "app/ext.rb"}, "", mutate)
	if r.code != 2 || !strings.Contains(r.stderr, "external symlink") {
		t.Fatalf("external symlink write = %+v", r)
	}
	if b, _ := os.ReadFile(outside); string(b) != "old\n" {
		t.Fatalf("external target modified: %q", b)
	}
	r = runOS(t, root, []string{"fmt", "app/link.rb"}, "", mutate)
	if r.code != 0 {
		t.Fatalf("in-scope symlink fmt = %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "app", "real.rb")); string(b) != "old\nX" {
		t.Fatalf("in-scope target content = %q", b)
	}
	li, err := os.Lstat(filepath.Join(root, "app", "link.rb"))
	if err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("in-scope symlink replaced: %v %v", li, err)
	}
	if runtime.GOOS != "windows" {
		ti, _ := os.Stat(filepath.Join(root, "app", "real.rb"))
		if ti.Mode().Perm() != 0o640 {
			t.Fatalf("target mode = %o, want 0640", ti.Mode().Perm())
		}
	}
	// lint --fix refuses to write through an explicit external symlink.
	symlinkAnalyzer := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		d := diag.Diagnostic{
			Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}},
			Severity: diag.SeverityWarning, Code: "correctness/unused-local", Message: "fix", Provider: "lint",
			Fix: &diag.Fix{Applicability: "safe", Title: "fix", Edits: []diag.FixEdit{{Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 4}}, NewText: "NEW"}}},
		}
		return []diag.Diagnostic{d}, nil
	})
	r = runOS(t, root, []string{"lint", "--fix", "app/ext.rb"}, "", func(o *RunOptions) { o.Analyzer = symlinkAnalyzer })
	if r.code != 2 || !strings.Contains(r.stderr, "external symlink") {
		t.Fatalf("lint --fix external symlink = %+v", r)
	}
	if b, _ := os.ReadFile(outside); string(b) != "old\n" {
		t.Fatalf("lint --fix modified external target: %q", b)
	}
}

func TestSymlinkedAncestorsBlockedForTargetsGlobsAndWrites(t *testing.T) {
	root := t.TempDir()
	writeOSFile(t, root, "app/main.rb", "puts 1\n", 0o644)
	outside := t.TempDir()
	writeOSFile(t, outside, "sub/leak.rb", "old\n", 0o644)
	if err := os.Symlink(outside, filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if r := runOS(t, root, []string{"lint", "--format", "json", "alias/sub"}, "", nil); r.code != 2 || !strings.Contains(r.stderr, "directory symlink") {
		t.Fatalf("lint through symlinked ancestor = %+v", r)
	}
	if r := runOS(t, root, []string{"lint", "--format", "json", "alias/sub/*.rb"}, "", nil); r.code != 2 || !strings.Contains(r.stderr, "directory symlink") {
		t.Fatalf("glob through symlinked ancestor = %+v", r)
	}
	r := runOS(t, root, []string{"fmt", "alias/sub/leak.rb"}, "", func(o *RunOptions) { o.Formatter = appendXFormatter{} })
	if r.code != 2 || !strings.Contains(r.stderr, "directory symlink") {
		t.Fatalf("fmt through symlinked ancestor = %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "sub", "leak.rb")); string(b) != "old\n" {
		t.Fatalf("write escaped scope through symlinked ancestor: %q", b)
	}
}

func TestRootNamedBuiltinExcludedDirectoryIsAllowed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "build")
	writeOSFile(t, root, "app/main.rb", "puts 1\n", 0o644)
	if r := runOS(t, root, []string{"lint", "--format", "json"}, "", nil); r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("no-operand root named build = %+v", r)
	}
	if r := runOS(t, root, []string{"lint", "--format", "json", "."}, "", nil); r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("explicit . root named build = %+v", r)
	}
}

func TestSymlinkedProjectRootAncestorKeepsInScopeConfigValid(t *testing.T) {
	realRoot := t.TempDir()
	writeOSFile(t, realRoot, "mygame/app/main.rb", "puts 1\n", 0o644)
	writeOSFile(t, realRoot, "shared.toml", "schema-version = 1\n", 0o644)
	if err := os.Symlink(filepath.Join(realRoot, "shared.toml"), filepath.Join(realRoot, "zilant.toml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(realRoot, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	r := runOS(t, alias, []string{"doctor"}, "", nil)
	if r.code != 0 || !strings.Contains(r.stdout, "config: zilant.toml") || !strings.Contains(r.stdout, "status: ok") {
		t.Fatalf("symlinked project root doctor = %+v\n%s", r, r.stdout)
	}
	if r := runOS(t, alias, []string{"lint", "--format", "json"}, "", nil); r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("symlinked project root lint = %+v", r)
	}
	for _, args := range [][]string{
		{"lint", "--format", "json", "."},
		{"lint", "--format", "json", "**/*.rb"},
		{"fmt", "--check", "."},
	} {
		if r := runOS(t, alias, args, "", nil); r.code != 0 {
			t.Fatalf("symlinked project root %v = %+v", args, r)
		}
	}
	if r := runOS(t, filepath.Join(alias, "mygame"), []string{"lint", "--format", "json", ".."}, "", nil); r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("symlinked project root parent operand = %+v", r)
	}
}

func TestImplicitSymlinkDedupeUnderSymlinkedProjectRoot(t *testing.T) {
	realRoot := t.TempDir()
	writeOSFile(t, realRoot, "app/main.rb", "puts 1\n", 0o644)
	writeOSFile(t, realRoot, "app/real.rb", "puts 2\n", 0o644)
	if err := os.Symlink(filepath.Join(realRoot, "app", "real.rb"), filepath.Join(realRoot, "app", "link.rb")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(realRoot, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	r := runOS(t, alias, []string{"lint", "--format", "json"}, "", nil)
	if r.code != 0 || !strings.Contains(r.stdout, `"files":2`) {
		t.Fatalf("symlink dedupe under symlinked root = %+v", r)
	}
}

func TestOutOfCwdSymlinkedAncestorTargetsRejected(t *testing.T) {
	base := t.TempDir()
	cwd := filepath.Join(base, "sub")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	writeOSFile(t, outside, "sub/leak.rb", "old\n", 0o644)
	if err := os.Symlink(outside, filepath.Join(base, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if r := runOS(t, cwd, []string{"lint", "--format", "json", "../alias/sub"}, "", nil); r.code != 2 || !strings.Contains(r.stderr, "directory symlink") {
		t.Fatalf("out-of-cwd dir target = %+v", r)
	}
	if r := runOS(t, cwd, []string{"lint", "--format", "json", "../alias/sub/*.rb"}, "", nil); r.code != 2 || !strings.Contains(r.stderr, "directory symlink") {
		t.Fatalf("out-of-cwd glob target = %+v", r)
	}
	r := runOS(t, cwd, []string{"fmt", "../alias/sub/leak.rb"}, "", func(o *RunOptions) { o.Formatter = appendXFormatter{} })
	if r.code != 2 || !strings.Contains(r.stderr, "directory symlink") {
		t.Fatalf("out-of-cwd fmt target = %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "sub", "leak.rb")); string(b) != "old\n" {
		t.Fatalf("out-of-cwd write escaped scope: %q", b)
	}
}
