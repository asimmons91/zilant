package fix

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
)

func makeDiag(path, code string, startCol, endCol int, newText, applicability string) diag.Diagnostic {
	d := diag.Diagnostic{
		Path: path, Range: diag.Range{Start: diag.Pos{Line: 1, Column: startCol}, End: diag.Pos{Line: 1, Column: endCol}},
		Severity: diag.SeverityWarning, Code: code, Message: code, Provider: "lint",
	}
	d.Fix = &diag.Fix{
		Applicability: applicability, Title: code,
		Edits: []diag.FixEdit{{Path: path, Range: d.Range, NewText: newText}},
	}
	return d
}

func TestApplyFixesSafeUnsafeConflictAndMultiPass(t *testing.T) {
	files := map[string][]byte{"a.rb": []byte("BAD\n"), "u.rb": []byte("UNSAFE\n")}
	provider := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		var out []diag.Diagnostic
		if strings.Contains(string(content), "BAD") {
			out = append(out, makeDiag(path, "fix/safe", 1, 4, "GOOD", "safe"))
		}
		if strings.Contains(string(content), "UNSAFE") {
			out = append(out, makeDiag(path, "fix/unsafe", 1, 7, "SAFE", "unsafe"))
		}
		return out, nil
	})
	read := func(p string) ([]byte, error) { return files[p], nil }
	res, err := Apply(context.Background(), []string{"a.rb", "u.rb"}, provider, Options{ReadFile: read})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 1 || string(res.Contents["a.rb"]) != "GOOD\n" || string(res.Contents["u.rb"]) != "UNSAFE\n" || len(res.Remaining) != 1 {
		t.Fatalf("safe fix result = %+v remaining=%+v", res, res.Remaining)
	}
	// Unsafe opt-in applies both.
	res, err = Apply(context.Background(), []string{"a.rb", "u.rb"}, provider, Options{ReadFile: read, ApplyUnsafe: true})
	if err != nil || res.Applied != 2 || string(res.Contents["a.rb"]) != "GOOD\n" || string(res.Contents["u.rb"]) != "SAFE\n" {
		t.Fatalf("unsafe opt-in = %+v err=%v", res, err)
	}

	// Conflict: overlapping edits, first deterministic accepted, second rejected.
	conflictProvider := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		if string(content) != "BAD\n" {
			return nil, nil
		}
		return []diag.Diagnostic{
			makeDiag(path, "fix/a-first", 1, 4, "AAA", "safe"),
			makeDiag(path, "fix/b-second", 1, 4, "BBB", "safe"),
		}, nil
	})
	res, err = Apply(context.Background(), []string{"a.rb"}, conflictProvider, Options{ReadFile: func(p string) ([]byte, error) { return []byte("BAD\n"), nil }})
	if err != nil || res.Applied != 1 || string(res.Contents["a.rb"]) != "AAA\n" || len(res.Rejected) != 1 || res.Rejected[0].Reason != "conflicting edit" || res.Rejected[0].Code != "fix/b-second" {
		t.Fatalf("conflict result = %+v err=%v", res, err)
	}

	// Multi-pass A->B then B->C.
	multi := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		switch string(content) {
		case "A\n":
			return []diag.Diagnostic{makeDiag(path, "fix/step1", 1, 2, "B", "safe")}, nil
		case "B\n":
			return []diag.Diagnostic{makeDiag(path, "fix/step2", 1, 2, "C", "safe")}, nil
		}
		return nil, nil
	})
	res, err = Apply(context.Background(), []string{"a.rb"}, multi, Options{ReadFile: func(p string) ([]byte, error) { return []byte("A\n"), nil }})
	if err != nil || res.Applied != 2 || res.Passes < 2 || string(res.Contents["a.rb"]) != "C\n" || len(res.Remaining) != 0 {
		t.Fatalf("multi-pass = %+v passes=%d err=%v", res, res.Passes, err)
	}

	// Loop A<->B detected before writes.
	writes := 0
	loop := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		if string(content) == "A\n" {
			return []diag.Diagnostic{makeDiag(path, "fix/loop", 1, 2, "B", "safe")}, nil
		}
		return []diag.Diagnostic{makeDiag(path, "fix/loop", 1, 2, "A", "safe")}, nil
	})
	_, err = Apply(context.Background(), []string{"a.rb"}, loop, Options{
		ReadFile: func(p string) ([]byte, error) { return []byte("A\n"), nil },
		Write:    true, WriteFile: func(string, []byte) error { writes++; return nil },
	})
	if !errors.Is(err, ErrFixLoop) || writes != 0 {
		t.Fatalf("loop err=%v writes=%d", err, writes)
	}
}

