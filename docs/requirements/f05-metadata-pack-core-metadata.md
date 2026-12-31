# F05 — Metadata Pack and Core Metadata

- **Status:** Approved (user sign-off 2026-12-30; all ten review questions resolved)
- **Milestone:** 0 — Enablers and foundations
- **Type:** Engineering foundation (metadata schema/generator/loader/validation and
  initial bundled DragonRuby profile/core metadata)
- **Design references:** `docs/DESIGN.md` §§2.1–2.7, 3.4–3.5, 4.3, 4.8, 5.3, 6.3,
  7.1–7.7; approved F01/F02/F03/F04 requirements
- **Inputs:** Approved F01 research/decisions (`docs/research/f01/00-summary.md`
  and `01`–`09` fact sheets, `source-manifest.yaml`), approved F02/F03/F04
  requirements, F05 review decisions Q1–Q10
- **Consumers:** F03/F04/F06/F07 directly; F13–F15 (RBS/core profile),
  F27–F36 (linter/formatter/config/assets/HLSL), release/doctor/metadata CI

## 1. Purpose

Define and implement Zilant’s versioned metadata pack and initial core metadata
for DragonRuby `7.25`: canonical JSON pack format, metadata schema/IDs/provenance,
maintainer-only deterministic generator, JSON curated overlays/layering, embedded
runtime loader/query APIs, initial F01-decided engine/config/asset/HLSL/tier/
layout/API metadata sections, coverage/validation CI, and licensing/content rules.

F05 owns metadata data/schema/generator/loader; it does not implement parsers,
linters, formatters, LSP features, RBS/type checker, or engine/config behavior
owned by other features.

## 2. Locked inputs and constraints

- **Single metadata pack model:** machine-readable, schema-versioned data pack
  embedded in the zilant binary; layered conceptual model shared base + release
  delta + curated overlay compiled at generation time; per-entry stable IDs/
  provenance/status/confidence per DESIGN §2.1/§2.7/F01 decisions.
- **Format (revised F05-Q4):** strict JSON for curated overlays, schema files,
  generated canonical packs, and validation fixtures. No YAML parser/dependency is
  added for F05 (`zilant.toml` remains TOML per F04; existing F01 YAML research
  manifests may remain or be migrated later, but are not F05 inputs requiring a
  YAML parser).
- **Runtime constraints:** embedded packs only; no runtime SDK/doc scanning,
  network fetch, telemetry, external pack override, or project/engine execution;
  immutable read-only metadata/query APIs; single self-contained binary; offline.
- **Generation boundary:** maintainer-only generator consumes a local licensed SDK
  + committed JSON overlays; public CI completes committed deterministic output/
  schema/fixtures without SDK/network/licensed material; optional F02
  maintainer/self-hosted SDK workflow verifies real regeneration/diff only.
- **Source authority/licensing:** documented public API is authority; OSS Ruby
  source supplies structural facts; docs supply candidates/provenance/original
  summaries; samples are validation/leads only; native/FFI overlays require
  reviewed source citations. No SDK docs prose/examples/samples/assets/binaries/
  license keys copied/embedded; original summaries only; provenance citations/
  public help URIs as text metadata (no runtime fetch).
- **Initial profile:** DragonRuby `7.25` (`dragonruby-7.25`) from F01 snapshot;
  future releases add profiles via generator/overlays/refresh workflow; previously
  captured profiles remain bundled; old uncaptured releases not fetched.
- **Strict integrity:** canonical deterministic JSON, schema/reference/ID/
  provenance validation, explicit unknown/gap statuses (never invent arity/types/
  metadata), CI content/licensing scans, no silent fallback to empty/partial
  metadata.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Metadata schema + ID/type definitions | Schema version 1 specification/JSON Schema + Go types/validators for identity/profile, IDs/aliases, tier matrix, config schemas, asset registry/policy, HLSL profiles/toolchain, layout roles, API entities/contracts/annotations/docs mappings/native overlays, RBS join/availability hooks, coverage/provenance/status models |
