# F33 — Asset Path Provider

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis/formatting layer and semantic foundation
- **Type:** Asset path provider (metadata-driven asset index, annotation-based static path extraction, canonicalization/resolution, fixed provider-`asset` diagnostics,
  completion/hover/go-to-definition data APIs)
- **Design references:** `docs/DESIGN.md` §§1.8, 2.1 (asset-role annotations/contracts), 3.3, 3.6, 4.2, 4.3 (asset paths/extensions/overlays/canonicalization/annotations), 5.1, 5.3,
  5.6, 7.2, 7.5–7.7
- **Inputs:** M3-D1–M3-D22 (especially M3-D2, M3-D3, M3-D4, M3-D9, M3-D10, M3-D11, M3-D15, M3-D19–M3-D22); F16 fact pin in `docs/research/m3/`; F01 `06-assets.md`
  F01-AST-01..32/F01-GAP-23..26; F03 CLI/target/output/filter/exit contracts; F04 `[assets] exclude`/pattern contracts; F05/F17 metadata asset registry/path policy/API
  contracts/annotations/coverage; F06 game-root/AssetInventory/FileRecord/canonical FileID/exclusions/matcher/FS abstraction; F07 resolved profile/tier; F08–F12 parser/AST/literal
  decoding/ranges; F15/F18/F19 type/load-graph/snapshot/entity interfaces; F27 provider boundary; F34–F36 HLSL symbol boundary
- **Consumers:** F03 CLI `lint`/JSON/SARIF/filters/exits and metadata/doctor hooks; F04 asset exclusion semantics; F05/F17 metadata annotations/coverage; F06 inventory; F18
  source-resolution boundary; F19 immutable per-game-root snapshots/queries; F27 provider registry; F34–F36 render-target/symbol boundary; F20–F26 M4 LSP
  completion/go-to-definition/document link/hover consumers (data APIs only in M3)

## 1. Purpose

Define Zilant's metadata-driven, static-only asset path provider for DragonRuby projects: an asset index of game-root files with extension-registry statuses; annotation-gated extraction
of static literal/decoded Ruby paths in known API slots; exact canonical path resolution with host-independent case handling, data-overlay semantics, and conservative warnings; fixed
provider-`asset` diagnostics; and stable completion/hover/go-to-definition data APIs for the future M4 LSP. F33 runs as the default CLI/LSP provider alongside source analysis, but adds
no separate asset command, no heuristics, no source rewrites/file renames/cross-file refactors/create-missing-asset fixes, no LSP protocol in M3, and no engine/SDK execution, network,
or writes.

F33 does **not** own metadata curation/generation (F05/F17), game-root/file discovery/canonical IDs/matcher (F06), Ruby/RBS/HLSL parsing (F08–F15/F34–F36), the load graph/require
semantics (F18), semantic symbols/render-target indexing (F19/F34–F36), project config parsing (F04), CLI shell/rendering (F03), lint rules/fix engine (F27/F28), or LSP
protocol/capabilities (M4/F20–F26).

## 2. Locked inputs and constraints

- **Provider policy (M3-D15):** Provider `asset` uses fixed/stable non-configurable codes/severities: never `[lint.rules]` entries; presets/rule config/inline `# zilant:disable` never
  disable/suppress them. Register every asset code as a metadata rule with provider `asset`; F04 rejects it in `[lint.rules]` as non-configurable like `syntax`/`rbs`/`types`. CLI
  `--provider`/`--rule`/`--exclude-rule`/`--fail-on` work normally. `[assets] exclude` suppresses paths from asset index/diagnostics/completion/hover (asset-only; never affects
  Ruby/RBS/HLSL/config analysis/formatting); built-in/config excludes also apply via F06. Default CLI/LSP provider alongside source analysis; no separate asset command/flags; no
  name/content/parameter heuristics.
- **Metadata authority (M3-D4/M3-D15):** Consume F05/F17 asset registry/status/provenance, path/overlay/canonical policy, structured contracts, and annotations through read APIs; no
  hardcoded facts/annotations. Only `confirmed`/`curated` annotations activate completion filtering, go-to-definition/document link, hover, and missing diagnostics;
  `partial`/`unverified` are informational hints only (never missing diagnostics). Profile/version selection follows resolved engine/F07/F19; stale/conflicting docs never annotate. F16
  pins M3 facts/unknowns; F17 adds only required annotations/fields additively (`confirmed`/`curated` needed for missing diagnostics; partial/unknown preserved).
- **Trigger scope (M3-D15):** Extract/evaluate only static literal/decoded Ruby paths in known annotated slots. Dynamic/interpolated strings, symbols (returned as `symbol` status where
  queried/allowed), splats, computed/unknown call shapes, unannotated params/hash keys/slots, output paths, and render-target symbols are skipped with no guessed resolution.
  Outputs/writes/screenshots/output-directory annotations never receive missing-input diagnostics or input-asset completion. Render-target symbols (`:solid`, `:name`,
  `args.outputs[:name]`) are never missing files; `symbolsAllowed` honored; no heuristics based on parameter/key name/content; unannotated contexts get no missing diagnostics or
  filtered completion assumptions.
