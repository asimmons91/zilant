# F14 — mRuby Core Profile, Signature Packs, and Metadata Joins

- **Status:** Approved (user sign-off 2026-12-31; Milestone 2 planning
  decisions M2-D1–M2-D22 recorded in
  `docs/requirements/milestone-2-decisions.md`)
- **Milestone:** 2 — RBS, mRuby core profile, and conservative type checking
- **Type:** Profile/signature metadata foundation (versioned
  `mruby-core-profile` inventory/availability, typed `rbs` metadata section,
  curated/embedded RBS signature packs, canonical metadata joins, maintainer-only
  extraction/generation/check/coverage tooling)
- **Design references:** `docs/DESIGN.md` §§1.8, 3.4, 3.5, 3.7, 5.3, 7.6–7.7
- **Inputs:** Milestone 2 decisions M2-D1–M2-D22; pinned facts in
  `docs/research/f14/mruby-core-profile-facts.md` and `source-manifest.yaml`;
  F01 `03-language-and-parser.md` (F01-LANG-25..29) and
  `08-rbs-and-types.md` (F01-RBS-10/11); F05 metadata schema/generator/overlay/
  rule contracts; F07 engine resolution/profile selection; F08 reference
  reconstruction/provenance; F13 RBS parser/declaration model; F02 build/
  license/policy/CI contracts
- **Consumers:** F15 (type environment/checker load profile availability,
  signature packs, and joins through embedded read APIs), F03/F04/F05
  (metadata/rules/config/coverage/diagnostics), F27+ (completion/lint
  unavailable-API rules later), future engine profiles/releases, maintainers,
  release/license compliance

## 1. Purpose

Define and implement Zilant’s versioned **`mruby-core-profile`** and
bundled-signature layer: maintainer-only extraction of core classes/modules/
constants/methods and availability (`available`/`absent`/`uncertain`) with
provenance from the reconstructed patched mRuby reference; typed replacement of
the placeholder metadata `rbs` section; curated/adapted embedded RBS signature
packs for available mRuby core and DragonRuby API entities; canonical metadata
joins/aliases; deterministic coverage/provenance reports; and validation/
generation/check tooling.

F14 owns profile/signature data, metadata schema/content, joins, and
maintainer tooling. It does **not** implement the RBS parser/dialect (F13), the
type environment/type checker/CLI analysis (F15), lint rules including
unavailable-API lint (F27), LSP/completion features, runtime SDK inspection/
probing, or engine execution.

## 2. Locked inputs and constraints

- **Scope/sequencing (M2-D1/M2-D2):** F14 follows F13 and precedes F15 in
  separate PRs. F14 consumes F13’s RBS parser/declaration model for signature
  validation and supplies embedded profile/signature/join data to F15.
- **Pinned reference inputs (M2-D3/M2-D10, F08, research/f14):** upstream
  `mruby/mruby` `3.0.0` at commit
  `0f45836b5954accf508f333f932741b925214471` (archive/source-tree hashes in
  `docs/research/f14/source-manifest.yaml`) plus DragonRuby 7.25 patches
  `dragonruby-mruby-1..10.patch` in order with hashes/order verified and
  recorded; maintainer reconstruction uses M1’s external-workspace normalized
  patch procedure (patch 7 duplicate-hunk handling recorded) and produces the
  recorded patched tree digest. No SDK patch/source/binary/sample/docs content
  is committed. Upstream default gembox (37 gems including bin tools) and
  pinned mRuby 3.0.0 source/mrbgems/presym/headers are the strongest static
  baseline, but the SDK ships no DragonRuby `build_config.rb`/gembox/linked-gem
  manifest; exact DragonRuby gem availability is not proven merely by upstream
  defaults.
- **Availability truthfulness (M2-D10/M2-D11):** every discovered core/profile
  entity has `available`, `absent`, or `uncertain` with per-entity provenance/
  evidence (source file/line, mrbgem/presym/patch references, optional reference
  enumeration/build evidence, review provenance). Never guess:
  - `available` requires positive evidence in the reconstructed patched
    reference (unconditional core source/precompiled definitions and/or
    maintainer reference-build/gembox enumeration or reviewed
    OSS-DragonRuby-runtime evidence for build-config-dependent APIs);
  - `absent` requires definitive absence evidence (e.g., no Ruby-level `Data`
    class/gem/patched addition and no target usage for mRuby 3.0.0/7.25);
  - everything not proven available/absent is `uncertain` (e.g., optional gems
    whose DragonRuby inclusion is not provable from shipped evidence, including
    `Struct` until confirmed by the F14 reference/curation process).
  Optional engine probes/reconciliation are maintainer-only, explicitly
  approved, never required CI/authority; probe reports may inform reviewed
  evidence updates but never silently promote statuses. `absent`/`uncertain`
  APIs must not be guessed as present in bundled signatures/default completion/
  type checking; unavailable-API lint is deferred to F27.
