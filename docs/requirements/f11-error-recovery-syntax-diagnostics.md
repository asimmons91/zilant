# F11 — Error Recovery and Syntax Diagnostics

- **Status:** Approved (user sign-off 2026-12-31; all review questions resolved;
  Milestone 1 planning decisions D1–D22 recorded in
  `docs/requirements/milestone-1-decisions.md`)
- **Milestone:** 1 — Language and parser foundation
- **Type:** Parser reliability/contracts (error recovery invariants/strategies,
  shared syntax diagnostic catalog/ranges/metadata, resource limits/cancellation,
  `FullyParsed`/formatter refusal, provider/config/filter/suppression boundary)
- **Design references:** `docs/DESIGN.md` §§1.8, 3.3, 3.7, 4.5, 5.3, 5.6, 6.4,
  7.6–7.7
- **Inputs:** Approved F01 encoding/load/oracle decisions, F02 CI/fixture policy,
  F03 CLI/output/exit/filter/formatter contracts, F04 config rule-catalog
  contracts, F05 metadata rule catalog, F08 profile/delta/corpus, F09 lexer/
  diagnostics, F10 tree/parser/API, and Milestone 1 planning decisions D1–D22
- **Consumers:** F10 parser/tree integration, F12 conformance/golden/fuzz/quality
  gates, F03 default lint/fmt behavior, F04 rule catalog, F05 metadata pack/
  rules/SARIF docs, F13+ diagnostic providers, F20+ LSP partial trees, F27 lint
  rule engine

## 1. Purpose

Define Zilant’s parser error-recovery contract and syntax diagnostic system:
recovery invariants/strategies for malformed input, explicit
error/unsupported/missing node/diagnostic policy, the coarse stable `syntax/*`
plus `mruby/unsupported-syntax` diagnostic catalog with ranges/severities/
messages and metadata/SARIF/filter mapping, resource limits/cancellation,
`FullyParsed`/formatter refusal semantics, and the provider/rule/config/filter/
suppression boundary.

F11 defines and validates diagnostic/recovery/limit/refusal contracts consumed
by F10/F12/F03/F04/F05; implementation hooks live in the parser/tree/lexer
(F09/F10) and CLI defaults. F11 does not implement lexer/parser grammar/tree
schema/generator (F09/F10), reference reconstruction/corpus facts (F08),
conformance harness/quality-doc bundle (F12), lint rules, type checking,
formatter transformations, or LSP capabilities.

## 2. Locked inputs and constraints

- **Scope decision (D1/D2):** F11 owns recovery behavior/strategy requirements,
  shared syntax diagnostic catalog/limits/refusal contract; F10 owns parser/
  trees/API and consumes F11 recovery/diagnostic contracts; F12 owns conformance/
  quality gates. M1 parser foundation only; no lint rule/type/formatter/LSP
  feature logic.
- **Recovery contract (D15):** for source within limits, Parse returns a non-nil
  byte-reconstructible lossless CST + normalized AST view; malformed/unsupported
  regions become explicit error/unsupported/missing nodes; recovery makes
  progress, consumes to EOF, never panics/hangs/overflows; diagnostics sorted/
  deduped/cascade-suppressed/bounded; `FullyParsed`/`CanFormat` true only when no
  error/unsupported/missing nodes or validity-affecting synthetic tokens and no
  error-severity encoding/syntax/profile diagnostics.
- **Formatter refusal (D15/D17/D19):** formatter refuses whole file when not
  `FullyParsed`: diagnostics to stderr, no writes/partial formatting, skip/
  continue per F03, exit `1` including stdin/diff/check. Warning-only magic
  encoding declaration alone does not refuse. Config/filters/inline directives
  never affect refusal.
- **Limits/cancellation (D16):** defaults MaxInputBytes 16 MiB, MaxNestingDepth
  256, MaxTokens 1,000,000, MaxDiagnostics/MaxErrors 100 (overridable via parser
  options, per-call/no globals, no `zilant.toml` keys in M1); limit exceedance
  returns non-nil byte-reconstructible partial/raw-error-root Result with
  `syntax/limit-exceeded` (`FullyParsed=false`, no silent truncation/panic/Go
  error); context cancellation checked in bounded loops, returns context error
  promptly (mapped to F03 cancel exit/stream semantics); no parser wall-clock
  timeout; incremental/streaming deferred.
