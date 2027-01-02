# F18 — File Roles, Static Require Resolution, and Load Graph

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis/formatting layer (workspace/load-graph foundation)
- **Type:** Analysis foundation (file-role classification per DESIGN §3.6, static `require`/`require_relative` extraction/resolution, confirmed/conditional-candidate load graph and reachability APIs,
  snapshots/events integration, synthetic fixtures/fuzz/goldens/benchmarks)
- **Design references:** `docs/DESIGN.md` §§1.8, 2.4, 3.6, 5.5, 7.2, 7.6–7.7
- **Inputs:** M3 planning decisions M3-D1–M3-D22; F16 fact-pin artifacts captured in `docs/research/m3/load-graph-facts.md`, `provider-facts.md`, `gap-register.md`, and `source-manifest.yaml`
  (fold-in 2027-01-01; open load-graph gaps M3-GAP-001..006 remain deferred/conservative); F01 layout/loading facts/decisions (`docs/research/f01/04-layout-and-loading.md`, `03-language-and-parser.md`,
  F01-LAY-11..13, F01-LANG-10/11); F05/F17 layout/file-role/language metadata and query contracts; F06 discovery, FileRecords/roles, canonical `ScopeID`/`FileID`, workspace snapshots, change events,
  layout exclusions, symlink/case/path safety, shared matchers; F07 resolved engine profile/version-sensitive context; F08–F12 M1 parser AST/CST/comments/spans/limits/cancellation/quality gates;
  F04 config scope inputs via F06/F07; F13–F15 relevant models for consumers.
- **Consumers:** F19 workspace semantic index/snapshots (roles, load graph, reachability joins), F27–F28 lint engine/rules requiring file roles/reachability, F32/F33/F35 where source/role/workspace
  facts apply, F20+ future LSP (through F19/query APIs), M3 traceability/release docs.

## 1. Purpose

Define and implement Milestone 3 **file-role classification** and the **static Ruby load graph**: exact DESIGN §3.6 roles, extraction of static `require`/`require_relative` calls from M1 parser
results, literal/simple deterministic constant-folded path resolution per F16-pinned DragonRuby semantics, confirmed boot-unconditional edges versus conditional candidate edges, unknown/dynamic
silence, unresolved-target status without default errors, and canonical reachability queries.

F18 is static analysis infrastructure only. It does not parse Ruby independently, build the semantic symbol/type index (F19), run lint rules or emit diagnostics (F27+), execute/simulate DragonRuby or
project code, curate metadata (F17), or implement config/asset/HLSL/formatter/LSP features.

## 2. Locked inputs and constraints

- **File roles exactly per DESIGN §3.6/M3-D9:** `boot-entry` = `app/main.rb`/`app/main.rbc` (guaranteed entry and game-root marker; `.rbc` is a compiled-entry marker, never parsed as Ruby source);
  `conditional-special` = `app/repl.rb`, `repl.rb`, `app/tests.rb`, `app/test.rb`, `app/stdin.rb`; `auto-discovered-test` = `tests/**/*tests.rb`; `explicit-test` = contextual role for runtime-argument
  test targets supplied via API/consumer (never inferred as boot-loaded); `ordinary` = all other `.rb` files (loaded only via confirmed `require`/`require_relative`). Non-Ruby F06 roles (`rbs`,
  `hlsl`, `config`, assets/data, native-extension, unknown, etc.) remain F06 roles and do not become Ruby load-graph nodes. F18 does not duplicate F06 path matching, exclusions, case rules, or
  canonical IDs.
- **All `.rb` files indexed; reachability rules use only confirmed data:** all `.rb` files under the game root are indexed for symbols/types by F19 (F18 exposes roles/graph for all discovered/in-scope
  files), but reachability uses only the boot entry, confirmed static require edges, and explicit test entries. Conditional/console/test files are analyzed normally when opened/inspected but never
  assumed boot-loaded. Do not emit unused/unloaded/undefined-name diagnostics or make reachability assumptions based on conditional-file presence; timing/open-detail facts come only from F16 pins.
- **Static paths only, unknown silent (M3-D9/F16 fold-in):** extract only static `require`/`require_relative` calls in recognized receiver forms (no explicit receiver, explicit `self`, or literal
  `$gtk`; `Kernel.require`/`Object.require`/arbitrary receivers/delegation/wrappers are not confirmed by the OSS runtime) with exactly one positional argument whose path is a non-interpolated
  string literal or parenthesized deterministic `+` concatenation of such literals. Static calls inside conditionals/methods/loops/blocks/rescue/ensure are recorded as conditional candidate edges,
  not guaranteed boot edges. Interpolated/percent/heredoc strings, variables/constants that cannot fold safely, `File.join`/`__dir__`/method calls, splats, computed paths, dynamic calls, and
  unresolved folded constants are unknown: produce no edge and no diagnostic (coverage counters may record skipped-unknown counts for audit, never per-call diagnostics). Never evaluate arbitrary
  Ruby/constants at runtime or guess a target.
