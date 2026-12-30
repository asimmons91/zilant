# 01 — Release Identity and Tier Model

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`

## 1. Release identity

### Facts

- **F01-REL-01 (`confirmed-source`)** — `$SDK/docs/version.txt` contains exactly `7.25`
  with no trailing newline. `$SDK/CHANGELOG-CURR.txt:1` starts with `* 7.25`.
  `$SDK/CHANGELOG-PREV.txt:1` starts with `* 6.58`.
- **F01-REL-02 (`confirmed-source`)** — `$SDK/VERSION.txt:1-2` contains build metadata,
  not the release number:
  - `date: Sun Oct 25 14:58:00 CDT 2026`
  - `git: 3b429fe123106ef067a09ff7823ce346ef2061f7a`
- **F01-REL-03 (`observed`)** — `$SDK/docs/public/version.js:3-13` fetches
  `/version.txt`, trims it, and displays `v${v}`; `docs/version.txt` is the local
  file with `7.25`. The SDK/package directories themselves contain no version
  number in their names (`dragonruby-pro-linux-amd64/dragonruby-linux-amd64`).
- **F01-REL-04 (`observed`)** — Release numbering uses dotted numeric components
  with non-sequential minor values (for example changelog has `7.25`, `7.24`, `6.58`).
  Lexicographic comparison would be wrong (`7.9` vs `7.25`).

### Recorded version identity/ordering/resolution decision (2026-12-30)

- **F01-REL-05 (`decided`, F01-GAP-03):**
  - **Canonical release identifier:** the value in `docs/version.txt` / top entry
    of `CHANGELOG-CURR.txt` (`7.25` for this SDK). `VERSION.txt` date and git SHA
    are separate **build provenance** fields.
  - **Grammar:** dotted numeric components after trimming whitespace/newline:
    `^[0-9]+(\.[0-9]+)*$`; reject empty components, leading zeros (except `0`
    itself), signs, leading `v`, suffixes/prerelease/build labels. Future syntax
    requires an explicit zilant parser/spec update in a zilant release; no
    heuristic reinterpretation.
  - **Ordering/equality:** compare integer components left-to-right, treating
    missing trailing components as zero (`7.25` == `7.25.0`; `7.25.1` > `7.25`;
    `7.25` > `7.9`; `6.58` < `7.1`). Preserve raw spelling for display and profile
    ID (`dragonruby-<raw version>`, e.g. `dragonruby-7.25`); generator rejects
    numerically equivalent duplicate profiles.
  - **Generator validation:** `docs/version.txt` and the top `CHANGELOG-CURR.txt`
    heading must both parse and be numerically equal. Missing, unparseable, or
    disagreeing values fail profile generation with a clear error requiring
    maintainer review; `VERSION.txt` alone is never sufficient to identify the
    release.
  - **Runtime target resolution:** exact match (raw or numerically equal) uses the
    profile with exact confidence and enables version-sensitive diagnostics.
    Canonical numeric but unbundled → floor profile (highest bundled ≤ target;
    oldest if target older than minimum; newest if newer than maximum), one
    warning, suppress version-sensitive diagnostics. Non-empty but non-canonical/
    unparseable target → treat as unknown/unparseable, use newest bundled profile
    best-effort, emit one warning/status naming value/reason (LSP diagnostic on
    `zilant.toml` when explicit; CLI stderr; `doctor` details), suppress
    version-sensitive diagnostics; analysis continues and no ordering is guessed.
    Unset target → config → detected SDK version → newest bundled inferred profile,
    suppressing version-sensitive rules when not exact. SDK mismatch/unparseable
    SDK version → configured target wins with same warning policy; no startup
    failure.
  - **Tests:** cover ordering/equality, invalid identifiers (`v7.25`, `7.25-beta`,
    `7.25.`, `7..25`, `07.25`, empty/whitespace), floor edge cases, unparseable
    target fallback/warning/suppression, generator mismatch/duplicate rejection,
    and LSP/CLI/doctor warning/exit behavior.
- **Support policy:** `7.25` is the latest stable available at capture time. Future
  stable releases are added via zilant releases; old uncaptured releases are not
  fetched. Previously captured profiles remain bundled and targetable.

## 2. Tier model

### Tier names and evidence

- **F01-TIER-01 (`confirmed-source`)** — The three license tier names in the SDK
  documentation are **Standard**, **Indie**, and **Pro**:
  - `$SDK/docs/guides/updating-dragonruby.md:23,55-60,76,108-113,126,158-160`
    distinguishes `(Standard License)` from `(Indie/Pro License)` and separate
    Indie vs Pro download URLs.
  - `$SDK/docs/api/runtime.md:314-316` has an “Indie and Pro Functions” section.
  - `$SDK/docs/guides/deploying-to-steam.md:10-12,152-154` refers to “Indie or Pro
    subscription” and “Indie and Pro license tiers” versus “Standard license”.
  - `$SDK/mygame/metadata/game_metadata.txt:24` says “Flags available at all
    licensing tiers” while `:100` says “Flags available in DragonRuby Game Toolkit
    Pro”.
- **F01-TIER-02 (`confirmed-source`)** — `Kernel.version_pro?` is documented as
  “Returns `true` if the version of DragonRuby is NOT Standard Edition”
  (`$SDK/docs/api/runtime.md:1195-1197`) and delegates to native FFI
  (`$SDK/docs/oss/dragon/runtime/developer_support.rb:21-23`). It cannot distinguish
  Indie from Pro.

### Capability evidence (draft matrix)

| Capability / flag | Standard | Indie | Pro | Source / confidence |
|---|---|---|---|---|
| Base engine/game runtime | Yes | Yes | Yes | EULA/guides (`confirmed-source`) |
| `version_pro?` | `false` | `true` | `true` | `docs/api/runtime.md:1195-1197`; `confirmed-source` for meaning, runtime value not executed |
| `dlopen` / `get_dlopen_path` API | Dev-mode loading allowed; production throws; C-extension dirs ignored in packaging (**decided F01-TIER-10**) | Yes (general/production) | Yes (general/production) | `docs/api/runtime.md:314-335`; `04-layout-and-loading.md` F01-LAY-14..16 |
| Compile/publish C Extensions | No (no build deps; dev loading allowed; dirs ignored in packaging) | Yes (compiled artifacts included in packaging) | Yes (compiled artifacts included in packaging) | `docs/api/runtime.md:324-331`; `samples/12_c_extensions/.../native/`; `docs/samples/c-extensions.md` |
| Streamlined `dragonruby-publish` Steam config | No | Yes | Yes | `docs/guides/deploying-to-steam.md:10-12,152-154`; `confirmed-source` |
| Shaders / HLSL / `shaders=true` | Denied | Allowed | Allowed | **Decided 2026-12-30:** runtime gate `version_pro?` (`require.rb:61-80`; `runtime.md:1195-1197`) + legacy docs `outputs.md:927-935`; Pro-only error text/changelog is a tracked doc discrepancy |
| `hd=true` | Uncertain | Uncertain | Allowed | **Decided 2026-12-30:** Pro allowed; Standard/Indie uncertain due to conflicting metadata template vs docs; no non-Pro tier diagnostics |
| `highdpi` and other `game_metadata.txt:100-191` “Pro Only” keys | Denied | Denied | Allowed | `game_metadata.txt:100-191`; `docs/api/cvars.md:39-45` agree |
| `game_metadata.txt` “Pro Only Feature” section | No | No | Yes | `game_metadata.txt:100-191`: `highdpi`, `packageid`, `orientation_*`, `sprites_directory`, `hd_letterbox`, `compile_ruby`, `hd_max_scale` (`confirmed-source` for file/handbook comments; enforcement not executed) |
| Mobile/iOS packaging | Standard guide exists; Pro features differ | Yes (Indie/Pro) | Yes | `docs/guides/updating-dragonruby.md`; `docs/guides/deploying-to-mobile.md`; `mygame/metadata/ios_metadata.txt:1-2`; partial |
| API-level tier gating | Not systematically marked | Not systematically marked | Not systematically marked | See gap F01-GAP-01 |

### Discrepancies and facts requiring curation

- **F01-TIER-03 (`confirmed-source`, conflicting documentation)** — Shaders:
  - `$SDK/docs/api/outputs.md:927-935` contains an older shader section saying
    shaders are available to Indie and Pro via `dragonruby-shadersim`, are in beta,
    and must be GLSL ES2 compatible (also documents `shader_path`, `shader_uniforms`,
    `shader_tex1..15`).
  - Current samples and runtime source use HLSL (`.hlsl`), `outputs.shader = { path: }`,
    `textures:`, and ordered `uniforms:` (`samples/14_shaders/.../app/main.rb`,
    `docs/oss/dragon/outputs.rb:931-961`).
  - `$SDK/docs/oss/dragon/runtime/require.rb:70-80` gates HLSL on `version_pro?`
    (any non-Standard) and `game_metadata.shaders=true`, but the raised message says
    “Shaders are only available in the DragonRuby Pro License”.
  - `$SDK/CHANGELOG-CURR.txt:37-68` tags shader releases `[Pro] [Shaders]` (early
    access/experimental); `$SDK/docs/changelog.txt:1702-1705` has older
    `[Pro] [Indie] [Shaders]` shader-sim entries.
  - **Decision (2026-12-30):** use runtime enforcement as the authority for
    developer-facing behavior: shaders/HLSL/`shaders=true` are **Standard denied,
    Indie allowed, Pro allowed**. The Pro-only error message (`require.rb:71`) and
    recent `[Pro]` changelog tags are recorded as a documentation discrepancy to
    verify with DragonRuby; lint must not warn on Indie shader usage because the
    runtime gate allows it. Standard usage may be flagged as tier-restricted.
- **F01-TIER-04 (`confirmed-source`, conflicting documentation)** — `hd`:
  - `game_metadata.txt:24,70-73` lists `hd=true` under “Flags available at all
    licensing tiers”.
  - `docs/api/cvars.md:41-42` labels `hd` and `highdpi` as Pro features.
  - `docs/api/grid.md:177-191` says “HD, HighDPI, and All Screen Modes” properties
    are available to Pro license holders.
  - **Decision (2026-12-30):** `hd=true` is **Pro allowed; Standard/Indie
    uncertain**. Do not emit tier diagnostics for `hd` on non-Pro tiers; do not
    show a confident Pro tier badge for `hd` (neutral/unclear). `highdpi` and the
    other explicit Pro-only metadata keys remain definitively Pro-only. Confirm
    `hd` with DragonRuby docs/maintainers or a Standard/Indie SDK build when
    available.
- **F01-TIER-05 (`confirmed-source`)** — `game_metadata.txt:103-191` and
  `docs/api/cvars.md:35-45` cover overlapping but not identical key sets and labels
  (for example `orientation_ios`/`orientation_android` allowed `inherit` in the
  metadata file but the cvars table lists only `landscape`/`portrait`; `shaders` is
  absent from both narrative docs and present in samples/runtime code). Full schema
  reconciliation is in `05-config-schemas.md`.

### Tier detection signal

- **F01-TIER-06 (`confirmed-source` / `observed`)** — No static license/tier marker
  was found in the inspected SDK:
  - `.dragonruby/` contains `default_readme.txt`, `.DS_Store`, stubs, shader
    cross-compilation tooling, `sprites/wizards`, but no license/tier file
    (`find $SDK/.dragonruby -maxdepth 2 -printf '%y %P\n'`, inspected 2026-12-30).
  - `runtime/developer_support.rb:21-23` asks native `@ffi_misc.version_pro?`; it is
    a runtime check, not a static file signal, and only answers “not Standard”.
  - Tier-specific download endpoints are documented in
    `docs/guides/updating-dragonruby.md:55-60,108-113,158-...` (Standard via butler,
    Indie/Pro via authenticated DragonRuby URLs), implying tier is attached to the
    distributor account/download rather than a readable SDK file.
- **Recommendation for F07:** treat tier as **explicit project config or unknown**.
  A local SDK inspection may be recorded as “Pro SDK observed” only if a reliable
  marker is found in a future SDK; do not infer Indie vs Pro from executable
  contents or runtime execution. Unknown-tier behavior from design §2.5 applies.

## 3. Recorded tier availability policy (2026-12-30)

- **F01-TIER-07 (`decided`):** Model every API/key/feature with per-tier
  availability `allowed | denied | uncertain`, plus provenance notes.
  - Tier lint emits diagnostics only when the project's resolved tier is known and
    the capability is definitively `denied`; uncertain capabilities stay silent.
  - Completion shows definitive tier badges only; uncertain capabilities get no
    badge or a neutral “tier unclear” marker and are not filtered as denied.
  - Unknown project tier suppresses all tier diagnostics; completion still shows
    all APIs.
  - Tier detection remains explicit config → reliable SDK/license signal → unknown;
    never infer tier from Pro SDK files or by executing the engine.
- **F01-TIER-08 (`decided`):**
  - `hd`: Pro allowed; Standard/Indie uncertain (no non-Pro tier diagnostics).
  - Shaders/HLSL/`shaders=true`: Standard denied; Indie and Pro allowed (runtime
    `version_pro?` gate authority; error text/changelog discrepancy tracked for
    verification).
  - `highdpi`, `packageid`, `orientation_*`, `sprites_directory`, `hd_letterbox`,
    `compile_ruby`, `hd_max_scale`: Pro allowed; Standard/Indie denied.
  - **F01-TIER-10 (`decided`, F01-GAP-14):** C extensions / `dlopen` /
    `get_dlopen_path`: Indie/Pro allowed generally/in production; Standard dev-mode
    loading allowed (no build dependencies), production `dlopen` throws, Standard
    packaging ignores C-extension directories; Indie/Pro packaging includes compiled
    extension artifacts. Tier badges note Standard dev-only nuance; Standard
    production/packaging warning allowed, dev-mode use not error; unknown tier
    silent. `native/`/`app-native/`/platform variants classified `native-extension`
    and skipped by default Ruby/RBS/HLSL/config/asset scans; optional approved
    packaging spike verification, otherwise documented policy final.
  - Other API/feature tier entries are curated in metadata; undocumented or
    conflicting entries use `uncertain`.
- **Verification follow-up:** ask DragonRuby maintainers or inspect Standard/Indie
  SDK builds/docs to confirm `hd` non-Pro availability and the shader Pro-only
  wording; update metadata if evidence changes. Tracked as verification notes under
  resolved F01-GAP-02/F01-GAP-18/F01-GAP-31.
- **F01-TIER-09 (`decided`, F01-GAP-01 policy):** API/feature tier availability is
  an evidence-first curated overlay:
  - `allowed`/`denied` only from explicit documentation or source evidence; absence
    of evidence or conflicting sources defaults to `uncertain`.
  - Candidate discovery from docs/changelog tier mentions is advisory only; keyword
    matches or Pro-SDK sample usage never create definitive tier tags (Pro samples
    use Pro features everywhere; changelog `[Pro]` tags have known inconsistencies).
  - Initial definitive coverage (F05): all tier-labeled `game_metadata.txt` keys,
    explicit code-level gates (`version_pro?` checks such as shaders, documented
    `dlopen`/`get_dlopen_path`), explicit docs tier sections
    (e.g. `docs/api/runtime.md:314-335`, `docs/api/grid.md:177-210`), and any
    clearly tier-annotated API docs. Everything else remains `uncertain`.
  - Metadata CI/reporting: report counts of definitive vs uncertain entities, entries
    with provenance, and untagged explicit doc tier references; require provenance
    notes on every definitive tier assignment.
  - Tier lint rule `dragonruby/tier-restricted-api` ships only for the curated
    definitive subset and documents its coverage; missing/uncertain tier knowledge
    never produces warnings. Completion badges follow definitive availability only.
  - Curation is incremental (rule authoring/corpus/verification can add entries);
    no exhaustive manual matrix is required before F05 implementation.

## 4. Open gaps (for `00-summary` gap register)

- **F01-GAP-01 (resolved 2026-12-30):** No structured per-API tier matrix; resolved
  by evidence-first curation policy F01-TIER-09 and design §2.5. Remaining work is
  incremental curation/coverage reporting in F05/F27, not a blocking research gap.
- **F01-GAP-02 (resolved 2026-12-30):** Shader tier and `hd` tier decisions
  recorded in F01-TIER-03/04/07/08 and design §2.5/§5.4; remaining doc verification
  is tracked as follow-up, not blocking.
- **F01-GAP-03 (resolved 2026-12-30):** Version grammar, ordering/equality,
  generator source validation, and runtime target fallback policy recorded as
  F01-REL-05 and design §2.3/§2.6/§2.7. Future syntax changes require an explicit
  zilant parser/spec update; no gap remains for current implementation.
