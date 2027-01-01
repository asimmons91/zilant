# F17 — Metadata Contract Curation and Coverage

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis/formatting layer (metadata/contract foundation)
- **Type:** Metadata/schema/curation foundation (additive metadata schema-v1 fields/overlays, canonical embedded JSON pack updates, provenance/validation/coverage/goldens/check tooling;
  maintainer-only generation where needed)
- **Design references:** `docs/DESIGN.md` §§1.8, 2.1–2.7, 3.4, 4.3, 5.3–5.4, 7.5–7.7
- **Inputs:** M3 planning decisions M3-D1–M3-D22; F16 fact-pin artifacts captured under `docs/research/m3/` (`metadata-contract-inventory.md`, `provider-facts.md`, `gap-register.md`,
  `source-manifest.yaml`; fold-in 2027-01-01, gaps M3-GAP-007..019); F01 research decisions (`docs/research/f01/00`–`09`, `source-manifest.yaml`); F05 metadata
  schema/generator/loader/overlay/canonical JSON/coverage contracts; F14 typed `rbs` section, `mruby-core-profile` availability/evidence, joins, and signature packs; F13/F15 provider rule metadata
  patterns; committed `internal/metadata/packs/dragonruby-7.25.json`, `internal/metadata/overlays/`, `docs/metadata.md`, `docs/metadata-coverage.json`; F03/F04 metadata rule registry/config/filter
  contracts; F06/F07 profile/scope selection; F27–F36 consumer needs.
- **Consumers:** F18/F19 (metadata/role/join queries), F27–F28 lint engine/starter rules, F32 runtime config provider, F33 asset path provider, F34–F36 HLSL parser/analyzer/formatter, F03 CLI
  filters/SARIF/doctor/version, F04 config rule validation, F06 layout/roles, F07 profile/tier resolution, F20+ future LSP, maintainers/CI/release/traceability.

## 1. Purpose

Define and implement consumer-driven **additive metadata schema-version-1 curation** required by the locked Milestone 3 rules and providers. F17 inventories and extends the committed F05/F14 metadata
with authoritative structured contracts, tier/lifecycle/availability evidence, asset-role annotations, and HLSL/config facts using existing canonical embedded JSON pack/overlay/generator/
loader/coverage patterns.

F17 owns metadata data/schema/validation/coverage/provenance and its check tooling. It does **not** implement lint rules or providers, parsers/formatters, load graph/indexing, runtime SDK scanning, or
diagnostics. Consumers emit only from authoritative metadata and remain silent on partial/unknown/dynamic cases; F17 supplies the fields/query/gating data that make that possible.

## 2. Locked inputs and constraints

- **Consumer-driven additive curation only (M3-D4/M3-D21):** F16's inventory and gap register drive the exact additions. Add only fields/overlays required by locked M3 rules and providers; reuse
  existing F05/F14 data where authoritative; do not proactively curate unrelated APIs. Metadata schema version stays `1`; evolution is strictly additive. No breaking renames/removals of existing
  fields, sections, rule IDs, contract IDs, schema/field IDs, or aliases. New fields/overlays must have explicit defaults/unknown/nullable semantics and schemas/validators; a future incompatible shape
  requires a new metadata schema major, not an F17 change.
- **Canonical embedded JSON only:** overlays/schema/generated packs are strict JSON (UTF-8, no duplicate keys/unknown fields/wrong types) via existing F05 strict decoder; no YAML parser/dependency.
  Canonical packs are generated, committed, `go:embed`-loaded immutable read models/query APIs; runtime never loads external packs, reads SDK/disk, or accesses network. No hand-edited generated packs;
  all changes flow through committed overlays + generator/check patterns. Maintainer-only generation may read a local licensed SDK where existing structural extraction requires it; public CI validates
  committed packs/overlays/goldens/coverage deterministically offline with synthetic fixtures and no SDK/network/secrets.
- **Authoritative-only facts and silence on unknown:** never invent arity, parameter/key names, types, enum values, ranges, defaults, tier status, deprecation/removal, mRuby availability, asset roles,
  or HLSL/config facts. Preserve explicit `partial`/`unknown`/`uncertain`/`unverified`/`absent` states. Locked M3 rules/providers must emit only when metadata is authoritative for the pinned profile
  and stay silent on partial/unknown/dynamic cases; if no authoritative evidence exists for a locked rule in the pinned profile, it ships silent/deferred rather than heuristic. No hand-coded API
  facts in rule/provider implementations; all facts come through typed metadata query APIs.
