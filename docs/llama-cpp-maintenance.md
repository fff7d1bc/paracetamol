# llama.cpp maintenance

Use this guide to resume a source refresh, investigate a regression, or plan
an isolated optimization. It does not depend on an earlier conversation.
The [routine upgrade runbook](routine-upgrade-runbook.md) defines scan versus
apply, [upgrading](upgrading.md#upgrade-llamacpp) owns dependency and patch
policy, and [source-update acceptance](testing-and-release.md#llamacpp-source-update-acceptance)
owns the required checks.

The [upstream-base and patchset design](architecture.md#upstream-base-and-broken-out-patches)
explains why local changes stay separate and how that supports regression isolation.

## Establish the starting point

Inspect the checkout before building or contacting an inference host:

```bash
git status --short
git log -8 --oneline
rg -n '^(ARG .*VERSION|ARG .*COMMIT|ARG .*UBUNTU_IMAGE)' Containerfile
rg -n 'llama-cpp-ubuntu' internal/application/registry.go
./paracetamol run gateway --help
./paracetamol status gateway --help
```

Source pins, patch application order and image identity come from the
Containerfile and registry, not an old report's wording. Read the
[patch contracts](upgrading.md#current-patch-contracts) and the latest
applicable [hardware record](hardware-acceptance.md). Dated holds and failed
candidates remain evidence, not instructions to restore an old production
pin. Preserve uncommitted work and inspect it before attributing a failure to
the committed source.

For a pin move or patch change, use the
[patch-refresh companion](llama-cpp-patch-maintenance.md) for guard locations,
replay mechanics and patch-specific validation routes. The
[campaign runbook](../tools/llama-acceptance/campaign.md) then orders the
baseline/candidate inference checks. A short
[`engine-smoke`](../tools/engine-smoke/README.md) run against the ordinary
gateway can reject a candidate before the long campaign when it cannot
retrieve, follow a literal, emit one tool call, stream, or compile a tiny Go
task. It screens gross faults only and never qualifies a source update.

For two prepared builds on an idle `gfx1151`, use the
[paired runner](../tools/llama-acceptance/runner.md). Review upstream and
patch changes together. It records a [shadow decision](../tools/llama-acceptance/runner.md#read-the-shadow-decision)
after Flash-Next smoke, xhigh, short, lifecycle and the full 128K timing
gate. Let the selected checks finish. Record late findings even if both
decisions are REVIEW. Track preparation and any subsequent investigation
separately from inference time.

Before runtime work, establish which host and render node are available,
whether another workload is active, and who owns its gateway and containers.
A previous session's permission or recorded PID is not evidence that a
process is still yours. Inspect image IDs, labels and process start times.
Do not restart user workloads, prune resources or change host power, swap,
kernel or driver policy as incidental test preparation.

### Scope of a bounded refresh

Before preparing builds, [estimate the model coverage](../tools/llama-acceptance/model-coverage.md).
Review the roster, paths, due comparisons and planned minutes with
`llama-campaign scope`. Admission establishes each model's own baseline.
Regularly used models on a represented path get paired routine checks
and rotate through full comparisons. Additional primary workloads get
full checks on every refresh. Keep experimental models opt-in.

Prioritize regular Qwen3.8 Flash-Next 125B plain and greedy DFlash2 with
explicit xhigh. Use `normal` only for a reviewed narrow change. For known
history and prompt-processing risks select `"risks": ["history", "prefill"]`
and predeclare a prefill tolerance. Follow the [risk table](../tools/llama-acceptance/runner.md#choose-scope-before-timing)
for attention, KV, speculation, templates, common kernels, ROCm or uncertain
changes. Record the shared changes and deferred coverage in `review`.
Keep the native and hardware checks for every affected path, including
the Qwen4Exp code used by Flash-Next.

Qwen4 **35B-A3B** plain and experimental MTP runs and fixes are best
effort. When a change warrants a quick check, use
`"extra": [{"target":"qwen4-35b-a3b","scope":"smoke"}]`
or run the ordered smoke separately. Compare a miss with the control and
check whether it affects Flash-Next or exposes a shared defect. Fix a
clear, inexpensive cause.
Otherwise record the 35B-only miss and move on. Defer extended profiling,
repeated rebuilds and model-specific tuning unless requested.

Use `shared` or `unknown` for a broader decision that includes 35B. The
runner records the Flash-Next result before starting those additional
groups. A HOLD still stops the broader campaign. Preserve both results.
To add coverage to an already completed selection on identical inputs,
[expand the campaign](../tools/llama-acceptance/runner.md#expand-a-finished-campaign).
An unresolved regression on Flash-Next or in shared
correctness still holds the update. A future Qwen4 Flash or 27B model
needs its own admission and reliability evidence.

### Accepted baseline and open issues

The current image is `38eff130-r104` on ROCm 10.2.0. It adds the
[experimental NemoChonk template](research/nemochonk-nano-2026-12-25.md)
without changing llama.cpp source, kernels or the recurring model roster.
The last bounded Flash-Next campaign used `38eff130-r103`.
The [r103 investigation](research/llama-cpp-flash-next-2026-12-24.md) records the
fixes, matched Linux 7.3.10 comparisons and limits. Keep
[`0bc838c7-r98`](research/llama-cpp-refresh-2026-12-24.md) for rollback
and [r83](research/llama-cpp-performance-baseline-2026-11-25.md) for
historical 128K drift. Full source and hardware acceptance remains open.

1. [Replay the patches offline](llama-cpp-patch-maintenance.md#2-replay-in-a-disposable-source-checkout)
   and run the [early compile check](../tools/llama-acceptance/compile-check.md)
   for the split tests, QSA kernels, dispatch and private MMQ objects.
   Keep the 148-case GDN manifest separate from r98's 140 cases.
   Reject raw prologue inputs on the tiled path. Check poisoned expert
   destinations and recurrent reset before loading a model.
2. Run the [PLE graph test](testing-and-release.md#fast-flash-next-state-screen).
   The [r100 port](research/llama-cpp-refresh-2026-12-24.md) changed the
   small-batch F32 reduction order. This exhausted the 2,048-token xhigh
   coding budget without producing code. Preserve the limit and the
   independent CPU grader. Retain the [masked attention probe](../tools/llama-acceptance/README.md#prepare-matching-source-native-probes)
   and feature-capture failures reproduced on r98 and r103. See the
   [r99 investigation](research/llama-cpp-reliability-2026-12-14.md)
   before trying a masking change.
3. On regular Flash-Next use greedy DFlash2 at depth three and the plain
   control. Both passed the warm-up, seven-case smoke, independent xhigh
   suite, first-attempt Go and Python coding, cancellation, slot reuse
   and changed media. Plain also passed strict short and the 247K history.
4. Retain five DFlash2 thinking-off replay misses, its sampled history
   population miss and both presets' 113.6K conditioned retrieval misses.
   Require exact fresh matches. Prefer plain for near-limit histories.
   Keep fixed-work 128K timings separate from xhigh coding. Pooled
   generation time per token rose 0.19% on plain and 0.73% on DFlash2
   against r98, both within observed variation. Retain REVIEW.
   The QSA rejection control remains blocked on real request coverage.

Keep automatic tool-choice hints off by default in the server before
argument parsing. [Upstream #33394](https://github.com/ggml-org/llama.cpp/commit/2bd161d32aa96d469a4ed7d2ad096bde934d1765)
can append instructions to the last user message on a tool follow-up.
With tools supplied and `tool_choice: "none"`, check `/apply-template`
in direct and router modes. The default must match r98 and explicit
`prompt_hints: false`. Explicit `true` must still add the hint. This
deliberately differs from the omitted-option case of upstream
`tools/server/tests/unit/test_template.py::test_prompt_hints`. Check
cached tokens and retain both tiny CPU router logs. Before GPU work, the
[paired runner](../tools/llama-acceptance/runner.md#prepare-and-review)
compares worker arguments with the control, allowing only the ephemeral
port to change.

Qwen4 35B-A3B is Q8-only. Its ordered plain and experimental MTP smoke
checks passed on r103. The plain short checks failed on different cases
on r98 and r103. Keep the shared campaign on HOLD. If revisiting MTP,
run the ordered smoke on a fresh gateway. Sending the coding request
first missed the r101 failure.

### Earlier source and packaging decisions

The historical `74e7f44-r90` refresh used upstream
`74e7f44650e264c311e777cd894e24f9847dc050` (the Qwen4 architecture merge),
fifteen rebased patches, source tree
`f453c431d918bbdbed4a1a4050d1f0b033da0510`, and image
`sha256:c4d8933b9898789520db85eba74847a0910c82109ff7667c48148a08dada7bb3`.
It also moves the Ubuntu base snapshot and Mesa RADV to
`26.2.4-1ubuntu1~26.04.1`. Tier 0 functional checks pass. Plain 128K prefill
is accepted as an explicit performance exception: 654.30 pp/s against 719.13
on r89 (-9.02%, a relative-gate FAIL) with flat decode. The r83 anchor and its
baseline numbers are not moved, DFlash2 measured 687.97 pp/s against the r83
713.42 anchor (-3.57%), and DFlash2 `short` retains the known no-thinking
completed-tool-call case. The prefill cause is not attributed; the attempted
upstream #33380 revert did not recover it and was discarded. The
[refresh record](research/llama-cpp-refresh-2026-12-04.md) owns the identities,
measurements, evidence directories, accepted exception and deferred gates.

The r93 packaging cut (`llama-cpp-ubuntu26.04-rocm10.2-74e7f44-r93`) keeps
the same upstream commit, source tree and fifteen-patch list as r90. It adds
the reviewed `qwen4.jinja`, the Qwen4 35B-A3B content tuple, and the ROCm
device-allocation correction for the lazy engram path in both direct and
router startup. It is not a new source acceptance and does not move the r90
source baseline or the r83 128K anchor. See the
[Qwen4 integration record](research/qwen4-35b-a3b-integration-2026-12-04.md).

The Q8_K_XL and embedded-MTP content campaign was also run on the unchanged
r93 binary. It is content evidence, not a source update. Neither MTP tuple
passed the full required suite, and the native QSA/QWEN group failed 32
`QWEN_NARROW_NORM` cases. That failure is a one-ULP fused-norm deviation, not
non-finite output: the paired-graph test reports a sentinel error for any
nonzero difference, and the measured peak was 2.38e-07. The
[Q8/MTP record](research/qwen4-35b-a3b-q8-mtp-2026-12-04.md) owns the pins,
depth screen, failed cases and retained evidence.

The [2026-12-05 upstream follow-up](research/qwen4-upstream-followup-2026-12-05.md)
records the MTP hnorm bug and proposed fix at that date
(llama.cpp #33723/#33778), the MTP prefill change (#33702), the
depth-two/multi-slot and MTP+unified-KV reports (#33673, #30368, #32560), QSA
unified-cache isolation (#32181/#32247), the `gfx1151` HIP prefill regression
(#33603) and the Qwen4 chat-parsing discrepancy (#33751). The 0bc838c7
candidate includes full-width MTP hidden normalization
(`0a06981`) and the combined `eh_proj` matmul (`a105b19`). Keep depth and
unified-cache comparisons separate. The local `QWEN_NARROW_NORM` fusion
was removed for its one-ULP deviation. Preserve the exact oracle.

The earlier packaging cut `33aeb17-r89` shipped with fifteen applied patches
and source tree `e137dfc6e6c4c7de58c4376c99f95dd3ae29eb1e`. It carries the
replay time-first convolution layout and its sequence-aware extension from the
[replay fusion](research/llama-cpp-replay-conv-fusion-2026-11-25.md) and
[multi-sequence](research/llama-cpp-replay-conv-multiseq-2026-11-26.md)
records on top of the r83 upstream refresh. The r88 cut adds only the
[moved recurrent-cell rollback
correction](research/llama-cpp-rdna-boosts-assessment-2026-11-28.md); the
production Qwen4Exp `rs_replay` graph is unchanged because that path keeps
pending inputs instead of snapshot planes. Its Tier 0 DFlash2 smoke passed
(130,852 prompt tokens at 701.8 pp/s; diagnostic 8-token decode). The 128K
ABBA is REVIEW with no r88-induced regression: DFlash2 measured 697.87 ->
728.43 pp/s and 28.28 -> 29.67 tok/s, but a 26.78 tok/s baseline decode
outlier gives an 11.92% within-image spread and disagreeing directions. DFlash2
`short` passes; the plain `short` off-replay cases and the
`condition-epsilon-113600` prefill retrieval fail identically on the r83
baseline with the same checker, so they are known/non-discriminating. The
[r88 record](research/llama-cpp-rdna-boosts-assessment-2026-11-28.md) owns the
observation directories and the exact verdict. The r89 cut is a
template/entrypoint packaging cut on the same llama.cpp source tree and patch
list: every managed chat/tool preset now names a reviewed template, Gemma 4
uses the reviewed `gemma4.jinja`, and startup verifies the template
`SHA256SUMS`; see [model admission](model-admission.md). The r89 image is
`sha256:57673b8c01e5f6119d7772c4b11fe841135795cc3b0bf94ff67ad2d923eab365`;
its Gemma 4 tool-call/tool-result smoke passed. It uses the same llama.cpp
binary as r88, so the r88 ABBA evidence stays attached and no new performance
comparison is claimed. The r83 image remains the 128K performance anchor and
the fully accepted source baseline: the r86
single-sequence comparison and the r87 four-sequence comparison are REVIEW
overall. The clean r87 block measured DFlash2 prompt processing 695.00 ->
732.51 tok/s (-5.12% time/token) with generation within 5%, so the accepted
baseline numbers below are not moved. The
[refresh record](research/llama-cpp-refresh-2026-11-24.md) records the source
update identities, patch dispositions, gate results and the r83 scoped
limitation. The r79/r80 lineage below remains the prior accepted baseline and
is not rewritten by this refresh.

The refresh accepts one scoped known limitation: the **plain**
completed-tool-call replay fixture with thinking off can return the correct
value, a closing `</think>` tag and the value again. In the r83 fast gate this
failed five of six sampled cases in plain mode; DFlash2 passed all twelve short
cases. Its terminal choice is a documented near-tie: after ten identical
sampled tokens the think-tag-minus-EOS margin flips sign, and no checked
arithmetic is wrong. The user workflow does not use no-thinking. Thinking,
effort, tool, lifecycle, coding and DFlash2 coverage remain required. The QSA
switch grid in the record did not make the graph path a demonstrated cause of
the failure.

DFlash2 32K prefill has a separate performance residual: r83 measured about
4-5% below the r81 fast-mode prefill because upstream's replay convolution
graph did not match the scoped convolution fusion. Plain prefill is flat. The
r86 replay time-first layout restored the fused `gdn_conv_direct_kernel` for
eligible shapes; the r87 extension makes it sequence-aware and covers the
managed four-sequence `nseq=4 ntok=512` prompt batches. The S=1/S=4 replay
fixture and a direct four-slot `rocprofv3` trace pass. The normal concat-tail
path remains single-sequence, so the plain control does not use the
multi-sequence fusion. The clean r87 ABBA measured DFlash2 prompt processing
695.00 -> 732.51 tok/s (-5.12% time/token) with a 1.92% spread and agreeing
directions; generation was 29.65 -> 29.76 tok/s (-0.38% time/token), inside
the 5% gate but within its own 2.77% spread, so `compare` returns REVIEW
overall and the r83 128K anchor is not moved. The r86 single-sequence
comparison is in the [replay fusion
record](research/llama-cpp-replay-conv-fusion-2026-11-25.md); the r87 result
and the four-slot attribution are in the
[multi-sequence record](research/llama-cpp-replay-conv-multiseq-2026-11-26.md).
The [DFlash2 prefill record](research/llama-cpp-dflash2-prefill-2026-11-25.md)
retains the original residual analysis.

The accepted 128K baseline (r83) is plain 739.60 pp/s and 20.25 tok/s decode,
DFlash2 713.42 pp/s and 29.81 tok/s decode, measured through the ordinary
gateway with a 130,852-token cold prompt and a 64-token decode. The
[baseline record](research/llama-cpp-performance-baseline-2026-11-25.md) owns
the observations, spread, absolute floors and the 5% relative gate. Report
drift from this reference separately. Run matched ABBA against the declared
deployment control. A pooled time increase above 5% is FAIL. The
[regression procedure](testing-and-release.md#acting-on-a-measured-regression)
distinguishes the gate result from a bounded deployment decision. Falling
below 500 pp/s or 5 tok/s fails the case itself. The replay records preserve
the r86 and r87 observations. The r87 comparison remains REVIEW.

The same date advanced the image to `e300919-r80` for copy-first decode. The
llama.cpp source, the fifteen patch files and the compiled libraries are
unchanged; r80 changes the managed entrypoint, the catalog and the acceptance
tooling. The [copy-first record](research/qwen3.8-flash-next-copy-first-decode-2026-11-22.md)
covers the bounded screen, byte-identical greedy output, the mixed-traffic
neutrality checks, the 12-case short suite, lifecycle and the 32K coding
probe against the real grader. The regular `-dflash2` preset is now
copy-first; `-dflash2-no-copy` preserves DFlash-only decoding.

A 2026-11-23 wall-clock recheck found copy and DFlash-only within 5% on the
coding tasks, with copy completing a repair that DFlash-only abandoned and
copy 38% faster with thinking off. The coding protocol advanced to
`paracetamol.toy-coding.v2` with a 32768-token Go ceiling; both presets pass
the v2 suite on their first attempt.

The copy-first default was then demoted. The xhigh coding wall clock was a
wash and the sampled trajectory changed materially, so the regular
`-dflash2` preset is DFlash-only again. Copy-first remains as the
experimental `-dflash2-copy` preset, hidden and refused unless
`PARACETAMOL_EXPERIMENTAL=1` is set. No image rebuild is involved.

The accepted 2026-11-14 state consisted of three separate changes:

- `6253784` refreshes upstream to `ded522f` with a temporary HIP MMQ
  activation-sum compatibility patch. The
  [refresh record](research/hardware-acceptance-history.md#strix-halo-hip-mmq-compatibility-refresh-2026-11-13)
  includes the original replay regression and the coding screen.
- `4d68612` delivers `ded522f-r77`, restoring the convolution fast path and
  improving small-MoE scheduling without reduced precision. The
  [prefill recovery record](research/hardware-acceptance-history.md#strix-halo-flash-next-prefill-recovery-2026-11-14)
  identifies the final source tree, image, paired measurements and limits.
- The host-pool follow-up delivers `ded522f-r78` with eighteen patches and
  source tree `20d5c279af454b8bb9ba78fb7a8f4a0e93ded53c`. It adds prefix
  retention, active-sequence pool scoring and explicit recurrent-state
  clearing without lowering precision. The
  [pool/reset record](research/hardware-acceptance-history.md#strix-halo-flash-next-pool-and-reset-corrections-2026-11-14)
  reports 5.94% less decode time and 2.78% less HTTP wall time in its matched
  100K comparison, along with the unchanged policy and coding limitations.

Physical acceptance covers `gfx1151` only. The `gfx1150`, `gfx1200` and
`gfx1201` targets remain deferred, including the HIP MMQ workaround's effects
on those devices. Compiling all targets does not establish GPU acceptance.

This is a dated baseline, not a substitute for inspecting the current files.
The roughly 31% prefill gain is against the slower refreshed `r76` image,
not another 31% over the pre-refresh build. The result broadly recovers the
earlier performance. That prefill result does not establish a threefold gain
or sustained decode improvement. The later r78 decode result has its own
matched workload and does not compound the earlier prefill percentage. The
2026-11-22 r79 refresh is another separate bounded comparison and does not
compound these historical figures.

The 2026-12-06 r97 cut added the GDN decode
matcher repair, the Q8 epilogue/prefetch work and the HC prefill vectorization
to the r96 runtime pin, r95 PLE im2col matcher and r94 GDN gather. The clean
ordinary-gateway 128K `perf-128k` block measured 726.41 -> 751.14 pp/s and
19.72 -> 20.38 tok/s (-3.29% and -3.24% time/token), PASS; a first block is
retained as REVIEW because the baseline's own prefill spread was 6.67% (its
generation effect was -4.50% time/token). The r96 cut (740.42 and 750.71 pp/s
vs 719.13, +3.68%) remains the prior accepted prefill tuple; the r95 and r94
cuts remain historical; the r83 128K anchor is not moved. The
[decode optimization record](research/qwen4exp-decode-optimization-2026-12-06.md)
owns the identities and evidence.

The following distinctions matter for the next investigation:

| Area | Established result | What remains open |
| --- | --- | --- |
| GDN decode fusion | The r97 repair fuses 245 of 252 decode layer-slots (97.2%; 35/36 on each of the seven decode passes; the prompt's final-token pass is separate); QWEN_GDN_DECODE is zero-diff in 380 cases and the decode-only family drops from 1,693.4 to 1,067.1 us/token (-37.0%). | The first GDN layer of each decode pass (7/252) still runs the 12-kernel chain; the cause is not pinned, so the remaining gain is bounded by those slots. |
| Q8 matvec | The r97 epilogue fold removes 97 scale + 97 silu launches per decode pass (194 fewer kernels, 2,663 -> 2,469); the whole-window averages include the prompt's final-token tail. QWEN_Q8_MMV/GROUP stay zero-diff (26/12, including new epilogue cases). | The coalesced-store variant regressed `hc_down` by 32.7% and stays opt-in off; the Waves/occupancy variant was not attempted. |
| HC prefill inject | The r97 float4 streaming takes the kernel from 2,186.5 -> 1,518.9 us/call (-30.5%, 179 GB/s) at 32K; the norm output stays bit-identical. | The launch-bounds, `__restrict__` and shared-partial items are blocked by the decode patch's pre-image; a patch-order restructure could revisit them. |
| HIP MMQ sums | Upstream's corrected Q8_1 auxiliary sums are accepted in r83. The former compatibility patch was retired after the refresh reproduced the frozen replay effect without it and the pin no longer preserved the fixture. | No incorrect upstream arithmetic was demonstrated. The scoped no-thinking limitation is a numerical-trajectory near-tie, not a general accuracy verdict. |
| No-thinking terminal tag | The **plain** completed-tool-call replay with thinking off can append `</think>` and repeat the value (5/6 in the r83 fast gate); DFlash2 passed 12/12. The content is still correct and terminates naturally; this is a scoped acceptance, not a general no-thinking quality claim. | Revisit if upstream changes the QSA/speculative path or a new structural symptom appears. Do not use the limitation to excuse a new failure in another route. |
| DFlash2 prefill | r83 was about 4-5% below the r81 fast-mode 32K prefill and 4.8% at 100K (pp/s); plain 32K was flat. The r86 replay layout fused eligible shapes; the r87 sequence-aware layout covers the managed four-sequence `nseq=4 ntok=512` batches. The clean block measured prompt processing 695.00 -> 732.51 tok/s (-5.12% time/token), generation 29.65 -> 29.76 tok/s (-0.38% time/token, within 5%); the overall comparison is REVIEW from the short decode sample, so r83 remains the 128K anchor. | The normal concat-tail path (plain) remains single-sequence; a direct p1/p4 probe measured about 2% headroom inside the host drift, so a sequence-aware tail writer was not implemented. The tiled-GDN and pending-store attempts remain no-gain. |
| 128K performance | r83 baseline: plain 739.60 pp/s / 20.25 tok/s; DFlash2 713.42 / 29.81 (64-token decode). The clean r87 block: DFlash2 695.00 -> 732.51 pp/s (-5.12% time/token), generation 29.65 -> 29.76 tok/s (-0.38% time/token), prompt spread 1.92%; REVIEW overall because the decode effect is inside its spread. | A source update must stay within 5% of the accepted image with ABBA and above the 500 pp/s / 5 tok/s floors; see the [baseline record](research/llama-cpp-performance-baseline-2026-11-25.md), [replay record](research/llama-cpp-replay-conv-fusion-2026-11-25.md) and [multi-sequence record](research/llama-cpp-replay-conv-multiseq-2026-11-26.md). |
| Convolution fallback | Upstream's overlapping rollback windows and `SET_ROWS` stopped matching the carried optimization. The adapted matcher restores the fast path and preserves stored state. | Future graph changes need matcher, lifetime and observed kernel-activation checks, even if the patch still applies. |
| MoE scheduling | Folded traversal of upstream descriptors improves the measured prefill workload, including its Q5_1 tensors. | Packing and an extra outer kernel did not justify adoption. The later [J48/activation-prefetch screen](research/strix-llama-reverse-ablation.md) passes bounded numerical and replay checks but does not establish a repeatable speed gain. The full-fork performance comparison is held on its replay failure. |
| Pool bookkeeping and reset | r78 preserves matched full responses and work counts while reducing measured decode time. The r79 pin now receives k-pool prefix retention, active-sequence pool scoring and explicit recurrent-state clearing from upstream; the local corrections and their packaging were retired after their removal gates passed. The 56-case active-pool oracle and its old-policy control ran against the candidate image libraries. | Require the separate native GPU reset oracle and scale-by-zero control on each source closure. The active-pool oracle covers pool/mask/padding bookkeeping, not GPU attention arithmetic or four-client throughput. Neither result diagnoses the first source of NaN/Inf, and the separate component gains are not additive. |
| Vision warnings | The bounded image/history cases pass. Known recurrent position warnings match the accepted baseline. | The original r77 and r78 wrappers fail their image-ID classifiers. Separate reviewed classifications accept only those exact images and warning patterns. This is not a general warning exemption. |
| Coding screen | Python passes identically in r77 and r78. The single Go attempt fails in both, by a completion ceiling in r78 and incorrect generated code in r77. | This is an inconclusive one-shot comparison, not a Go coding pass, a systematic engine-fault diagnosis or proof of universal quality equivalence. Preserve both failures. |

Mixed BF16/F16 internal matrix paths, alternative quantizers and wholesale
fork adoption are outside this precision-preserving baseline. A successful
compatibility workaround is not automatically a numerical accuracy fix.
The [numerical investigation](research/hardware-acceptance-history.md#internal-numerical-mechanism)
records the controls behind that distinction.

### PR screening, 2026-11-22

The post-r79 screening tested #32455 (FA split for gfx11) and #32224 (few-row
MMQ for RDNA3.5) on the managed Qwen4Exp 32K/100K workload. Both passed the
short suite and their numerical groups, but neither produced a consistent 5%
gain; #32455 was neutral at 100K, and #32224 is bypassed by the local
Qwen4Exp Q8 matvec path on HIP. Neither was carried. The same run measured
MMQ at 51.27% of 32K prefill kernel time, so #26621/#31751 are the next MMQ
candidates to review, and found only 18.1 GiB MemAvailable at 100K DFlash2,
raising #31274's priority. #29166 is superseded because its API is absent in
`e300919`; #32299/#32297 are insulated by the local canonical QSA kernels.
A no-compat recheck on r79 reproduced the exact `off-replay-seed-42` failure
in plain and DFlash2, so the temporary HIP MMQ activation-sum compatibility
patch was retained at that time. It was retired in the 2026-11-25
`33aeb17-r83` refresh; see the
[refresh record](research/llama-cpp-refresh-2026-11-24.md).
See the [screening record](research/llama-pr-screening-2026-11-22.md).

A separate workflow finding is fixed: managed models were mounted with the
shared `:z` suffix even though the installer had already applied the shared
SELinux label. Reapplying it changed ctime, which is part of the verification
receipt, so a later gateway start could report content unverified. Managed
content is now mounted read-only without a relabel; external/local files keep
their file-scoped shared relabel. Do not weaken receipt checks to work around
this class of issue.

### Acceptance-kit qualification, 2026-11-15 and 2026-11-16

The later [kit qualification](research/llama-acceptance-kit-qualification.md)
tested the tracked public fixtures against the same r78 engine. It did not
deliver a new engine baseline or establish complete source-update acceptance.
Use the [campaign runbook](../tools/llama-acceptance/campaign.md) to repeat the
checks from a clean checkout, keeping one reviewed checker and grader identity
across the baseline and candidate arms.

| Coverage | Qualification result | Meaning for the next update |
| --- | --- | --- |
| Bootstrap and grading | Clean-clone preparation and source-only checks passed. The real CPU grader passed both references and rejected six broken implementations. | Rebuild these from tracked source. Old private artifacts are not prerequisites. |
| Thinking-off and service lifecycle | Both plain and DFlash2 passed the 12 short cases and the final 18-case, 21-request lifecycle suite. The isolated MMQ control was rejected while the normal plain model passed the identical replay. | These are exercised regression gates, including a rejected known-bad control, not broad model-quality proof. |
| Near-limit history | Both variants failed an exact retrieval oracle, at different phases. The earlier cache-conditioning run also ended with a wrong answer. | Retain each FAIL. A baseline miss alone does not establish a candidate regression, but matching misses cannot qualify the gate or excuse new candidate failures. |
| Public coding screen | Python passed. Go remained REVIEW after its first attempt, one predeclared repair and fresh seeds 1234 and 2026. | Preserve the full attempt matrix. Persistent baseline failure makes this Go screen non-discriminating; the coding-only inherited-limitation policy does not waive other gates. |
| Native execution | Eight top-k lifetime cases and forty convolution cases, comprising 160 rounds, plus the four replay cases and sixteen replay rounds, passed on ROCm. The historical 506-case matrix was enumerated only. | Use the current source-derived numerical manifests and matching-source probes. For convolution, the replay cases require `deps=3` and bit-exact fused/unmarked output. |
| GPU poisoned reset | The original qualification had CPU graphs only. | Require the [GPU reset and rejected control](../tools/llama-acceptance/README.md#gpu-poisoned-reset-coverage) separately from save/restore. |
| Prefill regression qualification | The QSA slow-control campaign and counterbalanced source-update timing comparison were deferred. | Existing timing observations do not prove that the performance gate rejects the slow path or that a candidate passes it. |

Start with matched baseline evidence, not an assumption that `--suite all`
will be green. A retrieval FAIL stops `all` before prefill, and incomplete
arms cannot be compared as complete acceptance. Separately justified suite
runs may recover diagnostic coverage in fresh output directories, but must
not erase the original failure. REVIEW and BLOCKED are not PASS, and missing
runtime qualification cannot be repaired by documentation alone.

## Freeze a comparison before running it

Give baseline and candidate separate immutable image IDs and retain their
patched source-tree identities. A tag, branch name or upstream commit alone
does not identify a locally patched binary. Compile native fixtures against
each matching source and library set. Diagnostic binaries must have separate
identities from the final normal image.

Record the following before a timed run:

- Target and draft artifact revisions and hashes, template, backend, profile
  and selected render node.
- Actual native arguments, relevant environment switches, context pool,
  slot count, cache precision, batch and microbatch, vision and speculation.
- Prompt and oracle hashes, reasoning level, sampler values and their
  provenance, seed, output budget, cache state and worker count.
- Kernel/driver and power-policy observations, competing work, memory guard,
  stop conditions and exact cleanup ownership.

Regular Unsloth Flash-Next is the primary acceptance model. Keep the managed
greedy DFlash2 variant and a plain control. Dense Qwen27B normally needs only
a short reply and tool exchange unless the changed path warrants more.
ROCm is the primary performance target. Vulkan remains a correctness
fallback, not a reason to carry Vulkan-only tuning in this workflow.

The accepted `r79` policy uses F16 KV, four slots sharing a 262144-token pool,
batch/microbatch 2048 and greedy DFlash2 depth three. Inspect actual startup
and per-model settings rather than assuming these values survived a rebase.
Do not change model bytes, precision, context or samplers while measuring an
engine change. Screen microbatch sizes separately and record logical batch
size too. The previous 1024/2048/4096 screen favored 2048 for its tested image,
not every future build.

## Exercise the production request path

Use the ordinary gateway for model-level acceptance. Let it supply missing
samplers, test explicit overrides separately, and save the request's effective
policy. Client xhigh defaults are distinct from the raw API's omitted-effort
fallback. Direct engine probes are useful diagnostic controls, but must send
the complete intended sampling tuple themselves. A fixed seed does not repair
a sampler mismatch.

Capture `X-Paracetamol-Request-ID` and retrieve the corresponding
`/paracetamol/v1/requests/REQUEST_ID` report while it is retained. The
[gateway report contract](gateway.md) defines the metadata and privacy
boundary. Reports are bounded, in-memory observations, not a durable replay
database. They do not contain prompts or responses. A private test runner
must save its own synthetic inputs, outputs and reports before shutdown or
retention eviction. Never turn production traffic logging on to compensate.

Run the [source-update checks](testing-and-release.md#llamacpp-source-update-acceptance)
in increasing cost order. The tracked
[maintainer kit](../tools/llama-acceptance/README.md) owns executable synthetic
cases, grading setup, evidence and comparison commands independently of old
`build/` experiments. Start with exact-source native checks and a short replay
before its full plain/DFlash2 suites and near-limit context. Include reasoning,
nested tools, streaming and both cancellation paths. Cancellation must make
the actual child slot idle, not merely allow another request to succeed.
Selected suites are diagnostic subsets; missing required native, history,
coding, performance or hardware evidence remains BLOCKED/deferred.

The v6 checker binds the gateway instance to the backend label, requires
correlated per-request work and draft counters, and compares cold performance
requests byte for byte. Freeze one checker binary across arms and comparison.
Retain older schemas as historical evidence. Run the independent xhigh suite
before the short suite so a known no-thinking failure cannot hide tool or
drafting regressions. Keep both results.
Kernel or memory guard interruption is BLOCKED, while independently observed
protocol, policy and answer failures remain FAIL. Positive cached input can
have zero newly evaluated prompt work; a nonempty answer cannot legitimately
report zero total input or zero generated tokens.

Long-context acceptance must populate the cache, then test an exact repeat,
an edited value and true append turns that preserve the complete assistant
messages, including reasoning. A large context allocation alone is not such
a test. Distinguish cache reuse from newly evaluated tokens. If an edit also
changes reasoning mode or another prompt input, do not call its full
reprocessing an isolated cache-rewind regression.

For generated-code checks, use the
[bounded coding-quality protocol](testing-and-release.md#bounded-coding-quality-screen).
It separates first attempts, repairs and fresh repetitions. Host unit tests
and archived Pi evaluations do not replace that check. A miss remains REVIEW
with all earlier attempts preserved; it does not prove an engine defect. The
kit's new public coding identity does not reproduce the historical private
screen. The `r77` recovery did not rerun the earlier `r76` coding screen.

## Investigate a regression

First classify what failed. An HTTP error, malformed tool call, truncated
answer, wrong program, nonfinite tensor, slower prefill and log-classifier
rejection are different observations. Preserve the first failing artifacts
and unchanged oracle before attempting a fix.

1. Reproduce with a matched accepted baseline and candidate. Compare rendered
   prompts and effective settings before blaming the model or kernel. Record
   baseline variability across fresh processes where relevant.
2. Reduce one dimension at a time. Plain versus speculative generation,
   one slot versus several, shallow versus populated context, and individual
   optimization controls answer different questions. Keep the original
   failing request alongside every reduction.
3. Distinguish upstream from local interaction. Try pristine upstream when
   capacity and loading policy permit. Label minimal patched controls
   honestly. A successful build, or a loading failure under a different
   memory policy, is not an upstream inference verdict.
4. Bisect source changes or patch groups using the smallest reproducible
   case. Preserve the failing and passing image identities. A reversal that
   changes the answer identifies a trigger, not necessarily faulty math.
5. Before interpreting instrumentation, prove the instrumented control still
   reproduces the original result. Capturing tensors, adding synchronization,
   disabling graphs or changing allocation can remove the failure itself.
6. Test the implicated operation against an independent reference. Report
   error magnitude, finiteness, ownership and state preservation. Passing
   operator checks do not override a failing model replay, and differing
   model output does not by itself prove incorrect arithmetic.
7. Rebuild and qualify the final normal image. An isolated kernel, diagnostic
   overlay or individually passing patch set is not the combined delivery.

For a performance regression, profile the unchanged workload after correctness
checks. Inspect whether the intended kernels actually launch. A matcher can
decline safely and still cause a large slowdown. Matcher eligibility tests
and numerical equality alone cannot detect that loss of activation. Keep
profiled runs separate from throughput comparisons.

Use counterbalanced baseline/candidate order. Record prompt-processing time,
generation time, end-to-end wall time, actual cached/new tokens and draft
acceptance separately. Changed answer length or speculative acceptance can
explain timing differences. For concurrent runs use total generated tokens
divided by total wall time, not a sum of per-request rates.

Stop on a hardware fault, memory guard, state corruption or reproducible
quality failure. Do not lower the guard, relax an oracle or hide output to
finish the matrix. If the baseline no longer reproduces, or the next useful
control needs unavailable hardware or permission, save the narrowed result
and state exactly what evidence is missing. Avoid an open-ended parameter
sweep without a remaining hypothesis.

## Preserve enough to resume

For a source/patch refresh, start with the companion's
[private refresh-note template](llama-cpp-patch-maintenance.md#private-refresh-note-template).
It keeps every current patch disposition, guard reviews, build/checker/grader
identities, results and remaining gates together with cleanup/deployment state.
For a paired campaign, [save its outcome](../tools/llama-acceptance/runner.md#save-the-outcome)
and record late findings even for a rejected candidate. Review the
[rotation proposal](../tools/llama-acceptance/model-coverage.md#rotate-and-record-the-result)
once per adopted update.

Keep the public record and private evidence separate:

- Commit source changes, versioned synthetic fixtures/oracles, maintenance
  rationale, host-neutral acceptance summaries, unresolved questions and links
  to earlier findings. Never make an ignored experiment runner the only copy
  of a required acceptance gate.
- Keep raw requests, responses, reports, logs, compiler output and generated
  runners under an ignored `build/` experiment directory. Record hashes and
  commands relative to that directory. Never copy private hostnames, home
  paths, addresses, credentials or project content into tracked examples.

At an interruption boundary, leave a short experiment note containing the
accepted baseline, candidate identities, tested hypothesis, completed and
failed checks, untested changes, exact artifact paths, ownership/cleanup
state and the next discriminating check. Separate observations from suspected
causes. Mark completed experiments closed so a new session does not restart
them from an obsolete plan.

Session loss does not normally delete these files, but `build/` is not a
backup and `make clean` removes it. A fresh clone has the tracked maintainer
kit, but no historical private runners or results. Preserve important evidence
by copying it into the ignored repository-root `archive/` before cleanup.
Create that directory once with `mkdir -m 0700 archive`. It is operator-owned,
survives `make clean`, and is excluded from the documented deployment transfer
and container build context. Paracetamol does not populate, rotate, delete or
back it up. Include it in normal external backups, keep credentials out, and
retain commands, identities and checksums with selected evidence, not caches,
binaries or downloaded weights. Git ignore is not access control or a backup;
force-add and cleanup commands can still publish or remove ignored files.

If historical evidence is missing, document that
limitation and reconstruct a new, versioned fixture from the test contract.
Do not claim an exact replay of a lost experiment or treat a Markdown summary
as its raw evidence.

Finish with a focused commit and explicit deployment status. Record whether
the selected image was merely built or actually installed, verify its ID and
the matching controller, and retain a recoverable previous state. Leave only
the requested services running. Update the accepted hardware record and this
guide's dated baseline when a later delivery supersedes it.