- **Coverage bar (M2-D12):** every `available` core class/module/interface-
  relevant declaration must have an RBS declaration; every discovered available
  core method/constant/member must be either signed (curated RBS signature) or
  explicitly marked `untyped`/deferred with rationale; every DragonRuby metadata
  API entity must be joined to a signature or explicitly `untyped`/deferred
  with rationale. No silent omissions/fabricated signatures/guessed arity/
  keyword/type/enum facts. Canonical entity/contract IDs and aliases connect
  profile entries, signature declarations/methods, and metadata; CI cross-
  validates names/owners/kinds/availability/duplicates/dangling references.
- **Signature licensing/curation (M2-D13, F01-RBS-10/11):** curate Zilant-owned
  RBS signature packs derived from the patched mRuby reference, DragonRuby
  metadata/OSS facts, and upstream RBS 4.4.1 `core/` used only as a type
  reference and filtered/adapted to mRuby 3.0.0 + patches. Elect BSD-2-Clause
  for RBS-derived material with BSDL/copyright attribution; preserve MIT
  provenance for mRuby/DragonRuby OSS-derived facts and fixture/notice entries.
  Do not bundle CRuby 4.1-only APIs/overloads or upstream `core/`/`stdlib/`
  wholesale; no SDK/prose/sample copying.
- **Metadata/signature storage (M2-D8/M2-D9):** replace the placeholder
  `rbs` metadata map with typed additive metadata schema-version-1 sections
  (metadata schema version stays `1` per F05). Store bundled signature source/
  packs separately from the core metadata pack as canonical embedded assets
  with deterministic content hashes/provenance/manifests; runtime reads only
  compiled/embedded data—no runtime disk reads, SDK scans, network, or external
  pack loading. No YAML dependency; canonical JSON metadata/overlays and
  canonical RBS source/manifests only.
- **No execution/static-only (F01/F02, M2 constraints):** no DragonRuby/engine/
  project/SDK/Ruby execution in required CI/tests/runtime; maintainer reference
  extraction may use documented upstream mRuby build prerequisites only outside
  required CI/checkout; no binary reverse engineering/sample copying/EULA reads/
  secrets/network in shipped tooling.
- **No new dependencies/cgo/WASM:** stdlib-first pure Go; use F13 parser for
  signature validation; no Ruby/RBS/Prism/C runtime; no new metadata YAML/
  signature dependency/vendoring.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Typed metadata `rbs` section | F05 schema/types/validator/canonical JSON/content-hash/overlay/pack updates replacing placeholder maps: inline dialect metadata, core profile identity/version/mRuby/patches/provenance/availability inventory/coverage, signature-pack references/hashes/layers/attribution, join hooks/mappings, deterministic coverage/gaps |
| `mruby-core-profile` inventory | Versioned deterministic profile data for `mruby-3.0.0`/patched reference/DragonRuby 7.25: entities with canonical IDs/kinds/availability `available`/`absent`/`uncertain`/provenance (files/lines/presym/gem/patch/review), discovered core classes/modules/constants/methods, patch-changed APIs, coverage summaries, validation rules |
| Embedded RBS signature packs | Maintained curated/adapted RBS source packs + strict JSON manifests under `internal/rbssigs/` embedded via `go:embed`: separate core and DragonRuby API layers for bundled profile, canonical ordering/hashes, attribution/provenance, F13-valid declarations, runtime loader APIs (immutable, no disk/network) |
| Metadata joins/aliases | Canonical ID/alias/join schema + data mapping metadata API entities/owners/contracts and core profile entries to RBS declarations/members/signatures; instance `#`/singleton `.`/module-function dual mapping; validation for dangling/duplicate/ambiguous/CRuby-only/unavailable leaks; deterministic join coverage report |
| Signature curation/overlay workflow | Curated strict JSON/RBS pack source + reviewed overlays for signatures/availability/joins/rationales; default explicit `untyped`/deferred coverage for generated metadata rows; no fabricated details; attribution/NOTICE updates |
| Maintainer extraction/generation/check tooling | `zilant-tool`/maintainer-only commands extending F08 reference workspace workflow: pinned source/patch verification, static core/gem/method/presym extraction, optional reference-build enumeration, optional engine probe reconciliation report, deterministic coverage/report generation, signature-pack canonicalization/check, explicit `--write`/`--check`/cleanup; fake/local-fixture tests; no required CI/SDK/network/Ruby |
| Coverage reports/docs | Deterministic versioned machine-readable coverage report (e.g. `docs/rbs-coverage.json`) and docs: availability counts, declarations/methods signed/untyped/deferred/missing, patch-changed APIs, uncertain items, join coverage, pack sizes/hashes/attribution, provenance/runbooks; metadata/config/contributing/NOTICE updates |
| Tests/fixtures | Synthetic MIT fake reference/extraction/profile/pack/join fixtures (available/absent/uncertain, patch drift, hash/order mismatch, ambiguous joins, untyped/deferred), F13 signature validation, embedded-loader no-filesystem/no-network tests, metadata schema/canonical/hash/coverage tests, race/determinism/offline/policy tests |

