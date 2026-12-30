# Release runbook

## Cadence and versioning

- No fixed calendar cadence. Pre-1.0 releases are milestone/readiness-driven
  (`v0.x.0` feature milestones, `v0.x.y` fixes). `v1.0.0` ships when full v1
  scope/quality gates pass.
- Post-1.0 follows SemVer: patch = fixes/security, minor = additive features,
  major = breaking changes; no LTS promise. Security fixes may ship promptly as
  patches.
- Tags are strict stable SemVer 2.0: annotated `vMAJOR.MINOR.PATCH` (no leading
  zeros, repeated `v`, prerelease/build suffixes). Displayed version is
  `MAJOR.MINOR.PATCH` without `v`. Prerelease tags are not part of the v1
  channel initially.
- Release tags are protected (maintainers/release workflow only), placed on
  commits reachable from protected release branches, never moved/deleted/reused.
  Defective releases are superseded by a new patch; history/checksums remain.

## Repository/tag/environment protection

- Protect `main`: required status checks from the full required public CI matrix
  (including native `ubuntu-24.04-arm`), no force pushes/deletions, review
  requirement where the repository plan supports it, stale-review dismissal.
- Protect tags matching `v*.*.*` to release maintainers/workflows; enforce
  annotated tags.
- Create a protected `release` GitHub Environment restricted to protected tags
  plus maintainer approval. Release tokens/secrets are accessible only there;
  default workflow permissions are read-only and the release job requests only
  `contents: write` (+ `checks: read`) via `GITHUB_TOKEN`; no broad PATs.
- Where plan limitations prevent two-person/required-reviewer settings, use
  explicit maintainer draft approval and documented checklist sign-off.

## Changelog and release notes

- Root `CHANGELOG.md` follows Keep-a-Changelog-style headings:
  `## [Unreleased]` during development and newest-first
  `## [X.Y.Z] - YYYY-MM-DD` sections with optional
  Added/Changed/Fixed/Removed/Security groups.
- Human-curated changelog is the source of truth and is never rewritten by
  release tooling. The release tag version must have a non-empty matching
  section.
- `zilant-tool release preflight` validates tag/version/changelog/commit/clean
  worktree/required CI, extracts the matching section, appends bundled
  DragonRuby metadata profiles, checksum/verification instructions, and the
  mandatory unsigned-release notice into `release-notes.md`. GoReleaser receives
  this file via `--release-notes=release-notes.md` (auto/AI/remote changelog is
  not used; `changelog.disable: true` is not set).

## Tooling and supply chain

- GoReleaser OSS is pinned to `2.20.7` (MIT) in `mise.toml` and pinned by full
  commit SHA (`goreleaser/goreleaser-action`) with exact version in CI/release
  workflows. No GoReleaser Pro features are used.
- `.goreleaser.yaml` defines the five-target build matrix (`linux/amd64`,
  `linux/arm64`, `darwin/arm64`, `darwin/amd64`, `windows/amd64`),
  `CGO_ENABLED=0`, `GOTOOLCHAIN=local`, `-trimpath`, `-buildvcs=false`, build
  metadata ldflags (including verifiable marker), commit-timestamp module
  normalization, exact archive naming, LICENSE/NOTICE inclusion, sorted SHA-256
  checksums, and `release.draft: true`.
- Our deterministic snapshot/archive implementation in `cmd/zilant-tool` is the
  canonical local/CI reproducibility check: archives have flat layout, sorted
  entries, 0755/0644 modes, fixed mtime from commit/tag/SOURCE_DATE_EPOCH, and
  deterministic `tar.gz`/`zip` headers.
- GoReleaser OSS cannot configure owner/mtime/mode normalization for extra
  archive files (`LICENSE`/`NOTICE`), so its raw archives carry host file
  metadata and are non-reproducible. The release workflow therefore invokes
  `zilant-tool release normalize` as an explicit post-processing step after
  GoReleaser builds/archives/checksums and creates the draft release: it reads
  verified GoReleaser archive members, rewrites each archive deterministically
  with fixed mode/owner/mtime (`--source-date-epoch` from the release commit),
  rebuilds the sorted checksum file, and verifies determinism. Postflight then
  audits all normalized artifacts/checksums/notices/build metadata/unsigned
  labeling, and the draft assets are replaced before maintainer publication
  (published assets are never replaced; the workflow verifies `isDraft == true`
  before touching any release, removes only draft assets via
  `gh release delete-asset`, and uploads without `--clobber`). If GoReleaser
  output ever diverges from allowed members/naming, normalization/postflight
  fails and blocks publication.

## Preflight → draft → postflight → publish

1. Tag annotated `vX.Y.Z` on the approved clean commit (or maintainer manual
   dispatch with strict tag input) under protected `release` environment.
2. Preflight (`zilant-tool release preflight`) checks strict semver tag,
   annotated tag pointing at HEAD, clean worktree, version/changelog agreement,
   required CI checks on the commit (native platform matrix + policy/fuzz/
   benchmark jobs via GitHub check-runs), and writes validated release notes.
