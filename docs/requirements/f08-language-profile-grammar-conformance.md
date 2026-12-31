# F08 — Language Profile, Grammar Reconstruction, and Conformance Corpus

- **Status:** Approved (user sign-off 2026-12-31; all review questions resolved;
  Milestone 1 planning decisions D1–D22 recorded in
  `docs/requirements/milestone-1-decisions.md`)
- **Milestone:** 1 — Language and parser foundation
- **Type:** Language profile/research foundation (versioned DragonRuby/mRuby
  grammar profile, maintainer-only patched-mRuby reconstruction/verification
  workflow, grammar-delta fact sheet/provenance, conformance corpus/expectations)
- **Design references:** `docs/DESIGN.md` §§1.5–1.8, 2.1–2.3, 2.6, 3.1–3.3,
  3.7–3.8, 7.6–7.7
- **Inputs:** Approved F01 domain research (`03-language-and-parser.md`,
  `09-fixtures-and-licensing.md`, `00-summary.md`), F02 build/CI/fixture policy,
  F03/F04/F05/F06/F07 contracts, and Milestone 1 planning decisions D1–D22
- **Consumers:** F09–F12 directly; F13–F15 (RBS/type/inline-RBS consumers),
  F20+ (LSP/indexing), F27–F36 (lint/formatter/HLSL/config), F05 metadata
  generator/registry/rule catalog, release/doctor profile metadata

## 1. Purpose

Define Zilant’s versioned DragonRuby/mRuby language-profile foundation and
authoritative conformance corpus: maintainer-only reconstruction of upstream
mruby `3.0.0` plus the ten DragonRuby patches into a derived grammar-delta fact
sheet/provenance manifest, an additive metadata `language` section per engine
profile, a committed offline conformance corpus with reviewable expectations and
provenance, and the coverage/verification workflow consumed by F09–F12.

F08 produces facts, profile data, corpus fixtures/expectations, and maintainer
verification tooling. It does **not** implement the lexer/parser/tree/recovery
runtime (F09–F11), RBS/type checking (F13–F15), load-graph/semantic indexing
(F18+), lint rules, formatter logic, or LSP capabilities. F08 never executes
DragonRuby, the SDK, project code, or the DragonRuby engine syntax checker; only
maintainer-only local builds of the upstream mruby reference parser are allowed
under the F01 policy.

## 2. Locked inputs and constraints

- **Scope decision (D1):** Milestone 1 is the F08–F12 parser/language
  foundation only. F08 owns profile facts, grammar reconstruction/provenance,
  conformance corpus policy, and profile-language facts/hooks exposed to parser
  consumers; runtime parser/lexer implementation belongs to F09–F11.
- **F01 grammar/oracle policy (F01-LANG-15..21):** reference is upstream
  `mruby/mruby` `3.0.0` at a pinned commit plus SDK patches
  `dragonruby-mruby-1..10` in order; reconstruct in a development-only workspace
  outside the committed checkout; record patch/archive hashes/provenance; commit
  derived facts/fixtures, never SDK patches/reference source/binaries unless
  licensing is confirmed; the DragonRuby engine syntax checker (`@ffi_mrb.parse`)
  is never a CI/conformance authority or required oracle; Prism is reference
  architecture/shared-syntax cross-check only, never authority where mRuby
  differs; no SDK/network/display dependency in required CI; no project/SDK code
  execution.
- **Source text/encoding policy (F01-LANG-22..24, D17):** all analyzed text is
  UTF-8/US-ASCII; optional leading UTF-8 BOM accepted/position-accounted/
  preserved/never added; LF/CRLF handled losslessly; invalid UTF-8 produces a
  targeted diagnostic and formatter refusal; no encoding switching in v1;
  first-two-line magic encoding comments recognized/preserved with non-UTF-8
  declarations diagnosed as warnings.
