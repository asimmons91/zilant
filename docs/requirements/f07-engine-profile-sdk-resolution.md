# F07 — Engine Profile and SDK Resolution

- **Status:** Approved (user sign-off 2026-12-30; all ten review questions resolved)
- **Milestone:** 0 — Enablers and foundations
- **Type:** Engineering foundation (target version/profile matching, SDK discovery/
  inspection, tier resolution, source tracking, warnings, multi-root resolution)
- **Design references:** `docs/DESIGN.md` §§1.7, 1.9, 2.3–2.7, 4.8, 7.1, 7.2, 7.5,
  7.7
- **Inputs:** Approved F01 release/tier/SDK research and decisions, F02 build/CI
  foundation, F03 CLI/UX, F04 config subsystem, F05 metadata pack/core metadata,
  F06 project/workspace discovery, and F07 review decisions Q1–Q10
- **Consumers:** F03 (CLI/LSP/doctor/version output and exits), F04 (effective
  override/source/range inputs), F05 (profile registry/tier metadata), F06
  (workspace/game-root/SDK-layout/FS context), F13–F15 and F27–F36 (version-
  sensitive/tier-aware diagnostics/completion), release/doctor metadata

## 1. Purpose

Define and implement Zilant’s engine resolution layer: canonical DragonRuby version
parsing/ordering/equality and profile selection (exact/floor/edge/unparseable/
inferred), target-version source precedence and mismatch handling, read-only local
SDK discovery/inspection and build provenance, tier resolution without heuristic
license inference, immutable per-scope `ResolvedEngine` snapshots, structured
resolution warnings/statuses, and consumer/doctor/CLI/LSP integration contracts.

F07 resolves data; it does not parse project config (F04), generate/load metadata
pack content (F05 owns profile registry/tier metadata), discover workspace/game
roots/canonical paths (F06), execute DragonRuby/SDK/project code, scan proprietary
binaries, or render CLI/LSP UI (F03). F07 never writes files, uses network, or
fetches/discovers DragonRuby releases.

## 2. Locked inputs and constraints

- **Version policy (F01):** canonical release target grammar
  `^[0-9]+(\.[0-9]+)*$` after trimming whitespace/newline, no leading zeros except
  `0`, no leading `v`/suffixes/prerelease/build labels; numeric component ordering
  with missing trailing components zero (`7.25 == 7.25.0`, `7.25 > 7.9`); profile ID
  `dragonruby-<raw bundled version>`; exact/floor/unparseable/newest fallback rules;
  version-sensitive diagnostics enabled only on exact profile match.
- **Sources/ownership:** F05 owns bundled profile registry/IDs/metadata/tier matrix;
  F04 owns effective config/CLI/LSP override values/source/ranges; F06 owns
  workspace/game-root/SDK layout/canonical paths/FS abstraction; F03 owns CLI/LSP/
  doctor rendering/exit codes; F27+ consumes resolution flags/tier/profile IDs.
- **SDK discovery precedence (DESIGN §2.4):** explicit project config `sdk-path` >
  LSP client setting (LSP only; CLI skips) > `ZILANT_DRAGONRUBY_PATH` env >
  workspace-local/vendored candidates > PATH executable > conservative OS standard
  locations > none. Discovery is read-only static inspection only; never executes
  DragonRuby or project code; no binary reverse engineering/string scraping/network.
- **SDK validity:** readable directory whose `docs/version.txt` and top
  `CHANGELOG-CURR.txt` version both parse canonical and agree numerically;
  `VERSION.txt` date/git SHA optional build provenance. Invalid configured explicit
  SDK source stops fallback with warning/status; invalid opportunistic candidates
  are skipped (recorded for doctor verbose).
- **Tier policy (F01):** precedence CLI `--tier` > config `[engine] tier` > reliable
  static SDK/license signal > `unknown`. No static tier marker exists in inspected
  SDK; never infer Indie/Pro from Pro SDK directory/source manifest/samples/
  binaries/changelog/env/runtime execution. Current SDK signal unavailable;
  unknown suppresses tier-dependent consumer behavior.
- **No SDK normal:** absence of local SDK is normal (bundled metadata works); unset
  target with no SDK selects newest bundled profile inferred/quiet (no lint/LSP
  warning) and disables version-sensitive diagnostics; doctor shows status.
- **Read-only/safety:** bounded reads only (`docs/version.txt`, first line of
  `CHANGELOG-CURR.txt`, optional `VERSION.txt` fields); no EULA/license-key reads,
  no SDK content copied/logged, no writes/network/process/engine execution.
- **Multiple roots:** multiple/nested game roots resolve independently using their
  F04 config scope/overrides; no cross-root config/SDK/profile/warning/cache
  leakage; CLI flags override all invocation targets per F03/F04.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Version module | Canonical version parser/comparator/equality/validation (trimming, grammar, numeric ordering, profile ID helpers), shared with F05/generator; detailed invalid-reason reporting |
