# F29 — Formatter Core, Style Specification, and Doc IR

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis and formatting layer
- **Type:** Engineering foundation plus normative specification (style spec, shared pure-Go Doc IR/printer, option resolution, attachment hooks,
  validation pipeline, atomic-write hooks, quality-gate scaffolding)
- **Design references:** `docs/DESIGN.md` §§1.8, 3.7, 5.2, 5.7, 6.1–6.6, 7.3–7.7
- **Inputs:** M3 decisions M3-D1–M3-D22; F03 `fmt` CLI/diff/check/stdin/exit contracts (R5, R9); F04 schema v1 `[formatter]`
  keys/defaults/effective snapshots (R3, R8); F08–F12 M1 lossless CST/AST, comments/trivia attachment, literal/heredoc/regex/percent
  preservation, UTF-8/BOM/CRLF positions, `FullyParsed`/refusal, quality gates; F13 RBS parser/tree/AST/comments/annotations/`FullyParsed`; F15
  formatter passthrough/refusal boundary (R7); F16 formatter edge-case facts (M3-D2); F34 HLSL facts for HLSL style finalization (M3-D7); F02
  dependency/fixture/fuzz/benchmark/CI policy
- **Consumers:** F30 Ruby formatter, F31 RBS formatter, F36 HLSL formatter/integration; F03/F10/F15 shipped `defaultFormatter` adapters; F27/F28
  where shared atomic-write/validation hooks apply; F20–F26 future M4 LSP formatting delivery (M3-D1); CI/docs/traceability

## 1. Purpose

- Define the formatter foundation shared by the three v1 language formatters: the normative `docs/formatter-style-spec.md` approved before
  implementation; the in-repo Prettier-style pure-Go Doc IR and width-aware printer; F04 `[formatter]` option resolution; comment/trivia
  attachment and verbatim-preservation hooks over lossless syntax trees; the strict refusal, reparse, semantic/AST-equivalence, preservation, and
  idempotence validation pipeline; shared BOM/UTF-8 display-width/line-ending helpers; reusable atomic-write/permission hooks for CLI adapters;
  and shared golden/fuzz/benchmark scaffolding.

- F29 does **not** implement language-specific Doc builders, AST printing/rewrite rules, or CLI wiring for Ruby, RBS, or HLSL (F30, F31, F36); it
  adds no CLI commands/flags, config keys, parser features, diagnostics providers, lint rules, or LSP protocol behavior.

## 2. Locked inputs and constraints

- **Specification first (M3-D6):** `docs/formatter-style-spec.md` is authored and approved before formatter implementation. It covers Ruby, RBS,
  and HLSL layout/indentation/spacing/trailing commas/chains/calls/expressions, quote conversion/escaping, comments/magic comments/inline
  RBS/`# zilant:` directives/heredocs/`__END__`, RBS declarations/types, HLSL brace placement/preprocessor verbatim, and exact input/output
  examples for every construct and every F04 `[formatter]` option. Tests/goldens follow the spec; deliberate style changes update spec and
  goldens together. The HLSL section is finalized against F34 facts before F36 implementation (does not block F29/F30/F31; M3-D7).
- **Locked options/defaults (F04/DESIGN §6.3):** `print-width` default `100`; `indent-width` omitted = per-language default (2 spaces Ruby/RBS, 4
  spaces HLSL), explicit value applies uniformly to all languages; `line-ending` `lf` (default)|`crlf`|`auto`; `quote-style` `single`
  (default)|`double` (Ruby-only effect, validated globally); `space-inside-array-literal-brackets` default `false`,
  `space-inside-array-percent-literals` default `false`, `space-inside-hash-literal-braces` default `true`, `space-inside-block-braces` default
  `true`. The four spacing booleans are independent; empty delimiters stay tight (`[]`, `{}`, `%w()`, `{}`); spacing applies to single-line forms
  only; no `compact` or block-parameter-specific option exists; layout width accounts for enabled spacing.
- **Line endings/BOM (M3-D6):** `lf` emits LF; `crlf` emits CRLF; `auto` preserves an existing consistent file ending (all CRLF -> CRLF, all LF
  -> LF); mixed/missing/other endings fall back to LF and normalize the whole file deterministically. An existing leading UTF-8 BOM is preserved;
  never added, removed, or duplicated. Invalid UTF-8 remains a refusal condition from the shared encoding/parser layer.
