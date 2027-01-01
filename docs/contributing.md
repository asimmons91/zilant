# Contributing and local development

## Toolchain

- **Go:** pinned to `1.27.5` in `mise.toml`, CI workflows, and build tooling.
  Builds enforce `CGO_ENABLED=0` and `GOTOOLCHAIN=local`.
- **GoReleaser:** pinned to `2.20.7` (MIT, OSS) in `mise.toml` and CI. It is a
  dev/release tool and is never embedded in or required by the `zilant` binary.
- Standard builds require no Ruby, Node, native libraries, or SDK.

## Repository layout

- `cmd/zilant` — shipped CLI binary entrypoint.
- `cmd/zilant-tool` — cross-platform dev/release tooling (not shipped).
- `cmd/zilant-metadata-gen` — maintainer-only metadata generator (not shipped).
- `cmd/zilant-syntax-gen` — maintainer-only strict JSON Ruby syntax schema
  generator (`--check` enforced in verify/CI; not shipped).
- `cmd/zilant-rbs-syntax-gen` — maintainer-only strict JSON RBS syntax schema
  generator (`--check` enforced in verify/CI; not shipped).
- `internal/` — implementation packages: `cli`, `config`, `metadata`,
  `workspace`, `engine`, `diag`, `encoding`, `diff`, `formatio`, `fix`,
  `syntax`, `syntaxgen`, `lexer`, `parser`, `conformance`, `reference`,
  `buildinfo`, `version`, `fixtures`, `golden`, `tooling`, `policy`, `sdkhelp`.
- `testdata/fixtures/<feature>/` — synthetic MIT fixtures with `manifest.yaml`;
  `testdata/fixtures/f08/` additionally contains manifested `corpus.json`
  expectations/delta mapping and one attributed verified-permissive mRuby excerpt.
- `testdata/goldens/parser/` — deterministic generated-JSON parser goldens.
- `docs/requirements/` — approved Milestone 0 and Milestone 1 (F08–F12)
  implementation contracts; `docs/requirements/milestone-1-decisions.md` and
  `docs/requirements/milestone-1-traceability.md` record decisions/evidence.
- `docs/research/f01/`, `docs/research/f08/`, `docs/research/f13/`, and
  `docs/research/f14/` — source-cited DragonRuby 7.25 facts, grammar-delta/
  RBS/inline fact sheets/manifests/provenance, and coverage reports; generated
  F14 coverage is `docs/rbs-coverage.json`.

## Cross-platform commands

All commands are implemented as Go tooling so Linux, macOS, and Windows run the
same logic (no bash-only release path):

```sh
go run ./cmd/zilant-tool build --target linux/amd64 --out dist/zilant
go run ./cmd/zilant-tool test
go run ./cmd/zilant-tool race
go run ./cmd/zilant-tool vet
go run ./cmd/zilant-tool fmt-check
go run ./cmd/zilant-tool verify
go run ./cmd/zilant-tool fuzz-smoke --time 5s
go run ./cmd/zilant-tool bench-smoke --out bench-report.json
go run ./cmd/zilant-tool release snapshot --out dist --verify-repro
go run ./cmd/zilant-tool release verify --version <ver> --commit <commit> --build-date <build-date> --dir dist
go run ./cmd/zilant-tool licenses --check
go run ./cmd/zilant-tool verify-policy
go run ./cmd/zilant-tool syntax-gen --check
go run ./cmd/zilant-rbs-syntax-gen --check
go run ./cmd/zilant-tool f08-coverage --check
go run ./cmd/zilant-tool rbs-coverage --check
go run ./cmd/zilant-tool rbs-packs --check
go run ./cmd/zilant-tool f15-coverage --check
go test ./internal/typecheck ./internal/rbstypes
```

- Fuzz smoke discovers `Fuzz*` targets across packages and runs each for 5s by
  default with a bounded per-target timeout derived from `--time` (plus compile
  headroom) and a job bound scaled from total targets; normal `go test ./...`
  always runs seed corpora on every platform. If no targets exist it reports an
  explicit no-target failure (never counted as passing fuzz coverage).
- Benchmark smoke runs `go test -run=^$ -bench=. -benchmem -benchtime=1x -json
  ./...` and writes a sanitized report-only `provisional: true` JSON report
  including parser/lexer benchmarks with allocations. Baselines follow
  `benchmarks/schema.json`; parser entries for Go 1.27.5/linux/amd64
  (`github-actions-linux-amd64` class, five samples, 20% ns/bytes/allocs gate,
  1000-line ≤30 ms envelope) are committed in `benchmarks/baselines.json`.
  Comparator matching canonicalizes Go's `-N` CPU suffix; provisional or absent
  baselines and non-matching platforms remain report-only. Refresh baselines
  only from reviewed same-runner/platform/Go runs; never compare x86_64 with
  arm64.
