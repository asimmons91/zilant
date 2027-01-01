# F15 — Type Environment, Conservative Type Checker, and CLI Integration

- **Status:** Approved (user sign-off 2026-12-31; Milestone 2 planning
  decisions M2-D1–M2-D22 recorded in
  `docs/requirements/milestone-2-decisions.md`)
- **Milestone:** 2 — RBS, mRuby core profile, and conservative type checking
- **Type:** Type-system/analysis/integration (immutable per-scope type
  environment, conservative local inference/checker, provider-`rbs` environment
  diagnostics and provider-`types` incompatibilities, lint/fmt/config/CLI
  integration, corpus/fuzz/golden/benchmark/traceability gates)
- **Design references:** `docs/DESIGN.md` §§1.8, 3.4, 3.5, 3.6, 3.7, 4.5, 5.3,
  5.6, 6.4, 7.6–7.7
- **Inputs:** Milestone 2 decisions M2-D1–M2-D22; pinned facts in
  `docs/research/f15/type-checking-and-m1-gap-facts.md` and
  `source-manifest.yaml`; F01 RBS/type decisions; F03 CLI/output/exit/filter/
  formatter contracts; F04 config `[rbs]`/rule boundary; F05 metadata schema/
  rule registry; F06 workspace inventory/canonical FileIDs/pattern matcher;
  F07 engine/profile resolution; F08–F12 M1 parser/encoding/tree/recovery/
  diagnostics/gates; F13 RBS parser/inline extraction; F14 core profile/
  signature packs/metadata joins
- **Consumers:** F03 CLI lint/fmt/JSON/SARIF/filters/exits, F04 config/rule
  validation, F05 metadata/rules/coverage, F27+ future lint rules, F20+ future
  LSP features, CI/benchmarks/release docs/traceability

## 1. Purpose

Define and implement Zilant’s Milestone 2 type-analysis layer: the immutable
per-game/config-scope type environment assembled from bundled profile/signature
packs, project `.rbs`, Zilant Inline RBS v1 extraction, and syntactic Ruby
declarations; the conservative local type model/inference/compatibility checker
with an explicit inference/checking matrix and false-positive-safe unknown
handling; provider-`rbs` environment diagnostics and provider-`types`
incompatibility diagnostics; `[rbs] type-diagnostics` severity gating; and lint/
formatter/config/CLI integration for `.rbs`, inline annotations, and enabled
type diagnostics.

F15 owns type semantics, environment construction/merging, checking, CLI wiring,
and F15 conformance/quality gates. It does **not** implement the RBS parser/
inline dialect/extraction (F13), `mruby-core-profile`/signature-pack curation/
metadata joins/tooling (F14), lint rules such as unavailable-API/missing-API
(F27), real formatting/RBS/type fixes, load graph semantic indexing/incremental
caches, or LSP features.

## 2. Locked inputs and constraints

- **Scope (M2-D1/M2-D2/M2-D15/M2-D16):** F15 is the final sequential M2
  requirement. It builds **one immutable environment per game/config scope** per
  invocation from F06 inventory + F04-discovered project `.rbs` + inline
  annotations + syntactic Ruby declarations, with **no persistent/incremental
  cache** in M2. RBS merging is order-independent; reopened classes/modules
  aggregate; aliases/`use` resolve deterministically; duplicate/conflicting
  declarations within a layer produce `rbs` diagnostics rather than silent
  shadowing. Precedence is bundled mRuby core < bundled DragonRuby API < project
  `.rbs` < inline annotations; user declarations override bundled layers.
- **Conservative checking (M2-D16):** infer only locally (literals, locals,
  blocks, control flow, returns within a declaration); no whole-program
  inference. Report only provable incompatibilities where both expected and
  actual types are known; `untyped`/unknown/dynamic/metaprogramming/unresolved
  definitions never produce type errors. Unannotated Ruby methods are
  `untyped` unless an inline/external signature supplies a type. Only
  `available` curated signatures from F14 participate in checking; `absent`/
  `uncertain` entities are treated as unknown; unavailable-API lint remains
  deferred to F27. No RBS/type fixes in M2; default `[rbs] type-diagnostics =
  off`.
- **Diagnostics/providers/config (M2-D7, F04, F11):** shared `syntax/invalid-utf8`
  remains provider `syntax`; F13 owns parser/inline/provider-`rbs` syntax/local
  structural codes; F15 owns environment `rbs` diagnostics (`rbs/unknown-name`,
  `rbs/duplicate-declaration`, `rbs/conflicting-declaration`) and provider
  `types` incompatibility codes. Provider `types` diagnostics are emitted only
  when `[rbs] type-diagnostics` is non-`off` (`off|error|warning|info|hint`,
  default `off`), with all `types/*` diagnostics mapped to the configured
  severity. `rbs/*` diagnostics are fixed provider-`rbs` errors independent of
  `type-diagnostics`/presets/`[lint.rules]`; inline directives/config cannot
  suppress `rbs`/`types` diagnostics. Add stable catalog/metadata rule entries
  for both providers and generalize F04 so all non-`lint` provider rules are
  rejected as configurable lint IDs with provider-appropriate messages.
- **CLI shell preservation (F03, M2-D18/M2-D19):** no new CLI commands, flags,
  JSON schema versions, or SARIF structural changes; existing Analyzer/Formatter
  interfaces and injectable hooks remain intact with internal context/scope-
  aware hooks for shipped defaults. Lint uses existing text/JSON/SARIF/filters/
  fail-on/exit semantics; `.rbs`/inline/type diagnostics go through the existing
  metadata registry (including adding `rbs` to the documented provider
  registry). `fmt` remains byte-preserving passthrough for valid `.rbs`/Ruby;
  malformed `.rbs` refuses with no writes/exit `1`; malformed inline annotations
  do not refuse Ruby formatting. LSP remains the M0 shell.
- **M1 parser/API boundary (M2-D14):** consume M1 AST/CST/comments/positions/
  diagnostics; local scope/binding/literal/declaration analysis is a new F15
  analysis pass over M1 AST/CST or additive helpers only (no M1 schema/golden/
  parser regressions). Interpolated/heredoc/percent/regexp content remains
  opaque per M1; inner expressions are not type-checked unless a future
  additive parser hook is explicitly approved.
