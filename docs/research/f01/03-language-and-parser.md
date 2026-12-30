# 03 — Language, mRuby, and Parser Facts

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`

## 1. mRuby base and DragonRuby patch series

- **F01-LANG-01 (`confirmed-source`)** — `$SDK/include/mruby/version.h:40-55,73,83-101`
  declares:
  - mRuby `3.0.0` (`MRUBY_RELEASE_MAJOR 3`, `MINOR 0`, `TEENY 0`)
  - `MRUBY_PATCHLEVEL -1` (dev patch level string)
  - release date `2021-03-05`
  - engine name `"mruby"` at `:35`
- **F01-LANG-02 (`confirmed-source`)** — `$SDK/docs/oss/mruby/dragonruby-mruby.readme.txt:1-16`
  states the `dragonruby-mruby-*.patch` files are DragonRuby's changes to mruby core
  and documents reconstructing it by cloning `mruby/mruby`, checking out `3.0.0`,
  and applying `dragonruby-mruby-1.patch` through later patches.
- **F01-LANG-03 (`observed`)** — Ten patch files are present
  (`$SDK/docs/oss/mruby/dragonruby-mruby-{1..10}.patch`, 41,982 lines total). The
  largest patches are #1 (4,897 lines), #6 (12,292), #7 (12,291), and #9 (12,174).
- **F01-LANG-04 (`confirmed-source`)** — The patches modify both core runtime and
  the mRuby compiler/grammar. Patch diffs touch:
  - `mruby/mrbgems/mruby-compiler/core/parse.y` and `y.tab.c` (across patches 1/6/7/9)
  - `mruby-compiler/core/codegen.c`, VM/state/gc/class/hash/numeric/load/proc files,
    header `include/mruby.h`/`value.h`/`throw.h`/`presym/*`, and mrbgems
    (`mruby-array-ext`, `mruby-enum-ext`, `mruby-enumerator`, `mruby-time`,
    `mruby-random`, `mruby-io`).
  - **Implication:** DragonRuby's accepted syntax cannot be assumed to be exactly
    upstream mruby 3.0.0; the language profile must be derived from patched
    grammar/source.
- **F01-LANG-05 (`confirmed-source`)** — No mRuby/mruby parser source, compiler
  source tree, `parse.y`, or mRuby test suite is shipped in the SDK. The SDK ships
  headers under `include/mruby/` and patches under `docs/oss/mruby/`, not the
  compiler tree. Reconstructing the upstream reference requires fetching
  `https://github.com/mruby/mruby` at `3.0.0` and applying the ten patches.
- **F01-LANG-06 (`public-unverified`, documentation)** — `$SDK/docs/misc/faq.md:34-36`
  says DragonRuby's goal is ISO/IEC 30170:2012 compliance and that **its syntax is
  Ruby 2.x compatible** with semantic changes for platform interop. `:66,68-70`
  says it supports a subset of MRI APIs, targets all of mRuby's standard library,
  and does not support gems. Verify against the patched mRuby grammar during parser
  work.

## 2. DragonRuby language/runtime additions

- **F01-LANG-07 (`confirmed-source`)** — `$SDK/docs/oss/dragon/` reopens/extensions
  core Ruby classes and adds GTK modules. Representative measured file sizes:
  - `string.rb`: 293 lines, 30 `def`s
  - `numeric.rb`: 1,126 lines, 141 `def`s
  - `geometry.rb`: 1,324 lines, 93 `def`s
  - `grid.rb`: 410 lines, 126 `def`s
  - `layout.rb`: 845 lines, 53 `def`s
  - `easing.rb`: 247 lines, 27 `def`s
  - `inputs.rb`: 296 lines, 69 `def`s
  - `outputs.rb`: 1,083 lines, 92 `def`s
  - `args.rb`: 397 lines, 46 `def`s
  - These are runtime API/behavior extensions (mostly method additions), not proof of
    syntax changes; syntax changes are in the mRuby patches.
- **F01-LANG-08 (`confirmed-source`)** — Additional runtime semantics visible in
  source include custom `require`/`require_relative` handling (section 3), a
  sandboxed file API, hot reload/hotload, and DragonRuby-specific top-level `DR`
  helpers (see `docs/api/runtime.md`). C extensions are loaded via `dlopen`
  (`docs/api/runtime.md:314-335`), not gems.

## 3. File loading and execution semantics

All behavior below is from MIT-licensed OSS runtime source; it is static code
evidence, not an execution test.

- **F01-LANG-09 (`confirmed-source`)** — At startup the engine checks for
  `app/main.rb`; if present it reads it and asks native mRuby to parse it:
  `@ffi_mrb.parse syntax` and compares the result with `"Syntax OK"`
  (`$SDK/docs/oss/dragon/runtime/require.rb:350-356`). It then loads `app/main.rb`
  via `require 'app/main.rb'` if `app/main.rb` or `app/main.rbc` exists; otherwise
  records `"app/main.rb not found."` (`require.rb:364-378`).
- **F01-LANG-10 (`confirmed-source`)** — `require` behavior (`runtime/require.rb`):
  - `require` resolves paths relative to the game root (default entry is
    `app/main.rb` in `require_relative` base and require stack, `:130-150`).
  - For Ruby files, if the path lacks `.rb`, `.rb` is appended; if a matching
    `.rbc` exists, `.rbc` is preferred (`__get_require_metadata_rb__`, `:79-119`).
  - `.rb` files are syntax-checked with `@ffi_mrb.parse` before being queued
    (`:37-58`); same for initial `app/main.rb` (`:350-356`).
  - `require_relative` resolves against the current require stack, defaulting to
    `app/main.rb` (`:130-150`).
  - `require` tracks `@required_files`, queues reloads, and has reload-history/debounce
    behavior (`:152-297`); it is not an MRI require load-path implementation.
  - `Object#require` and `Object#require_relative` delegate to `$gtk` (`:384-391`).
- **F01-LANG-11 (`confirmed-source`)** — Only `app/main.rb` (or `.rbc`) is loaded
  automatically at boot by `load_main_rb`; multi-file samples explicitly `require
  'app/...'` from `main.rb` (e.g.
  `samples/04_physics_and_collisions/09_arbitrary_collision/app/main.rb:5-10`,
  `samples/99_genre_platformer/map_editor/app/main.rb:1-2`). Other special game
  filenames appear in hotload lists: `repl.rb`, `app/main.rb`, `app/repl.rb`,
  `app/tests.rb`, `app/test.rb`, `app/stdin.rb`
  (`runtime/hotload.rb:125-133`). Do not assume all `.rb` files under `app/` are
  auto-loaded; index all Ruby files for definitions but resolve the load graph from
  `app/main.rb`/`require`s.
- **F01-LANG-12 (`confirmed-source`)** — Hot reload watches a list of engine files,
  core game files, and files added via `require`; it compares mtimes and reloads
  `.rb` and `.hlsl` files (`runtime/hotload.rb:23-134,181-231`). `require` also
  supports `.hlsl` (see `07-hlsl.md`).
- **F01-LANG-30 (`decided`, F01-GAP-13):** Special-file/load-graph policy (also
  `04-layout-and-loading.md` F01-LAY-11..13): only `app/main.rb`/`.rbc` is the
  guaranteed `boot-entry`; `app/repl.rb`, `repl.rb`, `app/tests.rb`, `app/test.rb`,
  `app/stdin.rb` are `conditional-special`; `tests/**/*tests.rb` are
  `auto-discovered-test`; runtime-argument paths are `explicit-test`; remaining
  `.rb` are `ordinary` loaded only via confirmed require edges. All `.rb` under the
  game root are indexed for symbols/types; load graph/reachability uses only boot
  entry + confirmed static requires + explicit test entries; no unused/unloaded/
  undefined-name diagnostics from conditional-load assumptions; normal rules apply
  when files are analyzed/opened; verification of timing details remains static
  inspection in F06/F08 (optional engine probe only per F01-LANG-21 approval rules).
- **F01-LANG-13 (`observed`, policy decided 2026-12-30)** — No explicit
  documentation of accepted source encodings other than UTF-8 was found in `docs/`;
  SDK Ruby source files declare `# coding: utf-8` headers and no `encoding` option
  docs were found in the inspected files. Policy decided: UTF-8 canonical (see §6);
  verify mRuby lexer/parser behavior in the reconstructed patched reference.
  `@ffi_file.read` returns strings; mRuby encoding behavior is not documented in
  the SDK.

