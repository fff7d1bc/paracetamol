# llama.cpp PR screening, 2026-11-22

This record covers the post-r79 screening of two unmerged PRs and the
long-context/prefill baselines used to judge them. It does not change the
accepted tuple or replace source-update acceptance.

## Scope and identities

- Accepted base: `e300919cc704ddde3a8a8346a8714f57eeeee71b`, tree
  `3feef8890541d6aea680114e71b56599841b268d`, image
  `llama-cpp-ubuntu26.04-rocm10.1-e300919-r79`.
- Hardware: `gfx1151` Strix Halo, 128 GiB unified memory, no swap.
- Policy: F16 KV, four slots, 262144-token pool, batch/microbatch 2048,
  DFlash2 greedy depth three, managed sampling.
- Requests: frozen 32K and 102,698-token prompts, `cache_prompt:false`,
  `reasoning_effort:none`, seed 42, 60 generated tokens.
- Predeclared rules: reject a regression above 10% time/token; claim an
  improvement only at 5% or more outside the baseline range. Quality required
  no new short-suite failure.

## Baseline

| Cell | Prompt tok/s | Decode tok/s |
| --- | ---: | ---: |
| plain 32K | 782.59 | 21.81 |
| plain 100K | 709.63 | 20.41 |
| DFlash2 32K, steady | 797.12 | 40.93 |
| DFlash2 100K | 712.56 | 48.22 |

At 100K DFlash2 the minimum MemAvailable was 18.1 GiB, GTT peaked at 97.6 GiB,
VRAM at 0.2 GiB and swap stayed at zero. The 8 GiB guard was not approached,
but the headroom is below the 32 GiB review trigger.

## Results

### PR 32455 — FA split for gfx11

The 13-line patch applied cleanly to the r79 stack. Image
`a27c8a95bad563bc7ca3d4f986d334ad399159da9098c6d06b86bb972ff201d9`,
tree `9e159a6394fa7e800c33cc28bdded71b31833a7d`.

- Short suite, plain and DFlash2: PASS 12/12 each.
- FLASH_ATTN_EXT F16 K/V numerical group: 1925/1925 passed, 982 unsupported
  layouts retained, zero failures.
- Paired 32K decode: plain +1.19%, DFlash2 +1.27%; prefill within noise.
- Paired 100K DFlash2 decode: 48.63 vs 48.85 tok/s (−0.44%), neutral.
- The PR’s 5–13% gains were measured on dense models at 4K/8K. They do not
  reproduce on the managed Qwen4Exp 32K/100K workload.

Decision: **REVIEW, not carried**. No consistent gain at the workload and
context lengths this project uses; no quality issue was found.

### PR 32224 — few-row MMQ for RDNA3.5

The patch applied cleanly after the r79 stack and the shared MMQ activation-sum
CPU fixture still passed. Image
`3bbea91a652f8f11a144b8e9d869948fcc18bf3c5f340a4f521b82d5f76d387b`,
tree `50df6aec99902fd60d9ed04903f65dce450b051b`.

- Short suite, plain and DFlash2: PASS 12/12 each.
- Numerical: MUL_MAT 376/376, MUL_MAT_ID 111/111, MUL_MAT_FUSION 1602/1602,
  MUL_MAT_ADD 168/168; unsupported cases retained, zero failures.
- `llama-bench -p 576 -ub 3,4,8,12,16` deltas: +0.22%, −0.05%, +0.66%,
  +0.42%, −0.23%. The real DFlash2 ub4 path is flat.
- Gateway decode differences are within session noise; paired 100K DFlash2
  was 48.86 vs 48.66 tok/s (+0.4%).
- On HIP, the local `ggml_cuda_qwen4exp_q8_matvec` path is attempted before the
  few-row MMQ dispatch, so the managed Qwen4Exp MoE workload does not inherit
  the dense-model gain even where the kernel is eligible.

Decision: **REVIEW, not carried**. No proven benefit on the managed path.

### MMQ activation-sum compatibility recheck

A no-compat test image (`2e8569d966d19d793c670ef2ac56ef339748e210b3e95e84adb1047555e850b2`,
tree `fdd859cc9cbbf0bba047c266a74b6975aacdb4a4`) removed the temporary
`hip-mmq-activation-sum-compat.patch` while keeping the rest of the r79 stack.
Both plain and DFlash2 short suites failed the same exact replay,
`off-replay-seed-42`, with `ALDER_937261\n</think>\n\nALDER_937261` — the
correct value followed by the closing tag and the value again. This is the
same regression that motivated the compat patch, reproduced on `e300919`.

The compat patch is a numerical-trajectory requirement, not a performance
lever. It stays until the unchanged replay and the broader removal gate pass.
The r79 trace also shows the local Q8 prefetch path active as the largest MMQ
kernel (20.2% of kernel time, `prefetch=true`), while Q4_K/Q5_1 `J=32` kernels
account for another 22.6%; the latter are the concrete targets for #31751 and
#26621.

## Audits

- #29166: the targeted `set_input_qsa`/`bid_cell`/`blk_bias` API is not present
  in `e300919`; the report is superseded. No reproducer applies.
- #32299/#32297: the local QSA prefill/decode kernels canonicalize and sort
  unordered selections before attention (`qsa-decode.cu` lines 101–135,
  `qsa-prefill.cu` lines 18–46). The managed path is insulated.
- #31274: memory headroom is below the review trigger; test when a reviewed
  head is available.
- #32045: closed as an Eagle3-only path; the sustained DFlash2 ROCm test showed
  no symptom (see `build/llama-refresh-20261122/dflash2-rollback-test`).
- No carried patch has a merge-ready upstream replacement at this date. The
  quantized-KV patch has no exercised path under F16 KV and remains an optional
  capability / retirement candidate rather than a proven managed path.

## Prefill attribution

A rocprofv3 trace of the prefill suite found MMQ/quantized matmul at 51.27% of
kernel time, other kernels 22.75%, QSA 11.58% and normalization 8.39%. The
MMQ trigger is clearly met, so #26621 (cache-set aliasing) and #31751 (J=32
register spills) deserve test arms once reviewed heads exist. Traced time is
attribution only, not a rate.

## Follow-up finding and fix

Managed model mounts used the shared `:z` suffix even though the content
installer already gives managed bytes the shared SELinux label. Reapplying
`:z` changes ctime even when the label value is unchanged, and the verification
receipt includes ctime; a later gateway start therefore reported managed
content unverified. Diagnostic commands that mounted the whole models tree
with `:Z` made the same problem worse.

The fix mounts installer-labeled managed content read-only without a relabel
suffix (`:ro`). External/local model files still use a file-scoped `:z` because
they are not installer-labeled. A gateway model load now leaves the managed
file ctime and label unchanged, and `content status` remains ready without a
refresh. Do not weaken receipt checks to work around this class of issue.

## Coverage limits

One `gfx1151` host; two frozen prompt depths; two unmerged PR heads; no full
backend matrix or physical-span claim (the trace host-span line was not
observed). The decisions are about the managed Qwen4Exp path, not dense models
or other hardware classes. Private evidence is under
`build/llama-pr-screening-20261122/`.