- **Asset index/registry (F01-AST-11..15):** Index all non-excluded game-root files via F06 inventory/AssetInventory with metadata statuses
  `confirmed`/`observed`/`documented-unverified`/`unknown` (sprites `png`/`gif`/`svg`; audio `ogg`/`wav`/`mp3`; fonts `ttf`/`otf`; shaders `.hlsl`/`.frag.hlsl`/`.fragment.hlsl`/`.glsl`;
  data/files open set). Extension classification is case-insensitive while FS/ID matching stays exact-case; unknown/unverified-extension files are indexed with kind/status and never
  dropped. No unsupported-format diagnostics exist for existing unknown/unverified extensions (hover shows kind/status); wrong-kind use advisory only; optional WAV sample-rate hint
  only. Writes/outputs/save files are not inputs.
- **Data overlay/classification (F01-AST-16..20):** File APIs (`DR.read_file`/`parse_json_file`/etc.) are confirmed `data/`-first reads then game root; file-API completion includes both
  with `data/` priority/provenance and hover/go-to-def show both/shadowing. Render/audio/font/shader loaders use game-root primary; data-only match is `overlay-unverified` (no missing
  diagnostic; excluded from default completion; optional unverified group with data provenance); both existing -> game-root primary with `data/` shadow/candidate note and no error;
  neither -> missing-asset diagnostic only for an authoritative static known input slot with resolver `missing`. Shader `require`/asset paths follow the same loader rule; Ruby source
  `require` resolution stays game-root based (`data/` never Ruby source unless configured).
- **Canonicalization/resolution (F01-AST-21..26, M3-D15):** Preserve raw source text/disk names/original literal; canonical key is game-root-relative POSIX `/`: strip leading `./`
  silently (no source rewrite), collapse repeated `/`, remove interior `.`, resolve `..` lexically, remove trailing `/` for directory refs. Base is game root for assets/file
  APIs/shaders; `require_relative` resolves from containing file dir then canonicalizes inside game root. After Ruby literal decoding, backslash is a separator candidate +
  `asset/non-portable-separator` warning recommending `/`; slash-normalized target primary; literal-backslash-only match is `literal-backslash-unverified` (no missing diagnostic); both
  existing -> ambiguity without auto-selecting a broken target. Exact-case indexed matching independent of host FS case sensitivity; exact hit resolves; case-insensitive-only candidates
  -> `case-mismatch` warning (not missing); multiple case variants ambiguous, exact wins if present else no auto-pick. Uppercase/whitespace naming warnings (reference/disk) with no
  auto-rename; Unicode exact code-point with optional unverified NFC/NFD mismatch warning (not resolved). Absolute paths (`/foo`, drive, UNC), `~`, and `..` escaping game root classify
  `absolute`/`out-of-root`: never resolve/missing, conservative path-validity warning in known game-root-relative contexts; `..` staying inside normalizes; NUL/control -> `path-syntax`
  diagnostic without filesystem access. Resolution results carry `rawPath`, `canonicalKey`, `candidatePaths`, `resolutionStatus`, matched path, warnings, overlay/primary-source status.
- **No fixes/editor boundary (M3-D15):** No v1 source rewrites, file renames/moves, cross-file refactors, or create-missing-asset fixes. Completion data inserts canonical `/` relative
  paths for new text only (preserving an already-typed `./` prefix if present), never backslashes or altered case. Go-to-definition/document link and hover are data APIs for M4;
  mismatch/unverified candidates are jumpable with visible status but never presented as portable confirmed assets. F33 emits no LSP protocol/UTF-16 conversion in M3.
- **Pure Go/offline/compatibility (M3-D19/M3-D21):** Stdlib-only internal implementation with existing approved dependencies; no new third-party libraries/cgo/WASM/YAML, no runtime
  SDK/network/project execution, no persistent disk cache. Metadata schema v1 stays additive; `zilant.toml` schema v1 unchanged (no new `[assets]` keys); CLI commands/flags, JSON
  schemaVersion 1, SARIF 2.1.0 compatible; stable provider/codes/rule IDs additive only.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Metadata annotation adapter | Read-only F05/F17 adapter for extension registry/status/provenance, path/overlay/canonical policy, structured contract fields, asset-role annotations by kind/direction/resolver/valuePolicy/symbolsAllowed/status/profile/version/owner IDs; validation/coverage consumption; no hardcoded facts |
| Asset index + canonical resolver | Per-game-root immutable asset index from F06 inventory respecting built-ins/config excludes and `[assets] exclude`; case-insensitive kind classification + exact stored paths/directories/data-overlay flags; canonical key algorithm, resolution statuses/warnings/candidates, exact-case/index-based matching independent of host FS |
| Extractor + provider diagnostics | Static literal/decoded Ruby path extraction in known annotated slots (method params/overloads, hash fields, tuple slots, collection elements, attr macros, source/shader resolvers) over M1/F15/F18/F19 interfaces; fixed provider-`asset` code/severity catalog + metadata rule entries; output/symbol/dynamic skipping |
| Query data APIs | Stable immutable completion (annotation-filtered paths, canonical insert text, data priority, loader flags, no output completion), go-to-definition/document link data (exact/mismatch/unverified/overlay candidates/status), and hover path/kind/extension/overlay/warning data; no LSP protocol/edits |
| CLI/quality/docs/traceability | Default CLI provider wiring/filters/exit; snapshot integration conventions; original MIT `testdata/fixtures/f33/` corpus/manifest/expectations; host-FS-case-independent tests; deterministic goldens; `FuzzAssetPath` seeds/invariants; benchmarks/baselines; annotation/provider coverage report; synchronized docs + M3 traceability evidence |

