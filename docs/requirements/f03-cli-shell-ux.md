# F03 — CLI Shell and User Experience

- **Status:** Approved (user sign-off 2026-12-30; all ten review questions resolved)
- **Milestone:** 0 — Enablers and foundations
- **Type:** User-facing CLI foundation (command parsing, shared output/exit
  contracts, help/version/doctor/lsp shell, target/stdin handling)
- **Design references:** `docs/DESIGN.md` §§1.4–1.9, 2.3, 2.4, 4.8–4.9, 5.6–5.8,
  6.4–6.5, 7.1–7.7
- **Inputs:** Approved F01 domain research, approved F02 build/CI/release
  foundation, approved F03 review decisions Q1–Q10
- **Consumers:** F04–F07 directly; F27–F36 and all user-facing commands/tests

## 1. Purpose

Define the user-facing CLI shell and cross-command contracts for zilant: Kong-based
argument parsing and flag grammar, fixed command surface, target/glob/directory/stdin
resolution, config/CLI override precedence, human/JSON/SARIF output contracts,
help/version/doctor/lsp command shells, lint/formatter operational behavior, and
signal/broken-pipe/internal-error handling.

F03 delivers the CLI shell, shared output/handling infrastructure, and tests/docs.
It does not implement the config schema/parser (F04), metadata pack (F05), target
discovery rules (F06), engine resolution (F07), language parsers/analyzers, or
linter/formatter/LSP feature logic; those subsystems expose APIs consumed here.

## 2. Locked inputs and constraints

- **CLI framework:** Kong (`github.com/alecthomas/kong`, MIT, pinned exact reviewed
  version — latest tag at review `v1.17.0`), subject to F02 module license/notice
  inventory and no-vendoring policy. No Cobra/urfave/pflag; no Kong plugins/dynamic
  commands/shell-completion generation in v1.
- **Fixed v1 command surface:** `lsp`, `lint`, `fmt`, `doctor`, `version`, `help`,
  plus `--version`, `--help`/`-h`, and global flags. No hidden/experimental commands
  or aliases; no `init`/config generation/`check`/`rules`/`explain`/completion.
- **Product constraints:** static analysis only; never execute project code or launch
  DragonRuby; no network/telemetry/self-updater; single self-contained binary;
  project files are read-only to zilant (except explicit `fmt`/`lint --fix` target
  writes); offline default.
- **Shared semantics owned elsewhere:** config schema/validation/effective values
  F04; metadata profiles/rule metadata/help URIs F05; game-root/layout/canonical
  file IDs/discovery/gitignore/symlink rules F06; target-version/tier/SDK/profile
  resolution F07; provider diagnostics/rule codes/fixes F27–F36.
- **Output safety:** machine formats (`json`, `sarif`) stdout-only with no
  color/logs; fatal errors stderr; deterministic sorting/encoding; no SDK/licensed
  content in output.
- **Platforms:** same F02 promised matrix (Linux x86_64/arm64, macOS arm64/x86_64,
  Windows x86_64); UTF-8/LF CLI output cross-platform; Windows ANSI fallback and
  path handling required.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Kong CLI registry/parser | Fixed command/flag structs, validation/xor/custom mappers, controlled parsing (`kong.New`/low-level APIs) owning zilant exit codes/streams/help; no process-exit hidden in parser |
| Command shells | `lsp`, `lint`, `fmt`, `doctor`, `version`, `help` handlers wired to F04–F07 and feature engines |
| Target/operand layer | F06-backed literal path/glob/directory resolver, dedupe/canonical order, stdin virtual-path contract, preflight errors |
| Override layer | `--config`, `--engine-version`, `--tier` and invocation overrides mapped to F04/F07 with source tracking |
| Output renderers | Human diagnostic/summary renderer, deterministic JSON schemaVersion 1, SARIF 2.1.0 mapper, unified diff renderer, error/usage formatter |
| Terminal/color layer | TTY/NO_COLOR/TERM/Windows color capability detection, semantic palette, per-stream color application, injectable capabilities for tests |
| Fix/format I/O safety | Shared conflict-aware multi-pass fix orchestration, atomic file writes preserving permissions/BOM/line endings, no partial/corrupt writes, cancellation/signal cleanup |
| Runtime robustness | Signal cancellation, stdout/stderr EPIPE handling, top-level internal error recovery, LSP lifecycle/stdio purity |
| Tests/goldens | CLI parser/flag/exit/stream matrices, help/version/doctor/LSP snapshots/scripted tests, JSON/SARIF schemas/goldens, diff/color matrices, target/glob/stdin fixtures, signal/EPIPE/internal-error tests |
| Documentation | CLI reference (command/flag/grammar/config override matrix), JSON/SARIF schema docs, human/color/diff rules, doctor/LSP behavior, signal/error policy, CLI non-goals |

## 4. Functional requirements

### F03-R1 CLI framework, command registry, and flag grammar

- Use Kong as the command/flag parser with a single explicit CLI command registry as
  the source of truth. Fixed v1 commands are `lsp`, `lint`, `fmt`, `doctor`,
  `version`, `help`; no aliases, hidden/experimental commands, dynamic/plugin
  commands, case-insensitive command matching, alternate binary names, or shell
  completion generation in v1. `version`/`--version` and `help`/`--help`/`-h` are
  the only meta command/flag forms beyond the analysis commands.
- Global flags: `--help`/`-h`, `--version`, `--quiet`, `--verbose`,
  `--color auto|always|never`, `--config <path>`, `--engine-version <version>`,
  `--tier <standard|indie|pro>`. Command-specific flags are accepted only for their
  command. Global flags are accepted before/after the subcommand and interspersed
  with operands until `--`; `--` terminates flag parsing so remaining tokens are
  operands even if they start with `-`; bare `-` is always stdin, never a flag.
- GNU-style long options support `--name`, `--name=value`, and `--name value` for
  value-taking flags; boolean flags take no value. Long flags are canonical; only
  `-h` is provided as a short flag. Do not add `-q`/`-v`/`-V` shorthands. Repeated
  scalar flags are last-occurrence-wins unless declared conflicting; repeated
  booleans are idempotent. `--quiet` and `--verbose` conflict -> usage error.
