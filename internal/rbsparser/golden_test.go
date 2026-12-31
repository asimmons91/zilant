package rbsparser

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/golden"
)

func TestParserGoldens(t *testing.T) {
	cases := []struct {
		name string
		src  string
		opts Options
	}{
		{"basic_class.json", "# leading comment\nclass Player[T] < Entity\n  @name: String\n  def initialize: (String name) -> void\n  attr_reader name: String\nend\n", Options{}},
		{"types_and_methods.json", "type list[out T] = [T, list[T]] | nil\ntype record = { id: Integer, name: String? }\nclass Foo\n  def map: [X] (Integer) { (String) -> X } -> Array[X]\n  def overloaded: (Integer) -> String\n                 | ...\nend\n", Options{}},
		{"annotations_comments.json", "# header comment\n%a{meta}\nclass Annotated\n  %a(meta)\n  def value: %a{inner} () -> Integer\nend\n", Options{}},
		{"alias_use_module.json", "use RBS::Namespace, RBS::AST::*\nmodule Mixin[A] : _Each[A]\n  include _Each[A]\nend\nmodule Alias = Kernel\nclass ArrayAlias = Array\nCONST: String\n$global: Integer\n", Options{}},
		{"bom_crlf.json", "\xef\xbb\xbf# CRLF fixture\r\nclass Crlf\r\n  def value: () -> String\r\nend\r\n", Options{}},
		{"recovery_missing_end.json", "class Broken\n  def value: () -> String\n", Options{}},
		{"recovery_unterminated.json", "type broken = \"unterminated\n", Options{}},
		{"limit_exceeded.json", "type x = " + strings.Repeat("(", 12) + "Integer" + strings.Repeat(")", 12) + "\n", Options{MaxNestingDepth: 4}},
		{"invalid_utf8.json", "\xef\xbb\xbfok\n\xff", Options{}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			res, err := Parse(context.Background(), []byte(tc.src), tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			if res.Tree == nil || res.Tree.Reconstruct() != tc.src {
				t.Fatal("golden source not lossless")
			}
			got, err := res.SerializeJSON(true)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("..", "..", "testdata", "goldens", "rbs", tc.name)
			golden.Assert(t, path, got)
		})
	}
}

func TestGoldenSerializationVersionAndDeterminism(t *testing.T) {
	res := parseRBS(t, "class A\n  def x: (Integer) -> String\nend\n", Options{})
	a, err := res.SerializeJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := res.SerializeJSON(true)
	if err != nil || string(a) != string(b) {
		t.Fatalf("serializer nondeterministic: %v", err)
	}
	if !strings.Contains(string(a), `"serializerVersion": 1`) || !strings.Contains(string(a), `"schemaVersion": 1`) {
		t.Fatal("serializer version fields missing")
	}
	if res.Tree.Root == nil || len(res.Tree.Tokens) == 0 {
		t.Fatal("CST/tokens missing")
	}
}