- **Encoding/limits/performance/offline (F09/F11/F12, M2-D21):** shared UTF-8/
  BOM/CRLF/ranges; reuse M1 per-file safe limits/cancellation and deterministic/
  bounded diagnostics; define finite environment/checker limits/options with
  safe defaults documented after measurement, deterministic `rbs/limit-exceeded`
  on environment cap exceedance and unknown/no-error fallback on per-expression
  complexity guards; no wall-clock timeout/global state/incremental cache.
  Static-only pure Go, offline required CI, no new dependencies/cgo/WASM/network/
  execution/SDK/Ruby.
- **Profile/signature selection (F07/F14):** environment uses the F07-selected
  bundled profile ID and F14 embedded metadata/signature packs/joins for that
  profile (availability/available-only checking; uncertain/absent unknown).
  Consumers use resolved profile/version-sensitive context rather than ad-hoc
  version parsing; non-exact/fallback profiles use the selected bundled
  profile’s available signatures conservatively and do not claim unavailable-API
  lint; unknown/missing profile packs fail clearly without invented signatures.
- **Fixture/false-positive gate (M2-D20):** create an original MIT synthetic
  multi-file DragonRuby/RBS/Ruby corpus plus negative/unknown/recovery fixtures;
  import only minimal per-file verified-permissive upstream excerpts with
  attribution; no SDK samples/assets/copies; accepted corpus must produce zero
  type diagnostics when enabled.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Type model package | Dedicated pure-Go internal type model (e.g. `internal/rbstypes`): RBS type representations, nominal/interface/alias/generic/singleton/literal/union/intersection/optional/tuple/record/proc/self/instance/class/untyped/void/top/bot/boolish/generic variable types, conservative compatibility/subtyping rules, alias/use expansion/cycle guards, type renderer/sanitization, immutable values |
| Immutable environment builder | `internal/typecheck` scope input model + environment builder consuming F06 inventory/F04 RBS discovery/F13 parse/extract/M1 Ruby declarations/F14 packs; layer merge/precedence/order-independence/reopening/use/alias/conflict handling; environment snapshot APIs/coverage/diagnostics; no cache/global state |
| Conservative checker | Local scope/binding analysis, method/block inference/checking engine over M1 AST with F13/F14 signatures; provable incompatibility checks for arguments/assignments/returns/blocks; explicit inference/checking matrix implementation; unknown/dynamic fallthroughs; diagnostic spans/messages/dedup; no fixes |
| Diagnostics + metadata rules | F15 provider-`rbs` environment catalog entries (`rbs/unknown-name`, `rbs/duplicate-declaration`, `rbs/conflicting-declaration`) and provider-`types` catalog (`types/argument-type-mismatch`, `types/return-type-mismatch`, `types/assignment-type-mismatch`, `types/block-type-mismatch`), descriptors/metadata overlay/pack/coverage updates, F04 non-configurable generalization, provider registry/docs updates |
| CLI analyzer/formatter integration | Context/scope/profile-aware shipped default analyzer wiring for `.rb`/`.rbs`, inline extraction, env build/type checking gated by `[rbs] type-diagnostics`, severity mapping, filters/exit/summary/JSON/SARIF unchanged shapes, injectable hooks preserved; `.rbs` passthrough/refusal and Ruby inline-non-refusal formatter wiring |
| Fixtures/corpus/expectations | `testdata/fixtures/f15/` synthetic MIT representative multi-file game/RBS/inline corpus, negative fixtures per type/env code, unknown/dynamic/no-false-positive fixtures, malformed recovery/directive/encoding/BOM/CRLF/available-absent-uncertain cases; flat manifest + manifested JSON expectations/coverage; curated verified-permissive excerpts + NOTICE |
| Goldens/fuzz/benchmarks | CLI JSON/SARIF/text goldens for rbs/types/severity/filters; environment/checker determinism/serialization where useful; `FuzzTypeCheck` (or equivalent) seeds/invariants; benchmarks for environment build/type-check/combined lint with baselines under existing policy and DESIGN §1.8 150 ms verification |
| Documentation/traceability | `docs/rbs.md` type model/env/checking/matrix/API/limits/CLI integration; updates `docs/cli.md`, `docs/config.md`, `docs/diagnostics.md`, `docs/metadata.md`, `docs/parser.md`/`docs/inline-rbs-v1.md` links, `docs/research/f15`; M2 D/R-ID traceability, evidence/sign-off/runbooks |

## 4. Functional requirements

### F15-R1 Scope, ownership boundary, and package layering

- F15 owns: type model/compatibility/type rendering, scope environment
  construction/merge/precedence/aliases/conflicts/coverage, local semantic
  analysis/inference/checker, F15 environment `rbs` and `types` diagnostics/
  metadata rules/severity mapping, CLI analyzer/formatter integration for
  `.rbs`/inline/type checking, representative corpus/fuzz/golden/benchmark
  gates, M2 traceability/sign-off docs.
- F15 does **not** own: RBS parser/tree/AST/inline dialect/extraction (F13);
  core profile extraction/signature packs/metadata joins/typed `rbs` metadata
  mechanics (F14/F05); lint rules including unavailable-API/missing-API/
  duplicate-definition/unused-local (F27); formatter transformations/fixes;
  LSP features; semantic symbol/load-graph resolution/incremental caching;
  config parsing/discovery/F06/F07 resolution.
- Package direction: F15 internal packages depend on M1 parser/syntax/diag/
  encoding, F13 RBS/inline models, F14 read-only profile/signature/join loaders,
  F04 effective config/F06 scope inventory/F07 resolved engine interfaces via
  injected data/APIs; CLI default wiring lives in shipped default analyzer/
  formatter adapters without exporting internal checker dependencies to public
  consumers; no globals/caches, checker/parser do not import CLI UI packages.
  Exact internal package names/struct fields are reviewed in implementation PRs
  and documented; M0/M1 public interfaces remain compatible.
- **Acceptance:** boundary/API tests prove F13/F14/F04/F06/F07 consumption and
  no duplicated RBS parsing/signature curation/profile discovery; no lint rules/
  formatter transformations/LSP features/new CLI commands/dependencies; M1
  conformance/golden/parity gates preserved.

### F15-R2 Type model, compatibility, aliases/use, and rendering

- Define an immutable pure-Go type model covering RBS 4.4.1 types used by
  signatures and inference: class/interface nominal instances with type
  arguments, singleton types, alias instances/expanded aliases, type variables/
  generics with variance/bounds/defaults as resolved from declarations, literal
  types (string/symbol/integer/boolean), unions/intersections/optionals/tuples/
  records/proc/block types with self binding, contextual
  `self`/`instance`/`class`/`void`/`untyped`/`top`/`bot`/`bool`/`boolish`/`nil`,
  method types/overloads/parameter kinds (required/optional/rest/keyword/
  keyword-rest/block). Types are immutable/value-safe, deterministic to compare/
  render, and never represent unknown as an error.
