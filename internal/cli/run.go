package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/workspace"
)

// TerminalCapabilities are injectable TTY/color capabilities for tests.
type TerminalCapabilities struct {
	StdoutTTY bool
	StderrTTY bool
	WindowsVT bool
}

// RunOptions configures the CLI run loop; zero values use real OS defaults.
type RunOptions struct {
	Args               []string
	Stdin              io.Reader
	Stdout             io.Writer
	Stderr             io.Writer
	FS                 workspace.FileSystem
	Env                map[string]string
	CWD                string
	Platform           string
	Capabilities       TerminalCapabilities
	Context            context.Context
	CancelExit         int
	Analyzer           Analyzer
	Formatter          Formatter
	FormatterValidator func(path string, original, formatted []byte) error
	Metadata           *metadata.Registry
}

type runState struct {
	verbose bool
	cli     *CLI
	p       *printer
}

type printer struct {
	stdout   io.Writer
	stderr   io.Writer
	broken   bool
	writeErr error
}

func (p *printer) out(s string) bool {
	if p.broken || p.writeErr != nil {
		return false
	}
	if _, err := io.WriteString(p.stdout, s); err != nil {
		if isBrokenPipe(err) {
			p.broken = true
		} else {
			p.writeErr = err
		}
		return false
	}
	return true
}

func (p *printer) outBytes(b []byte) bool {
	if p.broken || p.writeErr != nil {
		return false
	}
	if _, err := p.stdout.Write(b); err != nil {
		if isBrokenPipe(err) {
			p.broken = true
		} else {
			p.writeErr = err
		}
		return false
	}
	return true
}

func (p *printer) err(s string) {
	if p.stderr == nil {
		return
	}
	if _, err := io.WriteString(p.stderr, s); err != nil {
		// Broken stderr pipe is ignored quietly (F03-R12).
		_ = err
	}
}

func (p *printer) brokenOrError() bool {
	return p.broken || p.writeErr != nil
}

func isBrokenPipe(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.ErrClosedPipe) || errors.Is(err, os.ErrClosed) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "broken pipe") || strings.Contains(msg, "epipe")
}

// Run executes the CLI with captured streams and returns the process exit code.
// It never calls os.Exit, recovers top-level panics, and keeps machine output
// buffered so internal errors cannot leave partial JSON/SARIF on stdout.
func Run(opts RunOptions) (exit int) {
	state := &runState{}
	defer func() {
		if r := recover(); r != nil {
			stderr := opts.Stderr
			if stderr == nil {
				stderr = os.Stderr
			}
			fmt.Fprintf(stderr, "zilant: internal error: %v\n", r)
			if state.verbose {
				_, _ = stderr.Write(debug.Stack())
			}
			exit = 2
		}
	}()
	return run(opts, state)
}

func run(opts RunOptions, state *runState) int {
	if opts.Stdin == nil {
		opts.Stdin = strings.NewReader("")
	}
	if opts.Stdout == nil {
		opts.Stdout = io.Discard
	}
	if opts.Stderr == nil {
		opts.Stderr = io.Discard
	}
	if opts.FS == nil {
		opts.FS = workspace.OSFS{}
	}
	if opts.Env == nil {
		opts.Env = map[string]string{}
		for _, kv := range os.Environ() {
			if i := strings.IndexByte(kv, '='); i > 0 {
				opts.Env[kv[:i]] = kv[i+1:]
			}
		}
	}
	if opts.Platform == "" {
		opts.Platform = runtime.GOOS
	}
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if opts.CancelExit == 0 {
		opts.CancelExit = 130
	}
	if opts.CWD == "" {
		if cwd, err := opts.FS.Getwd(); err == nil {
			opts.CWD = workspace.CanonicalAbsolute(cwd)
		} else if cwd, err := os.Getwd(); err == nil {
			opts.CWD = workspace.CanonicalAbsolute(cwd)
		}
	}
	if opts.Platform != "windows" {
		// Non-Windows terminals do not need VT opt-in.
		opts.Capabilities.WindowsVT = true
	}
	p := &printer{stdout: opts.Stdout, stderr: opts.Stderr}
	state.p = p

	// No args: top-level help on stdout, exit 0.
	if len(opts.Args) == 0 {
		text, err := renderHelp("", false)
		if err != nil {
			p.err("zilant: internal error: " + err.Error() + "\n")
			return 2
		}
		p.out(text)
		return finalCode(p, 0)
	}

	parsed, perr := parseCLI(opts.Args)
	if perr != nil {
		cmd := parseErrorCommand(perr, opts.Args)
		writeUsage(p, opts, nil, perr.Error(), cmd)
		return 2
	}
	state.cli = &parsed.CLI
	state.verbose = parsed.CLI.Verbose
	cli := &parsed.CLI

	// Help takes precedence over config/operand validation and quiet/verbose conflict.
	if cli.Help {
		target := parsed.Command
		if target != "help" && target != "" && !isFixedCommand(target) {
			target = ""
		}
		text, err := renderHelp(target, outputColor(cli, opts, true))
		if err != nil {
			p.err("zilant: internal error: " + err.Error() + "\n")
			return 2
		}
		p.out(text)
		return finalCode(p, 0)
	}
	if parsed.Command == "help" {
		target := strings.TrimSpace(cli.HelpCmd.Command)
		if target == "" {
			text, err := renderHelp("", outputColor(cli, opts, true))
			if err != nil {
				p.err("zilant: internal error: " + err.Error() + "\n")
				return 2
			}
			p.out(text)
			return finalCode(p, 0)
		}
		if !isFixedCommand(target) {
			writeUsage(p, opts, cli, fmt.Sprintf("unknown help command %q", target), "")
			return 2
		}
		text, err := renderHelp(target, outputColor(cli, opts, true))
		if err != nil {
			p.err("zilant: internal error: " + err.Error() + "\n")
			return 2
		}
		p.out(text)
		return finalCode(p, 0)
	}

	// Global flag validation.
	if cli.Quiet && cli.Verbose {
		writeUsage(p, opts, cli, "--quiet and --verbose cannot be used together", parsed.Command)
		return 2
	}
	if cli.Color != "" && cli.Color != "auto" && cli.Color != "always" && cli.Color != "never" {
		writeUsage(p, opts, cli, "--color must be one of: auto, always, never", parsed.Command)
		return 2
	}
	if cli.Tier != "" && cli.Tier != "standard" && cli.Tier != "indie" && cli.Tier != "pro" {
		writeUsage(p, opts, cli, "--tier must be one of: standard, indie, pro", parsed.Command)
		return 2
	}

	// Version flag/command (no config/FS probes).
	if cli.Version || parsed.Command == "version" {
		code := runVersion(&opts, cli, p)
		return finalCode(p, code)
	}

	if parsed.Command == "" {
		// Flags without a command: show top-level help.
		text, err := renderHelp("", outputColor(cli, opts, true))
		if err != nil {
			p.err("zilant: internal error: " + err.Error() + "\n")
			return 2
		}
		p.out(text)
		return finalCode(p, 0)
	}

	if err := opts.Context.Err(); err != nil {
		writeCanceled(p, opts, cli)
		return opts.CancelExit
	}

	// Load embedded metadata once for consumers that need it.
	if opts.Metadata == nil {
		reg, err := metadata.Default()
		if err != nil {
			fatalLine(p, opts, cli, "internal error: embedded metadata unavailable: "+err.Error())
			return 2
		}
		opts.Metadata = reg
	}

	var code int
	switch parsed.Command {
	case "lint":
		code = runLint(&opts, parsed, p, state)
	case "fmt":
		code = runFmt(&opts, parsed, p, state)
	case "doctor":
		code = runDoctor(&opts, parsed, p, state)
	case "lsp":
		code = runLSP(&opts, parsed, p, state)
	default:
		writeUsage(p, opts, cli, fmt.Sprintf("unknown command %q", parsed.Command), "")
		return 2
	}
	return finalCode(p, code)
}

