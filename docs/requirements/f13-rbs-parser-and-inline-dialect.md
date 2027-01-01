# F13 — RBS 4.4.1 Parser and Zilant Inline RBS v1

- **Status:** Approved (user sign-off 2026-12-31; Milestone 2 planning
  decisions M2-D1–M2-D22 recorded in
  `docs/requirements/milestone-2-decisions.md`)
- **Milestone:** 2 — RBS, mRuby core profile, and conservative type checking
- **Type:** Language/parser foundation (dedicated RBS 4.4.1 schema/lexer/parser/
  trees/serializer/diagnostics, Zilant Inline RBS v1 standalone specification and
  extraction, RBS/inline conformance/fuzz/golden/benchmark gates)
- **Design references:** `docs/DESIGN.md` §§1.8, 3.4, 3.5, 3.7, 5.3, 6.4,
  7.6–7.7
- **Inputs:** Milestone 2 planning decisions M2-D1–M2-D22
  (`docs/requirements/milestone-2-decisions.md`); pinned facts in
  `docs/research/f13/rbs-and-inline-facts.md` and `source-manifest.yaml`;
  F01 `08-rbs-and-types.md` decisions F01-RBS-05..11; F04 `[rbs]` config
  contract; F05 metadata schema/overlay/rule contracts; F08 profile/provenance
  and fixture policy; F09–F12 lexer/parser/tree/comment/encoding/diagnostic/
  quality-gate contracts
- **Consumers:** F14 (curated signatures/pack validation consume RBS parsing/
  declaration model), F15 (type environment/inference/checker/CLI consume RBS
  AST/declaration model, inline extraction, and `rbs` diagnostics), F03/F04/F05
  (provider/rule/filter/config integration), F27+ (future lint rules),
  F20+ (future LSP features), formatter passthrough/refusal (wired in F15)

## 1. Purpose

Define and implement Zilant’s pure-Go **RBS 4.4.1 parser** and **Zilant Inline
RBS v1** extraction subsystem: strict JSON syntax schema/generated types,
lossless tokens/CST plus normalized RBS AST, full RBS 4.4.1 grammar coverage,
deterministic recovery/limits/cancellation, provider-`rbs` diagnostics and
metadata rules, deterministic versioned JSON serialization/goldens, fuzz and
benchmark suites, and the standalone, versioned `docs/inline-rbs-v1.md` dialect
specification with extraction of inline annotations from M1 Ruby AST/comments.

F13 owns RBS/inline syntax, parsing, local structural checks, and inline
declaration extraction. It does **not** implement the cross-file type
environment, type inference/checker, CLI `.rbs`/inline analyzer wiring, or
`types` diagnostics (F15); the `mruby-core-profile`, curated/bundled signatures,
metadata joins, or signature pack generation (F14); lint rules/F27; formatter
transformations; load graph/semantic indexing; or LSP features. F13 never
executes Ruby, Prism, the RBS C extension/gem, DragonRuby, the SDK, or project
code.

## 2. Locked inputs and constraints

- **Scope and sequencing (M2-D1/M2-D2):** Milestone 2 is F13–F15 only. F13 is
  implemented first, followed by F14 and F15 in separate PRs. F13 provides
  parser/extraction APIs and metadata rule entries consumed by F14/F15.
- **Pinned language sources (M2-D3, F01-RBS-05/08/09, research/f13):** RBS
  grammar is pinned to **RBS 4.4.1** (`ruby/rbs` tag `v4.4.1`, commit
  `2a7370da4fbd9241a670a7f07d7b6cf626c05099`; archive/tree hashes and file pins
  in `docs/research/f13/source-manifest.yaml`). Upstream `docs/syntax.md`,
  `src/parser.c`/`src/lexer.re`, `schema/*.json`, and tests are reference facts
  only; Zilant owns its pure-Go implementation and does not ship, translate,
  copy, or depend on the Ruby/C sources. Legacy inline reference is
  `soutaro/rbs-inline` v0.14.0 (commit
  `67b34baa166c95f4cd67ee5df8b3ac7dc0f83d76`). Upstream drift is explicit and
  reviewed, never tracked automatically.
- **RBS 4.4.1 grammar coverage:** implement the full pinned RBS type/method/
  member/declaration language including class/interface/alias/generic types,
  singleton types, literal/string/symbol/integer/boolean types, unions/
  intersections/optionals, records/tuples, type variables, proc/block/self
  bindings, contextual bases, method types with required/optional/rest/keyword/
  keyword-rest/block parameters, overloads/`...`, method type parameters,
  visibility/attributes/mixins/ivars/cvars/aliases, class/module/interface/type
  alias/constant/global/class-alias/module-alias declarations, `module-self`,
  generic variance/bounds/defaults/`unchecked`, `use` directives, comments,
  annotations (`%a` all delimiters), and string escape rules. Upstream
  behavior differences discovered during implementation are resolved against
  pinned sources and recorded in a reviewed conformance delta fact sheet.
