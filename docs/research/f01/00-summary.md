# F01 Research Summary — DragonRuby Domain Research

- **Status:** Research complete for SDK snapshot `7.25`; signed off 2026-12-30.
- **Captured:** 2026-12-30
- **SDK root (`$SDK`):** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/`
  (gitignored; never committed)
- **Build identity (`$SDK/VERSION.txt:1-2`):**
  - `date: Sun Oct 25 14:58:00 CDT 2026`
  - `git: 3b429fe123106ef067a09ff7823ce346ef2061f7a`
- **Release version (`$SDK/docs/version.txt`, `CHANGELOG-CURR.txt:1`):** `7.25`
- **Source hashes:** see `source-manifest.yaml`.
- **Citation convention:** paths beginning `$SDK/` are relative to the SDK root
  above. Line numbers are 1-based as of capture date. External URLs include
  revision/tag and access date.

## 1. Fact sheets produced

| File | Focus | Key consumer features |
|---|---|---|
| `01-release-and-tiers.md` | Release/version identity, profile ID, tier model, tier detection | F05, F07, F27 |
| `02-api-and-docs.md` | API/doc source inventory, extraction feasibility, docs staleness | F05, F06, F20–F21, F27 |
| `03-language-and-parser.md` | mRuby base/patches, grammar changes, loading/require, oracle feasibility | F08–F15, F18 |
| `04-layout-and-loading.md` | Game layouts, game-root markers, file roles, packaging, config placement | F06, F07, F32 |
| `05-config-schemas.md` | `cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`, discrepancies, parsing gaps | F32, F06 |
| `06-assets.md` | Asset categories/dirs/extensions, path rules, API contexts, symbols | F33 |
| `07-hlsl.md` | HLSL files, require/gating, API shape, dialect, toolchain | F34–F36 |
| `08-rbs-and-types.md` | Local RBS absence, upstream RBS/rbs-inline versions, **Zilant Inline RBS v1 decision**, feature comparison, signature plan | F13–F15 |
| `09-fixtures-and-licensing.md` | License matrix, corpus inventory, fixture policy | All features / release |
| `source-manifest.yaml` | SDK snapshot/build identity, file/dir hashes, external source revisions | F05, F07 |
| `testdata/fixtures/f01/*` | Initial synthetic MIT fixtures + manifest | F08, F13, F32, F34 |

## 2. Decision-relevant conclusions for F05/F06/F07

1. **Release identity / profile ID / version policy (decided 2026-12-30):**
   canonical release version is `7.25` (`docs/version.txt`, `CHANGELOG-CURR.txt:1`);
   build date/git SHA from `VERSION.txt:1-2` are separate provenance fields.
   Canonical grammar is dotted numeric `^[0-9]+(\.[0-9]+)*$` after trimming
   whitespace/newline (no leading zeros except `0`, no `v`/suffixes); components
   compare numerically with missing trailing components treated as zero
   (`7.25 == 7.25.0`, `7.25.1 > 7.25`, `7.25 > 7.9`). Profile ID is
   `dragonruby-<raw version>`; generator requires `docs/version.txt` and top
   changelog version to parse and agree, rejects numeric duplicates, and stores
   build identity as provenance. Runtime target: exact match → exact profile;
   canonical numeric but unbundled → floor profile (oldest/newest edges), warning,
   suppress version-sensitive diagnostics; non-canonical/unparseable explicit target
   → newest bundled profile best-effort + warning/config diagnostic, suppress
   version-sensitive diagnostics, never guess ordering; unset/SDK mismatch per design
   §2.3/§2.6. No startup failure. F01-GAP-03 resolved.
2. **Support policy:** v1 captures only the current latest stable (`7.25`); future
   releases are added via zilant releases. Previously captured profiles remain
   bundled/targetable; old uncaptured releases are not fetchable.
3. **Tiers:** names are Standard, Indie, Pro. `version_pro?` returns true for
   non-Standard (Indie or Pro) and cannot distinguish Indie vs Pro; **no static
   license/tier marker** was found in the inspected SDK. Use explicit project
   config or unknown tier; never infer tier from files/binaries.
   - **Tier policy decided (2026-12-30):** each capability/key records per-tier
     availability `allowed | denied | uncertain` with provenance. Lint emits tier
     diagnostics only for definitive `denied` at a known tier; uncertain stays
     silent. Completion badges use definitive availability only; uncertain entries
     get no badge or neutral “tier unclear”. Unknown tier suppresses tier lint.
   - **Shaders/HLSL/`shaders=true`:** Standard denied; Indie and Pro allowed
     (runtime `version_pro?` gate authority; Pro-only error text/recent changelog
     tracked as a documentation verification discrepancy).
   - **`hd=true`:** Pro allowed; Standard/Indie uncertain (conflicting template vs
     docs); no non-Pro tier diagnostics, no confident Pro badge.
   - Other explicit Pro-only metadata keys (`highdpi`, `packageid`,
     `orientation_*`, `sprites_directory`, `hd_letterbox`, `compile_ruby`,
     `hd_max_scale`): Pro allowed; Standard/Indie denied.
   - **C extensions / `dlopen` / `get_dlopen_path` (decided 2026-12-30,
     F01-GAP-14/F01-TIER-10):** Indie/Pro allowed generally/in production;
     Standard dev-mode loading allowed (no build dependencies), production
     `dlopen` throws, Standard packaging ignores C-extension directories;
     Indie/Pro packaging includes compiled extension artifacts. Tier badges note
     Standard dev-only nuance; Standard production/packaging warning allowed,
     dev-mode use not error; unknown tier silent. `native/`/`app-native/`/platform
     variants classified `native-extension`, skipped by default Ruby/RBS/HLSL/
     config/asset scans; optional approved packaging spike verification else policy
     final.
   - **API tier matrix policy decided (2026-12-30, F01-TIER-09):** evidence-first
     curation: only explicit docs/source evidence yields `allowed`/`denied`;
     absence/conflict defaults to `uncertain`. Docs/changelog mentions and Pro-SDK
     sample usage are advisory candidates only, never automatic tier tags. Initial
     definitive coverage = tier-labeled config keys, explicit code gates
     (`version_pro?` etc.), and explicit docs tier sections; rest uncertain. Metadata
     CI reports coverage/provenance; tier lint rule ships only for the curated
     definitive subset. F01-GAP-01 resolved.
4. **API metadata extraction (decision recorded 2026-12-30, F01-GAP-04):**
   - `docs/oss/dragon/*.rb` (MIT) provides Ruby-level API source and docs helpers;
     `docs/api/*.md` (15 files, 8,614 lines, 544 headings) is prose/examples and
     contains stale/conflicting sections (especially shaders, `devname`,
     `scale_quality`, `hd`).
   - Native/FFI methods and some runtime files are absent from the OSS snapshot
     (`runtime/shaders.rb` is referenced but not present). **Documented public API
     is the authority**, not OSS completeness. OSS supplies structural facts;
     `docs/api` supplies documented candidates + source for original summaries;
     samples are validation/examples only. Native/FFI/runtime-missing entities go
     in a curated overlay with canonical IDs, source citation, confidence
     (`oss-verified` / `doc-only-curated` / `inferred-gap`), documented contracts
     only (unknown signatures untyped, no invented arity), tier/lifecycle, and
     native/FFI flag.
   - Metadata CI reports documented-API coverage, unmapped doc references,
     unresolved native/FFI references, excluded internal OSS entities, and unknown
     signatures; native/FFI entries require review sign-off. API-contract lint uses
     only authoritative structural fields.
   - Binary reverse engineering prohibited; no runtime engine dependency. Optional
     maintainer-only introspection probe requires explicit approval, is never
     shipped, and is never required by CI.
   - **Docs↔entity mapping decided (2026-12-30, F01-GAP-05):** hybrid candidate
     discovery + reviewed mapping overlay. Doc refs keyed by file/heading path/
     anchor/line range/profile map to entity IDs and/or structural contract fields
     with status `mapped`/`partial`/`concept`/`stale`/`unmapped` plus reviewer/
     provenance; only mapped/partial feed docs. Property/hash-key sections map to
     contract fields on owning entity/type, not invented methods. Summaries are
     original concise text; doc ref is provenance/help URI. Stale/contradictory
     sections (old shader headings, `devname`) are flagged, never mapped. CI reports
     status counts, entities without summaries, unresolved/conflicting mappings,
     contract doc gaps, and missing provenance. Entity IDs stay canonical Ruby names
     + aliases + RBS join IDs; Markdown headings never define IDs.
   - **Structured call contracts decided (2026-12-30, F01-GAP-06):** metadata owns
     callable/hash/tuple/enum contracts separately from RBS types (join via entity/
     contract IDs; CI cross-validates). Method callable contracts record positional/
     rest/keyword/block structure, arity, overloads/variants, defaults, with status
     `exact` (Ruby `def`) / `curated` / `partial` / `unknown`. Hash/options and
     tuple/array schemas have stable IDs, required/optional fields, types/enums,
     defaults, aliases/deprecated keys, and `additional_keys` =
     `allowed`/`forbidden`/`unknown` (default unknown; only closed schemas yield
     unknown-key diagnostics/filtering). Enums closed only with explicit evidence.
     Provenance/confidence per contract/field; Ruby def authoritative for callable
     structure, docs/tables candidates, samples validation only. CI cross-checks
     RBS, validates closed schemas/enums against samples, runs golden snapshots, and
     reports contract/schema/field/docs/RBS-link coverage. Signature help/completion
     use partial contracts without blocking extras; lint only fires on provable
     mismatches (exact arity, missing required key, unknown key on closed schema,
     invalid enum on closed domain); dynamic/splat/unknown calls skipped; contract
     rules ship incrementally with documented coverage.
   - Use canonical Ruby entity IDs + alias entries + stable RBS join IDs; do not
     derive IDs from Markdown.
5. **Language/parser:**
   - mRuby base is `3.0.0` + ten DragonRuby patches (`docs/oss/mruby`), and patches
     modify `parse.y`/`y.tab.c`/`codegen.c`, so grammar differs from upstream mruby
     3.0.0. No parser source/tests are shipped in the SDK.
   - **Grammar reconstruction/conformance policy decided (2026-12-30, F01-GAP-08):**
     reconstruct upstream `mruby/mruby` tag `3.0.0` (pinned commit) + SDK patches
     1..10 in a gitignored dev-only workspace; build reference `mruby`/`mrbc`/parser
     harness; record patch hashes; diff `parse.y`/`y.tab.c`/`codegen.c`/lexer/token/
     headers/options into a grammar-delta fact sheet with patch citations/examples;
     build conformance corpus from upstream mRuby tests (MIT attribution if reused)
     + original patched-feature snippets (accept/reject/error expectations),
     cross-checking Prism only on shared syntax. No SDK patch commit unless license
     confirmed; no runtime/shipped mRuby dependency; default CI uses committed
     derived fixtures (no SDK/network), optional rebuild jobs maintainer-only. Feed
     into F08–F12/F13 language profile/parser acceptance; reuse tree for F01-GAP-11
     core API extraction; regression rule: patched-reference-accepted snippets must
     be accepted by zilant. Deliverables: grammar-delta fact sheet, reference build
     instructions/revision/patch hashes, conformance fixtures; owned by F08–F12/F13.
   - Runtime syntax checks use internal native `@ffi_mrb.parse` returning
     `"Syntax OK"`; no standalone parser CLI was found.
   - **Engine-oracle policy decided (2026-12-30, F01-GAP-09):** required
     CI/conformance authority is the reconstructed patched-mRuby reference parser +
     committed conformance corpus (no DragonRuby SDK/network/display dependency).
     The engine syntax checker is not a CI oracle, conformance authority, or release
     gate. Optional maintainer-only/self-hosted corpus probe allowed only with
     explicit approval and a confirmed supported headless/non-game syntax-check
     mode; opt-in reconciliation report only, never shipped/required by CI/users,
     never used to guess syntax differences. No internal FFI instrumentation or
     reverse engineering. Revisit only if DragonRuby publishes a supported
     standalone/headless parse mode.
   - Startup loads only `app/main.rb` (or `.rbc`, which takes precedence); other
     Ruby files load via game-root-relative `require`/`require_relative` (`.rb`
     suffix appended, `.rbc` preferred if present). Index all Ruby files, but model
     the load graph from `main.rb`/requires. Special hotload filenames: `repl.rb`,
     `app/main.rb`, `app/repl.rb`, `app/tests.rb`, `app/test.rb`, `app/stdin.rb`.
   - **Special-file/load-graph policy decided (2026-12-30, F01-GAP-13):** classify
     `boot-entry` = `app/main.rb`/`.rbc` (guaranteed entry/primary game-root
     marker); `conditional-special` = `app/repl.rb`, `repl.rb`, `app/tests.rb`,
     `app/test.rb`, `app/stdin.rb`; `auto-discovered-test` =
     `tests/**/*tests.rb`; `explicit-test` = runtime-argument test path; `ordinary`
     = other `.rb` loaded only via confirmed require edges. All `.rb` under game
     root enter symbol/type index; load graph/reachability uses only boot entry +
     confirmed static requires + explicit test entries; no unused/unloaded/
     undefined-name diagnostics from conditional-load assumptions; conditional/
     test/console files analyzed normally when opened but not assumed boot-loaded.
     Static inspection continues for open timing details in F06/F08; optional
     engine probe only under F01-GAP-09 approval; feed `entryKind`/load-confidence
     to F06/F08; fixtures verify special files indexed but not warned unloaded/
     unused and root detection uses main.rb/.rbc.
   - FAQ says Ruby 2.x compatible syntax with semantic changes; verify against
     patched grammar.
   - **Source encoding/magic-comment policy decided (2026-12-30, F01-GAP-10):** all
     analyzed text files (`.rb`, `.rbs`, HLSL, configs) decode as UTF-8; US-ASCII is
     a valid subset. Optional UTF-8 BOM accepted, position-accounted, preserved
     through formatting, never added. LF/CRLF handled. Invalid UTF-8 → targeted
     diagnostic; formatter refuses invalid-encoding files; CLI/lint still report
     encoding/syntax diagnostics; LSP handles valid client text best-effort and
     reports observable on-disk issues. No per-language encoding switching in v1;
     valid UTF-8 config values (localized titles) allowed. Magic encoding comments
     on first two lines (`# encoding:`, `# coding:`, Emacs `# -*- coding: -*-
     -*-`) recognized/preserved verbatim with shebangs/other magic comments; UTF-8
     declarations accepted; non-UTF-8 declarations diagnostic/warning
     (DragonRuby profile UTF-8-only; no decoding switch). Verify BOM/magic-comment/
     invalid-byte behavior in reconstructed patched-mRuby workstream; fixtures/tests
     cover UTF-8, US-ASCII, BOM, CRLF/LF, invalid bytes, positions/LSP UTF-16,
     formatter preservation/refusal. F01-GAP-10 resolved.
6. **Layouts / game roots / config placement:**
   - Support both full-SDK layout (`<repo>/mygame/...`) and game-only repo layout
     (repo root == game root with `app/main.rb` directly), per official guidance.
   - Recommended game-root markers: `app/main.rb` or `app/main.rbc`; fallback
     `app/` + `metadata/game_metadata.txt`. Exclude SDK-tooling directories
     (`docs/`, `samples/`, `.dragonruby/`, `builds/`, `tmp/`, `logs/`) when scanning
     from an SDK root.
   - **C-extension dirs classified `native-extension` (2026-12-30):** `native/`,
     `app-native/`, platform variants and native files (`.c/.h/.so/.dylib/.dll/
     .wasm`, `ext-bindings.c`) skipped by default Ruby/RBS/HLSL/config/asset scans;
     no formatting/linting C/native code; Ruby wrappers in `app/` still analyzed;
     packaging-aware previews exclude for Standard/include for Indie/Pro without
     zilant performing packaging; platform extension names not treated as missing
     assets.
   - **Config placement/packaging policy decided and verified (2026-12-30,
     F01-GAP-12):** in full layout put `zilant.toml` at repo root beside `mygame/`
     (outside packaged game dir). Game-root config in game-only repos remains
     supported (locked discovery) with conservative policy: `doctor` warns when
     config sits inside a game root/packaged path; docs recommend repo root beside
     `mygame/`; never auto-edit `game_metadata.txt` or assume unknown files are
     ignored. The explicitly approved maintainer-only `dragonruby-publish
     --only-package` spike ran 2026-12-30 on an isolated temp copy of Pro 7.25
     SDK (temp metadata completed with synthetic fields after first attempt failed
     before packaging); second attempt exited 0 and confirmed `mygame/zilant.toml`,
     `mygame/config/zilant.toml`, and `mygame/metadata/zilant.toml` are copied into
     inspected platform packages while an SDK-root marker outside `mygame/` is not.
     Result: retain game-root config support + doctor warning/outside-game docs
     guidance; no `ignore_directories` workaround assumed. Exact command/version/
     layout/outcome recorded in `04-layout-and-loading.md` and
     `source-manifest.yaml`; temp artifacts cleaned, no SDK/packages committed.
     Tests cover doctor/config warning behavior. F01-GAP-12 resolved/verified; F06/
     F07 expose warning metadata without running packaging.
7. **Config schemas:**
   - Files: `metadata/cvars.txt`, `metadata/game_metadata.txt` (actual name; not
     `metadata.txt`), `metadata/ios_metadata.txt`, plus publish/runtime markers
     (`steam_metadata.txt`, `dragonruby_remote_hotload`, etc.). Default game has
     `game_metadata.example-lowres.txt` example too.
   - Syntax: `key=value`, `#` comments, blank lines; parsed into `args.cvars` CVar
     objects (`value`, `name`, `description`, `type`, `locked`). `game_metadata.*`
     keys are prefixed; `cvars.txt` keys appear directly (e.g. `webserver.port`).
   - Draft schemas with keys, types/allowed values/defaults/evidence are in
     `05-config-schemas.md` (cvars 11 keys; game_metadata release/all-tier/Pro
     sections; ios_metadata 5 keys).
   - **Config parser/validator policy decided (2026-12-30, F01-GAP-21):**
     forgiving lossless parse + conservative validation. Parse: UTF-8/BOM/LF/CRLF;
     blank/first-non-whitespace-# comments; key=value with trimmed line/key/value
     for interpretation, raw ranges retained; inline # not stripped (value content,
     ambiguous/verify); malformed/empty-key lines diagnosed/skipped while parsing
     continues; case-sensitive lookup; strict typed values (lowercase booleans,
     integers, exact enums, comma lists trimmed, strings preserved), no coercion/
     clamping/guessing (invalid values diagnose, not applied). Validation only for
     known authoritative schemas; incomplete schemas no unknown-key noise; malformed
     line diagnostic; unknown key warning + confident canonical quick-fix
     (`devname`→`devtitle`; `orientation_both` derived/remove explanation); duplicate
     keys warn, interpretation assumes last-wins (ambiguous/verify), no auto-delete;
     invalid value diagnostic with expected type/enum/range, no rewrite; encoding
     diagnostics; comments untouched; config files never formatted. Editor:
     completion/hover/quick-fixes on partial/malformed files; required/release keys
     not diagnosed missing; config diagnostics never abort LSP/reload and are
     distinct from fatal zilant.toml errors. Explicit `ambiguous/verify` backlog
     (inline comments, whitespace, duplicate precedence, unknown-key engine behavior,
     malformed/empty values, coercion, invalid enum/range fallback, comment
     indentation, case, BOM/CRLF, origin/mobile permissiveness, platform schema
     completeness) handed to F32 with no engine-parity claim until verified via
     docs/team/approved probe; fixtures/tests cover cases. F01-GAP-21 policy
     resolved.
   - **Platform metadata schema/coverage decided (2026-12-30, F01-GAP-22):**
     file schemas declare coverage `complete`/`partial`; known-key validation/
     completion both, unknown-key/absence checks only complete schemas.
     `cvars.txt`, `game_metadata.txt`, `ios_metadata.txt` complete for documented
     keys; `steam_metadata.txt` partial/permissive (known `steam.publish` bool
     default false, `steam.branch` optional string/public convention,
     `steam.username`, `steam.appid`, linux/windows/mac depotid loose IDs; no
     unknown-key/absence diagnostics; Indie/Pro Steam capability, Standard
     unsupported; file filtered from game; no secrets logged). `ios_metadata.txt`
     complete keys teamid/appid/appname/devcert/prodcert strings with tier/
     provenance notes; appname <10 chars hint not hard error; blank fields no
     missing diagnostics. Internal markers (`dragonruby_remote_hotload`,
     `dragonruby_steam_build`, `dragonruby_production_build`) not config targets;
     Android manifest XML outside F32 key=value scope; unknown platform metadata
     ignored/no guessed schema. Coverage manifest/tests; optional docs/team/approved
     probe for extra Steam keys/tier, partial schema stands. F01-GAP-22 resolved.
   - **Config schema reconciliation decided (2026-12-30, F01-GAP-15..20):**
     evidence-weighted canonical per-key schema with provenance/status; template +
     OSS code/samples primary, docs table secondary; no unverified aliases; unknown
     keys suggest canonical fix; invalid values diagnose/no clamp. Canonical keys:
     `devtitle` (not `devname` typo), `shaders` bool default false included by
     code/sample evidence, `scale_quality` enum `{0,1,2,3}` default `0` (1/2
     linear-compatible; template `2` explicit setting), `orientation` enum
     `{landscape, portrait, landscape,portrait, portrait,landscape}` default
     landscape, `orientation_ios`/`orientation_android` enum `{inherit, landscape,
     portrait}` default inherit (Pro), `origin` optional documented-only
     `{bottom_left, center}` default bottom_left verification-needed,
     `orientation_both` derived/internal non-settable (unknown/derived warning if
     written), template omissions like `ignore_directories_recursively` included
     normally. Docs discrepancies recorded; optional verification via docs/team or
     approved probe; canonical schema stands.
