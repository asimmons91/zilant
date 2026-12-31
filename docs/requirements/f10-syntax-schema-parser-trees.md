# F10 — Syntax Schema, Parser, and Lossless/Semantic Trees

- **Status:** Approved (user sign-off 2026-12-31; all review questions resolved;
  Milestone 1 planning decisions D1–D22 recorded in
  `docs/requirements/milestone-1-decisions.md`)
- **Milestone:** 1 — Language and parser foundation
- **Type:** Parser front-end foundation (syntax schema/generated types, parser,
  lossless CST + normalized AST views, trivia/comment attachment, syntactic
  queries, parser consumer API, CLI/profile integration)
- **Design references:** `docs/DESIGN.md` §§1.5–1.8, 3.1–3.3, 3.6, 3.7, 4.1–4.5,
  4.8, 5.6, 6.4–6.5, 7.6–7.7
- **Inputs:** Approved F01 language/load-graph/positions decisions, F08 language
  profile/grammar-delta/corpus, F09 lexer/token/encoding/positions, F03/F04/F05/
  F06/F07 contracts, F11 diagnostic/catalog/limits contract, and Milestone 1
  planning decisions D1–D22
- **Consumers:** F11 recovery/diagnostics, F12 conformance/quality/consumer
  contracts, F03 default analyzer/formatter, F06/F07 profile/discovery integration,
  F13–F15 (AST/comments/positions), F20+ (LSP), F27–F36 (lint/formatter)

## 1. Purpose

Define Zilant’s schema-driven syntax layer and parser: strict JSON syntax schema
and generated Go types/visitors/serializers, a hand-written Pratt/recursive-
descent parser over the F09 lexer for the F08 profile grammar, an authoritative
lossless CST plus normalized semantic AST views sharing source spans, explicit
trivia/comment attachment and queries, syntactic `require`/`require_relative`
hooks, error/unsupported/missing node representation, and the immutable consumer
API including CLI default analyzer/formatter integration.

F10 builds parsed syntax/trees and syntactic query APIs. It does not implement
recovery policy/diagnostic catalog ownership/limits/cancellation/refusal
semantics (F11), conformance harness/quality gates/documentation traceability
(F12), RBS/type checking, semantic symbol/load-graph resolution, lint rules,
formatter transformations, or full LSP capabilities.

## 2. Locked inputs and constraints

- **Scope decision (D1):** Milestone 1 is F08–F12 parser/language foundation;
  F10 owns schema/codegen, tree structures, parser construction, parser query/API
  surface, and CLI default profile wiring; F11 owns recovery/diagnostics/limits/
  refusal policy; F12 owns quality/consumer contract gates.
- **Parser backend (DESIGN §3.2):** Zilant owns a pure-Go parser in-repo; no cgo,
  WebAssembly runtime, translated C, third-party parser generator/runtime, or
  new dependency; Prism is architecture reference only; parser implementation is
  hand-written Pratt/recursive-descent; generated code comes from Zilant’s own
  schema.
- **Schema/codegen (D11):** strict JSON schema under `internal/syntax/schema/`
  (tokens/nodes/diagnostics; UTF-8/unknown-field/duplicate-key validation,
  deterministic ordering/versioning, no YAML); generator `internal/syntaxgen` +
  maintainer CLI `cmd/zilant-syntax-gen --check` (stdlib-only/deterministic/not
  shipped; generated files committed with do-not-edit headers; CI check enforces
  drift; no build-time codegen). Package direction `internal/syntax` →
  `internal/lexer` → `internal/parser`; parser profile injected as data/interface;
  no config/engine/workspace/metadata package dependencies in syntax/parser core.
- **Tree representation (D12):** authoritative lossless CST contains every token/
  trivia/comment/error node with exact spans; normalized semantic AST views share
  CST spans without duplicate lexeme/trivia storage; every source byte is covered
  and reconstructible; explicit Error/Unsupported/Missing node/token kinds;
  zero-width synthetic/missing tokens flagged and excluded from byte
  reconstruction.