| Resolution engine | Target/source precedence, exact/floor/edge/unparseable/inferred profile matching against F05 registry, version-sensitive flag/confidence, tier resolution, immutable `ResolvedEngine` per scope/root |
| SDK discovery service | Source precedence/config/client/env/workspace-local/PATH/standard candidates, relative path root resolution, explicit vs opportunistic invalid handling, platform candidate table, fake FS/env/platform injectable |
| SDK inspector | Bounded read-only validation of `docs/version.txt`/`CHANGELOG-CURR.txt`/optional `VERSION.txt`; statuses/reasons/build provenance; no execution/scraping/EULA reads |
| Tier resolver | CLI/config/verified-future-SDK-signal/unknown resolution, source tracking, no static inference; interface for F05 profile-defined static signals |
| Warning/status model | Stable `engine/*` codes/severity/fields/messages/config-field location metadata, per-root deduplication/ordering, CLI/LSP/doctor integration hooks |
| Resolution manager/cache | Per-scope immutable snapshots, thread-safe caches keyed by canonical SDK path/content fingerprint/config/workspace revision, atomic updates on F04/F06/client changes, refresh API |
| Tests/fixtures/docs | Synthetic MIT fake SDKs/platform tables/env/FS/config/registry mocks; version/SDK/tier/multi-root/warning/fuzz/race/performance tests; optional maintainer real-SDK smoke helper; resolution matrix/API/warning docs |

## 4. Functional requirements

### F07-R1 Scope, ownership boundary, and resolved-engine contract

- F07 owns target version parsing/ordering/equality/profile matching, target
  precedence/mismatch/unset/no-SDK resolution, SDK discovery/inspection, tier
  resolution, structured warnings/statuses, source tracking, and per-scope
  resolution snapshots/caching.
- F07 consumes F05 read-only profile registry/query APIs and tier metadata, F04
  effective config/CLI/LSP override values/sources/ranges, F06 workspace/game-root/
  SDK-layout context/canonical paths/FS abstraction, and F03/F27 consumer
  interfaces. F07 does **not** parse TOML/config (F04), generate/load metadata packs
  (F05), discover game roots/workspaces/files (F06), render CLI/LSP/doctor output
  or decide exit codes (F03), implement lint rules/tier badges/type checks (F27+),
  or manage SDK metadata refresh (F05 maintainer generator).
- `ResolvedEngine` immutable result per game-root/config scope includes: scope/
  game-root/config/workspace revision identity; requested target raw/value/source/
  status; selected profile ID/raw bundled version/match kind/confidence;
  `versionSensitiveDiagnosticsEnabled` boolean; resolved tier + tier source/status;
  SDK discovery result/selected SDK info/status/candidates/mismatch; structured
  warnings/status messages tied to source/config-field metadata; resolution
  revision/fingerprint. Read-only/thread-safe/deterministic; consumers receive
  snapshots, never mutate global resolution state.
- **Acceptance:** interface/mocks tests show F07 consumes F04/F05/F06 contracts and
  exposes typed result fields to F03/F27+; boundary docs/test no config/metadata/
  workspace parsing, no UI rendering, no execution/network/write.

### F07-R2 Version grammar, ordering, equality, profile matching, and fallback matrix

- Implement canonical version utility per F01: trim leading/trailing whitespace/
  newline for parsing; require `^[0-9]+(\.[0-9]+)*$` with components ASCII decimal,
  no empty components/leading zeros (except component `0` itself), no signs/
  leading `v`/suffix/prerelease/build labels; preserve raw input/bundled spelling
  for display/profile IDs; compare components numerically left-to-right with
  missing trailing components zero; numeric equality implies exact match even when
  raw spellings differ (`7.25` == `7.25.0`); no heuristic reinterpretation of
  non-canonical forms.