- Define conservative compatibility rules aligned with M2-D16 (only provable
  incompatibilities): define explicit handling in implementation docs/tests for
  `untyped`/unknown (compatible with all/produces unknown), `top` (all values
  assignable), `bot` (assignable to all), `void` (no value/return checking),
  `nil`/optional unions, literal-to-base compatibility, nominal subclass/
  superclass/included-module assignment when ancestry is resolved, generic
  arguments (invariant/variance per declaration; unresolved/unbound type
  variables are unknown/compatible rather than errors), unions (actual union
  compatible only when every member is compatible with the expected type;
  expected union compatible when actual is compatible with at least one
  member), intersections (expected intersection requires compatibility with
  every member; an actual intersection is compatible when a known member is
  compatible; otherwise unknown where inputs are unresolved), aliases (expand
  deterministically with cycle guards), tuples/
  records (checked only when structurally known; otherwise unknown-compatible),
  and proc/method/overload matching (conservative; unknown/ambiguous overloads
  never report mismatch). If ancestry, type arguments, variance, or any
  compatibility input is unknown/unresolved, compatibility returns unknown/
  compatible; diagnostic only when both expected and actual are fully known and
  provably incompatible.
- Alias/`use`/namespace/type-variable resolution produces canonical type
  references/errors for F15-R3; preserve original source spelling/spans for
  diagnostics; type rendering truncates/sanitizes deterministically and includes
  expected/actual type descriptions without source dumps/secrets. Cycle guards
  bound alias/type recursion and terminate deterministically (recursive aliases
  reported through `rbs` conflict/unknown handling, never infinite recursion).
- **Acceptance:** property/table tests cover every type kind/compatibility pair
  above, unknown/untyped dominance, union/intersection/optional/alias/generic
  variance/cycles, immutable comparison/render determinism, malformed/deep
  types bounded, no panics; no type error when either side unknown.

### F15-R3 Immutable per-scope type environment construction and merging

- Build one immutable `Environment` per game/config scope per invocation from:
  - **F06 inventory/config scope:** canonical FileIDs/sorted deterministic order,
    all discovered supported `.rb` files in scope (all files under game/config
    scope per F06 excludes/includes/gitignore/symlink rules, not only CLI
    targets) and project `.rbs` files discovered by F04’s conventional
    `sig/**/*.rbs` plus configured `[rbs] paths` resolved against the config
    scope root/deduped/symlink-safe; non-UTF-8/invalid files emit shared syntax
    diagnostic and contribute no unreliable declarations; `.rbc`/binary/unsupported
    files are not parsed as Ruby/RBS source; source path/hash/role/profile/scope
    provenance recorded;
  - **F14 bundles:** embedded metadata `rbs`/core-profile availability/
    signature packs/joins for the F07-selected profile ID, layers `core` and
    `dragonruby`; only `available` declarations participate; `absent`/`uncertain`
    entries remain profile knowledge/unknown (no guessed declarations/type
    errors); include packs only for matching profile/release, fail clearly if
    required profile data/pack is missing/corrupt/incompatible;
  - **project `.rbs` layer:** parse with F13 parser; include declarations outside
    error regions; preserve declaration/member source file/span provenance;
  - **inline layer:** run F13 inline extraction over M1 Ruby parse results for
    all in-scope `.rb` files unless file directive disables extraction; include
    extracted declarations/annotations/feature tags with spans; conditional
    Data/Struct declarations included only when resolved profile marks the
    feature `available` (otherwise parsed/preserved but not semantically added,
    no fabricated errors);
  - **syntactic Ruby declarations:** project class/module/def/singleton/
    `class << self`/alias/`attr_*`/include/extend/prepend/alias_method calls
    where statically recognizable from M1 AST (no execution/eval); unannotated
    methods/attributes provide `untyped`/unknown fallback declarations so method
    ownership/inheritance can resolve; dynamic/define_method/metaprogrammed
    definitions remain unknown; inline annotations take precedence over
    syntactic fallback within the inline layer.
- Deterministic order-independent merge:
  - merging sorted by canonical entity identity, not file traversal order;
    class/module reopenings aggregate members/constants/mixins/inheritance;
    class/module kind/generic arity/type-parameter variance-bounds-defaults/
    superclass/module-self incompatible or duplicate type alias/interface/
    constant differing definitions in the same layer produce
    `rbs/conflicting-declaration`/`rbs/duplicate-declaration` diagnostics;
  - method declarations aggregate explicit RBS overloads per RBS semantics;
    identical duplicates deduped deterministically; explicit conflicting
    signatures within the same layer produce diagnostics and make the ambiguous
    method unknown/conservative unless safely representable as overloads;
    multiple unannotated Ruby definitions remain untyped/no M2 duplicate-method
    diagnostic (F27 rule); module_function/visibility/alias/override/inherits
    effects from F13 annotation model applied deterministically;
  - `use` directives resolve within their declaration/file scopes with wildcards/
    aliases; ambiguous/conflicting aliases or unresolved referenced names produce
    `rbs` diagnostics; `unknown-name` diagnostics for unresolved type/class/
    module/interface/alias/type-variable references in RBS/inline annotations/
    declarations (after layer precedence/`use` resolution); resolution never
    guesses CRuby/absent types; cascade suppression avoids duplicate errors for
    a failed union/member alias;
  - layer precedence: within same layer conflicts diagnose; cross-layer user
    override bundled layers silently per M2-D15; project `.rbs` overrides core/
    DragonRuby layers; inline overrides project `.rbs`; unsupported/ambiguous
    declarations mark affected entities unknown without false-positive checking;
  - environment coverage records counts by layer/kind/source, unresolved/
    unavailable items, merge diagnostics, profile/pack hashes/fingerprint;
    snapshot immutable/read-only/concurrent-reader safe.
- Resource/limitation behavior: reuse M1 per-file limits for every `.rb`/`.rbs`
  parse/inline extraction; define finite internal options/defaults for
  environment file count/total bytes/declaration count/merge depth (locked in
  implementation docs after measurement, per-call/no config keys in M2 unless
  user-approved); cap exceedance returns a deterministic partial environment
  with `rbs/limit-exceeded` (provider `rbs`) and no silent truncation/false
  errors; context cancellation checked in loops returns context error promptly;
  no persistent/incremental/filesystem cache, no wall-clock timeout; environment
  building is pure/deterministic except reading supplied source bytes/pack data.
