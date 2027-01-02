# Milestone 3 Implementation Traceability and Sign-Off Support

- **Status:** In progress — F16 fact-pin implementation is complete (PR #11,
  user sign-off recorded 2027-01-01). F17 metadata contract curation
  implementation is complete (PR #12, merged `0ffef6d`; user sign-off recorded
  2027-01-01). F18 file-role/static-require/load-graph implementation is
  complete (PR #13, merged `fba5c66`; code review clean after round 3; user
  implementation sign-off recorded 2027-01-02). F19 workspace semantic index
  implementation is captured on `feat/f19-semantic-index` (offline evidence
  green; PR review and user implementation sign-off pending). F27–F36
  implementation has not started. Milestone 3 is not complete.
- **Decision log:** `docs/requirements/milestone-3-decisions.md` (M3-D1–M3-D22).
- **Requirement contracts:** F16 (`f16-m3-fact-pin-research.md`), F17
  (`f17-metadata-contract-curation.md`), F18
  (`f18-file-roles-load-graph.md`), F19
  (`f19-workspace-semantic-index.md`), F27–F31, and F32–F36.
- **F16 artifacts:** `docs/research/m3/` (`load-graph-facts.md`,
  `metadata-contract-inventory.md`, `provider-facts.md`,
  `formatter-edge-cases.md`, `gap-register.md`, `source-manifest.yaml`,
  `README.md`).
- **F17 artifacts:** `internal/metadata/` schema/query/validation/coverage,
  overlays (`api.json`, `assets.json`, `config-schemas.json`, `hlsl.json`,
  `rules.json`, `tiers.json`, `curation.json`), canonical pack and
  `docs/metadata-coverage.json`; `testdata/fixtures/f17/`,
  `testdata/goldens/f17/`; `docs/metadata.md`/`docs/diagnostics.md`/
  `docs/config.md`/`docs/ci.md`.
- **F18 artifacts:** `internal/loadgraph/` model/extraction/resolution/graph/
  snapshot/update/limits/coverage APIs, `docs/loadgraph.md`,
  `docs/discovery.md` consumer note, `testdata/fixtures/f18/` (manifest,
  multi-root fixture tree, tagged `expectations.json`), `testdata/goldens/f18/`,
  `FuzzLoadGraph`/`FuzzRequireResolve` targets, load-graph benchmarks/
  `benchmarks/baselines.json` entries.
- **F19 artifacts:** `internal/index/` immutable snapshot/IndexSet/Manager,
  canonical IDs, Ruby/RBS/inline/available-signature extraction, static
  render-target symbols, F05/F17/F13–F15/F18 joins, stable query contracts,
  limits/cancellation/stale-result handling; `docs/index.md` and consumer notes
  in `docs/discovery.md`/`docs/metadata.md`/`docs/rbs.md`/`docs/parser.md`/
  `docs/ci.md`; `testdata/fixtures/f19/` (manifest, multi-root/nested/fallback
  fixture tree, tagged `expectations.json`, `coverage.json`);
  `testdata/goldens/f19/fixture-summary.json`; `FuzzIndex`; index benchmarks/
  `benchmarks/baselines.json` entries; consumer/boundary tests.
- **Future reports:** M3 metadata/rule/provider/formatter coverage reports and
  gates will be added with their feature implementations (M3-D20/M3-D22).

## F16 — Milestone 3 fact-pin research and contract inventory

### Requirement traceability (F16-R1–F16-R8)

| Req | Implementation | Evidence/gates |
|---|---|---|
| F16-R1 | Research/enabler artifacts only; no runtime/CLI/metadata pack/formatter/LSP behavior; fold-in sequencing recorded | `docs/research/m3/` diff; `docs/research/m3/README.md`; `internal/policy/f16_research.go`; F18/F17/F19/F27–F36 fold-in notes |
| F16-R2 | Read-only source access, citations, source manifest/provenance, licensing/probe rules | `source-manifest.yaml` (SDK identity, SHA-256 for 26 cited SDK files and 57 repository inputs, external source, fixture provenance, empty approved probes); `internal/policy` manifest/citation/hash/fixture validation |
| F16-R3 | Complete load-graph/require fact sheet M3-LG-001..040 with F18 pins and open gaps M3-GAP-001..006 | `load-graph-facts.md`; F18 fold-in in `f18-file-roles-load-graph.md`; policy fact-index validation |
| F16-R4 | Quantitative metadata contract inventory and gap analysis M3-GAP-007..019, ID preservation, consumer matrix | `metadata-contract-inventory.md`; reproduction queries in §6; policy coverage checks |
| F16-R5 | Provider facts for config/assets/HLSL (settled vs open) with M3-GAP-020..029 | `provider-facts.md`; F32–F36 fold-in notes; no status promoted |
| F16-R6 | Formatter edge-case fact sheet mapped to F29–F31/F36 with original synthetic MIT examples and M3-GAP-030..039 | `formatter-edge-cases.md`; manifest fixture provenance; no normative style decisions |
| F16-R7 | Consolidated gap register M3-GAP-001..039, cross-references, fold-in checklist, decision-log/requirement fold-ins | `gap-register.md`; `milestone-3-decisions.md`; F18 concrete fold-in + F16/F17/F19/F27–F36 fold-in references; policy gap-ID validation |
| F16-R8 | Reproducible read-only inspection, offline validation, docs index/traceability, no SDK/network/execution in required CI | `docs/research/m3/README.md`; `internal/policy/f16_research.go` + tests; `go test ./...`; `zilant-tool verify`; `docs/ci.md`; this document |

### F16-relevant decision traceability

