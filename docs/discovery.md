# Project, workspace, and file discovery

`internal/workspace` implements F06 read-only discovery: no writes, no process
execution (including external `git`), no network, no SDK scanning, and no
content parsing beyond bounded LSP fallback sniffing.

## Roots and layouts

- **Confirmed game root:** directory containing `app/main.rb` or `app/main.rbc`
  (both boot-entry roles; `.rbc` is a compiled-entry marker, not source-parsed;
  explicit lint/fmt `.rbc` targets are unsupported). Walking upward selects the
  nearest confirmed/candidate root; nested game roots isolate contexts.
- **Candidate game root:** directory containing `app/` plus
  `metadata/game_metadata.txt` without `app/main.rb`/`.rbc`; status
  `candidate-missing-boot-entry`, usable for discovery/analysis/doctor warning.
- **Full SDK layout:** conservatively detected by `mygame/app/main.(rb|rbc)`
  plus at least two SDK markers (`VERSION.txt`, `.dragonruby`, `docs/oss*`,
  engine executable). The game root is `<sdk>/mygame`; automatic workspace
  discovery skips `docs/`, `samples/`, `include/`, `.dragonruby/`, engine/tooling
  files. Explicit sample app files resolve their nearest `app/main` root.
- **`zilant.toml` is never a game-root marker**; it only scopes config
  discovery upward (F04). Config inside a game root carries packaging-risk
  metadata (spike-verified) without moving/editing it.
- **Workspace roots:** LSP workspace folders are authoritative independent
  roots (multi-root); CLI uses cwd plus nearest enclosing VCS root (`.git` dir or
  worktree file) as boundary; explicit targets outside cwd resolve nearest VCS/
  game root context. Fallback contexts (`workspace-fallback`/`single-file`) are
  explicit, never reported as confirmed game roots. No user-global config or
  environment overrides.

## Canonical ScopeID / FileID

- `ScopeID{Kind,Root}` kinds: `workspace`, `game-root`, `config-scope`,
  `single-file`, `workspace-fallback`, `stdin-virtual`. `FileID` combines scope
  with exact-case `/`-separated, lexically cleaned root-relative path (no leading
  `./`/trailing slash; no host case folding or symlink resolution in the ID).
- Roots preserve platform identity: Windows drive/UNC/separators normalized only
  at root/display boundary (`CanonicalRootIdentity`); raw/display paths preserved
  separately. Out-of-scope paths get single-file/fallback scope context without
  escaping bounds. Case-only ambiguous path collisions are annotated
  (`CaseAmbiguous`), not folded. Invalid UTF-8 filenames are handled
  lexically/bytes without panics or writes.

## Layout, exclusions, roles, and classification

F05 metadata layout facts are consumed through `LayoutFromRegistry` (with safe
fallback defaults matching F01). Built-in exclusions always apply and cannot be
re-included by `.gitignore`/config includes:

- VCS/tooling: `.git` (dir or worktree file), `.dragonruby`
- build/cache/vendor: `build`, `builds`, `dist`, `out`, `tmp`, `logs`, `vendor`,
  `node_modules`, `.cache`
- native extension dirs/files: `native/`, `app-native/`, `.c`, `.h`, `.so`,
  `.dylib`, `.dll`, `.wasm`, `ext-bindings.c` (role `native-extension`, skipped
  by default scans; Ruby wrappers in `app/` remain analyzed)
- SDK-root-only top-level `docs/`, `samples/`, `include/`; game-root `docs/`/
  `samples/` are never globally excluded; hidden files/dirs are not blanket
  skipped.

Classification (`ClassifyWithLayout`, case-insensitive extension matching,
exact-case paths): reserved filename/path roles first, then metadata asset
registry/open data set:

| Role | Examples |
|---|---|
| `boot-entry` | `app/main.rb`, `app/main.rbc` (languages ruby / ruby-bytecode) |
| `conditional-special` | `app/repl.rb`, `repl.rb`, `app/tests.rb`, `app/test.rb`, `app/stdin.rb` |
| `auto-discovered-test` | `tests/**/*tests.rb` |
| `explicit-test` | contextual runtime-argument test targets |
| `ordinary` | other `*.rb` |
| `rbs` | `*.rbs` |
| `hlsl` | `*.hlsl`/`*.glsl` (shader asset kind) |
| `config` | `metadata/cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`, `steam_metadata.txt` |
| `project-config` | `zilant.toml` (toml) |
| `config-example` | `metadata/game_metadata.example-*.txt` |
| `marker` | `metadata/dragonruby_remote_hotload`, `dragonruby_steam_build`, `dragonruby_production_build`, `metadata/*.xml` |
| `native-extension` | native dirs/files listed above |
| `asset` | sprites/audio/font/shader via metadata registry or asset dirs (open set) |
| `data-file` | `data/**`, txt/json/xml/csv/off/md |
| `unknown` | unclassified |

Other `*.rbc` files remain unknown/data-classified; `.rbc` is never parsed as
Ruby source. Content sniffing (`SniffLanguage`) is bounded, unambiguous, and
LSP-fallback only (shebang Ruby, HLSL markers, TOML markers); it never overrides
filename/metadata roles, and unknown files are not guessed/analyzed.

## Discovery modes and precedence

Modes: `DirectoryWalk`, `ExplicitFile`, `LspOpenFile`, `AssetInventory`,
`ConfigScopeLookup`, `WorkspaceSnapshot`, plus path→scope resolution and F03
target/glob/operand resolution (`ResolveTargets`).

Precedence for directory walks/asset inventory:

1. built-in layout/SDK/build/vendor/native exclusions always exclude;
2. config `[files] exclude` scope-root patterns always exclude (never
   re-includable);
3. nested project `.gitignore` files within the scan/config scope apply in tree
   order (comments/blank/escaped chars/trailing spaces/anchored `/`/dir-only
   trailing `/`/`*` `?` `[!...]` `**`/`!` negation/last-match-wins/parent-dir
   exclusion/CRLF; no global/system excludes or `.git/info/exclude`);
4. config `[files] include` patterns may re-include gitignored files and permit
   traversal into gitignored directories when a pattern could match, but never
   override built-ins/config excludes;
5. remaining files included subject to caller role/language filters.

Explicit files (including glob-matched files) bypass `.gitignore` only and
honor built-in/config excludes; excluded/unsupported explicit files are F03
target errors exit `2`, directories/globs skip unsupported files. A valid
directory yielding zero supported files is a successful no-op. AssetInventory
mode indexes all non-excluded files with classification/skip reasons (asset
exclusions affect asset index consumption, not Ruby/RBS/HLSL/config analysis).

Symlinks: directory symlinks are never traversed (explicit directory symlink
errors/status); implicit file symlinks are allowed only when their resolved real
target stays inside scope, otherwise skipped `symlink-out-of-scope`; dangling/
broken links skipped; duplicate resolved targets are deduplicated preferring the
real file path else lexically first symlink (`symlink-duplicate`). Explicit
file symlinks may target externally and are marked
`explicit-external-symlink`. Implicit unreadable directories/files record typed
skip statuses and traversal continues; explicit unreadable/missing targets
return errors. Results are deterministic sorted independent of readdir order;
context cancellation returns context error; configurable limits
(`MaxDepth`/`MaxEntries`, default 64/100000) record `limit-exceeded` rather than
silently truncating.

`ResolveTargets` supports literal existing paths (win over glob), cross-platform
glob expansion (`* ? [...] **`, leading-dot rule, exact-case, no shell/brace/
tilde), directory operands, dedupe by FileID, and deterministic display-sorted
output. `ResolveStdinVirtualPath` validates virtual paths without reading disk;
`CwdTargets` implements no-operand cwd rules; `ConfigPackagingRisk` reports
config inside a packaged game root.

## Matcher APIs