- **Comments/trivia (D12/D14):** explicit trivia tokens/classification (line/
  block/embdoc/shebang/magic/generic), derived leading/trailing/dangling
  attachment metadata without moving tokens, ordered raw comment queries; inline
  RBS/Zilant directives remain opaque raw comments.
- **Profile/CLI behavior (D3/D7/D8/D17/D19):** parser consumes resolved language
  profile/confidence from F07/metadata; exact profiles enable targeted
  `mruby/unsupported-syntax` classification; non-exact targets parse best-effort
  with version-sensitive classification suppressed; syntax diagnostics use
  provider `syntax`/fixed severities; shipped `lint` reports parser diagnostics
  (exit `1` on errors), shipped `fmt` parses/refuses invalid files while valid
  files remain passthrough; LSP stays M0 shell; no new CLI commands/flags;
  injectable `Analyzer`/`Formatter` test hooks remain intact.
- **Load graph deferred (D4):** parser exposes syntactic `require`/
  `require_relative` call facts/comment/trivia hooks only; no path/FileID/
  extension/require-stack/reachability resolution or diagnostics in M1.
- **API/positions/serialization (D13/D17):** stateless
  `Parse(ctx, src, opts) (*Result, error)` returns immutable owned Result; syntax
  errors are diagnostics not Go errors; byte `Span` + shared `diag.Range`
  conversion; no cache/incremental API in M1; generated deterministic versioned
  JSON serializer for debug/goldens; no new CLI command.
- **Recovery/limits/diagnostics (D15/D16/D18):** parser wiring exposes
  error/unsupported/missing nodes, progress/EOF/lossless invariants, limits
  (16 MiB/256 depth/1M tokens/100 diagnostics defaults), cancellation checks,
  `FullyParsed`/formatter refusal predicate, and provider `syntax` diagnostic
  contracts implemented/owned with F11.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Syntax schema + generator | `internal/syntax/schema/{tokens,nodes,diagnostics}.json`, strict validation/name-collision/version rules; `internal/syntaxgen` + `cmd/zilant-syntax-gen` deterministic generator/`--check`; committed generated Go types/constants/visitors/serializers under `internal/syntax` |
| Syntax primitives/tree API | CST/AST node/token/trivia/error/missing/unsupported representation, spans, parent/child/accessor APIs, generated traversals/walkers, lossless reconstruction invariants, semantic AST views/projections |
| Parser implementation | Hand-written Pratt/recursive-descent parser consuming F09 lexer/tokens, full F08 7.25 grammar coverage, context-sensitive mode handling, profile-driven divergent-syntax handling, exact/partial tree construction |
| Comment/trivia attachment + queries | Derived leading/trailing/dangling comment attachment metadata, ordered raw comment queries/classification, byte-preserving trivia attachment; raw inline-RBS/directive comments preserved |
| Syntactic query/consumer API | `Parse`/`Options`/`Result` immutable API, `Span`→`diag.Range`, token iteration/`TokenAt`/`NodeAt`, `Comments`, syntactic `RequireCalls` facts, profile ID/confidence/content hash, generated visitors/serializer |
| CLI/profile integration | Default `lint` analyzer and `fmt` formatter parse `.rb` files via parser with resolved per-target profile/context; injectable test hooks preserved; syntax diagnostics/exit/refusal behavior wired; stdin/multi-root profile handling |
| Tests/goldens/fuzz/benchmarks | Schema/generator determinism tests, unit/grammar fixtures, CST/AST/trivia/error goldens via generated JSON, recovery/invariants tests, fuzz seeds/contract tests, parser benchmarks/baseline support, cross-platform parity |
| Documentation | `docs/parser.md` API/model/profile/encoding/recovery/limits/CLI/golden/fuzz/benchmark docs; schema/generator/consumer/examples; metadata/profile integration notes |