- **Confirmed edges and root contexts:** confirmed boot edges are created only for statically resolved calls in boot-unconditional positions from a source already confirmed reachable through
  boot-unconditional confirmed edges from the boot entry, exactly as pinned by F16/DESIGN §3.6. Explicit-test entries are independent roots: statically resolved calls in test-root-unconditional
  positions from a source confirmed reachable from an explicit-test entry through that root context produce confirmed explicit-test edges, which never contribute to boot reachability. Static calls
  inside conditions/methods/loops/blocks or from sources not confirmed reachable from the applicable active root context are conditional candidate edges.
- **Pinned search/load semantics (F16 fold-in):** OSS runtime has no Ruby `$LOAD_PATH`, gem, or multiple-root search. `require` resolves the raw game-root-relative path; `require_relative`
  resolves relative to the containing file directory (runtime fallback `app/main.rb` only when the require stack is empty; F18 uses the containing file for static analysis). For non-`.hlsl` inputs the
  runtime derives candidate-b as: unchanged for `.rb`; all `.rbc` substrings replaced with `.rb` for an input ending `.rbc`; otherwise input + `.rb`; candidate-c is candidate-b + `c`. If candidate-c
  exists it is selected (`compiled-target`, `.rbc` preferred over `.rb`); otherwise candidate-b (`resolved`); no other suffix/extensions search exists. `.hlsl` inputs use the exact raw path and are
  shader compile targets, not Ruby load-graph edges. `.rbc` is never source-parsed; `.rb` runtime syntax validation is not duplicated statically; missing target is status-only. Native
  reload/require-stack/override details remain M3-GAP-001..006 and are never simulated; F18 must not import generic CRuby/MRI load-path behavior or samples as authority.
- **Resolution basis/canonical IDs:** `require` resolves game-root-relative; `require_relative` resolves relative to the containing file per DESIGN §7.2/F16 fold-in, then canonicalizes against the F06
  game root. All nodes/edges/results use F06 canonical `ScopeID`/`FileID` exact-case `/` paths; raw source/display paths preserved for diagnostics/edits; no host case folding, symlink
  resolution/traversal outside F06 rules, or `..`/absolute escape from scope. Out-of-root/absolute/unsupported/compiled targets get explicit statuses; `.hlsl` requires are non-Ruby/separate; F18 never
  reads outside F06-validated scope.
- **Missing confirmed static targets:** a statically resolved local target that is missing/unindexed yields an exposed unresolved/missing-target status on the call/edge record (no default hard
  error/diagnostic in F18). A possible future opt-in lint rule requires its own approved requirement/fact-pinning; F18 does not emit it.
- **Profile/version awareness:** consume F07 `ResolvedEngine` profile/confidence when F16 facts are profile/version-dependent; never parse target versions ad hoc. Use exact-profile rules only for
  exact profile confidence; unknown/fallback/non-exact profiles use the conservative common behavior pinned by F16, with version-sensitive differences suppressed/unknown.
- **No new CLI behavior/diagnostics:** F18 exposes internal APIs/statuses/data only; no new commands, flags, providers, diagnostic codes, config keys, JSON/SARIF schema changes, or default CLI
  behavior. F27+/F19 consume APIs; diagnostics remain owned by their providers/rules. No runtime simulation of load order, no code execution/eval, no engine/SDK/runtime/project/network access.
- **Static/pure-Go/deterministic/bounded (M3-D19/M3-D20):** stdlib-first pure Go, no new dependencies/cgo/WASM/vendoring; offline required CI; immutable snapshots/concurrent-reader safety;
  deterministic ordering independent of readdir/map iteration; cancellation and safe limits with typed statuses; M1 parser/RBS/type/metadata contracts/goldens remain passing.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Load-graph model/API | Pure-Go internal package (e.g. `internal/loadgraph`) with immutable `LoadGraph`/snapshot, file-role records, require-call records, resolved target/status records, edges (`confirmed`/`conditional-candidate`, root context), reachability queries, coverage/status summary; canonical F06 IDs and deterministic ordering |