- `--help`/`-h` prints relevant help and exits `0` without requiring valid
  operands/config; `--version` prints version and exits `0`. Unknown
  command/flag, missing option value, invalid `--color`/`--tier`, unexpected
  operand, or incompatible flags print a concise actionable error to stderr with a
  command-specific `--help` hint (`Try 'zilant <command> --help'.`) and exit `2`;
  never write usage errors to stdout. Parsing performs no filesystem/config/network
  side effects.
- Path/operand fields use plain/custom Kong mappers without `~` expansion or
  existence checks; F03/F06 resolution owns path validation. Help output uses Kong
  templates configured for stable deterministic formatting: fixed 80-column
  wrapping independent of terminal width, fixed order (usage/description/
  arguments/commands/flags), no pager/localization, color only per Q6 rules.
- **Acceptance:** table-driven tests cover all flag forms, short/long help, repeated
  flags, interspersed operands, `--`, bare `-`, conflicts, invalid/missing values,
  help/version precedence, command-specific flag rejection, unknown commands,
  no hidden/extra commands, no `-q`/`-v`, and stdout/stderr/exit behavior without
  process exit during parser unit tests.

### F03-R2 Target, glob, directory, and stdin resolution

- F03 is a thin operand layer over the shared F06 canonical file ID/discovery
  resolver. Operands are literal paths, glob patterns, or `-`; existing exact path
  wins over glob interpretation (permits literal `*`/`?`/`[` names; use `-- ./-`
  for literal `-`). Existing exact path wins before any glob expansion.
- Zilant expands unexpanded glob tokens itself for cross-platform consistency.
  Documented v1 glob syntax supports path-segment `*`, `?`, character class
  `[...]`, and recursive directory segment `**`; canonical pattern separator `/`
  (native separators accepted where appropriate); no brace expansion, `~`
  expansion, shell command substitution, or external shell invocation. Wildcards
  do not match a leading-dot path segment unless the pattern segment begins with
  `.`. Matching is case-sensitive against actual directory entries independent of
  host filesystem case folding.
- Glob-matched files are treated as explicit file targets: they bypass `.gitignore`
  only and still honor built-in layout exclusions and explicit config excludes;
  explicit file operands follow the same rule. Glob-matched directories and
  directory operands use full F06 discovery rules (nested `.gitignore`, config
  includes/excludes, built-in exclusions, no directory-symlink traversal, DESIGN
  file-symlink rules).
- Target errors: nonexistent/unreadable explicit paths, unmatched globs (`no files
  matched ...`), and explicit paths excluded by built-in/config rules produce
  stderr target/IO errors and exit `2` (no silent success, no writes). Explicit
  file targets with unsupported file kind for the invoked command (including config
  files for `fmt`) are usage/target errors exit `2`; directories/globs skip
  unsupported files per F06/provider filtering. A valid explicit directory yielding
  zero supported files is a successful no-op (`0` targets; `--verbose` may explain
  filters/skips).
- Deduplicate resolved targets by canonical F06 file ID; process/report in
  deterministic canonical-path order; overlapping operands/globs never duplicate a
  file; no persistent target cache.
- **Stdin:** `-` is valid at most once and cannot be combined with filesystem/glob/
  directory operands (mixed -> usage error exit `2`). `--stdin-filepath <path>` is
  required whenever `-` is used and is invalid without `-` (exit `2`). The virtual
  path is used only for language detection, config/game-root discovery, relative
  path resolution, and displayed diagnostic paths; it need not exist on disk and
  its disk contents are never read if it does. Resolve relative paths from cwd,
  canonicalize via F06, and reject empty/invalid/`-`/directory-like virtual paths
  with exit `2`. Empty stdin is empty file content; stdin is read once to EOF; there
  is no implicit stdin when `-` is absent.
- **No-path behavior:** for `lint`/`fmt` with no operands, if cwd is inside a game
  root target that root; if cwd is at a config/workspace root containing one or more
  game roots target all game roots beneath it; otherwise print guidance and exit
  `2` (never guess arbitrary directories or read stdin implicitly). `doctor` has its
  own cwd/config contract; `lsp`/`version`/`help` are not target-based; unexpected
  operands exit `2`.
- **Acceptance:** synthetic filesystem tests cover `*`/`?`/`[...]`/`**`, dotfiles,
  literal metachar filenames, path separators/Windows inputs, unmatched globs,
  nonexistent/unreadable/unsupported explicit targets, empty directories, nested
  `.gitignore`/config/built-in exclusions, symlink rules, duplicate/overlapping
  operands/order, no shell invocation; stdin combinations/virtual path nonexisting
  and existing (no disk read)/empty stdin/no implicit piped stdin; no-path cwd
  modes; deterministic errors/exit codes.

### F03-R3 Config/CLI override surface and precedence

- `--config <path>` is the primary override: it replaces `zilant.toml` discovery
  for the invocation (no merge with discovered config), resolves relative to cwd,
  must name an existing readable file, and applies to `lint`, `fmt`, `doctor`, and
  `lsp` launch. Missing/unreadable/invalid config exits `2` for CLI commands;
  help/version are unaffected. Flags never modify or write `zilant.toml`,
  `game_metadata.txt`, or other project files.
- Precedence for CLI commands: explicit CLI flags > explicit `--config`/project
  config > built-in defaults; LSP client settings are fallbacks only when project
  config is silent, and explicit CLI launch flags remain highest precedence. CLI
  normalization/warnings/fallbacks mirror F07 semantics and are source-tracked.
- Explicit engine/target overrides: `--engine-version <version>` and
  `--tier <standard|indie|pro>` apply to `lint`, `fmt`, `doctor`, `lsp`, overriding
  project config for that invocation only. Values map to F07 resolution semantics
  and warnings (unparseable/unbundled engine version follows fallback/warning
  policy; invalid tier value is a usage error exit `2`). Exact config-key mapping
  (e.g. `[engine] version`/`tier`) aligns with F04. `doctor` reports effective
  value and source.
- **Lint invocation flags** (Q7) include provider/rule filters, fix flags, and
  `--fail-on` threshold override; per-rule severities/presets/rule options and
  default threshold remain config-only (no per-rule CLI severity/option flags).