- **Required status/confidence semantics (existing F05/F14 models):**
  - callable contracts: `exact` (extracted from Ruby `def`), `curated`, `partial`, `unknown` per contract and per field where applicable;
  - hash/tuple/array schemas: stable schema/field IDs, required/optional, types/allowed values/enums/ranges/defaults, aliases/deprecated keys, `additional_keys` =
    `allowed`/`forbidden`/`unknown` (default `unknown`); only closed (`forbidden`) schemas produce unknown-key diagnostics;
  - enum/value domains: closed only when explicitly documented or source-enforced; otherwise `unknown` (no invalid-value diagnostics);
  - tiers: `allowed`/`denied`/`uncertain` per capability/API/config key; only definitive `denied` for known tier produces tier diagnostics;
  - lifecycle: separate deprecated/removed status with exact profile/version and evidence; exact-profile gating only (no guessed version ranges);
  - mRuby availability: `available`/`absent`/`uncertain` with source/evidence provenance; only definitively `absent` supports missing-stdlib diagnostics;
  - asset annotations: `confirmed`/`curated`/`partial`/`unverified`; only `confirmed`/`curated` activate missing-asset diagnostics/authoritative completion; `partial`/`unverified` are informational hints only. Existing committed F05 baseline forms remain compatible and are never rejected/dropped: top-level `api.assetAnnotations` legacy `status: "authoritative"` is accepted as a compatibility alias normalized to canonical `confirmed`; statusless entity-level `api.entities[].annotations` and embedded statusless callable/hash/tuple contract parameter/field role maps (`assetKind`/`direction`/`resolver`, e.g. `DR.read_file.contract.parameters[0]`) are accepted as legacy forms and projected through a reviewed F17 migration to canonical status (`confirmed` for the four committed baseline roles unless evidence requires otherwise) preserving provenance/reviewer. Migration canonicalizes one annotation per canonical role keyed by owner/contract/field ID + target + kind/direction/resolver, merges/deduplicates duplicate legacy representations with precedence top-level explicit status > entity-level annotation > embedded contract field (unioning compatible provenance/reviewer/notes and recording legacy source aliases), and sends conflicting role definitions to validation/review error instead of silently choosing one; explicit field-level `symbolsAllowed: true` from any legacy representation (e.g. entity-level `GTK::Outputs#sprites`) is preserved even when a higher-precedence form omits it, absent `symbolsAllowed` defaults `false`, conflicting explicit boolean values are validation/review errors, and legacy absent `valuePolicy`/profile/version migrate to canonical `static-literal`/committed `dragonruby-7.25` profile defaults with explicit reviewed provenance. New statusless annotations must supply explicit canonical status. Generated/read models normalize all legacy forms to deduplicated canonical statuses with compatibility tests, and F33 consumes normalized annotations only;
  - HLSL/config: existing `confirmed`/`observed`/`uncertain`/`denied`, `complete`/`partial` coverage, key statuses/defaults/provenance preserved; no promotion without evidence.
- **No breaking change to existing IDs:** explicitly preserve all existing metadata rule IDs (including the six pre-M3 lint IDs and syntax/rbs/types entries), existing contract/schema/field IDs,
  config/asset/HLSL/layout IDs, aliases, and profile IDs. Additive updates to packs/overlays/hashes/coverage/goldens are permitted and expected; new rule entries owned by F27–F36 are added additively
  by those requirements using F17's validated schema/registry patterns, never renaming/removing earlier IDs.
- **Provenance/licensing:** every curated entry/field carries source citation(s) (`$SDK/...` path/line or public URL+revision/access date), reviewer, status/confidence, and original concise
  summary/notes where applicable; no SDK docs prose/examples/samples/assets/binaries/EULA/license keys copied or embedded; only derived facts/statuses/original summaries/provenance text and optional
  public help URIs (never fetched at runtime). Canonical JSON/provenance audit metadata only.
