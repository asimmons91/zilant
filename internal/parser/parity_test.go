package parser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/syntax"
)

// TestParserEncodingParityMatrix runs the mandated encoding/position/recovery
// matrix on all platforms. Expected serialized hashes are verified byte-for-byte
// so OS newline/path/case/locale differences cannot change output.
func TestParserEncodingParityMatrix(t *testing.T) {
	matrix := []struct {
		name string
		src  []byte
		prof syntax.Profile
		opts Options
	}{
		{"empty", []byte(""), exactProfile(), Options{}},
		{"ascii_lf", []byte("puts 1\n"), exactProfile(), Options{}},
		{"bom_code", []byte("\xef\xbb\xbfputs 1\n"), exactProfile(), Options{}},
		{"bom_crlf", []byte("\xef\xbb\xbfx = 1\r\n"), exactProfile(), Options{}},
		{"crlf_lf_mix", []byte("a = 1\r\nb = 2\nc = 3\r\n"), exactProfile(), Options{}},
		{"standalone_cr", []byte("x\r=\r1\r\n"), exactProfile(), Options{}},
		{"shebang_magic", []byte("#!/usr/bin/env ruby\n# coding: UTF-8\nputs 1\n"), exactProfile(), Options{}},
		{"magic_warning", []byte("# encoding: Shift_JIS\nputs 1\n"), exactProfile(), Options{}},
		{"unicodes", []byte("# comment é 😀\nπ = \"héllo 😀\"\n"), exactProfile(), Options{}},
		{"tab_columns", []byte("\t\tx = \"😀\"\n"), exactProfile(), Options{}},
		{"invalid_start", []byte("\xff"), exactProfile(), Options{}},
		{"invalid_mid", []byte("ok\n\xff\n"), exactProfile(), Options{}},
		{"invalid_after_bom", []byte("\xef\xbb\xbfok\xff"), exactProfile(), Options{}},
		{"recovery_missing_end", []byte("def f\n  1\n"), exactProfile(), Options{}},
		{"recovery_unterminated", []byte("x = \"oops\n"), exactProfile(), Options{}},
		{"unsupported_exact", []byte("h = { key: }\n"), exactProfile(), Options{}},
		{"unsupported_fallback", []byte("h = { key: }\n"), fallbackProfile(), Options{}},
		{"limit_depth", []byte(strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40)), exactProfile(), Options{MaxNestingDepth: 16}},
		{"limit_input", []byte("1234567890"), exactProfile(), Options{MaxInputBytes: 4}},
	}
	expected := map[string]string{
		"empty":                 "40e4a1e905dcc3da105da27486b056c3b1f6869d462329a6a97539b87c29b931",
		"ascii_lf":              "1e79e0d151ca8031b45e8e2f445cac1567f8d33f94dfbbd333f5dfef436353f2",
		"bom_code":              "a8cbdb9e06d090e06714597893756b41d2f322ae5873070c2468250fdb975023",
		"bom_crlf":              "d5b11eb12a14f480b97ea5f5955b58e0a8ab2054839e3084ca8ae34b7fbae1c3",
		"crlf_lf_mix":           "e533c38d43ba6ee38b80f6d3ea2114c4f63e809eff0df381d691f45ae872f70c",
		"standalone_cr":         "fe136b12868a34b66cdbb5b845abdd782b4d22e97bdc4a050acb934ca105fd0c",
		"shebang_magic":         "ec5b653879afe10a4fdb291abb6b007a7bacc6b5c1e849fa4086f18ed7ba889f",
		"magic_warning":         "00d4bbfbe8c925fe2af545f25325580c72a3904ffa59f4f9c920095f5bc44d35",
		"unicodes":              "a86d5e3ecc9d2b5ac60e3c7c71e6c0184000f177436e8cda1c3000ab0b5db190",
		"tab_columns":           "57f7efd1f7e930840dfed432cdeca16ed5c292bc777b699976bb211eef1c683a",
		"invalid_start":         "43019f5b59fc65b19bdb406836b4d22f2b6a900887d673e991fac95894090ffe",
		"invalid_mid":           "0737ecd1c24406ae51b87aa236f46af8ebed6ddd47bdc740992f430b046af67b",
		"invalid_after_bom":     "a9e47d80a6fbb3be5c2938134495941d1280479b991ee631f3baa30baa6197e8",
		"recovery_missing_end":  "7721366287d7dc08b670cf2c9d0c9b4db28e445401dfd5f48a51eb1f38d3d14d",
		"recovery_unterminated": "306b7998f03758ac91a5e2c3c605426a6e510bbcbca7ebe3908d504767dd5662",
		"unsupported_exact":     "10f65ee2d63a5d5086a6290d341c27a7fc3fb10ba24b9b295e1f8af6c04c05dc",
		"unsupported_fallback":  "774df04c8c446eb61fd2340e8721117f6a3b212afd42601eef3eeae17cd3fd77",
		"limit_depth":           "ba9c5b15f62fa554e80d0c2a1632a5c39506ee426cf821a159571fb820bd3351",
		"limit_input":           "61ec8df96f9b2b91708975a85610ae35b13188c168c57d8f739aff231b58de21",
	}
	for _, tc := range matrix {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.Profile = tc.prof
			res1, err := Parse(context.Background(), tc.src, opts)
			if err != nil {
				t.Fatal(err)
			}
			res2, err := Parse(context.Background(), tc.src, opts)
			if err != nil {
				t.Fatal(err)
			}
			b1, err := res1.SerializeJSON(true)
			if err != nil {
				t.Fatal(err)
			}
			b2, err := res2.SerializeJSON(true)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(b1, b2) {
				t.Fatal("serialized output differs between runs")
			}
			if bytes.Contains(b1, []byte("\r")) || !bytes.HasSuffix(b1, []byte("\n")) {
				t.Fatal("serialized output must be LF-clean with trailing newline")
			}
			if res1.Tree.Reconstruct() != string(tc.src) {
				t.Fatal("lossless reconstruction invariant failed")
			}
			sum := sha256.Sum256(b1)
			h := hex.EncodeToString(sum[:])
			if want := expected[tc.name]; want != "" && h != want {
				t.Fatalf("parity hash mismatch for %s: got %s want %s", tc.name, h, want)
			}
		})
	}
	// Explicit BOM/CRLF/magic warning range checks (platform independent).
	res, err := Parse(context.Background(), []byte("# encoding: Shift_JIS\r\nputs 1\r\n"), Options{Profile: exactProfile()})
	if err != nil || !res.FullyParsed || len(res.Diagnostics) != 1 {
		t.Fatalf("magic warn parse = %+v %v", res, err)
	}
	d := res.Diagnostics[0]
	if d.Code != "syntax/non-utf8-encoding-declaration" || d.Range.Start.Line != 1 || d.Range.Start.Column != 1 || d.Range.End.Line != 1 || d.Range.End.Column != 22 {
		t.Fatalf("magic warning range = %+v", d)
	}
	res, err = Parse(context.Background(), []byte("\xef\xbb\xbfok\r\n\xff"), Options{Profile: exactProfile()})
	if err != nil || len(res.Diagnostics) != 1 {
		t.Fatalf("bom invalid parse = %+v %v", res, err)
	}
	d = res.Diagnostics[0]
	if d.Range.Start.Line != 2 || d.Range.Start.Column != 1 || d.Range.End.Column != 2 || d.Range.StartOffset != 7 || d.Range.EndOffset != 8 {
		t.Fatalf("BOM invalid UTF8 range = %+v", d)
	}
	// Ensure no host paths or non-deterministic map data appear.
	for _, probe := range []string{os.Getenv("PWD"), "/home/", "C:\\"} {
		if probe != "" && strings.Contains(string(mustSerialize(t, []byte("puts 1\n"))), probe) {
			t.Fatalf("serialized output leaked host path %q", probe)
		}
	}
}

func mustSerialize(t *testing.T, src []byte) []byte {
	t.Helper()
	res, err := Parse(context.Background(), src, Options{Profile: exactProfile()})
	if err != nil {
		t.Fatal(err)
	}
	b, err := res.SerializeJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
