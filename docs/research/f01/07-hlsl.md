# 07 — HLSL Shader Facts

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`

## 1. Files, extensions, and sample inventory

- **F01-HLSL-01 (`observed`)** — Six `.hlsl` files exist in the SDK, all under
  `samples/14_shaders/` in five sample apps:
  - `01_hello_world/shaders/effect.frag.hlsl`
  - `02_flow_like_water/shaders/effect.frag.hlsl`
  - `03_shaders_on_render_targets/shaders/blue_left_side.fragment.hlsl`
  - `03_shaders_on_render_targets/shaders/blue_right_side.fragment.hlsl`
  - `04_uniforms/shaders/time_and_mouse.fragment.hlsl`
  - `05_ripple_effects/shaders/ripples.frag.hlsl`
  - Observed suffixes: `.frag.hlsl` and `.fragment.hlsl`; directory
    `<game root>/shaders/`.
- **F01-HLSL-02 (`confirmed-source`)** — Shaders are loaded with `require` using a
  game-root-relative path, e.g. `require "shaders/effect.frag.hlsl"`
  (`samples/14_shaders/01_hello_world/app/main.rb:1`); samples list the same path
  in `outputs.shader` (`:8-10`).
- **F01-HLSL-03 (`confirmed-source`)** — `require` routes paths ending in `.hlsl`
  to `__require_hlsl_file__` (`docs/oss/dragon/runtime/require.rb:22-27,85-86,121-127`).

## 2. Loading and tier gating

- **F01-HLSL-04 (`confirmed-source`)** — `__require_hlsl_file__` calls
  `assert_shaders_enabled!`, tracks the path in `@required_files`, and compiles via
  `compile_shader` if not already in `@shader_metadata`
  (`runtime/require.rb:61-67`).
- **F01-HLSL-05 (`confirmed-source`)** — `assert_shaders_enabled!` requires:
  1. `version_pro?` (true for any non-Standard license per
     `docs/api/runtime.md:1195-1197`), otherwise raises “Shaders are only available
     in the DragonRuby Pro License” (`runtime/require.rb:70-71`);
  2. `@args.cvars["game_metadata.shaders"].value` truthy, otherwise raises an error
     instructing the user to add `shaders=true` to `metadata/game_metadata.txt`
     (`require.rb:73-80`).
  - **Tier conflict:** the raised message says Pro-only while the code checks
    `version_pro?` (not Standard); old docs say Indie and Pro
    (`docs/api/outputs.md:929`); changelog current tags shader features `[Pro]`
    (`CHANGELOG-CURR.txt:37-68`), older changelog has `[Pro] [Indie] [Shaders]`
    (`docs/changelog.txt:1702-1705`). See `01-release-and-tiers.md`.
  - **Tier decision (2026-12-30):** runtime gate is authoritative: Standard denied;
    Indie and Pro allowed. Lint may flag Standard shader use; do not warn on Indie;
    Pro-only error text/recent changelog discrepancy tracked for verification.
- **F01-HLSL-06 (`confirmed-source`)** — `outputs.shader = { path: ... }` requires
  the shader to have been `require`d first; setting a path not present in
  `DR.shader_metadata` raises:
  “Shader must be required before it can be used.” (`docs/oss/dragon/outputs.rb:936-953`).
  `nil`, missing `:path`, or blank path disables the shader (`outputs.rb:955-959`).
  `TopLevelOutputs` and `RenderTargetOutputs` both include `ShaderProps`
  (`outputs.rb:993-1024`), so shaders attach to the top-level output or a render
  target (`samples/14_shaders/03_shaders_on_render_targets/app/main.rb:9-27`; sample
  05 uses `outputs[:scene].shader`, `:96-103`).
- **F01-HLSL-07 (`confirmed-source`)** — Shader files participate in hot reload:
  `.hlsl` changes are detected by mtime and recompiled in
  `reload_shader_file_if_needed` (`runtime/hotload.rb:181-207`).

## 3. Shader API shape and interface

### Sampled Ruby usage

- **Basic shader:** `outputs.shader = { path: "shaders/effect.frag.hlsl" }`
  (`samples/14_shaders/01_hello_world/app/main.rb:8-10`).
- **Textures (render targets):**
  - Sample 02: `outputs.shader = { path: "shaders/effect.frag.hlsl",
    textures: [:displacement] }` (`samples/14_shaders/02_flow_like_water/app/main.rb:46-49`).
  - Sample 05: `textures: [:displacement, :soup, :mask]`
    (`samples/14_shaders/05_ripple_effects/app/main.rb:96-103`).
  - In those shaders, `scene`/`tex_scene` is `register(t0, space2)`;
    `displacement_map` is `register(t1, space2)`; sample 05 uses `scene` t0,
    `displacement` t1, `soup` t2, `mask` t3
    (`samples/14_shaders/02_flow_like_water/shaders/effect.frag.hlsl:1-8`;
    `samples/14_shaders/05_ripple_effects/shaders/ripples.frag.hlsl:1-8`).
  - This matches old docs stating `tex0` is reserved for what is rendered to the
    screen and up to 15 additional render targets can be bound
    (`docs/api/outputs.md:1011-1015`), although the binding API changed from
    `shaders_tex1..15` to `textures: [...]`.
- **Uniforms:**
  - Sample 04 sets `uniforms: [ { type: :int, value: Kernel.tick_count }, { type:
    :float, value: mouse_x }, { type: :float, value: mouse_y } ]`
    (`samples/14_shaders/04_uniforms/app/main.rb:9-16`).
  - The shader declares:
    `cbuffer Uniforms : register(b0, space3) { int tick_count; float mouse_x; float
    mouse_y; };` (`samples/14_shaders/04_uniforms/shaders/time_and_mouse.fragment.hlsl:3-7`).
  - Uniforms in the array have no names in the sample; ordering corresponds to
    cbuffer member order. Current documented types observed: `:int` and `:float`
    (see changelog “Added ability to define uniforms”, `CHANGELOG-CURR.txt:52-53`).
  - Old docs (`docs/api/outputs.md:966-1009`) show a different
    `shader_uniforms` named-hash API and GLSL; this is stale.

### Observed HLSL dialect/constructs

- **F01-HLSL-08 (`observed`)** — All six sample shaders use HLSL with:
  - resource declarations: `Texture2D <name> : register(tN, space2);`,
    `SamplerState <name> : register(sN, space2);`
  - optional uniform buffer: `cbuffer Uniforms : register(b0, space3) { ... };`
  - `struct Input { float4 tex_color : COLOR0; float2 tex_coord : TEXCOORD0; };`
  - `struct Output { float4 frag_color : SV_Target; };`
  - entry signature `Output main(Input input)` (all samples)
  - basic HLSL features: `float2/3/4`, `int`, `if/else`, `.Sample(sampler, uv)`,
    `dot`, `clamp`, `lerp`, `abs`, `sin`, arithmetic, comments.
- **F01-HLSL-09 (`observed`, stage part superseded by F01-HLSL-17)** — Only
  fragment-style shaders are represented in samples: no vertex/compute entry
  points, no `#include`/preprocessor use, no multiple render targets, no explicit
  shader profile/model target, and no GLSL files were found under `samples/` (file
  extension scan). Shader stages are now resolved by the public SDL provider
  contract (F01-HLSL-17); preprocessor/language support remains open
  (F01-GAP-28).
