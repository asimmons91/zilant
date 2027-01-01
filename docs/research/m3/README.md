# Milestone 3 Fact-Pin Research Addendum (F16)

- **Status:** F16 research artifacts captured 2027-01-01 on branch
  `docs/f16-m3-fact-pin` (base `250e8bd539e9f01652021445e876353c1684f549`),
  PR #11 review clean (round 4); user implementation sign-off recorded
  2027-01-01; ready to merge after green CI.
- **Purpose:** Resolve the focused M3 behavioral/contract/evidence questions
  required by M3-D2/F16-R1–R8 before F17–F19 and F27–F36 implementation. This
  directory contains derived facts, citations, gap inventory, and provenance
  only; no SDK content is copied and no runtime/CLI/metadata/parser behavior is
  added.
- **Constraints:** read-only source inspection; no DragonRuby/project/engine/
  DXC/shadercross/Ruby/compiler execution; no network; no new runtime
  dependencies. All SDK-derived facts cite `$SDK` source paths with line ranges;
  the local SDK remains gitignored and is never committed.

## Artifact index

| Artifact | Purpose | Primary consumers |
|---|---|---|
| [`load-graph-facts.md`](load-graph-facts.md) | Static call forms/folding, game-root vs containing-file bases, extension/.rbc preference, boot/special/test timing, duplicate/cycle/return facts, F18 implementation pins, M3-LG-001..040 | F18, F19, F27/F28 rules needing roles/reachability, F33/F34/F36 shader require boundary |
| [`metadata-contract-inventory.md`](metadata-contract-inventory.md) | Quantitative inventory/gap analysis of committed `dragonruby-7.25` metadata against all 12 starter rules and F32–F36, existing ID preservation, M3-GAP-007..019 | F17, F19, F27/F28, F32–F36 |
| [`provider-facts.md`](provider-facts.md) | Settled vs open config/asset/HLSL facts, all 12 config parser ambiguous/verify items, wrapper/toolchain/preprocessor/uniform/annotation unknown statuses, M3-GAP-020..029 | F32, F33, F34–F36, F17 |
| [`formatter-edge-cases.md`](formatter-edge-cases.md) | Non-normative formatter edge cases mapped to F29/F30/F31/F36, existing preservation facts vs open style/validation questions, original synthetic MIT examples, M3-GAP-030..039 | F29 style spec, F30, F31, F36 |
| [`gap-register.md`](gap-register.md) | Single consolidated M3-GAP-001 through M3-GAP-039 register with evidence, consumers, owners, blocking/deferred classification, conservative behavior, cross-reference notes, fold-in checklist | F16-R7, F17–F19/F27–F36 implementation gating, traceability |
| [`source-manifest.yaml`](source-manifest.yaml) | Deterministic schema-version 1 provenance: capture/base commit, SDK release/build/tier, SHA-256 for all cited SDK and repository inputs, reused external source provenance, empty approved-probe list, embedded synthetic-example provenance | F16-R2/R8, CI policy validation, release/traceability audit |
| `README.md` | This index, consumer/fold-in map, verification/evidence checklist | reviewers/maintainers/F16–F36 consumers |

## Gap summary

- **Load graph (6):** M3-GAP-001..006 — native reload/evaluation/return semantics, FFI path normalization/case/backslash/absolute/symlink behavior, override/receiver edge forms, auto-test recursion/timing, conditional-special triggers, and `main.rb`+`.rbc`/explicit-test edge states. Conservative F18 behavior uses static pinned facts only; no runtime simulation.
- **Metadata contracts (13):** M3-GAP-007..019 — callable contracts, closed hash/enum/range schemas, API tier/lifecycle/replacement data, mRuby absent-stdlib evidence, legacy asset annotation migration/`symbolsAllowed`, shader suffix metadata, config schema fields, provider rule/registry metadata, HLSL profile/contract fields, typed query/join/gating projections, and coverage reconciliation. Blocking gaps keep affected rules/providers silent or deferred until F17 curation.
- **Providers (10):** M3-GAP-020..029 — HLSL toolchain/wrapper/preprocessor/advanced-language/uniform-wrapper/rule-ID gaps; config native-parser backlog and missing metadata fields; asset runtime/suffix and annotation-candidate gaps. Locked F01/M3 conservative behavior applies; no evidence/status is promoted here.
- **Formatter (10):** M3-GAP-030..039 — comment/header placement, literal/quote/heredoc/percent/interpolation, file-edge/`__END__`, Ruby structural layout, RBS layout, HLSL non-preprocessor/preprocessor/refusal details, validation/equivalence/idempotence, and shared width/line-ending/blank-line matrix. These are F29 style-spec (and F34-fact-dependent F36 finalization) blockers; no normative style is decided here.

