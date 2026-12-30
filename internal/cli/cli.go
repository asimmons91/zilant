// Package cli implements Zilant's F03 Kong-based CLI shell, shared output
// contracts, help/version/doctor/LSP commands, and lint/fmt command pipelines.
package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/alecthomas/kong"
)

type LintCmd struct {
	Format        string   `default:"text" help:"Output format: text, json, or sarif."`
	Providers     []string `name:"provider" help:"Only report diagnostics from provider (repeatable/comma-separated)."`
	Rules         []string `name:"rule" help:"Only report rules (repeatable/comma-separated)."`
	ExcludeRules  []string `name:"exclude-rule" help:"Exclude rules (repeatable/comma-separated)."`
	FailOn        string   `name:"fail-on" help:"Minimum severity that fails: error, warning, info, or hint."`
	Fix           bool     `help:"Apply safe fixes."`
	UnsafeFixes   bool     `name:"unsafe-fixes" help:"Also apply unsafe fixes (requires --fix)."`
	StdinFilepath string   `name:"stdin-filepath" placeholder:"PATH" help:"Virtual path for stdin input."`
	Operands      []string `arg:"" optional:"" help:"Files, globs, directories, or - for stdin."`
}

type FmtCmd struct {
	Check         bool     `help:"Report files needing formatting without writing."`
	Diff          bool     `help:"Print unified diffs without writing."`
	StdinFilepath string   `name:"stdin-filepath" placeholder:"PATH" help:"Virtual path for stdin input."`
	Operands      []string `arg:"" optional:"" help:"Files, globs, directories, or - for stdin."`
}

type DoctorCmd struct{}

type VersionCmd struct{}

type HelpCmd struct {
	Command string `arg:"" optional:"" help:"Command to show help for."`
}

type LSPCmd struct{}

// CLI is the single explicit Kong command registry for v1. Fixed commands are
// lsp, lint, fmt, doctor, version, help plus global flags.
type CLI struct {
	Help          bool   `short:"h" help:"Show help for the command."`
	Version       bool   `help:"Show version information."`
	Quiet         bool   `help:"Suppress non-essential human output."`
	Verbose       bool   `help:"Enable verbose diagnostics on stderr."`
	Color         string `default:"auto" help:"Color output: auto, always, or never."`
	Config        string `placeholder:"PATH" help:"Use an explicit zilant.toml path (replaces discovery)."`
	EngineVersion string `name:"engine-version" placeholder:"VERSION" help:"Override target DragonRuby version."`
	Tier          string `placeholder:"TIER" help:"Override engine tier: standard, indie, or pro."`

	LSP        LSPCmd     `cmd:"" name:"lsp" help:"Run the language server (JSON-RPC on stdio). Config-only settings come from zilant.toml."`
	Lint       LintCmd    `cmd:"" name:"lint" help:"Lint project files and report diagnostics. Rule severities/options/presets are config-only (zilant.toml)."`
	Fmt        FmtCmd     `cmd:"" name:"fmt" help:"Format project files. Formatter style options are config-only (zilant.toml); there are no style flags."`
	Doctor     DoctorCmd  `cmd:"" name:"doctor" help:"Report effective setup, config, and engine resolution, including config source details."`
	VersionCmd VersionCmd `cmd:"" name:"version" help:"Show version information."`
	HelpCmd    HelpCmd    `cmd:"" name:"help" help:"Show help for a command."`
}

// Run marks the root node runnable so Kong permits flag-only invocations
// (--version/--help/no command); Zilant owns dispatch/exit codes and never
// calls os.Exit from the parser.
func (c *CLI) Run() error { return nil }

var fixedCommands = []string{"lsp", "lint", "fmt", "doctor", "version", "help"}

func isFixedCommand(s string) bool {
	for _, c := range fixedCommands {
		if c == s {
			return true
		}
	}
	return false
}

const appDescription = "Zilant is a static-only analyzer for DragonRuby projects. Config-only settings (formatter style, rule severities/options, RBS paths, asset/file patterns, and engine SDK path) live in zilant.toml; there are no CLI flags for them."

