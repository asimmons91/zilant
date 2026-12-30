# F06 — Project and Workspace Discovery

- **Status:** Approved (user sign-off 2026-12-30; all ten review questions resolved)
- **Milestone:** 0 — Enablers and foundations
- **Type:** Engineering foundation (workspace/game-root discovery, file
  roles/languages, canonical path/file identity, ignore/glob matching, snapshots/
  change notifications, filesystem safety)
- **Design references:** `docs/DESIGN.md` §§1.5, 1.8–1.9, 2.4, 3.6, 4.8, 5.6,
  6.5, 7.2, 7.5, 7.7
- **Inputs:** Approved F01 domain research, F02 build/CI foundation, F03 CLI/UX,
  F04 config subsystem, F05 metadata pack/core metadata, and F06 review decisions
  Q1–Q10
- **Consumers:** F03 (CLI targets/globs/errors), F04 (config discovery/scope/
  reload), F05 (layout/asset metadata), F07 (engine resolution context), F13–F15
  (RBS/type discovery), F20+ (LSP workspace/indexing), F27–F36 (linters/formatter/
  config/assets/HLSL providers)

## 1. Purpose

Define and implement Zilant’s project/workspace discovery layer: workspace and
game-root detection, layout profiles/built-in exclusions, file-role/language/
document-kind classification, context-aware directory/glob/file discovery,
shared glob/gitignore matching, canonical scope/file IDs, symlink/case/path
safety, immutable workspace snapshots, and change-notification/watch interfaces.

F06 is pure read-only filesystem discovery/identity. It does not parse or analyze
file contents, execute code/DragonRuby/SDK/Git, manage config parsing/reload (F04),
resolve engine/SDK profiles (F07), build semantic symbol/type indexes (later
features), or write/modify files.

## 2. Locked inputs and constraints

- **Read-only/static/offline:** no file writes/renames/deletes, project/engine/SDK
  execution, external `git` process, network, telemetry, or runtime SDK scanning;
  minimal bounded content sniffing only for ambiguous document-kind fallback.
- **No external Git dependency:** `.gitignore` semantics implemented/wrapped in
  pure Go; only workspace/project-scope `.gitignore` files apply (no global/
  system Git excludes, no `.git/info/exclude` unless project-scope `.gitignore`
  itself); no dependency added for glob/gitignore matching in baseline.
- **Metadata-driven layout:** F05 metadata profile supplies layout/file-role/
  built-in exclusion/asset registry facts; F06 implements algorithms and safe
  deterministic fallbacks, avoiding duplicated hardcoded metadata facts.
- **Canonical identity:** F06 owns shared ScopeID/FileID model per F01/F03/F04:
  root/scope identity + exact-case `/`-separated lexically cleaned relative path;
  raw/display paths preserved; no host case folding or symlink resolution in IDs.
- **Platforms/encoding:** same F02 promised matrix (Linux x86_64/arm64, macOS
  arm64/x86_64, Windows x86_64); UTF-8/internal string safety; deterministic
  behavior across case-sensitive/case-insensitive filesystems and Windows drive/
  UNC/separator conventions; invalid-UTF-8 filenames handled without panic/write.
- **No packaging execution:** F06 never runs `dragonruby-publish` or packaging
  verification spikes; it exposes conservative config-inside-game-root warning
  metadata for F03/F04 doctor. The optional F01-GAP-12 spike was completed by an
  explicitly approved maintainer action on 2026-12-30 (recorded in
  `docs/research/f01/04-layout-and-loading.md` / `source-manifest.yaml`); it
  confirmed `zilant.toml` inside `mygame/` is packaged, so the warning metadata
  remains required.
- **No hidden roots/config:** `zilant.toml` is never a game-root marker; no user-
  global config/env overrides; explicit LSP workspace folders/CLI cwd/VCS boundary
  determine workspace context; unowned files use explicit single-file/fallback
  context without implicit broad scanning.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Workspace/game-root discovery service | Workspace roots, game roots (confirmed/candidate/fallback), nested/multi-root handling, SDK-root detection/mygame resolution, scope identities, cwd/no-path context |