- **Static/pure-Go/offline/no dependencies (M3-D19):** stdlib-first pure Go; no new dependencies/cgo/WASM/vendoring; no runtime/project/engine/SDK execution, network, or telemetry;
  deterministic/cross-platform outputs; immutable concurrent-safe reads; M0–M2 metadata/golden/loader/config tests remain passing.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Additive schema-v1 contract/fact fields | Typed schema/Go structs/validators/canonical encoders for callable contracts (positional/keyword/arity/rest/block/overlays/variants/defaults), closed hash/key/tuple/enum/range schemas, tier availability updates, deprecated/removed lifecycle, mRuby absence evidence joins, asset-role annotations (`confirmed`/`curated`/`partial`/`unverified`), and HLSL/config facts needed by M3 providers; additive under `metadataSchemaVersion: 1` |
| Curated overlays and canonical pack updates | Reviewed committed strict-JSON overlay updates under `internal/metadata/overlays/` plus regenerated canonical `internal/metadata/packs/dragonruby-7.25.json` content/hash updates; existing IDs/aliases preserved; all entries carry provenance/reviewer/status/confidence; no hand-edited generated pack |
| Immutable query/read APIs | Typed metadata query APIs/read models for callable contracts, hash/tuple/enum schemas/fields, tier/lifecycle/availability, asset annotations, HLSL/config facts, joins/RBS links, and status/confidence gating; deterministic, concurrency-safe, profile-keyed; no runtime external lookup |
| Validation and schema gates | Cross-reference/duplicate/ID/enum/range/closed-schema/status/provenance/contradiction validation (dangling contract/rule/config/asset/HLSL/RBS join targets; closed-schema syntax; enum/range legality; status/confidence consistency; preservation of existing IDs/aliases); deterministic actionable errors; additive schema compatibility tests |
| Coverage reports | Deterministic versioned machine-readable coverage (`docs/metadata-coverage.json` plus pack `coverage`) for callable contract statuses, hash/tuple/enum/field coverage, closed vs unknown domains, tier definitive/uncertain coverage, lifecycle coverage, mRuby availability/absence evidence, asset annotation counts by kind/direction/resolver/status/entity/stale/unannotated candidates, HLSL/config fact coverage/provenance, rule/contract ID preservation; no timestamps/host paths |
| Goldens/check tooling/fixtures | Canonical pack golden snapshots/checks, provenance/closed-schema/ID-preservation/coverage drift checks extending existing F05/F14 generator/loader/coverage tooling; synthetic MIT `testdata/fixtures/f17/` fixtures for valid/invalid schema/overlay/coverage/query/gating cases with manifest; offline required CI checks without SDK/network |
| Documentation/traceability | Updates to `docs/metadata.md`, `docs/metadata-coverage.json` summary/docs, `docs/diagnostics.md` catalog notes, `docs/config.md`/`docs/ci.md` as needed, F16 fact/gap fold-in references, consumer gating/query guide, traceability/sign-off support; no new shipped CLI command/flag/schema version |

## 4. Functional requirements

### F17-R1 Scope, ownership, layering, and compatibility boundary

- F17 owns metadata schema-v1 additive fields/overlays/packs/validation/query APIs/coverage/provenance/goldens/check tooling for the M3 contract/fact domains in §2–§3. It consumes F16 inventory/gap
  register and F05/F14 metadata mechanics; it does not implement parsers, RBS/type checking, load graph/index, lint rules/engine, formatters, config/asset/HLSL providers, diagnostics, CLI behavior, or
  LSP features.
- Maintain package layering consistent with F05/F14: strict JSON/schema/ID/validation/types → generator/overlay compilation (maintainer-only where SDK input is needed) → embedded loader/query read
  models; no CLI/LSP imports into metadata packages, no mutable globals, no hand-coded facts in consumers.
- Enforce additive compatibility: existing schema-v1 fields/sections/rule IDs/contract IDs/schema IDs/aliases/config/asset/HLSL/layout/profile IDs remain valid and unchanged in meaning; new fields
  must be optional/defaulted/unknown for older consumers; regeneration updates canonical hash/goldens/coverage deterministically.
- **Acceptance:** boundary/API tests prove providers/rules consume metadata query APIs and no hand-coded API facts; existing F05/F14 pack/schema/golden/loader/config/M1/M2 tests pass after additive
  changes; ID-preservation diff/check proves no rename/removal; no runtime logic beyond metadata load/query in F17; no new CLI/LSP behavior or metadata schema major.

