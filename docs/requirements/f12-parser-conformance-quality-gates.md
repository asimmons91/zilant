# F12 — Conformance, Quality Gates, and Consumer Contracts

- **Status:** Approved (user sign-off 2026-12-31; all review questions resolved;
  Milestone 1 planning decisions D1–D22 recorded in
  `docs/requirements/milestone-1-decisions.md`)
- **Milestone:** 1 — Language and parser foundation
- **Type:** Quality/conformance/contracts foundation (offline conformance
  harness, fixtures/expectations/coverage validation, fuzz/golden/benchmark
  gates, cross-platform parity, consumer contracts, documentation/traceability/
  sign-off)
- **Design references:** `docs/DESIGN.md` §§1.5, 1.8, 3.2, 3.7, 7.6–7.7
- **Inputs:** Approved F01 research/decisions, F02 build/CI/release/fixture/
  fuzz/benchmark policy, F03–F07 contracts, F08 profile/delta/corpus/provenance,
  F09 lexer/source/encoding, F10 schema/parser/tree/API/CLI wiring, F11
  recovery/diagnostics/limits/refusal, and Milestone 1 planning decisions
  D1–D22
- **Consumers:** F08–F11 implementation/verification directly; F03 CLI/lint/fmt,
  F05 metadata, F13–F15, F20+, F27–F36 consumers; release/CI/maintainers

## 1. Purpose

Define and implement Zilant’s Milestone 1 conformance/quality-gate layer:
offline conformance harness over committed F08 corpus/expectations/delta
coverage, fixture provenance/licensing/manifest validation, fuzz/golden/benchmark
suites and parser performance envelope/baseline policy, cross-platform/encoding
parity and CI placement, consumer contract tests/mocks for CLI/F06/F07/F13+/
F20+/F27+ interfaces, maintainer refresh workflow documentation, and the
documentation/traceability/M1 sign-off bundle.

F12 validates/gates and documents F08–F11 artifacts; it does not own language
profile facts/corpus content (F08), lexer/tokenization/encoding (F09), parser/
schema/tree/API implementation (F10), recovery/diagnostic policy implementation
(F11), reference mRuby reconstruction (F08 maintainer-only), or downstream
RBS/type/lint/formatter/LSP feature logic.

## 2. Locked inputs and constraints

- **Scope/ownership (D1/D2):** M1 is F08–F12 parser/language foundation; F12
  owns conformance/fuzz/golden/benchmark/consumer-contract gates, cross-platform
  parity verification, documentation/traceability and M1 sign-off evidence; no
  feature logic or reference oracle building in required CI.
- **Offline CI/conformance authority (D20, F02):** committed delta manifest/
  fact sheet/provenance and corpus fixtures/expectations are the required-CI
  authority; required public CI/tests never fetch/build/run reference mRuby,
  never require SDK/Ruby/network/secrets, and never compare reference AST/error
  snapshots; maintainer-only `zilant-tool` reference workflow verifies/drifts
  locally/externally with explicit `--write`.
- **Fixture/corpus policy (D10, F01-FIX-02..05):** original synthetic MIT fixtures
  (project MIT license) or minimal verified-permissive imports with per-file
  source/revision/license/attribution/provenance; no Prism snapshots vendored in
  M1; no SDK samples/docs/patches/binaries/reference source; every file under
  fixture root manifested; `internal/fixtures` allowlist/validation plus
  expectation/delta metadata schema checks; NOTICE/attribution updates.
- **Conformance/acceptance bar (D9):** full bundled 7.25 syntax conformance:
  all F08 accepted fixtures parse with no syntax/encoding error + lossless tree;
  all rejected fixtures fail with expected Zilant diagnostic code/category/range;
  every F08 delta maps to ≥1 fixture/test; no known valid target syntax rejected/
  known invalid corpus syntax accepted; no unresolved facts affecting bundled
  target-syntax acceptance/classification; no known valid-syntax gap at M1
  sign-off.