- Profile selection matrix against F05 bundled profile registry (unique numeric
  versions guaranteed by F05):
  - **Exact match** (canonical numeric requested equal to bundled profile): select
    that bundled profile; match kind `exact`; confidence exact;
    `versionSensitiveDiagnosticsEnabled=true`; no version warning.
  - **Canonical numeric not bundled:** select floor profile = highest bundled
    version numerically ≤ requested; if requested below all bundled → oldest
    bundled (`oldest-edge`); if above all → newest bundled (`newest-edge`); use
    floor/edge match kind; `versionSensitiveDiagnosticsEnabled=false`; generate one
    `engine/version-unbundled` warning/status naming requested target and selected
    profile.
  - **Explicit non-canonical/unparseable target** (including set-but-empty/
    whitespace string): select newest bundled profile (`newest-bundled-
    unparseable`); `versionSensitiveDiagnosticsEnabled=false`; generate one
    `engine/version-unparseable` warning/status naming raw value and reason (empty/
    whitespace, leading `v`, suffix/prerelease, leading zero, invalid characters,
    etc.); never guess ordering/interpret `v`/suffixes; analysis continues.
  - **Unset target + valid detected SDK version:** apply exact/unbundled/
    unparseable rules above to SDK version; exact → exact/enabled, canonical
    unbundled → floor warning/suppressed, SDK version unparseable/invalid handled
    per R5.
  - **Unset target + no SDK:** select newest bundled profile (`inferred-newest`);
    `versionSensitiveDiagnosticsEnabled=false`; status only, no warning (R3/R7).
  - **No/missing/corrupt bundled profile registry:** internal/unrecoverable
    metadata error surfaced clearly (F05 loader should prevent); do not invent a
    profile/fallback if registry unusable.
- **Acceptance:** unit/property/fuzz tests cover trimming/grammar/ordering/
  equality/padded components/leading-zero/empty/`v`/suffix/invalid chars/floor/edge
  clamps/unparseable fallback/exact numeric raw mismatch/profile IDs/warning codes/
  version-sensitive flag; no network/version fetch/fabricated profile.

### F07-R3 Target-version source precedence, mismatch handling, unset/no-SDK rules

- Target version source precedence per F03/F04/DESIGN:
  1. CLI `--engine-version` (per-invocation/session override, source `cli`);
  2. project config `[engine] version` including explicit `--config` (source
     `config`);
  3. detected valid local SDK version when target unset (source `sdk`);
  4. newest bundled profile inferred fallback when no explicit target/SDK (source
     `inferred`).
  Preserve raw requested value/trimmed parsing; source tracked; CLI flags never
  written to config and apply to all invocation targets per F03/F04.
- **Explicit target present (CLI/config):** configured target wins over detected
  SDK; resolve via F07-R2. If a valid canonical SDK version is detected and both
  explicit target and SDK version are canonical numeric and differ numerically,
  emit one informational `engine/sdk-version-mismatch` warning/status naming
  configured target and detected SDK version (no mismatch warning when numerically
  equal, SDK absent, or SDK invalid/unparseable—SDK issues reported separately).
  Version-sensitive flag follows configured target exactness, not SDK.
- **Unset target + valid SDK version:** resolve SDK version via R2 (exact/unbundled/
  unparseable); no configured-target mismatch warning. **Unset target + no SDK
  found:** select newest bundled inferred profile, `versionSensitiveDiagnosticsEnabled
  =false`, status `inferred-newest` only; no CLI/LSP warning/diagnostic (normal
  zero-config/bundled-only behavior); doctor/verbose shows SDK none/inferred/
  version-sensitive suppression. Invalid explicit configured SDK path is handled
  per R4/R5 and does emit invalid-configured status/warning.
- **No startup failure** for version mismatch/unparseable/unbundled/invalid SDK;
  analysis continues with selected profile/fallback; multiple roots resolve
  independently (R8); warnings do not change CLI findings exit codes except doctor
  setup-problem exit per F03.
- **Acceptance:** resolution matrix tests for CLI/config/SDK/inferred precedence,
  explicit target unbundled/unparseable/empty, exact numeric SDK/target alias,
  mismatch numeric/equal/no-SDK/SDK-invalid, no-SDK quiet status/flag, multiple
  sources/source tracking/warnings/codes; no writes/startup failure.

### F07-R4 SDK discovery source precedence, candidate locations, and invalid explicit paths

- Implement DESIGN precedence deterministically:
  1. **Project config `[engine] sdk-path`** (F04): relative to config scope root or
     absolute; no `~`/environment expansion; explicit source `config`.
  2. **LSP client/editor setting** (LSP only; CLI skips): optional explicit path
     string supplied via F07 client-setting API; relative paths resolved against
     the relevant LSP workspace root; exact editor setting/initialization key
     finalized with LSP feature/F20. No CLI flag.
  3. **Environment `ZILANT_DRAGONRUBY_PATH`** (no established DragonRuby env
     convention found; single path string, no PATH-list splitting): relative paths
     resolved against CLI cwd or relevant LSP workspace root; empty/unset treated
     absent; source `env`.
  4. **Workspace-local/vendored candidates:** F06-detected SDK root for full-SDK
     layout if present; otherwise fixed ordered candidates relative to each
     workspace root without wildcard/recursive search: workspace root itself if
     valid SDK, `.dragonruby-sdk/`, `sdk/dragonruby/`, `vendor/dragonruby/`,
     `dragonruby/`.
  5. **Executable on `PATH`:** static lookup for `dragonruby`/`dragonruby.exe` in
     PATH entries (no execution); resolve symlink/parent and accept only if parent
     is a valid SDK root; invalid/non-SDK skipped.
  6. **Conservative per-OS standard locations** (fixed platform table, no recursive
     home search, tested via synthetic fake paths/platform injectable): Linux
     `/opt/dragonruby`, `$HOME/dragonruby`, `$HOME/.local/share/dragonruby`; macOS
     `/Applications/DragonRuby`, `$HOME/Applications/DragonRuby`,
     `$HOME/dragonruby`; Windows `%ProgramFiles%\DragonRuby`,
     `%ProgramFiles(x86)%\DragonRuby`, `%LOCALAPPDATA%\DragonRuby`,
     `%USERPROFILE%\dragonruby` (list documented/refinable as metadata/docs; no
     recursive scan).
  7. None → SDK absent (normal).
