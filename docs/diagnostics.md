# Diagnostics

Zilant emits structured diagnostics with stable code, severity, provider, path,
and range (1-based line and Unicode code-point column plus physical byte offsets
internally). Existing F03 JSON (`schemaVersion: 1`), SARIF 2.1.0, and human
output formats are unchanged.

## Syntax diagnostic catalog (Milestone 1)

Provider: `syntax` for every parser/lexer/encoding/profile/limit diagnostic.
Codes are coarse, stable, and additive; messages carry construct/token/expected/
profile specifics without per-production code explosion. No syntax diagnostic
offers a fix or inline suppression.

| Code | Default severity | Title / summary | Range contract |
|---|---|---|---|
| `syntax/invalid-utf8` | error | Invalid UTF-8 source encoding | First invalid byte; end one byte/code-point column later; BOM excluded from line-1 column, physical offsets include BOM |
| `syntax/unexpected-token` | error | Unexpected syntax token | Exact offending token/character/construct span |
| `syntax/expected-token` | error | Expected syntax token | Point/zero-width range at insertion point (including unexpected EOF), or construct span where appropriate |
| `syntax/unterminated-construct` | error | Unterminated syntax construct | Opening string/heredoc/regex/percent/block-comment span through EOF |
| `syntax/invalid-literal` | error | Invalid literal | Exact malformed numeric/escape/character/literal span |
| `syntax/limit-exceeded` | error | Parser limit exceeded | Offending limit point; input-size cap is `1:1` |
| `syntax/non-utf8-encoding-declaration` | warning | Non-UTF-8 encoding declaration | Deterministic declaration comment span; decoding remains UTF-8 |
| `mruby/unsupported-syntax` | error | Unsupported mRuby syntax | Exact profile-divergent construct span (e.g. hash value omission key: pair, anonymous block forwarding `&`), emitted once per construct only at exact profile confidence |

Generated descriptors live in `internal/syntax/schema/diagnostics.json` and
`internal/syntax/generated.go`; metadata rule entries in
`internal/metadata/overlays/rules.json` / `internal/metadata/packs/dragonruby-7.25.json`
carry matching title/summary/defaultSeverity/preset/provider/provenance so CLI
`--rule`/`--exclude-rule` validation and SARIF rule metadata work unchanged.

### Range/message/order rules

- Ranges follow the shared BOM/CRLF/tab/astral rules in `internal/encoding`
  (see [docs/parser.md](parser.md)): physical offsets include BOM; line-1 columns
  exclude BOM; CR of CRLF adds no column; standalone CR is one whitespace column
  without line increment; tabs/each rune count one code-point column.
- Messages are concise, deterministic, sanitized, and never include raw source
  dumps, secrets, locale, host paths, or timestamps.
- Diagnostics are sorted/deduplicated deterministically (`diag.Normalize`);
  duplicate cascades in a consumed error region are suppressed, repeated missing
  expectations at the same point collapse, and counts are capped by
  `MaxDiagnostics`/`MaxErrors` with an explicit `syntax/limit-exceeded`.
- Targeted `mruby/unsupported-syntax` is emitted once per construct without a
  duplicate generic `syntax/*` error at the same span. On fallback profiles the
  targeted diagnostic is suppressed, but structural `syntax/expected-token`/
  error/`FullyParsed=false` refusal remains for unparseable input.

## RBS parser and inline diagnostic catalog (Milestone 2 F13)

Provider: `rbs` for RBS 4.4.1 parser/recovery/limits and Zilant Inline RBS v1
extraction/directive diagnostics; fixed, non-configurable, default severity
`error`. Generated descriptors live in `internal/rbssyntax/schema/diagnostics.json`
and `internal/rbssyntax/generated.go`; metadata rule entries are in
`internal/metadata/overlays/rules.json` and the embedded 7.25 pack. Shared
invalid UTF-8 remains provider `syntax` (`syntax/invalid-utf8`).

| Code | Default severity | Title / summary |
|---|---|---|
| `rbs/unexpected-token` | error | Unexpected RBS token or invalid construct |
| `rbs/expected-token` | error | Missing required RBS token/terminator/operand (including unexpected EOF) |
| `rbs/unterminated-construct` | error | Unterminated RBS string/annotation/quoted name |
| `rbs/invalid-literal` | error | Invalid RBS numeric/string/other literal |
| `rbs/limit-exceeded` | error | RBS input/token/nesting/diagnostic limit exceeded |
| `rbs/invalid-inline-annotation` | error | Malformed/misplaced/unknown/conflicting inline RBS annotation |
| `rbs/invalid-inline-directive` | error | Malformed/misplaced/duplicate/conflicting `# rbs_inline:` directive |