func TestApplyValidationRejectionNoopOutOfTargetAndWrite(t *testing.T) {
	// Independent validated fix proceeds while validation-rejected fix is reported.
	provider := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		if path == "bad.rb" && string(content) == "BAD\n" {
			return []diag.Diagnostic{makeDiag(path, "fix/bad", 1, 4, "NOPE", "safe")}, nil
		}
		if path == "good.rb" && string(content) == "OLD\n" {
			return []diag.Diagnostic{makeDiag(path, "fix/good", 1, 4, "NEW", "safe")}, nil
		}
		return nil, nil
	})
	files := map[string][]byte{"bad.rb": []byte("BAD\n"), "good.rb": []byte("OLD\n")}
	var written []string
	res, err := Apply(context.Background(), []string{"bad.rb", "good.rb"}, provider, Options{
		ReadFile: func(p string) ([]byte, error) { return files[p], nil },
		Validate: func(path string, oldContent, newContent []byte) error {
			if strings.Contains(string(newContent), "NOPE") {
				return errors.New("invalid syntax")
			}
			return nil
		},
		Write: true,
		WriteFile: func(p string, data []byte) error {
			written = append(written, p+"="+string(data))
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Contents["bad.rb"]) != "BAD\n" || string(res.Contents["good.rb"]) != "NEW\n" || res.Applied != 1 || len(res.Rejected) == 0 || !strings.Contains(res.RejectedReason(), "validation failed") {
		t.Fatalf("validation fallback = %+v rejected=%+v", res, res.Rejected)
	}
	if len(written) != 1 || written[0] != "good.rb=NEW\n" {
		t.Fatalf("writes = %v", written)
	}
	// No-op fix rejected.
	noop := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		return []diag.Diagnostic{makeDiag(path, "fix/noop", 1, 4, "BAD", "safe")}, nil
	})
	res, err = Apply(context.Background(), []string{"a.rb"}, noop, Options{ReadFile: func(p string) ([]byte, error) { return []byte("BAD\n"), nil }})
	if err != nil || res.Applied != 0 || len(res.Rejected) != 1 || res.Rejected[0].Reason != "no-op fix" {
		t.Fatalf("noop = %+v err=%v", res, err)
	}
	// Out-of-target edit rejected.
	oot := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		d := makeDiag(path, "fix/oot", 1, 4, "NEW", "safe")
		d.Fix.Edits[0].Path = "other.rb"
		return []diag.Diagnostic{d}, nil
	})
	res, _ = Apply(context.Background(), []string{"a.rb"}, oot, Options{ReadFile: func(p string) ([]byte, error) { return []byte("BAD\n"), nil }})
	if res.Applied != 0 || len(res.Rejected) != 1 || res.Rejected[0].Reason != "edit target is not in target set" {
		t.Fatalf("out-of-target = %+v", res)
	}
	// Invalid range rejected.
	badRange := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		return []diag.Diagnostic{makeDiag(path, "fix/range", 1, 99, "X", "safe")}, nil
	})
	res, _ = Apply(context.Background(), []string{"a.rb"}, badRange, Options{ReadFile: func(p string) ([]byte, error) { return []byte("BAD\n"), nil }})
	if res.Applied != 0 || len(res.Rejected) != 1 || res.Rejected[0].Reason != "invalid edit range" {
		t.Fatalf("invalid range = %+v", res)
	}
	// Write error propagates.
	writeErr := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		if string(content) == "A\n" {
			return []diag.Diagnostic{makeDiag(path, "fix/a", 1, 2, "B", "safe")}, nil
		}
		return nil, nil
	})
	_, err = Apply(context.Background(), []string{"a.rb"}, writeErr, Options{
		ReadFile: func(p string) ([]byte, error) { return []byte("A\n"), nil },
		Write:    true, WriteFile: func(string, []byte) error { return errors.New("disk full") },
	})
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("write error = %v", err)
	}
	// Context cancellation stops.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Apply(ctx, []string{"a.rb"}, writeErr, Options{ReadFile: func(p string) ([]byte, error) { return []byte("A\n"), nil }})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err = %v", err)
	}
}

