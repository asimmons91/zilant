# F28 — Starter Lint Rules

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis and formatting foundation
- **Type:** Rule implementations and metadata (12 curated provider-`lint` starter rules across `correctness`, `mruby`, and
  `dragonruby`; authority-gated triggers, narrow fixes, metadata/overlay/pack/coverage updates, fixtures/goldens/benchmarks/docs)
- **Design references:** `docs/DESIGN.md` §§1.8, 2.5, 3.6–3.7, 4.5–4.6, 5.1–5.9, 6.5, 7.1–7.7
- **Inputs:** M3 decisions M3-D1–M3-D22; F03 CLI/output/exit/filter contracts; F04 `[lint]`/rule config; F05 metadata schema/rule
  registry/overlays/pack/coverage; F06 canonical IDs/scopes; F07 profile/tier; F11 fixed syntax providers; F13–F15 RBS/types; F16
  facts/gaps; F17 curated metadata contracts; F18 file roles/load graph; F19 semantic index/query interfaces; F27 lint
  engine/catalog/suppression/fix pipeline/CLI integration
- **Consumers:** F03/F27 CLI `lint` and JSON/SARIF; F04 config validation; F05 metadata/coverage; F29–F36 formatter/providers; M4
  LSP diagnostics/fix actions; docs/CI/release/traceability

## 1. Purpose

Implement the locked 12-rule provider-`lint` starter catalogue through F27’s engine
and catalog contracts. Rules are driven by authoritative F17 metadata, F14
availability, F07 resolved profile/tier, and F18/F19 index/query data rather than
hand-coded API tables; each declares options, capabilities, fix safety, docs,
severity, preset, negative/unknown fixtures, goldens, and performance budgets, and
emits only on statically provable authoritative data (dynamic/unknown/partial data
is silent). F28 does **not** implement F27’s engine/catalog/suppression/fix
pipeline/CLI wiring or other providers. Only `correctness/duplicate-hash-key`
ships a safe fix; `dragonruby/deprecated-api` may emit a metadata-gated unsafe fix
for authoritative exact replacement/compatible shape; other rules ship no fixes;
no layout/style rules or duplicated syntax/RBS/types/config/asset/HLSL diagnostics.

## 2. Locked inputs and constraints

- **Rule set/IDs (M3-D5):** exact 12 IDs/defaults are locked in F28-R1. Preserve the six existing F05 IDs and add six new IDs (no
  rename/alias in v1). Correct `duplicate-method-definition` default severity from unimplemented F05 baseline `error` to `warning`
  as a deliberate pre-implementation correction recorded in traceability/metadata provenance/docs. Narrow
  `dragonruby/deprecated-api` to deprecation (title/summary update; ID unchanged); `removed-api` owns removed entities with no
  double reporting.
- **Authority/silence (M3-D4, M3-D9–D12, F07/F14/F17/F18/F19):** consume F17 authoritative contracts, F14 definitive availability,
  F07 profile/tier, and F18/F19 immutable index/query data; no hand-coded API lists/SDK scans/runtime probes/parsers.
  Version/lifecycle/tier/contract diagnostics require exact F07 profile match; fallback/non-exact/unknown profile or tier is silent.
  Only definitive availability/denial/lifecycle/closed-contract data triggers; `partial`/`unknown`/`uncertain`, missing joins,
  ambiguous/dynamic shapes, unresolved receivers, project overrides, and parse-error/unknown nodes are silent. Absent pinned-profile
  authority leaves the rule registered/metadata-declared but silent/deferred (coverage reports authority), never heuristic. Rules
  use F27 capabilities; none requires `rbs-types` in v1 (lint works with `[rbs] type-diagnostics = off`).
- **Fixes (M3-D13, F27-R5):** only `duplicate-hash-key` emits a `safe` fix under F28-R2’s proof; only `deprecated-api` may emit an
  `unsafe` fix gated by authoritative exact replacement/compatible-shape metadata, never guessed. No other fixes (no
  unreachable-code deletion, unused-local/parameter removal, API-contract rewrite); fixes flow only through F27, CLI applies safe by
  default/unsafe only with `--fix --unsafe-fixes`, M4 labels unsafe actions without auto-apply, and formatter owns layout.