8. **Assets:**
   - Directories: `sprites/`, `sounds/`, `fonts/`, `data/`, `shaders/`, `metadata/`;
     counts/extensions in `06-assets.md`. Asset paths are game-root-relative; lowercase
     and no-whitespace naming is officially recommended; canonicalize leading `./`
     etc. in F33.
   - **Asset extension registry policy decided (2026-12-30, F01-GAP-23):**
     evidence-tiered metadata registry per kind with statuses confirmed/observed/
     documented-unverified/unknown + provenance/profile/version; updates are
     metadata changes. Initial: sprites png confirmed + gif observed (svg
     documented-unverified from atlas-ignore note only); audio ogg/wav confirmed
     (optional >44.1kHz WAV hint) + mp3 observed; fonts ttf confirmed (otf
     unverified); shaders hlsl confirmed (.frag/.fragment suffix observed; glsl
     legacy-unverified); data/files open set (txt/json/xml/csv/off/md examples only).
     All files under game root indexed with kind/status; extension classification
     case-insensitive, filesystem resolution exact with uppercase/whitespace naming
     warnings. Category completion offers confirmed+observed; unverified/unknown
     excluded from default guaranteed suggestions; data/file completion open-set.
     Missing-asset diagnostics only for static path resolving under game root with
     missing file (extension-independent); dynamic/symbol paths skipped. No
     unsupported-format diagnostics for existing unknown/unverified extensions;
     hover shows kind/status. Tests/coverage/optional verification; no game execution.
   - **Data-overlay resolution policy decided (2026-12-30, F01-GAP-24):** file
     APIs (`DR.read_file`, `parse_json_file`, etc.) are confirmed `data/`-first
     reads then game root; writes go to game root (dev) or save sandbox (prod),
     never `data/`. Render/audio/font/shader loaders resolve game-root path as
     primary; data-only matches are `unverified-overlay` (no missing diagnostics;
     not default guaranteed completion; optional “unverified” group with
     provenance). Both → game-root primary with data candidate/shadow note;
     neither → missing diagnostic only for static known contexts (dynamic/
     interpolated/symbol skipped). File-API completion includes both locations
     with `data/` priority; go-to-def/hover resolve either existing file with
     status; data-only loader refs jump as unverified. Shader require/asset paths
     follow loader rule; Ruby source `require` stays game-root based. Optional
     docs/team or approved probe verification; fixtures/coverage.
   - **Canonical path policy decided (2026-12-30, F01-GAP-25):** preserve raw
     source/disk paths; derive portable game-root-relative `/` canonical key (strip
     leading `./` silently per GOOD docs examples, collapse `//`, clean `.`/`..`,
     remove trailing `/` for dirs). Explicit base: game root for assets/file APIs/
     shaders, current file dir for `require_relative`. Backslash = separator
     candidate + non-portable warning; literal-backslash-only match is
     `literal-backslash-unverified`; both → ambiguity, no broken auto-pick. Exact
     case matching via indexed entries independent of host FS; case-insensitive-
     only candidates → `case-mismatch` warning, multiple variants ambiguous, exact
     wins; otherwise missing in static known contexts. Uppercase/whitespace naming
     warnings, no auto-rename; Unicode exact codepoint with optional unverified
     NFC/NFD warning. Absolute/drive/UNC/`~`/escaping `..` = `absolute`/`out-of-root`
     (no root resolve, no missing-asset error; conservative validity warning in
     known contexts); NUL/control path-syntax diag. Resolver result includes
     rawPath/canonicalKey/candidatePaths/resolutionStatus/matched path/warnings;
     data overlay applies to canonical keys. Completion inserts canonical `/`
     paths preserving typed `./`; mismatch/unverified candidates jumpable with
     status. F06 owns shared canonical file ID; fixtures/tests host-FS-independent;
     optional approval-only verification; no engine execution.
   - **Asset-role annotation policy decided (2026-12-30, F01-GAP-26):** extend API
     contracts with metadata-owned annotations keyed by canonical entity/contract/
     field IDs: `assetKind` (sprite/audio/font/shader/data-file/any-file/directory),
     `direction` (input/output/input-directory/output-directory), `resolver` (loader/
     file-read/file-write/shader-loader/shader-source/ruby-source), `valuePolicy`
     (static, symbolsAllowed, dynamic skipped), profile/version, owner, status
     (confirmed/curated/partial/unverified), citation/reviewer/notes. Attach to
     method params/overloads, hash-schema fields, tuple slots, collection/element
     schemas, attr macro properties; `require`/`require_relative` are source-resolver
     metadata. Docs API authority; OSS structural candidates; samples validation/
     coverage leads only; advisory candidate discovery + reviewed overlays; stale docs
     never map; version-aware. Only confirmed/curated annotations drive completion/
     hover/go-to-def/missing diagnostics (plus static known slot and missing outcome);
     no name heuristics/unannotated assumptions; outputs never missing-input diag;
     symbols allowed where declared; completion filters by kind/direction with data/
     file open-set; source/shader resolvers. Coverage/CI reports and validates
     annotations/legal values/IDs/provenance/stale docs/leads/golden snapshots; low
     coverage never changes unannotated behavior. F05/F33 ownership; synthetic tests
     all shapes/status gating/version/stale docs; optional approval-only verification.
   - Asset reference contexts observed: sprite/primitive hash/array/class `path:`;
     label font field/array slot; audio `args.audio[...].input`, string entries in
     `args.outputs.sounds`; `DR.calcstringbox`/`set_cursor`; shader `require` and
     `outputs.shader` path; file APIs. Render-target symbols (`:solid`, `:name`,
     `args.outputs[:name]`) and output-only paths (`screenshots`, write_file) must
     not be treated as missing input assets. Dynamic/interpolated paths stay
     unknown.