## 4. Functional requirements

### F10-R1 Scope, ownership boundary, and package layering

- F10 owns syntax schema/codegen, `internal/syntax` generated types/visitors/
  serializers/primitives, parser construction/grammar implementation, CST/AST
  structure and attachment, parser query/API surface, and CLI default parser
  profile/context wiring. F10 does **not** own lexer token vocabulary/encoding
  (F09), diagnostic catalog/policy/limits/refusal semantics ownership (F11),
  conformance harness/quality gates/docs traceability (F12), RBS/type checking,
  semantic symbol/load-graph resolution, lint rules, formatter transformations,
  or LSP capabilities.
- Package layering: `internal/syntax` (generated schema types + primitives) →
  `internal/lexer` (F09) → `internal/parser` (F10); `internal/syntaxgen`/
  `cmd/zilant-syntax-gen` maintainer-only; parser consumes profile/options as
  injected values with no config/engine/workspace/metadata loader imports; no
  cycles or generated internal field-layout dependencies outside documented
  contracts.
- **Acceptance:** dependency/boundary tests/docs confirm package DAG/no forbidden
  imports; parser/profile fixtures run without config/engine/workspace/metadata
  packages; no feature logic/runtime codegen/SDK/network in generated/runtime
  code.

### F10-R2 Strict JSON syntax schema, generator, and deterministic codegen

- Define schema files under `internal/syntax/schema/`:
  - `tokens.json` (F09 vocabulary/definitions content: token kinds/names/flags/
    display strings);
  - `nodes.json` (CST node kinds, semantic AST node/view kinds, typed fields/
    child slots/cardinality/flags/trivia/error/unsupported/missing/attachment
    metadata);
  - `diagnostics.json` (F11 catalog codes/descriptors/default severity/title/
    summary/provenance metadata used for generated constants/metadata sync).
- Schema format is strict UTF-8 JSON using stdlib decoder wrapper rejecting
  unknown fields/duplicate keys/invalid names/collisions/reserved duplicates;
  explicit schema version/format/documentation; deterministic declaration/order
  rules; no YAML; no external schema/codegen dependency.
- Generator `internal/syntaxgen`/`cmd/zilant-syntax-gen`:
  - validates schema and generates Go types/constants/interfaces/visitors/
    walkers/deterministic serializers into `internal/syntax/*_gen.go` with
    do-not-edit headers, deterministic sorted output formatted with go/format;
  - supports explicit default write and `--check` verification (exit nonzero on
    drift/invalid schema); generator is maintainer/CI-only, stdlib-only, absent
    from shipped `zilant`;
  - generated files committed; normal `go build/test` never invokes codegen; CI
    `format-vet-policy`/verify runs `--check`.
- Generated schema/type additions are reviewable/additive; breaking schema
  changes require explicit version/consumer update; no hand edits to generated
  files pass check.
- **Acceptance:** generator unit/check tests cover valid/invalid schema,
  collisions/duplicates/unknown fields, deterministic byte-identical output,
  `--check` drift/failure, clean-checkout verify; generated code compiles/used by
  lexer/parser; no YAML/deps/build-time codegen.

### F10-R3 Authoritative lossless CST, normalized AST views, and tree invariants

- Implement CST as authoritative immutable lossless tree containing every token/
  trivia/comment/error/unsupported/missing node with half-open byte span, exact
  lexeme/trivia bytes (via F09 token stream/source), kind/flags; every source
  byte belongs to exactly one token/trivia/error span and concatenation
  reconstructs input bytes exactly (D12).
- Implement normalized semantic AST views/projections over the same CST/spans
  without duplicating lexeme/trivia storage: semantic nodes for program/
  statements/expressions/literals/calls/blocks/classes/modules/defs/constants/
  control flow adjacent to grammar coverage; each semantic node retains source
  span/children and links/access to underlying CST context; invalid/error regions
  appear as explicit error/unknown semantic nodes.
