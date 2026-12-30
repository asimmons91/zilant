// Package formatio provides shared atomic write and text-encoding helpers for
// formatter/fix safety (F03-R8/R9/R12).
package formatio

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type FileStyle struct {
	BOM          bool
	LineEnding   string // "lf" or "crlf"
	FinalNewline bool
}

// Inspect returns encoding/line-ending style metadata for a source text.
func Inspect(data []byte) FileStyle {
	st := FileStyle{LineEnding: "lf", FinalNewline: len(data) > 0 && data[len(data)-1] == '\n'}
	rest := data
	if bytes.HasPrefix(rest, []byte{0xEF, 0xBB, 0xBF}) {
		st.BOM = true
		rest = rest[3:]
	}
	if i := bytes.IndexByte(rest, '\n'); i > 0 && rest[i-1] == '\r' {
		st.LineEnding = "crlf"
	}
	return st
}

// ApplyLineEnding converts LF-normalized bytes to the desired ending. It does
// not add or remove a final newline.
func ApplyLineEnding(data []byte, style string) []byte {
	style = strings.ToLower(style)
	switch style {
	case "crlf":
		lf := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		return bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
	case "lf":
		return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	default:
		return data
	}
}

// WithBOM prepends/removes the UTF-8 BOM.
func WithBOM(data []byte, bom bool) []byte {
	has := bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if bom && !has {
		out := make([]byte, 0, len(data)+3)
		out = append(out, 0xEF, 0xBB, 0xBF)
		out = append(out, data...)
		return out
	}
	if !bom && has {
		return data[3:]
	}
	return data
}

// AtomicWrite writes data via same-directory temp file + rename, preserving the
// existing file permissions. On any failure the original file is left intact
// and the temp file is removed.
func AtomicWrite(path string, data []byte, createPerm fs.FileMode) error {
	if createPerm == 0 {
		createPerm = 0o644
	}
	target := path
	mode := createPerm
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			// Preserve symlinks: atomically replace the resolved target and take
			// permissions from the target rather than the link (0777 on Unix).
			resolved, rerr := filepath.EvalSymlinks(path)
			if rerr != nil {
				return &fs.PathError{Op: "write", Path: path, Err: rerr}
			}
			target = resolved
			tinfo, serr := os.Stat(target)
			if serr != nil {
				return &fs.PathError{Op: "write", Path: path, Err: serr}
			}
			if tinfo.IsDir() {
				return &fs.PathError{Op: "write", Path: path, Err: errors.New("symlink target is a directory")}
			}
			mode = tinfo.Mode().Perm()
		} else {
			mode = info.Mode().Perm()
			if info.IsDir() {
				return &fs.PathError{Op: "write", Path: path, Err: errors.New("target is a directory")}
			}
		}
	}
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".zilant-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ValidUTF8Text reports whether data is valid UTF-8 and contains no NUL bytes
// (text formatter/linter shell guard; full parser encoding diagnostics are
// provided by the shared encoding helper).
func ValidUTF8Text(data []byte) bool {
	if bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	return utf8Valid(data)
}