9. **HLSL:**
   - Observed `shaders/*.hlsl` (`.frag.hlsl`, `.fragment.hlsl`), loaded via
     game-root-relative `require "shaders/…"`. Gate: `version_pro?` (not Standard)
     and `metadata/game_metadata.txt` `shaders=true`; error text says Pro-only while
     code checks non-Standard (tier conflict).
   - API: `outputs.shader = { path:, textures: [render_target_symbols], uniforms:
     [{type: :int|:float, value:}] }`; shader must be required before assignment;
     applies to top-level output or render targets. Samples show `Texture2D` t0..,
     `SamplerState` s0.. `space2`, `cbuffer Uniforms : register(b0, space3)` with
     uniform array order matching cbuffer order, `Input`/`Output` structs with
     `COLOR0`/`TEXCOORD0`/`SV_Target`, entry `Output main(Input input)`.
   - **Shader-stage profile decided (2026-12-30, F01-GAP-27):** public
     `DragonRuby/SDL` hard fork (zlib, main commit
     `67097705a79bf411cec03667f6d41dffbe699d12`, accessed 2026-12-30) confirms
     SDL3 SDL_GPU 2D renderer custom state accepts only a fragment shader; fixed
     internal vertex shaders (`linepoint`/`tri_color`/`tri_texture`) supply
     `COLOR0`/`TEXCOORD0`/`SV_Position`, custom fragment consumes `COLOR0`/
     `TEXCOORD0` and outputs `SV_Target`, resources use `t0`/`s0` space2 and
     fragment uniforms `b0` space3. Profile: fragment confirmed; custom vertex/
     geometry/hull/domain/compute/mesh denied/unsupported; fixed vertex engine-
     owned/non-authorable. `unsupported-stage` diagnostics only for unambiguous
     markers where statically certain (numthreads/compute, geometry streams/
     attrs, hull/domain, vertex-only output `SV_Position`/`SV_VertexID`); ambiguous/
     unknown constructs silent/parse gracefully. `main(Input)->Output` stays
     observed/curated (no hard missing-main error) pending DragonRuby wrapper
     evidence; do not infer all SDL capabilities exposed by `outputs.shader`.
     No engine probe needed for stage restriction; optional wrapper verification
     only; fixtures include valid fragment, clear non-fragment markers, ambiguous
     constructs, mock future stage profile. Source provenance/manifest/license
     matrix updated.
   - **HLSL language/preprocessor/include policy decided (2026-12-30, F01-GAP-28):**
     versioned metadata language/toolchain profile (shadercross/DXC fingerprint;
     exact DXC version unknown) + feature/builtin inventory (confirmed provider
     basics; observed DragonRuby sample constructs; uncertain advanced features;
     denied only with authority; no full DXC parity). Broad common-HLSL parser
     with error recovery; semantic diagnostics/completion profile-gated
     (confirmed+observed suggested, uncertain excluded/marked, unmodeled unknown
     not error). Preprocessor lex/parse/preserve all directives/raw ranges
     (define/undef/conditionals/include/pragma/line/error/warning); formatter
     preserves verbatim/no rewrite; only simple decidable conditions select
     branches, unknown conditions analyze all branches without branch-exclusive
     diagnostics; per-file/include-order macro table, simple expansion with
     provenance, complex macro degradation to unknown; `#pragma once`/guards
     honored, guard cycles allowed, unguarded active cycles diagnosed, depth/size
     limits, no execution. Includes: quoted relative-to-file then configured/
     project/game root; angle configured/project + system recognition only; no
     arbitrary reads; escaping roots out-of-scope/unresolved; found includes
     indexed/contribute definitions; include path go-to-def/hover;
     `include-unresolved` warning/status suppresses downstream missing-symbol
     noise (not hard compile error); user includes observed/conservative until
     verified. Tests/fixtures/optional maintainer-only DXC/shadercross probe on
     synthetic snippets; no project/CI/user execution.
   - **Uniform contract decided (2026-12-30, F01-GAP-29):** ordered `{type:, value:}`
     descriptors on `outputs.shader`/uniform-item schema; `name` not current binding,
     legacy `shader_uniforms` stale; `:int`/`:float` confirmed/observed/default
     completion; other types uncertain, accepted syntactically with
     `unverified-uniform-type`, no hard error, not default completion; textures
     separate; value any Ruby expr/no coercion/strict type errors where uncertain;
     meaningful/missing-field diagnoses only authoritative; additional_keys unknown
     (stray name/extra keys neither suggested nor hard-errored). Shader fragment
     uniform block = cbuffer at `b0` space3 (SDL slot 0 evidence), cbuffer name not
     semantic (`Uniforms`/`Constants`/any accepted). Static resolved parsed shader
     paths link descriptors positionally to cbuffer members as observed convention
     for hover/completion/document symbols/coverage; no hard count/order/type
     mismatch diag until verified; ambiguous/complex layouts, dynamic paths,
     unresolved includes, unknown types skip mapping. Profiles/version/provenance
     updates verified types; fixtures for all cases/mock profile/optional
     maintainer-only probe; no engine execution in CI/users.
   - **DXC/compiler-parity policy decided (2026-12-30, F01-GAP-30):** Zilant
     analyzer/profile authoritative for own diagnostics; no DXC/HLSL compiler
     parity, DragonRuby runtime compile success promise, or engine error-text/code/
     exit fidelity; stable Zilant codes/messages, no copied DXC/SPIRV-Cross messages;
     unestablishable rules → unknown/silent. Toolchain fingerprint per profile:
     shadercross 3.0.0 observed, DXC/SPIRV-Cross presence/identity/known local
     hashes, engine release/profile, provenance; exact DXC version unknown unless
     publicly documented/approved-source-confirmed, no binary reverse engineering/
     string scraping; fingerprint only drives confidence/coverage/metadata refresh,
     never parity; wrapper flags/include paths/error behavior recorded as verified-
     unknown. Diagnostics never claim DXC/DragonRuby rejection; formatter uses Zilant
     reparse/directive preservation, never DXC; metadata/doctor may report fingerprint
     status not per-shader errors. Synthetic test corpus known/malformed/uncertain/
     preprocessor/includes/uniforms/stages/format round trips/stable codes/gating;
     optional approval-only maintainer-only bundled-tool synthetic probe refines
     metadata evidence/coverage/false positives only (no copied messages/version
     parity/DXC gate); no SDK/compiler in CI/release/users.
   - **Texture-binding policy decided (2026-12-30, F01-GAP-32):** public SDL fork
     binds primary draw texture at sampler slot 0 then custom sampler bindings in
     order; `MAX_TEXTURE_SAMPLERS_PER_STAGE = 16`; legacy docs corroborate t0
     reserved + 15 additional; samples map textures order t1../s1... Model: `textures`
     ordered render-target symbol array (not asset paths); index i → t(i+1)/s(i+1)
     in space2; t0/s0 reserved primary scene/draw texture, never overridden;
     sampler filtering/storage controls not claimed. Max 15 additional entries;
     static literal array >15 → `texture-binding-limit` diagnostic (fixed warning in
     v1 per M3-D16; severity configurability deferred until a deliberate
     config-schema extension), dynamic lengths skipped. Render targets indexed from outputs[:name]/
     args.outputs[:name]; completion known symbols, go-to-def/hover resolved target/
     slot; unresolved static symbol advisory `render-target-unresolved` (dynamic/
     external/dependency creation possible); dynamic expressions/interpolations/
     splats skip; static non-symbol literal conservative contract diag; duplicate
     symbols allowed. Static resolved shader paths link slots to Texture2D/
     SamplerState declarations for hover/completion; array length vs declared slot
     explanatory status/coverage not hard error; dynamic/missing paths/unresolved
     includes/dynamic arrays skip; unknown register/space conservative; no storage
     inference. Metadata convention/profile/version/provenance; tests all cases/mock
     limit; optional maintainer-only synthetic probe; no engine execution CI/users.
   - Docs `api/outputs.md` shader section is stale GLSL API.
   - Toolchain: bundled SDL3_shadercross 3.0.0 (zlib license), DXC libs
     (`libdxcompiler.so`, `libdxil.so`; exact version not exposed), SPIRV-Cross
     libs. Native shader runtime source is missing from OSS snapshot.
