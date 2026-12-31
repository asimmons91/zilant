# F02 — Build, CI, and Release Foundation

- **Status:** Approved (user sign-off 2026-12-30; all review questions resolved)
- **Milestone:** 0 — Enablers and foundations
- **Type:** Engineering foundation (developer/release-facing; minimal buildable
  entrypoint only)
- **Design references:** `docs/DESIGN.md` §§1.4–1.9, 2.2, 2.3, 2.7, 3.7, 4.9, 5.8,
  6.6, 7.4–7.8
- **Inputs:** Approved F01 research (`docs/research/f01/00-summary.md`), including
  F01-FIX-01..16, version/profile decisions, metadata pipeline rules, and
  fixtures/licensing policy
- **Consumers:** F03–F07 directly; all later feature test suites and release
  workflows

## 1. Purpose

Establish the reproducible Go build, cross-platform required CI, optional licensed
SDK verification workflow, and release/packaging foundation for zilant. F02 makes
the repository buildable, testable, verifiable, and releasable before feature
implementation begins, while enforcing the locked product constraints (single
self-contained binary, no cgo, no runtime dependencies, no network/telemetry, no
SDK redistribution).

F02 delivers repository/build scaffolding, build metadata, CI/release workflows,
policy checks, and documentation. It does not implement the zilant CLI feature set
(F03), config subsystem (F04), metadata pack content/generator (F05), project
discovery (F06), engine resolution (F07), or language analyzers.

## 2. Locked inputs and constraints

- **Language/toolchain:** Go, pinned to `1.27.5` in `mise.toml` (F02 must keep
  local and CI toolchain versions aligned; changing the pin is a reviewed change).
- **Repository/module identity:** Go module path is
  `github.com/asimmons91/zilant`, matching repository origin
  `git@github.com:asimmons91/zilant.git`; canonical repository URL is
  `https://github.com/asimmons91/zilant`. If the repository transfers or renames
  before the first public tagged release, update the module path/imports
  mechanically in one reviewed change; after the first public release, treat the
  module path as stable under Go semantic-versioning/module-path rules.
- **Single self-contained binary:** pure Go, `CGO_ENABLED=0`, no Ruby/Node/other
  runtime, no WASM/translated C parser runtime, no external analysis tools invoked
  at runtime.
- **Dependencies:** use the modern Go module system (`go.mod`/`go.sum`, pinned and
  checksum-verified via Go checksum database/proxy); no `vendor/` directory.
  Stdlib-first, explicit permissive license allowlist with review for edge
  licenses, minimal direct/transitive modules, no cgo/native libs/runtime
  network/telemetry; core parsers/analyzers remain Zilant-owned pure Go. Dev/release
  tools (GoReleaser, Go toolchain, Actions) are pinned/provenance-tracked separately
  and not embedded in the binary.
- **Platforms:** promised v1 matrix is Linux x86_64, Linux arm64, macOS arm64,
  macOS x86_64, Windows x86_64. Linux arm64 is verified by a required native
  GitHub-hosted `ubuntu-24.04-arm` (or equivalent native arm64) CI job and included
  in release artifacts; only CI-verified platforms may be advertised as supported.
  Dropping/reclassifying a platform requires a reviewed requirement/docs update;
  cross-compile-only or QEMU-only checks never count as native support verification.
- **Distribution:** GitHub Releases archives plus checksums are canonical; package
  manager channels (Homebrew/Scoop/winget) are best-effort convenience channels
  added only after v1.0 stable has shipped and proven the release/checksum workflow
  for at least one stable cycle (subject to each channel's requirements, without
  silently reversing deferred signing); macOS/Windows code signing/notarization is
  deferred indefinitely until the project has enough users to justify setup —
  releases are published unsigned and clearly labeled, with checksums remaining
  mandatory; no self-updater in v1. Releases are readiness/milestone-driven (no
  fixed calendar cadence), tags/artifacts are immutable once published, and
  publication uses protected release environment + draft approval.
- **Runtime behavior:** no telemetry, analytics, crash uploads, update pings, or
  network calls; analysis never executes project code or DragonRuby.
- **Metadata:** release binary embeds committed, generated metadata/profile data;
  public builds never require an SDK. SDK-based metadata generation and corpus
  verification are maintainer-only workflows per F01 decisions.
- **No SDK contamination:** SDK docs/samples/assets/binaries/libraries and
  SPIRV-Cross are never committed, cached, uploaded, embedded, or packaged in public
  CI/release artifacts (F01-FIX-07..11).
- **CI tiers:** required/public CI has no SDK download, secrets, mounts, or
  self-hosted requirement; SDK tests skip cleanly when absent and fail only when
  explicitly misconfigured. Optional licensed SDK corpus jobs run only through
  maintainer-controlled triggers on protected self-hosted runners (F01-FIX-12..16).
- **Legal/licensing:** project is MIT; third-party notices cover only bundled
  content; fixtures are synthetic MIT or verified permissive imports with manifest
  provenance; release checklist includes provenance/license review.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Go module + minimal entrypoint | `go.mod`/`go.sum`, `cmd/zilant`, build-info package/API, minimal buildable binary exposing injected build metadata for smoke verification (full CLI UX is F03) |
