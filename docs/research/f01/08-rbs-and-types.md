# 08 — RBS and Type-Signature Facts

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- Additional public sources are cited with URLs/revisions and access date 2026-12-30.

## 1. Local SDK facts

- **F01-RBS-01 (`confirmed-source`)** — The SDK contains **no `.rbs` files**
  (`find $SDK/docs $SDK/samples $SDK/mygame -name '*.rbs'` returned none).
- **F01-RBS-02 (`confirmed-source`)** — The runtime is mRuby `3.0.0` plus ten
  DragonRuby patches (`include/mruby/version.h:40-55`; `docs/oss/mruby/*.patch`;
  see `03-language-and-parser.md`). The SDK does not document Ruby-level type
  signatures for mRuby core or DragonRuby APIs.
- **F01-RBS-03 (`confirmed-source`)** — `docs/oss/README.txt:1-3` says
  `docs/oss/dragon` is MIT-licensed; `docs/api` Markdown and docs prose are covered
  by SDK terms and are not marked MIT. RBS files authored by zilant should be
  original/curated with attribution where derived from upstream RBS.
- **F01-RBS-04 (`confirmed-source`)** — Comments are ignored by the mRuby engine
  for normal Ruby source; inline type annotations in comments are therefore
  runtime-safe syntax-wise in principle. No inline-RBS support exists in
  DragonRuby itself (zilant is the consumer); no SDK docs mention inline annotations.

## 2. Upstream RBS facts (public research, access 2026-12-30)

- **F01-RBS-05 (`confirmed-source`, public)** — `ruby/rbs` latest release at access
  time is **v4.4.1** (published 2026-12-28), repository default branch `master`
  pushed 2026-12-29 (GitHub API).
  - License: dual **2-clause BSDL or Ruby license** (`COPYING`, `BSDL` in repo root;
    GitHub license API reports `NOASSERTION` because of the dual custom terms).
  - Repository contains `core/` (e.g. `array.rbs`, `hash.rbs`, `string.rbs`,
    `numeric.rbs`, `kernel.rbs`, `object.rbs`), `stdlib/`, `lib/`, `sig/`, `test/`,
    `docs/`, `rust/`, `wasm/` (GitHub tree API).
  - `CHANGELOG.md` for 4.4.0 says core/stdlib signatures target **Ruby 4.1**
    (2026-12-23); this is much larger than DragonRuby's mRuby 3.0.0 subset.
  - RBS 4.3.0 (2026-12-11) added **`--inline`** to load inline RBS declarations
    from Ruby files (`CHANGELOG.md` 4.3.0 entry).
  - `docs/inline.md` documents inline RBS type declarations as comments (example
    `# @rbs (Integer, Integer) -> Integer` above a method), classes/modules, etc.;
    inline parser implementation is `lib/rbs/inline_parser.rb`
    (`lib/rbs/inline_parser/comment_association.rb`, tests
    `test/rbs/inline_parser_test.rb`, `test/rbs/inline_annotation_parsing_test.rb`).
- **F01-RBS-06 (`confirmed-source`, public)** — `soutaro/rbs-inline` latest release
  at access time is **v0.14.0** (published 2026-05-10), repository default branch
  `main`, license **MIT** (`LICENSE.txt`).
  - README states the maintainer is implementing inline RBS syntax in the `rbs`
    gem itself, the repo is **not actively updated**, and `rbs-inline` is a
    prototype planned for deprecation after merge; Steep >= 1.8.0.dev is noted for
    `#:` syntax conflicts.
  - README shows `# rbs_inline: enabled` marker, `# @rbs ...` declarations,
    trailing `#: Type` annotations, and `#:` method type shorthand.
  - Repository contains `lib/rbs/inline/annotation_parser.rb`,
    `annotation_parser/tokenizer.rb`, `ast/*`, `parser.rb`, `writer.rb`, and tests
    under `test/rbs/inline/`.
- **F01-RBS-07 (`confirmed-source`, public)** — RBS `core/` and `stdlib/` are
  CRuby-targeted (Ruby 4.1 at RBS 4.4.1). No official mRuby-targeted RBS collection
  was found in these repositories; mRuby 3.0.0’s available core classes/methods
  differ from CRuby and DragonRuby adds runtime APIs (see `02-api-and-docs.md`).
  Therefore bundling upstream RBS `core/` wholesale would be wrong for DragonRuby
  completion and linting.

