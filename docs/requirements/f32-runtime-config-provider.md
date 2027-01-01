# F32 — Runtime Config File Provider

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis/formatting layer and semantic foundation
- **Type:** Runtime config file provider (DragonRuby `key=value` metadata parse/model, schema validation, fixed provider-`config` diagnostics, explicit-only quick-fix data, M4-ready
  query APIs)
- **Design references:** `docs/DESIGN.md` §§1.8, 2.1 (config parsing/validation/schema reconciliation/coverage), 3.3, 4.2, 4.3, 5.1, 5.3, 5.6, 6.4, 7.1, 7.2, 7.5–7.7
- **Inputs:** M3-D1–M3-D22 (especially M3-D2, M3-D3, M3-D4, M3-D11, M3-D14, M3-D19–M3-D22); F16 fact pin in `docs/research/m3/`; F01 `05-config-schemas.md`
  F01-CFG-01..26/F01-GAP-15..22; F03 CLI/target/output/exit/filter contracts; F04 diagnostic/range/catalog/non-configurable-rule contracts; F05 metadata schema/config
  schemas/rules/coverage; F06 game-root/layout/file roles/canonical FileIDs; F07 resolved profile/tier; F19 snapshot/query conventions; F27 provider/fix boundaries
- **Consumers:** F03 CLI `lint`/`doctor`/JSON/SARIF/filters/exits; F04 configurable-catalog rejection/docs; F05/F17 metadata config schema/rules/coverage; F06 inventory/config roles;
  F19 snapshot/query; F27 provider registry; F20–F26 M4 LSP config completion/hover/quick-fix/code-action consumers (data APIs only in M3)

## 1. Purpose

Define Zilant's DragonRuby runtime config file provider for `cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`, and `steam_metadata.txt`: forgiving lossless parsing with raw ranges;
metadata-driven canonical schemas with complete/partial coverage; fixed non-configurable provider-`config` diagnostics; explicit-only quick-fix data; and stable
completion/hover/quick-fix query APIs for the future M4 LSP. F32 analyzes discovered game-root files during normal CLI project analysis, explicit targets, and (through data APIs) LSP,
but never formats/auto-rewrites them and emits no LSP protocol in M3. It does not own `zilant.toml` (F04), metadata curation (F05/F17), discovery (F06), engine resolution (F07), lint
rules/CLI UI (F27/F03), or LSP capabilities (M4); it never executes project/engine code, scans the SDK, uses network, or writes files.

## 2. Locked inputs and constraints

- **Provider policy (M3-D14):** Provider `config` owns runtime config parse/validation/diagnostics/quick-fix/query data. Codes/severities are fixed/stable and non-configurable: never
  `[lint.rules]` entries; `[lint] preset = "none"`/rule config never disables them; inline `# zilant:disable` never suppresses them. CLI
  `--provider`/`--rule`/`--exclude-rule`/`--fail-on` apply normally. Register every runtime-config code as a metadata rule with provider `config`; F04 rejects it in `[lint.rules]` with
  a provider-appropriate non-configurable-rule error like `syntax`/`rbs`/`types`.
- **Files/scope:** Check `cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`, `steam_metadata.txt` at their F05/F06-declared game-root config locations (F01 snapshot:
  `<game-root>/metadata/`), consuming schema locations + F06 file roles rather than a basename heuristic. Ignore internal markers (`dragonruby_remote_hotload`, `dragonruby_steam_build`,
  `dragonruby_production_build`), examples (`game_metadata.example-*`), Android manifest override XML, and unrecognized platform metadata with no guessed schema/completion/validation.
  Known runtime config files are never formatted.
- **Metadata authority (M3-D4/M3-D14):** Canonical keys/types/enums/ranges/defaults/comma-list semantics/coverage/tier notes/provenance/sensitivity flags/reviewed suggestion mappings
  come from F05/F17 metadata read APIs; no hardcoded key facts. F16 pins remaining M3 facts/unknowns; F17 adds only consumer-driven fields/overlays. `cvars.txt`, `game_metadata.txt`,
  `ios_metadata.txt` are coverage `complete`; `steam_metadata.txt` is `partial`/permissive.