10. **RBS / types:**
    - No RBS in SDK; mRuby 3.0.0 + patches.
    - Public latest at capture: RBS **v4.4.1** (2026-12-28; dual BSD-2-Clause/Ruby
      license; core/stdlib target Ruby 4.1; RBS 4.3 added `--inline`; official inline
      docs `docs/inline.md` / `lib/rbs/inline_parser.rb`); `rbs-inline` **v0.14.0**
      (2026-05-10; MIT; README says prototype/not actively updated; being merged
      into rbs-gem).
    - **Decided (2026-12-30):** pin **RBS 4.4.1** grammar and define **Zilant
      Inline RBS v1** = RBS 4.4.1 official inline syntax as the base plus selected
      legacy `rbs-inline` v0.14.0 extensions (visibility/`module_function`,
      `class << self`, `alias_method`, `@rbs override`/`inherits`/`use`/`generic`,
      `@rbs class`/`@rbs module` annotated block declarations including
      `class_methods do`, `@rbs!` embedded RBS, `%a{...}` annotations,
      `self.@ivar`, `rbs_inline: enabled/disabled`; `Data`/`Struct` conditional on
      DragonRuby/mRuby availability). No upstream RBS/Steep/rbs-inline tool
      compatibility claim. Details in `08-rbs-and-types.md`; design §3.5/§4.9
      updated.
    - **mRuby core/stdlib profile policy decided (2026-12-30, F01-GAP-11):** reuse
      reconstructed patched-mRuby reference (F01-GAP-08) to extract a versioned
      `mruby-core-profile` inventory of classes/modules/constants/methods with
      status `available`/`absent`/`uncertain` + provenance from source/mrbgems/
      headers/presym/patches/build-config evidence; never assume CRuby stdlib;
      DragonRuby additions (`docs/oss/dragon`) are DragonRuby API/extension
      entities. Curate per-profile RBS core subset using upstream RBS 4.4.1 `core/`
      only as type reference (dual BSD-2-Clause/Ruby attribution/notices), filtered/
      adapted to mRuby 3.0+patches, no Ruby 4.1-only APIs wholesale; every available
      class declared and method signed or explicit `untyped`/deferred; uncertain/
      native untyped; join via entity/contract IDs and CI cross-validate.
      Availability semantics: available → completion/signature/type-check; absent →
      no completion + `mruby/*` unavailable lint only definitive; uncertain → no
      lint, excluded from default guaranteed completion/signature help, listed in
      coverage. Coverage/tests/reference-build validation; deliverables (inventory
      snapshot, RBS subset with notices, coverage report, fixtures) for F14/F15/F27.
      No shipped dependency/SDK commit.