- **Acceptance:** synthetic fixtures/tests cover precedence/layer override/
  reopenings/mixins/generics/use/aliases/conflicts/unknown-name/Data-Struct
  gating/Ruby syntactic declarations/partial parse exclusion/deterministic
  order independence/file ordering changes/single env per scope/no cache/cancel/
  limits/immutability/race; diagnostics deterministic/ranges/provenance.

### F15-R4 Local scope analysis and conservative inference/checking matrix

- Implement a local semantic analysis pass over M1 AST/CST for each Ruby method/
  block/top-level executable context in `Environment` declarations: assign
  scopes/bindings, symbol/local ownership, declaration context (class/module/
  singleton/method/block), method argument bindings, constants/ivars, and
  literal/expression classification. No load graph/interprocedural/whole-program
  inference; no execution/evaluation of arbitrary Ruby; dynamic/metaprogramming
  unknown.
- Implement checking for method bodies/declarations whose effective signature is
  known from F13/F14 environment (inline/project/RBS/core/DragonRuby available
  layers). Report only provable incompatibilities using F15-R2 compatibility:
  argument mismatches at call sites, assignment mismatches, return mismatches,
  block/yield mismatches per catalog in R5. Unknown/untyped/void/dynamic/error
  values never produce diagnostics; skip checks when expected/actual parameters/
  overload resolution or spans are ambiguous. No diagnostics for unannotated
  Ruby methods (untyped fallback) except checking their known nested annotated
  target? If body method untyped, infer locals maybe for nested annotations? Do
  not emit return mismatch without declared return type; argument checks inside
  untyped method body can still check calls to known methods based on inferred
  local values? Conservative: yes local inference can check known callee
  arguments even in untyped methods, but only if actual known; no method return
  check. State matrix.
- **Inference/checking matrix (mandatory explicit contract):**

| Construct | Conservative inferred/actual type | Checks / unknown fallback |
|---|---|---|
| Integer/float/symbol/string/character literals | `Integer`/`Float`/`Symbol`/`String` (character as `String`) when profile declares class; else unknown | Check against expected context; unknown if literal/class unavailable; no literal-type narrowing required |
| `true`/`false`/`nil` | `bool`/`TrueClass`/`FalseClass`/`nil` per available core; `nil` exact nil | Check nil/optional/union compatibility; boolean truthiness never error |
| Plain/interpolated strings, heredocs, percent string/regexp/word literals | String-like forms `String`; `%w`/`%W` known string arrays `Array[String]` if available else unknown; regexp `Regexp` if available else unknown; inner interpolation/content not parsed/type-checked | Never inspect inner expression types; unknown when form/container unavailable; check container/expected only if known |
| Arrays/hashes/ranges without explicit type arguments | `Array[untyped]`/`Hash[untyped, untyped]`/`Range[untyped]` when classes available else unknown | Element/key/value inference only when expected context/known literal elements and conservative; otherwise untyped/unknown; no false errors on heterogeneous arrays |
| Local variables | Infer assignment RHS known types; join branch/loop assignments into union/unknown; no use-before-assignment type; loops fixed-point widen conservatively (include nil/unknown if may be uninitialized) | Check assignment only when declared/expected type known (inline/RBS local annotations if supported by F13 spec); otherwise widen; unknown if any cycle/ambiguous join |
| Method parameters/splat/keyword/block params | Types from resolved signature; missing/unannotated params `untyped`; default values not used to narrow required type | Check call arguments against known expected params; skip splat/double-splat/forwarded/unknown args; block params check only against known block signature |
| Known receiver/method calls and operators | Resolve receiver type + method/overload in environment; return type of uniquely matched/known signature; operators lowered to method calls when signature exists; `&.` includes nil/unknown | Check positional/keyword arguments if all known and no splat/double-splat/ambiguous hash; overloads: report only if actual incompatible with every known overload; any match/unknown overload -> no error; unknown receiver/method/return -> unknown |
| `self`/`instance`/`class`/current class context | Current class instance/singleton/module context when resolved; mixins/superclasses from environment | Check signatures using resolved self/instance/class; unknown if context unresolved |
| Blocks/lambdas/yield | Block params from expected proc/block signature else `untyped`; lambda params from explicit signature/inferred when reliable; block return inferred/checked against expected block return when known; `yield` args/return against expected block | No diagnostic on block arity/params when expected block untyped/unknown; no strict Proc arity assumptions; unknown when block passed dynamically/`&blk` |
| Returns/method body | Annotated method return type expected; explicit `return` expressions and final body expression actual type; void accepts/no check; unannotated methods return untyped/no check | Report return mismatch only when expected known non-void and actual fully known incompatible; rescue/ensure/control-flow joins union/unknown; explicit `return` spans |
| Assignments (locals/ivars/constants/globals) | Inferred RHS for locals; ivar/constant/global declared types resolved from RBS/inline/project layers; undeclared ivar/constant unknown | Check RHS against declared expected for ivar/constant annotated/global if declared; unknown when unresolved; constants literal inference metadata only when safely known |
| Conditionals/case/loops/rescue/ensure/control flow | Condition truthiness accepts any type (no boolean requirement); branch joins known union/unknown; case no exhaustiveness; loop result conservative union/nil/unknown fixed point; rescue/ensure branch joins unknown as needed | No unreachable-code/exhaustiveness/condition-type errors; return checks use conservative join; `break`/`next`/`redo`/`retry` unknown/no errors |
| Generics/type variables | Substitute type arguments from resolved signature/declaration; unbound/unresolved type vars unknown; variance/bounds resolved by F15-R2/F15-R3 | Check only when substitution fully known; no generic constraint solving/whole-program inference; wrong notation/arity in RBS types surfaced as `rbs` diagnostics, not `types` false positives |
| Aliases/`use`/unions/intersections/optionals | Resolve/expand aliases/use/namespace with cycle guard; optionals as union nil; unknown if unresolved | Use F15-R2 compatibility; check unions/optionals conservatively; unresolved alias/use yields `rbs` diagnostic and unknown compatibility |
| Inheritance/mixins/overrides | Resolve superclass/included/extended/prepended modules/signatures from environment; inline `inherits`/`override`/`module_function` effects | Check mismatches only with fully resolved ancestry; unresolved/mixin ambiguity -> unknown/no type error; no whole-program class hierarchy inference |
| Dynamic/metaprogramming calls | `send`/`public_send`/`method_missing`/`define_method`/`eval`/`instance_eval`/`class_eval`/`const_get`/`respond_to?`/reflection/splat-forwarding/unknown constants/ivars/globals/procs -> unknown/untyped | Never type-error on dynamic calls/unknown values; no metadata/inference guessing; dynamic definitions do not create typed methods |
| File/method/block boundaries | Local inference limited to declaration/block context; no cross-file interprocedural return inference; external signatures only from project/RBS/inline/profile | Unknown across boundaries unless declared; no whole-program inference/caching |

