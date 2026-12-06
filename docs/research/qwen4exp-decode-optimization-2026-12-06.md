# Qwen3.8 Flash-Next decode and HC prefill optimization (2026-12-06)

Bounded `gfx1151` optimization of the accepted Qwen3.8 Flash-Next plain
tuple. The regular model is `unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl`
(UD-Q4_K_XL), the runtime is the hash-pinned `r2`
(`sha256:2c954003...`), and the prior image is
`llama-cpp-...-74e7f44-r96` (`sha256:f390da25...`, tree `1fefe6e5...`).

The new image is `llama-cpp-...-74e7f44-r97` =
`sha256:e35f9fe4...` on patched source tree
`d6364b80...`. It keeps the same 15 patches, model bytes, KV precision,
samplers, context, slots and profile policy. The image is a local
build-instance; the tree and installed content are the identity.

## What changed

Three independent, bounded changes were built and gated separately before the
combined image:

1. **GDN decode fusion repair** (`hip-qwen4exp-decode.patch`). Steady-state
   decode has no `GET_ROWS` node for the recurrent state; the state is an
   in-place view of the ssm cache row. The matcher now accepts the gather-less
   state and the existing fused kernel takes one `state_in` pointer. The
   get_rows path is unchanged. In the traced window the first of eight decode
   passes runs the upstream chain for all 36 layers; each of the next seven
   passes fuses 35 of 36 layers (the first GDN layer of the pass stays
   upstream), 245 of 288 layer-slots aggregate. The first pass and the first
   layer of each later pass remain open.
2. **Q8 matvec epilogue and prefetch** (`hip-qwen4exp-pipeline.patch`). The
   hinted Q8 `hc_*_down` matvec folds the exact `0.25 * x` scale and the
   following SiLU into its epilogue, removing 97 scale and 97 silu launches
   per token. A prefetch floor widens the lookahead for long-K rows. The
   coalesced-store experiment is retained but opt-in because it regressed
   `hc_down`; the Waves/occupancy experiment was not attempted.
3. **HC prefill inject vectorization** (`hip-qwen4exp-pipeline.patch`). The
   fused `qwen_hc_norm_inject_kernel` uses float4 loads/stores for `x`,
   residual, post and norm with an alignment guard, keeping the expression
   chain and reduction tree. The separate launch-bounds, `__restrict__` and
   shared-partial items were not applicable inside the patch order: those
   lines are the pre-image of the later decode patch.

## Native gates (combined image, `gfx1151`)

Run with `PARACETAMOL_QWEN4EXP_QSA_GRAPH=1` so the production matchers execute:

| Group | Result |
| --- | --- |
| `QWEN_Q8_MMV` | 26/26, zero-diff (23 existing + 3 new epilogue-chain cases) |
| `QWEN_Q8_GROUP` | 12/12, zero-diff |
| `QWEN_GDN_DECODE` | 380/380 (260 existing + 120 new gather-less cases), zero-diff |
| `QWEN_GDN_CONV` | 8/8, one expected not-supported shape |
| `QWEN_HC_NORM` | 23/23, zero-diff |
| `QWEN_HC_GATE_NORM` | 7/7 |
| `QWEN_HC_INJECT` | 10/10 at the existing 1e-10 NMSE (post/norm bit-identical) |
| `QWEN_HC_GATE_INJECT` | 6/6 |

The plain `short` suite passes. The model output text on the trace request is
identical to r96.

## 128K ordinary-gateway performance

`perf-128k` through `./paracetamol run gateway --no-config` with
`llama-acceptance check --suite perf --perf-regression-percent 5` and the
matching `compare` ABBA blocks. Each observation is one cold 130,852-token
prompt and a 64-token decode.

**Accepted block (clean, PASS):**

| Arm | Observation | pp/s | tok/s |
| --- | --- | --- | --- |
| r96 | A3 | 728.75 | 19.669 |
| r97 | B3 | 747.44 | 20.085 |
| r97 | B4 | 754.87 | 20.684 |
| r96 | A4 | 724.09 | 19.770 |