## 4. Functional requirements

### F14-R1 Scope, ownership boundary, and source-of-truth contracts

- F14 owns: `mruby-core-profile` identity/extraction/availability/provenance;
  typed `rbs` metadata schema/data/overlays; curated/embedded RBS signature
  packs and manifests; metadata join/alias data/validation; signature curation
  policy/rationale markers; maintainer extraction/generation/check/coverage
  tooling and reports; licensing/provenance/NOTICE for derived signatures.
- F14 does **not** implement: RBS parser/tree/AST/inline dialect (F13);
  type environment construction, profile availability filtering during type
  checking, inference/compatibility/checker, or CLI lint/fmt wiring (F15);
  lint rules including unavailable-API/missing-API diagnostics (F27);
  LSP/completion/hover/signature help (F20+); runtime SDK/file discovery (F07);
  engine/config/workspace resolution (F04/F06/F07); metadata generator mechanics
  beyond typed `rbs` section/rule integration (F05).
- Source of truth split: committed typed metadata pack (with typed `rbs`
  section) and embedded signature packs/manifests are runtime authorities;
  `docs/research/f14/` and coverage reports are derived facts/audit artifacts;
  maintainer workspaces/SDK/reference builds are external inputs never consulted
  at runtime or required CI. F13 parser validates signatures; F15 consumes
  loaded immutable profile/signature/join models without re-extracting or
  guessing.
- **Acceptance:** boundary/interface tests/docs show F15 loads embedded F14
  data/F13-parsed signatures only; no runtime SDK/reference scan, no external
  pack/env override, no type checker/lint rule in F14; metadata schema/pack
  validation and generator round-trip/determinism tests pass.

### F14-R2 Typed metadata `rbs` schema, validation, canonicalization, and rules

- Replace F05 placeholder `rbs` map fields (`inlineRbs`, `coreProfile`,
  `joinHooks`, provenance/reviewer) with strongly typed schema-v1 structs/
  validators/canonical encoders while keeping `metadataSchemaVersion: 1` and
  preserving other sections. Required semantic content:
  - **inline dialect metadata:** enabled-by-default inline RBS v1 identity/
    version, base/extension provenance references, feature/diagnostic profile
    links without duplicating F13 spec table facts in runtime code;
  - **core profile:** stable profile ID/version (e.g.
    `mruby-core-profile`/`dragonruby-7.25` linkage), mRuby base version,
    DragonRuby patch series identity/provenance hash references, source pins,
    availability inventory entries grouped by kind (`class`, `module`,
    `constant`, instance method, singleton/class method, module function where
    applicable) with canonical IDs/aliases, `status` enum
    `available|absent|uncertain`, evidence/provenance/reviewer, optional
    signature/declaration join references, patch-sensitivity/notes, and
    coverage summary;
  - **signature packs:** pack ID/version, schema version, engine profile ID/
    release, layer IDs (`core`, `dragonruby`), ordered source files/content
    hashes, canonical combined hash, embedded-asset reference, attribution/
    license/provenance, coverage counts, optional capability/feature flags;
  - **joins:** canonical join/mapping schema and reviewed rows/references
    linking metadata API entities/owners/contracts, core profile entries,
    signature declaration/method IDs/aliases, and availability status with
    provenance/reviewer; deterministic coverage summary.