| Layout/exclusion profile resolver | F05 metadata-driven layout profiles (game-only/full-SDK/nested-sample) + built-in exclusion baseline, native-extension classification, packaging-warning metadata |
| File classification registry | FileRecord/roles/language/document-kind/category/asset-kind classification, reserved config/marker names, extension rules, bounded content-sniff fallback, skip/status reasons |
| Shared path/glob/ignore matcher | Pure-Go canonical path helpers, F03 CLI glob matcher, nested gitignore matcher with negation/escapes/root/dir semantics, config include/exclude and built-in precedence, reason/source results |
| Canonical ID/path module | Typed ScopeID/FileID, scope kinds (workspace/game-root/config-scope/single-file/workspace-fallback/stdin-virtual), lexical normalization, exact-case semantics, symlink/real-target metadata, Windows drive/UNC/out-of-scope rules |
| Discovery modes/API | DirectoryWalk, ExplicitFile, LspOpenFile, AssetInventory, ConfigScopeLookup, WorkspaceSnapshot, path→game-root/scope resolution, target/glob resolution for F03, config-scope lookup for F04 |
| Workspace snapshot/change manager | Immutable revisioned snapshots + file/root inventories, background cancellable scans, OS/client watcher + polling fallback, debounce/coalesce, file/root/workspace change events, atomic swap/notifications |
| Filesystem abstraction | Real OS and deterministic in-memory fake FS interface (stat/readdir/lstat/readlink/read bounded sniff/realpath/scope membership), cancellation/limits/typed errors |
| Tests/benchmarks/docs | Synthetic MIT fixtures/manifest, cross-platform/case/symlink/gitignore/glob/config-include/LSP-open/errors/limits/cancellation/fuzz tests, fake FS/watcher/clock tests, benchmarks, API/consumer docs |

## 4. Functional requirements

### F06-R1 Scope and subsystem boundary

- F06 owns workspace/game-root/config-scope discovery, canonical path/file IDs,
  file-role/language/document-kind classification, directory traversal/inventory,
  shared path/glob/gitignore matching, symlink/case/path safety, and workspace
  snapshot/change-notification interfaces.
- F06 does **not** parse Ruby/RBS/HLSL/config contents, build ASTs/semantic symbol/
  type/asset indexes, execute code/DragonRuby/SDK/Git, validate/parse config (F04),
  resolve engine/SDK/version/tier profiles (F07), render CLI UI/errors (F03),
  generate metadata (F05), or implement LSP protocol/indexing (F20+/later).
- F06 reads filesystem metadata and at most bounded bytes for explicit document-
  kind fallback; it is read-only, deterministic, cancellable, and has no network/
  telemetry/SDK dependency.
- **Acceptance:** boundary/interface tests/docs show consumers using F06 APIs;
  F06 reads metadata/inventory only (no content parsing beyond bounded sniff, no
  writes/processes/network); F04/F05/F07/F20+ contracts separated; see F06
  ownership documented.

### F06-R2 Game-root markers and full-SDK-layout detection

- **Confirmed game root:** directory containing `app/main.rb` or `app/main.rbc`.
  Both are primary markers/boot-entry roles; `.rbc` is accepted as compiled-entry
  marker/bytecode role but is not parsed as Ruby source and explicit lint/fmt of
  `.rbc` remains unsupported per F03. Walking upward from a file/cwd selects the
  nearest confirmed game root; nested game roots isolate contexts.
- **Candidate game root:** directory containing `app/` and
  `metadata/game_metadata.txt` without `app/main.rb`/`.rbc` → root kind
  `candidate-missing-boot-entry` with missing-entry status/warning; usable for
  discovery/config/analysis but distinct from confirmed roots (no false boot/load
  graph/entry assumptions; doctor/coverage can report missing entry). No path-only
  heuristic creates a confirmed root.
- **Full SDK layout detection:** conservatively recognize an SDK root when
  structure indicates engine/tooling plus game, e.g. `mygame/app/main.(rb|rbc)`
  together with SDK markers such as `VERSION.txt`, `.dragonruby/`, `docs/oss/`,
  engine/tool executables. The game root is `<sdk>/mygame`, not the SDK root;
  automatic workspace discovery beneath an SDK root must not enumerate `docs/`,
  `samples/`, `.dragonruby/`, `include/`, or engine/tooling files as project game
  roots. Explicitly targeted/opened sample app files may resolve their nearest
  `app/main` marker as a game root per F01 sample independence.
- `zilant.toml` is **never** a game-root marker; it only scopes config discovered
  upward from a game root (F04). DESIGN §2.4 “explicit project config marker”
  wording is resolved to these layout markers + F04 config scope. `zilant.toml`
  inside a game root exposes packaging-risk warning metadata for doctor/F04; F06
  neither executes packaging nor moves/edits/ignores config.
- **Acceptance:** synthetic FS tests cover app/main.rb/rbc confirmed markers,
  nearest/nested roots, candidate app/+metadata missing-entry status, full-SDK
  root detection (`mygame` chosen; docs/samples not auto roots), explicit sample
  file targeting, zilant.toml non-marker behavior/config placement metadata, and
  marker precedence/ambiguous cases.

### F06-R3 Workspace roots, multi-root workspaces, nested roots, and fallback contexts

