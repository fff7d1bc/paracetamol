# Qwen4exp/Flash-Next prefill conv fusion fix (r94), 2026-12-05

This record covers the local engine fix that follows the r90 `74e7f44`
refresh. The refresh's plain Flash-Next 128K prefill was accepted with an
explicit -9.02% exception. The attribution showed that the ordinary non-replay
GDN conv fusion and the PLE conv fusion had stopped firing even though the
patches applied cleanly. This cut restores the GDN fusion and resolves the
plain-prefill exception. The PLE im2col matcher remained a documented
follow-up, resolved later by the [r95 cut](qwen4exp-ple-im2col-fusion-2026-12-05.md).

## Inputs and identities

| Item | Value |
| --- | --- |
| Upstream llama.cpp | `74e7f44650e264c311e777cd894e24f9847dc050` |
| Patches | fifteen, same names and order as r90 |
| Patched source tree | `ac593a8982427c67c55349c570e06244a239eac7` |
| Image | `localhost/paracetamol:llama-cpp-ubuntu26.04-rocm10.2-74e7f44-r94` = `sha256:4ffdb567d6bd733de3ee1b5c23f24c0572181f003ae09f36bcc3f9f346dd0f84` |
| Runtime image | locally built `runtime-ubuntu26.04-rocm10.2-r1` = `sha256:98ce94b9dbcaac844ac09b303bc913124f0a4d78442a9af55764052482aee5e5` |
| Compiler | HIP 7.17.26434, AMD clang 24.0.0git `bdc35841c97ff51400273b91d7bc05c96e19c2d9` |
| Prior r90 image | `llama-cpp-...-74e7f44-r90`; r90 record plain 654.30 pp/s |
| Prior r93 image | `llama-cpp-...-74e7f44-r93` = `b960c25d8565`; direct-server plain 674.20 pp/s |
| 128K baseline | r89 plain 719.13 pp/s; r83 anchor 713.42 pp/s |
| Pipeline patch | `hip-qwen4exp-pipeline.patch` now gathers the non-replay conv state and prints the GDN/PLE guard reasons |

The r94 image uses the r90 Ubuntu base and the same ROCm 10.2.0/compiler
versions. Its runtime image is the current local `98ce94b9` build; the r90
record's runtime was `522ee3...`. The runtime identity is recorded because the
diagnostic controls used a rebuilt `612376...` runtime. The 2026-12-06 pin
audit found the two images have identical installed ROCm payloads; only
build-time pip metadata and bytecode differed, so the runtime content cannot
explain the cross-runtime performance difference. See the
[runtime pin record](rocm-runtime-pin-2026-12-06.md).

## Diagnosis

The r90 matcher applied but did not run:

- r89-attrib 32K trace: `gdn_conv_direct_kernel<128>` 576 calls / 0.450 s,
  `gdn_concat_tail` 576, `ple_conv_kernel<4,3,128>` 16, `ple_concat_tail` 16;
  upstream `ssm_conv_long_token`/`im2col` zero; `concat_non_cont` 148 / 0.009 s.
- r90-attrib-new 32K trace: all local conv kernels absent;
  `ssm_conv_long_token` 576 / 0.626 s, `im2col` 27 / 0.417 s,
  `concat_non_cont` 592 / 4.957 s.
- Same-runtime source delta: -16.5% at 32K and -17.3% at 128K; conv work
  6.00 s vs 0.475 s (5.53 s, 13.75% of the r89 32K prefill).
- The GDN trigger is upstream `7b74cb92d6` ("read recurrent states in place"):
  the non-replay `build_rs` returns a view of the recurrent cache, the history
  store writes that row before the conv reads the concat, and the matcher's
  silent alias/lifetime guard rejects. The r89 source always gathered.