- **Diagnostic catalog (D18):** coarse stable codes provider `syntax`:
  `syntax/invalid-utf8`, `syntax/unexpected-token`, `syntax/expected-token`,
  `syntax/unterminated-construct`, `syntax/invalid-literal`,
  `syntax/limit-exceeded`, `syntax/non-utf8-encoding-declaration` (warning), and
  existing `mruby/unsupported-syntax` (error, parser/profile-owned; metadata
  provider updated to `syntax`). Add all to metadata rules overlay/pack with
  title/summary/default severity/preset/provider/provenance; no per-production
  code explosion; no syntax fixes/inline suppression.
- **Provider/rule/config boundary (D19):** parser diagnostics fixed provider
  `syntax`; `[lint.rules]`/presets configure only provider-`lint` rules; F04
  adapter exposes only provider-lint configurable IDs; parser-owned
  `mruby/unsupported-syntax` excluded from configurable lint rules; CLI
  `--provider`/`--rule`/`--exclude-rule`/`--fail-on` filters/exit only; inline
  directives F27 lint-rule-only; formatter ignores config/filters/directives.
- **Encoding/position/diagnostic integration (D17/D18):** all ranges use shared
  1-based line/code-point column + physical byte offsets with BOM/CRLF/tab rules;
  messages concise deterministic sanitized; existing `diag.Normalize` sort/dedup
  and F03 JSON/SARIF schemas unchanged; no source dumps/secrets/locale/host data.
- **Reference oracle boundary (D9/D20):** rejected-fixture expectations/diagnostic
  categories/ranges/recovery trees are Zilant-owned golden/F12 contracts, not
  required to match reconstructed mRuby error messages/recovery; reference only
  accept/reject facts.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Recovery contract/strategies | Progress/EOF/lossless invariants, synchronization points (statements/lists/expressions/block terminators/delimiters), representative malformed-case classes, error/unsupported/missing node policy, cascade suppression, deterministic partial tree/AST behavior |
| Diagnostic catalog + metadata | Coarse stable syntax/diagnostic code definitions/descriptions/ranges/severities/messages; metadata overlay rules entries/pack regeneration/provider updates; generated diagnostic descriptors/constants sync with schema |
| Diagnostic model/ranges | Shared `diag.Diagnostic` mapping/provider/range/message/ordering/dedup/sanitization rules for token/point/construct/EOF/limit/magic-comment errors; text/JSON/SARIF compatibility |
| Limits/cancellation/refusal contract | Defaults/options, graceful limit results, cancellation/CLI mapping, `FullyParsed` predicate, formatter whole-file refusal semantics and tests |
| Provider/config/filter/suppression boundary | Fixed parser diagnostic semantics, F04 catalog adapter restriction, CLI filter/threshold metadata registry integration, formatter independence, raw directive preservation; F04 docs/tests updates |
| Recovery/diagnostic corpus/tests/goldens | Malformed synthetic fixtures (reference reject and Zilant-only recovery classes), expectation metadata, catalog/range/golden/CLI/fuzz/limit/cancellation tests; docs updates |
| Documentation | `docs/diagnostics.md` catalog/provider-rule-config-filter-suppression/ranges/text-JSON-SARIF behavior; recovery/limits/refusal docs in `docs/parser.md`; metadata/F04 docs updates |

## 4. Functional requirements

### F11-R1 Scope, ownership boundary, and contracts

- F11 owns: syntax diagnostic catalog/code/severity/range/message/dedup/
  sanitization contract; metadata rule-entry/package integration for syntax
  diagnostics; error recovery guarantees/strategy requirements and malformed-
  corpus acceptance; parser limits/cancellation/recursion behavior contract;
  `FullyParsed`/formatter refusal predicate/behavior; provider-rule-config-
  filter-suppression boundary for parser diagnostics.
- F11 does not implement lexer/token/encoding scanning (F09), parser grammar/
  CST/AST schema/generator/API implementation (F10), reference reconstruction/
  profile/corpus facts (F08), F12 conformance harness/quality-doc bundle,
  lint rules/semantic/type checking, formatter transformations, or LSP features.
- F11 contracts are consumed by F10 parser/lexer/tree/API and F12 gates;
  diagnostics metadata consumed by F03/F05; config/filter semantics consumed by
  F03/F04/F27.