- Parser/lexer quality gates: `go test ./...` runs conformance corpus checks,
  encoding/position parity, parser goldens (never auto-updated), `FuzzParse`/
  `FuzzLexer` seeds, and `-race` concurrent parse checks. Update parser goldens
  only intentionally with `UPDATE_GOLDENS=1 go test ./internal/parser -run
  TestParserGoldens`, then review the diff.
- Outputs go to ignored `dist/`, `tmp/`, or artifacts and never touch SDK paths.

## Maintainer-only F08 reference workflow

Required CI/public builds never build/run reference mRuby, SDK, Ruby, or network.
Maintainers with a local licensed DragonRuby SDK (read-only) and host
prerequisites **Git**, a **C toolchain**, **Ruby + rake**, and network access for
the pinned upstream archive may run:

```sh
go run ./cmd/zilant-tool reference run \
  --sdk "$ZILANT_DRAGONRUBY_PATH" \
  --workdir /tmp/zilant-reference --check
go run ./cmd/zilant-tool reference run \
  --sdk "$ZILANT_DRAGONRUBY_PATH" \
  --workdir /tmp/zilant-reference --write
go run ./cmd/zilant-tool reference cleanup --workdir /tmp/zilant-reference
```

- `--workdir` must be outside the repository checkout and SDK directory; the
  default is an external temp/cache path (`.../zilant-reference`). Reference
  tooling never commits, pushes, or uploads and never copies SDK patches/source
  into the checkout.
- The workflow verifies original SDK patch SHA-256s/order read-only from
  `$SDK/docs/oss/mruby/dragonruby-mruby-1..10.patch` against
  `docs/research/f08/delta-manifest.json` (the local 7.25 snapshot has a leading
  `mruby/` path prefix and missing trailing newlines on some patches; tooling
  normalizes copies only in the external workspace after hash verification),
  fetches the pinned upstream mruby 3.0.0 archive/commit and verifies
  archive/source-tree hashes, applies patches in order via `git apply` (identical
  duplicate patch snapshot entries are recorded, not applied twice), builds
  upstream `mruby`, compares accept/reject over reference-tagged corpus fixtures,
  and reports mismatches/coverage.
- Default/`--check` is report/check-only and fails with actionable prerequisites
  when inputs/workspace/coverage drift. Only explicit `--write` updates the
  reviewed deterministic `docs/research/f08/coverage.json` derived artifact;
  resulting diffs require review. `reference cleanup` removes the external
  workspace after safety checks.
- Corpus refresh: add original MIT fixtures and/or verified-permissive imports
  with full per-file attribution/revision/license/source/URL in flat
  `manifest.yaml` plus structured `corpus.json`, update NOTICE for imports,
  update `internal/metadata/overlays/language.json` when profile facts change,
  regenerate metadata pack (`zilant-metadata-gen --sdk ...`), regenerate
  coverage (`zilant-tool f08-coverage`), and run offline conformance/golden/fuzz/
  benchmark gates.
- Golden/baseline refresh: update goldens only with explicit `UPDATE_GOLDENS=1`;
  refresh benchmark entries in `benchmarks/baselines.json` only from reviewed
  same-runner/platform/Go runs (at least five samples; runner class
  `github-actions-linux-amd64`, Go 1.27.5, Linux amd64) and verify the 1000-line
  ≤30 ms envelope and >20% ns/bytes/allocs comparator gate.

## Maintainer-only F14 core-profile/signature-packs workflow

Required CI/tests never require Ruby, upstream source, network, or an SDK.
Maintainers with a local licensed DragonRuby SDK (read-only) and network access
for the pinned upstream mruby archive may run:

```sh
go run ./cmd/zilant-tool rbs-profile --sdk "$ZILANT_DRAGONRUBY_PATH" \
  --workdir /tmp/zilant-f14-reference --check
go run ./cmd/zilant-tool rbs-profile --sdk "$ZILANT_DRAGONRUBY_PATH" \
  --workdir /tmp/zilant-f14-reference --write
go run ./cmd/zilant-tool rbs-profile cleanup \
  --sdk "$ZILANT_DRAGONRUBY_PATH" --workdir /tmp/zilant-f14-reference
go run ./cmd/zilant-tool rbs-packs --check
go test ./internal/typecheck ./internal/rbstypes
```