- **F01-HLSL-10 (`observed`)** — Only `t0`/`t1..` and `s0`/`s1..` in `space2`, and
  `b0` in `space3`, were observed. Exact register/space contract for the engine
  beyond the samples is not documented in the inspected files.

## 4. Compiler/toolchain inventory

- **F01-HLSL-11 (`confirmed-source`)** — `.dragonruby/shadercross/` bundles
  **SDL3_shadercross 3.0.0**:
  - Version macros in
    `.dragonruby/shadercross/include/SDL3_shadercross/SDL_shadercross.h:37-39`
    (`MAJOR 3`, `MINOR 0`, `MICRO 0`), and CMake version file sets
    `PACKAGE_VERSION "3.0.0"`.
  - `bin/shadercross`, `lib/libSDL3_shadercross.a`, `lib/libdxcompiler.so` (~38 MB),
    `lib/libdxil.so`, plus pkgconfig/cmake metadata.
  - License: zlib-style text at
    `.dragonruby/shadercross/share/licenses/SDL3_shadercross/LICENSE.txt`.
- **F01-HLSL-12 (`confirmed-source`)** — `.dragonruby/spirv-cross/` bundles
  SPIRV-Cross binaries/libraries (`bin/spirv-cross`, `lib/libspirv-cross-*.a`,
  headers). No separate license file was found inside `.dragonruby/spirv-cross/`
  in this inspection; project does not redistribute SDK files, but note for record.