- **Acceptance:** boundary/interface tests/docs show F09/F10/F12/F03/F04/F05
  consumption; no parser/lexer implementation or lint/formatter feature logic in
  F11 scope beyond contract fixtures/tests.

### F11-R2 Syntax diagnostic catalog, descriptors, and metadata integration

- Maintain the coarse stable catalog per D18:
  - `syntax/invalid-utf8` (error) — invalid UTF-8 at first invalid byte;
  - `syntax/unexpected-token` (error) — invalid/unexpected token/character/
    construct grammar cannot accept;
  - `syntax/expected-token` (error) — missing required token/terminator/
    delimiter/keyword/operand, including unexpected EOF;
  - `syntax/unterminated-construct` (error) — unterminated string/heredoc/regex/
    percent literal or block comment;
  - `syntax/invalid-literal` (error) — malformed numeric/escape/character/literal
    content per profile;
  - `syntax/limit-exceeded` (error) — parser/lexer input/token/depth/diagnostic
    limit reached;
  - `syntax/non-utf8-encoding-declaration` (warning) — first-two-line magic
    encoding declaration non-UTF-8 (decoding stays UTF-8; no formatter refusal
    solely for warning);
  - `mruby/unsupported-syntax` (error) — F08-proven CRuby-only/divergent construct
    under exact profile; parser/profile-owned; metadata provider updated from
    `lint` to `syntax`; F27 later must not duplicate.
- Codes are stable/documented/additive; messages carry construct/token/expected/
  profile detail without code explosion; no parser diagnostic emits fixes.
  Generated diagnostic descriptors/constants from F10 schema align with metadata
  rules catalog.
- Add metadata rule entries in `internal/metadata/overlays/rules.json`, regenerate
  `internal/metadata/packs/dragonruby-7.25.json` (content hash/coverage counts/
  tests/docs updated) with stable `id`, `title`, original concise `summary`,
  `defaultSeverity`, `preset: recommended`, `provider: syntax`, provenance/
  reviewer; update F05 metadata docs/tests.
- **Acceptance:** metadata schema/generator tests validate entries/provider/pack
  hash; generated descriptors match overlay; catalog stability/docs tests; SARIF
  rule metadata lookup/filter validation finds all syntax codes; no duplicate
  `mruby/unsupported-syntax` emission/provider.

### F11-R3 Diagnostic model, range rules, messages, ordering, and rendering compatibility

- Use shared `diag.Diagnostic` model: provider `syntax` (path/display filled by
  CLI boundary), stable code, severity from catalog, shared `Range` (1-based line
  + Unicode code-point column + physical `StartOffset`/`EndOffset` per Q17/F09),
  concise deterministic sanitized message; no fixes/related-location requirements
  adding new schema fields in M1; no raw source dumps/secrets/locale/host paths.
- Range rules:
  - token/lexer invalid/unexpected: exact offending token/byte span;
  - expected/missing token: point range at insertion point (zero-width) or
    construct span when appropriate;
  - unterminated construct: opening construct/token through EOF position;
  - invalid literal/unsupported construct: exact construct span with token
    fallback;
  - limit-exceeded: offending point, or `1:1`/line1 col1 for input-size cap;
  - magic encoding warning: deterministic declaration value/comment span;
  - EOF/trailing-newline/CRLF/BOM/tab/multibyte positions follow F09 line-index/
    range conversion.
- Ordering/dedup: existing `diag.Normalize` deterministic sort/dedup applied by
  consumers/parser; no duplicate generic syntax error for a targeted
  `mruby/unsupported-syntax` construct; cascade suppression inside consumed
  error regions; diagnostics capped per limits (with explicit limit diagnostic).
- Rendering compatibility: existing F03 human line format/color/quiet rules,
  JSON schemaVersion 1, SARIF 2.1.0 rule metadata/UTF-16 conversion/paths/URI
  encoding unchanged; messages/severities/ranges flow through existing
  renderers/exit threshold; no new output fields/commands required in M1.
- **Acceptance:** range/catalog/message/sanitization unit/golden tests for all
  codes; JSON/SARIF/text golden tests for syntax diagnostics including warning/
  error/limit/unsupported/remapped provider; dedup/order/cap tests; no schema
  drift.

### F11-R4 Error recovery invariants and strategies

