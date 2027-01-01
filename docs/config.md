# `zilant.toml` configuration (schema version 1)

`zilant.toml` is strict, read-only TOML 1.1.0 (UTF-8, optional BOM, LF/CRLF).
Zilant never formats, generates, or rewrites config files. TOML parsing uses
`github.com/pelletier/go-toml/v2` behind `internal/config/tomladapter.go`; the
unstable AST API is isolated there to provide decoded values plus exact key/
value/table ranges (1-based Unicode line/column and byte offsets).

## Schema

Top-level required root key `schema-version = 1` (integer exactly `1`) plus only
these six tables (case-sensitive kebab-case keys, no aliases/coercion):

### `[engine]`

| Key | Type | Default | Notes |
|---|---|---|---|
| `version` | string | unset (auto) | Raw DragonRuby target version; F04 type-checks only; F07 validates/canonicalizes and warns/falls back on unparseable/unbundled values. Empty string is explicit unparseable (not silent coercion). |
| `tier` | string enum `standard|indie|pro` | unknown | Case-sensitive; invalid values are config errors. |
| `sdk-path` | string path | unset | Relative to config scope root or absolute; no `~`/env expansion; existence/SDK validity handled by F07 (`""` is invalid-configured). |

### `[lint]`

| Key | Type | Default | Notes |
|---|---|---|---|
| `preset` | `recommended|none` | `recommended` | `recommended` enables preset membership; `none` disables preset rules unless explicitly enabled. |
| `fail-on` | `error|warning|info|hint` | `warning` | CLI `--fail-on` overrides per invocation. |
| `[lint.rules]` | table keyed by rule ID | empty | Only configurable provider-`lint` `kind=rule` IDs from the injected F05/F17/F27 catalog (12 F28 starter rules; e.g. quoted `"correctness/unused-local"`); unknown IDs get closest-match suggestions. Lint infrastructure codes (`lint/*` kind `infrastructure`), `syntax/*` (including parser-owned `mruby/unsupported-syntax`), `rbs/*`, `types/*`, `config/*`, `asset/*`, and `hlsl/*` remain in the metadata registry for CLI filters/SARIF but are rejected here as non-configurable diagnostics. |

Each rule value is either a severity string shorthand
`"off"|"error"|"warning"|"info"|"hint"`, or an inline/standard table with only:

- `severity` (same enum; omitted uses rule metadata default),
- `options` table validated against the rule catalog's option schema
  (`bool|int|number|string|enum|string-list`, optional min/max/allowed/default
  metadata). F17 registers defaults/descriptions for `correctness/unused-local`
  and `correctness/unused-parameter` (`ignore-underscore-prefix` bool default
  `true`, `allow-names` string-list default `[]`). Unknown rule keys/options/
  types/ranges are errors with suggestions/text only.

### `[formatter]`

| Key | Type | Default |
|---|---|---|
| `print-width` | positive integer | `100` |
| `indent-width` | positive integer | unset (per-language: 2 Ruby/RBS, 4 HLSL); explicit value applies uniformly |
| `line-ending` | `lf|crlf|auto` | `lf` |
| `quote-style` | `single|double` | `single` |
| `space-inside-array-literal-brackets` | bool | `false` |
| `space-inside-array-percent-literals` | bool | `false` |
| `space-inside-hash-literal-braces` | bool | `true` |
| `space-inside-block-braces` | bool | `true` |

### `[rbs]`

| Key | Type | Default | Notes |
|---|---|---|---|
| `paths` | array of strings | `[]` | Additional path/glob patterns relative to config scope root (gitignore/glob validation, no `~`/env expansion); `sig/**/*.rbs` conventional discovery always applies in addition. |
| `type-diagnostics` | `off|error|warning|info|hint` | `off` | Types provider severity; `off` suppresses type diagnostics while preserving hover/completion intelligence. |

### `[assets]`

| Key | Type | Default | Notes |
|---|---|---|---|
| `exclude` | array of strings | `[]` | Gitignore-style patterns relative to scope root; affects asset index/completion/missing-asset diagnostics only, never Ruby/RBS/HLSL/config analysis or formatting. |

### `[files]`

| Key | Type | Default | Notes |
|---|---|---|---|
| `include` | array of strings | `[]` | Gitignore-style patterns re-including gitignored paths only; cannot override built-in or `[files] exclude`. Includes may permit traversal into gitignored directories when a pattern could match. |
| `exclude` | array of strings | `[]` | Gitignore-style patterns; wins over include/gitignore; built-in exclusions always apply and cannot be re-included. |

Strict types only (integers, booleans, strings, string arrays, tables); no
coercion/nulls/extensions. Empty tables are valid (defaults apply). Omitted keys
use defaults with source `default`, present `false`; explicitly written default
values are tracked as present with source `config`.

## Validation and diagnostics

Syntax/encoding errors short-circuit semantic validation; schema-version
missing/wrong/unsupported stops further semantic validation to avoid cascading
future-schema noise (emits `config/schema-version`). Otherwise all schema errors
are collected deterministically with code/severity `error`/path/range/keyPath/
optional suggestion and stable `config/*` codes:

