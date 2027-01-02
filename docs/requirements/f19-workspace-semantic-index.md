# F19 — Workspace Semantic Index, Snapshots, and Query Contracts

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis/formatting layer (workspace semantic index foundation)
- **Type:** Analysis/index foundation (shared immutable per-game-root semantic index/snapshot model, canonical qualified entity IDs, declarations/locations/references, static render-target symbol
  declarations/occurrences, load-graph/role and metadata/RBS/type joins, stable query contracts, in-memory incremental update interfaces, quality gates)
- **Design references:** `docs/DESIGN.md` §§1.8, 3.4–3.6, 4.1–4.2, 4.4–4.5, 4.8, 5.5, 7.2, 7.5–7.7
- **Inputs:** M3 planning decisions M3-D1–M3-D22; F16 fact-pin artifacts captured under `docs/research/m3/` (`metadata-contract-inventory.md`, `provider-facts.md`, `load-graph-facts.md`, `gap-register.md`,
  `source-manifest.yaml`; fold-in 2027-01-01, gaps M3-GAP-007..019 and formatter/load as applicable); F01 facts/decisions; F04 effective config/scope inputs through
  F06/F07; F05/F17 metadata schema/pack/overlay/query/gating APIs; F06 workspace discovery/FileRecords/canonical `ScopeID`/`FileID`/immutable snapshots/change events/isolation; F07 resolved engine
  profile/tier/version context; F08–F12 M1 parser AST/CST/comments/declarations/spans/encoding/diagnostics/limits; F13 RBS parser/declaration/inline extraction models; F14 `mruby-core-profile`
  availability/signature packs/joins; F15 immutable type environment/type model/checker joins; F18 file roles/static load graph/reachability snapshots.
- **Consumers:** F27/F28 lint engine/starter rules (project symbols, roles/reachability, definitions, joins, declared rule contexts), F32 config provider (workspace/scope/file/role facts as needed),
  F33 asset provider (canonical file/root/workspace indexing/joins as needed), F35 HLSL analyzer (workspace symbol/render-target contract links as needed), M4 F20–F26 LSP
  (completion/hover/signature/go-to-definition/references/rename/document symbols/diagnostics scheduling/workspace/config protocol), F03/F04 internal consumers via read APIs, M3 traceability/sign-off.
  F19 does not implement LSP protocol or CLI output.

## 1. Purpose

Define and implement Zilant’s shared **immutable per-game-root semantic index and snapshot model** for Milestone 3: symbols for classes, modules, methods, constants, RBS declarations, and static
render-target symbols created via `outputs[:name]`/`args.outputs[:name]`; canonical qualified entity IDs; declaration locations/references; joins to F17/F05 metadata, F13/F14
RBS/availability/signature data, F15 type environment/types, and F18 file roles/load graph; and stable internal query contracts consumed by lint providers and reusable directly by M4 LSP without
redesign.

F19 owns the semantic index/snapshot/query/incremental-update interfaces, including static render-target symbol extraction/indexing/query data consumed by F35/M4. It does not own parsing/RBS/type
checking (M1/F13–F15), metadata curation (F17), file roles/require resolution/load graph (F18), workspace discovery/events (F06), lint rules/diagnostics (F27+), formatter/HLSL/config/asset behavior
(F29–F36), CLI commands/output, or LSP transport/protocol/capabilities (M4).

## 2. Locked inputs and constraints

- **Architecture/caching (M3-D10):** one shared immutable `IndexSnapshot` per game root/scope per build, queried concurrently; no persistent on-disk cache in v1 (deferred unless benchmarks prove
  necessary and a separate invalidation/versioning design is approved). CLI builds a fresh snapshot per invocation and discards it after the run; M4 LSP updates the same snapshot/query interfaces in
  memory from F06 file/root/config/workspace change events. Query contracts are internal to Zilant (no public daemon/protocol/network service) but stable/documented for linter rules and M4 LSP. Exact
  internal package names/structs are reviewed in implementation PRs; public M0–M2 interfaces remain compatible.
- **Scope/isolation:** snapshots are strictly per game root and isolated across multiple/nested roots and workspace folders (DESIGN §4.1: no cross-game symbol/type/reference leakage).
  Workspace-fallback/single-file contexts get syntax + global/core/API intelligence only with explicit limited-context status, never assumed project-wide membership; nested roots resolve nearest
  game-root/config/profile context via F06/F07. Config/profile changes invalidate only affected roots/scopes.
- **Reference vs definition data:** index classes, modules, methods (instance/singleton/module-function forms as modeled), constants, aliases/attributes where statically declared, and RBS
  declarations (project `.rbs`, inline RBS, and available bundled/profile declarations) with canonical qualified entity IDs, exact source locations/spans, and references. Reopened classes/modules
  aggregate declarations with multiple locations (never overwrite/choose one). Ambiguous/dynamic definitions that cannot be resolved statically (e.g.,
  `define_method`/`class_eval`/`const_get`/metaprogramming/conditional dynamic names/unresolved namespaces) remain explicitly **unknown/ambiguous** and fall back to global API/core intelligence
  through joins—never guess a winner, fabricate a definition, or silently merge distinct entities. Exact declaration semantics/IDs align with F13/F14/F15/M1 models; F19 does not duplicate their
  parsers/checkers. Static DragonRuby render-target symbol declarations/occurrences from `outputs[:name]`/`args.outputs[:name]` are indexed as canonical per-game-root symbols with F06
  FileID/spans/provenance; dynamic/interpolated/non-symbol keys are skipped/unknown and never fabricated, duplicate symbols/occurrences are retained, and no engine built-in render-target symbols
  are invented. F19 owns this extraction/index/query surface; F35 consumes it for texture/render-target contracts and slot mapping.