- **Workspace roots:** LSP `workspaceFolders`/`rootUri` entries are authoritative
  independent workspace roots (multi-root supported). CLI uses invocation cwd as
  workspace context plus nearest enclosing VCS root (`.git` directory or
  worktree/submodule `.git` file) as known workspace boundary when present.
  Explicit file/directory targets outside cwd resolve their nearest enclosing VCS
  root/game root context; no implicit scan of unrelated ancestor trees.
- **Relationship to config/game roots:** workspace roots and config scope roots are
  distinct: game roots resolve by R2 markers; config discovery/scope (F04) walks
  upward from game roots to nearest `zilant.toml` bounded by known workspace root;
  config file directory is its own config scope root. A game-only repo root can be
  both game root and workspace root. Multiple game roots under one workspace root
  are independent (each gets its own F04/F07 context); nested game roots choose the
  nearest marker; nested Git/submodules/workspace folders do not leak outer config/
  indexes.
- **Fallback/no-root contexts:** if no confirmed/candidate game-root marker exists,
  expose explicit `workspace-fallback` (DESIGN §2.4 workspace-root fallback) or
  `none` status so explicit files can still be analyzed/config-discovered with
  F04 rules; never mark fallback as confirmed game root. Doctor/no-path CLI report
  absence of a game root as setup problem/guidance per F03; explicit single files
  outside any root use single-file context (R8). Workspace root detection never
  reads user-global config or environment overrides.
- **Acceptance:** LSP multi-root/nested/overlap tests, CLI cwd inside game root/
  workspace root/no-VCS/VCS root/game-only dual-role tests, explicit target
  outside cwd, nested Git/submodule boundaries, fallback/status behavior, config
  scope root distinctness, no ancestor/global leakage.

### F06-R4 Layout profiles, built-in exclusions, and native/config classification

- Consume F05/F01 layout/profile metadata (with safe fallback defaults) to classify
  game-only, full-SDK, and nested sample/workspace layouts. Layout metadata drives
  roles/exclusions; F06 implements traversal/classification/matching algorithms.
- **Baseline built-in exclusions** always apply, cannot be re-included by
  `.gitignore`/config include:
  - VCS/tooling: `.git/` (worktree pointer treated as boundary), `.dragonruby/`;
  - full-SDK tooling only in detected SDK root: `docs/`, `samples/`, `include/`,
    engine executables/tooling files; build/cache dirs `build/`, `builds/`,
    `dist/`, `out/`, `tmp/`, `logs/`, `vendor/`, `node_modules/`, `.cache/`
    (layout metadata list is source of truth; safe baseline fallback used when
    metadata unavailable);
  - native-extension directories/files (`native/`, `app-native/`, documented
    platform variants, `.c`, `.h`, `.so`, `.dylib`, `.dll`, `.wasm`,
    `ext-bindings.c` etc.) classified `native-extension` and excluded from default
    Ruby/RBS/HLSL/config/asset scans per F01-LAY-15; Ruby wrappers in `app/` remain
    analyzed; packaging-preview metadata follows F01 tier policy without packaging
    execution.
- Do not globally exclude arbitrary game-root directories named `docs/`/`samples/`
  unless SDK/tooling context/metadata/config excludes them; normal hidden files/
  dirs are not blanket-skipped beyond built-ins/config/ignore rules. `metadata/` is
  a valid game directory (configs/icons/markers), not excluded; internal markers
  (`dragonruby_remote_hotload`, `dragonruby_steam_build`,
  `dragonruby_production_build`), `game_metadata.example-*` examples, and
  platform XML outside config scope classify with specific roles (no config
  validation/completion). `zilant.toml` inside game root remains config/flagged.
- **Acceptance:** layout profile fixture tests for all layouts/built-in lists/
  layout-awareness/hidden files/metadata markers/config files/native dirs/
  packaging warning metadata; metadata changes update behavior without code edits;
  no accidental global exclusion of legitimate game docs/samples dirs.

### F06-R5 File-role, language, asset/category, and document-kind classification

- Every discovered item yields a typed FileRecord: canonical scope/file ID, raw/
  display path, workspace/game-root/config-scope identity, language/role, category/
  asset kind (via F05 metadata where applicable), discovery mode/source,
  exclusion/skip/status reason, symlink target/status metadata, optional size/mtime
  metadata. Records are immutable/value-safe/deterministic.