## 4. Parser-oracle feasibility

- **F01-LANG-14 (`confirmed-source`)** — The engine has an internal syntax check
  through `@ffi_mrb.parse` returning `"Syntax OK"` on valid input
  (`runtime/require.rb:44-49,350-356`), but:
  - no standalone parser binary or CLI flag was found in the inspected docs/files;
  - invoking it requires running the DragonRuby engine (and likely a game/runtime
    environment), which conflicts with the default no-execution research constraint
    and adds CI licensing/display/platform requirements;
  - it does not expose an AST, only a syntax pass/fail string.
  - **Recommendation:** do not rely on the engine as a routine oracle unless a
    supported non-game parsing mode is verified. Prefer reconstructing mruby 3.0.0 +
    patches and using mRuby/mruby parser tests/Prism overlapping snapshots; treat
    engine syntax checks as an optional release validation step in a licensed
    environment if needed.
- **F01-LANG-15 (`public-unverified`)** — Upstream `mruby/mruby` latest release at
  access time was `4.1.1` (2026-12-09), but DragonRuby's patch series targets
  `3.0.0` (`dragonruby-mruby.readme.txt:11`). Use `3.0.0`, not latest upstream, when
  reconstructing the reference parser.
- **F01-LANG-21 (`decided`, F01-GAP-09):** Required CI/conformance authority is the
  reconstructed patched-mRuby reference parser + committed conformance corpus from
  F01-LANG-16..20, with no DragonRuby SDK/network/display dependency. The DragonRuby
  engine syntax checker (`@ffi_mrb.parse`, returns only `"Syntax OK"`, no documented
  standalone/non-game mode) is not a CI oracle, conformance authority, or release
  gate. Optional maintainer-only/self-hosted probe allowed only with explicit
  approval and a confirmed supported headless/non-game syntax-check mode; it runs a
  corpus as an opt-in reconciliation report, never shipped/required by CI/users,
  and never used to guess syntax differences; findings update the profile/corpus
  deliberately. No internal FFI instrumentation or reverse engineering. Revisit
  only if DragonRuby publishes a supported standalone/headless parse mode.