| Decision | F16 evidence/status |
|---|---|
| M3-D1/D3 | F16 is the first sequential M3 enabler and gates dependent implementation; artifacts/fold-in captured; F17 next (not started) |
| M3-D2 | Focused fact-pin addendum delivered under `docs/research/m3/`; read-only/no-SDK-copy rules followed; no probes executed |
| M3-D4 | Metadata inventory M3-GAP-007..019 covers consumer-driven additive curation needs; no metadata/schema changes made |
| M3-D6/D7 | Formatter/HLSL edge-case gaps recorded for F29 style spec and F34→F35→F36 sequencing; locked BOM/line-ending/refusal and no-DXC decisions unchanged |
| M3-D9 | Load-graph facts M3-LG-001..040 pin call forms/folding, extension/`.rbc` preference, relative base, timing, and conservative unknowns; folded into F18 |
| M3-D14–D18 | Config/asset/HLSL known unknowns M3-GAP-020..029 inventoried with conservative/silent behavior; no status promoted, no new config/provider behavior |
| M3-D19 | Pure Go/stdlib-first offline policy check/tests; no new dependency/CLI command/runtime logic |
| M3-D20/D21 | Deterministic manifest/gap IDs/examples; additive schema-v1 compatibility and existing ID preservation recorded; required CI stays offline |
| M3-D22 | F16 artifacts/manifests/indexes synchronized; this traceability document started for recording R-ID/decision coverage, review/fix loop, and sign-off |
| M3-D5/D8/D10–D13 | Unchanged; no implementing behavior in F16; gaps recorded for affected consumers where relevant |

### Gap register snapshot

- `M3-GAP-001` through `M3-GAP-039` are recorded with owner, consumer/affected
  requirements/decisions, blocking/deferred classification, and conservative
  resolution in `docs/research/m3/gap-register.md`.
- Load graph: M3-GAP-001..006 (deferred-conservative).
- Metadata contracts: M3-GAP-007..019 (blocking for affected emission/curation;
  silent/deferred without authoritative data).
- Providers: M3-GAP-020..029 (HLSL/config/asset conservative unknowns plus
  metadata curation blockers).
- Formatter: M3-GAP-030..039 (style-spec/validation blocking; F36 subset also
  depends on F34 facts).
- No gap was silently removed or closed; cross-reference notes deduplicate
  M3-GAP-016/025, 014/027, 013/028, and 012/029.

### Offline acceptance evidence

- `go test ./internal/policy` — F16 manifest/citation/gap/fact-index tests pass.
- `go test ./...` — all repository tests pass offline.
- `go test -race ./...` — race suite passes offline.
- `go run ./cmd/zilant-tool verify` — format/vet/test/policy pipeline passes,
  including `VerifyF16Research`.
- `go run ./cmd/zilant-tool verify-policy` — fixture/F16/SDK-free/workflow
  policy passes.
- No SDK, network, secrets, engine/DXC/Ruby execution, or new dependency is used
  by required checks; the local SDK remains gitignored and no SDK content is
  committed.

### Review/fix loop record

- F16 implementation PR: #11 (open).
- Round 1: 8 findings (anchored path/ID validation, live repository hash
  verification, fixture license/location enforcement, missing cited-input
  hashes, HLSL reserved-slot typo, `decided-reused` status corrections, stale
  status wording, README evidence sync) — all fixed in commit `4a1a41f`.
- Round 2: CLEAN — no findings.
- Round 3: 1 minor finding (stale review-status wording in F16 requirement and
  traceability header) — fixed in commit `028006f`.
- Round 4: CLEAN — no findings.
- Automated repo code-review skill rounds (max 5): clean after round 4.
- User implementation sign-off: recorded 2027-01-01; PR #11 ready to merge
  after green CI.

### Sign-off checklist

- [x] F16 research artifacts captured under `docs/research/m3/` with manifest/provenance.
- [x] Gap register consolidated with all M3-GAP-001..039 and cross-references.
- [x] Fold-in recorded in decision log and F18/F16/F17/F19/F27–F36 requirement docs with no approved decision change.
- [x] Offline manifest/citation/gap/fact-index validation wired into `internal/policy` and `zilant-tool verify`.
- [x] Docs/CI/AGENTS/traceability references synchronized.
- [x] F16 implementation PR code-review loop clean (round 4).
- [x] User F16 implementation sign-off recorded 2027-01-01.
- [ ] Milestone 3 complete (pending F17–F19/F27–F36 implementation and sign-off).


## F17 — Metadata contract curation

### Requirement traceability (F17-R1–F17-R8)

| Req | Implementation | Evidence/gates |
|---|---|---|
| F17-R1 | Additive schema-v1 types/validator/query/overlay/generator/embed boundary; no provider/parser/CLI behavior | `internal/metadata/{types,validate,f17_validate,query,f17_migration,coverage}.go`; generator/registry/canonical updates; `metadata.VerifyCommittedOffline`; existing F05/F14 tests; no new deps/commands/schema major |
| F17-R2 | Typed callable contracts/overloads/variants/defaults; hash/tuple/array schemas, enum/range domains, three curated closed contracts, five reviewed schemas/one unknown enum; partial/unknown preserved | `api.json`; `f17_test.go` valid/invalid/migration tests; fixture `valid-overlay.json`; pack/query golden `query-shapes.json`; unknown-key/enum rules stay silent for open domains |
| F17-R3 | API tier maps/capabilities for shader/dlopen with uncertainty preservation; exact-profile lifecycle schema/queries; RBS absence join for Data with provenance; uncertain/available untouched | `tiers.json`/`api.json`; `curation.json` absence join; `f17_test.go` tier/lifecycle/absence + consumer gating fixture; coverage counts |
| F17-R4 | Legacy asset annotation migration/normalization/dedup/symbolsAllowed/defaults/conflicts; canonical sounds/audio annotations; source resolvers; shader suffix metadata; config descriptions/suggestions/derived/range/sensitivity/tier notes/ambiguities; HLSL structured facts/mappings; 45 new rules | `api.json`/`assets.json`/`config-schemas.json`/`hlsl.json`/`rules.json`/`tiers.json`/`curation.json`; `f17_migration.go`; `f17_test.go` migration/conflict/valid/invalid tests; legacy fixture; coverage/golden |
| F17-R5 | Strict validation for all new fields/enums/ranges/IDs/cross-refs/contradictions; canonical generator normalization; embedded loader validates hash/provenance/immutability | `f17_validate.go`, `validate.go`, `canonical.go`; 30+ negative validation cases; generator deterministic tests; race/concurrent query test |
| F17-R6 | Deterministic extended coverage (11 areas; no timestamps/host paths), committed pack/coverage, offline canonical/coverage/ID-preservation check, MIT fixtures, query/coverage goldens | `coverage.go`; `docs/metadata-coverage.json`; `testdata/fixtures/f17/` + manifest; `testdata/goldens/f17/{query-shapes,coverage-summary,preserved-ids}.json`; `zilant-tool verify`/`verify-policy` metadata check |
| F17-R7 | Gating predicates/helpers + typed query models expose status/provenance; unknown/partial/uncertain/unverified always non-authoritative; consumer mock tests; no diagnostics/rules implemented | `query.go`; `consumer-gating-mock.json`; `TestF17ConsumerGatingFixture`, `TestF17ConcurrentQueries`; `docs/metadata.md` query/gating guide; no hand-coded provider facts in new code |
| F17-R8 | synchronized metadata/diagnostics/config/ci/AGENTS docs; F16 gap resolution/ledger; licensing/provenance/content checks; traceability/sign-off support | `docs/metadata.md`, `docs/diagnostics.md`, `docs/config.md`, `docs/ci.md`, `AGENTS.md`; `curation.json`; `fixtures.ValidateAll`; `licenses --check`; this section |