- **Fuzz/golden/benchmark contracts (D21):** mandatory `FuzzParse` (+ `FuzzLexer`
  if standalone) invariants/seeds; 5s fuzz-smoke existing job + normal seed tests;
  generated deterministic versioned pretty JSON goldens under
  `testdata/goldens/parser/` with `UPDATE_GOLDENS=1` only; parser benchmarks
  (`BenchmarkParse1000Line`/large-flat/malformed recovery) envelope ≤30 ms median
  for 1000-line on GitHub Linux amd64 CI/near-linear scaling; initial baseline
  entries `benchmarks/baselines.json` schema go1.27.5/linux/amd64/runner class
  from ≥5 samples, `provisional:false` once stable, F02 >20% ns/op (and >20%
  bytes/allocs memory-gated) regression gate; other platforms report-only until
  baseline; no flaky wall-clock unit assertions.
- **Cross-platform/CI placement (D22):** full parser suite runs natively on PR
  Linux amd64/arm64 (`ubuntu-24.04`, `ubuntu-24.04-arm`) and main push full
  matrix (`macos-15`, `macos-15-intel`, `windows-2022`); byte-exact UTF-8/LF
  fixtures protected from checkout EOL conversion (`.gitattributes` as needed);
  parser operates on bytes with OS-independent output/ranges/messages; mandated
  encoding/BOM/CRLF/CR/magic-comment/multibyte/astral/tab/invalid-UTF-8 parity
  tests; concurrent Parse race test; no new PR OS jobs; no SDK/network/Ruby.
- **Maintainer workflow/reference env (D6/D20):** maintainer-only reconstruction
  tooling documented; external workspace outside checkout, pinned upstream/
  patch hashes, documented host prerequisites (Git, C toolchain, upstream-mruby
  build dependency such as Ruby/rake); no SDK/reference artifacts committed; no
  auto-commit; `--check`/`--write` gating; cleanup.
- **Diagnostics/provider/config boundary (D18/D19):** syntax diagnostics fixed
  provider `syntax`, metadata registry/SARIF/filter validation, `[lint.rules]`
  only provider-`lint` rules; CLI filters per-invocation only; formatter refusal
  independent; inline directives raw only.
- **Scope exclusions (D1):** no RBS/types/core profile (F13–F15), semantic
  symbol/load graph, lint rules, real formatter logic, LSP capabilities; no new
  CLI commands/flags; no new dependencies/vendoring/cgo/WASM/runtime network.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Offline conformance harness | F12 tests reading committed F08 corpus/manifest/expectations/delta metadata; Zilant parser acceptance/rejection/diagnostic/range/lossless assertions; delta coverage/profile-ID/expectation validation; recovery/encoding/limit fixture checks; deterministic reports/failures |
| Fixture/manifest/expectation validation | Extended `internal/fixtures`/new F12 schema validation for `testdata/fixtures/f08/` manifest + expectation/delta mapping metadata, license/NOTICE/attribution/size/path checks, no SDK/Prism/raw-unverified contamination |
| Fuzz suites/gates | `FuzzParse` mandatory (+ `FuzzLexer` standalone) invariants/seeds, normal seed regression on all platforms, existing fuzz-smoke discovery/5s execution/timeout compliance, no new fuzz job/network/SDK |
| Golden suites/harness | Generated deterministic versioned pretty JSON format, `internal/golden` explicit-update tests/goldens under `testdata/goldens/parser/` for representative basic/trivia/BOM/CRLF/heredoc/regex/percent/recovery/unsupported/encoding/limit cases |
| Benchmark/envelope/baseline | Parser benchmarks (1000-line/large-flat/malformed recovery + optional lexer), report/allocs, 30 ms/linear-scaling envelope verification/recording, committed baseline entries for go1.27.5/linux/amd64/github-actions-linux-amd64, >20% regression gate integration/tests, bench-smoke reporting |
| Cross-platform parity/CI integration | Encoding/position/parity matrix + golden/expected-output identity across OS; byte-exact fixtures/.gitattributes; native PR Linux/main mac+win test placement, race tests, no platform skips/SDK/network; CI workflow/policy updates |
| Consumer contract tests/mocks | CLI default analyzer/formatter + injectable hook compatibility/refusal/exit/stdin/JSON/SARIF; F06/F07 metadata/discovery/ResolvedEngine/language-profile integration; F13+/F20+/F27+ comment/require/AST/NodeAt/TokenAt/Range/visitor/diagnostic/provider-rule contracts/mocks |
| Maintainer workflow/docs/traceability | `docs/parser.md`, `docs/diagnostics.md`, `docs/research/f08/` links, cli/config/metadata/contributing/ci/design/F02–F05 updates, decision-log fold-in, D/R-ID traceability matrix, maintainer reference/corpus/golden/baseline refresh runbooks, M1 sign-off checklist/evidence |
| Tests/docs/CI gates | Fake-runner/manifest/expectation tamper tests, benchmark baseline tests, parity/race/golden/fuzz/consumer tests, offline/no-SDK/no-network/no-dependency policy checks, M1 acceptance/review sign-off |