| Build/test tooling | Cross-platform commands/scripts for build, test, race, vet, format check, verify, fuzz smoke, benchmarks, reproducible release snapshot, and metadata embedding hooks; `.goreleaser.yaml` and thin preflight/postflight wrappers |
| GoReleaser release engine | Pinned GoReleaser OSS configuration/config validation, snapshot/dry-run artifacts, builds/archives/checksums/GitHub Release driver, custom changelog release notes, supply-chain policy |
| Public CI workflows | Required GitHub Actions workflows for formatting/vet, tests, race (where supported), cross-platform build/test matrix, policy/license checks, golden/fixture validation, fuzz/benchmark hooks |
| Optional SDK workflows | Guarded maintainer-only SDK corpus/metadata-verification workflow and shared SDK test-skip/fail harness per F01-FIX-12..16 |
| Release workflow/tooling | Tag validation, protected release environment/manual approval, native/arch build matrix, archive/checksum generation, unsigned-status labeling, metadata/provenance embedding, GitHub Release publication/dry-run |
| Licensing/notice infrastructure | `LICENSE`, third-party notices/NOTICE handling, fixture manifest validation, repository/release artifact scans rejecting SDK content and validating required files |
| Documentation | Contributor build/test guide, supported toolchain/platforms, CI workflow policy, optional SDK runner provisioning/security guide, release/tagging/checksum/unsigned-status/verification runbook, dependency/license policy |
| Policy tests | Tests for workflow restrictions, SDK helper behavior using synthetic fake SDKs, fixture manifest/licensing scans, build-info/version output, archive/checksum determinism, and release validation |

## 4. Functional requirements

### F02-R1 Repository, module, and toolchain bootstrap

- Initialize the Go module at `github.com/asimmons91/zilant` (canonical repository
  URL `https://github.com/asimmons91/zilant`) with a documented package layout
  separating public entrypoints (`cmd/zilant`) from internal implementation
  packages; keep package boundaries compatible with F03–F07 consumers. Do not use a
  custom vanity domain or unqualified module name. If the repository transfers or
  renames before the first public tagged release, update the module path/imports in
  one reviewed change; after the first public release keep the module path stable
  under Go semantic-versioning/module-path rules.
- Provide a minimal, buildable `cmd/zilant` entrypoint even before F03 implements
  the CLI surface. It must compile and expose build/version information needed for
  build smoke tests; full command parsing/UX belongs to F03.
- Pin the Go toolchain to `1.27.5` consistently in `mise.toml`, CI, build scripts,
  and documentation. Reject/document drift between local and CI Go versions; build
  metadata records the Go version used.
- Enforce pure-Go builds with `CGO_ENABLED=0`; no cgo imports or runtime
  dependencies. Dependency policy: stdlib-first; modern Go module management via
  pinned `go.mod`/`go.sum` and checksum database verification; no vendoring/`vendor/`
  directory. Third-party modules need documented rationale/review, pass the
  license allowlist (below), avoid cgo/native libs/runtime network/telemetry, and
  keep core parsers/analyzers Zilant-owned pure Go. Allowed licenses: MIT,
  BSD-2-Clause, BSD-3-Clause, ISC, 0BSD, Zlib, BSL-1.0, Apache-2.0 (preserve
  NOTICE/attribution), Unlicense/CC0-1.0 with provenance; dual-licensed modules
  require a recorded allowlisted branch. MPL/EPL/LGPL/custom/data licenses require
  explicit maintainer/licensing review; GPL/AGPL/SSPL/BUSL/Commons Clause/
  non-commercial/no-license/unknown and cgo/native/telemetry/network dependencies
  are disallowed. Transitive modules are scanned/reported and must pass too.
- Do not add third-party tools as mandatory developer prerequisites where Go
  tooling suffices; optional tools must not be required by the standard build or
  release pipeline. Dev/release tools (GoReleaser MIT, Go toolchain, Actions) are
  pinned/provenance-tracked separately and not embedded in the zilant binary.

### F02-R2 Build metadata and version reporting contract

- Define a single source of truth for injected build metadata: zilant semantic
  version, git commit SHA, build/source date or reproducibility timestamp, dirty
  working-tree status for local/dev builds, Go toolchain version, and a hook for
  embedded metadata pack/profile versions supplied by F05.
- Release tags use strict SemVer 2.0 stable form `vMAJOR.MINOR.PATCH` (pre-1.0
  `v0.x.y`; no leading zeros, repeated `v`, build metadata, or unannounced
  suffixes). Embedded/displayed zilant version is `MAJOR.MINOR.PATCH` without the
  leading `v`. Prerelease tags are not part of the v1 release channel initially and
  require a future explicit prerelease policy. Use annotated tags (signed once
  maintainer signing keys are configured); release tags are protected and
  maintainer-only. Release builds fail unless tag, injected build version, and top
  released `CHANGELOG.md` heading agree exactly and point to the approved commit.
  Development/snapshot builds use a clearly marked non-release `dev`/snapshot
  version, never impersonating a release.
- Inject version/commit/build data via documented linker flags or generated build
  info; avoid nondeterministic host-specific paths/timestamps. Build-info fields
  must be testable without network/SDK/real git state in unit tests.
- Provide a machine-readable/stable internal API for F03's `zilant --version` /
  `version` and `doctor` output: zilant version, commit/build metadata, Go version,
  embedded metadata pack versions, and bundled/mapped DragonRuby profiles (F05
  populates metadata values). Output format itself is finalized in F03.
- `--version`/version smoke checks in release/CI verify injected values match the
  tag/commit; no network or project execution occurs.

### F02-R3 Cross-platform builds and distributable artifacts

- Build targets: `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`,
  `windows/amd64`. `linux/arm64` is a promised v1 target with a native required CI
  job and release archive `zilant_<version>_linux_arm64.tar.gz` included in checksums/
  release notes/docs; the supported platform list is generated from/checked
  against CI-verified targets and documented.
- Build with `CGO_ENABLED=0`, pure-Go flags, path trimming (`-trimpath`), stable
  linker flags, and deterministic archive creation. Binaries must run without
  installing Go, Ruby, Node, or native libraries.
- Use locked artifact naming: `zilant_<version>_<os>_<arch>.tar.gz` for
  `linux`/`darwin` and `zilant_<version>_<os>_<arch>.zip` for `windows`, all
  lowercase with version without leading `v` and arch `amd64`/`arm64`.
  Each archive contains the binary `zilant` (`zilant.exe` on Windows), `LICENSE`,
  and `NOTICE`/third-party notices if present; no source SDK files, samples,
  assets, docs caches, or build caches. Keep archive layout flat/predictable at
  root; archives are deterministic (sorted entries, normalized permissions
  `0755` binary/`0644` docs, fixed mtime from commit/tag or `SOURCE_DATE_EPOCH`,
  no host-specific metadata) and preserve the executable bit on Unix.
