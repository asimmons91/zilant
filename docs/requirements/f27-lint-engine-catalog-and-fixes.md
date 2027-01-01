# F27 — Lint Engine, Rule Catalog, Suppression, Fixes, and CLI Integration

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis and formatting foundation
- **Type:** Analysis engine and contracts (catalog/metadata interface, capability-aware engine/scheduling,
  inline suppression, conflict-aware autofix pipeline, config/CLI/diagnostic integration, coverage tooling,
  quality gates)
- **Design references:** `docs/DESIGN.md` §§1.8, 3.6–3.7, 4.5–4.6, 5.1–5.9, 6.5, 7.1–7.7
- **Inputs:** M3 decisions M3-D1–M3-D22; F03 CLI flags/formats/exits/filters/fix contracts; F04
  `[lint]`/injected catalog; F05 metadata schema/rule registry/overlay/pack/coverage; F06 canonical
  IDs/scopes; F07 profile/tier; F11 syntax-provider boundary; F13–F15 `rbs`/`types`; F16–F19
  research/curation/file-role/load-graph/index contracts; `docs/metadata.md`, `docs/config.md`,
  `docs/diagnostics.md`
- **Consumers:** F28 starter/later rules; F03 `lint`/fix integration; F04 config catalog validation; F05
  metadata/coverage; F29–F36 formatter/providers; M4 LSP diagnostics/actions; maintainers/docs/CI/traceability

## 1. Purpose

Implement Zilant’s lint engine layer: an additive metadata-backed provider-`lint`
rule catalog interface; capability-declared rules scheduled fast-local or
project-aware; deterministic, cancellable execution over immutable syntax,
profile, index, and type context; M3-D11 suppression with non-suppressible
infrastructure diagnostics; the shared conflict-aware safe/unsafe fix pipeline;
and integration with existing `lint` CLI, `[lint]` config, shared diagnostics,
JSON/SARIF, docs/coverage tooling, fixtures, fuzzing, and benchmarks. F27 ships
**no production starter rule behavior**; F28 owns the 12 rules and their
metadata/docs. F27 does not implement other providers/parsers, formatter
layout, or LSP transport/actions.

## 2. Locked inputs and constraints

- **Scope/sequencing (M3-D1, M3-D3):** M3 is headless; M4 is full LSP. F27 precedes F28 in a separate PR.
  Engine APIs accept immutable snapshots and `context.Context`, expose structured diagnostics/fix actions, and
  are reusable by M4 without redesign.
- **Provider boundary (M3-D5, M3-D12):** provider `lint` owns configurable rule diagnostics plus
  non-configurable infrastructure diagnostics. `syntax` (including `mruby/unsupported-syntax`), `rbs`,
  `types`, `config`, `asset`, and `hlsl` keep their providers. Lint never duplicates/re-emits them, parses
  files directly, scans the SDK, or executes project code.
- **Catalog/config (F04, F05, M3-D4–D5):** embedded metadata registry/overlays preserve existing IDs
  (`correctness/duplicate-hash-key`, `correctness/duplicate-method-definition`, `correctness/unused-local`,
  `mruby/missing-stdlib-api`, `dragonruby/tier-restricted-api`, `dragonruby/deprecated-api`); F28 adds six
  configurable IDs. Every rule declares options schema, fix safety, capabilities, docs, default severity, and
  preset. Only configurable provider-`lint` `kind=rule` IDs are accepted in `[lint.rules]`; other providers
  and lint infrastructure codes fail with provider/kind-appropriate `config/unknown-rule`. Config schema v1
  and metadata schema v1 stay compatible; metadata fields/entries are additive.
- **Suppression (M3-D11):** exact Ruby-comment forms: `# zilant:disable <rule-id>[, ...] [-- <reason>]`,
  `# zilant:enable <rule-id>[, ...]`, `# zilant:disable-line <rule-id>[, ...] [-- <reason>]`,
  `# zilant:disable-next-line <rule-id>[, ...] [-- <reason>]`. Exact comma-separated provider-`lint` IDs
  only; no wildcards/categories/bare/`all`. Reason is ignored for matching and preserved verbatim. Only
  configurable provider-`lint` findings are suppressible; formatter preserves directives verbatim;
  RBS/HLSL/config never interpret them. Unknown IDs/malformed recognized directives emit non-suppressible
  provider-`lint` `lint/unknown-suppression-rule`/`lint/invalid-suppression`.