- **Roles/languages:**
  - `boot-entry`: `app/main.rb`, `app/main.rbc` (`.rbc` bytecode entry marker, not
    source-parsed); `ordinary` Ruby: other `.rb`; `conditional-special`:
    `app/repl.rb`, `repl.rb`, `app/tests.rb`, `app/test.rb`, `app/stdin.rb`;
    `auto-discovered-test`: `tests/**/*tests.rb`; `explicit-test`: contextual role
    for runtime-argument test targets supplied via API/consumer (never inferred as
    boot-loaded); `rbs`: `.rbs` (default `sig/**/*.rbs` + F04/F13 configured paths
    handled by consumers);
  - `hlsl`: HLSL shader files (`.hlsl`/profile suffix metadata per F05; not
    restricted solely to `shaders/` if metadata recognizes file as shader);
  - `config`: exact game metadata filenames/locations per F05 schemas
    (`metadata/cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`,
    `steam_metadata.txt`, etc.); `project-config`: `zilant.toml`;
    `config-example`: `game_metadata.example-*`; `marker`/`ignored` for internal
    markers/platform XML outside config scope; `native-extension` as R4;
  - `asset`/`data-file`: per F05 asset registry/open set (sprites/sounds/fonts/
    data/other files); `unknown/other` for unclassified files. All non-excluded
    files are inventoried for asset/data consumers; source/config consumers filter
    by role/language.
- **Classification precedence:** reserved path/filename/config roles first, then
  F05 metadata extension/registry rules; extension classification is
  case-insensitive while filesystem paths/IDs remain exact-case; no case folding/
  renaming. Bounded content sniffing is limited to unambiguous LSP fallback for
  missing/unknown filename/languageId (e.g. Ruby shebang/syntax markers, HLSL/
  config markers); it never overrides explicit roles/metadata and unknown remains
  `unknown` with no parser/formatter assumptions. Config files are never formatted;
  explicit unsupported kinds produce F03 target errors while directory/glob scans
  skip unsupported files per caller filter.
- **Acceptance:** table-driven tests for all roles/languages/asset kinds/config
  names/markers/unknown/case variants/content-sniff LSP fallback/explicit-role
  precedence; file records preserve raw/display paths/statuses; no full content
  reads; no unsupported-file guess/analysis.

### F06-R6 Discovery modes, ignore/config/symlink precedence, and error behavior

- F06 exposes explicit context-aware modes/APIs: `DirectoryWalk` (workspace/game
  root/CLI directory/glob targets), `ExplicitFile`, `LspOpenFile`,
  `AssetInventory`, `ConfigScopeLookup`, `WorkspaceSnapshot`, plus path→scope/
  game-root resolution and F03 operand/glob target resolution.
- **Precedence for DirectoryWalk/AssetInventory:**
  1. built-in layout/SDK/build/vendor/native exclusions always exclude;
  2. `[files] exclude` config scope patterns always exclude (never re-includable);
  3. nested `.gitignore` files within workspace/config scope apply in tree order
     (parent directory excludes child paths per gitignore semantics; no ancestor
     `.gitignore` above workspace/config scope, no global/system Git excludes, no
     `.git/info/exclude` unless present as project-scope input? Baseline uses only
     working-tree `.gitignore` files inside scope);
  4. `[files] include` config scope patterns may re-include gitignored paths and
     allow traversal into gitignored directories when an include pattern could
     match, but never override built-ins/config excludes;
  5. remaining files included subject to caller role/language filters.
- `ExplicitFile` targets bypass `.gitignore` only; still honor built-in/config
  excludes per F03 (excluded explicit target is F03 target/IO error exit `2`).
  `LspOpenFile` ignores `.gitignore` but honors explicit config excludes/built-ins
  per DESIGN; open unsupported files classify `unknown`/no analysis without error;
  files outside any scope use single-file/workspace-fallback context. AssetInventory
  indexes all non-excluded game-root files with classification/skip reasons.
- **Symlinks:** directory symlinks are never traversed in any mode (including
  explicit directory operands → status/F03 target error, no loops/escapes). File
  symlinks are allowed implicitly only when resolved real target stays inside
  project/config/workspace scope; otherwise skipped with `symlink-out-of-scope`
  status. Explicitly provided file symlinks (CLI explicit file/LSP open) may follow
  external target per DESIGN “unless explicitly provided”, marked
  `explicit-external-symlink`; no writes outside target scope. Dangling/broken
  symlinks skipped with status; loops never followed.
- Implicit scan unreadable directories/files produce typed skip/error statuses and
  optional diagnostics/doctor coverage while traversal continues; explicit target
  unreadable/missing/out-of-scope returns error to F03/F04. Deterministic ordering
  independent of readdir order; cancellation respected; no writes/network/
  execution; errors never mutate files.
- **Acceptance:** comprehensive fixtures for precedence combinations/nested
  gitignore negation/config include override/built-in non-override/explicit file vs
  LSP open/asset inventory/symlink loops-out-of-scope-explicit external/broken
  links/unreadable entries/permutation-independent order/cancellation; error
  statuses/exit handoff to F03/F04; no unintended file reads/writes.