- **Compatibility/quality/docs (M3-D20–D22):** preserve CLI/config v1/metadata v1 additive/JSON schemaVersion 1/SARIF 2.1.0/existing
  IDs/F27 engine. Fixtures are original MIT synthetic or per-file verified permissive excerpts with manifests/NOTICE/provenance;
  never copy SDK samples/assets/docs. Deterministic ranges/messages, zero-false-positive corpus, per-rule benchmarks/budgets, rule
  reference docs, and M3 traceability/sign-off evidence are required.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Rule implementations | Pure-Go registration for all 12 rules using F27 interfaces and read-only F05/F07/F14/F17/F18/F19 queries; option decoding; authority/capability gates; deterministic messages |
| Rule metadata/catalog | Complete F27 catalog fields/options/defaults/capabilities/fix safety/docs/severity/preset for all 12; overlay/pack/content-hash/coverage updates; existing-ID/severity-correction tracking |
| Narrow fixes | `duplicate-hash-key` safe proof/fix (insertion-order preserving); `deprecated-api` metadata-gated unsafe replacement fix or no fix when shape is not exactly compatible |
| Rule reference/docs | `docs/lint-rules.md` sections for all 12 (rationale/examples/counterexamples/options/defaults/capabilities/severity/preset/fix safety/metadata prerequisites/stability); sync `diagnostics.md`/`cli.md`/`config.md`/`metadata.md`/`AGENTS.md` |
| Fixtures/corpus | `testdata/fixtures/f28/` MIT synthetic multi-file corpus plus per-rule positive/negative/unknown/dynamic/partial/profile/metadata fixtures and manifest; verified-permissive attribution if any |
| Tests/goldens/fuzz/benchmarks | Range/message/suppression goldens; fix idempotence/no-fix goldens; synthetic-profile metadata-gating tests; CLI JSON/SARIF/text goldens; no-panic fuzz seeds; per-rule benchmarks/budgets and DESIGN §1.8 verification |

## 4. Functional requirements

### F28-R1 Shared rule contracts, declaration table, and authority gating

- Register rules through F27 with immutable declarations below; F27 applies option defaults, F04 validates schema,
  authority/capabilities are checked before work. Diagnostics use provider `lint`, exact rule ID, configured/default severity,
  shared half-open ranges, plain deterministic single-line messages (no raw source dumps/secrets), optional F27 fix. One diagnostic
  per construct/call-site per rule; shared normalization/dedup/sorting handles collisions. Rules never read files/SDK/network,
  mutate shared state, or emit other providers’ codes.

| Rule ID | Default | Preset | Capabilities | Fix safety | Options (type, default) |
|---|---|---|---|---|---|
| `correctness/duplicate-hash-key` | error | recommended | `ast` | safe (conditional) | `{}` |
| `correctness/duplicate-method-definition` | warning | recommended | `ast`, `project-symbols` | none | `{}` |
| `correctness/unreachable-code` | warning | recommended | `ast` | none | `{}` |
| `correctness/unused-local` | warning | recommended | `ast` | none | `ignore-underscore-prefix` bool `true`; `allow-names` string-list `[]` |
| `correctness/unused-parameter` | warning | none (opt-in) | `ast` | none | `ignore-underscore-prefix` bool `true`; `allow-names` string-list `[]` |
| `mruby/missing-stdlib-api` | error | recommended | `ast`, `project-symbols`, `metadata-profile` | none | `{}` |
| `dragonruby/tier-restricted-api` | warning | recommended | `ast`, `project-symbols`, `metadata-profile` | none | `{}` |
| `dragonruby/deprecated-api` | warning | recommended | `ast`, `project-symbols`, `metadata-profile` | unsafe (conditional) | `{}` |
| `dragonruby/removed-api` | error | recommended | `ast`, `project-symbols`, `metadata-profile` | none | `{}` |
| `dragonruby/invalid-arity` | error | recommended | `ast`, `project-symbols`, `metadata-profile` | none | `{}` |
| `dragonruby/unknown-argument-key` | warning | recommended | `ast`, `project-symbols`, `metadata-profile` | none | `{}` |
| `dragonruby/invalid-enum-value` | warning | recommended | `ast`, `project-symbols`, `metadata-profile` | none | `{}` |

