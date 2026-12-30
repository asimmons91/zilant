# 09 — Fixtures, Corpus Inventory, and Licensing

- **Captured:** 2026-12-30
- **Source SDK:** `dragonruby-pro-linux-amd64/dragonruby-linux-amd64/` (`$SDK`)
- **Confidence tags:** `confirmed-source`, `observed`, `public-unverified`, `open`
- **Note:** This file records license facts for engineering review; it is not legal
  advice.

## 1. License matrix

| Material | License / status | Implication for zilant repo |
|---|---|---|
| DragonRuby SDK root (`dragonruby` binaries, `include/`, `.dragonruby/`, docs, etc.) | `$SDK/eula.txt` — internal-use, non-transferable license with restrictions (e.g. `:69-100` no sublicense/redistribution; may not reverse-engineer except OSS parts). | **Never commit SDK files.** Use only locally as licensed input. Do not redistribute binaries/libs. |
| `docs/oss/dragon/` Ruby source & docs helpers | **MIT** — `docs/oss/README.txt:1-3`; individual files carry MIT headers (e.g. `args.rb:1-4`, `docs.rb:1-4`); upstream `https://github.com/dragonruby/dragonruby-game-toolkit-contrib`. | Can be referenced for extraction/porting with MIT attribution; do not copy wholesale into zilant without notice. |
| `docs/api/*.md` Markdown docs and guides | No explicit MIT/license header found in files; covered by SDK EULA unless separately licensed. **Policy decided 2026-12-30 (F01-API-31..34):** never commit/embed SDK docs; use only as cited research/fact source; original zilant-authored summaries with provenance; original/verified permissive examples only; optional external help URIs (no runtime fetch); explicit permission/license review required for any upstream text/examples bundle. | Do not copy prose/docs pages into zilant repo/bundle; write **original concise summaries**; docs Markdown absent from release artifacts. |
| SDK samples (`samples/**`) | 228 sample apps; 228 license files found (`find $SDK/samples -type f -iname 'license*'`); **225 contain "MIT License"**. Anomalies: `samples/99_genre_platformer/the_little_probe/license-for-music.txt` is “All rights reserved”; `samples/07_advanced_audio/01_audio_mixer/license-for-audio.txt` lists third-party Creative Commons audio; `samples/12_c_extensions/02_intermediate/license-for-regex-library.txt` is public domain; some samples have separate art/code/music licenses. | Do not copy samples wholesale. Commit only original synthetic fixtures or per-file verified permissive snippets with attribution; treat SDK samples as **local-only corpus** by default. |
| `$SDK/open-source-licenses.txt` | Lists bundled OSS (mruby MIT, prettyprint/pp BSD, SDL, etc.). | Not redistributed by zilant; reference only. |
| `.dragonruby/shadercross` | **zlib-style** license at `.dragonruby/shadercross/share/licenses/SDL3_shadercross/LICENSE.txt`. | Not bundled by zilant; do not copy libs. |
| Public `DragonRuby/SDL` hard fork (`https://github.com/DragonRuby/SDL`, main `67097705a79bf411cec03667f6d41dffbe699d12`, accessed 2026-12-30) | **zlib license** (`LICENSE.txt`). | Public provider-contract evidence for SDL_GPU 2D renderer shader stage API and fixed vertex/fragment interface; cite file/line/revision in metadata/research; no SDK files copied; if any code/examples are reused, follow zlib notice/attribution requirements. |
| `.dragonruby/spirv-cross` | **Resolved 2026-12-30 (F01-GAP-37):** no standalone LICENSE file in the bundled copy, but headers carry `SPDX-License-Identifier: Apache-2.0 OR MIT` with Arm Limited/contributor copyrights (e.g. `include/spirv_cross/spirv_parser.hpp:2-3`); pkgconfig records `SPDX-License-Identifier: Apache-2.0` and version `0.68.0`. Dual-licensed upstream SPIRV-Cross evidence. | Zilant does not redistribute bundled binaries/libs/headers; no current notice obligation. If future code/header reuse occurs, choose Apache-2.0 or MIT, include applicable copyright/license notices, record source/revision, and pass release review; never copy SDK libs. |
| Upstream `ruby/rbs` (v4.4.1) | Dual **2-clause BSDL or Ruby license** (`COPYING`, `BSDL`; GitHub reports NOASSERTION due to dual/custom terms). | Permissive with attribution; fixture/signature reuse allowed under terms; record notices. |
| Upstream `soutaro/rbs-inline` (v0.14.0) | **MIT** (`LICENSE.txt`). | Permissive with attribution. |
| Upstream `ruby/prism` (reference/parser design, snapshots) | **MIT** (Prism `LICENSE.md`, Copyright Ruby developers). | Snapshot corpus/fixtures can be reused with attribution; remember Prism code is reference only per design §3.2. |
| zilant project | **MIT** (locked decision). | Add third-party notices/license manifest; committed fixtures must carry provenance/license. |

