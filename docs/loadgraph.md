# Load graph: file roles, static requires, and reachability

`internal/loadgraph` implements F18 static load-graph analysis for DragonRuby
projects. It is pure static analysis: no project/engine/SDK code is executed,
no files are written, no network or persistent cache is used, and no
diagnostics are emitted. It consumes F06 workspace snapshots/canonical
`FileID`s, F05/F17 metadata layout, F07 resolved engine context, and M1 parser
results/hooks; it does not discover files, parse Ruby independently, curate
metadata, build symbols/types, or implement lint/formatter/LSP behavior.

## File roles (DESIGN §3.6)

`ClassifyFileRole` preserves the F06 `FileRecord.Role`/`Language` values and
maps Ruby files to the exact DESIGN §3.6 roles:

| Role | Paths | Load-graph treatment |
|---|---|---|
| `boot-entry` | `app/main.rb`, `app/main.rbc` | Guaranteed entry/root when the game root is confirmed. `.rbc` is a compiled marker and is never read/parsed as Ruby source. If both exist, boot selects `app/main.rbc` by the F16 require preference (`M3-LG-025`, `M3-LG-033`); both remain `boot-entry` nodes and `app/main.rb` is still source-indexed independently. |
| `conditional-special` | `app/repl.rb`, `repl.rb`, `app/tests.rb`, `app/test.rb`, `app/stdin.rb` | Indexable/analyzable individually; never assumed boot-loaded or auto-roots (`M3-LG-027`, `M3-GAP-005`). |
| `auto-discovered-test` | `tests/**/*tests.rb` | Indexable test source; never a boot edge/root and never inferred as an explicit-test root (`M3-LG-028`, `M3-GAP-004`). |
| `explicit-test` | Caller-supplied `Options.ExplicitTests` targets | Contextual role (`FileNode.ExplicitTest`/`EffectiveRole()`); independent reachability roots supplied through API metadata only, never inferred from filenames/flags (`M3-LG-029`). |
| `ordinary` | Other `*.rb` | Indexable; reachable only through confirmed static `require`/`require_relative` edges (or an explicit-test root context). |

Non-Ruby F06 roles/languages (`rbs`, `hlsl`, `config`, `project-config`,
`config-example`, `marker`, `native-extension`, `asset`, `data-file`,
`unknown`) are preserved on `FileNode` records (`RubySource=false`) and never
become Ruby load-graph nodes or edge targets. Every discovered non-excluded
`.rb` file is represented for F19/index consumers regardless of role; roles
never imply unloaded/unused diagnostics.

Candidate/missing boot entry roots expose `BootRoot.Status`/`Reason` without
inventing edges:
`confirmed`, `candidate-missing-boot-entry`, `missing-boot-entry`,
`boot-entry-unindexed`, `no-game-root`, or `single-file`. A confirmed root
with both boot entries exposes `DualPresent=true` and
`Reason="dual-boot-entries-rbc-preferred"` (`M3-GAP-006`).

## Static require extraction (F16 M3-LG-001..008, M3-LG-030)

`ExtractCalls` walks the M1 parser AST (no separate lexer/regex parser) and
records every syntactic `require`/`require_relative` call as a `CallRecord`
with canonical source `FileID`, call-site `Span`, callee, receiver form,
argument form, context reasons, extraction status, and resolution (for
extracted calls).

Recognized call shapes:
- Callee exactly `require` or `require_relative`.
- Receiver implicit, literal `self`, or literal `$gtk` (`M3-LG-004`).
  `Kernel.require`, `Object.require`, arbitrary/aliased receivers, `send`,
  delegation, and wrappers are skipped (`M3-LG-005`/`M3-LG-006`, `M3-GAP-003`).
- Exactly one positional argument: a non-interpolated single- or double-quoted
  string literal (decoded by the additive `parser.DecodeStringLiteral` M1
  helper), a parenthesized foldable string expression, or deterministic binary
  `+` concatenation of foldable string expressions (`M3-LG-007`). No
  interpolation (`#{...}`, `#@...`, `#$...`), percent/heredoc/backtick strings,
  symbols, numbers, variables/constants, method calls (`File.join`,
  `__dir__`), splats/keywords, or computed paths are folded.
- Zero/multiple/splat/keyword arguments or malformed argument nodes are
  `CallInvalidArguments`; non-foldable expressions are `CallUnknown`;
  unsupported receivers are `CallUnrecognizedReceiver`. All are recorded as
  skip records for coverage/audit only: **no edge, no resolution target and no
  diagnostic** (`M3-LG-008`). `require *paths` without a M1 `RequireCall` node
  likewise produces no speculative edge.