- Diagnostics emission: check sites attach to the narrowest expression/argument/
  return/assignment span with shared `diag.Range`; avoid cascading when subexpression
  unknown; deterministic sorted/deduped/capped per M1/F11 helpers; expected/
  actual rendered deterministically; no fixes/edits. Diagnostic codes/spans must
  correspond to the documented matrix; negative fixtures prove each; accepted
  corpus proves zero false positives.
- **Acceptance:** matrix conformance tests/fixtures for every row (positive/
  negative/unknown/dynamic/control-flow/generic/mixin/block/return/assignment/
  operator/interpolation/heredoc/percent/regexp); unknown dominance/no-false-
  positive corpus gate; deterministic diagnostics/race/perf/limits/cancel tests;
  no checker diagnostics for malformed or unknown input; no whole-program
  inference/cache.

### F15-R5 Diagnostics catalog, providers, metadata rules, config severity

- Provider `rbs` environment diagnostics (default severity `error`, fixed/non-
  configurable, provider `rbs`; added by F15 on top of F13 parser/inline codes):
  - `rbs/unknown-name` — unresolved type/class/module/interface/alias/type-
    variable/constant/mixin name in RBS/inline/project declarations after
    precedence/`use`/namespace resolution (with cascade suppression; messages
    identify name/context/range; no errors for unresolved Ruby runtime names
    that are treated as unknown values);
  - `rbs/duplicate-declaration` — duplicate non-overload declaration/entity/
    alias/`use`/type parameter/join conflict within the same layer where
    indistinguishable duplicates or duplicate declaration rules apply;
  - `rbs/conflicting-declaration` — incompatible same-layer declarations
    (kind mismatch, generic arity/params/superclass/module-self conflict,
    differing type alias/interface/constant definitions, ambiguous aliases/use,
    cycle where invalid) with deterministic entity/range mapping;
  - `rbs/limit-exceeded` (from F13/shared limits) for environment/file/declaration
    limits as applicable.
- Provider `types` diagnostics (default severity `error` metadata; emitted only
  when `[rbs] type-diagnostics` is `error|warning|info|hint`, then every
  `types/*` diagnostic gets that configured severity; code/span/message/
  provider unchanged):
  - `types/argument-type-mismatch` — known argument value incompatible with
    known expected parameter type across resolved call/method/operator/block
    argument sites;
  - `types/return-type-mismatch` — known method/block/operator return/body
    value incompatible with known expected return type (excluding void/
    untyped/unknown);
  - `types/assignment-type-mismatch` — known assignment RHS incompatible with
    known declared/inferred/expected local/ivar/constant/global type where
    checking applies;
  - `types/block-type-mismatch` — known block/yield argument/return/block proc
    type incompatibility when expected block signature is known.
  Messages include concise expected/actual types/site context, deterministic/
  sanitized; no duplicate diagnostics for same root cause (e.g., call argument
  and nested assignment); no fixes.
- Add all F15 `rbs/*` and `types/*` rules to F05 metadata overlay/pack/coverage/
  canonical hashes with title/summary/default severity/provider/provenance/
  reviewer; update `config.CatalogFromMetadata`/F04 validation so all non-`lint`
  provider rules (syntax/rbs/types/future) are rejected from `[lint.rules]`
  with provider-appropriate messages rather than hardcoded “syntax diagnostic”;
  update tests/docs/CLI provider registry (`rbs` added to documented providers;
  `types` already documented), SARIF metadata/help docs, `docs/metadata.md`,
  `docs/diagnostics.md`. `[rbs] type-diagnostics` controls emission/severity
  only; presets/none/inline `# @rbs`/`# zilant:disable` cannot disable/enable
  `rbs`/`types` diagnostics. CLI `--provider`/`--rule`/`--exclude-rule`/
  `--fail-on` filter/report/exit through existing F03 semantics; `--fix` never
  applies RBS/type fixes (no fixes emitted; non-Ruby/unfixable diagnostics
  remain).
- **Acceptance:** catalog/descriptor/metadata/registry tests; each code positive/
  negative fixtures, severity mapping all enum values/off, config rejection
  tests for rbs/types; CLI filters/provider/rules/SARIF/JSON/text goldens;
  directives/presets cannot suppress; no fixes emitted; errors/messages
  deterministic/sanitized/range-valid.

### F15-R6 CLI lint integration for `.rbs`, inline RBS, and type checking

- Extend the shipped default analyzer via internal context/scope/config/profile-
  aware hooks (preserving `Analyzer`/`AnalyzeContext`-style compatibility and
  injectable `RunOptions.Analyzer` overrides):
  - **`.rb` targets:** parse with M1 parser/profile as today; extract inline RBS
    annotations via F13 (default enabled unless `# rbs_inline: disabled`), report
    inline `rbs` diagnostics always independent of `type-diagnostics`; when
    `[rbs] type-diagnostics` is non-off, construct/obtain the immutable scope
    environment (F15-R3), report its `rbs` diagnostics, run conservative checker
    on the target file, map all `types/*` severities to configured level, and
    report via existing providers/filters/threshold/exit; when off, do not build
    the type environment or emit `types` diagnostics (but still parse/extract
    target inline `rbs`).
  - **`.rbs` targets:** parse with F13 provider `rbs` diagnostics always
    (independent of type-diagnostics); report them through existing output/
    filters/threshold/exit; `.rbs` files are not checked as Ruby bodies (no
    `types` from RBS declarations themselves); when type checking enabled,
    discovered project `.rbs` files participate in environment and diagnostics
    are deduped with target reports.
  - **Scope environment diagnostics:** when type checking is enabled for a
    target/scope, all in-scope discovered `.rbs`/`.rb` source files processed
    for environment contribute environment `rbs` diagnostics and type checks for
    targeted Ruby files; environment diagnostics are reported once per scope
    with canonical paths/unique dedupe, deterministic ordering, and included
    `files` summary counts as processed source files per F03 semantics (document
    update); no duplicate diagnostics between target and environment passes;
    filters apply uniformly after normalization.
  - **Multiple targets/scopes/profiles:** build/use one immutable environment per
    distinct game/config scope for the invocation (no persistent cache), honor
    F05/F06/F07 per-target scope/config/profile resolution, never leak env/
    diagnostics between roots; deterministic target/scope ordering; stdin uses
    virtual path/scope/config context per F03/F04/F06; cancellation stops
    cleanly per F03.