11. **Fixtures/licensing:**
    - Never commit SDK (`eula.txt` restrictive). `docs/oss` MIT; Prism MIT; RBS
      dual BSD-2-Clause/Ruby; rbs-inline MIT; shadercross zlib; public
      `DragonRuby/SDL` hard fork zlib (cited provider evidence).
    - **Documentation use policy decided (2026-12-30, F01-GAP-07):** SDK docs are
      EULA-governed, not assumed MIT; never commit/embed docs files. Use only as
      cited research/fact source; write original zilant-authored summaries with
      provenance; code examples original or verified MIT/OSS/permissive with
      attribution; optional public help URIs stored as text (no runtime fetch/
      mirroring); permission/license review needed to bundle upstream text/examples
      later. Policy in F01-API-31..34 and design §2.1/§2.2/§2.7.
    - Samples: 228 apps, 228 license files, 225 contain MIT License; anomalies
      include all-rights-reserved music, Creative Commons audio, public-domain regex
      code, etc. Use samples as local-only corpus by default; committed fixtures are
      original synthetic (`testdata/fixtures/f01/` manifest) unless permissively
      licensed upstream fixtures are imported with attribution.
    - **Legal/no-copy/SPIRV-Cross policy decided (2026-12-30, F01-GAP-36/37,
      F01-FIX-07..11):** docs/samples/assets local-only/never copied/embedded/
      packaged; synthetic MIT committed fixtures or minimal verified permissive
      imports with manifest source/revision/license/attribution/review; no blanket
      sample MIT assumption, exclude mixed/anomalous/EULA/SDK binaries unless
      explicit permission+review; local corpus research only. SPIRV-Cross bundled
      0.68.0 headers `SPDX-License-Identifier: Apache-2.0 OR MIT` (Arm Limited/
      contributors), pkgconfig Apache-2.0, no standalone file; not redistributed →
      no current notice; future reuse choose license + notices/provenance + review.
      Repo/CI/release checks reject SDK paths/artifacts, validate manifest, scan
      release; optional maintainer scans for gitignore/caches; release checklist
      licensing review; full audit only before future import/distribution. Tests
      cover manifest/path/artifact/no-copy/provenance checks; not legal advice.
    - **SDK corpus CI policy decided (2026-12-30, F01-GAP-38, F01-FIX-12..16):**
      two-tier CI. Required/public CI (hosted/forks/no SDK) has no SDK download/
      secrets/mounts/network/self-hosted requirement; runs committed fixtures/
      goldens/build/static/workflow checks. SDK tests helper: explicit env/config
      path; absent → clean skip with reason/count; explicit invalid/incomplete/
      unreadable → fail. Read-only/temp copies outside repo, cleanup, no SDK writes/
      caches/uploads. Optional licensed SDK workflow only maintainer-controlled
      triggers (workflow_dispatch/protected trusted refs) × self-hosted runner with
      pre-provisioned licensed SDK, protected environment/approval/least privilege,
      never fork/untrusted PRs, no download/EULA auto-accept/repo copy; corpus/
      metadata-repro/optional approved probes on temp/read-only no auto-commit.
      No SDK caching; artifacts/logs limited to sanitized summaries/golden facts
      via allowlists, never SDK content/binary dumps; cleanup/repo SDK-free check.
      Not required for external PRs; release checklist records controlled-runner
      verification or explicit omission approval for metadata/profile releases;
      public build/package needs no SDK. Separate workflow definitions + static
      policy tests + synthetic fake-SDK harness tests (skip/invalid/selected/temp/
      cleanup) + workflow/manifest/license tests; no real SDK/network in public.
      F02 implements workflows/harness.
    - Local corpus inventory: 269 sample `.rb`, 6 `.hlsl`, 226 `game_metadata.txt`,
      4 `cvars.txt`, 15 API markdown docs (8,614 lines), 71 OSS Ruby files (24,360
      lines), asset counts in `09-fixtures-and-licensing.md`.

## 3. Design-doc updates / decisions surfaced