- **F01-HLSL-13 (`open`)** — The exact DXC (DirectX Shader Compiler) build/version
  behind `libdxcompiler.so` is not exposed in docs/CMake version files inspected;
  derive from binary strings/changelog if needed. The presence of SDL_shadercross
  + DXC + SPIRV-Cross confirms an HLSL→SPIR-V/cross-compile pipeline is bundled.
- **F01-HLSL-14 (`observed`)** — `docs/oss/dragon/runtime/hotload.rb:109` references
  `dragon/runtime/shaders.rb`, but no such file exists in `docs/oss/dragon/`.
  Shader compilation/metadata internals (`DR.shader_metadata`, `compile_shader`,
  `DR.shader_*`) are not present in the OSS snapshot; API behavior is inferred from
  samples and remaining OSS files.

## 5. Documentation staleness

- **F01-HLSL-15 (`confirmed-source`)** — `docs/api/outputs.md:927-1080` documents
  the legacy GLSL shader path (`shader_path`, `shader_uniforms`, `shader_tex1..15`,
  `shaders/example.glsl`, `uniform sampler2D`, `gl_FragColor`) and says “Shaders
  must be GLSL ES2 compatible”; this conflicts with the current HLSL `.hlsl`
  samples and `outputs.shader`/`textures`/`uniforms` API. Do not use this docs
  section as the source for current HLSL semantics.
- **F01-HLSL-16 (`confirmed-source`)** — `docs/samples/shaders.md` contains current
  sample app code for HLSL samples (e.g. lines 1-20 for hello world with
  `require "shaders/effect.frag.hlsl"` and `outputs.shader`), matching
  `samples/14_shaders/`.

## 6. Recorded shader-stage profile decision (2026-12-30, F01-GAP-27)

New external provider source captured: public hard fork `DragonRuby/SDL`
(`https://github.com/DragonRuby/SDL`, main at commit
`67097705a79bf411cec03667f6d41dffbe699d12`, committed 2026-10-06, accessed
2026-12-30; zlib license per `LICENSE.txt`). This is the SDL version DragonRuby
uses and is provider-contract evidence for the SDL_GPU-backed 2D renderer, while
separating it from DragonRuby's proprietary runtime wrapper.

- **F01-HLSL-17 (`confirmed-source`, provider stage contract):** The SDL3 GPU 2D
  renderer custom-shader state accepts only a fragment shader:
  `SDL_GPURenderStateCreateInfo` has `SDL_GPUShader *fragment_shader` plus
  sampler/storage/uniform attachments and no custom vertex stage
  (`include/SDL3/SDL_render.h:2929-2943`). `src/render/gpu/SDL_render_gpu.c:948-1001`
  selects fixed internal vertex shaders (`linepoint`, `tri_color`, `tri_texture`)
  and substitutes only the custom fragment shader
  (`FRAG_SHADER_TEXTURE_CUSTOM`); SDL's effects test creates
  `SDL_GPU_SHADERSTAGE_FRAGMENT` then attaches it via `SDL_CreateGPURenderState`
  (`test/testgpurender_effects.c:187-198`). Fixed vertex shaders
  (`src/render/gpu/shaders/{tri_color,tri_texture,linepoint}.vert.hlsl`) provide
  `COLOR0`/`TEXCOORD0` and `SV_Position`; custom fragment shaders consume
  `COLOR0`/`TEXCOORD0` and output `SV_Target` with resource conventions observed
  in SDL shaders (`t0`/`s0` in `space2`, fragment uniforms `b0` in `space3`).
  Therefore, for the SDL_GPU 2D renderer profile: `fragment` is **confirmed**
  supported; custom `vertex`, `geometry`, `hull`, `domain`, `compute`, and
  `mesh` stages are **denied/unsupported**; the vertex stage is fixed and
  engine-owned, not user-authorable. Metadata records renderer profile/version
  and source provenance so future SDL/DragonRuby changes can revise the matrix
  without code changes.