- `rbs-profile` verifies SDK patch hashes/order, fetches/verifies the pinned
  upstream archive/tree, applies normalized copies only in the external
  workdir, checks the patched-tree digest, statically extracts the core profile,
  and generates canonical signature packs/manifests, metadata overlay, coverage
  report, and embedded metadata pack. Default/`--check` is check-only; only
  explicit `--write` updates reviewed committed artifacts. No auto-commit/push/
  upload occurs and no SDK/upstream content is committed.
- `--reference-build` optionally runs upstream mRuby build prerequisites (Ruby +
  rake, C toolchain, Git) in an isolated external tree and enumerates built
  reference modules/methods into a sanitized external report; without them
  static extraction proceeds and CI never requires a build.
- Curated owner kinds, core availability/evidence, and signatures live in
  `internal/rbssigs/overlays/dragonruby-7.25.json` (strict JSON). Reviewed
  profile/signature/join refresh changes are additive and validated against F13.
- Optional approved engine probes produce only sanitized derived ID/status JSON
  and are reconciled advisorily with
  `zilant-tool rbs-profile reconcile --probe probe.json --out reconciliation.json`;
  reconciliation never mutates runtime/profile data and results are promoted
  only through reviewed overlays and `rbs-profile --write`.
- `zilant-tool rbs-packs --check` verifies embedded packs/manifests/source
  hashes, F13 parsing, declaration/join/coverage consistency, overlay sync, and
  `docs/rbs-coverage.json` drift offline; it is part of `verify`, `verify-policy`,
  and required CI.

## Dependency policy

- Modern Go modules (`go.mod`/`go.sum`, checksum-verified), **no vendoring**,
  no cgo/native/runtime-network/telemetry dependencies.
- Stdlib-first. Current direct dependencies:
  - `github.com/alecthomas/kong v1.17.0` (MIT) — CLI parsing.
  - `github.com/pelletier/go-toml/v2 v2.4.3` (MIT) — TOML parser behind the
    `internal/config` adapter.
- `zilant-tool licenses --check` scans every module in the module graph and
  verifies the allowlist plus linked-module notice coverage; `NOTICE` is
  generated from linked modules (`zilant-tool licenses --write-notice`).
- No YAML parser is used for metadata packs/overlays; F05 uses strict JSON only.
- Adding/updating a module requires PR rationale, license allowlist review,
  transitive inventory, `NOTICE` update if linked, and tests.

## Fixtures, goldens, and tests

- `testdata/fixtures/<feature>/manifest.yaml` records every fixture with
  `path`, `kind`, `source`, `revision`, `license`, `origin`, and `purpose`.
  Synthetic MIT/CC0/Unlicense fixtures or verified permissive upstream imports
  with revision/attribution only. `zilant-tool verify-policy` rejects missing
  provenance, unmanifested files, forbidden SDK paths, and disallowed licenses.
- Goldens use `internal/golden` with an explicit opt-in:
  `UPDATE_GOLDENS=1 go test ./...`. Normal/CI runs never update goldens.
- Tests must be deterministic, isolated in temp dirs, free of network/SDK
  dependence, and cross-platform safe (LF/UTF-8 output, exact-case paths).
- Optional licensed SDK tests use `internal/sdkhelp`: absent
  `ZILANT_DRAGONRUBY_PATH` skips cleanly with a visible reason; explicitly
  configured invalid/incomplete SDK fails. The helper reads only version/
  provenance files and never executes/copies SDK content.

## Consumer interfaces (F02 → F03–F07)

- `internal/buildinfo`: injected `Version`, `Commit`, `BuildDate`, `Dirty`,
  `Marker`; `Current()`/`DisplayVersion()` for version/doctor and smoke tests.
- `internal/fixtures`: fixture manifest validation and golden helpers.
- `internal/tooling`: build/release/fuzz/benchmark/license/policy interfaces.
- `internal/policy`: repository/workflow/SDK-free gates.
- `internal/sdkhelp`: two-tier licensed SDK test helper.
- Metadata embedding hook: `internal/metadata` embeds committed canonical packs
  generated by `cmd/zilant-metadata-gen`; public builds need no SDK.
- Parser/consumer hooks (F08–F12): `internal/parser` immutable `Result`
  (CST/AST/tokens/comments/attachments/require facts/ranges/diagnostics/profile
  confidence/serializer); `internal/syntax` generated types/visitors/serializer;
  `internal/lexer` source/encoding/trivia/Scanner modes; `internal/conformance`
  offline corpus/expectation/delta coverage validation; `internal/reference`
  maintainer-only reference workflow. See [docs/parser.md](parser.md) and
  [docs/diagnostics.md](diagnostics.md).