3. GoReleaser OSS builds/archives/checksums and uploads a **draft** GitHub
   Release under the protected environment approval. The workflow then runs
   `release normalize` (deterministic archive metadata/checksums post-processing
   documented above), postflight verification, and replaces draft assets with
   the verified deterministic artifacts. It never publishes from PRs or forks.
   Snapshot/local dry-run:
   `zilant-tool release snapshot --version 0.0.0-dev --out dist --verify-repro`
   and
   `zilant-tool release verify --version 0.0.0-dev --commit <commit> --build-date <build-date> --dir dist`
   (snapshot/verify both validate embedded version/commit/build-date/go,
   pure-Go, trimpath, and platform metadata for every archived binary).
4. Postflight (`zilant-tool release postflight`) verifies required archives for
   all five targets, exact archive names, flat contents (binary, LICENSE,
   NOTICE), checksum file sorted lowercase SHA-256 coverage/hashes, no SDK
   contamination, embedded Go/CGO/trimpath/platform metadata plus the exact
   injected version/commit/build-date marker, and unsigned labeling in notes.
5. A maintainer reviews the draft release, verification output, notes, and
   checksum file, then deliberately publishes it through GitHub. Failed
   validation blocks publication; only failed drafts may be deleted. Enable
   GitHub release/asset immutability where available; otherwise enforce
   never-replace published assets and verify assets after upload.

## Artifacts, checksums, and unsigned policy

- Locked names: `zilant_<version>_<os>_<arch>.tar.gz` (linux/darwin) and
  `.zip` (windows); archives contain `zilant` (`zilant.exe` on Windows),
  `LICENSE`, and `NOTICE` at root; no source/SDK/sample/asset/doc caches.
- Checksum file: `zilant_<version>_checksums.txt`, sorted lowercase SHA-256
  `<hash>  <filename>` lines covering every final release archive.
- macOS/Windows signing/notarization is deferred indefinitely. Releases are
  unsigned and clearly labeled; notes/docs state macOS Gatekeeper and Windows
  SmartScreen may warn, direct users to checksum verification, and never claim
  OS trust or signed/notarized status. No signing credentials/hooks/secrets are
  requested or provisioned.
- Verify downloads:

```sh
sha256sum -c zilant_<version>_checksums.txt   # Linux
shasum -a 256 -c zilant_<version>_checksums.txt   # macOS
Get-FileHash -Algorithm SHA256 <archive>   # Windows
```

## Supported platforms

Linux amd64, Linux arm64 (native GitHub-hosted `ubuntu-24.04-arm` required in
CI across PR/main/release), macOS arm64, macOS amd64, Windows amd64. Only
CI-verified platforms are advertised as supported; Linux arm64 cannot be dropped
or demoted to cross-compile-only without a reviewed requirement/docs change.

## Release checklist

- [ ] Required public CI green on the approved release commit (including native
      Linux arm64, policy/license/fixture, fuzz smoke, benchmark smoke).
- [ ] `zilant-tool verify` and `release snapshot --verify-repro` pass locally/CI.
- [ ] `CHANGELOG.md` has a non-empty matching version section; tag/version/commit
      agree; tag is annotated and protected.
- [ ] Dependency/license inventory and `NOTICE` current; fixture manifests valid;
      no SDK files/secrets/EULA/license keys in repo or artifacts.
- [ ] Metadata profile changes: record optional licensed SDK workflow
      verification or documented maintainer omission approval.
- [ ] GoReleaser config validation (`goreleaser check`, 2.20.7) passes.
- [ ] Draft release uploaded; postflight checksums/archives/build metadata/
      notices/unsigned label verified.
- [ ] Maintainer reviews draft and publishes deliberately; assets immutable/
      never replaced; checksum verification instructions included.
- [ ] Release notes list bundled DragonRuby profile IDs/versions and explicitly
      label unsigned status.

## Rollback / defects

Never move/delete/reuse a published tag or asset. Fix forward with a new patch
release (`vX.Y.Z+1`) containing the correction and changelog entry; retain
history/checksums of the defective release. Failed drafts may be deleted before
publication.

## Post-v1 package-manager handoff

Canonical distribution is GitHub Releases archives + checksums. Package managers
(Homebrew tap/formula, Scoop, winget, etc.) are best-effort non-canonical
channels only after `v1.0.0` stable has shipped and the release/archive/checksum
workflow has been proven for at least one stable cycle with maintainer capacity.
Before adopting a channel, verify current channel requirements, including
whether it requires deferred macOS notarization/Windows Authenticode; if signing
is required, defer that channel or adopt an unsigned-checksum channel only via
an explicit new signing decision—do not silently reverse deferred signing.
Channel updates derive only from published stable tags/verified checksums, may
lag GitHub Releases, and never publish from snapshots/0.x tags. No self-updater.