- **Zilant Inline RBS v1 dialect (M2-D4/M2-D5/M2-D6, F01-RBS-08):** official
  RBS 4.4.1 inline syntax is the base plus all F01-listed legacy `rbs-inline`
  v0.14.0 extensions: visibility/`module_function`, `class << self`,
  `alias_method`, `@rbs override`, `@rbs inherits`, `@rbs use`, generic type
  parameters and generic class/module annotations, annotated block declarations
  (`class_methods do`, etc.), `@rbs!` embedded RBS declarations, `%a{...}`-
  family arbitrary annotations, `self.@ivar` class-instance variables, file
  directives (`# rbs_inline: enabled|disabled`), and `Data.define`/`Struct.new`
  declaration forms. The dialect is a deliberate documented superset with no
  upstream-tool compatibility claim. Inline annotations are enabled by default;
  `# rbs_inline: disabled` opts out (F04 locked no config toggle).
- **Conditional Data/Struct (M2-D6):** parse and preserve `Data`/`Struct`
  declaration forms and attribute annotations unconditionally with feature tags
  and source spans. Do not emit semantic unsupported-feature errors in F13 and
  do not fabricate availability; F14/F15 gate environment inclusion on the
  resolved profile’s availability facts.
- **Encoding/positions (F09/D17):** all RBS and inline source handling uses the
  shared UTF-8 policy: optional leading UTF-8 BOM handled as trivia/positions,
  LF/CRLF preserved losslessly, invalid UTF-8 emits the existing shared
  `syntax/invalid-utf8` (provider `syntax`) at the first invalid byte with no
  speculative RBS/inline parse, UTF-8 `\uXXXX` string-type escapes follow
  UTF-8 semantics, and all ranges use shared `diag.Range` 1-based code-point/
  byte offsets. RBS has no file encoding directive and Zilant does not switch
  encodings/locales.
- **M1 parser/comment boundary (M2-D14):** inline extraction consumes M1 parser
  results/comments/AST plus additive helpers only if needed; M1 syntax schema/
  generated visitors/serializer/goldens/contracts must not regress or change
  incompatibly. M1 comment tokens remain raw/preserved; inline parsing never
  rewrites Ruby source or comments.
- **Diagnostics/provider contract (M2-D7):** RBS grammar/recovery, inline
  annotation/directive syntax and local structural errors use fixed,
  non-configurable provider `rbs`, registered in F05 metadata rules and
  supported by CLI filters/SARIF once CLI wiring lands. Inline directives and
  config never suppress `rbs` diagnostics. No fixes are emitted in M2.
- **Static-only/pure-Go/offline (F02, M2 constraints):** no new dependencies/
  vendoring/cgo/WASM/translated C/Ruby runtime/Prism/RBS gem; no runtime
  network/telemetry/execution; required CI/tests offline without SDK/Ruby/C;
  optional upstream differential runs are maintainer-only and never required
  CI.
- **Licensing/fixtures (M2-D13/M2-D20, F01-RBS-09):** elect BSD-2-Clause for
  RBS-derived materials (BSDL/copyright attribution) and MIT for
  `rbs-inline`; commit original synthetic MIT fixtures plus only minimal
  per-file verified-permissive upstream excerpts with revision/copyright/
  attribution in fixture manifests/NOTICE. Never commit full upstream
  `core/`, `stdlib/`, or test trees; no SDK content/samples.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| RBS syntax schema/generator | Strict JSON schema under `internal/rbssyntax/schema/{tokens,nodes,diagnostics}.json` for RBS tokens, trivia/comments, CST/AST nodes, error/missing nodes, and diagnostic descriptors; maintainer-only deterministic pure-Go generator (`cmd/zilant-rbs-syntax-gen --check`) emitting committed generated types/constants/visitors/serializer under `internal/rbssyntax`; tests/check integration |
| RBS parser/model | Dedicated `internal/rbsparser` pure-Go parser entrypoints for full RBS signatures and fragments (type, method type, declarations/embedded RBS), lossless token/CST view, normalized declaration/member/type/method-type AST views, source metadata, recovery, limits/cancellation, immutable result/API |
| RBS diagnostics + metadata | Coarse stable provider-`rbs` parser/inline diagnostic catalog, descriptors, metadata rule overlay/pack updates, shared diagnostic/range/message/dedup behavior; no configurable `[lint.rules]` entries and no fixes |
| Zilant Inline RBS v1 spec | Standalone `docs/inline-rbs-v1.md` defining versioned dialect, lexical/comment association, directives, annotation forms/tags, extraction/declaration mapping, precedence-facing annotations (`inherits`/`override`/`use`), generic/block/`@rbs!`/`%a`/Data/Struct semantics, error/unknown behavior, and intentional upstream differences |
| Inline extractor | `internal/inlinerbs` extraction consuming M1 Ruby parse results/comments/AST and RBS parser entrypoints; typed declaration/annotation/result model with exact Ruby/comment/RBS spans, feature tags, diagnostics, immutability, deterministic ordering, disabled/directive handling |
| Conformance fixtures/expectations | `testdata/fixtures/f13/` original MIT synthetic RBS/inline fixtures plus verified-permissive upstream excerpts with flat `manifest.yaml` and manifested JSON expectations/feature coverage; accepted/rejected/recovery/encoding/directive/extension/Data-Struct cases; NOTICE/manifest updates |
| Serializer/goldens/fuzz/benchmarks | Deterministic versioned JSON serializer/goldens under `testdata/goldens/rbs/` (explicit update mechanism); `FuzzRBSParse`/`FuzzRBSInline` invariants/seeds; RBS/inline benchmarks and committed baseline entries under existing benchmark policy |
| Documentation/tests | `docs/rbs.md` parser/API/diagnostic/limits/serializer/conformance/differential runbook; `docs/inline-rbs-v1.md`; `docs/diagnostics.md`/metadata/config docs updates; unit/integration/parity/race/perf/licensing tests |