All 39 gaps remain recorded as `blocking`, `style-spec-blocking`, or
`deferred-conservative`; none is silently closed. See
[`gap-register.md`](gap-register.md) for cross-reference deduplication
(e.g., M3-GAP-016/025, 014/027, 013/028, 012/029) and the fold-in checklist.

## Fold-in and consumer handoff

- **F18:** concrete load-graph facts folded 2027-01-01 into
  `docs/requirements/f18-file-roles-load-graph.md` (call forms/folding,
  extension/.rbc preference, containing-file base, boot/special/test timing,
  duplicate/cycle statuses); open native details remain M3-GAP-001..006.
- **F17/F19/F27/F28/F29–F36:** each requirement document records an F16 fold-in
  note referencing the relevant fact sheet/gaps without changing approved scope
  or decisions. F16 metadata inventory/provider facts do not promote any
  `uncertain`/`observed`/`unverified`/`partial` data to confirmed.
- **Decision log:** `docs/requirements/milestone-3-decisions.md` contains the
  F16 implementation fold-in summary; no M3-D1–M3-D22 decision changed.
- **Traceability:** `docs/requirements/milestone-3-traceability.md` tracks F16
  requirement/decision evidence and review/sign-off status; F17+ sections are
  added as those features land.
- Dependent implementation remains gated on the relevant F16 fold-in and gap
  resolution/curation; where evidence is absent, the consumer uses the
  conservative/silent behavior recorded in the gap register.

## Offline verification and F16 acceptance evidence

Run from repository root (no SDK/network/execution required):

```sh
go test ./internal/policy
go test ./...
go run ./cmd/zilant-tool verify
```

`internal/policy/f16_research.go` (invoked by `VerifyRepository` /
`zilant-tool verify` and its tests) validates offline:

- all six required artifacts + README exist under `docs/research/m3/` and only
  allowed text documentation/manifest files are present there;
- `source-manifest.yaml` schema version/capture/branch/base commit/SDK identity/
  hashes/reused external provenance shape and deterministic syntax;
- `repo_file_hashes` SHA-256 values match the current regular repository input
  files, and fixture provenance uses approved permissive licenses in
  `docs/research/m3/` or `testdata/fixtures/`;
- every `$SDK` citation path referenced by the research Markdown has a
  corresponding SHA-256 entry in the manifest (no unhashed SDK source claim);
- all `M3-GAP-NNN` references resolve uniquely to populated rows in
  `gap-register.md` (ID/topic/evidence/consumers/owner/blocking/resolution) and
  the register covers the contiguous `M3-GAP-001..M3-GAP-039` range;
- required fact/citation index and formatter/provider/metadata evidence markers
  are present, every load-graph fact index row (`M3-LG-001..M3-LG-040`) carries
  a citation/open status, and `milestone-3-traceability.md` records F16 evidence;
  no fixture/SDK content is added.

**Acceptance checklist (F16-R1–F16-R8):**

| Requirement | Evidence |
|---|---|
| F16-R1 scope/non-shipped boundary | Only `docs/research/m3/` artifacts, requirement fold-in notes, `docs/ci.md`/`AGENTS.md`/traceability docs sync, and `internal/policy` offline check/tests changed; no runtime/metadata pack/CLI/formatter/LSP logic. |
| F16-R2 sources/citations/manifest | `source-manifest.yaml`; every fact sheet cites pinned SDK/repo sources or marks open/gap; no SDK content copied; no probes executed (`approved_probes: []`). |
| F16-R3 load-graph facts | `load-graph-facts.md` M3-LG-001..040 + fact/citation index + F18 pins + open gaps M3-GAP-001..006. |
| F16-R4 metadata inventory | `metadata-contract-inventory.md` quantitative snapshot, 12-rule/provider matrix, ID preservation, M3-GAP-007..019. |
| F16-R5 provider facts | `provider-facts.md` settled/open split, 12-item config backlog, HLSL/config/asset gaps M3-GAP-020..029. |
| F16-R6 formatter edge cases | `formatter-edge-cases.md` mapped to F29–F31/F36, preservation facts vs open style choices, original synthetic MIT examples, M3-GAP-030..039. |
| F16-R7 gap register/fold-in | `gap-register.md` unique populated M3-GAP-001 through M3-GAP-039 rows + cross-refs + fold-in checklist; F18/F17/F19/F27–F36 fold-in notes + decision-log summary; no approved decision changed. |
| F16-R8 reproducibility/checks/sign-off | Read-only reproduction commands in metadata inventory; offline policy check/tests; this README; PR #11 review clean (round 4); user implementation sign-off recorded 2027-01-01. |

No normative style choices are made in these artifacts; F29 owns
`docs/formatter-style-spec.md` and F34/F36 own HLSL style finalization evidence.
