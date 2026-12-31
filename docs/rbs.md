# RBS Parser and Zilant Inline RBS v1 (F13)

F13 provides Zilant's pure-Go RBS 4.4.1 parser and Zilant Inline RBS v1
extraction. It is static-only: no Ruby/Prism/RBS-gem/C-extension/SDK/engine/
project code is executed, embedded, or required at runtime or in required CI.

## Pinned language references

- RBS grammar: `ruby/rbs` `v4.4.1` (tag object
  `61318eeacefd4359b80f089c76d601c10fd24e7b`, commit
  `2a7370da4fbd9241a670a7f07d7b6cf626c05099`), dual BSD-2-Clause/Ruby; Zilant
  elects BSD-2-Clause attribution for derived reference material. Archive/tree/
  file hashes and inspected facts are pinned in
  `docs/research/f13/source-manifest.yaml` and `rbs-and-inline-facts.md`.
- Legacy inline extension reference: `soutaro/rbs-inline` `v0.14.0` (tag object
  `b8b995a1de2c928d481e91b9169592a7f080c483`, commit
  `67b34baa166c95f4cd67ee5df8b3ac7dc0f83d76`, MIT).
- Zilant owns its grammar implementation; upstream C sources/tests/core/stdlib
  are never copied or bundled. Upstream drift is explicit/reviewed rather than
  automatically tracked.

## Packages and generated schema

- `internal/rbssyntax/schema/{tokens,nodes,diagnostics}.json`: strict JSON
  schema for RBS token kinds, lossless CST/normalized AST node kinds, and
  provider-`rbs` diagnostic descriptors. Schema validation rejects unknown
  fields, duplicate JSON keys/names/kinds, invalid identifiers/kinds/codes, and
  invalid severity/provider values.
- `internal/rbssyntaxgen` + `cmd/zilant-rbs-syntax-gen`: maintainer-only pure-Go
  generator. `go run ./cmd/zilant-rbs-syntax-gen` writes
  `internal/rbssyntax/generated.go`; `--check` verifies committed generated code
  is current. Generated code includes token/node constants, diagnostic specs,
  visitors (`Visitor`/`Walk`, `EnterLeaveVisitor`/`WalkEnterLeave`), and the
  versioned serializer wrapper. Generated files are not edited by hand.
- `internal/rbssyntax`: generated definitions plus hand-written immutable tree/
  AST/model primitives, `Tree.Reconstruct()`, `Tree.Comments()`, node flags
  (`error`, `missing`, `synthetic`), typed RBS declarations/members/types/
  method types, and deterministic versioned JSON serialization
  (`schemaVersion`/`serializerVersion` 1, stable field/array order).
- `internal/rbsparser`: pure-Go RBS 4.4.1 lexer/parser/fragments/recovery/limits/
  cancellation with lossless CST, normalized AST nodes, and typed declaration
  models.
- `internal/inlinerbs`: Zilant Inline RBS v1 extraction over Milestone 1 Ruby
  parse results/comments/AST; spec in [docs/inline-rbs-v1.md](inline-rbs-v1.md).

## RBS 4.4.1 grammar coverage

Implemented categories include:

- Types: class/interface/alias instances and type applications, singleton
  types (including singleton instance type arguments), string/symbol/integer/
  boolean literal types (including signed/underscored integers, double-quoted
  escapes with UTF-8 `\uXXXX`/`\x` validation and decoding, and single-quoted
  raw literal escapes), unions (`|`), intersections (`&`), optionals (`?`),
  records (both `key: Type` and literal `key => Type` forms, duplicate-field
  rejection), tuples, type variables (`T` parsed as named type resolved later
  by F15), base types `self`/`instance`/`class`/`bool`/`boolish`/`untyped`/
  `nil`/`top`/`bot`/`void`/`__todo__`, and proc types with parameters, optional/rest/
  keyword params (including keywords usable as keyword-parameter names and
  duplicate-keyword rejection), self bindings (including `[self: T]` without a
  parameter list), optional blocks, and block signatures (`(?)` cannot combine
  with a block). Contextual base-type restrictions follow pinned RBS 4.4.1:
  `void` is limited to method/proc/block return types, generic defaults, and
  the pinned context-free type-argument positions, and cannot be optional or a
  union/intersection member; `self`/`class`/`instance` require self/classish
  contexts (type alias, constant, global, and generic-bound types reject them).
  Class-application type arguments parse context-free as pinned; tuple/record
  element types reject `void`, while singleton/superclass type arguments allow
  `void` with their own self/classish rules. Method, block, and proc return
  types are optional simple types, so unions/intersections in a return type
  require parentheses.
