# Offline projection of the paired Flash-Next campaign, 2026-12-25

The [r103 run](llama-cpp-flash-next-2026-12-24.md#flash-next-comparison)
would have reached REVIEW after about 54 minutes of active checks under
the [revised schedule](../../tools/llama-acceptance/runner.md). The full
selection would also have ended at REVIEW, with **three additional
retrieval failures**. Keep the longer checks during qualification.

## Evidence and method

Use the [recorded inputs](llama-cpp-flash-next-2026-12-24.md#inputs)
for the final Flash-Next comparison only. A was `0bc838c7-r98` and B
was `38eff130-r103` on the same Linux 7.3.10 boot and ROCm 10.2.0
Strix Halo host. Both regular 125B UD-Q4_K_XL plain and greedy depth-three
DFlash2 used four slots. Preserve the two native failures, eight declared
exceptions, history and prefill selection, 10% conditioned prefill tolerance
and 5% performance gate.

1. Verify the original plan, progress and attempt digests offline.
   The v1 status outputs for r100, r101, r102, shared r103 and the final
   r103 comparison matched the original reports byte for byte.
2. Recompare the [first 128K ABBA blocks](llama-cpp-flash-next-2026-12-24.md#128k-timings)
   from the saved evidence. Each verdict and its messages stayed unchanged.
   On plain and DFlash2, generation time per token changed by +0.07% and
   +0.60%. Even the slowest candidate versus the fastest control stayed
   below 5% for both prompt and generation. Neither arm's spread exceeded
   that limit. The comparator retained both REVIEWs without requesting
   quiet repeats.
3. Replay the scheduler in memory with the recorded results grouped by
   preset and suite. Preserve each group's internal order, diagnostic
   enumeration and comparison inputs. Check that the selected comparisons
   still refer to the same observations. Sum each included attempt's
   finish time minus start time. Leave all original evidence untouched.

| Work | Active time |
| --- | ---: |
| Original 18 groups, 64 attempts | 3 h 58 min 53 s |
| Eight-token 128K diagnostics covered by full observations | 14 min 30 s |
| Two quiet repeats including comparisons | 29 min 14 s |
| Projected shadow decision after 33 attempts | 53 min 41 s |
| Projected 16 groups, 48 attempts including the shadow checks | 3 h 15 min 09 s |

The projection saves about **44 minutes** on this run. The later failures
were DFlash2 `history-populate` and both presets' `condition-epsilon-113600`.
Each matched the fresh control. All remain FAIL and block their dependent
comparisons. The shadow checks already included the 128K timing reviews,
the native failures and the DFlash2 short replay misses.

Two separate offline checks reproduced the recorded preparation results.
The [patch replay](../llama-cpp-patch-maintenance.md#2-replay-in-a-disposable-source-checkout)
matched all 16 patch names, SHA-256 digests and before/after trees, ending
at `b9c7e8537bc41f2a2f2d8a46893554ebf4b1bcd5`. The tiny CPU worker
comparison detected r102's added `--prompt-hints` argument against r98
and accepted r103's argument list with just the ephemeral port normalized.

## Limits

This estimates active time under a different order with the old durations
held fixed. No inference ran for the projection. Host conditions, timing
noise, repeat eligibility and how far the conditioned sequences progress
can all change the cost of a new campaign. Exclude preparation, investigation,
other campaigns and time between attempts. The original shared Qwen4 HOLD
and full acceptance gaps stand. Count only prospective shadow decisions
against their later results when evaluating a policy change.