- Preserve F03 CLI behavior exactly for formats/rendering/filters/exit codes:
  providers `rbs`/`types` flow through text/JSON/SARIF with same schemas/fields/
  ordering/path/range rules; unknown provider/rule validation uses metadata
  registry (add `rbs`); no new flags/commands/schema versions; `--quiet`/
  `--verbose`/color semantics unchanged; no diagnostics as Go errors except
  fatal internal/config/IO/cancellation per F03; no fixes emitted for rbs/types;
  `--fix` behavior unchanged for other providers (RBS/type findings remain).
- Additive doctor/version reporting (read-only, no new flags/exit semantics):
  `doctor` reports bundled RBS inline dialect/profile summary (core profile ID/
  availability summary, embedded signature pack IDs/hashes/coverage) and
  effective per-scope `[rbs] paths`/`type-diagnostics` value/source in its human
  report; `version` retains existing fixed fields/order (metadata pack/profile
  summary already reflects bundled profiles) unless an explicitly documented
  additive F03-compatible field is added; update CLI docs/goldens.
- **Acceptance:** CLI integration tests/goldens for `.rb`/`.rbs`/mixed targets/
  scopes/stdin/JSON/SARIF/text/filters/severity levels/off/unknown provider/rules/
  exit codes/fail-on/quiet/verbose; injected Analyzer hooks still work; env
  diagnostics dedup/counting/profile isolation/cancellation; no writes/fixes;
  no SDK/network/Ruby.

### F15-R7 Formatter integration for `.rbs` and inline annotations

- Extend shipped default formatter via internal context/profile-aware hooks
  preserving M0/M1 Formatter/injectable behavior:
  - **`.rbs` targets:** run shared UTF-8 validation (`syntax/invalid-utf8`
    provider `syntax`) and F13 RBS parse; if invalid UTF-8, not `FullyParsed`, or
    any error-severity RBS diagnostic, refuse the whole file: diagnostics to
    stderr (text format per F03), no writes/partial output, exit `1` for
    filesystem/stdin/`--check`/`--diff`/`--check --diff`; valid `.rbs` files are
    byte-preserving passthrough (no transformation; preserve BOM/CRLF/trailing
    whitespace/no mtime churn when unchanged). Warning-only diagnostics (if any)
    do not refuse consistent with M1 contract.
  - **`.rb` targets:** existing M1 parse/refusal/passthrough behavior unchanged;
    do **not** run inline extraction/type checking for formatter refusal, and
    malformed inline annotations never refuse Ruby formatting; comments/bytes
    preserved verbatim. Valid annotations remain raw/preserved; no suppression
    of diagnostics elsewhere.
  - Formatter remains independent of config/filter/inline directives/type-
    diagnostics for refusal decisions; no RBS/type fixes; no new flags/commands.
- **Acceptance:** fmt tests/goldens for valid/malformed/unchanged `.rbs` in-place/
  stdin/check/diff/quiet/exit codes/BOM/CRLF/mtime, malformed inline Ruby still
  formats/passthrough, invalid UTF-8 refusal provider syntax, config/filter/
  directives independence, injectable hooks preserved; no writes on refusal.

### F15-R8 Representative corpus, fixtures, false-positive gate, and quality gates

- Create `testdata/fixtures/f15/` (plus any needed shared F13/F14 fixture links)
  with original MIT synthetic multi-file DragonRuby-style corpus: Ruby files +
  project `.rbs` (including `sig/**/*.rbs` and configured `paths` cases) + inline
  annotations; reopened classes/modules, mixins/`include`/`extend`/`prepend`,
  generics/type args/bounds/overloads, literals (including interpolation/
  heredoc/percent/regexp), locals/blocks/control flow/case/loops/rescue/returns,
  keyword/splat/block args, ivars/constants/aliases/`use`/`inherits`/`override`/
  visibility/`module_function`/`%a`/`@rbs!`/Data/Struct conditional cases,
  dynamic/metaprogramming/unknown calls, available/absent/uncertain core/
  DragonRuby APIs, malformed RBS/inline recovery cases, UTF-8 BOM/CRLF/encoding
  and invalid UTF-8 cases. Every file manifested; separate manifested JSON
  expectations/corpus metadata maps fixtures to feature tags/scopes/expected
  diagnostics (`accepted` zero types/rbs on valid corpus, `rejected` codes/
  ranges/severity/provider, unknown/no-diagnostic cases, off/default behavior)
  and coverage; curated upstream RBS/rbs-inline/mRuby excerpts only minimal
  verified-permissive with attribution/NOTICE; no SDK samples/assets/copies.
- False-positive gate: the accepted valid synthetic corpus must produce **zero**
  provider `types` diagnostics when type diagnostics are enabled at any severity
  and zero unintended `rbs` diagnostics; negative fixtures prove each enabled
  `types/*`/environment `rbs/*` diagnostic with exact code/severity/range/
  provider; unknown/dynamic/Data-Struct-unavailable/absent-uncertain fixtures
  must produce no type errors; malformed RBS/inline recovery must stay bounded/
  deterministic; all existing M1/M2 fixture/manifest/license/policy gates pass.
- Goldens/tests: generated deterministic CLI text/JSON/SARIF goldens (existing
  format/update mechanism) for rbs/types diagnostics, severity mapping/filter/
  exit/off/unknown etc.; environment/checker unit/integration tests across all
  layers/scopes/profiles/limits/recovery/cancellation/concurrency; serializer/
  golden only for stable public/internal diagnostics/output (avoid brittle
  internal AST dumps); cross-platform parity/race tests; no new PR OS jobs.
- Fuzz: add `FuzzTypeCheck` (or equivalent discovered by existing fuzz-smoke)
  driving M1 parser+RBS/inline/environment/checker on arbitrary small sources;
  invariants: no panic/hang, bounded deterministic diagnostics sorted/deduped
  with valid ranges/catalog codes/providers, unknown/dynamic never produces
  type errors, malformed RBS/inline bounded/cascade-suppressed, cancellation/
  limits graceful, no mutable global state/cache; seeds from corpus/fixtures/
  malformed/dynamic/encoding/deep cases; normal seed runs all platforms +
  existing 5s fuzz-smoke includes target (no new job/network/SDK/Ruby).
