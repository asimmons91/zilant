# 05 — Config File Schemas and Behavior

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`

All config files live under `<game root>/metadata/`. Sample-path citations are
SDK-relative (`mygame/...` or `samples/...`).

## 1. File inventory

| File | Role / source |
|---|---|
| `metadata/game_metadata.txt` | Main game and publishing configuration; default template at `mygame/metadata/game_metadata.txt`; 226 sample copies exist. The name the user notes call `metadata.txt`; actual SDK name is `game_metadata.txt`. |
| `metadata/cvars.txt` | Runtime cvars/logging/render/server configuration; default `mygame/metadata/cvars.txt`; 4 sample copies. |
| `metadata/ios_metadata.txt` | Pro iOS packaging metadata; template `mygame/metadata/ios_metadata.txt:1-13`. |
| `metadata/steam_metadata.txt` | Pro Steam publishing config; documented at `docs/guides/deploying-to-steam.md:150-165`; filtered out before publishing. |
| `metadata/game_metadata.example-lowres.txt` | Example/alternate config preset; not a runtime config by itself. |
| `metadata/icon.png`, `icon_ios.png`, `icon_large.png` | Icon assets referenced by metadata; see `game_metadata.txt:5-8`. |
| `metadata/dragonruby_remote_hotload` | Runtime marker file read by remote hotload (`runtime.rb:33,99`). |
| `metadata/dragonruby_steam_build`, `metadata/dragonruby_production_build` | Build markers referenced in OSS (`runtime.rb:116`; `ios_wizard.rb:1119,1132`). |

## 2. Observed file syntax and parsing behavior

- **F01-CFG-01 (`observed`)** — All observed config files use line-oriented
  `key=value` entries with `#` line comments and blank lines. Values include bare
  strings, numbers, booleans, enums, comma-separated lists, and paths. Examples:
  - `mygame/metadata/cvars.txt:7-9,23-44,51-62`
  - `mygame/metadata/game_metadata.txt:16-21,31,58-59,68,73,81,97,106,111,117-118,128,136,141,166-191`
  - `samples/14_shaders/04_uniforms/metadata/game_metadata.txt:1-11`
- **F01-CFG-02 (`observed`)** — Default `cvars.txt` contains one active line
  (`log.filter_subsystems=HTTPServer,HTTP` at `:44`); the rest of its keys are
  commented examples.
- **F01-CFG-03 (`confirmed-source`)** — The engine exposes parsed files as CVar
  objects in `args.cvars`; each has `value`, `name`, `description`, `type`, `locked`
  (`docs/api/cvars.md:3,15`).
  - `game_metadata.txt` keys are accessed with `game_metadata.` prefix, e.g.
    `args.cvars["game_metadata.version"].value`
    (`docs/oss/dragon/runtime/developer_support.rb:25-27`,
    `docs/api/cvars.md:10`).
  - `cvars.txt` keys appear under their dotted names without a `cvars.` prefix:
    `$cvars['webserver.port'].value` (`docs/oss/dragon/runtime.rb:36`),
    `@args.cvars["webserver.enabled"].value` (`runtime.rb:1483`),
    `@args.cvars["webserver.remote_clients"].value` (`runtime.rb:2267`).
  - `docs/oss/dragon/runtime.rb:230` comments that
    `$gtk.ffi_misc.cvar_register(name, desc, type, deflt)` creates a CVar and
    registers a pending/default value.
- **F01-CFG-04 (`observed`)** — The native config parser is not included in the OSS
  Ruby source. Therefore behavior for inline `#` comments, surrounding whitespace,
  duplicate keys, unknown keys, malformed lines, type coercion failures, quoting/
  escaping, and CRLF/BOM is **not established** from source in this SDK. F32 must
  specify conservative parser/validator behavior and mark these as verification
  items against the engine if behavior parity is required.
- **F01-CFG-05 (`confirmed-source`, legacy helper)** — `docs/oss/dragon/metadata.rb:8-42`
  defines a legacy `Metadata#get_metadata` helper that reads the first six lines of
  `game_metadata.txt` positionally (`dev_id, dev_title, game_id, game_title, version,
  icon`, `:21-30`) and is used by `itch_wizard.rb`; it is **not** the general config
  parser. Do not use it to infer cvars semantics.
