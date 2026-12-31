# F04 — Config Subsystem

- **Status:** Approved (user sign-off 2026-12-30; all ten review questions resolved)
- **Milestone:** 0 — Enablers and foundations
- **Type:** Engineering foundation (project configuration parsing, validation,
  discovery/scope, effective configuration/overrides, and reload interfaces)
- **Design references:** `docs/DESIGN.md` §§2.1, 2.3, 2.4, 3.4, 3.5, 4.8, 5.3, 5.6,
  6.3, 6.5, 7.1, 7.2, 7.5, 7.7
- **Inputs:** Approved F01 domain research, approved F02 build/CI/release
  foundation, approved F03 CLI shell/UX requirements, approved F04 review decisions
  Q1–Q10
- **Consumers:** F03 (config rendering/exit/overrides), F05 (metadata schema
  contracts), F06 (discovery/canonical paths/pattern matching), F07 (engine
  resolution), F13–F15 (RBS/type subsystem), F27–F36 (lint/formatter/config/parser
  consumers), F32 (DragonRuby config files via shared interfaces)

## 1. Purpose

Define and implement the project configuration subsystem for `zilant.toml`:
TOML parsing, strict schema version 1 validation, lint rule/options and
RBS/formatter/assets/files settings, discovery/scope, immutable effective
configuration with source/presence tracking, CLI/LSP override integration,
structured diagnostics with precise source ranges, and LSP reload/watch/invalid-
config persistence behavior.

F04 owns project config end-to-end plus reusable internal config/diagnostic/
reload interfaces. It does not parse or validate DragonRuby runtime config files
(`cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`, `steam_metadata.txt`); F05
owns bundled metadata schemas and F32 owns those file parsers/editor features.
Project config is read-only to zilant: F04 never formats, generates, or writes
config files.

## 2. Locked inputs and constraints

- **Config file:** visible `zilant.toml` in TOML 1.1.0 syntax (UTF-8, optional BOM
  accepted/position-accounted, LF/CRLF) as defined by DESIGN §7.1/§7.2 and F03.
- **TOML parser:** `github.com/pelletier/go-toml/v2` (MIT; current tag line
  `v2.4.3`; pin exact reviewed version under F02 module/license/no-vendoring
  policy), wrapped behind an internal adapter to isolate its `unstable` AST API
  and retain exact key/value source ranges. No custom TOML extensions/parser.
- **Strict schema version 1:** `schema-version = 1` required top-level integer;
  unknown tables/keys/wrong types/invalid values are errors with precise
  file/key/value ranges; no coercion/partial semantic application/aliases.
- **Read-only:** no config generation/editing/formatting; no writes to config or
  project files; no network/telemetry/SDK/project execution.
- **Scope boundary:** F04 owns project `zilant.toml` plus reusable internal config,
  diagnostic/range, path-pattern, source-tracking, and reload interfaces. F05/F32
  own DragonRuby runtime config schemas/parsers/completion/hover; F06 owns game
  roots/workspace boundaries/canonical file IDs/pattern matching/gitignore/
  symlink rules; F07 owns engine/SDK/version resolution; F03 owns CLI rendering/
  exit codes/flag parsing; F27 owns lint rule catalog/option schemas.
- **No hidden config sources:** no user-global config file, environment variable
  config overrides, config-file inheritance/merge, or alternate hidden filenames in
  v1. SDK path fallback via `ZILANT_DRAGONRUBY_PATH` belongs to F07 SDK discovery,
  not generic config override.
- **Determinism:** typed effective snapshots, deterministic validation ordering,
  stable diagnostic codes, no secret/value leakage in errors.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| TOML parser adapter | Internal wrapper around pinned `pelletier/go-toml/v2` low-level AST exposing keys, decoded values, key value types, and precise key/value/table ranges with line/column/byte offsets |