## 4. Functional requirements

### F13-R1 Scope, ownership boundary, and package layering

- F13 owns: RBS schema/codegen, RBS lexer/parser/tree/AST/recovery/serializer,
  RBS parser diagnostic catalog/descriptors, Zilant Inline RBS v1 spec and
  extraction model/algorithms, inline diagnostics/directives, and F13
  conformance/fixture/fuzz/golden/benchmark tests and documentation.
- F13 does **not** own: cross-file/namespace type resolution, type aliases/
  classes/use merging across project layers, type compatibility/inference, or
  `types` diagnostics (F15); core profile extraction, signature packs, metadata
  joins, or availability decisions (F14); CLI lint/fmt default wiring (F15);
  lint rules including unavailable-API lint (F27); formatter transforms; LSP
  features; load graph/semantic indexing; engine/config/workspace discovery
  (F04–F07).
- Package direction: schema/generated RBS types (`internal/rbssyntax`) →
  RBS parser (`internal/rbsparser`) → inline extraction (`internal/inlinerbs`);
  F13 packages do not depend on CLI/config/workspace/metadata/type-checker
  packages; no build-time codegen or global mutable state. Maintainer generator/
  test-only serializer is not exposed as a new shipped CLI command. Exact
  package/schema field tables are reviewed in implementation PRs and gated by
  generator checks and conformance tests.
- **Acceptance:** boundary/interface tests/docs prove F14/F15 can consume RBS/
  inline models without duplicated parsing; no type-environment/checker/signature
  pack/CLI default behavior in F13; no M1 generated schema/golden/API regression.

### F13-R2 Strict RBS syntax schema, generator, and versioning

- Define strict JSON schema files for RBS token kinds (identifiers, literals,
  keywords/operators/punctuation, annotations, comments/trivia, EOF, error/
  missing tokens), node kinds (lossless CST and normalized declaration/member/
  type/method-type/parameter/ordering/annotation/comment/error nodes), and
  diagnostic descriptors (code/severity/title/summary/provenance). Schema
  validation rejects unknown fields, duplicate keys/names, collisions, invalid
  references, and nondeterministic ordering; schema versions are explicit.
- Provide a maintainer-only deterministic pure-Go generator (stdlib-only, no
  parser generator/no build-time codegen) producing committed generated Go
  token/node/diagnostic constants, typed AST/tree structs/accessors or maps,
  visitors/walkers (enter/leave), and deterministic serializer encoding/decoding
  hooks. `--check` verifies committed generated output is current; generated
  files are marked do-not-edit and covered by tests.
- RBS syntax schema/generated code is independent of M1 Ruby syntax schema
  (separate names/versions) and supports RBS declarations as shared semantic
  model for F14/F15, while preserving lossless token/CST detail.
- **Acceptance:** schema validation/name-collision/unknown-field/duplicate-key/
  deterministic-generation tests; `--check` is clean offline; generated files
  compile without cgo/new dependencies; schema/generator self-tests cover bad
  schemas and golden output.

### F13-R3 RBS lexer, lossless CST, normalized AST, and parser API

- Implement a pure-Go RBS lexer/parser for the full pinned grammar and context
  rules required by RBS 4.4.1: keywords/identifiers (including non-ASCII
  characters where allowed after ASCII kind-leading chars), namespaces/absolute
  names, literals/strings/symbols with escape rules, comments (`#` line
  comments; upstream comment forms per pinned syntax), annotation delimiters,
  punctuation/operators, and all declaration/member/type/method-type forms in
  F13 §2.
- Expose at least these parsing entrypoints with per-call context/options:
  - full RBS signature/file parse producing lossless tree/tokens and normalized
    declarations/statements;
  - fragment parses for a standalone type, method type, type parameters/method
    type parameters, and RBS declaration/embedded-RBS snippets used by inline
    `@rbs!`/annotations, with base byte-offset mapping so fragment diagnostics
    map back to original file spans;
  - deterministic result fields: owned immutable source bytes + SHA-256,
    lossless tree/token stream preserving every byte (including BOM/CRLF/
    comments/whitespace/trivia/EOF), normalized AST view sharing spans,
    diagnostics, `FullyParsed`/`CanFormat`, `LimitExceeded`, profile-independent
    parse metadata, `Range(span)`, `TokenAt`/`NodeAt`, ordered comments/queries,
    and versioned JSON serializer options.
- Lossless reconstruction invariant: concatenating lexeme bytes (or source
  slices for synthetic missing tokens) reproduces exact input bytes; every token/
  trivia has exact half-open byte span and shared range conversion; synthetic
  missing/error nodes are explicit and excluded from reconstruction; AST views
  expose error/unknown declarations/types without claiming resolution. Recovery
  produces progress, consumes to EOF, and keeps partial structures; malformed
  input never panics/hangs/overflows.
- Grammar-local validation (not cross-file resolution): enforce context/syntax
  constraints expressible in the pinned grammar/local declaration structure
  (e.g., malformed/duplicate generic parameters within a declaration, invalid
  member/annotation placement, conflicting module-self/declaration forms, bad
  `use` syntax) and report provider-`rbs` diagnostics. Cross-file duplicates,
  namespace/type resolution, and layer conflicts belong to F15.