### F06-R7 Shared path/glob/gitignore matcher implementation and semantics

- Implement shared pure-Go path/glob/gitignore matchers in F06; no external `git`
  process/runtime dependency and no new matcher dependency in baseline. Surface
  separate APIs:
  - **Glob API** for F03/CLI/RBS paths: canonical `/` patterns with `*`, `?`,
    `[...]`, recursive `**` segment, leading-dot wildcard rule (per F03 CLI glob
    behavior): case-sensitive matching against actual directory entries
    independent host FS; no brace/`~`/command substitution/external shell.
  - **Ignore API** for `.gitignore`/`[files]`/`[assets]`: nested `.gitignore`
    semantics with comments/blank/escaped chars/trailing spaces, root-anchored
    leading `/`, directory-only trailing `/`, `*`/`?`/`[...]`/`**`, `!` negation/
    last-match-wins/parent-directory exclusion, CRLF handling, exact-case matching
    independent host; pattern root = containing file/config scope root; built-ins/
    config excludes evaluated outside gitignore negation.
- Matcher APIs accept canonical paths/pattern roots and return match result +
  matched pattern/rule/source/reason; never read files/execute Git. Expose helpers
  for F03 globs/target filtering, F04 config/asset/RBS pattern checks,
  F13/F33 path matching, config include feasibility for traversal. If internal
  implementation becomes impractical, revisiting a vetted pure-Go dependency
  requires F02 license/maintenance review and equivalent semantics; no external
  git process ever.
- **Acceptance:** synthetic fixtures + table tests for glob/gitignore edge cases
  (escapes/comments/negation/nested/dir anchors/double-star/trailing spaces/CRLF/
  config include re-inclusion/built-in non-override/Windows paths/case); fuzz
  malformed patterns/paths no panic/hang; property tests for canonical path
  round-trip; no external process/network.

### F06-R8 Canonical scope/file identity, case, symlink, Windows, and out-of-root rules

- Define typed `ScopeID`/`FileID`: ScopeID includes scope kind (`workspace`,
  `game-root`, `config-scope`, `single-file`, `workspace-fallback`, stdin-virtual
  context as applicable) and stable canonical root identity; FileID combines
  ScopeID + canonical root-relative path per F01/F03/F04: `/` separators, exact
  case, lexical `.`/`..` cleanup, no leading `./`/trailing slash, no host case
  folding/symlink resolution in ID. Raw/display paths preserved for diagnostics.
  File IDs unique across nested/multiple roots; root moves/renames create new scope
  identity and invalidate caches explicitly.
- Symlink identity: logical path remains canonical FileID; FileRecord carries
  resolved target path/scope validation (`symlink-out-of-scope`,
  `explicit-external-symlink`); scans avoid duplicate resolved targets
  deterministically (prefer real-file path over implicit symlink duplicate, else
  lexical canonical path first; explicit targets retain requested logical path with
  dedupe metadata). Directory symlinks never traversed.
- Case/platform: exact-case keys/paths; case-only variant paths remain distinct IDs
  (annotate/flag case-ambiguous collisions where cross-platform tooling needs
  awareness), no auto-case-folding. Windows drive/UNC/native separators normalized
  only at scope-root/display boundary; canonical relative IDs always `/`; UNC/drive
  roots keep stable normalized identity; invalid UTF-8 filenames handled safely
  (raw bytes preserved/metadata, no panic or corrupt IDs/output; public JSON/output
  conversion boundaries documented).
- Out-of-scope paths: paths outside any workspace/game root (explicit CLI/LSP
  files, virtual `--stdin-filepath`) get explicit single-file/fallback scope
  context/ID with no assumed game root; traversal `..`/absolute paths/unsafe scope
  membership return typed statuses/errors rather than escaping scope. F03/F04/F05/
  F07/F13/F20+/F33 consume same IDs/scope roots; config/pattern scope roots
  retained in match records.
- **Acceptance:** tests cover canonical normalization/idempotence, scope kinds/
  uniqueness/nested roots, Windows drive/UNC/separator and Unicode/case/collision
  cases, symlink logical ID/real-target dedupe/out-of-scope/explicit external,
  out-of-root/single-file/stdin virtual contexts, invalid UTF-8 filenames,
  cache invalidation on root changes; cross-platform parity fixtures.

### F06-R9 Workspace snapshots, background discovery, watching, and change notifications

