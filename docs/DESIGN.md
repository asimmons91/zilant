# Zilant High-Level Design

Status: Draft. Decisions are recorded as they are made; undecided sections are marked pending.

## 1. Product Boundary and Scope

### 1.1 Product definition

Zilant is a static-analysis companion toolkit for building games in DragonRuby. It is
offline-first, editor-agnostic, and ships as a single self-contained binary with no
Ruby environment required for users.

Zilant never executes project code and never launches DragonRuby. It only reads and
analyzes project files.

### 1.2 Non-goals

The following are explicitly out of scope:

- Running, building, packaging, or publishing games
- Debugging, profiling, or test running
- Project scaffolding, templates, or asset pipelines
- Dependency or gem management
- DragonRuby version management
- Executing project code for analysis

### 1.3 V1 feature scope

V1 includes the full feature set described in `docs/IDEA.md`:

- **LSP server** covering Ruby/mRuby game code, RBS and RBS-inline types,
  `cvars.txt` and `metadata.txt`, DragonRuby HLSL shader files, and asset paths.
- **Linter** covering general Ruby best practices and DragonRuby-specific rules,
  including tier-aware API checks, with editor diagnostics, quick fixes, and
  autofixing.
- **Formatter** providing an opinionated, Prettier-inspired formatter with minimal
  options.

No feature area is deferred at the product level. Exact capabilities, behavior, and
quality gates for each area are defined in later sections. Internal delivery
milestones and quality gates are still expected.

### 1.4 Deliverables and editor integration

- The core deliverable is a single self-contained `zilant` binary plus documentation.
- The server remains editor-agnostic and exposes standard LSP over stdio.
- Official editor plugins are planned closer to the v1 release. They are thin client
  glue and are not part of the initial core deliverable.
- Official editor plugins must not contain analysis logic.

### 1.5 Implementation constraints

- Implemented in Go.
- Users need no Ruby, Node, or other runtime environment.
- Released as a single self-contained binary.
- Pure-Go parser owned by zilant; no cgo, WebAssembly parser runtime, or translated
  C (see section 3.2).
- Offline-first with no telemetry and no network calls without explicit opt-in.
- Dependencies use the Go module system (`go.mod`/`go.sum` with checksum
  verification; no vendoring), stdlib-first with an explicit permissive license
  allowlist; no cgo/native libraries or runtime network dependencies.
- Never execute project code or DragonRuby as part of analysis.

### 1.6 Platforms and distribution

CI-tested desktop targets for v1:

- Linux x86_64
- Linux arm64
- macOS arm64 and x86_64
- Windows x86_64

Distribution:

- GitHub Releases archives with checksums are the canonical distribution channel.
- Homebrew and Scoop/winget packages are convenience channels near release.
- macOS and Windows code signing/notarization are deferred indefinitely until the
  project has enough users to justify the setup. Current releases publish unsigned
  artifacts with an explicit unsigned-status notice, accurate OS-warning guidance,
  and mandatory checksums; introducing signing later requires a new explicit
  approved requirement/policy.
- No custom self-updater in v1; updates are handled by the user or package managers.
- Only platforms and architectures verified in CI are promised as supported.

### 1.7 DragonRuby integration model

Zilant uses a hybrid model:

- Bundled, versioned DragonRuby metadata works out of the box without a local
  DragonRuby installation.
- When a local DragonRuby SDK is present, zilant can discover it to refine engine
  version and tier awareness.
- Project configuration can explicitly override target engine version and tier.
- Zilant still never executes DragonRuby; discovery is file inspection only.

### 1.8 DX targets

Initial targets, to be validated with a parser prototype and a representative game
corpus:

- LSP startup to first useful response: under 200 ms
- Completion, hover, and signature help: p95 under 100 ms after document open
- Lint or format a roughly 1,000-line file: under 150 ms
- Indexing and other expensive work runs in the background and is cancellable; it
  does not block the editor request path
- Useful behavior with zero configuration in a normal DragonRuby project
- Offline by default with no telemetry

### 1.9 Working assumptions

- The exact architecture list for section 1.6 is Linux x86_64, Linux arm64,
  macOS arm64/x86_64, and Windows x86_64; Linux arm64 is verified by a required
  native hosted arm64 CI job and included in release artifacts.
- The DX numbers above are provisional design targets until validated.
- The specific official editor plugins to ship near v1 are decided closer to release.

## 2. DragonRuby Model and Metadata

### 2.1 Engine model contents

Zilant uses a versioned capability profile for each DragonRuby target, containing:

- Engine release identity
- Language profile: mRuby version, builtins, and deviations from CRuby
- API catalog: entities, structural contract (arity, parameter names, keyword keys,
  allowed enum values), docs, deprecations, introduced/removed versions, tier
  availability, and annotations for asset-path/shader arguments; type signatures
  live in bundled RBS keyed by stable entity IDs
- Tier capability matrix
- `cvars.txt` and `game_metadata.txt` (plus platform metadata) schemas
- Shader profile: renderer-backed stage matrix, dialect, entry-point conventions,
  builtins/uniforms
- Project layout and asset-path resolution rules

All tools consume the same engine profile. Core metadata covers the documented
public DragonRuby API across all tiers; private/undocumented internals are excluded.
The exact contents of each module are defined in later sections.

**Shader stage profile:** Shader capability metadata is renderer-profile/version
and evidence based. DragonRuby's current SDL_GPU-backed 2D renderer (public
`DragonRuby/SDL` hard fork, zlib) custom GPU render state accepts only a fragment
shader: fixed engine-owned internal vertex shaders supply `COLOR0`/`TEXCOORD0`/
`SV_Position`, and custom fragment shaders consume `COLOR0`/`TEXCOORD0` and output
`SV_Target`. Thus for that profile `fragment` is confirmed and custom `vertex`,
`geometry`, `hull`, `domain`, `compute`, and `mesh` stages are denied/unsupported.
Validation emits `unsupported-stage` diagnostics only for unambiguous non-fragment
indicators where statically certain (e.g. `numthreads`/compute attributes, geometry
streams/attributes, hull/domain attributes, vertex-only outputs/intrinsics such as
output `SV_Position`/`SV_VertexID`); ambiguous/mixed/unknown constructs stay silent
and parse gracefully. `main(Input) -> Output` remains observed/curated rather than a
hard error until DragonRuby's runtime glue is confirmed; the SDL public API takes an
entry-point name from the caller. Do not infer that every SDL capability (storage
resources, sampler counts, bindings) is exposed by DragonRuby's `outputs.shader`;
those remain curated API contracts (GAP-29/32). Profile updates—including future
renderers/stages—are metadata changes; fixtures include a mock profile allowing
another stage to prove this. No engine probe is required for the stage restriction;
optional approval-only verification remains only for wrapper details. Source
provenance (URL, commit, file/line, zlib license) is recorded in research metadata
and licensing matrix.

**HLSL language profile, preprocessor, and includes:** metadata per engine/renderer
profile records a versioned HLSL language/toolchain profile (shadercross/DXC
fingerprint with exact DXC version unknown until verified) plus a feature/builtin
inventory with statuses `confirmed`/`observed`/`uncertain`/`denied` and provenance.
`confirmed`: provider/interface basics observable in SDL shaders/runtime contract
(fragment shaders, register/space syntax, `Texture2D`/`SamplerState`, `cbuffer`,
`struct`, semantics, `static const`, common intrinsics); `observed`: DragonRuby
sample constructs; `uncertain`: unobserved advanced intrinsics, broader resources/
arrays, user-visible preprocessing/includes, language-version-specific features.
No feature is denied without authoritative evidence. The pure-Go parser supports
common HLSL syntax broadly with error recovery; semantic/type diagnostics and
completion are profile-gated (confirmed+observed suggested; uncertain excluded or
marked; unmodeled constructs treated as `unknown`, not errors), with no full DXC/
HLSL compiler parity claim and metadata-driven updates. Preprocessor: lex/parse and
preserve all directives/raw ranges (`#define` object/function macros with line
continuations, `#undef`, conditionals, `#include` quoted/angle, `#pragma`, `#line`,
`#error`, `#warning`, comments); formatter preserves directives/macros verbatim and
never reflows/rewrites them. Only simple decidable conditions (`defined`, integer
literals, basic operators, known macros) determine active branches; unknown
conditions analyze all branches for completion/hover/go-to-def without branch-
exclusive diagnostics; clear true/false ignore inactive branch. Per-file/include-
order macro table with provenance; simple macro expansion supports semantics/hover/
go-to-def; recursive/complex macro metaprogramming degrades to `unknown` without
false diagnostics. `#pragma once`/include guards honored; guard-controlled cycles
allowed, unguarded active cycles diagnosed; depth/size limits apply; no execution.
Includes: quoted first relative to including file then configured project roots/game
root; angle uses configured/project roots plus known non-project system roots for
recognition only, never arbitrary filesystem reads; canonical rules apply and
escaping roots → `out-of-scope`/`unresolved` without reading. Found includes indexed/
analyzed and contribute definitions/macros/types/functions; include paths support
go-to-definition/hover. Unresolved includes produce `include-unresolved` warning/
status (not hard compile-error claim) and suppress downstream missing-symbol noise.
User-facing include behavior stays observed/conservative with status until verified.
Tests cover macro/conditional/include/guard/cycle/unresolved/out-of-scope cases,
parser recovery/fuzzing, profile gating/mock profiles, completion filtering,
formatter preservation/idempotence; synthetic fixtures only; optional approval-only
docs/team or maintainer-only DXC/shadercross conformance probe on synthetic snippets,
never project code, CI, users, or a shipped compiler.

**HLSL uniform contract:** Metadata owns the `outputs.shader`/uniform-item contract
(top-level and render-target outputs): an ordered array of `{ type:, value: }`
descriptors. `name` is not a current-API binding field; legacy `shader_uniforms`
is stale and never informs current behavior. `:int` and `:float` are confirmed/
observed type values and default completion; other symbol types (vectors, matrices,
booleans, etc.) are `uncertain`, accepted syntactically with `unverified-uniform-
type` status, excluded from default guaranteed completion, and never hard-errored.
Textures/samplers stay separate `textures:` bindings. `value` accepts any Ruby
expression; no coercion/clamping or strict static Ruby type errors where runtime
conversion is uncertain; missing/malformed required fields diagnose only where the
metadata contract is authoritative. `additional_keys` stays `unknown` (extra keys
like `name:` neither suggested nor hard-errored). Fragment uniforms bind to the
`cbuffer` at `b0`/`space3` (SDL fragment slot 0 evidence); cbuffer name is not
semantic (`Uniforms`, `Constants`, any name accepted). Only static existing parsed
shader paths link; positional descriptor-to-cbuffer-member order is an `observed`
convention used for hover/completion/document symbols and coverage, with no hard
count/order/type mismatch diagnostics until wrapper verification promotes it;
ambiguous/complex layouts, dynamic paths, unresolved includes, and unknown types
skip mapping. Hover shows contract confidence and mapped shader member; cbuffer
member hover may note fragment uniform binding. Metadata/profile/version/provenance
allow verified types/mapping to be promoted as metadata updates. Tests cover valid
scalar descriptors, unknown types accepted/excluded from default completion, extra
keys not suggested/errored, stale legacy API exclusion, cbuffer-name variations at
`b0`/`space3`, dynamic/missing path skip, mock profile type promotion, and optional
approval-only docs/team or maintainer-only synthetic verification (never project
code, CI, users, or engine execution).

**HLSL compiler parity and toolchain evidence:** Zilant's pure-Go HLSL analyzer
and metadata profile are authoritative for Zilant's own diagnostics; there is no
DXC/HLSL compiler parity claim, DragonRuby runtime compile-success promise, or
engine error-text/code/exit-code fidelity. Diagnostic codes/messages/severities are
stable Zilant-owned contracts; do not copy DXC/SPIRV-Cross messages. Rules not
establishable from authoritative profile/contracts treat constructs as `unknown`
and emit no diagnostic. Metadata records a per-engine-profile toolchain
fingerprint: SDL3_shadercross version (`3.0.0` observed), bundled DXC/SPIRV-Cross
presence/identity/known local hashes where captured, engine release/profile, and
provenance; exact DXC version stays `unknown` unless publicly documented or
confirmed by an approved source, with no binary reverse-engineering/string
scraping. Fingerprints drive confidence/coverage reports and metadata refresh only,
never diagnostic parity; DragonRuby/SDL_shadercross upgrades update metadata with
no runtime DXC version requirement. DragonRuby wrapper compile flags/include
paths/validation timing/error strings are recorded as unverified known unknowns.
Diagnostics come from Zilant's parser/profile and never claim DXC/engine rejection;
formatter safety uses Zilant reparse/AST equivalence/directive preservation, never
DXC. CLI/LSP/doctor may surface fingerprint/verification status in metadata/doctor
output, not per-shader errors. Synthetic test corpus covers known/malformed/
uncertain features, preprocessor/includes, uniforms/stages, formatter round trips,
stable codes, and conservative gating. Optional approval-only maintainer-only
conformance probe may compile synthetic fixtures with bundled shadercross/DXC
locally (never project code, CI, users, shipped/required) to refine metadata
evidence/coverage/false positives only, with no copied error strings, exact-version
parity requirement, or DXC gate; otherwise conservative statuses stand. No
SDK/compiler binary required in CI/release/users.

