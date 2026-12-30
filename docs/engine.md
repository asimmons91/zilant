# Engine, profile, and SDK resolution

`internal/engine` implements F07 resolution: target/profile selection, read-only
SDK discovery/inspection, tier resolution without inference, structured
warnings, and thread-safe per-scope snapshots. It consumes F04 effective config,
F05 profile registry/tier metadata, F06 workspace/SDK layout/FS context; it
never parses TOML, loads metadata packs, scans project files, executes engine/
project/SDK code, reads EULA/license keys/private files, uses network, or
writes files.

## Version grammar and profile matching

`internal/version.Parse` trims surrounding whitespace/newline and requires
`^[0-9]+(\.[0-9]+)*$`: ASCII decimal components, no empty components, no leading
zeros except `0`, no leading `v`, no signs/suffixes/prerelease/build labels.
Detailed errors identify empty/whitespace input, leading `v`, suffix/pre-release,
invalid characters, empty components, or leading-zero violations. Comparison is
numeric left-to-right with missing trailing components zero (`7.25 == 7.25.0`,
`7.25 > 7.9`); raw spelling is preserved for display/profile IDs.

Against the embedded F05 registry (unique numeric versions):

| Target | Selection | Match kind | Version-sensitive diagnostics |
|---|---|---|---|
| Canonical numeric exact match | Exact profile | `exact` | `true` (confidence exact) |
| Canonical numeric unbundled, between profiles | Highest bundled ≤ target (floor) | `floor` | `false` + `engine/version-unbundled` warning |
| Below oldest bundled | Oldest bundled | `oldest-edge` | `false` + `engine/version-unbundled` |
| Above newest bundled | Newest bundled | `newest-edge` | `false` + `engine/version-unbundled` |
| Explicit unparseable/empty target | Newest bundled | `newest-bundled-unparseable` | `false` + `engine/version-unparseable` (names raw value/reason) |
| Unset target + valid SDK version | Apply exact/unbundled rules to SDK version | exact/floor/edge | true only exact; unbundled warning sourced from SDK |
| Unset target + no valid SDK | Newest bundled | `inferred-newest` | `false`, quiet status only (no warning) |
| Detected SDK identity invalid + unset target | Newest bundled | `newest-bundled-unparseable` | `false` + `engine/sdk-version-invalid`, no duplicate fallback warning |

A missing/empty/corrupt bundled registry is an internal error
(`ErrMetadataUnavailable`), never an invented fallback. Profile IDs remain
`dragonruby-<raw bundled version>`; future profiles added by F05 releases are
targetable without F07 code changes.

## Target precedence and mismatch handling

1. CLI `--engine-version` (`cli`)
2. Project config `[engine] version` (or explicit `--config`) (`config`)
3. LSP client fallback only when project config is silent (`client-fallback`)
4. Detected valid local SDK version when target unset (`sdk`)
5. Newest bundled profile inferred (`inferred`)

Explicit configured target always wins over detected SDK. When both explicit
target and valid SDK version are canonical numeric and differ numerically, emit
one informational `engine/sdk-version-mismatch` warning; configured target's
profile exactness controls version-sensitive diagnostics. No mismatch warning
when numerically equal (`7.25` vs `7.25.0`), SDK absent, or SDK invalid. Unset
target + valid SDK resolves SDK version with no configured mismatch warning.
Unset target + no SDK selects newest bundled inferred quietly (normal zero-config
behavior; no lint/LSP/CLI warning; doctor shows status). No startup failure for
mismatch/unparseable/unbundled/invalid SDK; warnings do not change lint/fmt exit
codes (doctor treats engine warnings as setup problems exit `1`).

## SDK discovery precedence

1. **Project config `[engine] sdk-path`** (`config`): relative to config scope
   root or absolute; explicit configured.
2. **LSP client setting** (`client-fallback`, LSP only; CLI skips): relative to
   workspace root.
3. **`ZILANT_DRAGONRUBY_PATH`** (`env`): single path string (no `PATH`-list
   splitting), empty/unset treated absent; relative to CLI cwd or LSP workspace
   root.
4. **Workspace-local/vendored candidates** (`workspace-local`): F06-detected
   SDK root for full-SDK layout first, then fixed ordered candidates relative to
   workspace root: workspace root itself, `.dragonruby-sdk/`,
   `sdk/dragonruby/`, `vendor/dragonruby/`, `dragonruby/`. No wildcard/recursive
   search.
5. **Static `PATH` lookup** (`path`): looks for `dragonruby` (or
   `dragonruby.exe`/`dragonruby` on Windows) without execution; resolves
   symlink/parent and accepts only if parent directory is a valid SDK root.
6. **Conservative per-OS standard locations** (`standard-location`): Linux
   `/opt/dragonruby`, `$HOME/dragonruby`, `$HOME/.local/share/dragonruby`;
   macOS `/Applications/DragonRuby`, `$HOME/Applications/DragonRuby`,
   `$HOME/dragonruby`; Windows `%ProgramFiles%\DragonRuby`,
   `%ProgramFiles(x86)%\DragonRuby`, `%LOCALAPPDATA%\DragonRuby`,
   `%USERPROFILE%\dragonruby`. No recursive home search.
7. None -> SDK absent (normal).

