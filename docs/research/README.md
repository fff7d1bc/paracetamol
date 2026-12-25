# Research and historical evidence

These records describe particular source, image, model, hardware and runtime
tuples. Old commands, retired model IDs and recommendations remain part of
their provenance. They are not the current setup guide, version list or a
promise that raw private fixtures ship in this repository.

Use [Applications](../guides/applications.md) for current model choices,
[hardware acceptance](../hardware-acceptance.md) for current coverage, and
[llama.cpp maintenance](../llama-cpp-maintenance.md) for the accepted baseline
and open regression gates. A later change does not inherit an earlier result
without the relevant acceptance checks.

## Integration and acceptance journals

- [NemoChonk Nano Preview on Strix Halo](nemochonk-nano-2026-12-25.md)
  records the UD-Q8_K_XL audit, r104 text and tool screen, and Maki coding trial.
- [Paired campaign time projection](llama-cpp-campaign-efficiency-2026-12-25.md)
  replays the saved r103 results and identifies three retrieval failures
  outside the proposed early decision.
- [Flash-Next on llama.cpp r103](llama-cpp-flash-next-2026-12-24.md) follows
  the 125B coding failure to short-batch convolution rounding and records
  the server default, the Qwen4 35B-A3B hold and the separate bounded
  Strix Halo decision.
- [llama.cpp r100 refresh](llama-cpp-refresh-2026-12-24.md) records the
  38eff130 patch port, paired checks on Linux 7.3.10 and the early hold
  on Flash-Next plain xhigh coding.
- [Flash-Next and Qwen4 reliability on r98](llama-cpp-reliability-2026-12-14.md)
  records the attention and feature-capture probes, repeatability,
  xhigh coding and history, 128K timings and the decision to hold r99.
- [llama.cpp r98 refresh](llama-cpp-refresh-2026-12-12.md) records the
  GDN prologue fix, native controls, Flash-Next xhigh checks, matched r97
  timings and remaining failures.
- [Hardware acceptance history](hardware-acceptance-history.md) preserves
  dated host observations, accepted tuples, failures and deferred checks.
- [Upgrade history](upgrade-history.md) preserves external pin refreshes,
  patch investigations and their original limitations.
- [ComfyUI retirement](comfyui-retirement-2026-11-24.md)
- [ROCm 10.2.0 upgrade](rocm-10.2-upgrade-2026-11-24.md) preserves the removed
  application pins, image identities, retired content and benchmark surfaces,
  and what a future retry must reinstate.
- [Bounded coding-quality screen](coding-quality-screen.md) records the
  retained private developer protocol and what a fresh clone can reproduce.
- [Maintainer acceptance kit qualification](llama-acceptance-kit-qualification.md)
  records clean-clone, sandbox and production-path checks of the tracked kit,
  including failed and deferred coverage.
- [llama.cpp patch/PR snapshot, 2026-11-17](llama-cpp-patch-status-2026-11-17.md)
  records a dated upstream status review without changing the accepted pin.
- [llama.cpp master refresh, 2026-11-22](llama-cpp-master-refresh-2026-11-22.md)
  records the `e300919-r79` source update, retired upstreamed patches,
  matched performance screen, native probes and remaining coverage limits.
- [llama.cpp refresh, 2026-11-24](llama-cpp-refresh-2026-11-24.md)
  records the `33aeb17-r83` source update, the fourteen remaining patches, the
  HIP MMQ workaround retirement and the scoped no-thinking limitation.
- [DFlash2 prefill after the refresh, 2026-11-25](llama-cpp-dflash2-prefill-2026-11-25.md)
  records the fast/slow-mode measurements, the rejected tiled-GDN and
  pending-store attempts and the replay-convolution residual.
- [Replay convolution fusion, 2026-11-25](llama-cpp-replay-conv-fusion-2026-11-25.md)
  records the time-first replay layout, its REVIEW 128K comparisons, the
  native replay fixture, observed kernel activation and the open four-slot
  full-batch path.
