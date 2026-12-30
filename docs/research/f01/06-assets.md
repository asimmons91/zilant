# 06 — Asset Categories and Path Resolution

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`

## 1. Asset categories and observed directory conventions

Counts are from `find $SDK/samples` and `$SDK/mygame` on 2026-12-30.

| Category | Default directory | Observed extensions / counts | Evidence |
|---|---|---|---|
| Sprites/images | `sprites/` (107 sample dirs; default mygame has `sprites/`) | `.png` dominates (929 sample files; includes default/sample art), `.gif` (1 observed); docs also mention `.svg` being ignored for texture-atlas selection in changelog (`CHANGELOG-CURR.txt:5`) | `docs/api/outputs.md:291-323`; default mygame `sprites/` |
| Audio | `sounds/` (8 sample dirs) | `.ogg` 18, `.wav` 14, `.mp3` 1 | `docs/api/audio.md:1-135`; sample `sounds/` |
| Fonts | `fonts/` (6 sample dirs) and game root in some samples | `.ttf` 6 in samples; SDK root has `font.ttf`, `tiny.ttf`; some sample configs reference `tiny.ttf` / `manaspc.ttf` without `fonts/` prefix | `docs/api/outputs.md:718,745`; `docs/api/runtime.md:577-578`; sample `samples/01_rendering_basics/01_labels/manaspc.ttf` |
| Data files | `data/` (9 sample dirs) | `.txt`, `.off`, `.md` observed | `samples/.../data/`; `docs/api/runtime.md:855-878,1024-1050` |
| Shaders | `shaders/` (5 sample dirs) | `.hlsl` 6 (`.frag.hlsl`, `.fragment.hlsl`) | `samples/14_shaders/**/shaders/`; see `07-hlsl.md` |
| Metadata/packaging assets | `metadata/` (226 sample dirs) | `game_metadata.txt`, `cvars.txt`, `ios_metadata.txt`, `icon*.png` | `04-layout-and-loading.md`, `05-config-schemas.md` |
| Other files | arbitrary game-root-relative paths | `DR.read_file`/`parse_json_file` etc. accept paths under the sandbox | `docs/api/runtime.md:855-878,1022-1050` |

- **F01-AST-01 (`observed`)** — Asset directories are conventional, not enforced by
  a manifest: `docs/api/outputs.md:305` says sprite `path` is “relative to the game
  folder”; `docs/api/audio.md:68` comments `input: 'sound/boom.wav'` as “file path
  relative to mygame directory” (note the singular `sound/` typo in the example).
  The game root is the `mygame` directory (or the game-only repository root).

## 2. Path naming and resolution rules

- **F01-AST-02 (`confirmed-source`)** — Sprite and asset paths are relative to the
  game folder (`docs/api/outputs.md:305`); output paths and file APIs also assume
  the game directory as root (`docs/api/runtime.md:577,855-878,962-976`; sample
  shaders use `require "shaders/..."`).
- **F01-AST-03 (`confirmed-source`)** — DragonRuby recommends **lowercase names and
  no whitespace** for files/directories; allowed special characters include `_`,
  `-`, `@`, `.`, and examples show `sprites/player/jump-action.png` and
  `map-data/world1.json` (`docs/api/outputs.md:307-323`). F06/F33 should warn or
  diagnose paths with uppercase/whitespace (platform case sensitivity differs).
- **F01-AST-04 (`confirmed-source`)** — `DR.read_file`/`write_file`/`append_file`
  use a sandboxed filesystem. When reading, the engine checks the game's `data/`
  directory first and then the game directory; in development writes go to the game
  directory; in production the sandbox points to OS-specific save locations
  (`docs/api/runtime.md:855-878,1615-1617`). This “data overlays game directory”
  rule applies to file APIs; whether sprite/audio/font loaders also consult `data/`
  is not explicitly documented (open).
- **F01-AST-05 (`confirmed-source`)** — HD texture-atlas naming can rewrite
  sprite paths using `@125`, `@150`, `@200`, `@250`, `@300`, `@400` suffixes in Pro
  HD mode (`docs/api/grid.md:416-430`); `sprites_directory` selects the directory
  searched (`game_metadata.txt:120-128`; `runtime/developer_support.rb:39-43`).
- **F01-AST-06 (`confirmed-source`)** — Sprite `path` may also be a symbol for a
  render target or built-in primitive: render targets are created/accessed as
  `args.outputs[:name]` (`docs/api/outputs.md:771-903`); `path: :solid` is used for
  solid/primitive render styles (`docs/api/outputs.md:47,137,172`). The names
  `pixel` and `solid` cannot be used as custom render targets (`docs/oss/dragon/args.rb:138-147`).
  Symbols must not be treated as missing asset files.
- **F01-AST-07 (`observed`)** — Paths containing interpolation/dynamic parts are
  common in samples (e.g. `docs/api/numeric.md:65,90,114` uses
  `"sprites/dragon-#{sprite_index}.png"`). F33 static asset analysis must handle
  dynamic/unresolvable paths as unknown, not missing.

## 3. Asset-referencing API contexts observed

Candidate contexts for F33 extraction/completion. Only literal/static paths can be
validated; dynamic expressions remain unresolved.

1. **Sprites / primitives**
   - `args.outputs.sprites << { x:, y:, w:, h:, path: "sprites/..." }` (required
     keys and properties in `docs/api/outputs.md:291-323`; examples `:10`).
   - Array primitive with path as 5th tuple element:
     `args.outputs.sprites << [x, y, w, h, "sprites/..."]`
     (`docs/api/outputs.md:504,583`; `docs/api/runtime.md:1420`).
   - Class primitive with `path` attribute (e.g. `attr_sprite` macro:
     `docs/api/outputs.md:587-615`; sample class at `:583,605`).
   - `args.outputs.primitives` / `static_sprites` / `debug` accept the same sprite
     primitive hashes/arrays/classes (`docs/api/outputs.md:29-63,141-265`).
   - `attr_sprite` and similar macros are defined in source `docs/oss/dragon/attr_sprite.rb`
     (plus `attr_line.rb`, `attr_label.rb`, `attr_dr.rb`).
2. **Labels / fonts**
   - Hash `font: "fonts/manaspc.ttf"` (`docs/api/outputs.md:735-752`).
   - Array label tuple index 10 (after alpha) is font path
     (`docs/api/outputs.md:706-721`).
   - Font path is relative to game directory per `docs/api/runtime.md:577-578`;
     `DR.calcstringbox` accepts `font: "fonts/example.ttf"` (`runtime.md:609-612`).
3. **Renderer labels/font APIs**
   - `DR.calcstringbox`, `DR.set_cursor` use asset path strings
     (`docs/api/runtime.md:609,665,832`).
4. **Audio**
   - `args.audio[:id] = { input: "sounds/coin.wav" }` (`docs/api/audio.md:29-33,47,67-77`).
   - `args.outputs.sounds << "sounds/coin.wav"` (`docs/api/audio.md:33`);
     `Sound.parse` accepts string path (`docs/oss/dragon/outputs.rb:9-36`);
     `outputs.sounds` maps string entries to `Sound.parse` (`outputs.rb:553`).
   - Audio synthesis uses `input: [channels, sample_rate, sound_source]` (array,
     not a file path) (`docs/api/audio.md:261-281`).
5. **Data / file APIs**
   - `DR.read_file` / `write_file` / `append_file` / `stat_file` / `list_files` /
     `parse_json_file` / `parse_xml_file` take game-root-relative paths
     (`docs/api/runtime.md:855-1045`).
   - `require` / `require_relative` take Ruby/shader paths relative to game root or
     current file (see `03-language-and-parser.md`, `07-hlsl.md`).
6. **Shaders**
   - `require "shaders/effect.frag.hlsl"` and `outputs.shader = { path:
     "shaders/effect.frag.hlsl", textures: [:render_target], uniforms: [...] }`
     (`samples/14_shaders/...`; see `07-hlsl.md`).
7. **Screenshots/outputs**
   - `args.outputs.screenshots << { ..., path: "screenshot.png" }` is an **output**
     path, not an input asset to resolve for existence (`docs/api/outputs.md:904-917`).
   - `DR.write_file`, screenshots, save files produce/write paths; F33 must
     distinguish input asset references from output paths.

## 4. Render target / symbol exceptions

- **F01-AST-08 (`confirmed-source`)** — `args.outputs[:name]` creates/accesses a
  render target; render targets can be used as sprite `path: :name` and shader
  `textures: [:name]` (`docs/api/outputs.md:771-903`; shader samples
  `samples/14_shaders/02_flow_like_water/app/main.rb:46-51`,
  `samples/14_shaders/05_ripple_effects/app/main.rb:96-120`).
- **F01-AST-09 (`confirmed-source`)** — Reserved/built-in style symbols include
  `:solid`, `:border`, `:sprite`, `:label`, `:line` marker names
  (`docs/oss/dragon/outputs.rb:280-290`; `docs/api/outputs.md:137,172,245,883`);
  `pixel` and `solid` are reserved render target names (`args.rb:138-147`).
- **F01-AST-10 (`observed`)** — There is no built-in asset catalog beyond engine
  primitives/symbols; the default `mygame/sprites` files are sample game assets, not
  engine-guaranteed built-ins. A game-only repo may not contain them.

## 5. Recorded asset extension/format registry decision (2026-12-30, F01-GAP-23)

- **F01-AST-11 (`decided`, registry model):** Metadata stores a per-engine-profile
  asset extension registry with kind, extension(s), status
  `confirmed`/`observed`/`documented-unverified`/`unknown`, provenance, and
  profile/version. Registry updates are metadata changes (F05/F33), not code
  hardcoding.
- **F01-AST-12 (`decided`, initial registry):**
  - Sprite/image: `.png` confirmed; `.gif` observed (sample corpus; no
    unsupported-format diagnostic); `.svg` documented-unverified (atlas-ignore
    changelog note only; not default category completion); other common image
    extensions unknown/unverified (not rejected).
  - Audio: `.ogg`, `.wav` confirmed (optional WAV >44.1kHz hint); `.mp3` observed
    (sample; no unsupported diagnostic); other audio formats unknown/unverified.
  - Font: `.ttf` confirmed; `.otf` unverified.
  - Shader: `.hlsl` confirmed (`.frag.hlsl`/`.fragment.hlsl` observed suffix
    patterns; runtime requires `.hlsl`); `.glsl` legacy documentation unverified.
  - Data/files: open set; any file reachable via file APIs; `.txt`, `.json`,
    `.xml`, `.csv`, `.off`, `.md` are examples/suggestions only, never an
    exhaustive/allowed-format check.
- **F01-AST-13 (`decided`, indexing/classification):** Index all files under game
  root respecting layout exclusions; recognize extensions case-insensitively for
  kind classification while filesystem resolution stays exact/case-sensitive per
  OS; uppercase/whitespace naming gets naming-policy warnings not auto-renames.
  Unknown/unverified-extension files are indexed with status/unknown kind, not
  dropped.
- **F01-AST-14 (`decided`, consumer behavior):**
  - Category-specific asset completion offers confirmed+observed statuses for the
    expected kind (sprites png/gif; audio ogg/wav/mp3; fonts ttf; shaders hlsl);
    documented-unverified/unknown excluded from default guaranteed suggestions
    (optional “unverified/all files” grouping only if UI supports). Data/file-path
    completion is open-set (all game files).
  - Missing-asset diagnostics only when a static path resolves under game root and
    the file does not exist (independent of extension); dynamic/interpolated paths
    and render-target symbols skipped.
  - No unsupported-format diagnostics for existing unknown/unverified extensions in
    v1; hover shows kind/status (e.g., observed/unverified) instead of asserting
    unsupported. Wrong-kind usage is advisory; explicitly referenced existing
    unknown/unverified file in a typed context yields no error, just unverified
    status. WAV sample-rate guidance is an optional hint only.
- **F01-AST-15 (`decided`, tests/verification):** Fixtures/tests cover each status
  and category, unknown extension existing vs missing, naming/case rules, shader
  suffix rules, open data files, dynamic/symbol skipping. Coverage report lists
  unverified/unknown formats and corpus files. Optional docs/team or approved probe
  verification (no game execution required); if unavailable, registry statuses
  stand and no unsupported-format diagnostics.

## 6. Recorded data-overlay resolution policy (2026-12-30, F01-GAP-24)

- **F01-AST-16 (`decided`, resolver model/file APIs):** Resolution carries `{kind,
  requestedPath, gameRootExists, dataOverlayExists, primarySource, overlayStatus}`.
  File APIs (`DR.read_file`, `parse_json_file`, etc.) are confirmed `data/`-first
  reads then game-root reads per `docs/api/runtime.md:855-878`; production/dev
  writes go to game root (dev) or save sandbox (prod), never `data/` as output
  target. File-API completion includes both locations with `data/` priority and
  provenance; hover/go-to-def can show both/shadowing.
- **F01-AST-17 (`decided`, render/audio/font/shader loaders):** Game-root path is
  primary. Matching relative path existing only under `data/` →
  `overlayStatus: unverified-overlay`; never emit a missing-asset diagnostic; if
  both exist, game-root primary with `data/` shadow/candidate note and no error; if
  neither exists, missing-asset diagnostic only for static paths in a known
  reference context (dynamic/interpolated paths and render-target symbols skipped).
  No unsupported-format diagnostics per F01-GAP-23.
- **F01-AST-18 (`decided`, completion/go-to-def/hover):** Default guaranteed
  category completion for render/audio/font/shader includes game-root
  confirmed/observed assets; data-only candidates excluded from default guaranteed
  completion (optional “unverified/all files” group with `data/` provenance only if
  UI supports). Go-to-definition/hover resolve either existing file with status;
  data-only loader references can jump to the data file as unverified. Shader
  `require`/asset paths use same conservative loader rule; Ruby source `require`
  resolution/index stays game-root based (`data/` not indexed as Ruby source unless
  explicitly configured).
- **F01-AST-19 (`decided`, optional verification):** Docs/team or approved
  engine-probe verification per F01-GAP-09 rules may promote loaders to confirmed
  overlay (if data-first works) or remove `unverified-overlay` (if game-root-only);
  if unavailable policy stands with explicit `overlay-unverified` status; no engine
  execution in CI/users.
- **F01-AST-20 (`decided`, tests/coverage):** Fixtures cover file APIs (only game,
  only data, both → data wins), loaders (only game, only data → no missing diag/
  unverified, both, neither → missing diag where static context), outputs/writes
  not treated as data inputs; completion/hover/go-to-def status assertions;
  coverage report counts data-only unverified candidates.

## 7. Recorded canonical path policy (2026-12-30, F01-GAP-25)

- **F01-AST-21 (`decided`, canonical form/preservation):** Preserve raw source
  text, raw disk names, and original literal path for diagnostics/source edits.
  Canonical key is game-root-relative POSIX path using `/`: strip leading `./`,
  collapse repeated `/`, remove interior `.` segments, resolve `..` lexically,
  remove trailing `/` for directory references. Leading `./` is accepted silently
  (docs explicitly show `./map-data/world1.json` and `./sprites/player/...` as
  GOOD); no automatic source rewrite. Resolution base is explicit: game root for
  assets/file APIs/shaders; current file directory for `require_relative` (then
  canonicalized against game root when inside). F06 owns the shared root-relative
  canonical file ID; F33 consumes it.
- **F01-AST-22 (`decided`, separators/backslashes):** After Ruby string-literal
  decoding, treat `\` as a separator candidate for lookup and emit a
  non-portable-separator warning recommending `/`. Slash-normalized portable
  target is primary; if absent but a literal-backslash filename exists on disk,
  classify `literal-backslash-unverified` (no missing diagnostic); if both exist,
  report ambiguity without auto-selecting a broken target. Hover/go-to-def show
  candidate/status.
- **F01-AST-23 (`decided`, case/naming/Unicode):** Match indexed directory entries
  exact-case independent of host filesystem case sensitivity. Exact hit resolves
  normally. No exact hit but case-insensitive candidate(s) → `case-mismatch`
  warning naming candidates (not “missing”); multiple case variants → ambiguity,
  exact variant wins if present, otherwise no auto-pick. Neither exact nor
  case-insensitive match → normal missing-asset rule in static known contexts.
  Uppercase/whitespace in referenced paths or on-disk asset names → naming-policy
  warning per F01-AST-03/AST-13 (deduplicated where appropriate), no auto-rename.
  Unicode matching is exact code-point; optional NFC/NFD mismatch warning is
  unverified, not resolved.
- **F01-AST-24 (`decided`, unsafe/out-of-root paths):** Absolute paths (`/foo`,
  `C:\foo`, UNC), `~` expansion, and `..` escaping the game root classify
  `absolute`/`out-of-root`; never resolve against game root and never emit a
  missing-asset diagnostic based on that assumption. In known game-root-relative
  API contexts emit a conservative path-validity warning (not a missing-asset
  error). `..` staying within game root normalizes normally. NUL/control
  characters yield a path-syntax diagnostic without filesystem access.
- **F01-AST-25 (`decided`, resolver result/consumers):** Resolver result carries
  `rawPath`, `canonicalKey`, `candidatePaths`, `resolutionStatus`
  (`resolved-exact`, `resolved-normalized`, `case-mismatch`,
  `literal-backslash-unverified`, `overlay-unverified`, `out-of-root`, `missing`,
  `dynamic`, `symbol`), matched path, and warnings. File-API `data/` precedence
  and loader `overlay-unverified` apply to canonical keys. Completion inserts
  canonical `/` relative paths (preserving an already-typed `./` prefix if
  present), never backslashes or altered case. Go-to-def/hover resolve exact
  matches; mismatch/unverified candidates are jumpable with visible status, not
  presented as portable confirmed assets.
- **F01-AST-26 (`decided`, tests/optional verification):** Fixtures cover leading
  `./`, repeated `/`, interior `.`/`..`, `..` escape, absolute/drive/UNC paths,
  NUL/control paths, escaped backslash strings and literal-backslash filenames,
  Windows-style separators, exact case vs case mismatch vs multiple variants,
  uppercase/whitespace warnings, optional Unicode-normalization mismatch, and
  dynamic/symbol skipping. Resolution uses indexed directory entries so outcomes
  are identical regardless of host FS case sensitivity. Optional approval-only
  docs/team or engine probe may verify engine backslash/absolute/traversal/case
  behavior; otherwise conservative statuses stand; no engine execution in CI/users.

## 8. Recorded asset-role annotation policy (2026-12-30, F01-GAP-26)

- **F01-AST-27 (`decided`, annotation model):** Extend API contracts with optional
  asset-role annotations using canonical entity/contract/field IDs
  (`F01-API-25..30`). Annotation records `assetKind` (`sprite`, `audio`, `font`,
  `shader`, `data-file`, `any-file`, `directory`; profile-extensible; `any-file`
  open-set per F01-AST-12), `direction` (`input`, `output`, `input-directory`,
  `output-directory`; output paths never get missing-input diagnostics), `resolver`
  (`loader`, `file-read` data-first, `file-write`, `shader-loader`,
  `shader-source`, `ruby-source`), `valuePolicy` (static literal expected;
  `symbolsAllowed` for render-target/primitive symbols; dynamic/interpolated
  skipped; collection-element/hash/tuple-slot targeting), profile/version,
  owning entity/schema/field, status/confidence (`confirmed`, `curated`, `partial`,
  `unverified`), source citation, reviewer, and original notes. Annotations live in
  profiles/overlays as metadata, never analyzer code or RBS types.
- **F01-AST-28 (`decided`, attachment points):** Method callable contracts
  (positional/keyword/rest params, overloads; e.g. `DR.read_file(path:)`,
  `DR.calcstringbox(font:)`), named hash schemas (sprite `path`, label `font`,
  audio `input`, shader `path`), tuple/array primitive schemas (sprite path slot,
  label font slot), collection/element contracts (`args.outputs.sounds` elements,
  `outputs.sprites`/`static_*` elements, `args.audio[...]` value schema), and macro/
  class attributes (`attr_sprite`, `attr_line`, `attr_label`, `attr_dr`).
  `require` (shader vs Ruby by context/extension) and `require_relative` use source
  resolvers modeled in metadata rather than asset-loader annotations;
  `outputs.shader` paths use shader-loader annotations. Tiles/map helpers and other
  APIs receive annotations only when callable/hash/tuple/service contracts are
  modeled; unknown arity/shape is never invented.
- **F01-AST-29 (`decided`, curation/discovery/authority):** Documented public API is
  authority; OSS Ruby declarations provide structural/factual candidates; samples
  reveal candidate usage/coverage gaps only, never authority. Candidate discovery
  scans docs sections, contracts, OSS methods, and sample call shapes for path-like
  params/keys/slots, but candidates are advisory review leads. Reviewed annotation
  overlays attach roles to existing contract fields and add missing contract
  coverage without changing Ruby callable structure. Stale/conflicting doc sections
  (e.g. old shader APIs) never generate annotations. Annotations are profile/version
  aware so deprecated/renamed fields follow version policy.
- **F01-AST-30 (`decided`, diagnostics/completion gating):** Completion, hover, and
  go-to-definition run on `confirmed`/`curated` annotations; `partial`/`unverified`
  may show informational/status hints but never trigger missing-asset diagnostics.
  Missing diagnostics require an authoritative annotation, a static path in a known
  slot, and resolver outcome `missing` per F01-AST-17/23; dynamic/interpolated
  strings, symbols, splats, unknown shapes, and out-of-root/absolute paths follow
  existing rules. No heuristic fallback by parameter/key name or string content;
  unannotated contexts get no missing-asset diagnostics and no filtered completion
  assumptions. Completion filters by `assetKind`/direction: loader inputs offer
  confirmed+observed kinds (data/file inputs open-set), output fields offer no
  input-asset completion in v1, shader/Ruby source contexts use their resolvers;
  file APIs inherit `data/`-first completion and write semantics; render-target
  symbols remain valid where `symbolsAllowed`.
- **F01-AST-31 (`decided`, coverage/CI gates):** Reports cover annotated and
  unannotated path-like candidate parameters/fields/slots, annotations by kind/
  direction/resolver/status/entity, annotations missing owning contract/field IDs,
  stale/conflicting docs, samples exercising annotated vs unannotated contexts
  (leads only), and unresolved native/FFI annotation gaps. CI validates annotation
  schema, legal kinds/directions/resolvers, unique non-conflicting roles per
  contract field, provenance/reviewer presence, and golden snapshots. Coverage is
  incremental; low coverage never changes behavior for unannotated contexts.
- **F01-AST-32 (`decided`, ownership/tests/verification):** F05 owns metadata
  contracts/annotations and CI coverage; F33 owns resolver/consumer behavior;
  LSP/linter/formatter join via canonical IDs. Requirements/tests cover all
  attachment shapes (method positional/keyword, hash field, tuple slot, collection
  element, attr class, audio input, shader path/source, file read/write, directory),
  output paths, render-target symbols, dynamic values, unknown/unannotated contexts,
  annotation status gating, stale-doc rejection, version/profile selection, and
  coverage reports. Synthetic MIT fixtures; optional approval-only docs/team or
  engine-probe verification for ambiguous contexts; no engine execution in CI/users.

## 9. Open gaps

- **F01-GAP-23 (resolved 2026-12-30):** Asset extension/format registry policy
  recorded in F01-AST-11..15 and design §4.3: evidence-tiered metadata registry,
  confirmed/observed defaults, unverified/unknown not rejected, missing-asset
  existence checks extension-independent, no unsupported-format diagnostics,
  tests/coverage/optional verification.
- **F01-GAP-24 (resolved 2026-12-30):** Data-overlay resolution policy recorded in
  F01-AST-16..20 and design §4.3: file APIs confirmed data-first; render/audio/
  font/shader loaders game-root primary with data-only `unverified-overlay` (no
  false missing diagnostics), completion/go-to-def/hover statuses, optional
  verification, fixtures/coverage.
- **F01-GAP-25 (resolved 2026-12-30):** Canonical path policy recorded in
  F01-AST-21..26 and design §4.3/§7.2: portable `/` canonical keys preserving raw
  spelling, silent leading `./`, backslash candidate handling with portability
  warning, host-independent exact-case resolution with case-mismatch warnings,
  out-of-root/absolute classification without missing diagnostics, completion/
  hover/go-to-def statuses, fixtures/optional verification.
- **F01-GAP-26 (resolved 2026-12-30):** Asset-role annotation policy recorded in
  F01-AST-27..32 and design §2.1/§4.3: metadata-owned annotations attached to
  contract params/hash fields/tuple slots/collection elements/attr properties;
  kind/direction/resolver/value policy/provenance/status; curated candidate
  discovery with docs authority and samples as leads only; authoritative-only
  diagnostics/completion with no name heuristics; coverage/CI gates; ownership/tests/
  optional verification.
