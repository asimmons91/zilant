# Provider Facts — Config, Assets, and HLSL Known Unknowns (F16-R5)

- **Artifact:** `docs/research/m3/provider-facts.md`; F16-R5 fact sheet for F32/F33/F34–F36, with gaps `M3-GAP-020`–`M3-GAP-029` for fold-in per F16-R7
  (`docs/requirements/f16-m3-fact-pin-research.md:119-150`).
- **Captured:** 2027-01-01 on branch `docs/f16-m3-fact-pin`. Read-only source/metadata inspection only; no engine/DXC/shadercross/Ruby/compiler/project execution, no
  network, no SDK content copied. Companion artifacts, consolidated gaps, and provenance are indexed under `docs/research/m3/`.
- **Status tags:** `settled-confirmed` (locked F01/F05/F14/M3 decision or source-confirmed fact), `observed`/`uncertain`/`unverified` (evidence limits preserved from
  F01), `open gap` (unresolved item with `M3-GAP-*` ID, affected consumer, promotion evidence, and conservative/silent fallback).
- **Sources/citation convention:** `$SDK/` is `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/`, release `7.25` (`$SDK/docs/version.txt`,
  `$SDK/CHANGELOG-CURR.txt:1`), build identity `$SDK/VERSION.txt:1-2` (date `Sun Oct 25 14:58:00 CDT 2026`, git `3b429fe123106ef067a09ff7823ce346ef2061f7a`) per
  `docs/research/f01/source-manifest.yaml:7-16`. Public provider evidence is `DragonRuby/SDL` (`https://github.com/DragonRuby/SDL`, main commit
  `67097705a79bf411cec03667f6d41dffbe699d12`, accessed 2026-12-30, zlib license) per `docs/research/f01/07-hlsl.md:156-161`. Line numbers are 1-based as captured
  for F16 (2027-01-01); reused F01 facts retain their 2026-12-30 capture.
- **Optional probes:** none executed; no probe results claimed. Maintainer-only probes require explicit approval, isolated/synthetic snippets, sanitized results, and
  manifest records; advisory only, never required in CI/users/releases (F16-R2 `docs/requirements/f16-m3-fact-pin-research.md:82-84`; M3-D18
  `docs/requirements/milestone-3-decisions.md:56`; F01-HLSL-34 `docs/research/f01/07-hlsl.md:371-382`).
- **Inspection method (reproducible):** read committed overlays/pack (`internal/metadata/overlays/*.json`, `internal/metadata/packs/dragonruby-7.25.json`,
  `internal/metadata/types.go`, `docs/metadata.md`, `docs/metadata-coverage.json`), F01/F14/F17/F32–F36/F16 requirements, and cited SDK files read-only with line
  numbering (`nl -ba`); pack counts queried read-only from canonical JSON. No SDK files/excerpts included—only derived facts/citations.
- **Locked boundary:** F16 pins facts only; F17 owns additive schema-v1 metadata curation and F32–F36 own behavior
  (`docs/requirements/f17-metadata-contract-curation.md:113-137`; M3-D4/M3-D21 `docs/requirements/milestone-3-decisions.md:42,59`). Do not reopen F01/F05/F14
  decisions; no uncertain/observed/unverified fact is promoted here.

## 1. Shared settled facts (metadata mechanics and current baseline)

- **`settled-confirmed` Pack/schema mechanics:** strict JSON, `metadataSchemaVersion: 1`, additive within major 1; committed overlays layer through the
  maintainer-only generator into the embedded canonical pack and immutable query APIs; runtime reads embedded metadata only (`docs/metadata.md:5-14,100-109,149-190`;
  F05-R2/R3/R5; F14 typed `rbs` section/joins/signature packs follow the same additive schema-v1 pattern, `docs/metadata.md:43-58`, F14-R1/R2/R3/R5). M3 curation
  adds fields/overlays/rules additively without renaming/removing existing IDs (`docs/requirements/f17-metadata-contract-curation.md:27-50`; M3-D21).
- **`settled-confirmed` Committed `dragonruby-7.25` snapshot inventory (read-only counts):** `configSchemas`: 4 schemas / 46 keys (3 `complete`, 1 `partial`);
  `assetRegistry`: 10 kind/extension rules across 4 kinds; `hlsl`: 7 stages, 4 builtins, 3 features; `rules`: 28 entries (none provider `hlsl`; 6 `lint`, 8 `syntax`,
  10 `rbs`, 4 `types`); `api.assetAnnotations`: 4 top-level legacy entries plus duplicate entity/contract legacy representations; 4 explicit `api.gaps`
  (`docs/metadata.md:71-92,194-202`; `docs/metadata-coverage.json:1-62`; `internal/metadata/overlays/config-schemas.json`; `assets.json`; `hlsl.json`; `api.json`;
  `rules.json`). Counts are reproducible from committed files without SDK access.
- **`settled-confirmed` Truthfulness:** consumers emit only from authoritative metadata and stay silent on `partial`/`unknown`/`uncertain`/`unverified`/dynamic
  cases; F17 adds only consumer-required fields/overlays and records evidence-less items as explicit gaps rather than heuristics
  (`docs/requirements/f17-metadata-contract-curation.md:35-48,165-175`; M3-D4/M3-D14–D18).

## 2. HLSL facts (F34–F36)

### 2.1 Settled facts

- **`settled-confirmed` Stage profile:** fragment-only with fixed engine-owned internal vertex stage. `fragment` confirmed; custom
  `vertex`/`geometry`/`hull`/`domain`/`compute`/`mesh` denied/unsupported in the SDL_GPU 2D renderer profile; fixed vertex supplies
  `COLOR0`/`TEXCOORD0`/`SV_Position`, custom fragment consumes `COLOR0`/`TEXCOORD0` and outputs `SV_Target` (F01-HLSL-17..21 `docs/research/f01/07-hlsl.md:154-216`;
  `internal/metadata/overlays/hlsl.json:6-44`; DESIGN §2.1 `docs/DESIGN.md:139-159`, §4.3 `docs/DESIGN.md:1047-1074`; public `DragonRuby/SDL`
  `include/SDL3/SDL_render.h:2929-2943`, `src/render/gpu/SDL_render_gpu.c:948-1001`). `hlsl/unsupported-stage` fires only for unambiguous non-fragment indicators
  where statically certain; ambiguous/mixed/unknown constructs stay silent (F01-HLSL-18; F35-R3 `docs/requirements/f35-hlsl-analyzer-and-contracts.md:68-73`;
  M3-D17).
- **`observed` Entry point/wrapper boundary:** `main(Input) -> Output` is observed/curated convention, not a hard entry-point error; missing-main/signature
  diagnostics stay suppressed until wrapper evidence confirms them. Samples show `Output main(Input input)` and `struct Input`/`Output`
  (`$SDK/samples/14_shaders/04_uniforms/shaders/time_and_mouse.fragment.hlsl:9-18`; F01-HLSL-08/19 `docs/research/f01/07-hlsl.md:95-103,193-202`;
  `internal/metadata/overlays/hlsl.json:37-44`). Do not infer `outputs.shader` exposes every SDL resource/binding capability (F01-HLSL-19).