- **Validity/handling:** explicitly configured sources (1–3): if set but missing/
  unreadable/not a valid SDK, record `engine/sdk-invalid-configured` status/warning
  naming source/path/reason and **stop fallback** (do not silently choose a
  lower-priority SDK); analysis continues without SDK using target/bundled
  fallback. Opportunistic candidates (4–6) missing/invalid/unreadable are skipped
  in order, first valid wins; invalid candidates recorded for doctor verbose only
  (no noisy warnings). Empty/unset optional sources treated absent; explicit
  config `sdk-path=""`/invalid path is invalid-configured (not silent absence).
  SDK inspection uses F06 FS abstraction/path safety; explicit configured SDK
  path may be external to workspace (read-only allowed); no execution/network/
  writes. Report selected canonical SDK path/source/status/candidates to doctor.
- **Acceptance:** fake FS/config/client/env/PATH/platform tests cover full
  precedence/first-valid/invalid-explicit-stop/invalid-opportunistic-skip/relative
  roots/include F06 full-SDK layout/PATH executable symlink parent/standard
  locations/env empty/LSP client/CLI skips client/no recursive search/no
  execution/network/writes; source/path status assertions.

### F07-R5 SDK validity/identity inspection, build provenance, error states, caching/refresh

- SDK validity: readable directory whose `docs/version.txt` content trims/parses
  canonical and whose top version in `CHANGELOG-CURR.txt` trims/parses canonical
  and is numerically equal; missing/unreadable/unparseable/disagreeing version
  files yield SDK status `invalid-version` with specific reason. Never guess release
  version from `VERSION.txt`, directory name, executable/binary strings, or
  network.
- `VERSION.txt` optional build provenance: parse `date:`/`git:` fields when present;
  missing/malformed → `provenance-unavailable` status (version identity/per profile
  resolution may still be valid); expose SDK release raw version, build date/git
  SHA parsed as provenance, canonical SDK root/source/status/warnings for F03
  version/doctor. Do not read/copy EULA/license keys/private files or parse SDK
  metadata content for profiles (F05 owns metadata packs).
- Bounded read-only inspection: read only required bounded files/first lines
  (`docs/version.txt`, top line/section of `CHANGELOG-CURR.txt`, optional
  `VERSION.txt`); enforce file-size/line/read limits with typed error statuses;
  handle UTF-8 optional BOM/LF/CRLF invalid encoding/read errors without panic or
  secret/EULA content in logs. No recursive directory walk/binary inspection/
  process execution/network/writes.
- Caching/refresh: CLI one-shot fresh resolution; LSP re-resolves on F04 config/
  override changes, F06 workspace/game-root changes, client setting updates, and
  explicit refresh; env/PATH are process inputs re-read only through injected
  environment snapshot/refresh; optional cache keyed by canonical SDK path +
  file metadata/content fingerprint + config/workspace revision, thread-safe and
  invalidated on relevant changes; configured-path invalidations never masked by
  cache; no continuous SDK filesystem watchers required v1.
- **Acceptance:** synthetic fake SDK tests cover valid docs/version+changelog
  agreement/BOM/CRLF/trimming, missing/unreadable/mismatch/invalid-version, optional/
  malformed/missing VERSION provenance, read/encoding/limit errors, caching/
  invalidation/refresh/concurrency, no EULA/license-key reads, no execution/network/
  writes.

### F07-R6 Tier resolution precedence, no-inference rule, and future verified SDK signal

- Tier enum `standard|indie|pro|unknown`; source enum `cli`, `config`, `sdk-signal`,
  `unknown`. Precedence: CLI `--tier` > project config `[engine] tier` > reliable
  static SDK/license signal > `unknown`. Invalid CLI/config tier values rejected
  before F07 by F03/F04 (CLI usage exit `2`; config schema error); F07 consumes
  validated values/sources and returns tier/source/status.
