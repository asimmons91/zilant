# F09 — Lexer, Source Text, and Encoding

- **Status:** Approved (user sign-off 2026-12-31; all review questions resolved;
  Milestone 1 planning decisions D1–D22 recorded in
  `docs/requirements/milestone-1-decisions.md`)
- **Milestone:** 1 — Language and parser foundation
- **Type:** Language front-end foundation (token vocabulary/lexer, source text/
  UTF-8/BOM/line-ending/position model, comments/trivia tokenization, lexical
  diagnostics)
- **Design references:** `docs/DESIGN.md` §§1.5, 1.8, 3.1–3.3, 3.7, 4.5, 5.6,
  6.4, 7.6–7.7
- **Inputs:** Approved F01 language/encoding/magic-comment decisions
  (F01-LANG-22..24, 03-language-and-parser.md), F08 language profile/grammar
  deltas/corpus, F03/F04 shared positions/diagnostics/CLI contracts, F05/F07
  metadata/engine profile selection, and Milestone 1 planning decisions D1–D22
- **Consumers:** F10 syntax schema/parser/trees, F11 error recovery/diagnostics,
  F12 conformance/quality gates, F03 default analyzer/formatter, F13 raw comment/
  inline-RBS extraction, F20+ LSP position conversion, F27 raw suppression
  directives

## 1. Purpose

Define Zilant’s pure-Go Ruby/mRuby lexer and source-text model for the
DragonRuby language profile: exact token vocabulary and token/trivia stream,
UTF-8/BOM/CRLF/LF/magic-comment handling, byte-span and shared diagnostic-range
conversion, lexical diagnostics/error tokens, and lexical limits/cancellation.

F09 transforms immutable source bytes into a lossless, deterministic token/trivia
stream and lexical diagnostics. It does not build syntax trees/normalized ASTs,
perform grammar-level parsing/error recovery (F10/F11), parse inline RBS/type
annotations, resolve `require` paths/load graphs, format files, implement lint
rules, or resolve engine/SDK profiles (F07).

## 2. Locked inputs and constraints

- **Scope decision (D1):** Milestone 1 is the F08–F12 parser/language foundation;
  F09 owns token vocabulary, lexer implementation, source text/encoding/position
  rules, lexical classification, and lexical diagnostics; parser/tree/recovery/
  CLI/formatter integration belong to F10–F12.
- **F08 profile facts:** accepted token/keyword/operator/literal/lexer states and
  grammar deltas come from the versioned `language` metadata profile and F08
  delta manifest; lexer behavior is profile-parametrized rather than duplicating
  hardcoded DragonRuby/mRuby-specific facts. No guessing beyond F08 evidence.
- **Source encoding policy (F01-LANG-22..24, D17):** UTF-8 only (US-ASCII valid
  subset); optional single leading UTF-8 BOM `EF BB BF`; LF/CRLF preserved; no
  per-file encoding switch; magic encoding comments on the first two physical
  lines recognized/preserved; non-UTF-8 declarations warning; invalid UTF-8
  targeted error/formatter refusal.
- **Encoding/position contract (D17):** byte spans are half-open physical byte
  offsets from file start including BOM; `diag.Range` is 1-based line and Unicode
  code-point column plus physical `StartOffset`/`EndOffset`; BOM is leading trivia
  and excluded from grammar/line-1 column counting; CR of CRLF adds no column;
  tabs and each valid UTF-8 rune count one code-point column; standalone CR
  profile-verified (default one column/whitespace).
- **Lossless/trivia contract (D12/D14):** every source byte belongs to a token or
  trivia token; concatenated lexemes reconstruct input bytes exactly; comments
  classified lexically (line, block/embdoc, shebang, magic encoding, generic raw)
  and preserved verbatim; `# @rbs`/`#:`/`# @rbs!`/`# zilant:disable` remain opaque
  raw comment text; no inline-RBS/directive semantics.
- **Diagnostics contract (D18/D19):** lexical diagnostics use provider `syntax`
  with the coarse stable catalog (`syntax/invalid-utf8`, `syntax/unexpected-token`,
  `syntax/invalid-literal`, `syntax/limit-exceeded`,
  `syntax/non-utf8-encoding-declaration` warning, etc.) and shared `diag`
  ranges/messages; no fixes; not configurable via `[lint.rules]`; no inline
  suppression.
