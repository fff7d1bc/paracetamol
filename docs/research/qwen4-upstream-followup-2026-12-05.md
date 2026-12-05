# Qwen4 35B-A3B upstream follow-up, 2026-12-05

This record preserves the upstream screening done after the failed Q8/MTP
campaign. It maps the faults we measured to public llama.cpp issues and pull
requests, records which of them plausibly apply to `gfx1151`/ROCm, and leaves a
resume checklist for the next attempt. It does not replace the
[Q8/MTP acceptance record](qwen4-35b-a3b-q8-mtp-2026-12-04.md); that record
still owns the measured results and the decision to keep MTP experimental.

All upstream statuses below are a **2026-12-05 snapshot**. Re-check them before
acting; an open PR is not a fix, and a closed issue is not proof that our
failure is resolved.

## Pinned source and post-pin movement

| Item | Value |
| --- | --- |
| Our llama.cpp pin | `74e7f44650e264c311e777cd894e24f9847dc050` |
| Upstream identity | [#33626](https://github.com/ggml-org/llama.cpp/pull/33626) `model: qwen4`, merged 2026-12-03 18:18 UTC |
| Published image | `llama-cpp-ubuntu26.04-rocm10.2-74e7f44-r93` |
| Post-pin merged Qwen4 commit | `a105b192467c`, [#33702](https://github.com/ggml-org/llama.cpp/pull/33702) `qwen4exp : MTP eh_proj as one matmul over all streams and tokens`, merged 2026-12-05 03:13 UTC |
| Open MTP-head fix | [#33778](https://github.com/ggml-org/llama.cpp/pull/33778) `qwen4exp : normalize the MTP hidden input over the full hc*n_embd width`, opened 2026-12-05 06:17 UTC |

Our pin is the **initial Qwen4 merge**, not a later stabilization commit. The
only Qwen4-specific merged change after it that I could find is #33702, a
prefill optimization. The rest of the relevant work is open, closed without
merge, or still unspecified.

This matches the Flash-Next timeline: `qwen4exp` was added in
[#27742](https://github.com/ggml-org/llama.cpp/pull/27742) on 2026-08-26, MTP
followed in [#29761](https://github.com/ggml-org/llama.cpp/pull/29761) on
2026-10-01, and fixes for MTP, unified KV, QSA, chat parsing and HIP prefill
were still arriving in December. Qwen4 proper is newer than all of that.

## Faults we measured

The full matrix is in the [Q8/MTP acceptance record](qwen4-35b-a3b-q8-mtp-2026-12-04.md).
The evidence directories are below the ignored `build/qwen4-full-2026-12-04/`
tree.

| Fault | Evidence | Observed result |
| --- | --- | --- |
| Q4+MTP prefill retrieval miss | `acceptance/q4-mtp-prefill/` | `condition-beta-74000` asked for `record-000684 = VALUE_105416599`, returned the adjacent `record-000685 = VALUE_105424518`. |
| Q8+MTP prefill retrieval miss | `acceptance/q8-mtp-prefill/` | `condition-alpha-74000` returned the same adjacent-record value for the same requested key. |
| Q4 plain deeper retrieval miss | `acceptance/q4-plain-prefill/` | Passed the 74K conditioning cases and failed `condition-epsilon-113600`. |
| Idle KV history lost | `acceptance/q4-mtp-lifecycle/`, `q8-mtp-lifecycle/`, `q4-plain-lifecycle/` | Slot 0 resident prompt tokens fell from 55,465 to 32 after three small slot-1 requests. Reproduces without MTP. |
| Q8+MTP 247K retrieval miss | `acceptance/q8-mtp-history/` | `history-cold` returned the adjacent record value for one of five requested keys. Q4+MTP passed the same suite. |
| Q8+MTP below 128K floor | `acceptance/q8-mtp-perf/`, `q8-mtp-perf-smoke/` | 469.66 pp/s against the 500 pp/s absolute floor. |
| Q4+MTP near the floor | `acceptance/q4-mtp-perf/` | 531.62 pp/s, 38.87 tok/s. |
| Plain 128K controls | `acceptance/q4-plain-perf-smoke/`, `q8-plain-perf-smoke/` | 567.69 and 522.46 pp/s; both passed. MTP adds measurable prefill cost. |
| Engine-smoke coding-short | `engine-smoke/q4-mtp/`, `q8-mtp/`, `q8-plain/` | Q4+MTP returned coherent but incorrect Go; Q8+MTP did not compile; Q8 plain returned wrong values. Q4 plain passed 6/6. The full `coding` acceptance suite passed for both MTP arms. |
| MTP target divergence | `engine-smoke/*/requests.jsonl` | Warmup, retrieval, literal and tool responses were byte-identical between `off` and `mtp`; the long `coding-short` output diverged. |
| Native `QWEN_NARROW_NORM` failures | `native-backend-ops.log` | 471 cases passed, three were unsupported, and 32 `QWEN_NARROW_NORM` cases failed with `ERR = inf > 0.000000000`. |
| Full vision | lifecycle evidence | Lifecycle stops at the idle-history failure before the media cases; full image-history vision is BLOCKED. |
| MTP depth screen | `mtp-depth/q4.json`, `q8.json` | Depth 2 chosen for both; Q4 median 49.80 t/s, Q8 31.61 t/s; depth 2 within 2% of depth 1. |

## Upstream matches

### MTP head and speculative path

| Upstream | Status | Why it matters here |
| --- | --- | --- |
| [#33723](https://github.com/ggml-org/llama.cpp/issues/33723) `qwen4exp MTP hnorm uses per-stream grouped RMSNorm instead of global hc*n_embd RMSNorm` | **open**, 2026-12-04 | Direct hit. `nextn.hnorm` is normalized per HC stream, while vLLM/SGLang normalize the full `hc*n_embd` width. The issue reports lower MTP acceptance; the BF16 evaluation favours the global norm. Backend-independent. |
| [#33778](https://github.com/ggml-org/llama.cpp/pull/33778) `normalize the MTP hidden input over the full hc*n_embd width` | **open**, 2026-12-05 | The proposed fix for #33723. It reports draft acceptance 66.8% → 73.2% on a code copy/edit workload and explicitly says **target output is unchanged**. Expect better MTP usefulness, not a plain-target fix. |
| [#33702](https://github.com/ggml-org/llama.cpp/pull/33702) `MTP eh_proj as one matmul over all streams and tokens` | **merged**, 2026-12-05 | Our pin predates it. It measures MTP prefill as 9–10% slower than no MTP and cuts roughly two percentage points of that. This matches our Q8+MTP prefill gap. It is not enough by itself to reach 500 pp/s. |
| [#33767](https://github.com/ggml-org/llama.cpp/pull/33767) `do not enable pipeline parallelism for the MTP draft context` | **open**, 2026-12-05 | Removes MTP draft-context pipeline-parallel buffers. Reported gains are on multi-GPU; not a single-`gfx1151` fix, but part of the same MTP overhead area. |
| [#33673](https://github.com/ggml-org/llama.cpp/issues/33673) `CUDA illegal memory access with draft-mtp depth >= 2 on Qwen4-35B-A3B, MTP replay path` | **open**, 2026-12-04 | Direct stability hit for our depth-2/MTP choice. Depth 1, `--parallel 1`, `--spec-type none` or disabled graphs avoid it in the report. Comments report the same class on **HIP/ROCm** and tie it to changing verify-batch sizes. |
| [#30368](https://github.com/ggml-org/llama.cpp/issues/30368) `draft-mtp + --kv-unified + --parallel N>1 fails every request with decode: Compute error` | **open**, stale, 2026-10-12 | Same feature combination as both MTP presets and the gateway's four slots. Reported on Metal; still unresolved. |
| [#32560](https://github.com/ggml-org/llama.cpp/issues/32560) `draft-mtp + --kv-unified + -np 8 on HIP: GPU memory access fault when an LCP-reused slot and an LRU-cleared slot start in the same batch` | **open**, 2026-11-18 | Closest HIP match to multi-slot MTP/cache trouble. The follow-up reports `--no-kv-unified` passing 2/2 while `--kv-unified` faults 2/2. |
| [#31392](https://github.com/ggml-org/llama.cpp/issues/31392) `draft-mtp: scheduler rebuild every request; host RSS grows and is never released` | **open**, stale, 2026-10-29 | Relevant to MTP memory behavior and long campaigns. |

### Unified KV, QSA and slot behavior

| Upstream | Status | Why it matters here |
| --- | --- | --- |
| [#32181](https://github.com/ggml-org/llama.cpp/issues/32181) `restrict qwen4exp QSA to a sequence's own cells with a unified KV cache` | **open**, 2026-11-13 | Closest upstream match to our unified-cache slot behavior. QSA scores the whole used cache and masks other sequences later; an idle conversation slows the active one. CUDA data reports 5–10x decode slowdown with two sequences at long context. Not proven to cause the token-count drop, but it is the right area. |
| [#32247](https://github.com/ggml-org/llama.cpp/pull/32247) `QSA decode independent of other sequences in a unified KV cache` | **closed without merge**, 2026-11-14 | The attempt to fix #32181 was not carried. A 2026-12-04 comment says the scoring commit did not make it into follow-up PRs. |
| [#33562](https://github.com/ggml-org/llama.cpp/pull/33562) `server: pause and recompute a request when the unified KV cache is full` | **open**, 2026-12-02 | Could change eviction/recompute behavior when the pool is exhausted. Our idle-history case did not appear memory-bound, so this is a related server-policy change, not a confirmed fix. |
| [#33542](https://github.com/ggml-org/llama.cpp/issues/33542) `ngram-mod: slots are shared without a key check; long prompts lose or get wrong continuations` | **open**, 2026-12-02 | A concrete slot/continuation corruption mechanism, but in the ngram-mod draft path. We did not enable ngram-mod for the Qwen4 MTP presets, so it is context rather than an explanation for our exact runs. |

### Chat parsing, template and deterministic output

| Upstream | Status | Why it matters here |
| --- | --- | --- |
| [#33751](https://github.com/ggml-org/llama.cpp/issues/33751) `Qwen4-35B-A3B: /v1/chat/completions output differs from /completion for the identical rendered prompt; identical with --skip-chat-parsing` | **open**, 2026-12-04 | Directly relevant to our chat-only gate. With default parsing, only 3–4 of 10 greedy prompts matched the completion endpoint; with `--skip-chat-parsing`, 10/10 matched. Reproduced on CUDA and CPU. This is a high-priority local control before blaming the weights. |
| [#33743](https://github.com/ggml-org/llama.cpp/issues/33743) `Qwen4 template cannot disable thinking; reasoning_effort=off returns HTTP 500` | **open**, 2026-12-04 | Our paths use `none`/low/high/xhigh, not `off`, and worked; still shows template/reasoning integration is immature. |
| [#33752](https://github.com/ggml-org/llama.cpp/issues/33752) `Qwen4 tool-call parser swallows the next parameter when a value is empty` | **open**, 2026-12-04 | Tool-parser edge, not our retrieval failure. |
| [#33763](https://github.com/ggml-org/llama.cpp/issues/33763) `Qwen4-35B-A3B on Vulkan: empty output after ~23k-token prompt` | **open**, 2026-12-05 | Vulkan-specific long-prompt degeneration. We measured ROCm, but it shows the long-context path is not stable across backends. |

### Performance and quantization

| Upstream | Status | Why it matters here |
| --- | --- | --- |
| [#33603](https://github.com/ggml-org/llama.cpp/issues/33603) `HIP ~19% prompt-processing regression on gfx1151 since #31617` | **open**, 2026-12-03 | Direct hardware match. First bad commit `278a89cb7`; about -6% at 16K and -20% at 66K, decode unaffected. Our pin includes it. This is a strong candidate for the 128K prefill floor and for Q4 prefill being below older day-1 numbers at long depth. |
| [#33776](https://github.com/ggml-org/llama.cpp/issues/33776) `CUDA sparse flash attention for quantized K/V; qwen4exp QSA decode runs dense with a q4_0 cache` | **open**, 2026-12-05 | Not our `f16` cache, but relevant to future quantized-KV tuning. |
| [#33682](https://github.com/ggml-org/llama.cpp/pull/33682) `CUDA: sparse flash attention decode for a q8_0 K/V cache` | **open**, 2026-12-04 | CUDA, not ROCm. |
| [#33685](https://github.com/ggml-org/llama.cpp/pull/33685) `quant: protect qwen4exp control tensors and floor hc_* to Q8_0` | **open**, 2026-12-04 | Quantization-quality lead. Low-bit `hc_*`/control tensors degrade output; Q4/Q8 conversion policy may need review. Our Unsloth UD quants may already protect some of these, so treat it as a conversion audit item, not a proven cause. |

### Our own gate, not upstream

`QWEN_NARROW_NORM` is a **locally added** test group and kernel hook in
`applications/llama-cpp/hip-qwen4exp-decode.patch` and
`hip-qwen4exp-pipeline.patch`, exercised through upstream
`test-backend-ops`. Upstream has no issue or PR for that op name. The 32
non-finite cases therefore need local patch/test investigation; waiting for
llama.cpp will not resolve them. Keep them BLOCKED/FAIL rather than relabelling
them as a model-content pass.

## What is likely, and what is not proven

- **Upstream-confirmed feature hazards:** MTP depth ≥2 with multiple active
  slots, MTP + unified KV + parallel slots, QSA unified-cache sequence
  isolation, and the MTP head normalization. These are the first things to
  re-test after fixes land.
- **Likely performance causes:** MTP prefill overhead (#33702, #33767) and the
  open `gfx1151` HIP prompt-processing regression (#33603). The latter affects
  more than Qwen4 and is not a reason to change the model.
- **Likely diagnostic cause for deterministic weirdness:** the chat-parsing
  discrepancy (#33751). It is testable without a source refresh and should be
  checked before further model conclusions.
- **Not proven:** that any single upstream issue causes the adjacent-record
  retrieval misses or the idle token-count drop. The mapping is by symptom and
  code area, not by bisection.
- **Ours:** the `QWEN_NARROW_NORM` failures. Do not attribute them to the
  Qwen4 weights or to upstream.

## Resume checklist

1. Re-check the upstream statuses above, especially #33778, #33673, #30368,
   #32560, #32181/#32247, #33603 and #33751.
2. Before any image refresh, run the local isolating diagnostics:
   - render the 74K prompt and compare native `/completion` with
     `--skip-chat-parsing` against the gateway `/v1/chat/completions` path;
   - try MTP depth 1, `--parallel 1`, and a diagnostic `--no-kv-unified` run
     (not acceptance) to separate depth, slot count and unified-cache effects;
   - try resident loading versus the lazy CPU-engram path at 74K.
3. If the upstream MTP fixes are in, refresh the source only as a separate
   reviewed cut, rebuild the image, and rerun the depth screen. Do not fold a
   source refresh into a content or documentation change.
4. Re-run the full required campaign for any tuple that is to be promoted.
   Preserve first attempts; a short PASS is not source-update acceptance.
5. Fix or explicitly BLOCK the local `QWEN_NARROW_NORM` group before claiming
   the native numerical gate.
6. Keep both MTP presets experimental and both recipes launching plain Q4/Q8
   until the required prefill, lifecycle, history and 128K cases pass.

## Evidence

- [Qwen4 Q8 and MTP acceptance record](qwen4-35b-a3b-q8-mtp-2026-12-04.md)
- [Qwen4 initial integration record](qwen4-35b-a3b-integration-2026-12-04.md)
- Private evidence below `build/qwen4-full-2026-12-04/`: acceptance summaries,
  depth screens, engine-smoke requests, native probe logs and gateway logs.
- Upstream links above are public llama.cpp issues, pull requests and commits.
  Status and applicability are a 2026-12-05 snapshot, not a promise.

## Local attribution update (2026-12-05)

The r94 fix record identifies the local triggers for the r90 plain prefill
drop: upstream `7b74cb92d6` (in-place recurrent state) made the non-replay GDN
conv matcher decline silently, and upstream #33380/`7dca4a8d` rewrote the PLE
graph to `im2col`, making the old tap-chain matcher inert. The r94 cut gathers
the conv state and restores the GDN direct kernel; the r95 cut follows the
`im2col` graph and restores the PLE matcher. Neither trigger is #33603; #33603's
first bad commit is already in the r89 baseline.