## 2. Corpus inventory (local SDK, not committed)

| Corpus | Counts / stats | Notes |
|---|---|---|
| Sample Ruby apps | 228 `app/main.rb` files; 269 `.rb` files under `samples/` | Multiple files are loaded via `require`; good parser/lint/formatter corpus |
| Sample shaders | 6 `.hlsl` files in 5 sample apps | `.frag.hlsl` / `.fragment.hlsl`; see `07-hlsl.md` |
| Sample metadata configs | 226 `game_metadata.txt`, 4 `cvars.txt`, plus `ios_metadata.txt` etc. | Good config schema validation/fuzz corpus |
| Sample assets | 929 `.png`, 18 `.ogg`, 14 `.wav`, 6 `.ttf`, 1 `.gif`, 1 `.mp3`, etc. in `samples/` | Useful for asset index/resolver tests; local-only due license/volume |
| `docs/api/` Markdown | 15 files, 8,614 lines, 544 headings | Research/doc coverage check only; prose not bundled |
| `docs/samples/` Markdown | Sample code docs (e.g. `shaders.md`); all sample code duplicated from `samples/` | Local reference |
| `docs/oss/dragon` Ruby source | 71 `.rb` files, 24,360 lines | MIT; useful API extraction input; some OSS files missing vs runtime (e.g. `runtime/shaders.rb`) |
| `mygame/` default | `app/main.rb`, `app/repl.rb`, metadata files, default sprites, `font.ttf`/`tiny.ttf` at SDK root | Good zero-config sample game root; includes Pro defaults (`hd`, `highdpi`, `scale_quality`) |
| Upstream RBS tests/fixtures | `ruby/rbs@v4.4.1` `test/`, `core/`, `stdlib/`, `docs/inline.md`; `soutaro/rbs-inline@v0.14.0` `test/` | Can vendor selected fixtures with attribution; see `08-rbs-and-types.md` |
| Upstream Prism snapshots | 1,509 `.txt` snapshot files, fixtures, fuzz harness (Prism repo) | MIT; optional overlap conformance corpus; mRuby profile remains authority |

## 3. Fixture policy and manifest

- **F01-FIX-01 (`observed`)** — Local-only SDK corpus access:
  - Tests that use SDK samples must skip or be gated when no valid SDK is
    supplied; never fail in normal checkout/CI without an SDK.
  - SDK copy must remain gitignored (`/.gitignore` ignores `/dragonruby-pro-*/` and
    `/dragonruby-pro-*.zip`); no SDK file may be staged/tracked.
- **F01-FIX-02 (`confirmed-source`)** — Committed fixtures under
  `testdata/fixtures/f01/` must be one of:
  1. original synthetic fixtures authored for zilant (MIT project license), or
  2. minimal excerpts from permissively licensed upstream sources (RBS/Prism/
     MIT sample snippets) with source path/revision, license, and attribution.
  - No SDK docs prose, binaries, art/audio assets, or anomalous non-MIT sample
    files may be committed.
- **F01-FIX-03 (`observed`)** — Fixture manifest format
  (`testdata/fixtures/f01/manifest.yaml`): each entry records
  `path`, `kind` (`ruby|rbs|hlsl|config`), `source` (`original` or URL/path),
  `revision` (if imported), `license`, `purpose`, and `origin`/notes. See the
  committed manifest created with this fact sheet.
