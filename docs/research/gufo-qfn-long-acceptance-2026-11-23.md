# Gufo Flash-Next long-context acceptance

Dated 2026-11-23. Scope: source-built maintained gufo with MTP, regular and
Huihui abliterated Qwen3.8 Flash-Next Q4_K_XL, `gfx1151`, four target shards plus
MTP sidecar, 262144 context. This is the long-context gate that follows the
[v0.35.0 MTP recheck](gufo-mtp-recheck-2026-11-23.md). Evaluation only: no
managed application, catalog entry, default engine or host setting changed.

## Source and build

Pinned `gufo-org/gufo` v0.35.0, `0260e1162f8713caee4d3f4ff77e017de7165f9c`
(MIT), built from a scratch template derived from the tracked
retired gufo-recheck kit (see the [Gufo retirement](gufo-retirement-2026-11-24.md)). Image ID
`8e58aa348280bc095e7ec8585d06e953069747db61e9a2f31d74930a8fd9b0c4`, built
against the project ROCm 10.1 minimal runtime, `gfx1151` only.

The build applies a local CMake patch that adds `GUFO_BUILD_NPU_XRT`
(default ON), guards the top-level XRT lookup and the `gufo_npu_xrt` module, and
configures with it OFF. That is a build-scope change, not an NPU feature: no
XRT, no NPU runtime, no prebuilt binary or package. Ubuntu `cargo`/`rustc` build
the Rust core. The patch is our own three-hunk change against the MIT-licensed
source and has no upstream review.

Model bytes were the already-verified Unsloth UD-Q4_K_XL shards and BF16
projector from the content catalog, plus the retained shared-Q8_0 MTP sidecar
at `build/gufo-recheck-20261105/sidecar-data/content/llama-cpp/models/`:
`mtp-Qwen3.8-Flash-Next-shared-Q8_0.gguf`, 2,786,568,256 bytes, SHA-256
`5ff54097406a905cf3a724c709124ceb0e3e10235ee862298969e91c96fa96e6`,
from Unsloth revision `38bb39ee97821de2c9009abb7e93950eec396e66`. The sidecar is
not catalog-managed yet; it is a retained experiment copy.

The Huihui arm reused the installed abliterated v2 shards and matching BF16
projector, and the same sidecar. Its content receipts were stale; a normal
installer pass with an explicit license acknowledgment refreshed them without
downloading bytes. Both repacks remain `NOASSERTION`.

## Runtime

Rootless, read-only, capability-free, `no-new-privileges`, private networking,
loopback publication, only `/dev/kfd` and `renderD128`. One session:
`--context 262144 --think on --reasoning-effort xhigh --preserve-thinking on
--cache-ram-bytes 8589934592 --speculative mtp --mtp-model ...`.

The regular model ran through the experimental gufo-recheck proxy on a private
loopback port, so managed sampling and the typed request report applied. That
proxy serves the regular policy identity only. The Huihui arm therefore used
direct endpoint requests carrying the same sampling values; it has no gateway
request report, and an earlier proxy attempt returned protocol errors for every
case. Its retained responses and grader outputs are in the same evidence
directory.

## Frozen protocol

The tracked v2 long fixtures at 32,768, 131,072 and 247,000 target tokens were
prepared once by native tokenization and are byte-identical to the retained
copies used earlier:

| Fixture | SHA-256 |
| --- | --- |
| `fixture-32768-v2.json` | `cd3126077f27580c99465399b0bca9edd675e1e719677a321a24331edfd5e456` |
| `fixture-131072-v2.json` | `3ec8bcda6c16399189d63cf504f1ed69835424b2f226ee64ac39091f7d31a7cd` |
| `fixture-247000-v2.json` | `fa098985152b0187a540d6f52a213bc47a0238230eb646a166cc9c37a6806abd` |

Each depth runs the same nine cells: cold retrieval of six keys, an identical
repeat, a true append, a late edit, two fixed-256 timing cells, the literal XML
regression, and the literal-plus-one-`read` regression in both non-streaming and
SSE form. Oracle and protocol errors are counted per cell; nothing is inferred
from adjacent cells.