| File-role classifier integration | Consumes F06 FileRecords/layout metadata plus F07 profile and exposes DESIGN §3.6 roles exactly (`boot-entry`, `conditional-special`, `auto-discovered-test`, `explicit-test` via contextual API, `ordinary`), candidate/missing boot-entry status without false assumptions, non-Ruby roles preserved; no duplicate F06 discovery/classification |
| Static require extractor | M1 parser-hook-based extraction of recognized `require`/`require_relative` call shapes pinned by F16, literal/simple deterministic constant-folded path classification, call-site spans and enclosing-context classification (boot-unconditional vs conditional/method/loop/block/etc.), unknown/interpolated/splat/unresolved-fold skip records; additive M1 helper only if approved and no M1 regression |
| Resolver and target status | F16-pinned `require`/`require_relative` lookup with game-root/containing-file bases, search paths/suffix/extension/`.rb`/`.rbc` preference/load-stack rules; canonical exact-case game-root target lookup; statuses for resolved/missing/out-of-root/absolute/unsupported/compiled-target/unknown; no host case folding or out-of-scope reads |
| Reachability/query APIs | Boot-root and explicit-test-root graph queries returning confirmed-reachable files, conditional candidate edges/files (with reasons), explicit test entries, role/root status, unresolved/missing target status; conditional candidates never counted as guaranteed reachability; no diagnostics |
| Snapshot/change integration | Per-game-root immutable graph snapshots built from F06 inventories/snapshots and rebuild/update hooks from F06 file/root/config/workspace change events; multi-root/nested isolation; cancellation/limits; no persistent cache; F19 consumption interfaces |
| Coverage/tests/fixtures/gates | Deterministic role/graph/status coverage report/API; synthetic MIT `testdata/fixtures/f18/` multi-file game fixtures + manifest/expectations; unit/golden/property/race/limits/cancellation/cross-platform tests; `FuzzLoadGraph`/`FuzzRequireResolve`; benchmarks/baselines per M3-D20; docs/consumer guide/traceability support |

## 4. Functional requirements

### F18-R1 Scope, ownership, layering, and F16 prerequisite boundary

- F18 owns file-role mapping per DESIGN §3.6, static require-call extraction over M1 parser hooks, F16-pinned path resolution/statuses, edge classification/reachability, load-graph snapshots/queries,
  and F18 tests/fixtures/docs.
- F18 does **not** own discovery/canonical IDs/snapshots/events (F06), Ruby parsing/AST/encoding/diagnostics/limits (F08–F12), metadata schema/curation (F05/F17), RBS/type checking (F13–F15), semantic
  symbol/reference index (F19), lint rules/diagnostics/fixes (F27–F28), formatter/style (F29–F31/F36), runtime config/asset/HLSL providers (F32–F36), engine/SDK discovery/resolution (F07), or LSP
  protocol (M4).
- Dependency direction: M1 parser/workspace/metadata/engine types → load graph; F19 and consumers import load-graph read APIs; no CLI/LSP/UI imports in the package; no global mutable state/cache; no
  duplicated F06 path/discovery logic. F18 implementation consumes folded F16 `load-graph-facts.md`; approved F18 requirements remain the baseline and fact-driven changes are recorded as reviewed
  amendments. Exact search/suffix/extension/call-form details are not invented before that fold-in.
- **Acceptance:** boundary/API/docs tests prove F06/F07/M1/meta/F17 consumption and F19/rule consumer hooks; no symbol/index/lint/diagnostic/CLI/LSP feature code in F18; no M1/F13–F15
  schema/golden/API regressions; F16 fold-in is recorded as prerequisite evidence before implementation sign-off.

### F18-R2 File-role classification per DESIGN §3.6 and F06 integration

- Map each in-scope F06 FileRecord to Ruby load-graph role statuses exactly: `boot-entry` (`app/main.rb`/`app/main.rbc`; `.rbc` never source-parsed), `conditional-special` (`app/repl.rb`, `repl.rb`,
  `app/tests.rb`, `app/test.rb`, `app/stdin.rb`), `auto-discovered-test` (`tests/**/*tests.rb`), `explicit-test` (only via caller-supplied runtime test targets/metadata API; never inferred from
  filenames/flags as boot-loaded), and `ordinary` (other `.rb`). Preserve non-Ruby roles/classifications from F06 without converting them to Ruby nodes. If both `app/main.rb`/`.rbc` exist or a game
  root is candidate/missing boot entry, expose explicit status per F06/F16 without inventing load edges or diagnostics; confirmed game roots only use verified markers.