- **F01-CFG-06 (`observed`)** — `runtime.rb:2152` reads `metadata/game_metadata.txt`
  directly for a game id line, showing files can also be read as plain text outside
  the CVar layer.

## 3. `cvars.txt` schema draft

Sources: `mygame/metadata/cvars.txt`, `docs/api/cvars.md`, and OSS runtime accesses.

| Key | Type / allowed values | Default | Evidence / notes |
|---|---|---|---|
| `webserver.enabled` | boolean | `false` | `cvars.txt:4-7`; `docs/api/cvars.md:24`; checked in `runtime.rb:1483` |
| `webserver.port` | integer port | `9001` | `cvars.txt:8`; `docs/api/cvars.md:25`; used `runtime.rb:36,1484,2264` |
| `webserver.remote_clients` | boolean | `false` | `cvars.txt:9`; `docs/api/cvars.md:26`; used `runtime.rb:2267` |
| `log.level` | enum: `spam`, `debug`, `info`, `warn`, `error`, `unfiltered`, `nothing` | `debug` dev / `info` production | `cvars.txt:14-23` |
| `log.level_char` | boolean | `true` | `cvars.txt:25-27` |
| `log.timing` | boolean | `false` | `cvars.txt:29-31` |
| `log.subsystem` | boolean | `true` | `cvars.txt:33-35` |
| `log.filter_subsystems` | comma-separated enum: `Engine`, `Game`, `Render`, `HTTP`, `HTTPServer` | none specified | `cvars.txt:37-44` |
| `renderer.fullscreen` | boolean | `false` (implied commented default) | `cvars.txt:46-51`; equivalent to `$gtk.set_window_fullscreen` |
| `renderer.background_sleep` | numeric milliseconds (0 disables) | `50` per docs | `cvars.txt:53-55`; `docs/api/cvars.md:27` |
| `renderer.borderless` | boolean | `false` (implied) | `cvars.txt:57-62` |

## 4. `game_metadata.txt` schema draft

Primary source: `mygame/metadata/game_metadata.txt`; cross-check docs/api/cvars.md.

### Release/publishing fields (commented by default)

| Key | Type | Notes / evidence |
|---|---|---|
| `devid` | string | Developer/Itch.io id (`game_metadata.txt:16`; `deploying-to-itch.md:35`) |
| `devtitle` | string | Developer/studio display name (`game_metadata.txt:17`); docs table has typo `devname` (`cvars.md:29`) |
| `gameid` | string | Itch.io game id (`game_metadata.txt:18`) |
| `gametitle` | string | Game title (`game_metadata.txt:19`) |
| `version` | string `MAJOR.MINOR` per docs | `game_metadata.txt:20`; `docs/api/cvars.md:32` |
| `icon` | path string | e.g. `metadata/icon.png` (`game_metadata.txt:21`) |

### All-tier fields

| Key | Type / allowed values | Default | Evidence / notes |
|---|---|---|---|
| `orientation` | `landscape`, `portrait`, `landscape,portrait`, `portrait,landscape` | `landscape` | `game_metadata.txt:27-31`; docs table lists only single values (`cvars.md:34`) |
| `aspect_mode` | `0` (16:9), `1` (1:1) | `0` | `game_metadata.txt:33-58`; `cvars.md:47` |
| `aspect_size` | integer seed; allowed lists in file (0: 48/64/72/90/128/144/180/256/360/512/576/720; 1: 32/64/128/256/512/720) | `720` | `game_metadata.txt:35-59`; out-of-range snaps down; portrait swaps dimensions |
| `scale_quality` | `0`, `1`, `2`, `3` | docs says `0` | `game_metadata.txt:61-68` (0 nearest, 1 linear, 2 antialiased, 3 SDL3 pixel art); `cvars.md:37` has different descriptions/default; default template sets `2` at `:68` |
| `hd` | boolean | docs says `false`; default template sets `true` | `game_metadata.txt:70-73`; **tier decision 2026-12-30:** Pro allowed; Standard/Indie uncertain (no non-Pro tier diagnostics; see `01-release-and-tiers.md`) |
| `ignore_directories` | comma-separated directory names | none | `game_metadata.txt:75-81`; packaging ignore, top-level only unless recursive |
| `ignore_directories_recursively` | boolean | `false` | `game_metadata.txt:83-97` |
| `shaders` | boolean | not documented; default false implied by `require.rb` check | Used by `runtime/require.rb:73-80`; samples set `shaders=true` (e.g. `samples/14_shaders/04_uniforms/metadata/game_metadata.txt:11`); absent from `game_metadata.txt` and `docs/api/cvars.md` |
| `origin` | `bottom_left`, `center` | `bottom_left` | Documented only in `docs/api/cvars.md:46`; not found in `game_metadata.txt`; verify runtime key |