- **F01-HLSL-18 (`decided`, validation):** Shader stage validation uses the
  metadata stage profile. Accept/analyze fragment shaders with the observed/
  confirmed `COLOR0`/`TEXCOORD0` → `SV_Target` interface. Emit
  `unsupported-stage` diagnostics only for unambiguous non-fragment indicators
  where statically certain (e.g. `numthreads`/compute attributes, geometry
  stream/attributes, hull/domain attributes, vertex-only outputs/intrinsics such
  as output `SV_Position`/`SV_VertexID`); ambiguous/mixed/unknown constructs stay
  silent rather than guessing. Unknown HLSL syntax/features are parsed gracefully
  and not treated as stage errors; deeper language/preprocessor rules remain
  F01-GAP-28.
- **F01-HLSL-19 (`decided`, entry-point/wrapper boundaries):** `main(Input) ->
  Output` remains an observed/curated convention, not a hard entry-point error:
  the SDL API takes an entry-point name from the caller and the public SDL tree
  does not expose DragonRuby's glue. Missing-main/signature diagnostics stay
  conservative/suppressed until wrapper evidence confirms them. Fragment input/
  output interface and fixed vertex interface are provider-confirmed, but do not
  infer that DragonRuby's `outputs.shader` exposes every SDL capability (arbitrary
  storage resources, sampler counts, bindings); those remain curated API/resource
  contracts (GAP-29/32). This source's `space2`/`space3`/fixed-vertex layout is
  provider evidence for those later gaps, not proof of DragonRuby API exposure.
- **F01-HLSL-20 (`decided`, consumers/verification):** Completion offers
  fragment-stage semantics/functions/resources and no vertex/compute/geometry
  templates for this profile. Hover/document symbols show the renderer stage
  profile/status when useful. No engine probe is needed to establish the stage
  restriction; optional approval-only docs/team or engine-probe verification
  remains only for DragonRuby wrapper details (entry point, uniform/texture
  binding conventions, preprocessing behavior), never CI/users.
- **F01-HLSL-21 (`decided`, tests):** Fixtures cover a valid fragment shader;
  unambiguous compute/geometry/vertex-only markers expecting `unsupported-stage`
  diagnostics; ambiguous/unknown HLSL constructs expecting no stage errors; and a
  mock future profile allowing another stage to prove metadata-driven behavior.
  Plus profile/version selection, metadata schema/provenance validation, golden
  snapshots, and conservative parse/no-crash tests. No engine/compiler execution
  in CI/users.

## 7. Recorded HLSL language/preprocessor/include policy (2026-12-30, F01-GAP-28)

- **F01-HLSL-22 (`decided`, versioned language profile):** Metadata per engine/
  renderer profile records an HLSL language/toolchain profile: common HLSL
  baseline grammar, shadercross/DXC toolchain fingerprint (SDL3_shadercross 3.0.0;
  exact DXC version marked unknown until verified), feature/builtin inventory with
  status `confirmed`/`observed`/`uncertain`/`denied` and provenance. Initial
  evidence: `confirmed` provider/interface basics observable in SDL shaders and
  DragonRuby runtime contract (fragment shaders, register/space syntax,
  `Texture2D`/`SamplerState`, `cbuffer`, `struct`, semantics, `static const`, common
  intrinsics); `observed` DragonRuby sample constructs; `uncertain` unobserved HLSL
  features (advanced intrinsics, matrices beyond SDL-internal evidence, broader
  resource/arrays, user-visible preprocessing/includes, language-version-specific
  features). No feature is `denied` without authoritative evidence; denied stages
  follow F01-HLSL-17..21.
- **F01-HLSL-23 (`decided`, broad parser/semantic gating):** Parser supports common
  HLSL syntax broadly (declarations, scalar/vector/matrix types, structs,
  functions, control flow, resource declarations, attributes/annotations,
  expressions/operators, casts, initializers, comments) with error recovery.
  Semantic/type diagnostics and completion are profile-gated: completion offers
  confirmed+observed builtins/functions/types; uncertain entries are excluded from
  default guaranteed results or clearly marked; unmodeled identifiers/features are
  `unknown`, not errors. Diagnostics fire only where statically certain against
  authoritative profile/contracts; no full DXC/HLSL compiler parity claim.
  Profile/version selection is metadata-driven so DragonRuby/SDL_shadercross
  updates revise features without analyzer code changes.