Extraction respects M1 recovery/limits. Invalid UTF-8 and parser-limit results
produce no calls; malformed-but-recovered files retain only valid AST require
nodes best-effort (`ParseMalformed`), while invalid UTF-8 files are
`ParseInvalidUTF8` and limit files `ParseLimitExceeded`.

Enclosing-context classification records ordered `ContextReasons`:
- Unconditional (empty reasons): direct top-level/class/module body expressions
  (`M3-LG-030`). Class/module bodies execute during load.
- Conditional: `if`/`unless`/`case`/ternary/conditional expressions,
  short-circuit `&&`/`||`/`and`/`or` operands, safe navigation, and statement
  modifiers; methods (`method`); loops (`loop`); blocks/lambdas (`block`);
  `rescue`/`ensure` clauses (`rescue`/`ensure`).
- A command-call trailing modifier such as `require 'x' if cond` (represented by
  M1 as a modifier node inside the command argument list) is unwrapped as a
  conditional require call; a parenthesized conditional argument such as
  `require('x' if cond)` remains a non-static skip.

## Resolution rules (F16 M3-LG-009..023, M3-LG-038..039; M3-GAP-002)

`Resolver.Resolve`/`ResolveRequire` resolve a folded path against the exact-case
F06-indexed game-root key set only; they never read the filesystem or
case-fold host paths.

- **Bases:** `require` resolves game-root-relative (`M3-LG-009`/`M3-LG-010`).
  `require_relative` resolves from the containing file's directory; an empty
  context-free source falls back to `app/main.rb` (`app/` base) per
  `M3-LG-022`. No `$LOAD_PATH`, gem, `data/` overlay, or multi-root search
  exists (`M3-LG-009`, `M3-LG-023`).
- **Lexical normalization:** `.`/`..` segments are cleaned lexically; `..`
  escaping the game root yields `out-of-root`. Absolute POSIX paths, drive
  paths, UNC paths, and `~` paths yield `absolute`. Backslash separators yield
  conservative `unsupported-target` (not host-normalized). NUL/control/invalid
  path characters are rejected. No symlink traversal or out-of-scope reads.
- **Extension algorithm (`M3-LG-012`..`M3-LG-015`):** for non-`.hlsl` paths,
  candidate-b is unchanged when ending `.rb`, all `.rbc` substrings replaced by
  `.rb` when ending `.rbc`, else input + `.rb`; candidate-c is candidate-b +
  `c`. Candidate-c (`.rbc`) wins when indexed, else candidate-b (`.rb`).
  Selected `.rbc` status is `compiled-target` and is never source-parsed;
  selected `.rb` status is `resolved`. No other suffix search exists.
  Examples: `app/foo` with both -> `app/foo.rbc`; `lib/x.js` ->
  `lib/x.js.rb`/`lib/x.js.rbc`; `x.rbc/y.rbc` -> `x.rb/y.rb` + `x.rb/y.rbc`.
- **HLSL (`M3-LG-017`):** paths ending `.hlsl` are `unsupported-target` with
  `ShaderTarget=true`, candidates `[exact-cleaned-path]`, and no Ruby target/edge;
  shader resolution belongs to F33/F34/F36.
- **Missing targets (`M3-LG-018`, `M3-LG-038`):** `missing-target` with both
  candidate paths, no target `FileID`, and **status-only** behavior (no edge, no
  default hard error/diagnostic). Queryable via `MissingTargetCalls()` /
  `UnresolvedCalls()` / `CallsByTargetStatus`.
- Statuses: `resolved`, `compiled-target`, `missing-target`, `out-of-root`,
  `absolute`, `unsupported-target`, `unknown`; each `Resolution` carries
  `RawPath`, `Base`, `JoinedPath`, `CanonicalPath`, `Candidates`, target
  `FileID`/role/language (when selected), `Reason`, and F16 fact `Provenance`.
  Outcome claims trace to `docs/research/m3/load-graph-facts.md` and open gaps
  `M3-GAP-001..006` remain conservative/deferred.

## Edges, root contexts, and reachability (F16 M3-LG-024..030, M3-LG-040)

Resolved static calls with a Ruby/compiled target produce `Edge`s:

| Classification | Rule |
|---|---|
| `confirmed-boot` | Call is unconditional and its source is confirmed reachable from the selected boot root through unconditional confirmed edges. `RootContext="boot"`. |
| `confirmed-explicit-test` | Call is unconditional and its source is confirmed reachable from one caller-supplied explicit-test root through that root's unconditional confirmed edges. `RootContext="explicit-test:<target-path>"`. Independent of and never contributing to boot reachability. |
| `conditional-candidate` | Call has a conditional enclosing context (`ContextReasons` non-empty), or is unconditional in a source not reachable from any active root (`Reason="source-not-root-reachable"`). `RootContexts` lists active roots where the source is reachable; never counted as guaranteed reachability. |

- Conditional candidates from cycles/back-edges never become confirmed. Cycles
  are ordinary edges; reachability traversal uses visited sets (no infinite
  traversal, no runtime load-order/load-once/return-value simulation:
  `M3-LG-034..036`, `M3-GAP-001`, `M3-GAP-006`). Duplicate call sites remain
  distinct calls/edges while reachable sets dedupe deterministically.
- Unresolved/missing/unknown calls create no edges; unknown calls create no
  target record. Missing statuses are queryable for a possible future opt-in
  rule only; F18 emits no diagnostics.
- Reachable sets: `BootReachable()` (selected boot root + confirmed boot edges
  only), `ExplicitTestReachable(root)` per explicit-test root, and
  `CombinedReachable()` (optional union; boot remains separate).
  Conditional-special/auto-test/ordinary files are still complete per-file
  analysis targets.
- `Reachability(fileID)` distinguishes `reachable` (with `BootReachable` and
  `ExplicitRoots`), `conditional-candidate`, `not-reachable`, `unknown`
  (malformed/invalid-utf-8/limit/read-error/no-game-root), `unindexed`, and
  `not-applicable` (non-Ruby). Conditional candidates and unknown/partial parse
  results are never reported as guaranteed reachability.

## Snapshots, updates, limits, cancellation

- `Build(ctx, fsys, workspaceSnapshot, opts)` builds per-game-root immutable
  `LoadGraph`s from an F06 snapshot; `BuildWorkspace` uses F06
  `BuildSnapshot`; `BuildSingleFile` produces an explicit `single-file`
  no-game-root graph. Workspace-fallback/single-file graphs preserve file
  roles but have no invented calls/edges/boot reachability
  (`NoGameRoot()=true`, `ParseNotIndexedNoRoot` for Ruby sources).
- `Snapshot` exposes immutable graphs in sorted root order,
  `GraphForRoot`, `GraphForPath` (most specific/nested root), aggregate
  `Limits`, `Partial`, `Coverage`, `Revision`, `WorkspaceRevision`, and
  `GameRoots`. Multi-root/nested roots are isolated: each graph's nodes/edges/
  IDs use its own F06 scope, and files belonging to strictly nested game roots
  are excluded from the parent graph.
- `Manager` consumes F06 snapshots/events without duplicating discovery or
  watching: `Build`, `Update(ctx, ws, events)` (rebuilds only affected roots,
  reuses unchanged graph pointers, atomically swaps an immutable snapshot),
  `Rebuild`, and race-safe `Current`. File create/modify/delete/rename, root,
  config, and workspace events are handled deterministically; unknown/unmapped
  events conservatively dirty all roots. No persistent/disk cache is used.
- Limits (`Options.MaxFiles/MaxCalls/MaxEdges/MaxReachabilityDepth/
  MaxParseErrors`, plus M1 parser nesting/input/token limits) produce typed
  `LimitStatus{Kind,Limit,Observed,Phase}` entries, `Partial()=true`, and
  deterministic partial graphs—no silent truncation/panic. Kinds include
  `files`, `calls`, `edges`, `depth`, `parse-errors`, and `parse-limit`.
  `MaxFiles` caps represented nodes, `MaxCalls` caps stored call records,
  `MaxParseErrors` stops parsing further Ruby files with `skipped-limit`, and
  `MaxEdges` caps stored edge records (`partial` + `edges` limit); reachability
  traversal uses the accepted resolved call set deterministically.
- Cancellation is checked through builds/updates/parses, extraction,
  resolution, reachability, and edge construction and returns the context
  error promptly; canceled updates do not swap the previous snapshot.
  `Options.Context` is honored for builds/updates when the method context is
  `nil` or `context.Background()`; an explicit non-background method context
  takes precedence.
- All query methods return defensive copies and are safe for concurrent readers
  (`go test -race`). No host absolute paths are exposed on `FileNode`/edge IDs
  beyond canonical F06 `ScopeID`/`FileID` identity; raw/display paths are
  preserved as records only.

## Coverage, fixtures, fuzz, benchmarks, gates