func finalCode(p *printer, code int) int {
	if p.broken {
		return 0
	}
	if p.writeErr != nil {
		return 2
	}
	return code
}

func writeCanceled(p *printer, opts RunOptions, cli *CLI) {
	line := "zilant: canceled\n"
	if cli != nil && cli.Color == "always" {
		line = "\x1b[31mzilant: canceled\x1b[0m\n"
	}
	p.err(line)
	_ = opts
}

func outputColor(cli *CLI, opts RunOptions, stdout bool) bool {
	mode := "auto"
	if cli != nil && cli.Color != "" {
		mode = cli.Color
	}
	switch mode {
	case "never":
		return false
	case "always":
		return true
	}
	tty := opts.Capabilities.StderrTTY
	if stdout {
		tty = opts.Capabilities.StdoutTTY
	}
	if !tty {
		return false
	}
	if v, ok := opts.Env["NO_COLOR"]; ok && v != "" {
		return false
	}
	if strings.EqualFold(opts.Env["TERM"], "dumb") {
		return false
	}
	if opts.Platform == "windows" && !opts.Capabilities.WindowsVT {
		return false
	}
	return true
}

func writeUsage(p *printer, opts RunOptions, cli *CLI, msg, command string) {
	msg = strings.TrimSpace(msg)
	prefix := "zilant: error: "
	if outputColor(cli, opts, false) {
		prefix = "\x1b[31mzilant: error:\x1b[0m "
	}
	p.err(prefix + msg + "\n")
	hint := "Try 'zilant --help'.\n"
	if command != "" && isFixedCommand(command) {
		hint = fmt.Sprintf("Try 'zilant %s --help'.\n", command)
	}
	p.err(hint)
}

func fatalLine(p *printer, opts RunOptions, cli *CLI, msg string) {
	prefix := "zilant: error: "
	if outputColor(cli, opts, false) {
		prefix = "\x1b[31mzilant: error:\x1b[0m "
	}
	p.err(prefix + msg + "\n")
}

func formatDiagLine(d diag.Diagnostic, color, quiet bool) string {
	return diag.FormatDiagnostic(d, diag.HumanOptions{Color: color, Quiet: quiet})
}

func reportConfigDiagnostics(p *printer, opts RunOptions, cli *CLI, diags []diag.Diagnostic) {
	col := outputColor(cli, opts, false)
	for _, d := range diags {
		if d.Severity == diag.SeverityWarning {
			p.err(formatDiagLine(d, col, false) + "\n")
		} else {
			p.err(formatDiagLine(d, col, false) + "\n")
		}
	}
}

func flagWasSet(parsed *parsedCLI, name string) bool {
	if parsed == nil || parsed.Context == nil {
		return false
	}
	for _, p := range parsed.Context.Path {
		if p.Flag != nil && p.Flag.Name == name && p.Flag.Set {
			return true
		}
	}
	return false
}

func isCanceled(ctx context.Context) bool {
	return ctx != nil && ctx.Err() != nil
}