| Schema/model types | Strongly typed project config schema v1 structs/enums/defaults, presence flags, source metadata, config scope/root identity, diagnostics/status |
| Schema validation engine | Strict validation for top-level/table keys, types, enums/ranges, rule/options catalog, pattern strings, unknown-key suggestions, schema-version handling, deterministic error collection |
| Rule catalog interface | Injectable rule metadata provider (ID/default severity/options schema) from F05/F27 used by F04 validation without coupling config parser to linter implementation |
| Discovery/scope service | F06-backed nearest `zilant.toml` discovery per game root/file scope, workspace bound, nested-root shadowing, misplaced-config detection, explicit `--config` resolution, scope-root/path ownership, packaging-warning metadata |
| Effective config/override layer | Immutable typed effective-config snapshots per game root/scope with defaults/presence/source enum/source ranges/revision fingerprint, CLI/LSP override application, no file mutation |
| Config manager/reload coordinator | Filesystem/watch abstraction with client-watcher + polling fallback, debounce/coalescing, atomic snapshot swap/notification, invalid-config last-known-good/defaults + error status, diagnostic delivery hooks |
| Diagnostics/tests | Structured config diagnostics with stable `config/*` codes, ranges, suggestions, redaction; unit/golden/schema/fuzz/reload/watch/override/discovery tests; synthetic MIT fixtures under `testdata/` manifest |
| Documentation | `zilant.toml` schema reference (keys/types/defaults/examples), validation/error codes, precedence/override matrix, discovery/scope rules, LSP reload/invalid-config behavior, F04→F03/F05/F06/F07/F13/F27/F32 interfaces |

## 4. Functional requirements

### F04-R1 Scope and subsystem boundary

- F04 implements `zilant.toml` parsing/validation/schema/discovery/scope/
  effective-config/precedence/overrides/source tracking/reload interfaces and
  reusable internal config/diagnostic/range/path-pattern/reload APIs.
- F04 does **not** implement DragonRuby metadata file parsing/validation/LSP
  features for `cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`, or
  `steam_metadata.txt`; F05 owns bundled metadata schemas and F32 owns those
  runtime config file experiences. F04 may expose generic config types/adapters
  for F32 reuse but F32 owns its schema/parse/editor behavior.
- F04 never formats/generates/rewrites `zilant.toml`; comments/trivia are accepted
  by TOML parsing but not preserved for output (no output). All effective config
  reads are pure/read-only; no network/SDK/project execution.
- **Acceptance:** boundary/interface tests and docs demonstrate F04 consumes F05/F06/
  F07/F27-provided contracts via injected interfaces, does not parse DragonRuby
  metadata files, and never writes config/project files.

### F04-R2 TOML parser adapter, syntax, encoding, and ranges

- Use pinned `github.com/pelletier/go-toml/v2` (MIT) behind an internal adapter;
  F02 dependency/license/no-vendoring policy applies. Isolate `unstable` AST usage
  behind the adapter with contract/upgrade tests; do not expose parser types to
  config consumers. Pin exact reviewed version (current tag line `v2.4.3` checked
  at review) and validate license/notices per F02.
- Accept TOML 1.1.0 syntax as implemented by the pinned parser with no custom
  extensions. `zilant.toml` is UTF-8 only; accept optional UTF-8 BOM (position-
  accounted) and LF/CRLF; invalid UTF-8 produces a fatal config diagnostic with
  precise range. TOML syntax errors/duplicate keys/tables map to precise 1-based
  line/column/source ranges via the adapter. Parse the whole file; a syntax failure
  prevents schema/semantic validation and partial application.
- Adapter exposes decoded values/types and source ranges for every key, table
  header, and value (including unknown keys/duplicate paths), preserving raw key
  spelling/paths for diagnostics/suggestions. Comments/whitespace/formatting are
  not semantically relevant and config is never rewritten.
- **Acceptance:** parser adapter tests cover valid/empty/commented TOML 1.1.0,
  UTF-8 BOM/CRLF, invalid UTF-8, syntax errors/position accuracy, duplicate keys/
  tables, nested/quoted keys (rule IDs), ints/bools/strings/arrays/inline tables,
  unknown keys/ranges, and adapter upgrade/fuzz smoke with no panics/partial state.

### F04-R3 Schema version 1: tables, keys, types, defaults

- Top-level root has required `schema-version = 1` (integer exactly `1`) plus only
  the six tables `[engine]`, `[lint]`, `[formatter]`, `[rbs]`, `[assets]`,
  `[files]`. `schema-version` must be a root key (documented before tables in TOML
  source); unknown top-level keys/tables or nested misplaced keys are errors.