**HLSL texture/render-target bindings:** Metadata owns `outputs.shader` (top-level
and render-target) `textures` contract: ordered array of render-target references
(symbols/expressions resolving to symbols), never file-path strings. Index `i`
maps to fragment `Texture2D` register `t(i+1)` and paired `SamplerState`
`s(i+1)` in `space2`; order is significant. Slot 0 (`t0`/`s0`, `space2`) is
reserved for the renderer-supplied primary draw/scene texture and cannot be set or
overridden by `textures`; entries never override `t0`. Sampler filtering/behavior
is not exposed by the observed API and arbitrary SDL sampler/storage bindings are
not claimed. Provider evidence (SDL renderer binds draw texture at slot 0 then
custom sampler bindings in order; max 16 samplers/stage) plus legacy docs yields a
maximum of 15 additional entries (`t1..t15`/`s1..s15`); static-literal arrays over
15 emit `texture-binding-limit` with fixed warning severity in v1 (configurable
severity deferred until a deliberate config-schema extension), dynamic/unknown
lengths skip. Render targets created via `outputs[:name]`/`args.outputs[:name]`
are indexed as symbols; completion offers known render-target symbols,
go-to-definition links
declarations, hover shows resolved target and assigned `tN`/`sN` slot. Unresolved
static target symbols are advisory `render-target-unresolved` warnings/statuses
(dynamic/external/dependency creation possible); dynamic expressions/interpolations/
splats skip resolution; static literal non-symbol entries (e.g. asset paths) get a
conservative contract diagnostic where schema authority applies; duplicate symbols
are allowed. For statically resolved parsed shaders, textures map by slot to
`Texture2D`/`SamplerState` declarations for hover/completion/document symbols;
mismatched array length vs highest declared slot is explanatory status/coverage,
not a hard error; dynamic paths/unresolved includes/dynamic arrays skip mapping.
Unknown register/space declarations stay profile-conservative; no invented storage
support. Metadata records register/space/slot/sampler-pair convention and limit
with provenance/profile versioning; completion inserts `:symbol` syntax and only
workspace-indexed targets. Fixtures/tests cover 0/1/3/15 valid, static 16+
diagnostic, dynamic arrays skipped, string entry diagnostic, unresolved advisory,
completion/go-to-def/hover/slot mapping, t0 reserved/not overridable, duplicate
symbols, dynamic/missing shader/include paths, mock profile limit changes, and
golden metadata/coverage; optional approval-only docs/team or maintainer-only
synthetic wrapper probe, never project code or CI/users runtime execution.

**API extraction and native/FFI curation:** the documented public API is the
authority for the catalog, not OSS source completeness. OSS Ruby source
(`docs/oss/dragon`, MIT) supplies structural facts where present; `docs/api/*.md`
supplies documented candidates and source for original summaries; samples are used
only for validation/examples and never as authority for API existence or tier.
Native/FFI entities or runtime files missing from OSS are recorded in a curated
overlay with canonical IDs, source citations, confidence
(`oss-verified` / `doc-only-curated` / `inferred-gap`), documented structural fields
only (unknown signatures stay untyped; no invented arity), tier/lifecycle info, and
an explicit native/FFI flag. Metadata CI reports documented-API coverage, OSS
entities excluded as internal, unresolved native/FFI references, and entities with
unknown signatures; API-contract lint rules use only authoritative structural
fields. Binary reverse engineering is prohibited; zilant has no runtime engine
dependency (an optional maintainer-only introspection probe requires explicit
approval and is never shipped or required by CI).

**Documentation use and licensing:** SDK documentation (`docs/api`, guides,
`docs/samples`, etc.) is governed by the SDK EULA and is **not** assumed MIT;
never commit or embed SDK docs files in the zilant repo or release artifacts. Use
docs only as a research/fact source with citations: API names, entity IDs,
parameter/key names, enum/allowed values, defaults, tier/lifecycle/version facts,
and behavioral facts may be recorded; summaries must be original zilant-authored
text with doc-section provenance, never copied sentences/paragraphs or mirrored
structure. Code examples are original or come from verified MIT/OSS/permissive
sources with attribution; docs code blocks are not assumed MIT. Optional help URIs
may store public docs URLs as text metadata; zilant never fetches them at runtime
or mirrors docs into the binary. Bundling upstream text, screenshots, or
substantial examples later requires explicit redistribution permission or verified
permissive licensing plus attribution/license manifest entries and release legal
review. F01 licensing notes are engineering notes, not legal advice.

**Documentation mapping:** `docs/api` sections link to canonical entities through
a curated mapping overlay. Each doc reference is identified by file, heading path,
anchor/line range, and profile/version, and maps to zero, one, or more entity IDs
and/or structural contract fields with status `mapped`, `partial`, `concept`
(doc-only explanation), `stale`, or `unmapped`. Heading/identifier candidate
discovery is advisory; only reviewed mappings with provenance feed entity docs.
Property/hash-key sections (e.g. sprite keys, label fields, audio hash keys) map to
structural contract fields on the owning entity/type rather than invented methods;
unmodeled fields remain documented gaps. Summaries are original concise text written
during curation; the doc section reference is stored as provenance/help URI. Stale
or contradictory sections (e.g. old shader headings, `devname`) are never mapped to
current entities and are reported as discrepancies. Metadata CI reports doc-section
counts by status, public entities without summaries/doc references, unresolved or
conflicting mapped IDs, contract-field doc gaps, and mappings lacking reviewer/
source provenance.

**Structured call contracts:** metadata owns structured callable/hash/tuple/enum
contracts separately from RBS types (RBS owns type signatures; both join via
canonical entity/contract IDs and CI cross-validates). Contracts cover:

- **Method callable contracts:** positional required/optional params, rest
  positional, required/optional keyword keys, rest keyword, block parameter,
  arity min/max, overloads/variants, defaults when documented; status/confidence
  `exact` (extracted from Ruby `def`), `curated`, `partial`, or `unknown`.
- **Named hash/options schemas and tuple/array primitive schemas:** stable schema
  IDs, owning/referenced entities, fields with required/optional, types/allowed
  values/enums, defaults, aliases/deprecated keys, and `additional_keys` =
  `allowed`/`forbidden`/`unknown` (default `unknown`). Hash-schema fields have
  stable IDs for docs mapping. Only closed schemas (`forbidden`) can produce
  unknown-key diagnostics/completion filtering.
- **Enum/value domains:** closed only when explicitly documented or
  source-enforced; otherwise `unknown` (no invalid-value diagnostics). Provenance
  and confidence are stored per contract and per field.
- **Source precedence/validation:** Ruby `def` extraction is authoritative for
  Ruby-declared parameter structure; docs/tables are candidates for hash/enum
  contracts; samples validate but are not authority. CI cross-checks RBS vs
  contracts, validates closed schemas/enums against the sample corpus, and runs
  golden contract snapshots.
- **Coverage reporting:** counts/status of exact/curated/partial/unknown call
  contracts, hash/tuple schema/field coverage, docs property gaps, samples using
  keys absent from modeled schemas (candidate leads only), and entities lacking
  RBS links.
- **Consumer behavior:** completion/signature help use partial contracts without
  blocking unknown extras; API-contract lint rules fire only on authoritative,
  provably mismatched shapes (exact arity, missing required keyword/hash key,
  unknown key on a closed schema, invalid enum on a closed domain); dynamic/splat/
  unknown call shapes are skipped. Contract rules ship incrementally with
  documented coverage; unknown/partial fields never yield diagnostics.

**Asset-role annotations:** API contracts carry optional metadata-owned asset
annotations keyed by canonical entity/contract/field IDs (never analyzer code or
RBS): `assetKind` (`sprite`, `audio`, `font`, `shader`, `data-file`, `any-file`,
`directory`; profile-extensible), `direction` (`input`, `output`, `input-directory`,
`output-directory`), `resolver` (`loader`, `file-read`, `file-write`,
`shader-loader`, `shader-source`, `ruby-source`), `valuePolicy` (static literal
expected, `symbolsAllowed` for render-target/primitive symbols, dynamic skipped),
profile/version, owner, status/confidence (`confirmed`, `curated`, `partial`,
`unverified`), citation, reviewer, and notes. Attach to method positional/keyword/
rest params and overloads, hash-schema fields, tuple/array primitive slots,
collection/element schemas (`args.outputs.sounds`, `outputs.sprites`/`static_*`,
`args.audio[...]`), and attr-macro properties (`attr_sprite`, `attr_line`,
`attr_label`, `attr_dr`); `require`/`require_relative` use source resolvers in
metadata and `outputs.shader` paths use shader-loader annotations. Tiles/map helpers
get annotations only once their callable/hash/tuple contracts are modeled; unknown
arity/shape is never invented. Documented public API is authority; OSS Ruby provides
structural candidates; samples are validation/coverage leads only. Candidate
discovery from docs/contracts/OSS/samples is advisory; reviewed overlays attach roles
to existing contract fields without altering callable structure, and stale docs
(e.g. old shader API) never generate annotations. Annotations are profile/version
aware. Completion/hover/go-to-def use `confirmed`/`curated` annotations;
`partial`/`unverified` may show hints but never missing diagnostics. Missing
diagnostics require an authoritative annotation, static path in a known slot, and
resolver outcome `missing`; dynamic/interpolated strings, symbols, splats, unknown
shapes, and out-of-root/absolute paths follow existing rules. No name/schema
heuristics or unannotated-context assumptions. Completion filters by kind/direction
(loader inputs confirmed+observed; data/file open-set; outputs offer no input-asset
completion in v1; source/shaders use their resolvers; file APIs inherit data-first
completion/write semantics; symbols allowed where declared). Reports/CI cover
annotation counts by kind/direction/resolver/status/entity, unannotated path-like
candidates, missing owning IDs, stale docs, sample usage leads, native/FFI gaps,
schema/legal-value/uniqueness/provenance validation, and golden snapshots; low
coverage never changes unannotated behavior. F05 owns metadata/coverage, F33 owns
resolver/consumer behavior; tests cover all attachment shapes, outputs, symbols,
dynamic values, gating, stale docs, version/profile selection, and coverage, with
synthetic fixtures and optional approval-only verification.

**Config file parsing/validation (native-parser-safe):** config files are parsed
with a forgiving, lossless layer and validated conservatively, because DragonRuby's
native parser behavior for edge cases is undocumented. Parsing: UTF-8 with optional
BOM/LF/CRLF per encoding policy; blank lines and lines whose first non-whitespace
char is `#` are comments; `key=value` with line/key/value trimmed for interpretation
while retaining raw ranges; inline `#` is not stripped from values (undocumented);
malformed lines/empty keys are skipped with diagnostics and parsing continues;
keys are case-sensitive; documented types parse strictly (lowercase booleans,
integers, exact canonical enums, comma-lists with trimmed items, strings preserved)
with no coercion or clamping/guessing of invalid values. Validation: diagnostics
only when key/schema is known and authoritative (incomplete schemas produce no
unknown-key noise); malformed lines diagnose; unknown keys warn with closest
canonical-key quick-fixes where confident (`devname`→`devtitle`; derived
`orientation_both` gets derived/remove explanation); duplicate keys warn while
interpretation assumes last-wins (`ambiguous/verify`); invalid values diagnose with
expected type/range without rewriting; encoding diagnostics per section 3.3;
comment lines preserve text; config files are never formatted. Editor behavior:
key/value completion, hover, and quick fixes work on partial/malformed files;
required/release keys are not diagnosed missing (template comments are expected);
config-file diagnostics are project diagnostics that never abort LSP analysis or
reload, distinct from fatal `zilant.toml` schema errors. Ambiguous native-parser
cases are tracked as an explicit `ambiguous/verify` backlog (inline comments,
whitespace, duplicate precedence, unknown-key engine behavior, malformed/empty
values, coercion, invalid enum/range fallback, comment indentation, key/value case,
BOM/CRLF, documented-only/permissive keys, platform schema completeness); zilant
does not claim engine parity until verified via docs/maintainers or an approved
probe (section 3.1 rules), and changes are deliberate profile/schema updates.

**Config schema coverage:** each config file schema declares coverage `complete`
or `partial`. Known-key validation/completion runs for both; unknown-key warnings
and required/absence checks run only for `complete` authoritative schemas.
`cvars.txt`, `game_metadata.txt`, and `ios_metadata.txt` are complete for their
documented key sets; `steam_metadata.txt` is `partial`/permissive (known `steam.*`
keys validated/completed: `steam.publish` bool default false, `steam.branch`
optional arbitrary string with `public` production convention, `steam.username`,
`steam.appid`, `steam.linux_depotid`/`steam.windows_depotid`/`steam.mac_depotid`
loose IDs; no unknown-key/absence diagnostics; tier Indie/Pro, filtered from
published game; no secrets logged). `ios_metadata.txt` keys `teamid`, `appid`,
`appname`, `devcert`, `prodcert` are strings with template/docs provenance and
per-key tier notes; appname <10-char guidance is a hint not hard error; no
missing-key diagnostics on blank template fields. Internal marker files
(`dragonruby_remote_hotload`, `dragonruby_steam_build`,
`dragonruby_production_build`) have no config completion/validation; Android
manifest override XML is outside F32 key=value scope; unrecognized platform
metadata files are ignored with no guessed schema. Coverage status is recorded in
the schema manifest; tests cover known-key defaults/diagnostics, partial-schema
unknown-key silence, tier notes, and no secret/value leakage. Optional docs/team or
approved probe may add Steam keys/tier confirmation; without it the partial schema
stands.