## 5. Recorded grammar reconstruction/conformance decision (2026-12-30, F01-GAP-08)

- **F01-LANG-16 (`decided`):** Reconstruct the reference parser in a gitignored
  development-only workspace by fetching upstream `mruby/mruby` at tag `3.0.0`
  (pinned commit SHA recorded), applying SDK patches `dragonruby-mruby-1..10` in
  order with patch hashes recorded in provenance, and building reference
  `mruby`/`mrbc`/parser harness. Do not commit SDK patch contents unless licensing
  is confirmed; commit derived facts/fixtures, not SDK files. No runtime or shipped
  dependency on mRuby/DragonRuby; default CI runs committed derived fixtures
  without SDK/network, optional rebuild jobs are maintainer-only.
- **F01-LANG-17 (`decided`):** Diff all patch hunks affecting `parse.y`,
  `y.tab.c`, `codegen.c`, lexer/token/parser headers, and parser/compiler options;
  record every syntax addition/restriction/keyword/token/lexer-state/codegen delta
  with patch citations and short examples in a grammar-delta fact sheet (target
  `docs/research/f01/`/parser workstream artifact). Compare against the FAQ
  “Ruby 2.x compatible syntax” claim and list ambiguities.
- **F01-LANG-18 (`decided`):** Conformance corpus = upstream mRuby parser/compiler
  tests (MIT; attribution if reused) + original snippets covering every patched
  syntax feature, with accept/reject expectations and syntax-error behavior.
  Cross-check shared syntax against Prism snapshots; mark mRuby/CRuby divergences
  explicitly (Prism is reference, never authority). Do not copy SDK sample files;
  fixture manifest/license rules apply.
