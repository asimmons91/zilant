# CI policy and workflows

## Required public CI (`.github/workflows/ci.yml`)

Runs on pull requests and pushes to `main`. It requires no SDK, no secrets, no
self-hosted runner, and no network access to licensed resources. Permissions are
read-only (`contents: read`), actions are pinned by full 40-hex commit SHA,
concurrency cancels superseded runs, and every job has `timeout-minutes`.

| Job | Purpose |
|---|---|
| `format-vet-policy` | `gofmt` check, `go vet`, `go mod tidy -diff` (no vendor), `zilant-tool syntax-gen --check` and `zilant-rbs-syntax-gen --check` (strict schema/generated drift), `zilant-tool f08-coverage --check`, `rbs-coverage --check`, and `rbs-packs --check` (offline parser/RBS/inline conformance + F14 embedded signature-pack/overlay/coverage verification), F16 `docs/research/m3/` manifest/citation/gap-register policy validation, F17 offline canonical metadata pack/coverage/preserved-ID validation (`metadata.VerifyCommittedOffline`; no SDK/network), fixture/F08/F13/F14/F17 corpus/license/workflow/repo policy checks, dependency license inventory, pinned GoReleaser config validation (`goreleaser check`, v2.20.7). |
| `test` matrix (PR + main) | Native `go test ./...` (including F08 conformance corpus, parser/lexer/golden/parity/consumer tests, `FuzzParse`/`FuzzLexer` seeds), race tests where supported, native `--version` smoke, and native build on Linux: `ubuntu-24.04` (linux/amd64), `ubuntu-24.04-arm` (linux/arm64, required native job). Pull requests run only this Linux matrix to keep PR CI fast; `ubuntu-latest` is intentionally not used. |
| `test-other` matrix (push to `main` only) | Full native verification for the remaining promised platforms using supported hosted labels: `macos-15` (darwin/arm64), `macos-15-intel` (darwin/amd64), `windows-2022` (windows/amd64). Skipped on pull requests; release preflight requires these checks on the release commit from `main`. |
| `release-snapshot` | Builds all five targets reproducibly, deterministic archives/checksums, verifies reproducibility of at least one target, uploads only sanitized snapshot artifacts (binary archives + checksums, 7-day retention). |
| `fuzz-smoke` | Linux amd64, 5-minute job timeout; runs every discovered `Fuzz*` target (`FuzzParse`, `FuzzLexer`, `FuzzLoadGraph`, `FuzzRequireResolve`, `FuzzIndex`, plus config/encoding/tooling fuzz targets) for `5s`; uploads a sanitized failing input artifact only on failure. Required CI never fetches/builds/runs reference mRuby/SDK/network. |
| `bench-smoke` | Linux amd64; runs report-only provisional benchmark smoke JSON (`-benchtime=1x`) including parser 1000-line/large-flat/malformed-recovery, lexer, F18 load-graph build/update/resolve, and F19 index build/update/syntax-update/query/join benchmarks with allocations, and uploads the sanitized report. Committed matching-platform baselines (`benchmarks/baselines.json`, go1.27.5/linux/amd64/`github-actions-linux-amd64`, five samples, 20% ns/bytes/allocs gate, parser 1000-line ≤30 ms envelope, F18 load-graph ≈3–4 ms provisional local-dev baseline evidence, F19 index ≈46 ms build / ≈24 ms syntax update provisional local-dev baseline evidence) are checked by comparator tests; non-matching platforms remain report-only. |

Formatting/vet/tests/policy/fuzz/benchmark jobs run through `cmd/zilant-tool`
so local and CI behavior share the same Go implementation. Required checks must
not be marked allow-failure; only CI-verified platforms are advertised. Pull
request CI stays Linux-only (amd64 + arm64) because the codebase rarely depends
on OS-specific APIs; the full macOS/Windows native matrix is verified on pushes
to `main` and required by release preflight before any tag publication.

**Future LSP conformance (Milestone 4, M3-D8):** once the LSP server exists,
required public CI runs deterministic offline protocol-level conformance tests
using real stdio JSON-RPC framing and synthetic fixtures—no editor installs,
network, SDK, or external runtime required. Neovim and VS Code reference-client
smoke harnesses are optional maintainer-run checks outside required public CI,
PR, and release gates; they never require downloading editors or extensions in
required CI. This is the approved clarification/amendment to DESIGN §§4.9 and
7.7.