## 4. Functional requirements

### F33-R1 Scope, ownership boundary, and package layering

- F33 owns metadata-driven asset index, canonical path resolver/candidates/warnings, annotation-gated static slot extraction, provider-`asset` diagnostics,
  completion/hover/go-to-definition data APIs, CLI default integration, and provider coverage/reporting. It does not own metadata curation/generation (F05/F17), discovery/file
  roles/canonical IDs/matcher (F06), parser/AST/literal decoding (F08–F12), type/symbol/load-graph resolution (F15/F18/F19), HLSL render-target symbols (F34–F36), config parsing (F04),
  CLI shell (F03), lint rules/fix engine (F27/F28), formatter, or LSP protocol (M4).
- A dedicated internal provider package consumes F05/F17 metadata APIs, F06 inventory/canonical/FS/matcher interfaces, M1/F15/F18/F19 scope/entity/literal data, F04 effective `[assets]
  exclude` patterns, shared `diag`/range/encoding helpers, and F07 profile selection via injected immutable data; no CLI UI/LSP imports, global mutable state, or duplicated
  path/canonicalization logic. Exact package/struct names are decided in implementation PRs and documented; no M0–M2 contract changes. Boundary tests/docs prove these interfaces and
  absence of LSP/fixes/writes/heuristics.

### F33-R2 Metadata asset registry, path policy, and annotation gating

- Consume F05/F17 metadata asset-role annotations keyed by canonical entity/contract/field IDs across all attachment shapes: method callable positional/keyword/rest params and
  overloads, named hash schemas (sprite `path`, label `font`, audio `input`, `outputs.shader` `path`), tuple/array primitive slots (sprite path slot, label font slot),
  collection/element schemas (`args.outputs.sprites`/`static_*`/`debug`/`sounds`, `args.audio[...]`), attr-macro properties (`attr_sprite`/`attr_line`/`attr_label`/`attr_dr`), and
  source resolvers (`require`/`require_relative` Ruby vs shader; `outputs.shader` uses shader-loader). Annotation fields include `assetKind`
  (`sprite`/`audio`/`font`/`shader`/`data-file`/`any-file`/`directory`, profile-extensible), `direction` (`input`/`output`/`input-directory`/`output-directory`), `resolver`
  (`loader`/`file-read`/`file-write`/`shader-loader`/`shader-source`/`ruby-source`), `valuePolicy` (static-literal expected, dynamic skipped), separate boolean `symbolsAllowed` (legacy explicit
  `true` migrated/preserved by F17, default `false`), profile/version, owning IDs, status/confidence, provenance/reviewer, notes.
- Status gating: only authoritative `confirmed`/`curated` annotations activate completion filtering, go-to-definition/document link, hover, and missing-asset diagnostics;
  `partial`/`unverified` annotations yield informational hints/status only and never missing diagnostics. F33 consumes only F17-normalized/deduplicated canonical annotations/statuses
  (migrated from all committed F05 baseline legacy forms—top-level `authoritative`, statusless entity-level annotations, and embedded statusless contract parameter/field role maps; never raw legacy
  entries; F17 migration preserves field-level `symbolsAllowed: true` such as `GTK::Outputs#sprites` and legacy `valuePolicy`/profile/version defaults). Select annotations by resolved profile/version via F07/F19; never use
  stale/conflicting docs/annotations or invent annotations for unannotated contracts; unknown arity/shape is never guessed. Validate/consume metadata schema coverage (legal
  kinds/directions/resolvers, unique non-conflicting roles after F17 dedup, owner IDs, provenance) and F16-pinned facts; F33 adds no facts to metadata. Tests cover every attachment shape,
  status/profile gating, migrated/deduped baseline consumption, unannotated contexts, stale-doc rejection, and coverage consumption.

### F33-R3 Asset index, exclusions, extension registry, and snapshot lifecycle

- Build an immutable per-game-root asset index from F06 AssetInventory/FileRecords over all non-excluded game-root files/directories, honoring F06 built-in layout exclusions and config
  excludes, then `[assets] exclude` (F04 gitignore-style patterns relative to config scope root via F06 matcher). `[assets] exclude` removes paths from the asset
  index/completion/hover/diagnostics and marks references status `excluded` with no missing diagnostic; it never suppresses Ruby/RBS/HLSL/config analysis or formatting. Data files
  remain an open set; no `[assets] include`.
- Classify each indexed path's extension case-insensitively against the metadata registry (kind, status `confirmed`/`observed`/`documented-unverified`/`unknown`, provenance/profile);
  retain exact raw disk names and canonical keys; never drop unknown/unverified-extension files; index directories needed for `directory` completion/diagnostics and `data/` overlay
  candidates. Indexing reads metadata/names only (no content reads) and never runs engine/SDK/network/processes; invalid-UTF-8/filename edge cases follow F06 safe handling. No
  unsupported-format diagnostics exist for existing extensions/unknown kinds; hover/status shows kind/status rather than asserting unsupported.
