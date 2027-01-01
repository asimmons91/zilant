# F31 — RBS Formatter

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis and formatting layer
- **Type:** Language formatter implementation, shipped `defaultFormatter` integration, conformance/quality gates
- **Design references:** `docs/DESIGN.md` §§1.8, 3.4, 3.5, 3.7, 6.1–6.6, 7.3–7.7
- **Inputs:** M3 decisions M3-D1–M3-D22; F29 `docs/formatter-style-spec.md` RBS section, Doc IR/printer, shared engine, option resolution,
  attachment/verbatim hooks, validation pipeline, write hooks, test scaffolding; F13 RBS 4.4.1 parser, lossless CST, normalized AST,
  comments/annotations, `FullyParsed`/diagnostics/fixtures/goldens; F15 type checker/CLI integration R7 valid-RBS passthrough/refusal and
  inline-annotation boundary; F03 `fmt` CLI/diff/check/stdin/error/exit contracts (R5, R9) and shipped `Formatter` hooks; F04 `[formatter]`
  schema/defaults/effective config; F08–F12 encoding/BOM/CRLF/fixture/quality-gate conventions; F16 edge-case facts; F02
  fixture/fuzz/benchmark/CI/licensing policy
- **Consumers:** F03 `fmt` CLI and shipped `defaultFormatter` for `.rbs`; F29 style/golden/traceability coverage; F15 analyzer/linter (formatting
  stays independent of type diagnostics); F20–F26 future M4 LSP full-document formatting delivery via formatting data API; CI and docs

## 1. Purpose

- Replace the F15 valid-RBS byte-preserving passthrough with a real, deterministic, width-aware RBS 4.4.1 formatter consuming the F29 Doc
  IR/style specification and the F13 lossless RBS parser/AST/comment/annotation model. F31 retains F15's strict refusal behavior on malformed RBS
  (diagnostics on stderr, no writes, exit `1` across filesystem/stdin/`--check`/`--diff`/`--check --diff`), wires the shipped `defaultFormatter`
  for `.rbs` into the existing F03 `fmt` contract without new commands/flags/schemas, and enforces strict
  reparse/AST-semantic-equivalence/comment-preservation/idempotence validation before returning or writing any bytes.

- F31 does **not** implement the shared Doc IR/printer/style-spec core (F29), Ruby formatting (F30), HLSL formatting (F36), RBS
  parser/AST/annotations (F13), type checking/type environment (F15), inline RBS extraction/formatting (Ruby comments remain F30/F13/F15), LSP
  protocol behavior, or RBS/type fixes.

## 2. Locked inputs and constraints

- **F29 consumption only:** F31 uses the normative RBS style section, Doc IR/printer, option resolution, attachment/verbatim hooks, validation
  pipeline, and write hooks from F29; it adds no second Doc IR/printer/option parser, config keys, or CLI commands/flags/output schemas (M3-D19,
  M3-D21).
- **Replaces passthrough, retains refusal (F15-R7 boundary):** valid `.rbs` files are now formatted (not pass-through); invalid UTF-8,
  `FullyParsed == false`, or any error-severity F13 `rbs/*` diagnostic refuses the whole file with existing diagnostics to stderr, no
  writes/partial output, and exit `1` for filesystem/stdin/`--check`/`--diff`/`--check --diff`. Warning-only diagnostics do not refuse consistent
  with F15/M1. Refusal decisions are independent of lint rules/presets/filters, config style options (other than consuming valid formatter
  options for formatting), `# zilant:` directives, `[rbs] type-diagnostics`, inline directives, type environment, and cross-file type checking;
  do not run environment building/type checking or inline extraction for formatting or refusal. No RBS/type fixes; no token/line fallback.
- **Malformed inline annotations:** malformed inline RBS annotations in Ruby files remain the F30/F15 rule (never refuse Ruby formatting;
  comments preserved verbatim); F31 never formats Ruby files or inline annotation comments.