- **`observed` Toolchain inventory:** `.dragonruby/shadercross/` bundles SDL3_shadercross `3.0.0`
  (`$SDK/.dragonruby/shadercross/include/SDL3_shadercross/SDL_shadercross.h:37-39`; `$SDK/.dragonruby/shadercross/lib/pkgconfig/sdl3-shadercross.pc:8`; F01-HLSL-11
  `docs/research/f01/07-hlsl.md:117-126`) with `libdxcompiler.so`/`libdxil.so` (DXC build/version `unknown`; F01-HLSL-13 `docs/research/f01/07-hlsl.md:131-134`).
  `.dragonruby/spirv-cross/` bundles SPIRV-Cross binaries/libs/headers (F01-HLSL-12 `docs/research/f01/07-hlsl.md:127-130`); headers carry
  `SPDX-License-Identifier: Apache-2.0 OR MIT` (`$SDK/.dragonruby/spirv-cross/include/spirv_cross/spirv_parser.hpp:3`), pkgconfig records Apache-2.0 and Version
  `0.68.0` (`$SDK/.dragonruby/spirv-cross/lib/pkgconfig/spirv-cross-c.pc:2,11`; F01-FIX-09 `docs/research/f01/09-fixtures-and-licensing.md:97-104`). Released
  metadata records `shadercrossVersion: 3.0.0`, `dxcVersion: unknown`, `spirvCross: "unknown version; bundled headers Apache-2.0 OR MIT"` with no hash fields
  (`internal/metadata/overlays/hlsl.json:74-79`; `internal/metadata/types.go:72-77`); see `M3-GAP-020`. Zilant does not redistribute SDK binaries/libs.
- **`settled-confirmed` Uniform descriptor contract:** `outputs.shader` (top-level/render-target) uses ordered `{ type:, value: }` descriptors; `:int`/`:float`
  confirmed/observed and default completion; other symbol types `uncertain`, accepted syntactically with `hlsl/unverified-uniform-type` status/info, never
  hard-errored, excluded from default guaranteed completion. `name:` is not a current binding field; legacy `shader_uniforms` is stale; extra keys
  `additional_keys: unknown`; `value` accepts any Ruby expression without coercion/clamp/strict static type errors where conversion is uncertain (F01-HLSL-27..30
  `docs/research/f01/07-hlsl.md:286-339`; DESIGN §2.1 `docs/DESIGN.md:200-225`; `internal/metadata/overlays/hlsl.json:45-50`;
  `$SDK/samples/14_shaders/04_uniforms/app/main.rb:9-16`). Fragment uniforms bind to `cbuffer` at `b0`/`space3` regardless of cbuffer name (`Uniforms`, `Constants`,
  or any); descriptor-to-member order mapping is `observed` convention for hover/completion/document symbols only, no hard count/order/type mismatch diagnostics
  until wrapper verification (F01-HLSL-28; F35-R6 `docs/requirements/f35-hlsl-analyzer-and-contracts.md:88-92`; `M3-GAP-024`).
- **`settled-confirmed` Texture/render-target contract:** `textures` is an ordered array of render-target symbols, never asset file paths. `t0`/`s0` in `space2`
  reserved for renderer-supplied primary draw/scene texture and never overridden; index `i` maps to `t(i+1)`/`s(i+1)` in `space2`; max 15 additional entries / 16
  samplers per stage; static literal arrays >15 emit `hlsl/texture-binding-limit` at fixed warning severity v1 (M3-D16; no `[hlsl]` config table; configurable
  severity deferred). Dynamic/unknown lengths skip; render targets come from `outputs[:name]`/`args.outputs[:name]` via workspace index; unresolved static targets
  advisory `hlsl/render-target-unresolved`; static literal non-symbol entries get conservative contract diagnostic; duplicate symbols allowed; shader-side slot
  mapping is explanatory status/coverage not hard error; storage/sampler controls beyond observed API not claimed (F01-HLSL-35..38
  `docs/research/f01/07-hlsl.md:384-446`; DESIGN §2.1 `docs/DESIGN.md:254-287`; `internal/metadata/overlays/hlsl.json:52-56,127-133`; public `DragonRuby/SDL`
  `src/render/gpu/SDL_render_gpu.c:1008-1046`, `src/gpu/SDL_sysgpu.h:29`; M3-D16 `docs/requirements/milestone-3-decisions.md:54`; F35-R7/R8/R10
  `docs/requirements/f35-hlsl-analyzer-and-contracts.md:94-133`; `$SDK/samples/14_shaders/05_ripple_effects/shaders/ripples.frag.hlsl:1-8`). Committed bare legacy
  value `hlsl.renderTargets.overflowDiagnostic: "texture-binding-limit"` (`internal/metadata/overlays/hlsl.json:131`) needs canonical `hlsl/*` normalization
  (`M3-GAP-025`).
- **`settled-confirmed` Preprocessor/include policy (user-facing behavior conservative):** lex/parse/preserve all directives and raw ranges verbatim for formatting:
  `#define` object/function-like with line continuations, `#undef`, `#if`/`#ifdef`/`#ifndef`/`#elif`/`#else`/`#endif`, `#include` quoted/angle, `#pragma`, `#line`,
  `#error`, `#warning`, comments, line structure. Only simple decidable conditions/macros select branches; unknown conditions analyze all branches without
  branch-exclusive diagnostics; per-file/include-order macro table with provenance; complex macros degrade `unknown`; guards/`#pragma once` honored, guard-controlled
  cycles allowed, active unguarded cycles diagnosed; depth/size limits. Includes: quoted relative to including file first then existing project/game roots; angle
  uses existing project/game roots plus metadata-declared system-recognition roots only, never arbitrary FS reads; escaping roots `out-of-scope`/unresolved; found
  includes contribute declarations/macros/types/functions; unresolved includes emit `hlsl/include-unresolved` warning/status + downstream missing-symbol suppression
  (F01-HLSL-24/25 `docs/research/f01/07-hlsl.md:244-272`; DESIGN §2.1 `docs/DESIGN.md:161-198`, §4.3 `docs/DESIGN.md:1063-1072`; F34-R6/R7
  `docs/requirements/f34-hlsl-parser-and-profile.md:99-111`; F35-R4 `docs/requirements/f35-hlsl-analyzer-and-contracts.md:75-79`; F36-R3/R5
  `docs/requirements/f36-hlsl-formatter-and-integration.md:71-77,86-105`). Public SDL shaders use includes, but DragonRuby user-facing include/preprocessor behavior
  is unverified/observed and system roots not fully curated (`M3-GAP-022`); metadata `preprocessor.directives` lists only
  `define/undef/if/ifdef/ifndef/elif/else/endif/include/pragma`, omitting `line/error/warning` (`internal/metadata/overlays/hlsl.json:88-104`).