- **All `.rb`/RBS indexed; reachability strict:** all in-scope `.rb` files are indexed for symbols/types/references regardless of F18 role; project `.rbs` files discovered by F04
  conventional/configured paths and inline extraction from M1/F13 participate. Reachability-dependent queries/rules use only F18 boot entry + confirmed boot edges + explicit test entries with
  explicit-test-root confirmed edges; boot reachability never includes explicit-test roots. Conditional/special/test files are not assumed boot-loaded and conditional candidate edges never imply
  guaranteed reachability. F19 consumes F18 roles/edges/statuses rather than recomputing them.
- **Metadata/RBS/type joins (no duplicated facts):** consume F17/F05 metadata read/query APIs for API entities/contracts/availability/tier/lifecycle/asset annotations/HLSL-config facts, F13/F14 RBS
  declaration/signature-pack/join/availability models (only `available` profile/signature declarations are semantically present; `absent`/`uncertain` remain unknown), and F15 immutable type
  environment/type model/joins for declared types and API/core intelligence. Never hardcode API facts, reparse RBS/Ruby, re-run type inference, or fabricate metadata/signature/availability results;
  preserve provenance/status/confidence from each source and distinguish local declarations from global fallback.
- **No type checking/rule diagnostics in F19:** F19 exposes symbols/declarations/references/locations/joins and resolved type/entity references from F15; it does not implement type
  inference/checking, lint rules, diagnostics, fixes, code actions, or formatting. Unknown/untyped/partial inputs are represented as unknown/partial and never as errors.
- **Immutable snapshots, concurrency, cancellation, stale results:** snapshots, query result values, and joined read models are immutable/read-only and safe for concurrent readers; no mutable globals.
  Build/incremental update supports context cancellation with prompt return and no torn/mixed snapshots (atomic swap/generation/revision). Query/incremental results carry snapshot revision/generation
  so callers (M4 LSP) can reject stale results when a newer snapshot supersedes them; contract for cancellation/stale-result rejection is explicit/documented/tested. Single-file syntax data is
  available immediately from parsing without waiting for background project indexing; project index builds/updates background/cancellable and never block editor request paths. Partial project
  knowledge is explicit (file/entity coverage/resolution statuses; not-yet-indexed vs absent vs unknown vs ambiguous).
- **Limits/memory/performance:** bounded memory/limits (files, total bytes, declarations/symbols, references, relations, nesting/depth, diagnostics, query result caps) with documented defaults after
  measurement; limit exceedance yields deterministic partial snapshots/typed `limit` status without panic/silent corruption/false definitive results. Deterministic ordering/output across runs/OS/map
  iteration/readdir; canonical F06 IDs/raw display paths; UTF-8/BOM/CRLF positions shared `diag.Range`; no host paths/timestamps/locale in artifacts/goldens. Pure-Go stdlib-first internal
  implementation, no new dependencies/cgo/WASM/vendoring (M3-D19); no execution/project/engine/SDK/runtime/network; no writes. Quality gates per M3-D20: synthetic MIT corpus, deterministic
  goldens/property tests, `FuzzIndex`, benchmarks/baselines (20% policy, same runner/Go provenance), race/determinism/cancellation/limits tests, API readiness for M4 LSP <200 ms startup/p95 <100 ms
  completion/hover/signature and DESIGN §1.8 ~1,000-line budgets (measurement evidence, not protocol implementation).
