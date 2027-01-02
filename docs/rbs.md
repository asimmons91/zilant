# RBS Parser, Inline RBS v1, Core Profile, Signature Packs, and Type Checking (F13–F15)

F13 provides Zilant's pure-Go RBS 4.4.1 parser and Zilant Inline RBS v1
extraction. F14 adds the versioned `mruby-core-profile` inventory, typed
metadata `rbs` section, curated/embedded RBS signature packs, canonical
metadata joins, deterministic coverage report, and maintainer-only extraction/
generation/check/probe-reconciliation tooling. It is static-only: no Ruby/Prism/RBS-gem/C-extension/SDK/engine/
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

## Core profile, signature packs, and metadata joins (F14)

F14 is static-only data and maintainer tooling: the shipped binary never scans
the SDK/upstream/reference trees, reads external signature packs, accesses the
network, or executes project/engine/Ruby code. Runtime authorities are the
embedded typed metadata pack and embedded signature pack files described here.

### Typed metadata `rbs` schema version 1

The F05 placeholder maps were replaced with strongly typed additive schema-v1
structs (`metadata.RBSCatalog`), keeping `metadataSchemaVersion: 1`:

- `inlineRbs`: enabled-by-default `zilant-inline-rbs-v1` identity/version,
  RBS 4.4.1 base language/spec links, sources, fixed provider-`rbs`
  diagnostic-code list (cross-checked against metadata rules), and provenance.
- `coreProfile`: `mruby-core-profile` identity/schema version, engine
  profile/release linkage, mRuby version/commit, upstream archive/source-tree
  and patched-tree SHA-256 pins/file count, ordered DragonRuby patch series,
  inventory groups by kind (`class`, `module`, `constant`, `instance-method`,
  `singleton-method`, `module-function`), per-entity availability
  (`available`/`absent`/`uncertain`), aliases, patch refs, evidence/provenance
  (`source`, `presym`, `mrbgem`, `gem`, `patch`, `reference-build`,
  `oss-runtime`, `absence`, `review`), reviewer, notes, exact `patchChanged`
  list, and deterministic coverage summary.
- `signaturePacks`: pack ID/version/schema/parser pins, engine profile/release,
  capabilities, ordered `core`/`dragonruby` layers with ordered source files
  and SHA-256 hashes, canonical layer/combined hashes, full declaration/member
  index (ID/kind/owner/status/aliases), layer and aggregate counts, embedded
  asset reference under `internal/rbssigs/packs/...`, BSD-2-Clause/MIT
  attribution, provenance, and reviewer.
- `joins`: API owner joins and source/target rows connecting metadata API
  entities and core-profile entities to signature declarations/members,
  including explicit availability, `signed`/`untyped`/`deferred` status,
  required rationale for untyped/deferred, provenance/reviewer, and
  deterministic coverage counts by source kind.

Validation rejects unknown fields (strict JSON), duplicate/mismatched IDs or
aliases, invalid kinds/statuses/evidence, available entities without positive
evidence, absent/uncertain entries without absence evidence/notes, dangling
patch/pack/profile/entity/signature/join references, conflicting layer hashes,
orphan or CRuby-only/unavailable declarations, status contradictions between
joins and declarations, missing API/core joins, duplicate targets, coverage
drift, and missing BSD-2-Clause/MIT attribution. Canonical output is normalized
and byte-deterministic (sorted IDs/collections, no timestamps/host paths).

### `mruby-core-profile` inventory and availability truthfulness

The committed `dragonruby-7.25` profile is derived from the pinned upstream
`mruby/mruby` `3.0.0` commit
`0f45836b5954accf508f333f932741b925214471` plus the ten ordered DragonRuby 7.25
patches, verified by hash and reconstructed-tree digest
`bbfdbbe623532d022afcca8d7834393d6081c679ad15765f10e3d1a02ee422a0` (454 files).
No upstream source, patch content, or SDK content is committed.

- Core `src/*.c`/`mrblib/*.rb` definitions are `available` with source
  file/line provenance and patch sensitivity when a touching patch is recorded.
