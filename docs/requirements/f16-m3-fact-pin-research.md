# F16 — Milestone 3 Fact-Pin Research and Contract Inventory

- **Status:** Approved (user sign-off 2027-01-01; Milestone 3 planning decisions M3-D1–M3-D22 recorded in `docs/requirements/milestone-3-decisions.md`)
- **Milestone:** 3 — Headless analysis/formatting layer (fact-pin enabler; non-user-facing)
- **Type:** Enabler research addendum (source-cited fact sheets, metadata/provider contract inventory, gap register, source manifest; no shipped runtime logic)
- **Design references:** `docs/DESIGN.md` §§1.8, 2.1–2.8, 3.1, 3.6, 4.2–4.3, 5, 6, 7.6–7.7
- **Inputs:** M3 planning decisions M3-D1–M3-D22 (`docs/requirements/milestone-3-decisions.md`); approved F01–F15 requirements; `docs/research/f01/` (`00-summary.md`, `01`–`09`,
  `source-manifest.yaml`), `docs/research/f08/`, `docs/research/f13/`, `docs/research/f14/`, `docs/research/f15/`; committed metadata packs/overlays/coverage (`internal/metadata/`, `docs/metadata.md`,
  `docs/metadata-coverage.json`); M1/M2 parser, RBS, and type docs/code (`docs/parser.md`, `docs/rbs.md`, `docs/diagnostics.md`, `docs/inline-rbs-v1.md`); read-only local licensed SDK only where
  available and permitted; optional explicitly approved maintainer probes only.
- **Consumers:** F17 metadata contract curation and coverage, F18 file roles/static load graph, F19 workspace semantic index, F27–F28 lint engine/rules, F29–F31 formatters, F32 config provider, F33
  asset path provider, F34–F36 HLSL parser/analyzer/formatter; M3 decision log, traceability, and sign-off.

## 1. Purpose

Define the focused, timeboxed Milestone 3 **fact-pin research addendum** required by M3-D2 as the fact-pin baseline for dependent M3 implementation. F16 produces source-cited fact
sheets, a metadata/provider contract inventory and gap analysis, a consolidated gap register, and a source manifest under `docs/research/m3/`. The approved F17–F36 requirement documents remain the
baseline; F16 results are folded into them as reviewed amendments before dependent implementation.

F16 is an enabler only: it ships no runtime logic, parser, metadata pack, diagnostics, CLI behavior, formatter, or LSP behavior. It only resolves unresolved behavioral facts needed by F17–F19 and
F27–F36, reuses F01/F08/F13–F15 research, and records remaining unknowns as explicit gaps with conservative consumer behavior.

## 2. Locked inputs and constraints

- **Scope and timebox (M3-D2/M3-D3):** research only for unresolved facts that change M3 behavior: static `require`/`require_relative` load/search/extension rules; metadata contract inventory gaps for
  locked M3 rules/providers; HLSL/config/asset known unknowns affecting F32/F34–F36; and formatter edge-case facts. Do not reopen settled F01/F08/F13–F15 facts or expand into a general
  DragonRuby/mRuby/HLSL research program.
- **No shipped runtime logic:** F16 adds only research artifacts, source manifest/provenance, optional synthetic research examples, docs links, and allowed offline repository-tooling checks/tests
  validating manifest/citations/gap IDs/fixture/license boundaries (R1/R8). No new CLI command/flag/service, parser, metadata schema/pack change, diagnostics, rule/provider, formatter, or LSP behavior
  is delivered by F16.
- **Read-only inspection and no execution:** inspect files only. Do not execute project code, DragonRuby, engine binaries, compilers, DXC, shadercross, Ruby/mRuby, project/engine/reference test suites, or
  external tools without explicit maintainer approval recorded in the source manifest. F16's own offline repository-tooling checks/tests required by R1/R8 (and normal required CI checks) are exempt from
  this source-inspection restriction; required CI, tests, and shipped tooling never execute project/engine/SDK/DXC/Ruby or access the network/SDK.
- **Licensing/content boundary:** never copy, commit, cache, or embed SDK files, docs prose, samples, assets, binaries, EULA text, or license keys. Record only derived facts, original Zilant-authored
  summaries, statuses/confidence, and citation metadata (`$SDK/...` path/line or public URL + revision + access date). Fixture examples, if any, are original synthetic MIT content or minimal per-file
  verified-permissive excerpts with manifest attribution; no SDK excerpts.