| Canonical pack format | Deterministic canonical JSON serialization rules (sorted keys/collections, fixed formatting, Unicode/UTF-8, hashes), `metadataSchemaVersion: 1`, per-profile compiled pack layout, shared/provenance files |
| Generator tool | Maintainer-only Go generator command/package reading local SDK + committed JSON overlays; extraction modules, validation, conflict checks, version-source validation, deterministic output, coverage reports; non-shipped |
| Curated JSON overlays | Committed strict-JSON reviewable overlays split by domain/section (tier/config/asset/HLSL/layout/API/contracts/docs mappings/annotations/native overlay), with provenance/reviewer/status fields; strict decoder/validator |
| Embedded loader/query APIs | `go:embed` pack registry + strict loader/validator + immutable typed read models/indexes + profile/section query APIs for F03/F04/F07/F13/F27/F32/F33/F34 |
| Initial profile 7.25 core metadata | Profile identity/build provenance; tier matrix; config schemas; asset registry/path policy; HLSL profiles/toolchain; layout/authored-language rules; API catalog/contracts/docs mappings/native overlay/asset annotations baseline/coverage |
| Coverage/CI tooling | Schema/reference/duplicate/provenance/canonicality/content/licensing checks; golden pack snapshots; synthetic mini-SDK generator fixtures; loader/validator fuzz tests; coverage/gap reports; optional SDK regeneration workflow |
| Documentation | Metadata schema/pack format/ID rules/overlay authoring/review/provenance policy, generator/refresh workflow, coverage reports, licensing/content boundary, consumer API guide |

## 4. Functional requirements

### F05-R1 Scope, initial core metadata, and profile baseline

- F05 implements metadata schema/generator/loader/overlay/validation infrastructure
  and populates the initial bundled `dragonruby-7.25` profile with all F01-decided
  core sections needed by Milestone 0 and later consumers:
  - engine/profile identity, canonical version `7.25`, profile ID
    `dragonruby-7.25`, build date/git SHA/hash provenance from F01 source manifest,
    toolchain fingerprint (shadercross 3.0.0, DXC/SPIRV-Cross presence/known
    hashes, exact DXC version explicitly `unknown`), supported profile registry;
  - tier capability matrix with per-capability/per-tier
    `allowed|denied|uncertain` + provenance/status, initial definitive entries from
    F01 tier decisions (shaders, `hd`, Pro config keys, C-extension/packaging
    nuance, Steam Indie+Pro) and uncertain default for uncurated capabilities;
  - config-file schemas: complete `cvars.txt`/`game_metadata.txt`/
    `ios_metadata.txt` and partial permissive `steam_metadata.txt` with keys/
    types/enums/defaults/coverage/tier/provenance per F01-CFG decisions (data only;
    F32 owns parsing/editor behavior);
  - asset registry (kind/extension/status/provenance: sprites png confirmed/gif
    observed/svg documented-unverified; audio ogg/wav confirmed/mp3 observed; fonts
    ttf confirmed/otf unverified; shaders hlsl confirmed/glsl legacy-unverified;
    open data/files), path/overlay/canonical-resolution metadata, and asset-role
    annotation schema/initial annotations from F01-AST decisions;
  - HLSL stage/language/uniform/texture/toolchain profiles and provenance/status
    inventory from F01-HLSL decisions (fragment-only provider contract, fixed
    vertex interface, uniform descriptor/rules, texture t0/reserved + ordered
    t1..t15 model, language feature/builtin statuses, DXC/parity policy);
  - layout/game-root/file-role/language-extension metadata needed by F06/later
    parsing (boot/special/test roles, built-in exclusions, native-extension
    classification, data overlay policies) as data per F01; F06 owns algorithms;
  - API catalog/contracts/docs mappings/native overlay/asset annotations sections
    per F05-R6.
- F05 defines full schema version 1 for all DESIGN §2.1 modules including additive
  RBS join/core-profile availability hooks (F13–F15 populate signatures/inventory
  later); F05 does not implement RBS parser/checker or fill invented signatures.
- **Acceptance:** generated 7.25 profile validates against schema and contains
  every F01-decided section/value/status/provenance above; schema hooks exist for
  future modules/profiles; JSON fixtures/tests assert initial values/statuses;
  no consumer required to hardcode F01 decided metadata facts.

### F05-R2 Metadata schema, IDs, profiles, versioning, aliases, and provenance