- Upstream default-gembox gem definitions are included for discovery but marked
  `uncertain` with explicit notes/mrbgem provenance; upstream gembox membership
  is not proof of DragonRuby's unshipped build configuration.
- `Data` is explicitly `absent` with absence evidence/notes from pinned facts
  (no Ruby-level `Data` class/gem/patch addition). `Struct` remains `uncertain`
  until confirmed via reviewed reference-build/curated evidence; neither is
  emitted in available signature layers.
- Core entities with patch refs are listed exactly in `patchChanged` and the
  coverage report; future DragonRuby/mRuby profiles add reviewed profile/pack
  data rather than mutating existing profiles or hardcoding availability in
  shipped code.

### Embedded signature packs and immutable loader

Canonical source files and strict JSON manifests live under
`internal/rbssigs/packs/<profileId>/` (`manifest.json`, `core/core.rbs`,
`dragonruby/dragonruby.rbs`) and are embedded with `go:embed`. Layer source
files are UTF-8/LF RBS validated by the F13 parser at generation and load time;
every core `available` class/module has a declaration and every available
method/constant is signed or explicitly `untyped`/deferred with rationale. The
DragonRuby layer has owner declarations plus conservative `(?) -> untyped`
signatures for generated structural API entities and reviewed signatures for
curated entities (arity pinned only where contract evidence exists; no invented
parameter/return types). No CRuby 4.1-only or absent/uncertain APIs appear in
available layers.

`internal/rbssigs` exposes immutable, concurrency-safe read APIs:
`Default()`/`Load(profileID)`/`LoadEmbedded()`, `ProfileView` accessors
(`CoreProfile`, `SignaturePack`, `Joins`, `Layers`, `Layer`,
`Declaration`, `CoreEntity`, `CoreEntities`), and `LayerView` accessors
(`SourceFiles`, `Declarations`, `File`, `Files`, `ParsedResults`, counts).
Returned metadata/source bytes are deep copies; embedded data is loaded once and
never shared mutably. Unknown profiles or corrupted/mismatched packs fail with
clear errors; there is no filesystem/env/config override, network, disk read,
or external pack loading, and the total pack size is capped at 2 MiB.

F17 curation keeps F14 available signature/join layers unchanged and records
mRuby absence evidence separately under `metadata.Curation.AbsenceJoins`
(`Data` absent with provenance; no broader CRuby stdlib absence candidates were
evidenced). `Registry.RBSCoreAvailability` returns the preserved
`available`/`absent`/`uncertain` status plus absence-join evidence; uncertain
and available entities are never promoted to absent and absent entries are
never added to available signature layers. See [docs/metadata.md](metadata.md)
for F17 query/gating details and `docs/metadata-coverage.json` for absence-join
coverage counts.

### Canonical IDs, aliases, joins, and coverage

- Class/module/constant IDs use canonical qualified names; instance methods use
  `Owner#method`, singleton methods `Owner.method`, and module-function dual
  methods use canonical `Owner#method` with singleton alias `Owner.method`.
  Ruby aliases and class reopening normalize to canonical targets/aliases
  rather than duplicate entities; collisions/dangling refs fail validation.
- Metadata API owner IDs derive reviewed class/module declarations and owner
  joins; every API entity has exactly one join row with target layer/declaration
  or member and `signed`/`untyped`/`deferred` status plus rationale/provenance.
- Bundled layers are `core` then `dragonruby`; core declarations must be backed
  by available core entities, and DragonRuby declarations must be backed by
  owner/API joins (no orphan or CRuby-only declarations).
- `docs/rbs-coverage.json` is the deterministic versioned (schema version 1)
  machine-readable report: profile/mRuby/patch/tree hashes, availability and
  by-kind counts, uncertain/absent IDs, patch-changed APIs, declaration/signature
  counts by layer, join coverage by source kind, pack byte sizes/file hashes/
  combined hashes/attribution, excluded CRuby/unavailable policy notes, and
  provenance. It contains no timestamps or host paths.

### Curation/overlay workflow and refresh lifecycle

