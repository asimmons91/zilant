# Milestone 3 Implementation Traceability and Sign-Off Support

- **Status:** In progress — F16 fact-pin implementation captured 2027-01-01,
  PR #11 code review clean (round 4), and user implementation sign-off recorded
  2027-01-01; ready to merge. F17–F19 and F27–F36 implementation has not
  started. Milestone 3 is not complete.
- **Decision log:** `docs/requirements/milestone-3-decisions.md` (M3-D1–M3-D22).
- **Requirement contracts:** F16 (`f16-m3-fact-pin-research.md`), F17
  (`f17-metadata-contract-curation.md`), F18
  (`f18-file-roles-load-graph.md`), F19
  (`f19-workspace-semantic-index.md`), F27–F31, and F32–F36.
- **F16 artifacts:** `docs/research/m3/` (`load-graph-facts.md`,
  `metadata-contract-inventory.md`, `provider-facts.md`,
  `formatter-edge-cases.md`, `gap-register.md`, `source-manifest.yaml`,
  `README.md`).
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

## Sign-off

- F16 implementation: artifacts and offline validation captured 2027-01-01;
  PR #11 code review clean after round 4; user implementation sign-off recorded
  2027-01-01; ready to merge after green CI.
- F17–F19 and F27–F36: not started.
- Milestone 3: not complete.