- CST/AST APIs provide immutable node kind/span/parent/child/field accessors,
  generated enter/leave visitors/walkers; no mutation after parse; no unsafe
  pointer cycles that break serialization/GC; consumers can traverse CST/AST
  deterministically.
- Explicit error/unsupported/missing representation: error nodes cover skipped/
  offending constructs; unsupported nodes wrap profile-divergent constructs
  (D8); missing tokens/nodes are zero-width synthetic flagged and excluded from
  byte reconstruction; recovered trees remain byte-reconstructible.
- **Acceptance:** invariant tests/properties over corpus/fuzz ensure byte-exact
  reconstruction, span coverage/containment/order, CST↔AST correspondence,
  no mutable/shared-state hazards, error/missing/unsupported behavior; visitor/
  accessor tests cover all node classes generated from schema.

### F10-R4 Parser grammar implementation for the DragonRuby/mRuby profile

- Implement recursive-descent/Pratt parser over F09 token/context-mode API
  according to F08 7.25 profile grammar and grammar-delta facts:
  - full statement/expression grammar, precedence/associativity, definitions
    (class/module/singleton/def/method-name/setter forms), blocks/lambdas/procs,
    control flow/loops/modifiers/rescue/ensure/case/when/begin/return/yield,
    literals/strings/interpolation/heredocs/regex/percent/symbols/arrays/hashes/
    calls/commands/indexing/assignments/operators/keywords/modifiers, comments/
    embdoc, `__END__`/DATA behavior per profile, and all F08 patched features;
  - context-sensitive constructs handled via F09 lexer modes without duplicating
    lexical logic; profile-driven divergent constructs recognized per F08
    inventory and represented with unsupported/error nodes/targeted diagnostic
    handoff to F11 (D8); unknown/ambiguous constructs follow ordinary grammar/
    error behavior.
- Parser accepts F08 conformance accepted fixtures without syntax errors and
  rejects rejected fixtures per expectations/ranges (F11/F12); parser exposes
  parse errors as diagnostics/error nodes instead of Go errors; no panic/hang.
- Grammar implementation is hand-written Go; schema does not generate parser
  productions; grammar changes follow F08 profile/delta updates/tests.
- **Acceptance:** conformance fixture/corpus tests pass for bundled 7.25 profile
  (accept/reject/unsupported classification); grammar/delta feature coverage;
  context-sensitive fixture tests; no duplicate lexer state/grammar outside
  profile facts.

### F10-R5 Trivia/comment representation, derived attachment, and raw preservation

- Preserve F09 trivia/comment tokens in CST order with exact bytes/spans/kinds
  (whitespace/newlines/CRLF/BOM/shebang/magic comments/line/block/embdoc/generic
  comments); parser must never drop/reorder trivia or normalize source bytes.
- Compute derived comment attachment metadata relative to CST/AST nodes
  (leading/trailing/dangling/associated comment groups) deterministically without
  moving/duplicating tokens; preserve blank-line/indentation/CRLF/comment order;
  expose queries (`Comments()`, attached/leading/trailing queries, raw comment
  kind/text/span) documented as derived views over authoritative token order.
- Inline-RBS-shaped (`# @rbs`, `#:`, `# @rbs!`) and Zilant directive-shaped
  (`# zilant:disable`) comments remain opaque raw tokens/text; M1 does not parse/
  validate/interpret them; tests lock lossless preservation/order/attachment for
  later F13/F27 consumers.
- **Acceptance:** CST comment/trivia goldens/invariants; attachment metadata tests
  for siblings/blocks/comments/CRLF/BOM/blank lines/no comment movement; raw
  directive/RBS-shaped comment preservation/query tests; formatter/comment hook
  consumer contract tests.

### F10-R6 Parser API, syntactic queries, and consumer contract

