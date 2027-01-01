# Milestone 2 Implementation Traceability and Sign-Off Support

- **Status:** Complete — F13–F15 implemented, merged (PRs #6–#8), and final
  maintainer/user sign-off recorded 2027-01-01.
- **Decision log:** `docs/requirements/milestone-2-decisions.md` (M2-D1–M2-D22).
- **Requirement contracts:** F13 (`f13-rbs-parser-and-inline-dialect.md`), F14
  (`f14-mruby-core-profile-and-signature-packs.md`), F15
  (`f15-type-checker-and-cli-integration.md`).
- **Coverage reports:** F13 `docs/research/f13/coverage.json` (`zilant-tool
  rbs-coverage --check`), F14 `docs/rbs-coverage.json` (`zilant-tool rbs-packs
  --check`), F15 `docs/research/f15/coverage.json` (`zilant-tool f15-coverage
  --check`).

## Milestone 2 decision traceability (M2-D1–M2-D22)

| Decision | Implementation | Offline evidence/gate |
|---|---|---|
| M2-D1 | F13–F15 packages only; no F16/load-graph/LSP expansion | repository layout + `verify-policy` |
| M2-D2 | Sequential F13/F14/F15 contract docs, fixtures, code, PR history | F13 PR #6, F14 PR #7, F15 PR #8; `verify` |
| M2-D3 | `docs/research/f13–f15/` facts, manifests, derived coverage | source manifests, hashes, `verify-policy` |
| M2-D4 | `internal/rbsparser`, `internal/rbssyntax`, generated schema/visitors | F13 corpus/goldens/fuzz/benchmarks; `rbs-coverage --check` |
| M2-D5 | `docs/inline-rbs-v1.md`; `internal/inlinerbs` extraction | F13/F15 fixture corpora, inline tests |
| M2-D6 | Data/Struct extraction preserved; semantic inclusion gated by F14 availability | `featureAvailable`, F15 availability fixtures/tests |
| M2-D7 | Provider `rbs`/`types` rules; fixed `rbs` errors; configurable severity only for `types` | metadata pack 28 rules; config rejection tests |
| M2-D8 | Typed additive `rbs` metadata schema validation/canonical hashes | `internal/metadata`, pack/overlay checks, `verify-policy` |
| M2-D9 | Embedded canonical RBS packs; no runtime external reads | `internal/rbssigs/packs`, `rbs-packs --check`, policy size/embedded checks |
| M2-D10 | `mruby-core-profile` inventory/availability/provenance | embedded pack, `docs/rbs-coverage.json` |
| M2-D11 | Availability truthfulness (`available`/`absent`/`uncertain`) | profile validation + F15 availability fixtures/tests |
| M2-D12 | Signed/untyped availability coverage and canonical IDs | `internal/rbssigs` joins/coverage + `rbs-packs --check` |
| M2-D13 | Zilant-owned signatures, BSD-2 attribution, fixture manifests/NOTICE | `licenses --check`, fixture manifest policy |
| M2-D14 | M1 parser/comment APIs reused without schema/golden regressions | M1 conformance/golden/parity/benchmark tests |
| M2-D15 | Immutable per-scope environment, precedence/merge/use/alias/conflicts, no cache | `internal/typecheck` environment tests, coverage fingerprint |
| M2-D16 | Conservative local checking; unknown/untyped/dynamic dominance; no fixes | `internal/rbstypes` table tests, F15 accepted corpus zero-types gate |
| M2-D17 | Explicit F15-R4 inference/checking matrix and CLI integration | `docs/rbs.md`, negative fixtures per code, severity/filter/goldens |
| M2-D18 | CLI `.rbs`/inline/type lint integration through existing formats/filters/exits | `internal/cli` integration/golden tests, `.rbs`/stdin scopes |
| M2-D19 | `.rbs` passthrough/refusal and malformed-inline Ruby non-refusal in `fmt` | `internal/cli/fmt.go` tests, `fmt` cancellation tests |
| M2-D20 | Original MIT synthetic corpus, manifests, accepted/negative/fixture coverage | `testdata/fixtures/f15/`, `TestF15Corpus...`, `f15-coverage --check` |
| M2-D21 | Fuzz/golden/benchmark/race/limits/combined lint gates | `FuzzRBSParse`, `FuzzRBSInline`, `FuzzTypeCheck`, baselines, `verify` |
| M2-D22 | Versioned reports, traceability, review loop, sign-off checklist | coverage reports, this document, PR review records |

## Requirement traceability

### F13 — RBS parser and inline dialect

| Req | Implementation | Evidence/gates |
|---|---|---|
| F13-R1 | Package boundaries `internal/rbsparser`, `rbssyntax`, `inlinerbs`, `rbsconformance` | imports/repository policy |
| F13-R2 | Schema files + `internal/rbssyntaxgen` generated model/visitors | schema/generator tests, docs/goldens |
| F13-R3 | Pure-Go RBS lexer/parser/CST/AST/recovery/API | parser unit/corpus/golden/fuzz/benchmark tests |
| F13-R4 | RBS diagnostics/limits/cancellation/metadata rules | parser diagnostics tests, metadata pack validation |
| F13-R5 | Deterministic serializer and conformance verification | serializer goldens, `internal/rbsconformance` tests |
| F13-R6 | `docs/inline-rbs-v1.md` dialect spec | docs + extraction conformance tests |
| F13-R7 | `internal/inlinerbs` extraction over M1 AST/comments | inline extraction tests, F15 inline integration |
| F13-R8 | F13 fixtures/manifest/coverage/fuzz/benchmarks/parity | `testdata/fixtures/f13/`, `rbs-coverage --check`, `verify` |
| F13-R9 | Integration hooks/docs/sign-off support | `docs/rbs.md`, `docs/inline-rbs-v1.md`, PR history/sign-off |

### F14 — mRuby core profile and signature packs

| Req | Implementation | Evidence/gates |
|---|---|---|
| F14-R1 | Ownership/provenance/static source-of-truth boundaries | repository policy, no-SDK checks |
| F14-R2 | Typed metadata `rbs` schema/validation/canonicalization/rules | metadata tests, canonical pack hashes, `verify-policy` |
| F14-R3 | `mruby-core-profile` inventory/availability | embedded pack inventory, availability counts in coverage |
| F14-R4 | Curated embedded RBS signature packs | `internal/rbssigs/packs`, pack validation, `rbs-packs --check` |
| F14-R5 | Joins/canonical IDs/aliases/signature coverage | joins=2251/2251, `rbs-packs --check` |
| F14-R6 | Maintainer extraction/reference/optional probe/reports | maintainer-only tooling/tests, no required-CI SDK dependency |
| F14-R7 | Coverage report/versioning/licensing/docs | `docs/rbs-coverage.json`, BSD-2 attribution/NOTICE, docs |

### F15 — Type environment, checker, and CLI integration

| Req | Implementation | Evidence/gates |
|---|---|---|
| F15-R1 | Package layering/static boundaries; no new CLI commands/deps | imports/policy, `verify-policy`, `licenses --check` |
| F15-R2 | `internal/rbstypes`: immutable types, compatibility, aliases/cycles, render sanitization | `internal/rbstypes/types_test.go`, fuzz, docs/rbs |
| F15-R3 | `internal/typecheck` immutable environment, precedence/merge/use/alias/conflicts/Data-Struct gating/limits/coverage fingerprint | environment tests, accepted/negative corpus, invariants/limits tests |
| F15-R4 | Conservative local checker matrix over M1 AST | `internal/typecheck` matrix/regression tests, accepted zero-false-positive gate |
| F15-R5 | Provider `rbs` env codes + provider `types` codes/severity/config boundary | metadata 28 rules, config rejection tests, negative fixtures |
| F15-R6 | CLI lint `.rbs`/inline/type integration, filters/JSON/SARIF/exits/stdin/scopes | `internal/cli` integration/golden tests, combined lint benchmark |
| F15-R7 | `fmt` `.rbs` passthrough/refusal and malformed-inline Ruby non-refusal | `internal/cli` fmt tests, cancellation tests |
| F15-R8 | Representative corpus/false-positive gate/fuzz/goldens/benchmarks | `testdata/fixtures/f15/` (20 fixtures), `f15-coverage --check`, `FuzzTypeCheck`, baselines |
| F15-R9 | Docs/traceability/sign-off support | `docs/rbs.md`, `docs/cli.md`, `docs/config.md`, `docs/diagnostics.md`, `docs/metadata.md`, this document |

## Acceptance evidence

- All F13/F14/F15 gates pass offline with no SDK, Ruby, network, or secrets:
  `go test ./...`, `go test -race ./...`, `go run ./cmd/zilant-tool verify`,
  `verify-policy`, `licenses --check`, `rbs-coverage --check`, `rbs-packs --check`,
  `f15-coverage --check`.
- F15 false-positive gate: accepted synthetic corpus (6 accepted fixtures
  covering control flow, optional/union, blocks/yield, generics, aliases/use,
  inline constants, dynamic/unknown, Data/Struct gating, available/uncertain/
  absent profile behavior, BOM/CRLF, and runtime-unknown superclass/mixin plus
  truthiness operator fallbacks) emits zero provider-`types` diagnostics and
  zero unintended `rbs` diagnostics when type diagnostics are enabled; 14
  diagnostic fixtures prove exact code/severity/count/range/provider expectations
  for each `types/*` code and environment `rbs/*` diagnostic (including alias
  expansion, alias cycles, else-branch traversal, inline constants, malformed
  RBS/inline recovery, and invalid UTF-8); CLI goldens cover `rbs`/`types`
  text/JSON/SARIF/filters/threshold behavior; PR review regressions cover
  limits/nesting, embedded declarations, overload inheritance, singleton
  attributes, alias two-pass resolution, shadowing, constructor precedence,
  closure/block/method/class clauses, lexical namespaces/constants, mixin
  ordering/canonicalization, module functions, instance/singleton ivars,
  generic variance/arity/substitution, cancellation, `--fix` scope diagnostic
  retention, runtime-unknown handling, truthiness operators, explicit return
  deflection, untyped-parameter returns, multi-target `.rbs` environments,
  same-layer canonical conflicts, partial-environment caps, and expression
  traversal.
- Performance: 1,000-line synthetic environment build + type check measured
  ~21 ms + ~1.9 ms, and full CLI lint with type diagnostics ~27 ms / ~73 MB /
  ~329k allocs on linux/amd64 Go 1.27.5 (provisional local-dev baselines
  committed in `benchmarks/baselines.json`), below the 150 ms DESIGN §1.8 lint
  envelope.
- Static/SDK boundary: embedded metadata/packs only at runtime; required CI and
  tests run offline without SDK/upstream/reference trees; maintainer extraction
  tooling remains outside required CI and no SDK/upstream content is committed.
- Review evidence: F13/F14 PR review loops and F15 PR #8 implementation review
  tracked in PR history. PR #8 review rounds 1–10 findings and fixes are
  recorded in the PR review/comment history (round 5 final findings were posted
  for manual review before explicit continuation). Rounds 6–10 fixed
  cross-layer pre-indexing; parameter/local assignment and control-flow flow
  (branches/elsif, modifiers, short-circuit, loops, case, rescue/else/ensure,
  returns); visibility/module_function wrappers; inline override inheritance;
  self bindings and generic bounds/defaults; declaration limits/cancellation;
  alias resolution/cycles/generic conflicts/class-vs-alias collisions and
  order-independent invalidation; destructured/rest/default/block-declared
  parameters; compatibility union/nil/bool edges; CLI scope diagnostic
  attribution and cancellation; concurrent-reader race coverage; and CLI docs
  synchronization. The authorized review/fix loop cap was reached after round
  10 with all reported round-10 findings fixed. Follow-up review fixes then
  addressed optional/NilClass compatibility, unresolved generic suffix
  variance lookup, method type-parameter shadowing during receiver generic
  substitution, and setter-assignment (`self.x = value`) method-call checking.
  A further follow-up fixed defaulted generic arity ranges/default substitution
  and indexed-method (`[]`/`[]=`) checking. Final review/sign-off was recorded
  on 2027-01-01 after PR #8 merged as commit `6b11626`.

## Sign-off checklist

- [x] F13 requirement implementation, fixtures, coverage, docs, and gates complete.
- [x] F14 core profile/signature packs/joins, coverage, docs, and gates complete.
- [x] F15 type model/environment/checker/CLI/fmt/config/metadata/fixtures/docs complete.
- [x] Required offline gates pass with no SDK/network/secrets.
- [x] False-positive accepted corpus gate and exact negative fixture ranges pass.
- [x] F15 coverage report regenerates deterministically via `zilant-tool f15-coverage`.
- [x] Race/fuzz/benchmark/baseline/limits/cancellation gates pass.
- [x] Maintainer/user final sign-off recorded 2027-01-01 before declaring Milestone 2 complete.

## Sign-off

- F13: approved and merged (PR #6).
- F14: approved and merged (PR #7).
- F15: approved and merged (PR #8, merge commit `6b11626`).
- Milestone 2: final maintainer/user sign-off recorded 2027-01-01.