- Pack has explicit `metadataSchemaVersion: 1`, independent of zilant semver and
  DragonRuby profile IDs (`dragonruby-<raw version>`). Schema is additive within
  major 1; breaking changes require new metadataSchemaVersion; loader rejects
  unsupported/newer schema version clearly rather than misreading. Future
  `dragonruby-*` profiles add via release workflow; previously captured profiles
  remain bundled; numeric duplicate profile versions rejected; generator validates
  `docs/version.txt` and top changelog version parse/agree (F01 release rules) and
  stores build date/git SHA/source hashes/toolchain provenance separately.
- Define validated canonical ID grammars/namespaces covering API entities canonical
  Ruby names + aliases (`GTK::Args#outputs`, `Kernel#tick_count`, `DR.read_file`),
  contract/schema/field IDs, config file/key IDs, asset kind/extension IDs, shader
  profile IDs, layout/file-role IDs, docs reference IDs, and RBS join IDs. IDs are
  stable across profile updates, never derived from Markdown headings, unique
  within namespace, case-sensitive canonical forms; aliases map explicitly with
  canonical resolution; deprecated/renamed entries retain alias/deprecation
  records. Generator rejects duplicate/colliding IDs/aliases and dangling
  references across contracts/docs/config fields/asset annotations/RBS joins/tier
  capabilities.
- Every applicable entry carries F01 status/confidence/provenance model:
  API source confidence (`oss-verified`/`doc-only-curated`/`inferred-gap`),
  contracts (`exact`/`curated`/`partial`/`unknown`), docs mapping
  (`mapped`/`partial`/`concept`/`stale`/`unmapped`), tier
  (`allowed`/`denied`/`uncertain`), asset statuses (`confirmed`/`observed`/
  `documented-unverified`/`unknown`), HLSL statuses
  (`confirmed`/`observed`/`uncertain`/`denied`), config key statuses/tiers/coverage,
  and provenance citations/help URIs where allowed. Curated overlays require
  reviewer/source provenance; review sign-off required for native/FFI/docs
  mappings/curated contracts/annotations; uncertain/unknown fields remain explicit,
  never invented.
- **Acceptance:** schema/ID/reference/alias/profile/version/provenance validation
  tests/goldens cover canonical/invalid IDs, collisions, dangling refs (all
  domains), duplicate/numeric-duplicate profiles, version source agreement,
  unsupported schema versions, alias resolution/deprecation, missing/required
  provenance/status, and additive schema compatibility.

### F05-R3 Canonical JSON pack, embedding, and runtime query APIs

- Metadata artifacts and curated overlays use strict JSON only; no YAML dependency
  for F05. Shared JSON schema/validation/loader tooling uses Go `encoding/json`
  behind an internal strict decoder wrapper enforcing UTF-8, rejecting unknown
  fields/duplicate keys/wrong types with deterministic diagnostics (or an
  equivalent F02-approved strict JSON implementation). Pretty-printed committed
  overlays/schemas (2-space indentation, stable field order, split by domain/
  section for review); generated canonical packs use deterministic sorted keys/
  arrays/fixed formatting and byte-identical serialization across platforms/runs.
- Generated canonical per-profile compiled JSON packs are committed for
  reproducible builds and embedded via `go:embed` (plus shared/provenance content
  needed by packs). Runtime loads embedded metadata only; exposes read-only typed
  APIs/immutable indexed lookup maps for profile registry and sections/entities/
  contracts/tier/config/asset/HLSL/layout/docs mappings/RBS join hooks. No external
  pack override/loading, SDK scan, filesystem/config lookup, or network at runtime.
- **Acceptance:** strict JSON tests cover UTF-8/duplicate keys/unknown fields/
  types; canonical serialization goldens across OS/arch and platform; `go:embed`
  pack build/load tests; query APIs return expected typed data/indices/profile
  registry; no runtime file/network/SDK access; no YAML import/dependency added.

### F05-R4 Maintainer-only generator architecture and workflow

- Provide a non-shipped Go generator command/package (e.g.
  `cmd/zilant-metadata-gen` or documented internal command) with explicit local
  SDK path/identity validation; reads local licensed SDK files and committed JSON
  overlays; writes only designated generated metadata/coverage output paths (never
  SDK/gitignored paths), deterministically; never executes game/project/engine code
  or network.