### F17-R2 Callable contracts and closed hash/key/tuple/enum/range schemas

- Extend schema-v1 callable contracts (reusing existing F05/F14 structures and joins where present) with the consumer-required fields from F16: positional required/optional parameters, rest
  positional, required/optional keyword keys, rest keyword, block parameter, arity min/max, overloads/variants and documented defaults; per-contract and per-field status/confidence
  `exact`/`curated`/`partial`/`unknown`; stable owner/entity/contract IDs, provenance/reviewer/citations; cross-validation against RBS/type joins and metadata entities.
- Extend named hash/options and tuple/array primitive schemas with stable schema/field IDs, owning/referenced entity IDs, fields with required/optional, types/allowed enum/range values, defaults,
  aliases/deprecated keys, and `additional_keys` = `allowed`/`forbidden`/`unknown` (default `unknown`); enum/value domains closed only with explicit documented/source-enforced evidence; validate
  closed schemas/enums/ranges against committed syntax and report inconsistent/malformed closed shapes as validation errors (no guessed values). Fields lacking authoritative evidence remain
  `partial`/`unknown` with explicit gaps; never infer from samples or docs headings.
- Expose immutable typed query APIs returning contracts/schemas/fields with status/confidence/provenance and deterministic lookup by canonical ID/alias/owner; consumers can determine authoritative
  arity/keyword/key-set/closed-enum state without parsing raw JSON.
- **Acceptance:** schema/validator tests cover every callable/schema/enum/range field, unknown fields/duplicates/invalid enums/ranges, closed vs unknown domains, alias/deprecated keys, dangling
  owner/field/RBS/API refs, status/confidence validity; committed pack/goldens include F16-required authoritative entries or explicit gaps; query API tests prove deterministic immutable reads; no
  fabricated arity/keys/values.

### F17-R3 Tier availability, deprecated/removed lifecycle, and mRuby availability evidence

- Update the tier capability matrix and API/config capability entries with definitive `allowed`/`denied`/`uncertain` statuses and evidence/provenance for M3 consumers; preserve existing decisions
  (e.g., shader tier gating, `hd`, Pro config keys, C-extension/Steam nuance); unknown/unproven capabilities stay `uncertain`; no inference from Pro SDKs/samples/docs mentions. Query APIs expose
  per-profile/per-tier availability and status/reviewer evidence.
- Add explicit deprecated/removed lifecycle data required by `dragonruby/deprecated-api` and `dragonruby/removed-api`: status fields, exact-profile/version applicability (introduced/deprecated/removed
  facts only when documented/source-grounded), replacement pointers only when authoritative (for future unsafe fixes), provenance/citations/reviewer; unknown lifecycle stays absent/unknown so
  consumers stay silent; version-sensitive behavior uses F07 resolved exact profile context, not invented ranges.
- Curate/add mRuby availability/absence evidence needed by `mruby/missing-stdlib-api` in coordination with F14 `mruby-core-profile` data/joins: definitive `absent` entries for CRuby stdlib APIs
  missing from the pinned mRuby/DragonRuby profile require positive absence evidence and provenance; `available`/`uncertain` never trigger missing-API diagnostics; do not contradict or duplicate F14
  availability status—reference/join it and extend only where M3 rules need explicit stdlib evidence. Add coverage counts for absent/uncertain candidates and evidence provenance.
- **Acceptance:** schema/tests validate tier/lifecycle/availability enums, provenance/reviewer requirements, exact-profile gating data, contradictions with F14/availability or existing tier decisions;
  query tests return definitive vs uncertain/unknown states; no guessed deprecation/removal/tier/absent claims; existing tier/config/availability IDs preserved.

### F17-R4 Asset-role annotations and provider facts for F32/F33/F34–F36