`config/toml-syntax`, `config/schema-version`, `config/unknown-key`,
`config/unknown-table`, `config/invalid-type`, `config/invalid-value`,
`config/unknown-rule`, `config/unknown-option`, `config/invalid-rule`,
`config/invalid-pattern`, `config/misplaced` (warning), `config/read-error`.
Messages describe key paths/expected types/enums; raw arbitrary values are not
echoed (no secret/config value leakage). No partial semantic application occurs
when errors exist: callers receive defaults with `config-error` status plus
diagnostics. Suggestions are text/docs only and never auto-applied/written.
Config parser tests include fuzz seeds; size limit 1 MiB; no panics/hangs.
Parser/profile/encoding diagnostics always run when analyzing Ruby regardless of
`preset = "none"` or `[lint.rules]` settings; CLI filters narrow reporting/exit
only and never affect parsing or formatter refusal (see
[docs/diagnostics.md](diagnostics.md)). Non-`lint` provider rules (`syntax/*`,
`rbs/*`, `types/*`, `config/*`, `asset/*`, `hlsl/*`) and lint infrastructure
codes (`lint/unknown-suppression-rule`, `lint/invalid-suppression`) are never
configurable via `[lint.rules]`; config rejects them with
`config/unknown-rule` and a provider/kind-appropriate non-configurable message
while retaining all rules for CLI filter/SARIF validation. F17 expands the
configurable lint set to 12 starter rules and keeps lint infrastructure and
non-lint provider rules non-configurable; its metadata-only config-schema fields
(suggestions/derived/ranges/sensitivity/tier notes) belong to runtime config
metadata, not `zilant.toml` schema v1. F14 typed `rbs` metadata is read-only
embedded data: no new config keys, external pack paths, SDK scans, or runtime
overrides are introduced. F15 consumes `[rbs]
paths` for project `.rbs` discovery (in addition to conventional `sig/**/*.rbs`)
and `[rbs] type-diagnostics` (`off|error|warning|info|hint`, default `off`) to
enable/map provider-`types` severity; provider-`rbs` environment diagnostics
remain fixed errors and inline directives/presets cannot suppress either.
Engine resolution warnings (unparseable/unbundled target version, SDK mismatch/
invalid) are non-fatal F07 warnings separate from schema errors.

## Discovery, scope, and placement

- Only exact visible `zilant.toml` is discovered (case-sensitive); no hidden
  alternate names, user-global config, environment config overrides, or
  inheritance/merging layers. `ZILANT_DRAGONRUBY_PATH` is F07 SDK discovery
  input, not generic config override.
- For each game root, walk upward to nearest `zilant.toml`, bounded by known
  workspace root (VCS root or CLI cwd/LSP workspace); outer config applies to
  all nested game roots, nested game-root config shadows outer for that root
  only; non-game files use nearest upward config bounded by workspace; no config
  -> built-in defaults.
- A stray `zilant.toml` in a subdirectory of a game root is not used for that
  game root; it is reported as `config/misplaced` warning/doctor coverage and
  never moved/edited/deleted.
- A `zilant.toml` inside a game root exposes packaging-risk warning metadata;
  doctor reports it as a setup problem (exit `1`). The 2026-12-30 packaging
  spike verified `mygame/zilant.toml`, `mygame/config/zilant.toml`, and
  `mygame/metadata/zilant.toml` are copied into packages; docs recommend placing
  config at the repository root beside `mygame/` when practical.
- Explicit `--config PATH` replaces discovery with no merge; relative to cwd;
  must be existing readable file; scope root = directory containing that file
  (may use any filename). Missing/unreadable/invalid exits `2` for CLI commands;
  help/version unaffected. Explicit config applies to all roots targeted.
- Pattern-bearing settings retain their config scope root for matching across
  nested roots.

## Effective snapshots, precedence, overrides, reload

- Effective config is an immutable typed snapshot per scope/game root with
  values, explicit presence flags, source enum
  (`default|config|cli|client-fallback`), source path/range metadata
  (`KeySource`), status, scope/config identity, and content/revision fingerprint.
- Precedence: CLI explicit flags (`--engine-version`, `--tier`, lint `--fail-on`/
  filters/fixes, `--config` selection) > project config values > LSP client/
  workspace fallback settings (only where project config is silent) > defaults.
  CLI overrides apply per invocation and are never written back. `internal/config`
  exposes `ApplyOverrides`, `ApplyClientFallbacks`, `Clone`, and `KeySource`.
- `ScopeManager` performs one-shot load/reload with atomic snapshot swap.
  Invalid edits publish ranged diagnostics while retaining last-known-good
  effective config when available, or defaults with explicit `config-error`
  status if none existed; fixes clear diagnostics and swap effective config;
  deletion re-resolves discovery fallback (outer config/defaults); read/discovery
  errors follow invalid-config policy. Analysis continues best-effort in LSP.
- `ConfigManager` coordinates independent multi-root scopes with
  `RefreshAll`, subscriptions, coalesced `NoteChangedPaths`/`FlushPending`,
  client-fallback updates without restart, and polling fallback
  (`StartPolling`). Unrelated non-config paths are ignored. No writes/network/
  SDK/project execution.

## Consumer APIs

- F03: `ScopeManager`/`ConfigManager` snapshots, diagnostics, source/presence
  queries for doctor/lint/fmt/LSP, fatal config error rendering, overrides.
- F05: metadata rule catalog adapter (`CatalogFromMetadata`) exposes only
  provider-`lint` configurable rules/options without config importing metadata
  pack internals; provider-`syntax` metadata entries are recognized as present
  but non-configurable and produce a clear `config/unknown-rule` message
  (`rule ... is a syntax diagnostic and cannot be configured in [lint.rules]`).
- F06: `DiscoverConfig`, canonical paths/pattern roots, files/assets patterns.
- F07: effective `engine.version`/`tier`/`sdk-path` values with source tracking
  and ranges; engine warnings delivered separately.
- F13–F15/F27–F32: typed settings/interfaces for RBS, lint rules, assets,
  project config read-only consumption.