### F17-relevant decision traceability

| Decision | Evidence/status |
|---|---|
| M3-D1/D3 | F17 follows F16 and precedes F18+; metadata foundation implemented as typed/immutable APIs; F18+ not started |
| M3-D2/D4 | Consumer-driven additive schema/overlay curation; no schema major/renames; authoritative-only gating and explicit silent-deferred gaps |
| M3-D5 | Existing six lint IDs preserved; duplicate-method severity corrected to warning; deprecated-api narrowed; six new lint + two infrastructure entries registered |
| M3-D6/D7/D14–D18 | Asset suffix/annotation/config/HLSL facts curated conservatively with provenance; no provider/formatter behavior; no DXC parity/config table |
| M3-D9 | Load-graph facts provide source-resolver metadata only; no F18 load graph implementation |
| M3-D15 | Legacy annotation migration/dedup/symbolsAllowed/defaults/conflicts implemented; only confirmed/curated annotations authoritative |
| M3-D19/D21 | Stdlib-only/pure Go; additive schema-v1 compatibility; existing IDs/contracts/config/asset/HLSL/layout/RBS preserved (offline ID snapshot); no new deps/commands |
| M3-D20/D22 | Deterministic canonical pack/coverage/goldens/fixtures/offline gates; docs/AGENTS/traceability synchronized; review/sign-off recorded 2027-01-01 |

### F16 gap resolution mapping (M3-GAP-007–M3-GAP-019)

| Gap | F17 status | Evidence/fields/overlays | Tests/coverage/gating |
|---|---|---|---|
| M3-GAP-007 | `silent-deferred` (3 curated closed contracts added; 1,849 partial / 4 without contracts) | typed `CallableContract` schema/query; `api.json` DR.read_file/Kernel.tick_count/Kernel.version_pro? | `TestF17CommittedMetadataInventoryAndQueries`, `TestF17ValidOverlayFixturePackAndQueries`, `TestF17ConsumerGatingFixture`; coverage `contracts*`; partial/unknown non-authoritative |
| M3-GAP-008 | `silent-deferred` (schema/enum/range support + 5 reviewed schemas/1 unknown enum; no production closed forbidden-key/closed-enum domain) | `schema.outputs.shader.hash`, `schema.shader.uniform.descriptor`, `schema.outputs.sounds.element`, `schema.outputs.audio.hash`, `schema.outputs.sprites.hash`; `enum.shader.uniform_type` unknown | valid fixture closed schema/enum/range gates; negative schema/enum/range/dangling tests; coverage `schemas/enums/additionalKeys/ranges`; open domains silent |
| M3-GAP-009 | `covered` (initial authoritative API subset) | API tier maps + `api.gtk_outputs_shader`/`api.gtk_dlopen`/`api.gtk_get_dlopen_path` tier capabilities | tier/entity cross-check validation, `TierAvailability` tests, `consumer-gating-mock.json`; coverage `apiCapabilities/definitiveCells`; uncertain remains non-authoritative |
| M3-GAP-010 | `silent-deferred` (schema/query complete; no authoritative lifecycle entries) | `LifecycleInfo`/`lifecycleInfo` exact-profile validation; `LifecycleForProfile` query | invalid lifecycle/replacement tests; `consumer-gating-mock.json`; coverage `deprecatedEntities/removedEntities=0` |
| M3-GAP-011 | `silent-deferred` (Data absent join/evidence added; no broader CRuby stdlib absence evidence) | `Curation.AbsenceJoins` Data absent; `RBSCoreAvailability` preserves 395/955/1 counts | `TestF17CommittedMetadataInventoryAndQueries`, gating fixture, RBS counts unchanged; coverage `absenceJoins`; uncertain never promoted |
| M3-GAP-012 | `covered` | legacy annotation migration + canonical sounds/audio annotations; `NormalizeAssetAnnotations` | migration fixture, conflict/symbolsAllowed tests, new statusless rejection, query tests; coverage `assetAnnotations/legacyForms`; unannotated/stale leads |
| M3-GAP-013 | `covered` | `.frag.hlsl`/`.fragment.hlsl` observed suffixes + capabilities; `.hlsl` formatting-only vs `.glsl` exclusion metadata | `TestF17CommittedMetadataInventoryAndQueries`, negative suffix/capability tests; coverage `suffixes/observedExtensions` |
| M3-GAP-014 | `covered` | 46 descriptions, devname suggestion, orientation_both derived, background_sleep range, 5 sensitivity flags, tier notes/ambiguities | query/negative config tests; coverage `descriptions/ranges/suggestions/derivedKeys/sensitiveKeys/tierNotes`; no raw value echo/hard-coding |
| M3-GAP-015 | `covered` | 6 new lint + 2 infrastructure + 7 config + 11 asset rule entries; F27 fields/options/defaults; duplicate-method correction; deprecated narrowing | `TestF17CommittedMetadataInventoryAndQueries`, `TestF17ProviderAndInfrastructureRulesNonConfigurable`, negative rules tests; coverage `rules`; F04 rejection tests |
| M3-GAP-016 | `covered` | 19 `hlsl/*` rules with fixed severities + all 19 legacy bare-name mappings; raw `overflowDiagnostic` preserved | query `ResolveHLSLRuleID`/`HLSLRenderTargetOverflowRuleID`, missing-mapping negative tests; coverage `hlsl.canonicalRules/ruleIdMappings` |
| M3-GAP-017 | `covered` | structured HLSL entry/wrapper/toolchain/preprocessor/uniform/texture/renderTarget statuses/provenance preserving unknowns and no DXC parity | HLSL validation/query tests/golden; coverage `hlsl.*`; `CurationGap` conservative notes |
| M3-GAP-018 | `covered` | typed immutable/gated query APIs for contracts/schemas/enums/config/annotations/tiers/lifecycle/absence/HLSL/gaps/source resolvers | `query.go`, deep-copy/concurrency tests, query golden; consumer gating fixture; docs query guide |
| M3-GAP-019 | `covered` | deterministic 11-area coverage with existing area keys preserved + reconciled counts/notes | `docs/metadata-coverage.json`, coverage golden/mock fixture, `ComputeCoverage`, offline drift check in `metadata.VerifyCommittedOffline` |

