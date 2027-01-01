# F30 — Ruby Formatter

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis and formatting layer
- **Type:** Language formatter implementation, shipped `defaultFormatter` integration, conformance/quality gates
- **Design references:** `docs/DESIGN.md` §§1.8, 3.3, 3.7, 5.2, 5.7, 6.1–6.6, 7.3–7.7
- **Inputs:** M3 decisions M3-D1–M3-D22; F29 `docs/formatter-style-spec.md` Ruby section, Doc IR/printer, shared engine, option resolution,
  attachment/verbatim hooks, validation pipeline, write hooks, test scaffolding; F03 `fmt` CLI/diff/check/stdin/error/exit contracts (R5, R9) and
  shipped `Formatter` hooks; F04 `[formatter]` schema/defaults/effective config; F08–F12 M1 DragonRuby/mRuby parser, lossless CST/AST,
  comments/trivia, literals/heredocs/percent/regex, UTF-8/BOM/CRLF encoding, `FullyParsed`/refusal/diagnostics, fixtures/goldens/fuzz/benchmarks;
  F13/F15 inline RBS boundary (malformed inline annotations do not refuse Ruby formatting; comments remain raw/preserved; no inline
  extraction/type checking for formatter refusal); M3-D11 directive preservation; F16 edge-case facts; F02 fixture/fuzz/benchmark/CI/licensing
  policy
- **Consumers:** F03 `fmt` CLI and shipped `defaultFormatter` for `.rb`; F29 style/golden/traceability coverage; F27/F28 format-after-fix
  workflow; F20–F26 future M4 LSP full-document formatting delivery; CI and docs

## 1. Purpose

- Replace the M1/M2 Ruby formatter passthrough with a real, deterministic, width-aware Ruby formatter for valid `.rb` files under the
  DragonRuby/mRuby profile, consuming the F29 Doc IR/style specification and the M1 lossless syntax/comment/literal/encoding layer. F30 enforces
  all locked DESIGN §6 Ruby style and safety semantics, wires the shipped `defaultFormatter` for `.rb` into the existing F03 `fmt` contract
  without new commands/flags/schemas, and keeps strict whole-file refusal on syntax/encoding errors with no token/line fallback and no partial
  writes.

- F30 does **not** implement the shared Doc IR/printer/style-spec core (F29), RBS formatting (F31), HLSL formatting (F36), lint rules/fixes, type
  checking, inline RBS extraction/formatting, or LSP protocol features.

## 2. Locked inputs and constraints

- **F29 consumption only:** F30 uses the normative style spec, Doc IR/printer, option resolution, attachment/verbatim hooks, validation pipeline,
  and write hooks from F29; it adds no second Doc IR/printer/option parser, config keys, or CLI commands/flags/output schemas (M3-D19, M3-D21).
- **Locked Ruby style (DESIGN §6.3, M3-D6):** default 2-space indentation (spaces only; F04 `indent-width` override applies); final newline; no
  trailing whitespace on formatter-owned layout lines; width-aware wrapping of calls, arrays, hashes, arguments, chains, and expressions;
  multiline arrays/hashes/argument lists get trailing commas where Ruby permits and semantics are unchanged; single-line collections stay compact
  subject to spacing options; blank-line runs collapse to at most one while intentional single blank lines are preserved and no leading/trailing
  blank lines appear inside blocks.
- **Quote conversion:** `quote-style` defaults to `single`; strings prefer the configured quote style unless interpolation/escaping requires
  otherwise; the chosen form minimizes escaping and never changes the runtime string value; interpolated strings stay double-quoted.
  Literal/heredoc/percent/regex bodies and other constructs are preserved per spec; no rewrite for churn.
- **Construct preservation:** preserve block delimiters (`{}` vs `do ... end`), call parentheses (presence/absence), heredoc
  content/delimiters/indentation semantics, literal content, regex bodies, declaration/expression structure, and precedence/DSL intent. No
  semantic rewrites beyond safe quote normalization; no add/remove parentheses or delimiters for churn.
- **Comments/verbatim (DESIGN §6.3, M3-D11, F15):** preserve comments with exact text and attachment; preserve verbatim shebangs,
  encoding/frozen-string magic comments, `# @rbs` inline annotations, `# zilant:` directives, `=begin`/`=end` blocks, and content after
  `__END__`. Malformed inline RBS annotations never refuse Ruby formatting or get rewritten; the formatter never runs inline extraction/type
  checking and never interprets directives.