- Validation must reject unknown fields, duplicate keys/IDs, invalid enums/
  kinds, dangling profile/pack/entity/signature/join references, missing
  required provenance/attribution, conflicting pack hashes/profile IDs, duplicate
  declaration/member keys or aliases, ambiguous owner/entity mappings, and
  availability/signature contradictions (e.g. available entity absent from the
  profile inventory, signature for a mismatched profile, absent/uncertain entity
  claimed available). Validation errors are deterministic, actionable, and
  never require SDK/reference/runtime files. F05 generator compiles typed
  fields into canonical packs and recomputes content hashes deterministically;
  F14 updates overlays/schema/docs/tests and any F05 coverage counts.
- F13 adds provider-`rbs` parser/inline rule entries; F15 adds `types/*` rules
  and any F15-specific coverage/rules; F14 ensures metadata schema/registry can
  represent them and validates all rules (provider non-`lint` non-configurable
  semantics preserved). No YAML or runtime metadata overlays.
- **Acceptance:** schema/unknown-field/duplicate/dangling/conflict/enum/ID/
  alias/provenance tests with synthetic packs; canonical JSON byte-identical
  repeat generation and `--check`; metadata generator tests run without SDK
  (synthetic fixtures) and with fake-SDK/offline paths; existing F05 tests/
  coverage/docs updated; no YAML/new metadata dependencies.

### F14-R3 `mruby-core-profile` inventory and availability derivation

- Generate and commit a versioned `mruby-core-profile` inventory for the
  bundled DragonRuby 7.25 target (mRuby 3.0.0 + ten patches) derived from the
  reconstructed patched reference. Inventory includes:
  - discovered core classes/modules (from core `src/*.c` + `mrblib/*.rb` and
    patched/referenced gems per evidence) with canonical names/namespaces/IDs/
    provenance; core constants/variables where applicable; instance/singleton/
    module-function methods with canonical owner/key, source provenance
    (file/line/presym/mrbgem/patch references), and normalized method identity
    (target `#`/`.`/module-function dual semantics);
  - availability status per entity according to M2-D11 evidence rules:
    `available` only with positive evidence in reconstructed patched reference
    (unconditional core definitions and/or reference-build/gembox enumeration/
    reviewed OSS runtime evidence for build-config-dependent gems);
    `absent` only with definitive absence evidence; otherwise `uncertain` with
    explicit reason/notes. Upstream default gembox composition and pinned
    source facts are inputs/evidence, not proof of DragonRuby custom build
    configuration; `Data`/`Struct` and optional gem classes/methods must follow
    evidence/confirmation (e.g. `Data` candidate absent for 7.25; `Struct`
    candidate remains conditional/uncertain until confirmed via F14 reference
    process/curated evidence);
  - patch-changed core APIs and uncertainty list; entities discovered only via
    gembox/headers/presym but without callable evidence marked appropriately
    (do not invent methods from mention/comments);
  - deterministic summary/coverage model (counts by kind/status, available
    coverage, missing declarations/signatures, uncertain list, provenance
    hashes, profile ID/version/engine release).
- Extraction is deterministic and source-grounded: no guessed availability from
  filenames/docs prose/directory presence alone; macro/conditional/helper-
  generated/parser-presym registrations identified with conservative evidence or
  flagged uncertain; duplicate registrations/aliases normalized/deduped by
  canonical identity with provenance retained for review; profile IDs/names
  match F05/F07 profile `dragonruby-7.25`.
- F14 maintains the profile refresh lifecycle: future DragonRuby/mRuby versions
  add versioned profile data and packs through the maintainer extraction/
  review/check workflow; existing profile data not silently mutated; no
  hardcoded profile-availability facts in shipped F15 code (consume embedded
  metadata/packs).
- **Acceptance:** synthetic extraction fixtures cover source/presym/gem/
  conditional/macro/alias/uncertain/absent cases, patch/hash drift, duplicate
  normalization; committed 7.25 profile validates against schema/meta/pack/
  joins; coverage checks fail on missing availability/provenance/kind/status or
  ungrounded available claims; runtime profile selection uses F14 data with no
  source/SDK inspection.

### F14-R4 Curated/bundled RBS signature packs and embedded delivery