- `correctness/unused-local` preserves the existing F05 ID; new `unused-parameter` is opt-in `preset: none` (runs only with explicit
  non-`off` `[lint.rules]` entry per F27/F04). Others run under default `recommended` unless configured off/overridden. Empty
  options are closed declared schemas; options are exact/case-sensitive, unknown options rejected by F04.
- Cross-rule call ordering: if `invalid-arity` proves an arity violation at a resolved call site, skip
  `unknown-argument-key`/`invalid-enum-value` there; otherwise `unknown-argument-key` precedes `invalid-enum-value` for the same
  invalid key. Each rule remains independently testable; combined fixtures verify precedence. A call site is never reported by both
  `deprecated-api` and `removed-api`.
- Static resolution helpers use F18/F19 canonical qualified entity/symbol queries and F17/F14 joins; dynamic
  `send`/`method_missing`/metaprogramming/interpolated or unknown receivers, ambiguous project definitions, and unresolved entities
  are silent. Calls are direct Ruby call syntax where stated.
- **Acceptance:** declaration/conformance tests match F27 catalog/metadata exactly; every rule has capability-gate, unknown/dynamic
  silence, deterministic diagnostic/fix-free baseline, and no-duplicated-metadata-table tests.

### F28-R2 `correctness/duplicate-hash-key` (error, recommended, conditional safe fix)

- Detect duplicate literal keys in the same Ruby hash literal: symbol/label forms normalized to one symbol equality; plain string
  contents (string vs symbol stay distinct per Ruby hash semantics); integer/float/boolean/`nil` literals. Both keys must be literal
  and Ruby `eql?`-equivalent. Skip interpolated/concatenated/dynamic keys, `**` splat entries, keyword argument lists,
  parse-error/unknown nodes; dynamic entries do not hide provable duplicate literal pairs. Report each later duplicate at its
  key-token range with deterministic message naming key and earlier definition line.
- Safe fix only when all hold: later duplicate key and earlier duplicate entry are literal; earlier key/value are provably
  side-effect-free (recursive literal primitives/containers without interpolation/splats/calls, or local-variable reads; no constant
  lookups/calls/assignments/yields/definitions); removing earlier entry preserves Ruby hash insertion order (no other entry lies
  between the duplicate pair; key’s first-insertion order unchanged); deletion with adjacent separator/comma leaves all other code
  untouched. Then emit F27 `safe` fix titled to remove the earlier duplicate entry; else diagnostic without fix. Never delete the
  later/winning entry, reorder entries, or guess across splats/conditionals/dynamic keys. Golden fix output reparses, is idempotent,
  and converges within F27 bounds.
- **Acceptance:** fixtures cover label/symbol equivalence, string-vs-symbol, numeric/boolean/nil literals,
  interpolation/splat/dynamic/keyword args; fix goldens cover adjacent side-effect-free removal and no-fix for intervening
  entries/side effects/constant lookups; CRLF/BOM/comment preservation/idempotence.

### F28-R3 `correctness/duplicate-method-definition` (warning, recommended, no fix)

- Report later statically declared definitions with same name/kind (instance vs singleton) in the same known class/module scope,
  including reopened declarations aggregated by F19 canonical qualified entity IDs when unambiguous. Recognize only direct `def`,
  `def self.<name>`, and `class << self` `def`; report at later definition name range referencing earlier definition
  location/message. Skip dynamic/conditional/generated definitions (`define_method`, `alias_method`, `attr_*`, metaprogramming),
  definitions inside conditionals/methods/loops/blocks, singleton on arbitrary objects, refinements, unresolved/ambiguous entities,
  parse-error/unknown regions. Cross-file top-level duplicates are silent; same-file direct top-level duplicates may report. No fix.
