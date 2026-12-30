# Changelog

All notable changes to Zilant are documented in this file. The format follows
Keep a Changelog and the project uses strict SemVer 2.0 stable releases.

## [Unreleased]

### Added

- Milestone 0 foundation: pure-Go CLI shell (Kong), strict `zilant.toml` schema
  v1 config subsystem, embedded DragonRuby 7.25 metadata pack and generator,
  workspace/game-root discovery, and engine/profile/SDK resolution.
- Cross-platform build, test, fuzz-smoke, benchmark-smoke, licensing, policy,
  and reproducible release snapshot tooling with GoReleaser OSS configuration.
- Required public CI matrix (including native Linux arm64), optional
  maintainer-controlled SDK corpus workflow, and release draft workflow.
- Synthetic MIT fixture suite and fixture manifest provenance validation.

### Changed

- Verified packaging placement policy (F01-GAP-12): `zilant.toml` inside a game
  root is packaged; doctor warns and docs recommend placing it outside the game
  directory.

### Security

- Static-only analysis: no project/SDK execution, network, telemetry, crash
  uploads, or self-updater. Unsigned releases are labeled and checksum-verified.