**Config schema reconciliation/validation:** config schemas use evidence-weighted
canonical per-key definitions (canonical name, type/allowed values, default,
provenance, status `confirmed-template`/`code-sample-confirmed`/
`documented-only-verification-needed`/`derived-internal-excluded`). Template + OSS
code/samples are primary evidence for settable keys; docs tables are secondary.
Conflicting variants are not accepted as aliases without runtime/source evidence;
unknown keys diagnose with closest canonical suggestion quick-fixes; invalid values
diagnose and are never clamped/guessed. Documented optional keys missing from the
template are included with verification-needed provenance and no absence warning;
derived/runtime keys are excluded as settable and reported as unknown/derived if
written. Recorded canonical decisions: `devtitle` (not `devname` typo), `shaders`
bool default false included by code/sample evidence, `scale_quality` enum
`{0,1,2,3}` default 0 (template `=2` is explicit setting; 1/2 compatible linear),
`orientation` enum `{landscape, portrait, landscape,portrait, portrait,landscape}`
default landscape, `orientation_ios`/`orientation_android` enum
`{inherit, landscape, portrait}` default inherit (Pro), `origin` optional
documented-only `{bottom_left, center}` default bottom_left with verification flag,
`orientation_both` derived/internal non-settable, and template-only omissions such
as `ignore_directories_recursively` included normally. Optional verification via
DragonRuby docs/team or approved probe; canonical schema stands if unavailable.

### 2.2 Metadata source and update pipeline

Core analysis never scrapes the installed SDK and never fetches metadata at runtime.
Metadata is built as follows:

1. A generator in the zilant repository extracts facts from maintainer-supplied
   pinned DragonRuby SDK/docs checkouts or archives. These SDK inputs are gitignored
   and never committed.
2. Human-reviewed overlays add tiers, deprecations, schemas, and corrections.
   Bundled docs are original concise summaries with provenance unless explicit
   redistribution permission is confirmed; raw SDK docs are never copied into the
   repository or binary.
3. The generated snapshot is committed with provenance (upstream source and
   revision) and embedded in the binary.

Supporting a new DragonRuby release means: run the generator against the pinned
input, review the diff, update curated overrides and tests, and release a new zilant
version. Only content zilant has redistribution rights to bundle is included; doc
text may require original summaries or explicit permission.

**Metadata pack implementation (F05 finalization):** metadata packs, curated
overlays, and schemas are canonical strict JSON (no YAML dependency for F05);
maintainer-only Go generator reads a local SDK plus committed JSON overlays and
emits deterministic committed per-profile packs; public CI validates committed
packs/goldens with synthetic fixtures and no SDK/network. Compiled packs are
embedded with `go:embed` and loaded through strict schema/ID/reference/provenance
validation into immutable typed read models/query APIs; runtime never loads
external packs or scans the SDK/network. Initial profile `dragonruby-7.25`
populates F01-decided tier/config/asset/HLSL/layout/API metadata with explicit
unknowns/gaps and coverage reports; curated overlays require review/provenance;
shipped metadata contains only derived facts, original summaries, statuses, and
citation/public-URI metadata (no SDK prose/files/binaries).

**Content redistribution boundary:** SDK docs, samples, and assets stay local-only
and are never committed, embedded, or packaged (including binaries/libraries and
SPIRV-Cross). Committed fixtures are original synthetic MIT content, or minimal
permissively licensed upstream excerpts with source/revision/license/attribution/
review provenance in the fixture manifest and notices. Do not assume all samples
are MIT or reuse mixed code/art/music/anomalous files; EULA docs, unclear assets,
all-rights-reserved/CC media, whole samples, and SDK binaries stay excluded unless
explicit permission/verified licensing and release review occur. SDK corpus is
local validation input only; tests derive synthetic fixtures. Automated repo/CI/
release checks reject tracked SDK paths or artifacts, validate fixture manifests,
and confirm required third-party notices only for bundled content; optional local
maintainer scans keep SDK gitignored and out of caches/exports. Release checklist
includes licensing/provenance review; coverage tracks anomalies/unknown licenses for
future distribution decisions. SPIRV-Cross bundled headers/pkgconfig declare
Apache-2.0 OR MIT (0.68.0, Arm Limited/contributors) despite no standalone LICENSE
file; zilant does not redistribute it, and any future reuse must choose a license,
include notices/provenance, and pass release review. These are engineering notes,
not legal advice; full audit happens only before distributing/importing content.

### 2.3 Version support and identity

- V1 start with the latest stable DragonRuby release available now; future
  DragonRuby releases are added through subsequent zilant releases. Previously
  captured profiles remain bundled and targetable. DragonRuby does not offer
  downloads of older releases, so there is no requirement to add a previous stable
  release line or fetch never-captured old versions.
- **Version grammar:** canonical release versions are dotted numeric strings:
  one or more ASCII decimal components separated by `.` after trimming whitespace/
  newline (`^[0-9]+(\.[0-9]+)*$`), with no leading zeros except `0` itself, no
  leading `v`, and no suffixes/prerelease/build labels. A future identifier shape
  requires an explicit zilant parser/spec update in a zilant release; zilant never
  heuristically reinterprets non-canonical targets.
- **Ordering/equality:** compare integer components left-to-right, treating missing
  trailing components as zero (`7.25` == `7.25.0`, `7.25.1` > `7.25`, `7.25` >
  `7.9`). Preserve the raw spelling for display and profile ID
  (`dragonruby-<raw version>`); the generator rejects numerically equal duplicate
  profiles.
- **Generator validation:** `docs/version.txt` and the top `CHANGELOG-CURR.txt`
  heading must both parse and be numerically equal; `VERSION.txt` date/git SHA are
  build provenance only. Missing, unparseable, or disagreeing values fail profile
  generation with a clear error requiring maintainer review; never guess a version.
- Multiple game roots in one workspace can target different supported versions.
- **Runtime target resolution:**
  - Exact match (raw or numerically equal to a bundled profile): use it with exact
    confidence; version-sensitive diagnostics enabled; no version warnings.
  - Canonical numeric but unbundled: use the floor profile (highest bundled ≤
    target; oldest if older than minimum; newest if newer than maximum), emit one
    warning/status, and suppress version-sensitive diagnostics unless an exact
    profile matches.
  - Non-empty but non-canonical/unparseable (for example `7.26-beta.1`, `v7.26`):
    treat as unknown/unparseable target, use the newest bundled profile best-effort,
    emit one warning/status naming the value/reason (LSP: diagnostic on
    `zilant.toml` when explicitly configured; CLI: stderr; `doctor`: full detail),
    and suppress version-sensitive diagnostics. Analysis continues; no ordering is
    guessed.
  - Unset target: explicit config → detected SDK version → newest bundled profile
    as inferred best-effort fallback, with version-sensitive rules suppressed when
    the version is not exact.
  - SDK mismatch/unparseable SDK version: configured target wins; same warning
    policy; no startup failure.
- **F07 resolution implementation:** target/SDK/tier resolution returns immutable
  per-game-root `ResolvedEngine` snapshots with requested/selected raw values,
  match kind/confidence, profile ID, `versionSensitiveDiagnosticsEnabled`
  (true only exact profile confidence), tier/source, SDK info/candidates, and
  structured `engine/*` warnings; F05 owns profile registry/tier metadata, F04/F06
  own config/workspace inputs. Target precedence is CLI `--engine-version` >
  config `[engine] version` > detected valid SDK version > newest bundled inferred
  (quiet/no warning, version-sensitive suppressed). No-SDK zero-config use is
  normal; explicit configured target mismatching a valid SDK emits one info
  warning; warnings never change lint/fmt findings exit codes; doctor surfaces
  fallback/errors per F03. No runtime execution/network/SDK scanning beyond bounded
  read-only version/build-provenance file inspection.

### 2.4 Project root and SDK discovery

Precedence is deterministic:

- **Game root:** directory containing `app/main.rb` or `app/main.rbc` (primary
  confirmed marker); directory containing `app/` + `metadata/game_metadata.txt`
  is a candidate marker with missing-entry status; full SDK layout game root is
  `<sdk>/mygame` (SDK tooling/docs/samples excluded from auto-discovery);
  `zilant.toml` only scopes config upward and never creates a game root.
  Workspace contexts come from LSP workspace folders or CLI cwd plus nearest
  enclosing VCS root (`.git` dir/file); multiple/nested game roots each get their
  own engine profile context; absence of a confirmed/candidate marker yields an
  explicit workspace-fallback/single-file context (doctor reports missing root).
  F06 owns discovery details/canonical IDs/layout roles.
- **Local SDK:** explicit project config path; otherwise (LSP) explicit
  client/editor setting, environment variable (an established DragonRuby
  convention if one exists, else `ZILANT_DRAGONRUBY_PATH`),
  workspace-local/vendored path, executable on `PATH` or standard install
  locations, then none. CLI skips the client-setting step. Discovery only inspects
  files and never executes DragonRuby. F07 finalizes deterministic source/candidate
  ordering and roots, valid-SDK identity (`docs/version.txt` and top
  `CHANGELOG-CURR.txt` agree; `VERSION.txt` optional build provenance),
  explicit-invalid-configured stop-with-warning vs opportunistic candidate skip,
  and no-execution/network/binary-inspection rules; absent SDK is normal.
- **Target version:** explicit project config, version detected from local SDK
  files, newest bundled profile as best-effort fallback.
- **Conflict:** a configured target version wins over the detected SDK version and
  produces one informational warning/status message.

### 2.5 Tier model and availability confidence

Precedence: explicit project config, reliable SDK/license signal, then unknown.
Tier names are Standard, Indie, and Pro, derived from DragonRuby licensing
documentation. Each API, config key, or feature records per-tier availability as
`allowed`, `denied`, or `uncertain`, with provenance notes. F07 implements tier
resolution as CLI `--tier` > config `[engine] tier` > verified static SDK/license
signal > unknown; the inspected SDK has no reliable static tier signal, so
projects without explicit tier/config resolve to unknown. Never infer Indie/Pro from a Pro SDK
folder, source manifest/research samples, binaries, changelog tags, environment, or
runtime execution; future profile metadata may define verified static signals.

When tier is unknown:

- Completion shows all APIs; definitive tier badges may be shown, but uncertain
  tier availability is not presented as definitive (no badge or neutral “tier
  unclear”).
- Tier-gating lint diagnostics do not fire.

When tier is known:

- Tier-gating lint emits diagnostics only for capabilities definitively denied for
  that tier; uncertain availability stays silent to avoid false positives.
- Completion badges use definitive availability only; uncertain capabilities are
  not filtered as denied.
- Recorded initial tier decisions:
  - `hd`: Pro allowed; Standard/Indie uncertain (metadata template says all tiers,
    docs say Pro; no tier diagnostics for non-Pro until confirmed).
  - Shaders/HLSL: Standard denied; Indie and Pro allowed, based on runtime
    `version_pro?` enforcement (`require.rb:70-71`, `runtime.md:1195-1197`) and
    legacy docs; the Pro-only error text/recent changelog discrepancy is a tracked
    documentation verification item.
  - Other explicit Pro-only metadata keys (`highdpi`, `packageid`, `orientation_*`,
    `sprites_directory`, `hd_letterbox`, `compile_ruby`, `hd_max_scale`): Pro
    allowed, Standard/Indie denied.
  - **C extensions / `dlopen` / `get_dlopen_path`:** Indie and Pro allowed in
    general/production; Standard allows dev-mode loading but has no extension build
    dependencies, ignores C-extension directories during packaging, and raises if
    `dlopen` is called in production. Tier badges note the Standard dev-only
    nuance; tier diagnostics may inform Standard production/packaging use but do
    not error on dev-mode usage; unknown tier is silent. C-extension directories
    (`native/`, `app-native/`, layout-profile native variants) are classified
    `native-extension`: default Ruby/RBS/HLSL/config/asset scans skip them, C code/
    platform libraries are never formatted/linted as game source, and
    packaging-aware previews exclude them for Standard/include artifacts for
    Indie/Pro without zilant performing packaging. Approved packaging-verification
    spike may confirm native-dir inclusion; if unavailable, documented policy
    stands.
  - **Steam publishing/platform metadata:** Steam publishing capability/config
    (`dragonruby-publish` Steam) is Indie/Pro allowed, Standard unsupported;
    `steam_metadata.txt` is filtered from published games and uses a partial
    permissive schema (known keys typed/completed/validated; no unknown-key or
    absence diagnostics; no invented keys); `ios_metadata.txt` uses complete
    documented keys with per-key tier/provenance notes; internal metadata marker
    files are not config targets; Android override XML is outside key=value config
    scope; unrecognized platform metadata is ignored without guessed schemas.
  - API-level availability is curated as an evidence-first overlay: only explicit
    documentation or source evidence yields `allowed`/`denied`; absence of
    evidence or conflicting sources defaults to `uncertain`. Docs/changelog
    mentions and Pro-SDK sample usage may surface candidates for review but never
    produce definitive tier tags automatically. Initial definitive coverage is
    limited to explicitly tier-labeled config keys, code-level gates, and explicit
    docs tier sections; everything else stays uncertain. Metadata CI reports tier
    coverage/provenance and untagged explicit doc tier references.
  - Tier-restricted lint rules ship only for the curated definitive subset and
    document their coverage; missing tier knowledge never produces warnings.

### 2.6 Fallback and mismatch behavior

Behavior is best-effort with visibility; zilant never presents uncertain metadata as
exact:

- Exact version and tier match: all version/tier-sensitive behavior is enabled.
- Version unknown/unset: use the newest bundled profile for basic intelligence,
  mark it as inferred in server status/CLI diagnostics, and disable rules whose
  result differs across supported versions.
- Canonical numeric target unsupported or SDK mismatch: floor profile per section
  2.3, one warning, and suppression of version-sensitive diagnostics/rules.
- Non-canonical/unparseable target: newest bundled profile best-effort, warning/
  config diagnostic for explicit targets, and suppression of version-sensitive
  diagnostics/rules; no heuristic parsing.
- Zilant never fails startup because metadata is absent or mismatched. A CLI
  strict mode can be added later if CI use cases require it.