- Provide a local release-snapshot command that builds all targets plus archives
  and checksums without publishing, usable on developer machines and CI to verify
  packaging/reproducibility.
- Enforce static/self-contained checks in CI where feasible (e.g. `go version -m`
  metadata inspection, ELF/Mach-O/PE dependency checks, no dynamic runtime libs
  beyond OS baseline); do not claim a platform supported unless its native CI job
  verifies build and smoke behavior.

### F02-R4 Cross-platform build/test command interface

- Provide documented, cross-platform commands/scripts for: build, unit tests, race
  tests (where supported), vet, format check, full verification, fuzz smoke,
  benchmark run, release snapshot, archive/checksum verification, and metadata
  embedding/generation hooks.
- Commands must work consistently on Linux, macOS, and Windows CI without relying
  on bash-only logic in release path (implement in Go tools or provide
  platform-equivalent entrypoints). CI and local workflows call the same commands
  rather than duplicating build logic in YAML.
- Commands fail nonzero on errors with actionable output; no destructive cleanup of
  user files; temp/build outputs go to ignored directories and never touch SDK
  paths.

### F02-R5 Required/public CI workflow

- Required CI runs on pull requests, pushes to main/protected branches, and release
  validation (or equivalent). Pull requests run the native Linux matrix
  (x86_64 on `ubuntu-24.04`, arm64 on `ubuntu-24.04-arm`) to keep PR CI fast;
  pushes to `main` additionally run the native macOS arm64/x86_64
  (`macos-15`/`macos-15-intel`) and Windows x86_64 (`windows-2022`) matrix, and
  release preflight requires those main-push native checks on the release commit.
  The Linux arm64 job runs on GitHub-hosted `ubuntu-24.04-arm` (explicit pinned
  image label; review image updates rather than using `ubuntu-latest`) with native
  unit tests, formatting/vet checks, build, and `--version`/metadata smoke test
  (race tests where supported on that runner). It is required on PR/main/release,
  not allow-failure; cost/free-tier behavior is documented. If the runner becomes
  unavailable/cost-unacceptable, remove Linux arm64 from promised/release support
  in a reviewed change or provision a native self-hosted runner; never substitute
  QEMU/cross-compile-only validation.
- Jobs include at minimum:
  - format check (`gofmt` or equivalent) and `go vet`/static checks;
  - unit tests (`go test ./...`) on each native platform;
  - race detector tests where supported on native runners (not cross-compiled);
  - build/compile verification for every target artifact (native test + cross-build
    matrix as needed);
  - workflow-policy tests, fixture manifest/license scans, and no-SDK-artifact
    checks;
  - hooks for parser/RBS/HLSL/formatter golden tests, fuzzing smoke, CLI output
    contract tests, LSP end-to-end tests, and benchmark checks as later features
    add them (no silent skipping of committed test suites).
- Required CI must pass with no SDK, no secrets, and no network access to licensed
  resources; tests use committed fixtures or synthetic fakes. Go module/toolchain
  download for build may use pinned public module proxy/checksum-verified sources
  only (no vendor directory; safe Go module/build caches allowed); never fetch SDKs.
  Module builds verify `go.sum`; dependency license inventory scans all modules and
  reports modules linked into the binary for notice generation.
- GitHub Actions hardening: minimal `permissions` (default read-only), pin actions
  to full commit SHAs, no untrusted `pull_request_target` code execution with
  secrets, no self-hosted runners in required public jobs, concurrency cancellation
  for superseded runs, bounded job timeouts, safe Go module/build caching only (no
  SDK/sample caches), and sanitized logs/artifacts.
- Test behavior is deterministic and isolated: use temp dirs, controlled env, and
  no writes to user home/config/SDK; report test counts and skipped-SDK counts
  visibly in CI summary/logs.

### F02-R6 Licensed SDK corpus CI implementation

- Implement the F01-FIX-12..16 two-tier policy:
  - shared SDK test helper locates SDK only through explicit env/config input
    (established DragonRuby convention or `ZILANT_DRAGONRUBY_PATH`); absent SDK →
    clean skip with reason/count; explicitly configured invalid/incomplete/
    unreadable SDK → test failure;
  - tests access SDK read-only or via ephemeral temp copies outside the repo, clean
    up, never write SDK files into the worktree, cache, or artifacts.
- Provide optional `sdk-corpus` workflow definition triggered only by
  maintainer-controlled paths (`workflow_dispatch`, optionally protected trusted
  refs) on a self-hosted runner with pre-provisioned SDK, protected environment/
  manual approval, least-privilege permissions, and no fork PR exposure. It runs
  SDK corpus/metadata reproducibility/optional approved probes on temp/read-only
  copies without auto-committing.
- Disable SDK caching; upload only allowlisted sanitized summaries/results (counts,
  status, metadata diffs, original/derived golden snapshots) — never SDK/raw corpus/
  docs/samples/assets/logs with SDK content or binary dumps. Add post-run cleanup
  and repo/worktree SDK-free verification.
- These jobs are not required status checks for external PRs. Document how
  metadata/profile-changing releases record controlled-runner verification (or
  explicit maintainer omission approval) in the release checklist; public build/
  package workflows still require no SDK.
- Workflow-policy tests/checks assert separation and restrictions for both public
  and optional workflows.

### F02-R7 Test, fixture, golden, fuzz, and benchmark infrastructure

- Provide a fixture discovery/manifest validation mechanism consumed by tests:
  validate required fields (`path`, `kind`, `source`, `revision` where applicable,
  `license`, `purpose`/origin), reject missing/unverified fixture provenance, and
  ensure committed fixtures stay within the approved synthetic/verified-permissive
  boundary.
- Provide a golden-test mechanism with explicit update commands and reviewable diffs
  for parser/RBS/HLSL/formatter/metadata snapshots; never auto-update goldens
  silently in normal test runs/CI.
