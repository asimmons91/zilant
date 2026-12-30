package diff

import (
	"strings"
	"testing"
)

func stripANSI(s string) string {
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			return s
		}
		j := strings.IndexByte(s[i:], 'm')
		if j < 0 {
			return s
		}
		s = s[:i] + s[i+j+1:]
	}
}

func TestUnifiedHeadersHunksContextAndNoNewline(t *testing.T) {
	if out := PlainUnified([]byte("a\n"), []byte("a\n"), "a.rb"); out != "" {
		t.Fatalf("equal diff should be empty: %q", out)
	}
	old := []byte("l1\nl2\nl3\nl4\nl5\nold\nl7\nl8\nl9\nl10\nl11\nl12\nl13\n")
	new := []byte("l1\nl2\nl3\nl4\nl5\nnew\nl7\nl8\nl9\nl10\nl11\nl12\nl13\n")
	out := PlainUnified(old, new, "app/x.rb")
	if !strings.HasPrefix(out, "--- a/app/x.rb\n+++ b/app/x.rb\n@@ -3,7 +3,7 @@\n") {
		t.Fatalf("diff header/context = %q", out)
	}
	if !strings.Contains(out, " l3\n l4\n l5\n-old\n+new\n l7\n l8\n l9\n") {
		t.Fatalf("diff body = %q", out)
	}
	if strings.Contains(out, "|") || strings.Contains(out, "diff --git") || strings.Contains(out, "index ") {
		t.Fatalf("unexpected non-deterministic header metadata: %q", out)
	}
	// No final newline marker.
	noNL := PlainUnified([]byte("a\nb"), []byte("a\nb\n"), "f")
	if !strings.Contains(noNL, "\\ No newline at end of file\n") {
		t.Fatalf("missing no-newline marker: %q", noNL)
	}
	// CRLF framing stays LF-only and CRLF-only change still produces diff.
	crlf := PlainUnified([]byte("a\r\nb\r\n"), []byte("a\nb\n"), "crlf.rb")
	if strings.Contains(crlf, "\r") {
		t.Fatalf("diff output contains CR: %q", crlf)
	}
	if !strings.Contains(crlf, "-a\n-b\n+a\n+b\n") {
		t.Fatalf("CRLF diff body = %q", crlf)
	}
	// BOM difference represented.
	bom := PlainUnified([]byte("a\n"), []byte("\xef\xbb\xbfa\n"), "bom.rb")
	if !strings.Contains(bom, "-a\n+\xef\xbb\xbfa\n") {
		t.Fatalf("BOM diff = %q", bom)
	}
	// Insertion/deletion counts and zero-count hunk starts.
	ins := PlainUnified(nil, []byte("new\n"), "new.rb")
	if !strings.Contains(ins, "@@ -0,0 +1,1 @@\n+new\n") {
		t.Fatalf("insertion hunk = %q", ins)
	}
	del := PlainUnified([]byte("old\n"), nil, "old.rb")
	if !strings.Contains(del, "@@ -1,1 +0,0 @@\n-old\n") {
		t.Fatalf("deletion hunk = %q", del)
	}
	// Deterministic.
	if PlainUnified(old, new, "app/x.rb") != out {
		t.Fatal("non-deterministic diff")
	}
}

func TestUnifiedColorRoles(t *testing.T) {
	old := []byte("keep\nold\n")
	new := []byte("keep\nnew\n")
	plain := PlainUnified(old, new, "a.rb")
	colored := Unified(old, new, "a.rb", Palette{Enabled: true})
	if !strings.Contains(colored, "\x1b[1m--- a/a.rb\x1b[0m") || !strings.Contains(colored, "\x1b[36m@@") || !strings.Contains(colored, "\x1b[31m-old\x1b[0m") || !strings.Contains(colored, "\x1b[32m+new\x1b[0m") {
		t.Fatalf("colored diff = %q", colored)
	}
	if strings.Contains(plain, "\x1b[") {
		t.Fatal("plain diff has ANSI")
	}
	if stripANSI(colored) != plain {
		t.Fatalf("stripped color differs:\n%q\n%q", stripANSI(colored), plain)
	}
}