- Index is deterministic sorted/immutable/concurrent-reader safe, keyed per game root/scope with revision/config/exclusion context; CLI builds fresh per invocation and discards; LSP/M4
  reuses the same snapshot/query contract and updates in memory from F06 change events/cancellation with no persistent disk cache (M3-D10). Asset index/query work is cancellable,
  bounded, and never blocks editor request paths. Tests cover registry statuses/kinds/unknown-vs-missing/open data, case classification vs exact paths, directories/data,
  built-in/config/`[assets] exclude` suppression and asset-only scope, unknown/unverified retention, deterministic snapshots/cancellation/immutability, no content
  reads/writes/engine/network.

### F33-R4 Static Ruby slot extraction and conservative triggering

- Extract candidate asset references only from M1/F10/F12 AST/literal decoding and resolved annotated slots via F15/F18/F19 entity/type/symbol interfaces: resolve
  receiver/call/hash/tuple/collection/attribute to canonical metadata entity/contract/field IDs, then apply the matching annotation. Process only static string literals after Ruby
  string decoding (escapes/backslashes resolved per lexer literal rules) and permitted literal shapes; interpolated/dynamic strings, symbols (recorded as `symbol` status only where
  queried/`symbolsAllowed`, never missing), splats/double-splats, forwarded/computed arguments, unknown receivers/call shapes, unannotated params/keys/slots, output paths
  (`write_file`/`append_file`/screenshots/save files/`file-write`/`output*`), and render-target symbols are skipped with dynamic/symbol/ignored status and no diagnostics. No heuristics
  based on parameter/key name, string content, extension alone, or sample patterns.
- Respect `valuePolicy`/`symbolsAllowed`/`kind`/`direction`/`resolver` metadata exactly; `symbolsAllowed` permits render-target/primitive symbols as valid non-file values; unknown
  shapes are left to other providers without guessed asset checks. Ruby source `require`/`require_relative` use `ruby-source` resolution data/completion/hover/goto-def/status only: F33
  emits no missing-asset diagnostic for Ruby source load targets (M3-D9/F18 owns static require/load-graph absence policy; no duplicate load-graph diagnostics). Shader source `require`
  (`shader-source`) and `outputs.shader` paths (`shader-loader`) use the conservative loader rule; HLSL include resolution/diagnostics remain F34–F36. `outputs.shader.textures`
  render-target symbols are never asset paths.
- Resolution base is game root for assets/file APIs/shaders and containing file directory for `require_relative` (then canonicalized inside game root). Extraction is deterministic,
  cancellation-aware, bounded, and exposes per-reference records (entity/contract/field/annotation IDs, source span/raw literal, base, resolver/kind/direction/status/resolution) for
  diagnostics and data APIs. Tests cover every attachment shape (positional/keyword/rest/overloads/hash/tuple/collection/attr/audio/shader/file read/write/directory), static
  decoded/escaped literals, output/write/screenshot exclusion, symbols/symbolsAllowed/render targets, dynamic/interpolated/splat/unknown/unannotated skips, profile/status gating,
  stale-doc exclusion, no name/content heuristics.

### F33-R5 Canonicalization, data-overlay resolution, and resolution results

- Implement the canonical game-root-relative POSIX key algorithm exactly (strip leading `./` silently; collapse repeated `/`; remove interior `.`; resolve `..` lexically; remove
  trailing `/` for directory references; exact-case; preserve raw text/disk names/original literal; base per R4). `..` staying inside game root normalizes normally; `..` escaping,
  absolute `/foo`, Windows drive/UNC paths, and `~` prefixes classify `absolute`/`out-of-root`, never resolve against game root, never emit missing, and emit conservative path-validity
  warning in known game-root-relative contexts; NUL/control characters classify `path-syntax` without filesystem access.
- Resolve against indexed directory entries exact-case independent of host filesystem case sensitivity; compute case-insensitive candidate and literal-backslash candidate sets from the
  index, never `stat`-based case folding. Backslash after decoding is treated as separator candidate with `asset/non-portable-separator` warning; slash-normalized target primary;
  literal-backslash-only -> `literal-backslash-unverified` no missing; both -> ambiguity candidates/warning without auto-selecting a broken target. No exact hit but case-insensitive
  candidates -> `case-mismatch` warning (not missing), multiple variants ambiguous with exact winning if present, otherwise no auto-pick. Uppercase/whitespace naming warnings apply to
  reference and on-disk names deduplicated; Unicode exact code-point with optional unverified NFC/NFD mismatch warning; no auto-rename. Excluded paths resolve `excluded` with no
  diagnostic.
- Overlay rules: `resolver=file-read` data-first confirmed (`data/<key>` then game-root `<key>`, both -> data primary + game-root shadow note, hover/goto-def show both);
  `loader`/`shader-loader`/`shader-source`/directory/input loaders game-root primary (data-only -> `overlay-unverified`, no missing diagnostic, excluded from default completion; both ->
  game-root primary + data shadow/candidate note; neither -> `missing`); outputs/file-write never resolve existence/no missing input; static authoritative input slot
  (`loader`/`file-read`/`shader-loader`/`shader-source`/input-directory) with resolver outcome `missing` emits `asset/missing` (only confirmed/curated annotations; `ruby-source`
  excluded per R4). File-API overlay applies to canonical keys; shader require follows loader rule; Ruby source require stays game-root based.