- Handle RBS 4.4.1 syntax features even when mRuby cannot execute the
  corresponding Ruby construct: RBS is Zilant’s type language, independent of
  runtime Ruby syntax. Do not reject valid RBS due to mRuby language limits.
- **Acceptance:** conformance fixtures cover every grammar category/feature/
  context rule; accepted fixtures parse with `FullyParsed=true` and no error
  diagnostics; rejected fixtures produce expected codes/ranges; lossless/
  mutation/CRLF/BOM/Unicode/escape/interpolation-free/annotation/comment tests;
  error recovery/fuzz/limits/cancellation tests; immutable result/concurrent
  read/race tests.

### F13-R4 RBS parser diagnostics, limits, cancellation, and metadata rules

- Provider `rbs` parser catalog (all default severity `error`, fixed,
  non-configurable; messages concise/deterministic/sanitized with specifics):
  - `rbs/unexpected-token` — unexpected token/construct in RBS grammar;
  - `rbs/expected-token` — missing required token/terminator/operand including
    unexpected EOF;
  - `rbs/unterminated-construct` — unterminated string/literal/annotation/
    comment-like construct;
  - `rbs/invalid-literal` — invalid RBS literal/escape/number form;
  - `rbs/limit-exceeded` — input/depth/token/diagnostic limit reached;
  - `rbs/invalid-inline-annotation` — malformed, misplaced, unknown, or
    conflicting inline annotation/semantic form;
  - `rbs/invalid-inline-directive` — malformed, misplaced, duplicate, or
    conflicting `# rbs_inline:` file directive.
  Codes are coarse/stable; subsequent F15 environment diagnostics
  (`rbs/unknown-name`, `rbs/duplicate-declaration`, `rbs/conflicting-declaration`)
  share provider `rbs` and metadata registry. Invalid UTF-8 always uses shared
  `syntax/invalid-utf8` provider `syntax`; do not duplicate as `rbs/*`.
- Diagnostics carry exact byte/shared-range spans (token/construct/EOF/comment/
  annotation sub-expression mapped to original file), deterministic ordering via
  shared normalization/dedup, bounded counts, and no source dumps/secrets/host
  paths. No diagnostics become Go errors except cancellation/invalid options/
  internal invariant failures.
- Reuse M1 per-file safe defaults/options semantics for RBS parsing (16 MiB
  input, nesting depth 256, token/diagnostic/error caps equivalent to M1,
  overridable per call, no config/global state): limit exceedance returns a
  non-nil partial lossless result with `rbs/limit-exceeded`,
  `FullyParsed=false`, deterministic behavior; cancellation checked in bounded
  loops and returns context cancellation promptly; no wall-clock timeout or
  streaming/incremental mode.
- Add all F13 `rbs/*` rules to F05 metadata overlay/pack (`rules`) with title/
  summary/default severity/provider/provenance/reviewer; update pack content
  hashes/coverage/docs. Provide F04 non-configurable recognition/generalized
  diagnostics for provider `rbs` (all non-`lint` providers) so `[lint.rules]`
  rejects them with a provider-appropriate message while CLI filter/SARIF
  registry retains them. F13 does not add `types/*` entries (F15 owns them).
- **Acceptance:** catalog/metadata/generated descriptor sync tests; each code
  has positive/negative fixtures with expected ranges/severity/messages; no
  `[lint.rules]` configurability; limits/cancellation tests; diagnostics
  sorted/deduped/bounded/deterministic; invalid UTF-8 mapping to syntax layer.

### F13-R5 RBS deterministic serializer, goldens, and conformance verification

- Define a deterministic versioned JSON serialization of RBS parse results
  (source identity/hash, schema/serializer versions, tokens/trivia, lossless
  tree/CST, normalized declarations/AST view, diagnostics, flags/profile-
  independent metadata, spans) with stable field/array ordering and pretty/compact
  modes (LF/trailing newline for pretty goldens); internal/test tooling only, no
  new public CLI command.
- Commit parser goldens under `testdata/goldens/rbs/` covering representative
  accepted declarations/types/method types/generics/annotations/comments/Unicode/
  escapes/CRLF/BOM, recovery/error/missing/limit cases; explicit
  `UPDATE_GOLDENS=1`-style update only; goldens cover shapes/spans/codes, not
  host paths. Large corpora use invariants/expectations instead of full dumps.
- Maintain `docs/research/f13/` derived facts/source pins; optional
  maintainer-only differential harness against pinned upstream RBS/rbs-inline may
  compare accept/reject/feature behavior for development, but required CI
  consumes committed fixtures only and never runs Ruby/network/upstream code.
  Any divergence from pinned upstream grammar is recorded with fixture/
  expectation rationale in `docs/research/f13/` or `docs/rbs.md`.
- **Acceptance:** golden determinism/update/check tests; fixture expectation/
  coverage validation; offline CI passes without Ruby/Prism/RBS gem/SDK/network;
  serializer version evolution tested additively.

### F13-R6 Zilant Inline RBS v1 standalone specification