- **Locked RBS style (DESIGN §6.3, M3-D6):** default 2-space indentation (spaces only; F04 `indent-width` override applies); width-aware wrapping
  of declarations, method types, unions/intersections, generics, record/tuple types; consistent spacing around type punctuation per F29 spec.
  Preserve declaration/member order, comments, annotations, and literal spellings; no semantic rewrites. Comments preserve exact text and stay
  attached; directives/comments are never dropped. Formatting is layout-only.
- **Option scope:** RBS consumes `print-width`, `indent-width`, and `line-ending`; `quote-style` and the four spacing booleans are
  accepted/validated globally by F04 but have no effect on RBS output (no string quote conversion; no Ruby collection/block spacing rules).
  Existing UTF-8 BOM preserved and never added; `lf`/`crlf`/`auto` with locked `auto` semantics (consistent CRLF -> CRLF, consistent LF -> LF,
  mixed/missing -> LF normalizing whole file); UTF-8 display width per F29 spec; deterministic platform-independent output; invalid UTF-8 refuses
  with shared `syntax/invalid-utf8` provider `syntax`.
- **Comments/annotations/verbatim (DESIGN §6.3, M3-D11):** preserve every F13 comment with exact text/order/attachment; preserve annotations
  (`%a` all delimiter forms/payloads) verbatim and attached to the same declaration/member/type; preserve `# zilant:` directive comments verbatim
  without interpreting them in RBS files (M3-D11); never drop, duplicate, reorder, reflow, or strip comments/annotations/directives. Whole-file
  line-ending normalization is the only permitted change to comment/annotation line terminators.
- **Strict validation/no partial (DESIGN §6.4):** before returning/writing, reparse output with the same F13 parser (`FullyParsed == true`, no
  error diagnostics), verify normalized RBS AST/semantic equivalence ignoring locations/trivia/layout, verify
  comment/annotation/directive/literal-spelling/BOM preservation and resolved line ending, and verify byte-identical idempotence. Any validation
  failure is an internal error: original untouched, no write, sanitized stderr detail, F03 exit `2`/stop-writes behavior; never write unvalidated
  bytes.
- **Pure Go/offline/compatibility (M3-D19, M3-D20, M3-D21):** no new dependencies/cgo/WASM/vendoring/Ruby/Prism/RBS gem/runtime/network/project
  execution; SDK-free offline CI; synthetic MIT fixtures or minimal per-file verified-permissive upstream excerpts with BSD-2-Clause/MIT
  attribution, manifest/NOTICE/provenance only; never SDK or full upstream `core/`/`stdlib/`/test trees. No config/CLI/schema changes; M0–M2
  RBS/parser/config/CLI contracts and goldens remain passing.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| RBS formatter package | Pure-Go implementation over F29 Doc IR consuming F13 CST/AST/comments/annotations: width-aware Doc builders for every RBS declaration/member/type/method-type/annotation construct, indentation/spacing/wrapping, comment/annotation/directive placement, verbatim emission, no semantic rewrites |
| Formatter adapter | F29 language adapter: F13 parse/refusal predicate, Doc build, normalized RBS AST/semantic equivalence comparator (ignoring spans/trivia/layout; preserving order/spellings/annotations), comment/annotation/directive/BOM preservation checks, options, deterministic results/idempotence; shipped `defaultFormatter` `.rbs` wiring preserving M0/M1/F15 injectable hooks |
| Golden fixtures/expectations | `testdata/fixtures/f31/` synthetic MIT corpus covering every F13 grammar and annotation construct and every relevant option (print-width/indent-width/line-ending), comments/annotations/directives/BOM/CRLF/UTF-8 wide chars/large files/refusal cases; flat manifest + expectations/update mechanism; curated verified-permissive excerpts only if needed with attribution/NOTICE |
| Fuzz targets/seeds | `FuzzFormatRBS` (or equivalent) with seeds/invariants: no panic/hang/timeout, deterministic bounded behavior, refusal/no output or valid output that is clean-reparsed, AST-equivalent, preservation-valid, and idempotent |
| Benchmarks/baselines | 1,000-line RBS formatting fixtures, benchmark/baseline entries under existing 20% median ns/bytes/allocs policy, DESIGN §1.8 <150 ms evidence, provenance metadata |
| Tests/docs | Unit/integration/CLI/golden/property/race/cross-platform tests; updates to `docs/rbs.md`, `docs/cli.md`, formatter/style references, config/diagnostics pointers, and M3 traceability/docs |