- Inputs/extraction per F01: release/version/build identity, config templates/
  docs/OSS Ruby for config schemas/API structural facts, docs headings/identifiers
  as advisory mappings, samples only as local validation/leads, toolchain files/
  sample shaders for HLSL facts; no binary reverse engineering/string scraping of
  proprietary binaries. Generator includes validation/conflict/version-source
  checks and fails on invalid/conflicting/missing required inputs; no partial pack
  emission.
- Generated files are committed and never hand-edited; flows through generator +
  reviewed overlays. Public CI runs generator self-tests with synthetic mini-SDK
  fixtures (MIT, no real SDK/prose/assets), validates committed pack schema/
  goldens/determinism/no forbidden content. Optional F02 maintainer/self-hosted SDK
  workflow runs real regeneration against local SDK and reports diffs for review
  (no auto-commit/cache/artifact SDK content). Release/profile refresh follows F01
  procedure.
- **Acceptance:** synthetic fake-SDK generator tests cover extraction/version
  agreement/inputs/failures/determinism/no writes outside output; CLI help/errors
  documented (dev tool); public CI tests run without SDK/network; optional SDK job
  script documented/guarded; generator not included/required in zilant runtime
  behavior; generated output byte-identical repeat runs.

### F05-R5 JSON overlays, layering, composition, and review rules

- Curated source overlays are committed strict JSON files split by domain/section
  (tier/config/asset/HLSL/layout/API entities/contracts/docs mappings/asset-role
  annotations/native-FFI/gaps), pretty-printed/stable-order for review; no comments/
  implicit typing/anchors; explanatory docs/schema guide authoring. Each overlay
  entry records provenance/source/reviewer/status/confidence/notes where
  applicable.
- Generator compiles layers deterministically: shared base metadata (stable
  entities/contracts/IDs) < per-release generated delta/profile data < curated
  overlays (reviewed corrections/additions/native overlay/docs mappings/contracts/
  annotations/status decisions). Effective provenance/status/confidence per entry
  preserved in compiled packs; same-layer duplicate/conflicting entries fail;
  overlay precedence is explicit per section/field and cannot silently overwrite
  immutable generated structural facts without a recorded reviewed correction;
  dangling overlay targets fail unless explicitly creating a documented native/
  FFI/concept entity per F01. Runtime ships compiled merged packs only, not raw
  overlays.
- **Acceptance:** overlay schema/strict-decode/unknown-field/duplicate-key tests;
  layer precedence/conflict/merge/provenance tests; overlay split layout docs;
  compiled pack golden tests prove generated vs curated provenance; malformed/
  contradictory overlays fail deterministically; no YAML dependency; runtime loader
  never reads overlays.

### F05-R6 API catalog, contracts, docs mapping, native overlay, and annotation coverage

- Implement API catalog pipeline per F01 source precedence: documented public API
  authority; OSS Ruby structural facts; docs candidates/provenance/original
  summaries; samples validation/leads only; native/FFI/runtime-missing entities in
  reviewed curated overlay; no binary reverse engineering or required runtime/SDK
  probes. Native/overlay entries require canonical IDs, sources/citations,
  confidence, documented structural fields only (unknown signatures/arity left
  unknown/untyped), tier/lifecycle/native flag, review provenance.
- Seed `dragonruby-7.25` with all documented public entities mapped to canonical
  IDs or explicit `unmapped`/gap records; structural callable/hash/tuple/enum
  contracts where extractable/documented (statuses/partial/unknown fields explicit,
  closed schemas/enums only when authoritative, additional_keys default unknown);
  docs↔entity/field mappings with F01 statuses/heading/range/provenance; original
  concise summaries for reviewed entries; curated core overlays/native entities and
  asset-role annotations per F01-API/CFG/HLSL/AST decisions where represented in
  API contracts. No invented arity/key/enum/type/tier facts; unresolved facts
  explicit gaps/unknown.
- Coverage reports enumerate/machine-readably track documented API entities/
  structural/contracts/field/doc mapping/summary/RBS join coverage, unconverted/
  stale/unmapped docs, native/FFI gaps, unknown signatures, contract/doc property
  gaps, sample-corpus candidate leads/gaps (local optional only), tier definitive/
  uncertain coverage, config schema/key coverage, asset registry coverage, HLSL
  profile/toolchain coverage, RBS join/availability hooks. F05 CI enforces
  structural/reference/provenance/determinism baseline gates (e.g. every documented
  public entity represented or explicitly recorded gap; F01-decided core overlays/
  sections present; no dangling IDs) while remaining curation gaps are reported
  incrementally without fabricating data; later features/releases may raise
  reviewed coverage gates.