### F17 offline acceptance evidence

- `go test ./internal/policy` — F16/F17 manifest/citation/gap + metadata offline checks/tests.
- `go test ./internal/metadata/...` — schema/validation/query/migration/coverage/generator/golden/concurrency tests.
- `go test ./...` and `go test -race ./...` — full offline repository gates.
- `go run ./cmd/zilant-tool verify` / `verify-policy` — includes `metadata.VerifyCommittedOffline` canonical pack/coverage/ID-preservation check without SDK.
- Maintainer-only regeneration: `go run ./cmd/zilant-metadata-gen --sdk "$ZILANT_DRAGONRUBY_PATH" --check` (not required in public CI; no SDK content committed).

### F17 review/sign-off status

- Implementation captured 2027-01-01; PR #12 code review clean after round 5;
  user implementation sign-off recorded 2027-01-01; merged as PR #12
  (`0ffef6d`).
- Round 1: 16 findings (injective generated IDs/effective contract-ID registration;
  embedded contract annotation status/confidence; overload/variant/rest/block
  embedded role collection; overload-safe query shape helpers and authoritative
  keyword gating; profile-keyed Registry views; offline embedded-coverage and
  overlay drift checks; annotation coverage/API-coverage reconciliation;
  effective unnamed contract-ID references; absence-join contradiction/duplicate
  validation; canonical-status baseline-role fields; migration conflict
  rejection; ValidateContent contract/curation scans; docsPath file/anchor
  validation + lint-rules placeholder; config infrastructure message; docs
  counts; parallel/fast validation tests) — all fixed and pushed to PR #12.
- Round 2: 6 findings (baseline annotation field-ID resolution to explicit
  contract/schema fields; array-schema `element.*` targets and same-field target
  conflict rejection; per-parameter asset-role/partial status query gating;
  compatible same-rank legacy+canonical embedded merging; remaining HLSL/curation
  provenance content scans; empty docsPath rejection for new rules) — all fixed
  and pushed to PR #12.
- Round 3: 2 findings (slot-aware legacy embedded baseline validation so
  statusless keyword/rest/block roles on baseline entities are rejected;
  ValidateContent coverage for config tier notes, HLSL rule-mapping/toolchain/
  render-target/preprocessor fields, asset suffix metadata, reviewer fields, and
  curation ledger fields) — all fixed and pushed to PR #12.
- Round 4: 1 finding (remaining F17 free-text/default fields such as
  annotation target, callable/signature/schema/config defaults, entity reviewer,
  and legacy lifecycle strings could bypass ValidateContent) — fixed with a
  recursive whole-pack string/default/map-key content scan plus negative tests,
  and pushed to PR #12.
- Round 5: CLEAN — no findings (recursive whole-pack content scan verified;
  prior round-4 finding fixed).
- Offline gates above are green locally on the final code commit (`49a898d`):
  `go test ./...`, `go test -race ./...`, `zilant-tool verify`/`verify-policy`/
  coverage/license/generator `--check`, and `goreleaser check`; public PR CI
  checks passed on the reviewed commits.
- Automated repo code-review skill rounds (max 5): clean after round 5.
- User implementation sign-off: recorded 2027-01-01; merged as PR #12
  (`0ffef6d`).
- No M3-D1–M3-D22 decision changed; F18+ implementation not started.

### F17 sign-off checklist

- [x] F17 schema/query/validation/migration/coverage, curated overlays, canonical pack/coverage, fixtures/goldens, and docs captured.
- [x] Offline acceptance gates (tests/race, `verify`/`verify-policy`, coverage/license/generator checks) pass.
- [x] F17 implementation PR code-review loop clean (round 5).
- [x] User F17 implementation sign-off recorded 2027-01-01.

## F18 — File roles, static require resolution, and load graph

### Requirement traceability (F18-R1–F18-R8)

