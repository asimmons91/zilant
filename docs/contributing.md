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
- `internal/` — implementation packages: `cli`, `config`, `metadata`,
  `workspace`, `engine`, `diag`, `encoding`, `diff`, `formatio`, `fix`,
  `buildinfo`, `version`, `fixtures`, `golden`, `tooling`, `policy`, `sdkhelp`.
- `testdata/fixtures/<feature>/` — synthetic MIT fixtures with `manifest.yaml`.
- `docs/requirements/` — approved Milestone 0 implementation contract.
- `docs/research/f01/` — source-cited DragonRuby 7.25 facts and packaging spike.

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
```

- Fuzz smoke discovers `Fuzz*` targets across packages and runs each for 5s by
  default with a bounded per-target timeout derived from `--time` (plus compile
  headroom) and a job bound scaled from total targets; normal `go test ./...`
  always runs seed corpora on every platform. If no targets exist it reports an
  explicit no-target failure (never counted as passing fuzz coverage).
- Benchmark smoke runs `go test -run=^$ -bench=. -benchmem -benchtime=1x -json
  ./...` and writes a sanitized report-only `provisional: true` JSON report.
  Baselines follow `benchmarks/schema.json`; once real feature benchmarks exist,
  compare the median of 5 samples on the same runner/Go version/platform with
  the default 20% regression gate (ns/op, and memory-gated bytes/allocs);
  provisional or absent baselines never fail CI. Baselines are per-platform;
  never compare x86_64 with arm64.
- Outputs go to ignored `dist/`, `tmp/`, or artifacts and never touch SDK paths.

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
