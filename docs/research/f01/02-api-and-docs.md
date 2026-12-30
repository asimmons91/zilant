# 02 — API Catalog and Documentation Sources

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`

## 1. Source inventory and measurements

Measured on 2026-12-30 from the local SDK:

| Source | Measurements | Notes |
|---|---|---|
| `$SDK/docs/api/*.md` | 15 files, 8,614 lines, 544 Markdown headings | Prose + Ruby snippets; files: `array, audio, cvars, easing, events, geometry, grid, inputs, layout, numeric, outputs, pixel_arrays, runtime, state, zlib` |
| `$SDK/docs/oss/dragon/**/*.rb` | 71 Ruby files, 24,360 lines | MIT-licensed open-source DragonRuby Ruby code; rough grep counts: 2,098 `def ` lines, 240 `class`/`module` lines, 96 `def docs_` methods |
| `$SDK/docs/api/outputs.md` | 1,068 lines, 47 headings | Documents `outputs` collections, sprite properties, render targets, shaders (older shader section) |
| `$SDK/docs/api/runtime.md` | 1,777 lines, 171 headings | Documents runtime functions, file APIs, tier sections |
| `$SDK/docs/api/inputs.md` | 1,223 lines, 134 headings | Documents input APIs |
| `$SDK/samples/**` | 228 `app/main.rb` apps, 269 `.rb` files | Real game/sample corpus; many are permissively licensed (see `09-fixtures-and-licensing.md`) |
| `$SDK/mygame/app/main.rb`, `repl.rb` | Default user game source | Entry point documented by `README.txt:3` |

### Source facts

- **F01-API-01 (`confirmed-source`)** — `$SDK/docs/oss/README.txt:1-3` says the
  parts of DragonRuby Game Toolkit in `docs/oss` are open sourced under the MIT
  License and points to
  `https://github.com/dragonruby/dragonruby-game-toolkit-contrib`. Individual files
  under `docs/oss/dragon/` carry an `MIT License` header (e.g. `docs.rb:1-4`,
  `args.rb:1-4`, `outputs.rb:1-4`).
- **F01-API-02 (`confirmed-source`)** — `docs/oss/dragon/` contains Ruby-level
  implementations/modules for core API surface and helpers, including:
  - `GTK::Args` attributes: `cvars`, `inputs`, `outputs`, `audio`, `grid`,
    `recording`, `geometry`, `state`, `temp_state`, `runtime` (aliased `gtk`),
    `passes`, `wizards`, `layout`, `easing`, `string`
    (`$SDK/docs/oss/dragon/args.rb:6-26`).
  - `GTK::Outputs`, `TopLevelOutputs`, `RenderTargetOutputs`, output collection
    classes (`outputs.rb:39-376,409-...`), `GTK::Sound` (`outputs.rb:9-36`),
    `AudioHash < Hash` (`args.rb:332-...`).
  - Other API modules/files: `inputs.rb`, `keyboard.rb`, `mouse.rb`,
    `controller.rb`, `geometry.rb`, `grid.rb`, `layout.rb`, `easing.rb`,
    `entity.rb`, `attr_sprite.rb`, `attr_line.rb`, `attr_label.rb`, `attr_dr.rb`,
    `numeric.rb`, `string.rb`, `runtime/*.rb`.
  - There is no `array.rb` file in `docs/oss/dragon`; `array_docs.rb` exists and
    `Array` is extended in native/other code (gap).
- **F01-API-03 (`confirmed-source`)** — Documentation is served from Markdown via
  `DocsOrganizer` helpers:
  - `DocsOrganizer.class_sort_order` lists documented classes:
    `GTK::ReadMe`, `GTK::Outputs`, `GTK::Inputs`, `GTK::Runtime`,
    `GTK::Geometry`, `GTK::Args`, `GTK::Layout`, `GTK::Grid`, `Array`, `Numeric`,
    `Kernel` (`docs/oss/dragon/docs.rb:27-41`).
  - `DocsOrganizer.find_methods_with_docs` finds `docs_*` methods on classes
    (`docs.rb:72-79`); `get_docsify_content` loads sections of Markdown files by
    heading (`docs.rb:81-150`).
  - Class doc helper files use e.g. `DocsOrganizer.get_docsify_content path:
    "docs/api/outputs.md", heading_level: 1, heading_include: "Outputs"`
    (`outputs_docs.rb:6-16`; `args_docs.rb:16-30`).
- **F01-API-04 (`confirmed-source`)** — The DragonRuby runtime contains its own
  weak autocomplete helper (`docs/oss/dragon/runtime/autocomplete.rb:80-168`). Its
  lookup table and filtering show API roots (`args`, `inputs`, `outputs`,
  `geometry`, `layout`, `state`, `keyboard`, `controller_*`, `$gtk`/`gtk`, `mouse`,
  etc.), but it is string/dot-based and not a complete structured API catalog.
- **F01-API-05 (`observed`)** — `docs/oss/dragon` is not a complete snapshot of
  runtime behavior: for example `runtime/hotload.rb:109` lists
  `dragon/runtime/shaders.rb`, but no such file exists under `docs/oss/dragon/`
  (`find $SDK/docs/oss/dragon -iname '*shader*'` returned none). Native/FFI APIs
  such as `@ffi_misc.version_pro?` (`runtime/developer_support.rb:21-23`),
  `@ffi_mrb.parse` (`runtime/require.rb:44-49,355`), and `@ffi_file.*` are not
  implemented in the Ruby OSS files.
- **F01-API-06 (`observed`)** — `docs/api` is prose-first, not a structured schema:
  - Headings describe concepts and examples; properties are often bullet lists
    inside sections (e.g. sprite properties and required keys in
    `docs/api/outputs.md:291-323`; label fields in `:685-770`; audio keys in
    `docs/api/audio.md:1-135`).
  - Similar concepts are grouped into one Markdown file (for example
    `docs/api/runtime.md` has 171 headings covering many distinct functions and
    includes a tier section at `:314-335` and developer support functions at
    `:1187-1210`).
  - There are no machine-readable signatures/arity tables accompanying the docs.

## 2. Documentation discrepancies and staleness

- **F01-API-07 (`confirmed-source`, stale docs)** — `docs/api/outputs.md:927-1080`
  documents an older shader API (`shader_path`, `shader_uniforms`, `shader_tex1..15`,
  GLSL ES2 syntax) while current samples use HLSL `.hlsl` files, `outputs.shader = {
  path: ..., textures: ..., uniforms: ... }`:
  - `$SDK/samples/14_shaders/01_hello_world/app/main.rb:1-10`
  - `$SDK/samples/14_shaders/02_flow_like_water/app/main.rb:46-49`
  - `$SDK/samples/14_shaders/04_uniforms/app/main.rb:9-16`
  - `$SDK/docs/oss/dragon/outputs.rb:931-961`
  Therefore docs prose must not be treated as the sole source of truth.
- **F01-API-08 (`confirmed-source`)** — `docs/api/cvars.md:29` lists `devname`, while
  sample/example/guide config files use `devtitle`
  (`mygame/metadata/game_metadata.txt:17`,
  `mygame/metadata/game_metadata.example-lowres.txt:23`,
  `docs/guides/deploying-to-itch.md:35-40`).
- **F01-API-09 (`confirmed-source`)** — `docs/api/cvars.md` misses metadata keys
  used by code/samples (notably `shaders=true`; see `05-config-schemas.md`).
- **F01-API-10 (`confirmed-source`)** — Some docs have stale labels/descriptions:
  example `docs/api/outputs.md:750-751` mentions `scale_quality_enum` defaulting to
  game metadata; `docs/api/cvars.md:37` lists scale-quality meanings differently
  from `game_metadata.txt:62-68`.

## 3. Extraction feasibility and recommended strategy

### What can be extracted mechanically

- Ruby-level class/module/method/constant declarations, `attr_accessor`/`alias_method`
  patterns, keyword arguments/defaults, and comments from `docs/oss/dragon/*.rb`
  (MIT source) with a custom Ruby parser (which zilant is building anyway).
- Method names and rough docs/lifecycle hints from Markdown headings and references
  in `*_docs.rb`, plus examples from `samples/**/app/*.rb`.
- `docs/api/*.md` content can be used to identify documented public APIs and
  tier/deprecation warnings; only original summaries may be bundled (locked
  decision).

### What cannot be extracted mechanically or has gaps

- **F01-API-11 (`observed`)** — Native/FFI method set: many runtime methods are
  exposed through FFI objects (`@ffi_mrb`, `@ffi_misc`, `@ffi_file`, window/audio/
  render FFI) or C-level engine bindings; the SDK does not include a machine-readable
  list of all Ruby methods exposed by the native runtime. `include/dragonruby.h` and
  `include/dragonruby.h.inc` exist for C extensions, not a game-API catalog.
- **F01-API-12 (`observed`)** — mRuby core API additions are split across
  `docs/oss/dragon/{string,numeric,...}.rb` (MIT) and native methods; full mruby
  core signatures need mruby 3.0.0 source + DragonRuby patch inspection (F01-R5).
- **F01-API-13 (`observed`)** — Parameter metadata is often only in prose/examples:
  arity, optional/keyword keys, allowed enum values, defaults, and return types are
  inconsistent between Markdown, Ruby implementation, and samples (for example
  `outputs.shader`/`uniforms` vs old docs; `scale_quality` values; `devtitle`).
  Extraction needs a curated overlay schema and validation against samples/tests.
- **F01-API-14 (`observed`)** — Aliases/deprecated/renamed APIs exist (e.g.
  `Args#gtk` alias for `runtime` `args.rb:21`; `args.rb` includes
  `ArgsDeprecated`; `outputs.rb` includes `FlatArrayDeprecated`, `Outputs` has
  methods raising rename errors like `render_targets`/`rts` at `outputs.rb:922-928`).
  Deprecation/alias mapping needs source + docs + changelog curation.

### Recorded extraction/curation decision for F05 (2026-12-30, F01-GAP-04)

- **F01-API-15 (`decided`):** Documented public API is the authority for the API
  catalog, not OSS-source completeness. Sources and roles:
  1. **OSS Ruby source (`docs/oss/dragon/*.rb`, MIT):** automated extraction of
     Ruby-declared classes/modules/methods/constants/aliases as structural facts.
  2. **`docs/api/*.md`:** documented candidates and source for original summaries;
     Markdown parsing finds candidate entities/headings/code identifiers, followed
     by curated mapping to canonical Ruby names. Never copy prose into the bundle.
  3. **Samples (`samples/**`, `docs/samples/**`):** validation/examples and gap
     discovery only; never authority for API existence or tier.
  4. **Native/FFI leads:** `@ffi_*` usages in OSS and missing runtime files referenced
     by OSS (e.g. `runtime/shaders.rb`) are candidate leads only.
- **F01-API-16 (`decided`):** Native/FFI/runtime-missing entities enter a curated
  overlay with:
  - canonical entity ID (e.g. `Kernel#tick_count`, `DR.read_file`,
    `GTK::Args#outputs`), kind, owner/namespace, alias entries, stable RBS join ID
  - structural contract only when documented (arity, keyword keys, enums); otherwise
    signature `untyped`/unknown — never invent arity
  - original concise docs summary, provenance/help reference (e.g.
    `docs/api/runtime.md:...`), tier/version/lifecycle status under the uncertainty
    model, native/FFI flag
  - confidence/source status: `oss-verified`, `doc-only-curated`, or `inferred-gap`.
- **F01-API-17 (`decided`):** Metadata CI coverage/gap reports include:
  documented public APIs with no entity mapping, OSS entities excluded as internal,
  OSS-referenced native/FFI names / missing runtime files unresolved, and entities
  with unknown signatures. API-contract lint rules use only structural fields marked
  authoritative. Native/FFI overlay entries require source citation and review
  sign-off.
- **F01-API-18 (`decided`):** Binary reverse-engineering/string scraping is
  prohibited (EULA/noisy). Zilant has no runtime engine dependency. An optional
  maintainer-only introspection probe (licensed environment) requires explicit
  approval, is never shipped, and is never required by CI or users; it may only
  reconcile completeness/arity, not replace docs/tier/version curation.
- **Entity IDs:** canonical Ruby names (e.g. `GTK::Args#outputs`,
  `GTK::Outputs#sprites`, `Kernel#tick_count`) with explicit aliases and stable RBS
  join IDs; never derived from Markdown headings.

### Recorded docs↔entity mapping decision (2026-12-30, F01-GAP-05)

- **F01-API-19 (`decided`):** Use a hybrid docs mapping pipeline: automated
  candidate discovery (heading paths/anchors/line ranges and code identifiers)
  followed by a reviewed mapping overlay; never auto-publish unverified links.
- **F01-API-20 (`decided`):** Each doc reference records file, heading path,
  anchor/line range, profile/version, mapping target(s) (canonical entity IDs and/or
  structural contract fields), status, reviewer, and provenance/help reference.
  Statuses: `mapped`, `partial`, `concept` (doc-only explanation, no entity),
  `stale` (describes old/nonexistent API), `unmapped`. Only `mapped`/`partial`
  entries feed entity docs; other statuses appear in coverage reports.
- **F01-API-21 (`decided`):** Property/hash-key sections (e.g. sprite `###
  Properties`, label fields, audio hash keys) map to structural contract fields on
  the owning entity/type, not invented methods; if the field is not modeled, record
  a doc/contract gap rather than creating a fake entity.
- **F01-API-22 (`decided`):** Summaries are original concise text written during
  curation from mapped sections (never copied prose); doc section reference stored
  as provenance/help URI. Multi-entity sections split into per-entity summaries or
  shared context explicitly. Candidate generation is advisory; samples/OSS source
  validate identifier existence but sample usage is not API authority (F01-API-15
  policy).
- **F01-API-23 (`decided`):** Stale/conflicting detection: sections whose
  identifiers are absent from OSS/docs/samples or contradict current code/samples
  (e.g. old shader headings, `devname`) are flagged `stale` and linked to
  discrepancy/gap records; they never map to current entities.
- **F01-API-24 (`decided`):** Metadata CI gates report doc sections by status
  (`mapped`/`partial`/`concept`/`stale`/`unmapped`), public entities without
  summaries/doc references, mapped refs with unresolved/conflicting entity/alias
  IDs, property/contract doc gaps, and mapping entries lacking reviewer/source
  provenance. Entity ID rule remains canonical Ruby names + aliases + stable RBS
  join IDs; Markdown headings never define IDs.

### Recorded structured call-contract decision (2026-12-30, F01-GAP-06)

- **F01-API-25 (`decided`):** Metadata owns structured callable/hash/tuple/enum
  contracts separately from bundled RBS types (RBS owns type signatures; both join
  via canonical entity/contract IDs; CI cross-validates; no duplicated type
  ownership).
- **F01-API-26 (`decided`):** Method callable contracts record positional
  required/optional params, rest positional, required/optional keyword keys, rest
  keyword, block param, arity min/max, overloads/variants, and defaults when
  documented. Status/confidence: `exact` (extracted from Ruby `def`), `curated`,
  `partial`, or `unknown`. Native/unknown methods have no arity/keyword enforcement
  while still allowing name completion/hover/docs.
- **F01-API-27 (`decided`):** Hash/options and tuple/array primitive schemas have
  stable schema IDs, owning/referenced entities, fields with required/optional,
  types/allowed values/enums, defaults, aliases/deprecated keys, and
  `additional_keys` = `allowed`/`forbidden`/`unknown` (default `unknown`). Only
  closed schemas (`forbidden`) can produce unknown-key diagnostics/completion
  filtering. Hash/tuple schema fields get stable IDs for docs mapping and rules.
- **F01-API-28 (`decided`):** Enum/value domains are closed only when explicitly
  documented or source-enforced; otherwise `unknown` (no invalid-value
  diagnostics). Provenance/confidence are stored per contract and per field, with
  profile/version and lifecycle metadata. Samples validate schemas/enums but are
  never the authority (F01-API-15 policy).
- **F01-API-29 (`decided`):** Source precedence/validation: Ruby `def` extraction
  is authoritative for Ruby-declared callable structure; docs/tables are candidates
  for hash/enum contracts; samples are validation only. CI cross-checks RBS vs
  contracts, validates closed schemas/enums against the sample corpus, runs golden
  contract snapshots, and reports coverage: exact/curated/partial/unknown call
  contracts, hash/tuple schema/field coverage, docs property gaps, samples using
  keys not in modeled schemas (candidate leads only), and entities lacking RBS
  links.
- **F01-API-30 (`decided`):** Consumer behavior: signature help/completion use
  known contracts (mark optional/required/enum values) and still assist with
  partial contracts without blocking unknown extras. API-contract lint rules fire
  only on authoritative, provably mismatched shapes (exact arity, missing required
  keyword/hash key, unknown key on closed schema, invalid enum on closed domain);
  dynamic/splat/unknown call shapes are skipped. Contract rules ship incrementally
  with documented coverage; unknown/partial fields never yield diagnostics.

### Recorded documentation licensing/use decision (2026-12-30, F01-GAP-07)

- **F01-API-31 (`decided`):** SDK documentation (`docs/api/*.md`, guides,
  `docs/samples/*.md`) is EULA-governed and **not assumed MIT**; never commit or
  embed SDK docs files in the zilant repo or release artifacts. Optional help URIs
  may store public docs URLs as text metadata; no runtime fetching/network and no
  mirroring/scraping into the binary.
- **F01-API-32 (`decided`):** Docs are used only as research/fact sources with
  citations: API names, entity IDs, parameter/keyword/key names, enum/allowed
  values, defaults, tier/deprecation/lifecycle/version facts, and behavioral facts
  may be recorded. Summaries must be original zilant-authored text with doc-section
  provenance; no copied sentences/paragraphs or mirrored doc structure. Metadata
  records summary provenance and original-summary status; review/CI checks flag
  copied prose/long excerpts.
- **F01-API-33 (`decided`):** Code examples in metadata/fixtures are original
  synthetic examples or verified MIT/OSS/permissive sources with attribution
  (e.g. `docs/oss/dragon`, permissively licensed samples, synthetic fixtures).
  Do not copy `docs/api` code blocks verbatim unless that exact example is verified
  under a permissive license; docs code is not assumed MIT.
- **F01-API-34 (`decided`):** If bundling upstream docs text, screenshots, or
  substantial examples is desired later, obtain explicit redistribution permission
  or verified permissive licensing, add attribution/license notices, update the
  provenance/license manifest, and complete release legal review. F01 findings are
  engineering notes, not legal advice.

## 4. Representative API surface observations (candidate entities)

- **Arguments object:** `args.outputs`, `args.inputs`, `args.state`, `args.audio`,
  `args.geometry`, `args.layout`, `args.grid`, `args.runtime`/`args.gtk`,
  `args.events`, `args.cvars`, `args.passes`, `args.temp_state`, `args.string`,
  `args.easing` (`docs/oss/dragon/args.rb:10-26`).
- **Outputs:** `solids`, `sprites`, `labels`, `lines`, `borders`, `primitives`,
  `debug`, `screenshots`, `static_*`, render targets via `args.outputs[:name]`,
  `shader` (`docs/oss/dragon/outputs.rb:414,993-1024`; docs/api/outputs.md).
- **Inputs:** keyboard, mouse, controller/controller_one, HTTP requests, touch,
  etc. (`docs/api/inputs.md`; `docs/oss/dragon/inputs.rb`).
- **Core extensions:** `Array`, `String`, `Numeric`, `Kernel`, `Math`,
  `GTK::Geometry`, `GTK::Grid`, `GTK::Layout`, `GTK::Easing`, `GTK::Entity`.
- **Runtime helpers:** file APIs (`DR.read_file`, `DR.write_file`, etc.), JSON/XML,
  console, wizards, recording, tests, HTTP server, autocomplete helpers.

## 5. Open gaps

- **F01-GAP-04 (resolved 2026-12-30):** Native/FFI API inventory handled via
  documented-public-API authority + curated native/FFI overlay + coverage reports
  (F01-API-15..18, design §2.1/§2.7). Optional maintainer-only probe requires
  explicit approval; not a dependency.
- **F01-GAP-05 (resolved 2026-12-30):** Docs↔entity mapping policy recorded in
  F01-API-19..24 and design §2.1/§2.7: hybrid candidate discovery + curated mapping
  overlay with statuses, provenance, stale detection, and CI coverage gates.
- **F01-GAP-06 (resolved 2026-12-30):** Structured contract model/overlay policy
  recorded in F01-API-25..30 and design §2.1/§2.7: callable/hash/tuple/enum schemas,
  completeness/confidence states, source precedence, validation, coverage reports,
  and conservative consumer behavior.
- **F01-GAP-07 (resolved 2026-12-30):** Documentation licensing/use policy recorded
  in F01-API-31..34 and design §2.1/§2.2/§2.7: SDK docs never committed/embedded;
  facts with citations allowed; original summaries with provenance; original or
  verified permissive examples only; external help URIs optional; permission/license
  review required for any upstream text/examples bundle.
