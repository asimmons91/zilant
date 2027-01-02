# Metadata packs, generator, and embedded runtime

## Format and schema version 1

Metadata is strict JSON only (stdlib `encoding/json` behind
`internal/metadata.DecodeStrict`); no YAML parser/dependency is used for
overlays/packs. Curated overlays and generated packs require UTF-8, reject
duplicate object keys, unknown fields, wrong types, and trailing data.

Each per-profile pack has `metadataSchemaVersion: 1`, independent of zilant
semver and DragonRuby release versions. Profile IDs are
`dragonruby-<raw release version>` (initial baseline `dragonruby-7.25`).
Numeric duplicate profiles and duplicate IDs are rejected; schema majors are
additive within 1.

Sections in every pack:

- `build`: release version, optional build date/git SHA, source file hashes,
  generation provenance (no SDK content).
- `tiers`: capability IDs/kind, optional `targetId` for API capabilities,
  per-tier `standard|indie|pro` availability (`allowed|denied|uncertain`),
  status, provenance, reviewer. Existing feature/config capabilities are
  preserved; F17 adds API capabilities for `GTK::Outputs#shader` (shader output
  denied on Standard) and `GTK#dlopen`/`GTK#get_dlopen_path` (Indie/Pro allowed;
  Standard uncertain because dev-mode use is allowed and production is gated),
  cross-checked against entity tier maps. Uncurated APIs stay silent/uncertain.
- `configSchemas`: complete `metadata/cvars.txt`, `metadata/game_metadata.txt`,
  `metadata/ios_metadata.txt`, partial permissive `metadata/steam_metadata.txt`
  with `id`, `file`, coverage, keys (name/type/allowed enum/default/range/tier/
  tierNotes/status/sensitive/provenance/description), reviewed `suggestions`
  (`devname` -> `devtitle`), `derivedKeys` (`orientation_both` non-settable),
  schema `tierNotes`, and `ambiguities` notes. All 46 existing keys retain their
  types/allowed/defaults/tiers/status while adding original concise descriptions,
  `renderer.background_sleep` minimum `0`, five publishing-sensitive keys
  (iOS identifiers/certificates and Steam username), and Indie/Pro Steam/iOS
  tier notes. No new TOML tables/keys are introduced; F32 consumes these fields
  through metadata queries.
- `assetRegistry`: kind/extension/suffix/status/provenance (`sprite` png
  confirmed, gif observed, svg documented-unverified; audio ogg/wav confirmed,
  mp3 observed; font ttf confirmed, otf unverified; shader hlsl confirmed, glsl
  unverified), `capabilities` (`classification`/`completion`/`formatting`), and
  observed compound shader suffixes `.frag.hlsl`/`.fragment.hlsl` on the `.hlsl`
  rule with provenance/reviewer. `.hlsl` is formatting-capable; legacy `.glsl`
  is classification-only (F36 formatting exclusion stays explicit metadata).
  `dataPolicy: "open-set"` and path/overlay/case/out-of-root policy metadata are
  preserved.
- `hlsl`: fragment-only stage profile, structured fixed interface, uniform
  contract (`binding`, `types`, required descriptor fields `type`/`value`,
  `additionalKeys: unknown`, excluded `name`/`shader_uniforms`, observed
  positional mapping, `cbufferBinding: b0 space3`), structured textures
  (`reservedSlot: t0/s0 space2`, `additionalMax: 15`, order) and render targets
  (max 15, raw legacy `overflowDiagnostic: texture-binding-limit`), structured
  preprocessor policy (`policyStatus: observed`, explicit empty
  `systemIncludeRoots` with `systemIncludeRootsStatus: uncertain`), entry-point
  (`observed`) and wrapper (`uncertain`) statuses, language/feature/builtin/
  parity statuses, toolchain fingerprint with structured statuses
  (`shadercross 3.0.0` observed, DXC version `unknown`/uncertain,
  SPIRV-Cross pkgconfig version `0.68.0` with binary identity uncertain, no
  invented hashes), and deterministic `ruleIdMappings` from all 19 legacy bare
  names to canonical `hlsl/*` IDs. Raw legacy overflowDiagnostic value and
  provenance are preserved and exposed alongside its canonical mapping.