- **Strict whole-file refusal (DESIGN §6.4):** any syntax/parse error, `FullyParsed == false`, or error-severity parser/encoding diagnostic
  refuses the whole file with parse diagnostics and no edit/write/partial output. No token/line-based fallback exists. Warning-only diagnostics
  do not refuse. Validation failure is an internal error: original untouched, no write, reported through F03 internal-error handling (exit `2`).
- **Preservation boundary:** formatting never executes code or performs semantic transformations beyond safe Ruby quote normalization, and never
  parses/validates inline RBS or `# zilant:` directives for formatting decisions. Comments, directives, magic comments, inline annotations,
  heredoc content, literal content, regex bodies, HLSL preprocessor directives/macros, `=begin`/`=end` blocks, and `__END__` data are preserved
  verbatim per language contracts.
- **Pure Go/no new surfaces (M3-D19, M3-D21):** Doc IR/printer/engine/width/validation are in-repo pure Go using the standard library and
  existing approved dependencies only; no cgo/WASM/vendoring/external formatter/Ruby/Prism/HLSL runtime/network/execution. No new CLI
  commands/flags/config keys/JSON/SARIF schema changes; M0–M2 contracts and goldens remain passing; style changes are deliberate spec/golden
  amendments.
- **Determinism/fixtures (M3-D20):** identical bytes/results across Linux/macOS/Windows and concurrent reads; no
  locale/terminal/clock/host/map-order dependence; spaces-only layout (literal/comment tabs untouched). Synthetic MIT fixtures only, or minimal
  per-file verified-permissive excerpts with manifests/NOTICE/provenance; never SDK/Prism/RBS/DXC content. Required CI offline/SDK-free: bounded
  5 s/target fuzz smoke on Linux amd64, seed regression all platforms, crash/hang/timeout failure, benchmark 20% median policy.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Normative style spec | `docs/formatter-style-spec.md`: shared rules/options/line endings/BOM/width/blank lines; Ruby/RBS/HLSL sections; exact input/output examples per construct and per F04 option; HLSL section finalized against F34 facts before F36 |
| Doc IR/printer | Pure-Go immutable Doc nodes (`text`, `concat`, `group`, `indent`, `line`, `softline`, `hardline`, `fill`, `ifBreak`, comment `lineSuffix` support), width-aware deterministic layout, spacing-aware columns, cancellation/limits |
| Shared engine | Language-adapter contract (parse/refusal, build Doc, equivalence, preservation), F04 option resolution, BOM/line-ending/output helper, immutable result types (bytes/changed/diagnostics/internal error), no CLI wiring |
| Attachment hooks | Generic lossless leading/trailing/dangling comment placement, exact-text emit-once/in-order, blank-line preservation, verbatim channels for magic comments/directives/inline RBS/embdoc/heredoc/`__END__`/preprocessor macros, no interpretation |
| Validation pipeline | Orchestrated reparse, clean-parse check, semantic/AST-equivalence hook, comment/directive/BOM/literal/heredoc/preprocessor/`__END__` preservation checks, line-ending/BOM checks, idempotence, typed internal error/no-write guarantee |
| Write/permission hooks | Reusable CLI adapter helper: unchanged no-op, same-directory temp + rename, permission preservation, temp cleanup, cancellation/IO failure leaves original intact, never config/excluded targets |
| Quality scaffolding | Golden runner/update gate, Doc property-test helpers, fuzz invariant/seed conventions, 1,000-line fixture/benchmark harness, baseline metadata hooks, manifest/licensing/offline CI hooks |
| Documentation | Style spec, `docs/formatter.md` (architecture/API/hooks/validation/testing), synchronized updates to `docs/cli.md`/`config.md`/`parser.md`/`rbs.md`/`ci.md`/traceability |

## 4. Functional requirements

### F29-R1 Scope, ownership boundary, and layering

- F29 owns only the normative style spec, shared Doc IR/printer, option resolution, generic comment/trivia/verbatim hooks, validation pipeline
  orchestration/interfaces, BOM/line-ending/display-width helpers, reusable atomic-write hooks, and shared golden/fuzz/benchmark scaffolding.