- Exact schema and defaults (all keys kebab-case, case-sensitive):
  - **`[engine]`** (optional table):
    - `version` optional string: raw target DragonRuby version; type-checked by
      F04, resolution/warnings owned by F07 (unset = auto: SDK/newest bundled
      fallback per DESIGN §2.3). Empty string follows F07 unparseable policy, not
      silent coercion.
    - `tier` optional string enum `standard|indie|pro` (case-sensitive, lowercase);
      unset = unknown tier; other values are errors.
    - `sdk-path` optional string path: relative to config scope root or absolute;
      no `~`/environment expansion; type/lexical validation in F04, existence/SDK
      discovery/validation warnings owned by F07 (do not silently rewrite/mutate).
  - **`[lint]`** (optional table):
    - `preset` string enum `recommended|none`, default `recommended`; `recommended`
      enables preset rule membership; `none` disables preset rules unless
      explicitly enabled via rule entries; no `all` preset.
    - `fail-on` string enum `error|warning|info|hint`, default `warning`; CLI
      `--fail-on` overrides per invocation.
    - `[lint.rules]` table validated per F04-R4; no other `[lint]` keys in v1.
  - **`[formatter]`** (optional table):
    - `print-width` positive integer (strict TOML integer > 0), default `100`.
    - `indent-width` optional positive integer; when omitted uses per-language
      default (2 spaces Ruby/RBS, 4 HLSL); when explicitly set applies uniformly to
      all formatted languages.
    - `line-ending` string enum `lf|crlf|auto`, default `lf` (auto behavior owned
      by formatter requirements).
    - `quote-style` string enum `single|double`, default `single` (Ruby-only effect;
      accepted/validated globally for the formatter).
    - `space-inside-array-literal-brackets` bool, default `false`.
    - `space-inside-array-percent-literals` bool, default `false`.
    - `space-inside-hash-literal-braces` bool, default `true`.
    - `space-inside-block-braces` bool, default `true`.
  - **`[rbs]`** (optional table):
    - `paths` array of strings, default `[]`; additional path/glob patterns
      relative to config scope root (per F04-R5); `sig/**/*.rbs` default discovery
      always applies in addition.
    - `type-diagnostics` string enum `off|error|warning|info|hint`, default `off`.
  - **`[assets]`** (optional table):
    - `exclude` array of strings, default `[]` (F06 gitignore-style patterns
      relative to config scope root; asset-index/diagnostic exclusion only).
  - **`[files]`** (optional table):
    - `include` array of strings, default `[]` (gitignore-style; re-include
      gitignored paths only; cannot override built-in/config excludes).
    - `exclude` array of strings, default `[]` (wins over include; built-in
      exclusions always apply).
- Strict TOML types only (integer, boolean, string, array of strings, table);
  no coercion of strings/numerics/bools, no null/none/sparse TOML extensions.
  Empty tables are valid (defaults apply). Omitted keys use defaults; explicitly
  written default values are tracked as explicit presence for source/precedence
  reporting. Unknown keys/tables/invalid values are errors; typo suggestions may
  be emitted as text but never auto-applied. No aliases/deprecated keys in schema
  v1.
- **Acceptance:** schema golden tests cover every key/type/default/enum/range/
  presence state, empty tables, explicit-default tracking, wrong-type/unknown-key/
  invalid-value errors with ranges, rule table integration, and absence/presence
  behavior; schema reference docs match code-generated schema metadata.

### F04-R4 Lint rule/preset/options configuration and catalog integration

- `[lint.rules]` is a table keyed by stable rule ID (e.g. quoted
  `"correctness/duplicate-hash-key"` from F05/F27 metadata namespaces
  `correctness/*`, `mruby/*`, `dragonruby/*`). Rule IDs are exact/case-sensitive;
  unknown IDs are config errors with closest-match suggestion text, no aliases in
  v1. Rule catalog ID/default-severity/option-schema lookup is injected from F05/
  F27 metadata interfaces so F04 does not hardcode rule implementation tables.
- Each rule value supports:
  - string shorthand `"off"|"error"|"warning"|"info"|"hint"` (off disables;
    severity overrides rule default);
  - table/inline-table with optional `severity` in the same enum (when omitted,
    rule metadata default severity applies) and optional `options` table/inline
    table validated against that rule’s declared option schema. Unknown keys in
    the rule table, unknown option keys, wrong types, invalid option enum/range
    values are errors with suggestions; option schema/values come from the rule
    catalog metadata. No rule-specific key is accepted outside `options` except
    `severity`.
- `preset = "recommended"` default enables recommended rules; `preset = "none"`
  disables preset membership unless individual rules are explicitly enabled.
  Per-rule entries override defaults/preset (including `"off"`). Riskier/opinionated
  rules stay opt-in via explicit rule configuration; no `all` preset. CLI
  `--rule`/`--exclude-rule`/`--provider` filters and `--fail-on` remain per-
  invocation overrides (F03), never modify config. `--fix`/`--unsafe-fixes` never
  change config. Type diagnostics are configured under `[rbs] type-diagnostics`,
  not lint rules; linter does not duplicate types provider.
- Unknown keys under `[lint]`, duplicate rule entries (TOML duplicate key error),
  invalid severities/options, or rule IDs missing from the injected catalog are
  errors. Suggested-fix config edits are not implemented in F04 v1 (suggestion
  text/docs only).