- Extend asset-role annotations on existing contract/field shapes per DESIGN §4.3/M3-D15: attach to method positional/keyword/rest params, overloads, hash-schema fields, tuple/array primitive slots,
  collection/element schemas (`args.outputs.sounds`, `args.outputs.sprites`/`static_*`, `args.audio[...]`), and attr-macro properties (`attr_sprite`, `attr_line`, `attr_label`, `attr_dr`) without
  altering callable structure; required fields include `assetKind`, `direction`, `resolver`, `valuePolicy`, separate boolean `symbolsAllowed` (default `false`; legacy explicit `true` preserved), profile/version, owner IDs,
  status/confidence (`confirmed`/`curated`/`partial`/`unverified`), citation, reviewer, notes after compatibility normalization of the legacy F05 baseline forms above. Model `require`/`require_relative` source resolvers
  and `outputs.shader` shader-loader annotations as metadata facts. Only `confirmed`/`curated` entries may activate F33 missing diagnostics/filtered behavior; `partial`/`unverified` remain informational;
  low coverage never changes unannotated behavior; no name/content heuristics or invented callable shapes. Curate only F16-identified gaps needed by locked F33 requirements.
- Curate/represent HLSL and config facts required by F32/F34–F36 while preserving existing F01/F05/F14 statuses/provenance: HLSL stage/entry/fixed
  interface/language/builtin/preprocessor/include/uniform/texture/toolchain/parity/wrapper facts with explicit `confirmed`/`observed`/`uncertain`/`denied` and known-unknown fields; config schema
  completeness (`complete`/`partial`), known keys/types/enums/ranges/defaults/tier/status/provenance, reviewed suggestion mappings (e.g. `devname`→`devtitle`), derived/non-settable key metadata
  (e.g. `orientation_both`), sensitivity/redaction flags for secret-like values, per-key concise hover summaries/descriptions, `ambiguous/verify` limitations, partial permissive Steam schema,
  platform metadata boundaries; asset extension/suffix classification metadata required by F33 including observed shader suffixes (`.frag.hlsl`/`.fragment.hlsl`) and metadata status/provenance. For HLSL
  metadata legacy bare diagnostic fields (e.g. `hlsl.renderTargets.overflowDiagnostic: "texture-binding-limit"`), expose a deterministic normalized canonical rule ID mapping (`texture-binding-limit`
  → `hlsl/texture-binding-limit`, and other logical names per F34/F35) through typed metadata queries while preserving the raw legacy value and provenance; consumers emit only canonical
  provider-prefixed IDs. Do not promote unverified facts or add `[hlsl]`/new config schema keys; F17 records facts, F32/F34–F36 own behavior.
- **Acceptance:** annotation schema/validation tests cover all attachment shapes, gating statuses, legal kind/direction/resolver/valuePolicy enums, boolean `symbolsAllowed`/conflict/default behavior, missing/stale owning IDs, stale docs rejection,
  provenance/reviewer, no duplicate/dangling IDs; compatibility/migration tests read the committed F05 pack/overlays (including legacy `authoritative` status, statusless entity-level annotations,
  and statusless embedded contract parameter/field role maps) and prove canonical deduplication to one annotation per role with precedence/deterministic conflict handling, normalization to
  `confirmed`/`curated`, preserved provenance, field-level merge preserving `symbolsAllowed: true` for `GTK::Outputs#sprites` and legacy default `valuePolicy`/profile/version migration, no strict-validation
  rejection, and authoritative F33 gating; coverage reports counts by kind/direction/resolver/status/entity plus unannotated path-like candidates/sample leads (advisory only); HLSL/config tests assert
  locked statuses/known unknowns preserved, required config fields (suggestion mappings, derived/non-settable keys, numeric ranges, sensitivity flags, per-key hover summaries) and asset shader-suffix
  metadata (`.frag.hlsl`/`.fragment.hlsl`) are authored in reviewed overlays and validated/present for the pinned profile; any item lacking evidence is recorded as an explicit reviewed gap that disables the
  dependent F32/F33 behavior through reviewed requirement/decision updates rather than hardcoded fallback; legacy bare HLSL diagnostic names normalize deterministically to canonical `hlsl/*` rule IDs
  (including `overflowDiagnostic`), and query APIs expose both canonical IDs and raw legacy provenance; no invented annotations/facts.

### F17-R5 Strict schema validation, canonical pack generation, loader, and query integrity

- Extend strict schema/validators (F05/F14 patterns) to validate every new/updated field/section: required fields, enums/ranges, unique/canonical IDs and aliases, duplicate/conflicting entries,
  dangling cross-references (contracts↔ entities↔RBS joins↔rules↔config↔assets↔HLSL↔tiers↔availability), closed schema/enum consistency, status/confidence/provenance/reviewer requirements,
  additive-schema compatibility, and contradiction detection (e.g., closed enum empty without evidence, asset annotation missing owner, tier/lifecycle conflict with profile applicability,
  signature/availability contradiction). Errors deterministic/actionable and never require SDK/runtime files.