- **Metadata schema evolution (D7, F05-R2):** profile facts live in an additive
  `language` section of metadata pack schema version 1 (`metadataSchemaVersion`
  remains `1`; breaking changes require a new schema major). F05 owns strict
  decoding/validation/canonical JSON/content hash/generator mechanics; F08 owns
  language facts/overlay semantics. No YAML dependency for metadata; no hardcoded
  profile facts in parser code.
- **Offline/public-CI boundary (D6, D20, F02):** maintainer-only tooling may
  fetch pinned upstream mruby and build the reference harness locally/outside the
  checkout with documented host prerequisites (Git, C toolchain, upstream-mruby
  build dependency such as Ruby/rake); required public CI/tests/release binaries
  never fetch/build/execute reference mRuby, never require Ruby/SDK/network/
  secrets, and consume only committed derived fixtures/expectations/facts.
- **Fixture/licensing policy (F01-FIX-02..05, D10):** committed fixtures are
  original synthetic MIT fixtures (project MIT license) or minimal verified-permissive
  upstream excerpts with per-file source/revision/license/attribution/provenance
  and NOTICE updates; no SDK samples/docs/prose/patches/binaries/art; Prism
  snapshots are not vendored in M1; every file under a fixture root must be
  manifested and pass `internal/fixtures` validation/allowlist.
- **No hidden roots/config/network:** F08 only reads local files supplied to
  maintainer tooling and committed corpus; no production network/telemetry/
  execution; no project config changes; no new CLI commands in shipped
  `zilant`.

## 3. Deliverables

| Deliverable | Contents |
|---|---|
| Maintainer reference tooling | `zilant-tool` maintainer-only subcommands with `--sdk`/`--workdir`: fetch/verify pinned upstream mruby, apply/verify local SDK patches 1..10, build reference parser harness, extract deltas/corpus candidates, verify accept/reject expectations/coverage, explicit `--write`/`--check`, cleanup; no required-CI/network/SDK dependency |
| Grammar-delta fact sheet/manifest | Deterministic derived inventory of parser/lexer/token/codegen/parser-option deltas from patches, stable delta IDs, patch citations/hashes/hunk references, short original syntax examples, accept/reject/divergent classifications, explicit unresolved-fact statuses, FAQ Ruby 2.x comparison, provenance |
| Versioned `language` profile data | Additive metadata schema-v1 `language` section/types/validation/generator integration: profile identity/release version, mRuby base/patch series/provenance, delta/feature/restriction/divergence inventory/status, coverage/provenance; parser-consumable read model |
| Conformance corpus + expectations | `testdata/fixtures/f08/` original synthetic fixtures covering deltas/edge/encoding/recovery/divergence cases, curated parser-relevant upstream mRuby tests with verified attribution, `manifest.yaml` + manifested `corpus.json` expectation/delta-mapping metadata, expected accepted/rejected outcomes/codes/ranges, delta-ID coverage map |
| Coverage/provenance checks | Tool/report mapping every grammar delta ID to ≥1 fixture/test, fixture→profile/delta validation, unresolved-fact/gap reporting, deterministic machine-readable coverage metadata |
| Documentation | `docs/research/f08/` grammar-delta fact sheet + provenance/source manifest; metadata docs updates; F08/F05 interface notes; maintainer reconstruction/corpus refresh runbook; decision-log fold-in |

## 4. Functional requirements

### F08-R1 Scope, ownership boundary, and profile/corpus contracts

- F08 owns: the versioned DragonRuby/mRuby language profile schema/data/facts;
  maintainer-only patched-mRuby reconstruction workflow/provenance; grammar-delta
  fact sheet/manifest; conformance corpus fixtures/expectations/provenance/license
  metadata; CRuby-only/divergent-syntax inventory; delta-to-fixture/profile
  coverage checks; and consumer read contracts for F09–F12/F13+.
- F08 does **not** implement lexing/parsing/tree/recovery runtime (F09–F11), RBS
  parsing/types/core profile (F13–F15), semantic/load-graph indexing, lint rules,
  formatter logic, LSP capabilities, CLI rendering, or engine/SDK resolution
  (F07).
- F08 produces facts/data/corpus/tooling consumed offline; parser behavior is
  implemented in F09–F11 using the metadata profile and committed expectations.
