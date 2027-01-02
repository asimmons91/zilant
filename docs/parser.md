# DragonRuby/mRuby parser foundation (Milestone 1)

Zilant owns a pure-Go, hand-written lexer, Pratt/recursive-descent parser,
lossless concrete syntax tree (CST), normalized semantic AST view, syntax
diagnostic/recovery layer, conformance corpus, and quality gates for the
versioned `dragonruby-7.25` language profile. The parser is static-only: it
never executes project code, DragonRuby, the SDK, or external tools and has no
runtime network/telemetry/filesystem/config/engine dependencies.

## Packages and layering

```
internal/syntax        generated token/node/diagnostic types, visitors, serializer, tree primitives
internal/lexer         pure-Go lexer, source encoding/trivia/positions, Scanner mode adapter
internal/parser        hand-written Pratt/recursive-descent parser + CST/AST + Result API
internal/syntaxgen     maintainer-only strict JSON schema validator/generator
cmd/zilant-syntax-gen  maintainer-only codegen CLI (--check supported; not shipped)
internal/conformance   offline F08/F12 corpus/manifest/expectation/delta coverage harness
internal/reference     maintainer-only pinned mRuby reference workflow (not required CI)
```

Package direction is `syntax → lexer → parser`; syntax/parser core imports no
config, engine, workspace, or metadata loader packages. `syntaxgen` and
`internal/reference` are maintainer/CI-only and are not linked into the shipped
`zilant` binary.

## Language profile integration

F08 stores profile facts in the additive `language` section of metadata pack
schema version 1 (`internal/metadata/packs/dragonruby-7.25.json`, generated
from `internal/metadata/overlays/language.json`). Facts include profile identity,
mRuby `3.0.0` base, patch series order/hashes, grammar deltas/restrictions,
divergent-syntax inventory, provenance, reviewer, and unresolved status.

Callers inject an immutable `syntax.Profile` into `parser.Options`; parser core
never reads metadata or SDK files. The CLI builds it from `engine.ResolvedEngine`
plus the metadata language section:

- **Exact profile confidence** (`engine.Confidence == "exact"`, e.g. resolved
  `--engine-version 7.25` or config `[engine] version = "7.25"`): enables
  profile-sensitive `mruby/unsupported-syntax` diagnostics for divergent
  constructs in the inventory.
- **Fallback/no-SDK/unbundled target**: parses best-effort with structural
  syntax/encoding errors still reported, but suppresses only version-sensitive
  targeted classification. Structurally unparseable code remains
  `FullyParsed=false` and is refused by the formatter.

CRuby-only constructs are data-driven from `language.divergentSyntax`
(`hash-value-omission`, `anonymous-block-forwarding` in 7.25); parser code has
no duplicate profile tables. Unknown/ambiguous constructs fall back to ordinary
grammar errors and are never guessed as unsupported.

## Lexer, encoding, and positions

`internal/lexer` pre-validates UTF-8 and produces an ordered lossless
token/trivia stream (`Lex`/`LexContext`). Token kinds/constants are generated
from `internal/syntax/schema/tokens.json` (keywords/operators/delimiters,
identifiers/constants/variables, numeric/string/character/symbol/regexp/percent/
heredoc literals, comments/trivia, invalid/error tokens, EOF). Every source byte
belongs to exactly one token or trivia span; concatenating lexemes reproduces the
input byte-for-byte.

- **UTF-8/BOM:** invalid UTF-8 emits one `syntax/invalid-utf8` error at the first
  invalid byte and returns a minimal raw-error root with no speculative lexing or
  cascade. An optional leading UTF-8 BOM is explicit trivia `[0,3)`, excluded
  from line-1 columns, preserved, and included in physical byte offsets.
- **Line endings:** LF and CRLF are preserved byte-for-byte in `Newline` trivia.
  CR of CRLF adds no column; LF advances the line. Standalone CR is whitespace
  trivia worth one code-point column without incrementing the line (F09-Q4).
  Tabs and every valid UTF-8 code point (including astral runes) count as one
  column.