- Fuzz policy: normal `go test ./...` on every native platform always runs
  committed deterministic fuzz seed/corpus regression tests. Add a required Linux
  amd64 fuzz-smoke CI job (F02 builds harness/self-tests; later features add real
  targets) discovering `Fuzz*` targets and running each for **5 seconds**
  (`-fuzztime=5s`) by default with a **5-minute job timeout**; if target count
  exceeds ~2 minutes aggregate, split/parallelize or explicitly revise policy
  rather than silently skipping targets. Extended runs (e.g. **60 seconds per
  target** local/manual/optional scheduled workflow) are configurable but not
  required on every PR. Any crash/hang/OOM/fuzz timeout fails immediately; CI
  captures the minimized failing input/reproducer as a sanitized artifact
  (synthetic/fixture-only, never SDK content) with exact command/flags. F02
  harness self-tests cover target discovery, bounded timeout/failure propagation,
  seed execution, artifact capture, and explicit reporting when no fuzz targets
  exist (never counted as passing fuzz coverage).
- Benchmark harness policy: provide documented Go benchmark commands (`go test
  -bench`, `-benchmem`, JSON output) and a lightweight required CI smoke mode
  (e.g. `-benchtime=1x`/short run) verifying benchmarks compile/run in bounded time
  and emit a stable sanitized JSON report. F02 may include a synthetic benchmark
  fixture to self-test harness/baseline parsing; real parser/RBS/HLSL/formatter/
  LSP/lint benchmarks are added by their feature milestones. Define a committed
  benchmark baseline/threshold schema/config (benchmark ID, fixture, OS/arch, Go
  version, runner class, ns/op + bytes/op + allocs/op, sample count, tolerance,
  commit/date, `provisional` flag). No hard performance gates in F02 for
  nonexistent workloads; smoke outputs are report-only (`provisional: true`) and
  DESIGN §1.8 DX budgets become acceptance gates after prototype validation.
  After feature benchmarks exist, establish baselines on a documented CI runner
  profile/Go version and compare median of **5 samples** on same runner/Go version:
  default reviewed regression gate fails at **>20%** median regression in `ns/op`
  or `>20%` increase in `bytes/op`/`allocs/op` for memory-gated critical
  benchmarks, with documented retry/outlier handling and separate per-platform
  baselines (no x86_64-vs-arm64 comparisons). Baseline/threshold changes require
  reviewed PR rationale. F02 owns commands/jobs/schema/comparison tool/self-tests/
  docs/release checklist hooks; later features own real targets/fixtures/baselines
  and latency requirements. Self-tests cover seed runs, synthetic fuzz crash/hang
  detection/artifact capture, benchmark JSON smoke, synthetic >20% regression
  failure, within-tolerance pass, and absent/provisional baselines not failing CI.
- Test isolation/portability requirements: Windows path/line-ending/timezone/locale
  robustness, no network in tests (unless explicitly marked local opt-in), no
  timing flakiness, coverage reporting/summaries, and test helper APIs that later
  features (F03–F07 and beyond) plug into consistently.
- Basic CLI/binary contract tests and build-info tests run in F02; full CLI JSON/
  SARIF/text contract tests are added by F03.

### F02-R8 Release workflow and GitHub Releases

- Release workflow triggers only from protected release tags/environment or manual
  maintainer dispatch with approval; validates tag format/semver, build metadata
  consistency, clean tag commit, required CI status on that commit, and release
  checklist inputs. Never publish from pull requests/forks.
- Release job uses native or verified build environments to produce all supported
  target archives and checksums, runs release smoke tests (at least `--version`/
  metadata presence on runnable platforms), assembles release notes/changelog and
  supported DragonRuby profile list from committed metadata, and attaches required
  LICENSE/third-party notices. Public release builds require no SDK.
- Publish a draft/GitHub Release with all artifacts and the SHA-256 checksum file;
  require explicit maintainer approval before public publication. Provide a
  dry-run/snapshot mode used in CI and locally that validates packaging/checksums
  without uploading.
- Release versioning/compatibility follows DESIGN §7.5: zilant semver independent of
  DragonRuby metadata profile versions; release notes list bundled DragonRuby
  profiles/metadata pack versions; unsupported/newer schema behavior remains
  documented.
- `CHANGELOG.md` uses Keep-a-Changelog-style headings: `## [Unreleased]` during
  development and newest-first `## [X.Y.Z] - YYYY-MM-DD` sections with optional
  Added/Changed/Fixed/Removed/Security groups and ISO dates. Human-curated changelog
  is source of truth; release workflow never rewrites it and fails if the tag
  version lacks a non-empty matching section. Release notes are assembled from that
  section plus committed metadata facts (bundled profiles/pack versions),
  checksum/verification details, and an explicit unsigned-release notice.
- No self-updater, update endpoint, telemetry, or runtime metadata download is
  added by release tooling; update distribution is via explicit binary replacement
  or package manager.

### F02-R9 Checksums and unsigned-release policy (signing deferred)

- Generate `zilant_<version>_checksums.txt` containing sorted lines of
  `<lowercase-sha256>  <artifact-filename>` for every final release archive,
  publish it with the release, and provide a verification command/script with
  documented steps. Checksums cover signed or unsigned artifacts as produced; no
  signing/notarization step is currently part of release generation.
- macOS/Windows code signing and notarization are deferred indefinitely until the
  project has enough users to justify the setup and credentials. Current public/v1
  releases publish unsigned artifacts; do not require, request, store, or provision
  signing certificates/notary credentials in repo/CI/release yet.
- Clearly label releases as unsigned in release notes/checklist and documentation,
  accurately note that macOS Gatekeeper/Windows SmartScreen may warn about unsigned
  binaries, and direct users to checksum verification as the integrity check; do
  not claim signed/notarized status or imply OS trust. Keep local/snapshot builds
  labeled unsigned as well.
