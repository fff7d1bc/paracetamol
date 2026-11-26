# Replay convolution multi-sequence fusion, 2026-11-26

This record follows up the r86 replay time-first layout. The r86 matcher and
builder required a single sequence, but the managed four-slot backend splits a
large prompt into four-sequence ubatches, so the bulk of the 128K prompt did
not use the fused convolution. The r87 change makes the replay fusion
sequence-aware.

## Attribution

A direct `--parallel 4` diagnostic of a 2,044-token prompt exposed the actual
graph shapes:

```text
DIAG_ARCH gtype=0 n_tokens=2048 nseq=4 ntok=512 rs=1   (repeated)
DIAG_ARCH gtype=0 n_tokens=2040 nseq=1 ntok=2040 rs=1
```

The prompt is split into four sequences of 512 tokens; only the final
single-sequence batch passed the `n_seqs == 1` gate. The managed backend child
starts with `--parallel 4`, so the r86 fusion covered the tail but not the
bulk of the prompt.

## Change

- `ggml_cuda_gdn_conv_match` carries `S`; the activation helper returns the
  sequence count from the transpose view.
- The matcher checks `[3, C, S]` state, `[T+3, C, S]` concat, `[C, T, S]`
  activation, convolution and SiLU tensors.
- The direct convolution kernel adds `blockIdx.z`, offsets `state`, `x` and
  `y` by the sequence, and is launched with grid depth `S`.
- The replay time-first builder accepts `S > 1` and copies the committed tail
  with a per-sequence `[C, 3, S]` view.
- The normal (non-replay) path with a concat tail remains single-sequence:
  check 10b rejects `S > 1 && tail_from < T + 3` because `gdn_concat_tail`
  is single-sequence. The PLE conv also remains single-sequence. This scopes
  the change to the replay path that owns the four-slot DFlash2 prefill.

## Identity

| Item | Value |
| --- | --- |
| Upstream commit | `33aeb17f85869279e3821f746bc645357139bc2c` |
| Patched tree | `a745b1923c25be739d612f76e5b1c178c4fc34bb` |
| Candidate image | `llama-cpp-ubuntu26.04-rocm10.2-33aeb17-r87` = `sha256:bf0e26be9fdd52b646665638c708a031c23488787187ffa00e888fd6b2be6c5d` |
| Prior replay layout | [r86 record](llama-cpp-replay-conv-fusion-2026-11-25.md), tree `3a481a5e…` |
| Performance anchor | Accepted r83 image `0a305587…`, tree `86116dba…` |

## Native evidence

The replay fixture now covers one and four sequences in persistent and
scheduler allocation modes:

```text
CONV_ROLLBACK_SUMMARY cases=40 rounds=160 mode=ROCm-matcher-required PASS
CONV_REPLAY allocation=persistent S=1 ... matcher=1 deps=3 bad_deps=0 PASS
CONV_REPLAY allocation=scheduler  S=1 ... matcher=1 deps=3 bad_deps=0 PASS
CONV_REPLAY allocation=persistent S=4 ... matcher=1 deps=3 bad_deps=0 PASS
CONV_REPLAY allocation=scheduler  S=4 ... matcher=1 deps=3 bad_deps=0 PASS
CONV_REPLAY_SUMMARY cases=4 rounds=16 mode=ROCm-matcher-required PASS
```

A `rocprofv3` trace of the same 2,044-token prompt with a direct
`--parallel 4` server now records 36 `gdn_conv_direct_kernel<128>` dispatches.
The single direct sample took 3,233.64 ms prompt time versus 3,328.78 ms for
the r86 non-multi-sequence diagnostic; this is orientation only, not the
formal comparison.

## Managed 128K comparison

The formal condition is the kit's `perf` suite: one cold 130,852-token prompt,
64 greedy decode tokens, ordinary managed four-slot gateway, two observations
per arm in counterbalanced order. Two blocks were run because the first had a
noisy plain control.

