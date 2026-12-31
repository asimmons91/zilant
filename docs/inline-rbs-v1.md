# Zilant Inline RBS v1

- **Dialect version:** `v1`
- **Status:** Implemented by F13 extraction over the Milestone 1 Ruby parser;
  provider `rbs` diagnostics; no Ruby/Prism/upstream-tool execution.
- **Base grammar:** RBS `4.4.1` (`ruby/rbs` tag `v4.4.1`, commit
  `2a7370da4fbd9241a670a7f07d7b6cf626c05099`), selected BSD-2-Clause license
  terms for derived material.
- **Legacy extension reference:** `soutaro/rbs-inline` `v0.14.0` (commit
  `67b34baa166c95f4cd67ee5df8b3ac7dc0f83d76`, MIT).
- **Source facts/provenance:** `docs/research/f13/rbs-and-inline-facts.md` and
  `source-manifest.yaml`.
- **Compatibility:** Zilant parses and interprets annotations itself. This is a
  deliberate, versioned superset with **no** Steep/`rbs` CLI/`rbs-inline`
  compatibility claim.

## 1. File directives

Inline annotations are enabled by default (F04 locked no configuration toggle).
A whole-line comment in the file header, before the first significant Ruby
token, matching `# rbs_inline: enabled` or `# rbs_inline: disabled` (optional
spaces/tabs after `#` and around the value; trailing horizontal whitespace
allowed) is recognized:

- `enabled` is accepted explicitly and is the default.
- `disabled` suppresses all inline extraction and inline diagnostics for that
  file. Comments remain raw and untouched for formatter/lint preservation.
- Directive-shaped comments that are malformed (including a missing `:`
  after `rbs_inline`), duplicated (every additional directive is diagnosed),
  conflicting, indented after code, or outside the header produce
  `rbs/invalid-inline-directive`. An invalid directive set leaves extraction
  enabled (safe default). Directive lines remain in comment blocks only for
  adjacency, so invalid/misplaced directives are skipped during annotation
  parsing without detaching surrounding annotations.
- Directive lines are never interpreted as inline annotations or suppressed by
  config/lint rules.

## 2. Comments, grouping, and association

- Only line comments (`# ...`) are considered. Comments are truncated to their
  exact source bytes/spans; no normalization of line endings or whitespace.
- Line boundaries follow the shared F09 source-position contract: LF and CRLF
  are line terminators; a standalone CR is whitespace (one code-point column)
  and does not split comment blocks/lines.
- A **whole-line comment block** is one or more immediately adjacent comment-only
  lines with the same leading indentation and no blank or code line between
  them. A block immediately above a Ruby declaration/statement with the same
  indentation (ending on the line directly before it) is that target's leading
  block. Directive lines remain part of a comment block for adjacency but are
  skipped as annotations, so an invalid/misplaced directive does not change
  extraction attachment.
- A **trailing comment** is a comment on the same line after Ruby code. A
  trailing `#: ...` annotation, `# @rbs ...` annotation, or `#[...]` mixin/
  superclass type-argument annotation attaches to the construct starting on
  that line (or, for multiline declarations, the declaration's end line when
  present). Ordinary trailing comments are ignored.
- A leading block may contain annotation lines, documentation lines, and/or a
  leading `#: ...` type line (used for attribute/Data/Struct/constant/method
  return annotations). A leading `#: ...` line is treated as the same type
  annotation form as trailing `#:` for the following target; on methods, a
  leading `#: (Integer) -> String` method-type line (including `|` overloads
  and `...`) is supported, and multiple method-type lines accumulate overloads.
  For Data/Struct constant assignments the type applies to all literal
  attribute arguments.
- Blocks are consumed by at most one target; comments are not modified or
  moved. Ambiguous/unrecognized annotation-shaped lines produce
  `rbs/invalid-inline-annotation` rather than silent misattachment.
- Ruby control-flow containers at class/module scope (`if`/`unless`/`case`/
  `begin...rescue`/loops/statement modifiers) are traversed transparently so
  declarations and annotations inside them are extracted in source order; an
  annotation on an otherwise unsupported target is diagnosed rather than
  dropped.
- Inline extraction operates on the M1 lossless Ruby result/comments/AST; it
  never re-lexes Ruby with another parser, mutates the Ruby tree, or enables
  formatting changes. Partial M1 results are processed best-effort outside
  error regions.

## 3. Annotation forms