- **Encoding/width/line endings:** existing UTF-8 BOM preserved and never added; `lf`/`crlf`/`auto` with locked `auto` semantics (consistent CRLF
  -> CRLF, consistent LF -> LF, mixed/missing -> LF normalizing whole file); UTF-8 display width per F29 spec; deterministic platform-independent
  output with no terminal/locale dependence; invalid UTF-8 refuses (shared `syntax/invalid-utf8`).
- **Strict refusal/no fallback (DESIGN §6.4):** any parse error, `FullyParsed == false`, or error-severity syntax/encoding diagnostic refuses the
  whole file with parse diagnostics and no edit/write/partial output; no token/line fallback. Warning-only diagnostics (e.g., non-UTF-8
  magic-encoding declaration warning) do not refuse consistent with M1/F10. Validation failure is an internal error with no write.
- **Spacing options (DESIGN §6.3):** four independent booleans with locked F04 defaults: `space-inside-array-literal-brackets=false`,
  `space-inside-array-percent-literals=false`, `space-inside-hash-literal-braces=true`, `space-inside-block-braces=true`. Empty delimiters always
  stay tight; spaces apply to single-line forms only (multiline uses newline/indent without padding adjacent to newlines); options apply
  recursively to nested arrays/hashes and array/hash patterns; block parameters are governed by `space-inside-block-braces`; percent-array
  redundant whitespace is normalized only where semantics are unchanged and escaped spaces are preserved; layout width accounts for enabled
  spacing; no compact/block-param options exist.
- **Offline/pure Go/fixtures (M3-D19, M3-D20):** no new dependencies/cgo/WASM/vendoring/Ruby/Prism/runtime/network/project execution; SDK-free
  offline CI; synthetic MIT fixtures or minimal per-file verified-permissive excerpts with manifests/NOTICE/provenance only; never SDK/Prism
  sample content.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Ruby formatter package | Pure-Go implementation over F29 Doc IR consuming M1 CST/AST/comments/literals/profile: width-aware Doc builders for all M1 grammar constructs, whitespace/blank-line layout, quote conversion/escaping, trailing commas, spacing options, comment/trivia placement, verbatim emission |
| Formatter adapter | F29 language adapter: parse/refusal predicate, Doc build, Ruby AST/semantic equivalence comparator (ignoring locations/trivia/layout; quote-normalization aware), preservation checks, options, deterministic results/idempotence; shipped `defaultFormatter` `.rb` wiring preserving M0/M1 injectable hooks |
| Golden fixtures/expectations | `testdata/fixtures/f30/` original MIT synthetic corpus covering every Ruby grammar construct and every `[formatter]` option, comments/directives/magic/inline RBS/heredocs/embdoc/`__END__`/BOM/CRLF/UTF-8 wide chars/large files; flat manifest + expectations/update mechanism; curated verified-permissive excerpts only if needed with NOTICE |
| Fuzz targets/seeds | `FuzzFormatRuby` (or equivalent) with seeds/invariants: no panic/hang/timeout, deterministic bounded behavior, refusal/no output or valid output that is clean-reparsed, semantically equivalent, preservation-valid, and idempotent |
| Benchmarks/baselines | 1,000-line Ruby formatting fixtures, benchmark/baseline entries under existing 20% median ns/bytes/allocs policy, DESIGN §1.8 <150 ms evidence, provenance metadata |
| Tests/docs | Unit/integration/CLI/golden/property/race/cross-platform tests; updates to `docs/cli.md`, `docs/parser.md`, formatter/style references, diagnostics/config pointers, and M3 traceability/docs |

## 4. Functional requirements

### F30-R1 Scope, ownership boundary, and package layering

- F30 owns: Ruby Doc builders/style rules, Ruby comment/literal/quote/spacing logic, Ruby equivalence/preservation adapter, `.rb` shipped
  `defaultFormatter` wiring, Ruby fixtures/goldens/fuzz/benchmarks/docs/tests.
