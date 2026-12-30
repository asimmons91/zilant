# Dependency, licensing, and provenance policy

## Module policy

- Module path: `github.com/asimmons91/zilant`; canonical repository:
  `https://github.com/asimmons91/zilant`.
- Pure Go, `CGO_ENABLED=0`, `GOTOOLCHAIN=local`, Go pinned `1.27.5`.
- Modern Go modules via `go.mod`/`go.sum` and checksum database verification;
  **no vendoring** (`vendor/` forbidden), no cgo/native libraries, no runtime
  network/telemetry dependencies, no runtime YAML parser.
- Stdlib-first; core parsers/analyzers remain Zilant-owned pure Go.

### Current direct dependencies

| Module | Version | License | Rationale |
|---|---|---|---|
| `github.com/alecthomas/kong` | `v1.17.0` | MIT | Locked F03 CLI framework (fixed command registry, controlled parsing/help). |
| `github.com/pelletier/go-toml/v2` | `v2.4.3` | MIT | Locked F04 TOML 1.1.0 parser behind `internal/config` adapter; low-level AST isolated for exact ranges. |

All module-graph modules (including indirect test-only modules pulled by Kong's
module graph) are scanned by `zilant-tool licenses --check`; only modules linked
into `cmd/zilant` are included in the generated `NOTICE` and release archives.
F05 metadata uses strict stdlib JSON only (no YAML dependency).

## License allowlist

Allowed: MIT, BSD-2-Clause, BSD-3-Clause, ISC, 0BSD, Zlib, BSL-1.0, Apache-2.0
(preserve NOTICE/attribution), Unlicense, CC0-1.0 with provenance. Dual-licensed
modules require a recorded allowlisted branch (e.g. `MIT OR MPL-2.0` passes with
selected `MIT`; `MIT AND GPL-3.0` fails).

Requires explicit maintainer/licensing review: MPL-2.0, EPL-2.0, LGPL-2.1/3.0,
custom/data licenses. Disallowed: GPL/AGPL/SSPL/BUSL/Commons Clause/
non-commercial/no-license/unknown and cgo/native/telemetry/network
dependencies.

### Checks and accountabilities

- `zilant-tool licenses --check` reads `go list -m -json all`, detects licenses
  from module license files, identifies linked modules with `go list -deps
  ./cmd/zilant`, fails on prohibited/unknown/missing/review-required licenses or
  missing notice text, and verifies `NOTICE` matches generated linked-module
  notices.
- `zilant-tool licenses --write-notice` regenerates `NOTICE` (reviewable diff
  before commit).
- Workflow policy checks pin GitHub Actions to full commit SHAs and GoReleaser
  to exact `2.20.7` (MIT, OSS); GoReleaser is not embedded in zilant.

### Adding or updating a dependency

1. Document purpose, alternatives considered, license allowlist result,
   transitive module count, and maintenance status in the PR.
2. Pin exact reviewed version in `go.mod`/`go.sum`; run `zilant-tool
   licenses --write-notice` and commit the reviewed `NOTICE` change.
3. Run `zilant-tool verify` and full CI; ensure no cgo/runtime network/telemetry
   and no vendoring; update docs accordingly.

## Fixtures and SDK provenance

- Committed fixtures live under `testdata/fixtures/<feature>/` with a
  `manifest.yaml` (`path`, `kind`, `source`, `revision`, `license`, `origin`,
  `purpose`). Only synthetic MIT/CC0/Unlicense or verified permissive upstream
  fixtures with revision/attribution are allowed; every file must be manifested.
- Licensed DragonRuby SDK content (`dragonruby-pro-*` dirs/zips, EULA, license
  keys, docs/samples/assets/binaries) is gitignored and never tracked, cached in
  CI, uploaded, copied into fixtures, or embedded in metadata/releases.
- `zilant-tool verify-policy` scans tracked files/worktree for forbidden SDK
  paths, binaries, archives, vendor dirs, workflow policy gaps, and metadata
  YAML contamination.

## Metadata/content licensing

- Metadata packs contain derived facts, canonical IDs/types/defaults/enums,
  original concise Zilant summaries, statuses/confidence/provenance citations,
  and optional public help URI text. They never embed SDK prose, code examples,
  samples, assets, binaries, EULA text, or license keys.
- Metadata generation is maintainer-only against a local read-only licensed SDK;
  public builds embed committed canonical JSON and need no SDK.
- Optional licensed SDK workflow verifies determinism/diff on temporary derived
  output and uploads only sanitized summary counts/hashes/status.