- Author `docs/inline-rbs-v1.md` as the authoritative versioned dialect
  specification (`Zilant Inline RBS v1`), referencing pinned upstream versions
  and clearly separating:
  - official RBS 4.4.1 inline base grammar/forms (classes/modules/nesting/
    constant names/superclasses/type applications, `module-self`, instance/
    singleton methods via `# @rbs` and `#:`, overloads/`...`, trailing `#:`
    return annotations, doc-style parameter/splat/double-splat/block/return
    annotations, unannotated method type inheritance/default, attributes via
    trailing `#:`, single-constant mixins with `#[...]` type arguments,
    class/module instance variables, constants/literal inference/explicit types,
    class/module aliases, `@rbs skip`);
  - adopted legacy extensions from F01-RBS-08: visibility/`module_function`
    forms (bare/block/argument + attrs), `class << self`, `alias_method`,
    `@rbs override`, `@rbs inherits`, `@rbs use`, generic type parameters and
    `# @rbs class`/`# @rbs module` generic declarations, annotated block
    declarations with generic/superclass/module-self and transparent
    unannotated blocks/no top-level declaration, `# @rbs!` embedded RBS,
    `%a` annotation forms/attachment, `self.@ivar` class-instance variables,
    file directives, and conditional `Data.define`/`Struct.new` forms;
  - exact lexer/comment-block association rules (leading blocks, trailing `#:`,
    indentation/blank-line/adjacency boundaries, comment groups, doc-style
    continuation lines, embedded `@rbs!` blocks/scope, `%a` attachment,
    same-line vs standalone placement, one-target ownership/ambiguity);
  - exact annotation/tag grammar, argument/return/block/type-parameter parsing
    via RBS fragment parser, type-name resolution deferred to F15, declaration
    projection into RBS model, visibility/mixin/alias/inheritance semantics,
    `override`/`inherits`/`use` effects, skip behavior, and duplicate/conflict
    handling within a file;
  - directive grammar/placement: `# rbs_inline: enabled` / `# rbs_inline:
    disabled` recognized only as whole-line header directives before the first
    significant Ruby token (exact matching/whitespace rules pinned), default
    enabled, valid `disabled` suppresses all inline extraction/diagnostics for
    that file, valid `enabled` accepted idempotently, malformed/duplicate/
    conflicting directives or misplaced directive-shaped lines produce
    `rbs/invalid-inline-directive` without changing parsing; non-directive
    comment text is untouched;
  - intentional differences from upstream (default enabled, malformed
    annotation diagnostics, no Prism dependency/association model, no
    Steep/`rbs` CLI output compatibility claim), explicit unsupported legacy/
    official forms (if any not adopted) with diagnostic/silent treatment, and
    feature-status table mapping each dialect form to fixtures/tests.
- Spec must define behavior for unknown annotation tags, malformed RBS inside
  annotations, type annotation on unsupported Ruby constructs, empty annotation
  comments, nested/overlapping comment blocks, annotations on `class << self`/
  singleton/endless/attr/mixin/alias/const/Data/Struct constructs, comments
  inside methods vs declarations, and `# @rbs!` inside nested scopes. No
  annotation/text is ever silently misinterpreted; ambiguous/malformed cases
  emit `rbs/invalid-inline-annotation` with comment-range diagnostics.
- `%a` arbitrary annotations remain mechanically attached/preserved with
  Zilant-defined metadata representation; unrecognized payloads are preserved
  verbatim without executing semantics unless the spec assigns a defined
  meaning. `# @rbs!` content is parsed as RBS declarations and mapped to the
  comment’s file spans/scope; its RBS diagnostics use provider `rbs`.
- **Acceptance:** spec reviewed/versioned with examples/feature tables; every
  dialect feature has at least one synthetic fixture/test; intentional
  non-support/differences documented; no dependency on Prism/upstream inline
  gems.

### F13-R7 Inline extraction over M1 Ruby AST/comments

- Implement `internal/inlinerbs` extraction that takes an M1 `parser.Result`
  (or supported additive parse metadata), source bytes, and options; it never
  re-lexes/reparses Ruby independently, never alters M1 trees/comments, and
  never expects Prism. Extraction works on partial M1 results best-effort
  without cascading errors; if Ruby has invalid UTF-8/encoding failure, emit no
  speculative inline diagnostics (shared `syntax/invalid-utf8` handles it).
- Use M1 comment tokens/ranges/trivia + AST declaration spans and additive
  helpers only when necessary (e.g., comment-block grouping/association,
  source-slice/hash utilities); any additive M1 API must preserve all M1
  schema/golden/parity/benchmark gates. Inline association algorithm must be
  deterministic, linear/near-linear in comments/declarations, and independent
  of map/iteration order.
- Extraction result is immutable and typed, containing at least:
  - file identity/UTF-8 source metadata, directive status (`enabled`/`disabled`,
    directive span), completeness/`FullyParsed`-equivalent extraction status,
    diagnostics;
  - normalized RBS declarations/members/types/method types/annotations for
    classes/modules/singleton classes/annotated blocks/aliases/constants/
    generics/mixins/attributes/ivars/class-ivars/methods/visibility/
    module_function/`use`/`inherits`/`override`/skip/embedded RBS/`%a`/Data/
    Struct, each carrying exact Ruby target span, annotation/comment span(s),
    and RBS-fragment-to-file span mapping where applicable;
  - feature tags/markers for conditional Data/Struct and other profile-gated
    features, without deciding availability; raw annotation payload/text
    preservation; deterministic declaration ordering by source span/kind;
  - annotation metadata sufficient for F15/F27 (e.g., skip markers, override/
    inherits/use/form directives, visibility/module_function effects, embedded
    RBS provenance), without implementing type checking/lint rules in F13.