- **Compatibility:** internal query/snapshot APIs additive/versioned/documented for F27/F28/F32/F33/F35 and M4 without redesign; do not break M0–M2 parser/RBS/type/metadata/config/workspace
  contracts/goldens (M3-D21).

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Semantic model and canonical IDs | Pure-Go internal index package (e.g. `internal/index`) with immutable snapshot/file/symbol/declaration/location/reference/relation/join/query-result and render-target-symbol types; canonical qualified entity ID grammar/aliases (namespaces, `Owner#method`/`Owner.method`/module-function/constant/class/module/RBS declaration/alias/render-target handling), canonical F06 `ScopeID`/`FileID` locations, shared ranges, provenance/profile/root/role/status fields |
| Symbol/declaration/reference index | Indexed classes/modules/methods/constants/aliases/attributes, project/inline/bundled profile RBS declarations, and static render-target symbols created via `outputs[:name]`/`args.outputs[:name]`; reopened declarations aggregate multiple locations; references/definitions/usages/symbols-per-file/enclosing-scope/render-target lookups; ambiguous/dynamic/unknown statuses with explicit fallback global/API/core intelligence, no guessed winner/fabricated definition |
| Index builder/snapshots | Immutable per-game-root `IndexSnapshot` builder consuming F06 inventory/FileRecords/canonical IDs/F04 scope/config/F07 engine profile/F19 inputs + M1 parse results + F13 extraction/RBS + F14 profiles/signatures/joins + F15 environment/types + F17 metadata queries + F18 roles/load graph; deterministic fresh CLI build/discard; immediate single-file syntax summaries; partial/background indexing status/coverage/fingerprint/limits; isolation/multi-root/fallback/single-file handling; no persistent cache/disk/global state |
| Query contracts | Stable typed read-only query APIs for symbols/entity lookup by canonical ID/alias/name, definitions/declarations/locations, references, document/workspace symbols, enclosing scopes at range/position, render-target symbols by canonical name/declarations/occurrences/completion candidates, file summaries/roles/load-graph/reachability status, metadata/RBS/type/API-core joins, fallback intelligence, snapshot metadata/coverage/revision; result shapes include canonical IDs, locations (FileID + raw/display path + range), status/confidence/provenance, multiple locations, partial/unknown/not-yet-indexed distinctions; documented for F27/F28/F32/F33/F35 and M4 F20+ |
| Incremental update interfaces | Same snapshot/query contracts updated in memory from F06 file/root/config/workspace change events: cancellation tokens, revision/generation counters, stale-result rejection, atomic coherent snapshot swap, immediate single-file syntax updates, background project reindex, partial knowledge, affected-scope invalidation/rebuild hooks; no LSP protocol/transport/scheduling/watcher reimplementation and no persistent cache |
| Joins to metadata/RBS/types/load graph | Typed join/query projections linking indexed declarations/entities/references to F17/F05 API/contract/tier/lifecycle/availability/asset/HLSL/config IDs, F13/F14 RBS declarations/signature packs/availability/joins, F15 type environment/type references, and F18 roles/edges/reachability; source statuses/provenance preserved; available-only signature semantics; explicit fallback marker for global API/core intelligence |
| Tests/fixtures/goldens/fuzz/benchmarks/coverage | Synthetic MIT `testdata/fixtures/f19/` corpus + manifest/expectations/coverage; deterministic snapshot/query goldens (stable summaries/queries, no brittle internal dumps), property tests; `FuzzIndex`; race/determinism/cancellation/limits/stale-result/multi-root/encoding/malformed tests; benchmarks/baselines under M3-D20 including build/incremental/query/LSP-readiness evidence; docs/consumer guide/traceability support |

## 4. Functional requirements

### F19-R1 Scope, ownership, package layering, and non-goals boundary

- F19 owns the semantic index/snapshot model, canonical qualified entity IDs, declaration/location/reference storage, static render-target symbol extraction/indexing/query data, joins to
  F05/F17/F13–F15/F18 read models, query contracts, and in-memory incremental update interfaces. It does not implement discovery/watchers (F06), Ruby/RBS/HLSL parsing (M1/F13/F34), type
  inference/checking (F15/F35), metadata curation/generation (F17), file roles/require resolution/load graph (F18), lint rules/diagnostics/fixes (F27–F36 providers), formatters (F29–F31/F36), CLI
  commands/flags/output, LSP protocol/capabilities/request scheduling (M4), or persistence/cache.
- Package layering: shared syntax/diag/encoding/parser + RBS/inline/type environment/metadata/workspace/loadgraph read APIs → index package → rule/provider/M4 query consumers. Index packages must not
  import CLI/UI or LSP transport/protocol packages; consumers depend on published internal query interfaces/immutable result types; no import cycles/global state/caches; no parser/type-checker
  duplication. Internal API names/structs are documented and additive; exact package names reviewed in implementation PRs.
- **Acceptance:** boundary/import/API tests/docs prove F06/F04/F07/M1/F13–F15/F17/F18 consumption and consumer mocks for F27/F28/F32/F33/F35/M4; no
  parser/RBS/type-checker/metadata/load-graph/rule/diagnostic/LSP/CLI logic in F19; M0–M2 contracts/goldens untested regressions; no persistent cache/daemon or new dependencies.

### F19-R2 Symbol model, canonical qualified entity IDs, reopenings, and ambiguity

- Define immutable symbol/declaration/entity/location/reference models covering classes, modules, instance/class/module-function methods, constants, aliases, attributes/attribute-generated
  declarations where statically modeled, and RBS declarations (class/module/interface/type alias/constant/method/mixin/etc.) from project `.rbs`, Zilant Inline RBS v1 extraction, and available
  profile/signature layers. Canonicalize qualified entity IDs deterministically across namespaces/nesting, singleton vs instance vs module-function duality, aliases/resolution rules consistent with
  F13/F14/F15; preserve original source spelling, aliases, and provenance. Every location carries canonical F06 FileID, raw/display path, and shared exact range/span.
- Reopened classes/modules aggregate declarations and member/constant locations deterministically (multiple definition locations queryable) without losing per-file provenance or silently choosing a
  winner. Conflicting/ambiguous RBS/Ruby declarations retain F15/F13 diagnostics/status and aggregate best-effort without fabricating resolution. Dynamic/metaprogrammed/ambiguous definitions (e.g.,
  `define_method`, `eval`/`class_eval`/`instance_eval`, `const_get`, computed constant/method names, unresolved receivers/namespaces, conditional dynamic definitions) remain explicitly
  unknown/ambiguous; queries expose fallback global/core/API intelligence (from F14/F15/F17 joins) as a distinct fallback result, never a local definition guess. Unavailable/absent/uncertain
  RBS/profile entities are not fabricated as available declarations.