- **Fixes (M3-D13, F03-R8):** shared conflict-aware pipeline: deterministic ordering, no overlapping edits per
  pass, reparse validation, bounded passes, loop detection, no layout fixes. CLI `--fix` applies safe fixes
  only; `--unsafe-fixes` (requires `--fix`) opts into unsafe; LSP exposes labeled actions with no auto-apply.
  Invalid syntax/loop is a tool bug (rejected, offending file intact, exit `2`).
- **CLI preservation (F03, M3-D21):** existing `lint` command/flags/formats (`text|json|sarif`),
  `--provider`/`--rule`/`--exclude-rule`, `--fail-on`, `--fix`/`--unsafe-fixes`, targets/stdin, exit codes,
  filter semantics, JSON schemaVersion 1, SARIF 2.1.0, ordering/dedup, and summaries are unchanged; no new
  commands/flags/schema versions. Filters run after config/severity/suppression and only narrow
  reporting/exit.
- **Offline/performance/quality (M3-D19–D22):** stdlib-first pure Go, no new
  deps/cgo/WASM/network/execution/SDK reads; cooperative cancellation, no wall-clock timeouts; deterministic
  outputs/limits; ~1,000-line Ruby lint <150 ms under existing benchmark policy; M0–M2 gates green; synthetic
  MIT or verified-permissive manifested fixtures; fuzz/golden/property/benchmark/docs/traceability required;
  shipped IDs/options/grammar/fix safety stable.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Catalog metadata/interface | Additive metadata-v1 fields (`kind`, `capabilities`, `fixSafety`, `docsPath`, option `default`), catalog records, provider/kind-aware config adapter, validation, two infra entries, existing-ID checks |
| Rule engine | Rule interface, immutable context, fast-local/project-aware scheduler over F19/F18/F07/F14/F15 interfaces, cancellation, ordering/dedup, limits, option defaults |
| Suppression | Comment-token recognizer/parser for four forms, region/line/next-line semantics, reason preservation, filtering, infra diagnostics, formatter recognizer |
| Fix pipeline | Conflict-aware safe/unsafe orchestrator (extending `internal/fix` compatibly), deterministic resolution, bounds/loop hashes, Ruby/profile reparse, atomic writes, metadata safety, LSP action model |
| CLI/config integration | Default analyzer wiring lint engine beside providers; `[lint]` preset/rules/options/severity; sorting/JSON/SARIF/text/filters/fail-on/exit/fix counts/remaining-only; stdin fix rejection |
| Coverage/docs tooling | `cmd/zilant-tool lint-coverage --check` deterministic report/gate; authoring template; docs sync |
| Fixtures/goldens/fuzz/benchmarks | `testdata/fixtures/f27/` MIT fixtures+manifest; goldens; suppression/fix fuzz; property/determinism/cancellation/race; benchmarks/baselines |

## 4. Functional requirements

### F27-R1 Scope, ownership, and package layering

- F27 owns catalog metadata/interface, engine/scheduler, suppression, infra diagnostics, fix
  orchestration/safety, CLI/config integration, coverage, and F27 gates. F28 owns all 12 production rules,
  their ranges/messages/fixes/metadata/docs/fixtures. F27 fixtures may use unregistered test-only rules.
- F27 does **not** own: starter rules (F28); other providers/parsers (F03–F19, F32–F36); formatter
  layout/directive rewriting (F29–F31); index/load-graph construction (F18–F19); curation data (F17); LSP
  transport/actions (M4); new commands/flags/config keys/schema versions.
- Dependencies flow via injected interfaces: `diag`/`encoding`/parser read models, F04 config snapshot,
  F05/F17 metadata queries, F07 profile, F14 availability, optional F15 env queries, F18/F19 immutable
  snapshots. No globals/caches/CLI imports; reuse shared diagnostic and F03 fix-write helpers.
- **Acceptance:** boundary/import tests prove no production rules, parsers, SDK scans, formatter transforms,
  or LSP transports; test rules absent from shipped metadata; M0–M2 gates unchanged.

### F27-R2 Rule catalog metadata, interfaces, and coverage tooling