Curated owner-kind, availability, and signature overlays live in
`internal/rbssigs/overlays/<profileId>.json` (strict JSON; unknown fields
rejected; signature/owner/entity references validated). Generated curated source
is compiled into `internal/rbssigs/packs/<profileId>/`,
`internal/metadata/overlays/rbs.json`, `docs/rbs-coverage.json`, and the
embedded metadata pack. No runtime mutation or shadowing is allowed; reviewed
overlays/rationales are the only way to change availability or signatures.
Refreshes for a new engine/mRuby profile are additive reviewed PRs: verify pins,
reconstruct/extract, review data/joins/signatures/attribution, run `--write`,
and commit the regenerated deterministic artifacts.

### Maintainer-only runbook

Required CI/tests never require Ruby, upstream source, network, or an SDK; they
run offline embedded validation (`zilant-tool rbs-packs --check`) and fixture
tests only. Maintainers with a local licensed SDK (read-only) and network
access for the pinned upstream archive may run:

```sh
go run ./cmd/zilant-tool rbs-profile --sdk "$ZILANT_DRAGONRUBY_PATH" \
  --workdir /tmp/zilant-f14-reference --check
go run ./cmd/zilant-tool rbs-profile --sdk "$ZILANT_DRAGONRUBY_PATH" \
  --workdir /tmp/zilant-f14-reference --write
go run ./cmd/zilant-tool rbs-profile cleanup \
  --sdk "$ZILANT_DRAGONRUBY_PATH" --workdir /tmp/zilant-f14-reference
go run ./cmd/zilant-tool rbs-packs --check
```

- `rbs-profile` verifies original SDK patch hashes/order, fetches/verifies the
  pinned upstream archive/tree, applies normalized copies only in the external
  workdir, checks the patched tree digest, and statically extracts the profile.
  Default mode is check-only (`--check` also checks regenerated metadata pack
  drift); only explicit `--write` updates reviewed profile/pack/overlay/report
  files and regenerates the metadata pack. `--workdir` must be outside the repo
  and SDK; no auto-commit/push/upload/network runtime calls exist.
- `--reference-build` optionally runs the documented upstream mRuby build
  prerequisites (Ruby + rake, C toolchain, Git) in an isolated external build
  tree, verifies the build produces `mruby`, and runs a guarded enumeration
  script with that built upstream reference binary to write a sanitized
  external-workspace `reference-enumeration.json` (derived module/method IDs and
  counts only); missing prerequisites return an actionable error and are never
  required by CI or static extraction. Enumeration results are advisory and
  do not silently change committed availability.
- Optional engine probes are maintainer-controlled/approved and never run by
  Zilant or required CI. A sanitized derived probe JSON (`schemaVersion: 1`,
  `profileId`, `probeKind`, `reviewer`, and `id`/`status` entity pairs only) can
  be compared against committed facts with:

```sh
go run ./cmd/zilant-tool rbs-profile reconcile --probe probe.json --out reconciliation.json
```

  The output is advisory only (`advisory: true`, matched/differences/unknown
  entities); it never writes profile/runtime data. Reviewed changes go through
  overlays and `rbs-profile --write` so availability remains source-grounded.
- `zilant-tool rbs-packs --check` verifies embedded pack/manifest/source hashes,
  F13 parsing, declaration index/coverage consistency, overlay sync, and
  `docs/rbs-coverage.json` drift offline; `zilant-tool verify`,
  `verify-policy`, and required CI run it with no SDK/network/Ruby.

### F15 consumption interface

F15 (type environment/checker) consumes `internal/rbssigs` and `internal/metadata`
read APIs only: available core/API entities, immutable profile/signature/join
views, parsed F13 declarations, and pack hashes/statuses. It never re-extracts
from source, inspects the SDK, or invents missing signatures. Type inference,
compatibility checking, cross-file environment merging, `types/*` diagnostics,
CLI `.rbs`/inline wiring, and formatter behavior remain F15 scope; F14 emits no
lint rules, type diagnostics, fixes, LSP features, or formatter transformations.


## Type environment, conservative checker, and CLI integration (F15)