- `layout`: layouts, game-root/candidate markers, built-in exclusions, file-role
  table, language extensions, special files, markers, native extensions,
  verified config-placement policy.
- `api`: entities with canonical Ruby IDs/aliases, kind/provider/confidence/
  typed `contract` (atomic/curated/partial/unknown status/confidence, arity,
  positional required/optional, rest positional, keyword required/optional,
  keyword rest, block, overloads/variants, documented defaults, provenance/
  reviewer), lifecycleInfo (exact-profile deprecated/removed only when
  authoritative), tier maps, docs mappings, native overlays, reviewed schemas
  (hash/tuple/array with stable schema/field IDs, required/optional, types,
  enum/range refs, defaults, aliases, deprecated flags, `additionalKeys =
  allowed|forbidden|unknown` default `unknown`), enum domains
  (`closed|unknown`), source resolvers (`require`/`require_relative`
  ruby-source/shader-source base/extensions), canonical asset-role annotations,
  and explicit gap/coverage summaries. Compatibility legacy forms remain
  accepted (top-level `authoritative`, statusless entity annotations, embedded
  statusless contract parameter/field role maps) and are normalized through the
  F17 migration described below.
- `rbs`: typed F14 schema-v1 section replacing placeholder maps. Contains
  `inlineRbs` (v1 identity/base/provenance and fixed provider-`rbs` diagnostic
  codes), `coreProfile` (`mruby-core-profile` identity/version, mRuby commit,
  upstream/patched tree pins, ordered patch series, availability inventory by
  kind with `available`/`absent`/`uncertain` status, evidence/provenance,
  patch sensitivity, reviewer/notes, patch-changed list, exact coverage),
  `signaturePacks` (embedded pack ID/version/parser pins, ordered `core` and
  `dragonruby` layers with file/content/combined hashes, full declaration/
  member index/status/aliases, counts, embedded asset path, BSD-2-Clause/MIT
  attribution, provenance/reviewer), and `joins` (OWNER joins and API/core rows
  linking entities to signature declarations/members with signature status,
  rationale, availability, provenance, reviewer, and coverage). Validation
  rejects unknown fields, duplicate/dangling/conflicting IDs/aliases/hashes,
  ungrounded availability, orphan/CRuby-only declarations, status
  contradictions, missing joins, coverage drift, and missing attribution. See
  [docs/rbs.md](rbs.md) for schema/availability/pack/loader details.
- `language`: additive Milestone 1 language/grammar profile facts (F08 owns
  facts/overlay semantics; F05 owns schema/validation/generator/hash): profile
  identity linked to engine profile/release version, mRuby base (`3.0.0`),
  grammar version, accepted-syntax status (`complete-bundled-profile`), ordered
  `dragonruby-mruby-1..10.patch` series with SHA-256 provenance, grammar-delta
  inventory with classifications/citations/provenance (`LANG-DELTA-001..012`),
  CRuby-only/divergent syntax inventory (`hash-value-omission`,
  `anonymous-block-forwarding` with `mruby/unsupported-syntax` error contract and
  exact-profile-only flag), explicit unresolved status list (empty for 7.25), and
  reviewer/provenance. Validation rejects missing/mismatched profile identity,
  unknown classifications/patch refs, duplicate IDs, invalid divergent contracts,
  and malformed hashes; parser consumers receive an immutable read-only profile.