- References index deterministic definition/reference occurrences where statically identifiable from M1/F13/F15 models (usages, declarations, alias/mixin/require/type references as documented), with
  reference kind/span/enclosing scope/provenance; unresolved/dynamic references remain unknown and are not force-matched to guessed entities. Duplicate/reopened entities, aliases, and
  namespace/shadowing rules produce stable canonical results independent of file traversal order.
- Index static DragonRuby render-target symbol declarations/occurrences from M1 AST expressions `outputs[:name]` and `args.outputs[:name]` where the target key is a static symbol literal and the
  receiver shape is statically identifiable per F01/F16 facts (no name/content heuristics, execution, or runtime evaluation). Canonicalize per-game-root render-target symbols by symbol name; retain
  every static declaration/creation/access location with F06 FileID, shared range, and provenance; duplicate symbols/occurrences are allowed. Dynamic/interpolated/non-symbol keys are skipped/unknown
  and never fabricated; no engine built-in render-target symbols or implicit platform targets are invented. Expose definitions/locations/occurrences/completion candidates/status for F35 and M4;
  F35 owns texture/render-target contract diagnostics and shader-slot mapping consuming these queries.
- **Acceptance:** fixtures/tests cover every entity kind/nesting/singleton/module-function/alias/attribute/reopening/multi-location/conflict/unknown/dynamic/fallback case, static render-target
  declarations/occurrences/duplicate symbols/dynamic-skipped/non-symbol-skipped/no-builtins, canonical ID determinism/uniqueness/alias resolution, duplicate/ambiguous definitions never guessed,
  unavailable signatures excluded, references/spans/FileIDs exact, and order-independence; property tests verify round-trip/deterministic ID/location ordering and no mutation.

### F19-R3 Immutable per-game-root snapshots and deterministic fresh CLI build

- Build one immutable `IndexSnapshot` per game root/scope from supplied read inputs: F06 inventory/FileRecords/canonical IDs/scope/config mapping, F04 effective config/RBS paths via F06/F07, F07
  resolved engine profile/tier/confidence, F05/F17 metadata query data, F08–F12 M1 parse results, F13 RBS/inline extraction, F14 profile/signature/availability/joins, F15 immutable environment/type
  joins, and F18 roles/load graph/reachability. All in-scope `.rb`/project `.rbs` files (per F06/F04/F15 rules, all roles) are included; invalid UTF-8/invalid files contribute shared `syntax`
  diagnostics and no unreliable declarations; partial/malformed parse results contribute best-effort declarations with completeness/status provenance (no cascading fabricated symbols);
  `.rbc`/unsupported files are not parsed as Ruby/RBS source. Snapshot metadata records root/scope/config/profile/fingerprint/revision/coverage/limit status/provenance for consumers/tests (no host
  paths/timestamps).
- CLI integration builds a fresh snapshot per invocation/target scope and discards it when done; no persistent disk cache/index file/global registry. Multi-root/multi-game-root invocation builds
  isolated snapshots per distinct game/config scope, reuses one snapshot within that invocation for targeted files from the same scope, and never leaks symbols/types/references across roots.
  Single-file/workspace-fallback contexts expose syntax + global/core/API intelligence with explicit limited-context status and no invented project members; stdin/virtual contexts follow F03/F06 scope
  semantics.
- Immediate single-file syntax knowledge: indexing/query APIs can construct/update a per-file syntax/declaration summary synchronously from that file's M1/F13/F15 parse/extraction without waiting for
  full-project background indexing; full snapshot marks not-yet-indexed files/entities distinctly from absent/unknown. Builder is deterministic/idempotent and safe under cancellation; no wall-clock
  timeout; pure except supplied source/parsed data.
- **Acceptance:** synthetic multi-file/multi-root/nested/fallback/single-file fixture tests prove snapshot contents/isolation/determinism/idempotence, fresh CLI-build/discard/no-file-writes/no-cache,
  all-`.rb` inclusion and partial/encoding/malformed handling, canonical ordering independent of traversal/map order, immediate single-file availability vs partial project status, cancellation/limits
  typed statuses, and immutable concurrent reads (race detector). Snapshot build coverage reports match expected counts.

### F19-R4 Stable query contracts for lint/providers and M4 LSP

- Provide typed read-only query APIs on `IndexSnapshot` with deterministic, documented result shapes usable directly by F27/F28/F32/F33/F35 and M4 F20+ without redesign:
  - entity lookup by canonical qualified ID, canonical name, or alias; namespace/owner/member enumeration; symbol kind/status;
  - definitions/declarations (including multiple reopened locations) and references for an entity/location; document symbols per file; workspace symbol search with deterministic filtering/ordering/limits;
  - file summary/role/load-graph/reachability/boot/test-root status; enclosing scope/symbol resolution at a source position/range; local lexically scoped symbols/bindings metadata as exposed by M1/F15 models;
  - metadata/API/contract/availability/tier/lifecycle/asset/HLSL-config joins and RBS declaration/signature/availability/join lookups; F15 type environment/type reference lookups; explicit
    global/API/core fallback results for unknown/dynamic definitions;
  - render-target symbol queries: known static render-target names, declarations/creation/access locations, occurrences, completion candidates, static/dynamic-skipped/ambiguous status; never asset-path
    interpretation or shader-slot contract mapping (F35 owns those);
  - snapshot metadata/revision/coverage/limit status and capability/status flags for consumers/tests.
