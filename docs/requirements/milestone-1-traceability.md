# Milestone 1 Traceability and Sign-off Evidence

- **Scope:** F08–F12 parser/language foundation (decision log D1–D22).
- **Requirements sign-off:** F08–F12 approved by user 2026-12-31; all review
  questions resolved (`milestone-1-decisions.md`).
- **Implementation status:** implementation, offline tests/gates, fixtures,
  goldens, benchmarks, and docs complete; PR review/merge is the implementation
  sign-off gate (findings fixed via the repo code-review loop, max 5 rounds).

## Decision traceability (D1–D22)

| Decision | Implementation / evidence |
|---|---|
| D1 scope F08–F12 only | Packages `internal/syntax`, `syntaxgen`, `lexer`, `parser`, `conformance`, `reference`; no RBS/types/load-graph/lint-rule/formatter/LSP features added (`internal/parser/parser_contract_test.go`, `internal/cli/parser_integration_test.go`, `internal/conformance/conformance_test.go`). |
| D2 F08–F12 decomposition | F08 facts/corpus/metadata/reference (`internal/metadata/overlays/language.json`, `docs/research/f08/`, `testdata/fixtures/f08/`, `internal/reference`); F09 lexer/encoding/positions (`internal/lexer`, `internal/encoding`); F10 schema/parser/trees/API/CLI (`internal/syntax*`, `internal/parser`, `internal/cli`); F11 recovery/diagnostics/limits/refusal (`internal/parser`, `docs/diagnostics.md`); F12 gates/docs/traceability (this doc, `internal/conformance`, goldens/fuzz/benchmarks/parity tests). |
| D3 CLI integration | Default `defaultAnalyzer`/`defaultFormatter` parse `.rb` with resolved profile; lint syntax diagnostics/exit 1; fmt refusal no writes (incl. stdin/diff/check); valid passthrough; LSP shell untouched (`internal/cli/parser_integration_test.go`, `internal/cli/lint.go`, `fmt.go`). |
| D4 load graph deferred | `RequireCalls()` syntactic facts only; no path/FileID/extension/stack/reachability diagnostics (`internal/parser/parser_contract_test.go`, `internal/cli/parser_integration_test.go`). |
| D5 grammar/corpus ownership | `docs/research/f08/delta-manifest.json` + `grammar-delta.md` + `source-manifest.yaml`; manifest-covered `testdata/fixtures/f08/` with `corpus.json`. |
| D6 maintainer reference workflow | `internal/reference` + `zilant-tool reference run|cleanup`; pinned upstream/patch hashes, external safe workdir, read-only SDK, check/write, cleanup, fake-runner tests (`internal/reference/reference_test.go`); never in required CI. |
| D7 language metadata + fallback suppression | Additive metadata `language` schema/validation/generator/canonical pack; parser profile injection; exact targeted diagnostics vs fallback suppression with structural refusal (`internal/metadata/language_test.go`, `internal/metadata/validate.go`, `internal/conformance/conformance_test.go`, `internal/cli/parser_integration_test.go`). |
| D8 divergent syntax contract | Data-driven inventory overrides + `mruby/unsupported-syntax` provider `syntax`; exact construct-span unsupported nodes/diagnostic once; fallback structural expected-token/refusal (`divergent/*` fixtures, `parser_contract_test.go`, `parser_integration_test.go`). |
| D9 M1 conformance bar | Offline conformance checks 31 corpus fixture files, accepted/rejected codes/ranges/fully-parsed/lossless; all 12 deltas covered; no unresolved facts; fuzz/golden/encoding/benchmark/consumer gates (`internal/conformance`, `docs/research/f08/coverage.json`). |
| D10 curated corpus provenance/licensing | Flat `manifest.yaml` + manifested `corpus.json`; original MIT fixtures + verified-permissive upstream mRuby `test/t/syntax.rb` excerpt with revision/copyright/attribution/NOTICE; no Prism snapshots; no SDK content (`internal/fixtures`, `internal/conformance`, `NOTICE`). |
| D11 strict schema/codegen/layout | `internal/syntax/schema/{tokens,nodes,diagnostics}.json`, `internal/syntaxgen` (strict decode/validation, deterministic generated code, `--check`), `cmd/zilant-syntax-gen`, generated visitors/serializers; `syntax→lexer→parser` layering (`internal/syntaxgen/generator_test.go`, `cmd/zilant-syntax-gen`, CI verify). |
| D12 lossless CST + AST/comments/errors | Lossless token/tree reconstruction; normalized AST sharing spans; explicit error/unsupported/missing nodes; raw comments + derived attachments; generated visitors (`parser_contract_test.go`, `golden_test.go`, `FuzzParse`). |
| D13 stateless API/query/serializer | `Parse(ctx, src, opts) (*Result, error)`, immutable owned Result/Source, TokenAt/NodeAt/Range/Comments/RequireCalls/Profile metadata, versioned deterministic JSON serializer (`schemaVersion`/`serializerVersion`, byte offsets) (`parser_contract_test.go`, `parity_test.go`, goldens). |
| D14 raw inline-RBS/directive comments | Comments preserved verbatim/opaque; attachment/order/lossless tests for `# @rbs`, `#:`, `# @rbs!`, `# zilant:disable` (`F08-COM-001`, `TestCommentsRawDirectivePreservationAndMagicWarning`, `TestQueriesVisitorsSerializerAndRequires`). |
| D15 recovery/refusal | Progress/EOF/lossless invariants; explicit error/missing/unsupported nodes; bounded deterministic diags/cascade suppression; `FullyParsed`/`CanFormat`; formatter refusal incl. stdin/diff/check; warning non-refusal (`recovery/*`, `FuzzParse`, `parser_integration_test.go`, goldens). |
| D16 limits/cancellation/recursion | Options defaults 16 MiB/256/1M/100/100; graceful raw/remainder limit results with `syntax/limit-exceeded`; depth stack safety; context cancellation Go error/CLI cancel exit (`TestLimitsErrorsCancellationAndInvalidOptions`, `FuzzParse`, `parser_integration_test.go`, `internal/lexer/lexer_test.go`). |
| D17 encoding/BOM/CRLF/CR/magic/positions | Pre-lex UTF-8 validation; BOM trivia/exclusion; lossless LF/CRLF; standalone CR rules; magic first-two-line warning/no decoder switch; shared BOM-aware `encoding.LineIndex` + UTF-16 conversion; parity matrix + goldens (`internal/encoding`, `internal/lexer/lexer_test.go`, `TestRangeBOM...`, `TestParserEncodingParityMatrix`). |
| D18 diagnostic catalog/metadata | Eight codes generated from schema, synced into metadata rules overlay/pack with provider `syntax`, severities/presets/provenance; generated descriptor sync test; SARIF/JSON/text CLI tests (`internal/syntax/schema/diagnostics.json`, `internal/metadata/language_test.go`, `internal/cli/parser_integration_test.go`). |
| D19 provider/config/filter/suppression boundary | F04 catalog exposes provider-`lint` only; syntax/profile rules rejected non-configurable; syntax always runs; CLI filters/threshold only; formatter independent; inline directives raw (`internal/config/syntax_catalog_test.go`, `internal/config/catalog.go`, CLI tests). |
| D20 offline corpus CI authority + reference split | `internal/conformance` validates committed facts/corpus/coverage offline; policy check runs `conformance.Load`; CI verify runs `f08-coverage --check`; reference workflow tested with fake runner/archive but absent from CI. |
| D21 fuzz/golden/benchmark envelope | `FuzzParse` + `FuzzLexer` invariants/seeds run in normal tests + 5s smoke; parser goldens under `testdata/goldens/parser/` with explicit `UPDATE_GOLDENS=1`; benchmarks + `benchmarks/baselines.json` (3 parser entries, 5 samples, 20% memory-gated gate, ≤30 ms 1000-line envelope, near-linear large-flat) + comparator canonical ID matching (`internal/parser/bench*_test.go`, `internal/tooling/bench.go`, `fuzz_bench_test.go`). |
| D22 cross-platform parity/CI/docs/acceptance | Parity matrix/pinned hashes + goldens checked natively on PR Linux amd64/arm64 and main macOS/Windows; `.gitattributes` protects fixture/golden bytes; race concurrency tests; docs bundle + this traceability/sign-off checklist; no new PR OS jobs/SDK/network. |