- `rules`: 73 additive entries with IDs/title/provider/kind/defaultSeverity/
  preset/capabilities/fixSafety/docsPath/optionSchemas(summary/defaults)/
  summary/provenance/reviewer. The original 28 IDs are preserved. F17 adds the
  six new M3 lint rules (`correctness/unreachable-code`,
  `correctness/unused-parameter`, `dragonruby/removed-api`,
  `dragonruby/invalid-arity`, `dragonruby/unknown-argument-key`,
  `dragonruby/invalid-enum-value`), two non-configurable lint infrastructure
  codes (`lint/unknown-suppression-rule`, `lint/invalid-suppression`), seven
  fixed `config/runtime-*` codes, eleven fixed `asset/*` codes, and all
  nineteen fixed `hlsl/*` codes with F34/F35 severities; records the
  `correctness/duplicate-method-definition` severity correction from `error` to
  `warning` and narrows `dragonruby/deprecated-api` to deprecation (new
  `dragonruby/removed-api` owns removal). Twelve configurable provider-`lint`
  rules are configurable via F04 (new unused-local/parameter options
  `ignore-underscore-prefix` default `true`, `allow-names` string-list default
  `[]`); lint infrastructure and non-lint providers are non-configurable. Eight
  provider-`syntax` entries align with the
  generated F11/F10 descriptors (`syntax/invalid-utf8`, `syntax/unexpected-token`,
  `syntax/expected-token`, `syntax/unterminated-construct`,
  `syntax/invalid-literal`, `syntax/limit-exceeded`,
  `syntax/non-utf8-encoding-declaration` warning, and parser/profile-owned
  `mruby/unsupported-syntax`) and are preserved in metadata for CLI filters/
  SARIF/docs while F04 rejects them as non-configurable lint rules. Seven
  F13 provider-`rbs` entries (`rbs/unexpected-token`, `rbs/expected-token`,
  `rbs/unterminated-construct`, `rbs/invalid-literal`, `rbs/limit-exceeded`,
  `rbs/invalid-inline-annotation`, `rbs/invalid-inline-directive`) align with
  `internal/rbssyntax/schema/diagnostics.json`; F15 adds three fixed provider-
  `rbs` environment rules (`rbs/unknown-name`, `rbs/duplicate-declaration`,
  `rbs/conflicting-declaration`) and four provider-`types` rules
  (`types/argument-type-mismatch`, `types/return-type-mismatch`,
  `types/assignment-type-mismatch`, `types/block-type-mismatch`). All non-lint
  rules are non-configurable via `[lint.rules]` while remaining available for
  CLI filters/SARIF/docs.
- `tierSignals`: future verified static SDK signal descriptors (empty in initial
  profile; never used to infer tier from a Pro SDK).
- `curation`: F16 gap ledger M3-GAP-007..019 with `covered`/`silent-deferred`
  statuses and conservative behavior, curated RBS absence joins (Data absent
  with provenance; no promoted uncertain entities), advisory unannotated
  candidate leads, and stale documentation leads. Reviewer/provenance required.
- `coverage`: deterministic machine-readable coverage reports; committed summary
  also written to `docs/metadata-coverage.json`. Existing 8 area keys are
  preserved and F17 adds `rules`, `assetAnnotations`, and `curation` areas plus
  additive counts for callable statuses, schemas/enums/ranges, annotations by
  kind/direction/resolver/status/entity, config fields, HLSL facts, tier
  statuses, RBS absence joins, and gap resolution (all generated; no timestamps
  or host paths).
- `contentSha256`: SHA-256 over canonical JSON with the hash omitted; loader
  verifies it and fails fast on corruption/tampering.

## Evolution and versioning

Schema version 1 evolves additively (for example the Milestone 1 `language`
section, provider-`syntax` rule entries, F13 provider-`rbs` rule entries, the
F14 typed `rbs` section, and the F17 typed callable/schema/enum/lifecycle/
annotation/source-resolver/HLSL/config/curation/rule additions). Breaking shape
changes require a new
metadata schema major, explicit consumer migration, and updated generator/
canonical/hash tests. New DragonRuby releases add a new profile pack with its own
`language` facts/deltas/provenance/coverage through the same reviewed overlay/
generator/reference workflow; older bundled profile packs remain pinned and
unchanged (no heuristic fact reuse across profiles, no runtime fetch/update).

