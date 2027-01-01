# F15 — Type Checking and M1 Parser Gap Research Facts

- **Captured:** 2026-12-31
- **Status:** Milestone 2 F15 fact-pinning research spike plus implemented F15
  type environment/checker/CLI/fixtures. Planning facts in sections 1–5 are
  retained as the pre-implementation baseline; implementation defaults and
  measurements are documented in `docs/rbs.md` and `docs/research/f15/coverage.json`.
- **Machine-readable source pins:** [`source-manifest.yaml`](source-manifest.yaml)
- **Related:** `docs/parser.md`, `docs/diagnostics.md`,
  `docs/requirements/f10-syntax-schema-parser-trees.md`,
  `docs/requirements/f11-error-recovery-syntax-diagnostics.md`,
  `docs/DESIGN.md` §§1.8, 3.4–3.5.

## 1. M1 parser/API baseline facts

- **Entrypoint/API (confirmed-source, current main `5719d8d`):**
  `parser.Parse(ctx, src, opts) (*Result, error)` returns immutable owned
  `Source`/`SourceSHA256`, lossless `Tree` (`syntax.Tree` with ordered
  `Tokens`), normalized `Program` (`syntax.Program`), `Tokens`, sorted/deduped
  `Diagnostics`, selected `Profile`, `FullyParsed`/`CanFormat`,
  `LimitExceeded()`, profile ID/version/confidence/version-sensitive accessors,
  `Range(span)`, `TokenAt`, `NodeAt`, `Comments`, `CommentAttachments`,
  `LeadingComments`/`TrailingComments`/`DanglingComments`, syntactic
  `RequireCalls`, `SignificantTokens`, and deterministic versioned
  `SerializeJSON`/`SerializeJSONOptions`.
- **Generated syntax schema:** 27 token kinds, 68 node kinds, 8 syntax
  diagnostic descriptors, generated visitors (`Walk`, `WalkEnterLeave`) and
  serializer (`schemaVersion`/`serializerVersion` 1) in
  `internal/syntax/generated.go`.
- **Existing tree/semantic coverage:** class/module/singleton/def,
  calls/commands/method/safe-navigation/require calls, literals
  (string/symbol/numeric/regexp/percent/heredoc/character/boolean/nil),
  arrays/hashes/pairs, blocks/do/lambda, assignment/operator/unary/ternary/
  conditional/loops/case/begin-rescue clauses, return/yield/break/next/redo/
  retry, alias/undef, parameters/arguments/locals (as syntax), parentheses/
  indexing/range/defined/statement modifiers, comments/trivia/error/
  unsupported/missing nodes.
- **Limits/defaults (confirmed-source):** `MaxInputBytes=16 MiB`,
  `MaxNestingDepth=256`, `MaxTokens=1,000,000`, `MaxDiagnostics=100`,
  `MaxErrors=100`; per-call options/no globals; cancellation returns Go context
  error; parser benchmark baseline uses Go 1.27.5, linux/amd64,
  `github-actions-linux-amd64`, five samples: 1000-line median 6,607,263 ns /
  11,292,798 B / 63,120 allocs; large-flat 62,165,590 ns / 170,316,800 B /
  811,415 allocs; malformed-recovery 2,496,107 ns / 1,948,791 B / 13,917 allocs
  (20% tolerance, memory-gated; baseline in `benchmarks/baselines.json`).
- **DX design targets (DESIGN §1.8):** lint/format ~1,000-line file <150 ms;
  LSP startup <200 ms; completion/hover/signature p95 <100 ms; no M2
  parser/type-checker benchmark measurements exist yet.
- **Existing fixtures/gates:** 31 F08 conformance fixtures, 13 parser JSON
  goldens, 11 CLI goldens, 9 fuzz targets (`FuzzParse` and `FuzzLexer` are the
  M1 parser/lexer targets), M1 parser/golden/parity/race/benchmark gates.

## 2. Concrete M1 parser gaps for RBS inline and type checking

