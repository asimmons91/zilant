# F14 — mRuby Core Profile and Signature Curation Research Facts

- **Captured:** 2026-12-31
- **Status:** Milestone 2 F14 fact-pinning research spike plus implemented F14
  artifacts. Sections 3–5 retain the pre-implementation planning scan/baseline
  as historical context; section 6 records the committed derived artifacts and
  current counts.
- **Machine-readable source pins:** [`source-manifest.yaml`](source-manifest.yaml)
- **Related:** `docs/research/f08/delta-manifest.json`,
  `docs/research/f01/03-language-and-parser.md`,
  `docs/research/f01/08-rbs-and-types.md`, `docs/DESIGN.md` §§3.4–3.5.

## 1. Reconstruction and build evidence

- **mRuby base pin (derived from F08 manifest):** upstream `mruby/mruby` tag
  `3.0.0`, commit `0f45836b5954accf508f333f932741b925214471`; archive SHA-256
  `09a3430ebe65eadfbd9efdfd0b260bbb6fd75f25dee263324520ca541143553f`;
  source-tree digest `528cdc1c255634f6488738186e10771de4cbffb2993c3a6569c51238aaefdfb9`;
  MIT license, copyright 2010-2021 mruby developers.
- **DragonRuby 7.25 patch series (derived from F08 manifest):** ten patches
  `dragonruby-mruby-1..10.patch` with hashes/order recorded in
  `docs/research/f08/delta-manifest.json`. Maintainer reconstruction applied
  normalized external-workspace copies (path-prefix/trailing-newline
  normalization after original SHA-256 verification; patch 7 duplicate diff
  hunks skipped) and produced a patched source tree digest
  `bbfdbbe623532d022afcca8d7834393d6081c679ad15765f10e3d1a02ee422a0`
  over 454 files (excluding `.git`), matching M1 reconstruction procedure.
- **Patches touch these gems:** `mruby-compiler` (patches 1/6/7/9),
  `mruby-io`, `mruby-random`, `mruby-time` (patch 1; random also patch 3),
  `mruby-array-ext`, `mruby-enum-ext`, `mruby-enumerator` (patch 2). All are
  members of upstream mruby's default gembox composition.
- **Default upstream build config facts (confirmed-public, pinned mruby):**
  `build_config/default.rb` loads `default.gembox`; `default.gembox` composes
  `stdlib`, `stdlib-ext`, `stdlib-io`, `math`, `metaprog` plus bin gems
  (`mruby-bin-mrbc`, `mirb`, `mruby`, `strip`, `config`) = 37 gems total.
  - `stdlib`: array/hash/string/numeric/range/proc/symbol/object ext,
    compar-ext, objectspace, fiber, enumerator, enum-lazy, toplevel-ext,
    kernel-ext, class-ext.
  - `stdlib-ext`: pack, sprintf, time, **struct**, random.
  - `stdlib-io`: io, socket, print.
  - `math`: math, rational, complex.
  - `metaprog`: metaprog, method, eval, compiler.
- **DragonRuby-specific build evidence gap (confirmed-source limitation):**
  the local SDK `docs/oss/mruby/` contains only the ten patches and
  `dragonruby-mruby.readme.txt`; no `build_config.rb`, gembox, `mrbgem.rake`, or
  linked-gem manifest is shipped. The readme recipe checks out upstream 3.0.0,
  applies patches, and runs `rake` (which uses upstream default build config).
  Patches modify only gems present in default gembox, and MIT OSS
  `docs/oss/dragon` runtime code uses File/IO/Time/Math/GC/Proc/Range
  (`File.join`, `File.dirname`, `File.expand_path`, `File.extname`, `IO.popen`,
  `Time.now/new`, `rand`, etc.). **Conclusion:** upstream default gembox is the
  strongest static baseline, but exact DragonRuby custom gembox/build flags are
  not proven; gem-dependent availability must be curated with evidence and
  `uncertain` where not proven.

## 2. `Struct` / `Data` and core-gem findings

- **`Data` (confirmed-source):** upstream mruby 3.0.0 has no Ruby-level `Data`
  class or `Data.define`; `grep` finds only internal VM C `MRB_TT_DATA`/
  `mrb_data_*` macros and a `struct RData` internal type. No `mruby-data` gem is
  present in upstream `mrbgems/`; local SDK patches add no `Data` class; OSS
  `docs/oss/dragon` has no `Data.define`/`Data` class usage. Expected profile
  status for 7.25: **absent/unsupported** (subject to final F14 reference-build
  confirmation). Zilant Inline v1 Data declaration semantics therefore remain
  conditional/unavailable for 7.25; syntax can be parsed/preserved.