- Guarantees for any input within limits: `Parse` returns non-nil lossless CST +
  normalized AST view; valid constructs remain usable; malformed/unsupported
  regions become explicit error/unsupported/missing nodes; parser consumes to EOF;
  original tokens/trivia reconstruct input bytes exactly (synthetic missing tokens
  emit zero bytes); recovery makes progress (consumes token/closes error region),
  never loops; no panic/hang/stack overflow; limits produce explicit limit
  status/diagnostic.
- Recovery strategies/synchronization classes required:
  - statement/list recovery at newline/`;`/expression boundaries;
  - block/construct terminators (`end`, `else`, `elsif`, `when`, `rescue`,
    `ensure`, `do`/`end`, class/module/def/if/unless/while/until/for/begin/case/
    lambdas);
  - delimiter matching `()`, `[]`, `{}`;
  - expression/token recovery for missing operands/operators/arguments/commas,
    unexpected tokens, stray keywords/end tokens;
  - literal/lexical recovery for unterminated string/heredoc/regex/percent/
    block comment and invalid escapes/numerics;
  - unsupported profile construct recovery via explicit unsupported/error node
    covering construct, targeted `mruby/unsupported-syntax` diagnostic once (no
    generic duplicate), continue parsing to EOF.
- Representative malformed case classes must be covered by committed fixtures/
  tests/fuzz: truncated/incomplete constructs, missing/unmatched `end`, mismatched/
  unclosed delimiters, unterminated literals/comments, incomplete expressions/
  calls/arrays/hashes, stray tokens, bad numeric/escape sequences, malformed
  defs/classes, combination/nested malformed inputs, limits/cancellation.
- Multiple independent errors within cap reported deterministically; cascading
  secondary errors inside one consumed error region suppressed; error nodes
  don't masquerade as valid AST; AST views expose error/unknown nodes; partial
  tree behavior stable/documented (Zilant-owned; no reference error-tree parity).
- **Acceptance:** malformed/recovery fixture matrix + fuzz invariants verify
   progress/EOF/lossless/syntactic recovery/error nodes/no panics/hangs/stack
  safety/deterministic diagnostics/cascade suppression; targeted unsupported
  recovery tests; no duplicate generic error.

### F11-R5 Limits, cancellation, and recursion behavior

- Implement/document parser/lexer options with defaults per D16: MaxInputBytes
  16 MiB, MaxNestingDepth 256, MaxTokens 1,000,000, MaxDiagnostics/MaxErrors 100;
  per-call/immutable options, overridable in tests/consumers, no globals/no
  `zilant.toml` keys in M1.
- Limit exceedance behavior:
  - input-size cap: return non-nil minimal raw-error-root lossless Result +
    `syntax/limit-exceeded` at `1:1` (physical offsets valid), `FullyParsed=false`;
  - token/depth/diagnostic cap: stop further parsing/recovery, emit explicit
    `syntax/limit-exceeded` diagnostic at limit point, wrap unconsumed remainder
    as raw error/trivia node so byte reconstruction still holds, `FullyParsed=false`;
  - deterministic/no silent truncation/panic/Go error; lint reports diagnostic/
    exit `1`, formatter refuses; nested/recursive input bounded/stack-safe
    (depth counted before recursion), linear/progress-guaranteed loops, no
    quadratic recovery.
- Cancellation: `Parse` accepts `context.Context`, checks cancellation
  periodically in lexer/parser/recovery loops/statement/expression runs and
  before large allocations where practical; returns promptly
  `context.Canceled`/`context.DeadlineExceeded`; no bogus syntax diagnostics; CLI
  default analyzer/formatter context plumbing maps to F03 cancel exit
  (`CancelExit`)/stdout purity/no partial JSON/SARIF; no parser-internal
  wall-clock timeout; caller context governs.
- **Acceptance:** tests for each limit/value boundary/options override/raw-root
  reconstruction/limit diagnostic/formatter refusal/lint exit; deep/nested/
  pathological token/timing/fuzz tests; canceled/deadline contexts before/during
  parse return context error promptly; CLI cancel integration tests; defaults
  documented.

### F11-R6 `FullyParsed` predicate and formatter refusal contract

- Parser Result exposes deterministic `FullyParsed`/`CanFormat` determination
  (exact naming F10): true iff source consumed to EOF with complete lossless tree,
  no Error/Unsupported/Missing nodes or validity-affecting synthetic/missing
  tokens, and no error-severity encoding/syntax/profile diagnostic. Warning-only
  magic-encoding declaration diagnostics do not make it false.