- Update generator/overlay compilation and canonical JSON serialization so committed pack output is byte-identical across runs/platforms with sorted keys/arrays and recomputed content SHA-256;
  preserve existing overlay layer precedence/review rules and split-by-domain layout; no hand-edited pack. Runtime loader validates schema/content hash/provenance and exposes new data through
  immutable typed read models/query APIs (concurrent-reader safe, fail fast on corruption, no fallback/disk/SDK/network/external pack).
- **Acceptance:** schema/fixture tests cover unknown fields, duplicate keys, invalid enums/ranges, duplicate/dangling/conflicting IDs/aliases/refs, missing provenance/reviewer, closed-schema
  contradictions, additive compatibility; canonical generation/output hash determinism/`--check` tests; embedded loader tests validate committed pack, corruption fail-fast, no filesystem/network/SDK
  access, concurrent reads/race; existing F05/F14 loader/query tests pass.

### F17-R6 Coverage reports, goldens, check tooling, and offline CI

- Extend deterministic versioned machine-readable coverage reports (`docs/metadata-coverage.json` + pack `coverage`) per F05/F14/M3-D22: callable contract counts/status
  `exact`/`curated`/`partial`/`unknown`, hash/tuple/enum/field coverage, closed vs unknown domain counts, tier definitive/uncertain coverage by capability/kind, lifecycle coverage, mRuby
  availability/absence evidence counts, asset annotation counts by kind/direction/resolver/status/entity and unannotated/stale/sample-lead gaps, HLSL/config fact/provenance coverage, preserved ID
  sets, and F16 gap resolution state (covered vs explicit silent/deferred). Reports deterministic (no timestamps/host paths/map-order), versioned, and drift-checked.
- Extend committed goldens/snapshots for canonical pack content/coverage/query shapes under existing golden/update conventions; add offline `--check` coverage gates (existing `zilant-tool`/metadata
  check patterns, no new shipped CLI command) enforcing schema/canonical/provenance/ID preservation/coverage drift and conservative-gating invariants. Public CI validates committed artifacts and
  synthetic fixtures only; maintainer-only generation/regeneration remains explicit/guarded, no SDK/network/secrets/auto-commit in required CI.
- **Acceptance:** coverage schema/determinism/drift tests; goldens deterministic and explicitly updateable; synthetic MIT fixtures under `testdata/fixtures/f17` cover valid/invalid
  overlays/packs/coverage/consumer mocks with manifest and licensing validation; offline CI gates pass without SDK/network/secrets and fail on schema/ID/coverage/provenance regression; F16 evaluated
  gaps are either covered by authoritative data or explicitly recorded silent/deferred.

### F17-R7 Authoritative-gating contract for consumers, silence, and no hand-coded facts

- Define/document and test a consumer-facing gating contract: typed query results expose status/confidence/provenance and predicates/helpers (or documented field checks) for authoritative callable
  arity/kwargs/keys, closed hash-key and enum/range checks, tier `denied` checks with known tier, exact-profile deprecated/removed checks, definitive mRuby `absent` checks, asset `confirmed`/`curated`
  gating, and HLSL/config status checks. Partial/unknown/uncertain/dynamic inputs must be distinguishable from definitive positives and negatives so rules/providers always stay silent.
- Enforce no hand-coded API facts in rule/provider implementations: consumer contract tests/mocks for F27/F28/F32–F36 prove facts/tiers/lifecycle/annotations/HLSL/config data are read through
  metadata APIs and that new rule/provider code in F27+ does not embed tables copied from the pack. F17 emits no diagnostics itself; if F16 finds a locked rule lacks authoritative evidence for the
  pinned profile, its authoritative data remains absent/unknown and coverage records deliberate silent/deferred status rather than heuristic data.
- **Acceptance:** gating contract tests cover every status/confidence transition and prove unknown/partial/uncertain/dynamic yields no authoritative result; consumer mocks demonstrate typed queries
  for all M3 rule/provider domains; repository checks/tests detect hand-coded API fact tables in rule/provider code paths; F16 gaps without evidence are recorded silent/deferred; no
  diagnostics/rules/providers implemented in F17.