- Method types: optional/untyped `(?)` parameters, required/optional/rest/
  trailing/keyword/keyword-rest parameters with optional variable names,
  generic method type parameters with bounds, block types/self bindings,
  overloads with `|`, overload inheritance `...`, and `%a` annotations before
  method types.
- Members: instance/class/global variables (`@x`, `self.@x`, `@@x`, with
  pinned `@rbs` accepted as an ivar name, plus Ruby special globals such as
  `$0`, `$1`, `$-w`, `$~`), instance/singleton/module-function methods (`def`,
  `def self.`, `def self?.`), quoted/operator/setter method names (including
  `<=>`, `===`, `=~`, `!~`, `[]`, `[]=`, `+@`, `-@`, and single-backtick
  operator names; backtick-quoted method names follow pinned RBS `tQIDENT`
  shape and reject a leading space, colon, or NUL), `public`/`private`
  modifiers and visibility members, `attr_reader`/`attr_writer`/
  `attr_accessor` including singleton attributes and ivar naming/omission,
  `include`/`extend`/`prepend`,
  and `alias` members (including matching `self.` targets; interfaces reject
  self aliases). Variable/visibility members reject attached annotations.
- Declarations/directives: class/module/interface/type alias/constant/global
  declarations (including nested declarations inside classes/modules),
  class/module alias declarations, `module : SelfTypes` constraints (singleton
  types reject type arguments), generic parameters (`[A-Z]` type-variable
  names) with `unchecked`, `in`/`out` variance, upper/lower bounds and
  defaults, `use` directives (aliases and `::*` wildcards; alias kinds must
  match imported namespaces/classes/interfaces/aliases and trailing commas are
  rejected), line comments
  (terminated only by LF/CRLF; standalone CR stays inside comments), and `%a`
  annotations in all five delimiters.
- Encoding: shared UTF-8/US-ASCII contract from F09/D17: optional UTF-8 BOM is
  preserved/lossless and excluded from line-1 columns, LF/CRLF line terminators
  and standalone CR whitespace are preserved losslessly, invalid UTF-8 emits
  shared `syntax/invalid-utf8` (provider `syntax`) with no speculative RBS
  parse; `\uXXXX` string escapes follow UTF-8 semantics. Raw NUL in quoted
  literals is rejected as invalid literal; quoted literals may span lines per
  pinned RBS lexical rules.
- Local validation: malformed/duplicate/empty generic parameters, method
  generic defaults/variance, default ordering, invalid type arguments, invalid
  superclass/module-self/mixin/interface member categories, invalid class
  alias/singleton/constant/global names, non-ASCII-leading class/interface/
  alias names, module-function visibility modifiers, visibility member same-line
  misuse, and malformed annotations/declarations produce `rbs/*` errors.
  Separator colons follow pinned RBS tokenization (`:word`/`:operator` is a
  symbol and needs spacing when used as a separator). Pinned RBS lexer keywords
  (`@rbs`, `skip`, `return`, etc.) remain lexically reserved as in RBS 4.4.1
  `src/lexer.re`; matching the pinned parser, `skip`/`return` are still valid
  type-alias declaration/reference/`use`-import names. Unbracketed generic
  parameter fragments reject trailing commas. Cross-file namespace/type resolution
  and layer conflicts belong to F15.

## Parser API