- **`settled-confirmed` Diagnostics/parity boundary:** Zilant parser/analyzer/profile is authoritative for its own diagnostics; no DXC/HLSL compiler parity,
  DragonRuby runtime compile-success promise, or engine error text/code/exit fidelity; no copied DXC/SPIRV-Cross messages; diagnostics never say DXC/DragonRuby will
  reject; shared invalid UTF-8 stays provider `syntax`. Formatter safety uses Zilant reparse/AST equivalence/directive preservation, never DXC. Fingerprint/verification status may appear in metadata/doctor
  output, never per-shader errors; exact DXC version stays `unknown` unless publicly documented or approved-source-confirmed, no binary reverse engineering/string
  scraping (F01-HLSL-31..34 `docs/research/f01/07-hlsl.md:341-382`; DESIGN §2.1 `docs/DESIGN.md:227-252`; M3-D16/D18; F34-R9; F36-R8).
- **`settled-confirmed` (loading/tier decisions) / `observed` (sample dialect) Shader loading/tier/dialect observations:** `.hlsl` files load via game-root-relative `require`, routed to `__require_hlsl_file__`, gated by
  `version_pro?` (Indie/Pro allowed; Standard denied) and `metadata/game_metadata.txt` `shaders=true`; shader must be required before `outputs.shader`; `.hlsl`
  changes hot-reload; samples cover only fragment-style shaders with `.frag.hlsl`/`.fragment.hlsl` suffixes (F01-HLSL-01..07,09,15/16
  `docs/research/f01/07-hlsl.md:9-58,104-113,141-152`; direct `$SDK/docs/oss/dragon/runtime/require.rb:19-23,61-86,121-128`,
  `$SDK/docs/oss/dragon/outputs.rb:936-959`; F01-HLSL-05/F01-TIER-03/08). Legacy `docs/api/outputs.md:927-1080` GLSL API docs are stale and never authority
  (`docs/research/f01/07-hlsl.md:143-148`).

### 2.2 Open HLSL gaps

- **`M3-GAP-020` — Toolchain build/version/hash fingerprint completeness (`open gap`).**
  - *Current state:* shadercross `3.0.0` observed; DXC `libdxcompiler.so`/`libdxil.so` present but exact DXC version/build unknown; SPIRV-Cross pkgconfig/headers
    show `0.68.0`/Apache-2.0 OR MIT but binary build identity/local hashes not captured; metadata has `dxcVersion: "unknown"`,
    `spirvCross: "unknown version; bundled headers Apache-2.0 OR MIT"`, no hash fields (`internal/metadata/overlays/hlsl.json:74-79`;
    `internal/metadata/types.go:72-77`; F01-HLSL-11..13; F01-FIX-09).
  - *Affected consumer/decision:* F34-R8 (`docs/requirements/f34-hlsl-parser-and-profile.md:113-119`), F05-R1/R7, F03 doctor/metadata, F07 profile resolution;
    M3-D18/F01-HLSL-32.
  - *Evidence to promote:* publicly documented DXC/SPIRV-Cross release identity or maintainer-captured known local hashes/provenance via approved generator workflow
    (no binary reverse engineering/string scraping); F17 additive fields preserving unknown states.
  - *Conservative/silent behavior if unavailable:* expose shadercross `3.0.0` as `observed`, DXC/build fields `unknown`; fingerprint/verification status only in
    metadata/doctor, never per-shader diagnostics or version-dependent feature gating; no DXC/engine parity claim; preserve raw provenance/unknown values.

- **`M3-GAP-021` — DragonRuby shader wrapper/compile/entry glue missing (`open gap`).**
  - *Current state:* `$SDK/docs/oss/dragon/runtime/hotload.rb:109` references `dragon/runtime/shaders.rb`, absent from OSS snapshot; `compile_shader`,
    `DR.shader_metadata`, shader internals absent (`$SDK/docs/oss/dragon/runtime/hotload.rb:109`; `$SDK/docs/oss/dragon/runtime/require.rb:61-67`; F01-HLSL-14
    `docs/research/f01/07-hlsl.md:135-139`). Wrapper compile flags, include paths, validation timing, error strings, entry-point name/glue, and `outputs.shader`
    capability exposure unverified (F01-HLSL-14,19,32).
  - *Affected consumer/decision:* F34-R7/R8, F35-R2/R3/R5/R6, F36-R5/R8, F33/F35 shader path-link boundary; M3-D17/D18.
  - *Evidence to promote:* reviewed wrapper source/docs or maintainer-approved isolated synthetic wrapper probe for entry-point/compile flags/validation timing/error
    behavior; public wrapper/provider evidence; never project code/CI/users/releases.
  - *Conservative/silent behavior if unavailable:* keep `main(Input) -> Output` observed/curated and suppress missing-main/signature diagnostics; no wrapper
    compile-success/error-text/validation-timing claims; assume no hidden include paths/flags; formatter refuses only on F34 parser/profile/FormatSafety/shared
    encoding reasons, never wrapper/DXC behavior; unresolved includes warn and suppress downstream missing-symbol noise; no engine execution.

- **`M3-GAP-022` — User-visible preprocessor/include behavior and include-root curation (`open gap`).**
  - *Current state:* locked policy exists (F01-HLSL-24/25), but DragonRuby user-facing preprocessor/include behavior is observed/conservative, not verified
    (`docs/research/f01/07-hlsl.md:260-272`; F01-HLSL-22 lists user-visible preprocessing/includes as uncertain). Metadata `hlsl.preprocessor` has only prose include
    resolution ("project roots"/"configured roots"), no curated known system-root list/profile, omits `line`/`error`/`warning`
    (`internal/metadata/overlays/hlsl.json:88-104`); feature `language-preprocessor` marked `observed` (`:64-67`) but only syntax/preservation evidence exists; no
    include-roots/system-roots inventory.
  - *Affected consumer/decision:* F34-R6/R7/R8, F35-R4, F36-R3/R5; M3-D17/F01-HLSL-24/25.
  - *Evidence to promote:* authoritative DragonRuby docs/team or approved synthetic engine probe for user-visible directive/include handling; reviewed metadata
    curation of recognized system roots/directive inventory; no arbitrary FS reads/compiler execution.
  - *Conservative/silent behavior if unavailable:* apply locked policy conservatively—preserve all directives (including `line`/`error`/`warning`) verbatim; simple
    conditions only; unknown conditions analyze all branches without branch-exclusive diagnostics; honor guards/cycles/limits; quoted includes relative-first then
    existing F04/F06 project/game roots; angle includes project/game roots plus metadata-declared system recognition roots only; out-of-scope/unresolved yields
    `hlsl/include-unresolved` warning/status + suppression; no unsupported-include diagnostics/rejection claims; formatter refuses unknown conditionals/complex
    macros and preserves directives verbatim.