- **Acceptance:** synthetic SDK/generator tests cover documented/OSS/docs/sample
  roles/precedence, mapping statuses, contract extraction/unknowns, native overlay
  validation, asset annotations, stale docs exclusion, summary provenance; 7.25
  profile tests assert baseline entity/contract/config/asset/HLSL/tier coverage and
  explicit gaps; coverage reports deterministic/machine-readable; no fabricated
  fields/SDK prose.

### F05-R7 Core metadata sections for tier, config, assets, HLSL, and layout

- Pack schema/profile includes typed F01-decided sections (data only):
  - **Tier matrix:** capabilities/APIs/config keys/features with per-tier
    allowed/denied/uncertain + provenance/evidence status per F01; no implicit
    allowed from docs/samples; definitive curated subset shipped, rest uncertain;
    tier detection remains F07 (explicit config/tier or unknown).
  - **Config-file schemas:** file IDs/names/locations/coverage (`complete`/
    `partial`), keys/types/allowed enums/defaults/comma-list/string/bool/number/
    paths/tier/provenance/status per F01-CFG-09..26, including canonical `devtitle`,
    `shaders`, `scale_quality`, `orientation*`, `origin` documented-only,
    `orientation_both` derived/non-settable, `ignore_directories_recursively`,
    Steam partial schema; schema data only, no config parser/editor behavior.
  - **Assets:** extension registry statuses/provenance, category/path/data-overlay/
    canonical-path/onboarding/asset-role annotation metadata per F01-AST-11..32
    (data only; F33 resolver/indexing/consumer).
  - **HLSL:** stage/entry/interface profile (fragment confirmed, fixed vertex
    interface, other custom stages denied/unsupported), language/builtin status
    inventory, preprocessor/include policy metadata, uniform contract/type statuses,
    texture/render-target binding rules/limits, toolchain fingerprint/parity
    evidence statuses per F01-HLSL-17..38 (data only; F34–F36 analyzer).
  - **Layout/language:** game-layout/file roles/special files/built-in exclusions/
    native-extension classification/language extension associations/config schema
    placement metadata per F01-LAY/LANG/AST decisions; F06 owns discovery/matching.
- F05-R7 data must be schema-validated/cross-referenced (tier capability IDs exist
  for APIs/config keys where referenced; config file/key IDs stable; asset kinds/
  extensions valid; HLSL profile IDs valid) and consumed through metadata APIs, not
  hardcoded static copies in consumers.
- **Acceptance:** generated 7.25 pack section golden tests assert all F01 decided
  values/defaults/statuses/provenance/coverage; schema validation/cross-reference
  checks; consumer API read tests for each section; changes require metadata/
  overlay update not code/test hardcode drift.

### F05-R8 Runtime loader validation, failure behavior, performance, and concurrency

- Loader validates `metadataSchemaVersion`, profile structure/required sections,
  canonical IDs/references, and checksum/provenance integrity at load/first use;
  decodes into immutable typed read models/indexed maps; safe concurrent reads;
  no mutable global state or writes; no fallback to empty/partial metadata on
  corruption. Invalid/corrupt embedded pack is an internal error (fail fast with
  clear diagnostic/internal status; CI/schema/golden tests prevent in release).
- Performance/size: measure pack size, decode/init time, query latency, and memory;
  keep startup/editor initialization within DESIGN §1.8/§4.9 budgets (LSP startup
  <200 ms target; metadata init must not block request path). Eager decode or lazy
  per-profile/section decode is allowed if benchmarks justify and semantics remain
  deterministic/thread-safe; no runtime disk/SDK/network/compression fetch unless
  embedded and benchmarked (v1 baseline plain embedded canonical JSON).
- **Acceptance:** loader tests/fuzzing cover invalid schema/profile/IDs/refs/corrupt
  JSON, no panics/hangs; concurrent query/race tests; loader/query benchmarks and
  size report recorded; invalid embedded pack fail-fast path tested; no runtime
  file/network/SDK access; query APIs documented for consumers.