- Current inspected SDK has no reliable static license/tier marker and
  `version_pro?` is runtime-only/cannot distinguish Indie vs Pro; therefore
  `sdk-signal` is unavailable in current profile and merely having a Pro SDK/
  source-manifest/research sample/project file/executable/changelog tag does not
  infer tier. Pro SDK folder/binary/string scraping/execution/network/license API
  probing is prohibited. Missing CLI/config → `unknown`.
- Future extension: F05 profile metadata may define verified static SDK signal
  descriptors (path/file/key/value mapping to tier, provenance/evidence); if
  present, F07 evaluates them read-only and returns `sdk-signal` only when
  unambiguous; missing/conflicting/invalid signals → `unknown` + status, never
  guess. F07 returns tier/source/evidence status; F05 tier matrix + F27+ consumers
  apply unknown/definitive behaviors (no tier lint/filtering/badges from uncertain
  signals).
- **Acceptance:** tests cover CLI/config precedence/source, absent→unknown,
  Pro-SDK/fixtures/executable/source-manifest never infer, future mock metadata
  signal valid/conflicting/invalid, unknown status/source; invalid values rejected
  by F03/F04 mocks; no execution/scraping/network.

### F07-R7 Warnings/status model, deduplication, and CLI/LSP/doctor integration

- F07 returns structured warnings/status records: stable `engine/*` code,
  severity (`info`/`warning`), message, requested raw/value/source, selected
  profile ID/version, related SDK version/path, optional source config field ID/
  path/range information from F04, resolution phase/root; deterministic sorted
  order and one warning per distinct issue per root/resolution.
- Conditions/codes:
  - `engine/version-unbundled`: explicit/SDK canonical numeric unbundled → floor/
    edge profile warning + version-sensitive suppressed;
  - `engine/version-unparseable`: explicit unparseable/empty target (or unparseable
    SDK version when no explicit target) → newest bundled fallback warning/
    suppressed;
  - `engine/sdk-version-mismatch`: explicit configured numeric target differs
    numerically from detected valid SDK version → one informational warning/status,
    configured target wins;
  - `engine/sdk-invalid-configured`: explicitly configured SDK source invalid/
    missing/unreadable/invalid identity → warning/status + no lower fallback;
  - `engine/sdk-version-invalid`: unset target + detected SDK identity/version
    invalid/unparseable → SDK warning/status + newest bundled fallback/suppressed
    (combine/deduplicate with version-unparseable per deterministic rule, e.g.
    emit SDK-invalid + unparseable fallback without duplicate messages);
  - no warning for `inferred-newest` when no SDK/unset target (status only);
    `provenance-unavailable` is status/verbose/doctor detail not lint warning.
- Delivery/integration (F03 owns exact rendering/exit): CLI non-fatal warning lines
  to stderr; warnings never make lint/fmt exit non-zero solely for warning status;
  fatal config/usage/internal errors remain F03 exit `2`. LSP diagnostics published
  on `zilant.toml` relevant field range when stemming from explicit config
  (`[engine] version`/`sdk-path`/`tier`), or `window/logMessage` when no config
  field exists; CLI launch overrides warnings to stderr/log; diagnostics cleared/
  refreshed on F04/F06 reload without restart. Doctor displays effective target/
  tier/profile/fallback/source/SDK candidates/details and treats engine
  fallback/unparseable/mismatch/invalid-configured as setup problems per F03
  doctor exit `1`; absent SDK normal/not problem. Deduplicate/clear/persist per
  root; no modal/popups/network/log files/EULA/secrets.
- **Acceptance:** tests cover every warning code/condition/severity/fields/order/
  dedupe, CLI stderr/exit unaffected, LSP config field ranges/window log/clear on
  reload, doctor detail/exit mapping; no duplicate/no-SDK warning; redaction/no
  SDK content/secret leakage.

### F07-R8 Multi-root/nested scope isolation, override layering, source tracking

- Resolution keyed per F06 scope/game-root + F04 effective config snapshot/revision
  + explicit CLI/client overrides; nested/multiple game roots resolve independently
  with own target/tier/profile/SDK/warnings/cache; one root’s config `sdk-path`/
  version/tier never leaks to sibling/outer roots beyond F04 discovery rules.
- Precedence layering per field: CLI explicit (`--engine-version`, `--tier`) >
  explicit/config project values > LSP client/workspace fallback (only when project
  config silent) > defaults; env/PATH/standard/workspace-local SDK sources evaluated
  per root/workspace context; config `sdk-path` relative config scope root; LSP
  client setting relative workspace root; env relative CLI cwd/workspace root.
  CLI overrides apply to all roots targeted by invocation/session, source `cli`,
  never persisted; LSP client never overrides explicit project config.
- Track per resolved field source (`target`, `tier`, `sdk-path`) and SDK selection
  source/candidates/status; immutable per-root snapshot includes resolution
  revision/fingerprint and can be atomically swapped on F04/F06/client changes;
  thread-safe cache key includes scope/config revision + canonical SDK path/
  fingerprint; no global mutable config or cross-root cache/warning leakage.
  Doctor receives per-root effective values/source/status via F03.