- Consume F05/F17 layout/file-role metadata and F06 context (exclusions, config-scope inventory, symlink/case rules); no parallel discovery/path matching. All discovered non-excluded `.rb` files are
  represented/indexable for F19 regardless of role; roles never imply unloaded/unused diagnostics. Conditional-special/auto-discovered-test/explicit-test files are analyzed when targeted/opened but
  not assumed boot-loaded; explicit-test entries are exposed as reachability roots through a typed API only.
- **Acceptance:** table/fixture tests cover every role/path/case variant, candidate/missing boot entry, `.rbc` marker non-parsing, explicit-test contextual injection vs filename inference, non-Ruby
  roles preserved, config excludes/include/symlink behavior inherited from F06, all `.rb` represented, no role-based diagnostics/unloaded assumptions; no duplicate F06 matching.

### F18-R3 Static require extraction over M1 parser hooks

- Consume M1 parser results/AST/CST/comments/spans (and only approved additive M1 helper hooks preserving all M1 gates if needed; no independent Ruby lexer/parser, no regex/line-only scan as
  authority). Extract recognized static `require`/`require_relative` call shapes pinned by F16 fold-in: callee `require`/`require_relative`, receiver absent/implicit, `self`, or literal `$gtk`; exactly
  one positional argument; path expression non-interpolated single/double-quoted string literal or parenthesized deterministic `+` concatenation of such literals. Record canonical source file ID, call
  span, callee kind, argument expression form, context classification, and extraction status. Skip `Kernel.require`/`Object.require`/arbitrary receivers, wrapper/delegation calls, zero/multi-arg,
  splat/keyword args, percent/heredoc/interpolated strings, variables/constants, `File.join`/`__dir__`/method calls, computed paths, and unresolved folded values with **no edge and no diagnostic**
  (audit coverage counts only). Do not evaluate Ruby/eval/arbitrary constants, execute code, or infer paths from comments/samples. Extraction must be deterministic/linear/bounded and respect M1 parse
  recovery/partial parse results best-effort without cascading errors; malformed/invalid-UTF-8 Ruby follows M1 provider-`syntax` handling and contributes no speculative require edges.
- **Acceptance:** synthetic fixtures/tests cover literal/folded/unknown forms, recognized/disallowed call shapes/receivers per F16, interpolation/splats/unresolved constants, partial/malformed parse
  best-effort, no-eval/no-parser duplication; spans/IDs/contexts exact; M1 result/schema/goldens unchanged; deterministic/fuzz-safe extraction.

### F18-R4 Static path resolution and target statuses (F16-pinned)

- Resolve statically extracted paths using the F16-pinned DragonRuby `require`/`require_relative` rules: game-root base for `require`; containing-file directory for `require_relative` (not the runtime
  stack simulation; fallback `app/main.rb` only for context-free resolution); no load-path/gem/multiple-root search; non-`.hlsl` extension algorithm (candidate-b unchanged for `.rb`, `.rbc`→`.rb`
  replacing all `.rbc` substrings for `.rbc` input, otherwise append `.rb`; candidate-c = candidate-b + `c`); `.rbc` preferred when present else `.rb`; no other suffix search; `.hlsl` raw exact path is
  a separate shader target not a Ruby edge; `.rbc` is `compiled-target` and never source-parsed; missing target is status-only. Perform resolution against F06-indexed canonical game-root entries
  (exact-case keys independent of host filesystem case; lexical `.`/`..` normalization; no host case folding, symlink traversal, or filesystem reads outside F06 scope). Record raw source path,
  decoded/canonical path key, candidates, resolved target F06 FileID/role and status (`resolved`, `missing-target`, `out-of-root`, `absolute`, `unsupported-target`, `compiled-target`, `unknown` as
  applicable) plus reason/provenance; native path normalization/case/backslash/absolute behaviors stay conservative per M3-GAP-002.
- A statically resolved local target that is missing/unindexed gets only an exposed status/record; **no default hard error/diagnostic** is emitted. Missing-target status must be queryable for a
  possible future opt-in rule after separate fact-pinning; F18 neither emits diagnostics nor implements that rule. Unknown/dynamic expressions produce no edge/target record/diagnostic.
- Consume F07 `ResolvedEngine` context where load/search rules vary by profile/version; use only exact-profile-sensitive differences pinned by F16 and suppress version-sensitive guesses on
  fallback/unknown profiles. No ad-hoc target version parsing or SDK access.
- **Acceptance:** fixtures/tests cover every pinned resolution case/search path/suffix/extension/`.rb`-vs-`.rbc`/relative/base/path/case/out-of-root/absolute/missing/compiled/unsupported/unknown
  outcome, exact-case independent of host FS, no out-of-scope reads/symlink traversal, F07 profile selection/exactness behavior, no default missing-target diagnostic, deterministic statuses; all
  resolution claims trace to folded F16 facts.