- Query results distinguish definitive local declarations, multiple reopenings, alias targets, `ambiguous`, `dynamic`/`unknown`, `unavailable/absent`, `not-indexed/partial`, `conditional/unreachable`,
  and `fallback-global` outcomes with status/confidence/provenance; never collapse unknown into absent or fabricate a single winner. Queries are side-effect-free, deterministic, read-only, safe on
  syntax-only/partial snapshots, and enforce result caps/deterministic ordering; unsupported/unknown queries return typed empty/unknown results, never panics. Query contracts are documented with
  examples for linter rules (F27/F28), providers (F32/F33/F35), and future M4 completion/hover/signature/go-to-definition/references/rename/document-symbols/diagnostics scheduling; no LSP
  types/protocol leak into core index package (adapters belong to M4).
- **Acceptance:** contract/unit/integration tests cover every query family/status transition/deterministic ordering/result cap/partial vs syntax-only snapshot/
  multi-location/reopened/alias/ambiguous/dynamic/fallback/join; consumer mock tests show F27/F28/F32/F33/F35 and M4 adapter-style callers can obtain needed data without re-parsing/re-indexing or
  reaching into private structs; query API race/concurrency/determinism tests pass; no protocol/LSP dependencies in core index.

### F19-R5 In-memory incremental updates, cancellation, stale-result rejection, and partial knowledge

- Keep the same snapshot/query interfaces for in-memory incremental updates from F06 file/root/config/workspace change events (create/modify/delete/rename, boot/special/config/marker changes,
  workspace-folder/root changes). Updates are memory-only: no disk cache; F06 owns watchers/polling/debounce and supplies events; F19 consumes event batches/snapshots and rebuilds affected file/
  scope/root contributions where safe or falls back to full root rebuild, preserving deterministic equivalence with fresh build for all materialized data (tested).
- Single-file syntax/declaration updates become visible immediately after the changed file's M1/F13/F15 parse/extraction without waiting for background project reindex; full project
  symbols/references/joins update via background/cancellable work or explicit `Update`/`Refresh` calls. During update, concurrent queries observe either old or new complete immutable snapshot (atomic
  swap), never a torn mixed view; in-flight results tagged with snapshot revision/generation. Provide documented cancellation token/context propagation and stale-result rejection mechanism (e.g.,
  expected revision/generation or result revision check) so M4 LSP can discard results from superseded snapshots; cancellation returns promptly without corrupting state. A failed/modified file parse
  or limit-exceeded file leaves other files' data coherent and marks the file's syntax/partial/limit status.
- Root/config/profile changes invalidate/rebuild only affected isolated scope(s) and never leak cross-root data; nested/multi-root updates remain independent; deleted files remove their
  definitions/references cleanly while preserving other reopenings; renamed files move locations/identities via F06 FileIDs. Update APIs do not implement LSP request scheduling/protocol, diagnostics
  publishing, or client sync; they expose the reusable state/cancellation/revision primitives M4 requires. No persistent cache; no cross-invocation state.
- **Acceptance:** event-sequence tests simulate F06 events (modify/create/delete/rename/root/config/profile changes, bursts/cancellation) against a live snapshot and prove equivalence to fresh
  rebuild, immediate single-file syntax visibility, coherent old-or-new concurrent reads (race detector), revision/stale-result rejection, prompt cancellation, partial/limit recovery, no cross-root
  leakage, no writes/cache; deterministic results independent of event/query concurrency ordering where semantics allow.

### F19-R6 Joins to metadata, RBS/profile, type environment, and load graph

- Implement typed joins on snapshot/query data:
  - **F05/F17 metadata:** API/entity canonical IDs/aliases, callable/hash/enum contracts, tier availability, deprecated/removed lifecycle, mRuby availability/absence, asset annotations, HLSL/config
    facts exposed through metadata query APIs; preserve status/confidence/provenance and never duplicate metadata tables or hand-code API facts. Metadata changes/profile selection apply per game
    root/F07-resolved profile; unknown/partial/uncertain values remain unknown to consumers.
  - **F13/F14 RBS/profile:** project/inline/bundled declaration/model/source locations; available-only core/DragonRuby signature pack declarations and joins; canonical ID/alias mapping between Ruby
    symbols, RBS declarations/members, metadata entities/contracts, and signature entries; absent/uncertain entities excluded from semantic declarations but representable as availability queries;
    no fabricated/CRuby-only signatures.
  - **F15 type environment/types:** expose immutable environment/type reference lookups/declared-type and symbol-to-type joins where F15 provides them; support conservative unknown/untyped fallback;
    do not re-run inference/typing or emit type diagnostics in F19; type-checker environment ownership/lifecycle remains F15, and M4/LSP consumers can query/reuse compatible immutable env/type
    data or rebuild through F15 APIs.
  - **F18 load graph/roles:** roles for every file, boot/explicit-test roots, root-context confirmed-reachable/conditional-candidate/unresolved/missing-target statuses and reachability-filtered queries;
    reachability-dependent rules use only boot entry + confirmed boot edges + explicit test entries with explicit-test-root confirmed edges; all `.rb` remain available for symbol/reference queries
    regardless of reachability.