- **Formatter style is config-only** in v1: no per-style CLI flags (`--print-width`,
  `--indent-width`, `--line-ending`, quote/spacing options); use alternate
  `--config` for alternate style. `--format`/`--color`/`--quiet`/`--verbose` are
  CLI UX flags; `--fix`/`--check`/`--diff` are operational invocation flags.
- **Config/env/client-only settings (no CLI flag mirror in v1):** include/exclude
  patterns, asset exclusions, RBS paths, formatter style keys, rule
  options/severities/presets, and SDK path (`ZILANT_DRAGONRUBY_PATH` env or
  config; no `--sdk-path`). Unknown/config-like unsupported flags exit `2` with help
  hint. Help lists accepted override flags per command and notes config-only
  settings.
- **Acceptance:** tests cover config replacement/precedence/no-merge/no-writes,
  engine/tier overrides/warnings/errors, doctor effective-value/source display,
  LSP launch flags, rejection of config-only flags, F04/F07 explicit override-layer
  source tracking; flags never mutate project files.

### F03-R4 Human output, streams, summaries, quiet/verbose, encoding

- Streams: normal results go to stdout (lint human diagnostics/summary, fmt
  summaries/diffs/lists, formatted stdin, doctor report, requested help/version);
  errors/usage failures, verbose/debug logs, and non-result notices go to stderr.
  LSP stdout is protocol-only; all LSP logs go to stderr. CLI stdout/stderr are UTF-8
  without BOM and use LF (`\n`) line endings on all platforms/redirected output;
  ANSI color appears only when enabled and never in machine formats. Formatted
  stdin output is the exact formatter result (line endings per formatter/config)
  with no added summary/color/status.
- Fatal CLI errors use `zilant: error: <message>` on stderr (red only when stderr
  color enabled); usage errors add `Try 'zilant <command> --help'.`. Detailed
  command-specific error/exit contracts follow R8–R12.
- Human diagnostics are single-line:
  `path:line:col: severity [code] message`
  using the canonical display path/`/` separators from R6, shared 1-based Unicode
  code-point start position, lowercase `error|warning|info|hint`, stable code, and
  plain message. Sanitize embedded newlines/control characters to visible
  single-line representations; do not hard-wrap messages. Append fix hint ` (fix
  available)` for safe fixes or ` (unsafe fix available)` for unsafe-only fixes;
  omit hints when no fix exists, in machine formats, or under `--quiet`. Provider
  is omitted from default human lines (available via machine formats/`--verbose`).
- Lint human summary on stdout after diagnostics: when diagnostics exist,
  `N file(s) checked: E error(s), W warning(s), I info, H hint(s) (X fixable).`;
  when none, `N file(s) checked: no problems found.`; include `A fix(es) applied.`
  line when fixes were applied (deterministic singular/plural wording, exact
  ordering/counting per R8). `fmt` summaries follow R9; summaries are stdout-only,
  never stderr.
- `--quiet` suppresses human summaries, fix hints, progress/informational notes,
  and non-error stderr logging while retaining essential findings/errors, diffs,
  check results, formatted stdin content, and machine formats. `--verbose` adds
  provider/config/engine/skip/search detail to stderr only and never changes stdout
  human/machine contracts. `--quiet` + `--verbose` is a usage error exit `2`.
- **Acceptance:** golden tests cover diagnostic line formatting/sanitization, fix
  hints, singular/plural summaries, empty diagnostics, quiet/verbose, stream
  separation, LF/UTF-8/no-BOM output, formatted stdin purity, and no ANSI/logs in
  machine stdout.

### F03-R5 Color, terminal detection, and unified diff

- `--color auto|always|never` (default `auto`) applies per output stream: `never`
  never emits ANSI; `always` forces ANSI for human output even when redirected/
  non-TTY but never for machine formats; `auto` emits ANSI only when that stream is
  a TTY, `NO_COLOR` is unset/empty (non-empty disables), and `TERM` is not `dumb`,
  with graceful disable if Windows virtual-terminal setup is unavailable. Do not
  honor `FORCE_COLOR`/`CLICOLOR`. TTY/capabilities are injectable for tests.
- Semantic palette roles: error red, warning yellow, info cyan, hint dim/gray; code
  suffixes/fix hints dim; error prefix red when stderr colored; help headings/usage
  accents bold; summary severity counts use corresponding colors; color is never
  the sole signal (dangerous/meaningful text always present). `--color` affects
  human text/diagnostics/summaries/diffs/help/errors/doctor consistently; no color
  in JSON/SARIF or other machine output. No pager, alternate screen, spinner, or
  dynamic progress UI.
- Unified diff rendering (`fmt --diff`/`--check --diff`): deterministic unified
  diffs to stdout only, `--- a/<displayPath>`/`+++ b/<displayPath>` headers without
  timestamps or `diff --git`/index lines, standard `@@ -oldStart,oldCount
  +newStart,newCount @@` hunks with 3 context lines, `\ No newline at end of file`
  markers where applicable, LF diff framing, CRLF/BOM-safe representation, changed
  files only in deterministic target order. Color roles when enabled: file headers
  bold, hunk headers cyan, added lines green, deleted lines red, context/default
  text plain; spans reset, no background colors.
- **Acceptance:** color matrices cover auto TTY/non-TTY × `NO_COLOR`
  unset/empty/non-empty × `TERM=dumb`/normal × `always`/`never`, per-stream TTY
  differences, Windows fallback via injected capabilities; diff goldens cover
  headers/hunks/context/no-final-newline/CRLF/BOM/color spans/order/no ANSI in
  machine formats.

### F03-R6 JSON machine-output schema

- `zilant lint --format json` emits exactly one compact UTF-8 JSON document + LF
  newline to stdout, fixed field order, no logs/color/status; `--quiet`/`--color`
  do not change machine output; `--verbose` logs only stderr. Fatal usage/config/IO/
  internal errors (exit `2`) write stderr and leave stdout empty; syntax/analysis
  diagnostics are valid JSON with exit `0`/`1`.
- Top-level document `{"schemaVersion":1,"diagnostics":[...],"summary":{...}}`.
  `schemaVersion` is integer `1`; within major 1 fields are additive only and
  consumers ignore unknown fields; breaking changes require a new schemaVersion.
  No timestamps, hostnames, locale-dependent text, or nondeterministic values.