- **Acceptance:** interface/boundary tests/docs show F09–F12 consuming F08
  artifacts without importing generator-only/reference code into shipped runtime;
  no SDK/reference source/binaries/patches committed; no config/engine/lint
  implementation in F08.

### F08-R2 Maintainer-only reference reconstruction workflow and provenance

- Add maintainer-only `zilant-tool` commands (not shipped in `zilant`) that
  accept explicit `--sdk` and `--workdir` and support:
  - fetching/validating upstream `mruby/mruby` at pinned tag/commit `3.0.0`
    (verify pinned commit and downloaded archive/source-tree SHA-256 recorded in
    provenance); no floating `latest`/other network sources;
  - reading local SDK `docs/oss/mruby/dragonruby-mruby-{1..10}.patch` read-only,
    verifying expected patch names/hashes/order from the manifest, and applying
    them to the external workspace;
  - building the upstream reference `mruby`/`mrbc`/parser harness with documented
    maintainer host prerequisites (Git, C toolchain, upstream mruby build
    dependency such as Ruby/rake); never DragonRuby/project-code execution; no
    runner/shipped runtime dependency on Ruby/C;
  - extracting expected outcomes from the reference parser for corpus inputs and
    reporting mismatches/coverage.
- Default commands are check/report-only; explicit `--write` updates reviewed
  committed derived artifacts; `--check` re-verifies derived facts/expectations
  when a local reference workspace exists and fails with actionable prerequisites
  messages if unavailable; no auto-commit/push/upload.
- Reference/working directory defaults outside the checkout (configurable
  `--workdir`) so generated binaries/sources do not contaminate the worktree or
  trip SDK-free/policy scans; cleanup/verify commands are provided; nothing except
  explicit derived artifacts may be copied into the repository.
- Tooling is stdlib-only Go/pure repository tooling, deterministic where it writes
  committed artifacts (sorted IDs, no timestamps/host paths in committed files),
  and tested with fake/local fixtures without requiring SDK/network in CI.
- **Acceptance:** tests cover pinned hash/patch-order failures, external
  workdir/cleanup, explicit-write vs check behavior, prerequisite errors, no
  network/SDK access in required tests, and documentation of exact host
  prerequisites/commands.

### F08-R3 Grammar-delta fact sheet and machine-readable manifest

- Diff all patch hunks affecting `parse.y`, `y.tab.c`, lexer/token/parser/codegen
  sources/headers/parser options; produce a deterministic fact sheet and
  machine-readable manifest recording every syntax addition, restriction,
  keyword/token/lexer-state/precedence/codegen delta with:
  - stable delta ID (e.g. `LANG-DELTA-001`), concise description, patch
    file/name/hash/hunk/line citations, accepted/rejected/divergent
    classification, target-profile applicability, and a short original syntax
    example (no long copied patch text);
  - explicit status for ambiguities/unknowns verified against the reconstructed
    reference parser; compare with the FAQ “Ruby 2.x compatible syntax” claim and
    list every ambiguity explicitly;
  - Prism shared-syntax cross-check notes/revision only as a dev-side aid, never
    authority.
- Fact sheet/manifest are original derived prose/data with provenance; no SDK
  patch contents, source trees, binaries, or copied SDK sample files are
  committed; deterministic regenerated output is reviewable via PR diff.
- Every recorded delta must be referenced by at least one F08 corpus fixture or
  F12 parser test/coverage entry before M1 sign-off; unresolved delta facts
  affecting syntax acceptance/classification block declaring profile conformance
  complete; non-acceptance ambiguities may remain explicit profile statuses but
  must not create a known missing target-syntax gap.
- **Acceptance:** schema/manifest validation, stable IDs/citations/examples,
  deterministic regeneration check, delta coverage report; tests reject
  missing/provenance-less/colliding/unknown-status entries.

### F08-R4 Additive metadata `language` section and profile integration