### F17-R8 Documentation, provenance/licensing, and traceability support

- Update `docs/metadata.md` (schema additions, overlay authoring/review, statuses/gating semantics, generator/check workflow, query APIs, coverage), `docs/metadata-coverage.json`/summary docs,
  `docs/diagnostics.md` catalog notes as needed, `docs/config.md` if rule/provenance/metadata references change, `docs/ci.md` offline checks, and consumer guides for F18/F19/F27–F36; reference F16
  artifacts/gap closure and preserve docs/links. Update `AGENTS.md` verification commands/docs per M3-D22 when implementation lands.
- Maintain SDK content boundary: original summaries/notes only, required citations/provenance/reviewer for every curated entry/field, no copied prose/examples/samples/assets/binaries/EULA/license
  keys; fixture manifest/license/NOTICE checks; release/content scans clean. Provide traceability support mapping F16 gap rows and F17 R-IDs to schema fields/overlays/tests/coverage/gates for M3
  sign-off.
- **Acceptance:** docs/schema/coverage/API synchronized and reviewed; all new curated entries have provenance/reviewer/status; content/license/fixture checks pass; F16 gap closure/silent-deferred
  mapping complete; traceability evidence recorded; no SDK content in repo/packs/binaries/CI artifacts; no new commands/flags/schema versions/dependencies.

## 5. Dependencies and interfaces

- **F16:** required inventory/gap register/fact sheets and fold-in; F17 implementation depends on reviewed F16 artifacts; approved F17 requirements remain the baseline and fact-driven changes are
  recorded as reviewed amendments before implementation; F17 must not claim facts before F16 capture.
- **F01/F02:** source facts/decisions, licensing/provenance/fixture/CI/offline policy, existing metadata/tooling conventions and stdlib-only boundary.
- **F05/F14:** metadata schema-v1 strict JSON/canonical pack/overlay/generator/embedded loader/query/validation/coverage/content-hash mechanics; F14 typed `rbs`/availability/evidence/joins/signature
  packs. F17 extends additively and preserves IDs/goldens; no duplicate metadata mechanism.
- **F03/F04:** metadata rule provider/non-configurable rule boundaries, filter/SARIF/doctor/version consumers; rule catalog interface receives new entries from owning requirements without F17
  breaking registry semantics.
- **F06/F07/F13/F15:** layout/roles/scope/profile selection, RBS/type/rule identifier alignment, environment/join consumers; F17 does not reimplement discovery/parsing/type checking.
- **F18/F19/F27–F36:** consumers of metadata query APIs, gating predicates, coverage, and contract/asset/HLSL/config facts. F17 provides data/schema/validation/query/tooling; those requirements own
  behavior, diagnostics, rules/providers/formatters, load graph/index.
- **F17 does not preempt:** load graph/file roles (F18), semantic index (F19), lint engine/rules/engine fixes (F27–F28), style spec/formatters (F29–F31/F36), runtime config/asset/HLSL
  analysis/providers (F32–F36), LSP (M4), engine/SDK resolution (F07), persistence/caches.

## 6. Acceptance criteria

- Scope/ownership/layering/additive boundary implemented and tested; no breaking schema/ID/alias/profile/rule/contract renames or removals; existing F05/F14 and M0–M2 pack/schema/golden/loader/config
  tests pass.
- Schema-v1 additive fields/validators/canonical encoders implemented for callable contracts, closed hash/key/tuple/enum/range schemas, tier availability, deprecated/removed lifecycle, mRuby absence
  evidence, asset-role annotations, and HLSL/config facts; strict validation/cross-reference/contradiction/provenance/reviewer tests cover valid/invalid cases deterministically.
- Curated overlays/canonical committed pack update via reviewed generator/overlay workflow; canonical JSON/hash/goldens deterministic; runtime embedded loader/query APIs immutable/race-safe/fail-fast
  with no external/disk/SDK/network loading; all new data accessible through typed queries.
- Required status/confidence semantics (`exact`/`curated`/`partial`/`unknown`, `allowed`/`denied`/`uncertain`, `available`/`absent`/`uncertain`, `confirmed`/`curated`/`partial`/`unverified`,
  HLSL/config statuses) enforced; only authoritative data can gate diagnostics/behavior; partial/unknown stays silent; no hand-coded facts in rules/providers; F16 evidence-less rules ship
  silent/deferred rather than heuristic.