func newParser(cli *CLI, out io.Writer) (*kong.Kong, error) {
	if out == nil {
		out = io.Discard
	}
	return kong.New(cli,
		kong.Name("zilant"),
		kong.Description(appDescription),
		kong.NoDefaultHelp(),
		kong.ConfigureHelp(kong.HelpOptions{WrapUpperBound: 80, FlagsLast: true, ValueFormatter: kong.DefaultHelpValueFormatter}),
		kong.Writers(out, out),
	)
}

type parsedCLI struct {
	CLI      CLI
	Command  string
	Context  *kong.Context
	RawArgs  []string
	UsedNorm bool
}

func validateBooleanFlagValues(args []string) error {
	g := grammar()
	lookup := func(name string) (flagSpec, bool) {
		if spec, ok := g.global[name]; ok {
			return spec, true
		}
		for _, specs := range g.commands {
			if spec, ok := specs[name]; ok {
				return spec, true
			}
		}
		return flagSpec{}, false
	}
	lookupShort := func(r rune) (flagSpec, bool) {
		if spec, ok := g.globalShort[r]; ok {
			return spec, true
		}
		for _, shorts := range g.cmdShort {
			if spec, ok := shorts[r]; ok {
				return spec, true
			}
		}
		return flagSpec{}, false
	}
	terminated := false
	for _, tok := range args {
		if terminated {
			continue
		}
		if tok == "--" {
			terminated = true
			continue
		}
		if strings.HasPrefix(tok, "--") {
			body := tok[2:]
			eq := strings.IndexByte(body, '=')
			if eq < 0 {
				continue
			}
			name := body[:eq]
			if spec, ok := lookup(name); ok && !spec.takesValue {
				return fmt.Errorf("flag --%s does not take a value", name)
			}
			continue
		}
		if strings.HasPrefix(tok, "-") && len(tok) > 2 {
			body := tok[1:]
			eq := strings.IndexByte(body, '=')
			if eq < 0 {
				continue
			}
			name := body[:eq]
			runes := []rune(name)
			if len(runes) == 1 {
				if spec, ok := lookupShort(runes[0]); ok && !spec.takesValue {
					return fmt.Errorf("flag -%c does not take a value", runes[0])
				}
			}
		}
	}
	return nil
}

func parseCLI(args []string) (*parsedCLI, error) {
	if err := validateBooleanFlagValues(args); err != nil {
		return nil, err
	}
	var cli CLI
	parser, err := newParser(&cli, io.Discard)
	if err != nil {
		return nil, err
	}
	ctx, perr := parser.Parse(args)
	if perr == nil {
		return &parsedCLI{CLI: cli, Command: selectedCommand(ctx), Context: ctx, RawArgs: args}, nil
	}
	// Kong's slice positional cannot accept flags interspersed after operands;
	// normalize only when needed (flags moved ahead of operands) and retry.
	if norm, ok := normalizeArgs(args); ok && !equalArgs(norm, args) {
		var cli2 CLI
		parser2, err2 := newParser(&cli2, io.Discard)
		if err2 == nil {
			if ctx2, perr2 := parser2.Parse(norm); perr2 == nil {
				return &parsedCLI{CLI: cli2, Command: selectedCommand(ctx2), Context: ctx2, RawArgs: args, UsedNorm: true}, nil
			}
		}
	}
	return nil, perr
}

func selectedCommand(ctx *kong.Context) string {
	if ctx == nil {
		return ""
	}
	for _, p := range ctx.Path {
		if p.Command != nil {
			return p.Command.Name
		}
	}
	return ""
}

func equalArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type flagSpec struct {
	name       string
	takesValue bool
	short      rune
}

type grammarSpec struct {
	global      map[string]flagSpec
	globalShort map[rune]flagSpec
	commands    map[string]map[string]flagSpec
	cmdShort    map[string]map[rune]flagSpec
}

var cachedGrammar *grammarSpec

