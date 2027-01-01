package typecheck

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/fixtures"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/rbstypes"
)

type corpusFile struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Ruby         []string `json:"ruby"`
	RBS          []string `json:"rbs"`
	TypeSeverity string   `json:"typeSeverity"`
	Features     []string `json:"features"`
	Target       string   `json:"target,omitempty"`
	Expected     []struct {
		Path      string `json:"path"`
		Provider  string `json:"provider"`
		Code      string `json:"code"`
		Severity  string `json:"severity"`
		Line      int    `json:"line,omitempty"`
		Column    int    `json:"column,omitempty"`
		EndLine   int    `json:"endLine,omitempty"`
		EndColumn int    `json:"endColumn,omitempty"`
	} `json:"expected"`
}

type corpusDoc struct {
	SchemaVersion int          `json:"schemaVersion"`
	ProfileID     string       `json:"profileId"`
	Fixtures      []corpusFile `json:"fixtures"`
}

func fixtureRootF15() string { return filepath.Join("..", "..", "testdata", "fixtures", "f15") }

func TestF15CorpusExpectationsAndFalsePositiveGate(t *testing.T) {
	root := fixtureRootF15()
	if _, err := fixtures.ValidateManifest(root, filepath.Join(root, "manifest.yaml")); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc corpusDoc
	if err := metadata.DecodeStrict(raw, &doc, false); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 1 || doc.ProfileID != "dragonruby-7.25" || len(doc.Fixtures) == 0 {
		t.Fatalf("corpus metadata = %+v", doc)
	}
	for _, fx := range doc.Fixtures {
		t.Run(fx.ID, func(t *testing.T) {
			var rubyFiles, rbsFiles []File
			for _, rel := range fx.Ruby {
				b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
				if err != nil {
					t.Fatal(err)
				}
				rubyFiles = append(rubyFiles, File{Path: rel, Content: b})
			}
			for _, rel := range fx.RBS {
				b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
				if err != nil {
					t.Fatal(err)
				}
				rbsFiles = append(rbsFiles, File{Path: rel, Content: b})
			}
			env, err := Build(context.Background(), Options{
				ProfileID: doc.ProfileID, RBSFiles: rbsFiles, RubyFiles: rubyFiles,
			})
			if err != nil {
				t.Fatal(err)
			}
			var got []diag.Diagnostic
			for _, d := range env.Diagnostics() {
				got = append(got, d)
			}
			if fx.TypeSeverity != "off" && fx.TypeSeverity != "" {
				sev, ok := diag.ValidSeverity(fx.TypeSeverity)
				if !ok {
					t.Fatalf("invalid severity %q", fx.TypeSeverity)
				}
				targets := fx.Ruby
				if fx.Target != "" {
					targets = []string{fx.Target}
				}
				for _, rel := range targets {
					b, rerr := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
					if rerr != nil {
						t.Fatal(rerr)
					}
					ds, cerr := Check(context.Background(), env, b, CheckOptions{Path: rel, Severity: sev})
					if cerr != nil {
						t.Fatal(cerr)
					}
					got = append(got, ds...)
				}
			}
			got = diag.Normalize(got)
			if len(fx.Expected) == 0 {
				if len(got) != 0 {
					for _, d := range got {
						t.Errorf("accepted fixture emitted unexpected diagnostic: %s:%d:%d %s %s %s", d.Path, d.Range.Start.Line, d.Range.Start.Column, d.Provider, d.Code, d.Message)
					}
				}
				return
			}
			if len(got) != len(fx.Expected) {
				t.Errorf("diagnostic count mismatch: got %d expected %d: %+v", len(got), len(fx.Expected), summarize(got))
			}
			used := make([]bool, len(got))
			for _, exp := range fx.Expected {
				if exp.Line <= 0 || exp.Column <= 0 || exp.EndLine <= 0 || exp.EndColumn <= 0 {
					t.Fatalf("expected diagnostic lacks exact range: %+v", exp)
				}
				found := -1
				for i, d := range got {
					if used[i] {
						continue
					}
					if d.Path == exp.Path && d.Provider == exp.Provider && d.Code == exp.Code && string(d.Severity) == exp.Severity &&
						d.Range.Start.Line == exp.Line && d.Range.Start.Column == exp.Column &&
						d.Range.End.Line == exp.EndLine && d.Range.End.Column == exp.EndColumn {
						found = i
						break
					}
				}
				if found < 0 {
					t.Errorf("missing expected %s/%s on %s %d:%d-%d:%d (%s); got %+v", exp.Provider, exp.Code, exp.Path, exp.Line, exp.Column, exp.EndLine, exp.EndColumn, exp.Severity, summarizeDetailed(got))
					continue
				}
				used[found] = true
			}
			for i, d := range got {
				if !used[i] {
					t.Errorf("unexpected/unmatched diagnostic: %s:%d:%d-%d:%d %s %s %s %s", d.Path, d.Range.Start.Line, d.Range.Start.Column, d.Range.End.Line, d.Range.End.Column, d.Provider, d.Code, d.Severity, d.Message)
				}
			}
		})
	}
}