- **Comments/trivia:** spaces, line continuations, newlines, BOM,
  `=begin`/`=end` embdoc comments, line comments, shebang (first line, including
  after BOM), magic encoding comments, and `__END__`/DATA trivia are preserved
  verbatim. `# @rbs`, `#:`, `# @rbs!`, and `# zilant:disable` are opaque raw
  comment text in M1 (no inline-RBS/directive semantics).
- **Magic encoding comments:** first two physical lines only, in forms
  `# encoding: <name>`, `# coding: <name>`, and Emacs
  `# -*- coding: <name> -*-` (indented/comment-only; inline code and later lines
  are ignored). UTF-8 aliases (`utf-8`, `utf8`, case-insensitive) are silent;
  any other declaration emits one warning
  `syntax/non-utf8-encoding-declaration` without switching decoding.
- **Literal/context modes:** strings (single/double/backtick with escapes and
  interpolation skipping), percent literals, regex vs division, heredocs
  (`<<`, `<<-`, `<<~`, quoted/indented), character/symbol/numeric forms, partial
  malformed literal recovery, and unterminated construct diagnostics.
- **Limits/cancellation:** default input cap 16 MiB, token cap 1,000,000,
  diagnostic cap 100; limits wrap the unconsumed remainder in a raw error token
  so reconstruction still holds and emit `syntax/limit-exceeded`. Context
  cancellation is checked periodically and returned as a Go context error.
- **Scanner API:** `lexer.NewScanner` provides a stateful pushback/lookahead
  adapter (`Next`, `Peek`, `Pushback`, `SetMode`, `Mode`, mode callbacks) over
  the ordered token stream. All context-sensitive lexical decisions are owned by
  the lexer; the parser does not re-implement lexical state.

`internal/encoding.LineIndex` provides BOM-aware `Position`, `LineStart`, and
`Range(span)` conversion to the shared `diag.Range` (1-based line/code-point
column plus physical `StartOffset`/`EndOffset`). Shared `diag.ConvertRangeToUTF16`
excludes a leading BOM and converts code-point columns to UTF-16 for SARIF/LSP.

## Syntax schema and deterministic codegen

`internal/syntax/schema/` contains strict UTF-8 JSON files:
`tokens.json` (token vocabulary), `nodes.json` (CST/semantic node kinds), and
`diagnostics.json` (the eight stable syntax diagnostic descriptors). Strict
decoding rejects unknown fields, duplicate keys, invalid identifiers/kinds,
collisions/reserved names, duplicate kinds/codes, and unsupported schema
versions.

`cmd/zilant-syntax-gen` / `internal/syntaxgen` deterministically generates
`internal/syntax/generated.go` with a do-not-edit header:

```sh
go run ./cmd/zilant-syntax-gen           # update generated code (maintainer/codegen change)
go run ./cmd/zilant-syntax-gen --check   # verify committed generated file (CI gate)
```

Generated output includes token/node constants, diagnostic descriptors,
`Visitor`/`Walk` and `EnterLeaveVisitor`/`WalkEnterLeave` traversals, and the
versioned deterministic JSON serializer (`schemaVersion: 1`,
`serializerVersion: 1`). Normal `go build`/`go test` never invokes codegen.

## Lossless CST and normalized semantic AST

The parser builds both views eagerly in one `Parse` call:

- `Result.Tree` (`*syntax.Tree`) is the authoritative lossless CST. `Tree.Tokens`
  contains every source token/trivia/comment/error token in original order;
  `Tree.Root` (`program`) nests semantic/CST nodes and token leaves so every
  token appears once in source order. `Tree.Reconstruct()` reproduces the exact
  input bytes (BOM/CRLF/comments/EOF).
- `Result.Program` (`*syntax.Program`) is the normalized semantic AST view sharing
  CST spans without duplicating lexeme/trivia storage. It projects programs,
  statement lists/statements, classes/modules/singleton/defs, calls/commands/
  method/safe-navigation/require calls, literals, arrays/hashes, blocks/do
  blocks/lambdas, assignments/operators/unary/ternary/range, conditionals/
  loops/case/begin-rescue clauses, returns/yield/break/next, alias/undef,
  parameters/arguments, parentheses/indexing, defined expressions, statement
  modifiers, plus explicit error/unsupported/missing nodes.