- Define the additive `language` section of the existing metadata pack schema
  version 1 (`metadataSchemaVersion` remains `1` per F05-R2) with F05-owned typed
  schema/validator/generator/canonical JSON/content-hash updates and F08-owned
  profile data/overlay semantics. Required semantic content includes:
  - language/grammar profile identity linked to engine profile ID/release version
    (`dragonruby-7.25` initially), mRuby base version (`3.0.0`), DragonRuby patch
    series identity/provenance reference (hashes/order via F08 provenance);
  - grammar-delta/feature/restriction inventory references/statuses, accepted
    syntax profile scope, CRuby-only/divergent construct inventory/signature data
    for targeted profile diagnostics, unresolved/uncertain statuses, coverage/
    provenance metadata;
  - schema/validation rules reject malformed/duplicate/colliding/unknown fields;
    facts are data-driven (no duplicated hardcoded profile tables in parser
    code); parser consumes a read-only profile value supplied from F07/metadata
    registry.
- Update metadata overlay/generator/pack (`dragonruby-7.25.json`) content hash,
  schema/docs/tests/counts as required; update metadata rules overlay/provider
  for `syntax/*` catalog and parser-owned `mruby/unsupported-syntax` per D8/D18/
  D19; no YAML dependency; no fabricated facts.
- Future DragonRuby profiles add their own language section/facts through the
  same F08 generator/refresh workflow; previously bundled profiles remain
  pinned/targetable; no heuristic reuse of syntax facts across profiles unless
  explicitly recorded.
- **Acceptance:** strict metadata schema/loader/generator tests for new section
  and rules/provider updates; pack content hash/provenance valid; parser/mock
  consumer reads profile facts/statuses; no hardcoded duplicate profile facts;
  metadata docs/tests updated; additive compatibility preserved.

### F08-R5 CRuby-only/divergent-syntax profile inventory

- Maintain the authoritative, profile-scoped inventory of constructs that are
  valid in CRuby/shared Prism-relevant syntax but specifically rejected/divergent
  in the target DragonRuby/mRuby profile, derived only from F08 grammar-delta/
  reference evidence with unambiguous static syntactic signatures.
- Each entry records stable identifier, human description, construct/token
  signature/heuristics bounded to deterministic grammar evidence, target profile
  applicability, citation/provenance, and expected Zilant diagnostic contract
  (`mruby/unsupported-syntax`, error severity, exact construct/token range,
  exact-profile-only classification; suppressed on non-exact targets per D7/D8).
- Unknown/ambiguous constructs are never guessed/tagged as unsupported; they fall
  back to ordinary grammar/structural syntax behavior. CRuby version/Prism
  differences alone never create an entry.
- F08 exposes the inventory as profile data consumed by F11/F10 diagnostics and
  F12 fixtures; changes require fixture/coverage updates and profile provenance.
- **Acceptance:** tests verify exact-profile targeted diagnostic fixtures,
  non-exact suppression behavior, unknown-construct fallback, no heuristic/CRuby
  version-only entries, and every inventory entry maps to corpus/parser tests.

### F08-R6 Conformance corpus provenance, licensing, manifest, and expectations

- Commit corpus fixtures/expectations under a new `testdata/fixtures/f08/` root
  with `manifest.yaml` validated by `internal/fixtures` (all files manifested;
  license allowlist; source/revision/origin/purpose; forbidden SDK/binary paths;
  size bounds):
  - original synthetic MIT fixtures covering every grammar delta/feature,
    shared-syntax areas, edge cases, encoding/BOM/CRLF/magic-comment cases,
    malformed/recovery cases, fuzz seeds, and known divergent constructs;
  - a curated parser-relevant subset of upstream `mruby/mruby` `3.0.0` tests only
    when per-file license/attribution is verified allowlisted (no incompatible
    embedded third-party content), imported minimally as
    `source: verified-permissive` with pinned revision/source path/URL/license/
    copyright/attribution/purpose (attribution/copyright recorded in flat
    manifest `origin` and in structured `corpus.json` fields), NOTICE updates,
    and delta-feature tags;
  - do not vendor Prism snapshots in M1; optional Prism revision recorded only in
    dev-cross-check provenance;
  - expectations/delta-mapping metadata recorded in a separate manifested JSON
    file `testdata/fixtures/f08/corpus.json` validated by F12 schema while
    keeping the existing flat manifest format unchanged: fixture ID/path, delta
    IDs/feature tags, source/revision/license/copyright/attribution for imported
    fixtures where applicable, expected outcome (`accepted` with zero error
    diagnostics, or `rejected` with expected Zilant diagnostic code/category/
    range; exact-profile/unsupported classification; optional non-reference-
    oracle tags for Zilant recovery/encoding/limit fixtures).