- F30 does **not** own: F29 shared Doc IR/printer/options/validation/scaffolding or style-spec approval; M1
  lexer/parser/tree/comment/encoding/diagnostic changes; RBS/HLSL formatting; inline RBS extraction/formatting or type checking; CLI
  commands/flags/targets/summaries/diffs/exit implementation (F03); lint rules/fixes; LSP. Ruby formatter depends on F29 shared engine/IR and M1
  tree/comment/diagnostic interfaces, not CLI UI or LSP; no globals/cross-file state.
- **Acceptance:** boundary/import tests prove no duplicated Doc/printer/option/validation logic, no CLI parser changes, no parser/schema/golden
  regression, and F03 injectable `Formatter` hooks remain compatible alongside shipped `.rb` formatting.

### F30-R2 F29 engine integration, `defaultFormatter`, and F03 CLI behavior

- Implement the F29 adapter for `.rb` and wire the shipped `defaultFormatter` so `zilant fmt` formats Ruby targets in
  place/`--check`/`--diff`/stdin exactly per F03 R5/R9 using F04 effective `[formatter]` options resolved by F29. No new commands/flags/aliases,
  JSON/SARIF changes, per-style CLI flags, config-file formatting, or extra summary/status output.
- Preserve F03 behavior: unchanged files not written/no mtime churn; atomic validated writes via F29 hooks preserving permissions/BOM/line
  endings; deterministic canonical target order; syntax/encoding diagnostics on stderr; stdout purity; quiet/verbose; stdin (`-` +
  `--stdin-filepath`) exact formatted stdout; `--check`/`--diff`/combined exits (`2 > 1 > 0`); continue-on-syntax-refusal vs
  stop-on-internal-IO-error semantics; signal/EPIPE/internal-error handling. F30 adds no formatter involvement in `lint` or config/SDK files.
- **Acceptance:** CLI integration/goldens for `.rb` in-place/unchanged/check/diff/check+diff/stdin/mixed targets/mixed clean-changed-refused
  files/quiet/verbose/exit precedence/atomic failure/permission preservation/BOM/CRLF pass; shipped default formats `.rb` while injected M0/M1
  test hooks work; policy tests detect no new CLI surface.

### F30-R3 Strict refusal, diagnostics, and malformed-inline boundary

- Refuse the whole `.rb` file on invalid UTF-8, parse error, `FullyParsed == false`, limiter-exceeded parse, or any error-severity
  syntax/encoding diagnostic: emit existing parser/encoding diagnostics to stderr per F03, produce no formatted bytes/write/partial output, and
  exit `1` across filesystem, stdin, `--check`, `--diff`, and `--check --diff`; no token/line fallback. Warning-only diagnostics do not refuse.
- Refusal decisions are independent of lint rules, config presets/filters, `# zilant:` directives, `[rbs] type-diagnostics`, and inline RBS
  validity; do not run inline extraction, environment build, or type checking for refusal. Malformed `# @rbs` annotations do not refuse Ruby
  formatting and are preserved verbatim as comments (F15/M2-D19 boundary). Internal validation failure reports sanitized detail to stderr
  (`zilant: error:`), writes nothing, and stops further writes per F03 exit `2`.
- **Acceptance:** refusal matrix for every parse/encoding/limit/warning case across all F03 modes; empty stdout on stdin/internal errors;
  malformed inline annotations still format with annotations unchanged; directives/type-diagnostics/lint config do not affect refusal; no
  writes/mtime change on refusal or internal failure.

### F30-R4 Indentation, whitespace, blank lines, line endings, BOM, and display width

- Produce 2-space default indentation (F04 `indent-width` override uniform), spaces only, final newline on non-empty output per F29 spec, no
  trailing whitespace on formatter-owned layout lines (literal/comment/heredoc bytes never trimmed/padded except whole-file line-ending
  normalization), and blank-line runs collapsed to at most one with intentional single blank lines preserved and none leading/trailing inside
  blocks.
- Preserve an existing leading UTF-8 BOM, never add one; resolve `lf`/`crlf`/`auto` per F29 (consistent CRLF preserved, consistent LF preserved,
  mixed/absent -> LF whole-file normalization); output identical on all platforms for identical input/config; wrap using UTF-8 display width per
  F29 spec (CJK/emoji/combining/astral/tabs handled per spec).