### F18-R5 Edge classification, reachability, and consumer semantics

- Represent static call outcomes as graph edges/records with source/target canonical F06 IDs (where resolved), call-site span, path expression/status, and classification:
  - **confirmed boot edge:** statically resolved call in a boot-unconditional position from a source confirmed reachable from the boot entry through boot-unconditional confirmed edges; traversal
    yields guaranteed boot-reachable files only. Boot-unconditional means unconditionally evaluated during file load: direct top-level/class/module body expressions (and unconditional subexpressions)
    with no enclosing conditional, short-circuit, loop, method/lambda/block, or rescue/ensure context; calls inside explicit-test roots follow the same rule in their own root context.
  - **confirmed explicit-test edge:** statically resolved call in an explicit-test-root-unconditional position from a source confirmed reachable from a caller-supplied explicit-test entry through
    that root context; traversal yields explicit-test-reachable files for that root only and never contributes to boot reachability.
  - **conditional candidate edge:** statically resolved call inside a conditional/method/loop/block/rescue/ensure/other conditional context per F16, or from a source not confirmed reachable from the
    applicable active root context (boot or explicit-test), or otherwise not qualifying as a root-confirmed edge. Never counted as guaranteed boot or explicit-test reachability; expose
    reason/context and source-root context.
  - **explicit-test root:** caller-supplied explicit-test targets/entries (including runtime `--test`/`--eval` paths supplied as metadata) are independent reachability roots per DESIGN §3.6 (never
    inferred from filenames or boot flags); reachability queries compute boot and explicit-test root contexts separately and may optionally union them for test-oriented consumers while keeping boot
    reachability separate. Conditional candidates never become confirmed via cycles/back-edges or heuristic ordering.
  - **special/auto-test roles:** `app/repl.rb`, `repl.rb`, `app/tests.rb`, `app/test.rb`, `app/stdin.rb` are hotload/conditional special files, not automatic boot edges; `tests/**/*tests.rb` are
    auto-discovered tests that load only after game ready in dev/non-production, not boot edges; only `app/main.rb`/`app/main.rbc` is the boot entry (with `.rbc` preferred when both exist by require
    resolution). No runtime load-order/hotload/auto-test simulation is performed.
  - Unknown/dynamic calls produce no edge; unresolved/missing-target calls expose status records without edges/diagnostics. Duplicate/load-order semantics are not simulated; graph records reflect
    static calls only per F16 fold-in, gaps M3-GAP-001..006.
- Provide deterministic query APIs: by file ID/role, by call site, confirmed reachable set per boot root and per explicit-test root (plus optional combined boot+explicit-test query), conditional
  candidates with reasons, unresolved/missing statuses, role/root status; distinguish `not reachable` from `unknown/conditional/unindexed`. Reachability-dependent rules can query only boot entry
  + confirmed boot edges + explicit test entries with their explicit-test-root confirmed edges; boot reachability never includes explicit-test roots. Conditional/special/test files are still fully
  available for per-file analysis.
- **Acceptance:** fixture tests cover boot-unconditional chains, nested conditional/method/loop/block calls, conditional-special/ordinary/test roots, cycles/duplicates, explicit-test roots with
  unconditional helper requires and conditional/nested calls, missing/unresolved/unknown calls, multiple boot candidates/missing entry; property tests prove confirmed boot edges only satisfy the
  boot-unconditional rule, confirmed explicit-test edges never affect boot reachability, conditional candidates are never guaranteed, unknown calls create no edge/diagnostic, and reachability is
  deterministic/order-independent; no runtime load simulation/execution.

### F18-R6 Immutable snapshots, F06 event integration, limits, and cancellation

- Build immutable per-game-root `LoadGraph` snapshots from F06 workspace inventory/FileRecords/canonical IDs and M1 parse results; snapshots include roles, calls, edges, target statuses, reachability,
  coverage/status metadata, and profile/scope provenance. Multi-root/nested game roots are isolated with no cross-root edges/IDs/leakage; workspace-fallback/single-file contexts expose explicit
  no-game-root/partial status without invented project-wide graph.
- Expose deterministic rebuild/update hooks consuming F06 file/root/config/workspace change events/snapshots (create/modify/delete/rename/boot-marker/root changes) so F19/M4 can maintain in-memory
  graph state; no duplicate watcher/discovery, no persistent cache/disk writes. Cancellation returns promptly; finite internal limits (files/calls/edges/depth/nesting/parse errors) produce typed limit
  status/partial graph deterministically with no panic/silent truncation. Graph construction is pure except supplied source/parse inputs; concurrent readers safe; no global mutable state.