### 3.1 Method/types (`# @rbs ...`)

Each leading comment line beginning with `@rbs` followed by whitespace is an
inline annotation line. The payload is source-mapped back to its exact comment
expression, including when parsed with the RBS fragment parser. Supported forms:

- Method type: `# @rbs (Integer, ?String name) -> bool`,
  `# @rbs [T] (T) -> T`, `# @rbs ...` overload inheritance, and `|` overload
  lists (`# @rbs (Integer) -> String | (Float) -> Float`) as RBS method types.
  Multiple method-type lines on one target accumulate overloads.
- Doc-style parameter annotations:
  `# @rbs name: Type`, `# @rbs ?name: Type`, `# @rbs *name: Type`,
  `# @rbs **name: Type`, `# @rbs &name: Type` (empty `*:`, `**:`, `&:` accepted
  for anonymous rest/keyword-rest/block parameters; `&name:` takes a proc type,
  proc/method signature shorthand, or `^(...) -> ...` procedural type, but not
  bare `...`). Parameter kinds combine with the Ruby method
  parameter list: names matching keyword/keyword-optional/rest/keyword-rest/
  block parameters become `key`/`keyopt`/`rest`/`keyrest`/`block` with
  `Param.Keyword` populated for keyword parameters; otherwise plain names
  remain positional `req` (and `?` becomes `opt`). A trailing `-- description`
  is treated as documentation and not part of the type.
- Doc-style return annotation: `# @rbs return: Type`. A method type line and a
  return annotation on the same target conflict and produce
  `rbs/invalid-inline-annotation` (multiple method-type lines remain overloads).
- Markers:
  - `# @rbs skip` suppresses extraction of the following declaration/member/block
    (comments remain preserved).
  - `# @rbs override` marks the following method as overriding/inheriting the
    super method type when no explicit type is supplied (`Member.Override`).
  - `# @rbs inherits Type` sets/overrides the superclass/module-self inheritance
    type for the following class/module.
  - `# @rbs module-self: Type` adds a module self-type constraint to the
    following module declaration.
- Generic declarations: `# @rbs generic T`, `# @rbs generic out T < Bound`,
  `# @rbs generic in U > Lower = Default`.
- `# @rbs use Namespace, Other::Type as Alias, Wildcard::*` adds RBS `use`
  clauses with exact clause spans; malformed use annotations are diagnosed and
  add no clauses.
- `# @rbs class Name[params] < Super` / `# @rbs module Name[params] : Self`:
  declaration headers attached to a Ruby block (`class_methods do ... end`, etc.)
  or a Ruby class/module. On a block they define a named declaration; on a Ruby
  class/module they contribute header generic parameters/superclass/module-self
  fields without replacing a Ruby superclass unless the header supplies one,
  and the header kind must match the Ruby class/module kind.
  Annotated blocks require a valid declaration header; unannotated blocks are
  transparent inside an enclosing declaration and produce no declaration at top
  level.
- Instance/class variable declarations:
  `# @rbs @name: Type`, `# @rbs self.@name: Type`,
  `# @rbs @@name: Type`. These attach as ivar/cvar members to the enclosing
  class/module (including when in a leading block above a method).
- Arbitrary annotations: `# @rbs %a{...}`, `%a(...)`, `%a[...]`, `%a|...|`,
  `%a<...>` are preserved as raw `rbssyntax.Annotation` metadata (text and
  delimiters retained); unrecognized payloads are not executed.

### 3.2 Trailing/leading `#:` type annotations

- On a method definition: `#: Type` is a return-type annotation, and
  `#: (Integer) -> String` / `#: -> String` is method-type shorthand (with `|`
  overloads and `...`); tuple types such as `#: [Integer, String]` and proc
  types such as `#: ^(Integer) -> String` remain type annotations. It is used
  when no explicit `@rbs` method type exists; a plain type produces a method
  type with the declared return and no parameter types. A leading `#:` line
  must have `:` immediately after `#`; `# :nodoc:`-style doc comments are not
  annotations.
- On `attr_reader`/`attr_writer`/`attr_accessor`: `#: Type` (trailing or
  leading `#:` line) types every attribute on that call; omitted types leave
  attributes explicitly unannotated.
- On constant assignment (`CONST = expr #: Type`): types the constant.
- On constant assignment: `#: class-alias [Target]` and
  `#: module-alias [Target]` create class/module alias declarations. The target
  is inferred from a constant RHS when omitted; a non-constant RHS without an
  explicit valid constant target is diagnosed as `rbs/invalid-inline-annotation`.