- **Parser policy (F01-CFG-17..21, DESIGN §2.1):** UTF-8 optional BOM/LF/CRLF; blank lines and lines whose first non-whitespace char is `#` are comments; `key=value` with line/key/value
  trimmed only for interpretation while raw text/ranges are retained; inline `#` is value content (`ambiguous/verify`, not stripped); malformed lines/empty keys are diagnosed and
  skipped while parsing continues; keys are case-sensitive lowercase canonical names; known-key values parse strictly (lowercase `true`/`false`, integers/numbers, exact enums,
  comma-lists with trimmed items, strings preserving internal spaces, no invented quote processing). No coercion, clamping, guessed defaults, or value rewriting; invalid values diagnose
  and are not semantically applied.
- **Validation conservatism:** Duplicate keys warn with last-wins interpretation (`ambiguous/verify`, all occurrences retained). No required/absence diagnostics on templates or partial
  schemas. `ios_metadata.txt` `appname` under 10 chars is a hint, not error. `steam_metadata.txt` has no unknown-key/absence diagnostics and never logs secrets/values. No engine-parity
  claim for parser edge cases; the explicit `ambiguous/verify` backlog (inline comments, whitespace, duplicate precedence, unknown-key engine behavior, malformed/empty values, coercion,
  invalid-value fallback, comment indentation, key/value case, BOM/CRLF, `origin`/mobile permissiveness, Steam schema completeness) stays documented and changes only by deliberate
  profile/schema update.
- **Quick fixes (M3-D14):** Only explicit user-selected quick fixes for confident canonical-key replacements and derived-key explanation/removal; edit fixes labeled `unsafe` (can change
  effective config), never auto-applied; invalid values never rewritten; malformed/duplicates get no edit fix. Initial CLI `--fix`/`--unsafe-fixes` never rewrites runtime config files;
  M4 LSP code actions consume F32 fix data.
- **Encoding/config boundary:** Shared UTF-8/BOM/CRLF/range/1-based code-point-column/physical-byte-offset conventions; invalid UTF-8 emits shared `syntax/invalid-utf8` (provider
  `syntax`) with no speculative config validation. Ranges half-open/raw; messages deterministic, sanitized, never echo raw values (all values treated as potentially sensitive). F04
  `zilant.toml` schema/parse failures remain fatal CLI exit `2` stderr errors (no analysis); F32 findings are ordinary provider diagnostics with exit `0/1` threshold behavior.
  F01-CFG-18 working names (`config/malformed-line`/`config/unknown-key`/`config/invalid-value`) map to the final `config/runtime-*` namespace to avoid duplicate rule IDs with shipped
  F04 `config/*` codes.
- **Pure Go/offline/compatibility (M3-D19/M3-D21):** Stdlib-only internal implementation; no new dependencies/cgo/WASM/YAML/LSP library, runtime SDK scanning, network, engine execution,
  or persistent cache. Metadata schema v1 stays additive; `zilant.toml` schema v1 unchanged (no new table/key); CLI commands/flags, JSON schemaVersion 1, SARIF 2.1.0 compatible.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Lossless parser/model | Pure-Go `key=value` parser/model for UTF-8/BOM/LF/CRLF preserving raw lines/ranges/key/value spans/comments/malformed entries; strict typed decoding per known key; deterministic immutable `FileModel`/analysis result |
| Schema adapter + validator | Read-only F05/F17 schema adapter (file IDs/locations/coverage, keys/types/enums/ranges/defaults/comma-lists/sensitivity/suggestions/provenance); complete/partial validation; fixed `config/runtime-*` catalog + metadata rule entries; F04 non-configurable rejection |
| Quick-fix data + query APIs | Canonical-key replacement/derived-key explanation-removal fix records with raw edits, `unsafe` applicability, duplicate/reparse/conflict validation; stable immutable completion/hover/quick-fix/schema/effective-value query APIs on partial/malformed files; no value fixes, auto-apply, or LSP protocol |
| CLI integration | Provider wired into default `lint` analysis for discovered/explicit/stdin virtual config roles, filters/threshold/exit, `fmt` never-format/refusal, `--fix` no-write guarantee, doctor/metadata coverage hooks as needed |
| Quality/docs/traceability | Original MIT `testdata/fixtures/f32/` corpus/manifest; deterministic goldens; `FuzzConfig` seeds/invariants; benchmarks/baselines; deterministic config coverage report; synchronized `config`/`diagnostics`/`cli`/`metadata`/M3 docs + traceability evidence |