- If signing/notarization is introduced later, it requires a new explicit approved
  requirement/policy covering credentials, verification, and release gating; until
  then F02 release tooling does not depend on signing hooks or secrets.

### F02-R10 Reproducible builds and provenance

- Document and test a reproducible build path: pinned Go toolchain and module
  versions/checksums (`go.mod`/`go.sum` fetched via Go module proxy/checksum DB;
  no vendoring), `-trimpath`, stable ldflags, no host-specific paths, deterministic
  archive ordering/timestamps/permissions, and source/commit-derived metadata
  (avoid wall-clock build timestamps where they break reproducibility; if a date is
  included, derive from commit/tag or `SOURCE_DATE_EPOCH`). Offline local builds may
  use a pre-populated module cache, but no committed vendor tree is required.
- CI/release verification compares metadata/artifact contents against expected
  tag/commit and runs a reproducibility check on at least one target (two builds
  from same inputs produce identical binary/archive/checksum, or documented
  platform exception). Record Go version, module checksums, and metadata
  generation inputs/versions in release provenance; no SDK binary/content included.
- Release artifacts are built from the tagged source tree only; generated metadata
  comes from committed deterministic artifacts (verified/generated by F05) so
  public builds are reproducible without an SDK.

### F02-R11 Licensing, notices, and artifact hygiene

- Add project `LICENSE` (MIT) and a third-party notice/license mechanism covering
  only bundled dependencies/metadata; release archives include LICENSE and notices.
- Enforce F01 licensing policies in repo/CI/release: reject tracked SDK paths,
  validate fixture manifests, scan source/build/release artifacts for SDK/sample/
  asset/docs/binaries/SPIRV-Cross contamination, and ensure third-party notices
  match actual bundled dependencies/fixtures.
- Dependency additions require a PR rationale (purpose, alternatives, license
  allowlist result, transitive count/maintenance) and license review as defined in
  R1; transitive modules must satisfy the allowlist. Provide an automated
  machine-readable dependency/license inventory/notices report (from Go module
  metadata and downloaded module license files) covering all module-graph modules
  and identifying modules linked into the binary; fail on unknown/missing/prohibited
  licenses or notice gaps. No vendoring: dependencies stay in Go module cache/
  source fetched by pinned module version/checksum, never copied into the repo.
  Updates are explicit reviewed module bumps with `go.sum`/notices/tests; no
  automatic runtime/network dependency resolution.
- No secrets, license keys, EULA text, or personal data in repo, CI logs, caches,
  or release artifacts.

### F02-R12 Documentation and runbooks

- Contributor/build docs: toolchain setup/pinning, cross-platform build/test/fuzz/
  benchmark/golden commands, supported platforms/targets, repository layout, and
  offline/no-SDK local workflow.
- CI policy docs: required public checks, optional maintainer-controlled SDK workflow
  setup/provisioning/security/cleanup, skip behavior/reporting, artifact allowlists,
  and security model (untrusted PRs never access SDK/secrets).
- Release runbook: readiness/milestone cadence and SemVer rules (no fixed calendar
  cadence), protected branch/tag/environment settings with plan fallback, tag/
  changelog rules, draft-to-publish approval flow, immutable-artifact/never-replace
  policy, release checklist (tests/goldens/benchmarks/licenses/provenance/checksums/
  unsigned status), supported DragonRuby profile listing, dry-run/publish steps,
  verification of downloads/checksums, rollback/fix-by-new-patch procedure, and
  post-v1 package-manager handoff criteria/requirements (including checking whether
  a channel requires deferred signing).
- Document F02→F03–F07 interfaces: build-info API, test/fixture/golden helpers,
  metadata embedding hook (F05), and workflow extension points.

### F02-R13 GoReleaser release automation

- Adopt MIT-licensed GoReleaser OSS as the release build/archive/checksum/GitHub
  Release driver, pinned to an exact reviewed version (currently v2.20.x; pin exact
  version at implementation) and invoked from F02 commands/release workflow. Do not
  require GoReleaser Pro features; GoReleaser is a dev/release-only tool and is not
  embedded in or required by the zilant binary.
- Maintain `.goreleaser.yaml` as the declarative configuration for: target build
  matrix (`cmd/zilant`, `CGO_ENABLED=0`, `-trimpath`, build-info ldflags with
  snapshot vs release version labels, Go toolchain/`GOTOOLCHAIN=local`), archive
  naming/formats/contents/no extra files, deterministic mtime/mode/owner settings,
  `zilant_<version>_checksums.txt` SHA-256 checksums, snapshot mode
  (`--snapshot --clean`), and GitHub Release draft/approval behavior. Validate config
  with `goreleaser check` in CI; pin JSON schema/reference version to the pinned
  binary version.
- Use thin F02 preflight/postflight wrappers around GoReleaser rather than relying on
  its defaults:
  - preflight validates strict SemVer tag/version/changelog agreement, clean/approved
    tag commit, required CI, licensing/fixture/workflow policy, and extracts the
    matching `CHANGELOG.md` section to a release-notes file passed via
    `goreleaser release --release-notes=...` (do not use auto changelog/AI/remote
    changelog generation; do not set `changelog.disable: true`, which ignores custom
    release-notes files);
  - postflight runs OSS-compatible checksum verification and artifact/no-SDK/notice
    scans (do not depend on the Pro-only `verify` pipe), audits generated archive
    contents/determinism/reproducibility, verifies embedded version/commit/Go
    metadata, and checks unsigned-status labeling.
- Pin GoReleaser itself in developer tooling and CI (exact binary version plus
  checksum verification, or `goreleaser-action` pinned by full commit SHA with
  exact GoReleaser version), pin/retain MIT license/provenance notes in contributor/
  release documentation, and never expose GitHub release tokens to pull_request/
  fork jobs or untrusted workflows. Keep our own Go scripts/tests for policy,
  licensing, changelog extraction, archive verification, and reproducibility.