## 4. Functional requirements

### F12-R1 Scope, ownership boundary, and gate contracts

- F12 owns: offline conformance harness/expectation/coverage validation, fixture/
  manifest/license/expectation schema validation, fuzz/golden/benchmark quality
  gates/envelope/baseline policy, cross-platform/encoding parity verification and
  CI test placement, consumer contract tests/mocks, documentation/traceability/
  M1 sign-off evidence.
- F12 does **not** own: profile facts/reconstruction/corpus content creation
  (F08), lexer/encoding implementation (F09), parser/schema/tree/API/CLI wiring
  implementation (F10), recovery/diagnostic catalog implementation (F11),
  reference mRuby build/execution in required CI, RBS/types/lint/formatter/LSP
  features. F12 validates/gates and documents those contracts.
- F12 tests/commands must run offline in required CI/public matrix without SDK/
  secrets/network/Ruby/self-hosted runners; maintainer reference verification
  remains optional/external per F08.
- **Acceptance:** boundary/interface tests/docs show F12 consumes F08–F11
  artifacts and fails honestly on missing/corrupt manifests/expectations/profile/
  coverage; no parser/lexer/reference implementation duplicated in F12.

### F12-R2 Offline conformance harness, expectations, and delta coverage

- Implement F12 conformance tests (normal `go test ./...`/tooling checks) that
  load committed `testdata/fixtures/f08/` fixtures/manifest/expectations/delta-
  mapping and delta manifest/profile metadata:
  - for each accepted fixture: parse with exact 7.25 profile, require no syntax/
    encoding error diagnostics, `FullyParsed=true`, lossless byte reconstruction/
    CST invariants;
  - for each rejected fixture: require rejection with expected diagnostic code/
    category and expected range/classification per expectation metadata; exact-
    profile divergent constructs require targeted `mruby/unsupported-syntax`
    with expected node/range; non-exact profile suppression fixtures verify
    version-sensitive classification suppression per D7/D8;
  - reference-oracle accept/reject and Zilant-only recovery/encoding/limit
    fixtures distinguished by tags; recovery fixtures assert bounded partial
    trees/diagnostic ranges/codes/`FullyParsed` refusal invariants; no reference
    error-message/tree parity.
- Delta/feature coverage validation: every F08 delta ID maps to ≥1 fixture or
  explicit F12 parser test/coverage entry; every fixture manifest/corpus ID maps
  to profile/delta/features; every expected profile ID/release version exists in
  metadata `language` section; coverage report machine-readable/deterministic;
  uncovered delta/profile/fixture or unknown expectation IDs fail CI. M1 sign-off
  requires no unresolved facts affecting bundled 7.25 target-syntax acceptance/
  rejection/classification and no known valid target-syntax gap (D9).
- Conformance failures report fixture ID/path/expected-vs-actual code/range/
  invariant deterministically without host paths/secrets/SDK content.
- **Acceptance:** tests with fixture corpus/expectations/delta metadata prove
  pass cases and failures for wrong accept/reject, wrong code/range, missing
  delta coverage, unknown profile/delta/fixture IDs, tampered expectations,
  non-exact suppression; offline run passes on all CI platforms; no reference/
  network/SDK dependency.

### F12-R3 Maintainer reference workflow validation and offline/CI split

- F12/F08 tests validate maintainer-only reference workflow contracts using
  fake/local harness/runner fixtures (no SDK/network required): pinned upstream/
  patch hash/order validation, `--check` drift detection, explicit `--write`
  gating, external workdir/cleanup, acceptance/rejection mismatch/coverage
  reporting, prerequisite failure messages; no auto-commit/push/upload.
- Required CI validates committed derived artifacts only (no reference build/
  execution/network/SDK/Ruby); CI policy/workflow checks ensure no reference/
  SDK steps/artifacts/caches/secrets in required jobs; maintainer refresh docs
  explain `--check`/`--write`/review/provenance steps and required-CI limitation.
- Any expectation/fact/fixture change requires committed reviewed artifacts with
  manifest/provenance/coverage updates; no generated-at-test-time expectations/
  reference snapshots.