- **Acceptance:** tests cover preset recommended/none, string/table/inline rule
  forms, default severity vs overrides, off, options schema success/error/
  suggestions, unknown rule ID, duplicate keys, catalog-injection mocks, CLI
  override non-mutation, and deterministic diagnostics/ranges.

### F04-R5 RBS paths/type-diagnostics and asset/file pattern semantics

- **`[rbs] paths`:** array of strings; additional path/glob patterns resolved
  relative to config scope root using F06 path/glob rules (no `~`/environment
  expansion; absolute paths follow F06 scope/symlink safety rules; invalid types/
  patterns rejected with config errors). Conventional `sig/**/*.rbs` discovery is
  always included in addition to configured `paths`; deduplicate/sort
  deterministically; non-matching paths are discovery/coverage status, not config
  schema errors. Zilant Inline RBS v1 is enabled by default; no inline toggle in v1.
- **`[rbs] type-diagnostics`:** enum `off|error|warning|info|hint`, default `off`.
  When non-off, the types subsystem emits conservative provable type diagnostics at
  configured severity; `off` suppresses type diagnostics while retaining hover,
  completion, and go-to-definition type intelligence. Per-type-code overrides remain
  additive future work; no lint rule duplication/coercion.
- **`[files] include/exclude` and `[assets] exclude`:** arrays of gitignore-style
  path patterns relative to config scope root using F06 shared matcher/canonical/
  symlink rules (directory symlinks never traversed). `include` may re-include
  paths ignored by `.gitignore` but cannot override built-in layout/SDK/build/
  generated/vendor exclusions or `[files] exclude`; `[files] exclude` wins over
  include/gitignore discovery; explicit CLI file targets bypass `.gitignore` only
  and still honor config/built-in exclusions per F03. `[assets] exclude` applies
  only to asset index/completion/missing-asset/hover diagnostics—not to Ruby/RBS/
  HLSL/config analysis or formatting; data/files remain open-set; no `[assets]
  include`. No config-file inheritance/include directive: `[files] include` means
  path patterns only, and no cascading TOML merge exists.
- **Acceptance:** tests cover additive default+configured RBS discovery/glob/scope
  root/dedupe/non-matching; type-diagnostics severity/off behavior at config layer;
  include re-include gitignored vs blocked built-in/config excludes; exclude
  precedence; asset-only exclusion; pattern root/symlink/cross-platform path
  handling through F06 mocks; invalid types/patterns; no env/brace expansion.

### F04-R6 Strict validation, diagnostics, error collection, and schema evolution

- `schema-version` absent/non-integer/not-1/unsupported: emit dedicated
  `config/schema-version` (or equivalent stable `config/*`) error(s) with precise
  range; when missing/wrong/unsupported, stop schema validation to avoid cascading
  future-schema noise. If TOML syntax fails, report parser error(s) with ranges and
  skip semantic validation; no partial config application.
- With valid schema-version and TOML parse, collect **all** schema errors
  deterministically (sorted by source range/key path): unknown table/key, wrong
  type, invalid enum/range/bool/string/array element, unknown rule ID/option,
  invalid rule severity/options, schema-version, pattern/type errors. No
  coercion/clamping/guessing, no default substitution for invalid explicit values,
  no partial semantic application. Diagnostics carry stable `config/*` codes,
  severity `error`, path/range (1-based line/column shared model/byte offsets from
  adapter), message, key path, optional closest-key suggestion text; error
  messages never echo possibly sensitive arbitrary values (include key path/
  expected type/enum; truncate/sanitize where needed, no secrets/config values
  dumped).
- Validation interfaces/registries (rule catalog/pattern matcher) are injected and
  deterministic; missing catalog entry/rule option schema is an error where
  referenced. No deprecated aliases/warnings in schema v1; future schema versions
  produce clear unsupported-version errors until parser/schema support is added.
  Suggestions are text/docs only and never auto-apply or write files.
- Engine resolution warnings (unparseable/unbundled target version, SDK mismatch)
  are non-fatal per DESIGN §2.3/F07 and are delivered as diagnostics on
  `zilant.toml`/CLI stderr/doctor per F03/F07, distinct from schema errors. CLI
  schema/parse failures render via F03 fatal stderr format and exit `2` without
  analysis/writes; no machine JSON/SARIF is emitted on exit `2` per F03.
- **Acceptance:** tests cover missing/wrong/unsupported schema-version short-
  circuit, TOML syntax error ranges, multi-error collection/order, every error
  category/code/message/ranges/suggestions, redaction/no value leakage, catalog
  injection, no files written, CLI exit-2 stderr contract via F03 fake, and
  non-fatal engine warning separation; fuzz malformed TOML/config has no panics/
  hangs.