- `LoadGraph.Coverage()` returns deterministic file/role/parse/call/target/
  edge/reachability/limit counts (all enum keys initialized) plus profile
  identity/confidence/exactness and partial/no-game-root flags.
- Synthetic MIT fixture tree: `testdata/fixtures/f18/` (`game-a` with nested
  root, `game-b` dual boot, `game-c` candidate missing boot; all roles,
  call forms, resolution statuses, cycles, BOM/CRLF, malformed, invalid UTF-8);
  `expectations.json` maps feature tags to expected roles/calls/edges/statuses/
  reachability/coverage. Golden summary:
  `testdata/goldens/f18/fixture-graph.json` (explicit `UPDATE_GOLDENS=1` only).
- Fuzz targets discovered by `fuzz-smoke`: `FuzzLoadGraph` (multi-file
  role/require/parse/resolution/graph invariants, determinism, limits,
  cancellation, explicit-root isolation) and `FuzzRequireResolve` (arbitrary
  path/callee/source inputs, canonical/status invariants).
- Benchmarks: `BenchmarkLoadGraphBuild1000Line`,
  `BenchmarkLoadGraphUpdate1000Line`, `BenchmarkRequireResolve` in
  `internal/loadgraph` with `ReportAllocs` and provisional local-dev baselines
  in `benchmarks/baselines.json` (5 samples, 20% ns/bytes/allocs policy).
  Representative ~1,000-line/13-file fixture builds ~3.8 ms and updates ~4.0 ms
  on the recorded local-dev baseline—well within the DESIGN §1.8 150 ms
  readiness envelope (baseline evidence, not a wall-clock unit assertion).
- No CLI/config/diagnostic/JSON/SARIF commands or schema changes are added.
  Required gates remain offline/SDK-free: `go test ./...`, `go test -race ./...`,
  `zilant-tool verify`/`verify-policy`, fixture/license policy, fuzz smoke, and
  benchmark baseline comparator tests.

## Consumer guide (F19/F27+/future LSP)

- **F19 semantic index/snapshots:** consume `Snapshot.GraphForPath/GraphForRoot`,
  `FileNode` roles/parse status, `Calls`/`CallsForFile`/`CallsAtSpan`,
  `Resolved` target IDs, and `Reachability` to join load facts with symbol/RBS/
  type indexes. Preserve all `.rb` nodes for symbol indexing even when not
  boot-reachable; use `BootReachable`/explicit roots only for reachability-
  dependent behavior. Use `Manager.Update` with F06 events for in-memory
  incremental updates; do not duplicate discovery/watching.
- **F27/F28 lint rules:** use `FilesByRole`, `BootReachable`,
  `ExplicitTestReachable`, `CombinedReachable`, `Reachability(id)`,
  `ConditionalCandidates` (with `Reason`/`ContextReasons`/`RootContexts`), and
  `MissingTargetCalls`/`UnresolvedCalls`. Emit no diagnostic unless the
  underlying fact is definitive; unknown/conditional/missing statuses remain
  API data and silent. Missing-target lint requires a future approved rule.
- **Providers/F32–F36:** consume role/load facts through these queries and
  F17 metadata APIs; `.hlsl` requires are exposed as separate shader-target
  statuses, not Ruby load edges. No provider behavior is implemented in F18.
- **Future LSP/F20+:** consume immutable F19 snapshots built on these queries;
  F18 itself exposes no LSP/stdio/server behavior.

## F16 load-graph gap fold-in

| Gap | F18 conservative implementation |
|---|---|
| M3-GAP-001 (native reload/duplicate/cycle/return semantics open) | Static call graph only; cycles/duplicates retained as ordinary calls/edges, reachable sets deduped; no runtime reload/load-once/return simulation. |
| M3-GAP-002 (native path/case/backslash/absolute/symlink behavior open) | Exact-case F06 canonical keys, lexical `.`/`..`; backslash/absolute/out-of-root statuses; no host case folding/symlink traversal/outside reads. |
| M3-GAP-003 (require overrides/receivers open) | Only implicit/`self`/literal `$gtk` forms; all other receivers/delegation skipped with no edge/diagnostic. |
| M3-GAP-004 (auto-test recursion/timing open) | `auto-discovered-test` role indexable; never boot root; explicit-test roots only from caller metadata. |
| M3-GAP-005 (special-file triggers open) | `conditional-special` role indexable; never assumed boot-loaded; no unloaded/unused diagnostics. |
| M3-GAP-006 (dual boot/--test timing open) | `.rbc` preferred when both boot entries exist, dual-presence status; `.rbc` never parsed; explicit-test roots independent; no runtime tick/quit simulation. |