- Join results are immutable/deterministic/provenance-bearing; unknown/missing join targets return explicit statuses (not guessed mappings); joins are cross-validated in tests against F17/F14 join IDs
  and F18 canonical FileIDs.
- **Acceptance:** integration tests with committed F17 metadata queries/F14 packs/F13/F15 fixtures and F18 graphs prove canonical ID/alias joins, multiple locations, available-only filtering,
  unknown/absent/partial/fallback statuses, source provenance, no duplicated metadata/RBS/type/load-graph parsing/facts, and consumer mock queries for API/core fallback/type/reachability; no
  hand-coded facts or fabricated joins; race/immutability tests pass.

### F19-R7 Limits, memory, determinism, security, and performance/readiness

- Define finite internal limits/defaults (file count/bytes, symbol/declaration/reference/relation/join counts, nesting/depth, diagnostics, query result caps, snapshot memory budget guidance)
  documented after measurement; limit exceedance produces deterministic partial snapshots/typed limit statuses without panics/silent corruption/false definitive results; cancellation checked in
  bounded loops and returns promptly; no wall-clock timeouts. Snapshot build does not mutate source/parsed inputs, write files, execute project/engine/SDK/Ruby/network, or read outside supplied
  F06-validated sources; untrusted/malformed inputs treated as data; errors sanitized with no source dumps/secrets/host leakage.
- Determinism/portability: identical snapshots/queries/coverage/goldens across runs/platforms/locales/readdir/map order; canonical F06 IDs exact-case `/`, Windows/macOS/Linux path/case/UTF-8/CRLF/BOM
  handling inherited/consistent with M1/F06/F13; shared `diag.Range` positions; no timestamps/host paths. Thread safety: immutable snapshots/result values concurrent-reader safe; update swaps
  synchronized; race detector clean; no mutable global caches.
- Performance/readiness: linear/bounded build/update/query with indexed lookup structures (no quadratic scans/joins); bounded memory allocations; benchmark suite/committed baselines under existing
  `benchmarks/baselines.json` policy (ReportAllocs, ≥5 samples, 20% median ns/bytes/allocs policy, same-runner/Go provenance per M3-D20) covering representative ~1,000-line/multi-file project snapshot
  build, single-file incremental update, common queries (symbol lookup/references/document symbols/joins), and readiness measurements for M4 LSP targets (<200 ms startup to first useful response, p95
  <100 ms completion/hover/signature) and DESIGN §1.8 lint/format readiness without claiming LSP protocol implementation; no wall-clock assertions in unit tests; scaling/memory reports documented.
- **Acceptance:** limits/cancellation/malformed/deep/large-input tests; no-write/no-execution/no-network/security tests; deterministic/cross-platform parity tests; race tests for concurrent
  queries/build/update swaps; benchmarks/baselines/provenance recorded and regression-gated; DESIGN §1.8/M4 readiness evidence documented; fuzz/limit behavior bounded/no panic/hang.

### F19-R8 Fixtures, `FuzzIndex`, goldens, benchmarks, docs, and sign-off support

- Commit original MIT synthetic fixtures under `testdata/fixtures/f19/` with flat `manifest.yaml`, covering multi-file/multi-root/nested games; classes/modules/methods/constants/aliases/attrs;
  reopened declarations/multiple locations; namespaces/mixins/inheritance/visibility/module_function; project `.rbs`/inline RBS/bundled available-only signatures; metadata/type joins; static
  render-target declarations/occurrences at `outputs[:name]`/`args.outputs[:name]` with duplicate/dynamic/non-symbol cases; F18 roles/boot/conditional/explicit-test/ordinary/missing-target graphs;
  ambiguous/dynamic/metaprogramming/fallback-global cases; malformed/partial parse; invalid UTF-8/BOM/CRLF; single-file/fallback/stdin contexts; limits/cancellation; incremental
  event sequences/rename/delete/config/profile/root changes. Separate manifested JSON expectations/coverage map fixture IDs/paths to feature tags/expected
  symbols/locations/references/render-targets/joins/statuses/queries; coverage fails on unmapped required features/unknown fixtures; all files manifested/licensed, no SDK content.
- Goldens/testing: deterministic versioned snapshot summaries/serialized query results/coverage under existing golden/update mechanism (stable shapes/IDs/spans, no brittle internal AST/snapshot
  dumps, no host paths); unit/property/integration/race/cancellation/limits/stale-result/cross-platform tests; seed regression all platforms; no new PR OS jobs/SDK/network/Ruby. Required fuzz target
  `FuzzIndex` (discovered by existing fuzz-smoke) drives M1/F13 parser + index build/update/query on arbitrary small multi-file inputs: invariants no panic/hang, deterministic/canonical
  IDs/spans/order, unknown/dynamic never fabricated/guessed, bounded diagnostics/limits/cancellation, coherent atomic snapshots/stale rejection, no writes/global state; seeds from fixtures/encoding/
  malformed/deep/large/event cases; normal seeds all platforms + existing 5s smoke on Linux amd64.
