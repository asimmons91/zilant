# Zilant

Zilant is a static-only analysis toolchain for DragonRuby projects: a single
pure-Go, offline binary with formatting, linting, configuration, metadata,
workspace discovery, and engine resolution foundations. It never runs project
code, DragonRuby, the SDK, external tools, or network requests at runtime.

## Milestone 0 foundation

- **CLI:** fixed `lsp`, `lint`, `fmt`, `doctor`, `version`, `help` commands plus
  `--version`/`--help`/`-h` and global flags. See [docs/cli.md](docs/cli.md).
- **Project config:** strict read-only `zilant.toml` schema version 1 with
  discovery, source tracking, overrides, and reload support. See
  [docs/config.md](docs/config.md).
- **Metadata:** embedded canonical JSON profile `dragonruby-7.25` generated
  from committed overlays and maintained offline; no YAML dependency. See
  [docs/metadata.md](docs/metadata.md).
- **Discovery:** game/workspace roots, canonical scope/file IDs, file roles,
  glob/gitignore matching, snapshots, and change events. See
  [docs/discovery.md](docs/discovery.md).
- **Engine resolution:** target version/profile selection, read-only SDK
  inspection, tier resolution with no inference, and structured warnings. See
  [docs/engine.md](docs/engine.md).
- **Build/release:** cross-platform Go tooling, required public CI matrix
  (including native Linux arm64), optional licensed SDK workflow, reproducible
  unsigned release snapshots with SHA-256 checksums, and pinned GoReleaser OSS.
  See [docs/contributing.md](docs/contributing.md), [docs/ci.md](docs/ci.md),
  [docs/release.md](docs/release.md), and
  [docs/dependencies.md](docs/dependencies.md).

## Milestone 1 language/parser foundation

- **Language profile + corpus:** versioned `dragonruby-7.25` metadata `language`
  facts (mRuby 3.0.0 + ten ordered patches), grammar-delta fact sheet/manifest
  with provenance, original MIT fixtures + attributed upstream mRuby excerpt,
  expectations/delta coverage, and maintainer-only pinned reference workflow.
  See [docs/research/f08/grammar-delta.md](docs/research/f08/grammar-delta.md).
- **Lexer/parser/trees:** pure-Go lossless lexer with UTF-8/BOM/CRLF/CR/magic
  comment handling and positions, strict JSON syntax schema + deterministic
  `zilant-syntax-gen --check`, hand-written Pratt/recursive-descent parser,
  authoritative lossless CST + normalized AST views, comments/trivia/attachment,
  syntactic require facts, recovery, limits/cancellation, deterministic JSON
  serializer, and provider-`syntax` diagnostics.
- **CLI + quality gates:** default `lint`/`fmt` parse `.rb` files with per-target
  resolved profile (lint reports diagnostics/exit `1`; fmt refuses invalid files
  with no writes). Offline conformance, `FuzzParse`/`FuzzLexer`, parser goldens,
  encoding/position parity matrix, parser benchmarks/baselines/gate, and consumer
  contracts. See [docs/parser.md](docs/parser.md) and
  [docs/diagnostics.md](docs/diagnostics.md).

## Quick start

Toolchain: Go `1.27.5` (pinned in `mise.toml`), pure Go (`CGO_ENABLED=0`).

```sh
go run ./cmd/zilant --version
go run ./cmd/zilant doctor
go run ./cmd/zilant lint --format json app/main.rb
go run ./cmd/zilant fmt --check .
go run ./cmd/zilant-tool verify
```

Optional maintainer tools: GoReleaser `2.20.7` (pinned in `mise.toml`) and a
local licensed DragonRuby SDK only for offline metadata regeneration and the
maintainer-only `zilant-tool reference` workflow (Git, C toolchain, Ruby/rake).

## Configuration placement

Keep `zilant.toml` outside the packaged game directory (for example at the
repository root beside `mygame/`) when using the full SDK layout. In a
game-only repository, a config inside the game root is supported, but dragonruby
packaging copies it into builds; `doctor` reports this as a setup warning. The
2026-12-30 packaging spike verified this behavior; see
`docs/research/f01/04-layout-and-loading.md`.

## Security and licensing

- No runtime network, telemetry, crash uploads, auto-update, or project/SDK
  execution.
- Licensed DragonRuby SDK files are gitignored and never committed, cached in
  CI, embedded, or packaged.
- Zilant is MIT licensed; see [LICENSE](LICENSE) and [NOTICE](NOTICE).
- Releases are unsigned and clearly labeled; verify archives with the
  mandatory SHA-256 checksum file.