- Provide stateless parser API (D13):
  - `Parse(ctx context.Context, src []byte, opts Options) (*Result, error)` (names
    finalized in implementation; exact callable contract documented); `Options`
    carries resolved language profile/profile confidence, context/limits, no
    config/workspace/filesystem handles; invalid options/programmer errors or
    cancellation return Go errors, syntax/limits produce diagnostics/Result;
  - immutable `Result` owns `Source` bytes (caller mutation cannot corrupt
    tokens), non-nil `Tree` CST, normalized `Program`/AST view (non-nil for valid/
    malformed source), deterministic sorted/deduped `Diagnostics`, selected
    profile ID/version/confidence, `FullyParsed`, content hash/helper;
  - malformed/empty source follows F11 recovery/limits contracts; `Parse` safe
    for concurrent calls/readers, no global mutable state/cache/incremental API
    in M1 (future LSP cache wraps result).
- Consumer query surface:
  - node/token `Span` half-open byte offsets; `Result.Range(span)` / shared helper
    converts to `diag.Range` per Q17/F09 (BOM/CRLF/code-point/physical offsets);
  - ordered token/trivia iteration including/excluding trivia, simple `TokenAt`/
    `NodeAt` offset lookups (span-based), CST/AST accessors/generated visitors;
  - ordered raw comment queries + derived attachment queries;
  - `RequireCalls()` syntactic facts (D4): direct call nodes/receiver/callee
    `require`/`require_relative`, argument count, first-arg literal string value
    and span vs dynamic expression marker, call span; no path/FileID/load-graph
    resolution/diagnostics; tests ensure no resolution semantics;
  - profile ID/confidence/version-sensitive metadata exposed.
- Generated deterministic versioned JSON serializer (D13/D21) emits selected
  CST/AST/tokens/trivia/diagnostics views with stable order/spans/flags/messages;
  pretty/compact modes; test/debug only, no new public CLI command.
- **Acceptance:** API/consumer tests verify immutable ownership/concurrency,
  spans↔ranges, token/comment/require queries, error/result semantics, generated
  visitors/serializer determinism; F12 consumer mocks compile/run against these
  contracts; future F13/F20/F27 hooks documented/tested.

### F10-R7 Profile integration and CLI default analyzer/formatter wiring

- Parser consumes resolved language/profile data supplied by callers (CLI derives
  from F07 `ResolvedEngine` + F05 metadata language section, tests use profile
  fixtures); parser core does not load metadata/engine/config/workspace itself;
  profile instance/values are immutable/copied for concurrent parses.
- Wire shipped `defaultAnalyzer` (`lint`) and `defaultFormatter` (`fmt`) to parse
  supported `.rb` files per D3/D7/D17/D19:
  - lint reports parser/encoding/profile diagnostics via provider `syntax` text/
    JSON/SARIF, exit `1` on error diagnostics/threshold, valid files unchanged;
  - fmt parses before formatting; `FullyParsed=false`/error diagnostics refuse
    whole file with stderr diagnostics/no writes/exit `1` (stdin/diff/check per
    F03); valid files remain passthrough until formatter milestone; warning-only
    magic-declaration diagnostics do not cause refusal (formatter filters
    warnings from failure decision while preserving comments);
  - injectable `RunOptions.Analyzer`/`Formatter` interfaces/test hooks remain
    functional/unchanged so synthetic M0 tests continue to work; shipped
    defaults use per-target resolved profile/context via internal optional
    context/profile-aware hook or invocation-scoped adapter (no public interface
    breaking change without review);
  - per-target/multi-root profile selection mapped by resolved context/display
    path; stdin virtual path uses its resolved context/profile; no profile ->
    newest bundled best-effort behavior follows F07; LSP stays shell-only; no
    new commands/flags.
- Formatter/lint filters/config/inline directives follow D19: parser diagnostics
  fixed, CLI filters narrow lint report/exit, formatter refusal independent of
  filters/config/directives; no syntax fixes in M1.