- Maintain curated RBS signature sources for bundled profiles under an embedded
  pack layout (e.g. `internal/rbssigs/packs/<profile>/<layer>/...` with strict
  JSON `manifest.json`):
  - **core layer:** Zilant-owned signatures for `available` mRuby core classes/
    modules/constants/methods per profile; adapted from upstream RBS 4.4.1
    `core/` only as filtered to mRuby 3.0.0+patches with attribution; no
    CRuby-only classes/methods/overloads; each available class/module has an
    RBS declaration and each available discovered method is signed or explicit
    `untyped`/deferred marker/rationale; missing/uncertain APIs do not appear as
    available declarations;
  - **dragonruby layer:** Zilant-owned signatures for bundled DragonRuby API
    entities/owners/classes/modules (derived from metadata APIs/contracts/OSS
    facts and curated review, not SDK prose/sample copying); all API entities
    joined or explicit `untyped`/deferred; generated partial rows (1,849/1,856
    at baseline) must not gain invented arity/types—use explicit conservative
    `untyped`/deferred markers/rationales where reliable contracts are absent;
    curated entries (e.g. 7 curated/33 arity baseline) retain reviewed
    signatures/provenance;
  - **manifest/pack format:** strict JSON manifest (schema version, pack ID/
    version, engine profile/release, layer list/order, ordered source file
    paths, per-file SHA-256, canonical combined content hash, F13 parser/
    schema versions, attribution/copyright/license, availability/join/coverage
    counts, provenance/reviewer); RBS source files are canonical ordering/UTF-8/
    LF/no generated-at-runtime edits; all declarations parse with F13 parser and
    match profile/join data; files referenced exactly once and all source files
    manifested.
- Runtime delivery: `go:embed`/compiled embedded data only; immutable loader
  APIs keyed by profile ID/layer return parsed/validated read-only profile/
  signature/join views or clear typed load errors; no runtime disk reads,
  environment/config path overrides, network, SDK/upstream access, or external
  pack loading. Loading/using packs must not mutate embedded bytes or share
  mutable maps; concurrent readers safe. Future profiles/releases add packs/
  metadata through reviewed PRs; missing/unknown profile pack fails clearly
  without inventing signatures.
- Maintainer generator/check (stdlib-only pure Go) canonicalizes ordering/
  formatting/manifest/hashes deterministically; verifies F13 parse,
  declaration/method/class coverage, metadata joins, licensing/attribution,
  size budget/forbidden content, and `--check` drift. Default check/report-only;
  explicit `--write` updates reviewed committed packs/manifests/reports; no
  auto-commit/push/network. Required CI runs offline checks with no SDK/Ruby.
- **Acceptance:** synthetic multi-layer pack fixtures validate parse/canonical
  ordering/hash/duplicate/dangling/profile/layer/attribution/coverage errors;
  committed 7.25 packs satisfy schema/F13-parse/join/coverage/notice checks;
  runtime loader tests use embedded data with filesystem/network disabled and
  prove immutability/no disk reads/no env override; no CRuby 4.1 APIs leak.

### F14-R5 Metadata joins, canonical IDs/aliases, and signature coverage

- Define canonical join identity/rules for F14 profile/signatures and F05
  metadata:
  - class/module/interface/type names resolve to canonical namespace IDs;
    instance methods use `Owner#method`, singleton/class methods `Owner.method`,
    module-function dual methods map both canonical forms/alias to one
    declaration with explicit visibility/kinds, constants use documented
    owner/kind ID scheme; aliases (`alias`/`alias_method`/class-module aliases)
    resolve to canonical targets rather than creating silent duplicate entities;
  - metadata API entities (owners/method IDs, contracts, kinds/tiers/existing
    aliases if any) map to profile entities and signature declaration/member
    IDs; DragonRuby owners without existing entity-kind rows derive class/module
    declarations/ownership joins from owner IDs plus curated reviewed overlays;
  - every join row records source/target IDs/kinds, availability/signature
    status, provenance/reviewer; deterministic sorted output.
- Cross-validation gates:
  - every signature declaration/member maps to a valid profile entity and/or
    metadata entity per layer; no signature for `absent`/`uncertain` as
    available; no available class/module/method missing required declaration/
    signature or explicit untyped/deferred marker; no metadata entity missing
    join/signature/deferred; no dangling/duplicate/ambiguous/colliding IDs/
    aliases; no owner-kind/namespace mismatches; no CRuby-only/upstream-only
    entities in available/bundled layers;
  - patch-changed core APIs and curated metadata entities cross-checked;
    coverage reports include total/covered/missing counts by kind/status and
    signature category (`signed`, `untyped`, `deferred`), uncertain/absent
    lists, join failures, pack hashes/provenance.