- Define immutable catalog records for every provider-`lint` entry: ID, namespace, kind
  (`rule|infrastructure`), title, summary, default severity, preset, options schema with defaults/constraints,
  fix safety (`none|safe|unsafe`), required capabilities, docs anchor, stability metadata,
  provenance/reviewer. Add `kind`, `capabilities`, `fixSafety`, `docsPath`, and option `default` additively to
  metadata schema v1 with strict validation, canonical JSON, overlays, pack hashing, and coverage; legacy
  non-lint entries stay valid.
- Interfaces separate configurable rule IDs, non-configurable lint infra IDs, and other providers.
  `[lint.rules]` injection exposes only configurable provider-`lint` `kind=rule` IDs/options/default severity;
  configuring infra or any `syntax`/`rbs`/`types`/`config`/`asset`/`hlsl` ID emits `config/unknown-rule` with
  kind/provider non-configurable text. `mruby/unsupported-syntax` remains provider `syntax`, never duplicated.
- Add metadata entries for non-configurable `lint/unknown-suppression-rule` and `lint/invalid-suppression`:
  provider `lint`, kind `infrastructure`, severity `error`, no preset/options/fixes, non-suppressible, fixed
  severity, available to CLI filters/SARIF/docs. Preserve existing 6 lint IDs; F28 adds 6 new IDs and updates
  values (including the recorded `correctness/duplicate-method-definition` severity correction). Validation
  rejects bad ID grammar, duplicates, unknown capabilities/presets/severities/fix-safety, invalid option
  defaults, missing docs anchors, and fix safety inconsistent with emitted fixes.
- Define authoring/checklist contract (rationale, examples, counterexamples/false-positive cases,
  options/defaults, severity/preset, capabilities, metadata prerequisites, fix safety/golden rules,
  versioning, provenance). Extend `cmd/zilant-tool` with `lint-coverage --check` producing/validating per-rule
  catalog/docs/options/capabilities/fix-safety/metadata-authority/fixture/negative-case coverage offline and
  wire into docs.
- **Acceptance:** catalog/validator/generator tests cover additive fields, defaults, existing/infra entries,
  rejection messages, ID stability, coverage failures, canonical pack/hash determinism; F04 tests accept only
  configurable provider-`lint` rules.

### F27-R3 Rule engine, capability contexts, scheduling, determinism, and limits

- Rule interface: descriptor, option decoding with catalog defaults (F04 validates schema), required
  capabilities, check callback over immutable `Context`. Capabilities: `ast` (M1 parse/tree/positions/source),
  `comments` (M1 comment tokens/directives), `project-symbols` (F19 queries), `load-graph` (F18/F19
  role/load-graph), `rbs-types` (immutable F15 env/type queries when built), `metadata-profile` (F07
  profile/tier + F05/F14/F17 queries). Engine validates declarations at registration. Rules never parse files,
  read filesystem/SDK/network, mutate shared state, or recreate provider diagnostics.
- Fast-local rules need only local capabilities (`ast`, `comments`, local metadata/profile) and run per file
  after parse+directive analysis; project-aware rules requiring `project-symbols`/`load-graph`/`rbs-types`
  run after the F19 immutable snapshot (CLI fresh per invocation; M4 updates in memory). Unavailable/partial
  context (e.g. type env not built with `[rbs] type-diagnostics=off`, missing projection, parse-failed
  construct) skips silently for that file/scope; rules skip dynamic/unknown data themselves.
- Engine checks `context.Context` before files/rules/expensive queries and returns cancellation errors without
  partial machine output; no wall-clock timeouts/global state. Documented deterministic per-file/total caps
  reuse M1/encoding limits. Normalize, deduplicate exact duplicates, and sort per F03 (`path`, range,
  provider, code, severity, message) independent of scheduling, across explicit/dir/multi-root/stdin targets
  and future LSP partial views. Default analyzer composes providers and lint engine; lint never suppresses,
  alters, or duplicates other diagnostics; `--provider lint` selects lint via the shared registry.
- **Acceptance:** fixture-rule tests prove local/project scheduling, capability gate/absence paths,
  unknown/dynamic silence, cancellation, ordering/dedup/limits, partial-AST safety, no direct file/SDK
  access, no duplicate provider diagnostics, stdin/dir/multi-root behavior, race-free repeats.