- Ensure GoReleaser output satisfies our exact archive/checksum/changelog rules;
  tests must verify built archives/checksums/reproducibility rather than trusting
  framework defaults. If an OSS configuration cannot meet a reproducibility or
  policy rule, add a documented post-processing/check step in F02 rather than
  silently accepting nondeterminism or dropping the rule.

### F02-R14 Release cadence, repository protection, and package-manager handoff

- **Cadence/versioning:** no fixed calendar release train. Pre-1.0 releases are
  milestone/readiness-driven (`v0.x.0` feature milestones, `v0.x.y` fixes); v1.0.0
  ships when full v1 scope/quality gates pass. Post-1.0 follows SemVer (patch fixes/
  security, minor additive features, major breaking changes) with no fixed cadence
  or LTS promise; critical security fixes can ship promptly as patches. Release tags
  are annotated `vMAJOR.MINOR.PATCH` on commits reachable from protected release
  branches; published tags/artifacts are never moved, deleted, or reused. Defective
  releases are superseded by a new patch with documentation/history/checksums
  retained.
- **Repository/tag/environment protection:** protect `main`/default release branch
  with required status checks from the full required CI matrix (including native
  Linux arm64, policy/license/fixture tests), no force pushes/deletions, stale-review
  dismissal, and PR review where repository plan/maintainer setup supports it; keep
  bypasses documented/emergency-only. Protect release tags matching `v*.*.*` to
  release maintainers/protected workflow; enforce annotated tags and
  tag/version/changelog/commit validation. Create a protected `release` GitHub
  Environment restricted to protected release tags (plus maintainer-approved hotfix
  branches if adopted) with required reviewers/approval where plan supports it;
  release secrets/tokens only accessible there; default workflow permissions
  read-only and release job only required `contents: write` via `GITHUB_TOKEN` (no
  broad PATs); untrusted PR/fork/optional SDK workflows never access release
  environment/secrets/self-hosted runners. Where plan limitations prevent a
  two-person/required-reviewer setting, use explicit maintainer draft approval and
  documented checklist sign-off.
- **Draft-to-publish/immutability:** release workflow runs preflight + build/
  snapshot/checksum/upload into a **draft GitHub Release** under release-environment
  approval, runs postflight artifact/checksum/unsigned-status checks, then requires
  a deliberate maintainer review/publication action. Failed validation blocks
  publication; only failed drafts may be deleted before publication. Enable GitHub
  release/asset immutability where available; otherwise enforce never-replace
  published assets in runbook and verify assets after upload. No snapshot/PR/fork
  publication.
- **Package-manager handoff:** before/through v1.0 publish only canonical GitHub
  Releases archives + checksums + notes (keep naming/layout compatible). After
  v1.0.0 stable has shipped and release workflow/archive naming/checksum/update
  expectations are proven for at least one stable release cycle and maintainers have
  capacity, begin convenience channels (Homebrew tap/formula for macOS/Linux, Scoop
  bucket/winget manifests for Windows, etc.) as best-effort non-canonical installs
  using existing release archives/checksums. Before each channel, verify current
  requirements (including whether it requires deferred macOS notarization/Windows
  Authenticode); if signing is required, defer that channel/use unsigned-checksum
  channel or require an explicit new signing decision—do not silently reverse
  deferred signing. Channel updates derive only from published stable tags/verified
  checksums, may lag GitHub Releases, and GitHub Releases remain canonical. No
  package-manager publishing from snapshots/0.x tags unless explicitly adopted; no
  self-updater.
- **Tests/docs/acceptance:** workflow/policy tests check protected branch/tag/
  environment restrictions, draft-first publication, required CI on release commit,
  no PR/fork release-secret access, and immutability checks; runbook documents
  cadence/protection/draft publication/never-replace/new-patch rollback and
  package-manager post-v1 criteria. Package-manager publishing remains out of scope
  until handoff criteria are met.

## 5. Non-functional requirements

- **Security/supply chain:** least-privilege GitHub Actions permissions, actions
  pinned by full SHA, no untrusted PR access to secrets/self-hosted runners/SDK,
  protected release environment/tag, safe artifact handling, no network at runtime,
  no command execution of project code, and reproducible/verifiable release inputs.
- **Determinism/portability:** cross-platform commands/scripts, path/line-ending/
  timezone/locale robustness, deterministic archives/goldens/metadata checks, and no
  host-specific build paths in binaries.
- **Performance:** cache safe Go build/module layers, cancel superseded CI runs, use
  parallel platform jobs, keep fuzz-smoke/benchmark jobs bounded, and avoid
  unbounded release job times; complete required CI within practical maintainer
  turnaround without weakening coverage.
- **Offline/runtime:** released binary and all tests require no network/licensed
  SDK; public CI does not download SDKs. CI infrastructure may fetch pinned public
  Go modules/actions, but no telemetry/analytics services are added and runtime
  behavior stays offline.
- **Maintainability:** build/release logic lives in testable scripts/Go tools
  rather than duplicated YAML; policy rules are tested; docs and commands stay
  consistent with DESIGN/F01 decisions.

## 6. Dependencies and interfaces

- **F01:** fixture manifest/licensing rules, version/profile policy, metadata
  pipeline and optional SDK workflow constraints, platform/quality gates.
- **F03:** consumes build-info/version data and the minimal `cmd/zilant` entrypoint;
  owns full CLI command surface/helpers/tests.
- **F04–F07:** consume build/test fixture/golden setup; F05 supplies committed
  metadata pack and embedding hook; F06/F07 use build outputs/CI only via public
  internal APIs.
- **Later features:** add parser/RBS/HLSL/formatter goldens, CLI/LSP tests,
  fuzz targets, and benchmarks to the F02 harness; F02 must not preempt their
  design decisions.

## 7. Acceptance criteria

- Clean checkout builds `cmd/zilant` with pinned Go `1.27.5`, `CGO_ENABLED=0`, and
  documented commands on Linux/macOS/Windows; no cgo/runtime dependency.
