# Qwen4exp PLE im2col fusion (r95), 2026-12-05

This record closes the PLE follow-up named by the
[r94 conv-fusion fix](qwen4exp-prefill-fusion-fix-2026-12-05.md). Upstream
`7dca4a8d` (#33380) rewrote `build_ple` to `im2col` plus `mul_mat`, so the
tap-chain PLE matcher stopped firing after the r90 refresh. This cut follows
the new graph and restores the direct kernel. The r90 plain-prefill exception
was already resolved by r94; this is the remaining ~1% conv share.

## Inputs and identities

| Item | Value |
| --- | --- |
| Upstream llama.cpp | `74e7f44650e264c311e777cd894e24f9847dc050` |
| Patches | fifteen, same names and order as r94 |
| Patched source tree | `1fefe6e53fa9e422e078d7d31b2d6c2528e0c354` |
| Image | `localhost/paracetamol:llama-cpp-ubuntu26.04-rocm10.2-74e7f44-r95` = `sha256:46119546f4627dec23e67be9150ecea3fc2a3ca1f180cf7d3e5edaeacf2ac31c` |
| Runtime image | locally built `runtime-ubuntu26.04-rocm10.2-r1` = `sha256:98ce94b9dbcaac844ac09b303bc913124f0a4d78442a9af55764052482aee5e5` |
| Compiler | HIP 7.17.26434, AMD clang 24.0.0git `bdc35841c97ff51400273b91d7bc05c96e19c2d9` |
| Prior tuple | r94 = `4ffdb567...`; plain 128K 708.23 pp/s, 32K 721.83 pp/s |

The runtime identity did not change between the r94 and r95 cuts, so the r95
numbers are not confounded by the runtime rebuild seen in the attribution.

## Diagnosis

The r90 PLE prefill graph is:

`qwen4exp_ple_history` concat `[hist+T, C]` -> reshape `[T+hist, 1, C]` ->
`GGML_OP_IM2COL` (kernel `[4, 1]`, dilation 3) -> reshape `[4, T, C, 1]` ->
`GGML_OP_MUL_MAT` with the `[4, 1, C]` F32 weight -> permute `(2,1,0,3)` ->
cont -> reshape `[C, T, 1]` -> SiLU.

The old matcher looked for four `CONT(TRANSPOSE(VIEW))` taps and rejected at
the reshape into `im2col` (`ple_conv: no fusion, check 11`). The r90 trace
showed the PLE conv as `im2col` 27 calls / 0.417 s at 32K with the local
`ple_conv_kernel` absent; the r89 trace had 16 `ple_conv_kernel` and no
`im2col`. The gap is about 0.4 s at 32K (~1% of prefill).

## Fix

`applications/llama-cpp/hip-qwen4exp-pipeline.patch`:

- `ple_conv_check` now follows the im2col chain and validates every node and
  parameter: the named concat, the `[T+H, 1, C]` reshape entry, the `im2col`
  kernel shape/params, the `[K, T, C, 1]` reshape, the `mul_mat` weight and
  output, the permute axes, the contiguous `cont`, the `[C, T, 1]` reshape and
  the SiLU. The chain is required to be contiguous so one dispatch can skip it.
- The direct kernel is triggered at the `GGML_OP_IM2COL` node and skips through
  SiLU. The concat is still skipped and only its history-store tail columns are
  written, so the cache store runs normally. All other concat readers must be
  tail readers; the alias, overlap, lifetime and closure guards remain.
- The weight is accepted as the `[K, 1, C]` F32 contiguous tensor
  (`w[c*K + k]`), the same layout the kernel already used.
- The kernel accumulates with FMA instead of separate multiply/add, matching
  `mul_mat`'s dot product. Rounding is the only kernel change.
- The tracked CPU fixture and `test-backend-ops` build the im2col graph. The
  CPU fixture keeps its 40 case/160 round and 4 replay case/16 round counts.

The decode path keeps the generic `im2col` (the matcher requires `T >= 256`),
which is why a trace of generated tokens still shows a few small `im2col`
calls. It is not a prefill fallback.

## Acceptance (gfx1151, ordinary gateway unless noted)

- Image build fixtures: `CONV_ROLLBACK_SUMMARY cases=40 rounds=160` PASS and
  `CONV_REPLAY_SUMMARY cases=4 rounds=16` PASS (CPU policy mode).
- Native `test-backend-ops` on ROCm0: `QWEN_PLE_CONV` **14/14 PASS** across
  F16/F32, 1-2048 tokens and the whole-reader negative case;
  `QWEN_PLE_CONV_MUTATION` PASS; `QWEN_GDN_CONV` **8/8 PASS** (one
  unsupported-shape case is reported as unsupported). The fused F32 cases are
  bit-exact against the unfused `im2col` path.
- 32K activation trace: `gdn_conv_direct_kernel` 576 / 0.4596 s,
  `ple_conv_kernel` 16 / 0.0139 s, `ple_concat_tail` 16,
  `gdn_concat_tail` 576 / 0.012 s. The prefill window has no `im2col`; the ten
  remaining calls are two at model load and eight during the 8-token decode.
  The traced 32K prefill is 799.77 pp/s (diagnostic, not a timing arm).
- Flash-Next plain 128K `perf-128k`: **731.40 and 739.41 pp/s** over 130,852
  tokens (mean **735.41**), 64-token decode 19.36 and 19.69 tok/s. Against the
  r89 719.13 baseline this is **+2.26%, PASS** against the 5% relative gate;
  against r94 708.23 it is about +3.8%. The absolute floors are 500 pp/s and
  5 tok/s.
- Flash-Next plain `short`: **12/12 PASS**.
- Lifecycle, coding, history, Qwen4 and DFlash2 suites were not rerun for this
  cut. Their r94 outcomes remain recorded; the changed path is PLE prefill
  only. This record does not relabel them.

## Limitations / follow-ups

- The decode path intentionally stays on upstream `im2col` (`T < 256`).
- The PLE conv is a small share of prefill; the measured gain is inside the
  repeatability band, so the direction is supported but not a large win.
- The runtime pin remained open for this cut: the runtime still resolved from
  the moving `whl-next` index. Resolved by the
  [r96 runtime pin](rocm-runtime-pin-2026-12-06.md); the r95 image remains
  the historical measurement on `98ce94b9`.
- `gfx1150`, `gfx1200` and `gfx1201` acceptance remains deferred. The fusion
  is enabled on `gfx1151`.
- The Qwen4 lifecycle idle-history failure and the experimental MTP presets
  are unchanged. DFlash2 `short` keeps its documented no-thinking failure.

## Evidence

Private, below ignored `build/prefill-im2col-2026-12-05/`:

- `stageB-build-final.log`, `host-build-final.log`, `tier1-final.log`;
- `native-ple-tests.log` (the ROCm0 `test-backend-ops` output);
- `trace-final-32k/` (kernel trace and stats) and `trace-final-32k.json`;
- `acceptance-perf-final/` and `acceptance-perf-final-b/`;
- `acceptance-short-r95/`;
- `builder-image.log`, `gateway-final.log`.

The source worktree branches are `pipeline-im2col` (this patch) and
`full-im2col` (all fifteen patches) in `build/stageB-worktree`.

## Verdict

**Accepted for the tested Strix Halo plain Flash-Next tuple.** The PLE
im2col matcher is active in prefill, the 128K mean is 735.41 pp/s against the
r89 719.13 baseline (+2.26%, PASS), and the native fusion cases are bit-exact.
The r94 record remains historical; its PLE follow-up is resolved. Decode,
Qwen4, DFlash2 and the other GPU classes are not relabelled; the runtime pin is
resolved by the [r96 cut](rocm-runtime-pin-2026-12-06.md).