- **`M3-GAP-023` — Advanced HLSL language/builtin/resource-array coverage (`open gap`).**
  - *Current state:* advanced intrinsics, matrices beyond SDL-internal evidence, broader resource arrays, and language-version-specific features are
    `uncertain`/unobserved (`docs/research/f01/07-hlsl.md:220-242`; DESIGN §2.1 `docs/DESIGN.md:161-173`). Metadata has only 3 features (`advanced-intrinsics`
    uncertain, `fragment-main-observed` observed, `language-preprocessor` observed) and 4 builtins (`basic-arithmetic`/`common-texture-sampling` observed;
    `advanced-intrinsics`/`large-matrices` uncertain), no resource-array/language-version entries (`internal/metadata/overlays/hlsl.json:57-73,105-126`;
    `docs/metadata-coverage.json:34-39`).
  - *Affected consumer/decision:* F34-R4/R8, F35-R2/R3/R9/R11, F36-R2/R4/R5; M3-D17/F01-HLSL-22..23.
  - *Evidence to promote:* authoritative docs/wrapper/profile inventory, synthetic fixtures, or maintainer-approved synthetic DXC/shadercross conformance probe
    (advisory only) recording feature/builtin/resource/language statuses with provenance; F17 additive metadata entries.
  - *Conservative/silent behavior if unavailable:* broad common-HLSL parser preserves opaque/unknown nodes losslessly; uncertain/unmodeled features never
    denied/errors/stage errors; completion excludes/marks uncertain entries; no diagnostics for unknown/profile-uncertain constructs; formatter refuses unmodeled
    profile features rather than guessing; no invented feature/builtin matrix or language-version limits.

- **`M3-GAP-024` — Uniform conversion/layout and positional mapping wrapper verification (`open gap`).**
  - *Current state:* `{ type:, value: }` contract, `:int`/`:float` confirmed/observed, name-agnostic `cbuffer` at `b0`/`space3`, and observed positional mapping
    locked, but runtime Ruby-expression-to-uniform conversion/layout/padding/order behavior wrapper-unverified (F01-HLSL-27..30
    `docs/research/f01/07-hlsl.md:286-339`; F01-HLSL-28; DESIGN §2.1 `docs/DESIGN.md:200-225`; `internal/metadata/overlays/hlsl.json:45-50`).
  - *Affected consumer/decision:* F35-R5/R6/R8, F34-R8; M3-D16/D17.
  - *Evidence to promote:* reviewed wrapper source/docs or maintainer-approved isolated synthetic engine probe verifying type conversion, layout/order/padding,
    cbuffer-name irrelevance, and any additional uniform types; F17 additive metadata promotion with provenance.
  - *Conservative/silent behavior if unavailable:* only `:int`/`:float` in default guaranteed completion; other types accepted syntactically with
    `hlsl/unverified-uniform-type` info/status and never hard-errored; no coercion/clamp or strict Ruby type errors on `value`; no hard count/order/type/layout
    mismatch diagnostics; positional mapping only as `mapped-observed` data with explicit skip statuses for dynamic/unresolved paths/includes/complex layouts/unknown
    types; never bind by legacy `name:`/`shader_uniforms`.

- **`M3-GAP-025` — HLSL rule/rule-ID metadata absent and canonical `hlsl/*` normalization (`open gap`).**
  - *Current state:* committed pack has 28 rules and none provider `hlsl`; F34/F35 fixed catalogs (`hlsl/unexpected-token`, `hlsl/expected-token`,
    `hlsl/unterminated-construct`, `hlsl/invalid-literal`, `hlsl/invalid-directive`, `hlsl/limit-exceeded`, `hlsl/include-unresolved`, `hlsl/include-cycle`,
    `hlsl/unsupported-stage`, `hlsl/unknown-identifier`, `hlsl/unknown-function`, `hlsl/invalid-member`, `hlsl/invalid-argument`, `hlsl/invalid-interface`,
    `hlsl/invalid-uniform-descriptor`, `hlsl/unverified-uniform-type`, `hlsl/invalid-texture-entry`, `hlsl/texture-binding-limit`, `hlsl/render-target-unresolved`)
    unregistered (`docs/metadata.md:71-92`; `internal/metadata/overlays/rules.json`; `internal/metadata/packs/dragonruby-7.25.json`). Legacy bare names appear in
    metadata/DESIGN/F01, including `hlsl.renderTargets.overflowDiagnostic: "texture-binding-limit"` (`internal/metadata/overlays/hlsl.json:131`; DESIGN §2.1/§4.3;
    F01-HLSL-35..38). F17-R4 requires F34/F35 canonical rule entries, deterministic legacy-to-canonical query normalization preserving raw legacy value/provenance,
    and F04 non-configurable rejection (`docs/requirements/f17-metadata-contract-curation.md:121-137`; F34-R9
    `docs/requirements/f34-hlsl-parser-and-profile.md:121-139`; F35-R10 `docs/requirements/f35-hlsl-analyzer-and-contracts.md:115-136`; M3-D16).
  - *Affected consumer/decision:* F34-R9, F35-R10, F36-R8, F03 CLI/SARIF/filters, F04 rule catalog; M3-D16/M3-D21.
  - *Evidence to promote:* additive reviewed rule metadata entries owned by F34/F35 using F17 validated schema/registry patterns, plus typed normalization query
    mapping bare legacy logical names to canonical `hlsl/*` IDs while exposing both canonical ID and raw legacy provenance; validation/golden tests for canonical ID
    mapping (including `overflowDiagnostic`) and fixed severities.
  - *Conservative/silent behavior if unavailable:* never emit bare logical names as diagnostic/rule IDs; preserve raw legacy field/provenance without promoting it;
    do not fabricate missing rule metadata or hard-code fallback tables in providers; until canonical entries/normalization exist, do not expose unregistered IDs
    through rule registry/CLI/SARIF filters and keep dependent diagnostics deferred/silent rather than mis-IDed; fixed severities (`hlsl/texture-binding-limit` fixed
    warning v1 per M3-D16) and no `[hlsl]` config table remain locked.

## 3. Config facts (F32)

### 3.1 Settled facts

- **`settled-confirmed` File inventory/location/name:** runtime config files are `<game-root>/metadata/cvars.txt`, `game_metadata.txt`, `ios_metadata.txt`,
  `steam_metadata.txt`; internal markers (`dragonruby_remote_hotload`, `dragonruby_steam_build`, `dragonruby_production_build`), examples
  (`game_metadata.example-*`), Android manifest override XML, and unrecognized platform metadata are not config targets (F01-CFG-01..06,22..26
  `docs/research/f01/05-config-schemas.md:10-61,147-191`; direct `$SDK/mygame/metadata/game_metadata.txt:1-21`, `$SDK/mygame/metadata/cvars.txt:1-62`,
  `$SDK/mygame/metadata/ios_metadata.txt:1-13`; F32-R2 `docs/requirements/f32-runtime-config-provider.md:78-90`). Syntax is line-oriented `key=value` with `#`
  comments/blank lines; engine exposes CVar objects with `value`/`name`/`description`/`type`/`locked` (`args.cvars`, `game_metadata.` prefix; F01-CFG-01..03; direct
  `$SDK/docs/oss/dragon/runtime/window.rb:83-88`, `$SDK/docs/oss/dragon/runtime/developer_support.rb:21-27`). Native parser absent from OSS, so edge behavior is not
  established from source (F01-CFG-04).