- **Pure Go/no dependency constraints:** stdlib-only or existing approved pure-Go
  internal packages; no cgo/WASM/translated C/external lexer generator or new
  dependency; no network/SDK/project execution; source owned immutable; no
  filesystem/config reads inside lexer core.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Token schema/vocabulary | `internal/syntax/schema/tokens.json` token/trivia/comment/error kinds/flags/display metadata (F09 vocabulary content; F10 generator emits Go types/constants); profile-driven keyword/operator tables where appropriate; schema tests |
| Lexer implementation | Pure-Go lexer over immutable source bytes + resolved language profile: tokens/trivia stream, literal/string/heredoc/regex/percent/interpolation handling per F08, comment/embdoc/shebang/magic classification, lexical error tokens, cancellation/limits |
| Source/encoding/position module | Pre-lex UTF-8 validation, BOM handling, line-ending/line-index position conversion (`Span` ↔ shared `diag.Range`), shared `internal/encoding` BOM-aware updates, EOF/CRLF/tab/rune handling |
| Lexical diagnostics | Stable lexical diagnostic codes/ranges/messages/error tokens, deterministic sort/dedup, warning magic-encoding declaration behavior; integration with F11 catalog/metadata |
| Magic-comment/shebang classification | First-two-physical-line encoding declaration recognition (`# encoding:`, `# coding:`, Emacs `# -*- coding: ... -*-` per F08/F09 spec), first-line shebang, UTF-8 alias acceptance, non-UTF-8 warning, verbatim preservation |
| Tests/goldens/fuzz/benchmarks | Encoding/BOM/CRLF/magic-comment matrices, literal/contradiction edge cases, lossless reconstruction, token-stream goldens, `FuzzLexer` (+ parser integration seed), lexer benchmark, cross-platform parity |
| Documentation | Token vocabulary/lexer/encoding/position/comment-classification/limits docs; lexical diagnostic catalog cross-reference; fixtures/provenance updates as needed |

## 4. Functional requirements

### F09-R1 Scope, ownership boundary, and interface contract

- F09 owns token vocabulary/lexical categories, lexer scanning behavior,
  UTF-8/BOM/source text/position rules, lexical trivia/comment classification,
  lexical errors/diagnostics, and lexer limits/cancellation. F09 does **not**
  own grammar productions/precedence/parser trees (F10), parser recovery policies
  or shared diagnostic catalog ownership (F11, though F09 consumes catalog),
  syntax schema generator mechanics (F10), inline-RBS parsing (F13), load graph,
  formatter/lint/LSP features, or engine/profile selection (F07).
- Lexer API consumes immutable source bytes (owned by result/consumer) plus a
  resolved F08 language profile value; no config/engine/workspace/filesystem/
  metadata loader imports in lexer core; no global mutable state; deterministic/
  thread-safe per-call.
- **Acceptance:** boundary/interface tests/docs verify inputs/outputs and no
  config/engine/parser-recovery/feature logic in F09; profile injection tests
  prove no hidden hardcoded profile facts.

### F09-R2 Token vocabulary, token/trivia stream, and lossless invariant

- Define token kinds/flags/display metadata for:
  - keywords/operators/delimiters/punctuation, identifiers/constants/method-name
    forms (`?`/`!`/`=`/setter contexts), global/instance/class variables,
    numeric/string/symbol/regex/percent/heredoc/character literals and
    interpolation segments, comments/trivia, EOF, and explicit lexical error/
    invalid tokens per F08 grammar;
  - trivia tokens for spaces, tabs, newlines/CRLF/CR, line continuations, leading
    BOM (when present), comments (line, block `=begin`/`=end`, shebang, magic
    encoding/generic raw), and EOF trivia; every raw source byte belongs to
    exactly one token/trivia token span in order.
- Token stream exposes ordered tokens including trivia and filtered views
  (non-trivia/comment); every token exposes kind, exact lexeme/source span
  (half-open byte offsets), flags/classification metadata and line/column
  conversion via F09 position helper. Concatenating token lexemes in order
  reproduces input bytes exactly (including BOM/CRLF/comments/whitespace).
- Token vocabulary is generated/typed through F10 schema/codegen; F09 owns the
  token definitions/content in `tokens.json` and lexer behavior, F10 owns
  generator/schema tooling/deterministic `--check` enforcement.
- **Acceptance:** table/fixture tests cover all token classes and trivia kinds;
  lossless reconstruction property over corpus/fuzz inputs; schema generator
  check passes; token/trivia classification tests match F08 profile facts.

### F09-R3 UTF-8 validation, BOM handling, and invalid-encoding behavior