Explicitly configured sources (1–3) that are set but empty/missing/unreadable/
invalid record `engine/sdk-invalid-configured` and **stop fallback** (no silent
lower-priority selection); analysis continues without SDK using target/bundled
fallback. No `~`/env expansion is applied to explicit paths. Opportunistic
candidates (4–6) missing/invalid/unreadable are skipped in order; first valid
wins; invalid candidates are recorded for doctor verbose only (not noisy
warnings). All candidates/source/status/reason are exposed in `SDKInfo.Candidates`.

## SDK inspection and provenance

Validity requires a readable directory whose `docs/version.txt` trims/parses
canonically and whose top version line in `CHANGELOG-CURR.txt` trims/parses
canonically and agrees numerically. Optional `VERSION.txt` `date:`/`git:` fields
populate build provenance; missing/malformed yields
`provenance-unavailable` status without invalidating version identity.
Inspection uses bounded reads only (`docs/version.txt` ≤8 KiB,
`CHANGELOG-CURR.txt` prefix ≤64 KiB, optional `VERSION.txt` ≤16 KiB), handles
BOM/CRLF/UTF-8/read errors/limits without panics; never reads EULA/license keys/
private files, never recursively walks SDK, never inspects/scrapes binaries,
never guesses version from `VERSION.txt`/directory names/executables/network.
Explicit configured SDK paths may be external to workspace (read-only allowed).

## Tier resolution

Tier enum `standard|indie|pro|unknown`; source `cli|config|sdk-signal|unknown`.
Precedence: CLI `--tier` > config `[engine] tier` (or client fallback only when
silent) > verified static SDK signal descriptor > `unknown`. Invalid CLI/config
values are rejected earlier by F03/F04. The current inspected SDK has no reliable
static tier marker (`version_pro?` is runtime-only and cannot distinguish Indie
vs Pro); a Pro SDK directory/source manifest/samples/binaries/changelog/env/
runtime never infers tier. `unknown` suppresses tier-dependent consumer behavior.

Future F05 `tierSignals` descriptors marked `verified` are evaluated read-only
against SDK files (json/key-value/text/toml formats, fixed path under SDK root,
bounded reads). Only an unambiguous mapped value yields `sdk-signal`; missing/
invalid/conflicting/unmapped signals yield `unknown` with explicit status
(`sdk-signal-unavailable|invalid|conflicting`), never guessing.

## Warnings and statuses

Structured `Warning{Code, Severity, Message, FieldPath, ConfigPath, Range,
RawTarget, SelectedProfile, SDKVersion, SDKPath, Source}` with stable codes:

- `engine/version-unbundled` (warning): canonical explicit/SDK target unbundled;
  floor/oldest/newest-edge fallback; version-sensitive suppressed.
- `engine/version-unparseable` (warning): explicit unparseable/empty target;
  newest-bundled fallback; version-sensitive suppressed.
- `engine/sdk-version-mismatch` (info): configured numeric target differs
  numerically from valid SDK version; target wins.
- `engine/sdk-invalid-configured` (warning): explicit configured SDK source
  invalid/missing/unreadable/empty; no lower fallback.
- `engine/sdk-version-invalid` (warning): unset target + detected SDK identity
  invalid/unparseable; newest-bundled fallback without duplicate message.

Warnings are sorted/deduped deterministically per root. Config-sourced warnings
carry config path/field range metadata (LSP publishes on `zilant.toml` field
range; CLI launch overrides/no-config-field warnings use stderr/window log).
No warning for quiet `inferred-newest`/no-SDK; `provenance-unavailable` is
status/doctor/verbose detail only. CLI lint/fmt print non-fatal warnings to
stderr unless `--quiet`; doctor shows detail and treats engine warnings as setup
problems exit `1`.

## ResolvedEngine and multi-root isolation

`ResolvedEngine` includes scope/game-root/workspace/config path/revision,
requested target raw/trimmed/source/status/parsed version, selected profile ID/
version/match kind/confidence/`VersionSensitiveDiagnosticsEnabled`, tier/source/
status, SDK info/candidates/provenance/mismatch, warnings, statuses, and a
resolution revision fingerprint. It is immutable/read-only/concurrent-safe.

Resolution is per game-root/config scope + effective config revision + explicit
CLI/client overrides; nested/multiple roots resolve independently using their
own config/SDK/profile/warnings (no leakage). CLI overrides apply to all
targeted roots with source `cli`, never persisted; LSP client fallback never
overrides explicit project config. `Resolver` caches per scope key containing
scope/config/override/env/platform revisions; valid SDK cache entries verify
canonical SDK root identity file metadata (docs/version.txt, CHANGELOG-CURR.txt,
VERSION.txt) before reuse, while invalid/absent SDK results are never cached;
`Refresh`, `Invalidate(gameRoot)`, and `SetEnv` clear/invalidate appropriately.
All contract tests cover resolution matrix, SDK precedence/invalid handling,
future tier signals, cache invalidation, concurrency/race, and multi-root
isolation without network/SDK execution.

## Optional real-SDK verification

`internal/sdkhelp` locates only `ZILANT_DRAGONRUBY_PATH` (single path): absent
-> clean skip with visible reason/count; explicitly configured invalid/
incomplete -> failure. `zilant-tool sdk-verify` runs maintainer regeneration into
temporary output and compares hashes/coverage with committed packs, returning a
sanitized summary; it never copies SDK content into the repo, never executes
engine/project code, and cleans up temporary outputs.