- F29 does **not** implement Ruby/RBS/HLSL AST-to-Doc builders, language rewrite rules, language equivalence comparators (registered by
  F30/F31/F36), parser changes, CLI command/flag/target/format/report/exit behavior, shipped `defaultFormatter` wiring, lint rules/fixes, or LSP
  behavior. Shared formatter packages may depend on shared encoding/diagnostic/tree interfaces and injected F04 effective-config values, never
  CLI UI, language formatters, LSP, or analyzer internals; no global mutable state.
- **Acceptance:** boundary/import tests prove no language builders/CLI wiring/parser/diagnostic changes; F30/F31/F36 consume the engine without
  duplicating Doc/option/validation logic; M0–M2 interfaces and injectable `Analyzer`/`Formatter` hooks remain compatible.

### F29-R2 Normative style specification and implementation gate

- Author `docs/formatter-style-spec.md` before formatter implementation with normative language and:
  - shared terminology; table mapping all eight F04 keys to design names/defaults/scopes/effects; line-ending/`auto` matrix (consistent LF/CRLF,
    mixed, absent, empty/whitespace-only/comment-only); BOM rule; final-newline/trailing-whitespace rules distinguishing formatter-owned layout
    from preserved literal/comment/heredoc bytes; blank-line collapse/limits; UTF-8 display-width algorithm; Doc layout rules;
  - **Ruby:** width-aware indentation/spacing/wrapping for every M1 grammar construct including calls, chains, arguments/keywords, arrays/hashes,
    patterns, blocks/lambdas, definitions/classes/modules, control flow, assignments/operators/expressions; multiline trailing commas where Ruby
    permits/semantics unchanged; single-line compact collections; quote conversion/escaping; heredocs, percent literals/arrays, regex,
    symbols/characters/numerics; blank lines; comments/shebang/magic comments/inline `# @rbs`/`# zilant:`/`=begin`/`=end`/`__END__`; all four
    spacing options incl nested/single-line/empty-tight/block-parameter/percent redundant-space normalization/escaped spaces;
  - **RBS:** indentation/spacing/wrapping for declarations, members, method types/overloads, unions/intersections/optionals, generics,
    records/tuples, literals, comments, annotations (`%a` forms), directives; preservation of order/spellings; no semantic rewrites;
  - **HLSL:** 4-space indentation; canonical brace placement (opening braces same line, closing braces own line); width-aware wrapping of parameter/
    argument lists and expressions; no space-alignment padding inside blocks; preprocessor directives/macro bodies/line continuations verbatim;
    comment/qualifier/attribute/semantic/struct/literal preservation; refusal-not-guessing; marked provisional pending F34 facts and finalized as
    approved amendment before F36 (M3-D7/M3-D18);
  - exact input/output examples for every construct and each F04 option (default and flipped) plus a construct/option coverage map so nothing
    supported is undocumented.
- Gate: F30/F31/F36 implementation PRs do not merge until their spec section is approved; tests/goldens cite spec cases; deliberate style changes
  update spec and goldens in the same reviewed change. F29 owns shared/spec skeleton; language PRs refine examples only through spec-amendment
  review.
- **Acceptance:** spec sections/examples/coverage map exist; documentation check demonstrates at least one example per M1/F13/F34 construct
  (finalized sections) and per F04 option/effect; HLSL finalization recorded before F36; the spec alone predicts golden outputs.

### F29-R3 Doc IR and width-aware printer

- Implement immutable pure-Go Doc IR/printer supporting at least `text`, `concat`, `group`, `indent`, `line` (flat space/break newline),
  `softline` (flat empty/break newline), `hardline` (always newline, forces enclosing groups to break), `fill` (greedy flat/break packing of
  separator-delimited items), `ifBreak` (flat vs break branch from enclosing group), and comment `lineSuffix`/attachment support. Unknown node
  kinds/invalid nesting are internal errors, never panics.