- **Acceptance:** fake-runner workflow tests/tamper/drift tests; CI policy check
  confirms offline/no-SDK/no-network no reference execution; docs/runbook tests/
  links; no reference AST snapshots committed.

### F12-R4 Fixture provenance, licensing, manifest, and expectation schema

- Validate all F08-F12 fixture areas with `internal/fixtures` plus F12 corpus/
  expectation validation:
  - manifest required fields/path/license allowlist/original vs
    verified-permissive revision/attribution/origin/purpose; all files under
    fixture root manifested; forbidden SDK/binary/sample patterns/size limits;
    no unmanifested files;
  - separate manifested JSON expectation/delta-mapping file
    (`testdata/fixtures/f08/corpus.json`) with provenance/schema-version
    validation; fixture IDs unique; expectation outcome/code/category/range/tag
    schema validated; delta/profile references exist; no contradictory
    expectations; imported fixture copyright/attribution recorded in manifest
    `origin` and `corpus.json`;
  - imported upstream mRuby tests minimal/parser-relevant with per-file
    verified license/attribution/revision/path/NOTICE coverage; original fixtures
    source original/MIT; no Prism snapshots/SDK materials/raw unverified imports.
- Extend `internal/fixtures`/new schema/tests/docs as needed (preserving existing
  flat manifest compatibility; expectation/delta mapping metadata lives in the
  separate manifested `corpus.json` validated by F12 schema; attribution/
  copyright recorded in manifest `origin` and `corpus.json`; update fixture
  manifest/validator tests/docs).
- **Acceptance:** manifest/fixture/expectation/license tests cover missing/
  duplicate/unmanifested/forbidden/size/attribution/license/invalid expectation/
  delta-reference/unknown-profile cases and valid corpus/NOTICE; fixture policy
  check runs offline in required CI.

### F12-R5 Fuzz suites, invariants, seeds, and CI behavior

- Require/verify parser/lexer fuzz targets per D21:
  - `FuzzParse` (arbitrary `[]byte`, exact profile): invariants no panic/hang,
    non-nil Result for source within limits, lossless reconstruction/raw-error
    coverage (including invalid UTF-8/BOM/CRLF/malformed), bounded deterministic
    sorted/deduped diagnostics with valid in-source ranges/catalog codes,
    `FullyParsed` consistency, deterministic serialized output repeatability,
    depth/token/input/diagnostic limits graceful `syntax/limit-exceeded`/
    no stack overflow, cancellation responsiveness where exercised;
  - `FuzzLexer` if lexer has independent API: token/trivia reconstruction for
    valid UTF-8, progress, limits, no panic/hang; parser integration covers
    context modes.
- Seed corpus via `f.Add`/Go seed corpus from committed conformance/golden/
  malformed/encoding/BOM/CRLF/magic-comment/heredoc/regex/percent/interpolation/
  deep-nesting/large-token/invalid-UTF8/unsupported/EOF/limit cases; normal
  `go test ./...` runs seeds on every native platform; extended fuzzing local/
  manual optional.
- Existing `fuzz-smoke` job discovers/runs every `Fuzz*` target for 5s on Linux
  amd64 without new job/network/SDK; aggregate target is ~2 minutes or less per
  F02-R7 (if exceeded, split/parallelize or revise policy per F02-R7) while
  fitting the existing 5-minute job timeout; no-target report stays failure.
- **Acceptance:** fuzz invariant helpers/seed tests/command discovery tests pass;
  target files/seed corpus committed and normal tests exercise seeds; fuzz-smoke
  config/job test/timeout policy validated; no crash/hang on corpus/fuzz.

### F12-R6 Golden suites, serialization format, update policy, and coverage