| Req | Implementation | Evidence/gates |
|---|---|---|
| F18-R1 | `internal/loadgraph` pure-Go layer consumes F06/F07/F05/F17/M1 types/hooks; no CLI/LSP/config/rule/provider/parser duplication | `docs/loadgraph.md`; `TestF18BuildWorkspaceAndBoundaryImports` (package import/boundary checks + consumer mock); unchanged M0–M2 parser/RBS/type/metadata/config suites |
| F18-R2 | DESIGN §3.6 role mapping (`boot-entry`, `conditional-special`, `auto-discovered-test`, contextual `explicit-test`, `ordinary`), preserved non-Ruby roles, boot dual/missing/candidate statuses, `.rbc` never parsed | `roles.go`; `determineBootRoot`/`resolveExplicitTests`; fixture roots `game-a`/`game-a/nested`/`game-b`/`game-c` + `expectations.json`; `TestF18BasicGraphRolesExtractionResolutionAndReachability`, `TestF18DualBootCandidateMissingAndCompiledTarget`, `TestF18ExplicitTestRootsContextAndIsolation`, `TestF18BuildWorkspaceAndBoundaryImports` |
| F18-R3 | M1-AST `ExtractCalls`: recognized callees/receivers/one static literal or parenthesized deterministic `+` folding; context reasons for conditional/method/loop/block/rescue/ensure; skip records for unknown/dynamic/unrecognized/bad args with no edges/diagnostics; additive `parser.DecodeStringLiteral` helper | `extract.go`; `internal/parser/string_literal.go` + `TestDecodeStringLiteralStaticHelper`; `TestF18ConditionalContextsAndUnknownSilence`, `TestF18ExtractionCallFormsPathFoldingAndClassBodies`; M1 parser goldens/tests unchanged |
| F18-R4 | `Resolver.Resolve`: game-root/containing-file/fallback bases, exact `.rb`/`.rbc`/candidate-c/gsub algorithm, `.hlsl` separate target, lexical path safety/out-of-root/absolute/backslash/case statuses, provenance/reason, status-only missing targets; profile confidence recorded | `resolve.go`; `TestF18ResolutionMatrixAndStatuses`, `TestF18ProfileLayoutConsumptionAndReachabilityStates`; F16 M3-LG-009..023 citations in `Resolution.Provenance` |
| F18-R5 | Confirmed boot/explicit-test edges only from root-unconditional resolved calls; conditional candidates with reasons/root contexts; independent explicit-test roots; cycles/duplicates deduped; reachability state distinction; missing/unknown no edges | `graph.go` edge/reachability construction; `TestF18BasicGraphRolesExtractionResolutionAndReachability`, `TestF18CyclesUnreachableAndConditionalGating`, `TestF18ExplicitTestRootsContextAndIsolation`, `TestF18MalformedBOMInvalidUTF8AndReadErrors` |
| F18-R6 | Immutable per-root `LoadGraph`/`Snapshot` + atomic `Manager` consuming F06 snapshots/events; multi/nested isolation; fallback/single-file no-game-root statuses; limits/cancellation/read-only/symlink/out-of-scope safety | `snapshot.go`; `TestF18MultiRootNestedIsolationAndGraphForPath`, `TestF18ManagerIncrementalUpdatesAndAtomicReaders` (race), `TestF18FallbackAndSingleFileContexts`, `TestF18ConfigExcludesSymlinksAndOutOfScopeRecords`, `TestF18LimitsCancellationAndDeterminism` |
| F18-R7 | No CLI/config/diagnostic/JSON/SARIF changes; static/read-only/no-exec/network; deterministic ordering across map/readdir; defensive immutable queries; benchmarks/baselines + DESIGN §1.8 readiness evidence | Boundary import test (no os/exec/net/CLI/config/typecheck); `Manager` race tests; `TestCommittedLoadGraphBenchmarkBaselines`, `TestBenchmarkLoadGraphFixtureShape`; `benchmarks/baselines.json` F18 entries (~3.8 ms build / ~4.0 ms update local-dev provisional); `docs/ci.md`/`docs/loadgraph.md` |
| F18-R8 | MIT fixture tree + manifest + tagged expectations + deterministic golden; `FuzzLoadGraph`/`FuzzRequireResolve` seeds/invariants; docs/consumer guide/F16 gap fold-in/traceability | `testdata/fixtures/f18/` (`fixtures.ValidateAll`); `TestF18FixtureExpectationsCoverageAndGolden`; `testdata/goldens/f18/fixture-graph.json`; `fuzz_test.go` (5s smoke targets); `docs/loadgraph.md`, `docs/discovery.md`, `docs/ci.md`, `AGENTS.md`; this section |

### Decision traceability applied

| Decision | F18 evidence/status |
|---|---|
| M3-D1/D3 | F18 follows merged F16/F17 as the headless workspace/load-graph foundation; immutable APIs serve F19/F27+/M4; no redesign |
| M3-D2/D9 | F16 load-graph facts folded into extraction/resolution/edge/reachability rules with citations; conservative unknown/missing/conditional behavior throughout |
| M3-D10 | Per-game-root immutable snapshots + F06 event-driven `Manager.Update`/atomic swap; no persistent cache |
| M3-D12/D13 | Roles/reachability/statuses exposed via typed APIs only; F18 emits no diagnostics/rule/provider behavior |
| M3-D14–D18 | Layout/source/role context consumed; config/asset/HLSL provider behavior not implemented (`.hlsl` requires exposed as separate target status) |
| M3-D19 | Pure Go/stdlib-first; no new module deps/cgo/WASM/network/execution; boundaries tested |
| M3-D20 | MIT fixtures/manifest, deterministic golden, property/fuzz/race/limits tests, provisional benchmark baselines with 5 samples/20% policy |
| M3-D21 | Additive internal package/API only; no CLI/config/diagnostic/JSON/SARIF schema changes; M0–M2 contracts/goldens green |
| M3-D22 | Deterministic coverage/golden/docs/consumer guide/traceability/F16 gap fold-in captured; sign-off pending |

### F16 load-graph gap fold-in (M3-GAP-001..006)

| Gap | F18 status | Conservative implementation/evidence |
|---|---|---|
| M3-GAP-001 | deferred-conservative (folded) | Static call graph only; cycles/duplicates retained as calls/edges, reachability sets deduped; no reload/load-once/return simulation (`TestF18CyclesUnreachableAndConditionalGating`) |
| M3-GAP-002 | deferred-conservative (folded) | Exact-case F06 keys; lexical `.`/`..`; backslash/absolute/out-of-root statuses; no host case folding/symlink traversal/out-of-scope reads (`TestF18ResolutionMatrixAndStatuses`, `TestF18ConfigExcludesSymlinksAndOutOfScopeRecords`) |
| M3-GAP-003 | deferred-conservative (folded) | Only implicit/`self`/literal `$gtk` receivers; all other receivers/delegation skipped with no edge/diagnostic (`TestF18ConditionalContextsAndUnknownSilence`) |
| M3-GAP-004 | deferred-conservative (folded) | Auto-discovered tests role/indexable only, never boot roots; explicit-test roots caller-supplied only (`TestF18ExplicitTestRootsContextAndIsolation`) |
| M3-GAP-005 | deferred-conservative (folded) | Conditional-special files indexable, never assumed boot-loaded; no unloaded/unused diagnostics (`TestF18BasicGraphRolesExtractionResolutionAndReachability`) |
| M3-GAP-006 | deferred-conservative (folded) | `.rbc` preferred dual boot status; `.rbc` never parsed; explicit roots independent; no tick/quit simulation (`TestF18DualBootCandidateMissingAndCompiledTarget`) |

### F18 offline acceptance evidence

- `go test ./internal/loadgraph/...` — roles/extraction/resolution/edges/
  reachability/snapshots/updates/limits/cancellation/profile/fixture/golden/
  fuzz-seed/benchmark-baseline tests.
- `go test ./...` and `go test -race ./...` — full offline repository gates
  (including M0–M2 and F16/F17 regression suites).
- `go run ./cmd/zilant-tool verify` / `verify-policy` — repository/fixture/
  F16/F17 policy plus F18 fixture manifest/license validation.