- Resolution result carries `rawPath`, `canonicalKey`, `candidatePaths`, `resolutionStatus` (`resolved-exact`, `resolved-normalized`, `case-mismatch`, `literal-backslash-unverified`,
  `overlay-unverified`, `out-of-root`, `absolute`, `path-syntax`, `missing`, `dynamic`, `symbol`, `ambiguous`, `excluded`), `matchedPath` (or none), `warnings` (codes/status/candidates),
  `overlayStatus`/`primarySource`/game-root/data-existence flags, and matched index entries. Results are immutable/deterministic/queryable. Tests cover leading `./`, repeated `/`,
  interior `.`/`..`, in-root vs escaping `..`, absolute/drive/UNC/`~`, NUL/control (`path-syntax`), escaped-backslash/literal-backslash-only/both, Windows separators, exact vs case-mismatch vs multiple
  variants, uppercase/whitespace naming, optional Unicode normalization, excluded paths, all overlay combinations (game-only/data-only/both/neither), file-API vs loader precedence,
  outputs/writes excluded, and host-FS-case independence.

### F33-R6 Fixed provider-`asset` diagnostics, rule entries, and boundaries

- Fixed/stable provider-`asset` codes/severities (non-configurable; documented in metadata rule entries):
  - `asset/missing` — `warning` (authoritative static input path in known slot, resolver outcome `missing`; never for output/overlay-unverified/out-of-root/absolute/excluded/ruby-source);
  - `asset/case-mismatch` — `warning` (case-insensitive-only candidates; not missing);
  - `asset/ambiguous-path` — `warning` (multiple case variants without exact hit or slash/backslash candidate ambiguity; candidates listed);
  - `asset/non-portable-separator` — `warning` (backslash separator candidate; recommends `/`);
  - `asset/naming-policy` — `warning` (uppercase/whitespace in reference or on-disk asset name; no auto-rename);
  - `asset/unicode-normalization` — `warning` (optional unverified NFC/NFD mismatch warning; not resolved);
  - `asset/absolute-path` — `warning` (absolute/drive/UNC/`~` path in known game-root-relative context; conservative validity warning, never missing);
  - `asset/out-of-root-path` — `warning` (`..` escaping game root; conservative validity warning, never missing);
  - `asset/path-syntax` — `error` (NUL/control characters; no filesystem access);
  - `asset/overlay-unverified` — `hint` (loader/input reference existing only under `data/`; no missing diagnostic; not default completion);
  - `asset/limit-exceeded` — `error` (bounded index/resolution/candidate/analysis limit; deterministic partial status, no silent truncation).
- Register every code in F05/F17 metadata rules overlay/pack with title/original summary/default severity/provider `asset`/provenance/reviewer; update coverage/hash/goldens/provider
  registry docs. Provider `asset` non-configurable via `[lint.rules]`; F04 rejection returns provider-appropriate non-configurable-rule diagnostic; presets/rule config/inline directives
  never disable/suppress; CLI filters/report/exit use existing F03 semantics (unknown provider/rule exit `2`). No `asset/unsupported-format` code exists in v1 (existing
  unknown/unverified extensions produce no diagnostics; hover exposes kind/status). Tests/goldens cover catalog/metadata/registry, each code positive/negative exact
  code/severity/range/provider/message and suppression/exclusion edges, F04 rejection every rule, preset/directive immunity, CLI filters/fail-on, no unsupported-format diagnostics,
  output/overlay/absolute/out-of-root/ruby-source no missing diagnostics.

### F33-R7 Completion directions, kind semantics, and hover/go-to-definition data APIs

- Expose stable immutable data APIs (no LSP protocol/UTF-16) over the asset index/annotations/resolution results:
  - **Completion:** given annotated context `{assetKind, direction, resolver, symbolsAllowed, already-typed text}`, loader inputs offer only confirmed+observed statuses for the expected kind (sprites png/gif; audio ogg/wav/mp3; fonts ttf; shaders hlsl; shader suffix metadata); data/file inputs open-set (all game-root files); `file-read` includes both `data/` and game root with `data/` priority/provenance; shader-source/shader-loader offer confirmed hlsl; ruby-source offers game-root Ruby source files per F18/metadata (no `data/`); output/output-directory fields offer no input-asset completion in v1; partial/unverified annotations supply informational hints only with no filtered assumptions for unannotated contexts. Render-target/primitive symbols remain valid where `symbolsAllowed` (symbol completion belongs to symbol/HLSL providers, not asset file completion). Data-only loader candidates are excluded from default guaranteed completion; optional unverified/all-files group only behind a consumer flag with data provenance. Insert text is canonical `/` relative path preserving typed `./`, never backslashes/altered case; no source edits/insertion protocol in M3.
  - **Go-to-definition/document link:** exact matches resolve to matched indexed path/location data; case-mismatch/literal-backslash/overlay-unverified candidates are jumpable with visible status and candidate list, never presented as portable confirmed assets; file-read data/game both show candidates with data primary/game shadow status; loader data-only jumps as unverified; outputs/excluded/out-of-root/absolute/missing return no definition target (status only); no external filesystem path targets.
  - **Hover:** returns raw/canonical path, asset kind, extension registry status/provenance, resolution status, matched/candidate paths, overlay status/primary source, naming/case/ambiguity/path warnings, and ownership/annotation metadata for authoritative contexts; unknown/unverified existing files show kind/status/unverified (never unsupported-format claim); dynamic/symbol/unannotated contexts report skipped status if queried. APIs are immutable/thread-safe/cancellable, deterministic sorted candidates, range/UTF-16 conversion deferred to M4; queries on partial/unresolved inputs never panic. Tests/goldens cover directions/kinds/resolvers/symbolsAllowed/typed-`./` preservation/data priority/open-set/loader flags/partial hints and completion/go-to-def/hover outcomes for exact/mismatch/backslash/overlay/both/missing/out-of-root/excluded/dynamic/symbol/unannotated; no LSP imports.