See [docs/rbs.md](rbs.md) and [docs/inline-rbs-v1.md](inline-rbs-v1.md).

F15 adds fixed provider-`rbs` environment diagnostics (`rbs/unknown-name`,
`rbs/duplicate-declaration`, `rbs/conflicting-declaration`, default error) and
provider-`types` incompatibility diagnostics (`types/argument-type-mismatch`,
`types/return-type-mismatch`, `types/assignment-type-mismatch`,
`types/block-type-mismatch`). Provider-`types` diagnostics are emitted only when
`[rbs] type-diagnostics` is `error|warning|info|hint` (default `off`), mapped
to the configured severity; `rbs/*` diagnostics are always fixed errors. No
RBS/type fixes or suppressions are emitted in M2; `[lint.rules]`, presets, and
inline directives cannot configure/suppress `rbs`/`types` diagnostics.

## Provider, rule config, filters, and suppression boundary

- Syntax diagnostics are fixed provider-`syntax` diagnostics with catalog
  severities. `[lint.rules]` and `preset` configure only metadata rules whose
  provider is `lint` (`correctness/*`, lint-provider `mruby/*`, `dragonruby/*`).
- `config.CatalogFromMetadata` exposes only provider-`lint` configurable IDs.
  Putting `syntax/*`, parser-owned `mruby/unsupported-syntax`, or `rbs/*` under
  `[lint.rules]` is rejected with `config/unknown-rule` and a clear
  non-configurable message naming the provider ("... is a syntax diagnostic ..."
  or "... is an rbs diagnostic ... and cannot be configured in [lint.rules]").
  The metadata registry retains all rules for CLI filter validation, SARIF, and
  docs; non-`lint` provider diagnostics are never configurable via
  `[lint.rules]`/presets.
- `preset = "none"` or rule configuration can never disable syntax/encoding/
  profile diagnostics when parsing Ruby files; magic encoding warning severity
  is fixed to `warning`.
- CLI `--provider syntax` selects all parser diagnostics; `--provider lint`
  excludes them in M1. `--rule`/`--exclude-rule` validate against the full
  metadata registry and only narrow reporting/filtering; `--fail-on` changes
  exit threshold only. None affects parsing, `FullyParsed`, or formatter refusal.
  Default threshold `warning` exits `1` for a magic-encoding warning unless
  `--fail-on error` or a filter changes reporting/exit.
- Inline `# zilant:disable`/lint directives are preserved as raw comments only
  in M1; they do not suppress parser/encoding/profile/limit diagnostics.
- `fmt` ignores config/filters/inline directives and refuses solely on
  `FullyParsed == false` or error-severity parser diagnostics (warning-only magic
  declarations do not refuse and are not printed on successful passthrough).

## Text, JSON, SARIF, and cancellation

- Human text uses existing `path:line:column: severity [code] message` rendering,
  color/quiet rules, and LF-clean output.
- JSON remains `schemaVersion: 1` with existing field order and summary counts;
  syntax diagnostics flow through existing renderers unchanged.
- SARIF remains 2.1.0 with UTF-16 columns (`columnKind: "utf16CodeUnits"`),
  provider rule metadata (`properties.provider: "syntax"`), and existing URI
  escaping. BOM is excluded from line-1 UTF-16 conversions.
- Limits/cancellation: input/token/depth/diagnostic/error caps produce
  `syntax/limit-exceeded` and `FullyParsed=false`; context cancellation returns a
  context error promptly and maps to the CLI cancel exit code with stdout kept
  clean (no partial JSON/SARIF). No parser-internal wall-clock timeout exists.

## Metadata and CLI integration

The 7.25 metadata pack includes all eight syntax diagnostic rules, ten provider-
`rbs` rules (seven F13 parser/inline plus three F15 environment rules), four
provider-`types` rules, and six provider-`lint` rules (28 total). F14's typed
`rbs` metadata section/embedded signature packs/joins are validated offline by
`zilant-tool rbs-packs --check`; `[rbs] type-diagnostics` gates the `types`
provider and `--provider rbs|types`/`--rule`/`--exclude-rule` work through the
same metadata registry. See
[docs/metadata.md](metadata.md), [docs/rbs.md](rbs.md), [docs/cli.md](cli.md),
and [docs/config.md](config.md).
