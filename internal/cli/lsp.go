package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/asimmons91/zilant/internal/buildinfo"
	"github.com/asimmons91/zilant/internal/config"
	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

const maxLSPMessageBytes = 16 << 20

type lspFrame struct {
	body []byte
	err  error
	eof  bool
}

func readLSPFrames(r io.Reader) <-chan lspFrame {
	ch := make(chan lspFrame)
	go func() {
		defer close(ch)
		br := bufio.NewReader(r)
		for {
			contentLength := -1
			sawBlank := false
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					if err == io.EOF && line == "" {
						ch <- lspFrame{eof: true}
						return
					}
					if err != io.EOF {
						ch <- lspFrame{err: err}
						return
					}
				}
				trimmed := strings.TrimRight(line, "\r\n")
				if trimmed == "" {
					sawBlank = true
					break
				}
				if colon := strings.IndexByte(trimmed, ':'); colon > 0 {
					name := strings.ToLower(strings.TrimSpace(trimmed[:colon]))
					value := strings.TrimSpace(trimmed[colon+1:])
					if name == "content-length" {
						n, perr := strconv.Atoi(value)
						if perr != nil || n < 0 || n > maxLSPMessageBytes {
							ch <- lspFrame{err: fmt.Errorf("invalid Content-Length")}
							return
						}
						contentLength = n
					}
				}
				if err == io.EOF {
					// EOF after header without blank line / body.
					ch <- lspFrame{err: fmt.Errorf("unexpected EOF in message headers")}
					return
				}
			}
			if !sawBlank {
				ch <- lspFrame{eof: true}
				return
			}
			if contentLength < 0 {
				ch <- lspFrame{err: fmt.Errorf("missing Content-Length header")}
				return
			}
			body := make([]byte, contentLength)
			if _, err := io.ReadFull(br, body); err != nil {
				ch <- lspFrame{err: fmt.Errorf("unexpected EOF in message body")}
				return
			}
			ch <- lspFrame{body: body}
		}
	}()
	return ch
}

func lspWrite(p *printer, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	frame := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	if !p.out(frame) {
		if p.broken {
			return io.ErrClosedPipe
		}
		return p.writeErr
	}
	if !p.outBytes(body) {
		if p.broken {
			return io.ErrClosedPipe
		}
		return p.writeErr
	}
	return nil
}

func lspResponse(id json.RawMessage, result any) map[string]any {
	m := map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
	return m
}

func lspErrorResponse(id json.RawMessage, code int, message string) map[string]any {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	}
}