- **Acceptance:** golden/property tests for indentation override, spaces-only, final newline, trailing whitespace, blank-line collapse/edge cases
  (start/end of block, file boundaries, comment-adjacent), LF/CRLF/auto/mixed, BOM present/absent/BOM-only/empty, whitespace-only/comment-only
  files, wide/emoji/combining wrapping, cross-platform byte equality.

### F30-R5 Width-aware Ruby layout, wrapping, and trailing commas

- Implement width-aware layout for all M1 Ruby grammar constructs per the F29 Ruby style spec: calls (parenthesized/command/no-paren forms
  preserving call parentheses), argument lists/keyword arguments/blocks, arrays/hashes/patterns, method/class/module/singleton definitions,
  blocks/lambdas, chains, assignments/operators, conditionals/loops/modifiers, ternary/range/defined?/alias/rescue/ensure/case, string/literal
  aggregates, and expression nesting.
- Multiline arrays, hashes, and argument lists receive trailing commas where Ruby permits and semantics are unchanged; single-line collections
  stay compact subject to spacing options; wrapping uses `print-width`, resolved indentation, and spacing-option widths; broken groups follow
  spec chain/call/expression indentation/nesting rules; no line exceeds width unless the style spec defines an unbreakable-token/comment/literal
  exception.
- **Acceptance:** goldens cover every grammar construct and width boundary (fits exactly, width+1, deeply nested, long chains/calls/arguments,
  keyword/block args, multiline vs compact collections, trailing-comma legality), verified against spec examples; output never changes Ruby AST
  semantics.

### F30-R6 Quote conversion, escaping, and literal/heredoc/regex preservation

- Apply configured `quote-style` only where safe/permitted by the style spec: choose the configured quote unless interpolation/escaping requires
  otherwise, minimize escapes, never change the runtime string value, keep interpolated strings double-quoted, preserve escape semantics/decoding
  exactly, and leave non-convertible constructs (heredocs, percent literals, regex bodies, symbols/characters/numerics per spec) with content and
  delimiter spelling preserved rather than rewritten for churn. Literal content (escape spelling where preserved, tabs/spaces/unicode/newlines
  inside literals) is never semantically altered.
- Heredocs preserve delimiter kind/spelling, body content, indentation/squiggly semantics, interpolation, and trailing newline behavior; percent
  literals preserve delimiters/content except the locked percent-array interior spacing normalization where semantics are unchanged; regex
  bodies/flags are preserved verbatim.
- **Acceptance:** goldens for single/double defaults and both quote styles, escapes/quotes/backslashes, interpolation (including nested),
  unicode/control escapes, adjacent/continued strings, heredocs (plain/quoted/indented/squiggly/multiple),
  `%q`/`%Q`/`%w`/`%W`/`%i`/`%I`/`%r`/`%s`/`%x`, symbols/dynamic symbols, characters, numerics, backticks/regex; runtime decoded-value property
  checks prove quote conversion never changes string values.

### F30-R7 Structural and semantic preservation

- Never change block delimiters (`{}` vs `do ... end`), call-parenthesis presence/absence, operator/expression precedence or associativity,
  declaration/statement order, rescue/ensure association, modifier-vs-block forms, or DSL-relevant structure for layout churn. Preserve
  constructs whose rewriting could change meaning; formatting is layout-only plus safe quote normalization.
- Equivalent AST/semantic comparison ignores source locations, trivia, layout, and safe quote spelling changes while checking decoded literal
  values, structure, identifiers/operators, and control flow; the comparator is owned by F30 and registered with F29.
- **Acceptance:** golden/property tests with tricky precedence/DSL/parentheses/block forms prove structural identity; comparator fault injection
  rejects operator/precedence/statement/parenthesis/block-delimiter/literal-value changes and accepts only safe quote normalization/layout/trivia
  differences.

### F30-R8 Comments, directives, magic comments, embdoc, and `__END__`

- Preserve every M1 comment kind with exact text, order, and attachment to the same declaration/expression/blank-line context; no reflow,
  wrapping, stripping, or moving; comments remain readable relative to formatted code per spec.
