# Replay convolution fusion, 2026-11-25

This record follows up the r83 DFlash2 prefill residual: the `rs_replay`
convolution graph did not match the scoped `qwen4exp_gdn_history` fusion. It
is a structural performance follow-up to the
[DFlash2 prefill record](llama-cpp-dflash2-prefill-2026-11-25.md), not a new
upstream pin. The change is kept because it restores the fused kernel for
eligible replay shapes and is not a regression; the formal 128K comparison is
**REVIEW**, not PASS.

## Identity

| Item | Value |
| --- | --- |
| Upstream commit | `33aeb17f85869279e3821f746bc645357139bc2c` |
| Patched tree | `3a481a5ec2995dee00b37219f74e2a57e8088acf` |
| Candidate image | `llama-cpp-ubuntu26.04-rocm10.2-33aeb17-r86` = `sha256:ced522922943abaa659ea12ab50d423056b4b896e0cfc565d3739f7bcf7b3447` |
| Prior accepted image | `llama-cpp-ubuntu26.04-rocm10.2-33aeb17-r83` = `sha256:0a3055873ca06704375b433c8d7cb2bee1c26d7b55c1474a37e60f2af16184ce`, tree `86116dba417f845ba928895ac77d6d1431ec76db` |
| Checker | `6dbccb43c8fbcc358d218eaa64dcc0841f7252d257200858d472581776a90fa0`, schema `paracetamol.llama-acceptance.v5` |

## Change

`src/models/delta-net-base.cpp` gains an opt-in `time_first` replay layout.
The Qwen4exp GDN call requests it only when `PARACETAMOL_QWEN4EXP_QSA_GRAPH=1`,
the state is exactly three columns, the conv channels are a multiple of 256,
there is one sequence and at least 256 tokens, and the inputs are contiguous
F32. The layout is:

```text
state      = cont(transpose(get_rows(history, window)))   // [3, C]
conv_input = concat(state, transpose(x), 0)               // [T + 3, C]
tail       = last 3 columns of x                          // [C, 3]
```

The concat is expanded before the history copy so the matcher's forward scan
and next-node no-op check hold. The history tail is copied directly from `x`,
so the fused concat materialization writes no columns. No CUDA matcher change
was needed; the existing lifetime, alias and whole-reader guards still apply.
Other replay users (KDA models and the PLE conv) keep the upstream
channels-first layout.

## Native evidence

`test-qwen4exp-conv-rollback` gains a replay fixture that reproduces the new
time-first graph in persistent and scheduler allocation modes. It checks the
postallocation matcher dependency callback (`x`, `state`, `w` -> `out`), the
committed-tail store against a host oracle, and bit-exact agreement with the
unmarked reference that materializes the concat and runs the generic
`SSM_CONV`.

```text
CONV_ROLLBACK_SUMMARY cases=40 rounds=160 mode=ROCm-matcher-required PASS
CONV_REPLAY allocation=persistent T=256 K=8 rounds=4 bitexact=1 matcher=1 deps=3 bad_deps=0 PASS
CONV_REPLAY allocation=scheduler  T=256 K=8 rounds=4 bitexact=1 matcher=1 deps=3 bad_deps=0 PASS
CONV_REPLAY_SUMMARY cases=2 rounds=8 mode=ROCm-matcher-required PASS
```

A `rocprofv3` kernel trace of a 3208-token prompt through a direct
`--parallel 1` server recorded 36 `gdn_conv_direct_kernel<128>` dispatches.
The trace is observed activation, not matcher inference; it is private
diagnostic evidence and does not by itself qualify the managed four-slot
tuple. The absence of `gdn_concat_tail` rows is expected because the new
layout copies the tail directly from `x`.

## Managed 128K comparison

The formal condition is the kit's `perf` suite: one cold 130,852-token prompt,
64 greedy decode tokens, ordinary managed four-slot gateway, two observations
per arm in counterbalanced order.

Block 1 (r83 B, r86 C, r86 C, r83 B):

| Metric | r83 | r86 | Change |
| --- | --- | --- | --- |
| Prompt processing | 709.08 tok/s | 727.11 tok/s | -2.48% time/token |
| Generation | 29.63 tok/s | 28.47 tok/s | +4.09% time/token |

The candidate generation pair spread was 10.38%; the order directions
disagreed. `compare` returned REVIEW.

Block 2 was repeated after a diagnostic mount invalidated the content
receipts; the gateway refused before any inference, and no observation was
created.

Block 3 (r83 B, r86 C, r86 C, r83 B):

| Metric | r83 | r86 | Change |
| --- | --- | --- | --- |
| Prompt processing | 709.21 tok/s | 716.85 tok/s | -1.07% time/token |
| Generation | 29.90 tok/s | 29.67 tok/s | +0.78% time/token |

Within-image spreads: prompt 0.97% baseline / 1.84% candidate; generation
0.27% / 1.09%. `compare` returned REVIEW because the pooled prompt effect is
smaller than the spread and the two order directions disagree; the generation
effect is also within the spread. The plain control (which does not use the
replay path) was likewise REVIEW from host-mode variation.

## Decision

- Keep the r86 change. The two blocks are directionally positive in prompt
  processing (-2.48% and -1.07% time/token), the generation change is inside
  the 5% gate in both blocks, and the native fixture plus kernel trace show
  the intended fusion activating. The operator judged the difference between
  the observed 1-2.5% and the historical ~4.8% residual to be within host,
  thermal and measurement variation.
- Do **not** report the formal comparison as PASS. The accepted 128K
  performance anchor remains the r83 values; the r86 observations are
  candidate evidence, not a moved baseline. A future source update still
  compares against the accepted image under the 5% ABBA rule.
- The full 4-slot prompt-batch path was followed up in the
  [multi-sequence record](llama-cpp-replay-conv-multiseq-2026-11-26.md): the
  managed batch is `nseq=4 ntok=512`, and the r87 layout makes the replay
  fusion sequence-aware. The r86 single-sequence observations remain the
  evidence for this change.
- The 32K/100K direct matrix was not repeated here; the 128K observations and
  the fixture/trace are the evidence for this change.

## Follow-up (r87)

The direct `--parallel 4` graph trace showed four-sequence 512-token replay
batches. The matcher, direct kernel and replay builder were extended to
`S` sequences; the normal concat-tail path and PLE stay single-sequence. See
[replay convolution multi-sequence fusion](llama-cpp-replay-conv-multiseq-2026-11-26.md).

## Evidence

`build/llama-refresh-2026-11-24/`:
`logs/r86-build.log`, `logs/r86-*`, `fixture-r86/`,
`logs/diag-trace-csv/b7560fc1d2be/1_kernel_trace.csv`,
`logs/run-abba-r86.log`, `logs/run-abba-r86c.log`,
`logs/r86-compare-abba.log`, `logs/r86-compare-abba3.log`,
`fast-gate/*abba1-perf/`, `fast-gate/*abba5-perf/`,
`fast-gate/*abba6-perf/`, `controllers/paracetamol-r83`,
`controllers/paracetamol-r86`.