### F04-R7 Discovery, scope, explicit config, path roots, and absence of hidden sources

- Canonical discovery uses exact filename `zilant.toml` (case-sensitive per F06).
  Only visible `zilant.toml` is discovered; no `.zilant.toml`, `zilant.local.toml`,
  alternate extensions, user-global config (`~/.config/...`), or environment
  variable config overrides in v1. SDK path environment fallback
  `ZILANT_DRAGONRUBY_PATH` is F07 SDK discovery input, not a generic config
  override.
- F04 consumes F06 workspace/game-root markers and canonical file IDs: for each
  game root walk upward to nearest `zilant.toml`, bounded by workspace root when
  known; no cascading merge between levels; outer config applies to all game roots
  beneath it; nested game-root config shadows outer for that root only;
  non-game files use nearest upward config; no config found -> built-in defaults.
  A stray `zilant.toml` in a subdirectory of a game root is not used for that game
  root and is surfaced as misplaced-config diagnostic/doctor coverage; never
  automatically moved/edited/deleted. A config file lying inside a packaged game
  root exposes the F01/F03 conservative packaging warning metadata for doctor;
  no auto-ignore/config edit. F06 owns game-root/workspace boundaries/canonical
  paths/symlink/gitignore behavior; F04 stores scope root/source paths.
- `--config <path>` (F03) replaces discovery for invocation: resolved relative to
  cwd, must be existing readable file, applies to lint/fmt/doctor/lsp launch with
  no merge against discovered config. Missing/unreadable/invalid config/parse or
  schema errors exit `2` for CLI commands; help/version unaffected. Explicit config
  scope root = directory containing that config file; relative paths/patterns/
  `sdk-path`/RBS/asset/file patterns resolve against that scope root (absolute
  paths allowed only per F06 rules). Explicit `--config` may name a file not
  literally `zilant.toml`; canonical discovery still only looks for exact
  `zilant.toml`.
- **Acceptance:** synthetic FS tests with F06 mock game-root/workspace boundaries
  cover nearest/nested/outer config, non-game files, no config/defaults, workspace
  bound, stray/misplaced config reporting, packaging-warning metadata, explicit
  `--config` resolution/replacement/no-merge/missing/invalid, case-sensitive
  filename, no user-global/env overrides, scope-root pattern/path resolution, and
  F06 ownership boundaries.

### F04-R8 Effective config, precedence, presence/source tracking, and snapshots

- Effective config is an immutable typed snapshot per config scope/game root,
  containing resolved values, explicit presence flags (unset vs explicitly
  default), source enum (`default`, `config`, `cli`, `client-fallback`), source
  config path/range/provenance where applicable, optional config diagnostic/status
  state, config scope root/game-root identity, and a revision/fingerprint (content
  hash + path/scope identity) for reload/cache invalidation. Snapshots are
  concurrency-safe/read-only; updates atomically swap complete snapshots only.
- Precedence: CLI explicit flags (`--engine-version`, `--tier`, `--config`
  selection, lint `--fail-on`/provider/rule/fix runtime flags) > explicit/config
  project values > LSP client/workspace fallback settings (only when project
  config key is silent) > built-in defaults. CLI flags are per-invocation only and
  never written back; LSP client settings never override explicit project config.
  SDK path resolution source tracking includes config/env/client/autodiscovery as
  F07 defines; F04 stores configured `sdk-path` and passes it through.
- Pattern-bearing settings (`[files]`, `[assets]`, `[rbs] paths`) carry their
  config scope root with them so F06/F13/F33 match relative paths correctly across
  nested roots. Effective config provides per-key value/source/presence queries
  for F03 doctor output and diagnostics; engine resolution warnings/fallbacks carry
  provenance. Load/parse/validate/effective resolution is pure/read-only/
  deterministic with no env expansion/writes/network/execution; explicit reload/
  override APIs invalidate dependent LSP caches only for affected scopes.
- **Acceptance:** tests cover defaults/presence/source per key, all precedence
  combinations (CLI vs config vs LSP fallback vs default), explicit-default
  tracking, per-game-root/nested scope snapshots, pattern scope roots, immutable
  snapshot/atomic swap/cache invalidation/thread safety, source/provenance queries
  for doctor, and no writes/mutation of config objects.

### F04-R9 CLI/LSP override integration and F03/F07 interfaces