- Extraction behavior:
  - classes/modules and nesting create declarations; reopening/nesting scope
    is preserved for F15 merging; non-constant paths unsupported/malformed
    handled per spec; annotated blocks become named declarations, unannotated
    blocks transparent inside enclosing declarations and produce no top-level
    declaration; `skip` suppresses target declaration extraction (block or
    member/class/module as specified);
  - methods: `def`/endless/singleton `def self.`/`class << self` methods,
    `# @rbs` method type/doc-style/trailing `#:` return annotations and
    overloads; unannotated methods marked unannotated for F15’s untyped/
    inheritance semantics; `alias` keyword/`alias_method` declarations per spec;
    visibility and `module_function` applied to methods/attrs per spec;
  - attributes `attr_reader`/`writer`/`accessor` (symbol/string names,
    multiple attrs, trailing `#:` types, visibility, singleton/class << self)
    projected with attribute members/ivars per spec; unrecognized dynamic attr
    names remain untyped/unknown or diagnostic per spec, never guessed;
  - mixins `include`/`extend`/`prepend` with constant names, optional `#[...]`
    type arguments, multiple args/unsupported forms handled per spec/diagnostic;
  - annotations for ivars/class ivars/constants/class-module aliases/generics/
    `inherits`/`use`/`override`/`%a` parsed as specified; constants support
    explicit trailing type annotations and literal inference metadata per spec;
  - `Data.define`/`Struct.new` constant assignments with attribute `#:` types
    and option flags (`keyword_init`, `new_args`, readonly modifiers) produce
    feature-tagged declarations without availability errors;
  - `# @rbs!` embedded declarations parsed via RBS signature/declaration fragment
    parser with spans mapped to embedded comment content; `%a` arbitrary payloads
    parsed as annotation wrappers per spec; malformed forms emit
    `rbs/invalid-inline-annotation` at the relevant comment/content span with
    no duplicate/cascade noise.
- Inline extraction never changes Ruby `FullyParsed`/`CanFormat` and must not
  cause formatter refusal (M2-D19); F15 owns lint/formatter integration and
  reporting of extraction diagnostics.
- **Acceptance:** synthetic fixture coverage for every official/legacy feature
  and edge case (association/indent/blank/nested/trailing/skip/directives/
  Data/Struct/embedded `%a`/malformed); span-mapping tests prove comment/RBS
  diagnostic ranges map to original bytes (including CRLF/BOM/multibyte);
  extraction does not mutate M1 result/bytes; deterministic/race/linear tests;
  no Prism/Ruby/upstream code dependency.

### F13-R8 Fixtures, conformance coverage, fuzz, benchmarks, and parity

- Commit original MIT synthetic fixtures under `testdata/fixtures/f13/` covering
  all RBS grammar/type/method/member/declaration/generic/annotation/comment/
  encoding/recovery/limit classes plus every Zilant Inline RBS v1 feature,
  directive/association/malformed/Data/Struct/multidimensional cases. Import only
  minimal curated upstream RBS/rbs-inline test excerpts after per-file license/
  attribution/revision review (BSD-2-Clause/MIT; manifest origin + NOTICE);
  never copy full upstream tests/core/stdlib/SDK content. All fixture files
  manifested and validated by `internal/fixtures`/F13 schema; separate manifested
  JSON expectations map fixture IDs/paths to feature tags/expected diagnostics
  (`accepted`/`rejected`/`recovery`/`inline` outcomes, codes/ranges) with
  coverage failing on unmapped required feature or unknown fixture.
- Required fuzz targets (discovered by existing fuzz-smoke machinery):
  - `FuzzRBSParse`: arbitrary bytes/options, invariants non-nil result within
    limits, no panic/hang, lossless reconstruction/raw-error coverage including
    invalid UTF-8/BOM/CRLF/malformed, bounded deterministic sorted/deduped valid
    diagnostics/catalog codes, `FullyParsed`/limit consistency, deterministic
    serialized repeatability, depth/input/token/diagnostic safety;
  - `FuzzRBSInline`: arbitrary valid/invalid Ruby-with-comments inputs (using
    M1 parser then inline extraction), invariants no panic/hang, extraction
    deterministic/bounded/spans valid/in-source, no mutation of Ruby result/
    bytes, disabled directive yields no inline diagnostics/declarations as
    specified, malformed annotations bounded/no cascades.
  Seeds come from committed fixtures/encoding/recovery/deep/large cases; normal
  seed runs on all CI platforms, existing 5s fuzz-smoke includes new targets
  (no new fuzz job/network/SDK/Ruby).
- Benchmarks: deterministic synthetic RBS 1000-line, large-flat,
  malformed-recovery, and inline extraction on a representative Ruby file;
  `ReportAllocs`; record medians/allocations/baselines in existing
  `benchmarks/baselines.json` schema on the established Linux amd64 runner/Go
  policy (≥5 samples, 20% regression policy; provisional until stable). Parser
  loops must be linear/bounded with no quadratic recovery/association; combined
  lint performance envelope is validated in F15 against DESIGN §1.8.