Block 1 (r83 B, r87 C, r87 C, r83 B):

| Metric | r83 | r87 | Change |
| --- | --- | --- | --- |
| DFlash2 prompt processing | 702.40 tok/s | 725.32 tok/s | -3.16% time/token |
| DFlash2 generation | 29.93 tok/s | 29.43 tok/s | +1.71% time/token |

The DFlash2 prompt-processing effect was consistent; the overall comparison
was REVIEW from the generation spread (2.65%). The plain control had a
generation mean 20.10 -> 19.11 tok/s (+5.15% time/token) with an 8.97%
within-arm spread, an isolated FAIL that the repeat block did not reproduce.
The plain path is not modified by this patch.

Block 2 (r83 B, r87 C, r87 C, r83 B), the clean repeat:

| Metric | r83 | r87 | Change |
| --- | --- | --- | --- |
| DFlash2 prompt processing | 695.00 tok/s | 732.51 tok/s | -5.12% time/token |
| DFlash2 generation | 29.65 tok/s | 29.76 tok/s | -0.38% time/token |

DFlash2 prompt-processing spread: 1.92% (baseline 688.39/701.74, candidate
730.98/734.06), both ABBA directions agree, and the pooled effect exceeds the
spread. The generation effect is inside its 2.77% spread, so `compare` returns
REVIEW overall: the prompt-processing result itself passes the 5% rule and the
generation is within the 5% gate. The plain control block 2 measured prompt
751.33 -> 746.70 tok/s (+0.62% time/token) and generation 20.52 -> 20.17
(+1.76%), both within 5% but REVIEW from host spread; the plain path is
unchanged by the multi-sequence layout.

The r87 prompt-processing gain (-5.12% time/token) matches the historical
~4.8% DFlash2 residual. The accepted 128K anchor remains the r83 numbers
because the overall comparison is REVIEW, not PASS; the r87 result is
candidate evidence.

## Limits

- The plain non-replay path still uses the single-sequence fusion because the
  concat-tail writer is not sequence-aware; the plain 128K arm is the control.
  The r86 single-sequence record is at
  [replay convolution fusion](llama-cpp-replay-conv-fusion-2026-11-25.md).
- The four-sequence split is server behavior for the managed `--parallel 4`
  child. A different slot/batch policy may produce different shapes.
- The direct one-sample prompt timing is not acceptance; the ABBA block is
  the formal evidence.
- The 64-token decode sample remains noisy at this workload; the prompt
  processing is the discriminating metric for this change.

## Plain-path probe

A direct plain-server probe on the r87 image used the same 2,044-token prompt
with one and four slots, in two p1/p4/p4/p1 blocks:

| Block | p1 | p4 |
| --- | --- | --- |
| cold first block | 3,144.45 ms | 2,873.75 / 2,512.20 ms |
| warm repeat | 2,711.72 / 2,539.30 ms | 2,652.81 / 2,702.48 ms |

The means are p1 2,625.5 ms and p4 2,677.7 ms, about 2% in favour of p1, but
the ABBA directions disagree in both blocks and the first block was
cold-clock-confounded. The plain concat-tail writer was therefore not
implemented: the measured headroom is inside the host/measurement drift, and
the historical plain 32K prefill was flat. This is a negative decision, not a
missing measurement.

## Evidence

`build/llama-refresh-2026-11-24/`: `logs/r87-build.log`,
`logs/multiseq-prototype.log`, `fixture-multiseq/`,
`logs/diag-ms-trace-csv/64b4f8600863/1_kernel_trace.csv`,
`logs/run-abba-r87.log`, `logs/run-abba-r87b.log`,
`logs/r87-compare-abba.log`, `logs/r87-compare-abba2.log`,
`logs/direct-prefill-plain.log`, `logs/direct-prefill-plain2.log`,
`direct-prefill-plain/`, `direct-prefill-plain2/`,
`fast-gate/*r87*-perf/`, `controllers/paracetamol-r83`,
`controllers/paracetamol-r87`.