- Required public CI runs with no SDK/secrets/self-hosted runner, covers all
  promised platform targets, runs vet/format/tests/race (where supported)/builds/
  policy+license+fixture checks, and fails on regressions; SDK-run tests skip
  cleanly when absent and fail when explicitly misconfigured.
- Optional SDK workflow is manual/protected/self-hosted-only, cannot run on fork
  PRs, performs no SDK caching/upload, produces only sanitized outputs, cleans up,
  and workflow-policy tests enforce these rules with synthetic fake-SDK harness
  tests.
- Release snapshot/dry-run builds all supported artifacts (including
  `linux/arm64`) with deterministic names/archives/checksums, injects verifiable
  build metadata, includes LICENSE/notices, passes artifact/SDK-contamination
  scans, and clearly labels artifacts unsigned; production publication requires
  protected approval and records checksum verification and unsigned status (no
  signing secrets/credentials required). Required arm64 native CI policy checks
  ensure the platform is not silently dropped or demoted to cross-compile-only.
- `.goreleaser.yaml` is valid under the pinned GoReleaser OSS version (no Pro-only
  requirement), produces our exact archive/checksum/changelog rules, and works with
  preflight/postflight wrappers and pinned supply-chain configuration; GoReleaser
  defaults that conflict with F02 requirements are explicitly overridden/tested.
- Reproducibility check passes for at least one target (or documented platform
  exception), and `--version`/metadata smoke tests verify tag/commit/build info.
- Documentation covers contributor build/test commands, CI policy/SDK workflow,
  release/cadence/protection/draft-publication/immutability/tagging/checksum/
  unsigned-status/checklist, post-v1 package-manager handoff criteria, dependency/
  license policy, and F02 consumer interfaces. No SDK file/content is tracked,
  cached, uploaded, or packaged.
- Protected-branch/tag/release-environment rules and draft-first publication are
  documented/tested (with plan-availability fallback); published tags/assets are
  immutable/never reused; package managers are not published before the v1 stable
  handoff criterion and channel-requirement checks pass.

## 8. Out of scope

- Full CLI commands/flags/output schemas/exit-code behavior (F03).
- Config file parsing/validation/schema/discovery (F04).
- Metadata pack contents, generator implementation, and profile curation (F05).
- Project/game-root discovery and file indexing (F06).
- Engine profile selection/version/tier/SDK resolution logic (F07).
- Parser, RBS/types, LSP, linter, formatter implementations and their feature test
  suites.
- Publishing Homebrew/Scoop/winget manifests before the post-v1 stable handoff
  criterion (artifact naming/checksums support them; channel adoption/review is
  tracked after v1.0 stable proves the workflow and channel requirements are
  checked).
- Downloading/executing DragonRuby, running project code, macOS/Windows code
  signing/notarization or certificate/credential procurement (deferred until
  explicit future decision), or implementing a self-updater.

## 9. Open decisions and risks

No open review questions remain; all F02 decisions were resolved on 2026-12-30.
Implementation risks (signing deferred, Linux arm64 runner availability/cost,
benchmark baseline noise, package-manager channel requirements) are tracked in the
requirements/runbook without blocking F02 approval.

## 10. Resolved review decisions

- **Module/repository identity (2026-12-30):** use module path
  `github.com/asimmons91/zilant` and canonical repository URL
  `https://github.com/asimmons91/zilant`; `cmd/zilant` is the main package path;
  no custom vanity/unqualified module path. Update mechanically if repository
  transfers/renames before first public tagged release; keep stable thereafter under
  Go module-path rules.
- **Release archives, tags, and changelog (2026-12-30):** strict SemVer 2.0 stable
  tags `vMAJOR.MINOR.PATCH` (annotated; protected; prereleases excluded initially);
  displayed version without `v`; tag/version/changelog agreement required. Archive
  naming `zilant_<version>_<os>_<arch>.tar.gz` (Linux/macOS) and `.zip` (Windows),
  lowercase OS/arch, containing binary + LICENSE + NOTICE, deterministic entries/
  permissions/mtimes. Checksums `zilant_<version>_checksums.txt` sorted lowercase
  SHA-256 `<hash>  <file>` lines computed from final release archives. Root
  `CHANGELOG.md` uses `## [Unreleased]` and newest-first
  `## [X.Y.Z] - YYYY-MM-DD` sections with optional Added/Changed/Fixed/Removed/
  Security groups; human-curated source of truth never rewritten by release;
  release notes assembled from matching section + bundled metadata profile facts +
  checksum/verification/unsigned-status details; dry-run/tests validate naming/
  contents/determinism/checksum/tag/changelog rules.