- F04 provides explicit override-layer APIs consumed by F03 command shells and
  LSP: explicit config path selection, engine version/tier CLI overrides, runtime
  lint threshold/filter/fix flags (not persisted), and client/workspace fallback
  setting source values. Overrides are per-invocation/session inputs with source
  tracking; they never merge into config files or leak across game roots.
- `--config` missing/unreadable/invalid produces structured fatal config
  diagnostics returned to F03 (which renders stderr/exit `2`); help/version paths
  bypass config entirely per F03. `--engine-version`/`--tier` values map to F07
  resolution/warning behavior (invalid tier is F03 usage error; unparseable/
  unbundled version warnings/fallback F07); config-key mapping (`[engine] version`
  / `tier` / `sdk-path`) aligns with F03 help/docs and F07 resolver input.
- LSP client/workspace settings provide fallback values only where project config
  is silent; changes re-run effective resolution without claiming project config
  ownership; explicit CLI launch flags remain highest precedence per F03.
  `doctor` consumes effective config + source/presence/status and config problem
  details through F04 APIs, with exit-code mapping owned by F03.
- **Acceptance:** integration tests/fakes verify F03 flag-to-config mapping,
  precedence/source reporting, invalid/missing config fatal handling, help/version
  bypass, F07 engine/tier/sdk-path handoff and warnings source, client fallback
  behavior, non-persistence, and no cross-scope leakage.

### F04-R10 LSP reload, watchers, invalid-config persistence, and diagnostics

- F04 provides a config manager/reload coordinator with filesystem/watch adapter
  interface and deterministic fake watcher/clock tests: watch config file
  creation/change/deletion for discovered/configured scopes using client file
  watchers when available and configurable internal polling as fallback; debounce/
  coalesce rapid edits; ignore unrelated files; re-resolve discovery when config
  appears/disappears or F06 reports workspace/game-root changes. CLI uses one-shot
  load (no watcher); LSP uses live manager.
- Valid config change: parse/validate/build new immutable snapshot, atomically swap
  only affected scope/game-root snapshots, notify consumers/invalidate affected
  caches, clear old config diagnostics, no server restart. Invalid edit: publish
  diagnostics on the config file with exact ranges (converted to LSP UTF-16 at
  protocol boundary), log/status details, and retain last-known-good effective
  config for that scope if one existed; if no prior valid config exists, use
  built-in defaults with explicit `config-error` status so analysis continues
  best-effort (no crash/unhandled error). When fixed, atomically swap and clear
  diagnostics. Deleting config falls back to outer/discovered config or defaults
  per F04-R7; read IO errors follow same invalid-config policy with diagnostic/
  status. Config diagnostics never halt other providers/reload loops; no writes to
  config files.
- LSP initialization/configuration updates re-resolve client-fallback settings and
  reload effective config/precedence without restart; explicit project config
  still wins. Publish config diagnostics on `zilant.toml` when present, or
  `window/logMessage`/status when no config file exists; engine version/SDK
  warnings remain non-fatal diagnostics updated/cleared on reload per F03/F07.
  No network/SDK/project execution.
- **Acceptance:** fake watcher/clock tests cover create/change/delete/debounce/
  coalesce/unrelated files/nested scope changes, valid atomic swap/notifications/
  cache invalidation, invalid edit diagnostic ranges + last-known-good retention,
  no-prior-default status, recovery on fix, deletion fallback, read error policy,
  client settings updates/no restart, no writes/network/execution.

### F04-R11 Diagnostics model, integration, fixtures, and documentation

- F04 config diagnostics are structured records `{code: "config/*", severity:
  "error", path, range, message, keyPath?, suggestion?}` using the shared source
  range model (1-based line/column, byte offsets; exact key/value spans); stable
  codes documented (`config/toml-syntax`, `config/schema-version`,
  `config/unknown-key`, `config/unknown-table`, `config/invalid-type`,
  `config/invalid-value`, `config/unknown-rule`, `config/unknown-option`,
  `config/invalid-rule`, `config/invalid-pattern`, `config/misplaced`, etc. as
  finalized). F03 renders CLI fatal errors/exit/schemas; LSP converts ranges to
  UTF-16 at boundary and delivers diagnostics; no secrets/arbitrary values leaked.
- Provide reusable config test fixtures (valid full/default/partial configs,
  every error category/ranges, rule options, RBS/assets/files patterns, schema-
  version cases, malformed/UTF-8/TOML fuzz seeds, reload/watch scripts) under
  `testdata/fixtures/` with F01/F02 manifest/license metadata; synthetic MIT only.