func grammar() *grammarSpec {
	if cachedGrammar != nil {
		return cachedGrammar
	}
	g := &grammarSpec{
		global: map[string]flagSpec{}, globalShort: map[rune]flagSpec{},
		commands: map[string]map[string]flagSpec{}, cmdShort: map[string]map[rune]flagSpec{},
	}
	root := reflect.TypeOf(CLI{})
	for i := 0; i < root.NumField(); i++ {
		f := root.Field(i)
		tag := f.Tag.Get("kong")
		_ = tag
		if hasStructTag(f, "cmd") {
			name := structTagValue(f, "name")
			if name == "" {
				name = kebab(f.Name)
			}
			specs, shorts := collectFlagSpecs(f.Type)
			g.commands[name] = specs
			g.cmdShort[name] = shorts
			continue
		}
		if hasStructTag(f, "arg") {
			continue
		}
		if spec, ok := makeFlagSpec(f); ok {
			g.global[spec.name] = spec
			if spec.short != 0 {
				g.globalShort[spec.short] = spec
			}
		}
	}
	cachedGrammar = g
	return g
}

func collectFlagSpecs(t reflect.Type) (map[string]flagSpec, map[rune]flagSpec) {
	specs := map[string]flagSpec{}
	shorts := map[rune]flagSpec{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if hasStructTag(f, "arg") {
			continue
		}
		if spec, ok := makeFlagSpec(f); ok {
			specs[spec.name] = spec
			if spec.short != 0 {
				shorts[spec.short] = spec
			}
		}
	}
	return specs, shorts
}

func makeFlagSpec(f reflect.StructField) (flagSpec, bool) {
	name := structTagValue(f, "name")
	if name == "" {
		name = kebab(f.Name)
	}
	if name == "" || name == "-" {
		return flagSpec{}, false
	}
	spec := flagSpec{name: name, takesValue: f.Type.Kind() != reflect.Bool}
	if s := structTagValue(f, "short"); s != "" {
		spec.short = []rune(s)[0]
	}
	return spec, true
}

func hasStructTag(f reflect.StructField, key string) bool {
	_, ok := f.Tag.Lookup(key)
	return ok
}

func structTagValue(f reflect.StructField, key string) string {
	tag := f.Tag.Get("kong")
	if tag == "" {
		tag = string(f.Tag)
	}
	// Prefer direct struct tags as written on our grammar.
	if v, ok := f.Tag.Lookup(key); ok {
		return v
	}
	_ = tag
	return ""
}

func kebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// normalizeArgs moves recognized flags ahead of operands (preserving relative
// flag order so last-occurrence-wins semantics hold) and places "--" before
// operands when flag parsing was terminated. It returns ok=false whenever it
// encounters a token it cannot safely classify, letting Kong produce the error.
func normalizeArgs(args []string) ([]string, bool) {
	g := grammar()
	var globalTokens []string
	var cmdTokens []string
	var operands []string
	command := ""
	terminated := false
	i := 0
	consumeFlag := func(spec flagSpec, tokens *[]string, hasEq bool) bool {
		if hasEq {
			*tokens = append(*tokens, args[i])
			i++
			return true
		}
		if !spec.takesValue {
			*tokens = append(*tokens, args[i])
			i++
			return true
		}
		if i+1 >= len(args) {
			return false
		}
		next := args[i+1]
		if next == "--" || (strings.HasPrefix(next, "-") && next != "-") {
			return false
		}
		*tokens = append(*tokens, args[i], next)
		i += 2
		return true
	}
	for i < len(args) {
		tok := args[i]
		if terminated {
			operands = append(operands, tok)
			i++
			continue
		}
		if tok == "--" {
			terminated = true
			i++
			continue
		}
		if tok == "-" {
			if command == "" {
				return nil, false
			}
			operands = append(operands, tok)
			i++
			continue
		}
		if strings.HasPrefix(tok, "--") {
			body := tok[2:]
			name := body
			hasEq := false
			if eq := strings.IndexByte(body, '='); eq >= 0 {
				name = body[:eq]
				hasEq = true
			}
			if command == "" {
				spec, ok := g.global[name]
				if !ok {
					return nil, false
				}
				if !consumeFlag(spec, &globalTokens, hasEq) {
					return nil, false
				}
				continue
			}
			// After command: command-specific flags first, then globals.
			if spec, ok := g.commands[command][name]; ok {
				if !consumeFlag(spec, &cmdTokens, hasEq) {
					return nil, false
				}
				continue
			}
			if spec, ok := g.global[name]; ok {
				if !consumeFlag(spec, &globalTokens, hasEq) {
					return nil, false
				}
				continue
			}
			return nil, false
		}
		if strings.HasPrefix(tok, "-") {
			runes := []rune(tok)
			if len(runes) != 2 {
				return nil, false
			}
			spec, ok := g.globalShort[runes[1]]
			if !ok && command != "" {
				spec, ok = g.cmdShort[command][runes[1]]
			}
			if !ok {
				return nil, false
			}
			if command == "" {
				if !consumeFlag(spec, &globalTokens, false) {
					return nil, false
				}
			} else if _, isGlobal := g.global[spec.name]; isGlobal {
				if !consumeFlag(spec, &globalTokens, false) {
					return nil, false
				}
			} else {
				if !consumeFlag(spec, &cmdTokens, false) {
					return nil, false
				}
			}
			continue
		}
		// Non-flag token.
		if command == "" {
			if !isFixedCommand(tok) {
				return nil, false
			}
			command = tok
			i++
			continue
		}
		operands = append(operands, tok)
		i++
	}
	if command == "" {
		return args, true
	}
	out := []string{command}
	out = append(out, globalTokens...)
	out = append(out, cmdTokens...)
	if terminated || operandsContainDash(operands) {
		out = append(out, "--")
	}
	out = append(out, operands...)
	return out, true
}