- **GoReleaser automation (2026-12-30):** adopt GoReleaser OSS (MIT, exact reviewed
  version pinned; currently v2.20.x) as release build/archive/checksum/GitHub
  Release driver via `.goreleaser.yaml` and thin F02 preflight/postflight wrappers;
  no Pro dependency or runtime binary dependency; custom `--release-notes` from
  `CHANGELOG.md` (no auto/AI/remote changelog; don't disable changelog pipe);
  OSS-compatible checksum verification (no Pro verify requirement); pinned binary/
  action supply chain, Go `1.27.5`/`GOTOOLCHAIN=local`, deterministic archive
  settings verified by tests, policy/licensing/reproducibility scripts remain ours;
  update F02 deliverables/R13/acceptance accordingly.
- **Code signing/notarization deferred (2026-12-30):** defer macOS/Windows signing
  and notarization indefinitely until the project has enough users to justify
  setup. Current releases are unsigned and clearly labeled in release notes/docs/
  checklist with accurate OS-warning guidance and mandatory SHA-256 checksums;
  no signing credentials/secrets/hooks/certificate provisioning are part of F02.
  Any future signing adoption requires a new explicit approved requirement/policy.
- **PR CI scope (2026-12-31):** keep pull-request CI Linux-only (`ubuntu-24.04`
  amd64 + required native `ubuntu-24.04-arm` arm64) to avoid macOS/Windows runner
  overhead for code with few OS-specific APIs; run the full native macOS
  (`macos-15` arm64, `macos-15-intel` amd64) and Windows (`windows-2022` amd64)
  matrix on pushes to `main` and require those check-runs in release preflight
  before publication. Update `docs/ci.md` and DESIGN §7.7 accordingly.
- **Linux arm64 v1 support (2026-12-30):** add `linux/arm64` to promised v1
  platforms and release artifacts (`zilant_<version>_linux_arm64.tar.gz`); require
  native GitHub-hosted `ubuntu-24.04-arm` CI job (pinned image label; tests/build/
  smoke; required, not allow-failure; race where supported) in PR/main/release
  matrix; no QEMU/cross-only support claim; if runner unavailable/cost-unacceptable,
  remove/reclassify in reviewed change or use native self-hosted runner; update
  DESIGN §1.6/§1.9/§7.7 accordingly.
- **Dependency/license/vendoring policy (2026-12-30):** use modern Go modules
  (`go.mod`/`go.sum`, checksum DB verification) with no vendoring/`vendor/`
  directory; stdlib-first, minimal direct/transitive deps, core parsers/analyzers
  Zilant-owned pure Go, no cgo/native/runtime network/telemetry. License allowlist:
  MIT, BSD-2/3-Clause, ISC, 0BSD, Zlib, BSL-1.0, Apache-2.0 with NOTICE, Unlicense/
  CC0-1.0 with provenance (dual license requires recorded allowlisted branch);
  MPL/EPL/LGPL/custom/data licenses require explicit review; GPL/AGPL/SSPL/BUSL/
  Commons Clause/non-commercial/no-license/unknown disallowed. Every direct dep
  needs PR rationale+license/transitive review; CI generates license/notice
  inventory from Go module metadata/license files and fails on gaps; release notices
  cover linked modules; updates are explicit reviewed module bumps; dev/release
  tools pinned/provenance-tracked separately, not embedded. Offline local builds may
  use a pre-populated module cache.
- **CI fuzz-smoke/benchmark policy (2026-12-30):** required normal tests always run
  committed fuzz seed/corpus regression on every native platform; required Linux
  amd64 fuzz-smoke job runs each discovered `Fuzz*` target 5s default (`-fuzztime=5s`)
  with 5-minute job timeout (split/parallelize or revise if aggregate >~2 min);
  extended 60s/target local/manual/optional runs; crash/hang/OOM/timeout fails
  immediately with sanitized minimized artifact; explicit report when no targets
  exist; F02 harness self-tests. Benchmark harness uses Go benchmarks (`-bench`,
  `-benchmem`, JSON) and required smoke mode (`-benchtime=1x`/short, informational,
  `provisional: true`, no hard gates for nonexistent workloads); committed schema
  fields (ID/fixture/OS/arch/Go version/runner class/ns,bytes,allocs/sample count/
  tolerance/commit/date/provisional). Once feature benchmarks exist, compare median
  of 5 samples on same runner/Go version against committed baseline; default
  regression gate >20% median ns/op or >20% bytes/allocs for memory-gated critical
  benchmarks, per-platform baselines, reviewed threshold/baseline updates; DESIGN
  §1.8 DX budgets become feature acceptance/release gates after prototype
  validation. F02 owns harness/jobs/schema/comparison/self-tests/docs/hooks; later
  features own real targets/fixtures/baselines/latency requirements; artifacts
  sanitized/offline/no SDK; self-tests cover crash/hang detection, benchmark JSON,
  >20% synthetic failure/pass, provisional non-gating.
- **Release cadence/protection/package-manager handoff (2026-12-30):** no fixed
  calendar cadence; readiness/milestone-driven pre-1.0 (`v0.x.0` milestones,
  `v0.x.y` fixes), v1.0.0 when full v1 scope/gates pass, post-1.0 SemVer without
  fixed cadence/LTS; critical fixes as patches. Annotated tags on protected release
  branches, never moved/deleted/reused; defective releases fixed by new patch.
  Protect `main` with required full CI (including native arm64/policy/license),
  no force pushes/deletions/review where available; protect `v*.*.*` tags and
  `release` environment restricted to protected tags/maintainer approval; default
  workflow permissions read-only; release job minimal `contents: write` via
  `GITHUB_TOKEN`, no broad PATs, no PR/fork/optional SDK access. Draft-first GitHub
  Release flow under protected approval: preflight/build/upload draft/postflight
  checks then deliberate maintainer publish; only failed drafts deletable; enable
  GitHub release immutability where available else never-replace runbook + post-
  upload verification. Package managers only after v1.0 stable proven for at least
  one stable cycle and maintainer capacity: Homebrew tap/formula, Scoop/winget as
  best-effort non-canonical channels from existing archives/checksums, verify
  channel requirements (deferred signing not silently reversed; defer channel or
  explicit new signing decision), updates from published stable tags only, may lag
  GitHub Releases; no package-manager publishing from snapshots/0.x tags; no
  self-updater. Workflow/policy tests and runbook cover protection/draft/immutable/
  never-replace/new-patch rollback/post-v1 handoff; F02-R14 added.

## 11. Review sign-off

- **Approved by user:** 2026-12-30
- **Status:** F02 requirements approved; all seven open review questions resolved and
  recorded. Implementation proceeds under the F02 milestones/workflows defined here;
  F03 detailed requirements are next.


## Milestone 1 implementation note (2026-12-31)

F08–F12 add no change to F02 CI/release policy. Required CI now also runs
`zilant-tool syntax-gen --check`, `zilant-tool f08-coverage --check`, offline
conformance corpus validation, `FuzzParse`/`FuzzLexer` smoke targets, parser
goldens/benchmarks, and F08 fixture/license/NOTICE checks within the existing
jobs/matrix; maintainer reference reconstruction remains outside required CI.
See `docs/ci.md`, `docs/parser.md`, and
`docs/requirements/milestone-1-traceability.md`.