- **F01-HLSL-24 (`decided`, preprocessor model):** Lex/parse and preserve all
  directives/raw ranges: `#define` (object/function-like with line continuations),
  `#undef`, `#if`/`#ifdef`/`#ifndef`/`#elif`/`#else`/`#endif`, `#include` (quoted/
  angle), `#pragma`, `#line`, `#error`, `#warning`, comments, and line structure.
  Formatter preserves directives/macros exactly and never rewrites preprocessor
  expressions/directives; no edit for files parser cannot safely parse. Conditional
  analysis evaluates only simple decidable expressions (`defined`, integer
  literals, basic operators, known macros): unknown condition → analyze all
  branches for completion/hover/go-to-def but emit no branch-exclusive diagnostics
  from assumptions; clear true/false → ignore inactive branch. Macro table follows
  per-file/include order with provenance; simple object/function-like macro
  expansion supports semantic checks/hover/go-to-definition; recursive/complex
  macro metaprogramming degrades to `unknown` without false diagnostics.
  `#pragma once`/include guards honored; guard-controlled cycles allowed, unguarded
  active include cycles diagnosed; depth/size limits prevent pathological expansion;
  no project code/external tools executed.
- **F01-HLSL-25 (`decided`, include resolution):** Quoted includes resolve relative
  to including file first, then configured project include roots/game root; angle
  includes use configured/project roots and known non-project system roots only for
  recognition, never arbitrary filesystem reads. Canonical path rules apply;
  escaping game/project root → `out-of-scope`/`unresolved`, not read. Found includes
  are indexed/analyzed (definitions, macros, types, functions contribute to
  including shader); go-to-definition/hover works on include paths. Unresolved
  includes produce `include-unresolved` warning/status (not hard compile-error
  claim) and suppress downstream missing-symbol noise caused by the unresolved file.
  No unsupported-include/feature error unless authoritative evidence shows
  DragonRuby rejects it. User-facing include behavior stays observed/conservative
  (public SDL internal shaders use `#include`, DragonRuby wrapper behavior
  unverified) with confidence/status until verified.
- **F01-HLSL-26 (`decided`, consumers/tests/verification):** Golden/idempotence
  formatter tests for macros, nested conditionals, line continuations, include
  directives, pragmas, comments; parser recovery/no-crash fuzzing; semantic tests
  for known vs unknown profile features, unknown identifiers/builtins silent,
  macro expansion/hover/go-to-def, unknown-branch diagnostic suppression, include
  resolution/guards/cycles/missing/out-of-scope; metadata schema/status/provenance/
  toolchain fingerprint/mock-profile tests; completion filtering/diagnostic gating
  tests. Synthetic MIT fixtures under `testdata/fixtures/f01/` with manifest
  updates. Optional approval-only docs/team review or maintainer-only DXC/
  shadercross conformance probe on synthetic snippets may confirm behavior; never
  project code, never CI/users dependency, never shipped compiler; otherwise
  conservative profile/statuses stand.

## 8. Recorded uniform contract decision (2026-12-30, F01-GAP-29)

- **F01-HLSL-27 (`decided`, uniform descriptor contract):** Extend metadata
  `outputs.shader` hash schema (top-level and render target outputs) and uniform-
  item schema with stable contract/field IDs. Current uniform item is an ordered
  `{ type:, value: }` descriptor; `name` is not a current-API binding field.
  Legacy `shader_uniforms` entity/section remains stale and never informs current
  behavior. `type` domain starts `confirmed`/`observed` for `:int` and `:float`
  (current sample + legacy docs agree on those two); completion offers those by
  default. Other symbol types (`:float2`/`:float3`/`:float4`, matrices, `:bool`,
  `:uint`, etc.) are `uncertain`, accepted syntactically with
  `unverified-uniform-type` status, no unsupported-type error, not default
  guaranteed completion. Textures/samplers remain separate `textures:` bindings,
  not uniform types. `value` is a Ruby expression; dynamic expressions allowed; do
  not coerce/clamp or impose strict static Ruby type errors where runtime
  conversion is uncertain; diagnose only clearly malformed descriptor shapes or
  missing required `type`/`value` fields where contract is authoritative.
  `additional_keys` stays `unknown` (stray `name:`/extra key not hard-errored, not
  suggested by completion). Profile/version/provenance recorded so verified types
  can be added as metadata without code changes.