### 2.7 Metadata format and curation workflow

- The metadata is a machine-readable, schema-versioned data pack embedded in the
  binary.
- It uses a layered model: shared base, release delta, curated override. Entities
  have stable IDs and per-entry provenance.
- Profile generation validates the canonical release-version grammar and source
  agreement (`docs/version.txt` vs top changelog heading), rejects numerically
  duplicate profiles, and stores build identity (date, git SHA) as provenance.
- CI validates the schema, detects duplicate or missing entries, and runs golden
  tests. It also reports documented-public-API coverage: doc sections by mapping
  status (`mapped`/`partial`/`concept`/`stale`/`unmapped`), public entities without
  summaries/doc references, unresolved/conflicting doc mappings or native/FFI
  references, OSS entities excluded as internal, contract status/field coverage and
  doc gaps, mappings lacking reviewer/source provenance, and entities with unknown
  signatures.
  Native/FFI and docs mapping entries require source citation and review sign-off;
  stale docs never become lint/completion facts. Metadata records summary/doc
  provenance and original-summary status; release checks include a legal/licensing
  review for bundled metadata/notices, and SDK docs Markdown/examples are absent
  from release artifacts.
- `zilant --version` reports the bundled metadata/profile versions.
- F05 detailed requirements finalize metadata schema version 1, canonical JSON
  pack/overlay layout, ID/alias/provenance rules, initial `dragonruby-7.25` core
  metadata content, generator/loader APIs, coverage/CI gates, and shipped-content
  licensing checks.

### 2.8 Domain facts to confirm

- Current release naming and the versions v1 will explicitly support
- Official tier names and whether/how an installed SDK indicates tier
- Authoritative source for API signatures, docs, and tier availability by version
- Exact format, locations, and version/platform variation of `cvars.txt` and
  `metadata.txt`
- HLSL dialect/compiler version and DragonRuby runtime wrapper interface (stage
  matrix resolved for current SDL_GPU 2D renderer), and shader file locations
- Game directory layout variants and asset-path resolution rules
- Redistribution rights for bundled API names, signatures, and doc text

## 3. Language Foundation and RBS

### 3.1 DragonRuby language profile

The language is modeled as a versioned profile derived from the mRuby version
vendored by each supported DragonRuby release, including syntax deviations,
builtins, and DragonRuby additions. DragonRuby is based on mRuby 3.0.0 plus ten
patches (`docs/oss/mruby/dragonruby-mruby-*.patch`) that modify parser/codegen
sources (`parse.y`, `y.tab.c`, `codegen.c`); the SDK ships no parser source/tests.
The conformance reference is reconstructed in a gitignored, development-only
workspace by fetching upstream `mruby/mruby` at pinned `3.0.0` (MIT) and applying
the DragonRuby patches, building reference parser/`mruby`/`mrbc`, diffing the
patched grammar/codegen into a grammar-delta fact sheet with patch citations and
examples, and running upstream mRuby tests plus original patched-feature snippets
as a conformance corpus. SDK patches and reference source/binaries are never
committed; upstream tests reused retain MIT attribution; Prism overlap applies
only where shared syntax agrees. The reference/oracle remains maintainer/dev-only
and is never run in required CI: shipped zilant stays pure Go with no mRuby/
DragonRuby runtime dependency, required CI runs committed derived fixtures
without SDK/network, and reference rebuild jobs are maintainer-only/optional.

Acceptance rules:

- Code accepted by the target DragonRuby version / reconstructed patched-mRuby
  reference must not receive a syntax error from zilant.
- CRuby-only syntax rejected by the target mRuby gets a targeted “not supported by
  DragonRuby” diagnostic when the profile can identify it.
- Required CI runs committed derived conformance fixtures/expectations offline
  per supported DragonRuby version (no SDK/network/Ruby/reference build); the
  reconstructed patched-mRuby grammar deltas/corpus are produced and verified in
  a maintainer-only dev workspace using the reference parser, never in required
  CI. No engine execution is required; the shipped binary never depends on
  DragonRuby or mRuby.
- The DragonRuby engine syntax checker (internal `@ffi_mrb.parse`, returns only
  `"Syntax OK"`; no documented standalone/non-game mode) is not a CI oracle,
  conformance authority, or release gate. An optional maintainer-only/self-hosted
  corpus probe requires explicit approval and a confirmed headless/non-game mode;
  it is never shipped or required by CI/users, and internal FFI instrumentation or
  reverse engineering is prohibited. Revisit only if DragonRuby publishes a
  supported standalone/headless parse mode.

### 3.2 Parser backend

Zilant owns a pure-Go parser implemented in this repository. No cgo, WebAssembly
parser runtime, or translated C is used. Upstream Prism serves as the reference
architecture and guide, not as a runtime dependency.

- Use Prism's design as reference: Pratt/recursive-descent parsing, config-driven
  AST/token/diagnostic definitions, generated visitors/serialization, and its
  error-recovery approach.
- Generate zilant's AST, token, diagnostic, traversal, and serialization code from
  zilant's own schema. Generate Go directly from the schema rather than porting
  Prism's generated C.
- The grammar and acceptance rules are driven by the DragonRuby/mRuby language
  profiles from section 3.1. Prism is a reference and a source of overlapping
  conformance cases, not the authority where CRuby and mRuby diverge.
- Scope includes the lexer, parser, error recovery, comment/trivia attachment,
  encodings, literal validation, regexp validation, and diagnostics needed by the
  lossless syntax layer.
- Incorporate the reconstructed patched-mRuby grammar/codegen deltas into zilant's
  parser; acceptance must match the patched reference conformance corpus.
- Use the reconstructed patched-mRuby reference/oracle, upstream mRuby tests (MIT
  attribution), and original patched-feature fixtures for conformance; Prism is
  only a maintainer-side cross-check for overlapping shared syntax (never
  authority, and no Prism snapshots vendored in M1). Any reused code or fixtures
  retain upstream license and attribution.
- Treat the parser as a dedicated workstream with staged milestones: schema and
  generated types, lexer/parser happy path, lossless trivia/comments and error
  recovery, then full conformance/long-tail validation. Downstream tools are built
  against zilant's own parser interfaces and fixtures.
- **Milestone 1 scope decision (2026-12-31):** Milestone 1 covers only the
  F08–F12 parser/language foundation workstream: versioned DragonRuby/mRuby
  language profile and grammar-delta/conformance corpus, lexer/tokens/encoding/
  BOM/CRLF/magic comments, lossless syntax tree plus normalized AST, error
  recovery/syntax diagnostics, and parser conformance/fuzz/golden/benchmark
  suites. RBS/types (F13–F15), semantic symbol/load-graph resolution, LSP
  capabilities, lint rules, and real formatter logic are later milestones. M1
  parser APIs expose lossless tokens/trivia/comments and literal
  `require`/`require_relative` syntax hooks for later consumers without resolving
  the load graph. See `docs/requirements/milestone-1-decisions.md` for the running
  decision log.
- **Implementation status (2026-12-31):** F08–F12 are implemented as pure-Go
  packages `internal/syntax`, `internal/syntaxgen`, `internal/lexer`,
  `internal/parser`, `internal/conformance`, and `internal/reference`; see
  `docs/parser.md`, `docs/diagnostics.md`, `docs/research/f08/`, and
  `docs/requirements/milestone-1-traceability.md`. Required CI remains offline
  and SDK-free; the maintainer-only reference workflow is documented in
  `docs/contributing.md`.
- Track grammar changes from both upstream Prism and supported DragonRuby/mRuby
  releases as ongoing maintenance.

### 3.3 Syntax representation and robustness

- One shared front end serves LSP, linter, and formatter.
- The representation is lossless (retains all tokens, comments, whitespace, and
  source ranges) plus a normalized semantic AST for lint/type analysis.
- Error recovery is mandatory: LSP returns partial results, lint reports syntax
  errors and continues safely, and the formatter refuses to modify files it cannot
  fully parse.
- Internal positions are byte offsets; conversion to LSP UTF-16 positions happens
  at the protocol boundary. LF/CRLF and BOM are handled cleanly.
- **Text decoding/encoding:** all analyzed text files (`.rb`, `.rbs`, HLSL,
  `cvars.txt`, `game_metadata.txt`, etc.) decode as UTF-8; US-ASCII is a valid
  subset. An optional UTF-8 BOM at file start is accepted, accounted for in source
  positions, preserved through formatting, and never added when absent. LF/CRLF
  mappings are handled cleanly. Invalid UTF-8 bytes produce a targeted encoding
  diagnostic; the formatter refuses to modify invalid-encoding files; CLI/lint can
  still report encoding/syntax diagnostics; LSP handles client-supplied valid text
  best-effort and reports observable on-disk issues. No per-language encoding
  switching in v1.
- **Magic comments:** Ruby encoding declarations on the first two lines
  (`# encoding: ...`, `# coding: ...`, Emacs `# -*- coding: ... -*-`) are recognized
  and preserved verbatim with shebangs/other magic comments. Decoding stays UTF-8
  in v1 regardless; UTF-8 declarations are accepted; non-UTF-8 declarations produce
  a diagnostic/warning that the DragonRuby profile is UTF-8-only (no switching).
  Patched-mRuby reference verification may refine diagnostics if evidence shows
  mRuby honors/ignores declarations differently.
- Each changed document is parsed in full with caching; incremental parsing is added
  only if benchmarks against the DX targets require it. Project indices update
  incrementally in the background.

### 3.4 RBS role and type system

RBS is the canonical type language, with an `untyped`/unknown top type. Type-driven
intelligence (hover, completion, signature help, go-to-definition) is always
available. Type-error diagnostics are gradual, conservative, and opt-in via config
or per-rule.

When type diagnostics are enabled:

- Report only provable incompatibilities where both expected and actual types are
  known. Unknown values never produce type errors.
- Inference is local: literals, local variables, blocks, and return flow within a
  method. No whole-program type inference.
- Dynamic calls such as `send`, `method_missing`, and metaprogramming resolve to
  unknown unless declared through RBS.
- Bundled DragonRuby API and mRuby core signatures are RBS. Non-type facts (tier,
  deprecation, asset-path semantics) remain in the metadata sidecar keyed to the
  same stable entity IDs.
- **mRuby core profile/subset:** bundled mRuby core signatures are a curated
  per-engine-profile subset, not full CRuby stdlib. A versioned
  `mruby-core-profile` inventory derived from the reconstructed patched-mRuby
  reference (source/mrbgems/headers/presym/patches/build evidence) records core
  classes/modules/constants/methods with availability `available`/`absent`/
  `uncertain` and provenance; DragonRuby additions from `docs/oss/dragon` remain
  DragonRuby API/extension entities, not mRuby core. `available` entities are
  suggested and type-checked; `absent` entities are not suggested and `mruby/*`
  unavailable-API lint fires only on definitive evidence; `uncertain` entities
  produce no lint and are excluded from default guaranteed completion/signature
  help, listed in coverage reports. Upstream RBS 4.4.1 `core/` is used only as a
  type reference (dual BSD-2-Clause/Ruby license, attribution/notices), filtered/
  adapted to mRuby 3.0 + patches; no CRuby 4.1 core wholesale. Every available
  class gets a declaration and each method gets a curated signature or explicit
  `untyped`/deferred status; RBS joins metadata via canonical entity/contract IDs
  and CI cross-validates names/signatures/availability.
- Defaults can become stricter only after a corpus demonstrates no false positives.

### 3.5 RBS syntax, inline annotations, and layering

- Zilant implements a Go parser pinned to the **RBS 4.4.1** grammar (captured
  2026-12-30), validated against official RBS fixtures in development/CI. It does
  not embed a Ruby runtime or require the `rbs` gem for users.
- Project `.rbs` files are discovered from a conventional `sig/**/*.rbs` default
  plus configurable paths.
- Inline annotations use the **Zilant Inline RBS v1** dialect: RBS 4.4.1 official
  inline syntax as the base plus selected `rbs-inline` v0.14.0 extensions. Zilant
  parses and interprets annotations itself and does not emit RBS for Steep or the
  `rbs` CLI, so the dialect is a deliberate, documented, versioned superset with no
  upstream-tool compatibility claim. See `docs/research/f01/08-rbs-and-types.md`;
  promote to a standalone spec before F13/F14 implementation.
- Base official RBS 4.4.1 inline features include `# @rbs` and `#:` method types,
  doc-style parameter/return/block annotations, overloads, `skip`, `module-self`,
  mixins, attributes, instance variables, constants, and class/module aliases
  (`#: class-alias`, `#: module-alias`).
- Adopted legacy extensions in Zilant Inline RBS v1:
  - visibility and `module_function` (`private`/`public` forms and argument forms)
  - `class << self` singleton-class bodies
  - `alias_method` alias declarations
  - generic type parameters via `# @rbs generic ...` and `# @rbs class` /
    `# @rbs module` declaration annotations
  - annotated block declarations (`do ... end`, e.g. `class_methods do`) via
    `# @rbs class Name` / `# @rbs module Name`, with generic params, superclass,
    and self types; unannotated blocks are transparent inside an enclosing
    declaration and produce no declaration at top level
  - `# @rbs inherits`, `# @rbs override`, `# @rbs use ...`
  - `# @rbs!` embedded RBS declarations
  - `%a{...}` arbitrary RBS annotations (preserved/attached; semantics defined by
    zilant where used)
  - `self.@ivar: T` class-instance variable annotations
  - file directives `# rbs_inline: enabled` / `disabled` (default enabled)
  - `Data.define` / `Struct.new` attribute declarations are conditional on those
    Ruby features being available in the target DragonRuby/mRuby profile (verify in
    F13/F14; not required if unavailable)