- Cross-platform parity: byte-exact UTF-8/LF fixtures protected from checkout EOL
  conversion; outputs/spans/diagnostics/serialization identical on PR Linux
  amd64/arm64 and main macOS/Windows matrix; race tests for shared immutable
  results/caches-free parser; no new PR OS jobs/SDK/network.
- **Acceptance:** manifest/license/NOTICE/expectation/feature-coverage tests;
  fuzz seeds/results/invariants; golden/serializer determinism; benchmark
  baseline/regression recording; cross-platform/race/parity tests; offline CI
  policy checks pass with no Ruby/Prism/upstream binary.

### F13-R9 Documentation, integration hooks, and F13 sign-off support

- Write `docs/rbs.md` documenting RBS 4.4.1 grammar coverage/pins,
  schema/generated code, parser config, entrypoints/result/immutability,
  AST/CST/visitor/serializer API, positions/BOM/CRLF/encoding, diagnostics
  provider/catalog/ranges, limits/cancellation/refusal semantics, fixtures/
  goldens/fuzz/benchmarks, maintainer differential workflow (optional), and F14/
  F15 consumer examples/hooks.
- Write `docs/inline-rbs-v1.md` per F13-R6 and keep it the single source of truth
  for dialect behavior; update `docs/diagnostics.md`, `docs/metadata.md`,
  `docs/config.md`, `docs/parser.md` references as provider/rules/config/
  boundaries change; update F04 non-configurable rule docs/tests and F05
  metadata docs/overlays; record derived facts/pins in `docs/research/f13/`.
- Expose stable consumer sockets for F14/F15 without implementing them:
  declaration/member/type/method-type AST & source mapping, comments/raw text,
  inline extraction result/feature tags/annotations, diagnostics/provider
  metadata, and fixture/expectation corpus. F14 signature packs must be
  parseable/validatable with the F13 parser; F15 environment/type checker must
  consume F13 declaration/inline models directly, with no parallel parser.
- **Acceptance:** docs/links/runbook review; integration smoke tests proving F14
  pack validation and F15 model construction can consume F13 APIs; all docs kept
  synchronized with implementation; F13 sign-off checklist recorded once
  implementation/PR review complete (no type checker/signature packs in F13
  acceptance).

## 5. Non-functional requirements

- **Determinism/offline:** parser/extraction/serializer/fixture expectations
  produce identical bytes/results/diagnostics across invocations/platforms;
  no timestamps/host paths/map random iteration; required CI/tests offline with
  no Ruby/Prism/RBS gem/SDK/network/secrets.
- **Performance/memory:** linear scanning/parsing/recovery/association and
  bounded allocations; no quadratic behavior on large comments/types/nesting;
  limits prevent memory blowups; benchmarks/baselines tracked; preserve M1
  benchmark/baseline gates.
- **Immutability/thread safety:** all Result/AST/CST/inline models/source bytes
  are immutable/read-only and concurrent-reader safe; no global mutable state;
  per-call options only; cancellation propagates promptly.
- **Correctness/robustness:** full pinned RBS grammar coverage; lossless
  reconstruction; deterministic bounded diagnostics; no panics on malformed/
  fuzzed input; no false syntax rejection of valid RBS 4.4.1 or adopted inline
  forms; exact span mapping from fragments/comments to source.
- **Security/licensing:** static-only; no code/shell/Ruby/engine execution; no
  upstream source/SDK content copied; fixture provenance/licensing/NOTICE
  maintained; untrusted source treated as data only.
- **Maintainability:** schema-generated code deterministic/committed; versioned
  grammar/dialect/serializer/diagnostic contracts; additive evolution or
  explicit version bump; docs/research pins current; no new dependencies/cgo/
  WASM/translated C/parser generator.

## 6. Dependencies and interfaces

- **F01/F13 research:** pinned RBS 4.4.1/rbs-inline facts and F01-RBS decisions;
  fixture/licensing/provenance policy.
- **F02:** pure-Go/no-dependency/offline/CI/fixture/fuzz/benchmark/policy
  contracts; maintainer tooling conventions.
- **F03:** diagnostics model/text/JSON/SARIF/filter/exit/etc. consumed by F15
  wiring; F13 provides provider-`rbs` descriptors/rules; no CLI command/flag/
  schema changes in F13.
- **F04:** `[rbs] paths`/`type-diagnostics` and non-configurable rule boundary;
  F13/F15 generalize non-configurable diagnostics for `rbs`/`types` providers;
  no config toggle for inline annotations.
- **F05:** metadata schema-v1 rule registry/overlay/pack/canonical JSON/content
  hash; F13 adds `rbs/*` parser/inline rule entries and typed `rbs` metadata
  consumers later supplied by F14/F15.
- **F06/F07:** canonical FileIDs/workspace paths/scope for F15; F13 parser is
  per-source and profile-independent; F14/F15 use F07 resolved profile/version-
  sensitive context.
- **F08–F12:** M1 language profile/corpus/provenance; M1 Ruby parser/comments/
  AST/trivia/encoding/positions/diagnostics/limits/recovery/serializer/golden/
  fuzz/benchmark contracts; F13 consumes M1 Ruby results and shares diagnostics/
  range/fixture/golden infrastructure without changing M1 contracts.
- **F14:** consumes F13 parser/declaration model/fragments for signature pack
  validation and curated RBS; F14 owns core profile/signature packs/metadata
  joins; F13 does not implement signature curation.