- **F01-HLSL-28 (`decided`, shader-side binding/mapping):** Resolve shader path via
  F01-AST asset annotation/resolver; only static existing parsed shader links Ruby
  uniforms. Fragment uniform storage is the `cbuffer` bound to `b0`/`space3`
  (SDL fixed fragment uniform slot 0 provider evidence); cbuffer name is not
  semantic—accept `Uniforms`, `Constants`, or any name at that binding. Record
  descriptor-array-to-cbuffer-member order mapping as `observed` convention:
  positional order corresponds to declaration order. Use mapping for hover/
  document symbols/completion (show shader member name/type/order on uniform
  entries) and coverage reports; do not emit hard count/order/type mismatch errors
  while mapping is observed-only/wrapper unverified. Ambiguous/complex layouts,
  dynamic paths, unresolved includes, and unknown types skip mapping checks. If
  verified, metadata status may be promoted and opt-in mismatch diagnostics
  enabled; otherwise always-present mismatch diagnostics stay absent. Hover shows
  contract source/confidence and mapped shader member; hover on cbuffer members can
  note fragment uniform binding.
- **F01-HLSL-29 (`decided`, consumers/metadata):** Uniform-array completion
  suggests `{ type: :int, value: ... }` / `{ type: :float, value: ... }` forms,
  offers `:int`/`:float` for `type:`, does not suggest legacy `name:`; signature/
  type assistance treats unknown types/extra keys conservatively. Lint reports
  only provably malformed shapes; no false errors for unsupported types, names,
  dynamic values, or unverified mapping. Metadata includes `outputs.shader`/
  uniform schema, type statuses, register/space binding profile (`b0`/`space3`
  fragment uniform), and provenance (DragonRuby samples, stale legacy docs, public
  SDL fragment uniform layout); profiles versioned/updatable.
- **F01-HLSL-30 (`decided`, tests/optional verification):** Synthetic fixtures
  cover valid `:int`/`:float` descriptors with matching cbuffer; unknown/non-scalar
  types accepted without errors and excluded from default completion; `name:`/extra
  keys not suggested/hard-errored; `shader_uniforms` stale/not current; cbuffer
  names `Uniforms` and `Constants` accepted at `b0`/`space3`; dynamic/missing/
  unresolved shader paths skip mapping; mock profile adding verified type updates
  completion/schema; golden snapshots/coverage. Optional approval-only docs/team or
  maintainer-only synthetic probe may confirm additional types/name semantics/
  positional/layout mapping; never project code or CI/users runtime execution;
  otherwise conservative statuses stand.

## 9. Recorded DXC/validation policy (2026-12-30, F01-GAP-30)

- **F01-HLSL-31 (`decided`, authority/parity boundary):** Zilant's HLSL parser/
  analyzer plus metadata profile is authoritative for Zilant's own diagnostics;
  Zilant does not claim DXC/HLSL compiler parity, DragonRuby runtime compile
  success, or engine error-text/code/line-column/exit-code fidelity. Diagnostic
  codes/messages/severities are stable Zilant-owned contracts; do not copy DXC/
  SPIRV-Cross messages. Where a rule cannot be established from authoritative
  profile/contracts, treat the construct as `unknown` and emit no diagnostic.
  Tier/stage/uniform/asset checks remain independent of DXC internals; no external
  compiler/engine process is embedded, invoked, or required.
- **F01-HLSL-32 (`decided`, toolchain fingerprint/metadata):** Metadata records a
  per-engine-profile toolchain fingerprint: SDL3_shadercross version (`3.0.0`
  observed), presence/identity/known local hashes of bundled DXC/SPIRV-Cross libs
  where captured, engine release/profile version, and evidence provenance. Exact
  DXC version stays `unknown` unless publicly documented or confirmed via an
  approved source; no binary reverse-engineering/string scraping of proprietary
  binaries. Fingerprint informs confidence/coverage reports and metadata refresh
  only, never diagnostic parity. DragonRuby/SDL_shadercross upgrades update
  profile/fingerprint via metadata; no runtime DXC version requirement. Wrapper
  compile flags, include paths, validation timing, and error strings are recorded
  as unverified known unknowns, not silently assumed.
- **F01-HLSL-33 (`decided`, diagnostic/formatter behavior):** Syntax diagnostics
  come from Zilant's common-HLSL parser/grammar; semantic/interface diagnostics
  follow profile statuses and only fire where statically certain. Messages must
  not claim "DXC would reject this" or "DragonRuby will fail to compile this."
  Formatter safety uses Zilant reparse/AST equivalence and directive preservation,
  never DXC output; unmodeled/unsafe constructs degrade/refuse conservatively.
  CLI/LSP/doctor may report profile/toolchain fingerprint/verification status in
  metadata/doctor output, never per-shader errors; no modal/popups/network update.