- **`settled-confirmed` Schema coverage and canonical decisions:** `cvars.txt` (11 keys), `game_metadata.txt` (23 keys), `ios_metadata.txt` (5 keys) are `complete`;
  `steam_metadata.txt` (7 known keys) is `partial` (F01-CFG-22..26 `docs/research/f01/05-config-schemas.md:154-191`;
  `internal/metadata/overlays/config-schemas.json:6-501`; `docs/metadata-coverage.json:26-33`). Canonical facts include `devtitle` (not `devname`), `shaders` bool
  default false (Standard denied; Indie/Pro allowed), `scale_quality` enum `{0,1,2,3}` default `0`, `orientation` combined enum,
  `orientation_ios`/`orientation_android` enum `{inherit, landscape, portrait}` default `inherit` (Pro), `origin` optional documented-only enum
  `{bottom_left, center}` verification-needed, `orientation_both` runtime-derived/non-settable, `ignore_directories_recursively` included, `hd` Pro allowed with
  Standard/Indie uncertain, Pro metadata keys Pro allowed/Standard+Indie denied, Steam publish capability Indie/Pro allowed (F01-CFG-09..16,22..26
  `docs/research/f01/05-config-schemas.md:123-134,195-249`; tiers `internal/metadata/packs/dragonruby-7.25.json` `tiers`). Template/docs evidence:
  `$SDK/mygame/metadata/game_metadata.txt:16-191`, `$SDK/mygame/metadata/cvars.txt:4-62`, `$SDK/mygame/metadata/ios_metadata.txt:1-13`,
  `$SDK/docs/api/cvars.md:24-53`, `$SDK/docs/guides/deploying-to-steam.md:150-168`; template confirms `orientation`, `aspect_mode`, `aspect_size` (allowed seed
  values + snap-down note), `scale_quality`, `hd`, `ignore_directories*`, Pro keys (`$SDK/mygame/metadata/game_metadata.txt:27-191`).
- **`settled-confirmed` Parser/validator policy:** forgiving lossless parsing (UTF-8 optional BOM/LF/CRLF; blank and first-non-whitespace `#` comments; `key=value`
  trimmed only for interpretation with raw spans retained; inline `#` stays value content; malformed/empty-key lines diagnosed and skipped while parsing continues;
  case-sensitive keys; strict typed values without coercion/clamp/guessing). Validation is metadata-authoritative: complete schemas diagnose known-key invalid values
  and unknown keys with confident canonical quick-fixes; partial Steam schema has no unknown-key/absence diagnostics; duplicates warn with last-wins interpretation
  (`ambiguous/verify`) and retain all occurrences; no required/absence diagnostics for template/blank files; derived keys get specific explanation/removal fix data;
  config files never formatted; config diagnostics distinct from fatal `zilant.toml` errors (F01-CFG-17..21 `docs/research/f01/05-config-schemas.md:253-305`; DESIGN
  §2.1 `docs/DESIGN.md:406-475`; F32-R3..R8 `docs/requirements/f32-runtime-config-provider.md:92-190`; M3-D14). Explicit-only quick fixes are labeled `unsafe`, never
  auto-applied, and CLI `--fix` never rewrites runtime config (F32-R6/R8; M3-D14).
- **`settled-confirmed` Steam/iOS boundaries:** `steam_metadata.txt` is filtered from published games, Indie/Pro capability only; known keys `steam.publish` bool
  default false, `steam.branch` arbitrary string (`public` convention), `steam.username`, `steam.appid`,
  `steam.linux_depotid`/`steam.windows_depotid`/`steam.mac_depotid` loose IDs; no unknown-key/absence diagnostics, no secret/value logging
  (`docs/research/f01/05-config-schemas.md:147-174`; direct `$SDK/docs/guides/deploying-to-steam.md:150-168`). `ios_metadata.txt` complete keys
  `teamid`/`appid`/`appname`/`devcert`/`prodcert` strings; blank template values produce no missing-key diagnostics; `appname` <10-character guidance is hint only;
  no secrets/value logging (`docs/research/f01/05-config-schemas.md:135-146,175-180`; direct `$SDK/mygame/metadata/ios_metadata.txt:1-13`,
  `$SDK/docs/api/cvars.md:49-53`).

### 3.2 Open config gaps

- **`M3-GAP-026` — Native config parser `ambiguous/verify` backlog (`open gap`).**
  - *Affected consumer/decision:* F32-R3/R4/R5/R6/R7/R10, F01-CFG-17..21, M3-D2/M3-D14 (`docs/research/f01/05-config-schemas.md:293-305`;
    `docs/requirements/f32-runtime-config-provider.md:35-44`). All 12 F01-CFG-21 items remain verification items with no engine-parity claim until verified via
    DragonRuby docs/team or approved probe under F01-GAP-09 rules; native parser source absent (F01-CFG-04).
  - *Evidence to promote (all items):* authoritative native parser source/docs/team clarification or explicitly approved isolated synthetic engine probe; any change
    is a deliberate parser/schema/profile update, never silent drift.

  | # | F01-CFG-21 `ambiguous/verify` item | Required F32 conservative/silent behavior until verified | Item-specific promotion evidence |
  |---|---|---|---|
  | 1 | Inline `#` after value | Keep `#` as value content (not stripped); string values preserve it; no invented stripping/comment splitting | Native parser/docs/approved probe |
  | 2 | Whitespace around key/`=`/value (tabs/leading spaces) | Trim line/key/value only for interpretation; retain raw spans/bytes; no rewrite | Native parser/docs/approved probe |
  | 3 | Duplicate key precedence | Warn on duplicate, retain all occurrences, interpret last-wins (`ambiguous/verify`); no auto-delete | Native parser/docs/approved probe |
  | 4 | Unknown-key engine behavior (ignored/error/registered) | Complete schemas warn/diagnose only per metadata; partial schema silent; no runtime failure/ignore claims | Native parser/docs/approved probe |
  | 5 | Malformed lines/empty values/missing `=` | Diagnose malformed/empty-key and skip line, continue parsing; empty value valid for string keys, invalid for non-string; no edit fix | Native parser/docs/approved probe |
  | 6 | Boolean/number coercion of unusual forms (`TRUE`, `1`, whitespace, empty) | Strict lowercase `true`/`false`/integer/number parsing, no coercion; invalid diagnoses and is not applied | Native parser/docs/approved probe |
  | 7 | Invalid enum/range fallback/clamping | Diagnose invalid enum value when closed enum; never clamp/rewrite/guess; range behavior silent unless metadata supplies authoritative range (`M3-GAP-027`) | Native parser/docs/approved probe |
  | 8 | Comment indentation | Lines whose first non-whitespace char is `#` are comments; preserve text/indentation untouched | Native parser/docs/approved probe |
  | 9 | Key/value case sensitivity | Keys exact/case-sensitive lowercase canonical; values exact canonical enums/booleans; no case folding | Native parser/docs/approved probe |
  | 10 | BOM/CRLF handling | Accept optional single UTF-8 BOM and LF/CRLF losslessly; no false diagnostics; invalid UTF-8 uses shared `syntax/invalid-utf8` | Native parser/docs/approved probe |
  | 11 | `origin` documented-only and `orientation_ios`/`orientation_android` `include?` permissiveness | Include `origin` optional verification-needed with no absence warning; validate mobile orientation against documented `{inherit,landscape,portrait}` enum, not substring permissiveness | Docs/team/approved probe for runtime permissiveness |
  | 12 | `steam_metadata.txt`/platform schema completeness (F01-GAP-22) | Keep Steam coverage `partial`: known keys validated/completed; unknown keys/absence silent; no guessed keys; internal markers/XML/unknown files excluded | Docs/team/approved probe or complete authoritative schema evidence |

  - *Conservative/silent behavior if unavailable (overall):* apply F01-CFG-17..21/F32 policy exactly; no engine-parity claim; no coercion/clamping/value
    rewriting/speculative diagnostics; preserve raw text/ranges and parse continuation; fixtures cover every case.