- **Acceptance:** multi-root/nested independent config/override/sdk-path/
  workspace-local tests; CLI global overrides all roots; LSP client fallback vs
  project config; per-root SDK/warnings/profile isolation/source tracking; atomic
  snapshot update/reload/race/no leakage.

### F07-R9 F05 profile registry/tier metadata coupling and version-sensitive flag contract

- F07 consumes F05 read-only profile registry/query APIs only: list/lookup
  bundled profiles by canonical numeric version/profile ID, raw version display,
  metadata schema compatibility/provenance/build identity, version-sensitive
  metadata facts/flags, tier matrix metadata lookup. F05 owns profile
  content/IDs/schema/generator validation; F07 owns target/SDK comparison,
  matching/fallback selection, tier/SDK resolution, warnings/source tracking.
- Selected profile IDs remain `dragonruby-<raw bundled version>`; `ResolvedEngine`
  returns profile ID/raw version/numeric match kind/confidence/provenance and
  `versionSensitiveDiagnosticsEnabled` (true only exact profile confidence).
  Future bundled profiles from F05 releases become targetable automatically no F07
  code changes; empty/missing/corrupt profile registry is internal failure surfaced
  clearly (no invented profile); F07 never scans SDK for metadata content/profile
  facts (only version/build provenance/reliable tier signal). F05 tier metadata and
  F27+ consumers use F07 tier/source/unknown; no duplicate profile/version tables
  in F07 or consumers deciding version-sensitive rules via ad-hoc comparisons.
- **Acceptance:** fake F05 registry tests cover multiple profiles/raw/numeric IDs/
  ordering/metadata mismatch/empty/corrupt/future profile addition without code
  change; F07 returns flags/IDs/provenance; consumers/contract tests read only
  flags/IDs; no duplicate profile tables/runtime SDK metadata scan.

### F07-R10 Performance, security, read-only/concurrency, and error safety

- Resolution/SDK inspection reads only bounded small files/first lines via F06 FS
  abstraction; no recursive SDK walk/binary/string scanning/EULA/license-key
  reads/execution/network/writes. SDK paths are untrusted inputs: enforce read/
  size/line limits, safe UTF-8/BOM/CRLF handling, path canonicalization/symlink
  rules, permission/IO error statuses; never panic/hang/leak secrets/SDK contents.
- Resolution should be fast enough for LSP/CLI/doctor startup/interactive budgets:
  cache/inject environment/platform/FS, avoid repeated disk reads within a
  resolution, atomic immutable snapshots/concurrent reads race-free; explicit/
  opportunistic candidate failures bounded. Optional path fingerprint cache keyed
  by canonical path/metadata/content as R5; no unbounded caches; reload
  invalidation deterministic.
- **Acceptance:** race/concurrency/cache tests, performance benchmarks for
  resolution/SDK inspection, fuzz malformed version/SDK files/env/paths no panic/
  hang, error/limit/path traversal/symlink boundary tests; no writes/network/
  process execution/EULA reads/secret leakage.

### F07-R11 Tests, synthetic SDK fixtures, optional real-SDK verification, and documentation

- Provide committed synthetic MIT fake SDK fixtures under `testdata/fixtures/`
  with manifest/licensing metadata (F01/F02): docs/version.txt,
  CHANGELOG-CURR.txt top version, VERSION.txt build provenance, valid/invalid/
  mismatched/BOM/CRLF/missing/encoding variants, fake platform/workspace/PATH
  layouts, version-profile registry mocks; no real SDK files/content committed.
- Public CI tests cover R1–R10 across F02 matrix with no SDK/network/execution;
  fuzz/race/performance smoke; consumer integration mocks with F03/F04/F05/F06/
  F27+; warning/doctor/LSP/CLI matrix; synthetic fixtures manifest/license checks.
- Optional maintainer/self-hosted real-SDK smoke helper per F01/F02 two-tier CI:
  absent SDK clean skip with reason; explicitly configured invalid/incomplete SDK
  failure; reads only version/provenance files, never executes engine/project,
  never caches/uploads/copies SDK content/tracked files; results update verification
  notes only.
- Documentation covers version/profile resolution matrix/lookup/fallback/warnings,
  SDK discovery precedence/platform candidate lists/env/client setting/valid SDK/
  provenance/error states, tier no-inference/future static signal policy, multi-root
  isolation/override/source tracking, API/`ResolvedEngine`/warning codes for
  consumers, doctor/CLI/LSP behavior, security/limits/optional verification; update
  DESIGN references/notes.