- Inline annotations are parsed from Ruby comments, preserved verbatim by the
  formatter, and validated for syntax and type names. Zilant defines the semantics
  of extensions in its own type model rather than inheriting Ruby-tooling behavior
  implicitly.
- Reference tests may be adapted from `ruby/rbs` v4.4.1 (dual BSD-2-Clause/Ruby
  license) and `soutaro/rbs-inline` v0.14.0 (MIT) with attribution.
- Declaration precedence, lowest to highest:
  1. Bundled mRuby core profile
  2. Bundled DragonRuby API signatures
  3. Project `.rbs` files
  4. Inline annotations in the Ruby file
- User declarations override bundled signatures; duplicate/conflicting declarations
  within project layers produce diagnostics rather than silent shadowing.
- Bundled signatures cover only classes and methods actually available in the target
  DragonRuby/mRuby profile, not the full CRuby standard library.
- The per-engine-profile `mruby-core-profile` snapshot/fact sheet and curated RBS
  core subset are versioned with the DragonRuby release; regenerate/curate when
  patches or mRuby versions change. Deliverables include inventory counts by
  availability status, classes/methods lacking RBS, signatures marked `untyped`,
  patch-changed core APIs, and uncertain items. Validate against the reconstructed
  reference build (dev-only enumeration script) and representative sample corpus;
  ensure CRuby-only APIs never leak into completion/lint; add fixtures for
  available/absent/uncertain methods. Optional engine probe only under section 3.1
  approval rules; no shipped mRuby/DragonRuby dependency or SDK commit.

### 3.6 Workspace semantic model

- Build a symbol table for classes, modules, methods, constants, and RBS declarations
  across each game root, following the engine profile’s file-loading semantics.
- Index eagerly in the background and update on changes. Requests use single-file
  syntax data immediately with partial project knowledge.
- **File roles/load graph:** classify `app/main.rb`/`app/main.rbc` as the guaranteed
  `boot-entry` (primary game-root marker); `app/repl.rb`, `repl.rb`,
  `app/tests.rb`, `app/test.rb`, `app/stdin.rb` as `conditional-special`;
  `tests/**/*tests.rb` as `auto-discovered-test`; runtime-argument test paths as
  `explicit-test`; other `.rb` as `ordinary` (loaded only via confirmed
  `require`/`require_relative`). All `.rb` files under the game root are indexed
  for symbols/types, but load graph/reachability uses only the boot entry,
  confirmed static require edges, and explicit test entries. Do not emit unused/
  unloaded/undefined-name diagnostics based on conditional-file assumptions; rules
  needing reachability run only on confirmed edges. Conditional/console/test files
  are analyzed normally when opened/inspected but are not assumed boot-loaded.
  Optional engine verification of open timing details is allowed only under section
  3.1 approval rules.
- Reopened classes/modules aggregate declarations with multiple locations.
- Dynamic definitions that cannot be resolved stay unknown and fall back to global
  API/core intelligence.

### 3.7 Quality gates

- Differential syntax testing against the reconstructed patched-mRuby reference
  parser / committed conformance corpus for every supported DragonRuby version;
  no DragonRuby engine execution is required in CI or releases
- RBS parser conformance against official RBS test fixtures
- mRuby core-profile coverage/validation: inventory status counts, available classes
  declared, methods signed or explicit untyped/deferred, RBS↔metadata ID
  cross-checks, reference-build/sample-corpus validation fixtures for
  available/absent/uncertain core APIs, and no CRuby-only APIs in completion/lint
- Fuzz testing for parser, RBS parser, and formatter; no crashes or hangs on
  malformed input
- Formatter round-trip and idempotence on a real-game corpus
- Encoding/BOM/magic-comment/conformance fixtures: valid UTF-8, US-ASCII, UTF-8
  BOM, CRLF/LF, invalid UTF-8 bytes, encoding magic comments; multibyte and BOM LSP
  UTF-16 mapping tests; formatter preserves BOM/magic comments and refuses invalid
  UTF-8; verify lexer/parser behavior in the reconstructed patched-mRuby reference
- Parser and semantic-engine benchmarks against the section 1 DX budgets

### 3.8 Domain facts to confirm

- mRuby version/grammar: reconstructed mRuby 3.0.0 + ten DragonRuby patches
  (grammar-delta + conformance corpus to be produced in F08–F12/F13)
- Whether DragonRuby accepts syntax beyond the reconstructed patched mRuby parser
- Source encodings DragonRuby accepts
- How DragonRuby discovers and loads game files
- RBS version pin: RBS 4.4.1 grammar + Zilant Inline RBS v1 (official inline base
  plus legacy `rbs-inline` v0.14.0 extensions); revisit per zilant release
- Bundled mRuby core RBS subset + mruby-core-profile inventory curated per engine
  profile; upstream RBS 4.4.1 attribution/notices (dual BSD-2-Clause/Ruby) recorded

## 4. LSP Server

### 4.1 Transport and topology

- LSP over stdio only; no TCP/socket or daemon mode in v1.
- One server instance per workspace handles all `workspaceFolders`, including
  multiple game roots with independent engine profiles.
- Files outside a game root get best-effort single-file mode (syntax plus default
  engine profile) without project-wide rules.
- Per-game-root symbol/type indexes are isolated; no cross-game reference leakage.

### 4.2 V1 LSP capability depth

V1 provides the full editing baseline. Deferred to v1.x unless nearly free:
semantic tokens, inlay hints, call hierarchy, code lens, linked editing, and
range/on-type formatting.

Baseline by language area:

- **Ruby/mRuby:** completion (API, types, locals, keywords), hover (signature, types,
  docs, tier/deprecation), signature help, go-to-definition, references, safe rename,
  document/workspace symbols, diagnostics, code actions/fix-all, document formatting.
- **RBS:** completion, hover, go-to-definition, references, safe rename of
  types/declarations, document symbols, syntax/type diagnostics. Formatting only if
  section 6 includes RBS in formatter scope.
- **`cvars.txt` / `metadata.txt`:** key/value completion, hover documentation,
  diagnostics, and quick fixes for unknown keys/values. No symbols, rename,
  references, or formatting.
- **HLSL:** completion, hover, signature help, local/builtin go-to-definition,
  document symbols, syntax and scoped semantic diagnostics. No full compiler parity.
- **Asset paths in Ruby strings:** completion, go-to-definition/document links, hover
  with resolved path/type/existence, and missing-asset diagnostics.

### 4.3 Depth for non-Ruby language areas

**Config files:** schema-driven completion plus hover, diagnostics for unknown keys,
invalid value types/allowed values, and (where known) deprecated/conflicting keys.
Quick fixes replace unknown keys/values with the closest valid option. No formatting
or symbols in v1.

**HLSL:** a pure-Go HLSL parser/analyzer covering the DragonRuby shader dialect:
keywords, types, local symbols, function resolution, DragonRuby builtins/uniforms/
structs, and conservative entry-point handling. The current SDL_GPU 2D renderer
profile is fragment-only (fixed internal vertex stage): completion offers fragment
semantics/functions/resources and no custom vertex/compute/geometry templates;
`unsupported-stage` diagnostics fire only for unambiguous non-fragment indicators
where statically certain (`numthreads`/compute, geometry streams/attributes, hull/
domain, vertex-only outputs/intrinsics such as output `SV_Position`/`SV_VertexID`);
ambiguous/mixed/unknown constructs stay silent. `main(Input) -> Output` remains
observed/curated until DragonRuby wrapper evidence confirms it; missing-main/
signature errors stay suppressed otherwise. Diagnostics cover syntax, unknown
identifiers/functions, invalid member/argument use, and wrong uniform/interface
usage where statically certain; unknown language/features remain `unknown`/silent
rather than errors. The language profile is metadata-driven and versioned with
`confirmed`/`observed`/`uncertain`/`denied` builtins/features: completion offers
confirmed+observed, uncertain entries are excluded or marked, and no full DXC
compiler parity is claimed. Preprocessor directives/macros (including conditionals
and `#include`) are parsed/preserved verbatim for formatting; simple decidable
conditions select branches, unknown conditions analyze all branches without branch-
exclusive diagnostics, simple macros expand with provenance, and complex macro
metaprogramming degrades to `unknown`. Quoted includes resolve relative to the
including file then configured project roots/game root; angle includes use
configured/project/system recognition roots only; escaping roots is `out-of-scope`,
never read. Unresolved includes yield `include-unresolved` warning/status and
suppress downstream missing-symbol noise; include guards/`#pragma once` are honored,
guard-controlled cycles allowed and unguarded active cycles diagnosed. No external
or embedded full HLSL compiler in v1, and no engine/compiler execution in CI/users;
language/stage profiles are metadata-driven and versioned so future renderer/stage
or toolchain changes are metadata updates. Uniforms use the ordered `{ type:,
value: }` descriptor contract: `:int`/`:float` confirmed/observed and default
completion, other types uncertain and accepted without errors/not default
completion; `name:` is not current-API binding and `shader_uniforms` is stale.
Fragment uniforms correspond to the `cbuffer` at `b0`/`space3` regardless of
cbuffer name; descriptor-to-member order mapping is shown in hover/completion/
document symbols with `observed` confidence and no hard mismatch diagnostics until
wrapper verification promotes it. Only static resolved shaders map; dynamic paths,
unresolved includes, complex layouts, and unknown types skip mapping. Missing/
malformed descriptor fields diagnose only where contract is authoritative; extra
keys stay `additional_keys: unknown`. Metadata/profile/version/provenance updates
verified types or mappings without code changes; synthetic tests and optional
maintainer-only verification, no engine execution in CI/users. Zilant's analyzer/
profile is authoritative for its own diagnostics, with no DXC/engine compiler-
parity claim and no copied compiler messages; a per-profile toolchain fingerprint
records shadercross 3.0.0/known DXC/SPIRV-Cross presence/hashes and leaves exact
DXC version unknown unless publicly documented or approved-source-confirmed (no
binary reverse engineering). Wrapper flags/include paths/error behavior are logged
as unverified known unknowns. Diagnostics fire only within authoritative profile/
contracts and never state that DXC/DragonRuby will reject; formatter safety uses
Zilant reparse, not DXC. Optional approval-only maintainer conformance probes may
run bundled tools on synthetic fixtures to refine metadata evidence/coverage/false
positives only, never project code/CI/users/release or copied error strings;
otherwise conservative statuses stand.

**HLSL texture bindings:** `textures` is an ordered render-target symbol array, not
asset paths. Fragment `t0`/`s0` (`space2`) is reserved for the renderer-supplied
primary draw/scene texture and is never overridden by `textures`; entries map
positionally to `t1`/`s1`.. up to 15 additional slots (16 total provider sampler
limit; static literal arrays >15 get `texture-binding-limit`, dynamic lengths
skipped). Completion offers workspace-indexed render-target symbols (`:name`) with
go-to-definition/document links to declarations; hover shows resolved target and
slot. Unresolved static symbols are advisory `render-target-unresolved` statuses;
dynamic/external/dependency cases skip resolution; static literal strings get a
conservative contract diagnostic; duplicate symbols allowed. Static resolved shaders
link slots to `Texture2D`/`SamplerState` declarations for hover/completion; length
vs declared-slot mismatch is status/coverage not hard error; dynamic paths,
unresolved includes, dynamic arrays skip mapping. Sampler filtering/storage
bindings beyond observed API are not claimed. Register/slot/limit conventions are
metadata/profile-versioned with provenance; synthetic fixtures/golden snapshots and
optional approval-only maintainer-only synthetic wrapper probe; no engine execution
in CI/users.

**Asset paths:** completion filtered by expected asset type where the API parameter
is annotated (sprites, audio, fonts, shaders, data files), canonicalized relative to
the game root, plus go-to-definition/document link, hover status, and missing-asset
diagnostics. Asset rename/move refactoring, cross-path references, and create-missing-
asset fixes are deferred to v1.x.

**Asset extension registry (evidence-tiered):** metadata defines per-kind
extensions with status `confirmed`/`observed`/`documented-unverified`/`unknown`,
provenance, and profile/version; registry updates are metadata changes, not code
hardcoding. Initial registry: sprites/images `png` confirmed + `gif` observed
(`svg` documented-unverified from atlas-ignore note only); audio `ogg`/`wav`
confirmed (WAV >44.1kHz hint optional) + `mp3` observed; fonts `ttf` confirmed
(`otf` unverified); shaders `hlsl` confirmed with `.frag.hlsl`/`.fragment.hlsl`
observed and `.glsl` legacy-unverified; data/files are an open set (examples
`.txt`, `.json`, `.xml`, `.csv`, `.off`, `.md`; any file reachable via file APIs).
All files under the game root are indexed with their kind/status; extension
classification is case-insensitive while filesystem resolution stays exact with
naming-policy warnings for uppercase/whitespace. Category-specific completion
includes confirmed+observed kinds, excludes documented-unverified/unknown from
default guaranteed suggestions (data/file-path completion stays open-set). Missing-
asset diagnostics only when a static path resolves under game root and the file does
not exist (independent of extension); dynamic/interpolated paths and render-target
symbols are skipped. No unsupported-format diagnostics for existing unknown/
unverified extensions in v1; hover shows kind/status (e.g. observed/unverified).
Tests/coverage cover each status, unknown existing vs missing, naming/case rules,
shader suffix rules, open data set; optional docs/team or approved probe
verification; registry statuses stand if unavailable.