- Diagnostic required fields:
  `path`, `range` (`start`/`end` with 1-based `line`/`column`), `severity`
  (`error|warning|info|hint` lowercase), stable `code`, plain `message`, stable
  `provider` ID (`lint`, `syntax`, `types`, `config`, `hlsl`, `asset`, etc.
  documented), optional `fix`.
- Paths use `/` separators relative to cwd when representable, otherwise canonical
  absolute path with `/` (Windows `C:/...`); no leading `./`; no symlink rewriting
  beyond F06; stdin uses normalized `--stdin-filepath` display path; JSON escaping
  only. Lines/columns are 1-based, columns count Unicode code points (tabs count as
  one, not display width/UTF-16), ranges are half-open `[start,end)` with zero-width
  allowed; LF/CRLF advance one line; CRLF adds no column; invalid UTF-8 diagnostic
  positions follow the shared encoding layer deterministic rule (documented/tested);
  LSP independently maps to UTF-16.
- Optional `fix` object:
  `{"applicability":"safe|unsafe","title":"...","edits":[{"path":"...",
  "range":{...},"newText":"..."}]}` using the same path/range conventions (edits
  may span paths and be zero/multiple); omit when no fix. `--fix` invocation output
  reports remaining diagnostics with `summary.fixesApplied` per R8.
- Summary always present:
  `{"files":N,"diagnostics":D,"bySeverity":{"error":E,"warning":W,"info":I,
  "hint":H},"fixable":X,"fixesApplied":A}` with all keys/severity keys always
  present as integers; `files` counts unique processed target/source files (1 for
  stdin); `diagnostics` counts retained diagnostics; `fixable` counts retained
  diagnostics with `fix`; `fixesApplied` is 0 unless fix invocation applied fixes.
- Deterministic ordering: diagnostics sorted by bytewise UTF-8 `path`, start line,
  start column, end line, end column, `provider`, `code`, `severity`, `message`;
  exact duplicates deduplicated before sorting; field/key ordering fixed by
  encoder/tests.
- **Acceptance:** machine-readable schema/documentation + golden tests cover empty
  diagnostics, multi-provider/severity, fixes/unsafe/multi-edit, stdin, relative/
  absolute/Windows paths, Unicode/astral/tabs/CRLF/invalid UTF-8 positions,
  sort/dedup, summary counts, quiet/color invariance, stdout purity, fatal exit-2
  empty stdout; non-diagnostic stderr warnings never contaminate stdout.

### F03-R7 SARIF 2.1.0 output

- `zilant lint --format sarif` emits one compact UTF-8 SARIF 2.1.0 JSON document +
  LF newline to stdout only, deterministic/fixed order/no timestamps/hostnames/
  locale text; `--quiet`/`--color` invariant; fatal exit-2 stderr-only with empty
  stdout. Top-level:
  `$schema: "https://docs.oasis-open.org/sarif/sarif/v2.1.0/os/schemas/sarif-schema-2.1.0.json"`,
  `version: "2.1.0"`, exactly one `runs` entry.
- `runs[0].tool.driver`: `name: "zilant"`, display/build `version`, `informationUri:
  "https://github.com/asimmons91/zilant"`, `rules` sorted by `id` (one entry per
  unique emitted diagnostic code; empty array if none). Rule metadata:
  `id` = globally unique stable diagnostic code; `shortDescription.text` = rule
  title (fallback code only on metadata gap); optional `fullDescription.text` =
  original concise summary; optional `helpUri` from metadata public URL only (no
  runtime fetch); optional `defaultConfiguration.level` when known;
  `properties.provider`.
- Results: one per diagnostic with `ruleId` (+ matching `ruleIndex`), `level`
  mapping `error→error`, `warning→warning`, `info→note`, `hint→note`,
  `kind: "fail"` for error/warning or `"informational"` for info/hint, plain
  `message.text`, one `locations[0].physicalLocation` with `artifactLocation` and
  `region`. Result `properties` include `provider` and `zilantSeverity` preserving
  original Zilant severity.
- Artifact URIs are RFC 3986 URI references: cwd-relative `/` paths with percent-
  encoding (spaces/`#`/`?`/`%`/non-ASCII as UTF-8) when representable, otherwise
  absolute `file:///` URI (`file:///C:/...` on Windows); no `./`, unencoded
  backslashes, `uriBaseId`, or host cwd leakage; stdin uses normalized virtual
  path. Omit snippets/context regions.
- `runs[0].columnKind = "utf16CodeUnits"`; convert shared 1-based Unicode code-point
  start/end columns to 1-based UTF-16 code-unit columns for `startColumn`/
  `endColumn` (astral chars count 2); regions use 1-based `startLine`/`startColumn`/
  `endLine`/`endColumn`, half-open semantics, zero-width equal start/end, CRLF
  one-line/tabs-one-unit/invalid-UTF-8 conversion per shared layer.
- Fixes: when `fix` exists emit one-element `results[].fixes` with
  `description.text` = fix title, `artifactChanges` grouped by path into
  `{artifactLocation:{uri},replacements:[{deletedRegion:{...},
  insertedContent:{text:newText}}]}` using same URI/UTF-16 conversion and
  deterministic edit order, and `properties.applicability` = `safe|unsafe`; empty
  text represented as `{text:""}`.
- Results sorted/deduped identically to JSON; rules sorted and `ruleIndex`
  recomputed; `run.properties` mirrors JSON summary (`files`, `diagnostics`,
  `bySeverity`, `fixable`, `fixesApplied`) with fixed keys.
- **Acceptance:** tests/docs validate SARIF 2.1.0 structure/schema, empty/multiple
  providers/rules, informational kinds, fixes/multi-edit/unsafe, Unicode/astral
  UTF-16 columns vs JSON, URI encoding/Windows/stdin, ordering/dedup/summary,
  stdout purity/exit-2, no external SARIF SDK/runtime/network; rule metadata gaps
  reported in coverage.

### F03-R8 Lint CLI options, filtering, threshold, and fix behavior

- Lint flags beyond globals/operands: `--format text|json|sarif` (default `text`;
  invalid exit `2`); `--provider <id>` include filter (repeatable/comma-separated);
  `--rule <code>` include filter (repeatable/comma-separated); `--exclude-rule
  <code>` exclude filter (repeatable/comma-separated); `--fail-on
  error|warning|info|hint` threshold override; `--fix`; `--unsafe-fixes`. No
  `--fix-dry-run`, `--preset`, `--max-warnings`, numeric threshold, or per-rule
  severity/option CLI flags in v1.