- Generate/verify canonical parser goldens using F10 generated deterministic
  serializers per D13/D21:
  - format: versioned JSON (`schemaVersion`/serializer version explicit),
    pretty-printed 2-space indent, LF line endings/trailing newline, deterministic
    field/array order, ASCII/UTF-8 stable output; selected CST/AST/tokens/trivia/
    diagnostics views include node/token kinds, byte spans, flags (trivia/
    comment/error/unsupported/missing/synthetic), profile ID/confidence,
    diagnostic code/severity/range/message, byte offsets; no host paths/times/
    map-order/platform values;
  - required representative golden cases: basic program CST+AST/tokens with
    comments/whitespace/blank lines; strings/heredocs/interpolation/regex/percent/
    symbols/numerics/operators/keywords; BOM+CRLF+shebang/magic-encoding warning;
    malformed recovery cases (missing/unmatched delimiters/end, unterminated
    constructs, unexpected token/EOF, invalid literal, missing/synthetic nodes);
    exact-profile `mruby/unsupported-syntax` node/diagnostic and non-exact profile
    suppression; invalid UTF-8 result; limit-exceeded result;
  - stored under `testdata/goldens/parser/`; `internal/golden` normal/CI never
    auto-updates; only explicit `UPDATE_GOLDENS=1` updates; diffs reviewed/deterministic
    cross-platform; large corpus uses expectation/invariant tests not full
    snapshots; golden schema changes update version/docs/tests.
- **Acceptance:** golden suite/format/update-policy tests cover all required
  cases and verify no auto-update/OS-dependent paths/JSON schema version/
  determinism; cross-platform CI golden runs identical; docs describe update
  workflow/golden format.

### F12-R7 Parser benchmarks, performance envelope, and baseline/regression gate

- Require parser benchmarks auto-discovered by existing bench harness:
  - `BenchmarkParse1000Line`: deterministic synthetic ~1,000-line DragonRuby-
    style fixture (generated in benchmark or committed synthetic MIT fixture with
    manifest; bytes preloaded before timer), `b.ReportAllocs()`;
  - `BenchmarkParseLargeFlat`: ~10,000-line flat input for linear-scaling/memory
    sanity;
  - `BenchmarkParseMalformedRecovery`: representative malformed/recovery input;
  - optional `BenchmarkLexer1000Line` if standalone useful.
- M1 envelope/documentation: `BenchmarkParse1000Line` median ≤30 ms on GitHub
  Actions `github-actions-linux-amd64` runner class (≤20% of DESIGN §1.8 150 ms
  lint/format target for ~1,000-line file), near-linear large-flat scaling,
  allocations/memory tracked/documented; no flaky wall-clock assertions in
  normal `go test`; benchmark validation tooling/tests verify fixture size/
  preloading/report correctness.
- Baseline/regression policy:
  - commit initial parser baseline entries in `benchmarks/baselines.json`
    conforming `benchmarks/schema.json` for go1.27.5/linux/amd64/
    `github-actions-linux-amd64` (median of ≥5 samples from stable green runner
    run; `provisional:false` once established; document refresh procedure);
  - existing F02 benchmark comparator’s default >20% median ns/op regression
    gate on matching runner class/go/platform, plus >20% bytes/allocs gate for
    memory-gated parser benchmark; baseline/compare tests prove pass/fail/tolerance/
    mismatched-runner behavior;
  - `bench-smoke` continues report-only provisional JSON on platforms without
    matching baseline; adding parser benchmarks includes samples/report schema;
    no hard gate on non-baseline platforms until recorded; fixture/baseline
    changes reviewed.
- **Acceptance:** benchmark fixtures/functions exist/deterministic/preloaded;
  bench-smoke report includes parser samples/allocations; baseline schema/
  tolerance/memory-gate/mismatched-runner tests pass; initial baseline committed
  with provenance/samples; envelope documented; no flaky normal-test timing.

### F12-R8 Consumer contract tests and mocks

- Add explicit contract tests/mocks verifying M1 parser/lexer/schema/API satisfy
  consumers without feature implementation:
  - **CLI:** shipped `defaultAnalyzer`/`defaultFormatter` parse/wire profile/context,
    diagnostics/exit/JSON/SARIF/text/refusal/stdin/color/no writes valid passthrough;
    injectable `RunOptions.Analyzer`/`Formatter` hooks remain compatible; CLI
    filters/provider/rule/fail-on/config-boundary tests; cancellation behavior;
  - **F06/F07/metadata:** target/discovery/FS context + ResolvedEngine profile ID/
    confidence/version-sensitive flag/language metadata profile read model
    integration into parser options/diagnostics; exact/non-exact behavior;
  - **F13–F15/F20+:** raw comment/trivia queries/attachment, `require` facts,
    AST/CST visitors/accessors, `NodeAt`/`TokenAt`, byte spans→`diag.Range`,
    diagnostics/partial trees for mock inline-RBS/lint/LSP-style consumers;
  - **F27+:** provider `syntax` diagnostics/metadata/filters/config non-
    configurability/raw directive comments; formatter-refusal independence;
    no parser diagnostic duplication/rewrite assumptions.