**Asset `data/` overlay resolution:** file APIs (`DR.read_file`, `parse_json_file`,
etc.) are confirmed `data/`-first reads then game-root reads; writes go to game root
in development or save sandbox in production, never `data/` as an output target.
Render/audio/font/shader loaders resolve the game-root path as primary; a matching
relative path existing only under `data/` is `unverified-overlay` (no missing-asset
diagnostic; not a default guaranteed completion candidate; optional “unverified”
group with `data/` provenance only if UI supports). If both exist, game-root is
primary with a `data/` shadow/candidate note and no error; if neither exists,
missing-asset diagnostics apply only for static paths in a known reference context
(dynamic/interpolated paths and render-target symbols skipped). File-API completion
includes both locations with `data/` priority and provenance; go-to-definition/hover
resolve either existing file with status; data-only loader references can jump to
the data file as unverified. Shader `require`/asset paths use the same conservative
loader rule; Ruby source `require` resolution/index stays game-root based (data/ is
not indexed as Ruby source unless explicitly configured). Optional approval-only
docs/team or engine-probe verification may promote overlay to confirmed for loaders
or remove `unverified-overlay` if game-root-only; otherwise policy stands. Tests
cover only-game/only-data/both/neither cases, file-API precedence, outputs/writes
not treated as data inputs, completion/hover/go-to-def statuses, and coverage counts
for data-only unverified candidates.

**Asset path canonicalization:** Preserve raw source text, raw disk names, and the
original literal path for diagnostics/edits; derive a canonical game-root-relative
POSIX key using `/` with leading `./` stripped, repeated `/` collapsed, interior `.`
removed, `..` resolved lexically, and trailing `/` removed for directory references.
Leading `./` is accepted silently (documented GOOD examples); no automatic source
rewrites. Resolution base is game root for assets/file APIs/shaders and current
file directory for `require_relative` (then canonicalized against game root).
Backslash (after Ruby literal decoding) is treated as a separator candidate with a
non-portable-separator warning; slash-normalized target is primary, literal-
backslash-only matches are `literal-backslash-unverified`, both existing is an
ambiguity (never auto-select a broken target). Case matching is exact against
indexed directory entries independent of host filesystem case sensitivity: exact
hit resolves; case-insensitive-only candidate(s) are `case-mismatch` warnings
(not missing); multiple case variants are ambiguous with exact winning if present;
otherwise missing rules apply in static known contexts. Uppercase/whitespace names
or references yield naming-policy warnings with no auto-rename; Unicode matching is
exact code-point with optional unverified NFC/NFD mismatch warning. Absolute paths
(`/foo`, drive, UNC), `~`, and `..` escaping game root are `absolute`/`out-of-root`
and never resolved against game root or reported as missing-asset errors (a
conservative path-validity warning applies in known game-root-relative contexts);
NUL/control characters yield path-syntax diagnostics. Resolution results carry
`rawPath`, `canonicalKey`, `candidatePaths`, `resolutionStatus`, matched path, and
warnings; `data/` overlay rules apply to canonical keys. Completion inserts
canonical `/` paths (preserving an already-typed `./` prefix), never backslashes or
altered case; mismatch/unverified candidates remain jumpable with visible status.
Fixtures/tests cover normalization, escapes, separators, case variants independent
of host FS, naming/Unicode warnings, dynamic/symbol skips; optional approval-only
verification may refine rules, otherwise conservative statuses stand.

**Asset path API annotations:** Asset-path awareness is metadata-driven, not
hardcoded in F33. Profile contracts annotate method params (positional/keyword/rest
and overloads), hash-schema fields, tuple/array primitive slots, collection/element
schemas, and attr-macro properties with `assetKind`, `direction`, `resolver`,
`valuePolicy`, status/confidence (`confirmed`/`curated`/`partial`/`unverified`),
profile/version, ownership IDs, provenance, and reviewer. Only `confirmed`/`curated`
annotations activate completion filtering, go-to-definition/hover, and missing-
asset diagnostics; `partial`/`unverified` annotations are informational hints only.
Missing diagnostics also require a static path in a known slot and a `missing`
resolver outcome; dynamic/interpolated strings, symbols, splats, unknown shapes,
unannotated contexts, and out-of-root/absolute paths are never diagnosed by name/
content heuristics. Output paths never trigger missing-input diagnostics; render-
target symbols remain valid where `symbolsAllowed`. Completion honors kind and
direction: loader inputs use confirmed+observed extension types, file/data inputs
stay open-set with `data/` priority, output fields offer no input-asset completion
in v1, and shader/Ruby source contexts use source resolvers (`require`/
`require_relative` modeled in metadata). Curation uses documented public API as
authority, OSS Ruby as structural candidates, and samples as validation/coverage
leads only; reviewed overlays attach annotations to existing contracts without
inventing arity/shape, stale docs never map, and profile/version selection applies.
Coverage/CI reports annotation counts/status by kind/direction/resolver/entity,
unannotated path-like candidates, missing owning IDs, stale docs, sample usage
leads, and native/FFI gaps, and validates schema/legal values/uniqueness/provenance
with golden snapshots; low coverage never changes unannotated behavior. F05 owns
metadata/annotations and coverage, F33 owns resolver/consumer behavior, and synthetic
MIT fixtures/tests cover every attachment shape, output paths, symbols, dynamic
values, gating, stale-doc rejection, version/profile selection, and coverage;
optional approval-only docs/team or engine-probe verification may refine ambiguous
contexts without CI/users executing engine code.

### 4.4 Completion, hover, and documentation UX

- Rich typed completion items with lazy documentation resolution via
  `completionItem/resolve`; fall back to fully populated items when unsupported.
- Show signature, types, tier badge, deprecation/version info, and concise docs.
  Markdown only when the client advertises it; plain text fallback otherwise.
- Show APIs across all tiers with tier badges by default; optional tier filtering
  only when configured. Unknown tier follows section 2 rules.
- Contextual ordering: local symbols/parameters → receiver/RBS-resolved members →
  API methods/classes → keywords. Fuzzy matching is left to the client.
- No auto-import actions; curated snippets, if any, are a small opt-in set and not
  the default.

### 4.5 Diagnostics delivery and scheduling

- Capability-aware hybrid: use LSP pull diagnostics when the client supports it,
  otherwise push diagnostics. Both use the same diagnostic engine.
- Syntax/parse diagnostics are published promptly on open/change; semantic, lint,
  type, config, shader, and asset analysis is debounced (roughly 150–300 ms idle) and
  cancellable. Completion/hover requests are never blocked by background analysis.
- Pull-capable clients get workspace diagnostics; push-only clients get open-file
  diagnostics, with full-project lint available through the CLI/CI path.
- Diagnostics carry stable codes and clear sources. Severity follows config;
  version/tier-dependent diagnostics are suppressed when metadata is uncertain.
- Non-fatal profile/config warnings publish a diagnostic on `zilant.toml` when an
  explicit setting conflicts or targets an unsupported version; otherwise they use
  `window/logMessage`. No modal or one-time popups.

### 4.6 Code actions and autofix

- Standard LSP code actions only; the client applies edits and controls format-on-save.
- Support per-diagnostic quick fixes, fix-all `source.fixAll` actions, and lazy
  `codeAction/resolve` where supported.
- Distinguish safe vs unsafe fixes in titles. Exact rule classification belongs to
  section 5; ordering with formatting belongs to sections 5–6.

### 4.7 Formatting delivery

- V1 registers full-document `textDocument/formatting` only for languages supported
  by the formatter (section 6).
- Return a single full-document edit; return no edit for files with syntax errors.
- Range and on-type formatting are v1.x unless the formatter makes them essentially
  free. The client controls format-on-save.

### 4.8 Workspace, configuration, and protocol behavior

- Split config ownership: project config owns shared project semantics (explicit
  target DragonRuby version/tier, lint rules/severities, formatter style, RBS paths,
  asset exclusions, optional engine path). Client/initialization settings own
  machine-local and session concerns (SDK path/local environment input, logging/trace,
  feature toggles, client UI preferences) and serve as fallbacks when project config
  is silent.
- Client settings never silently override explicit project semantics. Precedence when
  project config omits a value: client/workspace settings → built-in defaults. CLI
  flags override config for CLI commands.
- Support `initializationOptions` and `workspace/configuration` /
  `didChangeConfiguration`; reload project config automatically on file change using
  client file watchers when available and an internal fallback otherwise. No restart
  required.
- Detect document kind from filename/path/content in addition to `languageId`, so
  config files, shaders, and asset completions work without editor filetype plugins.
- Use standard LSP 3.17, capability-gated, with no proprietary protocol required for
  core features. Reference clients are Neovim and VS Code.
- LSP transport: JSON-RPC over stdio (default).

### 4.9 Quality gates and facts to confirm

- Required offline protocol tests for real stdio JSON-RPC framing, UTF-16 positions,
  incremental document sync, cancellation/debounce, capability negotiation/fallback
  paths, diagnostics, completion/hover/signature resolve, code actions/fixes,
  formatting/refusal, config reload/workspace isolation, and shutdown/stdout purity
- Optional maintainer-run smoke harnesses against Neovim and VS Code reference
  clients outside required public CI/PR/release gates (synthetic projects, pinned
  editor versions); required CI never installs editors or requires network/runtime
  integration
- Latency tests against section 1 budgets, including large documents and many assets
- No request-path blocking from indexing, linting, or type analysis

Facts to confirm (dependencies on earlier sections):

- Exact `cvars.txt`/`metadata.txt` schemas, allowed values, and version/platform
  differences
- DragonRuby HLSL dialect, entry-point conventions, builtins/uniforms, and shader
  file locations
- DragonRuby API surface and resolution rules for asset-path arguments
- Project RBS file conventions (`sig/**/*.rbs` default plus config paths) and
  RBS 4.4.1 / Zilant Inline RBS v1 compatibility checks
- Reference clients for optional maintainer-run smoke harnesses: Neovim and VS
  Code (protocol-level offline LSP conformance tests gate required CI)

## 5. Linter

### 5.1 Role and diagnostic pipeline

The linter is one diagnostic provider in a unified diagnostic pipeline alongside
syntax/parser, type, config, HLSL, and asset diagnostics. All providers emit the
same diagnostic model: provider/source, stable code, severity, range, message,
related locations, and optional fixes. Code namespaces are distinct.

LSP aggregates all providers. The lint/check CLI command runs all enabled providers
by default (with provider/rule filtering allowed); exact command naming is defined
in section 7.

### 5.2 Rule-set philosophy

- Zilant-native curated rules focused on correctness, mRuby compatibility, and
  DragonRuby API/best practices.
- No layout/style rules; the formatter owns layout.
- Prefer high-confidence, actionable rules. Rules with false-positive risk or
  unvalidated performance claims ship opt-in.
- Do not read `.rubocop.yml` in v1 and do not promise RuboCop compatibility.

### 5.3 Rule IDs, presets, and configuration

- Rule IDs are stable, namespaced slugs: `correctness/*`, `mruby/*`,
  `dragonruby/*`.
- A `recommended` preset is enabled by default; riskier/opinionated rules are opt-in.
- Each rule declares ID, category, description, default severity, preset membership,
  options schema, fix safety (`none`/`safe`/`unsafe`), required analysis
  capabilities, and docs.
- Config supports per-rule `off`/severity/options. Unknown rule IDs/options are config
  errors. Rule configuration uses the unified project config defined in section 7.
- Default severities are per rule: syntax errors and definite correctness/mRuby
  breaches are errors; tier, deprecation, and most DragonRuby API/best-practice rules
  default to warnings. All lint-rule severities are configurable; parser/profile
  syntax diagnostics are fixed provider `syntax` diagnostics and are not
  configurable via `[lint.rules]` (Milestone 1 decision).

### 5.4 Initial rule catalogue

Starter categories:

- `correctness/*`: high-confidence issues such as duplicate hash keys, unreachable
  code, duplicate method definitions in the same class scope, and unused locals/
  parameters (with `_`-prefix and configurable allowances). No guessing across
  dynamic dispatch or metaprogramming.
- `mruby/*`: CRuby stdlib APIs absent from that mRuby/DragonRuby profile (lint
  rules). `mruby/unsupported-syntax` is parser/profile-owned with provider `syntax`
  (fixed severity, not configurable in `[lint.rules]`; not duplicated as a lint
  rule).
- `dragonruby/*`: tier-restricted API usage (warning only when tier is known and
  availability is definitively denied for that tier; uncertain availability stays
  silent per section 2.5), deprecated/removed APIs for the target version, and
  unknown argument keys/enum values/arity when metadata proves the call shape.
- API-contract checks are driven by versioned DragonRuby API metadata, not a separate
  hand-maintained list. Dynamic/unknown call shapes are skipped.
- Performance/best-practice rules are added only when concrete and validated against
  real DragonRuby games; new/opinionated ones are opt-in first.
- Asset/config/shader checks are separate diagnostic providers, not duplicate rules.

### 5.5 Analysis scope

- Fast local rules run per changed file; project-scoped rules run after background
  index updates. Rules declare required context (file AST, project symbols, RBS,
  metadata).
- Tier/version/API rules use the resolved engine profile; unknown tier/version follows
  section 2 suppression.
- Type-aware rules consume type information only when available (section 3). Type
  errors remain in the type subsystem and are opt-in; the linter does not duplicate
  them.
- Dynamic constructs (`send`, `method_missing`, metaprogramming, unresolved receivers)
  produce no diagnostic. Zilant never executes project code.

### 5.6 Inline suppression and file ignores

- Zilant-owned comments, e.g. `# zilant:disable <rule-id>[, ...]` /
  `# zilant:enable ...` for regions, plus line-level/next-line forms, optional reason,
  and diagnostics for unknown rule IDs.