## IDs, statuses, provenance, and content rules

- Canonical API IDs follow `Owner::Container#method` / `Module.method` /
  alias grammar; aliases are explicit and collisions/dangling references fail
  validation. Schema IDs, config keys, asset kinds/extensions, shader/feature
  names, layout roles, docs refs, gaps, and rule IDs have validated grammars.
- Every curated entry carries provenance citations/reviewer/status/confidence;
  generated structural OSS entities carry path:line provenance and generator
  reviewer label. Unknown/uncertain/explicit gap values are preserved; no
  invented arity/types/defaults/statuses.
- Original Zilant-authored concise summaries only; packs contain no SDK prose,
  examples, samples, assets, binaries, EULA text, or license keys. Validation
  rejects overly long summaries, newlines, fenced code, and forbidden licensing
  text; provenance citations/paths (SDK-relative line refs or public URLs) are
  audit metadata only.

## F17 curated contracts and consumer gating

F17 supplies immutable typed query APIs so rules/providers never parse raw pack
JSON or embed API facts/tables. Query results are deterministic copies safe for
concurrent readers.

- **Callable contracts:** `Registry.Contract(entityID|alias)` and `ContractByID`
  return `ContractQuery` with `Status`/`Confidence` fields, `Provenance`,
  `Reviewer`, and `Authoritative` only for `exact`/`curated`. `ClosedArity`,
  `RequiredKeywords`, `OptionalKeywords`, and `RequiredBlock` return
  authoritative shape information; `partial`/`unknown` contracts, overload/variant
  ambiguity, and non-authoritative per-parameter status/confidence stay
  non-authoritative (embedded asset-role parameters use `confirmed`/`curated`
  annotation gating). Three baseline contracts are explicitly
  curated closed contracts (`DR.read_file` 1..1 positional, `Kernel#tick_count`
  0..0, `Kernel#version_pro?` 0..0); the remaining 1,849 partial contracts and 4
  entities without contracts stay silent until curated. Contracts with
  overloads/variants return non-authoritative arity/keyword/block shape helpers.
- **Schemas/enums/ranges:** `Schemas`, `Schema`, `SchemasForOwner`,
  `SchemaField`, `EnumDomain`, `EnumValueGate`, and `FieldValueGate` expose
  stable IDs/fields/status/confidence/provenance. Only `additionalKeys =
  forbidden` is a closed key contract; only `enum.status = closed` authorizes
  invalid-value decisions; unknown/open domains return `Authoritative=false`.
  Only reviewed production schemas exist for shader hash/uniform descriptor,
  sounds element, audio hash, and partial sprite hash; no production closed
  forbidden-key/closed-enum schema is fabricated, so unknown-key/enum rules stay
  silent/deferred for those cases.
- **Tiers/lifecycle:** `TierAvailability(targetID,tier)` and entity tier maps
  return `allowed|denied|uncertain` plus evidence; only definitive `denied` with
  known tier can gate a tier diagnostic. `Lifecycle`/`LifecycleForProfile`
  return typed exact-profile/version `deprecated`/`removed` data plus
  authoritative replacements; no lifecycle entries are invented (0 curated),
  so lifecycle rules remain silent.
- **mRuby availability/absence:** `RBSCoreAvailability` returns preserved
  `available|absent|uncertain` core-profile state with evidence; `AbsenceJoins`
  exposes the reviewed `Data` absent join. Only definitive `absent` joins may
  support missing-stdlib diagnostics; 955 uncertain and 395 available entities
  are never promoted or added to available signature layers.