- Benchmarks/baselines per R7/M3-D20; synthetic ~1,000-line Ruby + RBS/inline + multi-file corpus; ReportAllocs; committed baselines with runner/Go/sample provenance; 20% median policy; DESIGN §1.8
  and M4 readiness evidence. Update docs (e.g., `docs/index.md`/semantic index API/query/status contract, joins, snapshot/incremental/cancellation/stale-revision/limits/coverage/benchmark guides;
  links in `docs/discovery.md`, `docs/metadata.md`, `docs/rbs.md`, `docs/parser.md`, `docs/ci.md`, `AGENTS.md`) and M3 traceability/sign-off mapping R-IDs/decisions/evidence.
- **Acceptance:** manifest/license/expectation/coverage validation; `FuzzIndex` seeds/invariants/5s smoke pass; goldens deterministic/updateable; benchmarks/baselines/readiness evidence recorded;
  race/determinism/cancellation/limits/stale-result/cross-platform/offline tests pass; docs/consumer guide reviewed; no SDK/network/execution in public CI; traceability/sign-off support complete.

## 5. Dependencies and interfaces

- **F16/F17/F18:** F16 facts/gap fold-in as applicable; F17 metadata schema/queries/gating/coverage (metadata joins, API/core fallback data) and F18 roles/load graph/reachability are hard
  prerequisites for F19 implementation (per M3-D3 sequencing F16 → F17 → F18 → F19); F19 consumes their read APIs without duplicating implementation.
- **F01/F02:** domain facts/decisions, fixture/licensing/CI/offline/fuzz/benchmark policy and tooling conventions.
- **F03/F04:** CLI invocation targets/scopes/stdin/JSON/SARIF/filter/exit contracts only as unchanged consumers of fresh per-invocation snapshots; F04 config scope/RBS path discovery/effective config
  inputs supplied through F06/F07; F19 adds no CLI/config behavior.
- **F05/F13–F15:** metadata schema/rules/entities; RBS parser/inline/declaration models; F14 profile/availability/signatures/joins; F15 immutable type environment/type model/joins. F19 consumes their
  models/APIs and preserves their provenance/status; no reparse/recheck/fabrication.
- **F06/F07:** canonical `ScopeID`/`FileID`/FileRecords/roles/snapshots/events/symlinks/case/isolation; resolved engine profile/tier/version context; F19 never reimplements discovery/watchers/engine
  resolution.
- **F08–F12:** M1 parser AST/CST/comments/declarations/spans/encoding/positions/diagnostics/recovery/limits/quality gates consumed without M1 contract regression.
- **F27–F28/F32–F33/F35/M4 F20+:** consumers of stable query/snapshot APIs and incremental update primitives. F27/F28 use declared analysis contexts/rules over snapshot queries; F32/F33/F35 consume
  canonical roots/files/symbols/render-target symbol queries/metadata joins as needed (F35 owns texture/render-target contract diagnostics/slot mapping, not render-target symbol indexing); M4 LSP builds
  completion/hover/signature/go-to-def/references/rename/document-symbols/diagnostics scheduling/protocol on top of F19 snapshots/updates/queries without redesigning them. F19 does not implement LSP
  transport/protocol/request handlers.
- **F19 does not preempt:** metadata curation (F17), load graph/require resolution (F18), parsing/RBS/type checking (M1/F13–F15), lint rules/engine/diagnostics/fixes (F27–F28), style/formatters
  (F29–F31/F36), runtime config/asset/HLSL providers (F32–F36), LSP protocol/capabilities (M4), persistent cache/daemon/cross-process service, or engine/SDK/project execution.

## 6. Acceptance criteria

- Scope/ownership/package layering/non-goals boundary implemented and tested; F19 consumes F06/F07/M1/F13–F15/F17/F18 read APIs without duplicated parsing/metadata/load-graph/type-checking; no lint
  rules/diagnostics/formatter/CLI/LSP protocol/persistent cache/new dependencies; M0–M2 contracts/goldens green.
- Symbol/declaration/reference model covers classes/modules/methods/constants/aliases/attributes/RBS declarations and static render-target symbols with canonical qualified IDs/locations/references;
  render-target extraction covers static `outputs[:name]`/`args.outputs[:name]` declarations/occurrences, duplicate/dynamic/non-symbol/status cases, and query APIs for F35/M4 without inventing
  built-ins; reopened declarations aggregate multiple locations; ambiguous/dynamic definitions remain unknown with fallback global/API/core intelligence, never guessed/fabricated; available-only
  profile signatures enforced.
- Immutable per-game-root `IndexSnapshot` builds deterministically from all in-scope `.rb`/RBS inputs with canonical F06 IDs/ranges/provenance/limits/coverage; CLI builds fresh per invocation and
  discards; multi-root/nested/fallback/single-file isolation verified; immediate single-file syntax data available; partial/not-indexed states explicit; no disk cache/global state.
- Stable read-only query contracts cover lookup/definitions/references/symbols/enclosing scope/file roles/graph/reachability/metadata/RBS/type/fallback/snapshot metadata with correct status
  distinctions/result caps/determinism; F27/F28/F32/F33/F35 and M4 adapter mocks demonstrate sufficiency without re-parsing or redesign; no LSP protocol types in core index.