- **Acceptance:** all tests/benchmarks/fixtures/docs pass F02 CI; synthetic SDK/
  profile matrix tests cover every resolution branch/warning/error; optional real
  SDK helper skip/fail semantics verified with fake SDK only; no SDK content
  committed/network/project/engine execution; user sign-off recorded.

## 5. Non-functional requirements

- **Security/privacy/static-only:** no execution/project or SDK code/network/
  telemetry/binary reverse engineering/EULA/license-key reading/secret leakage;
  bounded file reads/path safety; SDK paths read-only; no writes.
- **Determinism/source integrity:** deterministic version parsing/ordering/profile
  selection/warnings/order/cache keys across OS; explicit source/provenance tracking;
  no locale/timezone/readdir-order/host-dependent behavior; profile IDs preserve
  raw bundled spelling.
- **Performance/concurrency:** fast resolution/SDK inspection within DESIGN
  startup/interactive budgets; immutable thread-safe snapshots/caches/races;
  no blocking/network; bounded candidate reads; reload invalidation deterministic.
- **Compatibility/evolution:** future profiles added via F05 metadata no F07 code
  changes; version/tier/profile warning/API contracts stable; consumers use
  flags/IDs rather than duplicating resolution logic; optional future verified
  static SDK tier signals metadata-driven.

## 6. Dependencies and interfaces

- **F01/F02:** version grammar/ordering/profile IDs/fallback/version-sensitive
  rules, tier model/no-inference, SDK discovery precedence/research facts; CI/
  fixtures/license/two-tier SDK policy.
- **F03:** CLI flags `--engine-version`/`--tier`, CLI/LSP/doctor rendering/exit
  codes/warning placement; CLI skips client SDK setting; `doctor` problem/exit
  mapping.
- **F04:** effective config snapshots/values/sources/ranges (`[engine] version`,
  `tier`, `sdk-path`), CLI/client overrides, reload/config change notifications;
  F07 returns warnings with config field location metadata.
- **F05:** bundled profile registry/query APIs/profile IDs/metadata/version-sensitive
  facts/tier matrix/future static SDK tier signal descriptors; F05 generator uses
  shared version validation rules.
- **F06:** workspace/game-root/SDK-layout context/canonical paths/FS abstraction/
  change events; workspace-local candidates/relative roots/platform/path safety.
- **F13–F15/F27–F36:** consume `ResolvedEngine` profile ID/version-sensitive flag/
  tier/source; implement type/API/tier rules/completion/version-sensitive behavior;
  F07 does not implement lint/type/completion UI/rules.
- **F07 does not preempt:** config parsing (F04), metadata pack/generator/tier
  matrix content (F05), workspace discovery/matcher (F06), CLI UI (F03), engine
  execution/SDK updates/network, or analyzers/rules.

## 7. Acceptance criteria

- Typed immutable `ResolvedEngine`/SDK/tier/warning APIs implemented with source/
  revision/provenance tracking; F07 consumes F04/F05/F06 contracts without
  duplicating their ownership.
- Version grammar/ordering/equality/exact/floor/edge/unparseable/no-SDK inferred
  profile resolution/version-sensitive flag/warnings implement R2–R3.
- SDK discovery precedence/config/client/env/workspace-local/PATH/standard/
  explicit-vs-opportunistic validity/relative roots/F06 full-SDK layout implement
  R4; SDK validity/provenance/error limits/cache/refresh implement R5.
- Tier precedence/no static inference/future verified static signal/unknown
  behavior implement R6; structured warnings/codes/placement/dedup/CLI/LSP/doctor
  integration implement R7.
- Multi-root/nested isolation/override/source/caching implement R8; F05 profile
  registry coupling/profile IDs/future profiles/empty registry/version-sensitive
  flag contract implement R9; performance/security/concurrency/error safety
  implement R10; tests/fixtures/docs/optional real-SDK verification implement R11.
- All F02 CI matrix tests/benchmarks/fuzz/race/no-SDK/no-network/no-write checks
  pass; user sign-off recorded.

## 8. Out of scope

- Config TOML parsing/validation/effective snapshots (F04), metadata profile
  generator/loader/schema/content/tier matrix (F05), workspace/game-root/file
  discovery/canonical paths/matcher (F06), CLI/LSP/doctor UI/exit-code rendering
  (F03), lint rules/tier diagnostics/completion badges/type checking/analyzer
  behavior (F13+ / F27+), language parser/RBS/HLSL/formatter/LSP server features.
- Executing DragonRuby/project/SDK/Git/network, binary reverse engineering/string
  scraping, fetching/downloading DragonRuby releases, SDK metadata generation/
  refresh, file writes, packaging probes, or inferring tier from Pro SDK/research
  metadata/samples/binaries/runtime.

## 9. Resolved review decisions

