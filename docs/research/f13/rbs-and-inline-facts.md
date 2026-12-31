# F13 — RBS 4.4.1 and Zilant Inline RBS v1 Research Facts

- **Captured:** 2026-12-31
- **Status:** Milestone 2 fact-pinning research spike; no runtime code or
  requirements approved from this document yet.
- **Machine-readable source pins:** [`source-manifest.yaml`](source-manifest.yaml)
- **Related decisions/facts:** `docs/research/f01/08-rbs-and-types.md`,
  `docs/DESIGN.md` §§3.4–3.5, `docs/requirements/f04-config-subsystem.md`.

## 1. Pinned upstream sources

| Source | Pin | Hashes / license | Provenance |
|---|---|---|---|
| `ruby/rbs` v4.4.1 | tag object `61318eeacefd4359b80f089c76d601c10fd24e7b`; commit `2a7370da4fbd9241a670a7f07d7b6cf626c05099`; released 2026-12-28 | archive `21bd5539319617d2b3bfb3203f81e3924da6f42869d6af36f5c91c785e918cb6`; source-tree digest `65ec8f7894de35e2c5533fb1699fee9b4a41362b8d2915491acb8ef1ca413ab5`; dual BSD-2-Clause/Ruby (`COPYING`, `BSDL`; copyright Soutaro Matsumoto) | public GitHub tag/archive fetched 2026-12-31; `rbs.gemspec`/`lib/rbs/version.rb` confirm `4.4.1` |
| `soutaro/rbs-inline` v0.14.0 | tag object `b8b995a1de2c928d481e91b9169592a7f080c483`; commit `67b34baa166c95f4cd67ee5df8b3ac7dc0f83d76`; released 2026-05-10 | archive `63e62c379933b21dd987630941b14d1f65edc6ea7a16122ff0977886c7487d1c`; source-tree digest `962ee6dbaa195051d936817d957db28cb48c0698a5ed497018177b74c39c2536`; MIT (`LICENSE.txt`; copyright 2024 Soutaro Matsumoto) | public GitHub tag/archive fetched 2026-12-31; `lib/rbs/inline/version.rb` confirms `0.14.0` |

Source-tree digest method matches F08: SHA-256 over sorted
`<file-sha256>  ./<path>\n` records in bytewise path order.

**Licensing recommendation:** elect the **2-clause BSD** branch for
RBS-derived material, preserving copyright/BSDL notice, and MIT attribution for
`rbs-inline`-derived material. Do not commit full upstream `core/`, `stdlib/`,
or test trees; use only filtered/curated derived signatures and minimal
per-file-verified fixture excerpts with NOTICE updates.

## 2. RBS 4.4.1 language/parser facts

- **Implementation architecture (confirmed-public):** the pinned RBS parser is
  a C extension: `src/parser.c` (4,350 lines), `src/lexer.re` (187 lines;
  generated `lexer.c`), `src/ast.c` (1,661 lines), headers under `include/rbs/`,
  and Ruby wrappers under `lib/rbs/parser*`. Entrypoints documented in
  `docs/architecture.md`: `parse_signature`, `parse_type`,
  `parse_method_type`. No `parser.y`/parser-generator grammar file is shipped;
  `docs/syntax.md` is the prose grammar reference and `schema/*.json` (9 files)
  defines AST shapes. Zilant owns its own pure-Go grammar implementation.
- **Schema categories (confirmed-public):** `schema/types.json` has 13 type
  definitions (`base`, `variable`, `classSingleton`, `classInstance`,
  `interface`, `alias`, `tuple`, `record`, `optional`, `union`,
  `intersection`, `proc`, `literal`); `schema/decls.json` defines 9 declaration
  categories (class/module/interface/type alias/constant/global/aliases);
  `schema/members.json` defines 8 member categories (method/variable/include/
  extend/prepend/attribute/visibility/alias); plus method-type/annotation/
  comment/location schemas.
