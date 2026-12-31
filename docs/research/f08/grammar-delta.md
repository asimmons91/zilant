# F08 — DragonRuby 7.25 Grammar-Delta Fact Sheet and Provenance

- **Captured:** 2026-12-31 (derived from F01 source-cited research and local licensed
  DragonRuby 7.25 SDK patch metadata; no SDK content copied).
- **Machine-readable manifest:** [`delta-manifest.json`](delta-manifest.json)
  (schema version 1; deterministic JSON, validated by F12 tests).
- **Profile:** `dragonruby-7.25` (mRuby `3.0.0` + ordered patches 1–10;
  metadata `language` section in `internal/metadata/packs/dragonruby-7.25.json`).

## Base profile and patch recipe

| Fact | Value | Provenance |
|---|---|---|
| Engine release | `7.25` | F05/F07 metadata profile |
| mRuby base | `3.0.0` | F01-LANG-01 (`$SDK/include/mruby/version.h`) |
| Upstream tag/commit | `3.0.0` / `0f45836b5954accf508f333f932741b925214471` | public upstream tag verification |
| Upstream archive SHA-256 | `09a3430ebe65eadfbd9efdfd0b260bbb6fd75f25dee263324520ca541143553f` | maintainer fetch; recorded for offline verification |
| Upstream source-tree hash | `528cdc1c255634f6488738186e10771de4cbffb2993c3a6569c51238aaefdfb9` | sha256 over sorted "<file-sha256>  ./<path>\n" records in bytewise path order |
| Patch series | `dragonruby-mruby-1.patch` … `dragonruby-mruby-10.patch` in order | hashes recorded in manifest + metadata language section |
| Required-CI authority | Committed derived manifest/corpus/expectations only | D20/F08-R7 |

The maintainer reference workflow in `zilant-tool reference` fetches the pinned
archive into an external workspace, verifies archive/tree hashes, verifies all
ten local SDK patch hashes/order read-only, applies patches in the workspace,
builds the upstream mRuby reference harness, and reports corpus accept/reject
mismatches. Required CI never fetches, builds, or executes reference mRuby/SDK,
Ruby, or project code.

### Observed local snapshot packaging notes

- Patches 2–10 carry a leading `mruby/` path prefix in diff headers while patch 1
  uses repository-root paths. Maintainer tooling verifies original hashes first
  and normalizes headers only in the external workspace.
- Patch 2 and patch 7 in the local snapshot lack a trailing newline; patch 7
  contains identical diff hunks to patch 6 (only commit metadata/trailing-newline
  differences). The manifest records this as a packaging anomaly; maintainer
  tooling verifies every original hash and skips only an identical normalized
  diff body as a recorded duplicate no-op, failing closed otherwise.

## Grammar and parser deltas

| Delta ID | Classification | Summary | Patch/citation | Original example |
|---|---|---|---|---|
| LANG-DELTA-001 | accepted | Patched mRuby 3.0.0 profile (not CRuby/Prism authority) | all patches; F01-LANG-01..05 | `class Player; def initialize; end; end` |
| LANG-DELTA-002 | accepted | FAQ Ruby 2.x compatibility bounded to shared mRuby + explicit deltas | F01-LANG-06 | `items.each { |item| puts item }` |
| LANG-DELTA-003 | accepted | Endless methods with optional parens, command-style bodies, rescue modifiers, singleton forms | patches 6/7 `parse.y:22-179` endless productions | `def answer = 42` / `def greet(name) = puts "hi #{name}"` |
| LANG-DELTA-004 | accepted | Heredoc indent heap-overflow robustness fix; no syntax change | patches 6/7 `parse.y` heredoc fix | `s = <<~TXT` |
| LANG-DELTA-005 | accepted | Implicit `it` block parameter inside blocks | patch 9 `parse.y:7-97` `tIT` parser/lexer | `items.map { it * 2 }` |
| LANG-DELTA-006 | rejected | Assigning to `it` or using `it` as formal block parameter rejected | patch 9 `parse.y:7-97` `lhs`/`var_lhs`/`f_bad_arg` | `items.each { it = 1 }` |
| LANG-DELTA-007 | accepted | Integer > INT32 compile fix; non-grammar codegen/runtime delta | patch 10 `load.c:38-49` `compile_ruby` | `big = 4294967296` |
| LANG-DELTA-008 | accepted | Runtime/API/GC/string/array/enumerator/proc patches; no grammar productions | patches 1 (`codegen.c:3680-4897`), 2–5, 8 | `name.upcase` |
| LANG-DELTA-009 | divergent | Hash value omission shorthand absent (CRuby 3.1) | F01-LANG-15; F08-R5 | `h = { key: }` |
| LANG-DELTA-010 | divergent | Anonymous block forwarding absent (CRuby 3.1) | F01-LANG-15; F08-R5 | `def collect(&); each(&); end` |
| LANG-DELTA-011 | accepted | UTF-8/BOM/CRLF/magic-encoding policy | F01-LANG-22..24; F09 | `# encoding: utf-8` |
| LANG-DELTA-012 | accepted | Standalone CR whitespace column rule | F09-Q4 | `x\r=\r1` |

## FAQ Ruby 2.x cross-check

The FAQ statement is treated as documentation-level evidence (F01-LANG-06), not
as acceptance authority. Shared mRuby 3.0 syntax is accepted; additions from
patches 6/7/9 are accepted; CRuby 3.1-only constructs with unambiguous static
signatures are listed in the divergent inventory and classified only under
exact `dragonruby-7.25` profile confidence. Unknown/ambiguous constructs fall
back to ordinary grammar errors and are never guessed as unsupported.

## Divergent syntax inventory

| ID | Construct | Diagnostic | Severity | Exact-profile only | Coverage |
|---|---|---|---|---|---|
| DR725-HASH-VALUE-OMISSION | `hash-value-omission` | `mruby/unsupported-syntax` | error | yes | `runtime/divergent_hash_omission.rb` + parser tests |
| DR725-ANONYMOUS-BLOCK-FORWARDING | `anonymous-block-forwarding` | `mruby/unsupported-syntax` | error | yes | `runtime/divergent_anonymous_block.rb` + parser tests |

## Encoding policy (LANG-DELTA-011/012)

- All source is decoded as UTF-8 (US-ASCII subset); an optional single leading
  UTF-8 BOM is trivia `[0,3)` excluded from line-1 columns and physical offsets
  include it.
- LF and CRLF are preserved byte-for-byte; standalone CR is whitespace trivia
  worth one code-point column without incrementing the line.
- First-two-physical-line `# encoding:`, `# coding:`, and Emacs
  `# -*- coding: ... -*-` comments are preserved verbatim; UTF-8 aliases are
  silent; other declarations emit one warning
  `syntax/non-utf8-encoding-declaration` without switching decoding.

## Unresolved facts and gaps

None affecting bundled 7.25 target-syntax acceptance/rejection/classification at
M1 sign-off (D9). Non-acceptance packaging notes above are recorded for
maintainers and do not create a known target-syntax gap. Prism snapshots are not
vendored in M1; no Prism revision is recorded because no maintainer cross-check
was performed.