- **F01-LANG-19 (`decided`):** Feed results into F08–F12/F13 versioned DragonRuby
  language profile and Go parser acceptance rules; reuse the reconstructed patched
  tree for mRuby core/stdlib surface extraction (F01-GAP-11). Add regression tests
  that snippets accepted by the patched reference parser are accepted by zilant,
  and known rejected/unsupported snippets produce profile diagnostics where
  identifiable.
- **F01-LANG-20 (`decided`, acceptance):** Deliverables: grammar-delta fact sheet
  with inventory/citations; reproducible reference build instructions + pinned
  upstream revision/patch hashes; conformance fixture corpus (original or
  MIT-attributed) with green reference tests; no SDK files committed; provenance
  recorded. F08–F12/F13 own execution; F01 policy unblocks them.

## 6. Recorded source encoding/magic-comment decision (2026-12-30, F01-GAP-10)

- **F01-LANG-22 (`decided`):** All analyzed text files (`.rb`, `.rbs`, HLSL,
  `cvars.txt`, `game_metadata.txt`, etc.) decode as **UTF-8**; US-ASCII is accepted
  as a valid subset. Optional UTF-8 BOM at file start is accepted, accounted for in
  source positions, preserved through formatting, and never added when absent.
  LF/CRLF mappings are handled cleanly. Invalid UTF-8 bytes produce a targeted
  encoding diagnostic; formatter refuses to modify invalid-encoding files; CLI/lint
  still reports encoding/syntax diagnostics; LSP handles client-supplied valid text
  best-effort and reports observable on-disk issues. No per-language encoding
  switching in v1; config values containing valid UTF-8 (e.g. localized titles)
  are allowed.
- **F01-LANG-23 (`decided`):** Magic encoding comments on the first two lines in
  Ruby declaration forms (`# encoding: ...`, `# coding: ...`, Emacs
  `# -*- coding: ... -*-`) are recognized and preserved verbatim with shebangs and
  other magic comments. Decoding stays UTF-8 in v1 regardless; UTF-8 declarations
  are accepted; non-UTF-8 declarations produce a diagnostic/warning that the
  DragonRuby profile is UTF-8-only (no switching). If reconstructed-reference
  evidence shows mRuby honors/ignores them differently, update the versioned profile
  deliberately (diagnostics may be tuned; decoding still does not silently guess).
- **F01-LANG-24 (`decided`, validation):** While reconstructing patched mRuby
  3.0.0 (F01-GAP-08/F08–F12), inspect lexer/parser handling of BOM, magic comments,
  non-ASCII identifiers/strings, and raw non-UTF-8 bytes; add conformance fixtures
  for valid UTF-8, US-ASCII, UTF-8 BOM, CRLF/LF, invalid UTF-8 bytes, and encoding
  magic comments. Tests cover stable diagnostic codes/ranges, BOM/multibyte source
  positions, LSP UTF-16 mapping with multibyte/BOM, formatter preserving BOM/magic
  comments and refusing invalid UTF-8. Optional engine probe only under F01-GAP-09
  approval rules.

## 7. Recorded mRuby core/stdlib profile decision (2026-12-30, F01-GAP-11)

- **F01-LANG-25 (`decided`):** Reuse the reconstructed patched-mRuby workspace
  (F01-GAP-08) to extract a versioned `mruby-core-profile` inventory of core
  classes/modules/constants/methods from mRuby source, mrbgem manifests, headers/
  presym tables, patch hunks, and build-config evidence. Where exact DragonRuby
  build config is unavailable, record availability per entity as `available`
  (source/header/patch evidence), `uncertain` (likely upstream/default gem but
  unconfirmed), or `absent` (definitively not in profile) with provenance. Never
  assume CRuby stdlib exists. DragonRuby additions (`docs/oss/dragon` String/
  Numeric/Array/Kernel/Geometry etc.) are DragonRuby API/extension entities, not
  mRuby core.