- **F01-FIX-04 (`observed`)** — Initial committed synthetic fixtures (created for
  F01):
  - `ruby/basic.rb` — entry point/`tick`, `require`, symbol/hash/output patterns
  - `config/cvars.txt` — minimal cvars config keys/comments
  - `config/game_metadata.txt` — minimal metadata keys including `shaders=true`
  - `rbs/basic.rbs` — small class/module/method signature fixture
  - `hlsl/minimal.frag.hlsl` — synthetic fragment shader matching observed
    register/cbuffer/Input/Output conventions
  - Manifest above records all as original/MIT.
- **F01-FIX-05 (`observed`)** — No upstream fixtures were vendored in F01 except
  synthetic original files; RBS/Prism corpora are candidate imports for F12/F13
  with manifest entries when needed.

## 4. Legal/gap notes

- **F01-FIX-06 (`decided`, F01-GAP-07):** Documentation use policy recorded in
  `02-api-and-docs.md` F01-API-31..34 and design §2.1/§2.2/§2.7: no SDK docs files
  committed/embedded; facts with citations allowed; original summaries with
  provenance; code examples original or verified permissive with attribution;
  optional public help URLs only (no runtime fetch/mirroring); permission + license
  review required for any later upstream content bundle.
- **F01-FIX-07 (`decided`, no-copy distribution boundary):** Reaffirm
  F01-API-31..34: no SDK docs prose/guides/samples committed/embedded; no SDK
  sample source, art, audio, fonts, metadata, or binaries in repo, fixtures, docs,
  releases, or generated metadata. SDK remains gitignored local input. Local corpus
  may validate research/coverage/behavior, but tests derive synthetic fixtures, not
  copy sample files. Never assume all samples are MIT; mixed code/art/music licenses
  are respected and anomalous files excluded unless separately verified.
- **F01-FIX-08 (`decided`, exceptional import policy):** Non-original fixture/content
  requires minimal excerpt, verified redistribution-compatible license, source path/
  URL, revision/date, license identifier, attribution/notice, purpose, and reviewer
  provenance in fixture manifest/third-party notices. Allowed: permissively licensed
  RBS/Prism fixtures or explicit MIT snippets with attribution. Disallowed unless
  explicit permission/clarification: all-rights-reserved music, CC audio without
  verified terms, unclear/mixed assets, EULA docs, SDK binaries/libs, whole-sample
  copies. Broader distribution of sample-derived content requires explicit legal/
  licensing review first; research notes are engineering guidance, not legal advice.
- **F01-FIX-09 (`decided`, SPIRV-Cross licensing):** Record local finding: bundled
  SPIRV-Cross 0.68.0 headers declare `SPDX-License-Identifier: Apache-2.0 OR MIT`
  with Arm Limited/contributor copyrights (e.g. `spirv_parser.hpp:2-3`); pkgconfig
  records Apache-2.0; no standalone LICENSE file present, so headers/pkgconfig are
  engineering evidence. Zilant does not redistribute SPIRV-Cross binaries/libs/
  source, so no current notice obligation; future reuse of code/headers/derivatives
  must choose Apache-2.0 or MIT, include applicable notices, record source/revision,
  and pass release review. Never copy bundled SDK binaries/libs.
- **F01-FIX-10 (`decided`, safeguards/release review):** Repository/CI checks reject
  tracked SDK paths (`dragonruby-pro-*` ignored; tracked/release artifact scans for
  SDK/sample/asset/docs paths or known SDK hashes); fixture manifest validation
  requires source/license/provenance; release packages include only original/
  verified-permissive fixtures and required third-party notices. Optional local
  maintainer scan verifies SDK remains gitignored and caches do not export samples/
  assets; CI never downloads SDK/network for licensing. Release checklist includes
  licensing matrix/provenance review and confirms SDK docs/samples/assets/binaries/
  SPIRV-Cross absent; coverage tracks anomalous/unknown licenses for future decisions
  without blocking current work.
- **F01-FIX-11 (`decided`, tests/verification):** Synthetic tests cover manifest
  validation (missing license/source/revision fails), rejected SDK-like tracked
  paths/fixture provenance/release artifact scan, and no-copy boundary preservation;
  documentation checks cover SPIRV-Cross header evidence and license-matrix updates.
  No full audit of all 228 samples/assets while local-only; any future proposed
  redistribution triggers per-file license verification, manifest/notice update, and
  explicit review. F01-GAP-36/F01-GAP-37 resolved.

