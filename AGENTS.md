# AGENTS.md

## Current state

- Milestone 0 (F01–F07), Milestone 1 (F08–F12 parser/language foundation), and Milestone 2 (F13–F15 RBS parser/inline dialect, mRuby core profile/signature packs, conservative type checking, and CLI/fmt integration) are implemented in pure Go with offline tests, fixtures, goldens, fuzz targets, benchmarks/baselines, and CI policy gates.
- Milestone 0 requirements `f01`–`f07` (user sign-off 2026-12-30), Milestone 1 requirements `f08`–`f12` (user sign-off 2026-12-31), and Milestone 2 requirements `f13`–`f15` (requirements sign-off 2026-12-31; final implementation sign-off 2027-01-01) are approved contracts; decision logs `docs/requirements/milestone-1-decisions.md`/`milestone-2-decisions.md` and traceability/sign-off bundles `docs/requirements/milestone-1-traceability.md`/`milestone-2-traceability.md` record decisions/evidence.
- Milestone 3 requirements `f16`–`f19` and `f27`–`f36` (user sign-off 2027-01-01) are approved contracts; `docs/requirements/milestone-3-decisions.md` records planning decisions. Implementation has not started; F16 fact-pin research under `docs/research/m3/` is the first implementation prerequisite. Full LSP remains Milestone 4 (`f20`–`f26`, reserved).
- Go is pinned to `1.27.5` in `mise.toml`; module path is `github.com/asimmons91/zilant`, matching origin `git@github.com:asimmons91/zilant.git`.
- Verification: `go test -race ./...`, `go run ./cmd/zilant-tool verify`, `go run ./cmd/zilant-tool syntax-gen --check`, `go run ./cmd/zilant-rbs-syntax-gen --check`, `go run ./cmd/zilant-tool f08-coverage --check`, `go run ./cmd/zilant-tool rbs-coverage --check`, `go run ./cmd/zilant-tool rbs-packs --check`, `go run ./cmd/zilant-tool f15-coverage --check`, `go run ./cmd/zilant-tool verify-policy`, `go run ./cmd/zilant-tool licenses --check`, `mise exec -- goreleaser check`. Metadata pack regeneration requires a local licensed SDK: `go run ./cmd/zilant-metadata-gen --sdk "$ZILANT_DRAGONRUBY_PATH" --check`.
- Parser/language/type docs: `docs/parser.md`, `docs/diagnostics.md`, `docs/rbs.md`, `docs/inline-rbs-v1.md`, and `docs/research/f08/`, `f13/`, `f14/`, `f15/`; keep these and metadata/config/cli/ci docs in sync when changing F08–F15 behavior.

## Authoritative sources

- `docs/DESIGN.md` — high-level design and accepted cross-cutting decisions.
- `docs/requirements/f01…f19` and `docs/requirements/f27…f36` — approved detailed requirements, acceptance criteria, and resolved decision tables (milestone decisions in `milestone-1-decisions.md`, `milestone-2-decisions.md`, `milestone-3-decisions.md`). Treat these as specifications; do not silently re-litigate locked choices.
- `docs/research/f01/` — source-cited DragonRuby `7.25` facts (`00-summary.md`, `01`–`09`), `source-manifest.yaml` hashes/revisions, and external source provenance.
- `docs/research/f13/`, `f14/`, `f15/` — pinned RBS/inline, mRuby core profile/signature-pack, and type-checker facts/source manifests, with coverage reports at `docs/research/f13/coverage.json`, `docs/rbs-coverage.json` (F14), and `docs/research/f15/coverage.json`.
- `testdata/fixtures/<feature>/manifest.yaml` — committed fixture metadata (path/kind/source/revision/license/origin/purpose) for feature dirs `f01`, `f04`–`f08`, and `f13`–`f15`.
- If an accepted decision changes, update the relevant requirement doc and `docs/DESIGN.md` (and research summary when applicable) rather than diverging in code/tests.

## Non-negotiable product constraints

- **Static-only:** Zilant must never execute project code, DragonRuby, the SDK, or external tools; no runtime network, telemetry, crash uploads, or self-updater. Analysis only inspects files.
- **Single pure-Go binary:** no cgo, native libraries, Ruby/Node runtime, WASM parser runtime, or translated C; language parsers/analyzers are owned by Zilant.
- **SDK/licensing boundary:** local `dragonruby-pro-*` directories/zips are licensed, gitignored, read-only research input. Never commit, copy, cache in CI, upload, or embed SDK files/docs/samples/assets/binaries/EULA/license keys. Do not run `dragonruby-publish`/engine probes without explicit approval.
- **Committed fixtures:** synthetic MIT fixtures or verified permissive upstream fixtures with attribution and manifest provenance only; never copy SDK samples/assets/docs. Fixtures live under per-feature `testdata/fixtures/<feature>/` directories with adjacent `manifest.yaml` metadata; keep fixture metadata/licensing valid.
- **CI policy:** required/public CI must work with no SDK, secrets, self-hosted runner, or network access to licensed material. SDK-dependent tests skip cleanly when absent and fail only when explicitly misconfigured; optional SDK workflows are maintainer-controlled, protected, read-only, no caching/uploads, sanitized outputs only.
- **Dependencies:** modern Go modules via `go.mod`/`go.sum`; no `vendor/` directory. Stdlib-first, explicit permissive license allowlist, no cgo/runtime-network deps (F02).
- **Release policy:** Linux amd64/arm64 + macOS arm64/amd64 + Windows amd64 (Linux arm64 requires native CI); macOS/Windows signing/notarization is deferred indefinitely; releases are unsigned, clearly labeled, and carry mandatory SHA-256 checksums.