- Layout: a group prints flat when its complete flat rendering fits remaining `print-width` from current column, otherwise breaks; break
  propagates deterministically to nested groups; hardline always breaks; `ifBreak` follows actual enclosing group state (e.g., multiline trailing
  commas); indentation is `indent-width` spaces per level and never tabs; columns count indentation, text, and inter-token spaces; break mode
  emits no trailing spaces before newlines; line terminators come from resolved output line ending with parameterized final-newline policy; width
  uses the normative UTF-8 display-width algorithm (R7), never bytes/runes alone or terminal wcwidth.
- Performance/robustness: single forward layout pass, iterative/bounded traversal, memory proportional to Doc size, no exponential group
  re-measurement, cancellation checks in bounded loops, deterministic output independent of platform/locale/map order; Doc construction does not
  mutate trees/source.
- **Acceptance:** unit/property tests cover every node kind, fits-at-exact-width vs width+1, nested break propagation, hardline inside groups,
  fill packing, ifBreak branches, comment suffix placement, CJK/emoji/combining/astral width, indent overrides, CRLF/LF, empty Docs,
  determinism/race, cancellation, and linear-ish performance/no stack overflow on deep/large Docs.

### F29-R4 Option resolution and shared formatting semantics

- Resolve immutable formatter options from F04 effective configuration (values/defaults/presence/source) plus target language, with no TOML
  parsing/re-validation, env/config side channels, or per-style CLI flags: `print-width` positive integer default 100; `indent-width` unset ->
  per-language 2/4, explicit positive integer -> uniform override; `line-ending` default `lf`; `quote-style` default `single`; four spacing
  booleans with locked defaults. Explicitly written defaults behave identically to omitted defaults.
- `quote-style` and spacing booleans are accepted/validated globally but affect Ruby formatting only; RBS/HLSL consume `print-width`,
  `indent-width`, `line-ending` plus language-fixed rules. Spacing-option widths are included in layout calculations. No option changes runtime
  semantics; invalid/out-of-range values are F04 fatal config errors before formatting (no clamping/silent default).
- Line-ending resolution operates over input bytes and mode per R7; result records requested/effective ending and BOM presence for callers/tests
  without changing CLI output contracts.
- **Acceptance:** table tests cover every key/default/explicit value/language combination, omitted vs explicit indent, global indent override,
  Ruby-only options no-op on RBS/HLSL, spacing-aware width boundaries, source/presence preservation, no CLI flags, and no hidden config sources.

### F29-R5 Comment/trivia attachment and verbatim preservation hooks

- Provide shared lossless attachment hooks over M1/F13/F34 token/CST/comment structures: determine leading/trailing/dangling placement relative
  to AST/Doc slots, emit every comment exactly once in original relative order, preserve comment text byte-for-byte (no
  wrapping/reflow/stripping) with only whole-file line-ending normalization allowed, preserve single blank lines per spec while collapsing runs
  per language rules.
- Classification-aware verbatim channels for shebangs, encoding/frozen-string/magic comments, `# @rbs`/inline RBS annotations, `# zilant:`
  directives, `=begin`/`=end` embdoc blocks, `__END__` + DATA payload, heredoc bodies/delimiters, HLSL preprocessor directives/macro bodies/line
  continuations, and regex/literal bodies. Language formatters emit these via hooks aside from whole-file line endings/BOM; the formatter never
  parses, validates, reorders, suppresses, or reformats them. Malformed inline RBS annotations never affect formatting/refusal.
- Hooks let language formatters mark regions opaque/verbatim and assert preservation by identity (text/order/attachment) during validation; hooks
  never silently drop/duplicate comments or move directives between declarations. Language formatters own Doc placement per spec.
- **Acceptance:** hook tests cover leading/trailing/dangling, blank lines, CRLF/BOM/comment-only files, every verbatim classification,
  drop/duplicate/reorder corruption detection, attachment stability across line-ending modes, and no comment interpretation.

### F29-R6 Formatting pipeline, strict refusal, and validation