- **Acceptance:** fake-FS/F06 snapshot/event tests for build/rebuild updates/file create/modify/delete/rename/root changes/nested/multi-root/fallback/single-file isolation; equivalence incremental
  vs full rebuild where applicable; atomic immutable swap/concurrent-reader race; cancellation/limits/malformed input tests; no writes/network/SDK/process execution; F19 consumer integration mock
  consumes snapshot/graph APIs.

### F18-R7 No new CLI/diagnostics, security, determinism, and performance

- F18 adds no CLI commands/flags/providers/diagnostic codes/config keys/JSON/SARIF changes; missing-target/unknown statuses are API data, not diagnostics. F18 emits no lint/syntax/rbs/types
  diagnostics; invalid UTF-8/encoding remains shared M1 `syntax` behavior. Canonical F06 IDs exact-case `/` plus raw/display paths preserved; outputs sanitized/no host leakage/secrets/source dumps.
  Treat workspaces as untrusted: no execution/eval/project/engine/SDK/network, no symlink/out-of-root escapes, no writes, bounded memory/limits, error statuses typed and deterministic.
- Determinism/portability: ordering independent of map/readdir/platform case; Windows/macOS/Linux path/separator/case handling inherited from F06; identical graphs/roles/statuses across platforms;
  race-safe concurrent reads; no timestamps/host paths/locale. Performance: linear/bounded extraction/resolution/reachability with indexed lookups (no quadratic scans); graph build/update benchmarks
  and baselines in existing `benchmarks/baselines.json` policy (ReportAllocs, ≥5 samples, 20% median ns/bytes/allocs policy, same-runner/Go provenance per M3-D20); validate representative
  ~1,000-line/multi-file project build/update within DESIGN §1.8 readiness (not a wall-clock unit assertion).
- **Acceptance:** CLI/config/diagnostic absence checks; no-execution/no-network/no-write/path-safety tests; deterministic cross-platform fixtures/race tests; limits/cancellation tests;
  benchmarks/baselines/provenance recorded and regression-gated under policy; DESIGN §1.8 performance evidence documented.

### F18-R8 Fixtures, fuzz, docs, and traceability/sign-off support

- Add original MIT synthetic fixtures under `testdata/fixtures/f18/` with flat `manifest.yaml`: multi-file game roots covering every role (`app/main.rb/.rbc`, specials, auto/explicit tests, ordinary),
  literal/folded/conditional/method/loop/block/interpolated/splat/unknown requires, `require_relative` bases, search/suffix/extension/`.rb`/`.rbc`/missing/out-of-root/case/separator cases from F16,
  nested/multiple roots, candidate/missing boot entry, explicit test entry, malformed/partial Ruby, BOM/CRLF/invalid UTF-8 handling via M1, limits/cancellation. Separate manifested JSON
  expectations/coverage map fixtures to feature tags/expected roles/calls/edges/statuses/reachability; all files manifested/licensed; no SDK content.
- Fuzz targets discovered by existing fuzz-smoke: `FuzzLoadGraph` (arbitrary Ruby-file sets/roles/require forms through M1+extraction/resolution/graph) and `FuzzRequireResolve` (arbitrary path
  expressions/candidates/status inputs), invariants: no panic/hang, bounded deterministic sorted results/canonical IDs/valid spans, unknown/dynamic no edge/no diagnostic, confirmed edges only
  boot-unconditional, no out-of-scope reads/traversal, limits/cancellation graceful, no mutable global state/cache; seeds from fixtures/EOL/BOM/deep/malformed cases; seed runs all platforms + 5s
  smoke on Linux amd64.
- Unit/golden/property/integration/race/cross-platform tests cover all R2–R7 contracts; deterministic graph/coverage/status goldens (stable shapes/IDs/spans, no host paths); no new PR OS
  jobs/SDK/network/Ruby. Document graph model/API, DESIGN §3.6 role table, F16-pinned resolution/search/extension rules/citations, confirmed vs conditional semantics/reachability, unknown/missing
  status behavior, snapshots/events/limits/cancellation, consumer guide for F19/F27+ and future LSP; update `docs/discovery.md`/`docs/ci.md`/`AGENTS.md`/traceability as required by M3-D22; record F16
  load-graph gap closure/fold-in.