- Mocks compile/run offline; tests demonstrate interfaces expected by later
  milestones; no RBS/type/lint/LSP feature behavior implemented in M1.
- **Acceptance:** consumer contract/mocks compile/pass; CLI/F06/F07/F13+/F20+/
  F27+ contracts documented/tested; no regressions to M0 injectable shell tests;
  schema/API surface stable/documented.

### F12-R9 Cross-platform parity, encoding matrix, race, and CI test placement

- Mandated parity/encoding test suites run on all CI platforms:
  - encoding/BOM/CRLF/CR/LF/magic-comment/shebang matrix (empty/EOF/BOM-only/
    BOM+code/BOM+CRLF/multibyte/astral/tab/invalid UTF-8 at start/middle/after
    BOM/non-UTF-8 declaration warning);
  - deterministic identical serialized output/diagnostic ranges/codes across
    platforms for canonical conformance/golden inputs (parity hashes/equality);
  - Unicode identifiers/strings/comments/literals; recovery/limits/cancellation
    OS-independent behavior; no host stack-depth/path/case/newline/locale/time
    dependence;
  - concurrent `Parse`/lexer calls on shared read-only profile/fixtures with
    independent inputs produce identical results/no shared mutable state; race
    tests run where supported (`-race` on PR Linux/main Linux+macOS).
- Test placement/CI:
  - PR checks run full parser suite on Linux amd64/arm64 (`ubuntu-24.04`,
    `ubuntu-24.04-arm`); push to `main` runs full suite on main matrix
    (`macos-15` arm64, `macos-15-intel` amd64, `windows-2022` amd64) per
    F02/D22; release snapshot cross-builds all targets unchanged;
  - byte-exact fixture storage protected from EOL conversion (`.gitattributes`
    updated/verified as needed, e.g. fixture/golden/testdata rules or explicit
    bytes constructed in tests); tests don't depend on host newline conversion;
  - no new PR OS jobs/SDK/network/Ruby; workflow/policy tests validate CI
    placement/labels/pinned actions/timeouts/offline requirements.
- **Acceptance:** parity/encoding/concurrency/race tests present/passing on CI
  matrix; golden outputs identical; byte-exact behavior on Windows/macOS; CI
  policy/workflow checks pass; no platform skip except documented unavailable
  optional tooling.

### F12-R10 Documentation, traceability matrix, and M1 sign-off evidence

- Produce/update documentation per D22:
  - `docs/parser.md`: profile integration/metadata language section, lexer/
    token/CST/AST/visitor/query API, comments/trivia/attachment/raw hooks,
    require syntax facts, spans/ranges/BOM/CRLF/encoding rules, recovery/limits/
    cancellation/`FullyParsed`/formatter refusal, exact-vs-best-effort behavior,
    consumer examples, golden/fuzz/benchmark commands/workflows;
  - `docs/diagnostics.md`: catalog/severities/ranges/messages, provider-rule-
    config-filter-suppression boundaries, `[lint.rules]` non-configurability,
    text/JSON/SARIF behavior, limits/cancellation diagnostics;
  - `docs/research/f08/` grammar fact sheet/provenance links; `docs/metadata.md`
    language section/rules/provider updates; `docs/cli.md` default lint/fmt
    syntax behavior/warnings/refusal; `docs/config.md` rule-catalog restriction;
    `docs/contributing.md` maintainer reference/golden/baseline refresh commands/
    prereqs; `docs/ci.md` PR Linux/main matrix + parser quality gates; update
    `docs/DESIGN.md`/F02–F05 requirements if accepted decisions changed; fold
    `docs/requirements/milestone-1-decisions.md` D1–D22 into F08–F12; update
    README/AGENTS/status docs at M1 completion if appropriate.