## 4. Functional requirements

### F31-R1 Scope, ownership boundary, and package layering

- F31 owns: RBS Doc builders/style rules, RBS comment/annotation/literal-spelling/spacing/wrapping logic, RBS equivalence/preservation adapter,
  `.rbs` shipped `defaultFormatter` wiring, RBS formatter fixtures/goldens/fuzz/benchmarks/docs/tests, and the pure formatting data API consumed
  by M4.
- F31 does **not** own: F29 shared Doc IR/printer/options/validation/scaffolding or style-spec approval; F13 RBS
  lexer/parser/tree/AST/schema/annotation/diagnostic changes; Ruby/RBS inline formatting (F30/F13/F15); HLSL formatting/parser (F34/F36); type
  environment/checker (F15); CLI commands/flags/targets/summaries/diffs/exit implementation (F03); lint rules/fixes; LSP protocol. RBS formatter
  depends on F29 shared engine/IR and F13 tree/comment/annotation/diagnostic interfaces, not CLI UI or LSP; no globals/cross-file state.
- **Acceptance:** boundary/import tests prove no duplicated Doc/printer/option/validation logic, no CLI parser changes, no F13
  parser/schema/golden regression, and F03/F15 injectable `Formatter` hooks remain compatible alongside shipped `.rbs` formatting.

### F31-R2 F29 engine integration, `defaultFormatter`, and F03 CLI behavior

- Implement the F29 adapter for `.rbs` and wire the shipped `defaultFormatter` so `zilant fmt` formats RBS targets in
  place/`--check`/`--diff`/stdin exactly per F03 R5/R9 using F04 effective `[formatter]` options resolved by F29. No new commands/flags/aliases,
  JSON/SARIF changes, per-style CLI flags, config-file formatting, or extra summary/status output.
- Preserve F03 behavior: unchanged files not written/no mtime churn; atomic validated writes via F29 hooks preserving permissions/BOM/line
  endings; deterministic canonical target order; syntax/encoding/RBS diagnostics on stderr; stdout purity; quiet/verbose; stdin (`-` +
  `--stdin-filepath`) exact formatted stdout; `--check`/`--diff`/combined exits (`2 > 1 > 0`); continue-on-syntax-refusal vs
  stop-on-internal-IO-error semantics; signal/EPIPE/internal-error handling. F31 adds no formatter involvement in `lint` or config/SDK files.
- **Acceptance:** CLI integration/goldens for `.rbs` in-place/unchanged/check/diff/check+diff/stdin/mixed targets/mixed clean-changed-refused
  files/quiet/verbose/exit precedence/atomic failure/permission preservation/BOM/CRLF pass; shipped default formats `.rbs` while injected hooks
  work; policy tests detect no new CLI surface.

### F31-R3 Strict refusal, diagnostics, and malformed-inline boundary

- Retain F15 refusal behavior exactly for malformed RBS: invalid UTF-8 (shared `syntax/invalid-utf8` provider `syntax`), F13
  `FullyParsed == false`, limiter-exceeded parse, or any error-severity `rbs/*` diagnostic refuses the whole file: existing diagnostics to stderr
  per F03, no formatted bytes/write/partial output, exit `1` across filesystem, stdin, `--check`, `--diff`, and `--check --diff`; no token/line
  fallback. Warning-only diagnostics do not refuse.