### F33-R8 CLI provider integration, snapshot boundaries, and non-goals

- Wire provider into shipped default analyzer for `lint` alongside source analysis: analyze Ruby files in targeted game roots/directories/explicit targets with selected
  annotations/profile and game-root asset index; CLI builds fresh per-invocation immutable index/snapshot and discards it; multiple/nested game roots isolated with no cross-root
  leakage; cancellation/limits follow F03. No new commands/flags; `fmt`/`doctor` unchanged (unless existing additive metadata/doctor coverage hooks expose asset coverage without exit
  changes); no separate asset command.
- Diagnostics flow through existing text/JSON/SARIF rendering/order/dedupe/exit/fail-on/provider-rule filters via metadata registry; `[assets] exclude` suppresses only asset
  index/diagnostics/completion/hover, leaving source/config/HLSL diagnostics unaffected. No asset fixes exist: CLI `--fix`/`--unsafe-fixes` never rewrites source/files, renames/moves
  assets, or creates missing files; `fmt` never touches assets. Missing/partial/malformed Ruby inputs and unknown/annotated gaps never abort other analysis; no Go errors except
  cancellation/internal per F03. M4 integrates through F19/F06 immutable snapshot/change interfaces and F33 query data APIs; F33 emits no LSP protocol/capabilities and no persistent
  disk cache (M3-D10). F18 load graph/source resolution and F34–F36 HLSL texture/render-target symbol resolution remain separate, consuming/joining shared canonical keys/IDs without
  duplicate diagnostics. Tests/goldens cover CLI provider default-on alongside syntax/lint/rbs/types, provider/rule filters/exclude/fail-on/exit/JSON/SARIF/text, asset-only `[assets]
  exclude`, multi-root isolation, no new commands/flags, `--fix` no-writes/essential diagnostics unchanged, snapshots/determinism/cancellation, M4 mock consumer APIs.

### F33-R9 Limits, performance, security, and host-FS independence

- Define finite internal limits with documented safe defaults (no new `zilant.toml` keys): indexed entry/directory count/bytes (reuse F06 traversal limits), per-reference
  candidate/ambiguity lists, diagnostics/analysis counts, resolution cache/queue bounds; exceedance yields deterministic `asset/limit-exceeded` error/status and bounded partial results,
  never silent truncation/panic/hang. Cancellation checked in indexing/extraction/resolution; no wall-clock timeout/global state.
- Indexing is bounded and linear in non-excluded files (F06 pruning); resolution uses precomputed exact/case-insensitive/backslash/data maps rather than per-reference filesystem scans
  or folder walks; no quadratic candidate enumeration; metadata annotation lookup indexed by entity/field IDs. No file content reads for indexing, no
  execution/writes/network/SDK/processes; untrusted paths treated safely (NUL/control/Unicode/invalid bytes per shared/F06 rules, messages sanitized). Host-FS-case
  independence/determinism: outcomes identical on case-sensitive/case-insensitive Linux/macOS/Windows and fake-FS simulations; exact-case comparison uses indexed entry names only; no
  locale/readdir/map-order/host dependence; byte/range positions match shared model. Benchmarks/baselines for cold/warm index build, 1,000-line Ruby asset extraction/resolution,
  data-overlay/index lookup and CLI combined lint with assets, `ReportAllocs`, 20% policy, DESIGN §1.8 validation; race/determinism/cross-platform goldens required.

### F33-R10 Fixtures, goldens, fuzzing, benchmarks, coverage, and documentation

- Create original MIT synthetic fixtures under `testdata/fixtures/f33/` with flat manifest/provenance per F01/F02: game roots covering registry statuses/kinds/unknown extensions,
  uppercase/whitespace/Unicode names, case variants, literal-backslash filenames, data-overlay-only/both/neither, excluded patterns, all annotation attachment
  shapes/kinds/directions/resolvers/statuses, output/write/screenshot/symbol/dynamic/interpolated/splat/unknown/unannotated contexts, static decoded Ruby paths/source+shader resolvers,
  host-FS-case simulations; no SDK content/copies.