func operandsContainDash(operands []string) bool {
	for _, op := range operands {
		if op == "-" || strings.HasPrefix(op, "-") {
			return true
		}
	}
	return false
}

// renderHelp renders deterministic fixed-80-column help via Kong's help printer
// into an internal buffer (so terminal width cannot change output).
func renderHelp(command string, color bool) (string, error) {
	var buf bytes.Buffer
	var cli CLI
	parser, err := newParser(&cli, &buf)
	if err != nil {
		return "", err
	}
	args := []string{"--help"}
	if command != "" {
		args = []string{command, "--help"}
	}
	ctx, err := parser.Parse(args)
	if err != nil {
		return "", err
	}
	if err := kong.DefaultHelpPrinter(kong.HelpOptions{
		WrapUpperBound: 80,
		FlagsLast:      true,
		ValueFormatter: kong.DefaultHelpValueFormatter,
	}, ctx); err != nil {
		return "", err
	}
	text := buf.String()
	if color {
		text = styleHelp(text)
	}
	return text, nil
}

func styleHelp(text string) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(line, "Usage:") || strings.HasSuffix(trimmed, ":") && !strings.Contains(trimmed, " ") {
			lines[i] = "\x1b[1m" + line + "\x1b[0m"
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// usageError is a CLI usage/argument error (exit 2) with command-specific hint.
type usageError struct {
	msg     string
	command string
}

func (e *usageError) Error() string { return e.msg }

func (e *usageError) hint() string {
	if e.command != "" && isFixedCommand(e.command) {
		return fmt.Sprintf("Try 'zilant %s --help'.", e.command)
	}
	return "Try 'zilant --help'."
}

func parseErrorCommand(err error, args []string) string {
	var pe *kong.ParseError
	if errors.As(err, &pe) && pe.Context != nil {
		if c := selectedCommand(pe.Context); c != "" {
			return c
		}
	}
	// Conservative fallback: first non-flag token matching a fixed command.
	skipValue := false
	for _, a := range args {
		if skipValue {
			skipValue = false
			continue
		}
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "--") {
			name := a[2:]
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if spec, ok := grammar().global[name]; ok && spec.takesValue {
				skipValue = true
			}
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		if isFixedCommand(a) {
			return a
		}
		break
	}
	return ""
}

func isUsageErrorMessage(err error) bool {
	var pe *kong.ParseError
	if errors.As(err, &pe) {
		return true
	}
	var ue *usageError
	return errors.As(err, &ue)
}