- [Replay convolution multi-sequence fusion, 2026-11-26](llama-cpp-replay-conv-multiseq-2026-11-26.md)
  records the four-sequence `nseq=4 ntok=512` attribution, the sequence-aware
  matcher/kernel, the S=1/S=4 replay fixture and the r87 128K comparison.
- [RDNA boosts assessment and moved-cell rollback snapshots, 2026-11-28](llama-cpp-rdna-boosts-assessment-2026-11-28.md)
  records the `llama-cpp-rdna-boosts` fork review, the imported recurrent
  moved-cell snapshot correction, its generated-model gate and the deferred
  performance blocks.
- [GGUF chat-template supply chain, 2026-11-29](gguf-template-supply-chain-2026-11-29.md)
  records the poisoned-template/trailing-payload incident, the community
  corrections, the reviewed-template posture and the Gemma 4 audit that led to
  [model admission](../model-admission.md).
- [llama.cpp and base-OS refresh to Qwen4, 2026-12-04](llama-cpp-refresh-2026-12-04.md)
  records the `74e7f44-r90` refresh, the fifteen rebased patches, the base
  snapshot/Mesa move, Tier 0 functional evidence, the accepted plain-prefill
  exception and the deferred Qwen4 model work.
- [Qwen4 35B-A3B initial integration, 2026-12-04](qwen4-35b-a3b-integration-2026-12-04.md)
  records the pinned Unsloth Q4_K_XL tuple, the reviewed xhigh-default
  template, the r93 packaging cut and ROCm allocation correction, the bounded
  Strix Halo screen and the deferred MTP, Q8, vision and long-context work.
- [Qwen4 35B-A3B Q8_K_XL and embedded MTP, 2026-12-04](qwen4-35b-a3b-q8-mtp-2026-12-04.md)
  records the Q8 admission and audit, the embedded-head depth screen, the full
  Q4/Q8 MTP campaign, the failed prefill/lifecycle/retrieval/perf cases, the
  controls, the native probes and the decision to keep MTP experimental.
- [Qwen4 35B-A3B upstream follow-up, 2026-12-05](qwen4-upstream-followup-2026-12-05.md)
  maps the measured Qwen4/MTP faults to public llama.cpp issues and pull
  requests, separates plausible upstream causes from our local native gate and
  leaves a diagnostic/resume checklist.
- [qwen4-35b-a3b becomes Q8-only, 2026-12-12](qwen4-35b-a3b-q8-only-2026-12-12.md)
  records the plain-Q8 deterministic adjacent-row retrieval miss, the Q4 and
  125B controls, the one-ULP narrow-norm fusion that was live in production,
  the retirement of the Q4 tuple and the re-pin to the 2026-12-09 MTP head.
- [Qwen4exp/Flash-Next prefill conv fusion fix, 2026-12-05](qwen4exp-prefill-fusion-fix-2026-12-05.md)
  records the r94 non-replay conv-state gather, the restored 576-call GDN
  activation, the 128K -1.51% result, the pass/deferred matrix and the
  DFlash2 follow-up.
- [Qwen4exp PLE im2col fusion, 2026-12-05](qwen4exp-ple-im2col-fusion-2026-12-05.md)
  records the r95 matcher for the #33380 im2col graph, the 16-call PLE
  activation, the bit-exact native cases and the 128K +2.26% result.
- [ROCm runtime hash pin, 2026-12-06](rocm-runtime-pin-2026-12-06.md)
  records the wheel-hash locks, the deterministic runtime payload check, the
  corrected runtime-confound finding and the r96 acceptance.
- [Qwen3.8 Flash-Next decode and HC prefill optimization, 2026-12-06](qwen4exp-decode-optimization-2026-12-06.md)
  records the GDN decode matcher repair, the Q8 epilogue/prefetch work and the
  HC prefill vectorization on the r97 image: zero-diff native groups, the PASS
  128K block and the retained host-noise REVIEW block.