### F27-R4 Inline suppression grammar, semantics, and infrastructure diagnostics

- Recognize only from M1 Ruby line-comment tokens—never inside strings/heredocs/regexps/percent
  literals/`__END__`/non-Ruby; invalid UTF-8 yields none. Directive-like means content after `#` plus optional
  leading spaces begins exact lowercase `zilant:`. Exact case-sensitive grammar:
  `zilant:disable <rule-id>[, ...] [-- <reason>]`, `zilant:enable <rule-id>[, ...]`,
  `zilant:disable-line <rule-id>[, ...] [-- <reason>]`,
  `zilant:disable-next-line <rule-id>[, ...] [-- <reason>]`.
- IDs are exact comma-separated configurable provider-`lint` rule IDs with optional spaces around IDs/commas;
  no wildcard/glob/category/`all`/bare/empty lists. Only disable forms allow non-empty `-- <reason>`; reason
  is ignored for matching and preserved verbatim. Duplicate IDs in one list count once. Unsupported verbs,
  malformed list/syntax, missing/empty IDs, wildcards/categories, or malformed reasons emit non-suppressible
  `lint/invalid-suppression` at the directive token range; IDs not naming a configurable provider-`lint` rule
  (unknown, other provider, infra) emit `lint/unknown-suppression-rule` at the ID token range (with
  kind/provider text for known non-lint IDs). Mixed valid/unknown lists apply valid IDs; wholly malformed
  directives apply nothing.
- Semantics are deterministic, file-local, keyed by diagnostic start line: `disable-line` suppresses listed
  rules starting on the directive line; `disable-next-line` on the next physical line (none at EOF); `disable`
  starts region suppression on the directive line through the line before the next matching `enable` (enable
  line unsuppressed; unmatched disable runs to EOF; unmatched enable no-op; repeated disable/enable
  sets/clears). Only configurable provider-`lint` findings are suppressible; infra and all other providers
  never are; exact-ID matching only. Suppressed findings vanish from output, summaries, fix candidates, and
  exit evaluation. Ordinary comments untouched; RBS/HLSL/config directive-shaped text never interpreted by
  lint.
- Provide a shared read-only recognizer/spec helper for formatter consumers; formatter preserves matching
  comment/directive text verbatim (no rewrite/delete/reflow). CLI/future LSP behavior is identical,
  independent of `preset = "none"`/`[lint.rules]`; CLI filters narrow reported infra diagnostics/exit only,
  never directive processing/suppression.
- **Acceptance:** table/property/fuzz tests cover all forms, line/region/EOF/trailing-comment boundaries,
  multiple IDs, preserved reasons, mixed valid/unknown, all malformed/unknown cases with stable codes/ranges,
  no suppression of other providers/infra, strings/heredocs/non-Ruby, CRLF/BOM/tabs/Unicode, formatter
  verbatim preservation, config/preset/filter invariance.

### F27-R5 Conflict-aware fix pipeline and safety enforcement

- Extend/reuse shared orchestrator for diagnostics carrying fixes (`applicability: safe|unsafe`, title,
  path/range/newText edits) with identical CLI/M4 behavior. Metadata `fixSafety` matches emitted
  applicability: `none` emits none; `safe` only safe; `unsafe` only unsafe unless both are explicitly
  declared/validated; metadata-gated unsafe fixes require authoritative exact replacement/compatible-shape
  evidence from F17/profile data, never guessed.
- Per pass: collect eligible fixes on current contents (safe always; unsafe only with CLI `--unsafe-fixes` or
  explicit LSP action), sort deterministically (path, range, code, message, edit order), reject
  empty/invalid/out-of-target edits and edits overlapping within a fix or an accepted fix in the pass (first
  accepted wins deterministically; rejected conflicts recorded/not applied; never partially corrupt files),
  apply accepted edits, validate. Reparse edited Ruby with resolved M1 profile/options rejecting new syntax
  or encoding failures; preserve comments/directives (formatter owns layout; fixes never reformat untouched code)
  and declared postconditions. Failed validation or repeated content hash/pass bound is a tool bug: reject
  offending write, report internal error stderr, exit `2`, leave offending file intact; validated independent
  fixes may proceed only when independent per F03. Bounded loop default 5 passes (hard cap <=20; no config
  key) until no fixes; `fixesApplied` counts applied diagnostic fixes (not passes). Reanalyze and output only
  remaining diagnostics; exit uses remaining vs threshold. Writes atomic where practical, preserve
  permissions/BOM/line endings, touch only targets, never config/SDK/outside-target files; stdin fix misuse
  remains usage error; `--fix` with JSON/SARIF/quiet preserves F03 shapes.
