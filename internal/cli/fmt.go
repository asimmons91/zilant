package cli

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/diff"
	"github.com/asimmons91/zilant/internal/encoding"
	"github.com/asimmons91/zilant/internal/formatio"
)

// Formatter is the F03 formatter shell boundary; feature engines plug in here.
type Formatter interface {
	Format(path string, content []byte) ([]byte, []diag.Diagnostic, error)
}

type defaultFormatter struct{}

func (defaultFormatter) Format(path string, content []byte) ([]byte, []diag.Diagnostic, error) {
	if line, col, _, ok := encoding.FirstInvalidUTF8(content); !ok {
		return nil, []diag.Diagnostic{{
			Path: path,
			Range: diag.Range{
				Start: diag.Pos{Line: line, Column: col},
				End:   diag.Pos{Line: line, Column: col + 1},
			},
			Severity: diag.SeverityError,
			Code:     "syntax/invalid-utf8",
			Message:  "invalid UTF-8 source encoding",
			Provider: "syntax",
		}}, nil
	}
	return content, nil, nil
}

type formatOutcome struct {
	formatted []byte
	changed   bool
	syntax    bool
	diags     []diag.Diagnostic
}

func validateFormattedOutput(formatter Formatter, validator func(string, []byte, []byte) error, path string, original, formatted []byte) error {
	second, diags, err := formatter.Format(path, formatted)
	if err != nil {
		return fmt.Errorf("reparse failed: %w", err)
	}
	if len(diags) > 0 {
		return fmt.Errorf("formatted output has syntax/encoding diagnostics")
	}
	if !bytes.Equal(second, formatted) {
		return fmt.Errorf("formatter is not idempotent")
	}
	if validator != nil {
		if err := validator(path, original, formatted); err != nil {
			return fmt.Errorf("AST/directive validation failed: %w", err)
		}
	}
	return nil
}

func formatOne(formatter Formatter, validator func(string, []byte, []byte) error, path string, content []byte) (formatOutcome, error) {
	formatted, diags, err := formatter.Format(path, content)
	if err != nil {
		return formatOutcome{}, err
	}
	if len(diags) > 0 {
		return formatOutcome{diags: diags, syntax: true}, nil
	}
	if err := validateFormattedOutput(formatter, validator, path, content, formatted); err != nil {
		return formatOutcome{}, err
	}
	return formatOutcome{formatted: formatted, changed: !bytes.Equal(content, formatted)}, nil
}