- Existing rule IDs/contract IDs/schema/field/config/asset/HLSL/layout aliases preserved and checked; additive schema compatibility and schema-version rejection behavior preserved.
- Coverage reports/golds/`--check` gates complete and offline (no SDK/network/secrets in required CI); synthetic MIT fixtures/manifests/licenses valid; maintainer-only regeneration path
  documented/guarded; F16 gap closure and silent/deferred status recorded.
- Documentation (`docs/metadata.md`, coverage/docs/config/diagnostics/ci, consumer gating guide), provenance/licensing checks, traceability/sign-off support complete; user review/sign-off recorded.

## 7. Out of scope

- Implementing lint rules/engine/rules/catalog diagnostics/fixes (F27–F28), formatter/style spec (F29–F31/F36), runtime config parser/provider (F32), asset resolver/provider (F33), HLSL
  parser/analyzer/formatter (F34–F36), load graph/file roles (F18), semantic index/snapshots (F19), RBS/type checking (F13–F15), or LSP features (M4).
- Runtime SDK/doc scanning, network metadata fetch, external pack loading/disk reads, YAML metadata dependency, hand-editing generated packs, new schema major, breaking ID/rule/schema/field
  renames/removals, new config tables/keys (including `[hlsl]`), or new CLI commands/flags/JSON/SARIF schema versions.
- Fabricating arity/keys/enums/ranges/tiers/lifecycle/availability/annotations/HLSL/config facts; copy SDK docs prose/examples/samples/assets/binaries/EULA; engine/DXC/project execution; adding
  dependencies/cgo/WASM/vendoring.

## 8. Resolved planning decisions applied

| Decision | Application in F17 |
|---|---|
| M3-D1/D3 | F17 follows F16 and precedes F18/F19/F27–F36 implementation; metadata foundation reusable by M3/M4 without redesign. |
| M3-D2/D4 | F16 inventory/gap register drives consumer-driven additive curation; only locked M3 consumer data; authoritative-only, silent/deferred without evidence; no hand-coded facts; no runtime SDK scanning/schema breaking changes. |
| M3-D5 | Existing six pre-M3 lint rule IDs and contract IDs preserved; new M3 rule entries added additively by their owning requirements using F17 schema/registry patterns; no rename/removal. |
| M3-D6/D7/D14–D18 | Asset annotations, HLSL/config facts, and provider conservative statuses are represented/preserved with provenance; F17 supplies data/gating only, no provider/formatter/style behavior. |
| M3-D9 | F18 resolution needs/statuses consume metadata/query facts where applicable; no load rules invented in F17 beyond F16-backed data. |
| M3-D15 | Asset annotations carry `confirmed`/`curated`/`partial`/`unverified` semantics; only confirmed/curated activate missing diagnostics/completion; no heuristics/invented shapes. |
| M3-D19/D21 | Stdlib-only/pure-Go/no new dependencies; additive metadata schema-v1/ID/alias compatibility; no runtime external/SDK/network or schema major. |
| M3-D20/D22 | Deterministic canonical JSON/goldens/coverage/reproducibility/offline CI; provenance/licensing/content checks; docs/traceability/sign-off support. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F17 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F17 detailed requirements approved; all review questions resolved and recorded. F17 implementation (schemas/validators/curated overlays/canonical pack/query APIs/coverage/offline check/fixtures/goldens/docs) is captured; PR #12 code review clean after round 5; user implementation sign-off recorded 2027-01-01; ready to merge after green CI; dependent F18–F19/F27–F36 implementation has not started. Evidence is tracked in `docs/requirements/milestone-3-traceability.md`.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 metadata-contract inventory/provider facts and gap register captured 2027-01-01; additive curation scope remains F17-R2..R7 and gaps M3-GAP-007..019 stay owned by F17; legacy annotation migration/canonical HLSL ID normalization unchanged.
- **F17 implementation gaps (2027-01-01):** Curation metadata records M3-GAP-007..019 as `covered` (009, 012–019) or explicit `silent-deferred` conservative behavior (007, 008, 010, 011); no unproven facts were promoted and no approved M3 decision changed. See `docs/metadata.md` and `docs/requirements/milestone-3-traceability.md`.