```go
res, err := rbsparser.Parse(ctx, src, rbsparser.Options{Path: "sig/app.rbs"})
// Fragments for inline RBS:
tres, _ := rbsparser.ParseType(ctx, []byte("Hash[Symbol, String?]"), opts)
mres, _ := rbsparser.ParseMethodType(ctx, []byte("(Integer) -> String"), opts)
mlist, _ := rbsparser.ParseMethodTypes(ctx, []byte("(Integer) -> String | ..."), opts)
dres, _ := rbsparser.ParseDeclarations(ctx, embeddedRBS, opts)
pres, _ := rbsparser.ParseTypeParams(ctx, []byte("out T < Bound = untyped"), opts)
ures, _ := rbsparser.ParseUseClauses(ctx, []byte("Foo::Bar, Foo::Baz as Baz"), opts)
```

`Options` supports per-call limits/options, fragment source mapping, and
explicit fragment type contexts:
`ParentSource` + `BaseOffset` map fragment spans and diagnostic ranges into the
owning file (used by inline extraction for exact comment ranges); `TypeContext`
overrides contextual base-type allowances for `ParseType` fragments (nil uses
the pinned restricted default for standalone types and method contexts for
method-type fragments), and `TypeArgsContext` overrides the direct type-argument
context for `parse_instance_type`-style targets such as superclass/inherits
expressions. Results are
immutable and include owned source bytes/hash, lossless `Tree`/`Tokens`,
normalized `Program` semantic node tree, `Diagnostics`, `FullyParsed`,
`CanFormat`, `LimitExceeded()`, `Range(span)`, `TokenAt`, `Comments`,
typed `File`/`Declarations`, fragment `Type`/`MethodType`/`TypeParams`, and
deterministic `SerializeJSON(pretty)`/`SerializeJSONOptions`.

`FullyParsed`/`CanFormat` are true only when there are no `rbs` error
diagnostics, no error/missing nodes/tokens, and no limit exceedance. Empty
fragment requests (`ParseType`/`ParseMethodType`/type-parameter fragments)
produce diagnostics rather than success with nil models. Partial recovery trees
remain byte-lossless via `Tree.Reconstruct()`. Serializer snapshots include
flags (`fullyParsed`, `canFormat`, `limitExceeded`, content hash), lossless
CST/tokens, normalized semantic tree, diagnostics, and typed
file/declaration/type/method-type/type-parameter models. Error nodes are
attached to the deepest containing semantic node so `NodeAt` can reach them.
Annotations are contained within their declaration/member spans; recovered
spans are always ordered (`Start <= End`).

## Diagnostics

Provider `rbs` rules are fixed, non-configurable error diagnostics added to
`internal/metadata/overlays/rules.json`, the embedded 7.25 metadata pack, and
the generated RBS diagnostic schema:

- `rbs/unexpected-token`
- `rbs/expected-token`
- `rbs/unterminated-construct`
- `rbs/invalid-literal`
- `rbs/limit-exceeded`
- `rbs/invalid-inline-annotation`
- `rbs/invalid-inline-directive`

All ranges use shared `diag.Range` 1-based code-point positions/physical byte
offsets and are normalized/sorted/deduped; messages are concise/deterministic/
sanitized without source dumps. Invalid UTF-8 stays provider `syntax` with
`syntax/invalid-utf8`. F04's non-configurable rule rejection is generalized so
provider `rbs` rules (like `syntax/*`) are rejected from `[lint.rules]` with a
provider-appropriate message while remaining available to CLI filter/SARIF
metadata. F13 emits no fixes and does not add `types/*` rules (F15).

## Limits and cancellation

Defaults match Milestone 1: `MaxInputBytes` 16 MiB, `MaxNestingDepth` 256,
`MaxTokens` 1,000,000, `MaxDiagnostics` 100, `MaxErrors` 100; overridable per
call with no globals/config keys. Input/token/nesting/type-chain/diagnostic/
error caps return a non-nil byte-reconstructible partial result with exactly
one `rbs/limit-exceeded` diagnostic, `LimitExceeded()==true`, and
`FullyParsed=false` (diagnostics are bounded and never silently truncated
without the limit code). Chained `?`/`|`/`&` type operators count toward depth
and stop at `MaxNestingDepth` to prevent quadratic AST/CST depth/memory cost.
Nested declarations count toward `MaxNestingDepth`. Context cancellation is
checked in lexer/parser/type/parameter/declaration/tree-building loops and
returns the context error promptly; there is no
wall-clock timeout, streaming mode, or incremental/cache API.