- Deterministic goldens for resolution results/statuses/warnings, diagnostics text/JSON/SARIF, completion/insert-text, go-to-definition/document links, hover, asset index snapshots,
  annotation coverage and CLI integration. Deterministic machine-readable provider coverage report (e.g. `docs/research/m3/asset-coverage.json` + docs summary) enumerating annotation
  counts by kind/direction/resolver/status/entity, unannotated path-like candidates, missing owning IDs, stale docs, sample leads as F05/F17 coverage, resolution status counts,
  data-only overlay candidates, unverified/unknown extensions and excluded paths; validate against F05/F17 pack/coverage golden snapshots offline.
- Add `FuzzAssetPath` driving path strings/literals/canonicalization/resolution/index queries on arbitrary bytes/Unicode/separators; invariants: no panic/hang, deterministic bounded
  sorted results, canonical key lexical invariants (no leading `./`, repeated `/`, interior `.`/trailing `/` where applicable, no out-of-root escape), legal statuses, no host FS access
  beyond injected index, invalid UTF-8/NUL/control safe, limit/cancellation graceful; seeds all platforms + required 5s Linux amd64 smoke.
- Benchmarks/baselines per F02/M3-D20 for asset index build (large nested/ignored trees), data/folder lookups, 1,000-line Ruby extraction/resolution, combined lint path; document linear
  scaling/allocations and validate DESIGN §1.8 ~150 ms envelope; no wall-clock unit assertions. Update docs (`docs/assets.md` or dedicated provider doc for
  registry/resolution/canonicalization/overlay/gating/completion/APIs/limits, plus `docs/cli.md`, `docs/diagnostics.md`, `docs/metadata.md`, `docs/config.md` `[assets] exclude`,
  `docs/ci.md`, M3 docs) and `docs/requirements/milestone-3-traceability.md` mapping F33-R1..R10/M3 decisions to files/tests/evidence; fold in F16 `docs/research/m3/` facts; required CI
  offline/deterministic/SDK-free; traceability/evidence recorded for implementation sign-off.

## 5. Dependencies and interfaces

- **F01/F16/F17:** asset registry/data-overlay/canonical path/annotation facts F01-AST-01..32; F16 pinned M3 facts/unknowns in `docs/research/m3/`; F17 additive annotation/path-policy
  curation/coverage read via F05 metadata APIs; no hardcoded facts/stale docs.
- **F04/F05:** effective `[assets] exclude` patterns/scope root/pattern matcher semantics (F04/F06), metadata schema v1 asset/annotation sections/rule entries/coverage/canonical
  pack/goldens; F33 adds no config schema key/table.
- **F03:** CLI default analysis/targets/filters/fail-on/exit/text/JSON/SARIF/no new commands/flags/fmt never-asset/fix no-write semantics; F33 supplies provider `asset`
  diagnostics/data.
- **F06:** game-root/AssetInventory/FileRecords/canonical FileIDs/exclusions/matcher/FS abstraction/change events; F33 consumes rather than duplicates discovery/canonicalization logic.
- **F07/F15/F18/F19:** resolved profile selection; M1/F15 AST/literal decoding/type/semantic/entity resolution; F18 load-graph/source-resolver boundary (no duplicated require missing
  diagnostics); F19 immutable per-game-root snapshot/query/symbol/render-target integration conventions and M4 change-event reuse.
- **F27/F28/F34–F36/F20–F26:** non-configurable provider/rule boundary and inline suppression exclusion; no asset lint rules/duplicates; HLSL owns texture/render-target symbol
  diagnostics; M4 consumes completion/hover/go-to-def data APIs without F33 protocol/edits. F33 does not preempt metadata curation (F05/F17), discovery (F06), parser/RBS/HLSL
  (F08–F15/F34–F36), load graph (F18), semantic index (F19), config (F04), CLI/LSP (F03/M4), lint rules/fix engine (F27/F28), formatter, or asset fixes/renames.

## 6. Acceptance criteria

- Metadata-driven registry/annotation adapter and gating: confirmed/curated activate completion/go-to-def/hover/missing; partial/unverified hints only; all attachment
  shapes/kinds/directions/resolvers/symbolsAllowed/profile-version selection; no heuristics, hardcoded facts, stale docs, or unsupported-format diagnostics.
- Asset index builds per game root from F06 inventory respecting built-ins/config excludes/`[assets] exclude`; extension classification case-insensitive with exact stored names; open
  data/files and unknown/unverified retention; directories/data overlay indexed; immutable/fresh CLI/in-memory snapshot boundaries; no content reads/writes/engine/network/cache.
- Static extraction only in annotated slots; static literal/decoded Ruby paths; dynamic/interpolated/symbols/splats/unknown/unannotated/outputs/render-target symbols skipped/never
  missing; source/shader resolver boundaries implemented; canonicalization/overlay/resolution statuses/warnings/results exact including
  backslash/case/Unicode/absolute/out-of-root/NUL/control/excluded/host-FS independence.
- Fixed provider-`asset` codes/severities/metadata rule entries/F04 rejection/preset-and-directive immunity/CLI filters/exit implemented; no missing for
  output/overlay-unverified/out-of-root/absolute/excluded/ruby-source; no asset fixes; `[assets]` exclusion asset-only; CLI default provider integration without new commands/flags.