- **Design updates/decisions:**
  1. **RBS inline spec (§3.5/§4.9, recorded 2026-12-30):** design updated to pin
     RBS 4.4.1 grammar and define Zilant Inline RBS v1 as a documented superset of
     official RBS 4.4.1 inline syntax plus selected legacy `rbs-inline` v0.14.0
     extensions (see `08-rbs-and-types.md`). No external RBS/Steep compatibility
     promise.
  2. **Config marker/game-root naming (resolved by F06, 2026-12-30):** design
     §2.4 previously mentioned “explicit project config marker” for game root; F06
     defines actual game-root markers (`app/main.rb`/`app/main.rbc`; candidate
     `app/` + `metadata/game_metadata.txt`) and treats `zilant.toml` as project
     config scope resolved per game root walking upward, never as a game-root
     marker.
  3. **Version grammar/fallback (§2.3/§2.6/§2.7, recorded 2026-12-30):** strict
     dotted numeric grammar, numeric padded ordering, profile-id preservation,
     generator source-agreement validation/duplicate rejection, exact→floor→
     unknown-best-effort resolution with unparseable warnings and version-sensitive
     rule suppression; F01-GAP-03 resolved.
  4. **Tier model/conflicts (recorded 2026-12-30):** design §2.5/§5.4 updated with
     per-tier `allowed | denied | uncertain` availability states; shaders = Standard
     denied / Indie+Pro allowed; `hd` = Pro allowed / Standard+Indie uncertain;
     uncertain capabilities never trigger tier lint or confident badges. Doc
     verification remains as follow-up.
  5. **API extraction/native overlay (§2.1/§2.7, recorded 2026-12-30):** documented
     public API authority, source-layer roles, curated native/FFI overlay schema,
     coverage reports, no reverse engineering/runtime dependency; F01-GAP-04
     resolved.
  6. **Docs↔entity mapping (§2.1/§2.7, recorded 2026-12-30):** mapping overlay
     statuses, property/contract field mapping, original summaries/provenance,
     stale-doc handling, and CI coverage gates; F01-GAP-05 resolved.
  7. **Structured call contracts (§2.1/§2.7, recorded 2026-12-30):** model
     separation from RBS, callable/hash/tuple/enum schema fields, completeness/
     confidence states, source precedence, validation/coverage gates, conservative
     consumer behavior; F01-GAP-06 resolved.
  8. **Documentation licensing/use (§2.1/§2.2/§2.7, recorded 2026-12-30):** SDK docs
     never committed/embedded; cited facts allowed; original summaries with
     provenance; original/verified permissive examples only; external help URLs only;
     permission/license review for any upstream bundle; F01-GAP-07 resolved.
  9. **Grammar reconstruction/conformance (§3.1/§3.2/§3.7, recorded 2026-12-30):**
     mRuby 3.0.0 + patches reference workspace, grammar-delta fact sheet, conformance
     corpus, dev-only/optional CI policy, no runtime dependency; F01-GAP-08 resolved
     (execution owned by F08–F12/F13).
  10. **Engine-oracle policy (§3.1/§3.7, recorded 2026-12-30):** reconstructed
      patched-mRuby reference + corpus is authoritative for CI/conformance; engine
      syntax checker not a gate; optional maintainer probe requires explicit
      approval/headless mode; F01-GAP-09 resolved.
  11. **Source encoding/magic comments (§3.3/§3.7/§6.4, recorded 2026-12-30):**
      UTF-8 canonical across file types, BOM preserved/position-accounted, invalid
      UTF-8 diagnostics, magic comments preserved/no decoding switch, verification
      fixtures; F01-GAP-10 resolved.
  12. **mRuby core/stdlib profile (§3.4/§3.5/§3.7, recorded 2026-12-30):** versioned
      inventory with available/absent/uncertain statuses/provenance from
      reconstructed patched-mRuby; curated RBS core subset with upstream RBS as
      reference + attribution; availability semantics, validation/coverage,
      deliverables for F14/F15/F27; F01-GAP-11 resolved.
  13. **Config placement/packaging (§2.4/§7.2, recorded and spike-verified
      2026-12-30):** maintainer-only `dragonruby-publish --only-package` spike on
      isolated temp Pro 7.25 SDK copy confirmed `zilant.toml` inside `mygame/` is
      packaged (root/config/metadata) while outside-game marker is not; conservative
      doctor warning + outside-game docs guidance retained, no auto-edit/unknown-
      file assumptions; F01-GAP-12 resolved/verified.
  14. **Special-file role/load graph (§3.6, recorded 2026-12-30):** boot-entry vs
      conditional-special/auto-discovered-test/explicit-test/ordinary; index all
      project Ruby but load graph from confirmed edges only; no unloaded/unused
      diagnostics from assumptions; timing-detail verification in F06/F08; F01-GAP-13
      resolved.
  15. **C-extension directory/tier policy (§2.5, recorded 2026-12-30):** Standard
      dev-mode loading allowed/production throws/packaging ignores C-extension dirs;
      Indie/Pro allowed/included; `native-extension` file classification skipped by
      scans; optional packaging spike verification else policy final; F01-GAP-14
      resolved.
  16. **Config schema reconciliation (§2.1, recorded 2026-12-30):** evidence-weighted
      canonical keys/values/defaults/provenance; `devtitle`, `shaders`,
      `scale_quality`, `orientation*`, `origin`, `orientation_both` decisions;
      unknown-key quick-fixes; invalid-value diagnostics; F01-GAP-15..20 resolved
      (GAP-18 earlier).
  17. **Config parser/validator policy (§2.1, recorded 2026-12-30):** forgiving
      lossless parse + conservative authoritative-schema validation; no coercion/
      clamping; duplicate warning/last-wins assumption; editor support on partial/
      malformed files; explicit ambiguous/verify backlog to F32; F01-GAP-21 policy
      resolved.
  18. **Platform metadata schema coverage (§2.1/§2.5, recorded 2026-12-30):**
      complete/partial schema coverage; complete ios/cvars/game_metadata; partial
      permissive Steam schema; internal markers/XML excluded; unknown platform
      metadata ignored; Indie/Pro Steam tier; coverage manifest/tests; F01-GAP-22
      resolved.
  19. **Asset extension registry (§4.3, recorded 2026-12-30):** evidence-tiered
      per-kind extension statuses/provenance in metadata; confirmed+observed
      completion; unverified/unknown indexed but not rejected/no unsupported
      diagnostics; missing-asset existence checks extension-independent; naming/
      case rules; tests/coverage/optional verification; F01-GAP-23 resolved.
  20. **Asset data-overlay resolution (§4.3, recorded 2026-12-30):** file APIs
      confirmed `data/`-first; render/audio/font/shader loaders game-root primary
      with data-only `unverified-overlay` (no false missing diagnostics),
      completion/hover/go-to-def statuses, output paths excluded, optional
      verification, fixtures/coverage; F01-GAP-24 resolved.
  21. **Canonical path identity (§4.3/§7.2, recorded 2026-12-30):** raw paths
      preserved; portable `/` game-root-relative canonical key with silent leading
      `./`; explicit resolution bases; backslash candidate + warning; exact-case
      indexed matching independent of host FS with case-mismatch/ambiguity statuses;
      naming/Unicode warnings; absolute/out-of-root classification without missing
      diagnostics; status-aware completion/hover/go-to-def; shared F06 file ID;
      fixtures/optional verification; F01-GAP-25 resolved.
  22. **Asset-role annotations (§2.1/§4.3, recorded 2026-12-30):** metadata-owned
      annotations on structured contract params/hash fields/tuple slots/collection
      elements/attr properties carrying kind/direction/resolver/value policy/status/
      provenance/profile; authoritative-only diagnostics/completion (no name
      heuristics); docs authority + curated overlay + samples as leads; coverage/CI
      validation/golden snapshots; F05/F33 ownership, synthetic tests, optional
      verification; F01-GAP-26 resolved.
  23. **HLSL shader-stage profile (§2.1/§4.3, recorded 2026-12-30):** public
      DragonRuby/SDL fork provider contract confirms SDL_GPU 2D renderer custom
      fragment-only shaders with fixed internal vertex stage; fragment confirmed,
      other stages denied/unsupported; conservative unambiguous unsupported-stage
      diagnostics, ambiguous/unknown silent; observed entrypoint/wrapper boundaries;
      metadata profile/version, provenance/license matrix, mock future profile/tests;
      F01-GAP-27 resolved.
  24. **HLSL language/preprocessor/include policy (§2.1/§4.3/§6.4, recorded
      2026-12-30):** versioned metadata language/toolchain profile with confirmed/
      observed/uncertain/denied features; broad common-HLSL parser with profile-
      gated semantic/completion behavior; directive-preserving preprocessor with
      simple conditional/macro handling and unknown degradation; guarded include
      resolution with root restriction, cycle/unresolved handling; synthetic
      fixtures/tests/optional maintainer-only verification; F01-GAP-28 resolved.
  25. **HLSL uniform contract (§2.1/§4.3, recorded 2026-12-30):** ordered `{type:,
      value:}` descriptors; int/float confirmed/observed, other types uncertain/
      accepted not hard-errored; name not current binding/legacy API stale;
      cbuffer at b0/space3 name-agnostic; observed positional mapping for hover/
      completion without hard mismatch diagnostics; metadata/versioning/tests/
      optional verification; F01-GAP-29 resolved.
  26. **HLSL compiler-parity/toolchain policy (§2.1/§4.3, recorded 2026-12-30):**
      Zilant analyzer/profile authority; no DXC/engine parity or copied messages;
      per-profile toolchain fingerprint with shadercross 3.0.0 and exact DXC
      version unknown/no binary scraping; conservative profile-gated diagnostics
      and Zilant-reparse formatter safety; wrapper unknowns recorded; synthetic
      tests/optional maintainer-only synthetic conformance probe; no SDK/compiler
      in CI/release/users; F01-GAP-30 resolved.
  27. **HLSL texture-binding policy (§2.1/§4.3, recorded 2026-12-30):** ordered
      render-target symbol array; t0/s0 reserved primary scene texture; entries map
      t1/s1.. up to 15 additional (16-sampler provider cap; static >15 diagnostic);
      render-target indexing/completion/go-to-def/hover; unresolved advisory/dynamic
      skip/non-symbol contract diag; shader slot hover mapping; no override/sampler/
      storage claims; metadata/versioned/limit tests/optional maintainer-only probe;
      F01-GAP-32 resolved.
  28. **Legal/no-copy/SPIRV-Cross policy (§2.2/§2.7/§7.7, recorded 2026-12-30):**
      no SDK docs/samples/assets/binaries in repo/fixtures/release; local-only
      validation input with synthetic fixtures; verified per-file import exception
      with manifest/attribution/review; SPIRV-Cross headers Apache-2.0 OR MIT
      (0.68.0), not redistributed/no current notice, future reuse terms/notices;
      automated repo/CI/release/manifest scans and release licensing review;
      optional maintainer scans; full audit only before future distribution/import;
      F01-GAP-36/37 resolved.
  29. **Licensed SDK corpus CI policy (§7.7, recorded 2026-12-30):** two-tier CI—
      public required no-SDK CI with clean skip/invalid-fail harness;
      optional maintainer-controlled self-hosted licensed SDK workflow with
      protected triggers, read-only/temp copies, no cache/upload/SDK content,
      sanitized summaries, release checklist verification; separate workflows +
      static policy/manifest/license tests + fake-SDK harness tests; F02 owns
      implementation; F01-GAP-38 resolved.