- F06 WorkspaceManager builds immutable workspace snapshots for explicit LSP
  workspace folders/CLI context: workspace roots, game roots (confirmed/candidate/
  fallback statuses), config scope roots/paths for F04, file inventory/FileRecords
  with roles/languages/exclusions/skip reasons, canonical IDs, revision/hash. Read-
  only/thread-safe snapshots; atomic swap on updates; multiple/nested roots
  independent; consumers receive snapshot changes/events.
- Shared change/watch abstraction: OS/client file watchers when available +
  configurable polling fallback; debounce/coalesce bursts; events for file create/
  modify/delete/rename, game-root marker/config creation/deletion, workspace
  folder/root/scope changes. F06 re-resolves discovery/inventory incrementally or
  via targeted rescans of affected dirs/scopes; F04 config manager consumes
  workspace/config-scope/game-root changes alongside its own config watcher; F20+/
  later indexers consume file/root events for symbol/type/asset index updates; no
  duplicate watchers/root discovery per feature.
- Background scans/index feeds are bounded/cancellable and never block CLI parsing/
  editor request paths (DESIGN §1.8/§4.9); CLI uses one-shot synchronous discovery
  with cancellation; LSP uses live manager. F06 supplies inventory/events/metadata
  only—no AST/symbol/type/asset index building. Fake FS/watcher/clock tests verify
  debounce/rename/root changes/atomic swaps/races/cancellation; no writes/network.
- **Acceptance:** fake watcher/clock tests for create/modify/delete/rename bursts/
  debounce/coalesce, game-root marker/config creation/deletion, workspace folder
  updates, nested roots, incremental rescan/equivalence vs full scan, atomic
  snapshot swap/notifications/cache invalidation, concurrent readers/race,
  cancellation/non-blocking contract, F04/F20 consumer integration mocks.

### F06-R10 Filesystem abstraction, errors, limits, cancellation, performance, portability

- Internal FS abstraction (real OS + deterministic in-memory fake) for
  stat/readdir/lstat/readlink/bounded read sniff/realpath/scope membership;
  discovery never writes/renames/deletes files, executes code/Git/DragonRuby/SDK,
  or uses network. Permissions/unreadable entries/dangling symlinks/cancelled
  scans/invalid-UTF-8 filenames/pathological names produce typed per-entry statuses/
  diagnostics; implicit scans continue with remaining entries; explicit targets
  return errors to F03/F04; no panics on malformed paths/symlinks/cycles.
- Safety limits (configurable internal defaults) for traversal depth, entry count,
  sniff bytes, etc.; exceeded limits produce typed `limit-exceeded` status/
  diagnostic rather than unbounded scanning/silent truncation. Cancellation context
  checked between dirs/files; optional bounded workers preserve deterministic
  sorted output; no full-file content reads beyond bounded sniffing; metadata/sizes
  exposed for consumers’ own parser/read limits. Cross-platform handling for
  Windows drive/UNC/case/trailing separators, macOS symlink/case, Linux invalid
  UTF-8/path bytes/trailing slashes; traversal never escapes scope.
- Performance/quality: benchmark large/nested/ignored-heavy workspaces against
  DESIGN discovery/startup budgets; pruning avoids unnecessary traversal;
  incremental updates avoid full rescans; race/cancellation/fuzz tests for path/
  pattern/name inputs; synthetic MIT fixtures with F01/F02 manifest entries;
  consumer API contract tests with F03/F04/F05/F07/F20+ mocks; no SDK content/
  network/execution in public CI.
- **Acceptance:** fake/real FS tests for each error/limit/boundary/cancellation/
  concurrency/security case; benchmarks and memory/entry-count reports; fuzz no
  panic/hang; cross-platform path/case/UTF-8 fixtures; no writes/process/network;
  limits/statuses documented; fixture manifest/licensing valid.

### F06-R11 Tests, fixtures, documentation, and API/consumer contracts

- Provide deterministic unit/golden/property/fuzz/integration/benchmark tests and
  synthetic MIT fixtures covering game/workspace roots, layouts/exclusions, file
  roles/languages/classification, discovery modes/precedence, matcher semantics,
  canonical IDs/symlinks/case/Windows/out-of-scope, snapshots/watch/events,
  errors/limits/cancellation/fuzz/pathological inputs; manifest/licensing metadata
  per F01/F02; no SDK/network/project execution.
- Documentation covers discovery/root/layout rules, built-in exclusions, file-role/
  language table, discovery modes/precedence/config/gitignore/symlink behavior,
  glob/gitignore matcher specs, canonical ID/path model/platform rules, snapshots/
  events/watch/polling/background behavior, limits/errors/statuses, API guide for
  F03/F04/F05/F07/F13/F20+/F27–F36; ownership boundaries stated.