## 4. Functional requirements

### F32-R1 Scope, ownership boundary, and package layering

- F32 owns runtime config parsing/model, schema-driven validation, provider-`config` runtime codes/rule entries, quick-fix data, completion/hover query data, CLI default integration,
  and config provider coverage/reporting. It does not own `zilant.toml` parsing/validation (F04), metadata schema/generator/content/annotations (F05/F17), workspace/game-root
  discovery/canonical IDs (F06), engine resolution (F07), semantic indexing/snapshots (F19), CLI parsing/rendering/exit codes (F03), lint engine/catalog policy (F27), formatter
  transformations, or LSP protocol/capabilities (M4).
- A dedicated internal provider package consumes F05/F17 metadata APIs, F06 records, shared `diag`/range/encoding helpers, and F04 non-configurable-rule interfaces via injected data; no
  CLI UI/LSP protocol imports, global mutable state, or duplicated facts. Exact package/struct names are decided in implementation PRs and documented; no M0–M2 contract changes.
  Boundary tests/docs prove these consumption boundaries and absence of TOML/LSP/write/lint-rule behavior.

### F32-R2 Discovery, file roles, and analysis entry points

- During normal CLI project analysis, select candidate runtime config files from F06 inventory/file records classified as known runtime `config` roles under each targeted game root (F05
  schema file names/locations, normally `metadata/<file>`); analyze all discovered known files in that root even when the explicit target is a directory/game root or does not name the
  config file.
- Analyze explicit file operands whose F06 role is a known runtime config file (bypass `.gitignore` only; honor built-in/config excludes per F03/F06). Follow F05 locations/F06 layout;
  known basenames outside schema-declared locations are not guessed. Ignored example/marker/XML/unknown metadata targets follow F03/F06 unsupported-kind behavior, never a guessed
  schema; `zilant.toml` stays F04; `.rbc`/binary/unknown files never get config analysis.
- `lint - --stdin-filepath <path>` analyzes stdin as the corresponding known runtime config role when the virtual path/schema classifies as one; never reads disk contents for the
  virtual path. `fmt` never analyzes/formats runtime config files: explicit config targets stay F03/F06 target errors exit `2`; directory/glob scans skip them.
- Read-only discovery: unreadable implicit entries follow F06 skip/status without aborting analysis; explicit unreadable/missing targets follow F03 target/IO error exit `2`.
  Malformed/partial/invalid configs never abort other files, provider analysis, config reload, or emit Go errors; they yield diagnostics plus a partial/empty applicable model. Tests
  cover discovered/explicit/stdin/ignored/location/dedupe/unreadable/continuation cases.

### F32-R3 Forgiving lossless parser and immutable file model

- Pre-validate UTF-8 with shared helpers; accept optional single leading BOM (position-accounted); preserve LF/CRLF bytes; CRLF advances one line without adding a column. Invalid UTF-8
  emits shared `syntax/invalid-utf8` (provider `syntax`) and returns a raw/partial model with no speculative key/value semantics.
- Parse every line into typed records: blank; comment (first non-whitespace `#`, including indented comments); entry (`key=value` split at first `=`; surrounding line/key/value
  whitespace trimmed only for interpretation; raw line bytes, line span, key span, value span, trimmed key/value retained); malformed line (no `=`, empty/whitespace-only key, invalid
  key shape per parser contract) with exact range, skipped for interpretation while parsing continues. Inline `#` after a value remains value content. Empty `key=` is an empty string
  for string-typed keys; non-string keys diagnose invalid value; no invented quoted-string unescaping unless schema metadata specifies it.