## Regular model result

Zero oracle errors and zero protocol errors in all 27 cells across the three
depths. The six fixed-256 timing cells are not quality-evaluated by design. The
six-key answers were exact in the cold and repeat cases, and the append and
late-edit cells edited or extended only the intended values.

| Depth | Cold wall | Prompt tokens | Prefill tok/s | Decode tok/s | Accept |
| --- | ---: | ---: | ---: | ---: | ---: |
| 32K | 23.0 s | 33,007 | 1,786 | 73.3 | 257/284 |
| 131K | 88.4 s | 131,313 | 1,687 | 69.8 | 558/636 |
| 247K | 166.4 s | 247,241 | 1,600 | 69.5 | 623/699 |

The identical repeat reused the full prefix (`prompt_n` 0 at 32K, 5 at the
deeper depths), returned the same answers, and decoded at 68.8 to 73.2 tok/s.
The late edit at 247K reprocessed 185,801 tokens in 123.9 s. Fixed-256 decode
falls from 50.6 tok/s at 32K to 44.7 at 247K, which is the expected
long-context KV cost. Both literal/tool regressions passed at every depth,
including the SSE variant.

A separate run of the three frozen kit regressions on this image passed all
three (3.8 s, 11.1 s and 11.6 s through the proxy), and two tracked 32K coding
tasks passed the real 71-case grader. Those runs and their wall clocks are
recorded in the [MTP recheck](gufo-mtp-recheck-2026-11-23.md) update and are not
repeated here.

Matched frozen cells used for the earlier engine comparison reproduce that
result within a few percent:

| Cell | Wall | Prefill tok/s | Decode tok/s | Draft accepted |
| --- | ---: | ---: | ---: | ---: |
| mixed 32K | 18.6 s | 1,840 | 78.5 | 49/64 |
| mixed 100K | 59.2 s | 1,754 | 96.2 | 51/56 |
| repeat 32K | 50.8 s | 1,785 | 111.0 | 448/448 |
| code rewrite | 29.6 s | 1,800 | 87.9 | 438/492 |

The matched llama.cpp reference remains the dated copy-first screen, not a
same-day rerun: prefill 689 to 738 tok/s, so this build keeps a 2.3x to 2.6x
prefill advantage. On the synthetic repeated-text cell llama.cpp still decodes
faster (135.1 versus 111.0 tok/s here); gufo leads on mixed and thought-heavy
work. Copy-first is currently an experimental llama.cpp preset, so that decode
comparison is not the current default path.

## Huihui abliterated result

| Cell | Result |
| --- | --- |
| 32K retrieval, cold | exact, 1,829 prefill tok/s, 69.4 decode tok/s |
| 247K retrieval, cold | exact, 151.5 s prefill = 1,632 tok/s, 78.4 decode, 323/354 accepted |
| literal XML | pass, exact literal |
| literal then `read` | pass, exact literal plus exactly one `read` call |
| `go-first`, seed 42 | **compile failed**, 13,796 tokens, stop, truncated file |
| `go-repair`, seed 42 | PASS, 71/71 cases, 36.9 s |
| `go-first`, fresh seed 1234 | PASS, 71/71 cases, 155.4 s |

The 247K response took 156.6 s of engine time. The `go-first` sample ended with
`finish=stop` after 257.0 s, not at a token or context limit, leaving
`MergeSortedUnique` unclosed; the real CPU grader rejected the incomplete
source. A fresh seed produced complete code that passed. One sample per task
cannot decide whether this is a sampling tail or a repack-specific weakness, but
it prevents a clean coding claim for the Huihui route.

## Concurrency

Four sessions, distinct 2,342-token prompts, 128 output tokens each, seed 42.
Two back-to-back rounds on one loaded server:

| Round | Cache | Group wall | Aggregate | Per request |
| --- | --- | ---: | ---: | --- |
| Cold | 0 prefix tokens | 12.18 s | 42.0 tok/s | 11.5–12.2 s |
| Repeat | 2,342 tokens reused | 6.03 s | **84.9 tok/s** | 5.4–6.0 s |

The second round proves real prefix reuse in four simultaneous slots and
isolates decode: it prefills nothing. It is therefore not an end-to-end gain.
The historical accepted llama.cpp four-worker screen (1,024 generated tokens,
cached decode) measured 40.9 tok/s; the workloads differ in generated tokens per
client, so this is directional, not a matched benchmark.

## Memory

During the 247K sessions the host reported about 24 GiB `MemAvailable`, about
96.6 GiB of GTT in use and no swap. The reading was an operator observation at
the time, not a scripted sample; no OOM, reclaim storm or eviction appeared in
the run.

## Decision

The regular model clears the long-context gate: exact retrieval and no tool,
protocol or edit failure at 32K, 131K and 247K. The maintained v0.35.0 release
is therefore a credible candidate for an explicit opt-in second application,
with llama.cpp remaining the default.

Not yet decided or done here:

- the source recipe and its GPU-only patch are not tracked project build units;
- the MTP sidecar is not a catalog artifact and has no installed receipt;
- there is no engine-qualified routing, residency rule or wrong-engine error;
- the Huihui coding route stays REVIEW until repeated samples are graded;
- the NPU path was neither built nor tested.

Every one of those is a prerequisite before an application or default change.

## Limits

- One host, one `gfx1151`, one seed per cell, one coding sample per task and
  model. This does not estimate a general error rate or rank engines.
- The Huihui arm bypassed the proxy because the proxy serves only the regular
  identity; it has no managed request report and used hand-written sampling
  values.
- The concurrency pair measures one workload; aggregate rates do not include
  prefill in the reused round and must not be compared to sums of per-request
  rates.
- No vision, image, audio or tool-schema stress was run. The visual projector
  was mounted but not exercised.
- The Huihui literal/tool cells were judged from the retained responses, not by
  the automated long-fixture oracle used for the regular model.
- The llama.cpp numbers cited above belong to their dated records and images,
  including an experimental preset; they were not re-measured today.
- The MTP sidecar is a retained private experiment copy. Its provenance is
  recorded, but it has not been through the normal content installer.
- No NPU build, module, driver or clock setting was involved; the NPU is absent
  from this image by configuration.

## 2026-11-23 follow-up: direct-server sampling

The acceptance above ran the regular model through the developer proxy, which
supplied the managed `qwen3.8-flash-next` thinking policy. The first managed
`run gufo server` smoke did not: with gufo's own model/thinking sampling
defaults, the unmodified frozen literal-then-read request returned fourteen
`read` calls and no visible content, and the literal XML case passed. This is
the same repeated-call failure mode recorded for the older MTP path, so gufo's
defaults are not quality-equivalent to the reviewed policy.

Sending the same request with `temperature 1.0, top_p 0.95, top_k 20,
min_p 0.05, presence_penalty 0.0, repeat_penalty 1.0` passed with one `read`
call, the exact literal and 466 generated tokens, matching the proxy run.

The managed entrypoint now receives exactly those values from the preset's
`qwen3.8-flash-next` thinking defaults, and the rebuilt image was retested on
the ordinary direct command:

| Case | Result |
| --- | --- |
| frozen literal XML | exact literal, stop, 4.0 s, 82/112 draft accepted |
| frozen literal then read | exact literal, one `read` call, 11.1 s, 216/311 accepted |
| 32K retrieval, seed 42 | exact six keys, 33,007 prompt, 1,803 prefill, 73.3 decode |

The direct server therefore matches the accepted thinking-mode evidence when
the request omits sampling values. It does not implement the separate
non-thinking policy; that remains the gateway's responsibility once gufo is a
gateway backend. Clients may override every value, and the entrypoint does not
hardcode them: `run gufo server` reads the preset's policy and passes it
through.