- Refusal is independent of lint rules, config presets/filters, `# zilant:` directives (never interpreted in RBS), `[rbs] type-diagnostics`,
  additional RBS paths/config, type environment construction, cross-file duplicate/unknown-name diagnostics, and inline annotation diagnostics;
  do not run environment/type checking or Ruby inline extraction for refusal. Malformed inline annotations in Ruby remain F30/F15 behavior (never
  F31 refusal). Internal validation failure reports sanitized detail to stderr (`zilant: error:`), writes nothing, and stops further writes per
  F03 exit `2`.
- **Acceptance:** refusal matrix for every F13 parse/encoding/limit/warning case across all F03 modes; empty stdout on stdin/internal errors;
  malformed RBS in `.rbs` refuses with no writes; malformed inline annotations in Ruby are unaffected by F31; directives/type-diagnostics/config
  do not affect refusal; no writes/mtime change on refusal or internal failure.

### F31-R4 Indentation, whitespace, blank lines, line endings, BOM, and display width

- Produce 2-space default indentation (F04 `indent-width` override uniform), spaces only, final newline on non-empty output per F29 spec, no
  trailing whitespace on formatter-owned layout lines (comment/annotation/literal bytes never trimmed/padded except whole-file line-ending
  normalization), and blank-line handling per F29 RBS spec (intentional blank lines preserved; runs collapsed where spec requires; none
  leading/trailing inside declarations where spec forbids).
- Preserve an existing leading UTF-8 BOM, never add one; resolve `lf`/`crlf`/`auto` per F29 (consistent CRLF preserved, consistent LF preserved,
  mixed/absent -> LF whole-file normalization); output identical on all platforms for identical input/config; wrap using UTF-8 display width per
  F29 spec (CJK/emoji/combining/astral/tabs handled per spec).
- **Acceptance:** golden/property tests for indentation override, spaces-only, final newline, trailing whitespace, blank-line edge cases,
  LF/CRLF/auto/mixed, BOM present/absent/BOM-only/empty, whitespace-only/comment-only files, wide/emoji/combining wrapping, and cross-platform
  byte equality.

### F31-R5 Width-aware RBS layout, wrapping, and spacing

- Implement width-aware layout for every F13 RBS 4.4.1 declaration, member, type, and annotation construct per the F29 RBS style spec:
  class/module/interface/type-alias/constant/global/class-alias/module-alias declarations;
  visibility/attributes/mixins/ivars/cvars/aliases/module-self/`use` directives; generic type parameters with
  variance/bounds/defaults/`unchecked`; method types with required/optional/rest/keyword/keyword-rest/block parameters, overloads and `...`;
  unions/intersections/optionals; generic type applications and type variables; singleton/instance/class/self/proc/block/contextual types;
  literal string/symbol/integer/boolean/`nil`/`void`/`untyped`/`top`/`bot`/`bool`/`boolish` types; records/tuples; annotations (`%a` forms);
  comments attached anywhere in declarations/types.
- Wrapping uses `print-width`, resolved indentation, and the style spec's declaration/type/method-type/union/generic/record/tuple break rules;
  consistent spacing around punctuation (`|`, `&`, `?`, `[`/`]`, `{`/`}`, `(`/`)`, `:`/`::`, `->`, `,`, parameter defaults, annotations) per spec
  examples; no line exceeds width unless the spec defines an unbreakable-token/literal/comment/annotation exception. Type punctuation spacing
  never changes type meaning or annotation payloads.
- **Acceptance:** goldens cover every F13 grammar/annotation construct and width boundaries (fits exactly, width+1, nested
  generics/unions/records/tuples/procs/method types, long names, overloads, comments inside types/declarations), verified against spec examples;
  output parses cleanly and preserves type structure.

### F31-R6 Structural, syntactic, and semantic preservation (no rewrites)