- Filter semantics: provider/rule categories combine with AND; repeated/comma
  values within a category OR; `--exclude-rule` wins if code appears in both;
  filters apply after config resolution/severity mapping/inline suppression and
  determine reported diagnostics and exit evaluation. Unknown provider/rule IDs are
  stderr usage errors exit `2` with suggestion/hint; provider IDs validated against
  documented stable registry (`lint`, `syntax`, `types`, `config`, `hlsl`, `asset`,
  etc.). Config rule options/severities/presets and default threshold remain
  config-only.
- Threshold: effective threshold is CLI `--fail-on` if supplied, else project
  config/default `warning`; `--fail-on <severity>` sets minimum failing severity
  order `error > warning > info > hint`. Exit `1` if any remaining reported
  diagnostic severity is at/above threshold; diagnostics below threshold are still
  reported; invalid value exit `2`.
- Fixes: `--fix` applies safe fixes only; `--unsafe-fixes` requires `--fix` (used
  alone -> usage error exit `2`) and opts into unsafe fixes in addition to safe
  ones. Analysis uses shared rule/fix engine (same as LSP): conflict-aware
  deterministic edits, multiple passes, reparse/AST/idempotence validation, bounded
  loop detection; overlapping/conflicting edits resolved deterministically with
  rejected edits reported, never partially corrupting files; writes atomic where
  practical preserving permissions/BOM/line-ending rules; never write config/SDK/
  files outside target set. After fixes, reanalyze and output only remaining
  diagnostics; exit based on remaining diagnostics vs effective threshold (`0` if
  none at/above, `1` if any remain at/above). Human summary includes `Applied A
  fix(es).`; JSON/SARIF `summary.fixesApplied` counts applied diagnostic fixes (not
  passes) and `fixable` reflects post-fix remaining diagnostics.
- Fix/IO failure behavior: fix producing invalid syntax or looping is rejected and
  reported as Zilant internal error to stderr exit `2`, never writing bad edits;
  offending file remains intact; validated independent fixes may proceed only if
  not dependent on rejected edit. File read/write failures -> stderr error exit `2`;
  no silent success. Preflight target errors produce no partial JSON/SARIF output.
- Stdin: `--fix`/`--unsafe-fixes` with `-` are usage errors exit `2` in v1 (no write
  target; use formatter/files); linting stdin without fix supports `--stdin-filepath`,
  all formats/filters/threshold/exit rules; stdin cannot mix with paths (R2).
- `--fix` with `--format json|sarif` is allowed: stdout is valid machine report of
  remaining diagnostics/summary including `fixesApplied`; no human summary/color.
  `--fix` with `--quiet` still writes fixed files and preserves essential/machine
  output.
- Exit codes: `0` no remaining diagnostics at/above effective threshold (including
  clean files/filtered findings/fixed below threshold; below-threshold diagnostics
  still printed); `1` at least one remaining diagnostic at/above threshold after
  filters/suppression/severity mapping/fixes (syntax/encoding findings are
  diagnostics -> exit `1`); `2` usage/unknown flag/filter/provider/rule, invalid
  `--format`/`--fail-on`/`--unsafe-fixes` misuse, bad/fatal config errors, target/
  IO errors, invalid stdin-filepath, fix internal/loop error, write failures. Exit
  precedence `2 > 1 > 0`; filters never suppress fatal exit-2 errors. Default lint
  analyzes all enabled providers/rules; filters narrow reporting/exit only.
- **Acceptance:** tests cover filters/include/exclude/unknown IDs/registry,
  threshold boundaries with severities/filters/suppression/fixes, safe/unsafe fix
  gating/missing-fix error, multi-pass/conflict/loop/invalid-edit rejection, atomic
  writes/permissions/BOM/line endings, stdin fix rejection, `--fix` with JSON/SARIF/
  quiet, remaining-only/fixesApplied/fixable counts, read/write/fatal-config exit
  `2`, no config/SDK/outside-target writes.

### F03-R9 Formatter CLI modes, `--check`/`--diff`, writing, and failures

- Default `zilant fmt [paths...]` formats target files in place; unchanged files
  are not written (no mtime churn); no backup files/caches/linter invocation. Valid
  files process atomically in deterministic target order; syntax/encoding errors
  skip that file and continue other files with stderr diagnostics; internal
  validation or IO/write errors stop further writes (see below). Human stdout
  summary (unless `--quiet`): `Formatted N file(s), M unchanged, F failed to
  format.` (deterministic singular/plural); parse/encoding diagnostics and errors go
  to stderr so stdout remains result/summary-only; config/SDK/outside-target files
  never touched.
- `--check`: read-only, no writes. Compare each valid file's formatted output without
  writing; stdout lists display paths needing formatting (one per line, sorted target
  order) and, unless `--quiet`, summary `N file(s) would be reformatted, M already
  formatted, F failed to format.`. Diagnostics/errors stderr. Exit `1` if any file
  would change or any file has syntax/encoding failure; `0` if all clean; `2`
  usage/config/IO/internal.
- `--diff`: read-only preview, no writes. stdout contains only unified diffs (R5)
  for valid changed files in deterministic target order, no summary/diagnostics;
  syntax/encoding diagnostics go to stderr. Exit `0` when files parse/format
  successfully (even with diffs printed), `1` if any target has syntax/encoding
  failure, `2` usage/config/IO/internal. `--check --diff` combines diff-only stdout
  with check exit semantics: exit `1` if diff non-empty or any syntax/encoding
  failure, `0` clean; no summary in diff mode. `--check` and `--diff` are compatible;
  no `--write`/`--no-write` flags.