- Preserve verbatim: first-line shebangs, encoding/frozen-string magic comments (first-two-line rules), all `# @rbs` inline RBS annotations
  (valid or malformed), `# zilant:` suppression/directive comments (uninterpreted by formatter; M3-D11), `=begin`/`=end` embedded documentation
  blocks, and `__END__` plus all trailing DATA bytes. No comment/directive dropped, duplicated, reordered across declarations, or newly
  interpreted; inline RBS validation remains F13/F15 lint behavior, never Ruby formatting.
- Attachment hooks from F29 handle leading/trailing/dangling and comment-only files; comment line breaks follow whole-file line-ending
  normalization only.
- **Acceptance:** goldens for comment positions (file/leading/trailing/block/inline/end-of-file/dangling), multiple comments/blank-line grouping,
  shebang+magic combinations, valid/malformed inline RBS, all F04 `# zilant:` directive forms, embdoc, `__END__` payload with/without final
  newline, CRLF/BOM, comment-only files; preservation validation catches any drop/duplicate/reorder/text change.

### F30-R9 Spacing option behavior

- Implement each independent boolean exactly per DESIGN §6.3/F29 spec:
  - array literal brackets: `[1, 2]` <-> `[ 1, 2 ]` (default tight), recursively for nested arrays and array patterns;
  - percent array literals: `%w[foo bar]` <-> `%w[ foo bar ]`, `%i(foo bar)` <-> `%i( foo bar )` including `%W`/`%I` and delimiter variants,
    normalizing redundant separator whitespace only where semantics are unchanged and preserving escaped spaces/escapes exactly;
  - hash literal braces: `{a: 1}` <-> `{ a: 1 }` (default spaced), recursively for nested hashes and hash patterns;
  - block braces: `{puts x}` <-> `{ puts x }` and `{|x| x * 2}` <-> `{ |x| x * 2 }` (default spaced), with block parameters governed by this
    option (no separate parameter option).
- Empty delimiters stay tight (`[]`, `{}`, `%w()`) for all values; spacing applies only to single-line forms and multiline forms have no padding
  spaces adjacent to newlines; options are independent (all four may flip), layout width accounts for spaces, and no option alters literal/escape
  semantics.
- **Acceptance:** golden matrix of all 16 boolean combinations on representative single-line/multiline/nested
  arrays/hashes/patterns/blocks/block-params/percent arrays/delimiters/escaped spaces/empty delimiters/width boundaries; defaults match locked
  values; toggles change only whitespace per spec.

### F30-R10 Validation, reparse equivalence, preservation, and idempotence

- Before returning bytes, use the F29 pipeline: clean reparse of output with the same M1 parser/profile (no error
  diagnostics/`FullyParsed == true`); Ruby AST/semantic equivalence ignoring locations/trivia/layout with safe quote normalization verified;
  preservation of comments/directives/magic/annotations/heredoc/literals/`__END__`/BOM; resolved line-ending/BOM correctness; and byte-identical
  idempotence (`format(format(x)) == format(x)`). Any failure is an internal error with no write/output.
- Validation runs consistently for filesystem, stdin, check, and diff modes; deterministic across runs/platforms; formatter never writes
  unvalidated bytes; F03 atomic write hooks used only after validation.
- **Acceptance:** fault-injection proves every stage blocks corruption (syntax break, semantic change, dropped/moved comment or directive,
  changed heredoc/literal/BOM/line ending, non-idempotence) with internal error and no write; property/idempotence tests over the full corpus;
  repeated-format determinism and race tests.

### F30-R11 Fixtures, goldens, fuzzing, benchmarks, and quality gates

- Commit `testdata/fixtures/f30/` synthetic MIT input/expected corpus covering every M1 Ruby grammar construct, every formatter
  option/default/flip, quote conversion/escaping, heredocs/percent/regex/literals, comments/directives/magic/inline RBS/embdoc/`__END__`, blank
  lines, BOM/LF/CRLF/auto, UTF-8 wide/emoji/combining, malformed refusal inputs, and large ~1,000-line files with manifest/expectations per
  F01/F02/M3-D20. Import only minimal per-file verified-permissive excerpts with attribution/NOTICE if needed; never SDK/Prism samples.