- Keys are exact/case-sensitive; lowercase canonical names expected. Attach all occurrences per key. For known keys with strictly valid values expose decoded typed values
  (bool/int/float/string/comma-list tokens/enum); otherwise expose raw value with status (invalid/unknown/partial-schema/derived/malformed). Interpretation uses the last occurrence
  (`ambiguous/verify`); duplicates still warn and retain all occurrences/ranges. Immutable/value-safe/deterministic/serializable model (file identity, schema, coverage, entries,
  effective map, diagnostics, quick-fix data, limits/status) with deterministic ordering for goldens/snapshots; no value rewriting/normalization, execution, or formatting. Tests cover
  BOM/LF/CRLF/no-final-newline, blanks/indented comments, whitespace/tabs, inline `#`, empty values/missing `=`/multiple `=`, duplicates/case, comma-list trimming, strict typing,
  invalid UTF-8, raw span reconstruction, immutability/determinism.

### F32-R4 Metadata-driven schemas, key semantics, coverage, and validation

- Consume F05/F17 config schemas by stable file/key IDs; validate schema references/types/enums/defaults/comma-lists/ranges at load/test time. File coverage comes from metadata:
  `cvars.txt`, `game_metadata.txt`, `ios_metadata.txt` complete; `steam_metadata.txt` partial. No required/absence diagnostics exist for any template/blank file (template comments
  expected). No coercion/clamping or engine-default invention; key facts change only via metadata overlay (adapter/fixture tests prove no hardcoded tables).
- **Complete schemas:** validate known keys' type/enum/range/comma-list items strictly; invalid values emit `config/runtime-invalid-value` with expected type/allowed values/range and
  are not semantically applied. Unknown keys emit `config/runtime-unknown-key` with a closest-canonical suggestion only when metadata supplies a reviewed mapping (e.g.
  `devname`→`devtitle`) or a deterministic unique close match exists (documented normalized edit-distance threshold; never across equally close candidates); emit canonical-replacement
  quick-fix data only for confident suggestions. Derived keys such as `orientation_both` emit `config/runtime-derived-key` with specific explanation (runtime-derived/non-settable,
  excluded from completion/validation) and optional explicit removal quick-fix data (`unsafe`). Documented optional `origin` participates normally with verification-needed provenance
  and no absence warning. F01 canonical facts (`shaders` boolean; `scale_quality` enum 0–3; `orientation` combined enum; `orientation_ios`/`orientation_android` include `inherit`) come
  only from metadata.
- **`ios_metadata.txt`:** complete string keys `teamid`, `appid`, `appname`, `devcert`, `prodcert`; blank template values/absent keys produce no diagnosis; `appname` under 10 chars
  emits only `config/runtime-appname-length` severity `hint`; no secret/value logging.
- **`steam_metadata.txt`:** partial/permissive; known `steam.*` keys (`steam.publish` bool, `steam.branch` arbitrary string with `public` convention, `steam.username`, `steam.appid`,
  `steam.linux_depotid`/`steam.windows_depotid`/`steam.mac_depotid` loose identifiers per metadata) validate/complete/hover; unknown keys and absence produce no diagnostics; invalid
  values for known keys still diagnose without echoing raw values; sensitive values redacted from diagnostics/logs/coverage; tier/provenance notes (Indie/Pro Steam capability, filtered
  from published game so no config-placement warning) are metadata/hover data only.
- Duplicate keys (known schemas, including partial Steam) emit `config/runtime-duplicate-key` warning on the duplicate key span with earlier occurrence line/column recorded; last-wins
  `ambiguous/verify`; no fix removes duplicates. Malformed lines/empty keys emit `config/runtime-malformed-line` warning (line skipped, no edit fix) while remaining lines parse. Tests
  cover every key/type/enum/default/coverage/provenance, complete/partial unknown/absence, derived/devname/origin/appname/duplicate/malformed/invalid values, Steam loose IDs/secrets,
  and zero diagnostics on blank templates.

### F32-R5 Fixed provider-`config` diagnostics, rule entries, and boundaries

- Runtime diagnostics use provider `config` with fixed/stable codes/severities in the collision-free `config/runtime-*` namespace (F01-CFG-18 working names map to these; document
  mapping in traceability):
  - `config/runtime-malformed-line` — `warning` (malformed line/empty key/missing `=`, skipped, no edit fix);
  - `config/runtime-unknown-key` — `warning` (complete schemas only; optional confident suggestion/fix data);
  - `config/runtime-derived-key` — `warning` (derived/non-settable key such as `orientation_both`; explanation/removal data);
  - `config/runtime-duplicate-key` — `warning` (last-wins `ambiguous/verify`, no auto-delete);
  - `config/runtime-invalid-value` — `warning` (expected type/enum/range, no rewrite/fix, raw value not echoed);
  - `config/runtime-appname-length` — `hint` (`ios_metadata.txt` appname <10 chars guidance);
  - `config/runtime-limit-exceeded` — `error` (bounded parse/input limit; deterministic partial/empty model, no silent truncation).
  - Shared `syntax/invalid-utf8` remains provider `syntax` error; no duplicate config code.