- **Acceptance:** CLI integration/golden tests for valid/invalid syntax, BOM/
  CRLF/encoding warning, lint JSON/SARIF/text/exit/filters/profile behavior, fmt
  refusal/no-write/stdin/diff/check, injectable hook compatibility, multi-root/
  stdin profile selection; no LSP capabilities added.

### F10-R8 Normalized semantic AST hooks for downstream milestones

- Normalized AST/semantic views expose syntactic structure and source spans
  sufficient for F13–F15/F20+/F27+ without semantic resolution in M1:
  declarations/scopes/method/class/module/constant/attribute/block/parameter/
  call/method-invocation/assignment/control-flow/literal/string/heredoc/regex/
  percent/comment-facing hooks; all nodes have source spans and access to
  comments/trivia via CST/query APIs.
- Views must not claim resolved types/symbols/load graph; unknown/error/
  unsupported regions are explicit nodes; raw comments/requires/trivia remain
  available for later inline RBS/load/graph/lint features; API contracts/docs/
  tests lock this surface so later milestones need not reopen parser internals.
- **Acceptance:** consumer contract mocks demonstrate AST/comment/require/position
  access for F13/F20/F27-style consumers; tests confirm error/unknown nodes,
  no semantic resolution/type/load-graph behavior in F10.

### F10-R9 Recovery, diagnostics, limits, and cancellation integration

- Integrate F11 contracts into parser construction/tree/API:
  - error recovery produces partial CST/AST with explicit error/unsupported/
    missing nodes, deterministic progress/EOF/lossless invariant, bounded
    deterministic diagnostics/cascade suppression, `FullyParsed` predicate;
  - parser options/limits/cancellation enforcement in loops/recursion/bounded
    intervals; limit-exceeded returns non-nil byte-reconstructible Result +
    `syntax/limit-exceeded` (`FullyParsed=false`), no panic/hang/silent truncation;
    context cancellation returns context error promptly; default limits per D16
    (16 MiB, 256 depth, 1,000,000 tokens, 100 diagnostics) overridable via
    options;
  - diagnostics use shared provider-`syntax` catalog/ranges/messages/F11 mapping;
    generated diagnostic descriptors from schema/diagnostics catalog.
- **Acceptance:** recovery/limit/cancellation tests/fuzz confirm invariants and
  Result/error contracts; parser never stack-overflows on depth limits; CLI
  cancellation behavior preserved; diagnostics deterministic/sorted/deduped.

### F10-R10 Tests, goldens, fuzz, benchmarks, documentation, and cross-platform parity

- Add unit/integration tests for schema/generator, parser grammar/features,
  CST/AST/trivia/attachment, queries/API, errors/recovery/limits/cancellation,
  profile behavior/CLI integration, generated serializers; all synthetic MIT/
  verified-permissive fixtures/manifests per F08/F12.
- Add generated-JSON goldens via F12/D21 format (curated representative basic/
  trivia/BOM/CRLF/heredoc/regex/percent/recovery/unsupported/encoding/limit
  cases; `internal/golden` explicit `UPDATE_GOLDENS=1` only); no host paths/
  timestamps/OS-dependent output.
- Add F12 fuzz seeds/invariants for `FuzzParse` (lossless reconstruction,
  diagnostics bounds, FullyParsed, determinism, limits/cancellation, no panics/
  hangs) and parser benchmarks (`BenchmarkParse1000Line`, large-flat, malformed
  recovery) supporting D21 envelope/baseline; parser-only pure Go/perf budgets
  documented.
- Entire suite runs natively on PR Linux amd64/arm64 and main macOS/Windows
  matrix with byte-exact fixtures/OS-independent output per D22; race tests
  concurrent parse; no SDK/network/Ruby/optional tooling requirements.
- Documentation in `docs/parser.md` (architecture, schema/codegen, CST/AST,
  comments/trivia/attachment, queries/require/profile, spans/ranges/encoding,
  recovery/limits/cancellation/refusal, API examples, golden/fuzz/benchmark
  commands), schema/generator docs, metadata/profile integration notes; update
  F03/F05/F12 docs as needed.