- **`Struct` (confirmed-public + caveat):** upstream mruby 3.0.0 includes
  `mruby-struct` (`Struct` class in `mrbgems/mruby-struct/src/struct.c` and
  `mrblib/struct.rb`) and upstream default gembox includes it. Local SDK
  changelog contains a historical mention of a Struct sample
  (`docs/changelog.txt:3577`, derived fact only; no SDK sample copied), and
  patches do not remove it. Exact DragonRuby gembox is absent, so F14 must
  confirm via reference build/curation before marking `available`; evidence is
  stronger than for unpatched optional gems, but not a shipped build manifest.
- **Other gem classes seen statically:** default/upstream gems declare
  `Complex`, `Fiber`/`FiberError`, `File`/`FileTest`/`IO`, `Math`,
  `Method`/`UnboundMethod`, `ObjectSpace`, `Random`, socket classes
  (`Socket`, `TCPSocket`, `TCPServer`, `UDPSocket`, `UNIXSocket`, `IPSocket`,
  `BasicSocket`, `Addrinfo`), `Struct`, `Time`, plus many methods added to
  core classes. OSS Dragon runtime usage directly evidences File/IO/Time/Math/
  GC/Proc/Range behavior; socket/objectspace/rational/complex/struct remain
  build-config-dependent until verified.

## 3. Static candidate inventory scan (non-authoritative)

A regex scan over the externally reconstructed patched source tree (no SDK
content committed; counts are approximate occurrences, not unique runtime
methods) produced:

- **Core `src/*.c` + `mrblib/*.rb`:** 23 unique top-level class/module registrations
  (`Array`, `Comparable`, `Enumerable`, `Exception`, `FalseClass`, `Float`,
  `GC`, `Hash`, `Integer`, `Kernel`, `NilClass`, `NoMemoryError`, `Numeric`,
  `Proc`, `Range`, `RuntimeError`, `ScriptError`, `StandardError`, `String`,
  `Symbol`, `SyntaxError`, `SystemStackError`, `TrueClass`); registration
  occurrences include 20 class and 5 module declarations (25 occurrences for 23
  unique names), 12 constants; 278 `mrb_define_method` occurrences, 18
  class-method, 2 module-function, 5 singleton-method registrations, 81 Ruby
  `def` occurrences. All 23 core names exist as top-level names in upstream RBS
  4.4.1 `core/`.
- **Upstream default gembox (37 gems incl. bin tools):** 240 instance-method,
  72 class-method, 34 module-function registration occurrences, 348 Ruby `def`
  occurrences, 19 class and 2 module declarations, 3 consts. Non-bin library
  gems with definitions include array/string/hash/numeric/enum/range/proc/
  symbol/object/class ext, complex, enum-lazy, enumerator, fiber, io, math,
  metaprog, method, objectspace, pack, print, random, rational, socket,
  sprintf, struct, time, toplevel.
- **Caveats:** regex counts `mrb_define_method(...)` calls, not unique method
  symbols; macro/helper-generated registrations and conditional `MRB_NO_FLOAT`/
  `MRB_NO_STDIO` branches are not resolved; mrblib `def`s include helper and
  nested definitions. F14 must use a real reconstructed reference build or
  deterministic source/presym extraction script for the authoritative
  inventory.

## 4. Metadata API baseline and signature join facts (pre-F14 snapshot)

Derived from the pre-F14 committed `internal/metadata/packs/dragonruby-7.25.json` (historical planning snapshot; current typed `rbs` metadata/signature/join counts are in section 6 and `docs/rbs-coverage.json`):

- **1,856 API entities** (all `kind: method`, provider `dragonruby`), across
  **111 owner namespaces**; 1,729 IDs use instance `Owner#method` form, 127 use
  singleton `.` form (`Kernel#tick_count`, `DR.read_file`, `Docs.extended`,
  etc.); 1,128 IDs contain `::` namespace paths.
- **Contract evidence is sparse:** 1,849/1,856 entities have
  `contract.status: partial` and reviewer `generated-from-oss`; only **7** are
  reviewer-curated (`DR.read_file`, `DR.write_file`, `GTK::Args#outputs`,
  `GTK::Outputs#shader`, `GTK::Outputs#sprites`, `Kernel#tick_count`,
  `Kernel#version_pro?`). Only **33** entities carry an `arity` field (one with
  parameter descriptors: `DR.read_file`); 4 have no contract; 7 have no contract
  status; confidence is `oss-verified` for 1,854 and `doc-only-curated` for 2.
- **No separate class/module/constant entities or entity aliases** are present
  in `api.entities`; class/module owners exist only inside method IDs. F14 must
  derive class/module declarations and join rules from owner IDs plus curated
  overlays; generated OSS structural methods without reliable signatures become
  explicit `untyped`/deferred rather than guessed.
