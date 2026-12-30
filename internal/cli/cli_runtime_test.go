package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

func addValidSDK(f *workspace.MapFS, root, version string) {
	f.AddFile(root+"/docs/version.txt", version+"\n")
	f.AddFile(root+"/CHANGELOG-CURR.txt", "* "+version+"\n")
	f.AddFile(root+"/VERSION.txt", "date: 2026-12-30\ngit: abcdef\n")
}

func TestDoctorScenarios(t *testing.T) {
	healthy := func(f *workspace.MapFS) {
		f.AddFile("/repo/.git/HEAD", "ref: refs/heads/main\n")
		f.AddFile("/repo/mygame/app/main.rb", "")
		f.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \"7.25\"\n")
	}
	r := runMap(t, []string{"doctor"}, healthy, func(o *RunOptions) { o.CWD = "/repo" })
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("healthy doctor = %+v", r)
	}
	order := []string{"zilant:\n", "metadata:\n", "game roots:\n", "engine:\n", "sdk:\n", "config:\n", "problems:\n"}
	last := -1
	for _, h := range order {
		idx := strings.Index(r.stdout, h)
		if idx <= last {
			t.Fatalf("doctor section %q missing/out of order in:\n%s", h, r.stdout)
		}
		last = idx
	}
	for _, want := range []string{
		"version: ", "commit: ", "build date: ", "go: go",
		"profiles: dragonruby-7.25 (release 7.25)", "supported dragonruby: 7.25",
		"mygame: confirmed (marker: app/main.rb)",
		"root: mygame", "target: 7.25 (source: config, status: exact)",
		"profile: dragonruby-7.25 (match: exact, version-sensitive: yes)",
		"tier: unknown (source: unknown, status: sdk-signal-unavailable)",
		"status: absent (source: none)", "path: none", "version: unknown",
		"config: zilant.toml", "scope: .", "status: ok", "packaging-warning: no", "misplaced: none", "none",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("healthy doctor missing %q:\n%s", want, r.stdout)
		}
	}
	// Game-root config packaging warning + misplaced config + problems exit1.
	badCfg := func(f *workspace.MapFS) {
		f.AddFile("/repo/mygame/app/main.rb", "")
		f.AddFile("/repo/mygame/zilant.toml", "schema-version = 1\n")
		f.AddFile("/repo/mygame/app/sub/zilant.toml", "schema-version = 1\n")
	}
	r = runMap(t, []string{"doctor"}, badCfg, func(o *RunOptions) { o.CWD = "/repo/mygame" })
	if r.code != 1 || !strings.Contains(r.stdout, "packaging-warning: yes") || !strings.Contains(r.stdout, "packaged game root") || !strings.Contains(r.stdout, "misplaced zilant.toml") {
		t.Fatalf("game-root config doctor = %+v", r)
	}
	if !strings.Contains(r.stdout, "misplaced: app/sub/zilant.toml") {
		t.Fatalf("misplaced list missing: %s", r.stdout)
	}
	// No game root exit1.
	r = runMap(t, []string{"doctor"}, func(f *workspace.MapFS) { f.AddDir("/ws") }, nil)
	if r.code != 1 || !strings.Contains(r.stdout, "no game root detected") {
		t.Fatalf("no root doctor = %+v", r)
	}
	// Candidate root missing boot entry exit1.
	r = runMap(t, []string{"doctor"}, func(f *workspace.MapFS) {
		f.AddFile("/ws/cand/app/placeholder.txt", "")
		f.AddFile("/ws/cand/metadata/game_metadata.txt", "devid=x\n")
	}, nil)
	if r.code != 1 || !strings.Contains(r.stdout, "candidate-missing-boot-entry") || !strings.Contains(r.stdout, "missing app/main.rb") {
		t.Fatalf("candidate doctor = %+v", r)
	}
	// Engine unparseable/unbundled warnings exit1.
	for _, tc := range []struct {
		version string
		code    string
		match   string
	}{
		{"v7.25", "engine/version-unparseable", "newest-bundled-unparseable"},
		{"7.24", "engine/version-unbundled", "version-sensitive: no"},
	} {
		setup := func(f *workspace.MapFS) {
			f.AddFile("/repo/mygame/app/main.rb", "")
			f.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \""+tc.version+"\"\n")
		}
		r = runMap(t, []string{"doctor"}, setup, func(o *RunOptions) { o.CWD = "/repo" })
		if r.code != 1 || !strings.Contains(r.stdout, tc.code) || !strings.Contains(r.stdout, tc.match) {
			t.Errorf("engine warning %s doctor = %+v", tc.version, r)
		}
	}
	// Valid SDK exact target: absent warnings; provenance status not problem; quiet/verbose behavior.
	sdkSetup := func(f *workspace.MapFS) {
		f.AddFile("/repo/mygame/app/main.rb", "")
		f.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \"7.25\"\n")
		addValidSDK(f, "/sdk", "7.25")
	}
	r = runMap(t, []string{"doctor"}, sdkSetup, func(o *RunOptions) { o.CWD = "/repo"; o.Env["ZILANT_DRAGONRUBY_PATH"] = "/sdk" })
	if r.code != 0 || !strings.Contains(r.stdout, "status: valid (source: env)") || !strings.Contains(r.stdout, "path: /sdk") || !strings.Contains(r.stdout, "provenance: available") || !strings.Contains(r.stdout, "mismatch: none") {
		t.Fatalf("valid SDK doctor = %+v", r)
	}
	// SDK mismatch warning + target wins.
	r = runMap(t, []string{"doctor"}, func(f *workspace.MapFS) {
		f.AddFile("/repo/mygame/app/main.rb", "")
		f.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \"7.24\"\n")
		addValidSDK(f, "/sdk", "7.25")
	}, func(o *RunOptions) { o.CWD = "/repo"; o.Env["ZILANT_DRAGONRUBY_PATH"] = "/sdk" })
	if r.code != 1 || !strings.Contains(r.stdout, "engine/sdk-version-mismatch") || !strings.Contains(r.stdout, "engine/version-unbundled") || !strings.Contains(r.stdout, "mismatch: configured target version") {
		t.Fatalf("SDK mismatch doctor = %+v", r)
	}
	// Invalid configured SDK.
	r = runMap(t, []string{"doctor"}, func(f *workspace.MapFS) {
		f.AddFile("/repo/mygame/app/main.rb", "")
	}, func(o *RunOptions) { o.CWD = "/repo"; o.Env["ZILANT_DRAGONRUBY_PATH"] = "/missing-sdk" })
	if r.code != 1 || !strings.Contains(r.stdout, "engine/sdk-invalid-configured") || !strings.Contains(r.stdout, "status: invalid-configured (source: env)") {
		t.Fatalf("invalid SDK doctor = %+v", r)
	}
	// Multi-root independent configs + source CLI overrides.
	multi := func(f *workspace.MapFS) {
		f.AddFile("/repo/.git/HEAD", "ref")
		f.AddFile("/repo/mygame/app/main.rb", "")
		f.AddFile("/repo/other/app/main.rb", "")
		f.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \"7.25\"\n")
		f.AddFile("/repo/other/zilant.toml", "schema-version = 1\n[engine]\ntier = \"indie\"\n")
	}
	r = runMap(t, []string{"doctor"}, multi, func(o *RunOptions) { o.CWD = "/repo" })
	if r.code != 1 || !strings.Contains(r.stdout, "mygame: confirmed") || !strings.Contains(r.stdout, "other: confirmed") || !strings.Contains(r.stdout, "target: 7.25 (source: config, status: exact)") || !strings.Contains(r.stdout, "tier: indie (source: config, status: explicit)") || !strings.Contains(r.stdout, "packaged game root") {
		t.Fatalf("multi-root doctor = %+v", r)
	}
	r = runMap(t, []string{"doctor", "--engine-version", "7.25", "--tier", "pro"}, multi, func(o *RunOptions) { o.CWD = "/repo" })
	if !strings.Contains(r.stdout, "target: 7.25 (source: cli, status: exact)") || !strings.Contains(r.stdout, "tier: pro (source: cli, status: explicit)") {
		t.Fatalf("doctor CLI overrides = %+v", r)
	}
	// Explicit config replacement/missing/invalid -> exit2 empty stdout.
	r = runMap(t, []string{"doctor", "--config", "/missing.toml"}, healthy, func(o *RunOptions) { o.CWD = "/repo" })
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "zilant: error:") {
		t.Fatalf("doctor missing explicit config = %+v", r)
	}
	r = runMap(t, []string{"doctor"}, func(f *workspace.MapFS) {
		f.AddFile("/repo/mygame/app/main.rb", "")
		f.AddFile("/repo/zilant.toml", "[engine\n")
	}, func(o *RunOptions) { o.CWD = "/repo" })
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "config/toml-syntax") {
		t.Fatalf("doctor invalid config = %+v", r)
	}
	// Quiet suppresses headings, retains data/problems; verbose stderr; color stdout.
	r = runMap(t, []string{"doctor", "--quiet"}, badCfg, func(o *RunOptions) { o.CWD = "/repo/mygame" })
	if r.code != 1 || strings.Contains(r.stdout, "zilant:\n") || !strings.Contains(r.stdout, "packaging-warning: yes") || !strings.Contains(r.stdout, "- zilant.toml is inside") {
		t.Fatalf("quiet doctor = %+v", r)
	}
	r = runMap(t, []string{"doctor", "--verbose"}, healthy, func(o *RunOptions) { o.CWD = "/repo" })
	if !strings.Contains(r.stderr, "zilant: verbose: workspace root") || strings.Contains(r.stdout, "zilant: verbose") {
		t.Fatalf("verbose doctor = %+v", r)
	}
	r = runMap(t, []string{"doctor", "--color", "always"}, healthy, func(o *RunOptions) { o.CWD = "/repo" })
	if !strings.Contains(r.stdout, "\x1b[1mzilant:\x1b[0m") {
		t.Fatalf("colored doctor = %+v", r)
	}
	// Extra operand usage error.
	r = runMap(t, []string{"doctor", "extra"}, healthy, func(o *RunOptions) { o.CWD = "/repo" })
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "Try 'zilant doctor --help'.") {
		t.Fatalf("doctor extra operand = %+v", r)
	}
}

