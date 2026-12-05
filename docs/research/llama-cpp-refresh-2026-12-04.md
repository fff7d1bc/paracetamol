# llama.cpp and base-OS refresh to 74e7f44 (Qwen4), 2026-12-04

This record covers the deliberate software-stack refresh requested before Qwen4
model integration: a newer Ubuntu base snapshot plus the upstream llama.cpp
commit that merged the Qwen4 architecture (`model: qwen4`, #33626,
`74e7f44650e264c311e777cd894e24f9847dc050`, 2026-12-03). It does not add a
Qwen4 model, preset, template, ngram path or RAM estimate. Functional health
and performance are recorded separately: the image builds and runs, but the
refresh is **not accepted** because plain 128K prefill fails the relative gate.

The 2026-12-05 [r94 prefill fusion fix](qwen4exp-prefill-fusion-fix-2026-12-05.md)
resolves this record's explicit plain-prefill exception: the ordinary
non-replay GDN conv fusion was silently lost on the r90 source. The r90
measurement and verdict below remain the historical refresh evidence; the r94
cut is the current accepted prefill tuple.

## Inputs and identities

| Item | Value |
| --- | --- |
| Ubuntu base | `docker.io/library/ubuntu@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd` (`resolute-20261203`, 26.04) |
| Mesa RADV | `26.2.4-1ubuntu1~26.04.1` (was `26.0.8-1ubuntu0.3`) |
| Vulkan loader / glslc / SPIR-V headers | unchanged (`1.4.341.0-1`, `2026.1-1`, `1.6.1+1.4.341.0-1`) |
| ROCm | unchanged `10.2.0` |
| llama.cpp upstream | `74e7f44650e264c311e777cd894e24f9847dc050` (was `33aeb17f...`) |
| Patched source tree | `f453c431d918bbdbed4a1a4050d1f0b033da0510` |
| Image | `localhost/paracetamol:llama-cpp-ubuntu26.04-rocm10.2-74e7f44-r90` = `sha256:c4d8933b9898789520db85eba74847a0910c82109ff7667c48148a08dada7bb3` |
| Runtime | locally built `runtime-ubuntu26.04-rocm10.2-r1` = `sha256:522ee3f649318c43d80d63dcb9e7aee8f77317703e26b5c87843d1949898508a` |
| Patches | fifteen, same names and order as r89 |

The upstream pin is the Qwen4 merge itself, not a later commit. It also brings
the intervening float-attention refactors, the `kv_rows` flash-attention path,
the indexed-bias API cleanup and the Qwen4 35B-A3B dense/40-layer loading
changes.

## Patch rebase

All fifteen patches were rebased onto `74e7f44` and re-emitted from the rebased
commits; none was dropped. Adaptations that were not mechanical:

- **`quantized-kv-flash-attention`**: ports dequant-on-load to upstream's
  refactored tile loader and its `type_K`/`type_V` template plumbing. Quantized
  rows are addressed in bytes; the path declines row-list and indexed-bias
  forms so those keep upstream's F16 conversion. Instances remain for head
  sizes 64/128/256 with symmetric Q4_0 or Q8_0 K/V.
- **`hip-qwen4exp-qsa-kernels` / `hip-qwen4exp-graph-optimizations`**: follows
  the new `build_attn_mha` signature (mask, `kv_rows`, bias/idxs, sinks,
  `v_mla`, `n_kv_max`, scales). Selected IDs occupy `src[8]`; the intersection
  flag remains op param 7. The compact mask, mask-reuse and Vulkan decline
  paths moved to the new argument order. `build_qsa_sel` keeps the upstream
  dense path when selected-key attention is disabled.
- **`hip-qwen4exp-pipeline` / `hip-qwen4exp-decode` / `topk-moe-boundaries`**:
  upstream moved the fusion implementation from `ggml-cuda.cu` to `fusion.cu`.
  The local PLE/GDN/HC/norm fusions, GDN decode fusion, QSA gate and allocation
  dependencies now live in `fusion.cu`; the top-k-MoE inclusive-lifetime bound
  corrections were reapplied there. `ggml_cuda_mul_mat` now returns whether it
  folded a scale, so the Qwen4exp Q8 matvec hook returns `true`.
- **`recurrent-moved-cell-snapshots`**: adapted to the new `build_rs`
  `in_place`/`from_cache` arguments. The extra-state snapshot copy is
  unchanged in intent.
- The conv-rollback fixture adopts the `ggml_backend_graph_optimize_params`
  `add_scratch` field. The CPU fixture checks still run inside the image build.

The image builder's tree assertion, native-policy and chat-template tests,
routing test, conv-rollback test and server-metrics test passed during the
build. `llama-server --version` reports `1.1.0-dev (build 1, commit 74e7f44)`.

## Evidence

### Functional

- CPU-only startup on the final image loaded a local 18.3 GiB model, answered
  `/health` and returned a bounded completion; the container stopped cleanly.
  No GPU inference is claimed from this case.