- Every committed fixture/expectation must be valid under schema/license/
  provenance checks; no raw unverified upstream test files, SDK files, reference
  binaries/sources, or oversized snapshots.
- **Acceptance:** `internal/fixtures`/new expectation validation tests cover
  missing manifest entries, forbidden patterns/licenses, missing attribution/
  revision, duplicate fixture IDs/paths, delta mapping/expectation schema, and
  NOTICE/license updates; unit tests confirm no SDK/Prism vendoring.

### F08-R7 Reference verification, differential workflow, and offline CI split

- Maintainer verification workflow runs the reconstructed reference parser over
  corpus inputs, compares reference accept/reject behavior with committed
  expectations, reports mismatches/unexpected outcomes/coverage gaps, and can
  validate extracted candidate upstream tests before reviewed import; explicit
  `--write` is required to change committed expectations/facts/fixtures.
- Required CI is offline and runs against committed artifacts only: F12 tests
  execute Zilant parser over corpus/expectations/invariants; policy/fixture checks
  validate manifests/licenses/NOTICE/delta coverage/profile IDs; no reference
  build/network/SDK/Ruby.
- No reference AST/error-message snapshot parity: reference is authority for
  syntax accept/reject/derived facts; Zilant diagnostic codes/ranges/messages,
  recovery trees, and serialization are Zilant-owned golden/F12 contracts.
- Maintainer `--check` detects drift in delta manifest/fact sheet/expectations
  when local reference workspace exists; CI behavior/provenance docs explain why
  required CI cannot re-run the oracle and that changes require reviewed
  maintainer regeneration.
- **Acceptance:** tests with fake runner/reference harness verify accept/reject
  mismatch reporting, `--check` drift/exit behavior, explicit-write gating,
  coverage mismatch failures, and offline CI checks; documentation/runbook covers
  reference refresh and review.

### F08-R8 Profile versioning, exact/fallback behavior, and future releases

- Language profiles are versioned per bounded DragonRuby engine profile
  (`dragonruby-<raw version>` initially `dragonruby-7.25`), with provenance
  linked to SDK/upstream/patch hashes; profile facts do not drift for older
  bundled profiles when new ones are added.
- F08 data supports F07/D7 behavior: exact profile confidence enables
  profile-sensitive classification/diagnostics; canonical unbundled/unparseable/
  unset targets use the F07-selected bundled profile best-effort with
  version-sensitive classification suppressed; F08 never claims syntax support
  for an unknown/future profile beyond explicit bundled facts.
- Future DragonRuby release capture adds a new profile language section, delta
  facts, and corpus/expectations via the same maintainer workflow and F12 gates;
  no runtime fetch/update/network.
- **Acceptance:** tests verify profile-ID/version preservation, exact vs
  non-exact profile selection/suppression integration data, additive new-profile
  fixture/schema behavior, and no cross-profile heuristic leakage.

### F08-R9 Tests, fixtures, documentation, and M1 acceptance support

- Provide deterministic tests for delta manifest/fact sheet schema/determinism/
  provenance checks, metadata language section/profile integration, corpus
  manifest/expectation/license validation, reference-tool fake-runner behavior,
  and coverage reporting; no SDK/network/Ruby/reference execution required.