### Type model and compatibility (`internal/rbstypes`)

The pure-Go immutable type model covers RBS class/interface/alias/variable/
singleton/literal/union/intersection/optional/tuple/record/proc types, base
`self`/`instance`/`class`/`void`/`untyped`/`top`/`bot`/`bool`/`boolish`/`nil`,
method/block parameter kinds, and deterministic bounded rendering. Compatibility
is conservative: `untyped`/unknown inputs never produce a diagnostic; `top`
accepts all values; `bot` is assignable to all; `void` skips value checks;
optional/nil/union/intersection rules follow F15-R2 (including normalization of
`T | nil` against `T?`); named/generic type aliases are expanded through the
environment with cycle guards and argument substitution, and recursive aliases
are diagnosed as `rbs/conflicting-declaration` and fall back to conservative
unknown; generic/tuple/record/proc types are checked only when fully resolved
(otherwise unknown-compatible). Known primitive classes use a small built-in
relation (Integer/Float to Numeric, all classes to Object, distinct primitives
disjoint) and declared project class superclass/mixin ancestry resolves nominal
compatibility. Unresolved ancestry or alias expansion returns unknown-compatible
rather than a type error. `internal/rbstypes` has exhaustive type-kind/
compatibility table, alias-cycle, deep-render-bound, and determinism tests.

### Immutable per-scope environment (`internal/typecheck`)

`typecheck.Build(ctx, Options)` builds one immutable environment per invocation
from F14 `internal/rbssigs` core/DragonRuby layers (available declarations
only), project `.rbs` files parsed by F13, inline annotations extracted by F13
from all in-scope Ruby files, and syntactic Ruby class/module/def/attr/mixin
fallback declarations from M1 ASTs. Precedence is core < DragonRuby < project
`.rbs` < inline annotations; syntactic Ruby fallback is lowest-precedence and
never overrides project/inline signatures. Reopened classes/modules aggregate;
same-layer duplicate type aliases/constants emit `rbs/duplicate-declaration`;
conflicting same-layer signatures/superclasses/kind/type-parameter/module-self/
alias definitions emit `rbs/conflicting-declaration` and make the affected
signature conservative unknown; cross-layer user overrides are silent. Method
aliases (RBS aliases and static Ruby `alias`/`alias_method` calls) resolve in a
deterministic second pass after all declarations/members merge; `overload
inherit` (`| ...`) combines with inherited overloads conservatively as unknown
when not identical; singleton attributes register singleton methods.
`use` directives detect duplicate/conflicting aliases and unresolved targets
(`rbs/duplicate-declaration`/`rbs/conflicting-declaration`/`rbs/unknown-name`);
wildcard imports that ambiguously match multiple namespaces emit
`rbs/conflicting-declaration` rather than silently picking one. Type references
resolve lexically through enclosing namespaces before global scope/`use`
imports, and superclass references canonicalize through the same resolution;
unknown user type references (including superclasses and class/module alias
targets) emit `rbs/unknown-name` after resolution. Method lookup follows Ruby
ordering: prepended modules (last prepended first), class methods, included
modules (last included first), then superclass; singleton lookup checks class
singleton methods, extended modules (last extended first), then superclass.
Mixin targets, superclasses, and class-alias targets are canonicalized through
the same lexical/`use` resolution (class aliases follow to concrete classes),
and `module_function` declarations resolve for both instance and singleton
lookups. Type references are canonicalized through lexical/`use`/alias
resolution before storage and same-layer conflict comparison (with generic
parameter alpha-normalization); plain Ruby runtime superclass/mixin constants
remain unknown without `rbs/unknown-name`, while annotated/embedded RBS type
references are checked. Instance and singleton/class ivars (`@x` vs `self.@x`)
are stored and looked up separately based on method/class context. Malformed
Ruby declarations/error subtrees are excluded from syntactic and inline
environment contributions while valid siblings remain. Conditional Data/Struct
inline declarations are included only when the resolved F14 profile marks the
feature available (otherwise preserved but not semantically added).
Type-parameter variance (`in`/`out`/invariant) is honored by generic
compatibility, receiver class type arguments substitute into method signatures,
and declared/known generic arity mismatches emit provider-`rbs`
`rbs/conflicting-declaration` diagnostics. Limits default to 4,096 files /
64 MiB / 200,000 declarations / nesting depth 64 and emit `rbs/limit-exceeded`
on cap exceedance with a deterministic partial environment; capped
environments skip cross-file resolution diagnostics and emit no checker type
false positives. Cancellation is checked throughout loading/merging/resolution/
cycle detection/Ruby projection and returns context errors; method aliases
resolve through a linear worklist. Coverage records per-layer/kind counts,
profile availability counts, scope/profile/pack metadata, sorted per-source
path/layer/role/byte/SHA-256 provenance, and a deterministic environment
fingerprint validated from the corpus by `verify-policy`.
`Environment` exposes immutable copy-on-read lookup/ancestry/generic/coverage/
diagnostic APIs and is safe for concurrent readers.