- Formatting is layout-only: preserve declaration/member order, union/intersection member order and optional form, literal type spellings
  (quotes, symbol/integer/boolean spellings), type/namespace/identifier spelling, generic variance/bounds/defaults/`unchecked`, method-type
  parameter kinds/names/overload/`...` order and forms, visibility/attributes/mixins/aliases/`use` directives/`module-self`, and annotation
  payloads. Never add/remove/rewrite type syntax, names, declarations, comments, annotations, or semantic constructs; no RBS/type fixes or
  semantic rewrites.
- The F31 normalized AST/semantic comparator ignores source spans/trivia/layout/comments while checking declarations/members/types/type
  parameters/method types/annotations/order/spellings; it is registered with F29 and rejects any semantic/syntactic change beyond whitespace/line
  endings/BOM-preserving layout.
- **Acceptance:** golden/property tests cover declarations/visibility/attributes/mixins/generics variance/bounds/defaults/unchecked/method
  overloads/`...`/keyword+block params/unions/intersections/optionals/records/tuples/procs/self-binding/literal spellings/annotations/`use`;
  comparator fault injection rejects reordered declarations/members/unions, changed literals/names/parameter kinds/annotation payloads/generic
  bounds and accepts layout/trivia-only differences.

### F31-R7 Comments, annotations, and directives

- Preserve every F13 comment kind with exact text, order, and attachment to the same declaration/member/type/position; no reflow, wrapping,
  stripping, or moving; comments remain readable relative to formatted code per spec and never get detached/reordered across declarations or type
  constituents.
- Preserve all annotations (`%a` all delimiters and arbitrary payloads) verbatim with exact text/delimiters/attachment to the same
  declaration/member/type; preserve `# zilant:` directive comments verbatim without interpreting them in RBS files (M3-D11); preserve other
  directive-shaped/comment-like text as raw comments. No comment/annotation/directive dropped, duplicated, reordered, or newly interpreted;
  annotation validation/parsing remains F13/F15 behavior, not RBS formatting.
- Attachment hooks from F29 handle leading/trailing/dangling/inline comments, comment-only files, and annotation placement; comment/annotation
  line breaks follow whole-file line-ending normalization only.
- **Acceptance:** goldens for comment positions (file/leading/trailing/inline/dangling/end-of-file), comments inside unions/records/tuples/method
  params/annotations, every `%a` delimiter family/arbitrary payload, `# zilant:` directives, comment-only files, CRLF/BOM; preservation
  validation catches any drop/duplicate/reorder/text/delimiter/payload change.

### F31-R8 Option behavior and RBS option scope

- Apply `print-width` (wrapping), `indent-width` (per-language default 2 or explicit uniform override), and `line-ending` (`lf`/`crlf`/`auto`
  with locked BOM/auto behavior). `quote-style` and the four Ruby spacing booleans are accepted/validated globally by F04 but have no effect on
  RBS formatting (no string quote conversion, no Ruby array/hash/block/percent spacing rules; fixed RBS punctuation spacing is style-spec
  governed).
- Options are independent, deterministically resolved from F04 effective config by F29; explicitly written defaults equal omitted defaults;
  invalid/out-of-range values are fatal F04 config errors before formatting; no per-style CLI flags or extra formatter keys; layout width
  accounts for resolved indentation and RBS punctuation spacing.
- **Acceptance:** table/golden tests cover print-width boundaries, default/overridden indent width, all line-ending/BOM combinations, Ruby-only
  options producing byte-identical RBS output, explicit-default equivalence, and invalid-config fatal behavior via F03 exit `2` before
  formatting.

### F31-R9 Validation, reparse AST equivalence, preservation, and idempotence

- Before returning bytes, use the F29 pipeline: clean reparse of output with the same F13 parser/profile (`FullyParsed == true`, no error
  diagnostics/limits); normalized RBS AST/semantic equivalence to input ignoring spans/trivia/layout and comments; preservation of every
  comment/annotation/directive/literal spelling/BOM; resolved line-ending/BOM correctness; and byte-identical idempotence
  (`format(format(x)) == format(x)`). Any failure is an internal error with no write/output.