- **Asset annotations:** `AssetAnnotations`, `AssetAnnotation`,
  `AssetAnnotationsForEntity`, and `AssetAnnotationsForField` return the
  canonical deduplicated model. Only `confirmed`/`curated` entries are
  authoritative; `partial`/`unverified` stay informational. The migration
  accepts committed legacy forms, normalizes `authoritative`/statusless baseline
  forms to `confirmed`, defaults `valuePolicy` to `static-literal`, profile/
  version to `dragonruby-7.25`/`7.25`, preserves explicit `symbolsAllowed: true`
  (including `GTK::Outputs#sprites`), defaults absent boolean to `false`,
  unions compatible provenance/reviewer/notes, records legacy source aliases,
  rejects conflicting explicit booleans or role definitions, and deduplicates
  to one annotation per canonical role key. New statusless annotations are
  rejected; new annotations must carry canonical status/confidence/field/
  profile/version/provenance/reviewer/notes. F33 consumes only normalized
  annotations. `SourceResolvers`/`SourceResolverForExtension` expose
  require/require_relative ruby-source and shader-source facts.
- **Config:** `ConfigKey`, `ConfigSuggestion`, `ConfigDerivedKey`, and
  `ConfigSchema` expose descriptions, allowed values, ranges, defaults, tier
  maps/notes, sensitivity flags, suggestions, derived-key explanations, and
  ambiguity notes. F32 must treat all runtime values as potentially sensitive
  and never echo raw values; unsupported range/suggestion/derived features stay
  silent/deferred rather than hard-coded.
- **HLSL:** `HLSLProfile` exposes structured stage/entry/wrapper/uniform/
  texture/render-target/preprocessor/toolchain status fields with provenance;
  observed/uncertain states are preserved and no DXC parity is claimed.
  `ResolveHLSLRuleID(raw)` and `HLSLRenderTargetOverflowRuleID` return both the
  raw legacy name and canonical `hlsl/*` ID (for example
  `texture-binding-limit` -> `hlsl/texture-binding-limit`); consumers emit only
  canonical IDs.
- **Gaps/coverage:** `CurationGaps`/`CurationGap` expose F16 gap resolution
  (`covered` vs `silent-deferred`) and conservative behavior; coverage reports
  include the corresponding dimensions and preserved ID checks run offline.

Status predicates (`IsAuthoritativeContractStatus`,
`IsAuthoritativeSchemaStatus`, `IsAuthoritativeAssetStatus`,
`IsAuthoritativeAvailability`, `IsDeniedTierStatus`, `IsAbsentAvailability`,
`IsAuthoritativeLifecycleStatus`, `IsConfirmedOrObservedHLSLStatus`,
`IsDefinitiveHLSLStatus`) are the shared gating helpers. Consumer mocks in
`testdata/fixtures/f17/consumer-gating-mock.json` and tests prove each
authoritative/unknown transition remains deterministic and silent on unknown
states.

## Canonical JSON and overlays

- Canonical packs are pretty-printed 2-space JSON with recursively sorted object
  keys and normalized collection ordering; generation is byte-identical across
  runs/platforms and committed under `internal/metadata/packs/<profileId>.json`,
  embedded via `go:embed`.
- Curated source overlays live under `internal/metadata/overlays/` split by
  domain (`tiers.json`, `config-schemas.json`, `assets.json`, `hlsl.json`,
  `layout.json`, `api.json`, `rbs.json`, `language.json`, `rules.json`,
  `tier-signals.json`, `curation.json`). `language.json` holds F08-owned profile facts derived
  from the F08 delta manifest/provenance; no SDK patch content or prose is
  copied.
  Each overlay declares `layer`, `reviewer`, and `source` provenance; entries
  require provenance where applicable. Duplicate IDs/conflicting singletons/
  duplicate layers/missing required sections fail generation deterministically.
- Generator layers curated overlays with structural OSS Ruby extraction
  (canonical IDs/partial arity/provenance from `docs/oss/dragon` runtime files;
  `*_docs.rb` documentation helpers excluded) and advisory docs candidate
  mappings (backticked canonical IDs with file:line refs, status `concept`).
  Overlay entries override/annotate generated entities while retaining generated
  provenance; no SDK prose/code is copied.