## 4. Gap register

| Gap ID(s) | Gap | Next step / owner |
|---|---|---|
| F01-GAP-01 | No structured per-API tier matrix | **Resolved 2026-12-30:** evidence-first curation policy F01-TIER-09 recorded (`01-release-and-tiers.md`, design §2.5); incremental curation/coverage in F05/F27 |
| F01-GAP-03 | Future DragonRuby version identifier syntax/ordering fallback unknown | **Resolved 2026-12-30:** policy F01-REL-05 recorded in `01-release-and-tiers.md` and design §2.3/§2.6/§2.7 (strict dotted numeric grammar, floor fallback, unparseable→unknown best-effort, generator validation) |
| F01-GAP-02 | Shader tier conflict and `hd` tier conflict | **Resolved 2026-12-30:** decisions recorded in `01-release-and-tiers.md` and design §2.5/§5.4 (shaders Standard denied/Indie+Pro allowed; `hd` Pro allowed/non-Pro uncertain); doc verification follow-up |
| F01-GAP-04 | Native/FFI API inventory incomplete from OSS source | **Resolved 2026-12-30:** documented-public-API authority + curated native/FFI overlay + coverage reports (F01-API-15..18, design §2.1/§2.7); optional maintainer probe requires approval |
| F01-GAP-05 | Docs↔entity mapping heading-based/inconsistent | **Resolved 2026-12-30:** hybrid discovery + reviewed mapping overlay with statuses/provenance/stale detection/CI gates (F01-API-19..24, design §2.1/§2.7) |
| F01-GAP-06 | No structured parameter/enum contract globally | **Resolved 2026-12-30:** structured callable/hash/tuple/enum contract model/overlay/coverage policy recorded (F01-API-25..30, design §2.1/§2.7) |
| F01-GAP-07 | `docs/api` prose licensing not MIT-marked | **Resolved 2026-12-30:** documentation licensing/use policy F01-API-31..34 recorded (no SDK docs committed/embedded; cited facts + original summaries; original/verified permissive examples; external URLs only; permission for upstream bundles) |
| F01-GAP-08 | Exact syntax changes from DragonRuby mRuby patches unanalyzed | **Resolved 2026-12-30:** reconstruction/conformance policy F01-LANG-16..20 recorded (`03-language-and-parser.md`, design §3.1/§3.2/§3.7); grammar-delta + corpus produced by F08–F12/F13 |
| F01-GAP-09 | Engine syntax-checker CI feasibility unresolved | **Resolved 2026-12-30:** engine syntax checker excluded from required CI/conformance/release gates (F01-LANG-21, design §3.1/§3.7); reconstructed patched-mRuby reference+corpus authoritative; optional maintainer-only probe requires explicit approval/confirmed headless mode |
| F01-GAP-10 | Source encodings/magic comments undocumented | **Resolved 2026-12-30:** encoding/magic-comment policy F01-LANG-22..24 recorded (`03-language-and-parser.md`, design §3.3/§3.7/§6.4): UTF-8 canonical, BOM preserved, invalid-UTF-8 diagnostics, magic comments preserved/no switch; verification fixtures in patched-mRuby workstream |
| F01-GAP-11 | mRuby core/stdlib surface after patches needs extraction | **Resolved 2026-12-30:** core/stdlib profile/curation policy F01-LANG-25..29 recorded (`03-language-and-parser.md`, `08-rbs-and-types.md`, design §3.4/§3.5/§3.7): reconstructed-reference inventory available/absent/uncertain + provenance, curated RBS subset, availability semantics, coverage/tests, F14/F15/F27 deliverables |
| F01-GAP-12 | Unknown-file packaging behavior (`zilant.toml` in game-only repo) unverified | **Resolved and spike-verified 2026-12-30:** approved maintainer-only `dragonruby-publish --only-package` spike on isolated temp Pro 7.25 SDK copy confirmed `zilant.toml` inside `mygame/` (root/config/metadata) is packaged; marker outside `mygame/` is not. Retain conservative doctor warning + outside-game docs guidance; record in `04-layout-and-loading.md`/`source-manifest.yaml`; F06/F07 expose warning metadata without running packaging |
| F01-GAP-13 | Special `app/repl.rb`/tests/stdin load timing unclear | **Resolved 2026-12-30:** special-file/load-graph policy F01-LANG-30 / F01-LAY-11..13 recorded (`03-language-and-parser.md`, `04-layout-and-loading.md`, design §3.6): role classification, index all Ruby but load graph from confirmed edges only, no unloaded/unused diagnostics from assumptions; timing-detail verification in F06/F08 static inspection |
| F01-GAP-14 | C-extension dirs packaging skip scope ambiguous (Standard vs all tiers) | **Resolved 2026-12-30:** policy F01-LAY-14..16 / F01-TIER-10 recorded (`04-layout-and-loading.md`, `01-release-and-tiers.md`, design §2.5): Standard dev-only/production throw/packaging ignores dirs; Indie/Pro allowed/included; `native-extension` classification; optional packaging spike verification |
| F01-GAP-15..20 | Config doc discrepancies: `devtitle`/`devname`, `shaders` undocumented, `scale_quality`, `hd` tier, orientation values, `origin`/`orientation_both` | **Resolved 2026-12-30:** GAP-18 (`hd` tier policy) and GAP-15..17,19,20 via canonical schema decisions F01-CFG-09..16 (`05-config-schemas.md`, design §2.1): `devtitle`/`shaders`/`scale_quality`/`orientation*`/`origin`/`orientation_both` + reconciliation policy |
| F01-GAP-21 | Native config parser edge cases undocumented | **Resolved policy 2026-12-30:** two-layer forgiving parse + conservative authoritative-schema validation policy F01-CFG-17..21 recorded (`05-config-schemas.md`, design §2.1); explicit 12-item ambiguous/verify backlog + fixtures/tests handed to F32 |
| F01-GAP-22 | Full `steam_metadata.txt`/platform config schemas incomplete | **Resolved 2026-12-30:** platform metadata coverage policy F01-CFG-22..26 recorded (`05-config-schemas.md`, design §2.1/§2.5): complete schemas for cvars/game_metadata/ios; partial permissive Steam schema; internal markers/XML excluded; unknown platform files ignored; coverage manifest/tests; optional verification |
| F01-GAP-23 | Complete supported image/asset extension list not enumerated | **Resolved 2026-12-30:** evidence-tiered asset extension registry policy F01-AST-11..15 recorded (`06-assets.md`, design §4.3): confirmed/observed/unverified/unknown statuses, confirmed+observed completion, no unsupported-format diagnostics, extension-independent missing checks, tests/coverage/optional verification |
| F01-GAP-24 | Whether asset loaders honor `data/` overlay unknown | **Resolved 2026-12-30:** resolver/overlay policy F01-AST-16..20 recorded (`06-assets.md`, design §4.3): file APIs confirmed data-first; render/audio/font/shader game-root primary + data-only unverified-overlay, no false missing diagnostics, status-aware completion/go-to-def/hover, optional verification, fixtures/coverage |
| F01-GAP-25 | Leading `./`/separator/case canonicalization unspecified | **Resolved 2026-12-30:** canonical path policy F01-AST-21..26 recorded (`06-assets.md`, design §4.3/§7.2): portable `/` keys preserving raw paths, silent leading `./`, host-independent exact-case matching with mismatch/ambiguity statuses, backslash portability warning + conservative candidates, out-of-root classification, shared F06 file ID, statuses/fixtures/optional verification |
| F01-GAP-26 | Asset-path API contexts beyond observed list | **Resolved 2026-12-30:** asset-role annotation policy F01-AST-27..32 recorded (`06-assets.md`, design §2.1/§4.3): metadata annotations on contract params/hash fields/tuple slots/collection elements/attr properties; kind/direction/resolver/value policy/status/provenance; curated overlay with docs authority and advisory candidates; authoritative-only gating/no heuristics; coverage/CI gates; ownership/tests/optional verification |
| F01-GAP-27 | HLSL shader stages and whether vertex/geometry/compute shaders exist | **Resolved 2026-12-30:** SDL_GPU 2D renderer provider contract confirms fragment-only custom shaders with fixed internal vertex stage (`DragonRuby/SDL` fork, zlib, commit captured); F01-HLSL-17..21 recorded (`07-hlsl.md`, design §2.1/§4.3): fragment confirmed, other stages denied/unsupported, conservative unambiguous stage diagnostics, observed entrypoint/wrapper boundaries, metadata profile/tests, no engine probe needed |
| F01-GAP-28 | HLSL language/profile version and preprocessor/include extent undocumented | **Resolved 2026-12-30:** F01-HLSL-22..26 recorded (`07-hlsl.md`, design §2.1/§4.3/§6.4): versioned language/toolchain profile with confirmed/observed/uncertain/denied features; broad common-HLSL parser and profile-gated semantics/completion; directive-preserving preprocessor with simple conditionals/macros and unknown degradation; guarded project-root include resolution, cycle/unresolved handling; fixtures/tests/optional maintainer-only verification |
| F01-GAP-29 | HLSL uniform type/name contract | **Resolved 2026-12-30:** F01-HLSL-27..30 recorded (`07-hlsl.md`, design §2.1/§4.3): ordered `{type:, value:}` descriptors; `:int`/`:float` confirmed/observed and default completion; other types uncertain/accepted/no hard error; `name` not current binding and legacy `shader_uniforms` stale; fragment cbuffer at `b0`/`space3` name-agnostic; observed positional mapping for hover/completion without hard mismatch diagnostics until verified; tests/optional maintainer-only probe |
| F01-GAP-30 | Exact DXC version and engine validation/error behavior | **Resolved 2026-12-30:** F01-HLSL-31..34 recorded (`07-hlsl.md`, design §2.1/§4.3): Zilant analyzer/profile authority with no DXC/engine parity or copied messages; toolchain fingerprint (shadercross 3.0.0, exact DXC unknown/no binary scraping); conservative profile-gated diagnostics/Zilant-reparse formatter; wrapper unknowns; synthetic tests/optional maintainer-only synthetic probe; no SDK/compiler in CI/users/release |
| F01-GAP-32 | Texture/render-target binding rules | **Resolved 2026-12-30:** F01-HLSL-35..38 recorded (`07-hlsl.md`, design §2.1/§4.3): `t0`/`s0` reserved primary draw texture; ordered render-target `textures` entries map to `t1`/`s1`..`t15`/`s15` in space2; static >15 `texture-binding-limit`; render-target symbol index/completion/go-to-def/hover; unresolved advisory/dynamic skip/non-symbol contract diagnostic; shader slot hover mapping; no override/sampler-filtering/storage claims; metadata/profile/tests/optional maintainer-only probe |
| F01-GAP-31 | Shader tier gating conflict | **Resolved 2026-12-30:** shaders Standard denied / Indie+Pro allowed (see GAP-02/F01-TIER-03) |
| F01-GAP-33 | RBS 4.4.1 official inline vs legacy rbs-inline v0.14.0 choice | **Resolved 2026-12-30:** Zilant Inline RBS v1 (official base + legacy extensions) recorded in design §3.5 and `08-rbs-and-types.md`; F13/F14 to publish standalone spec and verify Data/Struct availability |
| F01-GAP-34, 35 | No official mRuby RBS; dual RBS license attribution for derived signatures | **Resolved policy 2026-12-30:** core-profile curation policy (F01-GAP-11/F01-RBS-10) + dual BSD-2-Clause/Ruby attribution/notice plan recorded; execution/notices owned by F14/F15/release |
| F01-GAP-36, 37 | Sample/assets/docs legal review; spirv-cross license file not found | **Resolved 2026-12-30:** F01-FIX-07..11 recorded (`09-fixtures-and-licensing.md`, design §2.2/§2.7/§7.7): docs/samples/assets local-only/no-copy default; synthetic MIT or verified per-file imports with manifest/attribution/review; mixed/anomalous/EULA/SDK binaries excluded; SPIRV-Cross headers/pkgconfig Apache-2.0 OR MIT (0.68.0), not redistributed/no current notice, future reuse terms/notices; repo/CI/release/manifest scans and release review; full audit only before future distribution/import |
| F01-GAP-38 | Licensed SDK corpus CI policy | **Resolved 2026-12-30:** F01-FIX-12..16 recorded (`09-fixtures-and-licensing.md`, design §7.7): two-tier CI—public/required no-SDK CI with helper skip/invalid-fail semantics and no network/secrets/self-hosted; optional maintainer-controlled/self-hosted licensed SDK workflow on manual/protected trusted refs, read-only/temp copies, protected environment/least privilege, never fork PRs, no cache/upload/SDK content, sanitized artifacts, release checklist verification; separate workflow policy/manifest/license/fake-SDK harness tests; F02 implements |