- Add every runtime-config code to F05/F17 metadata rules overlay/pack with title/original summary/default severity/provider `config`/provenance/reviewer; update
  coverage/hash/goldens/provider registry docs. Provider `config` is non-configurable via `[lint.rules]`; F04 rejection returns a provider-appropriate diagnostic; presets/rule
  config/inline directives never disable/suppress; CLI filters/report/exit use existing F03 semantics (unknown provider/rule exit `2`). Tests/goldens cover catalog/metadata/registry,
  each code's positive/negative exact severity/range/provider/code/redaction, F04 rejection, preset/directive immunity, CLI filters, and fatal `zilant.toml` distinction.

### F32-R6 Explicit-only quick-fix data and safety validation

- Emit structured quick-fix data only for (a) confident canonical-key replacement for an unknown key (e.g. `devname`→`devtitle`) and (b) derived-key explanation/optional line removal
  (e.g. `orientation_both`). Malformed lines, duplicates, invalid values, partial-schema unknown keys, and unsupported files get no fix data. No value rewrite/formatting/engine-parity
  normalization.
- Each fix carries stable title/kind, `applicability` (`unsafe` for every edit fix in v1 because changing/removing a key can change effective behavior; explanation-only data
  informational), exact raw edits (`path`, shared half-open range, replacement text) from trimmed key span or full entry line span including line terminator, explanation text, and
  affected code. Key replacement preserves surrounding whitespace/`=`/value/encoding; line removal preserves BOM/CRLF of remaining lines.
- Generation validates deterministically: edits non-overlapping/within-file/sorted; withhold canonical replacement if that canonical key already has an explicit entry in the same file
  (would create duplicate) or produces malformed/ambiguous result; applying any fix in tests must reparse cleanly and introduce no new duplicate except the resolved suggestion;
  titles/messages/explanation never include raw values/secrets. Never auto-applied anywhere.
- CLI `--fix`/`--unsafe-fixes` explicitly never apply provider-`config` quick fixes and never write runtime config files; config diagnostics are not CLI-applicable fixes (`--fix` leaves
  files byte-identical and remaining diagnostics intact; CLI JSON `fix`/`fixable` behavior unchanged; F32 fix data exposed via query APIs for M4 code actions only). F32 emits no
  code-action protocol in M3. Tests cover replacement/removal/explanation, applicability/raw edit round-trip with BOM/CRLF/whitespace, duplicate-target suppression, reparse validation,
  deterministic order, no fix for invalid/duplicate/malformed/partial-unknown cases, no secret leakage, and CLI byte-identical no-write behavior.

### F32-R7 M4-ready query/data APIs (completion, hover, quick fixes)

- Expose stable immutable per-file/per-scope APIs without LSP: schema/coverage lookup; entry/occurrence/effective-value queries; `AtPosition` span queries; key/value completion context;
  hover data; quick-fix lookup by range/diagnostic. All operate on partial/malformed models and return deterministic sorted results with shared ranges/byte offsets; no UTF-16
  conversion/JSON-RPC framing in M3.
- **Completion data:** at line start/leading whitespace entry positions, offer canonical keys of the file schema (complete: all canonical settable keys; partial: known keys only),
  excluding derived keys, with label/kind/insert text/detail/documentation reference/provenance. After `=` for a known key, offer boolean `true`/`false`, closed enum tokens, and
  comma-list item candidates where metadata defines them; no completion for arbitrary string/integer/path values; partial Steam known keys complete normally. No completion on
  comments/non-entry contexts or unknown/marker/example/XML files; insert text is the canonical token only (no newline/comment/raw rewrite).