- **F01-HLSL-34 (`decided`, optional conformance probe/tests):** Test corpus uses
  synthetic HLSL fixtures covering common syntax, profile-known features, malformed
  syntax, uncertain features (expected silent), preprocessor branches/includes,
  uniforms/stages, and formatter round trips; asserts stable Zilant codes,
  conservative gating, and no false errors on uncertain/unknown constructs.
  Optional approval-only maintainer conformance probe may compile synthetic fixtures
  with bundled shadercross/DXC locally (never project code, never CI/users, never
  shipped/required) to compare accept/reject behavior and refine feature statuses/
  coverage/false positives; results update metadata/evidence only, with no copied
  error strings, no exact-version/config parity requirement, and no DXC gate.
  Without probe, conservative profile/unknown statuses stand. CI/release requires
  no SDK/compiler; committed fixtures are synthetic MIT with manifest entries.

## 10. Recorded texture-binding decision (2026-12-30, F01-GAP-32)

Provider evidence: public `DragonRuby/SDL` fork `src/render/gpu/SDL_render_gpu.c:1008-1046`
binds the primary draw texture at sampler slot 0, then custom
`sampler_bindings` starting at the next slot in order; `src/gpu/SDL_sysgpu.h:29`
sets `MAX_TEXTURE_SAMPLERS_PER_STAGE = 16`; legacy docs corroborate `tex0`
reserved + up to 15 additional; current samples map `textures:` order to `t1..`/`s1..`.

- **F01-HLSL-35 (`decided`, binding model/limits):** Metadata defines
  `outputs.shader` (top-level and render-target) `textures` contract: ordered array
  of render-target references (Ruby symbols/expressions resolving to symbols), not
  file-path strings. Index `i` (0-based) maps to fragment `Texture2D t(i+1)` and
  paired `SamplerState s(i+1)` in `space2`; order is significant. Slot 0 (`t0`/`s0`
  at `space2`) is reserved for the renderer-supplied primary draw/scene texture and
  cannot be set/overridden by `textures`; entries never override `t0`. Sampler
  behavior/filtering is not configured by the observed API; do not expose arbitrary
  SDL sampler/storage controls. Provider max 16 samplers/stage with slot 0 occupied
  plus legacy docs gives maximum 15 additional entries (`t1..t15`/`s1..s15`); a
  static-literal `textures` array longer than 15 yields `texture-binding-limit`
  diagnostic (original F01 wording: severity configurable; approved M3-D16
  2027-01-01 fixes warning severity in v1 and defers configurability until a
  deliberate config-schema extension); dynamic/unknown-length arrays skipped.
  Metadata/profile/version allows limit adjustment if wrapper behavior differs; no
  claim beyond observed API for sampler/storage capabilities.
- **F01-HLSL-36 (`decided`, render-target resolution/consumers):** Index render
  targets created via `outputs[:name]`/`args.outputs[:name]` (including render
  targets with shaders) as canonical symbols. `textures` completion offers known
  render-target symbols (not asset file paths), go-to-definition/document links to
  declarations, hover shows resolved target and assigned `tN`/`sN` slot. Static
  symbol entries not resolving to indexed declarations yield advisory
  `render-target-unresolved` warning/status rather than hard error when dynamic/
  external/dependency creation is possible; dynamic expressions/interpolations/
  splats skip resolution. Static literal non-symbol entries (e.g. asset path strings)
  receive conservative contract diagnostic where schema authority applies; dynamic
  values that may evaluate to symbols are skipped. Duplicate symbols allowed (same
  target in multiple slots), no unsupported-format/unknown-state diagnostic for
  missing/unresolved cases.
- **F01-HLSL-37 (`decided`, shader-side mapping/hover):** For static resolved shader
  paths, link texture array entries to shader `Texture2D`/`SamplerState`
  declarations by slot (`t1`/`s1`…). Hover on `textures` entries shows slot index,
  resolved render target, and corresponding shader declaration if present; hover on
  `Texture2D`/`SamplerState` declarations shows reserved slot 0 vs additional slot
  binding; `t0`/`s0` hover identifies renderer-supplied primary texture. Mapping/
  ordering is provider-backed/observed; array length vs highest declared `tN`/`sN`
  mismatch appears as explanatory status/coverage, not hard error (extra/unused
  bindings/declarations may be valid). Dynamic/unresolved shader paths, unresolved
  includes, and dynamic texture arrays skip mapping. Unknown register/space
  declarations stay conservative per HLSL profile; no invented storage buffer/
  texture support. Metadata resource convention records `tN`/`sN` in `space2`,
  primary slot 0, additional 1..15, sampler paired with texture slot; completion
  inserts symbol syntax (`:name`), never backslashes/file paths; known render targets
  come from workspace index, not engine built-in assumptions.