- Benchmarks/performance:
  - deterministic synthetic benchmarks for environment build (project `.rbs`+
    inline+Ruby corpus), conservative type check on representative 1,000-line
    Ruby + project RBS/inline files, multi-file environment/incremental-free
    repeated invocation, and combined `lint` path with type diagnostics enabled;
    `ReportAllocs`; record baselines in existing `benchmarks/baselines.json`
    policy (≥5 samples, 20% ns/bytes/allocs gate; same Linux amd64 runner/Go;
    provisional→stable); no wall-clock unit assertions.
  - verify DESIGN §1.8 ~1,000-line lint/format target on the established
    benchmark environment: combined lint with RBS/inline/type diagnostics must
    meet the <150 ms budget or be escalated for explicit decision/requirement
    update before M2 sign-off; document measured results/allocation behavior,
    linear scaling/no quadratic merge/scan, bounded memory.
- **Acceptance:** fixtures/manifests/expectations/coverage/licensing/NOTICE
  validated offline; accepted corpus zero false positives; negative fixtures
  exact; goldens deterministic/updateable; fuzz seeds/invariants; benchmarks/
  baselines/150 ms validation; cross-platform/race/offline/no-dependency policy
  gates pass.

### F15-R9 Documentation, traceability, and Milestone 2 sign-off support

- Document in `docs/rbs.md` (or dedicated type/rbs docs): F14 profile/signature
  availability loading, layering/precedence/merge semantics, immutable
  environment API/scope inputs/limits/coverage, type model/compatibility rules,
  explicit inference/checking matrix and diagnostic conditions, unknown/dynamic
  fallthroughs, provider `rbs`/`types` catalogs/severity/config/filter boundary,
  CLI lint/fmt `.rbs`/inline/type behavior, fixtures/corpus/goldens/fuzz/
  benchmarks, and consumer examples for future LSP/lint rules.
- Update `docs/cli.md` (providers including `rbs`, `.rbs`/inline/type lint/fmt
  behavior, analyzer/formatter defaults, files summary/environment diagnostics),
  `docs/config.md` (`[rbs] type-diagnostics`/paths behavior, non-configurable
  rules), `docs/diagnostics.md` (rbs/types catalogs/ranges/providers/filters/
  suppression), `docs/metadata.md`/`docs/metadata-coverage.json` (new rules/
  counts), `docs/parser.md`/`docs/inline-rbs-v1.md` cross-links, `docs/rbs.md`,
  `docs/contributing.md` maintainer/benchmark/corpus refresh, `docs/ci.md`
  offline gates, `docs/DESIGN.md`/requirements if accepted decisions refine
  wording, and `docs/research/f15/` facts/pins (including implementation-time
  measured limits/baseline provenance).
- Produce M2 traceability analogous to `docs/requirements/milestone-1-traceability.md`
  (new M2 traceability/sign-off artifact or section) mapping M2-D1–M2-D22/F13–
  F15 requirement IDs to implementation files/tests/fixtures/gates/docs,
  recording review-loop rounds/fixes, acceptance evidence, false-positive corpus
  results, benchmark/baseline evidence, no SDK/upstream contamination checks,
  and user sign-off before declaring Milestone 2 complete. Keep
  `milestone-2-decisions.md`/F13–F15 docs synchronized; no unrecorded decision
  drift.
- **Acceptance:** docs/links/runbooks/traceability complete and reviewed; M2
  sign-off checklist/evidence complete; all F13–F15 offline gates pass; no
  stale M1 docs/contracts (M1 gates remain green); user sign-off recorded.

## 5. Non-functional requirements

- **Determinism/offline:** environment construction/merge/checker/diagnostics/
  JSON/SARIF/goldens/reports identical across invocations/platforms; sorted
  canonical paths/declarations; no map-order/host paths/timestamps/locale;
  required tests/CI offline without SDK/Ruby/network/secrets; no runtime disk
  reads for metadata/packs.
- **Correctness/conservatism:** no false-positive type diagnostics on accepted
  corpus; unknown/untyped/dynamic dominance; exact catalog codes/ranges/
  providers/severity mapping; provenance/coverage truthful; no fabricated
  signatures/availability; no parser/checker panics/hangs on fuzz/malformed
  input; lossless M1 behavior preserved.
- **Immutability/thread safety:** Environment/types/signature views/results
  immutable/read-only/concurrent-reader safe; no global mutable state/persistent
  cache; per-call scope/options; cancellation prompt; no cross-root leakage.
- **Performance/memory:** bounded linear environment merge/check/scan, no
  quadratic scans/merge/indexing; safe limits cap files/bytes/declarations/
  depth; allocations/benchmarks tracked; DESIGN §1.8 1,000-line lint budget
  validated; no incremental cache complexity in M2.
- **Security/compliance:** static-only pure Go; no arbitrary code evaluation/
  execution/shell/SDK/Ruby/Prism/network; trusted/untrusted source treated as
  data; no SDK content/SDK samples/upstream wholesale; fixture/license/NOTICE
  provenance maintained; no new dependencies/cgo/WASM/vendoring.

## 6. Dependencies and interfaces

- **F01:** RBS/type/core profile/load/encoding fixture/licensing decisions;
  research authorization boundaries.
- **F02:** pure-Go/no-dependency/build/CI/policy/fixture/fuzz/benchmark/
  licensing contracts; maintainer tooling conventions.
- **F03:** CLI lint/fmt flags/targets/stdin/formats/JSON/SARIF/filters/fail-on/
  exit/refusal/provider registry contracts; F15 wires shipped default analyzer/
  formatter while preserving M0/M1 interfaces/hooks and adding `rbs` provider.
- **F04:** strict config `[rbs] paths`/`type-diagnostics` severity enum/default
  off; non-configurable rule diagnostics generalization; effective config scope
  roots/F06 pattern resolution; config validation error behavior unchanged.
- **F05:** metadata schema/registry/rules/coverage/canonical pack generator;
  F15 adds environment rbs/types rule entries/pack updates and consumes F14 typed
  `rbs` metadata; no YAML/runtime external metadata.
- **F06:** canonical FileIDs/workspace/game-root/config-scope inventory/excludes/
  patterns/symlink rules; F15 builds env from F06 inventory and F04 RBS paths.
- **F07:** `ResolvedEngine` profile ID/match/version-sensitive/tier/source;
  F15 selects F14 packs/profile availability based on it; no ad-hoc version
  parsing/engine discovery.