- Define a language-adapter interface and shared pipeline: (1) validate encoding/parse with the language parser/profile and refuse the whole file
  on invalid UTF-8, `FullyParsed == false`, or any error-severity parser diagnostic (warning-only proceeds); (2) build Doc with resolved options
  and attachment hooks; (3) render bytes with indentation/line ending and existing-BOM preservation; (4) reparse with the same
  parser/grammar/profile and require clean parse/no error diagnostics; (5) run language-registered semantic/AST equivalence ignoring
  locations/trivia/layout and allowing only safe quote normalization supplied by the adapter; (6) verify
  comments/directives/magic/annotations/heredoc/`__END__`/preprocessor/BOM/literal preservation; (7) verify output line ending/BOM match resolved
  options; (8) format output again and require byte-identical idempotence.
- Results are immutable/typed: formatted bytes + changed flag + parse diagnostics (refusal, no bytes) + internal validation error (no eligible
  bytes) + cancellation/IO errors. Validation failure reports the failed stage with concise sanitized detail (no source dumps/secrets/host
  paths), is an internal error, and never exposes/writes partial output. Pipeline is independent of lint rules, filters, presets, inline
  directives, and `[rbs] type-diagnostics`; only formatter style options affect layout.
- **Acceptance:** real-adapter and fault-injection tests prove refusal for each parse/encoding/limit condition, warning-only acceptance, each
  stage catches corruption (semantic change, dropped comment/directive/magic/BOM/heredoc/`__END__`/preprocessor, wrong line ending,
  non-idempotence), internal errors carry no write-ready bytes, and refusal/validation never consults lint/config filters/inline directives.

### F29-R7 UTF-8 display width, BOM, and line-ending helpers

- Shared helpers: deterministic display-width model defined in the spec, independent of host locale/OS/terminal, covering ASCII/Latin,
  CJK/wide/fullwidth, emoji/astral, combining/zero-width, control/tab handling, with invalid UTF-8 rejected before formatting; line-ending
  detection/normalization for `auto` (all CRLF -> CRLF; all LF -> LF; mixed/lone-CR/absent -> LF and normalize all output terminators; explicit
  modes uniform), embedded comment/heredoc/directive line breaks follow whole-file normalization without changing other bytes; BOM
  detection/preservation keeps one leading UTF-8 BOM if present, never adds/removes/duplicates, excludes BOM from width/positions;
  empty/BOM-only/whitespace-only behavior follows spec examples and is idempotent.
- No trailing whitespace introduced on formatter-owned lines; preserved literal/comment/heredoc content is never trimmed/padded. Non-empty
  formatted files end with exactly one resolved line ending unless spec defines a language exception (e.g., `__END__` payload); empty files
  remain idempotent per spec.
- **Acceptance:** matrix tests cover LF/CRLF/mixed/lone-CR/absent/empty/BOM/BOM-only/comment-only, all line-ending modes, invalid UTF-8 refusal,
  wide/CJK/emoji/combining/astral/tab/control width, BOM never added/removed across repeated formatting, trailing-whitespace boundaries, and
  cross-platform byte equality.

### F29-R8 Atomic write and permission preservation hooks

- Provide a reusable pure-Go write hook for F03/F30/F31/F36 CLI adapters: write only when formatted bytes differ (unchanged => no write/mtime
  churn); same-directory temp + atomic rename where practical; preserve existing permissions/mode and BOM/line-ending output; clean up temp files
  on error/cancellation; never leave truncated/corrupt targets; never write config files (`zilant.toml`, `cvars.txt`, `game_metadata.txt`, etc.)
  or paths outside resolved targets; symlink/layout follows F03/F06.
- Hook accepts cancellation and injectable filesystem boundaries for deterministic tests; read/write/rename failures surface typed errors to the
  CLI for F03 exit `2`/stop-writes behavior without claiming success. F03 keeps ownership of invocation flow, summaries/diffs/check/stdin output,
  and exit precedence.
- **Acceptance:** platform-safe tests cover no-op unchanged/mtime, atomic replacement, mode preservation, temp cleanup, injected pre/post-rename
  failures leaving original intact, cancellation cleanup, config/outside-target refusal, and no temp leaks.

### F29-R9 Shared golden, fuzz, benchmark, and fixture scaffolding