- Document grammar-delta facts/provenance in `docs/research/f08/`, metadata
  `language` section shape in `docs/metadata.md`, maintainer reference/corpus
  refresh runbook in `docs/contributing.md`, and consumer interfaces in
  `docs/parser.md`/F09–F12 docs; fold D1–D22 decisions into F08–F12 tables.
- Provide M1 sign-off evidence: delta/fixture/coverage report and explicit
  statement of unresolved facts/gaps (none affecting bundled 7.25 syntax
  acceptance/classification at M1 sign-off per D9; any remaining non-acceptance
  notes explicit profile statuses without a known missing target-syntax gap),
  fixture/license manifest validation, and profile/pack validation.
- **Acceptance:** documented artifacts exist/link correctly; offline tests pass
  on PR Linux + main full matrix; no prohibited SDK/material/dependency present;
  sign-off checklist complete.

## 5. Non-functional requirements

- **Determinism/offline:** committed facts/manifests/corpus order/bytes
  deterministic; no timestamps/host paths/temporary workspace leakage in
  committed artifacts; required CI offline/no-secrets/no-network/no-SDK.
- **Licensing/compliance:** original synthetic MIT fixtures or verified
  permissive imports with attribution/NOTICE; no SDK content; no reference
  binaries/sources; document provenance/licensing review.
- **Security:** untrusted fixture/tool paths validated; external workdir/cleanup
  outside repo; no shell/eval/SDK/DragonRuby/project execution; maintainer
  reference build documented and isolated; no secrets/EULA/license-key reads.
- **Performance:** corpus/fixture validation and offline Zilant conformance tests
  complete within CI budgets; maintainer reference build not part of CI timing;
  coverage checks scale linearly with delta/fixture count.
- **Maintainability:** schema/profile/fact versions explicit and additive;
  generator/tooling stdlib-only/no vendoring; deterministic reviewable diffs;
  docs/runbooks kept in sync with facts/decisions.

## 6. Dependencies and interfaces

- **F01:** locked mRuby/parser/patch/oracle/encoding/load-graph/fixture/licensing
  decisions and research facts.
- **F02:** CI matrix/policy, fixture manifest validator/license checks,
  tooling/fuzz/benchmark/offline/public-CI rules, release/packaging boundaries.
- **F03:** lint/fmt CLI behavior consuming parser diagnostics/profile confidence;
  doctor/verbose display of profile/source warnings.
- **F04:** config rule-catalog adapter distinction (syntax profile diagnostics not
  `[lint.rules]` configurable); effective config `[engine]` selection via F07.
- **F05:** metadata schema/validator/generator/canonical JSON/content hash/rule
  overlay/pack registry; additive `language` section and syntax rule/provider
  entries.
- **F06:** canonical paths/workspace/game-root/FS context for CLI targets and
  fixture manifests; file roles consumed by parser/CLI integration.
- **F07:** `ResolvedEngine` profile ID/version/confidence/version-sensitive flag
  consumed to select/suppress language-profile diagnostics.
- **F09–F12:** lexer/parser/tree/recovery/diagnostics implementation and
  conformance harness consume F08 facts/profile/corpus/expectations; F08 does not
  implement runtime parser logic.
- **F13–F15/F20+/F27–F36:** consume profile identity/diagnostics/comments/require
  hooks later; F08 does not implement RBS/types/LSP/lint/formatter/load graph.
- **F08 does not preempt:** lexer/parser runtime (F09–F11), RBS/type/core profile
  (F13–F15), semantic/load graph, CLI/LSP/UI, lint rules, formatter logic, engine
  resolution, or metadata generator mechanics beyond F08 data/interface updates.

## 7. Acceptance criteria

- Scope/ownership boundaries implemented/tested; no runtime parser/lint/formatter
  logic or required-CI reference/SDK/network/Ruby dependency.
- Maintainer reference fetch/patch/build/extract/verify workflow implemented in
  `zilant-tool` with explicit-write/check/cleanup/provenance behavior and offline
  tests.
- Grammar-delta fact sheet/manifest complete with stable IDs/citations/examples/
  statuses/determinism and delta coverage validation.