- Consumer contract tests/mocks verify F03 target/glob/cwd behavior, F04 config
  scope/discovery/effective pattern roots/reload notifications, F05 layout/asset
  metadata consumption, F07 workspace/game-root contexts, later indexers snapshot/
  event APIs; no duplicated discovery/root/path logic in consumers.
- **Acceptance:** all tests/benchmarks/docs/fixture manifest/licensing checks pass
  on F02 CI matrix; race/fuzz-smoke/cross-platform path tests pass; consumer
  contracts verified; user review/sign-off recorded; no SDK/network/project
  execution/writes.

## 5. Non-functional requirements

- **Read-only/security:** treat workspaces as untrusted; never execute project/SDK/
  Git/network; never follow directory symlinks/out-of-scope traversal; validate
  scope membership; protect against symlink loops/path races/deep trees; no file
  writes; no secret/SDK data exposure; errors sanitized.
- **Determinism/portability:** deterministic sorted snapshots/records/matches
  across OS/filesystems/case behavior; canonical `/` IDs exact-case; UTF-8/raw path
  safety; Windows drive/UNC/separators; macOS/Linux behavior tested; no locale/
  timezone/readdir-order dependence.
- **Performance/scalability:** efficient pruning of built-in/config-ignored/SDK
  trees; bounded/streaming traversal and snapshots; incremental rescans; background
  scans cancellable/non-blocking; benchmarks for large/nested/many-ignored
  workspaces against DESIGN startup/interactive budgets; reasonable memory.
- **Maintainability/compatibility:** F05 metadata-driven layouts/roles with safe
  fallbacks; stable canonical APIs/IDs; pure-Go matcher isolated/tested; no
  dependency explosion; fixture/API/versioned behavior documented; additive
  evolution within v1.

## 6. Dependencies and interfaces

- **F01/F02:** layout/file-role/special-file/native-extension/path/canonical/
  symlink facts & decisions; Go/CI/fixture/license/benchmark/fuzz infrastructure.
- **F03:** CLI operand/glob/stdin/target error contracts consume F06 target/glob/
  path resolution; F06 returns canonical IDs/target sets/typed statuses.
- **F04:** config discovery/scope/pattern matching/reload consumes F06 workspace/
  game-root/config-scope/path/matcher/change APIs; F04 owns TOML config parsing/
  validation/effective snapshots/watcher for zilant.toml; F06 does not parse config.
- **F05:** layout profiles/built-in exclusions/file roles/asset registry/language
  metadata consumed by F06; F06 provides file inventory/kinds/statuses to F33/etc.
- **F07:** engine/SDK/version/tier resolution consumes game-root/workspace/config/
  SDK discovery path context from F06; F07 owns SDK/version/tier algorithms.
- **F13–F15/F20+/F27–F36:** RBS paths, LSP workspace/indexing, linters/formatter/
  config/assets/HLSL consume snapshots/file records/roles/events/matchers; they
  own parsing/semantic indexes/features.
- **F06 does not preempt:** config parser (F04), metadata schema/generator (F05),
  engine/SDK resolution (F07), parser/RBS/HLSL/AST/symbol/type/asset indexing
  (later features), LSP protocol/servers (F20+).

## 7. Acceptance criteria

- Scope/ownership boundaries implemented/tested; discovery is read-only with FS
  abstraction, no writes/processes/network/SDK/execution.
- Game-root confirmed/candidate markers, full-SDK `mygame` resolution, zilant.toml
  non-marker/config warning metadata implement R2.
- Workspace roots/multi-root/LSP/CLI/VCS/nested/fallback contexts and distinct
  config scopes implement R3.
- F05 metadata-driven layout profiles/built-in exclusions/native/config marker
  classification implement R4.
- Complete file-role/language/asset/document-kind classification implements R5.
- Discovery modes/precedence/nested gitignore/config includes/excludes/explicit/LSP
  open/asset inventory/symlink/error behavior implement R6.
- Shared pure-Go glob/gitignore matchers with specs/tests/fuzz implement R7.
- Canonical ScopeID/FileID/case/symlink/Windows/out-of-root rules implement R8.
- Immutable snapshots/background scans/watchers+polling/events/change integration
  implement R9; FS abstraction/errors/limits/cancellation/portability/performance
  implement R10; tests/fixtures/docs/consumer contracts implement R11.
- All F02 CI matrix tests/benchmarks/fuzz/race/no-SDK/no-network/no-write checks
  pass; user sign-off recorded.

## 8. Out of scope

- Parsing/analyzing Ruby/RBS/HLSL/config file contents; building AST/symbol/type/
  asset indexes; semantic/type/lint/format logic; LSP protocol/server/indexing
  implementation (F20+/later features).