- **Reuse and truthfulness:** cite and build on F01/F08/F13–F15 facts instead of duplicating them. Mark each fact/claim with an explicit status/confidence (e.g., `confirmed-source`, `observed`,
  `public-unverified`, `open`, `uncertain`, `denied`) and exact citations. Never present an open/unknown item as confirmed or fabricate arity/keys/enums/tiers/lifecycle/search rules.
- **No silent design drift:** if pinned evidence contradicts an accepted decision or DESIGN statement, record the conflict in the gap register with affected decision/requirement references; do not
  silently re-litigate or change approved F01–F15/M3 decisions inside a fact sheet.
- **Sequencing gate:** F16 implementation (the research artifacts plus fact fold-in) precedes F17–F19 and F27–F36 implementation. Facts that change a decision or requirement are folded into
  `docs/requirements/milestone-3-decisions.md` and the affected requirement document before any dependent implementation PR begins; F17–F36 must not cite uncaptured facts.
- **Optional probes:** only maintainer-controlled with explicit approval, on isolated temporary copies/synthetic snippets, never project code, CI, users, or release artifacts; record approval, scope,
  command/summary, result, and cleanup in the manifest; probe output is advisory and reconciled through reviewed fact sheets/overlays, never runtime authority.
- **Pure Go/offline/no new dependencies:** F16 artifacts are static docs/YAML/JSON research data plus optional tests/checks using existing repository tooling; no new
  runtime/services/dependencies/cgo/WASM/network.

## 3. Deliverables

Required artifacts live under `docs/research/m3/` (created by F16):

| Artifact | Contents |
|---|---|
| `load-graph-facts.md` | Source-cited static `require`/`require_relative` resolution facts: game-root vs containing-file bases, search paths/roots, extension appending and `.rb`/`.rbc` preference/collision behavior, require stack/current-file behavior, duplicate/reload/return semantics, path canonicalization/case/separators, out-of-root/absolute behavior, call-site evaluation/timing, boot/special/test file load timing, and which static call shapes are safely foldable vs unknown; explicit evidence status per fact |
| `metadata-contract-inventory.md` | Inventory/gap analysis of committed F05/F14 metadata (pack, overlays, coverage, joins, signature packs) against locked M3 rules/providers: callable contracts, closed hash/key schemas/enums/ranges, definitive tier availability, deprecated/removed lifecycle, mRuby availability/absence evidence, asset annotations (`confirmed`/`curated`/`partial`/`unverified`), HLSL/config facts; gap IDs, current status, required evidence/fields/overlays, consumer mapping, and silent/deferred recommendations where evidence is absent |
| `provider-facts.md` | Source-cited HLSL/config/asset known unknowns affecting F32/F33/F34–F36: toolchain/wrapper/stage/entry-point/preprocessor/include/uniform/texture/builtin verification statuses, config native-parser `ambiguous/verify` backlog and schema/tier gaps, asset-annotation candidate slots/path edge cases, and required conservative/silent behavior until evidence is promoted |
| `formatter-edge-cases.md` | Formatter edge-case facts/open questions affecting F29–F31/F36: comments/magic comments/inline RBS/`# zilant:` directives/heredocs/percent/regexp/interpolation/`__END__`/BOM/CRLF/final-newline/trailing whitespace; RBS declaration/type wrapping; HLSL directives/macros/comments/recovery; preservation/refusal and idempotence hazards, mapped to requirement topics (no normative style decisions; F29 owns the spec) |
| `gap-register.md` | Consolidated open/closed gap register with stable IDs, topic, evidence/status, affected consumer R-ID/decision, required fact/decision, owner feature, blocking classification, and closure/fold-in references; every entry has a consumer/owner and conservative behavior if unresolved |
| `source-manifest.yaml` | Deterministic schema-versioned source manifest (e.g., schema version 1): capture date/scope/branch/commit, source kind/SDK release/build/git SHA/tier where inspected, SDK file/directory SHA-256 provenance for cited files, public external source URLs/revisions/licenses/access dates, optional approved probe records with approval/date/command/result/cleanup/notes, and fixture provenance; no SDK content |

F16 may include a short `docs/research/m3/README.md` index, but the six artifacts above are the required contract; any optional examples are synthetic MIT or verified-permissive with manifest entries.
F16 may also add offline repository-tooling checks/tests validating manifest structure/citations/gap IDs/fixture/license boundaries as required by R1/R8; it ships no runtime logic.