- Additive metadata schema-v1 `language` section/profile validation/generator/
  pack integration implemented with rule-provider/catalog updates and docs/tests.
- CRuby-only/divergent inventory proves exact-profile targeted diagnostics/non-exact
  suppression/unknown fallback and fixture mapping.
- Corpus/expectations/manifest/licensing/NOTICE/original+verified-import workflow
  implemented and validated; no SDK/Prism/raw unverified files.
- Offline conformance/differential workflow/CI split and future profile versioning
  implemented/tested; docs/research/runbooks/metadata docs complete; M1 sign-off
  evidence recorded; F02 CI checks pass; user sign-off recorded.

## 8. Out of scope

- Implementing lexer, parser, CST/AST/visitors, error recovery runtime, parser
  diagnostics rendering, or CLI/fmt/lint logic (F09–F12).
- RBS parser/types/core-profile/signatures (F13–F15), semantic symbol tables/load
  graph resolution, LSP capabilities, lint rules, formatter logic, HLSL/config/
  asset features.
- Running DragonRuby/engine syntax checker/project/SDK code; executing reference
  mRuby in required CI/public builds; committing SDK patches/source/binaries/
  samples/docs or Prism snapshots; auto-fetch/update at runtime.
- Changing metadata generator mechanics beyond additive language/rule integration,
  config schema expansion, or adding new CLI commands.

## 9. Resolved planning decisions applied

| Decision | Application in F08 |
|---|---|
| D1 | M1 scope is F08–F12 parser foundation only; F08 owns profile facts/reconstruction/corpus policy. |
| D5/D6 | F08 owns grammar-delta/conformance corpus as first-stage gate; maintainer-only Go tooling/external workspace/committed derived artifacts only. |
| D7 | Additive `language` section in metadata schema v1; F05 validates/generates, F08 owns facts/overlay; profile consumed via F07/metadata. |
| D8/D18/D19 | Profile divergent inventory drives parser-owned `mruby/unsupported-syntax` provider `syntax`; rule metadata/overlay/provider and config non-configurability updates. |
| D10/D20 | Curated hybrid corpus provenance/licensing + committed expectations/coverage as offline CI authority + maintainer reference verification split. |
| D9/D22 | Full 7.25 syntax conformance gate; offline manifests/docs/provenance and cross-platform/offline quality gates. |

## 10. Resolved review decisions

| ID | Decision |
|---|---|
| F08-Q1 | Use a separate manifested JSON expectation/delta-mapping metadata file under `testdata/fixtures/f08/` (e.g. `corpus.json`) validated by an F12 schema; keep the existing flat `manifest.yaml` format stable rather than extending `internal/fixtures` manifest syntax. |
| F08-Q2 | F08 owns the additive `language` metadata field schema/domain facts/overlay semantics; F05 owns strict typed schema loading/validation/generator/canonical JSON/content hash mechanics. Document the interface in F08/F05 and update F05 docs/overlay/tests accordingly. |
| F08-Q3 | F08 requirements specify required maintainer tool behavior/options (`--sdk`, `--workdir`, `--check`, `--write`, cleanup); exact subcommand/flag names and tested maintainer host prerequisite versions (Git/C toolchain/Ruby/rake etc.) are pinned in the F08/contributing runbook and implementation docs rather than brittle requirement prose. |
| F08-Q4 | Commit original synthetic MIT fixtures for every F08 delta/feature/edge/recovery/encoding/divergence case plus a curated parser-relevant subset of upstream `mruby/mruby` 3.0.0 tests after per-file license/attribution verification; do not vendor Prism snapshots in M1; no full upstream suite or original-only restriction. |

## 11. Review sign-off

- **Approved by user:** 2026-12-31
- **Review decisions resolved:** 2026-12-31 (F08-Q1..F08-Q4 accepted as
  recommended above).
- **Status:** F08 detailed requirements approved; all review questions resolved
  and recorded. Milestone 1 detailed requirements (F08–F12) are complete and
  signed off; F08–F12 implementation proceeds under these contracts.