- Expose structured fix actions (applicability/title/edits) with safe/unsafe labels for M4; document/encode
  servers never auto-apply. F27 adds no unreachable-code deletion, unused-local/parameter removal, or
  API-contract semantic rewrites; F28 owns its approved safe fix/optional metadata-gated unsafe fix.
- **Acceptance:** unit/golden/property tests cover safe/unsafe/missing-fix gating,
  overlap/multi-edit/cross-file conflicts, first-wins determinism, independent-fix survival,
  invalid-edit/reparse/loop tool-bug exit `2` with intact files, atomic/permissions/BOM/CRLF behavior, pass
  bounds, `fixesApplied`/remaining-only counts, JSON/SARIF/quiet, stdin rejection, no layout edits; fix-edit
  fuzz invariants pass.

### F27-R6 Configuration, presets, options, and CLI integration

- Resolve effective `[lint]` per scope from F04 snapshots: `preset = "recommended"` (default) enables
  metadata-`recommended` rules; `preset = "none"` disables preset membership (including recommended) unless
  explicit `[lint.rules]` entry enables a rule; opt-in rules (`preset: "none"`) run only with explicit
  non-`off` entry; explicit `"off"` disables; explicit severity overrides default; omitted severity uses
  default; options/defaults validated by F04 against catalog schema; unknown IDs/options/keys/types/ranges
  remain fatal config errors. `[lint]` never disables non-lint providers, parse/encoding diagnostics, or lint
  infra diagnostics.
- Wire default analyzer to run enabled providers/rules through existing `lint` flow:
  targets/dirs/globs/stdin/multi-root scopes, filters, `--fail-on`, formats, quiet/verbose/color,
  `--fix`/`--unsafe-fixes`, exit `2 > 1 > 0`. Suppression precedes filters/threshold/exit/fix collection;
  filters narrow reporting/exit; remaining diagnostics determine summary/exit. Provider-`lint` diagnostics
  keep code/provider/severity/range/message/fix through text/JSON/SARIF; SARIF metadata uses catalog
  title/summary/help URI/provider. No new commands/flags/schema versions; F27 test rules never appear in
  default output.
- **Acceptance:** config/CLI tests/goldens cover presets recommended/none, opt-in/explicit enable/disable,
  severity mapping, option defaults/validation, unknown/non-configurable rejection (all providers + infra),
  scopes/injection, filters/fail-on/exit, stdin, mixed-provider output, suppression-before-filter/fix,
  remaining-only/`fixesApplied`, text/JSON/SARIF invariants, stdout purity; no new flags/commands/schema
  drift.

### F27-R7 Diagnostic model, ranges, messages, sorting, and provider boundaries

- Lint diagnostics use shared `diag.Diagnostic`: provider `lint`, stable rule/infra code, configured severity
  (`off` excludes rule), half-open 1-based Unicode code-point ranges mapped to byte offsets via F09/F03
  encoding rules (BOM/CRLF/tabs/astral/invalid UTF-8), optional related locations/fix, plain single-line
  deterministic messages without ANSI/raw source dumps/secrets/locale/host data. Rule authors define stable
  primary ranges (offending construct/key/value/range); infra points at directive/ID token. Engine normalizes,
  dedupes exact duplicates, and sorts identically before rendering.
- Provider ownership stays disjoint: lint consumes other providers’ data/interfaces but never converts
  parse/type failures into lint findings or emits duplicate/overlapping diagnostics; dynamic/unknown data is
  silent. Lint emits no code outside provider `lint`.
- **Acceptance:** range/sort/dedup/sanitization tests across CRLF/BOM/tabs/Unicode/astral/invalid UTF-8,
  infra vs rule diagnostics, mixed-provider CLI output, JSON/SARIF goldens, provider-code assertions.

### F27-R8 Quality gates: fixtures, goldens, fuzz, property, performance, compatibility