- **F01-GAP-36 (resolved 2026-12-30):** sample/asset/docs legal-review policy
  recorded in F01-FIX-07..11 and design §2.2/§2.7; docs already covered by
  F01-FIX-06. Keep all SDK samples/assets/docs local-only; committed fixtures are
  original synthetic MIT or explicitly verified per-file permissive imports with
  provenance/attribution/review; no blanket MIT assumption for mixed-license
  samples; automated git/release/fixture-manifest safeguards; full audit only
  before future import/distribution. Engineering guidance, not legal advice.
- **F01-GAP-37 (resolved 2026-12-30):** SPIRV-Cross license localized in bundled
  headers/pkgconfig as Apache-2.0 OR MIT (Arm Limited/contributors, version 0.68.0);
  zilant does not redistribute it, so no current notice obligation; future reuse
  requires choosing a license, notices/provenance, and release review (F01-FIX-09).
- **F01-FIX-12 (`decided`, required public CI):** Default/public CI (GitHub-hosted,
  forks, no-SDK environments) contains no SDK, SDK download step, SDK secrets/
  mounts, licensed network fetch, or self-hosted runner requirement. Runs
  unit/golden/committed-fixture tests, parser/RBS/HLSL/config tests, builds, static
  checks, workflow-policy checks; committed fixtures are synthetic or verified-
  permissive upstream with attribution.
- **F01-FIX-13 (`decided`, SDK test harness semantics):** SDK-dependent tests use a
  shared helper locating an SDK only via explicit env/config input (e.g.
  `ZILANT_DRAGONRUBY_PATH`/test config). Absent SDK → clean `t.Skip` with reason and
  reported skip count; explicitly configured invalid/incomplete/unreadable SDK →
  failure with actionable error. Skips appear in test/CI summary (visible coverage
  gap, not failure for contributors/forks). Tests use read-only access/ephemeral
  temp copies outside repo, clean up, write no SDK files into worktree; no SDK
  content committed/cached/uploaded.
- **F01-FIX-14 (`decided`, optional licensed SDK workflow):** Trigger only via
  maintainer-controlled paths (`workflow_dispatch`, optionally protected trusted
  branch/release tags) on self-hosted runner with pre-provisioned licensed local
  SDK; never fork/untrusted PR triggers. Protected environment/manual approval and
  least-privilege permissions for shared self-hosted runners. Uses maintainer/
  runner-supplied SDK path; no download/EULA auto-acceptance/copy into repo.
  Runs corpus validation, metadata-generation reproducibility/diff checks, optional
  approved packaging/engine probes on temp/read-only copies; checks worked-tree
  changes but never auto-commits.
- **F01-FIX-15 (`decided`, security/artifacts/release verification):** No SDK
  caching; no upload of SDK/raw corpus/docs/samples/assets/logs containing SDK
  content/binary dumps as artifacts; only sanitized summaries (test counts/status,
  coverage counts, metadata diff summaries, golden snapshots containing original/
  derived facts) via explicit path/content allowlists; logs must not print SDK file
  contents; cleanup temp copies and verify repo remains SDK-free. SDK jobs are not
  required status checks for external PRs. Release checklist records successful SDK
  corpus/golden verification on controlled runner (or explicit maintainer approval
  explaining omission) for metadata/profile-changing releases; public release
  build/package workflows still need no SDK.
- **F01-FIX-16 (`decided`, policy enforcement/tests):** Separate public required CI
  and optional SDK workflow definitions. Static workflow-policy tests/checks assert
  public workflow has no SDK download/self-hosted labels/secrets/SDK cache/artifact
  paths; optional workflow is manual/trusted-ref-triggered, uses self-hosted labels/
  environment protection, has no SDK upload/cache, and never exposes SDK paths to
  pull_request events. Unit tests use synthetic fake SDK markers (no real SDK
  content) to verify absent→skip, explicit-invalid→failure, valid-fake→selected,
  temp/read-only behavior, post-run clean worktree; policy tests validate workflow
  permissions/triggers/caching/artifact rules and manifest/license scans;
  docs/release-checklist tests verify maintainer SDK verification recording. No
  real SDK/binary/network in public tests; optional self-hosted smoke documented/
  approved separately. F02 implements workflows/harness consistent with policy; no
  SDK commit/cache/artifact/public-runner dependency. F01-GAP-38 resolved.