- Stdin: `zilant fmt - --stdin-filepath <path>` default outputs exact formatted
  content to stdout only, exit `0` on success; syntax/encoding failure leaves stdout
  empty, diagnostics/errors stderr, exit `1`; internal/usage/config/IO error stdout
  empty, stderr, exit `2`. Stdin `--check` (no diff) emits no content, prints check
  status/summary to stdout like files (`--quiet` suppresses), exit `1` if formatting
  would change content or syntax/encoding failure, `0` if already formatted. Stdin
  `--diff` stdout diff-only (empty if unchanged/syntax error), syntax diagnostics
  stderr, exit `0` on successful diff (even if changes), `1` syntax/encoding; `--check
  --diff` adds exit `1` on non-empty diff. Stdin cannot mix paths (R2); unsupported/
  config explicit targets exit `2`.
- Per-file failures/atomicity: each file parsed/formatted in memory; success
  requires reparse, AST-equivalence, idempotence, and directive-preservation
  validation before any write. Validation failure is an internal error: leave
  original untouched, report `zilant: error:` details stderr, stop further
  formatting/writes for invocation, exit `2`; already atomically written files remain
  complete (no corrupt/partial files). Syntax/encoding errors skip file, continue
  others, final exit `1` unless exit-2 condition occurs. Unreadable/missing targets
  are resolved/preflight exit `2` per R2 with no writes; runtime read/write/atomic-
  rename errors leave file intact, report stderr, stop further writes, exit `2`.
- Writes are atomic where practical (same-directory temp + rename), preserve
  permissions and formatter-required BOM/line-ending behavior; symlink/layout rules
  follow F06/R2; config files (`zilant.toml`, `cvars.txt`, `game_metadata.txt`) are
  never formatted (explicit target -> exit `2`; directory/glob skips per discovery
  rules). Exit precedence `2 > 1 > 0`; formatter never runs linter/fixes, no
  persistent cache.
- **Acceptance:** tests cover in-place/unchanged/mtime no-op, atomic failure/
  permissions/BOM/CRLF, check list/summary/exit 0/1/2, diff pure stdout/no writes/
  exit 0-on-changes, `--check --diff` exit 1 on changes, mixed clean/changed/
  syntax-error files continue-vs-stop/exit precedence, stdin success/error empty-
  stdout/check/diff/quiet, unsupported/config explicit targets exit `2`, quiet/
  verbose, format idempotence/validation safety/no unintended writes.

### F03-R10 Help, version, and doctor command contracts

- **Help/no args:** `zilant` with no args prints top-level help/usage to stdout and
  exits `0`. `zilant help`, `zilant help <command>`, `zilant --help`/`-h`, and
  `zilant <command> --help`/`-h` print corresponding help to stdout and exit `0`;
  help takes precedence over missing/invalid operands/config when parsing reaches
  help. Unknown help command, extra operands, or unknown flags write stderr and
  exit `2` with top-level/command hint. Help uses fixed R1 deterministic 80-column
  templates; no pager/localization; color only per R5; help never probes config/
  files/network/runs code.
- **Version:** `zilant --version` and `zilant version` produce identical stdout and
  exit `0`; `version --help` shows help; extra operands/unknown flags exit `2`; no
  network/SDK execution/config loading required. Human-readable deterministic text
  only (no `--format json` in v1), fixed field order/labels populated via F02
  build-info/F05 metadata APIs:
  ```
  zilant <display-version>
  commit: <git-sha or unknown>
  build date: <source/reproducible date or unknown>
  go: <go version>
  metadata pack: <schema/profile summary or none>
  dragonruby profiles: <comma-separated bundled profile IDs or none>
  ```
  Display version is semver/development snapshot identity from F02; `--quiet` does
  not suppress requested version output; color/verbose do not alter content
  (verbose details may go stderr). First line `zilant <version>` and fixed ordering
  remain stable when F05 labels are finalized.
- **Doctor:** read-only, no operands, no network, no project/SDK execution; human-
  readable text only (no `--format json`); accepts global `--config`,
  `--engine-version`, `--tier`, color/quiet/verbose per R3/R5/R4; extra operands/
  unknown flags exit `2`. Stable ordered stdout sections: `zilant`
  (version/build/go), `metadata` (bundled profiles/pack schema/supported DragonRuby
  versions), `game roots` (detected roots/markers or none; multiple/nested roots
  listed deterministically), `engine` per root (effective target version/tier,
  profile/fallback, source CLI/config/SDK/default), `sdk` (discovery result/path/
  version/mismatch, no execution), `config` (config paths/scope, warnings/
  misplaced-config status), and `problems` summary (or inline marked problems).
  `--verbose` adds search-path/warning detail to stderr; `--quiet` suppresses
  headings/explanatory prose but retains data lines and all problems; color only per
  R5.
- Doctor exit codes: `0` setup/config healthy; `1` config/setup problems found while
  still printing report (no game root detectable, misplaced `zilant.toml` in
  packaged game root, engine target fallback/unparseable warning, SDK mismatch,
  schema warnings/unsupported explicit target); `2` usage error, missing/unreadable/
  invalid explicit `--config` path or fatal config parse/schema errors preventing
  resolution, or internal error. Absence of a local SDK is normal (bundled metadata
  works) and not a problem. Doctor never writes/edits files or metadata.
- **Acceptance:** golden tests for help/no-args/unknown-command/help precedence/
  80-column/color; version release + dev snapshot outputs/field order/`--version`
  equivalence/help; doctor healthy/problem/multi-root/nested/no-root/SDK-absent/
  SDK-mismatch/engine-fallback/config-error cases with exit 0/1/2, stdout/stderr,
  quiet/verbose, no file writes.

### F03-R11 LSP shell, logging, and lifecycle

- `zilant lsp` takes no positional operands and no CLI formatting/fix flags;
  supports `--help`, global `--config`, `--engine-version`, `--tier`, `--quiet`,
  `--verbose` (color accepted but never written to stdout); extra operands/unknown
  flags exit `2`.
- stdout is exclusively LSP JSON-RPC (`Content-Length` framing) — never logs, help,
  version, ANSI, errors/status; all server logs/diagnostics go to stderr plain
  text (`--quiet` suppresses non-error logs; `--verbose` enables debug logs). No
  log files, network, telemetry, or project execution.
- Lifecycle: after a `shutdown` request, an `exit` notification exits `0`; `exit`
  without prior `shutdown` exits `1`; stdin EOF triggers cleanup and exits `0` if
  shutdown was received, otherwise `1`. Malformed/unparseable protocol messages get
  a protocol error response/log on stderr where possible and continue; fatal
  transport/IO/protocol failure exits `1`; CLI startup/usage/config/internal
  failures exit `2`. SIGINT/SIGTERM/Ctrl-C perform graceful cancellation/cleanup
  (cancel background work, stop watchers) and exit `130`/`143` (Windows Ctrl-C 130)
  without stdout corruption or stack traces.