### Conservative local inference/checking matrix

The checker operates per declaration/block over M1 parser results and checks only
provable incompatibilities when both expected and actual types are fully known:

- literals infer `Integer`/`Float`/`Symbol`/`String`/`bool`/`nil` when classes
  are available; strings/heredocs/percent/regexp remain opaque (no inner
  interpolation checking); `%w`/`%W` infer `Array[String]`, `%i`/`%I` infer
  `Array[Symbol]`, `%s` infers `Symbol`, and `%r` infers `Regexp` when
  available; base-prefixed integers (`0x`/`0b`/`0o`/`0d`) are `Integer`, not
  float; arrays/hashes/ranges infer untyped element containers while still
  traversing nested expressions; character is String.
- locals infer assignments and widen branch/loop joins conservatively to unknown
  when types differ; declared parameters/ivars/constants/globals are checked on
  assignment (`types/assignment-type-mismatch`); unannotated methods remain
  untyped/unknown.
- known receivers/methods resolve through environment ancestry/mixins; an
  explicit singleton `self.new` signature takes precedence over `initialize`
  fallback; overloaded/ambiguous/untyped signatures skip argument/arity checks
  while preserving known return types; splat/double-splat/dynamic calls are
  unknown; argument/arity mismatches emit `types/argument-type-mismatch`;
  operators lower to method calls when a signature exists (including unary `~`,
  which never assumes boolean); `||`/`&&` use truthiness-aware simplification
  so known falsy/truthy operands do not create spurious unions.
- blocks/lambdas use expected block parameter/return signatures when known
  (`types/block-type-mismatch` on known block/yield mismatch); nested closures
  reset the outer block return expectation; block/lambda parameters shadow
  outer locals and enclosing declared parameters (including in block
  rescue/else/ensure clauses); unknown blocks skip strict arity/type
  assumptions; standalone blocks/lambdas, `super(...)` arguments, and blocks on
  unknown receivers are still traversed. Keyword arguments passed to methods
  without keyword parameters skip arity/type checks (Ruby positional-hash
  ambiguity).
- returns check explicit `return` and implicit final body values against known
  non-void/untyped declared return types (`types/return-type-mismatch`);
  explicit `return` inside a block checks the enclosing method return while
  `return` inside a lambda exits only the lambda and is not checked against the
  enclosing method; method/class/module/lambda rescue/else/ensure clauses are
  traversed and rescue/else result values join implicit return checks while
  `ensure` bodies are checked but excluded from result-value joins; class/module
  bodies use fresh local scopes; explicit `def Receiver.method` constant
  receivers determine ownership/self type (dynamic receivers remain unknown);
  control flow/`if`-`else`/`case`/loops/`begin`-`rescue` bodies are traversed
  and join conservatively; no exhaustiveness/condition-type errors.
- nested assignment mismatches return unknown to avoid cascading duplicate
  call-argument diagnostics for the same root cause.
- `send`/`public_send`/`method_missing`/`define_method`/`eval`/`class_eval`/
  `instance_eval`/`const_get`/reflection and unresolved constants/ivars/globals
  are unknown and never type-error; malformed/partial files emit no checker
  diagnostics.