| Gap | Confirmed M1 state | Impact for F13/F15 |
|---|---|---|
| Local scopes/bindings | No symbol table/binding analysis; identifiers and assignments are semantic `VariableReference`/`Assignment` nodes; local-vs-method ambiguity is unresolved | F15 needs a scope/local analysis pass over AST/CST; cannot rely on parser to know local types or declaration ownership |
| Literal values | Numeric/string/symbol/character nodes store span only; no decoded-value API (string decoder is internal for require facts) | F15 needs literal typing/value extraction; can derive from source slices or add additive helper APIs |
| Strings/heredocs/percent/regexp/interpolation | Lexer keeps string/percent/regex/heredoc opener as opaque tokens; interpolation content is skipped inside one token (no interpolation AST segments); heredoc body is a trivia token | Decide/document typing of interpolated/heredoc/percent/regex content as `String`/unknown; no inner-expression type checking unless an additive parser hook is approved |
| Comment association | Raw comments ordered/spanned and attachment metadata only relative to `Statement` nodes (leading/trailing/dangling); no comment-block grouping or declaration/attribute/parameter association | F13 needs its own declaration-aware comment association/grouping pass matching Zilant Inline RBS v1 |
| Declaration semantics | Class/module/def/singleton/alias/constant syntax nodes exist; `attr_*`, visibility, `include`/`extend`/`prepend`, `module_function`, `define_method`, hash/array/string syntax remain generic calls/expressions | F15/F14 need declaration projection rules; dynamic definitions unknown/untyped; inline attribute/mixin/visibility extensions need source/AST extraction |
| Cross-file/project index | Each `Parse` is single-file; `RequireCalls` are syntactic facts only; no symbol table/load graph/caching | F15 needs a one-shot per-scope declaration/type environment over F06 inventory + project RBS/inline; no incremental cache in M2 |
| M1 schema/golden stability | Generated schema/visitors/serializer/goldens/parity hashes are locked by M1 tests | Additive M1 helper APIs/fixes only when required; re-run all M1 conformance/golden/parity gates |

## 3. Diagnostics/config/CLI baseline

- Documented providers currently: `lint`, `syntax`, `types`, `config`, `hlsl`,
  `asset` (no `rbs` provider yet); existing metadata rules have only `lint` and
  `syntax` providers.
- F04 config already has `[rbs] paths` (additive to `sig/**/*.rbs`) and
  `[rbs] type-diagnostics` enum `off|error|warning|info|hint` default `off`;
  inline RBS enabled by default with no toggle. `config.CatalogFromMetadata`
  exposes provider-`lint` rules only; config validation recognizes other
  providers' rules as non-configurable and rejects them in `[lint.rules]`
  (current message hardcodes “syntax diagnostic”; must be generalized for
  future `types`/`rbs` rules).
- M1 CLI default analyzer/formatter parse `.rb` only; `.rbs`/HLSL/config retain
  shared UTF-8 validation/passthrough (`syntax/invalid-utf8` provider `syntax`).
  Wiring RBS parsing/type checking into lint/fmt and adding provider `rbs` are
  M2 work.
- No `rbs`/`types` diagnostic rules exist in metadata yet; no RBS/core-profile
  packs/generator/extraction tooling exists yet beyond reserved metadata maps.

## 4. Proposed M2 fixture/enforcement planning facts

- **Limits:** reuse M1 per-file defaults (16 MiB input, 256 nesting, 1M tokens,
  100 diagnostics/errors) for RBS/inline parsing and candidate type-check runs,
  with per-call options/cancellation; any type-environment file-count/size cap
  and final type-checker numeric envelope must be established during F15
  implementation/benchmarking (no measured M2 baseline exists yet).
- **Synthetic representative corpus (needed; SDK samples cannot be copied):**
  multi-file MIT DragonRuby-style game with Ruby + project `.rbs` + inline
  annotations, reopened classes/modules, mixins, generics/overloads, literals/
  locals/blocks/control flow, dynamic/unknown cases, malformed RBS/inline
  recovery, encoding/BOM/CRLF cases, and absent/uncertain core APIs. Use for
  conformance, false-positive gate, consumer mocks, and benchmarks.
- **Benchmark plan:** RBS parser 1,000-line/large-flat/malformed, inline
  extraction, type-check 1,000-line Ruby+RBS, and combined lint path; record
  medians/allocations on same runner/Go/platform baseline policy (5 samples,
  20% ns/bytes/allocs gate) and validate against DESIGN §1.8 150 ms lint/format
  target after implementation.
- **Fuzz plan:** `FuzzRBS`, `FuzzInlineRBS`, `FuzzTypeCheck` (or equivalent)
  with lossless/progress/diagnostic-bound/determinism/cancellation invariants,
  seeded from M2 fixtures and malformed cases; run in normal tests and existing
  fuzz-smoke discovery.

## 5. Planning gaps (resolved by F15 implementation)

- The pre-implementation gap list (unmeasured benchmarks/corpus/inference
  matrix/environment limits) is resolved in section 6: limits are pinned to
  4,096 files / 64 MiB / 200,000 declarations / nesting depth 64, the corpus
  and benchmarks are committed, and the explicit matrix/checker tests cover the
  required constructs.