- Provide deterministic reusable infrastructure: golden runner with explicit update/check mode and no timestamps/env dependence;
  idempotence/refusal/validation invariant helpers; formatter fuzz conventions (per-language targets own seeds/wrappers) asserting no
  panic/hang/timeout, deterministic bounded output, refusal leaves no output, accepted output is idempotent and validates/equates; 1,000-line
  fixture support; benchmark harness/baseline format for the 20% median ns/bytes/allocs policy with same-runner/Go-version provenance;
  manifest/licensing/fixture checks; offline/SDK-free CI hooks.
- Respect M3-D20: required CI bounded 5 s/target smoke on Linux amd64, seed regression all promised platforms, crash/hang/timeout failure;
  synthetic MIT plus minimal verified-permissive excerpts with manifest/NOTICE/provenance only; no SDK/network;
  race/determinism/cancellation/limit tests; validate DESIGN §1.8 ~1,000-line format <150 ms under benchmark policy and promote baselines to
  official-runner entries where needed before gating.
- **Acceptance:** scaffolding self-tests demonstrate deterministic golden update/check, fuzz invariant failure detection, benchmark baseline
  comparison, fixture manifest validation, and cross-platform CI integration; F30/F31/F36 reuse it with no duplicated runners.

### F29-R10 Documentation, compatibility, and traceability

- Write `docs/formatter.md` documenting architecture, Doc IR/printer semantics, option resolution/defaults, line-ending/BOM/width rules,
  attachment/preservation hooks, validation stages/internal errors, atomic-write hook, language/CLI/M4 adapter interfaces, and quality-gate
  commands. Keep `docs/formatter-style-spec.md` normative and synchronized with goldens; update `docs/cli.md`, `docs/config.md`,
  `docs/parser.md`, `docs/rbs.md`, `docs/ci.md`, and `AGENTS.md` state/verification commands when implementations land (M3-D22).
- Preserve M3-D21 compatibility: config schema v1, CLI commands/flags/exit codes, JSON/SARIF schema, diagnostics model, and style option
  names/defaults unchanged; only additive internal APIs/docs/tests; no new dependencies. Record F29 R-ID/decision evidence in
  `docs/requirements/milestone-3-traceability.md`.
- **Acceptance:** docs match tested behavior; spec/examples synchronized; M0–M2 gates remain green; traceability records evidence/review/sign-off
  status.

## 5. Non-functional requirements

- **Offline/static/security:** no network/telemetry/SDK/project/engine execution; untrusted source is data; bounded limits/cancellation;
  sanitized internal errors without source dumps.
- **Determinism/portability:** identical output/validation across platforms and repeated/concurrent runs; spaces-only layout; no
  locale/timezone/host/map dependence; Windows atomic-write/path behavior tested.
- **Performance:** near-linear Doc rendering/formatting; 1,000-line files within DESIGN §1.8 <150 ms budget under M3-D20 policy; no quadratic
  layout/attachment on normal inputs; bounded memory.
- **Maintainability:** stdlib-only pure-Go Doc IR/printer; single shared option/validation/attachment implementation; versioned spec/fixtures;
  additive internal APIs.

## 6. Dependencies and interfaces

- **F01/F02/F16:** domain/encoding/fixture/fuzz/benchmark/CI policy; F16 edge-case facts folded into the style spec.
- **F03:** `fmt` modes/`--check`/`--diff`/stdin/quiet/verbose, diagnostics/streams/exit, atomic-write/error integration; F29 supplies hooks,
  changes no CLI behavior.
- **F04:** `[formatter]` keys/types/defaults/effective snapshots/source; F29 resolves options from effective values, never parses TOML; no schema
  changes.
- **F05/F07:** metadata/profile language association and resolved profile inputs used by formatter adapters; F29 remains profile-independent.
- **F08–F12:** M1 lossless CST/AST/comments/trivia/literals/encoding/positions/diagnostics/`FullyParsed`/refusal and test infrastructure;
  consumed via hooks without parity/schema/golden changes.
- **F13/F15:** RBS tree/comments/annotations/`FullyParsed` and passthrough/refusal boundary; inline RBS text opaque to formatting.
- **F30/F31/F36:** language adapters/builders/equivalence/preservation and shipped `defaultFormatter` wiring; F29 provides shared
  engine/spec/hooks/scaffolding.