- Add `testdata/fixtures/f27/` MIT synthetic fixtures + manifest for engine test rules, all suppression
  forms/errors, fix conflicts/loops/reparse failures, BOM/CRLF/Unicode, scopes/index contexts, CLI
  integration; imported excerpts require per-file verified license/manifest/NOTICE/provenance; never copy SDK
  content.
- Deterministic goldens for catalog/coverage, suppression diagnostics, fix outcomes/CLI JSON/SARIF/text,
  metadata pack/hash updates; property tests for idempotence/no-loop/conflicts/reparse/ordering; fuzz targets
  for directive parsing/suppression and fix edit validation/application (5s bounded Linux amd64 required-CI
  smoke, seed regression all platforms, crash/hang/timeout failure, no SDK/network);
  race/determinism/cancellation tests.
- Benchmarks/baselines under existing policy (20% median ns/bytes/allocs, same runner/Go provenance) for
  engine overhead, suppression, fix orchestration, ~1,000-line Ruby lint verifying DESIGN §1.8 <150 ms;
  document baseline setup/provisional promotion; keep APIs M4-ready (immutable, cancellable, no persistent
  cache). Preserve M0–M2 contracts/goldens; check additive metadata/config/CLI/JSON/SARIF compatibility per
  M3-D21.
- **Acceptance:** all gates offline/deterministic/cross-platform in required CI;
  manifests/licensing/provenance valid; benchmark evidence recorded; compatibility checklist and M0–M2 gates
  pass; no SDK/network/dependency changes.

### F27-R9 Documentation, coverage, and traceability

- Document architecture/APIs/capabilities/scheduling/cancellation/limits, catalog fields/authoring/coverage,
  suppression grammar/semantics/infra codes, fix pipeline/safety/conflicts/loops/formatter authority,
  provider/config/filter precedence, unchanged CLI/JSON/SARIF behavior, and M4 reuse in `docs/diagnostics.md`
  and `docs/lint-rules.md`; update `docs/cli.md`, `docs/config.md`, `docs/metadata.md`,
  `docs/ci.md`/verification commands, and `AGENTS.md` state.
- Maintain deterministic `lint-coverage --check` reports and F27/M3 traceability evidence (R-IDs/decisions,
  commands, review loop, fixture/license/provenance, benchmarks) for
  `docs/requirements/milestone-3-traceability.md`; doc/catalog conformance tests check IDs/options/presets/fix
  safety; update DESIGN/requirements only for approved changes (M3-D22).
- **Acceptance:** docs synchronized with behavior; traceability reproducible offline; coverage gate catches
  missing docs/metadata/options/capabilities/fixtures.

## 5. Dependencies and interfaces

- **F03:** `lint` flags/formats/exits/filters/fail-on/quiet/color/stdin/write-safety/fix-error
  contracts—consumed unchanged.
- **F04/F05/F17:** effective `[lint]` snapshot + injected catalog validation; metadata
  registry/overlay/pack/schema/hash/query APIs and additive fields; curated data read-only.
- **F06/F07/F14:** canonical IDs/scopes, resolved profile/tier, embedded availability/signature metadata; no
  duplicate resolution/SDK scans.
- **F11/F13–F15:** fixed provider diagnostics/environment interfaces; lint receives parsed
  syntax/comments/optional type env and never duplicates/suppresses them.
- **F16–F19:** facts/curation, file roles/load graph, immutable index snapshots/query interfaces; CLI fresh
  snapshot; M4 reuses with in-memory updates.
- **F28:** registers 12 rules via F27 interfaces and populates metadata/docs/fixtures; F27 lands first.
- **F29–F31:** formatter preserves directives verbatim via shared recognizer; fixes never own layout;
  recommended flow fix then format.
- **M4:** reuses engine/fix-action/snapshot APIs for LSP diagnostics/actions; no server auto-apply.

## 6. Acceptance criteria

- Catalog additive fields/interface, infra entries, docs/coverage gate, provider/kind-aware config rejection,
  existing-ID preservation implemented/tested; F04 rejects non-configurable providers/kinds.
- Engine implements capability scheduling, local/project-aware execution over immutable snapshots,
  cancellation/limits/ordering/dedup, unknown/dynamic silence, no direct parse/SDK access; fixture rules prove
  paths only.