- Validation runs consistently for filesystem, stdin, check, and diff modes; deterministic across runs/platforms; formatter never writes
  unvalidated bytes; F03 atomic write hooks are used only after validation.
- **Acceptance:** fault-injection proves each stage blocks corruption (syntax break, changed/reordered
  declaration/type/literal/annotation/directive, dropped/moved comment, changed BOM/line ending, non-idempotence) with internal error and no
  write; property/idempotence tests over the full corpus; repeated-format determinism and race tests.

### F31-R10 Fixtures, goldens, fuzzing, benchmarks, and quality gates

- Commit `testdata/fixtures/f31/` synthetic MIT input/expected corpus covering every F13 RBS 4.4.1 grammar construct and annotation construct,
  every relevant formatter option/default (print-width/indent-width/line-ending), comments/directives/annotations/annotations `%a` delimiter
  variants, BOM/LF/CRLF/auto, UTF-8 wide/emoji/combining, malformed/limit refusal inputs, and large ~1,000-line files with manifest/expectations
  per F01/F02/F13/M3-D20. Import only minimal per-file verified-permissive upstream excerpts (BSD-2-Clause/MIT attribution,
  revision/copyright/NOTICE if any); never full upstream `core/`/`stdlib/`/test trees or SDK content.
- Add `FuzzFormatRBS` (or equivalent) with seeds/invariants: no panic/hang/timeout, bounded memory/output, deterministic result; accepted results
  reparse cleanly, are AST-equivalent/preserving and idempotent; refused input yields no output/write; malformed
  UTF-8/syntax/comments/annotations/types/declarations covered. Required CI runs bounded 5 s/target smoke on Linux amd64 plus seed regression all
  promised platforms.
- Add 1,000-line RBS benchmark fixtures and baseline entries under M3-D20 policy; demonstrate DESIGN §1.8 ~1,000-line format <150 ms with
  same-runner/Go-version provenance and promote baselines to official-runner entries where needed before gating;
  race/determinism/cancellation/cross-platform tests.
- **Acceptance:** goldens match approved F29 RBS style spec for every construct/relevant option; coverage check confirms no F13
  construct/annotation/relevant option missing; idempotence/equivalence/preservation over full corpus; fuzz smoke/seed invariants pass;
  benchmark/budget evidence recorded; fixture manifests/licenses validate; CI offline/SDK-free/no network.

### F31-R11 Formatting data API and M4 LSP readiness

- Expose the F29/F31 formatting operation as a pure data API returning formatted bytes, changed flag, parse diagnostics/refusal, or internal
  validation error without CLI/UI/LSP dependencies, so M4 full-document formatting can call it directly and map results to LSP edits/diagnostics
  without redesign (M3-D1/M3-D3).
- F31 adds no LSP protocol/transport/capability/range/on-type formatting and no server-side writes; M4 owns LSP delivery, UTF-16 edit mapping,
  client format-on-save behavior, and scheduling.
- **Acceptance:** API contract/consumer tests demonstrate headless invocation with in-memory inputs/options/context, deterministic immutable
  results, refusal diagnostics with ranges usable for future LSP mapping, and zero CLI/LSP imports in the formatter core.

### F31-R12 Documentation, compatibility, and traceability

- Update `docs/rbs.md` with RBS formatting behavior/style/options/refusal/validation/API, `docs/cli.md` with `.rbs` formatting behavior,
  `docs/formatter.md`/style-spec references as needed, and `docs/config.md`/`docs/diagnostics.md` pointers where options/refusal are documented;
  keep `AGENTS.md` state/verification commands synced (M3-D22).