### F05-R9 Generator/CI validation, coverage gates, and synthetic fixtures

- Generator/public CI enforce: schema validity; canonical deterministic byte-
  identical output across runs/platforms; duplicate/conflicting IDs/aliases/
  profiles rejection; version-source agreement/numeric-duplicate profile rejection;
  required provenance/reviewer/status/confidence for curated entries; cross-
  reference validation (contracts/docs/config/asset/HLSL/tier/RBS join hooks);
  closed schema/enum validation; no forbidden SDK prose/files/assets/binaries/
  copied docs content; fixture manifest/license compliance; no SDK/network/engine
  execution in public CI.
- Public CI validates committed profile pack against schema/goldens/coverage,
  runs generator tests against synthetic mini-SDK fixtures (MIT files only) and
  deterministic rebuild checks, fuzzes loader/strict JSON validator/schema checks
  (no panics/hangs), and runs content/licensing scans. Optional F02 maintainer SDK
  workflow runs real generator/regeneration diff against local SDK for profile
  refresh; diff review required; no auto-commit/cache/artifact SDK content.
- Coverage reports are machine-readable + docs summary with counts/status per F05-R6
  and F05-R7; structural/integrity/determinism/forbidden-content errors block CI;
  reviewed minimum baseline gates for initial 7.25 core presence/representation;
  remaining gaps tracked as explicit statuses rather than fabricated data; future
  features/releases can raise thresholds via reviewed changes. Golden snapshots
  cover representative/full generated metadata; fuzz seeds/tests committed
  synthetic MIT under `testdata/fixtures/` manifest.
- **Acceptance:** CI script/tests demonstrate all validation/golden/fuzz/synthetic-
  SDK/coverage/content checks; committed 7.25 pack passes; invalid/duplicate/
  dangling/copied-content test objects fail with clear diagnostics; public CI runs
  without SDK/network; optional SDK workflow documented/guarded; fixture manifest/
  licensing validation passes.

### F05-R10 Shipped metadata licensing/content/provenance rules

- Shipped metadata packs contain only derived facts, canonical names/IDs/
  structural/enum/tier/config/asset/HLSL data, original Zilant-authored concise
  summaries (no copied sentences/paragraphs/mirrored docs structure), statuses/
  confidence, provenance citations (SDK-relative path/line or public URL/revision/
  access date) and optional public help URIs stored as text (no runtime fetch).
  Do not embed SDK Markdown/docs prose, code examples, sample source/assets,
  binaries/libraries, EULA text, license keys, or hidden personal data.
- Generator/CI content checks reject long copied doc excerpts/SDK payloads and
  verify original-summary/provenance/reviewer metadata for curated docs/mappings/
  overlays; RBS/Prism/third-party derived metadata retains attribution/notices per
  F01/F14/F15; release artifacts include notices only for bundled content; no SDK
  files tracked/cached/uploaded/packaged. Provenance citations are permitted audit
  metadata, not copied content; docs/schema reference explain statuses/provenance.
- **Acceptance:** content/licensing scan tests detect forbidden doc prose/
  excerpts/SDK-like payloads and missing provenance/reviewer in curated entries;
  committed 7.25 pack passes scan; notices/provenance docs updated; no SDK content
  in pack/binary/CI artifacts; all summaries original and minimal.

### F05-R11 Tests, fixtures, documentation, and consumer integration

- Provide unit/golden/property/fuzz/integration tests and synthetic MIT fixtures
  for schema/IDs/profiles/provenance/JSON strictness/canonicalization/overlay
  composition/API extraction/coverage/loader/performance/concurrency/licensing;
  fixture manifest/license metadata per F01/F02; no SDK/network/project execution.
- Documentation covers metadata schema v1/JSON schema/ID registry/versioning/
  aliases/provenance/status fields; overlay authoring/review/composition/JSON
  formatting; generator/refresh/optional SDK workflow; pack loading/query APIs/
  failure behavior/performance; coverage report format/gates; licensing/content
  rules; consumer integration guide for F03/F04/F06/F07/F13–F15/F27–F36.
- Consumer interface tests/fakes verify F03 version/doctor/profile metadata, F04
  schema/catalog hooks, F07 profile registry/version resolution data, F32 config
  schema data, F33 asset registry/annotations, F34–F36 HLSL profile data, F13–
  F15 RBS join/availability hooks; no metadata facts duplicated in feature code.
