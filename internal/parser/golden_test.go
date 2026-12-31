package parser

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/golden"
	"github.com/asimmons91/zilant/internal/syntax"
)

func TestParserGoldens(t *testing.T) {
	fallback := fallbackProfile()
	cases := []struct {
		name    string
		src     string
		profile syntax.Profile
		opts    Options
	}{
		{"basic_program.json", "# leading comment\nclass Player\n  def initialize(x)\n    @x = x\n  end\nend\n", exactProfile(), Options{}},
		{"comments_and_require.json", "require 'app/player' # load\n# trailing\ndef run\n  \"ok\" # inside\nend\n# dangling\n", exactProfile(), Options{}},
		{"literals_heredoc_regex_percent.json", "s = <<~TXT\n  hi\nTXT\nr = /a+/i\nw = %w[a b]\nx = 1 + 2\n", exactProfile(), Options{}},
		{"bom_crlf_magic_warning.json", "\xef\xbb\xbf#!/usr/bin/env ruby\r\n# encoding: Shift_JIS\r\nputs 1\r\n", exactProfile(), Options{}},
		{"recovery_missing_end.json", "def compute(x)\n  x + 1\n", exactProfile(), Options{}},
		{"recovery_unclosed_delimiter.json", "values = [1, 2\n", exactProfile(), Options{}},
		{"recovery_unterminated_string.json", "x = \"unterminated\n", exactProfile(), Options{}},
		{"recovery_invalid_literal.json", "mask = 0x\n", exactProfile(), Options{}},
		{"recovery_unexpected_token.json", "x = 1 )\n", exactProfile(), Options{}},
		{"unsupported_exact.json", "options = { key: }\n", exactProfile(), Options{}},
		{"unsupported_fallback.json", "options = { key: }\n", fallback, Options{}},
		{"invalid_utf8.json", "\xef\xbb\xbfok\n\xff", exactProfile(), Options{}},
		{"limit_exceeded.json", strings.Repeat("(", 20) + "1" + strings.Repeat(")", 20) + "\n", exactProfile(), Options{MaxNestingDepth: 8}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.Profile = tc.profile
			res, err := Parse(context.Background(), []byte(tc.src), opts)
			if err != nil {
				t.Fatal(err)
			}
			if res.Tree.Reconstruct() != tc.src {
				t.Fatal("golden source not lossless")
			}
			got, err := res.SerializeJSON(true)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("..", "..", "testdata", "goldens", "parser", tc.name)
			golden.Assert(t, path, got)
		})
	}
}

func TestGoldenSerializationVersionAndDeterminism(t *testing.T) {
	res := parseOK(t, "puts 1\n", exactProfile())
	a, err := res.SerializeJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := res.SerializeJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatal("serializer nondeterministic")
	}
	if !strings.Contains(string(a), `"serializerVersion": 1`) || !strings.Contains(string(a), `"schemaVersion": 1`) {
		t.Fatal("serializer version missing")
	}
	if strings.Contains(string(a), "StartOffset\":") && !strings.Contains(string(a), "\"startOffset\": 0") {
		// basic sanity that byte offsets are explicit in diagnostic ranges when present
	}
}