- Formatter (shipped `defaultFormatter` integration per F10/R7):
  - if not `FullyParsed`/contains error diagnostics: refuse whole file, no writes/
    no partial formatting of valid sections; emit parser diagnostics to stderr
    per F03; skip and continue other files; exit `1` for syntax/encoding refusal
    (precedence `2 > 1 > 0`); stdin diagnostics stderr/stdout empty; `fmt --diff`
    emits no diff for refused file; `fmt --check` counts file failed;
  - warning-only magic declaration: formatter proceeds (valid files remain
    passthrough in M1), preserves comment, does not fail/refuse solely warning;
  - filters/config/inline directives/partial trees/limit flags never make
    formatter write invalid/unparsed file; targeted `mruby/unsupported-syntax`
    errors refuse; non-exact target suppression of targeted classification does
    not turn structurally unparseable code into formatter-safe code (structural
    error diagnostic/`FullyParsed=false`/refusal remains);
  - Lint reports diagnostics and may use partial AST; M1 lint has no syntax fixes.
- **Acceptance:** CLI/golden tests for valid/invalid/warning-only/unsupported/
  limit/invalid-UTF8/BOM/CRLF/stdin/diff/check/multi-file behavior and exit/
  stream/no-write contracts; formatter refusal independent of CLI filters/config/
  inline directives; warning non-refusal tests.

### F11-R7 Provider/rule/config/filter/suppression boundary

- Parser/lexer/profile/limit/encoding diagnostics are fixed provider-`syntax`
  diagnostics; `[lint.rules]`/`preset`/per-rule `off`/severity/options apply only
  to metadata rules whose provider is `lint` (`correctness/*`, lint-provider
  `mruby/*`, `dragonruby/*`).
- F04 rule-catalog adapter (`config.CatalogFromMetadata` or equivalent) exposes
  only provider-`lint` rules as configurable IDs; `syntax/*` and parser-owned
  `mruby/unsupported-syntax` rejected in `zilant.toml` as unknown/non-configurable
  with clear error; metadata registry retains all rules for CLI filters/SARIF/
  docs. Update F04 docs/tests (`docs/config.md`, fixtures/config tests).
- Syntax/encoding/profile diagnostics always run when parsing Ruby files;
  `preset=none`/lint config cannot disable them; magic warning fixed warning
  severity. CLI `--provider` (`syntax` selects all parser diagnostics; `lint`
  excludes them in M1), `--rule`/`--exclude-rule` (validated against full metadata
  registry) and `--fail-on` narrow report/exit per F03 and never affect parsing/
  `FullyParsed`/formatter refusal. Default threshold warning makes warning magic
  declaration exit `1` unless threshold overridden/filter; errors always fail.
- Inline directives (`# zilant:disable` etc.) remain F27 lint-rule-only; M1
  preserves raw comments but does not interpret/suppress parser/encoding/
  profile/limit diagnostics. Formatter has no provider/rule/config/filter
  behavior/refusal changes; LSP later treats parser diagnostics provider `syntax`
  and does not apply lint rule config; type/config diagnostics retain own
  separate rules.
- **Acceptance:** config tests prove provider-`syntax`/`mruby/unsupported-syntax`
  rules rejected for `[lint.rules]`, provider-`lint` rules still validated;
  CLI tests provider/rule/exclude/fail-on filters/exit with syntax diagnostics;
  preset=none syntax still reported; inline directive-shaped comments raw/no
  suppression; formatter refusal unaffected; docs updated.

### F11-R8 Recovery/diagnostic fixtures, expectations, golden/fuzz/integration tests

- Add synthetic malformed/recovery/diagnostic fixtures/expectations (with
  provenance/manifest under F08/F12 corpus layout) tagged as Zilant-owned
  recovery/encoding/limit tests where not reference-oracle accept/reject:
  unexpected constructs, expected diagnostics code/category/range, error node/
  partial tree invariants; reference reject expectations for malformed syntax
  where applicable.
- Add deterministic golden tests for diagnostic catalog/range/metadata/text/
  JSON/SARIF/CLI output using generated serializer/current F03 goldens; explicit
  `UPDATE_GOLDENS=1` only; representative limit/warning/unsupported/encoding/
  recovery cases; no host paths/OS-dependent output.