`compare`: prompt processing 726.41 -> 751.14 tok/s (-3.29% time/token),
generation 19.72 -> 20.38 tok/s (-3.24% time/token), **PASS**.

**Retained first block (REVIEW):** r96 761.39/19.442 and 713.76/19.519; r97
733.70/20.173 and 754.69/20.630. Generation was -4.50% time/token (candidate
faster, both directions); prompt processing was -0.97% pooled but the
within-image spread was 6.67% and the two order directions disagreed, so the
block is REVIEW, not acceptance. The host's own two observations differed by
6.67%; the pass block is the predeclared quiet-window repeat. Both blocks are
retained in the private evidence.

## Kernel corroboration

An independent audit corrected an earlier seven-pass/eight-pass normalization
error in this section; the values below are the corrected ones.

- GDN decode: 245 fused calls in the seven fused passes (35/pass) out of 288
  layer-slots in the eight-pass window; fused kernel 25.07 us + norm 1.41 us
  per layer. The GDN family falls from 1.693 ms/token at r96 to ~1.157
  ms/token per generated token when the unfused first pass is included
  (~-0.54 ms/token, ~32%); the seven fused passes alone are 1.081 ms/token.
  The matched family rows fall 2,891 -> 949 calls (~277/pass); the
  whole-window kernel delta is ~246/pass. Native QWEN_GDN_DECODE exercises 60
  fused launches in the positive cases.
- Q8: the E fold removes 97 `scale_f32` and 97 `silu` launches per pass; the
  whole-window decode kernel count falls 21,921 -> 20,559 (2,740 -> 2,570 per
  generated token, ~170 fewer net after the eight-pass normalization).
  Same-image server `predicted_ms` 342.6 -> 337.4 (-5.24 ms over eight tokens
  = 0.65 ms/token, 1.53%) in the matched 32K trace.
- HC prefill: 1,488 calls at 32K; 2,186.5 -> 1,518.9 us/call (-30.5%),
  123.7 -> 179.0 GB/s, total 3.253 -> 2.260 s (-0.99 s, 2.49% of that trace's
  own 39.89 s prompt; 2.35% against the r96 42.16 s prompt).
- A combined r97 trace confirms all three paths fire together (GDN decode,
  Q8 `<16,4>` prefetch variants, HC inject; 2,326 launches/token). That trace
  used a 14K-token prompt, so it is a path census, not a timing comparison.

## Retained negatives

- The HC decode inject fold (`hc1`) fired but the required 256-thread launch
  cost 28.26 us/call and regressed the HC family by 1.03 ms/token; it was
  stopped at the trace pre-gate and never measured in an ABBA block.
- The Q8 coalescing variant regressed `hc_down` by 32.7% and is opt-in off in
  the accepted patch.
- The Waves/occupancy Q8 variant was not attempted in the timebox.
- The first decode pass and the first GDN layer of each later pass still run
  the 12-kernel chain; the cause was not pinned. The remaining GDN opportunity
  is bounded by those slots.

## Limitations

- Only `gfx1151` was measured; `gfx1150`, `gfx1200` and `gfx1201` remain
  deferred.
- The host's 128K prefill is unstable: the baseline's own observations varied
  from 713.76 to 761.39 pp/s. The accepted block is the clean repeat; the
  REVIEW block is kept and is not relabelled.
- The app image ID is build-instance metadata. The tree label
  `d6364b80...`, the 15-patch stack, the native groups and the measured
  workload are the acceptance content.
- The Q8 epilogue and prefetch flags remain as tuning controls
  (`PARACETAMOL_QWEN4EXP_Q8_EPILOGUE`, `..._Q8_PIPE`, `..._Q8_COALESCE=0`),
  with the existing `PARACETAMOL_QWEN4EXP_Q8_MMV=0` kill switch.

## Private evidence

`build/opt-campaign-2026-12-06/` owns the ledger, design notes, native logs,
32K traces and the `/measure-final` gateway observations:
`r96-1..4`, `final-1..2`, `short-final`, `trace-32k-final`. The individual
component evidence is under `gdn-decode/`, `q8-stack/`, `hc-prefill/` and the
`hc-decode-inject/` negative. These are disposable build artifacts, not
required test inputs.