- `go run ./cmd/zilant-tool fuzz-smoke --time 5s` — includes `FuzzLoadGraph`
  and `FuzzRequireResolve` seeds/invariants.
- `go run ./cmd/zilant-tool bench-smoke` / baseline tests — F18 load-graph
  benchmarks recorded in `benchmarks/baselines.json`.
- No SDK/network/process execution/project code runs; fixture tree is original
  MIT and fully manifested.

### F18 review/sign-off status

- Implementation captured 2027-01-01 on `feat/f18-load-graph`; PR #13 code
  review clean after round 3; user implementation sign-off recorded 2027-01-02;
  merged as PR #13 (`fba5c66`).
- Round 1: 5 findings (short-circuit assignment `||=`/`&&=` conditional
  context; `begin/rescue/else` and class-body `else` conditional context;
  context cancellation through resolution/reachability/edges/fallback and
  honoring `Options.Context`; safe-navigation `&.require` conditional context;
  non-exact `Parser.Profile` VersionSensitive suppression) — all fixed and
  pushed to PR #13.
- Round 2: 1 finding (cancellation not checked during final snapshot revision
  hashing, allowing canceled updates to swap the snapshot) — fixed by threading
  context checks through snapshot revision hashing plus proactive cancellation
  checks in coverage/explicit-root/node construction, and pushed to PR #13.
- Round 3: CLEAN — no findings (snapshot revision/cancellation fixes verified;
  proactive cancellation checks in coverage/node/explicit-root stages).
- Automated repo code-review skill rounds (max 5): clean after round 3.
- Offline gates above are green locally on the reviewed code commit
  (`42835e4`): `go test ./...`, `go test -race ./...`, `zilant-tool
  verify`/`verify-policy`/licenses/coverage checks, `fuzz-smoke --time 5s`,
  `bench-smoke`/baseline tests, and `goreleaser check`; public PR CI checks
  passed on the reviewed fix commits.
- PR #13 merged (`fba5c66`); user implementation sign-off recorded 2027-01-02.
- F16 load-graph facts used read-only; no M3-D1–M3-D22 decision changed.

### F18 sign-off checklist

- [x] F18 package, fixture tree/manifest/expectations, golden, fuzz targets, benchmark baselines, docs, and F16 gap fold-in captured.
- [x] F18 offline gates/race/fuzz/benchmark/policy green on final reviewed code commit.
- [x] F18 implementation PR #13 code-review loop clean (round 3).
- [x] User F18 implementation sign-off recorded 2027-01-02.
- [x] F18 merged as PR #13 (`fba5c66`).

## F19 — Workspace semantic index, snapshots, and query contracts

### Requirement traceability (F19-R1–F19-R8)

| Req | Implementation | Evidence/gates |
|---|---|---|
| F19-R1 | Pure-Go `internal/index` consumes F06/F07/M1/F13–F15/F17/F18 read models without duplicating discovery/parsing/RBS/type/metadata/load-graph logic; no CLI/LSP/config/rule/provider/formatter/diagnostic behavior | `internal/index/types.go`/`build.go`; `TestNoProductionWritesOrExecutionImports`; external-package `TestF19ConsumerMocksExportedAPIsOnly`; `docs/index.md`; M0–M2 suites unchanged |
| F19-R2 | Canonical qualified IDs/aliases, classes/modules/interfaces/type aliases/constants/globals/methods/attributes/aliases/fields/mixins, reopened multi-location declarations, conflict/ambiguity statuses, dynamic/metaprogramming records, static render-target symbols/occurrences/skips, available-only profile signatures, malformed/encoding recovery | `ids.go`, `extract_ruby.go`, `extract_rbs.go`, `extract_common.go`, `build.go`; `TestCanonicalIDGrammarAndValidation`; fixture roots/expectations; `TestFixtureRenderTargetsSkipsAndNoBuiltins`; `TestEncodingMalformedPartialAndRBSRecovery`; `TestRBSAvailabilityFilteringAndAbsentStatuses`; `FuzzIndex` invariants |
| F19-R3 | Immutable per-game-root `IndexSnapshot`/`IndexSet` built from F06/F18/M1/F13–F15/F17 inputs; multi-root/nested/fallback/single-file/stdin contexts; all `.rb` + selected project RBS + inline/available bundled signatures; immediate `BuildFileSyntax`; explicit partial/error/limit statuses; deterministic fingerprint/revision/coverage/no persistent cache/writes | `snapshot.go`, `build.go`, `types.go`; `TestFixtureMultiRootIsolationRolesAndReachability`; `TestF19FixtureSingleFileAndSyntaxExpectations`; `TestEncodingMalformedPartialAndRBSRecovery`; `TestFixtureLimitsDeterminismAndCancellation`; `TestConcurrentReadImmutability`; `TestNoProductionWritesOrExecutionImports`; `docs/index.md` |
| F19-R4 | Stable typed query contracts for entity/alias lookup, definitions/declarations/locations, references, document/workspace symbols, enclosing scope/locals, file summaries/roles/reachability, render-target symbols/completion/skips, metadata/RBS/type/load-graph joins, fallback intelligence, snapshot metadata/coverage/capabilities; deterministic order/caps/status distinction/immutability/nil safety; no LSP types | `query.go`, `snapshot.go`, `types.go`; `TestFixtureQueryCapsImmutabilityAndNilSafety`; fixture query/join expectations; `TestF19ConsumerMocksExportedAPIsOnly` (F27/F28/F32/F33/F35/M4 adapter mocks); `TestConcurrentReadImmutability`; `docs/index.md` query/consumer guide |
| F19-R5 | In-memory `Manager` consuming F06 events with root-local rebuild/reuse, deterministic fresh-build equivalence, immediate `UpdateFileSyntax`/partial syntax visibility, atomic coherent swaps/generation/revision, cancellation/prompt return/no swap, stale-result rejection, options/profile changes, syntax/malformed/limit recovery, multi-root isolation, no cache/writes | `incremental.go`; `TestManagerIncrementalFixtureEventsEquivalenceAndReopenings`; `TestManagerImmediateSyntaxUpdateAndRecovery`; `TestManagerBuildsLoadGraphWhenNilAndSupportsSetOptions`; `TestManagerAtomicConcurrentReadersAndWriters` (race); `TestManagerEventPathEdgeCasesAndIsolation`; `FuzzIndex` incremental mode; fixture golden incremental revisions |
| F19-R6 | Typed read-only joins to F17/F05 metadata/contract/schema/config/HLSL/asset/tier/lifecycle/core-availability, F13/F14 RBS/signature/availability/local-vs-bundled declarations, F15 immutable environment/type joins, F18 roles/load graph/reachability pass-through; provenance/status preserved; unavailable/absent/uncertain not fabricated; no duplicated parsing/facts | `query.go` join APIs; `extract_rbs.go` available-only pass; `build.go` `resolveFallback`/availability; fixture entity/join expectations; `TestRBSAvailabilityFilteringAndAbsentStatuses`; `TestFixtureMultiRootIsolationRolesAndReachability`; `TestF19ConsumerMocksExportedAPIsOnly` |
| F19-R7 | Finite documented limits/defaults with typed limit statuses/partial snapshots; deterministic cross-platform canonical ordering/fingerprints/no host paths/timestamps; race-safe immutable snapshots/concurrent swaps; static/read-only/no-execution/no-network/no-writes; benchmark suite/baselines/provenance and DESIGN §1.8/M4 readiness evidence | `types.go` limits, `extract_common.go`, `build.go`, `snapshot.go`; `TestFixtureLimitsDeterminismAndCancellation`; `TestNoProductionWritesOrExecutionImports`; `TestManagerAtomicConcurrentReadersAndWriters`; `TestConcurrentReadImmutability`; `internal/index/bench_test.go`; `benchmarks/baselines.json` F19 entries (~44.6 ms build, ~44.9 ms update, ~23.3 ms syntax update, µs queries); `docs/index.md`; `docs/ci.md` |
| F19-R8 | Original MIT `testdata/fixtures/f19/` tree + manifest + tagged expectations + feature coverage; deterministic versioned snapshot/query golden; `FuzzIndex` seeds/invariants/5s smoke; docs/consumer guide/F16 gap fold-in/traceability | `testdata/fixtures/f19/` (`fixtures.ValidateAll`); `TestF19FixtureManifestExpectationsAndCoverage`; `TestF19FixtureRootExpectations`; `TestF19FixtureSingleFileAndSyntaxExpectations`; `TestF19FixtureGoldenSummary`; `testdata/goldens/f19/fixture-summary.json`; `fuzz_test.go`; `docs/index.md`, `docs/discovery.md`, `docs/metadata.md`, `docs/rbs.md`, `docs/parser.md`, `docs/ci.md`, `AGENTS.md`; this section |