- Traceability/acceptance bundle:
  - matrix mapping D1–D22 and F08–F12 R-IDs/decisions to tests/fixtures/gates/
    docs; coverage report (delta/fixture/profile/diagnostic/feature);
  - M1 sign-off checklist/evidence: full 7.25 conformance/no unresolved target-
    syntax acceptance facts/no known valid-syntax gaps, lossless/recovery/fuzz/
    golden/benchmark baseline/envelope/consumer
    contracts/cross-platform parity, docs/fixture/license/NOTICE valid, no SDK/
    Prism/reference contamination, no new deps/vendoring, CI/policy checks
    green; explicit open facts/gaps list (none affecting bundled target-syntax
    acceptance/classification);
  - maintainer reference refresh/corpus/golden/baseline runbook validation/
    documented prerequisites/cleanup; optional reference env confirmation
    recorded; user review/sign-off recorded.
- **Acceptance:** docs complete/consistent/links valid; traceability covers all
  decisions/R-IDs; sign-off checklist evidence reproducible/offline; no SDK docs/
  samples/patches copied; user sign-off recorded.

### F12-R11 Evolution, versioning, and compatibility maintenance

- Document/version/code-review policy for syntax schema/generated code, language
  profile `language` section, diagnostic catalog codes/additions/deprecations,
  fixture/expectation metadata schema, golden schemaVersion, benchmark baseline
  schema/runner class, and internal consumer APIs: additive changes within
  schema major versions; breaking changes require explicit version bump/docs/
  migration/tests; diagnostic code meanings never silently reused; baseline/
  golden/schema updates reviewed deterministically.
- Maintainer refresh procedures cover new DragonRuby profiles/delta/corpus,
  new upstream mRuby/patch evidence, test corpus/golden/baseline updates, and
  required-CI offline validation; no runtime auto-update/network/SDK.
- **Acceptance:** versioning/evolution policy documented; schema/catalog/golden/
  baseline version tests; refresh procedures tested/documented; no silent
  compatibility drift.

## 5. Non-functional requirements

- **Determinism/reproducibility:** conformance/goldens/serialization/diagnostics/
  coverage reports/baselines deterministic; fixtures byte-exact; no host paths/
  time/locale/map-order; offline no network/SDK/Ruby.
- **Portability:** PR Linux amd64/arm64 + main macOS/Windows native tests pass
  with identical behavior/output; Windows EOL/case/path handling safe; race-free
  concurrent parse.
- **Performance:** parser within D21 envelope (<=30 ms median 1000-line on Linux
  amd64 CI, near-linear scaling, allocations tracked); CI fuzz/golden/
  conformance/benchmark runtimes bounded within workflow timeouts; no quadratic/
  flaky gates.
- **Security/licensing:** fixtures/manifests/licenses/attribution/NOTICE
  validated; no SDK/Prism/reference binaries/source committed; untrusted inputs
  bounded/no execution; no secrets/network/secrets leakage in reports/artifacts.
- **Maintainability:** traceable requirements/decisions/tests/docs; explicit
  versioning for schema/catalog/fixtures/goldens/baselines; maintainer-only
  refresh separated from required CI; stdlib-first/no new dependencies/vendoring.

## 6. Dependencies and interfaces

- **F01/F02:** grammar/oracle/encoding/fixture/license decisions and CI/fixture/
  fuzz/benchmark/release/offline public-CI policies; F02 build tooling/benchmark
  schema/comparator/fuzz-smoke/CI workflows.
- **F03/F04/F05/F06/F07:** CLI shell/JSON-SARIF/text/exit/refusal/filter/
  cancellation/standard hooks; config rule-catalog adapter/tests; metadata pack/
  rules/profile/`language` section/registry/SARIF metadata; workspace/FS/path/
  context; engine profile selection/version-sensitive flag.
- **F08:** language profile/delta/corpus/expectations/provenance/reference
  workflow artifacts; F12 validates/consumes them offline and enforces coverage.
- **F09/F10/F11:** lexer/source/encoding, parser/schema/tree/API/CLI wiring,
  recovery/diagnostics/limits/refusal implementation; F12 adds gates/tests/
  goldens/fuzz/benchmarks/consumer contracts/docs/traceability.
- **F13–F15/F20+/F27–F36:** consumer contracts/mocks leave stable AST/CST/
  comments/require/positions/diagnostic/provider/rule/profile hooks; no feature
  implementation in F12.
- **F12 does not preempt:** profile facts/reference reconstruction (F08), lexer/
  parser/tree/schema implementation (F09/F10), recovery/diagnostic policy
  implementation (F11), RBS/types/lint/formatter/LSP features; no new CLI
  commands or runtime network/SDK.

## 7. Acceptance criteria