## Generator (maintainer-only, non-shipped)

```sh
go run ./cmd/zilant-metadata-gen \
  --sdk "$ZILANT_DRAGONRUBY_PATH" \
  --overlay internal/metadata/overlays \
  --out internal/metadata/packs \
  --coverage-out docs/metadata-coverage.json
go run ./cmd/zilant-metadata-gen --sdk "$ZILANT_DRAGONRUBY_PATH" --check
```

- Reads only local SDK `docs/version.txt`, top version of `CHANGELOG-CURR.txt`,
  and optional `VERSION.txt` build provenance (bounded reads), plus committed
  overlays; never executes game/engine/SDK code or network. Version files must
  parse canonically and agree numerically.
- Writes only designated output paths, refuses output inside the SDK path,
  writes atomically, does not rewrite unchanged files, and fails on invalid/
  conflicting/missing inputs with no partial pack emission.
- `--check` verifies committed pack/coverage are up to date without writing.
  Required public CI cannot assume an SDK; offline repository policy
  (`zilant-tool verify`/`verify-policy`) runs `metadata.VerifyCommittedOffline`
  to validate canonical pack bytes/hash, schema/query validation, coverage
  report synchronization, and preservation of the baseline ID snapshot in
  `testdata/goldens/f17/preserved-ids.json`.
- Synthetic MIT mini-SDK fixture (`testdata/fixtures/f05/mini-sdk`) powers
  generator tests: deterministic repeat runs, extraction/version agreement,
  overlay conflict/strict JSON/missing provenance/prose-copy rejection.
- Optional maintainer SDK workflow runs `zilant-tool sdk-verify` into temporary
  derived output, compares regeneration hashes/coverage to committed packs, and
  uploads only a sanitized summary; no auto-commit or SDK content.

## Embedded runtime loader/query APIs

`internal/metadata` embeds committed packs and loads them once into an
immutable, validated, indexed registry (`metadata.Default()`/`LoadEmbedded()`).
Loader strictly validates schema/profile/IDs/references/provenance/content/
content hash and fails fast with a clear error on corruption; no fallback to
empty/partial metadata, external pack path, filesystem scan, SDK scan, or
network.

Query APIs include `Profiles`, `SupportedVersions`, `ProfileByID`,
`ProfileByVersion`, `Newest`, `Oldest`, `Floor` (floor/oldest-edge/newest-edge),
`ForProfile`/`QueriesFor` (immutable single-profile Registry views for
exact-profile consumers; convenience lookups on the main Registry consistently
use the newest bundled profile), `Entity`, `ResolveAlias`, `Rule`, `HasRule`, `RuleIDs`, `TierCapability`,
`ConfigSchema`, `AssetKindForExtension`, `Layout`, `HLSLProfile`, `TierSignals`,
plus the F17 typed APIs `Contract`, `ContractByID`, `Schemas`, `Schema`,
`SchemasForOwner`, `SchemaField`, `EnumDomain`, `EnumValueGate`,
`FieldValueGate`, `ConfigKey`, `ConfigSuggestion`, `ConfigDerivedKey`,
`AssetClassification`, `AssetSuffixes`, `AssetAnnotations`, `AssetAnnotation`,
`AssetAnnotationsForEntity`, `AssetAnnotationsForField`, `SourceResolvers`,
`SourceResolverForExtension`, `TierAvailability`, `Lifecycle`,
`LifecycleForProfile`, `RBSCoreAvailability`, `AbsenceJoins`, `AbsenceJoin`,
`ResolveHLSLRuleID`, `HLSLRenderTargetOverflowRuleID`, `CurationGaps`, and
`CurationGap`. Offline verification (`VerifyCommittedOffline`) recomputes and
checks embedded/committed coverage, `api.coverage` counts, preserved IDs,
curated-overlay-vs-pack drift, and rule docsPath files/anchors. New query results are deep-copied for concurrent safety; tests
cover race/immutability, strict JSON/fixture validation, legacy migration and
conflict errors, canonical hashes/goldens, ID preservation, coverage drift,
absence joins, no hand-coded provider tables, and fuzz seeds.