- Curated signature/availability/join updates go through reviewed strict JSON/
  RBS overlays/source and maintainer checks; no runtime mutation of metadata or
  packs; no silent shadowing/overwrites. Metadata generator/pack canonical
  hashes update deterministically with reviewed changes.
- **Acceptance:** unit/schema/fixture tests cover valid/invalid joins, aliases,
  duplicate/ambiguous/dangling/absent-available contradictions, module-function
  dual mapping, owner/constant IDs, unavailable/uncertain leakage, missing
  signature/deferred coverage; coverage gate fails on each category and passes
  committed 7.25 profile; reports deterministic/versioned/machine-readable.

### F14-R6 Maintainer extraction, reference workflow, optional probe, and reports

- Extend maintainer-only M1 reference workflow/tooling (never shipped in
  `zilant`, no required CI/network/SDK/Ruby):
  - explicit `--sdk`/`--workdir`/`--check`/`--write`/cleanup behavior consistent
    with F08: fetch/verify pinned upstream mRuby 3.0.0 archive/commit/tree
    hashes, read local SDK `docs/oss/mruby` patches read-only, verify patch
    names/hashes/order and apply normalized external copy, record patched tree
    digest/provenance;
  - static extraction from patched source/mrbgems/mrblib/presym/headers/patch
    evidence into deterministic candidate core profile/availability/provenance
    reports; when documented host prerequisites (Git/C toolchain/upstream mruby
    build dependency) are available, optional reference-build enumeration/
    harness verifies actual compiled classes/modules/methods/gembox availability;
    unavailable prerequisites report actionable status and never break required
    CI; no DragonRuby/project/engine execution;
  - optional engine probe/reconciliation only maintainer-controlled/approved,
    outside required CI, no SDK/license-key/EULA reads, output sanitized/derived
    only; probe results are advisory reports reconciled through reviewed
    profile/signature updates, never runtime authority;
  - signature-pack/coverage generator/check commands produce/verify canonical
    pack files/manifests/metadata overlay/pack contributions/coverage reports
    deterministically (sorted IDs, no timestamps/host paths/temp workspace
    leakage); explicit `--write` only; `--check` detects drift with local
    reference/without writing; no auto-commit/push/upload.
- Commit only derived facts/provenance/curated overlays/packs/reports; never
  SDK patches/source/binaries/samples/docs or reference trees. Required CI
  validates committed data with fake/local fixtures and offline checks only;
  optional maintainer workflow documented in `docs/contributing.md`/
  `docs/rbs.md` runbook with exact host prerequisites/commands.
- **Acceptance:** fake-runner/fixture tests cover hash/patch-order/drift/
  prerequisite/optional-build-skip/cleanup/`--write` vs `--check`/sanitized
  report behaviors; deterministic generation check; policy/license/offline
  tests prove no required-CI SDK/network/Ruby/upstream/SDK content access.

### F14-R7 Coverage reports, versioning, licensing, and documentation

- Produce deterministic versioned machine-readable coverage report (schema
  version 1, e.g. `docs/rbs-coverage.json`) plus human docs/reference:
  profile/engine/mRuby/patch provenance IDs/hashes; availability counts
  (available/absent/uncertain by kind); declaration/signature coverage
  (classes/modules declared, methods signed/untyped/deferred/missing); patch-
  changed API list; uncertain/absent/CRuby-excluded items; DragonRuby metadata
  join/signature coverage; aggregated pack sizes/hashes/attribution; generated/
  curated provenance. Report is deterministic (no timestamps/host paths) and
  checked by generator/check/CI for drift; coverage gaps above mandatory bars
  fail checks, remaining curated gaps explicit/reported.
- Maintain NOTICE/license attribution for embedded signatures/packs/fixtures:
  RBS-derived BSD-2-Clause/copyright/BSDL notice, MIT/rbs-inline and mRuby/
  DragonRuby OSS provenance, fixture manifests/attribution; dependency/license
  policy checks pass offline; no upstream source/SDK content copied.