- **Hover data:** known keys return original concise docs/summary, type, allowed values/enum/range, default, coverage status, provenance/reviewer, tier notes (Steam Indie/Pro, `origin`
  verification-needed), derived explanation; known values return enum/boolean docs; unknown/invalid keys/values return available status/expected-type without guessing. Never echo
  current raw values for sensitive keys (prefer no current-value display for all values in M3 data).
- **Quick-fix data:** expose F32-R6 records by position/diagnostic for M4 code actions; partial/malformed queries never panic. No symbols, rename, references, arbitrary-string value
  completion, formatting, or non-config document links. API/golden tests cover all completion/hover/fix/malformed/immutability/concurrency/determinism/no-LSP cases.

### F32-R8 CLI, formatter, fix, and config-reload boundaries

- Wire provider into shipped default analyzer for `lint`: normal project/game-root/directory analysis includes discovered runtime config files (no new commands/flags); explicit known
  config targets and stdin virtual configs analyze; processed config files count as analyzed source files in summary/JSON/SARIF per F03. `fmt` never formats config; malformed/partial
  config never aborts other analysis or config reload.
- Diagnostics flow through existing text/JSON/SARIF rendering/order/dedupe/exit threshold/filters unchanged; provider `config`/rule codes validated through metadata registry; no
  JSON/SARIF schema version changes. CLI exit `0/1` follows effective threshold; exit `2` only usage/fatal `zilant.toml`/IO/internal per F03 (runtime config findings never fatal exit
  `2`).
- `doctor` needs no new sections/flags in M3; metadata/config-schema coverage is reported through the deterministic report artifact and existing additive metadata/doctor hooks if
  available (no exit changes). LSP wiring remains data-API-only; M4 consumes F06/F04/F19 change/reload interfaces without config abort and keeps last-known-good behavior. Tests/goldens
  cover discovered/explicit/stdin config, filters/presets/suppression/exit/fail-on/text/JSON/SARIF, no `zilant.toml` behavior change, fmt no-write/exit-2 explicit target,
  `--fix`/`--unsafe-fixes` no config writes, malformed continuation, no new CLI surface/flags, M4 mock consumer integration.

### F32-R9 Limits, performance, determinism, and security

- Define finite internal per-call limits (no new `zilant.toml` keys): max input bytes, line count, entry count, line length, diagnostic count with documented safe defaults (within
  shared 16 MiB envelope); exceedance emits one deterministic `config/runtime-limit-exceeded` error at the limit location and returns parsed prefix/raw model without silent
  truncation/panics. Cancellation checked in loops returns context errors promptly; no wall-clock timeout/global state.
- Parsing/validation/lookup are linear/bounded (preindexed schema keys/suggestions, no quadratic fuzzy search); no execution/writes/network/SDK/processes. Treat files as untrusted:
  sanitize messages/control characters, never leak raw values/secrets, handle invalid bytes/pathological lines without panic/hang. Determinism/portability: identical
  models/diagnostics/queries across Linux/macOS/Windows and LF/CRLF/BOM; no locale/readdir/map-order/host dependence; byte offsets include BOM; positions match shared model.
  Limit/cancellation/fuzz/race/performance/redaction/cross-platform-golden tests are required.

### F32-R10 Fixtures, goldens, fuzzing, benchmarks, coverage, and documentation

- Create original MIT synthetic fixtures under `testdata/fixtures/f32/` with flat manifest/provenance per F01/F02: complete cvars/game_metadata/ios fixtures plus blank/template
  variants; partial Steam known/unknown/sensitive values; every known key/type/enum/comma-list/string/range;
  malformed/empty-key/missing-`=`/empty-value/multiple-`=`/inline-`#`/duplicate/unknown/derived/devname/origin/appname-length cases;
  BOM/LF/CRLF/no-final-newline/invalid-UTF-8/control/sanitization; limit/fuzz seeds; no SDK content/copies.
- Deterministic goldens for parser models, diagnostics text/JSON/SARIF, completion/hover/quick-fix query data, CLI integration, and schema/coverage report. Add `FuzzConfig` (or
  equivalent discovered by fuzz-smoke) driving parser/validator/queries on arbitrary bytes; invariants: no panic/hang, raw model lossless over input lines, deterministic bounded sorted
  diagnostics with valid ranges/catalog codes/providers, malformed lines skip/continue, no raw-value leakage, limit/cancellation graceful; seeds all platforms + required 5s Linux amd64
  smoke.