- Update metadata default severity from F05 baseline `error` to `warning` with provenance/reviewer/docs note and traceability entry
  recording the deliberate pre-implementation correction; preserve ID/title.
- **Acceptance:** same-file, reopened cross-file, singleton-vs-instance, conditional/dynamic, ambiguous-index, severity-correction
  metadata tests.

### F28-R4 `correctness/unreachable-code` (warning, recommended, no fix)

- Report only statically provable unreachable statements: direct statements after an unconditional terminator in the same statement
  list (method/block/begin/class body). Terminators are standalone Ruby keyword `return`, `break`, `next`, `redo`, `retry` (not
  modifier `if`/`unless`/`while`/`until` forms or nested conditional expressions). Report one diagnostic per contiguous unreachable
  run from first through last statement naming the terminator; skip if terminator/run contains parse errors/missing nodes.
- Do not infer branch exhaustiveness after `if`/`unless`/`case`, loop termination (`while true`), exceptions/`rescue`/`ensure`,
  `__END__` data, or overridable calls (`raise`/`exit`/`abort`) as terminators; statements after conditional terminators are
  reachable/silent. No fix.
- **Acceptance:** positive cases per keyword/run range; negative modifier/branch/loop/`raise`/parse-error/`__END__` fixtures.

### F28-R5 `correctness/unused-local` (warning, recommended, no fix)

- Scope-aware local binding/read analysis over M1 AST using additive F15/F27 helpers without M1 schema/golden changes. Flag locals
  bound in a lexical scope but never read; reassignment alone is not a read, compound assignment reads, references in nested
  blocks/lambdas capturing the local count, non-capturing nested `def`/class scopes are independent. Handle multiple assignment,
  rescue/ensure bindings, block-local vs outer locals, and top-level/method scopes conservatively.
- Options: `ignore-underscore-prefix` (bool default `true`) ignores `_`-prefixed names; `allow-names` (string-list default `[]`)
  exact-matches allowed names. Skip anonymous and allow-listed bindings always; skip `_`-prefixed names only when
  `ignore-underscore-prefix = true` (when false, `_`-prefixed unused locals are reported). Also skip parser-error/unknown nodes and any
  scope/file containing `binding`, `eval`, or `local_variables` (hidden reads). Report at binding identifier range naming local; one
  diagnostic per unused binding; no fix.
- **Acceptance:** scope/block/capture/multiple-assignment/rescue/top-level, options true/false/allow-list, dynamic-introspection
  silence tests.

### F28-R6 `correctness/unused-parameter` (warning, opt-in preset none, no fix)

- Analyze method/lambda/block parameters (required/optional positional, rest, keyword, keyword-rest, block). Flag named parameters
  never read in the body; assignments alone are not reads. Options match unused-local: `ignore-underscore-prefix` bool default
  `true`; `allow-names` string-list default `[]`. Skip anonymous and allow-listed parameters always; skip `_`-prefixed parameters
  only when `ignore-underscore-prefix = true` (when false, `_`-prefixed unused parameters are reported). Also skip parser-error/unknown
  nodes and bodies containing `binding`, `eval`, `local_variables`, `super` (implicit argument forwarding), or `...`/argument forwarding
  that may observe parameters. Report at parameter identifier range naming parameter/kind; no fix. Preset `none` means no diagnostic
  under default/recommended or `preset = "none"` without explicit `[lint.rules]` enablement; explicit non-`off` entry runs it at
  default warning or configured severity.
- **Acceptance:** parameter kinds for methods/lambdas/blocks; options; opt-in preset/config matrix; dynamic/super/forwarding silence
  tests.

### F28-R7 `mruby/missing-stdlib-api` (error, recommended, no fix)

- Requires F07 exact resolved profile matching an embedded profile and a statically resolvable constant/method/call target mapped
  via F05/F17/F14 canonical joins to an entity whose F14 core-profile availability for that exact profile is definitively `absent`.
  Report at call/constant name range naming canonical API and profile availability; no hand-coded Ruby/CRuby API list.