- Validate UTF-8 before lexing; valid UTF-8/US-ASCII proceeds normally. Optional
  one leading UTF-8 BOM `EF BB BF` is represented as explicit leading trivia
  spanning `[0,3)` and excluded from grammar input/line-1 column count; physical
  byte offsets/lexemes include it; additional U+FEFF after the leading byte
  sequence is ordinary source content for grammar/lexer.
- Invalid UTF-8: emit one `syntax/invalid-utf8` error at the first invalid byte
  (line/column computed after BOM stripping and CRLF handling; physical offsets
  include BOM; end one code-point/byte column later); do not lex/parse the invalid
  remainder or emit cascaded syntax diagnostics; return a non-nil minimal
  raw-error-root result/lexical outcome covering the source bytes for lossless
  reconstruction and `FullyParsed=false` (lexer/parser integration contract).
- Do not pre-reject valid UTF-8 NUL/control bytes as encoding errors; patched
  reference grammar/lexer determines whether they are valid source, otherwise
  lexical syntax diagnostic at their exact range/byte.
- Update shared `internal/encoding` position/validation helper(s) for BOM-aware
  columns/physical offsets consistently with F04 TOML/F03 invalid-UTF-8
  tests; maintain existing `syntax/invalid-utf8` text/JSON/SARIF golden contract
  (BOM-aware tests added).
- **Acceptance:** encoding/BOM/CRLF/invalid-byte matrix tests including first/
  middle/last byte, multibyte invalid sequences, BOM+invalid, BOM-only, empty,
  CRLF/tabs; lint/formatter integration tests confirm encoding diagnostic/refusal;
  shared encoding helper tests updated.

### F09-R4 Line endings, byte spans, line index, and shared range conversion

- Preserve exact line-ending bytes in trivia (`\n`, `\r\n`, standalone `\r`);
  lexer must not normalize source bytes in token/trivia lexemes.
- Position rules: line starts at 1; `\n` increments line/reset column; CR directly
  preceding LF is part of the line ending and adds no column; line-1 leading BOM
  is excluded from columns; `\t` and every valid UTF-8 code point count as one
  code-point column; byte offsets are physical from file start; `Span{Start,End}`
  is half-open; EOF/trailing-newline positions are defined/tested; standalone CR
  behavior follows F08/F09 profile evidence (default whitespace/one column,
  documented, no host-dependent variation).
- Provide a deterministic `LineIndex`/position helper usable by lexer/parser/
  diagnostics and consumers: byte offset → line/code-point column + physical
  offset, `Span` → `diag.Range` consistent with F03/F04/shared `internal/diag`;
  cache/line lookup must be `O(log n)`/linear-efficient for diagnostics and not
  mutate source; CRLF CLI display remains LF-clean; LSP UTF-16 conversion occurs
  only at protocol boundary later.
- **Acceptance:** unit/golden tests for positions at line starts/ends, BOM/CRLF/
  CR/multibyte/astral/tab/EOF/empty files, span→range parity with `diag`/
  `encoding`; cross-platform identical bytes/results.

### F09-R5 Lexical language coverage per DragonRuby/mRuby profile

- Lex according to F08 accepted profile/grammar-delta facts, including as
  applicable:
  - keywords/modifiers/operators/precedence tokens, identifiers/Unicode rules
    and method-name token forms, constants/global/instance/class variables;
  - numeric literals (decimal/hex/octal/binary/floats/exponents/underscores/
    invalid forms per profile), character literals, symbols/symbol-key forms;
  - single/double strings and profile-confirmed backtick/command string literals
    per F08 facts, interpolation segments/nesting, escapes,
    line continuations, percent literals (`%q/%Q/%w/%W/%i/%I/%s/%r/%x` etc per
    profile), regex literals vs division context (lexer state per grammar),
    heredocs (delimiters/squiggly/indented forms per F08 facts), comments/
    embdoc/line continuation rules;
  - unsupported/divergent literal/syntax constructs per F08 profile yield
    targeted or generic lexical/profile outcomes where identifiable, with exact
    ranges and no crashes.
- Lexer/parser context handoff: context-sensitive lexing (regex vs division,
  interpolation/heredoc modes, percent/string states) must expose enough state/
  callbacks or streaming tokens for F10 parser to request appropriate mode
  unambiguously; document API contract and avoid parser knowledge duplication.