- **F01-HLSL-38 (`decided`, tests/optional verification):** Synthetic fixtures cover
  0/1/3/15 entries accepted; static 16+ entries diagnosed `texture-binding-limit`;
  dynamic/unknown arrays skipped; string asset-path entry diagnosed conservatively;
  unresolved static target symbol advisory; completion/go-to-def/hover mapping;
  `t0`/`s0` reserved/not overridable; `tN`/`sN` paired hover; duplicate symbols
  allowed; dynamic/missing shader path/include guard behavior; mock profile with
  different limit updated via metadata. Golden metadata/schema snapshots and coverage
  reports include texture binding rules/provenance. Optional approval-only docs/
  team review or maintainer-only synthetic engine probe may confirm wrapper limit/
  ordering/sampler pairing; never project code, CI/users runtime execution; otherwise
  provider-backed model/conservative diagnostics stand.

## 11. Open gaps

- **F01-GAP-27 (resolved 2026-12-30):** Shader-stage profile recorded in
  F01-HLSL-17..21 and design §2.1/§4.3: SDL_GPU 2D renderer confirms custom
  fragment-only shaders with fixed internal vertex stage; other stages
  denied/unsupported; conservative unambiguous stage diagnostics; observed
  entry-point/wrapper boundaries; no engine probe needed for stage restriction;
  fixtures/tests. New public source `DragonRuby/SDL` (zlib) added to
  `source-manifest.yaml` and licensing matrix.
- **F01-GAP-28 (resolved 2026-12-30):** HLSL language/preprocessor/include policy
  recorded in F01-HLSL-22..26 and design §2.1/§4.3/§6.4: versioned metadata language/
  toolchain profile with statuses, broad common-HLSL parser with conservative
  semantic completion/diagnostics gating, directive-preserving preprocessor model
  with simple conditional evaluation/macro table/degradation, project-root include
  resolution with guard/cycle/unresolved handling, no full compiler parity claim,
  fixtures/tests/optional maintainer-only verification.
- **F01-GAP-29 (resolved 2026-12-30):** Uniform contract recorded in
  F01-HLSL-27..30 and design §2.1/§4.3: ordered `{type:, value:}` descriptors;
  `:int`/`:float` confirmed/observed; other types uncertain/accepted without hard
  errors/not default completion; `name` not current binding and legacy
  `shader_uniforms` stale; fragment cbuffer identified by `b0`/`space3` (name not
  semantic); positional cbuffer mapping observed-only with hover/completion
  support and no hard mismatch diagnostics until verified; tests/optional
  maintainer-only probe.
- **F01-GAP-30 (resolved 2026-12-30):** DXC/validation policy recorded in
  F01-HLSL-31..34 and design §2.1/§4.3: Zilant analyzer/profile authoritative for
  own diagnostics; no DXC/engine parity or copied messages; toolchain fingerprint
  with exact DXC version unknown/no binary scraping; conservative profile-gated
  diagnostics and formatter reparse; optional approval-only maintainer-only
  synthetic conformance probe; no SDK/compiler required in CI/users/release.
- **F01-GAP-31 (resolved 2026-12-30):** Tier gating decided as Standard denied,
  Indie+Pro allowed based on runtime `version_pro?` gate; Pro-only error message/
  changelog discrepancy remains a documentation verification note.
- **F01-GAP-32 (resolved 2026-12-30):** Texture-binding policy recorded in
  F01-HLSL-35..38 and design §2.1/§4.3: `t0`/`s0` reserved primary scene texture;
  `textures` ordered render-target symbols map to `t1`/`s1`..`t15`/`s15` in space2;
  static >15 diagnostic; symbol resolution/completion/go-to-def/hover; shader slot
  hover mapping; no override/storage/sampler-control claims; fixtures/optional
  maintainer-only probe.