## F08–F12 requirement evidence

- **F08-R1/R2/R3/R4/R5/R6/R7/R8/R9:**
  `docs/research/f08/{grammar-delta.md,delta-manifest.json,source-manifest.yaml,coverage.json}`;
  `internal/metadata` language types/validation/canonical/generator + pack;
  `testdata/fixtures/f08/{manifest.yaml,corpus.json,*.rb}`;
  `internal/conformance/conformance.go` + tests; `internal/reference/reference.go`
  + tests; `zilant-tool reference`/`f08-coverage`; metadata/config/CLI tests.
- **F09-R1..R9:** `internal/lexer/lexer.go`/`stream.go` + tests (`FuzzLexer`,
  encoding/BOM/CRLF/CR/magic/comment/limit/cancel/lossless, corpus lossless,
  benchmark); `internal/encoding/encoding.go` + tests; `internal/syntax/schema/tokens.json`;
  docs/parser.md.
- **F10-R1..R10:** `internal/syntax/schema/*`, `internal/syntaxgen` + tests,
  `internal/syntax/*` generated types/visitors/serializer; `internal/parser/*`
  grammar/API/CST/AST/comments/require/recovery/limits; `internal/cli` default
  analyzer/formatter/profile wiring tests; parser goldens, `FuzzParse`,
  parity/concurrency, benchmarks; docs/parser.md.