- On `include`/`extend`/`prepend`: `#[...]` supplies type arguments for the
  mixin constant (for example `include Enumerable #[String]`).
- On a class superclass: `class StringArray < Array #[String]` supplies
  superclass type arguments.

### 3.3 Embedded RBS (`# @rbs!`)

A comment line starting `@rbs!` begins an embedded RBS fragment. The rest of
that comment line, plus following comment lines in the same block with their
`# ` prefixes stripped, are parsed by the RBS declaration-fragment parser.
Embedded declarations are emitted with `Feature: "embedded"` in mapped source
order and spans/annotations mapped back to the originating comment lines; their
parent path is the enclosing class/module/block scope (a standalone embedded
block inside a declaration attaches to that declaration, not the file root).
Embedded `use` directives are added to `Result.Uses`; RBS parser diagnostics
inside embedded content retain their RBS parser codes (`rbs/*`) and mapped
ranges. Malformed embedded content does not alter Ruby bytes/parse state.

## 4. Ruby declaration extraction

### Classes/modules/constants

- `class Name < Super ... end` and `module Name ... end` produce RBS class/module
  declarations with Ruby name/span, parent nesting path, superclass type when
  statically parseable, and members in source order.
- Reopened classes/modules are separate extracted declarations for F15 layer
  merging; inline layer conflicts/multiple definitions are resolved in F15.
- `class << self ... end` is transparent for declaration nesting and marks
  enclosed methods/attributes as singleton methods (`MethodKind: "singleton"`).
- Generic class/module parameters come from leading `@rbs generic` annotations
  and/or `@rbs class`/`@rbs module` headers.
- Constants become constant members in the enclosing class/module (or top-level
  members at file scope). Unannotated constants remain explicitly untyped.

### Methods/visibility/aliases

- `def name(...)`, endless `def name(...) = expr`, and `def self.name(...)`
  produce instance/singleton method members. Unannotated methods are marked
  `Unannotated: true`; explicit method/doc/trailing annotations mark them
  annotated. Method name, Ruby span, receiver/kind, and exact annotation spans
  are retained.