## 3. Version pinning and inline dialect decision (recorded 2026-12-30)

- **F01-RBS-08 (`confirmed-source`, decided):**
  - Pin the RBS **language grammar** to **RBS 4.4.1** (tag `v4.4.1`, release
    2026-12-28). It is the current stable release and includes official inline RBS
    support.
  - Use **RBS 4.4.1 official inline syntax** as the base of the comment-based
    inline dialect.
  - Define **Zilant Inline RBS v1** as a deliberate, documented, versioned
    **superset**: RBS 4.4.1 official inline syntax plus selected extensions taken
    from legacy `rbs-inline` v0.14.0 (`soutaro/rbs-inline@v0.14.0`, MIT).
    Because zilant parses and interprets annotations itself and does not emit RBS
    for Steep or the `rbs` CLI, mixing the two is safe; zilant makes **no upstream
    tool compatibility claim**. Semantics of extensions are owned by zilant's type
    model and documented in the dialect spec.
  - **Included legacy/rbs-inline v0.14.0 extensions** (absent from official RBS
    4.4.1 inline per `docs/inline.md` limitations and `lib/rbs/ast/ruby/*`):
    1. Visibility and `module_function`: `private`/`public` (bare/block/argument
       forms) and `module_function` on method declarations, plus visibility for
       attributes.
    2. Singleton-class bodies: `class << self ... end`.
    3. `alias_method` declarations (emitted as RBS `alias` members).
    4. `# @rbs override` (`overloading` method entry without restating a signature).
    5. `# @rbs inherits T` (explicit/overriding superclass, including generic args).
    6. `# @rbs use ...` top-level RBS `use` directives (wildcards and `as` aliases).
    7. `# @rbs generic ...` type parameters (variance/bounds/comments) and generic
       class/module declarations via `# @rbs class` / `# @rbs module`.
    8. **Annotated block declarations:** `# @rbs class Name` / `# @rbs module Name`
       on Ruby `do ... end` blocks (e.g. `class_methods do`), supporting generic
       parameters, superclass, and module self-types. Semantics recorded:
       - Annotated block becomes a named class/module declaration containing its
         annotated definitions.
       - Unannotated blocks are transparent inside an enclosing class/module (their
         definitions belong to the enclosing declaration) and produce no declaration
         at top level.
       - `# @rbs skip` on a block suppresses it.
       Reference: legacy `test/rbs/inline/parser_test.rb#test_block_parsing`.
    9. `# @rbs!` embedded RBS declarations at file/class/module scope.
    10. `%a{...}` / `%a[...]` / `%a(...)` arbitrary RBS annotations attached to
        methods/declarations (preserved/attached; zilant-defined semantics where
        used; legacy `rbs-inline:new-args=required` and
        `rbs-inline:readonly-attributes=true` only relevant if Data/Struct support
        is enabled).
    11. Class-instance variable annotations `# @rbs self.@ivar: T` (in addition to
        instance variables `@ivar: T`).
    12. File directives `# rbs_inline: enabled` / `# rbs_inline: disabled` and
        opt-in/opt-out behavior. Zilant default: inline annotations enabled;
        `disabled` opts a file out; `enabled` accepted as explicit marker.
    13. `Data.define` / `Struct.new` constant assignments with per-attribute `#:`
        types and `keyword_init`/readonly/new-args flags. **Conditional:** verify
        whether `Struct`/`Data` exist in the target DragonRuby/mRuby profile before
        committing to semantic support; syntax can be parsed regardless.
  - **Official-only features retained** (RBS 4.4.1 base, absent from legacy
    v0.14.0): class/module aliases (`#: class-alias`, `#: module-alias`), official
    `--inline` behavior/documentation, and newer inline parser semantics (e.g.
    unannotated override signature inheritance).
  - **Source comparison evidence inspected (2026-12-30):**
    - Official: `ruby/rbs@v4.4.1` `docs/inline.md`, `lib/rbs/inline_parser.rb`,
      `lib/rbs/inline_parser/comment_association.rb`, `lib/rbs/ast/ruby/*`, tests
      `test/rbs/inline_parser_test.rb`, `test/rbs/inline_annotation_parsing_test.rb`.
    - Legacy: `soutaro/rbs-inline@v0.14.0` `lib/rbs/inline/parser.rb`,
      `annotation_parser.rb`, `ast/annotations.rb`, `ast/declarations.rb`,
      `ast/members.rb`, `writer.rb`, `test/rbs/inline/*`, `README.md`.
  - Design §3.5 and §4.9 updated to reference this decision.
