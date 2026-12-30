package formatio

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInspectAndLineEndingHelpers(t *testing.T) {
	st := Inspect([]byte("\xef\xbb\xbfa\r\nb\n"))
	if !st.BOM || st.LineEnding != "crlf" || !st.FinalNewline {
		t.Fatalf("inspect = %+v", st)
	}
	if got := ApplyLineEnding([]byte("a\nb\n"), "crlf"); string(got) != "a\r\nb\r\n" {
		t.Fatalf("to crlf = %q", got)
	}
	if got := ApplyLineEnding([]byte("a\r\nb\r\n"), "lf"); string(got) != "a\nb\n" {
		t.Fatalf("to lf = %q", got)
	}
	if got := WithBOM([]byte("a"), true); !bytes.Equal(got, []byte("\xef\xbb\xbfa")) {
		t.Fatalf("with BOM = %q", got)
	}
	if got := WithBOM([]byte("\xef\xbb\xbfa"), false); !bytes.Equal(got, []byte("a")) {
		t.Fatalf("without BOM = %q", got)
	}
	if ValidUTF8Text([]byte("ok\n")) != true || ValidUTF8Text([]byte("a\x00b")) != false || ValidUTF8Text([]byte{0xff}) != false {
		t.Fatal("ValidUTF8Text wrong")
	}
}

func TestAtomicWritePreservesPermissionsAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.rb")
	if err := os.WriteFile(path, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWrite(path, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "new\n" {
		t.Fatalf("content = %q", got)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0o640 {
			t.Fatalf("permissions = %o, want 0640", info.Mode().Perm())
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "file.rb" {
		t.Fatalf("temp files leaked: %+v", entries)
	}
	// Missing parent directory fails without creating partial file.
	missing := filepath.Join(dir, "missing", "x.rb")
	if err := AtomicWrite(missing, []byte("x"), 0o644); err == nil {
		t.Fatal("write into missing dir should fail")
	}
	// Target directory path fails and leaves no temp.
	if err := AtomicWrite(dir, []byte("x"), 0o644); err == nil {
		t.Fatal("writing directory should fail")
	}
	entries, _ = os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temp files leaked after failure: %+v", entries)
	}
}

func TestAtomicWritePreservesSymlinkAndTargetPermissions(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.rb")
	link := filepath.Join(dir, "link.rb")
	if err := os.WriteFile(target, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := AtomicWrite(link, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	li, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("AtomicWrite replaced symlink with regular file: %v", li.Mode())
	}
	got, _ := os.ReadFile(target)
	if string(got) != "new\n" {
		t.Fatalf("target content = %q", got)
	}
	if runtime.GOOS != "windows" {
		tinfo, _ := os.Stat(target)
		if tinfo.Mode().Perm() != 0o640 {
			t.Fatalf("target permissions = %o, want 0640", tinfo.Mode().Perm())
		}
	}
}