- Silent for `available`/`uncertain` availability, missing/partial/unknown metadata/joins, fallback/non-exact/unknown profile,
  dynamic receiver/call (`send`/`public_send`/`method_missing`/metaprogramming/variables/interpolation), F19 index project
  declaration/reopening of the same canonical symbol/API (override/ambiguity), and parse errors. Direct statically resolved
  calls/constant references only; no fix.
- **Acceptance:** synthetic metadata/profile fixtures for definitive absent entities (F14-style class/method),
  available/uncertain/partial, dynamic/project-defined/fallback silence, no hard-coded API names outside test data.

### F28-R8 `dragonruby/tier-restricted-api` (warning, recommended, no fix)

- Requires known F07 resolved tier (CLI/config/verified static SDK signal), exact profile, and authoritative F17/F05 metadata
  mapping the statically resolved canonical API entity to a tier restriction whose status for that tier is `denied`. Report at
  call/name range naming API/tier; no hand-coded tier lists.
- Silent for unknown tier, `allowed`/`uncertain`, missing/ambiguous/partial metadata joins, non-exact/fallback profile,
  dynamic/unresolved calls, project overrides/ambiguity, and parse errors. No fix.
- **Acceptance:** standard/indie/pro/unknown-tier, denied/allowed/uncertain, synthetic metadata proof, dynamic/project silence
  tests.

### F28-R9 `dragonruby/deprecated-api` (warning, recommended, conditional unsafe fix)

- Existing ID narrowed to deprecation: report statically resolved calls/constant references only when authoritative F17/F05 metadata
  for the exact profile marks canonical entity lifecycle `deprecated`; `removed` entities are handled only by `removed-api`. Message
  identifies deprecated API and authoritative replacement if present; no hand-coded lifecycle tables.
- No safe fix. Emit `unsafe` fix only when all hold: authoritative exact-profile metadata supplies a unique exact replacement
  canonical entity; original and replacement have compatible receiver kind/call shape (callable/key/enum contracts prove mechanical
  replacement behavior-compatible with same arity/parameter kinds and closed key/enum compatibility); call site is statically
  resolved with no dynamic receiver/splat/hash/double-splat/forwarding/dynamic arguments and no evaluation-order change; replacement
  is a simple symbol/method/constant identifier rewrite. Else diagnostic without fix. Never guess replacements, migrate arguments,
  or alter layout; CLI applies only with `--fix --unsafe-fixes`; LSP labels unsafe, never auto-applies.
- **Acceptance:** deprecated-vs-removed separation, exact-profile gating, replacement-available unsafe-fix golden (`--unsafe-fixes`
  only), absent/partial/incompatible-replacement no-fix tests, dynamic/fallback silence.

### F28-R10 `dragonruby/removed-api` (error, recommended, no fix)

- New ID. Report statically resolved calls/constant references only when authoritative metadata for the exact profile marks
  canonical entity lifecycle `removed`; message names removed API (authoritative replacement text allowed, no auto-fix). Skip
  `deprecated` (deprecated rule owns it), unknown/partial/missing lifecycle, fallback/non-exact profile, dynamic/unresolved calls,
  project overrides/ambiguity, parse errors. No fix in v1.
- **Acceptance:** removed-only positive, deprecated-no-duplicate, exact-profile gating, synthetic lifecycle, dynamic/negative tests.

### F28-R11 `dragonruby/invalid-arity` (error, recommended, no fix)

- Requires exact profile and authoritative **closed** callable contract from F17/F05 metadata joined to the statically resolved
  canonical API entity (positional required/optional/rest, keyword required/optional/keyword-rest, block only when authoritatively
  required). Compare static call arguments: positional count; literal keyword labels; `&block` is not positional; optional/rest
  ranges respected. Report provable too-few/too-many positional args, missing required keyword, or missing required block when
  authoritative; concise expected-vs-actual message and call/callee/offending-arg range. Skip `*` splat, `**` double-splat,
  forwarding (`...`/anonymous `*`/`**`/`&`), implicit hash ambiguity, dynamic keys, overloaded/ambiguous/partial/unknown/untyped
  contracts, unresolved/dynamic calls, project overrides/ambiguity, non-exact profile, parse errors. Extra unknown keyword keys
  belong to `unknown-argument-key`; F28-R1 cascade skips secondary contract diagnostics when arity fails. No fix.