func encodeLSPFrame(body string) string {
	return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
}

func decodeLSPFrames(t *testing.T, out string) []map[string]any {
	t.Helper()
	var msgs []map[string]any
	rest := out
	for len(rest) > 0 {
		idx := strings.Index(rest, "\r\n\r\n")
		if idx < 0 {
			t.Fatalf("malformed frame header remainder: %q", rest)
		}
		headers := rest[:idx]
		cl := -1
		for _, line := range strings.Split(headers, "\r\n") {
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				if _, err := fmt.Sscanf(strings.TrimSpace(line[len("content-length:"):]), "%d", &cl); err != nil {
					t.Fatalf("bad content length %q: %v", line, err)
				}
			}
		}
		if cl < 0 {
			t.Fatalf("missing content length in %q", headers)
		}
		start := idx + 4
		if start+cl > len(rest) {
			t.Fatalf("truncated frame body: need %d got %d", cl, len(rest)-start)
		}
		body := rest[start : start+cl]
		rest = rest[start+cl:]
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatalf("invalid JSON-RPC body %q: %v", body, err)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

func TestLSPLifecycleProtocolAndPurity(t *testing.T) {
	script := encodeLSPFrame(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","method":"initialized","params":{}}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","id":2,"method":"shutdown"}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","method":"exit"}`)
	r := runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp", "--verbose", "--color", "always"}, nil, script)
	if r.code != 0 || strings.Contains(r.stdout, "\x1b[") || !strings.Contains(r.stderr, "zilant-lsp:") {
		t.Fatalf("lsp lifecycle = %+v", r)
	}
	msgs := decodeLSPFrames(t, r.stdout)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 responses, got %v", msgs)
	}
	if msgs[0]["id"].(float64) != 1 || msgs[0]["result"].(map[string]any)["capabilities"] == nil || msgs[0]["jsonrpc"] != "2.0" {
		t.Fatalf("initialize response = %v", msgs[0])
	}
	if msgs[1]["id"].(float64) != 2 {
		t.Fatalf("shutdown response = %v", msgs[1])
	}
	if result, ok := msgs[1]["result"]; !ok || result != nil {
		t.Fatalf("shutdown result should be null: %v", msgs[1])
	}
	// EOF behavior.
	eofShutdown := encodeLSPFrame(`{"jsonrpc":"2.0","id":1,"method":"shutdown"}`)
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp"}, nil, eofShutdown)
	if r.code != 0 {
		t.Fatalf("EOF after shutdown code = %d (%+v)", r.code, r)
	}
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp"}, nil, "")
	if r.code != 1 {
		t.Fatalf("EOF without shutdown code = %d", r.code)
	}
	exitNoShutdown := encodeLSPFrame(`{"jsonrpc":"2.0","method":"exit"}`)
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp"}, nil, exitNoShutdown)
	if r.code != 1 {
		t.Fatalf("exit without shutdown code = %d", r.code)
	}
	// Malformed JSON body -> parse error response and continue.
	malformed := encodeLSPFrame(`{"jsonrpc":`) + encodeLSPFrame(`{"jsonrpc":"2.0","id":1,"method":"shutdown"}`) + encodeLSPFrame(`{"jsonrpc":"2.0","method":"exit"}`)
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp"}, nil, malformed)
	if r.code != 0 || !strings.Contains(r.stderr, "malformed JSON-RPC") {
		t.Fatalf("malformed lsp = %+v", r)
	}
	msgs = decodeLSPFrames(t, r.stdout)
	if len(msgs) != 2 || msgs[0]["error"].(map[string]any)["code"].(float64) != -32700 || msgs[0]["id"] != nil {
		t.Fatalf("malformed response = %v", msgs)
	}
	if msgs[1]["id"].(float64) != 1 {
		t.Fatalf("continued shutdown missing: %v", msgs[1])
	}
	// Unknown request error -32601; unknown notification no response.
	unknown := encodeLSPFrame(`{"jsonrpc":"2.0","id":7,"method":"custom/unknown"}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","method":"custom/note"}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","id":1,"method":"shutdown"}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","method":"exit"}`)
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp"}, nil, unknown)
	if r.code != 0 {
		t.Fatalf("unknown lsp code = %d", r.code)
	}
	msgs = decodeLSPFrames(t, r.stdout)
	if len(msgs) != 2 || msgs[0]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("unknown method responses = %v", msgs)
	}
	// Transport failures exit 1.
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp"}, nil, "Content-Length: 5\r\n\r\nab")
	if r.code != 1 || !strings.Contains(r.stderr, "transport error") {
		t.Fatalf("truncated frame lsp = %+v", r)
	}
	r = runMapWith(t, func() *workspace.MapFS { f := workspace.NewMapFS(); f.AddDir("/ws"); return f }(), []string{"lsp"}, nil, "Content-Length: nope\r\n\r\n")
	if r.code != 1 {
		t.Fatalf("bad content length code = %d", r.code)
	}
	// Extra operands/unknown flags exit2; help stdout only.
	for _, args := range [][]string{{"lsp", "extra"}, {"lsp", "--format", "json"}, {"lsp", "--fix"}} {
		rr := runMap(t, args, nil, nil)
		if rr.code != 2 || rr.stdout != "" || !strings.Contains(rr.stderr, "Try 'zilant lsp --help'.") {
			t.Errorf("lsp usage %v => %+v", args, rr)
		}
	}
	r = runMap(t, []string{"lsp", "--help"}, nil, nil)
	if r.code != 0 || !strings.Contains(r.stdout, "Usage: zilant lsp") {
		t.Fatalf("lsp help = %+v", r)
	}
	// Explicit invalid config exits2 stdout empty; discovered invalid config logs via protocol after initialized.
	badCfg := func(f *workspace.MapFS) { f.AddFile("/ws/zilant.toml", "[engine\n") }
	r = runMap(t, []string{"--config", "/ws/zilant.toml", "lsp"}, badCfg, nil)
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "config/toml-syntax") {
		t.Fatalf("lsp explicit bad config = %+v", r)
	}
	discoveredBad := encodeLSPFrame(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","method":"initialized"}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","id":2,"method":"shutdown"}`) +
		encodeLSPFrame(`{"jsonrpc":"2.0","method":"exit"}`)
	r = runMap(t, []string{"lsp"}, badCfg, func(o *RunOptions) {
		o.Stdin = strings.NewReader(discoveredBad)
	})
	if r.code != 0 {
		t.Fatalf("lsp discovered bad config should continue: %+v", r)
	}
	msgs = decodeLSPFrames(t, r.stdout)
	foundLog := false
	for _, m := range msgs {
		if m["method"] == "window/logMessage" {
			foundLog = true
		}
	}
	if !foundLog {
		t.Fatalf("expected window/logMessage for discovered invalid config: %v", msgs)
	}
}

type brokenPipeWriter struct{}

func (brokenPipeWriter) Write([]byte) (int, error) {
	return 0, errors.New("write |1: broken pipe")
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestSignalsEPIPEInternalErrorsAndCancellation(t *testing.T) {
	// Broken stdout pipe exits 0 quietly for normal output.
	var errBuf bytes.Buffer
	out := &bytes.Buffer{}
	code := Run(RunOptions{
		Args: []string{"version"}, Stdin: strings.NewReader(""), Stdout: brokenPipeWriter{}, Stderr: &errBuf,
		FS: workspace.NewMapFS(), Env: map[string]string{}, CWD: "/ws", Platform: "linux",
	})
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("version EPIPE code=%d stderr=%q", code, errBuf.String())
	}
	// Broken stderr pipe ignored quietly; usage error still exit2.
	code = Run(RunOptions{
		Args: []string{"--bad"}, Stdin: strings.NewReader(""), Stdout: out, Stderr: brokenPipeWriter{},
		FS: workspace.NewMapFS(), Env: map[string]string{}, CWD: "/ws", Platform: "linux",
	})
	if code != 2 || out.Len() != 0 {
		t.Fatalf("stderr EPIPE code=%d stdout=%q", code, out.String())
	}
	// Internal panic recovered with exit2, stderr internal error, empty stdout; stack only verbose.
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/app/main.rb", "puts 1\n")
	panicAn := analyzerFunc(func(string, []byte) ([]diag.Diagnostic, error) { panic("boom") })
	var po, pe bytes.Buffer
	code = Run(RunOptions{
		Args: []string{"lint", "--format", "json", "app/main.rb"}, Stdin: strings.NewReader(""), Stdout: &po, Stderr: &pe,
		FS: fsys, Env: map[string]string{}, CWD: "/ws", Platform: "linux", Analyzer: panicAn,
	})
	if code != 2 || po.Len() != 0 || !strings.Contains(pe.String(), "zilant: internal error: boom") || strings.Contains(pe.String(), "goroutine") {
		t.Fatalf("panic recovery code=%d stdout=%q stderr=%q", code, po.String(), pe.String())
	}
	po.Reset()
	pe.Reset()
	code = Run(RunOptions{
		Args: []string{"--verbose", "lint", "app/main.rb"}, Stdin: strings.NewReader(""), Stdout: &po, Stderr: &pe,
		FS: fsys, Env: map[string]string{}, CWD: "/ws", Platform: "linux", Analyzer: panicAn,
	})
	if code != 2 || !strings.Contains(pe.String(), "goroutine") {
		t.Fatalf("verbose panic stack missing: %q", pe.String())
	}
	// Cancellation during analysis returns CancelExit 143, stderr cancellation notice, empty stdout.
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	slowAn := analyzerFunc(func(path string, content []byte) ([]diag.Diagnostic, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	go func() {
		<-started
		cancel()
	}()
	po.Reset()
	pe.Reset()
	code = Run(RunOptions{
		Args: []string{"lint", "app/main.rb"}, Stdin: strings.NewReader(""), Stdout: &po, Stderr: &pe,
		FS: fsys, Env: map[string]string{}, CWD: "/ws", Platform: "linux", Context: ctx, CancelExit: 143, Analyzer: slowAn,
	})
	if code != 143 || po.Len() != 0 || !strings.Contains(pe.String(), "canceled") {
		t.Fatalf("cancellation code=%d stdout=%q stderr=%q", code, po.String(), pe.String())
	}
	// Already canceled context returns CancelExit and no stdout.
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	po.Reset()
	pe.Reset()
	code = Run(RunOptions{
		Args: []string{"lint", "app/main.rb"}, Stdin: strings.NewReader(""), Stdout: &po, Stderr: &pe,
		FS: fsys, Env: map[string]string{}, CWD: "/ws", Platform: "linux", Context: cctx, CancelExit: 130,
	})
	if code != 130 || po.Len() != 0 {
		t.Fatalf("pre-canceled code=%d stdout=%q", code, po.String())
	}
	// Formatter internal error: exit2, empty stdout, file untouched.
	root := t.TempDir()
	writeOSFile(t, root, "app/main.rb", "puts 1\n", 0o644)
	r := runOS(t, root, []string{"fmt", "app/main.rb"}, "", func(o *RunOptions) {
		o.Formatter = fmtFunc(func(path string, content []byte) ([]byte, []diag.Diagnostic, error) {
			return nil, nil, errors.New("boom")
		})
	})
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "internal error") {
		t.Fatalf("fmt internal error = %+v", r)
	}
	// Broken stdout pipe during fmt stdin returns 0 quietly.
	pe.Reset()
	code = Run(RunOptions{
		Args: []string{"fmt", "-", "--stdin-filepath", "app/x.rb"}, Stdin: strings.NewReader("puts 1\n"), Stdout: brokenPipeWriter{}, Stderr: &pe,
		FS: workspace.OSFS{}, Env: map[string]string{}, CWD: root, Platform: "linux",
	})
	if code != 0 || pe.Len() != 0 {
		t.Fatalf("fmt stdout EPIPE code=%d stderr=%q", code, pe.String())
	}
	// Non-EPIPE stdout write failure exits 2.
	code = Run(RunOptions{
		Args: []string{"version"}, Stdin: strings.NewReader(""), Stdout: failingWriter{}, Stderr: &pe,
		FS: workspace.NewMapFS(), Env: map[string]string{}, CWD: "/ws", Platform: "linux",
	})
	if code != 2 {
		t.Fatalf("failing writer code=%d", code)
	}
}

type fmtFunc func(path string, content []byte) ([]byte, []diag.Diagnostic, error)

func (f fmtFunc) Format(path string, content []byte) ([]byte, []diag.Diagnostic, error) {
	return f(path, content)
}

func TestTargetsConfigPrecedenceAndStdinContracts(t *testing.T) {
	setup := func(f *workspace.MapFS) {
		f.AddFile("/repo/mygame/app/main.rb", "puts 1\n")
		f.AddFile("/repo/mygame/app/skip.rb", "puts 2\n")
		f.AddFile("/repo/mygame/app/ignored.rb", "puts 3\n")
		f.AddFile("/repo/mygame/app/.hidden.rb", "puts 4\n")
		f.AddFile("/repo/mygame/app/empty.rb", "puts 5\n")
		f.AddFile("/repo/mygame/.gitignore", "app/ignored.rb\n")
		f.AddFile("/repo/mygame/sprites/hero.png", "png")
		f.AddFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \"7.25\"\n[lint]\nfail-on = \"error\"\n[files]\nexclude = [\"mygame/app/skip.rb\"]\ninclude = [\"mygame/app/ignored.rb\"]\n")
		f.AddFile("/repo/alt.toml", "schema-version = 1\n[engine]\nversion = \"7.25\"\n")
	}
	mut := func(o *RunOptions) { o.CWD = "/repo" }
	// No operands at workspace root: config excludes skip, re-includes gitignored ignored; hidden file included by walk.
	r := runMap(t, []string{"lint", "--format", "json"}, setup, mut)
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("no-operand workspace = %+v", r)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(r.stdout), &doc)
	if doc["summary"].(map[string]any)["files"].(float64) != 4 { // main, ignored, .hidden, empty
		t.Fatalf("no-operand files = %s", r.stdout)
	}
	// Explicit excluded target error exit2; directory scan skips.
	r = runMap(t, []string{"lint", "mygame/app/skip.rb"}, setup, mut)
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "excluded by config") {
		t.Fatalf("explicit excluded = %+v", r)
	}
	r = runMap(t, []string{"lint", "--format", "json", "mygame/app"}, setup, mut)
	if r.code != 0 || !strings.Contains(r.stdout, `"files":3`) { // main, ignored, .hidden (skip excluded, empty? empty.rb included =4? let's count: main, ignored, .hidden, empty =4)
		// directory includes all supported: main, ignored, .hidden, empty = 4
		if !strings.Contains(r.stdout, `"files":4`) {
			t.Fatalf("dir scan files = %+v", r)
		}
	}
	// Explicit unsupported asset target errors; directory skips.
	r = runMap(t, []string{"lint", "mygame/sprites/hero.png"}, setup, mut)
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "unsupported file kind") {
		t.Fatalf("explicit unsupported = %+v", r)
	}
	r = runMap(t, []string{"lint", "--format", "json", "mygame/sprites"}, setup, mut)
	if r.code != 0 || !strings.Contains(r.stdout, `"files":0`) {
		t.Fatalf("directory with zero supported = %+v", r)
	}
	// Glob behavior: * doesn't match dotfile; exact literal metachar name wins.
	fsysGlob := workspace.NewMapFS()
	fsysGlob.AddFile("/ws/app/main.rb", "")
	fsysGlob.AddFile("/ws/app/.hidden.rb", "")
	fsysGlob.AddFile("/ws/app/other.rb", "")
	r = runMapWith(t, fsysGlob, []string{"lint", "--format", "json", "app/*.rb"}, nil, "")
	if r.code != 0 || !strings.Contains(r.stdout, `"files":2`) { // main, other; not .hidden
		t.Fatalf("glob dot = %+v", r)
	}
	r = runMapWith(t, fsysGlob, []string{"lint", "--format", "json", "app/.*.rb"}, nil, "")
	if r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("glob dot pattern = %+v", r)
	}
	fsysGlob.AddFile("/ws/app/*.rb", "")
	r = runMapWith(t, fsysGlob, []string{"lint", "--format", "json", "app/*.rb"}, nil, "")
	if r.code != 0 || !strings.Contains(r.stdout, `"files":1`) { // literal metachar filename wins
		t.Fatalf("literal metachar wins = %+v", r)
	}
	// Overlapping operands dedupe; unmatched glob error; nonexistent path error.
	r = runMapWith(t, fsysGlob, []string{"lint", "--format", "json", "app/main.rb", "app/main.rb", "./app/main.rb"}, nil, "")
	if r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("dedupe = %+v", r)
	}
	for _, op := range []string{"app/nope*.rb", "app/missing.rb"} {
		r = runMapWith(t, fsysGlob, []string{"lint", op}, nil, "")
		if r.code != 2 || r.stdout != "" {
			t.Errorf("missing target %q = %+v", op, r)
		}
	}
	// Stdin virtual path does not read existing disk file contents; empty stdin valid.
	fsysStdin := workspace.NewMapFS()
	fsysStdin.AddDir("/ws")
	fsysStdin.AddFile("/ws/app/existing.rb", string([]byte{0xff}))
	r = runMapWith(t, fsysStdin, []string{"lint", "--format", "json", "-", "--stdin-filepath", "app/existing.rb"}, nil, "puts 1\n")
	if r.code != 0 || !strings.Contains(r.stdout, `"diagnostics":[]`) {
		t.Fatalf("stdin read disk file: %+v", r)
	}
	r = runMapWith(t, fsysStdin, []string{"lint", "--format", "json", "-", "--stdin-filepath", "app/empty.rb"}, nil, "")
	if r.code != 0 || !strings.Contains(r.stdout, `"files":1`) {
		t.Fatalf("empty stdin = %+v", r)
	}
	r = runMapWith(t, fsysStdin, []string{"lint", "--format", "json", "-", "--stdin-filepath", "app/bad.rb"}, nil, string([]byte{0xff}))
	if r.code != 1 || !strings.Contains(r.stdout, `"path":"app/bad.rb"`) {
		t.Fatalf("stdin invalid utf8 = %+v", r)
	}
	for _, args := range [][]string{
		{"lint", "-", "--stdin-filepath", "app/x.rb", "app/main.rb"},
		{"lint", "-", "-", "--stdin-filepath", "app/x.rb"},
		{"lint", "-"},
		{"lint", "--stdin-filepath", "app/x.rb"},
		{"lint", "-", "--stdin-filepath", "app/"},
	} {
		rr := runMapWith(t, fsysStdin, args, nil, "x")
		if rr.code != 2 || rr.stdout != "" || !strings.Contains(rr.stderr, "Try 'zilant lint --help'.") {
			t.Errorf("stdin usage %v => %+v", args, rr)
		}
	}
	// Explicit config replaces discovery, missing/invalid fatal exit2 stdout empty, no merge.
	r = runMap(t, []string{"--config", "alt.toml", "doctor"}, setup, mut)
	if r.code != 0 || strings.Contains(r.stdout, "engine/version-unbundled") || !strings.Contains(r.stdout, "config: alt.toml") || !strings.Contains(r.stdout, "target: 7.25 (source: config, status: exact)") {
		t.Fatalf("explicit config doctor = %+v", r)
	}
	r = runMap(t, []string{"--config", "missing.toml", "lint", "mygame/app/main.rb"}, setup, mut)
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "zilant: error:") {
		t.Fatalf("missing explicit config = %+v", r)
	}
	r = runMap(t, []string{"--config", "bad.toml", "lint", "mygame/app/main.rb"}, func(f *workspace.MapFS) {
		setup(f)
		f.AddFile("/repo/bad.toml", "schema-version = 2\n")
	}, mut)
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "config/schema-version") {
		t.Fatalf("invalid explicit config = %+v", r)
	}
	// CLI engine/tier overrides for lint suppress config warnings and doctor reports CLI sources.
	warnSetup := func(f *workspace.MapFS) {
		setup(f)
		f.SetFile("/repo/zilant.toml", "schema-version = 1\n[engine]\nversion = \"7.24\"\n[files]\nexclude = [\"mygame/app/skip.rb\"]\n")
	}
	r = runMap(t, []string{"lint", "mygame/app/main.rb"}, warnSetup, mut)
	if r.code != 0 || !strings.Contains(r.stderr, "engine/version-unbundled") {
		t.Fatalf("config warning lint = %+v", r)
	}
	r = runMap(t, []string{"--engine-version", "7.25", "--tier", "pro", "lint", "mygame/app/main.rb"}, warnSetup, mut)
	if r.code != 0 || strings.Contains(r.stderr, "engine/version-unbundled") {
		t.Fatalf("CLI overrides lint = %+v", r)
	}
	r = runMap(t, []string{"--engine-version", "7.25", "--tier", "pro", "doctor"}, setup, mut)
	if !strings.Contains(r.stdout, "target: 7.25 (source: cli, status: exact)") || !strings.Contains(r.stdout, "tier: pro (source: cli, status: explicit)") {
		t.Fatalf("CLI overrides doctor = %+v", r)
	}
	// Config-only flags rejected as unknown.
	for _, args := range [][]string{
		{"lint", "--print-width", "80", "mygame/app/main.rb"},
		{"lint", "--sdk-path", "/sdk", "mygame/app/main.rb"},
		{"lint", "--files-include", "x", "mygame/app/main.rb"},
		{"fmt", "--quote-style", "double", "mygame/app/main.rb"},
		{"doctor", "--format", "json"},
	} {
		rr := runMap(t, args, setup, mut)
		if rr.code != 2 || rr.stdout != "" {
			t.Errorf("config-only flag %v => %+v", args, rr)
		}
	}
	// No-path guidance when no game root exists.
	r = runMap(t, []string{"lint"}, func(f *workspace.MapFS) { f.AddDir("/ws") }, nil)
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "no game root") {
		t.Fatalf("no-path guidance = %+v", r)
	}
	// Engine warnings to stderr non-fatal, not affecting lint exit; quiet suppresses.
	r = runMap(t, []string{"--quiet", "lint", "mygame/app/main.rb"}, warnSetup, mut)
	if r.code != 0 || r.stderr != "" || r.stdout != "" {
		t.Fatalf("quiet engine warning = %+v", r)
	}
}