- Documentation: `zilant.toml` schema reference with examples/defaults/types,
  validation/error code catalog, discovery/scope/precedence/source matrix,
  CLI/LSP override behavior, reload/invalid-config policy, F04 APIs/interfaces,
  and clear read-only/no-user-global-config guarantees. Update DESIGN schema
  references once F04 is approved.
- **Acceptance:** unit/golden/fuzz/integration tests cover all R1–R10 contracts on
  F02 CI (including Linux/macOS/Windows path/line-ending cases, race/thread-safe
  snapshots, fuzzed TOML/config input no panics/hangs); fixture manifest/licensing
  checks pass; docs match generated schema/codes; no network/SDK/project execution;
  no project config writes.

## 5. Non-functional requirements

- **Security/privacy:** treat config as untrusted input; limit file size/parse
  depth/error counts where needed; never execute TOML/strings; never echo secret-
  like values/EULA/license keys; no network/telemetry; no SDK/project execution;
  no writes to config/project files.
- **Determinism/portability:** deterministic schema/error ordering/ranges/messages
  and effective snapshots across Linux/macOS/Windows; UTF-8/BOM/CRLF handling;
  path/scope resolution via F06 canonical rules; no locale/timezone/host-dependent
  output.
- **Performance:** config load/validate should be fast (milliseconds for normal
  files, bounded parse/validation, no unbounded memory); LSP reload debounce/
  polling overhead bounded; immutable snapshots/cache invalidation avoid blocking
  editor request path per DESIGN §4.9/§1.8; no network.
- **Maintainability/compatibility:** schema version 1 explicit; additive fields
  require schema/version policy; parser adapter/rule catalog injected and tested;
  dependencies follow F02 allowlist/pinning; no config file formatting/writing;
  code/data interfaces documented for F03/F05/F06/F07/F13/F27/F32 consumers.

## 6. Dependencies and interfaces

- **F01/F02/F03:** F01 config compatibility/tier/parser decisions and fact sheets;
  F02 Go module/license/CI/fixture infrastructure; F03 CLI `--config`/engine/tier/
  lint flag contracts, diagnostic rendering/exit codes, doctor/LSP shell behavior.
- **F05/F27:** bundled metadata/profile/config schema facts, rule catalog IDs/
  default severities/option schemas/help metadata for validation and diagnostics.
- **F06:** game-root/workspace markers/bounds, canonical file IDs/scope roots,
  path/glob/gitignore/symlink matcher used for files/assets/RBS patterns and
  discovery; workspace-change notifications for reload.
- **F07:** engine target version/tier/SDK resolution, invalid/unbundled warnings
  and source tracking; SDK path discovery env/client/config sources.
- **F13–F15:** RBS path/type-diagnostics consumption, inline RBS defaults,
  conservative type diagnostics behavior.
- **F32:** may reuse F04 config diagnostic/range/source/pattern/reload interfaces
  for DragonRuby runtime config files, but owns those schemas/parsers/LSP
  features.
- **F04 does not preempt:** DragonRuby metadata config schemas/parsers (F05/F32),
  engine resolution (F07), game-root/pattern semantics (F06), CLI rendering/flag
  parser (F03), or lint rule implementations (F27).

## 7. Acceptance criteria

- `zilant.toml` parsing uses pinned pelletier/go-toml/v2 behind adapter with exact
  key/value ranges; TOML 1.1.0/UTF-8/BOM/CRLF/syntax errors handled per R2.
- Complete schema version 1 (engine/lint/formatter/rbs/assets/files), strict
  types/enums/defaults/presence, `[lint.rules]` catalog validation/options,
  RBS/type-diagnostics and file/asset patterns implement R3–R5.
- Strict validation diagnostics/error collection/codes/ranges/suggestions/no value
  leakage/schema-version short-circuit implement R6; CLI fatal config errors exit
  `2` stderr via F03 with no analysis/writes; non-fatal engine warnings separated.
- Discovery/scope/explicit `--config`/no hidden sources/misplaced/packaging warning
  metadata implement R7 using F06 interfaces; effective immutable snapshots/
  precedence/source/presence/revision/cache invalidation implement R8; F03/F07/
  LSP override integration implements R9.
- LSP reload coordinator/watch/polling/debounce/atomic swap/last-known-good/
  defaults-with-config-error/diagnostics/delete/read-error/no-restart behavior
  implements R10; diagnostics model/fixtures/docs/tests implement R11.
- All F02 CI tests pass across promised platforms; fuzz/race/no-panic/no-hang/no
  writes/no network/no SDK/project execution; user sign-off recorded.

## 8. Out of scope

- DragonRuby runtime config files (`cvars.txt`, `game_metadata.txt`,
  `ios_metadata.txt`, `steam_metadata.txt`) schemas/parsers/LSP completion/hover/
  quick-fixes (F05/F32).