- **Acceptance:** too-few/too-many/optional/rest/required-keyword/required-block fixtures/goldens;
  splat/double-splat/forwarding/hash/dynamic/overload/partial/fallback skips; key/enum cascade test.

### F28-R12 `dragonruby/unknown-argument-key` (warning, recommended, no fix)

- Requires exact profile and authoritative **closed** key schema from F17/F05 metadata attached to the resolved API call (keyword
  contract or annotated hash-argument slot with closed keys and no `additional_keys` unknown/open allowance). Inspect only
  statically literal keyword labels and literal hash keys; known keys (exact symbol/string schema semantics) are silent; unknown key
  emits one diagnostic at key-token range naming key and sorted allowed keys (deterministic bounded rendering).
- Skip open/partial/unknown schemas, `additional_keys` unknown, dynamic keys, `**` splats, variable/constructed hashes,
  interpolation, non-annotated hash params, unresolved/dynamic calls, project overrides/ambiguity, non-exact profile, parse errors,
  and arity-failing call sites (cascade). No fix.
- **Acceptance:** closed keyword/hash-key positives; known-key/open/partial/dynamic/splat/fallback/arity negatives; sorted/truncated
  message goldens.

### F28-R13 `dragonruby/invalid-enum-value` (warning, recommended, no fix)

- Requires exact profile and authoritative **closed** enumerated allowed values or inclusive integer range attached to a resolved
  API call argument/keyword slot. Trigger only for static literal argument values (symbol/string/integer per contract domain)
  provably outside the closed domain; report at value range naming slot and deterministic bounded expected values/range.
- Skip dynamic/variables/interpolation/calls, non-literal/mixed unions, absent/open/`uncertain` domains, ranges without
  authoritative bounds, unresolved/dynamic calls, project overrides/ambiguity, non-exact profile, parse errors, and
  arity/key-cascade call sites. No fix.
- **Acceptance:** enum symbol/string/integer and range boundary positives (in/out of range), dynamic/open/uncertain/fallback skips,
  message/cascade tests.

### F28-R14 Metadata, options, docs, and coverage updates

- Update `internal/metadata/overlays/rules.json` and committed canonical pack/content hash/coverage (`docs/metadata-coverage.json`)
  via existing F05/F17 overlays/generator/check workflow: all 12 rules carry F27 catalog fields, options schemas/defaults,
  capabilities, fix safety, docs anchors, severity/preset, provenance/reviewer; existing 6 IDs preserved, new 6 added;
  duplicate-method severity corrected to `warning` with recorded reason; deprecated-api title/summary narrowed and removed-api
  added; F27 infrastructure entries untouched. Strict offline validation; no runtime SDK/disk/network reads.
- Author `docs/lint-rules.md` sections for all 12 with rationale, examples, counterexamples/false-positive cases, options/defaults,
  capabilities, severity/preset, fix safety/examples, metadata prerequisites, stability; conformance tests verify
  sections/anchors/options/presets/fix safety match catalog/metadata. Extend `lint-coverage --check` with per-rule
  authority/prerequisite status, positive/negative/unknown fixtures, docs anchor, fix coverage; absent pinned-profile authority is
  reported silent/deferred, not fabricated.
- **Acceptance:** metadata overlay/schema/pack/hash/coverage/validator tests and `lint-coverage --check` pass offline; docs
  conformance passes; F04 accepts all 12 configurable IDs/options and rejects infra/other providers; counts/links synced.

### F28-R15 Fixtures, corpus, goldens, fuzz, false-positive and performance gates