- `MatchGlob(pattern, rel)` / `ValidateGlobPattern(pattern)` — F03/RBS/config
  glob syntax; wildcard segments skip leading-dot segments unless the pattern
  segment begins with `.`; `[!...]` normalized; malformed patterns treated as no
  match / config invalid-pattern.
- `ParseIgnore(base, source, data)` / `IgnoreSet.Match(rel,isDir)` returning
  effective match + rule/source/line/pattern; `MatchRelative`; `CouldInclude`.
  Patterns are pure; functions never read files or execute git. Fuzz seeds cover
  glob/ignore parsing/matching without panic/hang.

## Snapshots, watching, and events

- `BuildSnapshot` discovers game roots under one or multiple workspace roots,
  scans each (or workspace fallback), tracks workspace-root config files
  (e.g. repo-root `zilant.toml`), dedupes by FileID, sorts deterministically,
  annotates case ambiguity, and computes a revision hash over workspace roots/
  game roots/file IDs/roles/sizes/mtimes/symlink metadata.
- `Manager`/`NewWorkspaceManager` hold immutable snapshots with atomic swap,
  subscribers (`Subscribe`), `Refresh` diffs emitting `file-created`,
  `file-modified`, `file-deleted`, `file-renamed` (same size+mtime heuristic),
  `root-changed`, `config-changed`, `workspace-changed` events;
  `NoteWatchPaths`/`FlushPending` coalesce client-watcher bursts; `SetWorkspaceRoots`
  updates multi-root LSP folders; `StartPolling` provides a cancellable polling
  fallback. Consumers: F04 config manager, future LSP/indexers. No writes/
  network/execution.

## Filesystem abstraction and consumer contracts

`FileSystem` (read-only methods: Lstat/Stat/ReadDir/ReadFile/Readlink/RealPath/
Getwd; optional bounded `ReadPrefix` for SDK inspection) is implemented by
`OSFS` and deterministic in-memory `MapFS` (files/dirs/symlinks/mtimes/errors,
including read-only errors and symlink loop bounds) for tests. Consumers:

- F03: `ResolveTargets`, `CwdTargets`, `ResolveStdinVirtualPath`, target errors.
- F04: `DiscoverConfig`/canonical scope roots/pattern roots/config change events.
- F05: metadata layout/asset facts consumed via `LayoutFromRegistry`.
- F07: game/workspace context, full-SDK layout marker/canonical paths, FS
  abstraction for bounded SDK inspection.
- F13–F36/F20+: snapshots/records/events/matchers without content parsing or
  semantic indexing in F06.


## Load graph (F18) consumer note

`internal/loadgraph` consumes F06 snapshots/canonical `FileID`s and layout
metadata without duplicating discovery/matching/watching. It classifies the
DESIGN §3.6 Ruby roles (`boot-entry`, `conditional-special`,
`auto-discovered-test`, contextual `explicit-test`, `ordinary`), preserves
non-Ruby F06 roles, resolves F16-pinned static `require`/`require_relative`
paths, builds confirmed boot/explicit-test edges plus conditional candidates,
and exposes immutable per-root snapshots/update hooks/limits/coverage. See
[loadgraph.md](loadgraph.md) for the role table, resolution rules, consumer
guide, and F16 gap fold-in. F06 remains the sole owner of discovery, path
safety, exclusions, symlinks, and workspace events.

## Semantic index (F19) consumer note

`internal/index` builds immutable per-game-root semantic snapshots directly on
F06 inventory/`FileID`/event snapshots and F18 roles/load-graph/reachability,
without re-running discovery or duplicating `require` resolution. Snapshots
expose file summaries by role/status, reachability pass-through queries,
canonical entity IDs/declarations/references, static render-target symbols, and
metadata/RBS/type joins; `Manager` consumes F06 events for in-memory atomic
updates with immediate single-file syntax visibility. See
[index.md](index.md) for the API, query/status contracts, incremental/
cancellation/stale-result guide, and consumer contracts. F06 remains the sole
owner of discovery, path safety, exclusions, symlinks, role classification, and
workspace events.