- **F08–F12:** M1 language profile/parser/AST/CST/comments/encoding/positions/
  diagnostics/limits/recovery/refusal/golden/fuzz/benchmark/consumer-contract
  infrastructure and corpus; F15 consumes M1 Ruby parse results and preserves
  all M1 gates.
- **F13:** RBS parser/declaration/type/method-type models, fragment parsing/
  spans, inline extraction/result/annotations/feature tags, `rbs` parser/inline
  diagnostics/provider metadata; F15 consumes directly, no parallel parser.
- **F14:** typed `rbs` metadata/core-profile availability/signature packs/joins
  embedded read APIs; F15 loads available-only signatures per profile and
  produces type checks; F14 owns curation/extraction/generation, F15 owns
  analysis semantics.
- **F27+:** consumes F15 diagnostics/providers/environment APIs for future lint
  rules (e.g., unavailable-API/missing-API/duplicate-method) without duplicating
  env/type infrastructure; F15 does not implement F27 rules.
- **F20+:** future LSP consumes parser/RBS/type APIs/hooks; F15 keeps LSP shell
  and no LSP capabilities.
- **F15 does not preempt:** RBS parsing/inline dialect (F13), signature packs/
  core profile/tooling (F14), F27 lint rules, formatter transformations, LSP
  features, load graph/semantic indexing/incremental caching, engine/workspace/
  config resolution.

## 7. Acceptance criteria

- Scope/boundaries/package layering implemented/tested; no F13/F14 duplication,
  no lint rules/formatter transforms/LSP/new CLI commands/flags/dependencies.
- Type model/compatibility/rendering implements all RBS type constructs/conservative
  unknown rules with property/table tests.
- Immutable per-scope environment builds from F06/F04/F13/F14/M1 inputs with
  layer precedence/order-independent reopening/`use`/aliases/conflicts/unknown-
  name/Data-Struct gating/partial parse/no cache/limits/cancel/race tests;
  environment diagnostics deterministic and deduped.
- Local scope/inference/checker implements explicit inference/checking matrix,
  provider `rbs`/`types` catalogs/ranges/messages/severity mapping, conservative
  unknown/dynamic behavior/provable-only checks; accepted corpus zero false
  positives; negative fixtures prove every code.
- CLI lint wiring handles `.rb`/`.rbs`/mixed/scope/stdin/providers/filters/
  formats/severity/off/exit/goldens preserving F03 schemas/interfaces; formatter
  wiring handles `.rbs` valid passthrough/malformed refusal/no-write/exit and
  Ruby inline-non-refusal preserving M1 behavior; config F04 non-configurable
  rules generalized; metadata rules/coverage updated.
- Fixtures/manifests/expectations/licensing/NOTICE/corpus/false-positive gate/
  goldens/fuzz seeds/invariants/benchmarks/baselines/150 ms validation/race/
  cross-platform/offline/policy checks pass.
- Documentation/traceability/M2 sign-off bundle complete; M1 gates remain green;
  user review/sign-off recorded before Milestone 2 is declared complete.

## 8. Out of scope

- RBS parser/schema/inline dialect/extraction (F13); `mruby-core-profile`/
  signature pack curation/generation/metadata joins (F14); lint rules including
  unavailable-API/missing-stdlib/duplicate-method/unused-local (F27); real
  formatter transformations/fixes/RBS formatting (M2 fmt is passthrough/refusal);
  LSP/completion/hover/signature help/go-to-definition/indexing; load graph/
  require resolution/reachability; persistent/incremental caches; whole-program/
  interprocedural type inference; Sorbet/Steep/RBS CLI compatibility or CRuby
  runtime type semantics; runtime SDK/engine/Ruby/Prism/network/execution; new
  commands/flags/JSON schema versions/new dependencies/cgo/WASM/vendoring; SDK/
  upstream content copying.

## 9. Resolved planning decisions applied

| Decision | Application in F15 |
|---|---|
| M2-D1/D2 | F15 is final sequential M2 requirement: type environment/checker/CLI/gates only; consumes F13/F14 artifacts. |
| M2-D3 | `docs/research/f15/` M1 parser gaps/baselines/planning facts drive env/checker/CLI/tests requirements. |
| M2-D7 | Provider `types` gated by `[rbs] type-diagnostics` severity mapping default off; provider `rbs` env diagnostics fixed; metadata rules/non-configurable F04 generalization; no fixes/suppression. |
| M2-D8/M2-D9 | Consumes F14 typed metadata/embedded packs; no runtime external disk/network metadata. |
| M2-D11/M2-D12 | Only `available` curated F14 signatures participate; absent/uncertain unknown; no fabricated/inferred signatures or unavailable-API lint. |
| M2-D14 | M1 parser/AST/comments/API additive-only consumption; local scope/literal/declaration analysis in F15; M1 gates preserved. |
| M2-D15 | One immutable per-scope environment from F06+F04 project `.rbs`+inline+syntactic Ruby; no cache; order-independent merge/use; precedence core<DragonRuby<project<inline; same-layer conflicts diagnosed. |
| M2-D16 | Conservative local inference only; provable incompatibilities with known expected/actual; unknown/dynamic/unannotated untyped; no type fixes. |
| M2-D17 | Explicit inference/checking matrix + accepted synthetic corpus zero false positives + negative fixtures + default off. |
| M2-D18 | CLI lint parses `.rbs`/inline, reports providers rbs/types through existing formats/filters/exits; no new commands/flags/schemas; LSP shell. |
| M2-D19 | Valid `.rbs`/Ruby fmt passthrough; malformed `.rbs` refuses/no writes/exit 1; malformed inline does not refuse Ruby; formatter independent of config/filters/directives. |
| M2-D20/M2-D21 | Synthetic MIT corpus + curated certified fixtures; deterministic goldens/fuzz `FuzzTypeCheck`/benchmarks/baselines/limits/offline/CI gates. |
| M2-D22 | Deterministic coverage/reports, M2 traceability/evidence/sign-off analogous to M1; docs kept synchronized. |

## 10. Review status

- **Approved by user:** 2026-12-31
- **Review decisions resolved:** 2026-12-31 (no additional F15 review questions
  raised; Milestone 2 planning decisions M2-D1–M2-D22 applied).
- **Status:** F15 detailed requirements approved; all review questions resolved
  and recorded. Milestone 2 detailed requirements (F13–F15) are complete and
  signed off; F15 implementation complete and merged (PR #8); final
  Milestone 2 implementation sign-off recorded 2027-01-01.