- [128K performance baseline, 2026-11-25](llama-cpp-performance-baseline-2026-11-25.md)
  records the accepted r83 pp/s and decode observations, the 5% relative gate
  and the four-tier fail-fast workflow.
- [llama.cpp PR screening, 2026-11-22](llama-pr-screening-2026-11-22.md)
  records the post-r79 long-context/prefill baselines, the #32455 and #32224
  experiments, audits and non-carry decisions.
- [Archived coding-agent evaluation](coding-agent-evaluation.md) describes
  frozen tasks and fixtures from the retired Pi runner.

## Flash-Next optimization and capacity studies

- [Tiled GDN prefill](qwen3.8-tiled-gdn-strix-halo-feasibility.md)
- [Direct embedding reads](qwen3.8-flash-next-direct-reader-feasibility.md)
- [Gufo source extraction and engine recheck](qwen3.8-flash-next-gufo-optimization-screen.md)
- [Copy-first DFlash2 decode](qwen3.8-flash-next-copy-first-decode-2026-11-22.md)
- [Gufo-laguna GPU-only prefill evaluation](gufo-laguna-prefill-evaluation-2026-11-23.md)
- [Maintained gufo MTP recheck](gufo-mtp-recheck-2026-11-23.md)
- [Gufo Flash-Next long-context acceptance](gufo-qfn-long-acceptance-2026-11-23.md)
- [Gufo explicit gateway integration](gufo-gateway-integration-2026-11-23.md)
- [Huihui engine attribution](huihui-engine-attribution-2026-11-23.md)
- [OrcaRouter QFN evaluation](orcarouter-qfn-evaluation-2026-11-24.md)
- [Gufo retirement](gufo-retirement-2026-11-24.md)
- [llama.cpp DFlash2 confidence-cut screen](llama-cpp-dflash2-confidence-cut-2026-11-23.md)
- [Strix fork reverse ablation](strix-llama-reverse-ablation.md)
- [IQ4_NL versus Q8 n-gram precision](qwen3.8-flash-next-ngram-precision-screen.md)
- [Vision overhead and DFlash2 compatibility](qwen3.8-flash-next-vision-feasibility.md)
- [DFlash2 measurements and dense-model retest](qwen3.8-dflash2-strix-halo-feasibility.md)
- [RDNA head-dimension-256 Flash Attention](qwen3.8-rdna-head-dim-256-flash-attention-strix-halo-feasibility.md)
- [Platform power policy](qwen3.8-strix-halo-platform-power-policy-feasibility.md)

The [Gufo retirement record](gufo-retirement-2026-11-24.md) preserves the
engine pin, accepted evidence, failures, restore commits and retry
requirements. The developer recheck tool was removed with the engine.

## Model and retired-runtime comparisons

- [Historical Unsloth Dynamic Q4-preview/MTP versus Q8 coding comparison](qwen3.8-dynamic-quant-comparison.md)
- [Swift retirement](swift-retirement.md)
- [DeepSeek V4 Flash llama.cpp feasibility](deepseek-v4-flash-llama-cpp-feasibility.md)
- [GLM-5.3 Flash DwarfStar feasibility](glm-5.3-flash-dwarfstar-feasibility.md)
- [Ling 3.0 Flash feasibility](ling-3.0-flash-llama-cpp-feasibility.md)
- [Muse Glimmer feasibility](muse-glimmer-llama-cpp-agent-feasibility.md)
- [Qwen3.6 Strix Halo tuning](qwen3.6-strix-halo-llama-cpp-tuning-feasibility.md)

Preserve measured inputs and outcomes when editing these pages. Add a dated
follow-up or a clear current-policy pointer instead of relabeling an old
measurement as evidence for a newer model, kernel or precision path. Keep
raw logs, prompts and personal infrastructure out of tracked files.