### Pro-only section (per `game_metadata.txt:100-191`)

| Key | Type / allowed values | Default | Evidence / notes |
|---|---|---|---|
| `highdpi` | boolean | `false` | `game_metadata.txt:103-106`; `docs/api/cvars.md:42` Pro |
| `packageid` | string reverse-domain | none | `game_metadata.txt:108-111`; Pro |
| `orientation_android` | `inherit`, `landscape`, `portrait` (file) | `inherit` | `game_metadata.txt:113-118`; docs table omits `inherit` (`cvars.md:36`) |
| `orientation_ios` | `inherit`, `landscape`, `portrait` (file) | `inherit` | `game_metadata.txt:113-118`; docs `cvars.md:35` |
| `sprites_directory` | path string | `sprites` (fallback in `developer_support.rb:39-43`) | `game_metadata.txt:120-128`; Pro |
| `hd_letterbox` | boolean | `true` | `game_metadata.txt:130-136`; Pro |
| `compile_ruby` | boolean | `false` | `game_metadata.txt:138-141`; Pro |
| `hd_max_scale` | `0`, `100`, `125`, `150`, `175`, `200`, `250`, `300`, `400` | `0` | `game_metadata.txt:143-191`; Pro |

- **F01-CFG-07 (`confirmed-source`)** — Runtime/OSS accesses confirm these key
  paths: `game_metadata.version`, `game_metadata.sprites_directory`,
  `game_metadata.shaders`, `game_metadata.orientation`, `game_metadata.orientation_ios`,
  `game_metadata.orientation_android`, `game_metadata.hd`, `game_metadata.highdpi`,
  `game_metadata.hd_letterbox`, `game_metadata.aspect_mode`, `game_metadata.aspect_size`,
  `game_metadata.ignore_directories`, `game_metadata.gametitle`, and an observed
  derived/other key `game_metadata.orientation_both` (`runtime/window.rb:85-86`).
- **F01-CFG-08 (`observed`)** — Docs table keys not present in the metadata template:
  `origin` (`docs/api/cvars.md:46`) and `devname` (typo for `devtitle`,
  `cvars.md:29`); docs table omits `shaders`, `ignore_directories_recursively`,
  and the `inherit` orientation value.

## 5. `ios_metadata.txt` schema draft

Source: `mygame/metadata/ios_metadata.txt:1-13`; `docs/api/cvars.md:49-53`.

| Key | Type / allowed values | Evidence |
|---|---|---|
| `teamid` | string (Apple Team ID; Pro) | `ios_metadata.txt:4-5`; `cvars.md:49` |
| `appid` | string (Apple App ID; Pro) | `ios_metadata.txt:6-7`; `cvars.md:50` |
| `appname` | string (recommended under 10 characters) | `ios_metadata.txt:8-9`; `cvars.md:51` |
| `devcert` | string certificate name (Pro) | `ios_metadata.txt:10-11`; `cvars.md:52` |
| `prodcert` | string distribution certificate name (Pro) | `ios_metadata.txt:12-13`; `cvars.md:53` |

## 6. Platform metadata schemas and `steam_metadata.txt` (partial)