Linux arm64 uses the GitHub-hosted `ubuntu-24.04-arm` image label (explicitly
pinned; review image updates rather than switching to `ubuntu-latest`). Cost is
bounded by concurrency cancellation and job timeouts. If the runner becomes
unavailable/cost-unacceptable, remove/reclassify Linux arm64 from promised
release support in a reviewed change or provision a native self-hosted runner;
never substitute QEMU or cross-compile-only validation.

## Optional licensed SDK corpus workflow (`.github/workflows/sdk-corpus.yml`)

Not a required external PR check. Policy enforced by workflow-policy tests:

- Trigger: `workflow_dispatch` only; `if: github.ref_protected == true`; no
  pull request, fork, push, schedule, or tag trigger.
- Runner: `self-hosted` pre-provisioned with a read-only licensed SDK; protected
  `sdk-corpus` GitHub Environment with approval.
- Least privilege: `contents: read`; no release secrets/tokens; Go cache
  disabled (`cache: false`); no `actions/cache`; no SDK caching.
- Steps run `zilant-tool sdk-verify` using only `ZILANT_DRAGONRUBY_PATH`
  (`vars.ZILANT_DRAGONRUBY_PATH`) against temporary derived output outside the
  repo, compare regeneration against committed canonical packs/coverage, and
  write only a sanitized summary (`status`, profile/version, hashes, counts,
  coverage match). No SDK files, prose, samples, assets, logs, or binaries are
  uploaded or committed.
- Cleanup removes temp outputs; final `verify-policy --sdk-free` verifies the
  repository/worktree contains no SDK content. No auto-commit/push.

Required public builds/tests never require SDKs or network licensed material.
SDK-dependent tests skip cleanly when `ZILANT_DRAGONRUBY_PATH` is absent and
fail only when explicitly configured invalid/incomplete (`internal/sdkhelp`).
The maintainer-only `zilant-tool reference` and `rbs-profile` reconstruction/
extraction workflows are never invoked by required CI; required conformance
uses committed derived facts/corpus/expectations and embedded profile/signature/
overlay data only (`docs/research/f08/`, `docs/research/f13/`, `docs/research/f14/`,
`testdata/fixtures/f08/`, `testdata/fixtures/f13/`, `testdata/fixtures/f14/`).

## Hosted runner provisioning and security model

- Provision the runner with the licensed SDK outside the repository checkout
  (or gitignored), read-only to the runner user; set the protected repository/
  environment variable `ZILANT_DRAGONRUBY_PATH` to that path.
- Never expose the runner or SDK to fork PRs; only trusted maintainer dispatch
  on protected refs plus environment approval may run it.
- Treat untrusted PRs as read-only input to public CI: no secrets, no release
  environment, no self-hosted runner, no SDK paths.
- Workflow policy tests (`internal/policy`) validate action pinning, trigger
  restrictions, permissions, timeout bounds, runner labels (including native
  arm64), no SDK caching/upload in optional workflows, and draft-first release
  settings.

## Artifacts

Public CI may upload only sanitized build/test outputs: snapshot archives and
checksums, benchmark report JSON, and failing fuzz reproducers (synthetic/
fixture-only). Never upload SDK content, EULA/license keys, raw local files, or
packages containing anything other than the flat binary + `LICENSE` + `NOTICE`.

## Reproducing CI locally

```sh
go run ./cmd/zilant-tool verify
go run ./cmd/zilant-tool syntax-gen --check
go run ./cmd/zilant-rbs-syntax-gen --check
go run ./cmd/zilant-tool f08-coverage --check
go run ./cmd/zilant-tool rbs-coverage --check
go run ./cmd/zilant-tool rbs-packs --check
go run ./cmd/zilant-tool f15-coverage --check
go run ./cmd/zilant-tool fuzz-smoke --time 5s
go run ./cmd/zilant-tool bench-smoke --out bench-report.json
go run ./cmd/zilant-tool release snapshot --version 0.0.0-dev --out dist --verify-repro
mise x goreleaser@2.20.7 -- goreleaser check
```

Parser goldens are checked in normal tests and never auto-update in CI; update
locally only with `UPDATE_GOLDENS=1 go test ./internal/parser -run TestParserGoldens`.
F19 semantic-index golden updates use
`UPDATE_GOLDENS=1 go test ./internal/index -run TestF19FixtureGoldenSummary`
(reviewed changes only; see [index.md](index.md)).
Parser benchmark baselines refresh procedure and maintainer reference workflow
prerequisites/commands are in [docs/contributing.md](contributing.md).

Optional extended fuzz runs: `go run ./cmd/zilant-tool fuzz-smoke --time 60s`.
