package typecheck

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/parser"
)

func fuzzSeedCorpusFiles(t testing.TB) [][]byte {
	t.Helper()
	root := filepath.Join("..", "..", "testdata", "fixtures", "f15")
	var paths []string
	if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".rb" || ext == ".rbs" {
			paths = append(paths, p)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk F15 fixtures: %v", err)
	}
	sort.Strings(paths)
	var seeds [][]byte
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read seed %s: %v", p, err)
		}
		if len(b) <= 32<<10 {
			seeds = append(seeds, b)
		}
	}
	return seeds
}

type stepCancelContext struct {
	calls int
	at    int
}

func (c *stepCancelContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *stepCancelContext) Done() <-chan struct{}       { return nil }
func (c *stepCancelContext) Value(any) any               { return nil }
func (c *stepCancelContext) Err() error {
	c.calls++
	if c.calls >= c.at {
		return context.Canceled
	}
	return nil
}

func FuzzTypeCheck(f *testing.F) {
	f.Add([]byte("x = 1\n"))
	f.Add([]byte("# @rbs (Integer) -> String\ndef f(x)\n  x\nend\n"))
	f.Add([]byte("class A\n  def x\n    send(:y)\n  end\nend\n"))
	f.Add([]byte("class A\n  # @rbs () -> Integer\n  def bad\n    \"x\"\n  end\nend\n"))
	// Malformed/encoding/deep/dynamic seeds plus the committed F15 corpus.
	f.Add([]byte("class Broken\n  def x\n"))
	f.Add([]byte("# @rbs (malformed\nclass A\n  def x; end\nend\n"))
	f.Add([]byte{0xef, 0xbb, 0xbf, 'x', ' ', '=', ' ', '1', '\r', '\n'})
	f.Add([]byte{'#', ' ', 0xff, '\n'})
	f.Add([]byte(strings.Repeat("if true\n", 200)))
	f.Add([]byte("class A\n  def x(v)\n    v.send(:anything)\n    eval(\"1\")\n    public_send(:x)\n  end\nend\n"))
	for _, seed := range fuzzSeedCorpusFiles(f) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		if len(src) > 32<<10 {
			return
		}
		ctx := context.Background()
		opts := Options{
			ProfileID: "dragonruby-7.25", SkipEmbeddedPacks: true,
			RubyFiles: []File{{Path: "f.rb", Content: src}},
			RBSFiles:  []File{{Path: "sig/f.rbs", Content: src}},
		}
		env, err := Build(ctx, opts)
		if err != nil {
			return
		}
		envDiags := env.Diagnostics()
		normEnv := diag.Normalize(envDiags)
		if len(normEnv) != len(envDiags) {
			t.Fatalf("environment diagnostics not normalized")
		}
		for _, d := range normEnv {
			checkFuzzDiag(t, d)
		}
		ds, err := Check(ctx, env, src, CheckOptions{Path: "f.rb"})
		if err != nil {
			t.Fatalf("Check returned unexpected error: %v", err)
		}
		norm := diag.Normalize(ds)
		if len(norm) != len(ds) {
			t.Fatalf("diagnostics not normalized")
		}
		for _, d := range norm {
			checkFuzzDiag(t, d)
			if d.Provider != "types" {
				t.Fatalf("checker emitted non-types provider %q", d.Provider)
			}
		}
		// Determinism: re-running the checker produces identical diagnostics.
		ds2, err := Check(ctx, env, src, CheckOptions{Path: "f.rb"})
		if err != nil {
			t.Fatalf("Check second run error: %v", err)
		}
		if !reflect.DeepEqual(diag.Normalize(ds2), norm) {
			t.Fatalf("checker diagnostics not deterministic:\n%+v\n%+v", norm, diag.Normalize(ds2))
		}
		// Malformed Ruby inputs never produce checker type diagnostics.
		if pres, perr := parser.Parse(ctx, src, parser.Options{}); perr == nil && !pres.FullyParsed && len(norm) != 0 {
			t.Fatalf("malformed Ruby emitted checker diagnostics: %+v", norm)
		}
		// Cancellation is propagated rather than swallowed.
		cctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := Check(cctx, env, src, CheckOptions{Path: "f.rb"}); err == nil {
			t.Fatalf("canceled Check returned nil error")
		}
		// Mid-run cancellation during environment construction returns an error.
		if _, err := Build(&stepCancelContext{at: 2}, opts); err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("mid-run canceled Build err=%v", err)
		}
		// Environment/file caps produce a deterministic partial environment with
		// only the limit diagnostic and no checker false positives.
		limitOpts := opts
		limitOpts.MaxFiles = 1
		limitEnv, lerr := Build(ctx, limitOpts)
		if lerr != nil {
			t.Fatalf("limit Build error: %v", lerr)
		}
		if !limitEnv.LimitExceeded() {
			t.Fatalf("MaxFiles=1 did not report limit exceeded")
		}
		hasLimit := false
		for _, d := range limitEnv.Diagnostics() {
			checkFuzzDiag(t, d)
			if d.Code == "rbs/limit-exceeded" {
				hasLimit = true
			}
			if d.Code == "rbs/unknown-name" {
				t.Fatalf("limit partial environment emitted resolution diagnostic: %+v", d)
			}
		}
		if !hasLimit {
			t.Fatalf("limit environment missing rbs/limit-exceeded")
		}
		if lds, err := Check(ctx, limitEnv, src, CheckOptions{Path: "f.rb"}); err != nil || len(lds) != 0 {
			t.Fatalf("limit environment Check = %+v err=%v", lds, err)
		}
	})
}