- Offline conformance harness/expectations/delta coverage/profile validation
  implements R2; maintainer workflow fake-runner/drift/CI split tests implement
  R3; fixture/manifest/license/expectation validation implements R4.
- Fuzz targets/invariants/seeds/CI behavior implement R5; golden suites/format/
  update policy implement R6; parser benchmarks/envelope/baseline/regression
  gate implement R7; consumer contract tests/mocks implement R8.
- Cross-platform/encoding parity/race/CI placement implements R9; documentation/
  traceability/M1 sign-off evidence implements R10; evolution/versioning policy
  implements R11.
- Full F02 CI matrix tests/fuzz-smoke/bench-smoke/goldens/policy/license/
  fixture/no-SDK/no-network/no-new-dependency checks pass; PR Linux/main native
  matrix green; M1 sign-off checklist complete; user sign-off recorded.

## 8. Out of scope

- Creating/changing language profile facts/reference reconstruction/corpus
  content (F08), lexer/encoding implementation (F09), parser/schema/tree/API/CLI
  wiring implementation (F10), recovery/diagnostic catalog/limit/refusal
  implementation (F11).
- Running reference mRuby/SDK/DragonRuby/project code or network/SDK in required
  CI/public builds; vendoring Prism/SDK/upstream files; reference AST/error
  snapshot parity.
- RBS/types/core profile, semantic/load graph, lint rules, real formatter
  transformations, LSP capabilities, HLSL/config/asset features, new CLI
  commands/flags, new dependencies/cgo/WASM/runtime network.

## 9. Resolved planning decisions applied

| Decision | Application in F12 |
|---|---|
| D1/D2 | M1 parser foundation; F12 owns conformance/fuzz/golden/benchmark/consumer gates/docs/traceability, not feature implementation. |
| D5/D6/D9/D20 | Offline committed corpus/expectations/delta coverage as CI authority; maintainer reference workflow/check/write/cleanup split; full 7.25 conformance/no known valid-syntax gap sign-off. |
| D10/D22 | Curated fixture provenance/licensing/NOTICE/manifest validation; no Prism vendoring; cross-platform parity/encoding matrix/native CI placement/docs bundle. |
| D11/D13 | Schema/generator `--check` integration/goldens/consumer API deterministic versioned JSON format; no new CLI commands/build-time codegen. |
| D18/D19 | Syntax catalog/metadata/SARIF/filter/config boundary contract tests/docs; formatter refusal independent; inline directives raw. |
| D21 | FuzzParse/FuzzLexer invariants/seeds/fuzz-smoke; generated JSON goldens; parser benchmarks/envelope/baseline >20% regression gate; no flaky timing unit tests. |
| D15/D16 | Conformance/golden tests for recovery/lossless/limits/cancellation/`FullyParsed`/refusal behavior. |

## 10. Resolved review decisions

| ID | Decision |
|---|---|
| F12-Q1 | Use a separate manifested JSON expectation/delta-mapping metadata file under `testdata/fixtures/f08/` (e.g. `corpus.json`) validated by an F12 schema; keep existing flat `manifest.yaml` format stable (consistent with F08-Q1). |
| F12-Q2 | During F12 implementation populate initial parser baseline entries in `benchmarks/baselines.json` from a stable green GitHub Actions Linux amd64 CI run (>=5 samples, runner class `github-actions-linux-amd64`, Go 1.27.5) before setting `provisional:false`; other platforms report-only until their own baselines are recorded. |
| F12-Q3 | Add `docs/parser.md` and `docs/diagnostics.md` plus `docs/research/f08/` fact sheet/provenance; update existing `docs/cli.md`, `config.md`, `metadata.md`, `contributing.md`, `ci.md`, `DESIGN.md`, and F02–F05 requirement references; fold D1–D22 and record traceability/sign-off bundle; no separate per-feature user docs for F08–F12. |
| F12-Q4 | F12 tests lock the optional internal context/profile-aware analyzer/formatter hook from F10-Q1 and verify M0 injectable `Analyzer`/`Formatter` interfaces still work unchanged; CLI default wiring/profile mapping/refusal/cancellation tested through that hook. |

## 11. Review sign-off

- **Approved by user:** 2026-12-31
- **Status:** F12 detailed requirements approved; all review questions resolved
  and recorded. Milestone 1 detailed requirements (F08–F12) are complete and
  signed off; F08–F12 implementation proceeds under these contracts.
