# DFlash2 prefill after the 33aeb17 refresh, 2026-11-25

This record follows the [r83 refresh](llama-cpp-refresh-2026-11-24.md). It
investigates the apparent DFlash2 prefill regression in the r82 campaign and
tests two targeted recoveries. Neither met the focused gate; r83 remains the
accepted baseline with the residual documented here.

## Symptom

The r82 campaign measured DFlash2 32K prefill at 42,092.72 ms / 781.7 tok/s
on the r81 baseline and 44,853.63 / 44,592.41 ms / 733.6-737.9 tok/s on the
candidate. The predeclared 10% tolerance let that pass. Plain prefill was flat.

Fresh matched observations showed a host fast/slow mode, so the comparison
was repeated:

| Observation | Prompt | Time (ms) | tok/s |
| --- | --- | --- | --- |
| r81 baseline DFlash2, kit #1 (A1) | 32903 | 44,663.52 | 736.7 |
| r81 baseline DFlash2, kit #2 (A2) | 32903 | 42,169.49 | 780.3 |
| r81 baseline DFlash2, kit #3 (A3) | 32903 | 42,656.09 | 771.4 |
| r83 DFlash2, kit #1 | 32903 | 44,570.03 | 738.2 |
| r83 DFlash2, kit #2 | 32903 | 44,553.21 | 738.5 |
| r81 baseline DFlash2, direct fresh | 32903 | 41,741.34 | 788.3 |
| r81 baseline DFlash2, direct warm | 32903 | 42,130.52 | 781.0 |
| r83 DFlash2, direct fresh | 32903 | 44,068.02 | 746.6 |
| r83 DFlash2, direct warm | 32903 | 43,750.91 | 752.1 |

The baseline is bimodal (about 42.2 or 44.7 s); r83 is consistently at the
slow value. The interleaved direct harness (same request, one slot, same
router preset) measured the baseline fast and r83 slow back to back, so the
gap is image-specific, not only run order. Plain prefill remained flat in
matched runs (r83 42,813.82 ms vs r81 42,960.75 ms, 0.34%).

## 100K prefill throughput

Direct one-slot harness, a 100,010-token prompt, one warm request then the
measured cold prompt, ABBA per preset. The values are the server's
`prompt_per_second`; both samples are shown with their mean.

| Preset | r81 baseline (pp/s) | r83 (pp/s) | Mean delta |
| --- | --- | --- | --- |
| Plain | 789.8, 754.4 (772.1) | 764.4, 745.3 (754.8) | -2.2%, inside the host fast/slow spread |
| DFlash2 | 788.8, 755.9 (772.3) | 739.6, 731.0 (735.3) | **-4.8%**; every candidate sample is below every baseline sample |

The DFlash2 100K loss matches the 32K residual and the replay-convolution
attribution. The plain 100K pair is inconclusive at this sample count; the
matched 32K plain prefill was flat. `benchmark llama-cpp speculative` refuses
this preset (stream-token-embedding with the reviewed depth-3 DFlash tuple),
so these direct probes are the current 100K evidence. The four-request
100K/ABBA and decode matrix remains deferred.

## Recovery attempts

1. **Tiled GDN on the empty-pending replay prefill (r84).** The tiled kernel
   was disabled by `if constexpr (!KDA && !replay)`. The gate was extended to
   allow replay ops with `keep=false` and all pending counts zero.
   A private diagnostic build printed the replay-op state for the 32K
   prefill: `keep=0 nrep0=0 ntok=135/2044 nseq=1 H=48 Sv=128 tiled=1`.
   The tiled kernel *is* selected. DFlash2 32K prefill stayed at 44,489.48 ms.
2. **Pending-input store omission (r85).** The replay graph stores k/v/g/beta
   into the pending cells even when `keep=false`; the stores are dead. The
   `store_inputs()` call was made conditional on `keep`. DFlash2 32K prefill
   stayed at 44,482.41 ms (direct 43,750.91-44,068.02 ms). The no-op means the
   stores were already fused or skipped, not the cost.

r84/r85 DFlash2 short 12/12, lifecycle 18/18 and coding both tasks PASS; plain
short and prefill kept the known r83 behavior. The images and diffs are
private evidence.

## Attribution

The remaining structural difference is the **convolution fusion**. Under
`rs_replay`, upstream builds the conv input as:

```text
cols = concat(get_rows(hist, window), x, dim=1)      // [channels, n_conv + T]
conv_input = cont(transpose(cols))                   // [n_conv + T, channels]
```

The model names that `CONT` result `qwen4exp_gdn_history`. The scoped
convolution matcher in `ggml/src/ggml-cuda/gdn-conv.cu` requires the named
node itself to be a `GGML_OP_CONCAT` with the time-first layout
(`state [3, C]` plus `transpose(x)`), and checks the whole-graph/tail
readers. The replay shape fails that first check, so the fused
`gdn_conv_direct` path cannot fire for the whole DFlash2 run and the generic
`SSM_CONV` path is used. The r81 rollback graph used the model's normal
time-first conv builder, so the matcher fired.

The GDN tiled kernel is active (diagnostic above), so the residual is the
convolution path plus any remaining replay-graph bookkeeping, not the GDN
dispatch or the dead stores. The exact kernel-time split was not measured;
the trace protocol would provide it.

## Decision

- Reject r84/r85 against the focused gate (DFlash2 32K within 2% of r81).
  The two changes are performance-neutral; they are not committed.
- Keep r83 as the accepted baseline. Its DFlash2 prefill residual is about
  4-5% against the r81 fast mode and is documented in
  [llama.cpp maintenance](../llama-cpp-maintenance.md).
- Retain the r84/r85 images, worktrees, build logs, direct/diagnostic evidence
  and `build/llama-refresh-2026-11-24/r84-r85-working.diff` privately.
- Revisit condition: extend the conv fusion to the replay graph (or adopt an
  upstream replay-aware conv path) and pass the focused gate.

## Follow-up scope

A new plan should:

1. Match the replay conv graph (channels-first `concat` + `transpose`/`cont`,
   window from `get_rows`, tail store into `hist_dst`) and adapt the fused
   kernel or build the time-first replay graph when the fusion is eligible.
2. Keep the existing lifetime, alias and whole-reader guards; add a replay
   variant to the conv-rollback native fixture and observed kernel activation
   from the trace protocol.
3. Re-run the focused DFlash2 32K/100K prefill and decode matrix with ABBA and
   the 2%/3% tolerances; retain the no-thinking scope rule.
4. Reconsider the tiled-GDN replay gate and pending-store omission only as part
   of that measured change, not as standalone no-gain patches.

## Follow-up outcome (r86)

The time-first replay layout was implemented and kept: it restores the fused
`gdn_conv_direct_kernel` for eligible replay shapes, the native replay fixture
passes with the matcher dependency callback, and a direct one-slot
`rocprofv3` trace observes the fused kernel. The formal managed 128K
comparison is REVIEW rather than PASS (a 1-2.5% prompt-processing improvement
inside the host spread), and the accepted 128K anchor remains r83. A direct
`--parallel 4` diagnostic did not expose the replay builder for full
2048-token prompt ubatches, so the managed four-slot full-batch path remains
open. The tiled-GDN and pending-store attempts remain measured no-gain. See
[replay convolution fusion](llama-cpp-replay-conv-fusion-2026-11-25.md).

## Evidence

`build/llama-refresh-2026-11-24/fast-gate/*dflash2*`,
`direct-prefill/*`, `diag/*`, `tree-r84`, `tree-r85`, `r84-build.log`,
`r85-build.log`, `gdn-diag-build*.log` and `r84-r85-working.diff`.