- Missing tokens/nodes are zero-width synthetic flagged nodes (`missing`/
  `synthetic`) excluded from byte reconstruction. Error nodes cover skipped
  offending regions; profile-divergent constructs become `unsupported-syntax`
  nodes wrapping the exact construct span with one targeted diagnostic.
- Generated `syntax.Walk` visits CST/AST nodes/tokens; `syntax.WalkEnterLeave`
  provides enter/leave traversal. No mutation/caches/global state is used after
  parse; Source, Tree, Program, Tokens, Diagnostics, and Profile are immutable
  and safe for concurrent readers.

## Parser API

```go
res, err := parser.Parse(ctx, src, parser.Options{
    Profile: resolvedSyntaxProfile, // injected by caller; immutable
    // optional limits; zero selects documented defaults
})
if err != nil {
    // context.Canceled/DeadlineExceeded or invalid options/programmer error
}
```

`Parse(ctx context.Context, src []byte, opts Options) (*Result, error)` is
stateless. Syntax/encoding/profile/limit failures are diagnostics/Result state,
not Go errors. `Result` owns a copy of source bytes and exposes:

| API | Purpose |
|---|---|
| `Source`, `SourceSHA256` | owned immutable source and content hash |
| `Tree`, `Program`, `Tokens`, `Diagnostics`, `Profile` | complete parse output |
| `FullyParsed`, `CanFormat`, `LimitExceeded()` | validity/refusal/limit status |
| `ProfileID()`, `ProfileVersion()`, `ProfileConfidence()`, `VersionSensitive()` | selected profile metadata |
| `Range(syntax.Span) diag.Range` | BOM/CRLF/tab-aware span→range conversion |
| `TokenAt(offset)`, `NodeAt(offset)` | offset lookups over token/AST spans |
| `Comments()`, `CommentAttachments()`, `LeadingComments(span)`, `TrailingComments(span)`, `DanglingComments()` | raw comments + derived attachment metadata |
| `RequireCalls()` | syntactic `require`/`require_relative` facts |
| `SignificantTokens()` | non-trivia, non-newline tokens excluding EOF |
| `SerializeJSON(pretty)`, `SerializeJSONOptions(pretty, opts)` | deterministic versioned JSON snapshot |

### Additive F18 static string helper

`parser.DecodeStringLiteral(lex string) (string, bool)` decodes one
non-interpolated single- or double-quoted Ruby string token lexeme using the
M1 literal decoder; it rejects backtick/percent/heredoc/malformed and
interpolated forms. It is an additive consumer helper for F18 static require
path folding and does not change M1 parsing, `RequireCalls()`, AST/CST, or
golden output.

### Syntactic require facts (no load graph)

`RequireCall` records `Callee`, optional `Receiver`/`HasReceiver`, `ArgCount`,
first-argument kind (`literal` with decoded string value/span, `dynamic`, or
`missing`), and the call span. No path, `FileID`, extension preference,
require-stack, reachability, cycle, or unused/undefined load diagnostics exist in
M1; all files remain independently parseable.

### Comments and raw hooks

`Comments()` returns ordered raw comment views (`kind`, exact `text`, byte
`span`, shebang/magic flags) for line, embdoc, shebang, magic, data, and generic
comments. Derived attachment metadata classifies each comment as `leading`,
`trailing` (same line after a statement), or `dangling` without moving or
duplicating tokens. Inline-RBS-shaped and Zilant directive-shaped comments are
preserved verbatim for later F13/F27 consumers.

### JSON serializer format

`SerializeJSON` emits deterministic pretty JSON (2-space indent, LF, trailing
newline) or compact JSON with `schemaVersion`, `serializerVersion`, profile
identity/confidence/version-sensitive flags, `fullyParsed`, `contentSha256`,
`root` CST, `program` AST, ordered `tokens` (kind/span/flags/commentKind/lexeme/
message), and sorted `diagnostics` (code/severity/provider/message plus line/
column range and physical `startOffset`/`endOffset`). It is a test/debug/golden
format only; there is no new CLI command.