- **Acceptance:** tests/goldens/fuzz seeds/benchmarks/docs/cross-platform parity/
  race gates complete; all offline/no-SDK/no-new-dependency checks pass.

## 5. Non-functional requirements

- **Determinism/portability:** output/tree/serialization/diagnostics/positions
  identical across OS/arch; byte-exact inputs; no host paths/locale/timezone/
  map-order dependence; LF/UTF-8 output.
- **Immutability/thread-safety:** Result/CST/AST/profile inputs immutable/read-only
  and concurrent-reader safe; no global mutable state; generated types usable
  without locking when read-only.
- **Performance/memory:** parser/lexer linear/bounded, within F12 D21 envelope
  (1000-line median ≤30 ms on Linux amd64 CI, near-linear large-flat scaling,
  allocations tracked); no quadratic recovery; generated code efficient and
  compile-friendly; no `O(n²)` attachment/query on normal inputs.
- **Maintainability/schema evolution:** generated code strictly from schema
  (`--check` clean); schema/package/versioned contracts documented/tested;
  additive evolution or explicit version bump; no hand-edited generated files;
  stdlib-first/no new dependencies/cgo/WASM/runtime network.

## 6. Dependencies and interfaces

- **F01/F08:** language profile/grammar delta/conformance corpus/expectations,
  load-graph/comment/encoding/magic-comment decisions; profile data consumed as
  read-only inputs.
- **F09:** lexer token stream/context modes, token vocabulary/schema content,
  source/trivia/encoding/positions/ranges/lexical diagnostics, limits/
  cancellation; F10 generator emits token types/constants from F09 vocabulary.
- **F11:** shared syntax diagnostic catalog/metadata mapping/recovery policy/
  limits/cancellation/`FullyParsed`/formatter refusal/provider-rule-config-
  filter boundary; F10 implements tree/recovery hooks/parser API consuming F11.
- **F12:** conformance harness/expectations/coverage, fuzz targets/seeds, golden
  format/harness, benchmarks/baseline/envelope, consumer contract tests,
  cross-platform/encoding parity/CI placement, docs/traceability/sign-off gates.
- **F03/F04/F05/F06/F07:** CLI shell/rendering/exit/analyzer/formatter hooks;
  config rule catalog/provider boundary; metadata language section/registry/
  rule metadata; workspace discovery/FS/context; F07 ResolvedEngine profile
  confidence/version-sensitive flag. F10 wires default CLI integration but does
  not own F03/F04/F05/F06/F07 semantics.
- **F13–F15/F20+/F27–F36:** AST/CST/visitors/comment/require/span/range/
  diagnostic hooks for later RBS/type/LSP/lint/formatter consumers; F10 no
  feature logic/semantic resolution.
- **F10 does not preempt:** lexer token semantics (F09), recovery/diagnostic
  policy ownership (F11), conformance/quality gates/docs traceability (F12),
  RBS/types/load graph/lint/formatter/LSP features, engine/config/workspace
  resolution.

## 7. Acceptance criteria

- Scope/boundaries/package layering implemented/tested; schema/codegen strict
  deterministic/committed `--check` clean; no build-time codegen/new deps.
- Lossless CST + normalized AST views/trivia/comment/error/missing/unsupported
  nodes/visitors/attachment implement R3/R5; full 7.25 profile grammar/parser
  coverage/context modes/divergent handling implement R4.
- Parser API/immutable Result/query surface/require syntactic facts/spans↔ranges/
  generated serializer implement R6; profile integration/CLI analyzer+formatter
  wiring/profile selection/filter/refusal behavior implement R7/R9.
- Downstream AST/comment/require/position hooks and consumer contracts implement
  R8; recovery/limits/cancellation/diagnostics integration implements R9.