- **Acceptance:** tests compile/pass on F02 CI matrix including race/fuzz-smoke/
  golden/generator/loader/licensing; docs match generated schema/coverage/API;
  consumer integration smoke tests pass; no SDK/network/runtime dependency.

## 5. Non-functional requirements

- **Determinism/reproducibility:** byte-identical generator output across runs/OS/
  architectures; canonical JSON ordering/format; stable IDs/provenance; profile
  refresh diffs reviewable; source hashes/versions recorded.
- **Performance/size:** metadata load/query within DESIGN startup/LSP budgets;
  reasonable binary/embedded pack size; lazy/per-section decode only with benchmark
  evidence; no request-path blocking; benchmark load/query/memory in CI/release.
- **Security/privacy/licensing:** parse untrusted/SDK inputs without execution/
  network; strict JSON/TOML-independent validation; no secret/license/private data
  copied; provenance/citation/help URIs text-only no fetch; no SDK material in
  public CI/artifacts; generator fails safely and writes only metadata outputs.
- **Maintainability/evolution:** schema-versioned/additive evolution; overlay
  driven corrections; generator modules/test fixtures; stable consumer APIs; no
  hand-edited generated files; updated via reviewed generator/overlay/refresh
  workflow.

## 6. Dependencies and interfaces

- **F01:** all source facts/decisions, source manifest/hashes, licensing/fixture
  rules, F01-API/CFG/HLSL/AST/LAY/TIER/REL/LANG/RBS decisions feed generator/
  overlays/profile 7.25.
- **F02:** Go module/license/no-vendoring/CI/fixture/golden/fuzz/optional SDK
  workflow infrastructure; strict JSON stdlib (no YAML dependency); reproducible
  builds/embedded pack.
- **F03/F04:** CLI version/doctor/profile/error reporting; F04 config schema/rule
  catalog interfaces consume metadata; no duplicate config facts.
- **F06/F07:** layout/game-root/asset path rules consume metadata; F07 profile
  registry/version resolution/SDK/tier logic consumes profiles/tiers; report
  sources.
- **F13–F15:** RBS join IDs/core-profile availability hooks/sections; F14/F15 own
  bundled RBS signatures/core inventory implementation/attribution.
- **F27–F36:** linter/formatter/config/assets/HLSL consumers read metadata sections
  through query APIs; F05 does not implement their behavior/parsers/analyzers.
- **F05 does not preempt:** RBS/type checker, config-file parsers/editor, asset
  resolver/indexer, HLSL analyzer/formatter, linter rules/catalog implementation,
  engine/SDK resolution, runtime discovery.

## 7. Acceptance criteria

- Schema v1/JSON pack/ID/profile/provenance/alias/reference validation implemented
  and tested; strict JSON overlay/pack handling with no YAML dependency.
- Initial `dragonruby-7.25` profile contains all F01-decided core sections/values/
  statuses/provenance and API catalog/overlay baseline with explicit gaps; no
  invented data/SDK prose.
- Generator/maintainer workflow deterministic, synthetic-fixture tested, public CI
  SDK-free, optional guarded SDK regeneration workflow documented; generated files
  committed/canonical.
- JSON overlays/layering/precedence/review/provenance rules implemented; compiled
  packs preserve provenance; runtime ships compiled packs only.
- Embedded loader/query APIs validate/read immutable metadata within performance
  budgets; fail fast on corruption; no runtime file/SDK/network/external pack.
- Tier/config/asset/HLSL/layout/API metadata sections validated/cross-referenced
  and consumable via APIs; coverage reports/gates/CI validation/content-licensing
  scans/goldens/fuzz/race/no-SDK tests pass.
- Documentation/fixtures/licensing/dependency policies satisfied; all F02 CI
  platforms pass; user review/sign-off recorded.

## 8. Out of scope

- Implementing RBS/type parser/checker/bundled signatures (F13–F15), DragonRuby
  config-file parsers/completion/hover (F32), asset resolver/indexer (F33), HLSL
  analyzer/formatter (F34–F36), linter rules/rule catalog source behavior (F27),
  engine/SDK resolution (F07), project/file discovery algorithms (F06), CLI/UX
  (F03), or project config subsystem (F04).