- **`M3-GAP-027` — Config schema metadata fields and Steam/tier notes incomplete (`open gap`).**
  - *Current state:* committed schema keys carry only `name`/`type`/`allowed`/`default`/`tier`/`status`/`provenance` (optional `settable`/`description` exist in
    `ConfigKey`, `internal/metadata/types.go:29-39`; actual pack/overlay has no key descriptions or settable flags). Gaps: (a) no reviewed suggestion mapping
    fields/entries (`devname`→`devtitle` not represented; F01-CFG-10/F32-R4 expect metadata mapping or deterministic unique close match); (b) `orientation_both`
    absent from `configSchemas` despite F01-CFG-15/F05-R7 expecting derived/non-settable metadata; (c) no numeric range/min/max constraints for integer keys
    (`webserver.port`, `renderer.background_sleep`, `aspect_size`; aspect_size template allowed seed lists `$SDK/mygame/metadata/game_metadata.txt:35-59` not in
    pack; pack has only `type: int`, `default: 720`, `internal/metadata/overlays/config-schemas.json:193-199`); (d) no sensitivity flags for secret-like keys
    (`types.go:29-39` has no sensitivity field; F32 treats all values as potentially sensitive); (e) no per-key concise hover summaries/descriptions (`Description`
    field exists but no values in pack); (f) `ios_metadata`/`steam_metadata` keys carry no per-key `tier`/tier notes (pack `configSchemas` ios/steam entries; `tiers`
    has `feature.steam_publish` only; F01-CFG-23/24/F32-R4 prefer tier notes as metadata/hover data); (g) Steam schema remains `partial` with 7 known keys, no sample
    template/SDK completeness (`docs/research/f01/05-config-schemas.md:147-174,187-191`; `internal/metadata/overlays/config-schemas.json:442-501`).
  - *Affected consumer/decision:* F32-R4/R5/R6/R7/R10, F17-R4 (`docs/requirements/f17-metadata-contract-curation.md:121-136`), M3-D4/D14/D21; F01-CFG-09..16,22..26.
  - *Evidence to promote:* reviewed F17 additive overlays with citations/provenance for suggestion mappings, derived/non-settable key metadata, authoritative numeric
    ranges (from template/docs/source, no guessed bounds), sensitivity/redaction flags, original concise summaries, iOS/Steam per-key tier notes, and any extra Steam
    keys via docs/team/approved probe; schema/validation/query tests.
  - *Conservative/silent behavior if unavailable:* no hard-coded key facts in F32; derive behavior only from available metadata:
    - No suggestion mapping → suggest/fix unknown keys only via F32-R4 documented deterministic unique close-match rule; never guess across equally close candidates
      or invent aliases.
    - No derived key metadata → do not hard-code `orientation_both`; emit no derived-key explanation/removal fix and do not reinterpret as settable; complete-schema
      unknown-key path may apply only without claiming derived semantics.
    - No numeric range → validate only strict integer syntax/type, no invented bounds/range diagnostic, no clamp/snap/rewrite (even where template notes snapping);
      defaults only as metadata supplies.
    - No sensitivity flags → treat every raw value as potentially sensitive; never echo values in diagnostics/hover/quick-fix/logs; prefer no current-value display
      in M3 data.
    - No summary/description → hover/completion show only present metadata facts (type/allowed/default/coverage/tier/status/provenance); do not fabricate
      documentation prose.
    - No iOS/Steam tier notes → no tier diagnostics (config provider codes fixed; no tier rule) and no invented tier badges; Steam partial schema stays permissive
      with known-key validation/completion only and no unknown-key/absence diagnostics; tier capability metadata remains data/hover-only; never log secrets.
    - Steam partial → keep `coverage: partial`; no unknown-key/missing-key diagnostics or guessed keys until authoritative evidence expands metadata.

## 4. Asset facts (F33/F34–F36)

### 4.1 Settled facts

- **`settled-confirmed` Extension registry/statuses:** metadata registry uses `confirmed`/`observed`/`documented-unverified`/`unknown` and profile/version
  provenance; committed rules: sprite `.png` confirmed, `.gif` observed, `.svg` documented-unverified; audio `.ogg`/`.wav` confirmed, `.mp3` observed; font `.ttf`
  confirmed, `.otf` documented-unverified; shader `.hlsl` confirmed, `.glsl` documented-unverified; data/files open set. Extension classification case-insensitive
  while FS resolution/IDs exact-case; unknown/unverified-extension files indexed with kind/status, never dropped; missing-asset existence checks
  extension-independent; no unsupported-format diagnostics for existing unknown/unverified extensions; completion offers confirmed+observed only for expected kind;
  hover shows kind/status (F01-AST-11..15 `docs/research/f01/06-assets.md:124-169`; DESIGN §4.3 `docs/DESIGN.md:1124-1144`;
  `internal/metadata/overlays/assets.json:5-119`; F33-R3/R7 `docs/requirements/f33-asset-path-provider.md:111-125,191-197`).
- **`settled-confirmed` Data-overlay policy:** file APIs (`DR.read_file`, `parse_json_file`, etc.) are confirmed `data/`-first reads then game-root reads
  (`$SDK/docs/api/runtime.md:855-878`; F01-AST-04/16); development writes go to game root, production writes to OS save sandbox, never `data/` as output target.
  Render/audio/font/shader loaders use game-root primary; a data-only relative match is `overlay-unverified` (no missing diagnostic, not default guaranteed
  completion; optional unverified grouping with provenance only); both existing → game-root primary with data shadow/candidate note; neither → missing only for
  authoritative static known input slot; shader require/asset paths follow loader rule; Ruby source require stays game-root based and emits no F33 missing diagnostic
  (F01-AST-16..20 `docs/research/f01/06-assets.md:171-205`; DESIGN §4.3 `docs/DESIGN.md:1146-1165`; F33-R5/R7
  `docs/requirements/f33-asset-path-provider.md:146-168,191-197`; M3-D9/D15).