- **Acceptance:** manifest/license/expectation/coverage validation; `FuzzLoadGraph`/`FuzzRequireResolve` seeds/invariants/5s smoke pass; goldens deterministic/updateable; benchmarks/baselines
  recorded; cross-platform/race/limits/no-SDK/no-network gates pass; docs/consumer contracts/traceability complete; user review/sign-off recorded.

## 5. Dependencies and interfaces

- **F16:** hard prerequisite fact-pin `docs/research/m3/load-graph-facts.md`/gap register captured and folded into F18 requirements/decisions by 2027-01-01 fold-in; approved F18 requirements remain
  the baseline; unresolved native/FFI/override/timing details are M3-GAP-001..006 and remain conservative/deferred.
- **F01/F02:** layout/loading/require/special-file facts/decisions (F01-LANG-10/11, F01-LAY-11..13), fixture/licensing/CI/offline/fuzz/benchmark policy and tooling conventions.
- **F03/F04:** target/scope/config discovery inputs via F06/F07; F04 effective config/excludes/symlink rules honored by F06 inventory; F18 adds no CLI/config behavior. F04 config-scope/profile context
  informs per-root isolation.
- **F05/F17:** layout/file-role/language metadata and profile/query data; F18 consumes metadata rather than duplicating role/exclusion facts; F17's callable/asset facts not reimplemented.
- **F06:** canonical `ScopeID`/`FileID`, discovery/inventory/roles/exclusions/symlinks/case/path safety, immutable snapshots/events; F18 consumes these and never re-implements
  traversal/matching/watching.
- **F07:** `ResolvedEngine` profile/version-sensitive context; F18 uses profile selection/confidence for pinned version-sensitive load facts without ad-hoc version parsing or SDK access.
- **F08–F12:** M1 parser AST/CST/comments/spans/recovery/limits/cancellation/encoding/diagnostics/quality gates; F18 consumes M1 parse results/hooks only, preserving all M1 contracts and never
  duplicating the Ruby parser.
- **F13–F15:** RBS/inline/type/env models align consumer keys; F18 does not parse RBS or build type/semantic indexes; F19 joins F18 graph with these.
- **F19/F27–F28/F20+:** F19 consumes graph snapshots/query APIs for semantic index/joins; F27/F28 rules use roles/reachability/status APIs through declared analysis contexts without duplicating
  load-graph logic; future LSP consumes through F19/immutable query contracts.
- **F18 does not preempt:** metadata curation (F17), symbol/reference index/snapshots/incremental LSP mechanisms (F19/M4), lint rules/engine/diagnostics (F27–F28),
  formatter/style/RBS/HLSL/config/asset behavior (F29–F36), runtime load execution/simulation, persistent cache, or engine/SDK discovery.

## 6. Acceptance criteria

- Scope/ownership/layering/F16-prerequisite boundary implemented/tested; no independent Ruby parser/semantic index/rules/diagnostics/CLI/LSP/execution; M0–M2 parser/RBS/type/metadata/config
  contracts/goldens remain green.
- DESIGN §3.6 file roles implemented exactly for boot-entry, conditional-special, auto-discovered-test, explicit-test (contextual API only), ordinary; `.rbc` non-parsed marker; non-Ruby roles
  preserved; candidate/missing boot-entry status with no false assumptions; all `.rb` represented for indexing and no role-based unloaded/unused diagnostics.
- Static require extraction consumes M1 parser hooks, supports only F16-pinned call forms/literal/deterministic folded expressions, classifies contexts, and produces no edge/no diagnostic for
  unknown/interpolated/splat/unresolved-fold forms; partial/malformed/encoding handling delegates to M1.
- Resolution implements F16-pinned game-root/containing-file/search/suffix/extension/`.rb`/`.rbc`/load-stack/path/case/out-of-root/absolute semantics with canonical F06 exact-case IDs/target
  statuses; missing confirmed static local target is status-only with no default hard error; F07 profile confidence applied; no host case folding/symlink escape/out-of-scope read.
- Confirmed boot edges only for boot-unconditional static resolved calls from boot-confirmed sources; conditional/method/loop/block/non-boot calls are conditional candidate edges; explicit test
  entries are separate roots; reachability uses only boot entry + confirmed edges + explicit test entries; no runtime load simulation.
- Immutable per-game-root snapshots/queries/event-driven rebuild hooks integrate with F06, isolate multi/nested roots/fallback/single-file contexts, support cancellation/typed limits, and are
  race-safe/deterministic; no persistent cache/disk writes.