## 4. Functional requirements

### F16-R1 Scope, non-shipped boundary, and sequencing gate

- F16 implements only the research/enabler artifacts above and fold-in support, plus offline repository-tooling checks/tests validating research manifest/citations/gap IDs/fixture/license boundaries
  as required by R2/R8. It does not add shipped runtime code, metadata schema/pack content, CLI/LSP behavior, diagnostics, rules/providers, formatters, or tests that depend on uncaptured facts.
- Embed a sequencing gate: F17–F19 and F27–F36 implementation PRs begin only after the relevant F16 fact sheets/gap rows are captured, reviewed, and folded into the decision log/requirement docs; a
  dependent PR must cite the folded decision/requirement/R-ID or explicitly record a deferred conservative behavior from `gap-register.md`.
- **Acceptance:** diff contains only allowed research/manifest/docs/traceability artifacts and offline repository-tooling checks/tests validating manifest/citations/gap IDs/fixture/license boundaries (and
  optional synthetic fixture manifest); no runtime/CLI/metadata pack changes; docs state the implementation ordering and fold-in prerequisite; review confirms no fact is claimed before capture.

### F16-R2 Source access, citations, manifest, licensing, and probe rules

- All facts carry precise citations: local SDK facts use `$SDK/...` paths with line ranges (and/or public source path/line for OSS material); public facts use URL + revision/tag/commit + access date.
  Citations identify what was actually inspected and must resolve in the pinned SDK/reference or recorded public revision.
- `source-manifest.yaml` records source identity/version/build provenance, SHA-256 hashes for inspected SDK-derived files/directories (SDK-relative paths, gitignored SDK never committed), public
  sources/licenses/access dates, and any approved probe metadata. SDK paths, docs, samples, assets, binaries, EULA text, and license keys are never copied into the repo or artifacts; fact sheets
  contain only derived facts/original summaries.
- Read-only/no-execution defaults: no engine/DXC/runtime/project execution and no network in required work. Optional probes require explicit recorded approval, isolated temp/synthetic inputs,
  sanitized results, and cleanup; never project code/CI/users/releases.
- Any committed examples are synthetic MIT or minimal verified-permissive excerpts with fixture manifest/license/attribution; no SDK-derived snippets beyond factual statements/citations.
- **Acceptance:** manifest validates/deterministically serializes offline; every fact-sheet item has a citation or explicit `open`/no-evidence marker; citation spot-checks pass against pinned sources;
  repo/content/license scans detect no forbidden SDK material/unmanifested fixture; no execution/network occurs in required checks.

### F16-R3 Static load-graph and require resolution fact sheet

- Produce `load-graph-facts.md` covering the exact facts F18 needs per M3-D9 and DESIGN §3.6/F01-LANG-10/11/F01-LAY-11..13: which syntactic call forms count as static `require`/`require_relative`
  calls (receiver/implicit/`Kernel`/delegation forms), resolution base for each (`require` vs `require_relative` and current-file/require stack behavior), search paths/roots/load-path presence,
  extension appending/suffix search/`.rb` vs `.rbc` preference/collisions, path/case/separator/dot-segment/out-of-root/absolute behavior, duplicate/reload and missing-target semantics, evaluation
  timing relative to conditionals/methods/blocks/loops, special-file/test auto-discovery/CLI test-argument load timing, and the exact range of literal/deterministic constant folding that is
  statically safe.
- For every fact, record evidence status/confidence, exact citations, what remains unknown, and the F18 behavior it pins (or why it must stay unknown/silent). Explicitly identify what can be proven
  boot-unconditional versus conditional-candidate vs unknown; never infer from generic CRuby load path semantics or sample usage alone.
- **Acceptance:** each F18 resolution/edge rule has a source-cited fact or an explicit open gap with conservative behavior; `search path/suffix/extension/load path` questions requested by M3-D9 are
  answered or explicitly recorded as unresolved with constraints; no unsupported speculation is presented as confirmed; fact sheet is sufficient for F18 fact-dependent details to be folded into the
  approved requirements without re-research.

### F16-R4 Metadata contract inventory and gap analysis

