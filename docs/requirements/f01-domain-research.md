# F01 — DragonRuby Domain Research and Fixture Capture

- **Status:** Approved (user sign-off 2026-12-30)
- **Milestone:** 0 — Enablers and foundations
- **Type:** Research/enabler (non-user-facing)
- **Design references:** `docs/DESIGN.md` §§1.7, 2, 3.1, 4.3, 6, 7.2, 7.7
- **Consumers:** F05 (metadata infrastructure/content), F06 (layout/discovery), F07
  (engine resolution), F13–F15 (RBS/types), F32–F36 (config, assets, HLSL)

## 1. Purpose

Produce an auditable, decision-ready set of DragonRuby facts and a fixture/licensing
plan so Milestone 0 and later feature requirements are based on verified sources
rather than assumptions.

F01 delivers documentation, fact sheets, and a fixture plan only. It does not
implement the metadata generator, parser, analyzers, or CLI features.

## 2. Locked inputs and constraints

- **Primary source:** the local DragonRuby Pro SDK checkout at
  `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (Linux amd64). This directory
  is gitignored and must never be committed, published, or copied into release
  artifacts.
- **Gap filling:** public DragonRuby repositories/docs and upstream RBS/Prism/HLSL
  references may be used when the local SDK lacks an answer. Record URL, revision,
  and access date.
- **No execution of project code** and no engine/project execution required for
  research. Static inspection of SDK files is the default. If a fact requires
  running engine tooling (for example using DragonRuby's syntax checker as a
  conformance oracle), record that fact and its feasibility separately; do not add
  any runtime dependency.
- **Metadata policy (already decided):** documented public API across tiers;
  bundled docs are original concise summaries unless permission is confirmed;
  metadata owns structural API facts while bundled RBS owns type signatures, joined
  by stable IDs; metadata generation uses maintainer-supplied local SDK inputs.
- **Support policy:** v1 starts with the latest stable DragonRuby release currently
  available and adds future releases via zilant releases. Previously captured
  profiles remain bundled; old uncaptured releases are not fetched.
- **Project license:** MIT. Never copy license keys, secrets, or personal data from
  the SDK into research artifacts.
- **Legal findings in F01 are documented facts for review, not legal advice.**

## 3. Deliverables

Create `docs/research/f01/` containing:

| File | Contents |
|---|---|
| `00-summary.md` | Decision-ready summary, inventory of all facts, gap register, cross-feature impact/consumer map |
| `01-release-and-tiers.md` | Release/version identity, version ordering, tier names, capability matrix, detection signals |
| `02-api-and-docs.md` | API catalog sources, extraction feasibility, counts/samples, docs strategy, coverage gaps |
| `03-language-and-parser.md` | mRuby version/patches, parser/test availability, syntax additions, encodings, loading semantics |
| `04-layout-and-loading.md` | Game layouts, file categories, load rules, packaging behavior, safe `zilant.toml` placement |
| `05-config-schemas.md` | Draft schemas/behavior for `cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`, and related files |
| `06-assets.md` | Asset categories, directories/extensions, canonical runtime path rules, API parameter contexts |
| `07-hlsl.md` | Shader files, dialect/compiler stack, interface/builtins/uniforms, sample analysis |
| `08-rbs-and-types.md` | Pinned RBS/`rbs-inline` spec versions, syntax notes, fixture/signature source plan |
| `09-fixtures-and-licensing.md` | License matrix, fixture manifest plan, committed vs local-only corpus inventory |

If fixtures are committed, place them under `testdata/fixtures/f01/` with a
machine-readable manifest (`testdata/fixtures/f01/manifest.yaml`) recording source
path/revision, license, origin, and purpose.

## 4. Functional requirements

### F01-R1 Source inventory and provenance

- Record the local SDK path, platform/architecture, `VERSION.txt` contents (build
  date and git SHA), and the evidence used to determine the release version.
- Produce an inventory of source materials relevant to F05/F06/F07/later features:
  `docs/api/`, `docs/oss/dragon/`, `docs/oss/mruby/`, `docs/samples/`, `docs/guides/`,
  `samples/`, `mygame/`, `include/`, `.dragonruby/`, `eula.txt`,
  `open-source-licenses.txt`, changelogs, and package metadata.
- Record exact source references (SDK-relative path + line number, or public URL +
  revision/access date) for every fact that drives a requirement.
- Record a content hash/manifest for SDK source inputs used heavily (no SDK files
  committed).
- **Acceptance:** every entry in the fact sheets cites its source; no SDK file is
  tracked by git; no secret/license-key data is copied.

### F01-R2 Release/version identity

- Determine the canonical DragonRuby release identifier(s) and all observed version
  signals (e.g. changelog version, `VERSION.txt` date/git SHA, docs version
  mechanism, package naming).
- Define a deterministic ordering/comparison rule for DragonRuby release versions
  and a recommended engine-profile ID format for F05/F07 (including build identity
  where useful).
- Document what to record for future releases and how this interacts with the
  “latest stable + future releases” support policy.
- **Acceptance:** F05 can name and version a profile without ambiguity; F07 can
  compare versions and detect exact/unsupported matches; inconsistencies between
  version signals are documented.

### F01-R3 Tier model

- Identify official tier names and aliases, capability differences, and gating
  evidence from the SDK/docs/EULA (including Pro labels in `game_metadata.txt` and
  source checks such as `version_pro?`).
- Determine whether an installed SDK or license file exposes a reliable tier signal;
  record exact file/field if found, or state explicitly that tier is not detectable.
- Document tier-gated features/APIs that can be identified locally, and list tier
  facts that require public research because only the Pro SDK is available.
- **Acceptance:** draft tier/capability matrix with sources; tier detection signal
  or “not detectable” conclusion; no invented tier names.

### F01-R4 API catalog and documentation feasibility

- Inventory candidate authoritative sources for API facts: `docs/oss/dragon/*.rb`
  (including `*_docs.rb`, `args.rb`, `outputs.rb`, `inputs.rb`, etc.), `docs/api/*.md`,
  sample code, and any native/C-bridge/mruby methods exposed to games.
- Determine whether API entities, structural contracts (arity, parameter names,
  keyword keys, enum values), docs, and tier/deprecation metadata can be extracted
  mechanically; report counts and representative examples.
- Identify coverage gaps between Ruby source, C/native methods, mruby core, and
  prose docs; classify what is extractable, manually curated, or unavailable.
- Recommend an extraction approach and source precedence for F05, including how
  original docs summaries and stable entity IDs will be produced without copying
  restricted prose.
- Record license/header status of `docs/oss/dragon` and related sources.
- **Acceptance:** source inventory with counts/examples, extraction feasibility
  findings, gap list, and a viable F05 extraction strategy.

### F01-R5 Language and parser facts

- Confirm the base mRuby version from `include/mruby/version.h` and the patch series
  documented in `docs/oss/mruby/` (readme + patch files); summarize DragonRuby’s
  mRuby modifications and implications for syntax/semantics.
- Determine whether mruby parser source/tests are available locally or via the
  pinned upstream mruby release; assess feasibility of using DragonRuby’s syntax
  checker as a development/CI conformance oracle (without adding runtime dependency
  or running project code).
- Document syntax deviations from CRuby, DragonRuby language/runtime additions,
  accepted source encodings, magic comments, `.rbc` bytecode presence, and
  `require`/`require_relative`/file-loading behavior from source/docs.
- Identify how the engine discovers and loads game Ruby files at startup and on
  reload (e.g. `app/main.rb`, auto-loading of `app/**`, `require` queue semantics).
- **Acceptance:** draft language profile facts sufficient for F08–F12 (parser) and
  F13–F15 (RBS/types); unresolved parser-oracle questions explicitly recorded.

### F01-R6 Game layout, loading, packaging, and config placement

- Document all supported game layouts from the SDK/docs/samples:
  - Full SDK root with `mygame/...`
  - Game-only repository containing the contents of `mygame/` at its root
  - Nested sample app layouts
- Produce a file-role matrix: `app/`, `data/`, `fonts/`, `sounds/`, `sprites/`,
  `metadata/`, `shaders/`, other directories and recognized file extensions.
- Document packaging behavior (`dragonruby-publish`, `ignore_directories`,
  `ignore_directories_recursively`, excluded directories/files) and official repo
  guidance from `docs/guides/starting-a-new-project.md`.
- Determine where `zilant.toml` can live without being packaged into the game and
  what recommended detection markers define a game root across both layouts.
- **Acceptance:** layout matrix with evidence; config-placement recommendation;
  proposed game-root markers for F06/F07.

### F01-R7 Config file schemas and behavior

- Extract schema facts for all metadata/config files in `mygame/metadata/`:
  `cvars.txt`, `game_metadata.txt` (the file the user notes call `metadata.txt`),
  `ios_metadata.txt`, and any platform/example variants.
- For each file record: location/name, key set, value types, allowed values/ranges,
  defaults, comma-list/bool/enum/path formats, comment syntax, duplicate/unknown-key
  behavior, Pro-only/platform-specific keys, and version differences.
- Inspect config parsing/access source (`docs/oss/dragon/metadata.rb`,
  `docs/api/cvars.md`, publish scripts/docs) for whitespace/comment/error handling
  and the `args.cvars` key/value/type/locked/description model.
- Record keys documented in `docs/api/cvars.md` versus keys present in sample
  metadata files; flag discrepancies.
- **Acceptance:** draft per-file schema tables with source evidence and parsing
  edge cases; enough detail for F32 requirements; naming discrepancy clarified.

### F01-R8 Asset path resolution facts

- Enumerate asset categories and extensions (sprites/images, audio, fonts, data,
  shaders, render targets/atomics, zlib files, etc.) and their default directories.
- Determine canonical runtime path syntax and resolution rules relative to the game
  root, including leading directory names, separators, case behavior, built-ins, and
  render-target/atomic symbol exceptions.
- Enumerate how APIs reference assets: `args.outputs` primitive hashes (`path:`,
  `shader:`, `textures:`, font keys, etc.), audio/input/state APIs, shader
  `require`, `$gtk`/file APIs, and other documented call shapes.
- **Acceptance:** asset category table, path resolution rules with concrete sample
  examples, and list of API reference contexts for F33.

### F01-R9 HLSL shader facts

- Inventory shader files, extensions, required locations, and loading mechanisms
  (`require "shaders/..."`, `.hlsl`, `.frag.hlsl`, `.fragment.hlsl`, others) across
  samples/docs.
- Identify the compiler stack/dialect evidence in `.dragonruby/shadercross`,
  `.dragonruby/spirv-cross`, bundled DXC/SPIRV libraries, docs, and samples.
- Document the DragonRuby shader interface from samples/docs: available uniforms,
  registers/spaces, textures, structs/semantics, entry-point conventions, stages,
  `outputs.shader` hash shape, required metadata (`shaders=true`), Pro gating, and
  any runtime validation/error behavior visible in source.
- Analyze all bundled sample shaders and list supported/observed HLSL constructs
  and open questions (unobserved stages/features).
- **Acceptance:** source-backed HLSL fact sheet sufficient for F34–F36; unverified
  dialect/compiler facts flagged.

### F01-R10 RBS and type-signature facts

- Determine and pin the RBS and `rbs-inline` specification versions to support from
  upstream public sources; record syntax notes and fixture sources/licenses.
- Confirm the comment-based inline annotation syntax expected in Ruby files and any
  interaction with DragonRuby’s parser/runtime.
- Identify candidate sources for bundled mRuby core signatures given the SDK’s mruby
  base/patches and DragonRuby API surface; record gaps (no RBS included in SDK) and
  the plan for F14/F15.
- **Acceptance:** pinned versions with URL/revision, fixture plan, signature source
  plan, and open questions.

### F01-R11 Fixtures, corpus, and licensing

- Produce a license matrix covering the SDK EULA, OSS source/docs (`docs/oss/`),
  sample apps (including per-sample license files), upstream RBS/Prism/HLSL fixtures,
  and bundled libraries.
- Define what material can be committed to the repo versus used only locally when a
  licensed SDK is present. SDK files must not be committed; default to original
  synthetic fixtures and permissively licensed upstream fixtures.
- Define the fixture manifest format and initial committed fixture set. Inventory
  the local-only corpus (sample apps, shader samples, docs/config examples) and its
  categories/counts for future tests and benchmarks.
- **Acceptance:** license matrix, fixture manifest template, committed fixture
  candidates, local-only corpus inventory; `git status` shows no SDK files.

### F01-R12 Fact-sheet format and traceability

- Every fact entry includes: fact ID/topic, statement, source citation, confidence
  (`confirmed-source`, `observed`, `public-unverified`, `open`), affected
  consumer feature(s), and any follow-up question.
- `00-summary.md` maps facts to F05/F06/F07 and later features and contains a gap
  register with owner/next step.
- **Acceptance:** reviewers can trace every requirement-driving fact to a source;
  no unmarked speculation.

### F01-R13 Completion/review checklist

- All deliverable sections completed or explicitly marked as open gap.
- Source provenance and licensing reviewed; SDK ignored/untracked.
- Fixture manifest and committed fixture candidates reviewed.
- Gap register has an explicit next step or owner.
- F05/F06/F07 and later consumers have enough facts to draft requirements.
- **Acceptance:** checklist completed in `00-summary.md`; review sign-off recorded.

### F01-R14 Refresh procedure for new DragonRuby releases

- Document a repeatable refresh checklist: obtain/unpack new SDK locally (gitignored),
  record version/build identity, rerun source inventory/fact capture, diff changed
  APIs/schemas/layout/shaders/tiers, update fact sheets and fixture plan.
- **Acceptance:** checklist exists in `00-summary.md` or a dedicated section; no
  generator/runtime implementation required in F01.

## 5. Non-functional requirements

- Markdown fact sheets with concise, reviewable statements; avoid dumping SDK files
  or large prose excerpts. Short quoted snippets are allowed only when necessary and
  legally permitted; otherwise paraphrase.
- All SDK-relative paths use repository-relative form; public references include URL
  and access date/revision.
- Research artifacts are deterministic to review and contain no binaries.
- No network access is added to zilant runtime; research-time access is allowed only
  for public gap filling.
- Do not copy `.dragonruby` secrets/license contents; only record presence/type of
  relevant files.

## 6. Out of scope

- Implementing the metadata generator, metadata pack loader, or data pack (F05).
- Implementing project discovery, config parsing/validation, or engine resolution
  (F06/F07).
- Implementing the Ruby/mRuby parser, RBS parser/type model, HLSL parser, linter, or
  formatter.
- Modifying `docs/DESIGN.md` decisions; F01 may propose corrections discovered
  during research.
- Running DragonRuby or executing game code as part of shipped behavior.

## 7. Initial inspection notes (unverified evidence to confirm in F01)

These observations came from a quick look at the local SDK on 2026-12-30 and are
**not accepted facts** until recorded in the F01 fact sheets with source citations:

- `CHANGELOG-CURR.txt` begins at `* 7.25`; `VERSION.txt` contains a build date
  (`Sun Oct 25 14:58:00 CDT 2026`) and git SHA
  `3b429fe123106ef067a09ff7823ce346ef2061f7a`. `docs/public/version.js` fetches
  `/version.txt`. Canonical release ID/ordering still needs confirmation.
- `include/mruby/version.h` declares mRuby `3.0.0` (release date 2021-03-05);
  `docs/oss/mruby/dragonruby-mruby.readme.txt` instructs cloning `mruby 3.0.0` and
  applying ten `dragonruby-mruby-*.patch` files.
- `docs/oss/README.txt` states the open-sourced parts of DragonRuby Game Toolkit are
  MIT-licensed; `docs/oss/dragon/` contains Ruby API sources and `*_docs.rb` files.
  `docs/api/` contains 15 Markdown API documents. No `.rbs` files were found in the
  SDK.
- Game layout observed: `mygame/{app,data,fonts,sounds,sprites,metadata}`; sample
  apps add `shaders/`. `mygame/metadata/` includes `cvars.txt`, `game_metadata.txt`,
  `game_metadata.example-lowres.txt`, `ios_metadata.txt`. The official
  `docs/guides/starting-a-new-project.md` says a public repository may contain only
  the contents of `./mygame` and recommends not altering the directory structure.
- `docs/oss/dragon/runtime/require.rb` handles `.rb`, `.rbc`, and `.hlsl`; HLSL
  requires a Pro license (`version_pro?`) and `metadata/game_metadata.txt` with
  `shaders=true`. Local `samples/14_shaders/` contains six `.hlsl` files with
  `.frag.hlsl`/`.fragment.hlsl` suffixes under `shaders/`; sample HLSL uses
  `register(t0, space2)`, `cbuffer Uniforms : register(b0, space3)`, and
  `Input`/`Output` structs with `Output main(Input input)`.
- `.dragonruby/shadercross/` and `.dragonruby/spirv-cross/` contain bundled shader
  cross-compilation binaries/libraries (including DXC libraries); exact dialect/
  compiler version facts remain to be established.
- Local sample corpus observed: 269 `.rb` files, 6 `.hlsl` files, 15 API Markdown
  files; at least some samples include a per-sample MIT `license-for-sample.txt`.
  Full license inventory still required.