## Locked implementation choices to honor

- **CLI (F03):** Kong (`github.com/alecthomas/kong`, pinned version); fixed commands `lsp`, `lint`, `fmt`, `doctor`, `version`, `help`; no extra commands/aliases/completion. Exact exit codes, JSON schemaVersion 1, SARIF 2.1.0, human/color/diff/help/doctor/LSP contracts are in F03.
- **Project config (F04):** `zilant.toml` schema version 1 is strict/read-only; `pelletier/go-toml/v2` behind an internal adapter; no user-global config or env config overrides; `--config` replaces discovery; invalid config is fatal for CLI but LSP keeps last-known-good/default with diagnostics.
- **Metadata (F05):** profile `dragonruby-7.25`, metadata schema version 1; canonical JSON packs and overlays only — **no YAML parser/dependency for metadata** (`zilant.toml` stays TOML). Generator is maintainer-only/non-shipped; canonical packs are committed and embedded with `go:embed`; runtime never scans SDK/network/loads external packs.
- **Workspace discovery (F06):** game roots via `app/main.rb`/`app/main.rbc` (candidate `app/` + `metadata/game_metadata.txt`); `zilant.toml` is never a game-root marker. Canonical `ScopeID`/`FileID` exact-case `/` paths; shared pure-Go glob/gitignore matcher; precedence built-ins > config excludes > nested project `.gitignore` > config includes; no external `git` process; directory symlinks never traversed.
- **Engine resolution (F07):** target precedence CLI `--engine-version` > config `[engine] version` > valid detected SDK version > newest bundled inferred; version-sensitive diagnostics only for exact profile match; no-SDK zero-config is normal/quiet. Tier precedence CLI `--tier` > config `[engine] tier` > verified static SDK signal > unknown; never infer Indie/Pro from a Pro SDK, source manifest, binaries, samples, or execution. SDK discovery is bounded read-only file inspection (`docs/version.txt` + top `CHANGELOG-CURR.txt` agreement; optional `VERSION.txt` provenance).
- **RBS parser/inline (F13):** pure-Go RBS 4.4.1 lexer/parser/tree/AST/serializer and Zilant Inline RBS v1 extraction per `docs/inline-rbs-v1.md`; no Ruby/Prism/parser generator; inline diagnostics provider `rbs`, shared invalid UTF-8 provider `syntax`.
- **Core profile/signature packs (F14):** embedded canonical typed metadata/RBS signature packs for `mruby-core-profile`/DragonRuby layers with availability truthfulness (`available`/`absent`/`uncertain`), canonical joins/IDs, BSD-2 attribution, and maintainer-only extraction; no runtime SDK/disk/network reads.
- **Type environment/checker (F15):** immutable per-scope environment (core < DragonRuby < project `.rbs` < inline), conservative local checker with unknown/untyped/dynamic dominance, provider-`rbs` environment diagnostics, provider-`types` diagnostics gated by `[rbs] type-diagnostics` (default `off`), no RBS/type fixes, and passthrough/refusal `.rbs` formatting.

## Working conventions

- Use **Conventional Commits** for commit messages: `<type>[(scope)][!]: <imperative summary>` (e.g. `feat(cli): add lint command`, `fix(metadata): reject duplicate profiles`, `docs(requirements): finalize f07`). Allowed types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`. Use lowercase types, concise imperative subjects, and `!` or a `BREAKING CHANGE:` footer for breaking changes; add a body/footer only when useful.
- Name branches `<type>/<kebab-case-summary>` using the same Conventional Commit type as the primary work (e.g. `feat/cli-shell`, `fix/config-reload`, `docs/f07-requirements`); lowercase ASCII, hyphens only, no spaces/underscores.
- After creating a pull request, run the repo's code-review skill (`.opencode/skills/code-review/SKILL.md`) on the PR branch/diff. Fix every finding, commit with Conventional Commits, and push to the same PR; repeat the review/fix cycle until the review comes back clean. A PR is mergeable only after a clean review.
- Cap the automated review/fix loop at **5 review rounds**. If findings remain after round 5, post the final findings as a comment on the PR for manual review and do not mark the PR mergeable or merge it.
- Keep research claims citation-backed using `$SDK/...` paths/lines or public URL + revision/access date; record provenance in research/manifest files.
- Tests/commands should be deterministic, cross-platform-safe (UTF-8/LF CLI output, exact-case canonical paths, Windows path handling), and free of SDK/network/engine execution; add synthetic fixtures + manifest entries rather than copying licensed material.
- `.opencode/skills/code-review/SKILL.md` defines the repo's code-review skill; no existing `AGENTS.md`/`CLAUDE.md`/`opencode.json` instructions were present before this file.