- Produce `metadata-contract-inventory.md` by inspecting the committed `dragonruby-7.25` pack/overlays/coverage/joins/signature packs against the locked M3 consumers (F27/F28 starter rules, F32/F33
  providers, F34–F36 HLSL, F18/F19 metadata joins). Inventory what already exists versus what F17 must add or curate for:
  - callable contracts (positional required/optional, rest, required/optional keyword keys, rest keyword, block, arity min/max, overloads/variants, defaults where documented) and status/confidence
    (`exact`/`curated`/`partial`/`unknown`);
  - named hash/options schemas and tuple/array primitive schemas with stable IDs/fields, required/optional, types/allowed values/enums/ranges, defaults, aliases/deprecated keys, and
    `additional_keys` (`allowed`/`forbidden`/`unknown`); closed enum/value domains;
  - definitive per-tier availability (`allowed`/`denied`/`uncertain`) and deprecated/removed lifecycle status with exact profile/version evidence;
  - mRuby `available`/`absent`/`uncertain` evidence needed to prove absent APIs for `mruby/missing-stdlib-api`;
  - asset-role annotations for F33 (fields, attachment shapes, status `confirmed`/`curated`/`partial`/`unverified`, gating consequences);
  - HLSL/config facts consumed by F32/F34–F36 with partial/unknown status preservation.
- For each gap record: stable gap ID, producer/consumer requirement/rule ID, current pack/overlay path/state, required evidence/source, proposed additive schema field/overlay location following
  F05/F14 patterns, target status/confidence, whether an implementation can emit now or must stay silent/deferred, and existing rule IDs/contract IDs that must be preserved (no breaking
  renames/removals). Include quantitative inventory/coverage snapshots reproducible from committed files.
- **Acceptance:** every locked M3 rule/provider has inventory rows naming exact existing data or missing evidence; existing contract/rule IDs catalogued for preservation; all 12 locked starter rules
  and M3 providers covered for contract/tier/lifecycle/availability/asset/HLSL/config inputs; no proposed breaking schema change; open rows link to `gap-register.md`.

### F16-R5 Provider fact sheet for config, assets, and HLSL

- Produce `provider-facts.md` collecting unresolved/config-asset-HLSL known unknowns affecting F32/F33/F34–F36 while preserving locked F01/DESIGN statuses: HLSL toolchain/shadercross/DXC fingerprint
  and wrapper/entry-point/include/stage/preprocessor/macro/condition/uniform/texture/builtin facts and evidence limits; config native-parser `ambiguous/verify` backlog, key/tier/schema coverage gaps,
  platform metadata boundaries, and safe conservative behavior; asset-annotation candidate contexts, resolver/overlay/case/separator/path edge cases, and which annotations are authoritative vs
  informational.
- Separate already-settled facts (cite existing F01/F05/F14 decisions) from genuinely open items; for each open item state affected consumer requirement/decision, evidence needed to promote status,
  and required silent/conservative behavior if unavailable. Do not promote `uncertain`/`unverified`/`observed` facts to confirmed without evidence.
- **Acceptance:** every HLSL/config/asset unknown affecting M3 has a gap ID, consumer mapping, evidence status, and conservative rule; settled F01 facts are referenced rather than relitigated; fact
  sheet is consistent with `docs/DESIGN.md` §§2.1/4.3 and F01/F05/F14 statuses; optional probe results, if any, are clearly advisory and sanitized.

### F16-R6 Formatter edge-case fact sheet

- Produce `formatter-edge-cases.md` enumerating syntax/comment/structure edge cases F29–F31/F36 must account for in the normative style specification and formatter implementations, citing existing
  M1/F13/F34/F01 facts where already decided and marking genuinely open style questions for F29 review: comment attachment/placement/moved-comment hazards; magic comments, inline RBS annotations, `# zilant:` directives and reason text preservation; heredocs/percent literals/regexps/interpolation strings; BOM/CRLF/LF/mixed line endings (applying M3-D6 locked auto behavior), missing final
  newline/trailing whitespace; `__END__` data sections; semicolons/empty constructs/multiline chains/calls/expressions; RBS declarations/types/method overloads/comments; HLSL preprocessor
  directives/macros/line continuations/comments/attribute and brace wrapping; malformed/recovery refusal boundaries and AST/semantic equivalence/idempotence hazards.
- For each edge case classify what the existing parser/RBS/HLSL model already preserves, what is an open style choice for F29, and what would require a parser/diagnostic fact or fixture; include
  original synthetic example snippets/expected properties where useful (not normative full style rules).