- Add fuzz seeds/checks (shared F10/F12 `FuzzParse`/`FuzzLexer`) covering
  diagnostics bounds/sorting/ranges/`FullyParsed`/no panics/hangs/limit
  progress; CLI integration tests for lint/fmt behavior and config/filter
  boundary; cross-platform/encoding parity per D22.
- **Acceptance:** fixtures/expectations/goldens/fuzz/CLI/config tests pass
  offline on PR Linux amd64/arm64 and main macOS/Windows matrix (race where
  supported); no SDK/network/Ruby; docs/runbooks updated (`docs/diagnostics.md`,
  `docs/parser.md`, F03/F04/F05 metadata/config docs).

### F11-R9 Documentation and M1 acceptance support

- Add/update `docs/diagnostics.md` documenting catalog codes/severity/titles/
  summaries/ranges/messages, provider/rule/config/filter/suppression boundary,
  `[lint.rules]` non-configurability of syntax rules, text/JSON/SARIF behavior,
  limits/cancellation diagnostics; document recovery/limits/refusal/formatter
  behavior in `docs/parser.md`; update `docs/metadata.md`, `docs/config.md`,
  `docs/cli.md` (default lint syntax diagnostics/fmt refusal/warning non-refusal),
  and F03/F04/F05 references as needed.
- Provide M1 traceability for D8/D9/D15–D19/D22 items and sign-off evidence:
  diagnostic catalog/metadata tests, recovery/limit/cancellation/fuzz/CLI/golden
  coverage, no fix/inline-suppression leaks, no schema drift; fold decision log
  entries into F11/F10/F12 tables.
- **Acceptance:** docs/catalog/metadata/tests/acceptance evidence complete and
  linked; offline/no-SDK/no-network/CI matrix checks pass; user sign-off
  recorded.

## 5. Non-functional requirements

- **Determinism/boundedness:** deterministic diagnostics order/ranges/messages/
  recovery tree across OS/arch; bounded tokens/depth/diagnostics/time/memory;
  linear/progress-guaranteed loops; no quadratic scan/recovery, panic, hang,
  stack overflow.
- **Security/privacy:** untrusted source cannot crash/exhaust/hang; messages
  sanitized/no source dumps/secrets/EULA/license keys; no project/SDK/DragonRuby
  execution, network, filesystem mutation, or config override.
- **Compatibility:** existing F03 text/JSON/SARIF schemas/goldens/F04 config
  behavior preserved except intentional syntax-diagnostic/provider changes
  documented/tested; stable codes additive; no new CLI commands/deps.
- **Maintainability:** catalog/metadata single source generated/synced; contracts
  documented/tested; recovery/changes provider-aware and schema-versioned; no
  duplicated rule tables/hardcoded messages across parser/CLI.

## 6. Dependencies and interfaces

- **F01/F02:** encoding/oracle/policy/fixture/license/CI contracts; shared
  `diag`/`encoding` foundations and F02 offline/no-SDK/quality policies.
- **F03:** CLI output/exit/filter/threshold/formatter refusal/stdin/cancel/stream
  contracts, shared `diag.Range`/text/JSON/SARIF renderers; default analyzer/
  formatter behavior integration.
- **F04:** config rule-catalog validation/adapter/schema/effective config docs;
  provider-`lint` catalog restriction and syntax rule config rejection; fail-on/
  filter behavior.
- **F05:** metadata schema/pack/rule registry/overlay/generator/content hash;
  syntax rule metadata entries/provider update/SARIF metadata/docs.
- **F08/F09/F10:** profile/delta/corpus facts, lexical diagnostics/ranges/
  positions, parser/tree/API/error-node/cancellation hooks; F11 supplies
  diagnostics/recovery/limits/refusal contracts consumed there.
- **F12:** conformance/recovery fixtures expectations, goldens, fuzz seeds,
  cross-platform/CLI/config consumer contract tests, docs/traceability/sign-off.
- **F13+/F20+/F27+:** consume fixed syntax diagnostics/provider/rule metadata/
  partial trees/limits/refusal contracts; F11 no lint/type/formatter/LSP features.
- **F11 does not preempt:** lexer/parser/tree/schema/generator implementation
  (F09/F10), reference facts/corpus ownership (F08), conformance harness/docs
  bundle (F12), config schema redesign beyond catalog boundary, lint rule engine/
  inline suppression, formatter transformations, LSP.