- Directives apply to rule diagnostics only, not syntax/type/config errors.
- The formatter preserves directives verbatim.
- Ignore SDK/build/generated/vendor directories per layout profile and config
  excludes; config includes may re-include gitignored paths but not built-in or
  config excludes. Full nested `.gitignore` semantics apply to CLI directory
  discovery; explicitly named CLI files bypass `.gitignore` only (never built-in or
  config excludes). LSP open files remain analyzable regardless of `.gitignore`
  unless explicitly excluded by project config. Directory symlinks are never
  traversed; file symlinks are allowed only when their target stays within
  project/config scope unless explicitly provided.

### 5.7 Autofix semantics

- Every fix is classified `safe` or `unsafe`. Safe means behavior-preserving within
  the rule's proof or a conservative transformation; unsafe fixes require explicit
  opt-in.
- CLI `--fix` applies safe fixes only; `--unsafe-fixes` opts in. LSP quick fixes
  label unsafe actions clearly; no server-side auto-apply.
- Fixes use shared conflict-aware edits: no overlapping edits in a pass, reparse
  validation after applying, deterministic ordering, bounded multi-pass loop. A fix
  that fails to parse or loops is rejected and reported as a tool bug.
- Fixes produce syntactically valid code; formatter remains the layout authority.
  Recommended combined flow is apply fixes, then format.
- Every fixable rule has golden fix-output tests, dynamic/non-fixable cases, and
  idempotence/no-loop checks.

### 5.8 CLI and CI behavior

- Human-readable default output; JSON and SARIF machine-readable formats with stable
  schema and diagnostics sorted by file, position, and rule code.
- Exit codes: `0` clean, `1` findings at or above the configured failure threshold
  (default warning), `2` usage/config/internal error.
- Whole-project and targeted-path modes; stdin with an explicit file path.
- `--fix`, opt-in `--unsafe-fixes`, and provider/rule filters. LSP and CLI share the
  exact same rule engine, severities, and fixes.
- No persistent CLI cache in v1 unless benchmarks require it; LSP caches in memory.

### 5.9 Rule quality and facts to confirm

- Rule authoring template includes rationale, examples, counterexamples/false-positive
  cases, config options, default severity/preset, fixes, and required metadata.
- False-positive prevention through real DragonRuby game corpus tests, malformed-input
  fuzzing (no crashes), deterministic diagnostics, and per-rule performance budgets.
- Facts to confirm:
  - Which DragonRuby API metadata fields reliably prove arity/hash-key/enum issues
  - Which CRuby stdlib APIs are absent from each supported mRuby/DragonRuby profile
  - Concrete DragonRuby performance/best-practice patterns worth encoding
  - Tier/deprecation/version data from section 2
  - Desired initial rule set and recommended vs opt-in status per rule
  - CLI command/flag/contract surface finalized in F03 requirements; project
    config schema finalized in F04 requirements

## 6. Formatter

“Prettier-inspired” is a design philosophy: deterministic, opinionated, width-aware
layout with very few options. Exact style rules live in the written
`docs/formatter-style-spec.md` specification with golden tests.

### 6.1 Formatter scope

The formatter covers three languages in v1:

- **Ruby game code (`.rb`)**
- **RBS files (`.rbs`)**
- **DragonRuby HLSL shader files**

Config files (`cvars.txt`, `metadata.txt`) are not formatted. RBS inline annotations
inside Ruby comments are preserved verbatim (they are comments, not formatted as RBS
syntax). Each language has its own style profile and uses the parser/semantic layer
appropriate to it: the DragonRuby/mRuby profile for Ruby, the RBS parser for RBS,
and the DragonRuby HLSL parser for shaders. No external formatter or Ruby runtime is
used.

### 6.2 Formatting architecture

- AST-driven pretty-printer with a Prettier-style `Doc` IR (`group`, `indent`,
  `line`/`softline`/`hardline`, `fill`, `ifBreak`) built from the lossless syntax tree
  and comment attachment, then laid out by print width.
- No token/line-based fallback formatter.
- Pipeline per language:
  1. Parse with the shared parser/grammar for that language; fail on any syntax error.
  2. Build the Doc IR with comments/trivia attached.
  3. Render with width-aware layout using the resolved style options.
  4. Reparse and validate the output before returning or writing it.

### 6.3 Style specification and minimal options

The core style is fixed and documented; only these options are configurable. Exact
config key names are finalized in section 7.

Shared options:

- `printWidth`: default **100** columns (positive integer)
- `indentWidth`: default **2** spaces for Ruby and RBS, **4** for HLSL; spaces only
- `lineEnding`: `"lf"` (default), `"crlf"`, or `"auto"`

Ruby-only options:

- `quoteStyle`: `"single"` (default) or `"double"`
- `spaceInsideArrayLiteralBrackets`: boolean, default **false**
- `spaceInsideArrayPercentLiterals`: boolean, default **false**
- `spaceInsideHashLiteralBraces`: boolean, default **true**
- `spaceInsideBlockBraces`: boolean, default **true**

The four spacing options are independent booleans, analogous to the intent of
RuboCop's `Layout/SpaceInsideArrayLiteralBrackets`,
`Layout/SpaceInsideArrayPercentLiteral`,
`Layout/SpaceInsideHashLiteralBraces`, and
`Layout/SpaceInsideBlockBraces`:

- Array literal brackets: `[1, 2]` → `[ 1, 2 ]` when enabled; applies recursively
  to nested array literals (and array patterns where applicable).
- Percent array literals: `%w[foo bar]` / `%i(foo bar)` → `%w[ foo bar ]` /
  `%i( foo bar )` when enabled. Redundant separator whitespace inside `%w/%W/%i/%I`
  is normalized where semantics are unchanged; escaped spaces are preserved.
- Hash literal braces: `{a: 1}` → `{ a: 1 }` when enabled; applies recursively to
  nested hashes (and hash patterns where applicable).
- Brace-delimited blocks: `{puts x}` → `{ puts x }`, and with parameters
  `{|x| x * 2}` → `{ |x| x * 2 }` when enabled.

Defaults mirror RuboCop's default styles (`no_space` for array brackets/percent
literals; `space` for hash/block braces). All four can be flipped independently.
Rules for the spacing options:

- Empty delimiters are always tight (`[]`, `{}`, `%w()`, `{}`), regardless of option
  values. No separate empty-delimiter option in v1.
- No `compact` style or block-parameter-specific option in v1; block-parameter
  spacing is governed by `spaceInsideBlockBraces`.
- Spaces apply to single-line forms; multiline forms use newline/indentation layout
  without padding spaces adjacent to newlines.
- Layout width calculations account for enabled spacing options.

Core Ruby style (fixed):

- 2-space indentation, spaces only; final newline; trailing whitespace removed.
- Width-aware wrapping of calls, arrays, hashes, arguments, chains, and expressions.
- Multiline arrays/hashes/argument lists get trailing commas where Ruby permits and
  semantics are unchanged; single-line collections stay compact (subject to spacing
  options).
- Blank-line runs collapse to at most one; intentional single blank lines are
  preserved; no leading/trailing blank lines inside blocks.
- Strings prefer the configured quote style unless interpolation/escaping requires
  otherwise; quote choice minimizes escaping and never changes the runtime string
  value. Interpolated strings stay double-quoted.
- Preserve constructs whose rewrite can change precedence or DSL intent: block
  delimiters (`{ }` vs `do ... end`), call parentheses, heredoc content and
  indentation semantics, literal content, and regex bodies are not rewritten just
  for churn.
- Comments preserve text exactly (no reflow) and stay attached to the same
  declaration. Shebangs, encoding/frozen-string magic comments, `# @rbs ...` inline
  annotations, `# zilant:` directives, `=begin`/`=end` blocks, and content after
  `__END__` are preserved verbatim.
- Output is platform-independent and deterministic; width accounts for UTF-8 display
  width.

RBS style (fixed):

- 2-space indentation, width-aware wrapping of declarations, method types, unions/
  intersections, generics, record/tuple types; consistent spacing around type
  punctuation.
- Preserve declaration order, comments, annotations, and literal spellings; no
  semantic rewrites.
- Comments preserve text exactly and stay attached; directives/comments are never
  dropped.

HLSL style (fixed):

- 4-space indentation, canonical brace placement (opening braces on same line,
  closing braces on own line), width-aware wrapping of parameter/argument lists and
  expressions; no space-alignment padding inside blocks.
- Preserve preprocessor directives and macro bodies verbatim (including line
  continuations); do not reflow `#include`, `#define`, or conditional directives.
- Preserve qualifiers, attributes, semantics strings, struct layouts, literal
  spellings, comments, and entry-point declarations; no semantic/order rewrites.
- Comments preserve text exactly and stay attached.

Exact wrapping, spacing, and ordering decisions for all three languages are
enumerated in the style spec and locked with golden tests.

### 6.4 Safety and failure behavior

- Strict whole-file refusal on any syntax/parse error for the relevant language;
  return parse diagnostics and make no edit or write. No partial formatting in v1.
  For HLSL, preprocessor directives/macros (including unknown conditionals and
  complex macro forms) must be preserved verbatim; if the parser cannot safely
  model a construct/profile feature, refuse to format rather than guessing or
  rewriting it.
- Before returning or writing output, reparse with the same parser/grammar and verify:
  - Parse succeeds cleanly for the target language/profile.
  - Semantic structure is equivalent to the input, ignoring locations/trivia/layout
    differences.
  - Comments, directives, magic comments, existing UTF-8 BOM (never added when
    absent), heredocs, HLSL preprocessor directives/macros, and `__END__` data are
    preserved.
  - Output is idempotent: formatting twice produces identical output.
- If validation fails, treat it as an internal error: leave the original untouched
  and report it rather than risking corruption.
- Formatting never executes code and performs no semantic transformations beyond safe
  quote normalization.

### 6.5 CLI, editor, and lint interaction

CLI defaults:

- `zilant fmt <paths>` formats Ruby, RBS, and HLSL files in place (exact command
  naming finalized in section 7). `--check` verifies without writing; `--diff` prints
  diffs; stdin (`-` with a file path for language detection) writes formatted output
  to stdout.
- Exit codes: `0` success/check clean; `1` `--check` found changes or a file could not
  be formatted due to syntax errors; `2` usage/config/internal error.
- File discovery follows game layout profiles, language file associations (`.rb`,
  `.rbs`, HLSL shader locations), `.gitignore`, and config includes/excludes;
  vendor/build/generated/SDK and config files are skipped. Explicit CLI file paths
  bypass `.gitignore` only (section 7.2).
- Files are written only after parse/semantic/idempotence validation succeeds; writes
  preserve permissions and are atomic where practical.
- Formatter does not run the linter; the linter has no layout rules. Recommended
  combined flow is apply lint fixes, then format. Formatting must not change lint
  outcomes except diagnostic positions.
- LSP exposes full-document formatting for Ruby, RBS, and HLSL (section 4.7): one
  full-document edit on success, no edit on syntax errors; client handles
  format-on-save. Range/on-type formatting is deferred to v1.x.

### 6.6 Quality gates and facts to confirm

Quality gates:

- Style guide with input/output examples for every construct and option in Ruby, RBS,
  and HLSL.
- Golden style tests covering all syntax forms in the parser/grammar corpora for each
  language.
- Idempotence (`format(format(x)) == format(x)`) for every corpus file.
- Semantic-preservation checks via AST-equivalence reparse, including quote
  conversion, heredocs, comments, directives, magic comments, HLSL preprocessor
  directives/macros, and RBS declarations.
- Corpus round-trip over Prism/mRuby fixtures, RBS fixtures, HLSL fixtures, plus real
  DragonRuby game files.
- Fuzz malformed input: no crashes, hangs, or file writes on errors.
- Tests for CRLF/LF, BOM, UTF-8 display width, and large files within the section 1
  budget.

Facts to confirm:

- Final default style choices (100-column width, quote preference, spacing option
  names/defaults) validated against representative DragonRuby Ruby, RBS, and HLSL
  files.
- HLSL brace placement/wrapping details and RBS wrapping edge cases in the style spec.
- Project config schema/keys finalized in F04 requirements; CLI command/mode/flag
  contracts finalized in F03 requirements.
- Windows line-ending expectations for project defaults.

## 7. Cross-Cutting Contracts

### 7.1 Configuration file format and naming

- TOML in a visible `zilant.toml` at the project root. TOML is data only and is
  never executed.
- TOML keys use kebab-case (e.g. `print-width`,
  `space-inside-hash-literal-braces`). Keys are grouped into stable tables:
  `[engine]`, `[lint]`, `[formatter]`, `[rbs]`, `[assets]`, `[files]` (exact
  schema version 1 keys/types/defaults finalized in F04 requirements, including
  `[lint.rules]` config and RBS/type/assets/files settings).
- Explicit top-level `schema-version = 1`. Unknown keys, wrong types, and invalid
  values are errors with precise file/line/column messages (CLI failure; LSP
  diagnostic/status).
- Config is read-only to zilant; no config-generation/scaffolding command in v1.
  Docs recommend keeping `zilant.toml` outside the directory DragonRuby packages
  (for example repository root beside `mygame/`) when practical.

### 7.2 Config discovery, scope, and precedence

- Effective config is resolved per game root: walk upward from the game-root
  directory to find the nearest `zilant.toml` (bounded by workspace root when
  known); all files in that game root use it. No cascading merge between config
  levels. A stray `zilant.toml` in a subdirectory of a game root does not apply to
  files in that game root and is reported as misplaced; non-game files use the
  nearest config walking upward from the file.
- Nested game roots are independent: a config at a nested game root shadows an outer
  config for that game root. A single outer config applies to all game roots beneath
  it; per-game differences use a config at each game root.
- `--config <path>` on the CLI selects an explicit config and replaces discovery for
  that invocation. No config means built-in defaults plus game-layout discovery.
  Project config has no user-global file, environment-variable overrides, or
  config-file inheritance/merge in v1; F04 owns effective snapshots/source
  tracking/reload coordination.