- Completion/hover/go-to-definition data APIs implement directions/kinds/resolvers/symbolsAllowed/`data/` priority/open-set/loader flags/partial hints/canonical insert paths with no LSP
  protocol or edits; tests cover every status/outcome and malformed/partial inputs.
- Fixtures/manifests/licenses, host-FS-case independence, goldens, `FuzzAssetPath` seeds/invariants, benchmarks/baselines under 20% policy, DESIGN §1.8 validation, coverage
  reports/annotation counts/golden pack-coverage, docs synchronization/traceability/evidence, M3-D19 stdlib-only/no-new-dependency and M3-D21 compatibility constraints pass on F02
  offline CI matrix; user sign-off recorded.

## 7. Out of scope

- LSP protocol/capabilities/completion/hover/go-to-definition transport/code actions (M4/F20–F26); F33 provides data APIs only.
- Source rewrites/file renames/moves/cross-file refactors/create-missing-asset fixes/automatic format changes; asset generation; asset file formatting; persistent disk index cache;
  separate asset CLI command/flags.
- Metadata schema/generator/annotation curation (F05/F17), workspace/file discovery/canonical IDs/matcher (F06), parser/RBS/HLSL/type/load-graph/semantic index internals
  (F08–F19/F34–F36), config parsing/effective config (F04), CLI shell/rendering/new schemas (F03), lint rules/fix engine (F27/F28), formatter.
- Heuristic name/content/parameter-based asset detection; dynamic/interpolated/splat/computed path evaluation; unsupported-format diagnostics for existing extensions; engine/SDK/project
  execution/probes, network/telemetry, new dependencies/cgo/WASM/vendoring, new `zilant.toml` keys/tables.

## 8. Resolved planning decisions applied

| Decision | Application in F33 |
|---|---|
| M3-D1/D3 | Headless M3 asset provider with immutable snapshots/structured diagnostics/data APIs reusable by M4; no LSP protocol/edits; F33 assigned asset path provider only. |
| M3-D2 | F16 fact-pin addendum records remaining asset/annotation/path facts/unknowns under `docs/research/m3/`; F33 folds results into requirements/docs; conservative statuses/overlays stand until facts change deliberately. |
| M3-D4 | F17 curates only required asset/path/annotation metadata additively; only confirmed/curated annotations activate missing/completion/go-to-def/hover; partial/unverified are informational; F33 stays silent where authority is partial/unknown. |
| M3-D9 | F33 does not emit missing-asset diagnostics for Ruby source `require`/`require_relative` (`ruby-source` status/data only); F18 load graph owns absence/status; shader source/loader paths follow conservative loader rule. |
| M3-D10 | Asset index is a per-game-root immutable snapshot; CLI builds fresh and discards; M4 reuses/updates in memory with cancellation/no persistent disk cache. |
| M3-D11 | Inline suppression directives apply only to provider-`lint` rules; provider-`asset` diagnostics are never suppressible. |
| M3-D15 | Separate provider `asset`; metadata-driven static-only resolution; fixed non-configurable codes/rules rejected in `[lint.rules]`; preset/directive immunity; CLI filters; `[assets] exclude` suppression; confirmed/curated-only missing/completion/go-to-def/hover; partial/unverified hints; static literal/decoded annotated slots only; skip dynamic/symbols/splats/unknown/unannotated/output/render-target; canonicalization/overlay/backslash/case/naming/Unicode/out-of-root/absolute/NUL rules + result fields; no fixes/renames/create; canonical `/` completion insert; data APIs only/no LSP. |
| M3-D17 | Not applicable to F33 (HLSL stage/profile conservatism and texture/render-target symbol diagnostics belong to F34–F36; F33 skips render-target symbols and emits no HLSL diagnostics). |
| M3-D19 | Stdlib-only pure-Go implementation with existing approved dependencies; no new libraries/cgo/WASM/YAML/LSP; no execution/network/SDK; reuse F04/F05/F06/F19 interfaces. |
| M3-D20 | Original MIT synthetic asset/config corpus/fixtures with manifests; host-FS-case-independent tests; deterministic goldens; `FuzzAssetPath` seeds/invariants + 5s Linux smoke; limits/race/determinism tests; benchmarks/baselines under 20% policy and DESIGN §1.8 validation. |
| M3-D21 | Metadata schema v1 additive only; `zilant.toml` schema v1 unchanged (no new asset keys); CLI/JSON/SARIF/schemaVersion compatibility; stable provider/codes/rule IDs once shipped; additive docs/goldens only. |
| M3-D22 | Deterministic annotation/provider coverage reports/golden pack-coverage, synchronized docs (`assets`/`cli`/`diagnostics`/`metadata`/`config`/`ci`/M3 docs), fixtures/licensing/provenance, M3 traceability and sign-off evidence; required CI offline/deterministic/SDK-free. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F33 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F33 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; this requirement's implementation has not started; implementation sign-off and acceptance evidence will be recorded in `docs/requirements/milestone-3-traceability.md` when implementation lands.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 provider/metadata facts captured 2027-01-01; legacy annotation migration M3-GAP-012/029, shader suffix metadata M3-GAP-013/028, and runtime path/overlay uncertainties M3-GAP-028 keep raw legacy entries non-authoritative and conservative behavior; F33 scope unchanged.