func runLSP(opts *RunOptions, parsed *parsedCLI, p *printer, state *runState) int {
	rt := newRuntime(opts, parsed, p)
	cli := rt.cli
	log := func(level, msg string) {
		if cli.Quiet && level != "error" {
			return
		}
		if level == "debug" && !cli.Verbose {
			return
		}
		p.err("zilant-lsp: " + msg + "\n")
	}

	// Validate explicit config at startup (CLI startup/config failure -> exit 2).
	// Discovered invalid config is reported via logs/logMessage and analysis
	// continues best-effort with last-known-good/defaults (F04-R10).
	workspaceRoot := rt.cwd
	if vcs, ok := findVCSRoot(opts.FS, rt.cwd); ok {
		workspaceRoot = vcs
	} else if gr, err := workspace.FindGameRoot(opts.FS, rt.cwd); err == nil && gr != nil {
		workspaceRoot = gr.Root
	}
	ctx, cf, err := rt.contextForRoots(workspaceRoot, workspaceRoot)
	if err != nil {
		fatalLine(p, *opts, cli, "internal error: "+err.Error())
		return 2
	}
	var startupDiagnostics []diag.Diagnostic
	if cf != nil {
		if rt.explicitSet {
			return rt.handleConfigFailure(cf)
		}
		log("error", "config error: "+cf.msg)
		for _, d := range cf.diags {
			startupDiagnostics = append(startupDiagnostics, d)
		}
		if len(startupDiagnostics) == 0 {
			startupDiagnostics = append(startupDiagnostics, diag.Diagnostic{
				Path: workspaceRoot, Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}},
				Severity: diag.SeverityError, Code: "config/error", Message: cf.msg, Provider: "config",
			})
		}
		// Best-effort defaults context so the server shell continues.
		ctx = &rootContext{Key: "lsp-default", Effective: config.Default(workspaceRoot, ""), Snapshot: config.ScopeSnapshot{Status: "config-error"}}
	} else if ctx != nil {
		for _, d := range ctx.Snapshot.Diagnostics {
			if d.Severity == diag.SeverityWarning {
				startupDiagnostics = append(startupDiagnostics, d)
			}
		}
	}

	log("debug", "starting language server shell (stdio JSON-RPC)")
	frames := readLSPFrames(opts.Stdin)
	shutdownReceived := false
	initialized := false
	sendStartupDiagnostics := func() {
		if len(startupDiagnostics) == 0 && (ctx == nil || ctx.Engine == nil || len(ctx.Engine.Warnings) == 0) {
			return
		}
		var msgs []string
		for _, d := range startupDiagnostics {
			msgs = append(msgs, formatDiagLine(d, false, true))
		}
		_ = lspWrite(p, map[string]any{
			"jsonrpc": "2.0",
			"method":  "window/logMessage",
			"params":  map[string]any{"type": 2, "message": strings.Join(msgs, "\n")},
		})
		if ctx != nil && ctx.Engine != nil {
			for _, w := range ctx.Engine.Warnings {
				_ = lspWrite(p, map[string]any{
					"jsonrpc": "2.0",
					"method":  "window/logMessage",
					"params":  map[string]any{"type": 2, "message": fmt.Sprintf("[%s] %s", w.Code, w.Message)},
				})
			}
		}
	}
	for {
		if opts.Context != nil && opts.Context.Err() != nil {
			writeCanceled(p, *opts, cli)
			return opts.CancelExit
		}
		select {
		case <-opts.Context.Done():
			writeCanceled(p, *opts, cli)
			return opts.CancelExit
		case frame, ok := <-frames:
			if !ok {
				if shutdownReceived {
					return 0
				}
				return 1
			}
			if frame.eof {
				log("debug", "stdin EOF")
				if shutdownReceived {
					return 0
				}
				return 1
			}
			if frame.err != nil {
				log("error", "transport error: "+frame.err.Error())
				return 1
			}
			code, done := handleLSPMessage(frame.body, p, log, &shutdownReceived, &initialized, sendStartupDiagnostics)
			if done {
				return code
			}
			if p.broken {
				return 0
			}
			if p.writeErr != nil {
				return 1
			}
		}
	}
}

func handleLSPMessage(body []byte, p *printer, log func(string, string), shutdown *bool, initialized *bool, sendStartup func()) (int, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		log("error", "malformed JSON-RPC message: "+err.Error())
		_ = lspWrite(p, lspErrorResponse(nil, -32700, "Parse error"))
		return 0, false
	}
	id, hasID := raw["id"]
	if !hasID {
		id = nil
	}
	methodRaw, hasMethod := raw["method"]
	if !hasMethod {
		if hasID {
			// A response/unknown message with id but no method is an invalid request.
			_ = lspWrite(p, lspErrorResponse(id, -32600, "Invalid Request"))
		}
		return 0, false
	}
	var method string
	if err := json.Unmarshal(methodRaw, &method); err != nil || method == "" {
		if hasID {
			_ = lspWrite(p, lspErrorResponse(id, -32600, "Invalid Request"))
		}
		return 0, false
	}
	isRequest := hasID
	switch method {
	case "initialize":
		if !isRequest {
			return 0, false
		}
		result := map[string]any{
			"capabilities": map[string]any{
				"textDocumentSync": 1,
			},
			"serverInfo": map[string]any{"name": "zilant", "version": buildinfo.DisplayVersion()},
		}
		_ = lspWrite(p, lspResponse(id, result))
	case "initialized":
		*initialized = true
		sendStartup()
	case "shutdown":
		if !isRequest {
			return 0, false
		}
		*shutdown = true
		_ = lspWrite(p, lspResponse(id, nil))
	case "exit":
		if *shutdown {
			return 0, true
		}
		return 1, true
	default:
		if isRequest {
			_ = lspWrite(p, lspErrorResponse(id, -32601, "Method not found"))
		} else {
			log("debug", "notification "+method)
		}
	}
	return 0, false
}