- Benchmarks/baselines per F02/M3-D20 for ~1,000-line and large comment-heavy config parse/validate/query and CLI config analysis, `ReportAllocs`, committed baselines under 20% median
  ns/bytes/allocs policy (same runner/Go provenance; provisional→stable); validate DESIGN §1.8 ~1,000-line lint envelope (~150 ms) with config included; document allocations/linear
  scaling; no wall-clock unit assertions.
- Deterministic machine-readable config coverage report (e.g. `docs/research/m3/config-coverage.json` + docs summary) enumerating file schemas/coverage,
  keys/types/enums/ranges/defaults/provenance/status, validation branch/fixture coverage, quick-fix cases, metadata rule entries; checked offline. Fold in F16 `docs/research/m3/` facts
  and update requirement/schema/docs deliberately when changed. Update docs (`docs/config.md`, `docs/diagnostics.md`, `docs/cli.md`, `docs/metadata.md`, M3 provider docs) and
  `docs/requirements/milestone-3-traceability.md` mapping F32-R1..R10/M3 decisions to files/tests/evidence; fixtures/manifests/licenses/goldens/fuzz/benchmarks/coverage run on F02
  offline CI matrix; required CI deterministic/SDK-free; traceability/evidence recorded for implementation sign-off.

## 5. Dependencies and interfaces

- **F01/F16/F17:** config facts/F01-CFG decisions; F16 pinned M3 facts/unknowns in `docs/research/m3/`; F17 additive metadata curation (schemas/keys/suggestions/coverage) read via F05
  APIs; no hardcoded facts.
- **F04:** shared diagnostic/fix/range/config interfaces, non-configurable rule boundary, `[lint.rules]` rejection, fatal `zilant.toml` behavior preserved; F32 does not parse TOML or
  change F04 schema/effective config.
- **F05/F17:** metadata schema v1 config sections/file IDs/rule entries/coverage/canonical pack/goldens; runtime config rules/schemas added via metadata overlays/generator workflow,
  never runtime disk reads.
- **F03:** CLI targets/stdin/filters/fail-on/exit/output/JSON/SARIF/fmt never config/fix semantics; F32 supplies provider `config` diagnostics/data; no new flags/commands/schema
  versions.
- **F06/F07/F19:** game-root/config roles/locations/canonical FileIDs/inventory/limits; resolved profile/tier context for metadata selection (F32 does not resolve profiles);
  snapshot/query/change conventions for M4 data integration.
- **F27/F28/F20+:** non-configurable provider boundary, suppression exclusion, no lint-rule duplication; M4 consumes F32 query/fix data APIs while F32 emits no LSP protocol. F32 does
  not preempt `zilant.toml` (F04), metadata curation/generation (F05/F17), discovery/matcher (F06), engine resolution (F07), semantic index (F19), CLI/LSP implementation (F03/M4), lint
  rules/fix engine (F27/F28), or formatting.

## 6. Acceptance criteria

- Forgiving lossless parser/model implements BOM/LF/CRLF/comments/trimmed interpretation/raw ranges/inline `#`/malformed skip-and-continue/case-sensitive keys/strict typed
  values/duplicates last-wins/immutability; invalid UTF-8 uses shared policy with no speculative validation.
- Metadata-driven schemas implement complete/partial coverage and all documented cvars/game_metadata/ios/steam validation rules with no hardcoded key facts, no required/absence
  diagnostics, no coercion/clamping/value rewrites, appname hint, Steam permissiveness/secrets, conservative ambiguity backlog.
- Fixed provider-`config` codes/severities (`config/runtime-*`)/metadata rule entries/F04 non-configurable rejection/preset-and-suppression immunity/CLI filters/exit/distinction from
  fatal `zilant.toml` errors implemented/tested.
- Explicit-only quick-fix data covers confident canonical replacements/derived explanation-removal with unsafe labeling/conflict+reparse validation/no secret leakage/no auto-apply;
  invalid values never rewritten; CLI `--fix`/`--unsafe-fixes` never writes runtime config; fmt never formats config.