- **F11-R1..R9:** `internal/syntax/schema/diagnostics.json` + metadata rules
  provider sync; parser diagnostic ranges/order/dedup/cascade caps; recovery/
  `FullyParsed`/refusal/limits/cancel; config catalog non-configurability + CLI
  filters/provider/threshold tests; `docs/diagnostics.md`.
- **F12-R1..R11:** `internal/conformance` harness/tamper/coverage tests;
  reference workflow tests; fixture/license/manifest/NOTICE validation; fuzz
  invariants/seeds; parser goldens/update policy; benchmarks/baselines/envelope/
  comparator; CLI/F06/F07/F13+/F20+/F27+ consumer contract tests (parser query/
  comment/require/range/visitor mocks + CLI default/injectable hooks); parity/
  encoding/race/CI placement/policy; docs bundle/traceability/sign-off; evolution
  notes in docs/parser.md/docs/metadata.md.

## Sign-off checklist

- [x] Full committed 7.25 corpus accepted/rejected conformance matches expected
      codes/ranges and lossless/CST/AST invariants (`TestCommittedCorpusConformance`,
      `zilant-tool f08-coverage --check`).
- [x] Every grammar delta (`LANG-DELTA-001..012`) and divergent construct maps
      to fixtures/tests; coverage report deterministic and committed.
- [x] No unresolved facts affecting bundled 7.25 syntax acceptance/classification;
      non-acceptance packaging notes documented in delta manifest/fact sheet.
- [x] Utf8/BOM/CRLF/CR/magic/shebang/astral/tab/invalid-UTF-8 parity matrix,
      recovery/limits/cancellation, fuzz seeds/targets, parser goldens, race-safe
      concurrent parse; no known valid target-syntax gap.
- [x] Formatter refusal/no-write/stdin/diff/check/warning non-refusal and lint
      syntax diagnostics/filters/profile behavior tested; injectable M0 hooks
      unchanged.
- [x] Metadata `language`/rules/provider/content hash/coverage regenerated and
      validated; F04 non-configurable syntax rule boundary tested.
- [x] Fixture manifest/corpus/license/attribution/NOTICE valid; no SDK patches/
      source/binaries/Prism snapshots/raw unverified imports committed.
- [x] Offline CI/no-SDK/no-network/no-new-dependency policy checks pass; full
      parser suite runs on PR Linux amd64/arm64 and main macOS/Windows matrix.
- [x] Parser benchmark envelope/baseline committed (5 samples, Go 1.27.5,
      linux/amd64, `github-actions-linux-amd64` class; ≤30 ms 1000-line median).
- [x] Docs/runbooks/traceability complete (`docs/parser.md`, `docs/diagnostics.md`,
      `docs/research/f08/`, metadata/config/cli/ci/contributing/README/AGENTS).
- [x] PR review loop clean via repo code-review skill (4 fix rounds, within the 5-round cap; commits pushed to PR branch).
- [ ] User/merge sign-off (PR review approval and merge).

## Open facts / gaps

None affecting bundled `dragonruby-7.25` target syntax acceptance, rejection, or
classification at M1 sign-off. Local SDK patch snapshot packaging anomalies
(prefix/trailing-newline/duplicate patch 7) are recorded for maintainers in
`docs/research/f08/delta-manifest.json`; Prism snapshots are not vendored in M1.