- **`settled-confirmed` Canonicalization/resolution policy:** preserve raw source/disk/original literal; canonical key is game-root-relative POSIX `/`: strip leading
  `./` silently, collapse repeated `/`, remove interior `.`, resolve `..` lexically, remove trailing `/` for directory references; base is game root for assets/file
  APIs/shaders and containing-file dir for `require_relative` (canonicalized inside game root). After Ruby literal decoding, `\` is separator candidate with
  `asset/non-portable-separator` warning and slash-normalized target primary; literal-backslash-only match is `literal-backslash-unverified` (no missing); both
  existing → ambiguity without auto-select. Exact-case indexed matching independent of host FS; case-insensitive-only candidates → `case-mismatch` warning (not
  missing); multiple variants ambiguous, exact wins; uppercase/whitespace naming warnings no auto-rename; Unicode exact codepoint with optional unverified NFC/NFD
  warning. Absolute `/foo`, drive, UNC, `~`, escaping `..` classify `absolute`/`out-of-root` and never resolve/missing (conservative validity warning only in known
  game-root-relative contexts); in-root `..` normalizes; NUL/control yields `path-syntax` diagnostic without FS access. Result carries
  rawPath/canonicalKey/candidatePaths/resolutionStatus/matchedPath/warnings/overlay/primary flags (F01-AST-21..26 `docs/research/f01/06-assets.md:207-261`; DESIGN
  §4.3 `docs/DESIGN.md:1167-1194`; metadata pathPolicy `internal/metadata/overlays/assets.json:112-118`; F33-R5
  `docs/requirements/f33-asset-path-provider.md:146-168`).
- **`settled-confirmed` Annotation gating/authority:** metadata-owned annotations attach by canonical entity/contract/field IDs to method params/overloads, hash
  fields, tuple slots, collection/element schemas, attr-macro properties, and source/shader resolvers; fields include
  assetKind/direction/resolver/valuePolicy/symbolsAllowed/profile/version/owner IDs/status/citation/reviewer/notes. Only `confirmed`/`curated` activate completion
  filtering, go-to-definition/hover, and missing diagnostics; `partial`/`unverified` are informational hints only. Missing diagnostics require authoritative
  annotation, static path in known slot, resolver outcome `missing`; dynamic/interpolated strings, symbols (permitted where `symbolsAllowed`), splats, unknown
  shapes, unannotated contexts, output/write/screenshot paths, and out-of-root/absolute paths never get missing diagnostics; no name/content/parameter heuristics;
  low coverage never changes unannotated behavior (F01-AST-27..32 `docs/research/f01/06-assets.md:263-329`; DESIGN §2.1/§4.3 `docs/DESIGN.md:369-404,1196-1224`;
  F33-R2/R4/R7 `docs/requirements/f33-asset-path-provider.md:94-109,127-144,191-197`; M3-D15).
- **`observed` Reference/symbol boundaries:** static asset contexts observed include sprite hash/array-class `path`, `primitives`/`static_sprites`/`debug`,
  label/font hash/array slot, `DR.calcstringbox`/`set_cursor`, audio `args.audio[...]`/`outputs.sounds`/`Sound.parse`, file APIs, shaders; render-target/built-in
  symbols (`:solid`, `:name`, `args.outputs[:name]`, `pixel`/`solid` reserved) are never missing files; screenshots/writes are output paths not input assets
  (F01-AST-06,08,09,10; `docs/research/f01/06-assets.md:60-122`). Current metadata has only 4 asset roles and in legacy forms (`M3-GAP-029`); candidate contexts
  remain advisory leads, not annotations.

### 4.2 Open asset gaps

- **`M3-GAP-028` — Asset runtime resolution/extension/suffix unknowns (`open gap`).**
  - *Affected consumer/decision:* F33-R2/R3/R4/R5/R7/R10, F34-R7/F35-R6/R8/F36-R6 shader path/suffix integration, M3-D4/D15/D17; F01-AST-12..26.

  | Open item | Current evidence/status and committed metadata | Evidence needed to promote | Required conservative/silent behavior if unavailable |
  |---|---|---|---|
  | Loader data-overlay runtime behavior | File APIs `data/`-first confirmed-source (`$SDK/docs/api/runtime.md:855-878`); whether render/audio/font/shader loaders consult `data/` undocumented/open (F01-AST-04/17; `docs/research/f01/06-assets.md:38-44`; metadata pathPolicy says unverified overlay, `assets.json:114`) | Docs/team or approved isolated engine probe per F01-AST-19/F16-R2; corpus evidence | Game-root primary for loaders; data-only → `overlay-unverified` hint, no missing diagnostic, excluded from default completion; both → game-root primary + data shadow note; neither → missing only authoritative static slot; never promote to confirmed data-first; file APIs stay data-first |
  | Case-sensitivity runtime behavior | Engine behavior across host OSes unverified; policy exact indexed matching independent of host FS (F01-AST-23/26; `docs/research/f01/06-assets.md:226-235,253-261`) | Docs/team/approved probe on case-sensitive/case-insensitive OS behavior | Exact-case indexed match; no exact hit + case-insensitive candidates → `case-mismatch` warning not missing; multiple variants ambiguous, exact wins else no auto-pick; naming-policy warnings no rename; Unicode exact codepoint, NFC/NFD optional unverified warning only |
  | Backslash/separator runtime behavior | After Ruby literal decoding policy treats `\` as separator candidate + warning; literal-backslash/literal filename ambiguity unverified (F01-AST-22; `docs/research/f01/06-assets.md:219-225`) | Docs/team/approved probe for engine backslash acceptance and literal-backslash files | Slash-normalized portable key primary; non-portable-separator warning; literal-backslash-only → `literal-backslash-unverified` no missing; both → ambiguity no auto-select broken target; completion inserts `/` only |
  | Absolute/out-of-root runtime behavior | Sandboxed file API documented (`$SDK/docs/api/runtime.md:855-878`); loader behavior for absolute/drive/UNC/`~`/escaping `..` unverified (F01-AST-24/26; `docs/research/f01/06-assets.md:236-242`) | Docs/team/approved probe for loader/file API absolute/traversal handling | Classify `absolute`/`out-of-root`; never resolve against game root, never missing; conservative validity warning in known game-root-relative contexts; in-root `..` normalizes; NUL/control `path-syntax` diagnostic without FS access |
  | Unverified/unknown extension runtime acceptance | `.gif`/`.mp3` observed, `.svg`/`.otf`/`.glsl` documented-unverified, other image/audio/font/shader extensions unknown; runtime acceptance unverified (F01-AST-12..15; `docs/research/f01/06-assets.md:131-169`) | Docs/team/approved probe + reviewed registry metadata updates with provenance; corpus statuses | Index all files and preserve status; no unsupported-format diagnostics for existing unknown/unverified extensions; completion offers confirmed+observed only for expected kind; hover shows kind/status (never unsupported claim unless authority); missing-asset existence independent of extension; data/files open-set |
  | Shader suffix metadata missing | Observed `.frag.hlsl`/`.fragment.hlsl` suffixes exist (F01-HLSL-01 `docs/research/f01/07-hlsl.md:9-18`; F01-AST-12 `docs/research/f01/06-assets.md:139-140`) and F17-R4 requires suffix metadata, but committed `assetRegistry` lists only `.hlsl` confirmed and `.glsl` documented-unverified (`internal/metadata/overlays/assets.json:87-106`) | Reviewed F17 additive shader-suffix classification metadata with status/provenance (observed suffixes), validated queries | Classify `.hlsl` files via confirmed `.hlsl` extension only; do not hard-code suffix lists, filter by suffix, reject/flag suffixes, or invent suffix statuses; `.frag.hlsl`/`.fragment.hlsl` remain accepted `.hlsl` files (F36 supports `.hlsl` formatter association); no unsupported/format diagnostic; F17 adds metadata |

  - *Evidence to promote (all):* read-only SDK docs/source or explicitly approved isolated synthetic engine probe under F16-R2/M3-D18/F01-GAP-09; never
    CI/users/project execution; statuses move only via reviewed F17 metadata/overlay profile updates, never code hardcoding.
  - *Conservative/silent behavior if unavailable (overall):* implement F01-AST-16..26/F33 policy as written; hold `overlay-unverified`/status warnings without false
    missing diagnostics; no runtime parity claim; no unsupported-format diagnostics; no auto-rewrites/renames/case folding.

- **`M3-GAP-029` — Asset annotation baseline migration and unannotated candidate contexts (`open gap`).**
  - *Current state (legacy duplicate forms):* overlay/pack has 4 top-level `api.assetAnnotations` with legacy `status: "authoritative"` for `DR.read_file`
    (`param.path`, `file-read`, input, any-file), `DR.write_file` (`param.path`, `file-write`, output, any-file), `GTK::Outputs#sprites` (`element.path`, `loader`,
    input, sprite), `GTK::Outputs#shader` (`hash.path`, `shader-loader`, input, shader) (`internal/metadata/overlays/api.json:174-223`). Same 4 roles appear
    statusless as entity-level `api.entities[].annotations` (`api.json:59-66,77-84,104-112,123-130`); `DR.read_file` additionally has embedded statusless contract
    parameter role map (`api.json:50-57`; pack mirrors forms). Only entity-level `GTK::Outputs#sprites` carries `symbolsAllowed: true` (`api.json:104-112`);
    top-level sprites annotation omits it (`api.json:200-210`). All lack canonical status (`confirmed`/`curated`/`partial`/`unverified`), `valuePolicy`,
    profile/version. F17-R4 locks migration: accept legacy `authoritative` as alias normalized to `confirmed`; statusless entity/embedded forms projected through
    reviewed migration to canonical status; one annotation per canonical role with precedence top-level > entity > embedded, merged provenance/reviewer, conflict
    validation errors, preserved `symbolsAllowed: true`, absent `symbolsAllowed` default false, absent `valuePolicy`/profile/version migrated to
    `static-literal`/`dragonruby-7.25` with explicit provenance; F33 consumes normalized annotations only
    (`docs/requirements/f17-metadata-contract-curation.md:47,113-137`; F33-R2 `docs/requirements/f33-asset-path-provider.md:94-109`).
  - *Current state (candidate/unannotated contexts):* observed candidate contexts in F01 06-assets §3 (`docs/research/f01/06-assets.md:60-107`) cover sprite
    hash/array-class and `primitives`/`static_*`/`debug`, labels/font hash/array slot/`DR.calcstringbox`/`set_cursor`, audio
    `args.audio[...]`/`outputs.sounds`/`Sound.parse`, data/file APIs beyond `read_file`/`write_file`, shader require/source and `outputs.shader`, and output-only
    paths; committed annotations cover only the 4 roles above, so many path-like contexts remain unannotated. Candidate discovery from docs/contracts/OSS/samples is
    advisory; documented public API is authority; OSS supplies structural candidates; samples are validation/coverage leads only; stale/conflicting docs never
    annotate; unknown arity/shape never invented (`docs/research/f01/06-assets.md:278-329`; F17-R4; F33-R2/R4).
  - *Affected consumer/decision:* F33-R2/R4/R7/R10, F17-R4, F34/F35 shader path/source annotation boundary; M3-D4/D15.
  - *Evidence to promote:* F17 compatibility migration implementation/tests proving canonical deduplication, normalization, `symbolsAllowed` preservation, conflict
    rejection, coverage counts; reviewed F17 overlays attaching roles to existing structured contracts/fields for F16-identified F33 gaps with
    citations/reviewer/status (`confirmed`/`curated` required for missing diagnostics; partial/unverified informational only); no heuristic/invented contract shapes.
  - *Conservative/silent behavior if unavailable:* F33 consumes no raw legacy form as authoritative and emits no missing-asset diagnostics or filtered
    completion/fixes from un-migrated entries; only canonical F17-normalized `confirmed`/`curated` annotations activate completion/goto/hover/missing;
    partial/unverified hints only; preserve legacy `symbolsAllowed: true` semantics during any migration (do not silently drop it); unannotated contexts get no
    missing diagnostics, no proposed fixes, no filtered completion assumptions; no name/content/extension/parameter heuristics; outputs/writes/screenshots never
    missing; dynamic/interpolated/splats/symbols skipped per policy; low annotation coverage never changes behavior; F17 adds annotations for F33-required gaps only,
    never F33.

## 5. Handoff notes

- `M3-GAP-020`–`M3-GAP-025` (HLSL), `M3-GAP-026`–`M3-GAP-027` (config), and `M3-GAP-028`–`M3-GAP-029` (assets) are the unresolved/verification items for the F16 gap
  register and fold-in (F16-R5/R7); they are consolidated in [`gap-register.md`](gap-register.md), with fold-in references in the affected requirement docs (2027-01-01).
- No statuses promoted: fragment stage and provider/interface basics remain confirmed; entrypoint, positional uniform mapping, shadercross `3.0.0`, observed HLSL
  constructs stay observed/curated; advanced HLSL features, exact DXC version, loader data overlay, runtime path behavior, unverified extensions stay
  uncertain/unverified; legacy annotations stay legacy until F17 migration.
- Optional verification remains approval-only, synthetic-input-only, sanitized, never a CI/user/release dependency (F16-R2; M3-D18; F01-HLSL-34). Required CI stays
  offline, SDK-free, deterministic.
