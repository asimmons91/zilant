# Milestone 2 Implementation Traceability and Sign-Off Support

- **Status:** Implementation complete pending maintainer/user final sign-off.
- **Decision log:** `docs/requirements/milestone-2-decisions.md` (M2-D1–M2-D22).
- **Requirement contracts:** F13 (`f13-rbs-parser-and-inline-dialect.md`), F14
  (`f14-mruby-core-profile-and-signature-packs.md`), F15
  (`f15-type-checker-and-cli-integration.md`).

## Requirement/evidence map

| Area | Implementation | Offline evidence/gates |
|---|---|---|
| F13 RBS parser/inline v1 | `internal/rbsparser`, `internal/rbssyntax`, `internal/inlinerbs`, `internal/rbsconformance` | F13 corpus/manifest/coverage (`docs/research/f13/coverage.json`), `rbs-coverage --check`, parser goldens/fuzz/benchmarks |
| F14 core profile/packs/joins | `internal/metadata` typed `rbs` schema/validation, `internal/rbssigs`, `internal/rbsprofile`, `internal/rbssigs/overlays`, embedded packs/manifest | `docs/rbs-coverage.json`, `rbs-packs --check`, F14 fixtures/tests, `rbs-profile --check` with local SDK/reference |
| F15 type model/checker/env | `internal/rbstypes`, `internal/typecheck` | `internal/rbstypes/types_test.go`, `internal/typecheck/review_fixes_test.go`, F15 corpus/manifest/coverage (`docs/research/f15/coverage.json`), matrix/unit/corpus tests, `FuzzTypeCheck`, `BenchmarkEnvironmentBuildProjectRBSInline`/`BenchmarkTypeCheck1000LineRuby` |
| F15 diagnostics/metadata/config | `internal/metadata/overlays/rules.json` + 7.25 pack, `internal/config` non-configurable rule tests | 28 rules (6 lint/8 syntax/10 rbs/4 types), config rejection tests |
| F15 CLI/fmt/doctor | `internal/cli/lint.go`, `types_analysis.go`, `fmt.go`, `doctor.go` | CLI integration/golden tests (including configured `paths`, stdin), `.rbs` refusal/passthrough, provider/filter/severity tests |
| F15 fixtures/licenses/docs | `testdata/fixtures/f15`, `NOTICE`, `docs/rbs.md`, `docs/cli.md`, `docs/config.md`, `docs/diagnostics.md`, `docs/metadata.md`, `docs/research/f15` | fixture manifest/license/policy validation, accepted zero-false-positive gate, negative fixtures each code |

## Acceptance evidence

- All F13/F14/F15 gates pass offline with no SDK, Ruby, network, or secrets:
  `go test ./...`, `go test -race ./...`, `go run ./cmd/zilant-tool verify`,
  `verify-policy`, `licenses --check`, `rbs-coverage --check`, `rbs-packs --check`.
- F15 false-positive gate: accepted synthetic corpus (2 accepted fixtures
  covering control flow, optional/union, blocks/yield, generics, aliases/use,
  inline constants, dynamic/unknown, Data/Struct gating) emits zero provider-
  `types` diagnostics and zero unintended `rbs` diagnostics when type diagnostics
  are enabled; 11 negative fixtures prove each `types/*` code and environment
  `rbs/*` diagnostic/severity mapping (including alias expansion, alias cycles,
  else-branch traversal, and inline constants); PR review regressions cover
  limits/nesting, embedded declarations, overload inheritance, singleton
  attributes, alias two-pass resolution, shadowing, constructor precedence,
  control-flow/ensure handling, and expression traversal.
- Performance: 1,000-line synthetic environment build + type check measured
  ~20.3 ms + ~2.5 ms on linux/amd64 Go 1.27.5 (provisional baselines committed),
  below the 150 ms DESIGN §1.8 lint envelope.
- Static/SDK boundary: embedded metadata/packs only at runtime; required CI and
  tests run offline without SDK/upstream/reference trees; maintainer extraction
  tooling remains outside required CI and no SDK/upstream content is committed.
- Review evidence: F13/F14 PR review loops and F15 implementation review tracked
  in the associated pull request history. PR #8 review round 1 findings were
  fixed with targeted regression tests (optional/union compatibility, embedded
  duplicate removal, cross-layer superclass override, control-flow/else/ensure
  traversal, numeric/percent/unary inference, explicit constructor `new`,
  explicit block returns, block/lambda shadowing, generic/kind/module-self
  conflicts, declaration/nesting limits, inline constants, superclass/alias
  unknown-name refs, overload inheritance, singleton attributes, assignment
  cascade suppression, nested expression traversal, alias expansion/cycles,
  and immutable method/type lookups). PR #8 review round 2 findings were fixed
  with regression tests (lambda return/scope and block-clause shadowing, lexical
  namespace resolution for types/superclasses, prepend/include/extends lookup
  order, class/module local scopes, explicit constant method receivers,
  method/class/module/lambda rescue/else/ensure traversal, malformed Ruby
  declaration/error-subtree exclusion, `use` duplicate/conflict/unresolved/
  ambiguous-wildcard diagnostics, generic variance/arity validation,
  cancellation propagation in environment/checker, static `alias_method`
  projection, and `docs/cli.md` provider/RBS updates).

## Sign-off

- F13: approved and merged.
- F14: approved and merged (PR #7).
- F15: implemented on feature branch; final user sign-off pending review.