- Config generation/editing/formatting; `init`/config commands; auto-applying
  config suggestions/writing `zilant.toml`.
- Engine/SDK resolution algorithms (F07), game-root/workspace discovery/pattern/
  gitignore/symlink implementation (F06), CLI rendering/exit/flag parsing (F03),
  lint rule implementations/rule catalog source (F27), RBS/type parser/checker (F13–
  F15), or formatter style implementation (later formatter milestone).
- User-global config files, environment variable config overrides, config-file
  inheritance/merging layers, alternate hidden config filenames, network/telemetry,
  project/SDK execution.

## 9. Resolved review decisions

| ID | Decision |
|---|---|
| F04-Q1 | F04 owns project `zilant.toml` end-to-end plus reusable config/diagnostic/range/source/pattern/reload interfaces; F05/F32 own DragonRuby metadata config schemas/parsers; read-only/no writes. |
| F04-Q2 | Use pinned `pelletier/go-toml/v2` (MIT, tag line `v2.4.3`, exact version reviewed) behind internal adapter using low-level AST for exact key/value ranges; TOML 1.1.0, UTF-8 optional BOM/LF/CRLF, fatal syntax/encoding errors, no TOML extensions/custom parser. |
| F04-Q3 | Full strict schema version 1 with six tables/listed kebab-case keys/types/defaults/presence: engine(version/tier/sdk-path), lint(preset/fail-on/rules), formatter(style defaults), rbs(paths/type-diagnostics), assets(exclude), files(include/exclude); required top-level integer `schema-version=1`; no unknown keys/aliases/coercion. |
| F04-Q4 | `[lint.rules]` keyed by stable quoted rule IDs; string severity/off shorthand or table with optional `severity` + validated `options`; injected rule catalog; preset `recommended`/`none`; fail-on enum; unknown rule/option errors with suggestions; CLI filters/threshold/fix runtime only; no config rule writes/auto-fix. |
| F04-Q5 | `[rbs] paths` additive to always-discovered `sig/**/*.rbs`; `type-diagnostics` severity enum default `off` (types provider diagnostics; hover/completion unaffected); inline RBS enabled default; no inline toggle. |
| F04-Q6 | `[files] include/exclude`/`[assets] exclude` gitignore-style relative scope root via F06 matcher; include re-includes gitignored only; exclude wins; built-ins always apply; asset exclusion affects asset index only; no config-file inheritance/composition. |
| F04-Q7 | Strict validation: all schema errors collected/ordered/ranges/stable codes/no silent fallback; invalid schema-version short-circuits; CLI fatal exit `2` stderr/no writes; non-fatal engine warnings separate; suggestions text-only/no secret-value echo; no deprecated aliases v1. |
| F04-Q8 | Only exact visible `zilant.toml` discovered; per-game-root nearest upward bounded workspace, no merge, nested shadow, non-game nearest; stray/misplaced flagged; packaging warning metadata; explicit `--config` replaces discovery/no merge/scope root containing dir; no user-global/env config overrides. |
| F04-Q9 | Immutable effective snapshots per scope/root with values/presence/source enum/ranges/status/revision fingerprint; CLI flags > project config > LSP client fallback > defaults; CLI per-invocation/no writes; client never overrides explicit project; pattern scope roots/provenance for doctor/F03/F07; pure deterministic loads. |
| F04-Q10 | F04 manager/watch coordinator with client watchers + polling fallback/debounce/coalesce; valid reload atomic swap/notifications/cache invalidation/clear diagnostics; invalid edit diagnostics + ranges and retain last-known-good (or defaults + config-error status if none), continue analysis; delete fallback/read-error policy; client setting updates/no restart; no writes/network/execution. |

## 10. Review sign-off

- **Approved by user:** 2026-12-30
- **Status:** F04 detailed requirements approved; all ten review questions resolved
  and recorded. Implementation proceeds under these contracts; next detailed
  requirements are F05 (metadata pack/core metadata).


## Milestone 1 implementation note (2026-12-31)

`config.CatalogFromMetadata` now exposes only provider-`lint` configurable rule
IDs; metadata provider-`syntax` rules (`syntax/*`, `mruby/unsupported-syntax`)
are retained for CLI filters/SARIF but rejected in `[lint.rules]` with a clear
non-configurable `config/unknown-rule` diagnostic. `preset = "none"` or lint
rule configuration never disables parser/encoding/profile diagnostics. See
`docs/config.md`, `docs/diagnostics.md`, and
`docs/requirements/milestone-1-traceability.md`.