- **Acceptance:** scripted JSON-RPC tests for shutdown/exit/EOF/exit-without-
  shutdown/malformed message/transport failure/verbose stdout purity, extra
  operands/flags/help, signal cancellation cleanup and exit codes; no log files/
  network/SDK execution.

### F03-R12 Signals, broken pipes, internal errors, and cross-command robustness

- Catch SIGINT/SIGTERM (and Windows Ctrl-C equivalents) with a shared cancellation
  context for all CLI commands: cancel analysis/indexing, stop accepting new work,
  complete or cleanly discard current atomic file operation safely (no partial/temp
  leaked files), write no partial machine JSON/SARIF to stdout where
  preflight/buffering can avoid it, emit concise cancellation notice to stderr when
  appropriate, and exit `130`/`143` (not `2`). No stack traces/UI corruption.
- Broken pipe on stdout (e.g. `zilant lint ... | head`) is treated as intentional
  consumer close: stop work, emit no traceback/no stderr noise, exit `0`; broken
  stderr pipe ignored quietly. No partial file writes from `--fix`/`fmt` because
  writes are atomic and cancellation checks occur between files/passes.
- Unexpected internal panics/errors: recover at top-level handler, report concise
  `zilant: internal error: <message>` to stderr (optional stack only under
  `--verbose` for bug reports), exit `2`, never claim success or write corrupt
  files; machine stdout must not contain partial invalid JSON/SARIF. Help/version
  precedence preserved.
- **Acceptance:** signal tests with synthetic slow work verify cancellation, atomic
  file integrity, exit 130/143; broken-pipe pipeline tests exit 0/no noise; internal
  error tests exit 2/no partial stdout/no corrupt files; shared top-level recovery
  tests across commands.

### F03-R13 Tests, fixtures, documentation, and CLI policy gates

- Provide table-driven unit, golden, scripted, and synthetic filesystem tests
  covering R1–R12; use committed synthetic MIT fixtures under `testdata/fixtures/`
  per F01/F02 manifest/licensing rules; no SDK/licensed content in tests/artifacts;
  no network/engine execution; mock TTY/capability/clock/FS boundaries as needed.
- Maintain machine-readable JSON Schema/SARIF validation fixtures, help/version/
  doctor/LSP golden snapshots, color/diff matrices, target/glob/stdin fixtures,
  fix/fmt failure/atomicity fixtures, signal/EPIPE/internal-error tests, and
  workflow/CLI-registry policy tests asserting exactly the six commands/documented
  flags/no hidden commands/extra surfaces.
- Document CLI reference, JSON schemaVersion 1, SARIF mapping, help/version/doctor
  formats, LSP lifecycle/logging, color/quiet/verbose/diff rules, target/glob/stdin
  semantics, config override matrix, error/exit-code precedence, signal/EPIPE
  policy, and v1 command non-goals. Update DESIGN references/consumer docs as needed.
- **Acceptance:** all F03 tests pass on F02 CI matrix; documentation matches tested
  behavior; no hidden/extra commands/flags; JSON/SARIF/help/version/doctor/diff
  golden outputs stable; no SDK/network/telemetry/project execution.

## 5. Non-functional requirements

- **Offline/privacy/security:** no network calls/telemetry/crash uploads/update
  checks; no project code/DragonRuby/SDK execution; never emit license keys/secrets
  or SDK content; untrusted paths/config treated safely; output sanitized; no log
  files by default; no persistent caches.
- **Determinism/portability:** deterministic parsing/order/formatting across
  Linux/macOS/Windows; UTF-8 no BOM/LF stdout/stderr; Windows path/URI/ANSI/power-
  shell-safe behavior; case/unicode/code-point/UTF-16 conversions tested; no
  terminal-width-dependent help or nondeterministic UI.
- **Performance:** CLI help/version startup fast; parsing/help/version avoid config/
  FS probes; target resolution scales with F06 budgets; output buffering avoids
  partial machine JSON/SARIF; cancellation responsive; LSP stdout never blocked by
  logs; adhere DESIGN DX budgets where applicable.
- **Compatibility/stability:** CLI command/flag names, JSON/SARIF schemas, help/
  version/doctor/LSP contracts stable within major per DESIGN §7.5; additive
  changes only within schemaVersion 1/v1 command set; new commands/completion only
  via reviewed additive policy; Kong/Go dependency updates follow F02 license/
  versioning policy.

## 6. Dependencies and interfaces

- **F01/F02:** approved facts/policies; F02 build-info API for version/doctor;
  metadata embedding hook; Kong exact pin/license inventory; CI matrix/goldens/
  fixtures/workflow policy.
- **F04:** config schema/discovery/validation/effective values/source tracking;
  CLI override layer receives config path/engine/tier/flags; fatal config error vs
  diagnostics contract; config file diagnostics formatting.
- **F05:** bundled metadata profiles/supported DragonRuby versions/rule titles/
  summaries/help URIs for version/doctor/SARIF/JSON.
- **F06:** canonical file IDs, game roots, layout, discovery/gitignore/config
  excludes/symlink rules, target resolution, cwd/no-path behavior.
- **F07:** engine target version/tier resolution, fallback/warning semantics, SDK
  discovery result sources for CLI overrides/doctor.
- **F27–F36/later features:** unified diagnostic model/provider IDs/rule codes/fix
  metadata, lint rule engine, parser/RBS/HLSL/formatter, LSP server core; F03
  supplies shell/UX contracts and tests them with synthetic providers/commands.
- **F03 does not preempt:** config schema specifics, metadata content, discovery
  semantics, engine resolution logic, analyzer/linter/formatter/LSP feature logic.

## 7. Acceptance criteria

- Approved Kong CLI registry implements exactly six v1 commands/flags/grammar with
  deterministic 80-column help, proper validation/exit codes/streams, no hidden/
  extra commands/completion aliases; all tests cover grammar/help/version precedence.