## 5. Completion checklist (F01-R13)

- [x] All fact-sheet sections produced: `01`–`09`.
- [x] Source provenance captured (`source-manifest.yaml`, line citations, public
      URLs/tags with access date).
- [x] Licensing matrix recorded; SDK gitignored and not tracked.
- [x] Fixture policy and manifest recorded; synthetic MIT fixtures committed under
      `testdata/fixtures/f01/`.
- [x] Gap register populated with next step/owner for all identified gaps.
- [x] F05/F06/F07 and later consumers have facts to draft requirements; RBS inline
      dialect decision recorded (F01-GAP-33 resolved); tier model/conflict,
      API-tier curation, version-grammar/fallback, API extraction/native-overlay,
      docs↔entity mapping, structured contract, documentation-licensing, and
      grammar reconstruction/conformance, engine-oracle, source-encoding, and
      mRuby core/stdlib profile, config placement/packaging, special-file load-graph,
      C-extension tier/directory, config schema reconciliation, config
      parser/validator, platform metadata coverage, asset extension registry, asset
      data-overlay resolution, canonical path, and asset-role annotation decisions
      recorded (F01-GAP-01/02/03/04/05/06/07/08/09/10/11/12/13/14/15/16/17/18/19/20/
      21/22/23/24/25/26/27/28/29/30/31/32/34/35/36/37/38 resolved; all F01 gaps
      resolved);
      The optional packaging verification spike was completed by maintainer
      approval on 2026-12-30 and is recorded in `04-layout-and-loading.md` /
      `source-manifest.yaml`; F06/F07 expose warning metadata without running
      packaging.
- [x] User review/sign-off recorded (2026-12-30; all gaps resolved; F01 approved
      to feed Milestone 0 requirements).

## 6. Refresh procedure for future DragonRuby releases (F01-R14)

1. Obtain and unpack the new licensed SDK locally (keep it under a gitignored path;
   never commit).
2. Record release version (`docs/version.txt`/top of `CHANGELOG-CURR.txt`), build
   date/git SHA (`VERSION.txt`), and recompute `source-manifest.yaml` file/dir hashes.
3. Re-run F01 inspection checklists: version/tier markers, API sources/docs diffs,
   mRuby `version.h`/new patches, layout/config files, sample shader/toolchain
   versions, sample/API stats, license files.
4. Diff fact sheets against previous snapshot; update `docs/research/f01/*` and
   `source-manifest.yaml`; add/refresh synthetic fixtures only when specs change.
5. Re-run provenance/license review and release checklist; update supported engine
   profile list in zilant metadata (F05/F07).