- **Acceptance:** every edge-case row maps to an F29/F30/F31/F36 requirement topic; locked M3-D6/M3-D7 decisions (line-ending/BOM/strict refusal/directive preservation/no DXC gate) are not
  contradicted; all open questions are in `gap-register.md` for style-spec resolution; examples are synthetic/verified permissive with provenance.

### F16-R7 Gap register, closure, fold-in, and decision synchronization

- Maintain `gap-register.md` as the single index of unresolved facts/risks from R3–R6 with stable IDs (`M3-GAP-NNN`), topic, evidence state, affected decisions/requirement IDs, owner feature,
  blocking-vs-deferred status, and resolution. A gap is closed only when the source fact is captured and the affected M3 decision/requirement/metadata-overlay plan is updated or the behavior is
  explicitly deferred/silent with a recorded rationale.
- Perform and record the fold-in step: update `docs/requirements/milestone-3-decisions.md` and affected requirement docs (including F18 exact search/extension rules, F17 additive schema/overlay
  fields, and F32–F36 conservative facts) with reviewed references before dependent implementation begins; note any approved requirement changes with reviewer/sign-off provenance and keep RESEARCH vs
  DECIDED status explicit.
- **Acceptance:** every gap has owner/consumer/resolution; no gap silently removed; fold-in checklist maps fact/gap → decision/requirement/metadata plan; dependency ordering enforced; unresolved gaps
  carry explicit conservative/silent behavior; review sign-off recorded.

### F16-R8 Reproducibility, checks, documentation, and sign-off support

- Record enough commands/method/citations in the fact sheets/manifest to reproduce source inspection (e.g., read-only file/line extraction, committed metadata inventory queries) without requiring
  SDK/proprietary content in public checks. Provide offline validation/check documentation for manifest structure/citations/gap ID uniqueness/unmanifested fixtures/forbidden SDK content using existing
  F02/F05 tooling or tests (no new shipped CLI command).
- Document `docs/research/m3/` artifacts and how F17–F36 consume them; update research/docs indexes and traceability as required by M3-D22 when F16 lands. No required CI job may require SDK, network,
  secrets, or execution.
- **Acceptance:** offline checks/tests validate manifest/citations/gap register and repository content/license boundaries; facts reproducible from pinned sources; docs links/ownership/sequencing
  clear; no SDK/network/execution in public CI; sign-off checklist recorded.

## 5. Dependencies and interfaces

- **F01/F02:** existing domain facts/decisions, fixture/licensing/provenance and CI/offline policy; F16 reuses F01 facts and F02 tooling conventions.
- **F03/F04/F05/F06/F07:** context for metadata/rules/config/workspace/profile consumers and current committed metadata pack/overlay/coverage contracts.
- **F08–F12/F13–F15:** M1 parser/comment/AST/limits, RBS/inline models, F14 core profile/signature packs/joins, and F15 type environment facts are reused and cited; F16 does not modify them.
- **F17–F19/F27–F36:** primary consumers of fact sheets/gap register; their implementation is blocked on the relevant F16 fold-in; they consume facts through updated decisions/requirements, not
  unrecorded research prose.
- **F16 does not preempt:** metadata curation/schema changes (F17), load graph implementation (F18), semantic index (F19), lint rules/engine (F27/F28), style specification/formatters (F29–F31/F36),
  config/asset/HLSL providers (F32–F36), LSP (M4), or any runtime behavior.

## 6. Acceptance criteria

- Scope/non-shipped boundary and sequencing/fold-in gate implemented and documented; only research/manifest/docs/traceability artifacts, allowed offline repository-tooling checks/tests validating manifest/citations/gap IDs/fixture/license boundaries, and optional synthetic manifest entries are added.
- All six required artifacts exist under `docs/research/m3/`: fact sheets for load graph, metadata contract inventory, provider facts, formatter edge cases, consolidated gap register, and
  deterministic source manifest.
- Every fact/claim has status/confidence and valid `$SDK/...` path/line or public URL+revision/access date citations; no unverifiable claims presented as confirmed; open/uncertain items explicit.
- Source access is read-only; no engine/DXC/runtime/project execution or network in required work; any optional probe has explicit recorded approval, isolated inputs, sanitized output, and cleanup; no
  SDK content copied/committed/embedded.
- Load-graph facts cover all M3-D9 resolution/search/extension/load-path and boot/conditional/unknown classification questions sufficiently for F18 fact-dependent details to be folded into approved
  requirements without re-research.
- Metadata inventory covers all locked M3 rules/providers and existing rule/contract ID preservation; additive schema/overlay recommendations reuse F05/F14 patterns; missing-evidence items have
  silent/deferred guidance.
