# 04 — Game Layout, Loading, Packaging, and Config Placement

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`

## 1. Supported layouts

### Full SDK layout (observed)

`$SDK/` contains the engine and tooling alongside a game directory:

```
$SDK/
  dragonruby                 # engine executable (Linux amd64)
  dragonruby-publish
  dragonruby-bind
  dragonruby-httpd
  VERSION.txt, README.txt, CHANGELOG-CURR.txt, CHANGELOG-PREV.txt, eula.txt
  docs/, samples/, include/
  .dragonruby/               # stubs, shadercross, spirv-cross, sprites/wizards
  mygame/                    # the game directory
    app/
      main.rb
      repl.rb
    data/
    fonts/
    metadata/
    sounds/
    sprites/
    ...
```

`$SDK/README.txt:1-7` says the engine executable starts the game and source is at
`./mygame/app/main.rb`.

### Game-only repository layout (documented)

- **F01-LAY-01 (`confirmed-source`)** — `$SDK/docs/guides/starting-a-new-project.md:15-21`
  states a public repository needs only to contain the contents of `./mygame`
  (“Option 1 (Recommended)”), and `:8-13` says file access functions assume the
  `dragonruby` binary lives alongside the game and the zip directory structure
  should not be altered. Therefore both of these must be recognized:
  1. A project tree where the game root is `<repo>/mygame` (full SDK checkout).
  2. A project tree where the repository root **is** the game root and contains
     `app/`, `metadata/`, `sprites/`, etc. directly.
- **F01-LAY-02 (`confirmed-source`)** — Sample apps use the game-only layout:
  `$SDK/samples/<category>/<app>/app/main.rb` plus `metadata/`, `sprites/`, etc.
  There are 228 sample apps with `app/main.rb`; they may be nested inside the SDK
  tree but are independent game roots for layout purposes.

### File-role matrix

| Path / role | Purpose / evidence |
|---|---|
| `app/main.rb` | Required entry point; loaded at boot (`runtime/require.rb:350-378`; `README.txt:3`) |
| `app/main.rbc` | Compiled bytecode alternative accepted at boot (`require.rb:364-378`) |
| `app/*.rb` | Additional game source; loaded only when required from `main.rb` (see `03-language-and-parser.md`) |
| `app/repl.rb`, `app/tests.rb`, `app/test.rb`, `app/stdin.rb` | Special files present in hotload core list (`runtime/hotload.rb:125-133`) |
| `metadata/game_metadata.txt` | Game configuration schema (`docs/oss/dragon/metadata.rb:9-11`; full schema in `05-config-schemas.md`) |
| `metadata/cvars.txt` | Runtime cvars config (`docs/api/cvars.md:1-3,24-27`) |
| `metadata/ios_metadata.txt` | Pro iOS packaging metadata (`mygame/metadata/ios_metadata.txt:1-13`) |
| `metadata/icon*.png` | Icons referenced by metadata (`game_metadata.txt:5-8`) |
| `metadata/game_metadata.example-lowres.txt` | Example config, not a normal runtime config (observed in default mygame) |
| `metadata/steam_metadata.txt` | Pro Steam publishing config; filtered out of published game (`docs/guides/deploying-to-steam.md:150-159`) |
| `metadata/dragonruby_remote_hotload` | Remote hotload marker read by runtime (`docs/oss/dragon/runtime.rb:33,99`) |
| `metadata/dragonruby_steam_build`, `metadata/dragonruby_production_build` | Runtime/build markers referenced in OSS (`runtime.rb:116`; `ios_wizard.rb:1119,1132`) |
| `sprites/` | Sprite/image assets (default mygame; 107 sample dirs with `sprites/`) |
| `sounds/` | Audio assets (default mygame; 8 sample dirs) |
| `fonts/` | Font assets (default mygame; 6 sample dirs; some samples also keep fonts at game root) |
| `data/` | Data files (9 sample dirs; `.txt`, `.off`, etc.) |
| `shaders/` | HLSL shader files (5 sample dirs; `.hlsl`; see `07-hlsl.md`) |
| `native/`, `app-native/` | Native C extension files in samples (`native/<platform>/ext.so|dylib|dll|wasm`, `ext-bindings.c`); **policy decided 2026-12-30 (F01-LAY-14..16):** classified `native-extension`; Standard ignores C-extension dirs during packaging, Indie/Pro include compiled artifacts; default Ruby/RBS/HLSL/config/asset scans skip these dirs; no C/native formatting/linting |
| `open-source-licenses.txt` | Default mygame third-party notice; not runtime config |
| `docs/`, `samples/`, `.dragonruby/`, `builds/`, `tmp/`, `logs/` (full SDK layout) | Engine/tooling/docs, not game source; `docs/guides/starting-a-new-project.md:27-40` lists SDK directories to exclude from public repos |

## 2. Game-root detection recommendation (for F06)

No zilant-specific marker exists in DragonRuby. Based on observed layouts:

- **F01-LAY-03 (`observed`, recommended markers):**
  - A directory containing `app/main.rb` or `app/main.rbc` is a game root
    (strongest primary marker; covers default mygame, game-only repos, and samples).
  - A directory containing `app/` plus `metadata/game_metadata.txt` is also a game
    root candidate when `app/main.rb` is missing/renamed (report missing entry point
    separately).
  - In a full SDK layout (`$SDK`), the game root is `$SDK/mygame`, not `$SDK` itself;
    detection must avoid treating `$SDK/samples/**` and `$SDK/docs/**` as project
    game roots when scanning from an SDK root. Built-in layout exclusions should
    include `docs/`, `samples/`, `.dragonruby/`, `builds/`, `tmp/`, `logs/` (and
    engine binaries) when a directory looks like an SDK root.
- **F01-LAY-04 (`observed`, config placement):**
  - In the full SDK/repo-with-`mygame` layout, place `zilant.toml` at the repository
    root beside `mygame/` (outside the packaged game directory documented by
    `game_metadata.txt:75-97`).
  - In the game-only repository layout (repo root == game root), there is **no
    documented general mechanism to ignore an arbitrary top-level file** during
    `dragonruby-publish`:
    - `ignore_directories` accepts directory names only, top-level unless
      `ignore_directories_recursively=true` (`game_metadata.txt:75-97`; `docs/api/cvars.md:38`).
    - Specific files are documented as filtered out (`metadata/steam_metadata.txt`,
      `docs/guides/deploying-to-steam.md:156-159`; `__save_data__`,
      `docs/api/runtime.md:930-934`; C extension dirs, `docs/api/runtime.md:324-328`).
    - No documentation found stating arbitrary unknown top-level files are excluded.
  - **Decision (2026-12-30, F01-GAP-12):**
    - **Support + conservative interim:** support `zilant.toml` at game root for
      game-only repos (locked config discovery), but `doctor` warns when a config
      lies inside a game root/packaged path; docs recommend placing `zilant.toml`
      at repo root beside `mygame/` (outside packaged game dir). Never auto-edit
      `game_metadata.txt` or assume unknown files are excluded.
    - **Packaging verification spike (completed 2026-12-30 with explicit
      maintainer approval):** maintainer-only, licensed environment, isolated temp
      copy outside repo; marker `zilant.toml` files were placed at the temp SDK
      root, `mygame/`, `mygame/config/`, and `mygame/metadata/`, then
      `dragonruby-publish --only-package` was run from the temp SDK root (no
      upload/publish/deployment and no game execution). The first attempt exited 1
      before packaging because the temp copy's `mygame/metadata/game_metadata.txt`
      lacked required fields; synthetic required fields (`devid`, `devtitle`,
      `gameid`, `gametitle`, `version`, `icon`) were added to the temp copy only.
      The second attempt exited 0 and generated per-platform `builds/` packages.
      Package listings showed the game-root, `config/`, and `metadata/` markers
      copied into every inspected platform package (for example
      `linux-amd64/zilant.toml`, `linux-amd64/config/zilant.toml`,
      `linux-amd64/metadata/zilant.toml`; android/googleplay under
      `assets/...`, html5 under `gamedata/...`, mac under `.app/Contents/Resources/`).
      The marker at the SDK root outside `mygame/` was not present in package
      trees. Outcome: unknown top-level files such as `zilant.toml` **inside the
      game root are packaged**; a config outside the packaged game directory (for
      example repo root beside `mygame/`) is not. Temp artifacts and the temp copy
      were removed; no SDK files or packages were committed.
    - **By result:** since `zilant.toml` inside the packaged game directory IS
      packaged, keep game-root config supported with the conservative `doctor`
      warning + docs guidance to place it outside the game directory; no
      `ignore_directories` workaround is assumed/required in v1. Tests cover
      doctor/config warning behavior; no SDK files/packages committed.

## 3. Packaging and ignore facts

- **F01-LAY-05 (`confirmed-source`)** — `game_metadata.txt:75-97` documents
  `ignore_directories` (comma-delimited directory list) and
  `ignore_directories_recursively` (boolean); `docs/api/cvars.md:38` repeats that
  these directories are excluded when packaging. Only top-level dirs are tested
  unless recursive is true; recursive matching applies at any hierarchy.
- **F01-LAY-06 (`confirmed-source`)** — `docs/api/runtime.md:930-934` says the
  `__save_data__` directory is not packaged and is automatically ignored.
- **F01-LAY-07 (`confirmed-source`)** — `docs/guides/deploying-to-steam.md:156-159`
  says `metadata/steam_metadata.txt` is filtered out and not distributed; this
  confirms at least some metadata files are packaging-time-only.
- **F01-LAY-08 (`confirmed-source`)** — `docs/guides/deploying-to-itch.md:48-60`
  documents `dragonruby-publish --package mygame` producing `./build`; `:27-46`
  describes metadata values consumed for publishing. Docs recommend keeping
  engine/tooling out of public game repos (`starting-a-new-project.md:23-44`) and
  give `.gitignore` guidance for private repos (`:46-60`).
- **F01-LAY-09 (`confirmed-source`, spike-verified 2026-12-30)** —
  `dragonruby-publish --only-package` is a documented package-only command
  (`docs/guides/deploying-to-steam.md:18`). It was not run during F01; an
  explicitly approved maintainer-only packaging spike ran it on an isolated temp
  copy of the local Pro 7.25 SDK on 2026-12-30 (see §2 packaging spike record and
  `source-manifest.yaml` `packaging_spike`). It exited 0 after synthetic metadata
  fields were added to the temp copy and copied files from `mygame/` into
  per-platform package trees, including root/config/metadata `zilant.toml`
  markers inside `mygame/`. C-extension packaging inclusion was not exercised by
  this spike; F01-LAY-14..16 policy remains as documented.

## 4. File discovery and path conventions (inputs for F06)

- Canonical source entry is `app/main.rb`; additional code is loaded via
  `require`/`require_relative` (see `03-language-and-parser.md`), so F06 should
  distinguish **loaded source files** from all `.rb` files on disk.
- The official game root is the directory that the engine treats as `mygame`:
  all game paths, `metadata/...`, asset paths, and `require` paths are relative to
  it (`docs/api/outputs.md:305`; `docs/api/runtime.md:577,855-878`;
  `docs/guides/deploying-to-itch.md:53`).
- `DR.read_file`/write file functions use a sandboxed filesystem and, when reading,
  check `data/` first and then the game directory (`docs/api/runtime.md:855-878`);
  in production the sandbox points to OS-specific save locations (`:1615-1617`).
- Path-naming guidance for assets: lowercase, no whitespace; `_`, `-`, `@`, `.`
  allowed (`docs/api/outputs.md:305-323`). Case behavior differs by OS; do not rely
  on case-insensitive matching.

## 5. Recorded special-file role/load classification decision (2026-12-30, F01-GAP-13)

- **F01-LAY-11 (`decided`):** File-role classification:
  - `boot-entry`: `app/main.rb` or `app/main.rbc` (guaranteed entry and primary
    game-root marker; `load_main_rb` only loads this).
  - `conditional-special`: `app/repl.rb`, `repl.rb`, `app/tests.rb`,
    `app/test.rb`, `app/stdin.rb`; indexed as project Ruby files, not guaranteed
    boot entries, not used for game-root detection; no auto-load order/execution
    assumptions.
  - `auto-discovered-test`: `tests/**/*tests.rb` (auto_test discovers/hotloads
    after load ready); indexed/analyzed as test files, not part of normal game boot.
  - `explicit-test`: runtime-argument test path (`process_argsv` require); indexed/
    analyzed as explicit test entry.
  - `ordinary`: other `.rb` files; loaded only via confirmed `require`/
    `require_relative` or explicit entry metadata.
- **F01-LAY-12 (`decided`):** Semantic/index behavior: all `.rb` under the game root
  are in the symbol/type index; load graph/reachability uses only confirmed boot
  entry + static require edges + explicit test entries. Do not report unused files/
  dead code/undefined-name diagnostics based on conditional-file assumptions.
  Normal syntax/parser/API rules apply when files are analyzed/opened; load-order-
  dependent rules run only on confirmed edges. Tests/repl files are not warned as
  missing from boot graph or unused.
- **F01-LAY-13 (`decided`, verification):** Continue static inspection of
  `runtime/auto_test.rb`, `runtime/process_argsv.rb`, hotload/require code, docs to
  resolve open details (root `repl.rb` vs `app/repl.rb`, `app/stdin.rb` trigger,
  `app/tests.rb`/`app/test.rb` conditional behavior). Optional engine probe only
  under F01-GAP-09 approval rules, not required. Record findings in
  `03-language-and-parser.md`/`04-layout-and-loading.md`; feed `entryKind`/
  load-confidence into F06/F08. Fixtures verify special files are indexed but not
  flagged unloaded/unused; root detection uses `app/main.rb`/`.rbc`; load-graph
  rules follow confirmed edges only.

## 6. Recorded C-extension directory/tier policy (2026-12-30, F01-GAP-14)

- **F01-LAY-14 (`decided`):** Interpret `docs/api/runtime.md:314-335` as
  Standard-only packaging ignore: Standard has no C-extension build dependencies,
  ignores C-extension directories during packaging, and throws if `dlopen` is
  called in production; dev-mode loading is allowed for all tiers. Indie/Pro
  packaging includes compiled C-extension artifacts and production `dlopen` works.
- **F01-LAY-15 (`decided`):** Layout-profile file classification: `native-extension`
  for C-extension directories (`native/`, `app-native/`, platform/version variants
  from profile facts) and native files (`.c`, `.h`, `.so`, `.dylib`, `.dll`,
  `.wasm`, `ext-bindings.c`, etc.). Default Ruby/RBS/HLSL/config/asset scans skip
  these dirs; no formatting/linting of C/native code; Ruby wrappers in `app/`
  remain analyzed. Packaging-aware previews use profile includes/excludes
  (Standard excludes native dirs; Indie/Pro includes artifacts) without zilant
  performing packaging. Ruby game asset/resource references to platform extension
  names are not treated as missing assets.
- **F01-LAY-16 (`decided`, tier/verification):** `dlopen`/`get_dlopen_path` and C
  extensions: Indie/Pro allowed generally/in production; Standard dev-mode loading
  allowed with production exception + packaging ignore; tier badges show Standard
  dev-only nuance; Standard tier rule/diagnostic may inform production/packaging use
  but must not error on dev-mode loading; unknown tier silent. Verification:
  inspect `docs/samples/c-extensions.md` and sample `native/`/`app-native/` layout
  variants; optionally include a C-extension directory in the approved F01-GAP-12
  packaging spike on the Pro SDK (no upload/publish/game execution; record result;
  clean temp artifacts; never commit SDK/packages); Standard/Indie SDK check if
  available; if verification unavailable/conflicting, policy A remains final based
  on documentation/sample evidence and is updated deliberately if evidence changes.
  Tests verify native dirs skipped by scans, Standard warning/dev-mode nuance,
  Indie/Pro allow, unknown-tier silence.

## 7. Open gaps

- **F01-GAP-14 (resolved 2026-12-30):** C-extension directory/tier policy recorded
  in F01-LAY-14..16, `01-release-and-tiers.md`, and design §2.5: Standard ignores
  dirs in packaging/production `dlopen` throws/dev-mode allowed; Indie/Pro include
  artifacts/production allowed; `native-extension` file classification; optional
  packaging spike verification (Pro/Standard if available), otherwise documented
  policy final.
- **F01-GAP-12 (resolved and spike-verified 2026-12-30):** Config
  placement/packaging policy recorded above (F01-LAY-04 decision): conservative
  doctor warning + outside-game docs guidance. The approved maintainer-only
  `dragonruby-publish --only-package` spike completed 2026-12-30 on an isolated
  temp copy and confirmed `zilant.toml` inside `mygame/` (root, `config/`,
  `metadata/`) is packaged across platform packages, while a marker outside
  `mygame/` is not; the conservative warning/guidance policy is retained and
  verified. F06/F07 continue to expose warning metadata without running packaging;
  no general ignore-file mechanism documented.
- **F01-GAP-13 (resolved 2026-12-30):** Special-file role/load classification
  recorded in F01-LAY-11..13 and design §3.6: boot-entry vs conditional-special/
  auto-discovered-test/explicit-test/ordinary; index all project Ruby but load graph
  from confirmed edges only; no unloaded/unused diagnostics from assumptions;
  verification details/open timing questions tracked for F06/F08.
- **F01-GAP-14:** Whether C extension dirs (`native/`, `app-native/`) are skipped
  for all tiers or only Standard is ambiguous in `docs/api/runtime.md:324-328`.