- Tests/goldens/fuzz seeds/benchmarks/docs/cross-platform parity/race gates
  implement R10; offline/no-SDK/no-network/no-new-dependency checks pass; user
  sign-off recorded.

## 8. Out of scope

- Lexer token vocabulary/source encoding/positions implementation ownership (F09);
  recovery policy/diagnostic catalog/metadata mapping/limits/refusal semantics
  ownership (F11); conformance/quality/documentation traceability harness (F12).
- Inline RBS/annotation parsing, RBS/type checker/core profile, semantic symbol
  tables/load graph resolution, lint rules, formatter transformations, full LSP
  capabilities, HLSL/config/asset parsers.
- Incremental parser/cache/document store, new public CLI commands/flags,
  formatter transformations, syntax autofixes, executing project/SDK/DragonRuby/
  mRuby, network/telemetry, new dependencies/cgo/WASM/third-party parser
  generator/translated C, generated code at build time.

## 9. Resolved planning decisions applied

| Decision | Application in F10 |
|---|---|
| D1/D2 | M1 parser foundation; F10 owns schema/parser/trees/API/CLI wiring; F11/F12 own recovery-diagnostics/quality gates. |
| D3/D7/D8/D19 | Parser consumed by shipped lint/fmt defaults; profile exact/best-effort behavior; targeted unsupported classification; provider-`syntax` fixed diagnostics/filter/refusal boundaries; injectable hooks preserved. |
| D4 | Syntactic `require`/`require_relative` query facts only; no path/load-graph resolution. |
| D11 | Strict JSON schema + committed deterministic generated Go code via `cmd/zilant-syntax-gen --check`; package direction `syntax`→`lexer`→`parser`. |
| D12/D13/D14 | Authoritative lossless CST + normalized AST views; trivia/comment/error/missing/unsupported representation; comments raw/attachment; stateless immutable API; generated versioned JSON serializer; no cache in M1. |
| D15/D16 | Recovery partial-tree/progress/EOF/lossless invariants; limits/cancellation integration; `FullyParsed`/refusal contract with F11. |
| D17/D18 | Shared spans/ranges/BOM/CRLF positions; provider `syntax` diagnostic catalog/generated descriptors/metadata. |
| D21/D22 | Parser fuzz/golden/benchmark envelope; native cross-platform parity/race/docs/consumers. |

## 10. Resolved review decisions

| ID | Decision |
|---|---|
| F10-Q1 | Keep M0 `Analyzer`/`Formatter` interfaces unchanged; add internal optional context/profile-aware hooks (or invocation-scoped default adapters mapping target/display path to F07/F05 resolved profile + `RunOptions.Context`) used only by shipped defaults; injectable test hooks/M0 contracts remain intact. |
| F10-Q2 | Parser returns warning diagnostics separately from error/`FullyParsed`; shipped formatter refuses only on `FullyParsed == false` or error-severity diagnostics, preserves comments, and does not fail on warning-only results; M1 formatter does not print warning-only diagnostics (valid files remain passthrough), lint reports warning normally. |
| F10-Q3 | F10 requirements define schema format/validation/codegen mechanism, required node categories/coverage/invariants/APIs; exact node-field tables live in `internal/syntax/schema/*.json` reviewed in implementation PRs and gated by generator checks/conformance tests. |
| F10-Q4 | Build lossless CST and normalized semantic AST views eagerly in a single `Parse` call, sharing CST spans without duplicated lexeme/trivia storage; Result is immediately complete/immutable; optimize representation later if profiling requires without API change; no separate CST-only/AST-only parse modes or lazy mutable caching. |

## 11. Review sign-off

- **Approved by user:** 2026-12-31
- **Review decisions resolved:** 2026-12-31 (F10-Q1..F10-Q4 accepted as
  recommended above).
- **Status:** F10 detailed requirements approved; all review questions resolved
  and recorded. Milestone 1 detailed requirements (F08–F12) are complete and
  signed off; F08–F12 implementation proceeds under these contracts.