- No additive M1 syntax schema fields were required; literal/declaration/scope
  analysis is implemented over existing M1 AST/CST/source slices, preserving M1
  schema/golden/parity compatibility.
- Type diagnostic catalog/provider rule entries (28 total), `[rbs]
  type-diagnostics` severity mapping, CLI/doctor additive reporting, and `.rbs`
  lint/fmt behavior are implemented as documented in `docs/rbs.md`.
- `rbs`/`types` metadata rules, F14 RBS packs/core profile, and the F15
  conformance fixture corpus exist and pass offline gates.


## 6. F15 implementation facts (derived)

- `internal/rbstypes`: immutable type model, conservative compatibility with
  unknown dominance, optional/union normalization, alias expansion with cycle
  guards, deterministic bounded rendering; type-kind/compatibility table,
  alias-cycle, deep-render, and determinism tests in
  `internal/rbstypes/types_test.go`.
- `internal/typecheck`: immutable per-scope environment (`Build`) consuming F14
  embedded signature layers/project `.rbs`/inline/syntactic Ruby fallback with
  precedence core < DragonRuby < project `.rbs` < inline; `rbs/unknown-name`
  (including superclass and class/module alias targets), `rbs/
  duplicate-declaration`, `rbs/conflicting-declaration` (kind/generic/module-
  self/superclass/alias/recursive-alias cycles), deterministic second-pass
  method aliases, inline/class constants, environment caps (4,096 files / 64 MiB
  / 200,000 declarations / nesting depth 64) with deterministic partial
  environments, and cancellation; conservative local checker (`Check`)
  implementing the F15-R4 matrix (control flow/else/ensure, block-parameter
  shadowing, explicit block returns, constructor `self.new`, assignment cascade
  suppression, nested expression/lambda/block/`super` traversal) and four
  `types/*` codes with unknown/dynamic fallthroughs.
- CLI integration (`internal/cli/types_analysis.go`, `fmt.go`, `doctor.go`):
  provider `rbs`; `.rbs` lint/fmt behavior; default analyzer environment cache
  per context; severity mapping; `types/*`/`rbs/*` rule metadata in the 7.25
  pack (28 rules total); doctor additive RBS summary/config lines.
- Corpus/fixtures: `testdata/fixtures/f15/` original MIT synthetic corpus (20
  fixtures: 6 accepted covering dynamic/unknown, Data/Struct conditional,
  control flow, optional/union, blocks/yield, generics, type aliases, `use`,
  mixins, inline constants, available/uncertain/absent profile behavior,
  BOM/CRLF, and runtime-unknown superclass/mixin plus `||`/`&&` fallback; 14
  diagnostic fixtures covering every F15 diagnostic plus malformed RBS/inline
  recovery, invalid UTF-8, alias expansion/cycles, else-branch control flow,
  inline constants, and exact code/count/range expectations), validated offline
  by `TestF15CorpusExpectationsAndFalsePositiveGate` with zero types
  diagnostics on accepted cases plus PR review regression tests in
  `internal/typecheck/review_fixes_test.go` (rounds 1–4: lambda/block clauses,
  nested closure scopes, lexical namespaces/constants/`use` ambiguity, mixin
  canonicalization/precedence, explicit receivers, malformed Ruby exclusion,
  generic variance/arity/receiver substitution, instance/singleton ivars,
  module functions, cancellation, `alias_method`, coverage provenance/
  fingerprint, `--fix` scope-diagnostic retention, runtime-unknown superclass/
  mixin handling, truthiness-aware operators, explicit return deflection,
  untyped-parameter return preservation, multi-target `.rbs` environments,
  canonical same-layer conflicts, limit partial-environment suppression, linear
  alias resolution, and rune-safe literal render sanitization). `FuzzTypeCheck`
  is discovered by existing fuzz-smoke with fixture/malformed/encoding/deep/
  dynamic seeds and determinism/cancellation/code/range/limit/malformed-no-types
  invariants; `verify-policy` checks F15 coverage report sync. Provisional benchmarks
  measured on local linux/amd64 Go 1.27.5: environment build ~20.8 ms / 58 MB /
  257k allocs for 1,000-line Ruby+RBS+inline; type check ~1.9 ms / 4.9 MB /
  27k allocs; combined CLI lint with type diagnostics ~27 ms / 73.3 MB /
  329k allocs, under the 150 ms DESIGN §1.8 envelope.
- M2 traceability: `docs/requirements/milestone-2-traceability.md`.