- Add `FuzzFormatRuby` (or equivalent) with seeds/invariants: no panic/hang/timeout, bounded memory/output, deterministic result; accepted
  results reparse cleanly, are semantically equivalent/preserving and idempotent; refused input yields no output/write; malformed
  UTF-8/syntax/comments/heredocs covered. Required CI runs bounded 5 s/target smoke on Linux amd64 plus seed regression all promised platforms.
- Add 1,000-line Ruby benchmark fixtures and baseline entries under M3-D20 policy; demonstrate DESIGN §1.8 ~1,000-line format <150 ms with
  same-runner/Go-version provenance and promote baselines to official-runner entries where needed before gating;
  race/determinism/cancellation/cross-platform tests.
- **Acceptance:** goldens match approved F29 Ruby spec for every construct/option; coverage check confirms no construct/option missing;
  idempotence/equivalence/preservation over full corpus; fuzz smoke/seed invariants pass; benchmark/budget evidence recorded; fixture
  manifests/licenses validate; CI offline/SDK-free/no network.

### F30-R12 Documentation, compatibility, and traceability

- Update `docs/cli.md` with Ruby formatting behavior, `docs/formatter.md`/style-spec references as needed, `docs/parser.md` linkage for M1
  constructs, and `docs/diagnostics.md`/`docs/config.md` pointers where refusal/options are documented; keep `AGENTS.md` state/verification
  commands synced (M3-D22).
- Preserve M3-D21 compatibility: no CLI/config/schema/diagnostic model changes; M0–M2 Ruby parser/encoding/diagnostic/refusal contracts, goldens,
  injected hooks remain passing; formatting changes only layout/safe quotes. Record F30 R-ID/decision evidence in
  `docs/requirements/milestone-3-traceability.md`.
- **Acceptance:** docs match tested behavior; style-spec examples/goldens synchronized; M0–M2 gates green; traceability evidence/review/sign-off
  recorded.

## 5. Non-functional requirements

- **Offline/static/security:** no Ruby/Prism/DragonRuby/SDK/project/engine execution, network, telemetry, or external formatter; untrusted source
  treated as data; bounded limits/cancellation; sanitized errors.
- **Determinism/portability:** identical bytes/results across Linux/macOS/Windows and concurrent reads; UTF-8/LF CLI output contract preserved;
  BOM/CRLF/auto behavior; no locale/terminal/map-order/time dependence.
- **Performance/memory:** near-linear formatting; 1,000-line Ruby file within DESIGN §1.8 <150 ms budget under M3-D20 baseline policy; no
  quadratic wrapping/attachment/equivalence on normal inputs; bounded allocations on fuzzed input.
- **Maintainability/quality:** pure-Go stdlib-only over F29/M1; complete golden/property/fuzz/benchmark/race coverage; reproducible/licensed
  fixtures; no new dependencies.

## 6. Dependencies and interfaces

- **F01/F02/F08/F16:** domain/encoding/fixture/fuzz/benchmark/CI/licensing policy; F08–F12 profile/grammar facts; F16 Ruby edge-case facts folded
  into F29 spec.
- **F03:** `fmt` modes, target/stdin resolution, diff/check/summary/quiet/verbose/stream/exit/internal-error/signal/atomic-write contracts and
  injectable `Formatter` hooks; F30 wires `.rb` formatting without changing CLI surface.
- **F04:** `[formatter]` keys/defaults/effective config; F29 resolves options; F04 validation errors remain fatal exit `2` before formatting.
- **F05/F07:** profile/language association and resolved profile for parser selection; F30 uses the same per-target profile/parser as lint/fmt
  refusal.
- **F08–F12:** lossless
  CST/AST/comments/trivia/literals/heredoc/regex/percent/encoding/positions/`FullyParsed`/diagnostics/fixtures/goldens/fuzz/benchmarks consumed
  without changing M1 schema/parse/comment semantics.
- **F13/F15:** inline RBS boundary (malformed annotations never refuse/preserve verbatim; no extraction/type checking for refusal; RBS/type
  diagnostics independent); F31 owns RBS formatting.
- **F29:** normative Ruby style section, Doc IR/printer, option resolution, attachment/verbatim hooks, validation pipeline, write hooks, shared
  golden/fuzz/benchmark scaffolding; F30 implements adapter/builder/comparator/CLI wiring.