- Documentation: `docs/rbs.md` (or dedicated metadata/RBS docs) describing
  `mruby-core-profile`, availability semantics/provenance, typed `rbs` metadata
  schema, pack format/manifest/embedding/loading, join/alias rules, coverage/
  reports, curation/overlay workflow, refresh/versioning lifecycle, maintainer
  extraction/check/probe runbooks, and F15 consumption interfaces; update
  `docs/metadata.md`, `docs/metadata-coverage.json` linkage, `docs/config.md`
  (metadata fields only), `docs/contributing.md`, `docs/diagnostics.md` rule/
  provider boundary as needed, `docs/research/f14/` derived facts/pins.
- Versioning/evolution: profile/pack/manifest/metadata schema versions explicit;
  future profiles/releases additive/reviewed; no automatic upstream tracking;
  breaking layout/format changes require version bump; F15/runtime loaders
  reject unknown incompatible versions clearly.
- **Acceptance:** report schema/determinism/check/coverage-gap tests; license/
  NOTICE/policy/manifest checks; docs/links/runbook review; committed 7.25
  profile/packs/report validate offline; F14→F15 load/integration smoke fixtures
  prove immutable embedded consumption with no source/SDK access.

## 5. Non-functional requirements

- **Determinism/offline:** metadata/packs/manifests/coverage/provenance outputs
  byte-deterministic; no host paths/timestamps/map order/temp leakage in
  committed artifacts; required CI/tests run offline without SDK/Ruby/network/
  secrets; runtime embedded loader has no filesystem/network dependencies.
- **Truthfulness/safety:** availability and signatures evidence-based, no
  guesses/fabricated types; absent/uncertain excluded from available layers;
  untrusted inputs validated strictly; no execution/engine probe/runtime SDK
  scanning in shipped binary.
- **Performance/memory:** embedded packs load once/are immutable/concurrent-
  reader safe; no quadratic join/coverage validation on normal sizes; pack size
  documented/controlled within repository/CI budgets; no runtime parsing of
  external metadata.
- **Maintainability/evolution:** strong typed metadata/schema/validator/
  canonical generator; reviewed overlay/pack workflow; explicit profile/pack/
  report versions; docs/runbooks/NOTICE synchronized; future profiles addable
  without feature-code hardcoding; no new dependencies/YAML/cgo/WASM/vendoring.

## 6. Dependencies and interfaces

- **F01:** RBS/core profile/signature/licensing decisions F01-RBS-10/11,
  F01-LANG-25..29, OSS/API/docs/sample authority/precedence and fixture policy.
- **F02:** build/license/NOTICE/policy/CI/tooling/fixture/offline contracts;
  maintainer tooling conventions and fake-runner patterns.
- **F03/F04/F05:** CLI provider/rule/filter/SARIF metadata; config
  `[rbs]`/non-configurable provider boundary; metadata schema-v1 typing/
  validation/generator/canonical JSON/hash/overlay/rule registry; F14/F15
  updates coordinated with F05 docs/tests.
- **F06/F07:** canonical workspace/profile IDs; F07 resolves engine profile/
  release/tier/version-sensitive context; F14 pack/profile lookup keys use F07/
  F05 profile IDs; F14 does not reimplement resolution/discovery.
- **F08:** pinned mRuby reconstruction/patch verification/provenance/external-
  workspace workflow and fixture licensing patterns; F14 extends maintainer
  reference tooling/flows without committing SDK/reference content.
- **F13:** RBS parser/declaration model/enum/type/method-type/annotation
  validation and diagnostics; F14 signature packs must parse/validate via F13;
  F14 does not implement parser/dialect.
- **F15:** consumes typed `rbs` metadata/profile availability/signature packs/
  join models via embedded read APIs for immutable type environment/type
  checking/CLI; F15 owns type semantics/inference/checker and `types/*` rules;
  F14 does not type-check or emit lint/type diagnostics.
- **F27+:** future unavailable-API lint/completion/hover consume availability/
  signatures/joins; F14 supplies data/flags, no lint rules.
- **F14 does not preempt:** RBS parser/inline dialect (F13), type checker/CLI
  (F15), unavailable-API lint/LSP/completion (F20+/F27), runtime SDK discovery
  (F07), config/workspace rules (F04/F06), metadata generator ownership (F05).

## 7. Acceptance criteria

- Scope/ownership boundaries implemented/tested; no RBS parser/type checker/
  lint rule/runtime SDK probing in F14; no new dependencies/YAML/cgo/WASM.
- Typed metadata `rbs` schema/validator/canonical JSON/content hash/overlays/
  pack integration implemented; schema tests cover valid/invalid/conflict/
  dangling/provenance cases; existing F05 gates/pack generator deterministic.