## Recovery, limits, cancellation, and refusal

For any input within limits, `Parse` returns a non-nil byte-reconstructible CST
and AST view and consumes to EOF. Recovery synchronizes at statement/list
boundaries, block/construct terminators, delimiters, and expression/token
boundaries; malformed input produces explicit error/missing nodes, deterministic
sorted/deduplicated diagnostics, bounded cascade suppression, and progress
without panics/hangs/stack overflow.

Default limits (per-call overridable via `parser.Options`, no globals, no config
keys in M1): `MaxInputBytes=16 MiB`, `MaxNestingDepth=256`, `MaxTokens=1,000,000`,
`MaxDiagnostics=100`, `MaxErrors=100`. Limit exceedance returns a non-nil
lossless result (minimal raw-error root for input/token cap; remainder error
wrap for mid-parse limits) with `syntax/limit-exceeded`, `FullyParsed=false`.
Context cancellation returns `context.Canceled`/`DeadlineExceeded` promptly with
no result/syntax diagnostics; there is no parser wall-clock timeout.

`FullyParsed`/`CanFormat` is true only when source is fully consumed with a
complete lossless tree, no Error/Unsupported/Missing nodes or validity-affecting
synthetic tokens, and no error-severity encoding/syntax/profile diagnostic.
Warning-only magic-encoding declarations do not make it false.

## CLI integration

The default shipped `lint` analyzer and `fmt` formatter parse `.rb` files with
the per-target resolved profile from F07/F05 (including stdin virtual paths and
multi-root targets). Injectable `RunOptions.Analyzer`/`Formatter` M0 interfaces
remain unchanged; an internal optional `AnalyzeContext`/`FormatContext` hook is
used only by shipped defaults so test hooks keep working and validation reparses
with the same profile.

- `lint` reports parser diagnostics through provider `syntax` in text/JSON/SARIF,
  applying CLI `--provider`/`--rule`/`--exclude-rule`/`--fail-on` filters/exit
  thresholds only. Invalid syntax/encoding exits `1`; warning-only magic
  declarations exit `1` at default warning threshold and `0` with `--fail-on
  error` unless filtered. Lint never applies syntax fixes in M1 and may consume
  partial trees.
- `fmt` parses before any formatting; `!FullyParsed`/error diagnostics refuse the
  whole file with stderr diagnostics, no writes, exit `1` for filesystem/stdin/
  `--check`/`--diff`. Warning-only magic declarations do not refuse and are not
  printed during successful M1 passthrough. Valid files remain byte-preserving
  passthrough (trailing spaces/CRLF/BOM unchanged) until the formatter milestone.
  Config, lint filters, and inline directives never affect refusal. See
  [docs/cli.md](cli.md).

## Conformance corpus and F08 reference workflow

Committed derived artifacts:

- `docs/research/f08/grammar-delta.md` — grammar-delta fact sheet.
- `docs/research/f08/delta-manifest.json` — deterministic machine-readable
  manifest (pinned upstream mruby 3.0.0 commit `0f45836b...`, archive/tree hashes,
  ordered patch hashes/notes, 12 deltas, divergent inventory, provenance).
- `docs/research/f08/source-manifest.yaml` — provenance summary.
- `docs/research/f08/coverage.json` — deterministic delta/fixture coverage report.
- `testdata/fixtures/f08/manifest.yaml` + manifested `corpus.json` and fixtures —
  original synthetic MIT fixtures plus one curated verified-permissive excerpt
  from upstream mruby `test/t/syntax.rb` with NOTICE attribution.

Offline conformance (`internal/conformance`, `go test ./...`, `zilant-tool
verify-policy`, `zilant-tool f08-coverage --check`) validates manifests/licenses/
provenance, corpus expectations/diagnostic codes/ranges, lossless invariants,
exact-vs-fallback profile behavior, and delta/divergent coverage. Required CI
never fetches/builds/runs reference mRuby, SDK, Ruby, or network. Maintainer-only
workflow:

```sh
# Requires local licensed SDK (read-only), Git, C toolchain, Ruby + rake, network.
go run ./cmd/zilant-tool reference run --sdk "$ZILANT_DRAGONRUBY_PATH" --workdir /tmp/zilant-reference --check
go run ./cmd/zilant-tool reference run --sdk "$ZILANT_DRAGONRUBY_PATH" --workdir /tmp/zilant-reference --write
go run ./cmd/zilant-tool reference cleanup --workdir /tmp/zilant-reference
```

The workflow verifies pinned archive/tree/patch hashes, normalizes patch path
prefixes/trailing newlines only in the external workspace after hash checks,
applies patches via `git apply`, builds upstream mRuby, compares reference
accept/reject outcomes over reference-tagged corpus fixtures, and only writes
reviewed derived coverage with explicit `--write`. Required-CI authority remains
the committed derived facts/corpus/expectations.

## Fuzz, goldens, benchmarks, and parity

- `FuzzParse` (parser package) and `FuzzLexer` (lexer package) seed from
  conformance/malformed/encoding/BOM/CRLF/magic/heredoc/regex/percent/deep/
  invalid-UTF8/unsupported/EOF inputs. Normal `go test ./...` runs all seeds on
  every platform; `zilant-tool fuzz-smoke --time 5s` runs each discovered target.
  Invariants: no panic/hang, non-nil tree/program, lossless reconstruction,
  bounded sorted/deduped valid diagnostics with catalog codes, `FullyParsed`
  consistency, deterministic serialized output, graceful limits/cancellation.
- Goldens: `testdata/goldens/parser/*.json` via `internal/golden`; update only
  with `UPDATE_GOLDENS=1 go test ./internal/parser -run TestParserGoldens`.
  Normal/CI runs never auto-update.
- Benchmarks (parser package; preloaded deterministic sources, `ReportAllocs`):
  `BenchmarkParse1000Line`, `BenchmarkParseLargeFlat`,
  `BenchmarkParseMalformedRecovery`; `BenchmarkLexer1000Line` in lexer.
  Initial baselines are committed in `benchmarks/baselines.json` for
  go1.27.5/linux/amd64/`github-actions-linux-amd64` from five samples, with the
  >20% ns/bytes/allocs comparator gate (`internal/tooling.CompareBenchmarks`).
  The 1000-line median envelope is ≤30 ms; large-flat scaling is near-linear.
  Refresh baselines only from reviewed same-runner/platform/Go measurements.
- Encoding/position parity matrix (empty/ASCII/BOM/CRLF/CR/LF/Unicode/astral/
  tabs/shebang/magic-warning/invalid-UTF-8/recovery/unsupported/limits) pins
  serialized output hashes and ranges in `internal/parser/parity_test.go` and runs
  natively on PR Linux amd64/arm64 and main macOS/Windows CI.

## F19 semantic index consumer note

`internal/index` consumes M1 parser AST/CST/span/range/diagnostic/limit models
through the documented parser consumer APIs to materialize Ruby
classes/modules/methods/constants/aliases/attributes, local bindings, static
`outputs[:name]`/`args.outputs[:name]` render-target occurrences, and inline RBS
span mappings without re-parsing Ruby syntax. It preserves malformed/partial
and invalid-UTF-8 recoveries as explicit partial/error statuses and never
fabricates declarations from error subtrees. See [index.md](index.md) for the
snapshot/query/join and incremental contracts.

## Evolution and compatibility

Syntax schema/token/node/diagnostic additions are additive within schema version
1; breaking changes require an explicit version bump, consumer updates, and
generated-code/golden/fixture refreshes. Diagnostic code meanings are never
silently reused; new codes require schema/metadata/catalog/docs/tests updates.
New DragonRuby language profiles add their own metadata language section, delta
facts, corpus fixtures/expectations, coverage, and reviewed reference workflow
run without changing older bundled facts or adding runtime network/SDK access.