- **F15:** consumes F13 declaration/inline/result models for environment/type
  checking and CLI wiring; F15 owns cross-file resolution (`rbs/unknown-name`/
  duplicate/conflicting diagnostics), types provider, CLI lint/fmt behavior.
- **F27+:** consumes raw/annotated comment metadata/diagnostic provider boundary
  later; no lint rules in F13.
- **F13 does not preempt:** type checking/environment (F15), signature packs/
  core profile (F14), CLI integration (F15), formatter transforms, LSP features,
  lint rules, load graph/semantic indexing, engine/config/workspace resolution.

## 7. Acceptance criteria

- Scope/ownership/package layering implemented/tested; no M1 schema/golden/API
  regressions; no new dependencies/cgo/WASM/Ruby/Prism/parser generator.
- RBS token/node/diagnostic schema/generator/`--check` clean; full pinned RBS
  4.4.1 lexer/parser/lossless CST/normalized AST/recovery/API/immutability/limits/
  cancellation implemented/tested.
- Provider-`rbs` catalog/descriptors/metadata rules/non-configurable boundary
  implemented; diagnostics ranges/messages/order/dedup/determinism verified.
- `docs/inline-rbs-v1.md` complete/versioned and covers all official base +
  F01-listed legacy extensions, association/directive/error/upstream-difference
  rules; inline extractor consumes M1 AST/comments/RBS fragments with exact
  spans/feature tags/immutability and no Prism/Ruby dependency.
- Fixtures/manifests/expectations/licensing/NOTICE/feature coverage complete;
  goldens/fuzz targets/benchmarks/cross-platform parity/race/offline policy gates
  pass; optional maintainer differential workflow documented without required
  Ruby/network/SDK.
- Documentation (`docs/rbs.md`, `docs/inline-rbs-v1.md`, diagnostics/metadata/
  config updates, research pins) complete; F14/F15 integration smoke hooks
  proven; user review/sign-off recorded before F14 begins.

## 8. Out of scope

- Type environment/type resolution/merging/availability joins, type inference/
  compatibility/type checker and provider-`types` diagnostics (F14/F15).
- `mruby-core-profile` extraction, availability decisions, bundled/curated RBS
  signature packs, metadata joins, coverage reports (F14).
- CLI default lint/fmt `.rbs`/inline analysis wiring, `[rbs] type-diagnostics`
  enforcement, provider registry/CLI docs changes beyond metadata prerequisites
  (F15; F13 supplies APIs/rules).
- Lint rules (including unavailable-API lint in F27), formatter/reformatting of RBS or
  Ruby, fixes/quick-fixes, LSP features, load graph/semantic indexing,
  incremental/persistent caches.
- Executing Ruby/Prism/RBS gem/C extension/DragonRuby/SDK/project code, network
  access, copying upstream tests/core/stdlib/SDK content, new dependencies/cgo/
  WASM/translated C, or upstream-tool compatibility claims.

## 9. Resolved planning decisions applied

| Decision | Application in F13 |
|---|---|
| M2-D1/D2 | F13 is first sequential M2 requirement: RBS 4.4.1 parser + Zilant Inline v1 extraction/spec; no F14/F15 feature logic. |
| M2-D3 | Fact-pinned research (`docs/research/f13/`) supplies source revisions/hashes/licensing/feature facts driving requirements. |
| M2-D4 | Dedicated pure-Go RBS 4.4.1 schema/parser/tree/visitor/serializer/goldens/fuzz/benchmarks; no C/Ruby/Prism/parser generator; UTF-8 shared policy. |
| M2-D5 | Standalone `docs/inline-rbs-v1.md` adopts official base + all F01 legacy extensions, association/directive/extension semantics, intentional differences. |
| M2-D6 | Parse/preserve Data/Struct forms with feature tags; semantic availability gated by F14/F15 profile facts; no fabricated errors/types in F13. |
| M2-D7 | Provider `rbs` owns parser/inline syntax/structural diagnostics; invalid UTF-8 stays provider `syntax`; metadata rules/filter/non-configurable boundary added; no type diagnostics. |
| M2-D8 | Typed `rbs` metadata schema sections/rule entries integrated through F05 mechanics; no YAML/external runtime packs. |
| M2-D13 | BSD-2-Clause election/attribution and MIT legacy/fixture provenance applied to fixtures/docs/reference use. |
| M2-D14 | Inline extraction uses M1 AST/comments with additive-only helpers and full M1 gate preservation. |
| M2-D18/D19 | F13 supplies parser/inline diagnostics/`FullyParsed` semantics consumed by F15 lint/fmt wiring; F13 itself adds no CLI behavior. |
| M2-D20/D21 | Original MIT corpus + curated verified excerpts, deterministic goldens/fuzz seeds/benchmark baselines, cross-platform offline gates. |
| M2-D22 | Docs/pins/coverage/traceability support and future sign-off artifacts kept deterministic/reviewable. |

## 10. Review status

- **Approved by user:** 2026-12-31
- **Review decisions resolved:** 2026-12-31 (no additional F13 review questions
  raised; Milestone 2 planning decisions M2-D1–M2-D22 applied).
- **Status:** F13 detailed requirements approved; all review questions resolved
  and recorded. Milestone 2 detailed requirements (F13–F15) are complete and
  signed off; F13 implementation complete and merged (PR #6); final
  Milestone 2 implementation sign-off recorded 2027-01-01.