## 7. Acceptance criteria

- Scope/boundary/contracts implemented/tested; no lexer/parser/lint/formatter
  feature logic in F11 beyond contract fixtures/integration.
- Catalog/descriptors/metadata pack/rule provider/SARIF/JSON/text integration
  implement R2/R3; range/message/dedup/cascade rules verified.
- Recovery invariants/strategies/representative malformed classes/error/
  unsupported/missing nodes/partial tree invariants implement R4.
- Limits/cancellation/recursion/limit diagnostics/options/CLI behavior implement
  R5; `FullyParsed`/formatter refusal/warning non-refusal/invalid inputs implement
  R6; provider/config/filter/suppression boundary implements R7.
- Recovery/diagnostic fixtures/goldens/fuzz/CLI/config integration implement R8;
  docs/catalog/metadata/traceability/sign-off evidence implement R9.
- All offline/CI matrix tests/fuzz-smoke/goldens/race/policy/license/no-SDK/no-
  forbidden-dependency checks pass; user sign-off recorded.

## 8. Out of scope

- Lexer scanning/token vocabulary/encoding implementation (F09); parser grammar/
  tree/schema/generator/API implementation (F10); reference reconstruction/
  corpus facts (F08); conformance harness/quality gates/docs bundle (F12).
- Lint rule implementations/type checking/formatter transformations/LSP
  capabilities/semantic/load-graph resolution; inline-RBS/directive parsing;
  config schema changes beyond provider-`lint` catalog restriction/documentation.
- Auto-fixes for syntax diagnostics, new diagnostic UI/commands/schemas, custom
  wall-clock parser timeout, incremental/streaming parsing, execution/network/
  SDK access/new dependencies.

## 9. Resolved planning decisions applied

| Decision | Application in F11 |
|---|---|
| D1/D2/D8 | M1 parser foundation; parser/profile-owned `mruby/unsupported-syntax` error classification/F08 inventory/no duplicate generic error. |
| D9/D15 | Full 7.25 conformance sign-off; recovery partial-tree/lossless/progress/EOF/error-node guarantees; `FullyParsed`/formatter refusal; reference error parity not required. |
| D16 | Limits defaults/options/graceful limit diagnostic/cancellation/recursion/no wall-clock timeout/CLI cancel mapping. |
| D17 | Shared BOM/CRLF/UTF-8/range positions; invalid-UTF8 behavior; magic-comment warning non-refusal. |
| D18 | Coarse stable code catalog/provider `syntax`/metadata rule overlay/pack/SARIF/text-JSON mapping/no fixes/stable additive codes. |
| D19 | Fixed syntax diagnostics; `[lint.rules]` provider-lint-only; F04 catalog restriction/docs/tests; CLI filters/exit only; formatter ignores config/filters/directives; inline directives F27-only. |
| D21/D22 | Diagnostics/recovery fuzz seeds/goldens/benchmark integration; cross-platform/CI parity/docs/sign-off. |

## 10. Resolved review decisions

| ID | Decision |
|---|---|
| F11-Q1 | Keep the parser-level 16 MiB `syntax/limit-exceeded` diagnostic/raw-error-root contract as authoritative; do not require a CLI/F06 read preflight in M1. Optionally add a stat-based preflight later only if it preserves F03 exit/diagnostic semantics; document existing CLI read-before-parse ordering. |
| F11-Q2 | Shipped formatter refuses only on `FullyParsed == false` or error-severity diagnostics; warning-only magic-declaration diagnostics are filtered out of the formatter failure decision and not printed during successful passthrough in M1; lint reports warning normally; tests lock behavior. |
| F11-Q3 | F04 catalog adapter recognizes provider-`syntax` rules as present in metadata but non-configurable and emits a clear error such as "rule X is a syntax diagnostic and cannot be configured in [lint.rules]" (or equivalent) rather than generic unknown-rule noise; tests cover syntax/profile rules and normal lint rules. |

## 11. Review sign-off

- **Approved by user:** 2026-12-31
- **Review decisions resolved:** 2026-12-31 (F11-Q1..F11-Q3 accepted as
  recommended above).
- **Status:** F11 detailed requirements approved; all review questions resolved
  and recorded. Milestone 1 detailed requirements (F08–F12) are complete and
  signed off; F08–F12 implementation proceeds under these contracts.