- Visibility: bare `private`/`public` statements change the default visibility
  for following members in that class/module; `private :name`/`public :name`
  update named methods/attributes; modifier forms before `def`/`attr_*` apply
  only to that member (`private attr_reader :a` keeps following members at the
  previous visibility; `private def foo` keeps the method's annotations/skip).
  `module_function` cannot be applied to attributes and bare visibility/
  `module_function` statements honor `@rbs skip` and annotation validation.
  Named visibility modifiers apply to attributes as well as methods. Visibility
  annotations on methods/attributes are kept in the model.
- `module_function` (bare or with method names) marks following/named instance
  methods as `MethodKind: "module_function"`; explicit `def self.` remains
  singleton unless annotated.
- `alias new old` and `alias_method :new, :old` create alias members with
  target spans.
- Non-self singleton receivers (`def obj.foo`, `def A.bar`) are not extracted;
  annotations attached to them produce `rbs/invalid-inline-annotation`.
- `class << self ... end` is transparent for singleton members; a leading
  `# @rbs skip` suppresses the whole singleton-class body. Other annotation
  content directly on `class << self` produces `rbs/invalid-inline-annotation`
  (annotations belong on enclosed members).
- `# @rbs skip` suppresses the following declaration, block, method, attribute,
  alias (`alias`/`alias_method`), or visibility/`module_function` statement
  (including embedded `@rbs!` blocks contained in the skipped body).
- Top-level method inline annotations (leading or trailing) are rejected with
  `rbs/invalid-inline-annotation` on the comment/annotation span (official
  inline limitation); no top-level method declaration is extracted.

### Attributes, mixins, ivars, Data/Struct

- `attr_reader`/`attr_writer`/`attr_accessor` with symbol/non-interpolated string
  literal names create attribute members; default ivar `@name`, kind, singleton
  context, optional type, visibility, and unannotated state are recorded.
  Dynamic/interpolated attribute names and calls with explicit receivers are
  not guessed.
- `include`/`extend`/`prepend` require exactly one constant argument and create a
  mixin member with target name/kind/type arguments (from `#[...]`); dynamic,
  complex, or multiple-argument forms produce `rbs/invalid-inline-annotation`.
  Interface-shaped names beginning with `_` are typed as interfaces; others as
  class applications.
- `Data.define(:a, :b) do ... end` and `Struct.new(:a, :b, keyword_init: true)`
  constant assignments produce class declarations tagged
  `Feature: "data"`/`"struct"` with `Conditional: true`, literal attribute
  members, and block members if present. Leading/trailing `#: Type` applies to
  all literal attribute arguments. Option keyword pairs are preserved in
  `FeatureOptions` as `key` or `key=value` strings (for example
  `keyword_init=true`); `%a` annotation metadata is preserved on the declaration
  and members. Their semantic availability is gated by the resolved engine
  profile (F14/F15), not by F13; F13 never reports unsupported-feature errors
  for them.
- Unknown/dynamic Ruby expressions (metaprogramming, `define_method`, computed
  constants/attrs/mixins) are left unknown and never turned into guessed
  declarations.

## 5. Diagnostics and extraction result

- All inline diagnostics use provider `rbs`, severity `error`, fixed
  non-configurable rules and are bounded by `Options.MaxDiagnostics`/
  `MaxErrors` (default 100 each); exceeding a cap emits one
  `rbs/limit-exceeded` diagnostic, sets `Result.LimitExceeded`, and keeps the
  total bounded:
  - `rbs/invalid-inline-annotation`: malformed/unknown/misplaced/conflicting
    annotation syntax or semantic form, malformed annotation type/method
    type/generic/use/class/module header, malformed `%a`, or top-level method
    annotation; exact comment/target range is retained.
  - `rbs/invalid-inline-directive`: malformed/misplaced/duplicate/conflicting
    `# rbs_inline:` directive.
- Embedded `@rbs!` RBS syntax errors use normal provider-`rbs` RBS parser codes
  mapped to original comment lines.
- A Ruby file with invalid UTF-8 is not speculatively inline-parsed; the shared
  provider-`syntax` `syntax/invalid-utf8` diagnostic handles encoding, and
  inline extraction returns no inline declarations/diagnostics with
  `FullyParsed=false`.
- Extraction result is immutable/deterministic and exposes enabled/directive
  state, uses, declarations (with Ruby/name/parent/feature/annotation spans),
  top-level members, deduplicated annotation refs, embedded RBS records,
  diagnostics, `FullyParsed` (true when extraction has no inline diagnostics
  and did not hit a limit; malformed Ruby from an existing partial M1 parse does
  not itself create inline diagnostics), and `LimitExceeded`.
- Misplaced/method-only annotations on non-method targets (for example
  `return:`/doc params/method types on attributes or classes, generics on
  methods, declaration headers on methods/aliases/constants) produce
  `rbs/invalid-inline-annotation` rather than being silently ignored/reused.
- Inline annotations never cause Ruby formatter refusal (F15 wires formatter
  integration); malformed annotations are reported by lint/API consumers.

## 6. Intentional differences from upstream

- Inline extraction is enabled by default; upstream legacy `rbs-inline` is
  opt-in unless configured, and official RBS 4.4.1 has no `rbs_inline`
  directive.
- Zilant maps comment association directly over the M1 Ruby AST/comments and
  never uses Prism or Ruby execution.
- Malformed annotations are diagnosed with Zilant ranges/codes rather than
  matching upstream exception/warning text or recovery trees.
- The dialect is a union of official RBS 4.4.1 inline base and selected legacy
  `rbs-inline` v0.14.0 extensions; output is not guaranteed to be accepted by
  Steep or the upstream `rbs --inline` generator/writer.
- `Data`/`Struct` forms are always parsed/preserved with conditional feature
  flags, even when the target profile marks the class unavailable/uncertain.

## 7. Not adopted / out of scope in v1

- Local-variable type assertion annotations or runtime type-assertion helpers
  beyond the forms listed above are not part of v1; annotation-shaped comments
  using unsupported `@rbs` tags produce `rbs/invalid-inline-annotation`.
- Non-self singleton receivers (`def obj.foo`), computed class/module names,
  dynamic/interpolated mixin/attribute/alias/visibility arguments, and
  non-constant class/module paths are not extracted or guessed; explicit
  receivers on DSL calls are ignored as non-declarations.
- No inline-suppression semantics for RBS/type diagnostics; no annotation
  formatting/rewrites; all comments remain byte-preserved.