- **Core syntax inventory (confirmed-public, `docs/syntax.md` + `src/lexer.re`):**
  - Types: class/interface/alias instances and type applications; singleton
    types; literal types (string/symbol/integer/boolean); unions,
    intersections, optionals; records; tuples; type variables; contextual bases
    `self`, `instance`, `class`, `bool`, `untyped`, `nil`, `top`, `bot`,
    `void`; proc types with optional params/self binding/block.
  - Method types: required/optional/rest/keyword/keyword-rest/block params,
    overloads with `|`, overload inheritance `...`, method type parameters,
    `self` binding.
  - Members: instance/class/global variables (`@x`, `self.@x`, `@@x`), instance/
    singleton/`self?` methods (`def self?` is module-function semantics),
    visibility modifiers/members, `attr_reader|writer|accessor` with optional
    ivar naming/omission, `include`/`extend`/`prepend` for class/interface
    names, aliases.
  - Declarations/generics: class/module/interface/type alias/constant/global,
    class/module aliases, `module-self` constraints, generic type parameters
    with `unchecked`, `in`/`out` variance, upper/lower bounds, default types,
    method generics, `use` directives with aliases/wildcards, comments,
    annotations `%a{...}`/`%a(...)`/`%a[...]`/`%a|...|`/`%a<...>`.
  - Identifier rules: the leading character distinguishing class names
    (`[A-Z]`), interface names (`_[A-Z]`), and type aliases (`[a-z]`) must be
    ASCII; later identifier characters and method/variable names may be
    non-ASCII (`docs/syntax.md`).
- **Encoding facts (confirmed-public, `docs/encoding.md`):** upstream RBS relies
  on Ruby's ASCII-compatible encoding handling; there is no file encoding
  directive; UTF-8 `\uXXXX` string type escapes translate only in UTF-8. Zilant
  v1 policy remains UTF-8/US-ASCII source with shared encoding/BOM/CRLF rules
  (D17/F09), not runtime locale-dependent decoding.
- **Test/fixture scale (confirmed-public):**
  - `test/rbs/parser_test.rb`: 1,235 lines / 49 tests; `type_parsing_test.rb`
    1,141 lines; `method_type_parsing_test.rb` 246 lines.
  - Official inline tests: `inline_parser_test.rb` 2,290 lines / 86 tests;
    `inline_annotation_parsing_test.rb` 586 lines / 30 tests;
    `inline_type_fingerprint_test.rb` 302 lines.
  - Entire upstream `test/` tree: 278 files / 2,245,920 bytes.
  - Upstream `core/`: 91 `.rbs` files / 2,418,414 bytes; rough declaration scan:
    323 class decls, 45 module decls, 82 interface decls, 39 type aliases,
    ~2,497 method defs. `stdlib/`: 167 `.rbs` files (184 files total) /
    2,350,872 bytes. Upstream CHANGELOG states RBS 4.4 targets CRuby 4.1; not
    suitable wholesale for DragonRuby/mRuby 3.0.
- **Parser tests cover encoding/lexical edge cases** including CRLF, bare CR,
  invalid UTF-8 comments, non-ASCII identifiers, and high-byte behavior
  (`test/rbs/parser_test.rb`). Zilant must map these cases to its own UTF-8 and
  diagnostic contracts rather than copying expected Ruby exception behavior.

## 3. Official RBS 4.4.1 inline vs legacy `rbs-inline` v0.14.0

**Official RBS 4.4.1 inline facts (confirmed-public):**
- Implementation uses Ruby **Prism** (`rbs.gemspec` requires Ruby >= 3.3 and
  `prism >= 1.6.0`; `lib/rbs/inline_parser.rb` has `Parser < Prism::Visitor`);
  comment association is in `lib/rbs/inline_parser/comment_association.rb`
  (leading block keyed by `node.start_line - 1`; trailing block keyed by
  `node.end_line`; enclosed blocks traversed between node lines). Zilant must
  reproduce equivalent behavior using M1 AST/comments without Prism.
- Official supported/limited features (`docs/inline.md`, official parser/AST):
  classes/modules with constant names, nesting, constant superclass/type
  applications; `module-self`; instance/singleton methods via `# @rbs` and
  `#:`; overloads (`|`/multiple `#:`/`...`), trailing `#:` return annotation,
  doc-style parameter/splat/double-splat/block/return annotations; unannotated
  methods inherit a super method type or default `(?) -> untyped`; attributes
  via trailing `#:`; single-constant `include`/`extend`/`prepend` with
  `#[...]` type args; instance-variable annotations in class/module; constants
  with literal inference/trailing type/doc comments; class/module aliases
  (`#: class-alias`/`#: module-alias`); `@rbs skip`.
- Official documented limitations: no generic class/module declarations; no
  method/attribute visibility or `module_function`; no `class << self`; no
  top-level methods/attributes; no non-self receiver `def obj.foo`; attributes
  are public; mixins accept one constant argument only; only class/module
  instance variables. Official `lib/docs/tests` contain no `# rbs_inline:` file
  directive handling (grep found none).