- Runtime metadata fetching/external pack loading/override/SDK scanning/network/
  telemetry; project/engine execution/compiler probes.
- YAML parser/dependency for F05 overlays/packs; hand-editing generated packs;
  copying SDK docs/prose/examples/assets/binaries into metadata/repo.
- Fabricating unknown API signatures/arity/types/tier statuses to meet coverage;
  exhaustive manual curation blocking foundation (incremental reviewed coverage
  tracked).

## 9. Resolved review decisions

| ID | Decision |
|---|---|
| F05-Q1 | F05 builds schema/generator/pack/loader/validation infrastructure and populates all F01-decided core sections for profile 7.25; API catalog extraction/overlay/coverage framework with initial reviewed baseline and explicit gaps; no fabricated data. |
| F05-Q2 | Canonical deterministic JSON packs embedded with `go:embed`; strict validation/immutable typed read models/indexed query APIs; no external pack/runtime SDK/network/file loading; fail fast on corrupt pack; benchmark load/size. |
| F05-Q3 | Non-shipped Go generator reads local SDK + committed overlays, writes committed deterministic pack/coverage outputs; public CI validates goldens/synthetic mini-SDK fixtures without SDK; optional maintainer SDK regeneration workflow/diff review only. |
| F05-Q4 | JSON-only for curated overlays, schema files, and generated packs; no YAML dependency; strict stdlib JSON decoder wrapper (UTF-8/unknown fields/duplicate keys) + shared schema/validation/loader; pretty-printed split overlay files; generator compiles base+delta+overlay layers into canonical per-profile packs preserving provenance; runtime reads compiled packs only; `zilant.toml` remains TOML. |
| F05-Q5 | `metadataSchemaVersion: 1` independent of zilant/profile versions; multiple retained `dragonruby-<raw>` profiles/version-source validation/duplicate rejection; formal stable namespace ID grammar/aliases/collision+dangling-ref checks; mandatory status/confidence/provenance/review; canonical sorted deterministic output. |
| F05-Q6 | API catalog framework per F01 source authority/precedence; 7.25 documented public entities represented or explicit gap, structural facts/contracts/docs mappings/native overlay/asset annotations curated baseline with original summaries and coverage reports; structural integrity gates plus incremental curated coverage, no 100% manual/fabricated gate. |
| F05-Q7 | Unified metadata pack schema/profile includes all F01-decided tier/config/asset/HLSL/layout sections data now (config complete/partial per F01, asset registry, HLSL profiles, tier matrix, layout roles); consumers read metadata, no hardcoded drift; RBS section hooks additively reserved. |
| F05-Q8 | Loader validates schema/version/refs/checksum, decodes immutable indexed read models; corrupt embedded pack fails fast internal error; no fallback/external/network; lazy decode only if benchmark-justified; meet startup/LSP budgets, concurrency-safe/benchmarked. |
| F05-Q9 | Generator/public CI validate schema/canonical determinism/duplicates/IDs/refs/version agreement/provenance/forbidden SDK content/fixtures/goldens/synthetic-SDK/loader fuzz; optional SDK job regen diff only; coverage reports + integrity/initial-baseline gates with explicit gaps, no auto-commit/SDK in public CI. |
| F05-Q10 | Ship only derived facts/original summaries/statuses/citations/public help URIs; never SDK prose/examples/samples/assets/binaries/license keys; content/licensing/reviewer checks; third-party notices only for bundled content; no runtime doc fetch. |

## 10. Review sign-off

- **Approved by user:** 2026-12-30
- **Status:** F05 detailed requirements approved; all ten review decisions resolved
  and recorded (Q4 JSON-only). Implementation proceeds under these contracts; next
  detailed requirements are F06 (project/workspace discovery).


## Milestone 1 implementation note (2026-12-31)

Metadata pack schema version 1 now includes the additive `language` section
(F08 facts/overlay semantics; F05 strict validation/canonical JSON/generator/
hash mechanics) and eight provider-`syntax` rule entries aligned with generated
F10/F11 descriptors. `metadataSchemaVersion` remains `1`; pack content
SHA-256/coverage/tests/docs were regenerated. See `docs/metadata.md`,
`docs/parser.md`, and `docs/requirements/milestone-1-traceability.md`.