- In-memory incremental updates consume F06 events with immediate syntax visibility, background/cancellable project updates, atomic coherent snapshots, revision/generation stale-result rejection,
  partial/limit recovery, isolated root invalidation, equivalence to fresh rebuild, concurrent-reader race safety, no persistent cache/writes; no LSP transport/scheduling implemented.
- Joins to F05/F17 metadata, F13/F14 RBS/availability/signatures/joins, F15 env/types, and F18 roles/load graph preserve provenance/status/confidence and never duplicate/guess facts;
  reachability/references respect confirmed-data rules.
- Limits/memory/security/determinism/cross-platform/race tests pass; no execution/network/SDK/out-of-scope reads/writes; benchmark/readiness evidence and baselines under M3-D20 policy recorded.
- Synthetic MIT fixtures/manifest/expectations/license checks pass; `FuzzIndex` seeds/invariants/5s smoke pass; deterministic goldens/property/integration tests pass; docs/consumer
  guide/traceability/sign-off support complete; user review/sign-off recorded; no SDK/network/execution in public CI.

## 7. Out of scope

- File discovery/roles/require resolution/load graph (F06/F18); Ruby/RBS/HLSL parsing/inline extraction/RBS parsing/dialect (M1/F13/F34); type environment/inference/checking/type diagnostics
  (F15/F35); metadata schema/curation/generation/coverage (F05/F17); lint engine/rules/diagnostics/suppression/fixes (F27–F28); formatter/style spec (F29–F31/F36); runtime config/asset/HLSL
  providers (F32–F36); CLI commands/flags/output/JSON/SARIF changes (F03).
- LSP protocol/JSON-RPC transport/stdio lifecycle/capabilities/request handlers/completion/hover/signature/go-to-definition/references/rename/document-symbols implementations/diagnostics
  publishing/code actions/formatting delivery/editor integrations (M4 F20–F26). F19 supplies reusable snapshot/query/incremental/cancellation primitives only.
- Persistent disk cache/index files/daemon/multi-process service/cross-invocation state; whole-program/interprocedural inference/type checking; runtime metaprogramming/execution/load-order simulation;
  engine/SDK/project execution; network/telemetry; new dependencies/cgo/WASM/vendoring; SDK content copying/upstream wholesale imports.

## 8. Resolved planning decisions applied

| Decision | Application in F19 |
|---|---|
| M3-D1/D3 | F19 is the final M3 foundation after F16→F17→F18; headless reusable snapshots/queries/incremental primitives are designed for M4 LSP without protocol scope or redesign. |
| M3-D2 | F19 consumes folded F16 facts/gap records where applicable; no uncaptured research facts assumed. |
| M3-D4 | F19 consumes F17 metadata contracts/tier/lifecycle/availability/asset/HLSL-config query data/provenance through join APIs; no hand-coded facts/duplication. |
| M3-D9 | F19 consumes F18 roles/load graph/reachability; all `.rb` indexed, reachability queries/rules use boot entry + confirmed boot edges + explicit test entries with explicit-test-root confirmed edges only (boot reachability excludes explicit tests); no conditional-file assumptions. |
| M3-D10 | Primary decision: immutable per-game-root snapshots, canonical qualified entity IDs, reopened multi-location declarations, unknown/dynamic fallback global API/core intelligence, same queries for CLI fresh build and M4 in-memory incremental updates, no persistent disk cache v1, cancellation/stale-result rejection/partial knowledge/immediate single-file syntax, stable internal APIs. |
| M3-D12 | F27+ rules consume declared contexts/snapshot queries (AST/syntax, project symbols/load graph, RBS/type, metadata/profile) without duplicating F19 indexing; no rule engine/diagnostics in F19. |
| M3-D14–D18 | F32/F33/F35 consumers query canonical workspace/index joins; F19 provides data/query primitives only, not provider diagnostics or formatter/HLSL logic. |
| M3-D19 | Stdlib-only pure-Go internal implementation; no new dependencies/cgo/WASM/vendoring/daemon/network/execution. |
| M3-D20 | Synthetic MIT corpus, deterministic goldens/property tests, `FuzzIndex`, race/determinism/cancellation/limits/stale-result tests, benchmarks/baselines under 20% policy, DESIGN §1.8 and M4 LSP readiness evidence. |
| M3-D21 | Additive internal query/snapshot APIs; no breaking M0–M2 parser/RBS/type/metadata/config/workspace contracts/goldens; no CLI/config/diagnostic/JSON/SARIF changes. |
| M3-D22 | Deterministic coverage/docs/consumer guide/traceability/sign-off artifacts and offline CI gates. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F19 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F19 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; F19 implementation is captured on `feat/f19-semantic-index` (see `docs/requirements/milestone-3-traceability.md` and `docs/index.md`). The automated PR review/fix loop reached its 5-round cap at round 5 with all findings fixed and pushed to PR #14; post-round-5 manual review findings were fixed with regression coverage, and user merge authorization was recorded 2027-01-02 (merge when CI is green).
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 metadata inventory/load-graph/provider facts and gap register captured 2027-01-01; F19 query/join projections depend on F17 gaps M3-GAP-007..019 (no hand-coded facts); render-target/load-graph scope unchanged.