- Official `rbs --inline` loads Ruby files via Prism and imports all valid
  class/module/method/attribute/constant declarations even without annotations
  (`docs/inline.md` §Loading Ruby Files); Ruby syntax errors/non-importable code
  are warnings upstream. Zilant may deliberately treat malformed annotations as
  diagnostics and Ruby parsing separately per accepted M2 decisions.

**Legacy `rbs-inline` v0.14.0 facts (confirmed-public):**
- Gemspec requires Ruby >= 3.1, `prism >= 0.29`, `rbs ~> 4.0`; README marks the
  project prototype/not actively updated and planned deprecation after merge
  into RBS. Tests: 114 test methods / 2,792 lines across `test/rbs/inline/*.rb`.
- Published/implemented extensions (source/tests): visibility and
  `module_function` (`parser.rb` visibility/module_function handling;
  `writer_test.rb` visibility tests), `class << self` singleton-class bodies
  (`visit_singleton_class_node`), `alias_method` (`visit_alias_method_node`),
  `@rbs override`, `@rbs inherits`, `@rbs use`, generic parameters/classes/
  modules, annotated block declarations (`class_methods do`/BlockDecl), `@rbs!`
  embedded RBS, `%a{}/%a[]/%a()` annotations (multi-marker tokenizer), class
  instance vars `self.@ivar`, file opt-in/opt-out directives
  (`# rbs_inline: enabled/disabled`, default opt-in in upstream), and
  `Data.define`/`Struct.new` assignment declarations with attribute comments
  and `%a{rbs-inline:...}` modifiers (`parser.rb`/`writer_test.rb`).
- Legacy marker/parser code: `lib/rbs/inline/annotation_parser.rb`,
  `annotation_parser/tokenizer.rb`, `ast/annotations.rb`, `ast/declarations.rb`,
  `ast/members.rb`, `parser.rb`, `writer.rb`; includes annotation tags for
  return/param/splat/double-splat/block/type-assertion/type-application/
  skip/inherits/override/use/generic/embedded/ivar/class/module/module-self/
  arbitrary `%a`.

**Zilant Inline RBS v1 adoption facts/notes:**
- Adopt official RBS 4.4.1 inline base plus the F01-listed legacy extensions
  (visibility/module_function, `class << self`, `alias_method`, override,
  inherits, use, generics, annotated block declarations, `@rbs!`, `%a`,
  `self.@ivar`, directives, conditional Data/Struct) as a deliberate documented
  superset with no upstream tool compatibility claim.
- Zilant default differs from legacy upstream default: inline annotations are
  enabled by default and `# rbs_inline: disabled` opts a file out;
  `# rbs_inline: enabled` is accepted explicitly (F04 locked no toggle).
  Official RBS 4.4.1 itself does not parse this directive.
- `# @rbs!`/`%a`/`@rbs override`/`inherits`/`use`/generic/block-declaration
  semantics are legacy-defined; Zilant must pin exact behavior in
  `docs/inline-rbs-v1.md` before implementation. `%a{...}` remains attached
  metadata with Zilant-defined semantics.
- Official base has newer behavior also retained (class/module aliases,
  unannotated method type inheritance from a super method, doc-style
  annotations, method/attr/constant/ivars/mixins/skip).

## 4. Open facts/gaps for F13 requirements

- Exact curated fixture selection from upstream RBS/rbs-inline tests and
  per-file license/attribution review is not yet performed; upstream tests are
  Ruby test files, so F13 may adapt minimal fixture snippets into original
  synthetic MIT fixtures plus only verified-permissive imports with NOTICE.
- Upstream grammar authority is the combination of `docs/syntax.md`, C
  parser/lexer, schema JSON, and tests; no standalone grammar file exists. Any
  upstream behavior differences found during F13 implementation must be recorded
  in a conformance delta/fact section rather than guessed.
- Official inline parser depends on Prism; Zilant must specify association and
  declaration extraction over M1 AST/comments directly and record intentional
  differences (e.g., malformed annotation diagnostics, default enabled).
- Exact Inline RBS v1 standalone spec (comment association including blank-line
  and indentation boundaries, `# @rbs!` block scoping, `%a` attachment,
  directives placement/duplicates, Data/Struct conditional semantics) remains
  to be authored as an F13 deliverable.
- Maintainer-only differential runs against pinned upstream RBS/rbs-inline
  parsers may be optional; required CI uses committed fixtures only and no Ruby.
- No upstream core/stdlib signatures are bundled wholesale; exact curated
  subset and attribution list are owned by F14 requirements.