func runFmt(opts *RunOptions, parsed *parsedCLI, p *printer, state *runState) int {
	rt := newRuntime(opts, parsed, p)
	cli := rt.cli
	cmd := &cli.Fmt
	stdinInfo, ue := parseStdinOperands(opts.FS, rt.cwd, opts.Platform, cmd.Operands, cmd.StdinFilepath, flagWasSet(parsed, "stdin-filepath"))
	if ue != nil {
		ue.command = "fmt"
		writeUsage(p, *opts, cli, ue.msg, "fmt")
		return 2
	}
	resolved, cf, err := rt.resolveTargets(parsed, stdinInfo, fmtSupported)
	if err != nil {
		if isCanceled(opts.Context) {
			writeCanceled(p, *opts, cli)
			return opts.CancelExit
		}
		if isTargetFailure(err) {
			fatalLine(p, *opts, cli, err.Error())
			return 2
		}
		fatalLine(p, *opts, cli, "internal error: "+err.Error())
		return 2
	}
	if cf != nil {
		return rt.handleConfigFailure(cf)
	}
	rt.printEngineWarnings(resolved.contexts)
	rt.printMisplacedWarnings(resolved.contexts)
	rt.printVerbose(resolved.contexts, len(resolved.targets))

	formatter := opts.Formatter
	if formatter == nil {
		formatter = defaultFormatter{}
	}
	validator := opts.FormatterValidator

	// Stdin modes.
	if stdinInfo.isStdin {
		content, rerr := io.ReadAll(opts.Stdin)
		if rerr != nil {
			fatalLine(p, *opts, cli, "cannot read stdin: "+rerr.Error())
			return 2
		}
		rec := stdinInfo.record
		display := rec.RawPath
		outcome, ferr := formatOne(formatter, validator, rec.AbsPath, content)
		if ferr != nil {
			fatalLine(p, *opts, cli, fmt.Sprintf("internal error: formatter validation failed for %s: %s", display, ferr.Error()))
			return 2
		}
		if outcome.syntax {
			for _, d := range outcome.diags {
				d.Path = display
				p.err(formatDiagLine(d, rt.errColor, false) + "\n")
			}
		}
		// Diff modes.
		if cmd.Diff {
			if !outcome.syntax && outcome.changed {
				p.out(diff.Unified(content, outcome.formatted, display, diff.Palette{Enabled: rt.outColor}))
			}
			if p.brokenOrError() {
				return finalCode(p, 0)
			}
			if outcome.syntax {
				return 1
			}
			if cmd.Check && outcome.changed {
				return 1
			}
			return 0
		}
		if cmd.Check {
			var sb strings.Builder
			if !outcome.syntax && outcome.changed {
				sb.WriteString(display + "\n")
			}
			if !cli.Quiet {
				would, already, failed := 0, 0, 0
				if outcome.syntax {
					failed = 1
				} else if outcome.changed {
					would = 1
				} else {
					already = 1
				}
				sb.WriteString(colorFmtCheckSummary(would, already, failed, rt.outColor) + "\n")
			}
			p.out(sb.String())
			if outcome.syntax || outcome.changed {
				return 1
			}
			return 0
		}
		// Default stdin: exact formatted content only.
		if outcome.syntax {
			return 1
		}
		p.outBytes(outcome.formatted)
		return 0
	}

	// Filesystem mode.
	var diffBuf strings.Builder
	var checkList []string
	formattedCount, unchangedCount, failedCount := 0, 0, 0
	wouldReformat, alreadyFormatted := 0, 0
	diffChanged := false
	for _, t := range resolved.targets {
		if err := opts.Context.Err(); err != nil {
			writeCanceled(p, *opts, cli)
			return opts.CancelExit
		}
		content, rerr := opts.FS.ReadFile(t.Path)
		if rerr != nil {
			fatalLine(p, *opts, cli, fmt.Sprintf("cannot read %s: %v", t.Display, rerr))
			return 2
		}
		outcome, ferr := formatOne(formatter, validator, t.Path, content)
		if ferr != nil {
			if isCanceled(opts.Context) {
				writeCanceled(p, *opts, cli)
				return opts.CancelExit
			}
			fatalLine(p, *opts, cli, fmt.Sprintf("internal error: formatter validation failed for %s: %s", t.Display, ferr.Error()))
			return 2
		}
		if outcome.syntax {
			for _, d := range outcome.diags {
				d.Path = t.Display
				p.err(formatDiagLine(d, rt.errColor, false) + "\n")
			}
			failedCount++
			continue
		}
		if !outcome.changed {
			unchangedCount++
			alreadyFormatted++
			continue
		}
		if cmd.Diff {
			diffChanged = true
			diffBuf.WriteString(diff.Unified(content, outcome.formatted, t.Display, diff.Palette{Enabled: rt.outColor}))
			if cmd.Check {
				wouldReformat++
			} else {
				formattedCount++
			}
			continue
		}
		if cmd.Check {
			checkList = append(checkList, t.Display)
			wouldReformat++
			continue
		}
		if t.Record != nil && t.Record.SymlinkStatus == "explicit-external-symlink" {
			fatalLine(p, *opts, cli, fmt.Sprintf("refusing to write external symlink target: %s", t.Display))
			return 2
		}
		// Default in-place atomic write.
		if werr := formatio.AtomicWrite(t.Path, outcome.formatted, 0o644); werr != nil {
			fatalLine(p, *opts, cli, fmt.Sprintf("cannot write %s: %v", t.Display, werr))
			return 2
		}
		formattedCount++
	}
	if p.brokenOrError() {
		return finalCode(p, 0)
	}
	if cmd.Diff {
		p.out(diffBuf.String())
		if p.broken || p.writeErr != nil {
			return finalCode(p, 0)
		}
		if cmd.Check {
			if diffChanged || failedCount > 0 {
				return 1
			}
			return 0
		}
		if failedCount > 0 {
			return 1
		}
		return 0
	}
	if cmd.Check {
		var sb strings.Builder
		for _, path := range checkList {
			sb.WriteString(path + "\n")
		}
		if !cli.Quiet {
			sb.WriteString(colorFmtCheckSummary(wouldReformat, alreadyFormatted, failedCount, rt.outColor) + "\n")
		}
		p.out(sb.String())
		if wouldReformat > 0 || failedCount > 0 {
			return 1
		}
		return 0
	}
	if !cli.Quiet {
		p.out(colorFmtInPlaceSummary(formattedCount, unchangedCount, failedCount, rt.outColor) + "\n")
	}
	if failedCount > 0 {
		return 1
	}
	return 0
}

func colorFmtInPlaceSummary(formatted, unchanged, failed int, color bool) string {
	plain := fmt.Sprintf("Formatted %d file(s), %d unchanged, %d failed to format.", formatted, unchanged, failed)
	if !color {
		return plain
	}
	return fmt.Sprintf("\x1b[32mFormatted %d file(s)\x1b[0m, \x1b[2m%d unchanged\x1b[0m, \x1b[31m%d failed to format\x1b[0m.", formatted, unchanged, failed)
}

func colorFmtCheckSummary(would, already, failed int, color bool) string {
	plain := fmt.Sprintf("%d file(s) would be reformatted, %d already formatted, %d failed to format.", would, already, failed)
	if !color {
		return plain
	}
	return fmt.Sprintf("\x1b[33m%d file(s) would be reformatted\x1b[0m, \x1b[2m%d already formatted\x1b[0m, \x1b[31m%d failed to format\x1b[0m.", would, already, failed)
}