- The PLE trigger is upstream `7dca4a8d` (#33380): `build_ple` became
  `im2col` + `mul_mat`; the old tap-chain matcher rejects at the
  reshape/plumbing into `im2col`.

The r90 attribution also measured a ~0.68 s slower HC-norm kernel and ~0.56 s
of extra copy work at 32K. Those are secondary; the conv fusion is the
dominant regression.

## Fix

`applications/llama-cpp/hip-qwen4exp-pipeline.patch`:

- `build_conv_state_at` now calls
  `build_rs(inp, conv_states_all, row_total, n_seqs, nullptr, true)`. The
  `gathered=true` state is a private F32 copy, restoring the r89 layout and
  the ordinary non-replay matcher. The replay `time_first` path is unchanged.
- The GDN and PLE alias/lifetime guards now print a reason under
  `GGML_CONV_FUSE_DEBUG=1` instead of returning silently.
- The PLE im2col matcher was **not** ported in this cut. The PLE kernel and
  tail helpers remained, but the matcher was inert on the r90 graph. The
  measured residual was about 0.4 s at 32K (~1%); the
  [r95 cut](qwen4exp-ple-im2col-fusion-2026-12-05.md) ports it.

The acceptance tool's fixed control/trace base-tree identity moved to the new
tree. The Containerfile tree assertion and image label use `ac593a...`; the
application image identity is r94.

## Acceptance (gfx1151, ordinary gateway unless noted)

- CPU fixtures in the image build: `CONV_ROLLBACK_SUMMARY cases=40 rounds=160`
  PASS; `CONV_REPLAY_SUMMARY cases=4 rounds=16` (S=1/S=4) PASS; routing,
  narrow-norm and speculative-metrics fixtures PASS.
- 32K activation trace: `gdn_conv_direct_kernel` 576 / 0.468 s,
  `gdn_concat_tail` 576 / 0.012 s; `concat_non_cont` 164 / 0.119 s;
  `ssm_conv_long_token` zero. The PLE `im2col` remains.
- Flash-Next plain 32K: 721.83 pp/s; r93 direct 701.41; the r93 old-runtime
  trace saved 4.20 s of conv materialization.
- Flash-Next plain 128K manual: 709.71 and 724.64 pp/s (mean 717.18);
  r93 direct 674.20. Acceptance `perf-128k`: 708.23 pp/s over 130,852 prompt
  tokens, 64 generated tokens; **-1.51% against the r89 719.13 baseline,
  PASS** against the 5% relative gate. Decode 19.82 tok/s.
- Flash-Next `short`: 12/12 PASS. `lifecycle`: PASS for slot init 0-3, idle
  history, four-worker isolation, both cancellation modes and all vision
  media cases.
- Qwen4 35B-A3B Q4 short: 12/12 PASS. Qwen4 128K `perf-128k`: 566.54 pp/s
  (130,863 tokens) against the r93 campaign's 567.69, effectively neutral;
  PASS against the 500 pp/s floor.
- CPU-only startup on the Qwen4 35B Q4 model: `/health` ready, bounded
  `CPU_OK` completion, clean removal. CPU mode is not inference acceptance.
- DFlash2, after installing and verifying the pinned
  `incoai-qwen3.8-flash-next-dflash2-q8-0-gguf` draft (bundle 6/6, model
  schedulable): preflight PASS. `engine-smoke` **PASS 6/6** with speculation
  verified (1278 drafted / 978 accepted). `short` **FAIL** on
  `off-replay-seed-7` with the identical r90 signature
  (`ALDER_937261\n</think>\n\nALDER_937261`); the preceding three replay cases
  pass and the suite stops. This is the documented no-thinking
  completed-tool-call limitation, retained as FAIL and not relabelled. The fix
  does not change the replay path.
- Qwen4 35B lifecycle: the r93 campaign's idle-history failure is not rerun
  here; the Qwen4 MTP presets remain experimental. Other GPU classes remain
  deferred.

## Limitations / follow-ups

- Port the PLE matcher to the im2col graph (the old tap-chain matcher is
  inert). Resolved by the r95 cut; see the
  [PLE im2col fusion record](qwen4exp-ple-im2col-fusion-2026-12-05.md).
- Revisit the HC-norm/copy residual from the in-place state change only if a
  future 128K comparison leaves more than the 5% gate.
- The DFlash2 `short` no-thinking case remains a known limitation. The draft is
  now installed and verified, and `engine-smoke` passes; the `short` failure is
  retained.
- The diagnostic new runtime (`612376f970f8`) was faster for r89 and slower
  for r90; it is not the accepted runtime for this cut. The 2026-12-06 audit
  found its installed payload identical to `98ce94b9`; the difference was pip
  metadata and bytecode, not ROCm content. The runtime is now hash-pinned; see
  the [runtime pin record](rocm-runtime-pin-2026-12-06.md).
- The gather adds a small state copy; it is part of the measured r94 result,
  not a separate optimization.

## Evidence

Private, below ignored `build/`:

- `build/prefill-fusion-fix-2026-12-05/`: the r94 build, 32K trace, 128K
  request JSONs, acceptance short/lifecycle/perf summaries, Qwen4 short/perf
  summaries, CPU startup logs and gateway logs.
- `build/prefill-attribution-2026-12-05/`: the r89-attrib/r90-attrib-new
  controls, same-runtime kernel diff, matcher logs and the original diagnosis.
- `build/dflash2-gate-2026-12-05/`: the draft install/verification, preflight
  log, DFlash2 `short` case evidence and the engine-smoke run.

## Verdict

**Accepted for the tested Strix Halo plain Flash-Next tuple.** The r94 fix
restores the ordinary GDN conv fusion, and the ordinary gateway's plain 128K
prefill is 708.23 pp/s against the r89 719.13 baseline (-1.51%), inside the 5%
relative gate. The r90 plain-prefill exception is resolved; the r90 record
remains historical. The r83 128K anchor is not moved. Short and lifecycle pass,
the Qwen4 35B short/perf controls pass, and CPU startup is clean. The DFlash2
draft is installed and `engine-smoke` passes 6/6 with verified speculation, but
DFlash2 `short` retains the known `off-replay-seed-7` no-thinking failure. The
PLE im2col matcher was resolved by the
[r95 cut](qwen4exp-ple-im2col-fusion-2026-12-05.md). That DFlash2 `short` case,
Qwen4 lifecycle, experimental MTP presets, the new runtime tuple and the other
GPU classes remain open and are not relabelled PASS.