- Suppression implements exactly four M3-D11 forms/semantics, reason preservation, lint-only suppression,
  non-suppressible infra diagnostics, non-Ruby non-interpretation, formatter verbatim preservation.
- Fix pipeline enforces safe/unsafe metadata/gating, deterministic conflict-free passes, reparse validation,
  bounded loops, tool-bug exit `2` with intact files, atomic writes, safe-only CLI default/`--unsafe-fixes`
  opt-in/remaining-only reporting, no layout edits; fix tests/fuzz pass.
- Existing CLI `lint` supports providers/presets/rules/options/severities/filters/formats/exits/stdin/fixes
  without new commands/flags/schema versions; output schemas compatible.
- Fixtures/licenses/provenance, goldens, fuzz, property/race/cancellation, benchmarks/baselines (M3-D20),
  docs/traceability/coverage gates complete; M0–M2 and compatibility checks pass.

## 7. Out of scope

- Production implementations/messages/fixes/docs for the 12 starter rules (F28).
- Syntax/RBS/type/config/asset/HLSL parsers/analyzers/providers (F03–F19, F32–F36);
  parser/profile/unsupported-syntax ownership.
- Formatter layout/IR/wrapping/quote/comment rewriting (F29–F31).
- LSP transport/lifecycle/diagnostics delivery/code-action protocol/editor integrations (M4); server
  auto-apply.
- New CLI commands/flags/aliases/completion, config tables/keys/defaults, JSON/SARIF schema versions,
  dependencies, cgo/WASM/vendoring, runtime metadata/config fetching, SDK scanning, project/engine execution.
- Persistent CLI cache, cross-file semantic rewrites, layout/style lint rules, RuboCop
  compatibility/`.rubocop.yml`.

## 8. Resolved planning decisions applied

| Decision | Application in F27 |
|---|---|
| M3-D1 | Headless engine/catalog/suppression/fixes with immutable snapshot/cancellation/fix-action APIs reusable by M4; no LSP delivery. |
| M3-D3 | F27 precedes F28 in separate PR; owns engine/catalog/suppression/fixes/CLI integration, not production rules. |
| M3-D4 | Rules consume authoritative F17 metadata; no hand-coded facts; silent/deferred when authority missing. |
| M3-D5 | Preserve existing lint IDs/provider boundaries; infra codes; catalog ready for 12 rules; no layout rules/provider duplication. |
| M3-D6 | Formatter preserves directives/comments verbatim; layout stays formatter-owned; fixes never reformat. |
| M3-D9/M3-D10 | Project rules consume F18/F19 immutable snapshots/load graph; CLI fresh snapshot; no runtime load simulation/persistent cache. |
| M3-D11 | Exact four suppression forms/Ruby-only/lint-rule-only/reason preservation/non-suppressible infra/formatter verbatim. |
| M3-D12 | Capability declarations, local/project scheduling, cancellation/determinism/dedup, shared CLI/LSP engine, unknown/dynamic silence. |
| M3-D13 | Conflict-aware safe/unsafe pipeline, reparse/loop validation, safe-only CLI/`--unsafe-fixes`, LSP labels/no auto-apply, no guessed/layout fixes. |
| M3-D19 | Stdlib-first pure-Go internal implementation; no new deps/cgo/WASM/network/execution. |
| M3-D20 | MIT/verified fixtures+manifests, goldens/property/fuzz/race/cancellation, benchmarks/baselines and DESIGN §1.8 target. |
| M3-D21 | Additive metadata fields/entries; unchanged config v1/CLI/JSON/SARIF/provider/rule-ID contracts; no renames; M0–M2 green. |
| M3-D22 | Docs sync (`diagnostics`/`lint-rules`/`cli`/`config`/`metadata`/`ci`/`AGENTS.md`), deterministic coverage report, traceability/sign-off support. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F27 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F27 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; this requirement's implementation has not started; implementation sign-off and acceptance evidence will be recorded in `docs/requirements/milestone-3-traceability.md` when implementation lands.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 metadata inventory captured 2027-01-01; rule catalog/registry gaps M3-GAP-015/016/025 (new lint/infra/HLSL/config/asset entries, F27 additive fields, duplicate-method severity correction) are F17/F28 metadata prerequisites; engine/suppression/fix scope unchanged.