- **Acceptance:** fixture-driven tests cover every F08 delta/token feature and
  shared Ruby edge cases; identical accepted/rejected lexical decisions relative
  to F08 reference corpus expectations; lexer state API tests for context
  switches/interpolation/heredoc/regex; unknown/unverified profile facts have
  explicit status rather than guessed behavior.

### F09-R6 Comments, shebang, magic encoding declarations, and raw preservation

- Lex comments as explicit lossless trivia tokens with lexical classification:
  line comments, block `=begin`/`=end` embdoc comments (including unterminated
  block comment token/error), shebang first line, magic encoding declarations,
  and generic raw comments; preserve exact bytes/order/indentation/CRLF/blank
  lines; no comment content rewriting/stripping.
- Magic encoding comments:
  - recognize only declarations on the first two physical lines (BOM/blank/
    comment lines do not extend the window; shebang on line 1 is classified;
    line 2 declaration recognized); exact Ruby forms `# encoding: <name>`,
    `# coding: <name>`, Emacs `# -*- coding: <name> -*-` (and verified variants
    pinned by F08/F09 fixtures); `=begin` blocks/inline comments after code are
    not declarations;
  - preserve declaration verbatim; UTF-8 spellings aliases accepted silently;
    non-UTF-8 declarations emit one warning-severity
    `syntax/non-utf8-encoding-declaration` diagnostic with deterministic range
    (declaration value/comment range) and message; never switch decoding; no
    formatter refusal solely for this warning;
  - `# @rbs`, `#:`, `# @rbs!`, `# zilant:disable`, and all other directive/RBS
    comment text are opaque raw comments; M1 does not parse/validate/interpret
    them (F13/F27).
- Expose ordered raw comment/trivia query hooks (via token stream/F10 tree
  API): kind, raw lexeme, span; derived attachment metadata belongs to F10/F12
  consumer contracts, with F09 preserving the token order needed for them.
- **Acceptance:** matrix tests for comment kinds/shebang/magic forms/UTF-8
  aliases/non-UTF-8 warning/no warning for block/inline/later-line declarations;
  lossless comment byte preservation with CRLF/BOM; raw directive/RBS-shaped
  preservation tests; BOM/CRLF magic comment positions.

### F09-R7 Lexical diagnostics, error tokens, limits, and cancellation

- Emit lexical diagnostics during lexing as internal/neutral code/severity/range/
  message records from the F11 catalog; lexer→parser/Result integration converts
  them into shared `diag.Diagnostic` entries with `Provider: "syntax"` (path/
  display filled by the CLI boundary), matching F11-R3; no lexical diagnostic
  bypasses the catalog/`Result.Diagnostics` contract:
  - `syntax/invalid-utf8` per R3;
  - `syntax/unterminated-construct` for unterminated string/heredoc/regex/percent
    literal/block comment where lexer detects at EOF;
  - `syntax/invalid-literal` for invalid numeric/escape/character/literal forms
    per profile;
  - `syntax/unexpected-token` for invalid/unrecognized characters/lexical forms
    (including NUL/control when grammar rejects);
  - `syntax/limit-exceeded` for lexer resource limits; magic warning per R6.
- On lexical error, preserve consumed bytes via error/invalid tokens or trivia
  so lossless reconstruction holds; do not emit duplicate cascading diagnostics
  for the same consumed lexeme; continue scanning where safely recoverable or
  stop with explicit error/raw coverage per contract; diagnostics deterministic/
  sorted/deduped by consumer/normalize.
- Respect parser/lexer options limits (D16): input max bytes (checked/
  coordinated with F10/F11), token cap, nesting/state depth for heredoc/
  interpolation/percent/string modes, diagnostics cap; bounded loop progress;
  context cancellation checked periodically in lexer loops; limit exceedance
  yields explicit result/diagnostic status (not silent truncation/panic);
  cancellation returns context error promptly.
- **Acceptance:** tests/fuzz verify error tokens/lossless reconstruction,
  diagnostics codes/ranges/warning/error behavior, limit/cancellation exit/
  status, no panic/hang/progress violations; lexer never emits fixes.

### F09-R8 Lexer API, token-stream integration, and source ownership

- Public/internal lexer API (final names in implementation docs) supports:
  - scanning source bytes with a resolved language profile/options and context;
  - ordered token iteration including trivia and filtered non-trivia views;
  - access to token kind/lexeme/span/flags/comment classification and lexical
    diagnostics/limits/status;
  - deterministic EOF token/trivia representation and source-end span;
  - context-sensitive mode entry points or state machine callbacks consumed by
    F10 parser without exposing unsafe mutable state/global caches.