### Decision traceability applied

| Decision | F19 evidence/status |
|---|---|
| M3-D1/D3 | F19 is the final M3 foundation after F16→F17→F18; immutable snapshots/queries/incremental primitives serve F27+ and M4 without protocol scope or redesign |
| M3-D2/D9 | F16 metadata/load-graph gap records and F18-pinned roles/requires/reachability consumed read-only; all `.rb` indexed; reachability via confirmed F18 data only |
| M3-D4/D10 | F19 owns immutable per-root indexes/snapshots, canonical IDs, reopenings, unknown/dynamic fallback intelligence, render targets, in-memory updates, cancellation/stale rejection, no persistent cache |
| M3-D12/D13 | Query/result contracts provide declared rule contexts/joins only; F19 emits no lint/rule/diagnostic/fix/formatter/provider behavior |
| M3-D14–D18 | Metadata/config/asset/HLSL joins expose F17/F14 data; F19 implements no config/asset/HLSL analysis or diagnostics |
| M3-D19 | Pure-Go stdlib-first internal implementation; no new deps/cgo/WASM/vendoring/network/execution; boundary imports tested |
| M3-D20 | MIT fixture/manifest/expectations/coverage, deterministic golden, property/fuzz/race/limits/cancellation/stale tests, provisional benchmark baselines with 5 samples/20% policy |
| M3-D21 | Additive internal package/API only; no CLI/config/diagnostic/JSON/SARIF changes; M0–M2 contracts/goldens green |
| M3-D22 | Deterministic coverage/golden/docs/consumer guide/F16 gap fold-in/traceability captured; user sign-off pending |

### F16 gap fold-in consumed by F19

| Gap(s) | F19 status | Conservative implementation/evidence |
|---|---|---|
| M3-GAP-001..006 | deferred-conservative (consumed via F18) | Roles/requires/edges/reachability exposed only as F18 pass-through queries; no runtime simulation or invented reachability (`TestFixtureMultiRootIsolationRolesAndReachability`) |
| M3-GAP-007..011 | covered/deferred by F17/F14 (consumed) | Join results preserve unknown/unavailable/absent/uncertain statuses; no guessed contracts/tier/lifecycle/absence data (`TestRBSAvailabilityFilteringAndAbsentStatuses`, fixture join expectations) |
| M3-GAP-012..014/027/029 | covered/silent-deferred by F17 (consumed) | `MetadataJoin`/`ConfigJoin` project F17 normalized annotations/schemas; missing fields remain unknown |
| M3-GAP-015/016/025 | covered by F17 (consumed) | `ContractJoin`/`HLSLJoin`/`ResolveHLSLRuleID` project F17 rule IDs/normalization; no hardcoded facts |
| M3-GAP-017/020..024 | F17 partial/deferred (consumed) | `HLSLJoin` returns F17 profile/mappings read-only; no HLSL analysis or unverified claims |
| M3-GAP-018 | covered | Typed immutable metadata/RBS/type/config/HLSL joins over F17/F14/F15 APIs (`query.go`; `TestF19ConsumerMocksExportedAPIsOnly`) |
| M3-GAP-019 | covered by F17 metadata coverage; F19 index coverage additive | F19 `CoverageReport` deterministic dimensions; no metadata coverage overclaim (`TestF19FixtureManifestExpectationsAndCoverage`) |
| M3-GAP-030..039 | out of scope (F29–F31/F36) | No formatter behavior/style choices introduced |

### F19 offline acceptance evidence

- `go test ./internal/index/...` — canonical IDs, fixture/expectation/coverage/
  golden checks, query caps/immutability/nil safety, rendering/joins, limits/
  determinism/cancellation, encoding/malformed/RBS recovery, multi-root roles/
  reachability, service mocks, manager/incremental/stale/syntax-update/atomic-
  reader tests, boundary imports, fuzz seeds, benchmark baselines.