func checkFuzzDiag(t *testing.T, d diag.Diagnostic) {
	t.Helper()
	switch d.Provider {
	case "types", "rbs", "syntax":
	default:
		t.Fatalf("unexpected provider %q", d.Provider)
	}
	if d.Code == "" || !strings.HasPrefix(d.Code, d.Provider+"/") {
		t.Fatalf("unexpected diagnostic code/provider %q/%q", d.Provider, d.Code)
	}
	if d.Severity != diag.SeverityError && d.Severity != diag.SeverityWarning && d.Severity != diag.SeverityInfo && d.Severity != diag.SeverityHint {
		t.Fatalf("invalid severity %q", d.Severity)
	}
	r := d.Range
	if r.Start.Line < 1 || r.Start.Column < 1 || r.End.Line < r.Start.Line || r.StartOffset < 0 || r.EndOffset < r.StartOffset {
		t.Fatalf("invalid range: %+v", r)
	}
	if r.End.Line == r.Start.Line && r.End.Column < r.Start.Column {
		t.Fatalf("invalid range columns: %+v", r)
	}
}

func TestFuzzSeedInvariantsUnknownDynamicMalformed(t *testing.T) {
	dynamic := []string{
		"class A\n  def run(v)\n    v.send(:anything)\n    eval(\"1\")\n    public_send(:x)\n  end\nend\n",
		"Point = Data.define(:x, :y)\nPair = Struct.new(:a, :b)\n",
		"class Mystery < UnknownRuntimeBase\n  include UnknownRuntimeMixin\nend\n",
		"class A\n  def run(v)\n    method_missing(:x, 1)\n    const_get(:X)\n    instance_eval(\"1\")\n  end\nend\n",
	}
	for i, src := range dynamic {
		env, err := Build(context.Background(), Options{ProfileID: "dragonruby-7.25", RubyFiles: []File{{Path: "app.rb", Content: []byte(src)}}})
		if err != nil {
			t.Fatalf("dynamic seed %d Build: %v", i, err)
		}
		for _, d := range env.Diagnostics() {
			if d.Provider == "types" {
				t.Fatalf("dynamic seed %d environment types diag: %+v", i, d)
			}
		}
		ds, err := Check(context.Background(), env, []byte(src), CheckOptions{Path: "app.rb"})
		if err != nil {
			t.Fatalf("dynamic seed %d Check: %v", i, err)
		}
		if len(ds) != 0 {
			t.Fatalf("dynamic seed %d emitted type diagnostics: %+v", i, ds)
		}
	}
	malformed := []string{
		"class Broken\n  def x\n",
		"# @rbs (malformed\nclass A\n  def x; end\nend\n",
		"class A\n  def x\n    if true\n  end\nend\n",
	}
	for i, src := range malformed {
		env, err := Build(context.Background(), Options{ProfileID: "dragonruby-7.25", SkipEmbeddedPacks: true, RubyFiles: []File{{Path: "bad.rb", Content: []byte(src)}}})
		if err != nil {
			t.Fatalf("malformed seed %d Build: %v", i, err)
		}
		ds, err := Check(context.Background(), env, []byte(src), CheckOptions{Path: "bad.rb"})
		if err != nil {
			t.Fatalf("malformed seed %d Check: %v", i, err)
		}
		if len(ds) != 0 {
			t.Fatalf("malformed seed %d emitted checker diagnostics: %+v", i, ds)
		}
	}
}