- Provider facts preserve locked HLSL/config/asset statuses and list known unknowns with conservative behavior; formatter edge cases cover M3-D6/M3-D7 and map to F29–F31/F36 topics without asserting
  normative style prematurely.
- Gap register complete with owners/resolutions/conservative fallbacks; fold-in updates decision log/requirement docs with reviewed provenance before dependent implementation.
- Offline manifest/content/fixture/license checks pass; no SDK/network/execution in public CI; docs/traceability/sign-off support complete; user review/sign-off recorded.

## 7. Out of scope

- Implementing metadata fields/packs/overlays/generator changes (F17), file role/load graph/index/resolution code (F18/F19), lint rules/engine or diagnostics (F27/F28), formatters/style spec
  (F29–F31/F36), runtime config/asset/HLSL providers (F32–F36), or LSP features (M4 F20–F26).
- Making normative formatter style decisions (F29 owns `docs/formatter-style-spec.md`), changing accepted F01–F15/M3 decisions, inventing facts, or resolving every historical research gap unrelated to
  M3.
- Executing project code, DragonRuby, engine binaries, DXC/shadercross, Ruby/mRuby, or external tools without explicit approval; network/CI SDK access; copying SDK docs/samples/assets/binaries;
  adding dependencies/cgo/WASM; adding CLI commands/flags/config keys/JSON/SARIF schema changes.

## 8. Resolved planning decisions applied

| Decision | Application in F16 |
|---|---|
| M3-D1/D3 | F16 is the first sequential M3 enabler; no user-facing/runtime layer; its artifacts gate F17–F19/F27–F36 implementation. |
| M3-D2 | F16 is the focused, timeboxed fact-pin addendum with the four research domains, `docs/research/m3/` artifacts, citations, read-only/no-execution, no SDK copying, synthetic/verified-permissive examples only. |
| M3-D4 | Metadata inventory/gap analysis covers callable/hash/enum/tier/lifecycle/mRuby/asset/HLSL/config facts needed for F17 consumer-driven curation and silent-unknown policy. |
| M3-D6/D7 | Formatter and HLSL fact sheets support style-spec/HLSL sequencing without asserting normative style or DXC parity; M3-D6 line-ending/BOM/strict-refusal choices are inputs. |
| M3-D9 | `load-graph-facts.md` pins static load/search/extension/load-path facts and boot-unconditional/conditional/unknown boundaries before F18 implementation/fold-in. |
| M3-D14–D18 | Config/asset/HLSL/provider known unknowns and conservative statuses are inventoried for F32–F36; optional probes remain maintainer-only/approved/sanitized. |
| M3-D19 | Research/checks use existing stdlib/tooling, no new dependencies/cgo/WASM/vendoring; no runtime logic. |
| M3-D20/D21 | Sources/manifests deterministic and reproducible; additive compatibility; no invented facts or breaking metadata changes. |
| M3-D22 | Artifacts, provenance, fold-in, traceability, and docs synchronization support M3 sign-off. |

## 9. Review status

- **Approved by user:** 2027-01-01
- **Review decisions resolved:** 2027-01-01 (no additional F16 review questions raised; Milestone 3 planning decisions M3-D1–M3-D22 applied).
- **Status:** F16 detailed requirements approved; all review questions resolved and recorded. F16 fact-pin implementation is captured under `docs/research/m3/`, folded in (2027-01-01), code-review clean (PR #11 round 4), and user-signed-off 2027-01-01; dependent F17–F19/F27–F36 implementation has not started; evidence is tracked in `docs/requirements/milestone-3-traceability.md`.
- **Baseline/fold-in:** Approved requirements remain the implementation baseline; F16 fact-pin implementation records any fact-driven amendments before dependent implementation (M3-D2/M3-D3).
- **F16 fold-in (2027-01-01):** F16 research artifacts captured under `docs/research/m3/` on 2027-01-01: load-graph-facts.md, metadata-contract-inventory.md, provider-facts.md, formatter-edge-cases.md, gap-register.md (M3-GAP-001..039), source-manifest.yaml, README.md; offline policy check in internal/policy/f16_research.go; fold-in recorded in F18 and affected requirement docs; PR #11 code review clean (round 4), user implementation sign-off recorded 2027-01-01; implementation evidence tracked in `docs/requirements/milestone-3-traceability.md`.