- **Docs/asset metadata (`api.mappings`/`api.gaps`/`api.assetAnnotations`):**
  9 docs mappings (7 `concept`, 1 `partial`, 1 `mapped`), 4 tracked gaps
  including `F05-API-GAP-4` (`rbs-join`, reserved for F13-F15), and 4 asset
  annotations. Existing metadata `rbs` section is placeholder maps:
  `inlineRbs.enabled=true/version=v1`, `coreProfile.status=reserved`,
  `joinHooks=[rbs.core.join]`.
- **Existing rules:** 14 metadata rules total: 6 provider `lint` (including
  `mruby/missing-stdlib-api` error) and 8 provider `syntax`; no `rbs`/`types`
  provider rules or core-profile availability entries yet.
- **Pack size:** committed `dragonruby-7.25.json` is 690,793 bytes (4 MiB test
  budget); upstream RBS `core/` is 2.4 MB/91 `.rbs` files and `stdlib/` is
  2.35 MB/167 `.rbs` files (184 files total), so bundled signatures must be a
  curated embedded subset/pack with its own documented size budget, not
  wholesale upstream core.

## 5. Open facts/gaps for F14 requirements

- Exact DragonRuby 7.25 linked mrbgems/build config/native APIs are not shipped
  in the SDK; resolve via reconstructed-reference build/fact extraction and
  curated overlays; mark unprovable items `uncertain` rather than guessing.
- Final `Struct` availability and `Data` absence should be confirmed by the F14
  reference-build enumeration before submitting profile data.
- Authoritative method/availability counts require an improved static or
  reference-build extractor (regex scan above is only a planning baseline).
- Upstream RBS core/stdlib filtering and per-entity attribution for derived
  signatures remain to be curated; CRuby 4.1-only classes/methods must not leak
  into mRuby 7.25/available sets.
- DragonRuby API signature coverage baseline: only 7 curated entities/33 arity
  records exist today; F14 must explicitly define overlay input format and
  `untyped`/deferred markers for the 1,849 generated partial rows.
- License/NOTICE generation for derived RBS signatures (BSD-2-Clause election)
  and OSS runtime provenance must be integrated into NOTICE/fixture policy.

## 6. F14 implementation artifacts (derived)

- **Typed metadata overlay:** `internal/metadata/overlays/rbs.json` (generated from reviewed curation + pinned facts) and embedded canonical pack `internal/metadata/packs/dragonruby-7.25.json` carry the typed `rbs` section: inline RBS v1 metadata, `mruby-core-profile` inventory/evidence/coverage, embedded signature-pack references/hashes/indexes/attribution, and API/core joins.
- **Committed core profile snapshot:** 1351 entities (class 68, constant 215, instance-method 905, module 8, module-function 35, singleton-method 120) with availability `available=395`, `uncertain=955`, `absent=1` (`Data`); `Struct` remains `uncertain`; uncertain entities include upstream default-gembox gem definitions, preprocessor-conditional/macro-generated registrations, and gem-only APIs pending DragonRuby build-config confirmation. Core `src`/`mrblib` unconditional definitions are source-grounded (including bare registrations, local RClass aliases, `_raw`/`_id`/presym forms, macro constant stubs, Ruby attr_* methods, and Ruby constant assignments); 328 patch-changed entities and provenance are recorded; exact counts live in `docs/rbs-coverage.json`.
- **Embedded signature packs:** `internal/rbssigs/packs/dragonruby-7.25/` contains strict `manifest.json` plus canonical `core/core.rbs` and `dragonruby/dragonruby.rbs`; 162 declarations and 2,200 methods total (core layer 51 declarations/344 methods; dragonruby layer 111 owner declarations/1,856 API methods), with curated/adapted RBS 4.4.1 references, conservative untyped defaults/rationales, and no CRuby-only/absent/uncertain declarations in available layers.
- **Joins/coverage:** `docs/rbs-coverage.json` (schema version 1) records deterministic availability, signature/join coverage, pack sizes/hashes/attribution, uncertain/absent and patch-changed lists, and excluded CRuby/unavailable policies. 111 owner joins and 2,251 join rows cover all 1,856 API entities plus all 395 available core entities.
- **Maintainer workflow:** `zilant-tool rbs-profile` (static reconstruction verification, extraction/generation, check/write/cleanup, optional reference-build verification, advisory sanitized probe reconciliation) and offline `zilant-tool rbs-packs --check` (used by `verify`, `verify-policy`, and required CI). No SDK/upstream/SDK content is committed or consulted at runtime/required CI.