## Fixtures, conformance, goldens, fuzz, and benchmarks

- `testdata/fixtures/f13/` contains original synthetic MIT RBS/inline fixtures,
  flat `manifest.yaml` (all files manifested/validated by `internal/fixtures`),
  and manifested `corpus.json` expectations/feature tags. Every fixture is
  verified offline by `internal/rbsconformance`:
  - accepted fixtures must parse/extract with no diagnostics and
    `FullyParsed=true`;
  - rejected fixtures must produce expected provider/code diagnostics and
    `FullyParsed=false`;
  - required dialect/RBS features must each be covered by at least one fixture.
  `go run ./cmd/zilant-tool rbs-coverage [--check]` writes/verifies the
  deterministic coverage report at `docs/research/f13/coverage.json`. Policy
  verification (`zilant-tool verify-policy`) also runs the F13 corpus,
  expectations, manifest/license checks, and coverage drift check.
- The corpus expectations record exact outcome classes
  (`accepted`/`inline`/`rejected`/`recovery`), enabled state, required
  declaration/member names, diagnostic provider/code/severity and full ranges,
  and are
  cross-checked against manifest kinds/catalog/range invariants; tampering a
  fixture (for example emptying an inline file or changing diagnostics) fails
  verification.
- Parser goldens live under `testdata/goldens/rbs/` using the generated
  deterministic serializer. Update intentionally with:
  `UPDATE_GOLDENS=1 go test ./internal/rbsparser -run TestParserGoldens`.
  Normal test/CI runs never update goldens.
- Fuzz targets: `FuzzRBSParse` (`internal/rbsparser`) and `FuzzRBSInline`
  (`internal/inlinerbs`) with seeded invariants (lossless reconstruction, no
  panic/hang, bounded normalized diagnostics valid ranges/catalog codes,
  deterministic output, source immutability). Existing `zilant-tool
  fuzz-smoke`/CI discovers and runs them; no Ruby/Prism/SDK/network is used.
- Benchmarks: `BenchmarkRBSParse1000Line`, `BenchmarkRBSParseLargeFlat`,
  `BenchmarkRBSParseMalformedRecovery`, and `BenchmarkRBSInlineExtract` use
  deterministic synthetic MIT fixtures with `ReportAllocs` and run in
  `bench-smoke`. Initial RBS/inline benchmark entries are committed as
  provisional (`runnerClass: local-dev-linux-amd64`, commit `a1da2de`, Go
  1.27.5, Linux amd64, 5 samples) so they do not gate CI until promoted to the
  shared `github-actions-linux-amd64` runner policy; the baseline contract test
  enforces that local-dev entries remain provisional and official-runner entries
  are non-provisional. Combined lint/type-check performance envelopes and
  baseline validation are finalized in F15.

## Maintainer differential workflow

Required CI/tests consume committed fixtures only and never require Ruby,
Prism, the RBS gem, upstream source trees, network, or an SDK. A maintainer may
optionally compare pinned upstream `ruby/rbs`/`rbs-inline` accept/reject and
feature behavior in an external workspace using the pinned revisions/hashes in
`docs/research/f13/source-manifest.yaml`; this is advisory and must not be
required by CI or used to copy upstream tests/source into the repository. Any
intentional behavior distinction is documented in `docs/inline-rbs-v1.md` or
this file with fixture coverage.

## Consumer hooks for F14/F15

- F14 signature packs are validated by the F13 RBS parser and consume the typed
  `Declaration`/`Member`/`Type`/`MethodType` model and diagnostics.
- F15 consumes F13 declaration models and `inlinerbs.Result` directly for
  immutable per-scope type environment construction; it owns cross-file
  resolution (`rbs/unknown-name`, `rbs/duplicate-declaration`,
  `rbs/conflicting-declaration`), provider `types` diagnostics,
  `[rbs] type-diagnostics` severity gating, and CLI lint/fmt wiring.
- F13 does not wire CLI `.rbs`/inline analysis or formatter behavior (F15), and
  does not implement signature packs/core profile/joins (F14).