- Target/glob/directory/stdin resolution follows R2/F06, deterministic order/dedupe,
  explicit path/glob config/gitignore semantics, strict stdin/virtual path rules,
  and no-path cwd behavior with clear exit `2` errors and no writes on target errors.
- Config overrides (`--config`, `--engine-version`, `--tier`) follow precedence/
  source tracking; config-only keys rejected as CLI flags; flags never write project
  files; F04/F07 hooks/tests validate.
- Human output/streams/summaries/quiet/verbose/color/diff match R4–R5, including
  LF/UTF-8/no BOM, per-stream color/NO_COLOR/TERM/Windows fallback, deterministic
  unified diffs, no ANSI/logs in machine formats.
- JSON schemaVersion 1 and SARIF 2.1.0 outputs validate against documented
  schemas/goldens, honor paths/positions (Unicode scalar JSON vs UTF-16 SARIF
  columnKind), summary/fix/severity/URI encoding/order/dedup rules, stdout purity,
  and fatal exit-2 empty stdout.
- Lint flags/filtering/threshold/fix workflow satisfies R8 including remaining-
  diagnostics/fixesApplied/exit precedence/safe-unsafe/atomic validation/stdin
  exclusion; formatter modes/check/diff/stdin/atomic-failure behavior satisfies R9.
- Help/version/doctor/LSP contracts satisfy R10–R11 including doctor sections/exit
  criteria, LSP stdio purity/lifecycle/logging, and all commands satisfy R12 signal/
  EPIPE/internal-error behavior with tests.
- Tests/docs/quality gates in R13 pass; no network/SDK/project execution; CLI
  reference/schemas/runbook docs match tested behavior; user sign-off recorded.

## 8. Out of scope

- Implementing config schema/parser/discovery (F04), metadata pack/generator
  (F05), layout/file discovery rules (F06), engine resolution (F07), parser/RBS/
  HLSL/linter/formatter/LSP feature logic (later milestones), or provider rule/fix
  catalogs beyond synthetic shell test doubles.
- Additional v1 commands/aliases/completion generation; `init`/config generation;
  `rules`/`explain`/`doctor --json`/`version --json`; alternative LSP transports/
  daemon mode; `fmt --write`/`--no-write`; per-style/type/rule CLI flags beyond
  approved overrides.
- Custom CLI parser/framework beyond Kong; interactive terminal UI/pager/spinner/
  dynamic progress; network/telemetry/self-updater; executing Ruby/DragonRuby/SDK/
  project code; modifying config or untouched files.

## 9. Resolved review decisions

| ID | Decision |
|---|---|
| F03-Q1 | Use Kong (MIT, pinned exact version; latest tag at review `v1.17.0`) as CLI framework; no plugins/dynamic commands/completion; Zilant owns exit/streams/help/errors/custom validation/mappers; fixed six-command surface. |
| F03-Q2 | Thin F06-backed operand layer; Zilant expands `*`, `?`, `[...]`, `**` globs cross-platform; explicit/glob/dir gitignore/config/symlink rules; dedupe/order; strict stdin (`-` alone, required virtual `--stdin-filepath`); no-path DESIGN cwd rules. |
| F03-Q3 | Curated override surface: `--config`, `--engine-version`/`--tier` on project commands; lint invocation filters/fix/threshold; style/RBS/assets/includes/excludes/rule severity/SDK config-only; CLI > config > LSP client fallback > defaults; no config writes. |
| F03-Q4 | JSON schemaVersion 1: top-level diagnostics/summary; canonical paths; 1-based Unicode code-point half-open ranges; severity/code/provider/message/optional fix edits; summary counts; deterministic sort/dedup/stdout purity. |
| F03-Q5 | SARIF 2.1.0: OASIS `$schema`, single run, tool/rule metadata/help URIs, UTF-16 `columnKind`, RFC 3986 URIs, level/kind/severity properties, fixes/artifactChanges, summary parity, deterministic order, no external SARIF SDK. |
| F03-Q6 | Human line format/fix hints/lint summary; stdout results vs stderr errors/logs; UTF-8/LF; quiet/verbose; semantic color `auto/always/never` per stream/NO_COLOR/TERM/Windows fallback; deterministic unified diff; tests/docs. |
| F03-Q7 | Lint flags `--format`, repeatable `--provider`/`--rule`/`--exclude-rule`, `--fail-on`, `--fix`/`--unsafe-fixes`; safe/unsafe conflict-aware validated passes/atomic writes/remaining diagnostics; stdin fix disallowed; exit `2 > 1 > 0`. |
| F03-Q8 | Formatter default in-place atomic/skip unchanged; read-only `--check` (exit 1 changes/syntax), read-only `--diff` preview (exit 0 changes/1 syntax), combinable `--check --diff`; stdin content vs check/diff; per-file syntax continue/internal-IO stop/exit precedence; config files never formatted. |
| F03-Q9 | No-args help exit 0; fixed 80-col help/precedence; version text field order; doctor ordered sections/exit 0/1/2 criteria/read-only; LSP stdout purity/lifecycle/exit/logging; signals 130/143, EPIPE exit 0 silently, internal error exit 2/no partial output; tests/docs. |
| F03-Q10 | Locked v1 commands exactly `lsp`, `lint`, `fmt`, `doctor`, `version`, `help` plus `--version`/`--help`/`-h`; no aliases/hidden/experimental/completion/extra transports or commands; Kong registry/help golden tests enforce surface. |

## 10. Review sign-off

- **Approved by user:** 2026-12-30
- **Status:** F03 detailed requirements approved; all ten review questions resolved
  and recorded. Implementation proceeds under these contracts; next detailed
  requirements are F04 (config subsystem).


## Milestone 1 implementation note (2026-12-31)

Default `lint`/`fmt` now parse `.rb` files through the F10/F11/F09 parser with
per-target resolved profiles; syntax/encoding/profile/limit diagnostics use
provider `syntax`, lint filters/threshold narrow report/exit only, and fmt
refuses `!FullyParsed`/error files with no writes (warning-only magic
declarations do not refuse). No CLI commands/flags or output schemas changed,
and M0 injectable `Analyzer`/`Formatter` hooks remain compatible. See
`docs/cli.md`, `docs/diagnostics.md`, and
`docs/requirements/milestone-1-traceability.md`.