- **F01-LANG-26 (`decided`):** Curate a per-engine-profile RBS core subset: use
  upstream RBS 4.4.1 `core/` only as a type reference (dual BSD-2-Clause/Ruby
  license, attribution/notices), filter/adapt to mRuby 3.0 + patches, drop
  Ruby 4.1-only classes/methods/overloads, and mark uncertain/native methods
  `untyped` rather than guessing. Every available core class/module gets a
  declaration; each method gets a curated RBS signature or explicit
  `untyped`/deferred status. RBS files join metadata via canonical entity/contract
  IDs; CI cross-validates names/signatures/availability; profile is versioned per
  DragonRuby release. No CRuby 4.1 core wholesale.
- **F01-LANG-27 (`decided`):** Availability semantics: `available` → suggested in
  completion/signature help and type-checked via curated RBS; `absent` → not
  suggested and `mruby/*` unavailable-stdlib-API lint only on definitive evidence;
  `uncertain` → no lint false positives, excluded from default guaranteed
  completion/signature help (neutral “unverified” only if UI supports), listed in
  coverage report for verification.
- **F01-LANG-28 (`decided`, validation):** Coverage/tests report core inventory
  counts by status, classes/methods lacking RBS, signatures marked `untyped`,
  patch-changed core APIs, entities absent from docs, and uncertain items.
  Validate against the reconstructed reference build (dev-only enumeration script)
  and a representative sample corpus; ensure CRuby-only APIs never leak into
  completion/lint; fixtures cover available/absent/uncertain core methods. Optional
  DragonRuby engine probe remains approval-only per F01-GAP-09 and not required.
- **F01-LANG-29 (`decided`, deliverables):** Versioned `mruby-core-profile` fact
  sheet/snapshot (classes/modules/constants/methods + status + provenance),
  curated RBS core subset with license notices, coverage report, and validation
  fixtures handed to F14/F15/F27. Reuse the F01-GAP-08 reconstruction tree; no
  shipped mRuby/DragonRuby dependency and no SDK commit.

## 8. Open gaps

- **F01-GAP-08 (resolved 2026-12-30):** Grammar reconstruction/conformance policy
  recorded in F01-LANG-16..20 and design §3.1/§3.2/§3.7; grammar-delta fact sheet
  and conformance corpus to be produced as F08–F12/F13 deliverables.
- **F01-GAP-09 (resolved 2026-12-30):** Engine syntax checker is not used in
  required CI/conformance/release gates; reconstructed patched-mRuby reference +
  corpus is authoritative (F01-LANG-21, design §3.1/§3.7). Optional
  maintainer-only probe requires explicit approval and confirmed headless/non-game
  mode; revisit only if DragonRuby publishes a supported standalone parse mode.
- **F01-GAP-10 (resolved 2026-12-30):** Source encoding/magic-comment policy
  recorded in F01-LANG-22..24 and design §3.3/§3.7/§6.4: UTF-8 canonical, BOM
  preserved, invalid-UTF-8 diagnostics, magic comments preserved/no decoding switch,
  verification fixtures in reconstructed patched-mRuby workstream.
- **F01-GAP-11 (resolved 2026-12-30):** mRuby core/stdlib profile/curation policy
  recorded in F01-LANG-25..29 and design §3.4/§3.5/§3.7: reconstructed reference
  inventory with available/absent/uncertain statuses/provenance, curated RBS core
  subset using upstream RBS only as reference with attribution, availability
  semantics, validation/coverage, and deliverables for F14/F15/F27.
- **F01-GAP-13 (resolved 2026-12-30):** Special-file/load-graph policy recorded in
  F01-LANG-30 and `04-layout-and-loading.md` F01-LAY-11..13: boot-entry vs
  conditional-special/auto-discovered-test/explicit-test/ordinary; index all Ruby
  but load graph from confirmed edges only; no unloaded/unused diagnostics from
  assumptions; open timing details tracked for F06/F08 static inspection.