- Source bytes/lexemes are immutable/owned by the parse result or documented
  caller contract; concurrent lexing calls on separate inputs/profile values are
  race-free; no shared mutable global tables (profile tables immutable/copied).
- F09 integrates with F10 generated token types/schema and F11 diagnostic
  descriptors; no circular package dependencies (`syntax` → `lexer` → `parser`).
- **Acceptance:** API/consumer tests for token iteration/filtering/trivia/source
  reconstruction/profile injection; race test concurrent lex/parse; no imports
  violating package direction; scanner API supports all parser context needs.

### F09-R9 Tests, fuzz, goldens, benchmarks, documentation, and cross-platform parity

- Provide deterministic tests/fixtures covering R2–R8 with synthetic MIT/
  verified-permissive provenance as applicable; no SDK/network/Ruby required.
- Add `FuzzLexer` (if standalone lexer API) and ensure `FuzzParse` seed coverage
  per F12/D21: token/trivia lossless reconstruction, progress, bounds, no panic/
  hang, errors/diagnostics sanity; seed from encoding/BOM/CRLF/magic-comment/
  literal/heredoc/regex/percent/comment/error corpus.
- Add representative lexer/token-stream goldens using F10 generated
  deterministic JSON serializer (or parser goldens where token view is exposed),
  including comments/trivia/BOM/CRLF/magic warning/error tokens; keep snapshots
  curated/small; no auto-update in CI.
- Add lexer benchmark(s) (e.g. 1,000-line fixture) feeding/aligning with F12/D21
  parser performance envelope; record allocations.
- Document token vocabulary/lexer modes, encoding/BOM/CRLF/position rules, comment
  classification/magic-comment policy, lexical diagnostic codes/ranges, limits/
  cancellation, API examples, and test/fuzz/golden commands in `docs/parser.md`/
  token docs; update fixture manifest/NOTICE as needed.
- Entire suite runs natively on PR Linux amd64/arm64 and main macOS/Windows matrix
  with byte-exact fixtures/OS-independent output per F12/D22; race tests where
  supported; no platform skips except unavailable optional tooling.
- **Acceptance:** tests/goldens/fuzz seeds/benchmark/docs complete; cross-platform
  parity/race/coverage gates pass; no prohibited SDK/dependency/network.

## 5. Non-functional requirements

- **Determinism/portability:** token stream/lexer diagnostics/byte reconstruction
  identical across OS/arch; no host newline/path/case/locale/timezone dependence;
  explicit LF/CRLF/BOM bytes; UTF-8 output.
- **Lossless/immutability:** source bytes/lexemes never mutated; lexer handles
  immutable shared input safely for concurrent readers; no global mutable state.
- **Security/boundedness:** linear progress, bounded tokens/nesting/diagnostics,
  cancellation checks, no panics/hangs/OOM/quadratic scans on malformed input;
  no execution/network/filesystem/config reads.
- **Maintainability:** profile-driven token/literal behavior coherent with F08
  facts; no duplicated hardcoded profile facts; schema-generated token types/
  constants; deterministic tests/docs; stdlib-first/no new dependencies.

## 6. Dependencies and interfaces

- **F01/F08:** locked encoding/BOM/magic-comment/grammar facts; F08 language
  profile/delta manifest/corpus expectations supply profile facts and token/
  literal feature inventory.
- **F10:** syntax schema/codegen generates token/trivia/comment/error token types/
  constants from F09 vocabulary; F10 parser consumes lexer token stream/context
  modes; F10 tree owns full trivia/comment attachment/queries; serializer emits
  token views/goldens.
- **F11:** diagnostic catalog/codes/severities/range/message contracts, limits/
  cancellation/diagnostic-normalize/refusal integration; F09 emits lexical
  diagnostics/status.
- **F12:** encoding/BOM/CRLF/magic-comment parity tests, golden harness, fuzz
  seeds/targets, lexer/parser benchmarks/envelope/baseline, consumer contracts,
  docs/CI gates.
- **F03/F04/F05/F06/F07:** shared `diag.Range`/JSON/SARIF/CLI formatting and
  shared `internal/encoding` helper updates; F05 metadata language profile/rules;
  F07 profile selection/confidence; F06 canonical paths/FS for CLI target I/O;
  F03 default analyzer/formatter integration consumes parser/lexer diagnostics.
- **F13/F20+/F27+:** raw comment/trivia spans/classification and shared position
  helpers for inline RBS/LSP/lint later; no feature logic in F09.