### Diagnostics, config, CLI, and formatter

F15 adds fixed provider-`rbs` environment diagnostics (`rbs/unknown-name`,
`rbs/duplicate-declaration`, `rbs/conflicting-declaration`) and provider-`types`
diagnostics (`types/argument-type-mismatch`, `types/return-type-mismatch`,
`types/assignment-type-mismatch`, `types/block-type-mismatch`). `[rbs]
type-diagnostics` (`off|error|warning|info|hint`, default `off`) enables and maps
all `types/*` severities; provider-`rbs` diagnostics stay fixed errors
independent of config/presets/directives. Non-lint rules (`rbs/*`, `types/*`,
`syntax/*`) are rejected from `[lint.rules]` with provider-specific messages.

CLI lint default analyzer parses `.rbs` files with F13 always and reports
provider-`rbs` parser diagnostics; Ruby targets always parse M1 and extract
inline RBS diagnostics (unless `# rbs_inline: disabled`). When type diagnostics
are enabled, it builds one environment per scope/config context, reports scope
environment diagnostics once with canonical display paths, and runs the
checker on target Ruby files through existing providers/rules/excludes/fail-on/
text/JSON/SARIF/exit flows. No new commands/flags/JSON schema versions; `.rbs`
targets are not checked as Ruby bodies; stdin uses its virtual path/scope/config.
Formatter `.rbs` handling validates shared UTF-8 and F13 parse; valid `.rbs` is
byte-preserving passthrough (BOM/CRLF preserved, no mtime churn when unchanged),
malformed/error `.rbs` refuses with diagnostics on stderr, no writes, exit `1`
for in-place/stdin/check/diff; malformed inline annotations in Ruby never refuse
Ruby formatting and formatter behavior remains independent of config/filters.

Doctor reports the bundled inline dialect/core profile availability/signature
pack hash/counts and effective per-scope `[rbs] paths`/`type-diagnostics` values
and sources. Fixtures/corpus live under `testdata/fixtures/f15/` with 20 synthetic MIT
fixtures (6 accepted covering dynamic/Data-Struct/control-flow/blocks/generics/
alias/use/inline-constant/available-uncertain/BOM-CRLF/unknown-runtime-superclass
and mixin/operator fallback zero-false-positive cases; 14 diagnostic fixtures
covering every F15 diagnostic plus malformed RBS/inline recovery, invalid
UTF-8, alias cycles, and exact expected counts/ranges); regression tests cover
limits, configured and absolute paths, stdin, multi-target explicit `.rbs`
scopes, alias cycles, embedded declarations, overload inheritance, shadowing,
lexical namespaces/constants, mixin ordering/canonicalization, instance vs
singleton ivars, module functions, generic receiver substitution, explicit
return deflection, untyped parameters, cancellation (`fmt` included), and
`--fix` scope-diagnostic retention; `docs/research/f15/coverage.json` is
validated against the corpus by `verify-policy` and can be regenerated/checked
with `zilant-tool f15-coverage [--check]`; `FuzzTypeCheck` runs seed/generated parser+inline+
environment/RBS/checker inputs with determinism/cancellation/code/range
invariants; benchmarks cover 1000-line environment build, type check, and full
CLI lint with type diagnostics (provisional local-dev entries in
`benchmarks/baselines.json`; measured ~21 ms build / ~1.9 ms check / ~27 ms
combined CLI lint, well under the DESIGN §1.8 150 ms target).

## F19 semantic index consumer note

`internal/index` consumes F13 RBS/inline extraction/declaration spans and F14
embedded profile/signature joins to materialize project `.rbs`, inline RBS, and
available-only bundled profile declarations with canonical IDs, exact
locations/ranges, and provenance. Inline extraction maps declarations to Ruby
spans; absent/uncertain/unavailable profile declarations are excluded from
definitive declarations while remaining queryable through availability joins
(`RBSJoin`, `CoreAvailabilityJoin`). See [index.md](index.md) for canonical ID,
status, join, and query contracts.