- Config TOML schema/parser/validation/effective snapshot/reload manager (F04);
  metadata schema/generator/loader/content (F05); engine/SDK/version/tier/profile
  resolution (F07); CLI UI/flag parser/output renderers (F03).
- Executing project/DragonRuby/SDK/Git/external tools, packaging/publish verification
  spikes, network/telemetry, file writes/mutations, or user-global configs/env
  overrides.

## 9. Resolved review decisions

| ID | Decision |
|---|---|
| F06-Q1 | F06 owns workspace/game-root/config-scope discovery, canonical ScopeID/FileID, file roles/languages/classification, traversal/inventory, shared glob/gitignore matcher, symlink/case/path safety, snapshots/change notifications; no content parsing/AST/semantic indexing/config parsing/engine resolution; read-only, no execution/network/SDK. |
| F06-Q2 | Confirmed game root = `app/main.rb`/`.rbc`; candidate = `app/` + `metadata/game_metadata.txt` with missing-entry status; full-SDK root maps to `<sdk>/mygame` and auto-discovery excludes SDK tooling/docs/samples; `zilant.toml` never a game-root marker (only config scope); F06 never executes packaging spikes, warning metadata only (approved F01-GAP-12 spike completed externally 2026-12-30 confirmed game-root config is packaged). |
| F06-Q3 | LSP workspace folders = workspace roots (multi-root); CLI cwd + nearest enclosing VCS root (`.git` dir/file); explicit targets resolve nearest VCS/game-root context; workspace/config scope distinct; nested roots independent; game-only root can be both; fallback workspace/single-file contexts explicit; no global/ancestor leakage. |
| F06-Q4 | F05 metadata-driven layout profiles/built-in exclusions (baseline VCS/SDK/build/cache/vendor/native-extension lists; layout-aware docs/samples; not global); native-extension dirs skipped by default scans; metadata/role markers/config placement handled; no blanket hidden-file skip; built-ins not re-includable. |
| F06-Q5 | Typed FileRecord with canonical/raw path/scope/role/language/category/asset/skip/symlink/size metadata; roles boot-or-rbc/conditional-special/auto/explicit-test/ordinary/rbs/hlsl/config/project-config/config-example/marker/native/asset/data/unknown; filename/path+metadata extension rules first (case-insensitive classification, exact-case paths); bounded unambiguous LSP content-sniff fallback; unknown not guessed; open asset/data set. |
| F06-Q6 | Explicit discovery modes; precedence built-ins > config excludes > nested project `.gitignore` (no global/.git-info/above-scope) > config includes (re-include gitignored/traverse when match) > default; explicit file bypass gitignore only; LSP open bypass gitignore honors config/builtins; symlink dirs never traversed, implicit file symlink target inside scope only, explicit file symlink external allowed/marked, loops/dangling skipped; typed per-entry errors/statuses; deterministic/cancellable/read-only. |
| F06-Q7 | Pure-Go shared matchers in F06, no external git/process/matcher dependency baseline: Glob API for CLI/RBS `* ? [] **` dot policy exact-case; Ignore API full nested gitignore semantics comments/escapes/anchors/dir-only/double-star/negation/parent-dir/CRLF exact-case with built-ins/config excludes outside negation; result reasons; fuzz/tests; dependency revisit only via F02. |
| F06-Q8 | Typed ScopeID (kinds workspace/game-root/config-scope/single-file/fallback/stdin-virtual) + FileID = root identity + exact-case lexically clean `/` relative path, raw/display preserved; no case-folding/symlink resolution in ID; logical symlink ID + real-target metadata/dedupe preference; case-ambiguous collision annotation; Windows drive/UNC/separators normalized only at root/display boundary; outside-scope single-file/fallback context; shared across consumers. |
| F06-Q9 | F06 WorkspaceManager immutable revisioned snapshots + inventory/events + shared OS/client watcher/polling fallback/debounce/atomic swap; file/root/config-scope/workspace-folder change events consumed by F04/F20+; background scans cancellable/non-blocking; CLI one-shot; F06 no semantic indexing; fake FS/watcher/clock tests. |
| F06-Q10 | Internal real/Fake FS abstraction; typed error/limit/cancellation statuses (limits depth/entries/sniff bytes, `limit-exceeded`); no writes/execution/process/network; deterministic ordering/bounded concurrency; cross-platform drive/UNC/case/UTF-8 safety; benchmarks/fuzz/race/synthetic MIT fixtures/manifest; APIs/docs/consumer contracts; no SDK/network public CI. |

## 10. Review sign-off

- **Approved by user:** 2026-12-30
- **Status:** F06 detailed requirements approved; all ten review questions resolved
  and recorded. Implementation proceeds under these contracts; next detailed
  requirements are F07 (engine profile/SDK resolution).