- `mruby-core-profile` extraction/inventory/availability/provenance/coverage
  implemented/tested with synthetic + committed 7.25 data; `available`/`absent`/
  `uncertain` evidence rules enforced; Data/Struct/gem uncertainty handled
  conservatively; patch-changed/uncertain/missing coverage reported.
- Embedded curated core/DragonRuby RBS signature packs/manifests/loader
  implemented; F13 parse validation; available core classes declared/methods
  signed or explicit untyped/deferred; DragonRuby entities joined/signed or
  explicit untyped/deferred; canonical IDs/aliases/joins validated; no CRuby 4.1
  leaks; no runtime disk/network/external pack reads; immutable/race-safe.
- Maintainer reference/extraction/probe-reconciliation/signature-pack/coverage
  tooling implemented in maintainer-only tools with explicit-write/check/
  cleanup/provenance and fake-fixture offline tests; no required-CI SDK/Ruby/
  network execution; no SDK content committed.
- Deterministic coverage report/NOTICE/licensing/docs/runbooks complete;
  offline policy/license/fixture/CI gates pass; F14→F15 embedded load smoke
  verified; user review/sign-off recorded before F15 begins.

## 8. Out of scope

- RBS 4.4.1 parser/inline dialect/extraction/fixtures/fuzz/goldens (F13).
- Type environment/merging/resolution, conservative inference/compatibility/
  checker, `types` diagnostics, CLI lint/fmt `.rbs`/inline/type wiring,
  combined performance envelope (F15).
- Lint rules including F27 unavailable-API/missing-API; completion/hover/
  signature help/LSP features; formatter transforms; load graph/semantic
  indexing/incremental caches.
- Runtime SDK discovery/inspection/probing/execution; fetching upstream/RBS/
  tools at runtime; external/custom signature packs or disk loading; YAML
  metadata parsing; committing SDK patches/source/binaries/samples/docs or
  upstream RBS `core/`/`stdlib/` wholesale; CRuby 4.1 signature bundles.

## 9. Resolved planning decisions applied

| Decision | Application in F14 |
|---|---|
| M2-D1/D2 | F14 is the second sequential M2 requirement: `mruby-core-profile`, signature packs, joins, extraction/check tooling; no parser/type-checker logic. |
| M2-D3 | `docs/research/f14/` pinned reconstruction/gembox/Struct-Data/metadata baseline facts drive profile and pack requirements. |
| M2-D8 | Replace placeholder `rbs` metadata maps with typed additive schema-v1 sections/types/validation/canonical hashing/overlays; no YAML/external runtime packs. |
| M2-D9 | Separate embedded canonical RBS signature packs with deterministic hashes/coverage/provenance and no runtime disk reads/network. |
| M2-D10/M2-D11 | Extend M1 maintainer reference tooling; availability `available`/`absent`/`uncertain` with source/build/curated provenance; never guess; optional approved probe reconciles only. |
| M2-D12 | 100% available core class/module declarations and signed-or-explicit-untyped/deferred methods; DragonRuby metadata entities signed-or-deferred; joins validate canonical IDs/aliases; no fabricated signatures. |
| M2-D13 | BSD-2-Clause election/attribution, filtered/adapted upstream RBS type reference, no CRuby 4.1/wholesale upstream/SDK content, NOTICE/fixture compliance. |
| M2-D14 | Consumes F13 parser/declaration model and F05 metadata without M1 breaking changes or duplicated parser logic. |
| M2-D16/M2-D17 | Data supplies only `available` curated signatures for F15 checking; absent/uncertain remain unknown/unavailable; no lint/type diagnostics in F14. |
| M2-D20/M2-D21 | Synthetic MIT fixtures/excerpt attribution; offline deterministic gates/tests; maintainer reference/probe never required CI. |
| M2-D22 | Deterministic versioned coverage/provenance reports and traceability/sign-off support analogous to Milestone 1. |

## 10. Review status

- **Approved by user:** 2026-12-31
- **Review decisions resolved:** 2026-12-31 (no additional F14 review questions
  raised; Milestone 2 planning decisions M2-D1–M2-D22 applied).
- **Status:** F14 detailed requirements approved; all review questions resolved
  and recorded. Milestone 2 detailed requirements (F13–F15) are complete and
  signed off; F14 implementation complete and merged (PR #7); final
  Milestone 2 implementation sign-off recorded 2027-01-01.