func summarize(ds []diag.Diagnostic) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Path+":"+d.Provider+"/"+d.Code+"("+string(d.Severity)+")")
	}
	sort.Strings(out)
	return out
}

func summarizeDetailed(ds []diag.Diagnostic) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Path+":"+d.Provider+"/"+d.Code+"("+string(d.Severity)+")@"+
			fmt.Sprintf("%d:%d-%d:%d", d.Range.Start.Line, d.Range.Start.Column, d.Range.End.Line, d.Range.End.Column))
	}
	sort.Strings(out)
	return out
}

func TestTypeModelCompatibilityAndUnknownDominance(t *testing.T) {
	if ok, known := rbstypes.Compatible(rbstypes.Named("String"), rbstypes.Named("Integer"), nil); !known || ok {
		t.Fatalf("String vs Integer = %v/%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.Named("Numeric"), rbstypes.Named("Integer"), nil); !known || !ok {
		t.Fatalf("Numeric expected Integer = %v/%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.Named("String"), rbstypes.UnknownType(), nil); !ok || known {
		t.Fatalf("unknown dominance = %v/%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.BaseType("untyped"), rbstypes.Named("Integer"), nil); !ok || known {
		t.Fatalf("untyped dominance = %v/%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.OptionalType(rbstypes.Named("String")), rbstypes.BaseType("nil"), nil); !known || !ok {
		t.Fatalf("optional nil = %v/%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.BaseType("top"), rbstypes.Named("Integer"), nil); !known || !ok {
		t.Fatalf("top = %v/%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.Named("Integer"), rbstypes.BaseType("bot"), nil); !known || !ok {
		t.Fatalf("bot = %v/%v", ok, known)
	}
	// Union actual must have every member compatible with expected.
	u := rbstypes.UnionType(rbstypes.Named("Integer"), rbstypes.Named("String"))
	if ok, known := rbstypes.Compatible(rbstypes.Named("Integer"), u, nil); !known || ok {
		t.Fatalf("actual union Integer|String to Integer = %v/%v", ok, known)
	}
	if ok, known := rbstypes.Compatible(rbstypes.Named("Object"), u, nil); !known || !ok {
		t.Fatalf("actual union to Object = %v/%v", ok, known)
	}
	if rbstypes.Named("String").Render() != "String" || rbstypes.UnknownType().Render() != "untyped" {
		t.Fatalf("render mismatch")
	}
}

func TestEnvironmentLayersPrecedenceReopenMixinUseAndLimits(t *testing.T) {
	env, err := Build(context.Background(), Options{
		ProfileID: "dragonruby-7.25",
		RBSFiles: []File{{Path: "sig/app.rbs", Content: []byte(`
class Base
  def greet: (String) -> String
end

module Mixin
  def mixed: () -> Integer
end

class Child < Base
  include Mixin
  def greet: (Integer) -> Integer
end
`)}},
		RubyFiles: []File{{Path: "app/app.rb", Content: []byte(`
class Child
  # @rbs (String) -> String
  def greet(name)
    name
  end
end
`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Inline annotation overrides project RBS silently.
	if m := env.LookupMethod("Child", "greet", "instance-method"); m == nil || m.Layer != "inline" {
		t.Fatalf("inline precedence method = %+v", m)
	}
	// Mixin method resolves through include.
	if m := env.LookupMethod("Child", "mixed", "instance-method"); m == nil || m.Owner != "Mixin" {
		t.Fatalf("mixin method = %+v", m)
	}
	// Unknown name in project RBS.
	env2, err := Build(context.Background(), Options{
		ProfileID: "dragonruby-7.25",
		RBSFiles:  []File{{Path: "sig/bad.rbs", Content: []byte("class X\n  def x: () -> MissingThing\nend\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range env2.Diagnostics() {
		if d.Code == "rbs/unknown-name" && d.Provider == "rbs" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected rbs/unknown-name, got %+v", env2.Diagnostics())
	}
	// Deterministic order independence.
	a, err := Build(context.Background(), Options{ProfileID: "dragonruby-7.25", RBSFiles: []File{
		{Path: "sig/a.rbs", Content: []byte("class A\n  type t = String\nend\nclass B\n  type u = Integer\nend\n")},
		{Path: "sig/b.rbs", Content: []byte("class C\n  type v = Symbol\nend\n")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(context.Background(), Options{ProfileID: "dragonruby-7.25", RBSFiles: []File{
		{Path: "sig/b.rbs", Content: []byte("class C\n  type v = Symbol\nend\n")},
		{Path: "sig/a.rbs", Content: []byte("class A\n  type t = String\nend\nclass B\n  type u = Integer\nend\n")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Coverage().Classes != b.Coverage().Classes || a.Coverage().Methods != b.Coverage().Methods || a.Coverage().TypeAliases != b.Coverage().TypeAliases {
		t.Fatalf("order-dependent coverage: %+v vs %+v", a.Coverage(), b.Coverage())
	}
	// Limits return partial environment with rbs/limit-exceeded.
	lim, err := Build(context.Background(), Options{ProfileID: "dragonruby-7.25", MaxFiles: 1, RBSFiles: []File{
		{Path: "sig/a.rbs", Content: []byte("class A\nend\n")},
		{Path: "sig/b.rbs", Content: []byte("class B\nend\n")},
	}})
	if err != nil || !lim.LimitExceeded() {
		t.Fatalf("limit env = %+v err=%v", lim, err)
	}
	found = false
	for _, d := range lim.Diagnostics() {
		if d.Code == "rbs/limit-exceeded" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing rbs/limit-exceeded")
	}
	// Cancellation is prompt and a Go error.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(ctx, Options{ProfileID: "dragonruby-7.25"}); err == nil {
		t.Fatal("canceled build returned nil error")
	}
}

func TestEnvironmentDuplicateAndConflictDiagnostics(t *testing.T) {
	env, err := Build(context.Background(), Options{ProfileID: "dragonruby-7.25", RBSFiles: []File{
		{Path: "sig/a.rbs", Content: []byte("class C\n  def m: (String) -> String\nend\ntype x = String\n")},
		{Path: "sig/b.rbs", Content: []byte("class C\n  def m: (Integer) -> Integer\nend\ntype x = String\n")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	hasConflict, hasDup := false, false
	for _, d := range env.Diagnostics() {
		if d.Code == "rbs/conflicting-declaration" {
			hasConflict = true
		}
		if d.Code == "rbs/duplicate-declaration" {
			hasDup = true
		}
	}
	if !hasConflict || !hasDup {
		t.Fatalf("diagnostics conflict=%v duplicate=%v: %+v", hasConflict, hasDup, env.Diagnostics())
	}
	if m := env.LookupMethod("C", "m", "instance-method"); m != nil && !m.Sig.UntypedArgs {
		t.Fatalf("conflicting method should be conservative unknown: %+v", m.Sig)
	}
}