Documented in `$SDK/docs/guides/deploying-to-steam.md:150-205` for Indie/Pro
publishing (Steam capability only Indie/Pro per `:152-154`; file filtered out
before packaging per `:156-159`). No sample `steam_metadata.txt` files exist in
the SDK and docs may not list every publish key. Recorded decision 2026-12-30:

- **F01-CFG-22 (`decided`, coverage model):** Each config-file schema declares
  coverage `complete` or `partial`. Known-key validation/completion runs for both;
  unknown-key warnings and required/absence checks run only for `complete`
  authoritative schemas. `cvars.txt`, `game_metadata.txt`, and `ios_metadata.txt`
  are complete for their documented key sets; `steam_metadata.txt` is partial.
- **F01-CFG-23 (`decided`, Steam schema draft, coverage `partial`):**
  - `steam.publish`: boolean default `false`; absent file/key means false; false
    disables upload attempt.
  - `steam.branch`: optional string; blank/unspecified = don't set branch live;
    `public` pushes production; arbitrary branch names allowed (no closed enum).
  - `steam.username`: string (Steamworks Partner login).
  - `steam.appid`: string/identifier, loose validation only (no platform range
    enforcement).
  - `steam.linux_depotid`, `steam.windows_depotid`, `steam.mac_depotid`:
    string/numeric identifier, loose validation only.
  - No unknown-key diagnostics, no missing/absence diagnostics (docs may omit
    keys; optional docs-derived “required when publish=true” checks deferred until
    verified). Known keys get completion/hover/type validation. Tier Indie/Pro
    allowed; Standard unsupported for `dragonruby-publish` Steam capability; file
    filtered from published game so no config-placement warning. No secret/value
    logging; no upload/publish/game execution in tests.
- **F01-CFG-24 (`decided`, `ios_metadata.txt` complete schema):** keys `teamid`,
  `appid`, `appname`, `devcert`, `prodcert` strings; per-key tier/provenance from
  template + `docs/api/cvars.md:49-53` (Pro notes for teamid/appid/devcert/prodcert;
  appname tier nuance/file Pro focus recorded); appname <10-char guidance is a hint,
  not hard error; blank template fields produce no missing-key diagnostics; no
  secret/value logging; completion/hover/quick-fixes enabled.
- **F01-CFG-25 (`decided`, internal markers/other files):**
  `dragonruby_remote_hotload`, `dragonruby_steam_build`,
  `dragonruby_production_build` are internal metadata markers — no completion/
  validation/formatting; Android manifest override XML files are outside F32
  `key=value` config scope (future XML validation only if requested); unrecognized
  platform metadata files are ignored with no guessed schema.
- **F01-CFG-26 (`decided`, coverage/verification):** Schema manifest records
  per-file coverage status/provenance; tests verify known-key defaults/diagnostics,
  partial-schema unknown keys produce no warnings, tier notes, and no secret/value
  leakage. Optional docs/team or approved probe may add Steam keys/tier
  confirmation; without it the partial schema stands. F32 owns implementation.

## 7. Recorded config schema reconciliation decisions (2026-12-30, F01-GAP-15..20)

- **F01-CFG-09 (`decided`, reconciliation policy):** Evidence-weighted canonical
  schema per key with provenance/status:
  - Template + OSS code/samples are primary evidence for settable file keys; docs
    table is secondary. Each key records canonical name, type/allowed values,
    default, provenance citations, and status (`confirmed-template`,
    `code-sample-confirmed`, `documented-only-verification-needed`,
    `derived-internal-excluded`).
  - Conflicting variants are not accepted as aliases unless runtime/source evidence
    later confirms them. Unknown keys warn with closest canonical suggestion
    (quick-fix); invalid values diagnose; never clamp/guess values without evidence.
  - Documented-but-template-missing optional keys are included with
    verification-needed provenance (not required; no absence warning). Derived/
    runtime internal keys are excluded from settable config completion/validation
    and reported as unknown/derived if user writes them.
  - Per-key discrepancy table recorded here; optional verification via DragonRuby
    docs/team or approved engine probe; canonical schema stands if unavailable.