- Add `testdata/fixtures/f28/` original MIT synthetic multi-file DragonRuby corpus (correctness/mruby/dragonruby/API calls,
  reopened/ambiguous symbols, dynamic/unknown shapes, conditional definitions, malformed input, BOM/CRLF/encoding, suppression/fix
  cases) plus per-rule positive/negative/unknown/metadata-partial/exact-profile-fallback/tier/lifecycle/contract fixtures and flat
  `manifest.yaml` provenance/license entries; imported excerpts need per-file verified-permissive license/NOTICE/attribution; never
  copy SDK content/samples/assets/docs. Accepted corpus with recommended rules has zero false positives.
- Deterministic goldens for every rule’s ranges/messages/severity/suppression; duplicate-hash-key safe-fix
  goldens/idempotence/no-fix; deprecated-api unsafe-fix goldens with synthetic authoritative replacement metadata plus no-fix for
  absent/partial/incompatible replacement; CLI text/JSON/SARIF goldens verifying unchanged shapes/provider/filter/fail-on; synthetic
  metadata fixtures prove every gated trigger/silence path without committing invented production facts.
- Add rule no-panic/termination fuzz seeds alongside F27 suppression/fix fuzz; deterministic/race/cancellation tests; per-rule
  benchmarks and committed budgets under existing 20% ns/bytes/allocs policy with same runner/Go provenance; verify DESIGN §1.8
  ~1,000-line lint <150 ms with recommended rules; all required CI offline/deterministic/cross-platform, no SDK/network.
- **Acceptance:** manifests/licenses valid; zero-false-positive corpus and negative/unknown fixtures pass;
  golden/fix/idempotence/fuzz/race/benchmark gates pass; no SDK content.

### F28-R16 CLI/JSON/SARIF compatibility, docs sync, and traceability

- Maintain M3-D21 compatibility: shipped rule IDs/options/defaults stable (except recorded pre-implementation duplicate-method
  severity correction), config v1 unchanged, CLI commands/flags/exit/filter/fail-on/fix behavior unchanged, JSON schemaVersion
  1/SARIF 2.1.0 shapes unchanged, F27 engine/suppression/fix contracts reused, formatter directives preserved, M0–M2 gates passing;
  no new commands/flags/schema versions/dependencies.
- Sync `docs/lint-rules.md`, `docs/diagnostics.md` (codes/provider/suppression), `docs/config.md` (presets/options/examples),
  `docs/cli.md`, `docs/metadata.md` (counts/fields/pack/coverage), `AGENTS.md` state/verification commands, and
  `docs/requirements/milestone-3-traceability.md` (R-ID/decision coverage, severity-correction record, authority/silence matrix,
  fixture/license/provenance, benchmarks, review/fix loop, sign-off); update DESIGN/requirements only for approved changes.
- **Acceptance:** compatibility checklist and M0–M2 regression gates pass; docs synchronized/reproducible; traceability complete
  before M3 completion; no rule marked active without authority.

## 5. Dependencies and interfaces

- **F27:** engine/rule registration/Context/capabilities/options/catalog/suppression/fix pipeline/CLI wiring; F28 emits only through
  these contracts, no engine redesign.
- **F03/F04/F05/F17:** CLI/config/output; metadata schema/overlay/pack/coverage/query APIs and curated contracts (callable arity,
  closed key schemas, closed enums/ranges, lifecycle deprecated/removed, replacement compatibility, tier restrictions); no hand-coded API facts.
- **F07:** resolved profile identity/exact-match confidence and tier; version-sensitive rules silent on fallback/unknown.
- **F14:** definitive `available`/`absent`/`uncertain` core-profile availability/joins for `mruby/missing-stdlib-api`; never promote
  uncertain to absent.
- **F15:** optional F27 type/RBS query capability for future rules; starter rules require none and duplicate no types/rbs diagnostics.
- **F16/F18/F19:** facts/gaps drive F17/F28 authority coverage; load graph/index queries resolve static symbols/receivers/project overrides without load simulation/cache.
- **F29–F31/M4:** formatter preserves directives/layout conventions; M4 consumes F27 diagnostics/actions, labels unsafe fixes, never
  auto-applies.