- Preserve M3-D21 compatibility: no CLI/config/schema/diagnostic model changes; M0–M2 RBS parser/type/config/CLI contracts, goldens, and F03/F15
  injectable hooks remain passing; formatting changes only layout/safe whitespace. Record F31 R-ID/decision evidence in
  `docs/requirements/milestone-3-traceability.md`.
- **Acceptance:** docs match tested behavior; style-spec RBS examples/goldens synchronized; M0–M2 gates green; traceability
  evidence/review/sign-off recorded.

## 5. Non-functional requirements

- **Offline/static/security:** no Ruby/Prism/RBS gem/DragonRuby/SDK/project/engine execution, network, telemetry, or external formatter;
  untrusted source treated as data; bounded limits/cancellation; sanitized errors.
- **Determinism/portability:** identical bytes/results across Linux/macOS/Windows and concurrent reads; UTF-8/LF CLI output contract preserved;
  BOM/CRLF/auto behavior; no locale/terminal/map-order/time dependence.
- **Performance/memory:** near-linear formatting; 1,000-line RBS file within DESIGN §1.8 <150 ms budget under M3-D20 baseline policy; no
  quadratic wrapping/attachment/equivalence on normal inputs; bounded allocations on fuzzed input.
- **Maintainability/quality:** pure-Go stdlib-only over F29/F13; complete golden/property/fuzz/benchmark/race coverage; reproducible/licensed
  fixtures; no new dependencies.

## 6. Dependencies and interfaces

- **F01/F02/F13/F16:** domain/encoding/fixture/fuzz/benchmark/CI/licensing policy; F13 RBS 4.4.1
  grammar/schema/parser/AST/comments/annotations/`FullyParsed`/diagnostics/fixtures/goldens; F16 RBS formatting edge-case facts folded into F29
  spec; F13 upstream fixture attribution/NOTICE rules.
- **F03:** `fmt` modes, target/stdin resolution, diff/check/summary/quiet/verbose/stream/exit/internal-error/signal/atomic-write contracts and
  injectable `Formatter` hooks; F31 wires `.rbs` formatting without changing CLI surface.
- **F04:** `[formatter]` keys/defaults/effective config; F29 resolves options; F04 validation errors remain fatal exit `2` before formatting.
- **F05/F07:** metadata/profile association and resolved profile inputs (RBS parsing is profile-independent but CLI/config integration uses
  resolved context); F31 formatting stays independent of type diagnostics/environment.
- **F08–F12:** encoding/BOM/CRLF/range/fixture/golden/fuzz/benchmark/CI conventions consumed for shared byte/position behavior; no M1 parser
  changes.
- **F13:** RBS lexer/parser/tree/AST/comments/annotations/fragments/`FullyParsed`/diagnostics/fixtures/goldens; F31 consumes directly with no
  parallel parser.
- **F15:** R7 valid-RBS passthrough/refusal boundary replaced by formatting with refusal retained; inline annotations remain raw/comments
  (F30/F13/F15 boundary); type environment/checker not invoked for formatting/refusal.
- **F29:** normative RBS style section, Doc IR/printer, option resolution, attachment/verbatim hooks, validation pipeline, write hooks, shared
  golden/fuzz/benchmark scaffolding; F31 implements adapter/builder/comparator/CLI wiring.
- **F30/F36/F20–F26:** shared formatter infrastructure without duplication; M4 LSP consumes formatting data API; F36 owns HLSL.
- **F31 does not preempt:** shared F29 core/spec, Ruby/HLSL formatters, RBS parser/type checker, or CLI contract changes.

## 7. Acceptance criteria

- Real RBS formatter replaces valid-`.rbs` passthrough while retaining strict F15 refusal behavior on malformed RBS/invalid UTF-8 (diagnostics
  stderr, no writes/partial output, exit `1` across filesystem/stdin/check/diff/check+diff) and internal-error no-write behavior; no token/line
  fallback.
