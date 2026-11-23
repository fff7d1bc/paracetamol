# Gufo-laguna GPU-only Flash-Next evaluation

Dated 2026-11-23. Scope: regular Qwen3.8 Flash-Next Q4_K_XL on `gfx1151`,
F16 KV, 262144 context, one xhigh session, DFlash2 draft. Evaluation only;
no managed application, catalog change or host setting changed.

## Source and build

The archived `fewtarius/gufo-laguna` fork (MIT), commit
`442f251b3bddeaa80c72b680e5946e692f4c57d2`, built from a scratch recipe
derived from the tracked gufo-recheck fragment. The recipe changed only the
source URL and both commit pins; stages, base images and versions stayed
inherited. The build used the project ROCm 10.1 runtime, `gfx1151` only,
with the NPU option off (the default stub path). Image ID
`87f3de04187e640eb0c5b92d5a8538455e859b09f5e6746b4774718d9b52ae13`.

The backend ran rootless, read-only, capability-free, with
`no-new-privileges`, private networking, loopback publication and only
`/dev/kfd` plus `renderD128`. The four target shards, BF16 projector and
Inco DFlash2 draft were mounted individually and read-only. Flags:
`--sessions 1 --context 262144 --think on --reasoning-effort xhigh
--preserve-thinking on --cache-ram-bytes 8589934592 --speculative dflash2
--dflash-model ...`.

## Matched wall clock

Requests are the frozen mixed retrieval and copy fixtures used for the
llama.cpp copy-first screen. Gufo was measured directly on its OpenAI
endpoint.

| Cell | llama.cpp wall | gufo wall | llama prefill | gufo prefill | llama decode | gufo decode |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| mixed 32K | 46.1 s | **20.0 s** | 738 | **1,750** | 40.0 | **50.0** |
| mixed 100K | 150.4 s | **58.9 s** | 689 | **1,763** | 47.0 | **88.6** |
| repeat 32K | 117.5 s | **50.8 s** | 724 | **1,779** | **135.1** | 114.5 |
| code rewrite 32K | 64.8 s | **29.6 s** | 736 | **1,781** | 74.0 | **90.0** |

Prefill is 2.37x to 2.56x faster. On the synthetic repeat cell the
llama.cpp copy path keeps a decode lead; gufo is faster on the mixed and
code-rewrite cells and much faster on thinking-heavy coding.

## Coding at 32K

Two tracked tasks with the v2 protocol, one sample each:

| Task | llama.cpp copy wall | gufo wall | llama decode | gufo decode | llama grade | gufo grade |
| --- | ---: | ---: | ---: | ---: | --- | --- |
| go-first | 351.3 s | **259.2 s** | 31.6 | **52.1** | PASS | PASS |
| go-repair | 389.4 s | **263.6 s** | 30.6 | **51.7** | PASS | PASS |

Both engines returned a single code JSON object and passed the 71-case
`go-merge-unique-v1` grader. Gufo was 1.36x and 1.48x faster in wall time,
mostly from a higher decode rate on long thinking.

## Quality

- The tracked gufo-recheck regressions passed: literal XML, literal plus
  one `read` call, and the SSE variant.
- Both coding outputs passed the real CPU grader.
- No retrieval, tool or protocol failure appeared in these bounded runs.

## What explains the gain

- Prefill: the engine's grouped matrix-core GEMM, expert tiling and side
  streams, not the NPU. The NPU was off.
- Decode: DFlash2 with the fork's confidence cut (verify only the prefix
  above the selector-confidence threshold) and prompt lookup. Gufo's decode
  is slower than our copy path on pure repeated text but faster on thinking
  and mixed work.

Portable candidates for llama.cpp, in order:

1. DFlash2 verify-prefix confidence cut, if the managed draft exposes a
   usable confidence signal. It targets the 31-to-52 tok/s thinking gap.
2. The prefill design: shared-expert side streams first, then a
   routed-expert GEMM spike.

## Decision

The GPU-only arm clears the predeclared gate: quality parity and more than
25% prefill. Keep it as measured evidence only, per the agreed scope. No
application was added, no host setting changed, and the NPU arm remains
gated on explicit approval.

## Limits

- One sample per coding task; the tracked suite's full protocol was not
  re-run on gufo.
- The direct endpoint used gufo's default sampling (`min_p=0`) rather than
  the managed `min_p=0.05`; the quality regressions went through the proxy
  with managed sampling.
- The fork is archived and its engine differs numerically; this is not a
  claim of unchanged-arithmetic parity.
- Memory at 100K was not sampled beyond the load-time observation
  (96,069 MiB device used, 26,258 MiB host available).
