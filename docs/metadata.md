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
- `tiers`: capability IDs/kind, per-tier `standard|indie|pro` availability
  (`allowed|denied|uncertain`), status, provenance, reviewer. Initial definitive
  decisions include shader/C-extension/Steam Indie+Pro, `hd` uncertain, Pro
  config keys; uncurated capabilities stay explicit uncertain.
- `configSchemas`: complete `metadata/cvars.txt`, `metadata/game_metadata.txt`,
  `metadata/ios_metadata.txt`, partial permissive `metadata/steam_metadata.txt`
  with `id`, `file`, coverage, keys (name/type/allowed enum/default/tier/status/
  provenance), including canonical `devtitle`, `shaders`, `scale_quality`,
  `orientation*`, `origin` documented-only, `settable` for derived keys.
- `assetRegistry`: kind/extension/status/provenance (`sprite` png confirmed, gif
  observed, svg documented-unverified; audio ogg/wav confirmed, mp3 observed;
  font ttf confirmed, otf unverified; shader hlsl confirmed, glsl unverified),
  `dataPolicy: "open-set"`, path/overlay/case/out-of-root policy metadata.
- `hlsl`: fragment-only stage profile, fixed interface, uniform/texture binding
  rules (`t0` reserved, ordered `t1..t15` max 15), language/preprocessor/include
  policies, feature/builtin/parity statuses, toolchain fingerprint (shadercross
  3.0.0, DXC/SPIRV-Cross presence, exact DXC version explicitly `unknown`).
- `layout`: layouts, game-root/candidate markers, built-in exclusions, file-role
  table, language extensions, special files, markers, native extensions,
  verified config-placement policy.
- `api`: entities with canonical Ruby IDs/aliases, kind/provider/confidence/
  contract/annotations/provenance/reviewer/summary, docs mappings, native overlay
  structures, asset-role annotations, explicit gap records, coverage summary.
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
- `rules`: 28 rule entries with IDs/title/provider/defaultSeverity/preset/
  optionSchemas/summary/provenance/reviewer. Six provider-`lint` rules are
  configurable via F04 (`correctness/duplicate-hash-key`,
  `correctness/duplicate-method-definition`, `correctness/unused-local`,
  `dragonruby/deprecated-api`, `dragonruby/tier-restricted-api`,
  `mruby/missing-stdlib-api`). Eight provider-`syntax` entries align with the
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
- `coverage`: deterministic machine-readable coverage reports; committed summary
  also written to `docs/metadata-coverage.json`.
- `contentSha256`: SHA-256 over canonical JSON with the hash omitted; loader
  verifies it and fails fast on corruption/tampering.

## Evolution and versioning

Schema version 1 evolves additively (for example the Milestone 1 `language`
section, provider-`syntax` rule entries, F13 provider-`rbs` rule entries, and the
F14 typed `rbs` section). Breaking shape changes require a new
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

## Canonical JSON and overlays

- Canonical packs are pretty-printed 2-space JSON with recursively sorted object
  keys and normalized collection ordering; generation is byte-identical across
  runs/platforms and committed under `internal/metadata/packs/<profileId>.json`,
  embedded via `go:embed`.
- Curated source overlays live under `internal/metadata/overlays/` split by
  domain (`tiers.json`, `config-schemas.json`, `assets.json`, `hlsl.json`,
  `layout.json`, `api.json`, `rbs.json`, `language.json`, `rules.json`,
  `tier-signals.json`). `language.json` holds F08-owned profile facts derived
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
`Entity`, `ResolveAlias`, `Rule`, `HasRule`, `RuleIDs`, `TierCapability`,
`ConfigSchema`, `AssetKindForExtension`, `Layout`, `HLSLProfile`, `TierSignals`.
Reads are concurrency-safe; tests cover race, canonical goldens, strict JSON,
hash tampering, alias collisions, dangling refs, duplicate numeric profiles,
content limits, and fuzz seeds.

### Size and performance baseline (recorded 2026-12-31, Linux amd64, Go 1.27.5)

- Committed `dragonruby-7.25` pack: ~3.40 MiB / 3,564,149 bytes (1,856 API
  entities including generated OSS structural methods, 9 docs mappings, 4 config
  schemas/46 keys, 10 asset rules, 7 tiers, 28 rules including eight syntax, ten rbs, and four
  types diagnostics, 10 language patch
  hashes, 12 grammar deltas, 2 divergent-syntax inventory entries, 1351 core
  profile entities with 395 available/955 uncertain/1 absent, and 2,251 join
  rows/111 owner joins; embedded signature packs are separate committed assets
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
