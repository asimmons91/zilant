# Workspace semantic index: snapshots, queries, joins, and incremental updates

`internal/index` implements F19 immutable per-game-root semantic index
snapshots for Zilant. It is pure static analysis: no project/engine/SDK/Ruby
code is executed, no files are written, no network or persistent disk cache is
used, and no lint rule, diagnostic, formatter, CLI output, or LSP protocol is
implemented.

The package consumes existing M1 parser results, F13 RBS/inline extraction,
F14 profile/signature packs/joins, F15 immutable type environments, F17
metadata query APIs, F18 file roles/load graphs/reachability, and F06
inventory/`FileID`/event snapshots. It does not duplicate discovery, parsing,
RBS extraction, type checking, metadata curation, or `require` resolution.

## Package layering and boundary

```
F06 workspace + F07 engine + M1 parser + F13/F14 RBS/signatures
        + F15 type environment + F17 metadata + F18 load graph
                              ↓
                       internal/index
                              ↓
F27/F28 lint rules · F32 config · F33 assets · F35 HLSL · M4 LSP adapters
```

- `internal/index` imports only shared read models/parsers (`workspace`,
  `engine`, `parser`, `rbsparser`, `inlinerbs`, `rbssigs`, `typecheck`,
  `metadata`, `loadgraph`, `diag`, `syntax`).
- Production code never imports `os`, `net`, `os/exec`, `plugin`, CLI/LSP,
  lint/analysis, formatter, or config packages (`TestNoProductionWritesOrExecutionImports`).
- Consumers use exported snapshot/result types only; no consumer reaches into
  private state (`internal/index/consumer_test.go`, package `index_test`).
- No new dependencies, cgo, WASM, vendoring, daemon, or cross-invocation cache.
  `BuildWorkspace` performs a fresh per-invocation F06 + F18 + F19 build and
  the caller discards the result.

## Build entry points and contexts

| API | Purpose |
|---|---|
| `BuildWorkspace(ctx, fsys, workspaceRoot, opts)` | Fresh discovery (`workspace.BuildSnapshot`), F18 `loadgraph.Build`, then F19 build. |
| `Build(ctx, fsys, ws, lg, opts)` | Build from existing F06 `workspace.Snapshot` and optional F18 `loadgraph.Snapshot` (`lg == nil` builds one with `Options.LoadGraphOptions`). |
| `BuildSingleFile(ctx, fileID, source, opts)` | Limited single-file/`stdin-virtual` snapshot with local syntax/symbols plus metadata/core/signature fallback joins; never fabricates project membership. |
| `BuildFileSyntax(ctx, fileID, source, opts)` | Synchronous immediate single-file `FileSyntax` summary (symbols/declarations/references/relations/render targets/locals/diagnostics/limits) without project indexing. |
| `Manager` | In-memory incremental holder (`Build`, `Update`, `Refresh`, `UpdateFileSyntax`, `SetOptions`, `Current`, `EnsureCurrent`, `IsCurrent`). |

`Options` supplies caller-owned read inputs and limits:

- `Metadata` (defaults to embedded F05/F17 pack), `Signatures` (defaults to the
  profile's embedded F14 pack), `TypeEnvironment` (optional F15 env),
  `Engine` (F07 profile/tier/confidence), `Parser` (M1 options), `Discovery`
  (F06 options), `LoadGraphOptions` (F18 options).
- `ConfigRBSPaths` selects project `.rbs` paths (normalized against the game
  root; `sig/**/*.rbs` is always selected). Unmapped `.rbs` files remain
  represented with status `not-applicable`/parse status `not-configured-rbs`
  and contribute no declarations. `RBSFiles` accepts caller-resolved explicit
  project RBS content (`.rbs` paths under the root); it overrides inventory
  content for an existing configured or unmapped `.rbs` path instead of
  duplicating declarations, and adds paths absent from the inventory. In
  multi-root builds an input must set `RBSInput.Root` or it is ignored to
  prevent cross-root leakage.
- `SkipBundledSignatures` disables the available-only profile signature pass
  (tests/limited contexts use it).

Each game root gets one `IndexSnapshot`. Multi-root and strictly nested roots
are isolated: parent snapshots exclude nested-root files, and symbols,
references, render targets, joins, and diagnostics never leak across roots.
`IndexSet` exposes immutable snapshots in sorted root order,
`SnapshotForRoot`, `SnapshotForPath` (most specific/nested root),
`SnapshotForFile`, `Coverage`, `Limits`, `Partial`, `Revision`,
`WorkspaceRevision`, and `Generation`.

Context status is explicit (`SnapshotMetadata.ContextStatus`/`Capabilities`):

| Context | Meaning |
|---|---|
| `full-project` | Full per-game-root index built from F06/F18 inputs. |
| `workspace-fallback` | Workspace without a game root/empty workspace; syntax/global/core/API intelligence only, `Partial=true`, no invented project members or edges. |
| `single-file` | Explicit single-file scope built with `BuildSingleFile`; local file + fallback joins only. |
| `stdin-virtual` | `workspace.ScopeStdinVirtual` file context; local file + fallback joins only. |
| `syntax-only` | Immediate `BuildFileSyntax`/`UpdateFileSyntax` file state; snapshot marks the changed file `syntax-only` and `Partial=true` until refreshed. |

## Canonical qualified entity IDs

IDs are deterministic, exact-case, UTF-8, and shared across Ruby, RBS, metadata,
and signature joins (`ids.go`):

| Entity | ID form | Example |
|---|---|---|
| Namespace/class/module/interface/type-alias | `Foo::Bar` (nested under owning namespace; absolute `::` strips to root) | `Game::Runner`, `_Printable`, `player_name` |
| Instance method / attribute / alias / module function | `Owner#name` | `Game::Runner#run`, `Game::Util#unit` |
| Singleton method | `Owner.name` | `Game::Helper.build`, `ExternalBase.new` |
| Module-function alternate | `Owner.name` (canonical `Owner#name`, alternate alias recorded) | `Game::Util.unit` |
| Constant | `Owner::NAME` | `Game::Runner::MAX_HP` |
| Global | `$name` | `$game_global` |
| RBS fields | `Owner@ivar` / singleton `Owner.@ivar`; class vars as RBS models | `ExternalBase@ivar`, `ExternalBase.@kind` |
| Mixin relation pseudo-entity | `mixin:<Owner>:<kind>:<Target>` (relation entity, not a namespace/symbol) | `mixin:ExternalBase:include:_Printable` |
| Static render target | `render-target:<name>` | `render-target:scene` |

`ValidateSymbolID` rejects whitespace/empty/leading-or-trailing-`::`/
malformed separators. `SplitMethodID`, `OwnerOf`, `SimpleName`, and
`MethodAlternateID` are exported for consumers. `MethodAlternateID` is only a
lookup convenience; it never invents a declaration for the alternate spelling.
Aliases resolve through the symbol's explicit `Aliases` list or `AliasTarget`;
lookup by alias returns the canonical entity ID.

## Symbols, declarations, references, and ambiguity

- **Symbols** aggregate all declarations with the same canonical ID. Each
  `Declaration` carries `Source` (`ruby`, `inline-rbs`, `project-rbs`,
  `profile-signature`, `fallback-global`), optional profile/RBS `Layer`, kind/
  raw-kind, owner/name, visibility, superclass/alias target/attribute kind,
  conditional flag, RBS type parameters, bounded `SignatureInfo` summary, exact
  source `Location`, and provenance.
- **Reopened** classes/modules/interfaces retain every declaration location and
  per-file provenance (`Reopened=true`, `Declarations` sorted deterministically);
  no winner is chosen. Conflicting declarations keep `Conflicting=true`/
  `StatusAmbiguous` and all source declarations.
- **Dependency-free built-in declarations** are never hardcoded. Project Ruby
  declarations and RBS/inline annotations combine; available profile signature
  entities (`SourceProfileSignature`) are added from embedded F14 packs; absent/
  uncertain/deferred/unavailable profile declarations are excluded from
  definitive declarations/relations while still queryable through availability
  joins.
- **References** record statistically identifiable occurrences (`constant`,
  `method-call`, `type`, `mixin`, `alias`, `require`) with canonical `FileID`,
  shared span/`diag.Range`, enclosing symbol, kind/name/receiver, status
  (`resolved`, `fallback-global`, `unknown`, `ambiguous`, `dynamic`,
  `not-indexed`), target ID/file where resolved, and provenance. F18 static
  require call/resolution data is joined directly (no re-extraction).
- **Relations** capture superclass, include, extend, prepend, and alias
  relations with target IDs/statuses/provenance; symbols also expose resolved
  `Superclass`, `Includes`, `Extends`, `Prepends`, and `AliasTarget`.
- **Ambiguity records** cover dynamic/metaprogrammed/unknown definitions:
  `define_method`, `define_singleton_method`, `class_eval`, `module_eval`,
  `instance_eval`, `eval`, `const_set`/`const_get`/`remove_const`, `send`/
  `public_send`, dynamic `attr*` names, dynamic aliases, conditional dynamic
  definitions, unresolved constants/receivers, and dynamic classes. They keep
  `StatusAmbiguous`/`StatusDynamic`/`StatusUnknown` plus location/reason/
  provenance and never fabricate a local declaration. `Entity`/`Definitions`
  expose the ambiguity records and fallback intelligence distinctly.
- **Local bindings** (`LocalBinding`) expose method/block parameters and local
  assignments with lexical scope ID, lexical scope span, source, and exact
  location; `EnclosingScope(fileID, offset)` returns the enclosing scope chain
  plus only bindings lexically visible at that byte offset (inside their
  method/block/namespace span; parameters/block parameters visible throughout
  their scope, locals only from assignment onward).
- **RBS extraction** consumes F13 `rbsparser`/`inlinerbs`/`rbssyntax` models:
  classes/modules/interfaces/type aliases/constants/globals/methods/attributes/
  fields/mixins/aliases/annotations, with inline Ruby span mapping, error-span
  filtering (malformed RBS produces best-effort valid declarations, never
  fabricated broken ones), and Data/Struct feature gating via profile
  availability. Inline unannotated Ruby containers/members are not duplicated;
  annotated/feature/embedded declarations are added.
- **Encoding/recovery** uses shared M1/F13 diagnostics/ranges: invalid UTF-8
  files are `error`/`invalid-utf8` with no unreliable declarations; malformed
  parses are `partial` with best-effort valid declarations; parser/RBS/inline
  limit exceedance is `partial`/`limit-exceeded` with typed limits. `.rbc` files
  are `compiled-target` markers and are never parsed as Ruby source.

## Static render-target symbols

F19 owns static DragonRuby render-target symbol extraction from M1 AST
expressions whose receiver is statically `outputs`, `args.outputs`, or
`$gtk.args.outputs`:

- Static symbol-literal keys (`outputs[:scene]`, `args.outputs[:ui]`) create
  occurrences under canonical `render-target:<name>`. Assignment to an indexed
  target (`outputs[:scene] = ...`) is a `declaration`; reads/writes/other uses
  are `occurrence`. Every static location is retained (duplicates allowed) with
  canonical `FileID`, span/range, receiver form, source, and provenance.
- Multiple/splat arguments, dynamic/interpolated/non-symbol keys record typed
  `RenderTargetSkip` records (`multiple-arguments`, `dynamic-key`,
  `non-symbol-key`); method-call `outputs` receivers outside the recognized
  forms (for example `$gtk.outputs[:x]` or `helper.outputs[:x]`) record
  `unrecognized-receiver`. No skip or target is fabricated for ordinary array/
  hash indexing (`some_array[:key]`). No built-in/implicit engine render target
  is invented.
- Queries: `RenderTargets`, `RenderTarget(query)` (accepts `scene`, `:scene`,
  or `render-target:scene`), `RenderTargetDeclarations`,
  `RenderTargetOccurrences`, `RenderTargetSkips`, `RenderTargetSkipsForFile`,
  and `RenderTargetCompletionCandidates(prefix, limit)`. F35 owns texture/
  shader-slot contract diagnostics; F19 only supplies symbol/location/query
  data.

## Join contracts

All joins are read-only projections over consumed APIs; they preserve
F14/F15/F17/F18 status/confidence/provenance and never parse raw metadata JSON
or re-run type checking/RBS extraction. Unknown/unavailable results return
typed statuses, not guessed mappings.

### Metadata / config / HLSL joins (F05/F17)

- `MetadataJoin(entityID)` returns registry canonical ID/alias resolution,
  availability status (`available`/`unavailable`/`unknown`), API entity,
  contract query, schemas, lifecycle for the snapshot's profile/release,
  mRuby core availability/absence, per-tier availability queries (`standard`,
  `indie`, `pro`), normalized asset annotations, source resolvers, and
  provenance. Unknown/uncultivated dimensions stay `unknown`/silent.
- `ContractJoin(idOrEntity)`, `SchemaJoin(id)` (schema/field/enum union),
  `ConfigJoin(schemaID, name)` (schema/key/derived-key/suggestion),
  `HLSLJoin()` (F17 HLSL profile, render-target overflow rule ID/resolution,
  legacy→canonical rule ID mappings), and `ResolveHLSLRuleID(raw)` expose typed
  F17 data for F27/F28/F32/F33/F35.
- `CoreAvailabilityJoin(id)` exposes F17/F14 core availability/absence joins.

### RBS / signature joins (F13/F14)

- `RBSJoin(entityID)` combines local/project symbol declarations with F14
  signature pack joins/layers, core entity availability, and metadata core
  evidence. `Availability` is `available`, `local`, `absent`, `uncertain`,
  `unavailable`, or `unknown`; `Status` distinguishes definitive/absent/
  uncertain/unavailable/unknown. Absent/uncertain/unavailable entities remain
  queryable for availability but are never materialized as definitive
  declarations or fallback targets.
- Bundled profile declarations are extracted only for available entities from
  embedded packs with synthetic deterministic `profile-signature` scope IDs
  (`dragonruby-7.25/<layer>/<path>`); no SDK/disk/network reads occur.

### Type environment joins (F15)

- `TypeEnvironment()` returns the immutable F15 environment supplied by the
  caller only when its project/inline sources cover this snapshot's complete
  source set in scope (path plus content hash where available), or `false` when
  absent, built for another root/single-file scope, or a subset of the
  snapshot's files; `Capabilities().TypeEnvironment` reflects the same
  compatibility, and F15 environment diagnostics remain available via
  `Environment.Diagnostics()` on a matching environment. `TypeJoin(query)`
  reads class/superclass/includes/generics/method/constant/declared-type
  resolved-type data from that environment; without an environment it returns
  `Status="unavailable"`, never re-running inference or emitting type
  diagnostics. With a scope-mismatched environment, project-derived lookups are
  refused (no cross-root/single-file leakage) while profile/core/API entities
  remain queryable from snapshot availability/metadata; build-time namespace
  extraction likewise consults the environment only when its sources match the
  root's/scope's source set. F19 snapshot `Diagnostics` contains parser/RBS/
  inline/shared-encoding diagnostics, not type-checker diagnostics. Conflicting
  declaration attributes are aggregated conservatively (`Conflicting=true`,
  `StatusAmbiguous`, empty resolved superclass/alias target even when only one
  of several conflicting targets resolves, all source declarations and
  relations retained) rather than choosing a winner.

### Load graph / role / reachability joins (F18)

- Every file summary carries role, language, parse status, index status,
  reachability status, boot flag, explicit-test roots, and conditional flag.
  Snapshot methods pass through immutable F18 queries:
  `LoadGraph`, `BootRoot`, `ExplicitTestRoots`, `Reachability`,
  `BootReachableFiles`, `ExplicitTestReachableFiles`,
  `CombinedReachableFiles`, `ConditionalCandidateFiles`, `EdgesForFile`,
  `CallsForFile`, `CallsAtSpan`, and `Call`.
- All `.rb` files are indexed regardless of reachability. Reachability-dependent
  consumers must use F18 confirmed boot edges (boot entry roots only) and
  explicit-test-root confirmed edges; explicit-test roots never contribute to
  boot reachability and conditional candidates are never guaranteed reachable.
  F19 does not recompute roles, requires, or reachability.

## Query contracts

Query methods are side-effect-free, deterministic, nil-safe, and return
defensive copies (or explicitly shared immutable F15/F18 read models).
Entity/declaration/reference/location queries carry
`ResultMeta{Revision, Generation, Partial, ContextStatus}` so callers can
correlate or reject stale results. Result caps use
`Options.MaxQueryResults` (default `1000`); callers cannot raise the snapshot's
cap by passing a larger `Limit`. `SearchSymbols` applies deterministic
filter/order/offset/limit semantics and reports `Total` and `Truncated`.

| Query family | API |
|---|---|
| Entity lookup / aliases | `Entity(idOrName)` (canonical ID, alias, or unique simple name; ambiguous simple names return `StatusAmbiguous` with candidate IDs rather than guessing) |
| Definitions / declarations / locations | `Definitions`, `Declarations`, `Locations`, `Relations`, `AllRelations`, `Ambiguities`, `AmbiguitiesForFile` |
| References | `References`, `ReferencesForFile`, `ReferencesAt` |
| Enumeration/search | `Members(ownerID)`, `Namespaces`, `SearchSymbols(SymbolSearchQuery)` (name/query/kind/owner/file/status/source/include-fallbacks) |
| Document symbols / scopes / locals | `DocumentSymbols(fileID)`, `EnclosingScope(fileID, offset)`, declarations/references/locals in results |
| Files / roles / status | `Files`, `FilesByRole`, `FilesByStatus`, `FileSummary`, `FileByPath` (canonical relative/display paths plus absolute paths inside root; outside-root absolute paths are not found), `FileDiagnostics`, `Diagnostics` |
| Graph / reachability | pass-through APIs listed above |
| Render targets | APIs listed above; `RenderTarget` results expose `TotalDeclarations`/`TotalOccurrences`/`TotalLocations` plus `Truncated`/`Limit` when `MaxQueryResults` caps the returned slices |
| Joins / fallback | `MetadataJoin`, `ContractJoin`, `SchemaJoin`, `ConfigJoin`, `HLSLJoin`, `ResolveHLSLRuleID`, `CoreAvailabilityJoin`, `RBSJoin`, `TypeJoin`, `TypeEnvironment`, `FallbackEntity` |
| Snapshot metadata | `SchemaVersion`, `Root`, `ScopeKind`, `ContextStatus`, `ProfileID`, `ReleaseVersion`, `ProfileConfidence`, `ExactProfile`, `Tier`, `TierSource`, `TierStatus`, `VersionSensitive`, `Fingerprint`, `Revision`, `Generation`, `Partial`, `Limits`, `Metadata`, `Coverage`, `Capabilities`, `Meta`, `EnsureCurrent`, `IsStale` |

`FallbackEntity(query)` returns explicit global/API/core/signature fallback
intelligence (metadata entity/contract/lifecycle or available core profile) as
a distinct fallback result with `FallbackGlobal=true`; it never fabricates a
local definition. `BuildSingleFile`/syntax-only contexts expose the same
fallback joins while keeping project membership limited.

## Incremental updates, cancellation, and stale-result rejection

`Manager` owns the current immutable `IndexSet` and atomically swaps it under a
lock; readers observe either the complete old set or the complete new set, never
a torn mix (`go test -race`).

- `Build(ctx, fsys, ws, lg)` builds generation 1 and stores it.
- `Update(ctx, fsys, ws, lg, events)` consumes F06 `workspace.Event` batches
  (file create/modify/delete/rename, root/config/workspace changes). Affected
  roots are rebuilt; unchanged roots are reused with updated generation and
  workspace-revision metadata; the set receives `generation = prev+1`.
  Unmapped/unknown events, and eventless updates whose workspace revision
  changed, conservatively dirty all roots; mapped event batches dirty only
  affected roots (F06 batches are expected to enumerate all changed paths).
  Reopened declarations, deleted-file cleanup, renamed locations, and
  configuration/profile isolation are equivalent to a fresh `Build` for
  materialized data. A `nil` `lg` builds a fresh F18 snapshot.
- `Refresh(ctx, fsys, ws, lg)` forces a full rebuild and atomic swap.
- `UpdateFileSyntax(ctx, fileID, source)` synchronously parses/extracts the
  changed file (M1/F13/F15 models) and merges its declarations/references/
  relations/render targets/locals/diagnostics into the affected root snapshot
  immediately, returning a new generation with the file marked `syntax-only`
  and snapshot `Partial=true`. The `FileID` must target the existing root and
  canonical relative/in-root path; wrong roots, escaping paths, backslash
  paths, nested-root files, and mismatched `Scope.Kind` are rejected without
  swapping. Unconfigured/unmapped `.rbs` updates remain
  `not-applicable`/`not-configured-rbs`; non-source targets keep their
  `compiled-target`/`not-applicable` summaries rather than becoming
  syntax-only. Other files and reopenings remain; cross-file visibility
  directives are preserved/re-applied (and removed when the updated directive
  file drops them), new Ruby files use `unindexed` reachability until F18
  catches up, and references/relations from all files are re-resolved against
  the merged symbol set and fallback joins. Project limits (`MaxFiles`,
  `MaxTotalBytes`, symbols/declarations/references/relations/diagnostics/
  render-targets) are enforced with typed limit statuses; a file that would
  exceed a cap is retained as `not-indexed`/`limit-exceeded` (matching fresh
  build summary semantics); source-file/file-cap selection follows canonical
  `FileID` order, declaration/source ties follow extraction order (Ruby before
  inline RBS), per-phase parse and extractor-nesting limits are tracked per
  file, discarded `MaxFiles`/bytes-limited updates do not inject their file
  limits, and fixing a file clears stale file-scoped/global limit statuses.
  Truncated data that cannot be recovered from materialized snapshot entries
  (dropped declarations/references/relations/render targets/diagnostics) is
  rebuilt in memory from the last supplied filesystem/workspace snapshot plus
  accumulated per-file source overlays (including explicit project RBS inputs),
  with all pending non-cap-limited files marked `syntax-only`/partial and new
  Ruby files kept `unindexed` until F18 catches up, so repeated syntax updates
  remain fresh-equivalent without writing files. Truncation detection covers
  per-file and global/profile-signature observed counters, while cap-discarded
  files keep `not-indexed`/`limit-exceeded`; type-environment compatibility is
  checked against current overlay source hashes before extraction. F18
  contextual roles plus static `require` references from the load graph are
  preserved until the next F18 snapshot. A later `Update`/`Refresh` restores
  full indexed status and content from fresh F06/F18 snapshots.
- `SetOptions(opts)` replaces options (e.g. profile/config changes); the next
  `Update`/`Refresh` conservatively rebuilds affected roots. The old set remains
  readable until the swap.
- Cancellation propagates through `context.Context` (method context takes
  precedence; `Options.Context` is honored when the method context is
  nil/`context.Background()`), is checked in parse/extraction/relation/sort/
  fingerprint loops, returns promptly, and never swaps a partial result.
  Canceled builds/updates leave the previous snapshot current.
- **Stale-result rejection:** every snapshot/result carries
  `revision`/`generation`; `IndexSnapshot.EnsureCurrent(revision, generation)`,
  `IndexSet.EnsureCurrent`, and `Manager.EnsureCurrent(revision, generation)`
  return `ErrStaleResult` when superseded. `Manager.IsCurrent` is the boolean
  check.

No disk writes, persistent cache, watcher/debounce reimplementation, or LSP
scheduling/transport exists in F19.

## Limits, determinism, coverage, and security

Default limits (`types.go`, overridable per build via `Options`):

| Limit | Default | Limit kind |
|---|---|---|
| MaxFiles | 10000 | `files` (shared by processed project source files and bundled profile-signature files) |
| MaxTotalBytes | 64 MiB | `bytes` |
| MaxSymbols | 200000 | `symbols` |
| MaxDeclarations | 200000 | `declarations` |
| MaxReferences | 300000 | `references` |
| MaxRelations | 100000 | `relations` |
| MaxDiagnostics | 1000 | `diagnostics` |
| MaxNestingDepth | 64 | `nesting` / `parse-limit` |
| MaxRenderTargets | 10000 | `render-targets` |
| MaxQueryResults | 1000 | query result cap |

M1/F13 parser limits (input/tokens/errors/depth/diagnostics) are passed through
and mapped to typed `parse-limit` limits. Exceedance produces deterministic
`LimitStatus{Kind, Limit, Observed, Phase}`, `Partial=true`, and bounded
materialized output—never panic, silent corruption, or a false definitive
result. Cancellation is context-based; there are no wall-clock timeouts.

Everything is sorted by canonical `FileID`/entity ID/span/kind before revision
hashing; fingerprints and revision IDs (`idx1:<sha256>`, `idxset1:<sha256>`)
cover files, declarations, references, relations, ambiguities, render targets,
skips, locals, diagnostics, limits, profile/context, and availability maps,
with no timestamps, locale, or map/readdir-order dependence. F06 workspace
revision is recorded as provenance metadata and is intentionally excluded from
the content fingerprint so mtime-only workspace changes do not churn index
revisions; `Generation` still advances on every atomic `Manager` swap.
Snapshot/query results are immutable defensive copies safe for concurrent
readers. Untrusted/malformed input is handled as data; diagnostics/messages are
sanitized and do not dump source or secrets.

`CoverageReport` exposes deterministic per-root counts: files by status/role,
Ruby/RBS/bundled signature file counts, symbols by kind/status/source,
declarations, reopened/multi-location counts, ambiguities, references by
kind/status, relations by kind, render-target declarations/occurrences/
duplicate locations/skips, local bindings, diagnostics, limits, profile,
context, and partial flag.

## Fixtures, goldens, fuzz, benchmarks, and gates

- **Fixture tree:** `testdata/fixtures/f19/` is original synthetic MIT content
  with `manifest.yaml`, `expectations.json` (tagged feature scenarios and
  expected roots/files/entities/declarations/locations/references/relations/
  render targets/skips/ambiguities/joins/queries/contexts/incremental events),
  and `coverage.json` (required feature tags mapped to fixture files). Fixture
  validation covers multi-root/nested/fallback workspaces, all Ruby/RBS/inline
  entity kinds, reopenings, dynamic/ambiguous/conditional cases, available-only
  bundled signatures, RBS availability/absence/uncertain joins, metadata/
  contract/schema/asset/config/HLSL/type/core joins, static render targets and
  skipped keys, F18 roles/reachability/explicit-test/missing require, malformed/
  invalid UTF-8/BOM+CRLF, single-file/stdin/syntax contexts, incremental
  rename/delete/config changes, limits, and cancellation.
- **Golden:** `testdata/goldens/f19/fixture-summary.json` captures stable
  snapshot summaries/coverage/key symbols/render targets/ambiguities/queries/
  joins/contexts/incremental revisions. Update only deliberately with
  `UPDATE_GOLDENS=1 go test ./internal/index -run TestF19FixtureGoldenSummary`.
- **Fuzz target:** `FuzzIndex` drives arbitrary small multi-file Ruby/RBS/
  inline inputs (with malformed/invalid UTF-8/BOM/CRLF/deep/limit/cancel/
  incremental modes) through M1/F13 extraction, index build/update/query, and
  invariants: no panic/hang, deterministic IDs/order/fingerprints, canonical
  valid IDs/spans, no fabricated dynamic/unknown targets, render-target
  canonicality, bounded limits/partial status, cancellation, incremental/fresh
  equivalence, stale rejection, and query/JSON safety. Seeds run on all
  platforms; `zilant-tool fuzz-smoke --time 5s` runs it on Linux amd64.
- **Benchmarks:** `internal/index/bench_test.go` uses a synthetic ~1,000-line
  Ruby + RBS/inline multi-file fixture (`BenchmarkIndexBuild1000Line`,
  `BenchmarkIndexUpdate1000Line`, `BenchmarkIndexSyntaxUpdate1000Line`,
  `BenchmarkIndexQueryLookup`, `BenchmarkIndexQueryReferences`,
  `BenchmarkIndexQueryDocumentSymbols`, `BenchmarkIndexQueryJoins`) with
  `ReportAllocs`. Provisional local-dev baselines (go1.27.5/linux/amd64,
  5 samples, 20% ns/bytes/allocs policy) are committed in
  `benchmarks/baselines.json` and checked by
  `TestCommittedIndexBenchmarkBaselines`: ~50.5 ms build (~88 MB transient
  allocations/497k allocs), ~47.8 ms update, ~24.2 ms syntax update, ~1.40 µs
  lookup, ~1.44 µs references, ~7.12 µs document symbols, ~149 µs joins. All
  build/update timings are well within the DESIGN §1.8 ~1,000-line 150 ms
  readiness envelope; common queries are far inside M4's <200 ms startup / p95
  <100 ms completion/hover/signature budgets (measurement evidence only, not an
  LSP protocol claim). Embedded metadata/signature packs are immutable and
  preloaded outside timed loops; snapshot memory is bounded by `MaxTotalBytes`
  and the per-snapshot declaration/reference/relation/render-target limits
  (defaults above). No wall-clock assertions exist in unit tests.
- **Gates:** `go test ./...`, `go test -race ./...`, `go vet ./...`,
  `zilant-tool verify`/`verify-policy`, fixture/license policy, `FuzzIndex`
  seeds + `fuzz-smoke --time 5s`, committed benchmark baseline comparator tests,
  and `goreleaser check`. Required CI stays offline/SDK-free.

## Consumer guide

### F27/F28 lint engine and starter rules

Use an immutable snapshot (fresh per CLI invocation or `Manager.Current()` in
M4) and its `ResultMeta` to correlate/reject stale results. Project-aware rules
query `Entity`/`Definitions`/`Declarations`/`Locations`/`References`,
`DocumentSymbols`, `EnclosingScope`, `FilesByRole`, `Reachability`,
`BootReachableFiles`, `ExplicitTestReachableFiles`, `ConditionalCandidateFiles`,
and `CallsForFile`/`EdgesForFile`. API rules use `MetadataJoin`,
`ContractJoin`, `SchemaJoin`, `ConfigJoin`, `CoreAvailabilityJoin`, `RBSJoin`,
and `FallbackEntity`; absent/uncertain/unavailable/partial/dynamic/ambiguous
statuses must remain silent/deferred unless the consuming rule has
authoritative evidence. Rules never reparse files or scan metadata packs.

### F32 runtime config provider

Use `FileByPath`/`FileSummary` for canonical root/file/role facts, `ConfigJoin`
for schema/key/derived/suggestion metadata, `MetadataJoin` for config/asset
annotations and lifecycle, and `Reachability`/roles for project context. F19
exposes query data only; config parsing/validation/diagnostics remain F32.

### F33 asset path provider

Use `FileByPath`/`Files` for canonical game-root keys/roles, `MetadataJoin` for
normalized asset annotations (`AssetAnnotations`, status/resolver/value policies),
and `SnapshotForPath` for game-root context. Dynamic symbols/unannotated slots
remain skipped/unknown; F19 does not interpret asset paths or emit asset
diagnostics.

### F35 HLSL analyzer and contracts

Use `RenderTarget`, `RenderTargets`, `RenderTargetDeclarations`,
`RenderTargetOccurrences`, `RenderTargetCompletionCandidates`, and
`RenderTargetSkips*` for static render-target symbols/locations, plus
`HLSLJoin`/`ResolveHLSLRuleID`/`ContractJoin`/`SchemaJoin` for profile, rule-ID,
and contract joins. F35 owns shader analysis, texture/slot contract diagnostics,
and uniform mapping.

### M4 LSP adapters (F20–F26)

- Build snapshots with `BuildWorkspace`/`Build`/`Manager`; call
  `BuildFileSyntax`/`Manager.UpdateFileSyntax` synchronously on document
  changes for immediate syntax/declaration feedback while background/full
  project updates run via `Update`/`Refresh`.
- Consume F06 events through `Manager.Update`; use cancellation contexts and
  old-or-new immutable snapshots. Reject superseded computation with
  `EnsureCurrent(revision, generation)`/`ErrStaleResult` before publishing
  results.
- Map LSP features to `DocumentSymbols`, `EnclosingScope`, `Entity`,
  `Definitions`, `Locations`, `References`, `SearchSymbols`, `Members`,
  `Namespaces`, `RenderTargetCompletionCandidates`, `FallbackEntity`, and
  metadata/RBS/type joins. All returned values are defensive copies with
  canonical IDs/locations for rename/hover/signature/completion adapters.
- F19 contains no JSON-RPC, LSP types, protocol lifecycle, request scheduling,
  watcher, or diagnostics-publishing behavior; adapters own that layer.

### F03/F04/F06/F07 internal consumers

F03 CLI integration (added in a later feature/PR, not F19) builds a fresh
snapshot per invocation/scope and discards it; no snapshot is persisted. F04/F06
provide effective config/RBS paths, canonical inventory/`FileID`/events; F07
provides resolved profile/tier/confidence. F19 consumes these read-only and
never reimplements discovery/engine resolution.

## F16 gap fold-in

F19 consumes F16-pinned facts/gaps conservatively without changing approved
decisions; F17/F18 resolved or folded the gaps F19 depends on:

| Gap(s) | F19 treatment |
|---|---|
| M3-GAP-001..006 (load-graph runtime/native unknowns) | Roles/requires/edges/reachability are consumed verbatim from F18; F19 exposes no runtime load-order/reload simulation and never invents reachability. |
| M3-GAP-007..011 (callable schemas, tier, lifecycle, absent-stdlib evidence) | Joins only expose F17/F14 curated/available/absent/uncertain data; uncultivated/unknown dimensions stay unknown/unavailable and are never guessed. |
| M3-GAP-012..014/027/029 (asset/config metadata curation) | `MetadataJoin`/`ConfigJoin` consume F17 normalized annotations/config schemas; absent/partial fields stay unknown. |
| M3-GAP-015/016/025 (rule/provider registry metadata) | `ContractJoin`/`HLSLJoin`/`ResolveHLSLRuleID` consume F17 rule entries/normalization; no hardcoded rule IDs/facts in F19. |
| M3-GAP-017/020..024 (HLSL profile/preprocessor/uniform evidence) | `HLSLJoin` projects F17 HLSL profile/rule mappings read-only; F19 implements no HLSL analysis and preserves unknown/unavailable statuses. |
| M3-GAP-018 (typed metadata/RBS/type joins) | Typed immutable `MetadataJoin`/`ContractJoin`/`SchemaJoin`/`ConfigJoin`/`HLSLJoin`/`CoreAvailabilityJoin`/`RBSJoin`/`TypeJoin` projections consume F17/F14/F15 APIs with provenance/status. |
| M3-GAP-019 (coverage dimensions) | F19 `CoverageReport` adds deterministic index coverage dimensions without claiming metadata coverage; F17 owns metadata coverage reconciliation. |
| M3-GAP-030..039 (formatter style/validation) | Out of F19 scope; no formatter behavior or style choices are introduced. |

No gap is silently closed or removed; research artifacts remain authoritative
under `docs/research/m3/`.

## Offline acceptance and traceability

- Unit/integration/fixture/golden/fuzz/race/benchmark tests live in
  `internal/index/*_test.go`; fixture metadata/manifest validation runs via
  `internal/fixtures` and `zilant-tool verify`.
- Consumer API boundary proof: `TestF19ConsumerMocksExportedAPIsOnly` (external
  `index_test` package) + `TestNoProductionWritesOrExecutionImports`.
- Required local gates and evidence are mapped in
  `docs/requirements/milestone-3-traceability.md` (F19 section). Implementation
  sign-off is recorded only after user review; see traceability for current
  status.