- **F01-CFG-10 (`decided`, F01-GAP-15):** Canonical key is **`devtitle`**
  (examples/guides/OSS/readme use it); `devname` in `docs/api/cvars.md:29` is a
  typo. Do not accept `devname`; report unknown key with suggestion to `devtitle`;
  record docs discrepancy.
- **F01-CFG-11 (`decided`, F01-GAP-16):** Canonical key **`shaders`** (boolean,
  default `false`) is included in the schema/completion/hover/validation with
  provenance `runtime/require.rb:73-80` + shader samples; tier availability
  Standard denied / Indie+Pro allowed (F01-TIER-03); not listed in template/docs but
  canonical by code/sample evidence.
- **F01-CFG-12 (`decided`, F01-GAP-17):** `scale_quality` canonical enum
  `{0,1,2,3}` with default **`0`**; canonical descriptions: `0` nearest neighbor,
  `1` linear, `2` antialiased/linear-compatible (notes 1 and 2 resolve to same
  value), `3` pixel-art / SDL3 pixel-art shader. Template's `scale_quality=2` is an
  explicit sample setting, not the default; docs `anisotropic` wording and
  `outputs.md:751` `2=PIXELART` comment are stale discrepancies. Invalid/out-of-range
  values diagnose; do not clamp/guess.
- **F01-CFG-13 (`decided`, F01-GAP-19):**
  - `orientation` canonical enum `{landscape, portrait, landscape,portrait,
    portrait,landscape}`, default `landscape`; combined values mean first listed
    orientation starts.
  - `orientation_ios`/`orientation_android` canonical enum `{inherit, landscape,
    portrait}`, default `inherit`, Pro-only per tier policy; docs table omits
    `inherit`. Runtime `.include?` permissiveness (`ios_wizard.rb:763-780`) noted
    for future verification; v1 validator uses documented enum.
  - Record docs table gaps; `orientation_both` handled in F01-CFG-15.
- **F01-CFG-14 (`decided`, F01-GAP-20):** `origin` is an optional documented key:
  enum `{bottom_left, center}`, default `bottom_left`, provenance
  `docs/api/cvars.md:46`, status `documented-only-verification-needed`; absent from
  template/OSS access. Include in schema/completion/hover; not required; no warning
  if absent; verify later (docs/team or approved probe).
- **F01-CFG-15 (`decided`, F01-GAP-20):** `orientation_both` is runtime-derived/
  internal (observed `runtime/window.rb:85-86`), not a settable file key. Exclude
  from config-file completion/validation; writing it in metadata produces an
  unknown/derived-key warning with explanation; may be represented as read-only
  derived `args.cvars` metadata with provenance if needed; optional verification.
- **F01-CFG-16 (`decided`):** Other docs-table omissions (e.g.
  `ignore_directories_recursively`) use the template schema with normal provenance;
  per-key discrepancy table closes F01-GAP-15/16/17/19/20 (F01-GAP-18 already
  resolved).

## 8. Recorded config parser/validator policy (2026-12-30, F01-GAP-21)

- **F01-CFG-17 (`decided`, parsing layer):** Forgiving lossless parsing: UTF-8
  with optional BOM/LF/CRLF per F01-GAP-10; blank lines and lines whose first
  non-whitespace char is `#` are comments; `key=value` with leading/trailing
  whitespace around line/key/value trimmed for interpretation while retaining raw
  text/ranges; inline `#` is not stripped (treated as value content; undocumented,
  `ambiguous/verify`); malformed lines (no `=`, empty key) become diagnostic-only
  entries, skipped for interpretation while parsing continues; keys/value lookup
  case-sensitive with lowercase canonical keys. Known-key value parsing is strict:
  lowercase `true`/`false` booleans, integer/number formats, exact canonical enums,
  comma-lists split with item whitespace trimmed, strings preserved (internal spaces
  allowed, no quote processing unless documented). No coercion (`TRUE`/`1`/`yes`
  are invalid booleans), no clamp/guess of invalid values (except documented
  behavior like `aspect_size` snapping may be suggested/noted, never silently
  rewritten); invalid value diagnosed and that key not semantically applied.