- All locked DESIGN §6 RBS semantics implemented and golden-tested: 2-space default/indent override, final newline, no trailing whitespace on
  layout, width-aware declarations/method types/unions/intersections/generics/records/tuples, consistent punctuation spacing, declaration/member
  order, comments/annotations/literal spellings preserved, no semantic rewrites, BOM/line-ending matrix, UTF-8 display width, determinism.
- Comments/annotations (`%a` all forms)/`# zilant:` directives preserved verbatim with attachment; malformed inline annotations in Ruby remain
  F30/F15 behavior; refusal independent of type/lint/config/directives.
- Reparse + normalized RBS AST/semantic equivalence + preservation + idempotence pipeline validates every result; internal failures leave files
  untouched.
- Shipped `defaultFormatter` `.rbs` wiring preserves F03 CLI formats/check/diff/stdin/errors/exit codes and F03/F15 injectable hooks; no new
  commands/flags/schema; formatting data API ready for M4 without LSP protocol work.
- Golden coverage of every F13 grammar/annotation construct and relevant option,
  idempotence/refusal/comment/directive/BOM/CRLF/UTF-8/wide/large-file tests, 1,000-line <150 ms benchmark evidence, `FuzzFormatRBS` smoke/seed
  invariants, synthetic-MIT/verified-permissive manifests+attribution, offline CI; docs/traceability updated; user sign-off recorded.

## 8. Out of scope

- F29 shared Doc IR/printer/style-spec core/validation/scaffolding; F30 Ruby formatter; F36 HLSL formatter/parser; F13 RBS
  parser/AST/annotation/comment changes; F15 type environment/checker changes.
- New CLI commands/flags/modes/output schemas/per-style CLI flags; new config keys/options or config-file formatting; lint rules/fixes/RBS or
  type fixes; semantic rewrites; formatting Ruby inline RBS comments; token/line fallback or partial formatting; LSP protocol/range/on-type
  formatting (M4); persistent caches; external formatter/Ruby/Prism/RBS gem/runtime/SDK/network execution.

## 9. Resolved planning decisions applied

| Decision | Application in F31 |
|---|---|
| M3-D1 | Pure headless formatting data API/results are reusable by M4 LSP full-document formatting; F31 adds no protocol work. |
| M3-D3 | F31 follows F29 -> F30 in the formatter sequence and consumes F13 parser contracts; no new requirement surface beyond assigned scope. |
| M3-D6 | Implements the approved F29 RBS style spec/goldens, locked options/line-ending/auto/BOM rules, strict refusal/no token-line fallback; spec/golden sync on deliberate style changes. |
| M3-D7 | HLSL sequencing/finalization is separate (F34->F35->F36); F31 does not format HLSL and is not blocked by HLSL style finalization. |
| M3-D11 | `# zilant:` directives are not interpreted in RBS files and are preserved verbatim as comments. |
| M3-D19 | Pure-Go implementation over stdlib-only F29/F13; no new dependencies/cgo/WASM/vendoring/external runtime. |
| M3-D20 | Synthetic MIT corpus/manifests (+ minimal verified-permissive excerpts with attribution), deterministic goldens, AST-equivalence/preservation/idempotence checks, `FuzzFormatRBS`, 1,000-line <150 ms benchmarks/baselines, offline CI. |
| M3-D21 | No CLI/config/schema changes; M0–M2 RBS/parser/type/config/CLI compatibility and goldens preserved; style changes deliberate spec amendments. |
| M3-D22 | `docs/rbs.md`/`docs/cli.md`/formatter docs/goldens synced with landed RBS formatting behavior; M3 traceability/sign-off evidence recorded. |

## 10. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F31 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F31 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; this requirement's implementation has not started; implementation sign-off and acceptance evidence will be recorded in `docs/requirements/milestone-3-traceability.md` when implementation lands.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 formatter edge-case facts captured 2027-01-01; RBS style/validation open items M3-GAP-030/031/035/038/039 feed the F29 RBS style section before implementation; F31 scope unchanged.