### Size and performance baseline (recorded 2026-12-31, Linux amd64, Go 1.27.5)

- Committed `dragonruby-7.25` pack: ~3.46 MiB / 3,630,107 bytes (1,856 API
  entities including generated OSS structural methods and 3 curated closed
  contracts, 5 schemas/1 enum, 6 normalized asset annotations (9 legacy raw
  forms + 2 new canonical forms), 4 source resolvers, 9 docs mappings, 4 config schemas/46 keys with descriptions and
  reviewed metadata, 10 extension rules + 2 shader suffixes, 10 tiers, 73 rules
  including 12 configurable lint rules, 2 lint infrastructure, 8 syntax, 10 rbs,
  4 types, 7 config, 11 asset, and 19 hlsl rules, 10 language patch hashes, 12
  grammar deltas, 2 divergent-syntax entries, 1351 core profile entities with
  395 available/955 uncertain/1 absent, 2,251 join rows/111 owner joins, and 13
  curation gap records; embedded signature packs remain separate committed assets
  under `internal/rbssigs/packs/dragonruby-7.25/` with 471,949 bytes total source/
  manifest data, 162 declarations/2,200 methods, and verified hashes).
- `BenchmarkLoadCommittedPack` (strict decode + full validation/hash/index of
  the expanded typed-RBS pack, including joins/signature-pack validation):
  ~86 ms/op, ~89 MiB allocs/op (one-time `metadata.Default()` cached via
  `sync.Once`; queries do not block request paths).
- `BenchmarkEmbeddedQueries` (entity/rule/asset/floor lookups combined):
  ~5.9 µs/op, ~2.2 KiB/op, 8 allocs/op.
- `TestCommittedPackSizeBudget` enforces the 4 MiB embedded pack budget; the
  committed coverage/performance baseline is re-measured on pack refresh.

## Consumer integration

- F03: version/doctor list pack schema/profile IDs/supported versions; SARIF
  rules use pack rule titles/default levels/providers/help URIs.
- F04: `config.CatalogFromMetadata` validates rule IDs and option schemas.
- F06: `workspace.LayoutFromRegistry` consumes layout/asset facts (safe fallback
  defaults exist if registry unavailable).
- F07: engine resolves targets against profile registry/Floor; reads tier
  signals descriptors; never duplicates profile tables or scans SDK metadata.
- F08/F09–F12: `language` section facts feed parser profile injection
  (exact/fallback confidence, divergent inventory, grammar delta IDs); F12
  conformance validates profile IDs/release/patch hashes, delta coverage, and
  corpus expectations offline; parser core never imports metadata/indexes.
- F13–F15/F27–F36: read-only APIs for RBS hooks/config/asset/HLSL/rule metadata;
  sections remain data-only and do not implement parsers/linters/editors. F14
  embedded signature packs/joins are loaded through `internal/rbssigs`
  immutable APIs (no disk/env/network override) and feed F15's type environment;
  the 7.25 `rbs` section is validated/drift-checked by `rbs-packs --check`.
- F17: provides typed contracts/schemas/enums/tier/lifecycle/availability/
  annotations/source-resolvers/config/HLSL/rule/gap query APIs and gating
  helpers for F18/F19/F27–F36; consumers must not parse pack JSON directly or
  embed API tables. F17 itself emits no diagnostics/rules/providers/formatters.
- F19: `internal/index` snapshots expose read-only metadata join projections
  (`MetadataJoin`, `ContractJoin`, `SchemaJoin`, `ConfigJoin`, `HLSLJoin`,
  `ResolveHLSLRuleID`, `CoreAvailabilityJoin`, `FallbackEntity`) over these F17
  query APIs, preserving status/confidence/provenance; see
  [index.md](index.md).
