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
| F15 type model/checker/env | `internal/rbstypes`, `internal/typecheck` | `internal/rbstypes/types_test.go`, `internal/typecheck/review_fixes_test.go`, F15 corpus/manifest/coverage (`docs/research/f15/coverage.json`), matrix/unit/corpus tests, `FuzzTypeCheck`, `BenchmarkEnvironmentBuildProjectRBSInline`/`BenchmarkTypeCheck1000LineRuby`, plus CLI `BenchmarkLintWithTypeDiagnostics1000Lines` |
| F15 diagnostics/metadata/config | `internal/metadata/overlays/rules.json` + 7.25 pack, `internal/config` non-configurable rule tests | 28 rules (6 lint/8 syntax/10 rbs/4 types), config rejection tests |
| F15 CLI/fmt/doctor | `internal/cli/lint.go`, `types_analysis.go`, `fmt.go`, `doctor.go` | CLI integration/golden tests (including configured `paths`, stdin), `.rbs` refusal/passthrough, provider/filter/severity tests |
| F15 fixtures/licenses/docs | `testdata/fixtures/f15`, `NOTICE`, `docs/rbs.md`, `docs/cli.md`, `docs/config.md`, `docs/diagnostics.md`, `docs/metadata.md`, `docs/research/f15` | fixture manifest/license/policy validation, accepted zero-false-positive gate, negative fixtures each code |

## Acceptance evidence

- All F13/F14/F15 gates pass offline with no SDK, Ruby, network, or secrets:
  `go test ./...`, `go test -race ./...`, `go run ./cmd/zilant-tool verify`,
  `verify-policy`, `licenses --check`, `rbs-coverage --check`, `rbs-packs --check`.
- F15 false-positive gate: accepted synthetic corpus (6 accepted fixtures
  covering control flow, optional/union, blocks/yield, generics, aliases/use,
  inline constants, dynamic/unknown, Data/Struct gating, available/uncertain/
  absent profile behavior, BOM/CRLF, and runtime-unknown superclass/mixin plus
  truthiness operator fallbacks) emits zero provider-`types` diagnostics
  and zero unintended `rbs` diagnostics when type diagnostics are enabled; 14
  diagnostic fixtures prove exact code/severity/count/range/provider expectations
  for each `types/*` code and environment `rbs/*` diagnostic (including alias
  expansion, alias cycles, else-branch traversal, inline constants, malformed
  RBS/inline recovery, and invalid UTF-8); CLI goldens cover `rbs`/`types`
  text/JSON/SARIF/filters/threshold behavior; PR review regressions cover
  limits/nesting, embedded declarations, overload inheritance, singleton
  attributes, alias two-pass resolution, shadowing, constructor precedence,
  closure/block/method/class clauses, lexical namespaces/constants, mixin
  ordering/canonicalization, module functions, instance/singleton ivars,
  generic variance/arity, cancellation, `--fix` scope diagnostic retention, and
  expression traversal.
- Performance: 1,000-line synthetic environment build + type check measured
  ~20.3 ms + ~2.5 ms, and full CLI lint with type diagnostics ~26 ms / 72.6 MB
  / 325k allocs on linux/amd64 Go 1.27.5 (provisional baselines committed),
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
  projection, and `docs/cli.md` provider/RBS updates). PR #8 review round 3
  findings were fixed with regression tests (nested closure return scopes,
  mixin/superclass/class-alias canonicalization, CLI `--fix` scope-diagnostic
  preservation and path attribution, keyword-hash arity ambiguity, instance vs
  singleton/class ivars, module_function instance lookup, lexical/use-imported
  alias cycle detection, checker lexical constant/receiver resolution, coverage
  source hashes/profile/availability/fingerprint metadata, cancellation/linear
  cycle traversal and Ruby walk cancellation, expanded fuzz seeds/invariants,
  exact corpus count/range assertions, CLI RBS/type-output goldens, combined
  CLI lint benchmark/baseline, malformed/encoding/availability fixtures, and
  absolute `[rbs] paths` resolution). PR #8 review round 4 findings were fixed
  with regression tests (plain Ruby runtime superclass/mixin refs excluded from
  `rbs/unknown-name`, truthiness-aware `||`/`&&`, explicit return deflection,
  RBS untyped-parameter return preservation, all-target environment
  precollection, lexical constant scoping, canonical use/alias-aware same-layer
  conflicts with alpha-normalized generics, receiver generic substitution and
  canonical namespaced aliases, limit partial-environment resolution
  suppression, linear member-alias resolution, rune-safe/sanitized type
  rendering, `fmt` stdin cancellation, deterministic F15 coverage policy
  validation, expanded fuzz invariants, and accepted runtime-unknown/operator
  corpus fixture).

## Sign-off

- F13: approved and merged.
- F14: approved and merged (PR #7).
- F15: implemented on feature branch; final user sign-off pending review.