- **F01-CFG-18 (`decided`, validation/diagnostics):** Diagnostics only when
  key/schema is known and authoritative; schema-incomplete files (e.g. partial
  `steam_metadata.txt`) produce no unknown-key noise unless coverage marked
  complete. Malformed line/empty key/missing `=` → diagnostic
  (`config/malformed-line`, error/warning, no unsafe quick-fix); line skipped.
  Unknown key → warning (`config/unknown-key`) with confident closest-canonical
  quick-fix (e.g. `devname`→`devtitle`); derived/internal keys (`orientation_both`)
  get specific derived/remove explanation; no unknown-key diagnostics for
  schema-incomplete files. Invalid value for known key → diagnostic
  (`config/invalid-value`) with expected type/enum/range, no clamping; canonical
  syntax not silently coerced; comma-list item enums validated where closed.
  Encoding issues per F01-GAP-10; BOM/CRLF never produce false diagnostics; comment
  lines/indented comments accepted and left untouched; config files are never
  formatted.
- **F01-CFG-19 (`decided`, duplicate keys):** Duplicate key definitions emit a
  warning on duplicates (ranges of both), interpretation assumes last-value-wins
  (common convention) marked `ambiguous/verify`; no automatic deletion/rewrite
  without confirmation; policy updated deliberately if verification shows
  first-wins/error.
- **F01-CFG-20 (`decided`, editor behavior):** Completion/hover/quick-fixes work
  on partial/malformed files: key completion at line start, value/enum completion
  after `=` for known keys, hover for keys/values, typo/derived canonical quick
  fixes, canonical-case value fixes where confident. Required/release keys are
  never diagnosed as missing (template comments expected). Config-file diagnostics
  are project/linter diagnostics and never abort LSP analysis or reload; distinct
  from fatal `zilant.toml` schema errors.
- **F01-CFG-21 (`decided`, verification backlog):** Explicit `ambiguous/verify`
  cases (no engine-parity claim): inline `#` after value; whitespace around
  key/`=`/value (tabs/leading spaces); duplicate precedence; unknown-key engine
  behavior (ignored/error/registered); malformed lines/empty values/missing `=`;
  boolean/number coercion of unusual forms (`TRUE`, `1`, whitespace, empty);
  invalid enum/range fallback/clamping; comment indentation; key/value case
  sensitivity; BOM/CRLF handling; `origin` documented-only and
  `orientation_ios/android` permissiveness (`include?`); `steam_metadata.txt`/
  platform schema completeness (F01-GAP-22). Verify via DragonRuby docs/team or
  approved activity/probe per F01-GAP-09 rules; zilant does not claim engine parity
  until verified; changes are deliberate parser/profile/schema updates. Fixtures
  cover every case; tests assert diagnostics/ranges/partial results/no crashes;
  handoff to F32.

## 9. Discrepancies and open gaps

- **F01-GAP-15..20 (resolved 2026-12-30):** Config documentation discrepancies
  resolved by canonical schema decisions F01-CFG-09..16: `devtitle` canonical
  (`devname` typo), `shaders` included, `scale_quality` enum/default clarified,
  `orientation*` value sets/defaults defined, `origin` optional documented-only with
  verification flag, `orientation_both` derived/non-settable. Remaining doc
  discrepancies recorded above.
- **F01-GAP-21 (resolved policy 2026-12-30):** Native config parser edge-case
  policy recorded in F01-CFG-17..21 and design §2.1: forgiving lossless parse +
  conservative authoritative-schema validation, diagnostics/no-coercion/no-clamp,
  duplicate warning/last-wins assumption, editor support on malformed/partial
  files, explicit `ambiguous/verify` backlog handed to F32 with no engine-parity
  claim until verified.
- **F01-GAP-22 (resolved 2026-12-30):** Platform metadata schema/coverage policy
  recorded in F01-CFG-22..26 and design §2.1/§2.5: complete schemas for
  cvars/game_metadata/ios_metadata; partial/permissive Steam schema; internal
  markers/XML excluded from config intelligence; unknown files ignored; coverage
  manifest/tests; optional verification, partial schema stands.