- `engine-smoke` on DFlash2 passed all six cases in 84.6 s
  (identity, 4K retrieval, literal XML, one tool call, stream, coding-short).
  Speculation was verified: 1272 drafted and 981 accepted tokens across seven
  reports. Evidence: `build/r90-acceptance/engine-smoke`.
- Plain `short`: **PASS 12/12** (`build/r90-acceptance/short-plain`).
- DFlash2 `short`: **FAIL** on `off-replay-seed-7` with the documented
  no-thinking completed-tool-call signature:
  `ALDER_937261\n</think>\n\nALDER_937261`. It failed identically in two
  gateway observations (`short-dflash2`, `short-dflash2-rerun`). The result is
  not relabelled PASS. The plain arm passing the same case means this is not a
  generic template or tool-result failure; it is the known no-thinking
  near-tie, now observed on the DFlash2 arm.
- DFlash2 `perf-smoke` (diagnostic): 718.18 pp/s over 130,852 prompt tokens,
  8-token decode 18.59 tok/s.

### Performance

All 128K timings use the ordinary gateway, the same prompt, f16 K/V, flash
attention on, four slots and the accepted content receipts.

| Arm | Observations | pp/s | 64-token decode |
| --- | --- | ---: | ---: |
| r89 plain (baseline A) | 716.24, 722.02 | **719.13** | 20.16, 20.43 (20.30) |
| r90 plain (candidate B) | 652.59, 656.01 | **654.30** | 20.08, 20.06 (20.07) |
| r90 DFlash2 | 681.53, 694.40 | **687.97** | 29.35, 29.42 (29.39) |

- Plain prefill is **-9.02%** against the r89 baseline, outside the 5% gate.
  Decode is -1.11%, inside the gate. This is a FAIL, not a REVIEW.
- DFlash2 prefill is -3.57% against the r83 anchor (713.42), inside the 5%
  gate; decode is -1.41%. No r89 DFlash2 baseline arm was run, so this is not
  a complete ABBA comparison.
- Both plain arms ran first in a fresh r90 gateway; the r89 baseline arms ran
  first in a separate fresh gateway. The comparison is directionally matched
  but not interleaved ABBA.
- Absolute floors (500 pp/s, 5 tok/s) are not approached.

The plain regression is concentrated in prefill; decode is flat. Losing the
local PLE convolution fusion to upstream's #33380 graph simplification was the
first hypothesis. Reverting #33380 and rebuilding did **not** recover it
(619.71 pp/s in one fresh observation), so that revert was discarded and is
not part of the image. The actual cause remains open: candidates include the
refactored F16 float-attention tile path, a changed QSA graph/kernel match, and
the few-row MMQ changes. No conclusion is claimed without attribution.

A previous refresh had a Qwen4exp patch still apply cleanly after upstream
moved its matching surface while the kernel or matcher no longer fired. The
next attribution pass must verify activation of each rebased Qwen4exp path
independently rather than treating a clean patch application as evidence:
PLE/GDN/HC/norm fusions, QSA selected-key prefill/decode dispatch, and the MMQ
hints.

### Deferred / not run

- 32K prefill continuity, lifecycle, coding, history, the interleaved plain
  ABBA, a DFlash2 baseline ABBA, matching-source native matrices, and
  `gfx1150`/`gfx1200`/`gfx1201` spot checks.
- Qwen4 35B-A3B loading, the new embedded template, ngram behavior, actual RAM
  footprint and any preset/catalog integration. The architecture is present in
  the binary; no Qwen4 artifact is claimed tested.
- The quantized-KV dequant-on-load path is built but was not exercised by a
  q8_0 K/V inference case in this refresh.

## Verdict

**Accepted with an explicit plain-prefill exception.** Tier 0 functional
checks pass and the image is the current accepted llama.cpp source cut. Plain
128K prefill measured -9.02% against r89 and remains a FAIL against the 5%
relative gate; the maintainer accepts that measured regression rather than
relabelling it PASS. The r83 128K anchor and its baseline numbers are not
moved, decode is flat, DFlash2 is inside the relative gate, and the DFlash2
no-thinking `short` case remains the known completed-tool-call limitation. The
plain-prefill cause is still open and the deferred gates in this record are not
covered by the acceptance decision. The previous packaging cut remains r89;
r83 remains the 128K performance anchor.

Follow-up (2026-12-05): the r94 fix restores the ordinary non-replay GDN conv
fusion. Its plain 128K `perf-128k` measured 708.23 pp/s against the r89 719.13
baseline (-1.51%, PASS), and the plain short/lifecycle cases pass. The plain
prefill exception is resolved in the current tuple; this record is not
relabelled. After the DFlash2 draft was installed and verified, the r94 DFlash2
`short` rerun reproduced the same `off-replay-seed-7` signature and
`engine-smoke` passed 6/6 with verified speculation; the failure stays retained.
The r95 follow-up follows the #33380 im2col PLE graph: the 32K trace shows 16
`ple_conv_kernel` with no prefill `im2col`, and plain 128K `perf-128k` measures
731.40/739.41 pp/s vs 719.13 (+2.26%, PASS). The r90 record is not relabelled.