- **F09 does not preempt:** parser grammar/trees/API (F10), recovery/diagnostic
  policy ownership (F11), conformance harness/gates (F12), inline RBS/type
  checking, load graph, lint/formatter/LSP features.

## 7. Acceptance criteria

- Scope/boundary/API implemented/tested; profile-driven lexer with no hardcoded
  duplicate facts/config/engine/parser-recovery logic.
- Token vocabulary/stream/trivia/lossless invariant/schema-generator integration
  implement R2; UTF-8/BOM/invalid-encoding behavior implements R3; position/
  CRLF/line-index/range conversion implements R4.
- Lexical language coverage (keywords/operators/identifiers/literals/strings/
  interpolation/heredoc/regex/percent/symbols/numerics/comments/embdoc) and
  context-sensitive mode API implement R5–R8.
- Comment/magic-comment/shebang classification/warning/raw preservation implements
  R6; lexical diagnostics/error tokens/limits/cancellation implement R7.
- Tests/fuzz/goldens/benchmark/docs/cross-platform parity/race gates implement
  R9; offline/no-SDK/no-network/no-new-dependency checks pass; user sign-off
  recorded.

## 8. Out of scope

- Grammar productions/precedence/parser AST/CST/visitors/traversal/syntax schema
  generator implementation (F10); parser recovery algorithms/diagnostic policy
  ownership/formatter refusal predicate (F11); conformance harness/CI gate
  orchestration/docs traceability (F12).
- Inline RBS/annotation parsing, RBS/type system, symbol tables/load graph,
  lint rules, formatting transformations, LSP capabilities, HLSL/config/asset
  parsers.
- Non-UTF-8 decoding/transcoding, normalizing source line endings, rewriting
  comments/directives, executing project/SDK/DragonRuby/mRuby, network/telemetry,
  new dependencies/cgo/WASM/translated C, adding CLI commands/catalogs.

## 9. Resolved planning decisions applied

| Decision | Application in F09 |
|---|---|
| D1/D2 | M1 parser foundation; F09 owns token vocabulary/lexer/source encoding positions/lexical diagnostics. |
| D12/D14 | Explicit trivia/comment tokens; derived attachment metadata owned by tree layer; raw inline-RBS/directive comments opaque/preserved. |
| D16 | Lexer checks limits/cancellation; input/token/nesting/diagnostic caps with explicit limit statuses, no panics/hangs. |
| D17 | UTF-8 pre-validation, BOM-aware positions/physical offsets, lossless CRLF/LF, magic first-two-line comments warning/no decoder switch. |
| D18/D19 | Coarse `syntax/*` lexical codes/provider `syntax`/metadata mapping; fixed syntax diagnostics, config filters/refusal boundaries. |
| D21/D22 | Lexer fuzz/seed invariants, token-view goldens/generated JSON format, lexer benchmarks/budget, cross-platform parity/CI placement. |

## 10. Resolved review decisions

| ID | Decision |
|---|---|
| F09-Q1 | F09 owns token kinds/flags/vocabulary content in `internal/syntax/schema/tokens.json` and lexer behavior; F10 owns schema loading/validation/generator mechanics and committed generated Go types/constants. |
| F09-Q2 | Pin first-two-physical-line magic declaration forms `# encoding: <name>`, `# coding: <name>`, and Emacs `# -*- coding: <name> -*-` in F09 fixtures; accept UTF-8 family aliases (`utf-8`, `utf8`, case-insensitive) silently; warn on all other declared encodings without decoder switching; classify first-line shebang; exclude `=begin`/inline/later comments. |
| F09-Q3 | F09 exposes a stateful/streaming lexer API with explicit mode controls/callbacks/pushback or lookahead for parser-driven context switches (regex vs division, heredoc, interpolation nesting, percent/string modes); F09 owns all lexical-state logic and parser does not re-implement it. |
| F09-Q4 | Preserve standalone CR as trivia/whitespace counted as one code-point column without incrementing line; LF and CRLF are canonical line terminators; F08 patched-reference profile evidence may refine standalone-CR behavior via versioned profile metadata/tests. |

## 11. Review sign-off

- **Approved by user:** 2026-12-31
- **Review decisions resolved:** 2026-12-31 (F09-Q1..F09-Q4 accepted as
  recommended above).
- **Status:** F09 detailed requirements approved; all review questions resolved
  and recorded. Milestone 1 detailed requirements (F08–F12) are complete and
  signed off; F08–F12 implementation proceeds under these contracts.