- Query/data APIs provide deterministic completion/hover/quick-fix support on complete/partial/malformed files with immutable models and no LSP protocol; CLI default integration handles
  discovered/explicit/stdin configs without aborting analysis/config reload.
- Limits/performance/security/determinism, fixtures/goldens/fuzz/benchmarks/coverage/docs/traceability per R9–R10 pass on F02 offline CI matrix; M3-D19 stdlib-only/no-new-dependency and
  M3-D21 compatibility constraints hold; user sign-off recorded.

## 7. Out of scope

- LSP server/protocol/JSON-RPC/capabilities/code-action delivery (M4/F20–F26); F32 provides data/query APIs only.
- `zilant.toml` TOML parsing/validation/effective config/reload (F04); changing F04 `config/*` codes/behavior; new config tables/keys in schema v1.
- Config formatting/editing/auto-apply/write-back; fixing invalid values, duplicates, malformed lines, or secrets; source/file rewrites/renames.
- Android manifest override XML schemas; internal markers/example/unknown platform metadata schemas; engine-parity claims or engine/SDK/project execution/probes.
- Metadata schema/generator curation (F05/F17), workspace/file discovery (F06), engine resolution (F07), semantic index (F19), lint rules/fix-engine changes (F27/F28), CLI
  commands/flags/new output schemas, new dependencies/cgo/WASM/vendoring, network/telemetry.

## 8. Resolved planning decisions applied

| Decision | Application in F32 |
|---|---|
| M3-D1/D3 | Headless M3 provider with immutable models/structured diagnostics/fix data/reusable query APIs for M4; F32 owns runtime config provider only; no LSP protocol. |
| M3-D2 | F16 fact-pin addendum records remaining config facts/knowns/ambiguities under `docs/research/m3/`; F32 requirements/docs fold in results; ambiguous cases remain conservative/no engine parity. |
| M3-D4 | F17 metadata curation supplies only required runtime config schema/rule/suggestion/coverage fields additively; F32 consumes F05/F17 read APIs and stays silent where authority is partial/unknown. |
| M3-D11 | Inline suppression directives apply only to provider-`lint` rules; provider-`config` diagnostics are never suppressible. |
| M3-D14 | Provider `config` automatic discovered analysis + explicit/stdin/LSP-data targets; known four files; ignored markers/XML/unknown platform metadata; forgiving lossless parser; complete/partial coverage; fixed non-configurable codes/severities; metadata rule entries rejected in `[lint.rules]`; presets never disable; filters work; explicit-only unsafe canonical/derived fixes never auto-applied/CLI `--fix` never rewrites; no formatting; distinct from fatal `zilant.toml` errors. |
| M3-D17 | Not applicable to F32 (HLSL diagnostic conservatism/profile scope belongs to F34–F36; runtime config provider has no HLSL behavior). |
| M3-D19 | Stdlib-only pure-Go implementation with existing approved dependencies; no new dependency/LSP library/YAML; no execution/network/SDK; reuse F04/F05/F06 shared interfaces. |
| M3-D20 | Original MIT synthetic config corpus/fixtures with manifests; deterministic goldens; `FuzzConfig` seeds/invariants and 5s Linux smoke; limits/race/determinism tests; benchmarks/baselines under 20% policy and DESIGN §1.8 validation. |
| M3-D21 | Metadata schema v1 additive only; `zilant.toml` schema v1 unchanged; CLI/JSON/SARIF/schemaVersion compatibility preserved; stable codes/rule IDs/provider namespace with no conflicting reuse of F04 `config/*` codes; additive docs/goldens only. |
| M3-D22 | Deterministic config coverage report, synchronized docs (`config`/`diagnostics`/`cli`/`metadata`/M3 docs), fixture/licensing/provenance, M3 traceability and sign-off evidence; required CI offline/deterministic/SDK-free. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F32 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F32 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured and folded in; this requirement's implementation has not started; implementation sign-off and acceptance evidence will be recorded in `docs/requirements/milestone-3-traceability.md` when implementation lands.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 provider facts captured 2027-01-01; config native-parser backlog M3-GAP-026 remains conservative/no engine parity; config metadata field gaps M3-GAP-014/027 (ranges/suggestions/derived/sensitivity/descriptions/tier notes) stay silent/deferred until F17 curation; F32 scope unchanged.