- **F27/F28/F20–F26/F36:** format-after-fix workflow consumes formatter without duplicated layout rules; M4 LSP consumes formatter data
  API/results; F36 owns HLSL formatting.
- **F30 does not preempt:** shared F29 core/spec, RBS/HLSL formatters, parser/type/lint implementations, or CLI contract changes.

## 7. Acceptance criteria

- Real Ruby formatter replaces passthrough for valid `.rb` files while preserving strict whole-file refusal/no writes/diagnostics/exit `1` on
  syntax/encoding errors and internal-error no-write behavior; no token/line fallback.
- All locked DESIGN §6 Ruby style semantics implemented and golden-tested: indentation, final newline, trailing whitespace, blank-line collapse,
  width wrapping (UTF-8 display width), multiline trailing commas where permitted, compact single-line collections, quote conversion preserving
  runtime values/interpolation, construct/literal/heredoc/regex/block-delimiter/call-paren preservation, comment/attachment and magic/inline
  RBS/`# zilant:`/embdoc/`__END__` verbatim preservation, BOM/line-ending matrix, determinism.
- All four spacing options (defaults/flips/nested/patterns/empty-tight/single-line/block-params/percent escapes) behave per spec with width
  accounted.
- Reparse + Ruby AST/semantic equivalence + preservation + idempotence pipeline validates every result; internal failures leave files untouched.
- Shipped `defaultFormatter` `.rb` wiring preserves F03 CLI formats/check/diff/stdin/errors/exit codes and M0–M2 injectable hooks; malformed
  inline RBS annotations do not refuse and stay verbatim.
- Golden coverage of every grammar construct/option, idempotence/semantic/comment/directive/BOM/CRLF/UTF-8/wide/large-file tests, 1,000-line <150
  ms benchmark evidence, `FuzzFormatRuby` smoke/seed invariants, synthetic-MIT manifest/licensing, offline CI; docs/traceability updated; user
  sign-off recorded.

## 8. Out of scope

- F29 shared Doc IR/printer/style-spec core/validation/scaffolding; F31 RBS formatter; F36 HLSL formatter/parser; M1
  parser/lexer/tree/comment/encoding/diagnostics changes.
- New CLI commands/flags/modes/output schemas/per-style CLI flags; new config keys/options or config-file formatting; lint rules/fixes/layout
  rules; inline RBS extraction/formatting/type checking; semantic rewrites or precedence/DSL changes; token/line fallback or partial formatting;
  LSP protocol/range/on-type formatting (M4); persistent caches; external formatter/Ruby/Prism/runtime/SDK/network execution.

## 9. Resolved planning decisions applied

| Decision | Application in F30 |
|---|---|
| M3-D1 | Pure formatter data API/results are reusable by M4 LSP full-document formatting; no protocol work in F30. |
| M3-D6 | Implements the approved F29 Ruby style spec/goldens, locked options/line-ending/auto/BOM rules, strict refusal/no token-line fallback; spec/golden sync on deliberate style changes. |
| M3-D7 | HLSL sequencing is separate (F34->F35->F36); F30 does not format HLSL and is not blocked by HLSL style finalization. |
| M3-D11 | Ruby `# zilant:` directives are preserved verbatim as comments, uninterpreted by the formatter. |
| M3-D19 | Pure-Go implementation over stdlib-only F29/M1; no new dependencies/cgo/WASM/vendoring/external runtime. |
| M3-D20 | Synthetic MIT corpus/manifests, deterministic goldens, equivalence/preservation/idempotence checks, `FuzzFormatRuby`, 1,000-line <150 ms benchmarks/baselines, offline CI. |
| M3-D21 | No CLI/config/schema changes; M0–M2 parser/encoding/refusal/injectable-hook compatibility and goldens preserved; style changes deliberate spec amendments. |
| M3-D22 | Docs/goldens synced with landed Ruby formatting behavior; M3 traceability/sign-off evidence recorded. |

## 10. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F30 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F30 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; this requirement's implementation has not started; implementation sign-off and acceptance evidence will be recorded in `docs/requirements/milestone-3-traceability.md` when implementation lands.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 formatter edge-case facts captured 2027-01-01; Ruby style/validation open items M3-GAP-030..034/038/039 feed the F29 Ruby style section before implementation; F30 scope unchanged.