- `go test ./...` and `go test -race ./...` — full offline repository gates
  (including M0–M2 and F16/F17/F18 regression suites).
- `go vet ./...` — clean.
- `go run ./cmd/zilant-tool verify` / `verify-policy` — repository/fixture/
  metadata/policy validation including F19 fixture manifest/license checks.
- `go run ./cmd/zilant-tool fuzz-smoke --time 5s` — discovers/runs `FuzzIndex`
  seeds/invariants.
- `go run ./cmd/zilant-tool bench-smoke` / baseline comparator tests — F19
  index benchmarks recorded in `benchmarks/baselines.json`.
- No SDK/network/process execution/project code runs; fixture tree is original
  MIT and fully manifested.

### F19 review/sign-off status

- Implementation captured 2027-01-02 on `feat/f19-semantic-index`; offline
  gates above green locally; PR review loop and user implementation sign-off
  pending (see subsequent updates after PR review).
- Round 1: 18 findings (UpdateFileSyntax root/path/scope validation and nil
  context; FileDiagnostics lookup; ambiguous declaration copies; syntax-update
  limits enforcement; cross-file visibility overrides; new-file reachability;
  class/module alias resolution/TypeJoin; explicit RBS override of inventory
  entries; absolute RBS mixin targets; render-target `render-target:` query
  form, documented bad-receiver skip, multi-arg/splat skip detection; bound RBS
  type-parameter references; field ID helpers; inline limit parse status;
  SkipBundledSignatures availability map; workspace-revision docs; benchmark
  baseline doc mismatch) — all fixed with regression tests and pushed to PR
  #14.
- Round 2: 12 findings (TypeJoin global key `global:$name`; lambda body
  traversal; modifier-style visibility/declaration wrappers; UpdateFileSyntax
  unmapped RBS gating and non-source status preservation; FileByPath
  outside-root absolute paths; shared MaxFiles budget for source + bundled
  signature files; nil-safe Meta; nested-root isolation for explicit RBS;
  unknown event kinds dirtying all roots; defensive join clones; bounded
  ReadPrefix source reads before MaxTotalBytes rejection; source budget ignoring
  read-error/out-of-scope summaries) — all fixed with regression tests.
- Round 3: 8 findings (OSFS empty-file `io.EOF` read handling;
  UpdateFileSyntax preserving F18 role/raw path; Ruby rescue/else/ensure clause
  traversal on methods/classes/modules/blocks/lambdas; syntax-update require
  reference joins from F18; syntax-update bundled-signature MaxFiles budget
  trimming; stale file-scoped limit status clearing; fresh-equivalent limit
  truncation ordering/observed counters/limited summary fields; MaxQueryResults
  caps for file listings, diagnostics, and render-target result slices) — all
  fixed with regression tests.
- Round 4: 9 findings (context-aware method reference resolution for
  singleton/class-body/module-function calls; scope-gated F15 type environment
  and TypeJoin isolation across roots/single-file; bytes-limited files
  consuming MaxFiles budget; boundary-exact stale bytes/symbols limit clearing;
  per-phase parse-limit cleanup; canonical-order MaxFiles selection on syntax
  updates; fresh-equivalent declaration tie source ordering; Build method
  context precedence over LoadGraphOptions.Context) — all fixed with regression
  tests.
- Round 5: 9 findings (conflicting partial target resolution no winner;
  scope-gated build-time type-environment namespace resolution across
  roots/single-file; type-environment full source-set coverage and
  Capabilities compatibility; demoted-file observed counter subtraction;
  discarding file limits for MaxFiles/bytes-discarded updates; extractor
  nesting-limit cleanup; fresh-equivalent in-memory rebuild with accumulated
  overlays when prior snapshots contain truncated data; new `.rbc`
  compiled-target marker summary; fallback kind filtering) — all fixed with
  regression tests.
- Automated review/fix loop reached the 5-round cap at round 5 (findings fixed
  and pushed to PR #14).
- Post-round-5 manual review follow-up: 4 findings fixed with regression tests
  in `internal/index/review_round6_test.go` (preserve `not-indexed`/
  `limit-exceeded` summaries during truncated rebuild; include explicit
  `Options.RBSFiles` inputs and overlay content precedence in rebuild; hash
  current overlay source for type-environment compatibility before extraction;
  detect global/profile-signature truncation via snapshot-level observed
  counters). User directed merge when CI is green on 2027-01-02.
- No M3-D1–M3-D22 decision changed; F27–F36 implementation not started.

### F19 sign-off checklist

- [x] F19 package, fixture tree/manifest/expectations/coverage, golden, fuzz
  target, benchmark baselines, docs/consumer guide, and F16 gap fold-in
  captured.
- [x] F19 offline gates/race/fuzz/benchmark/policy green locally.
- [x] F19 implementation review findings resolved — automated loop cap reached
  at round 5; post-cap manual review findings fixed under user direction.
- [x] User F19 implementation merge authorization recorded 2027-01-02.

## F16 sign-off

- F16 implementation: artifacts and offline validation captured 2027-01-01;
  PR #11 code review clean after round 4; user implementation sign-off recorded
  2027-01-01; merged as PR #11 (`f257406`).

## F17 sign-off

- F17 implementation: schemas/validators/query/coverage, curated overlays,
  canonical pack/coverage, fixtures/goldens/docs captured 2027-01-01; PR #12
  code review clean after round 5; user implementation sign-off recorded
  2027-01-01; merged as PR #12 (`0ffef6d`).

## F18 sign-off

- F18 implementation: file-role/static-require/load-graph APIs, immutable
  snapshots/event updates/limits/cancellation/coverage, MIT fixtures/golden/
  fuzz/benchmarks/docs and F16 gap fold-in captured 2027-01-01; PR #13 code
  review clean after round 3; user implementation sign-off recorded 2027-01-02;
  merged as PR #13 (`fba5c66`).

## Sign-off

- F16 implementation: complete and user-signed-off 2027-01-01 (PR #11).
- F17 implementation: complete and user-signed-off 2027-01-01 (PR #12,
  merged `0ffef6d`).
- F18 implementation: complete and user-signed-off 2027-01-02 (PR #13, merged
  `fba5c66`).
- F19 implementation: captured on `feat/f19-semantic-index`; PR review and
  user sign-off pending.
- F27–F36: not started.
- Milestone 3: not complete.