- **F01-RBS-09 (`confirmed-source`, public)** — Fixture/test sources:
  - RBS repo tests under `test/` (`test/rbs/...`, core/stdlib tests, test fixtures
    under `test/assets/`), license dual BSD-2-Clause/Ruby terms.
  - rbs-inline repo tests under `test/rbs/inline/`, MIT license; particularly useful
    for legacy extension conformance (`test_block_parsing`, visibility, Data/Struct,
    annotation parser tests).
  - Both repositories include fixtures that can be referenced/adapted with
    attribution under their permissive licenses; prefer original synthetic fixtures
    for committed zilant tests unless vendoring upstream fixtures with a
    manifest/license notice.
- **F01-RBS-10 (`decided` 2026-12-30, F01-GAP-11; supersedes earlier observed
  plan):** Bundled mRuby core signatures are a curated per-engine-profile subset,
  not full CRuby core:
  - Reuse the reconstructed patched-mRuby reference (F01-GAP-08/F01-LANG-25..29) to
    produce a versioned `mruby-core-profile` inventory with per-entity availability
    `available`/`absent`/`uncertain` + provenance; DragonRuby additions
    (`docs/oss/dragon`) are DragonRuby API/extension entities, not mRuby core.
  - Curate RBS core subset using upstream RBS 4.4.1 `core/` only as type reference
    (dual BSD-2-Clause/Ruby license; attribution/notices), filtered/adapted to
    mRuby 3.0 + patches; no Ruby 4.1-only classes/methods/overloads wholesale.
  - Every available core class/module gets a declaration; every method gets a
    curated signature or explicit `untyped`/deferred status; uncertain/native
    methods remain `untyped` rather than invented types. RBS joins metadata via
    entity/contract IDs; CI cross-validates names/signatures/availability.
  - Availability semantics: available → completion/signature/type-check; absent →
    no completion and `mruby/*` unavailable-API lint only on definitive evidence;
    uncertain → no lint, excluded from default guaranteed completion/signature
    help, listed in coverage.
  - Closed by F01-LANG-25..29 in `03-language-and-parser.md` and design §3.4/§3.5/
    §3.7; deliverables/handoff: `mruby-core-profile` snapshot, curated RBS subset
    with notices, coverage report, validation fixtures for F14/F15/F27.
- **F01-RBS-11 (`open`)** — Upstream drift policy: pin RBS 4.4.1 grammar and
  legacy `rbs-inline` v0.14.0 as the Zilant Inline RBS v1 reference; revisit/pin
  per zilant release rather than tracking upstream automatically. RBS grammar
  features beyond mRuby-compatible code still need to be accepted in `.rbs` files
  (RBS is zilant’s type language, independent of mRuby syntax at runtime).

## 4. Open gaps

- **F01-GAP-33 (resolved 2026-12-30):** Inline spec decision recorded as Zilant
  Inline RBS v1 (RBS 4.4.1 official base + legacy `rbs-inline` v0.14.0 extensions).
  Follow-up for F13/F14: promote to a standalone dialect spec, port conformance
  tests with attribution, and verify Data/Struct availability in DragonRuby/mRuby.
- **F01-GAP-34 (resolved 2026-12-30):** No official mRuby core RBS set; curation
  policy/scope recorded in F01-RBS-10 and F01-LANG-25..29, execution owned by
  F14/F15.
- **F01-GAP-35 (resolved policy 2026-12-30):** RBS 4.4.1 dual BSD-2-Clause/Ruby
  attribution/notice plan recorded for derived signatures/fixtures; rbs-inline
  tests MIT; manifest/notice execution in F14/F15/release.