| ID | Decision |
|---|---|
| F07-Q1 | F07 owns target/SDK/tier/profile resolution and immutable `ResolvedEngine` per scope/root; consumes F04 effective config/overrides/ranges, F05 profile registry/tier metadata, F06 workspace/SDK layout/paths, emits data/warnings to F03/F27+; no config/metadata/workspace parsing, UI, execution, network, writes. |
| F07-Q2 | F01 canonical version grammar/trimming/numeric ordering/equality; exact numeric profile match exact/enabled; canonical unbundled floor/oldest/newest edge + warning/suppressed; explicit unparseable/empty newest-bundled best effort + warning/suppressed; unset+SDK or no SDK inferred newest (quiet/no warning, suppressed); empty/corrupt registry internal error; preserve raw/profile IDs. |
| F07-Q3 | Target precedence CLI `--engine-version` > config `[engine] version` > detected valid SDK > newest inferred; explicit target always wins; numeric mismatch with valid SDK emits one informational mismatch warning (no mismatch on numeric equal/SDK absent/invalid); unset+valid SDK uses SDK resolution; unset+no SDK inferred newest quiet status/no lint-LSP warning; no startup failure; warnings don't change lint/fmt exit. |
| F07-Q4 | SDK precedence config `sdk-path` > LSP client setting (LSP only) > `ZILANT_DRAGONRUBY_PATH` env > workspace-local fixed candidates (F06 SDK root/workspace root/`.dragonruby-sdk`/`sdk/dragonruby`/`vendor/dragonruby`/`dragonruby`) > static PATH lookup > conservative per-OS standard location list > none; relative roots config scope/LSP workspace/CLI cwd; explicit configured invalid stops fallback with warning/status; opportunistic invalid skipped/recorded doctor; no recursive search/execution/network/writes; canonical path reported. |
| F07-Q5 | Valid SDK = readable dir with canonical `docs/version.txt` and matching top `CHANGELOG-CURR.txt` version; missing/unreadable/unparseable/disagreeing invalid-version status; optional `VERSION.txt` date/git provenance (malformed/missing provenance-unavailable, doesn't invalidate version); bounded tiny file reads/BOM/CRLF/UTF8/limits; no EULA/license-key/binary/recursive reads; CLI one-shot; LSP re-resolve on config/workspace/client/refresh; bounded cache keyed canonical path/fingerprint/revision thread-safe; no SDK watcher v1. |
| F07-Q6 | Tier precedence CLI `--tier` > config `[engine] tier` > verified static SDK signal > unknown; current SDK has no signal/no Indie-vs-Pro static marker; never infer from Pro SDK/source manifest/samples/binaries/changelog/env/runtime; future F05 metadata static signal descriptors read-only, conflict/invalid→unknown; consumers use tier/source/unknown per F05/F27. |
| F07-Q7 | Structured `engine/*` warnings/status with codes/severity/messages/values/sources/config-field metadata/sorted/dedup per root: version-unbundled, version-unparseable, sdk-version-mismatch (info), sdk-invalid-configured, sdk-version-invalid; no warning for no-SDK inferred-newest; provenance-unavailable status only; CLI stderr non-fatal/no lint-fmt exit change; LSP diagnostic on explicit config field range/window log/clear on reload; doctor full detail/setup exit1; no popups/network/files/secrets/EULA. |
| F07-Q8 | Per-game-root/config-scope independent resolution; nested configs isolate; CLI flags override all invocation targets; project config > LSP client fallback only when silent; config sdk-path relative config scope, client relative workspace root, env relative CLI cwd/workspace root; shared global sources evaluated per root; per-field source/SDK candidate tracking; immutable atomic snapshots/thread-safe cache key/config revisions/no leakage. |
| F07-Q9 | F07 consumes F05 profile registry/tier metadata APIs only; F05 owns profile content/IDs/schema/generator validation; F07 owns matching/fallback/tier/SDK/warnings; profile IDs `dragonruby-<raw>`; future profiles automatically targetable; empty/corrupt registry internal failure; no duplicated profile tables/SDK metadata scanning; `versionSensitiveDiagnosticsEnabled` true only exact, consumers use flag/IDs not ad-hoc comparisons. |
| F07-Q10 | Synthetic MIT fake SDK/profile/FS/platform fixtures; comprehensive unit/matrix/fuzz/race/performance/integration tests no SDK/network/execution; optional F02 maintainer real-SDK smoke helper skips absent/fails explicit invalid, reads only version/provenance files, never executes/copies/uploads; bounded reads/limits/security/source docs; no fabricated data; update DESIGN/docs. |

## 10. Review sign-off

- **Approved by user:** 2026-12-30
- **Status:** F07 detailed requirements approved; all ten review questions resolved
  and recorded. Milestone 0 detailed requirements (F01–F07) are complete and
  signed off; implementation/milestone execution and later feature requirements
  follow.