- **F34:** HLSL parser/profile/safety facts finalize HLSL style section before F36 formatter implementation; F35 semantic analyzer/diagnostics are not required for style specification or formatting.
- **F20–F26:** future M4 LSP consumes formatter data/edit/validation results; no protocol in M3.

## 7. Acceptance criteria

- Normative `docs/formatter-style-spec.md` approved before implementation, covering Ruby/RBS/HLSL constructs, exact examples, every F04 option,
  width/line-ending/BOM rules, and the HLSL finalization gate before F36.
- Shared pure-Go Doc IR/printer implements all required node semantics, width-aware layout, unicode display width, spacing-aware columns,
  determinism, cancellation, and performance tests.
- Option resolution honors F04 names/defaults/presence/per-language indent/global override/Ruby-only scopes with no new CLI/config surfaces.
- Attachment/verbatim hooks and validation pipeline enforce strict whole-file refusal, no fallback, clean reparse, semantic/AST equivalence,
  preservation of comments/directives/magic/inline RBS/heredoc/`__END__`/preprocessor/BOM/literals, idempotence, internal-error-no-write, and
  independence from lint/filters/inline directives/type diagnostics.
- Atomic-write/permission hooks satisfy unchanged no-op, atomic replacement, mode preservation, error/cancellation cleanup, and no config/outside
  writes.
- Shared golden/fuzz/benchmark/fixture scaffolding and F29 tests pass offline across promised platforms without SDK/network; M0–M2 gates and
  compatibility preserved; docs/traceability updated; user sign-off recorded.

## 8. Out of scope

- Ruby/RBS/HLSL language formatters, AST-to-Doc builders, language equivalence comparators, shipped `defaultFormatter` wiring (F30/F31/F36), HLSL
  parser/profile/analyzer (F34/F35).
- F03 `fmt` CLI commands/flags/modes/output/exit changes or per-style CLI flags; F04 schema/default changes; new formatter options
  (compact/block-parameter/etc.); config-file formatting.
- Lint rules/fixes/layout rules, type checking, semantic rewrites/precedence changes, runtime formatting, range/on-type formatting, LSP protocol
  delivery (M4), persistent caches, external formatter/Ruby/Prism/DXC integration.
- Token/line fallback formatting, partial formatting, or writing output that fails validation.

## 9. Resolved planning decisions applied

| Decision | Application in F29 |
|---|---|
| M3-D1 | Pure headless formatter APIs/results are reusable by M4 LSP without protocol redesign; no M3 LSP delivery. |
| M3-D2 | F16 formatter edge-case fact pins feed the style spec before implementation. |
| M3-D3 | F29 lands before F30 -> F31 (and F34 -> F35 -> F36); language formatters consume F29 artifacts. |
| M3-D6 | Spec-first workflow, exact options/line-ending/BOM rules, strict refusal/no token-line fallback, spec/golden sync, existing BOM preserved never added. |
| M3-D7 | HLSL stays M3 via F34 -> F35 -> F36; HLSL style section finalized against F34 facts before F36, not blocking F29/F30/F31. |
| M3-D11 | `# zilant:` directives are uninterpreted in RBS/HLSL/config and preserved verbatim; Ruby directives preserved as comments. |
| M3-D19 | Doc IR/printer/engine/helpers are in-repo stdlib-only pure Go; no new dependencies/cgo/WASM/vendoring/external runtime. |
| M3-D20 | Synthetic MIT corpus/manifests, goldens, equivalence/comment-preservation/idempotence checks, fuzz harness/invariants, benchmarks/baselines, §1.8 150 ms validation, offline CI. |
| M3-D21 | Config schema v1/CLI/JSON/SARIF/diagnostic contracts and formatter option defaults remain locked; additive internal APIs only; M0–M2 gates stay green. |
| M3-D22 | Style spec/goldens/docs (`formatter.md`, cli/config/parser/rbs/ci) synchronized with behavior; M3 traceability recorded. |

## 10. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F29 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F29 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; this requirement's implementation has not started; implementation sign-off and acceptance evidence will be recorded in `docs/requirements/milestone-3-traceability.md` when implementation lands.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 formatter edge-case facts captured 2027-01-01; open style/validation choices M3-GAP-030..039 belong to F29 style spec and do not alter locked M3-D6/M3-D7 core requirements.