- Project config owns shared project semantics; client/LSP settings are fallbacks and
  own machine-local paths/logging/UI per section 4.8. CLI flags override config for
  CLI commands.
- Config changes reload live in LSP (watchers when available, polling/internal
  fallback otherwise).
- **Canonical path identity (cross-cutting):** F06 owns the shared root-relative
  canonical file ID: `/` separators, exact case, lexical `.`/`..` cleanup, no leading
  `./` or trailing slash, with raw paths preserved for display/diagnostics. F04
  config discovery, F06 workspace/indexing, F33 assets, shader references, and
  file-API resolution all use this key so cross-feature lookups agree across Linux,
  macOS, and Windows; `require_relative` resolves from the containing file before
  canonicalizing, while game-root-relative references use the game root. Unsafe
  out-of-root/absolute paths and case/separator ambiguities keep explicit resolver
  statuses instead of being silently root-resolved or case-folded.
- **F06 canonical identity/discovery implementation:** ScopeID (workspace/game-root/
  config-scope/single-file/fallback/virtual) + exact-case lexically normalized `/`
  relative FileID, raw/display paths preserved, logical symlink identity with
  target metadata/dedupe, Windows drive/UNC normalized only at root/display
  boundary. Shared pure-Go glob/gitignore matcher (no external git/global excludes)
  applies built-ins > config excludes > nested project `.gitignore` > config
  includes precedence; explicit files bypass `.gitignore` only, LSP open files
  bypass `.gitignore` but honor config/builtins; directory symlinks never
  traversed. Snapshots/change events feed F04/F20+ without F06 parsing contents or
  building semantic indexes.
- **Config placement/packaging:** `zilant.toml` inside a game root (game-only repo)
  is copied into packaged builds. A maintainer-only, explicitly approved
  `dragonruby-publish --only-package` verification spike (isolated temp copy, no
  upload/publish/game execution) completed 2026-12-30 on Pro 7.25: markers at
  `mygame/zilant.toml`, `mygame/config/zilant.toml`, and
  `mygame/metadata/zilant.toml` appeared in inspected platform packages, while a
  marker outside `mygame/` did not. `doctor` warns when a config file lies inside a
  game root/packaged path and docs recommend repo root beside `mygame/`; never
  auto-edit `game_metadata.txt` or assume unknown files are ignored. No
  `ignore_directories` workaround is assumed in v1. Verification details are in
  `docs/research/f01/04-layout-and-loading.md` and `source-manifest.yaml`; tests
  cover doctor/config warning behavior.
- Include/exclude patterns are gitignore-style path patterns relative to the config
  scope root. Built-in layout exclusions (SDK/build/generated/vendor) always apply.
  Full nested `.gitignore` semantics apply within project scope for CLI directory
  discovery (no global git excludes). Config includes can re-include gitignored paths
  but not built-in/config exclusions. Explicit CLI file paths bypass `.gitignore`
  only; config files are never formatted. LSP open files ignore `.gitignore` but
  honor explicit config excludes. Directory symlinks are never traversed; file
  symlinks are allowed only when their target stays within project/config scope
  unless explicitly provided.
- Environment variables stay minimal: standard `NO_COLOR`, plus an SDK-path variable:
  use an established DragonRuby convention if one exists, otherwise
  `ZILANT_DRAGONRUBY_PATH`, when project config does not set an SDK path.

### 7.3 CLI command surface

Commands:

- `zilant lsp`: JSON-RPC over stdio; exits cleanly on LSP shutdown/exit; logs to
  stderr as appropriate.
- `zilant lint [paths...]`: unified diagnostic pipeline (all enabled providers by
  default; provider/rule filtering allowed). Human output by default;
  `--format text|json|sarif`; `--fix` (safe only); `--unsafe-fixes`; stdin via `-` +
  `--stdin-filepath`; path/glob targets. With no paths: if cwd is inside a game root,
  target that game root; if cwd is at a config/workspace root containing multiple
  game roots, target all game roots beneath it; error with guidance if no target can
  be determined.
- `zilant fmt [paths...]`: formats Ruby/RBS/HLSL in place by default; `--check`;
  `--diff`; stdin via `-` + `--stdin-filepath`. With no paths: if cwd is inside a
  game root, target that game root; if cwd is at a config/workspace root containing
  multiple game roots, target all game roots beneath it; error with guidance if no
  target can be determined. Config files are never formatted.
- `zilant doctor` (read-only): prints zilant version/build, bundled metadata profiles
  and supported DragonRuby versions, detected game roots, target version/tier/config
  paths, SDK discovery results, and config problems for bug reports. No network
  calls and no project execution. Human-readable text only in v1; exit codes `0`
  healthy, `1` config/setup problems found, `2` usage/internal error.
- `zilant --version` / `version` and `help`.

Common conventions:

- GNU-style long flags; `--help`; `--quiet`/`--verbose`; `--color auto|always|never`
  (auto respects `NO_COLOR` and TTY).
- Machine-readable output goes to stdout with no color/status text; errors go to
  stderr.
- Uniform exit codes: `0` success/clean; `1` findings for lint, changes needed in
  `fmt --check`, or unformattable syntax errors; `2` usage/config/IO/internal error.
  After `lint --fix`, exit is based on remaining diagnostics.

### 7.4 Output schemas and logging

- Human output: `path:line:col: severity [code] message`, summary counts,
  fix-available hints.
- JSON: stable documented schema with `schemaVersion`, diagnostics (path, range,
  severity, code, message, provider, optional fix metadata), summary; deterministic
  ordering by path, range, provider, code. Never mix logs into stdout.
- SARIF 2.1.0: stable rule IDs, rule metadata/help URIs, severity mapping, locations;
  suitable for code-scanning integrations.
- Logging: CLI verbose logs to stderr; LSP uses stderr and/or client log window/
  standard LSP trace; no log files written by default. Debug logs stay local and are
  never uploaded.

### 7.5 Versioning, compatibility, and release policy

- Independent zilant semantic versioning with explicit bundled DragonRuby metadata
  profile versions. Zilant releases list supported DragonRuby versions and metadata
  pack versions; supporting a new DragonRuby release happens through a zilant
  release, with no runtime metadata fetch.
- Release cadence is readiness/milestone-driven (no fixed calendar train): pre-1.0
  `v0.x.0` milestone releases and `v0.x.y` fixes as needed, v1.0.0 when full v1
  scope/quality gates pass, post-1.0 SemVer patches/minors/majors without a fixed
  cadence or LTS promise. Release tags are annotated, protected, and never moved/
  deleted/reused; defective releases are fixed by a new patch while retaining
  history/checksums. Published GitHub Release artifacts are immutable where
  supported and never replaced; publication uses a protected `release` environment
  and draft-to-publish maintainer approval. Package managers (Homebrew/Scoop/winget)
  are best-effort convenience channels added only after v1.0 stable has proved the
  release/checksum workflow for at least one stable cycle and channel requirements
  are verified (without silently reversing deferred signing); GitHub Releases remain
  canonical.
- Within a major version, CLI names, config schema, JSON/SARIF output schemas, and
  rule IDs are stable. Adding rules/options/providers is additive.
- Breaking rule renames/config key changes require a major-version policy or a
  documented alias/deprecation period.
- Config and JSON outputs carry explicit schema versions; a newer unsupported schema
  fails with a clear message instead of being misread.
- `zilant --version` (and `doctor`) reports zilant version, commit/build metadata,
  metadata pack versions, and supported/mapped engine profiles.
- LSP stays on standard LSP 3.17, capability-gated; new features are additive.

### 7.6 Network, privacy, security, and updates

- No network activity at runtime in v1: no telemetry, analytics, automatic crash
  reports, update pings, or remote metadata. All analysis is local.
- Updates are explicit: user replaces the binary or upgrades via package manager; no
  self-updater in v1.
- Static analysis treats workspaces as untrusted input: never execute project code or
  config, never follow symlinks outside the project without explicit user path,
  enforce sensible limits/timeouts on pathological files, and fail safely without
  writing files.
- Release artifacts include checksums; macOS/Windows code signing/notarization is
  deferred per section 1, and releases clearly state unsigned status without
  claiming OS trust. Build metadata is included in version output. Release
  publishing uses protected main/tag rules and a protected release environment with
  draft-to-publish approval; untrusted PR/fork/optional SDK workflows have no access
  to release credentials/environments; snapshots/PR builds are never published.

### 7.7 Cross-cutting quality gates and documentation

- CI matrix covers Linux x86_64, Linux arm64 (required native GitHub-hosted
  `ubuntu-24.04-arm` job, or equivalent native arm64 runner), macOS arm64/x86_64,
  Windows x86_64; runs unit tests, race detector where supported, parser/RBS/HLSL/
  formatter golden tests, fuzzing smoke, CLI output contract tests, and offline
  protocol-level LSP conformance tests. Neovim/VS Code reference-client smoke
  harnesses are optional maintainer-run checks outside required public CI/PR/release
  gates. Pull-request CI runs Linux amd64/arm64
  only for speed (the codebase has few OS-specific APIs); the full macOS
  (`macos-15`/`macos-15-intel`) and Windows (`windows-2022`) native matrix runs on
  pushes to `main` and is required by release preflight on release commits.
  Platforms are promised only when native CI verifies them; cross-compile/QEMU-only
  checks do not count.
- Shared benchmark suite tracks parser, lint, format, and LSP latency against section
  1 budgets; performance regressions gate releases once validated feature baselines
  exist (default reviewed threshold >20% median ns/op or bytes/allocs on critical
  memory-gated benchmarks, same runner/Go-version platform baseline). Fuzz smoke is
  bounded in required CI (5s per discovered target on Linux amd64, explicit seed
  regression on every platform, extended runs local/manual/optional) and fails
  immediately on crashes/hangs/timeouts; F02 owns the harness/schema, later features
  own real targets/baselines and validate section 1 DX targets.
- Real-game corpus (Ruby/RBS/HLSL/config/assets) plus malformed-input fuzz corpus used
  across tools.
- Metadata pack generation reproducibility test using maintainer-supplied local SDK
  inputs (SDK checkouts/archives are gitignored and never committed) and golden
  metadata snapshots; release checklist includes metadata provenance/license review
  and supported-version docs.
- **Licensed SDK corpus CI policy (two-tier):** Required/public CI (GitHub-hosted,
  forks, no-SDK machines) contains no SDK, no SDK download/secrets/mounts/network
  fetch/self-hosted requirement; it runs committed synthetic/verified fixtures,
  goldens, unit/build/static/workflow-policy checks. SDK-dependent tests use a
  shared helper with explicit env/config SDK path (e.g.
  `ZILANT_DRAGONRUBY_PATH`): absent SDK → clean skip with reason and reported skip
  count; explicitly configured invalid/incomplete/unreadable SDK → failure.
  Tests read only/ephemeral temp copies outside repo, clean up, never write SDK
  files into worktree, cache, or upload. Optional licensed SDK corpus workflow runs
  only via maintainer-controlled triggers (`workflow_dispatch`/protected trusted
  refs) on a self-hosted runner with pre-provisioned licensed SDK, protected
  environment/manual approval and least privilege; never fork/untrusted PRs, no
  SDK download/EULA auto-acceptance/repo copy. It runs corpus validation,
  metadata-generation reproducibility/diff, optional approved packaging/engine
  probes on temp/read-only copies without auto-commit. No SDK caching; no artifact
  upload of SDK/raw corpus/docs/samples/assets/logs with content/binary dumps;
  only sanitized summaries (counts/status, coverage, metadata diffs, original/
  derived golden snapshots) via allowlists; logs never print SDK contents; cleanup
  and post-run repo SDK-free check. SDK jobs are not required external-PR checks;
  release checklist records successful controlled-runner verification (or explicit
  approval explaining omission) for metadata/profile-changing releases; public
  release build/package needs no SDK. Separate workflow definitions are enforced
  by static policy tests (no SDK hooks in public workflow; optional workflow
  manual/trusted-ref, self-hosted/protected, no upload/cache, no PR exposure).
  Tests use synthetic fake SDK markers (absent→skip, invalid→failure, valid-fake→
  selected, temp/copy/cleanup checks) plus workflow/manifest/license policy tests;
  no real SDK/network in public tests. F02 owns workflow/harness implementation.
- Project is MIT-licensed; third-party attribution/licenses included. Bundled API
  docs are original concise summaries unless explicit redistribution permission is
  confirmed; upstream test fixtures (Prism/RBS/HLSL) retain attribution. Repository,
  CI, and release checks enforce the no-SDK-content boundary (no SDK docs/samples/
  assets/binaries/SPIRV-Cross tracked or packaged), validate fixture manifest
  provenance/licenses, and scan release artifacts; local optional maintainer scans
  verify SDK stays gitignored and outside caches/exports. Any future imported or
  redistributed content requires per-file verified license, manifest/notice update,
  and explicit licensing review.
- Documentation deliverables: quick start/install; editor setup (Neovim and VS Code
  first); config reference; CLI reference; rule reference with rationale/examples;
  style guide with examples; supported DragonRuby versions/known limitations;
  contributor guides for parser/rule/metadata/style-spec workflows; changelog/
  release notes.

### 7.8 Facts to confirm

- Where `zilant.toml` can safely live without being packaged into a DragonRuby build
  across common DragonRuby project layouts
- Whether DragonRuby defines an existing SDK-path environment convention (else use
  `ZILANT_DRAGONRUBY_PATH`)
- Exact JSON/SARIF schema consumer requirements (e.g., GitHub code scanning, CI
  platforms)
- Final config key naming and section structure