## 6. Acceptance criteria

- All 12 locked IDs declared in catalog/metadata/docs with correct severity/preset/options/capabilities/fix safety; existing IDs
  preserved, new IDs added, duplicate-method severity correction/deprecated narrowing recorded; no layout rules/provider duplication/hand-coded API lists.
- Every rule implements F28-R2..R13 triggers/silence via F17/F14/F07/F18/F19/F27; synthetic metadata fixtures prove triggers and
  unknown/partial/dynamic silence; rules lacking pinned-profile authority are silent/deferred with coverage; corpus has zero false
  positives.
- Only duplicate-hash-key emits safe fixes under its proof with idempotence/no-fix goldens; only deprecated-api emits metadata-gated
  unsafe fixes for exact replacement/shape compatibility, never guessed/auto-applied; others no fixes.
- Fixtures/corpus/manifests/licensing/provenance, deterministic goldens, fuzz seeds, race/cancellation tests, per-rule
  benchmarks/budgets, and DESIGN §1.8 verification pass offline/cross-platform.
- CLI/JSON/SARIF/config/metadata compatibility (M3-D21) and M0–M2 gates pass; docs/rule reference/coverage/traceability complete
  (M3-D22).

## 7. Out of scope

- Lint engine/catalog interface/suppression/fix pipeline/CLI integration (F27).
- Syntax/RBS/type/config/asset/HLSL providers/parsers (F03–F19, F32–F36); RBS/type/conformance rules.
- Layout/style rules, formatter behavior, RuboCop compatibility/`.rubocop.yml`.
- Hand-coded Ruby/CRuby/DragonRuby API lists, runtime SDK/metadata scanning, engine/compiler probes/execution, external
  metadata/signature packs.
- New CLI commands/flags, config tables/keys, metadata/JSON/SARIF schema versions, dependencies/cgo/WASM/vendoring, caches, LSP
  transports/auto-applied fixes.

## 8. Resolved planning decisions applied

| Decision | Application in F28 |
|---|---|
| M3-D1/M3-D3 | Headless rules plug into F27 after F27 lands; structured diagnostics/fix actions reusable by M4; no LSP delivery. |
| M3-D4 | Rules consume curated F17 contracts/F14 availability/F07 profile; silent/deferred without authority; no hand-coded API facts. |
| M3-D5 | Exact 12-rule set/IDs/severities/presets; preserve existing F05 IDs; add new IDs; duplicate-method severity corrected to warning; unused-parameter opt-in; no layout/provider duplication. |
| M3-D9/M3-D10 | Static/project resolution uses F18/F19 immutable index queries; unknown/dynamic silent; no runtime load simulation/persistent cache. |
| M3-D11/M3-D12 | Rules consume F27 contexts/capabilities/suppression; provider `lint`, declared capabilities, deterministic ranges/messages. |
| M3-D13 | Only duplicate-hash-key safe fix under proof; deprecated-api metadata-gated unsafe fix only for exact compatible replacement; no other fixes/guessed rewrites/layout. |
| M3-D19 | Stdlib-first pure-Go rules using existing approved deps; no new dependencies/runtime execution. |
| M3-D20 | MIT/verified fixtures+manifest/corpus, negative/unknown/false-positive gates, goldens/fuzz/race/benchmarks/budgets, DESIGN §1.8. |
| M3-D21 | Preserve IDs/config/CLI/JSON/SARIF/metadata compatibility; additive metadata fields/entries; M0–M2 green. |
| M3-D22 | Rule reference/docs sync, deterministic metadata/rule coverage, traceability/sign-off records including severity correction. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F28 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F28 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; this requirement's implementation has not started; implementation sign-off and acceptance evidence will be recorded in `docs/requirements/milestone-3-traceability.md` when implementation lands.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 metadata inventory captured 2027-01-01; authority gaps M3-GAP-007..011 and rule-id gaps M3-GAP-015/016/025 require F17 curation before affected rules emit; starter rule IDs/defaults/fixes remain approved and silent/deferred without authority.