- No new CLI/diagnostics/config/schema behavior; security/read-only/no-execution/no-network/no-out-of-root tests pass; coverage/status reports deterministic.
- Synthetic MIT fixtures/manifest/expectations/license checks pass; `FuzzLoadGraph`/`FuzzRequireResolve` seeds/invariants/5s smoke pass; goldens/property/race/cross-platform/limits/cancellation tests
  pass; benchmarks/baselines under M3-D20 policy recorded; docs/consumer contracts/traceability/sign-off support complete; no SDK/network/execution in public CI.

## 7. Out of scope

- Semantic symbol table/references/RBS declarations/metadata/type joins/immutable workspace index/incremental LSP index updates (F19; F13–F15).
- Metadata curation/schema packs/coverage (F17); RBS/type parsing/checking (F13–F15); engine/SDK/workspace/config discovery (F04/F06/F07).
- Lint rules/engine/catalog/diagnostics/fixes/suppression/autofix (F27–F28), formatters/style spec (F29–F31/F36), runtime config/asset/HLSL providers (F32–F36), LSP
  protocol/server/completion/hover/go-to-definition (M4).
- Runtime `require` execution/simulation/load-order evaluation, dynamic/metaprogrammed path resolution, arbitrary Ruby evaluation, engine/project/SDK execution, network/telemetry, persistent on-disk
  caches, or new CLI/config/diagnostic/JSON/SARIF schema behavior.
- Guessing missing-target diagnostics/opt-in rule in F18, new dependencies/cgo/WASM/vendoring, SDK content copying, or breaking M0–M2 contracts.

## 8. Resolved planning decisions applied

| Decision | Application in F18 |
|---|---|
| M3-D1/D3 | F18 is a headless M3 foundation after F16/F17; exposes reusable immutable graph/query APIs for F19/rules/M4 without redesign. |
| M3-D2 | F18 consumes folded F16 load-graph facts/gap register before implementation; no uncaptured search/extension facts asserted. |
| M3-D9 | Primary decision: literal + deterministic constant-folded paths; boot-unconditional confirmed edges; conditional candidate edges; unknown silent; F16 pins search/suffix/load paths; role/reachability strictness; missing target status only; no runtime simulation. |
| M3-D10 | F18 supplies immutable per-game-root graph data/rebuild hooks consumed by F19 snapshots and in-memory M4 update architecture; no persistent cache. |
| M3-D12/D13 | F27+ rules consume roles/reachability/status through declared contexts; F18 emits no diagnostics/fixes and does not implement rule scheduling. |
| M3-D14/D15/D16–D18 | File-role/source facts support provider/HLSL/config context where applicable; F18 does not implement config/asset/HLSL behavior, edits, or probes. |
| M3-D19 | Stdlib-only pure-Go internal implementation; no new dependencies/cgo/WASM/network/execution. |
| M3-D20 | Synthetic MIT fixtures/manifest, deterministic goldens/property tests, fuzz targets (`FuzzLoadGraph`/`FuzzRequireResolve`), race/cancellation/limits/cross-platform/benchmarks/baselines under existing policy. |
| M3-D21 | Additive internal APIs; no new CLI/config/diagnostic/JSON/SARIF behavior; M0–M2 contracts/goldens preserved. |
| M3-D22 | Deterministic coverage/docs/consumer guide/traceability/sign-off artifacts with F16 gap fold-in references. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F18 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F18 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; F18 implementation (file-role integration, M1-based static require extraction/path folding, F16-pinned resolution/statuses, confirmed/conditional graph/reachability, immutable snapshots/update hooks/limits/cancellation, coverage/fixtures/golden/fuzz/benchmarks/docs) is captured on `feat/f18-load-graph`; PR #13 code review clean after round 3; user implementation sign-off recorded 2027-01-02; ready to merge after green CI; dependent F19+ implementation has not started. Evidence is tracked in `docs/requirements/milestone-3-traceability.md` and `docs/loadgraph.md`.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** `docs/research/m3/load-graph-facts.md` captured and folded into the call-form/folding, extension/preference, relative-base, boot/special/test timing, and duplicate/cycle pins above; open gaps M3-GAP-001..006 remain conservative/deferred and do not alter approved scope.
- **F16 fold-in status (RESEARCH vs DECIDED, F16-R7):** `RESEARCH` evidence is `docs/research/m3/load-graph-facts.md` (captured 2027-01-01); `DECIDED` are the concrete pins folded into R3–R5 above under approved F16-R7/M3-D2. Approved F18 scope and M3-D1–M3-D22 decisions are unchanged; unresolved details remain `M3-GAP-001..006` with conservative behavior in `gap-register.md`. Reviewer/sign-off provenance is recorded in `docs/requirements/milestone-3-traceability.md`.