func TestPositionOffsetUnicodeAndCRLF(t *testing.T) {
	content := []byte("😀x\r\nsecond\n")
	off, ok := positionOffset(content, diag.Pos{Line: 1, Column: 2})
	if !ok || string(content[off:off+len("x")]) != "x" {
		t.Fatalf("unicode offset = %d ok=%v", off, ok)
	}
	off, ok = positionOffset(content, diag.Pos{Line: 2, Column: 1})
	if !ok || off != len("😀x\r\n") {
		t.Fatalf("crlf line2 offset = %d ok=%v", off, ok)
	}
	if _, ok := positionOffset(content, diag.Pos{Line: 9, Column: 1}); ok {
		t.Fatal("out-of-range line should be invalid")
	}
	if _, ok := positionOffset(content, diag.Pos{Line: 1, Column: 0}); ok {
		t.Fatal("zero column should be invalid")
	}
}

type ProviderFunc func(path string, content []byte) ([]diag.Diagnostic, error)

func (f ProviderFunc) Analyze(path string, content []byte) ([]diag.Diagnostic, error) {
	return f(path, content)
}

// RejectedReason helper for test readability.
func (r Result) RejectedReason() string {
	for _, rej := range r.Rejected {
		if strings.Contains(rej.Reason, "validation failed") {
			return rej.Reason
		}
	}
	return ""
}

func TestApplyAllowsFixesOnFinalMaxPass(t *testing.T) {
	step := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		s := string(content)
		if len(s) != 1 || s[0] < '0' || s[0] >= '5' {
			return nil, nil
		}
		return []diag.Diagnostic{makeDiag(path, "fix/step", 1, 2, string([]byte{s[0] + 1}), "safe")}, nil
	})
	res, err := Apply(context.Background(), []string{"a"}, step, Options{
		MaxPasses: 5,
		ReadFile:  func(string) ([]byte, error) { return []byte("0"), nil },
	})
	if err != nil || string(res.Contents["a"]) != "5" || res.Applied != 5 || len(res.Remaining) != 0 {
		t.Fatalf("five-step chain at max passes = %+v err=%v", res, err)
	}
	_, err = Apply(context.Background(), []string{"a"}, step, Options{
		MaxPasses: 4,
		ReadFile:  func(string) ([]byte, error) { return []byte("0"), nil },
	})
	if !errors.Is(err, ErrFixLoop) {
		t.Fatalf("insufficient passes err = %v, want ErrFixLoop", err)
	}
}

func TestApplyIgnoresRejectedPersistentFixesAtMaxPasses(t *testing.T) {
	provider := ProviderFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		s := string(content)
		var out []diag.Diagnostic
		// Persistent invalid no-op fix that can never be accepted.
		out = append(out, makeDiag(path, "fix/persistent-noop", 1, 2, s[:1], "safe"))
		if len(s) == 1 && s[0] >= '0' && s[0] < '5' {
			out = append(out, makeDiag(path, "fix/step", 1, 2, string([]byte{s[0] + 1}), "safe"))
		}
		return out, nil
	})
	res, err := Apply(context.Background(), []string{"a"}, provider, Options{
		MaxPasses: 5,
		ReadFile:  func(string) ([]byte, error) { return []byte("0"), nil },
	})
	if err != nil || string(res.Contents["a"]) != "5" || res.Applied != 5 || len(res.Remaining) != 1 {
		t.Fatalf("persistent rejected fix at max passes = %+v err=%v", res, err)
	}
}
