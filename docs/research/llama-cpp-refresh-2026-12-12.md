# llama.cpp r98 refresh, 2026-12-12 to 2026-12-13

**Decision.** Adopt `0bc838c7-r98` locally for the tested Strix Halo
configuration. Keep `74e7f44-r97` for rollback. Full source and hardware
acceptance remains open. See [maintenance](../llama-cpp-maintenance.md),
[testing and release](../testing-and-release.md#acting-on-a-measured-regression)
and the [hardware matrix](../hardware-acceptance.md).

The new pin incorporates upstream model work and fixes to embedded MTP.
The critical short-answer corruption was reproduced and fixed. Regular
Flash-Next at xhigh passed nested tools, coding on first attempts,
cancellation and changed media on both presets. Preserve greedy DFlash2
depth three as the primary tested route. Its default sampling still missed
a record in cached 247K history, earlier than r97. Plain passed this history.
Both DFlash2 images passed a separate temperature-zero diagnostic. Avoid a
general long-context reliability claim.

The measured cost against r97 is 2.37% more prefill time on DFlash2 and
3.77% more on plain. Decode was faster in this DFlash2 sample. Keep the
timing verdict REVIEW. The cost is acceptable for this update given the
native correctness fixes, maintained patch coverage, task results and need
to follow upstream. The wider no-thinking replay failure, exact retrieval
misses and experimental Qwen4 limitations below are explicit exceptions.
A failure outside these cases requires fresh isolation.

The r98 production recipe is Paracetamol `930b0774b3c4903ab0c39d0ba129bb2f32f890c6`.
The corresponding r97 control with the same catalog and checker is
`33c17119ea2f88fe88a00fb94331442b626d1159`. The diagnostic logging fix is
`f18dbe4` and leaves the production image unchanged.

## Frozen comparison

The host was a Strix Halo APU (`gfx1151`), one render node, 128 GiB of
system memory and the existing power policy. Both images use the r96
runtime family, ROCm 10.2.0 and the same Ubuntu base. Regular Unsloth
Qwen3.8 Flash-Next 125B-A6B UD-Q4_K_XL is primary. Compare greedy DFlash2
depth three and plain separately, with four slots, F16 KV, a 262144-token
shared context, 2048 batch and microbatch, and the same verified catalog.
The xhigh quality screen and the fixed-work no-thinking timing probes answer
different questions. Qwen4 35B-A3B is a secondary diagnostic. Its
[Q8 admission](qwen4-35b-a3b-q8-only-2026-12-12.md) is independent.

| Identity | r97 control | r98 candidate |
| --- | --- | --- |
| Upstream | `74e7f44650e264c311e777cd894e24f9847dc050` | `0bc838c75ca2daedab8791077f954a0b8eff0c15` |
| Patched Git tree | `d6364b807dbbb177bea5e2c02b698aba4014e896` | `d4e49e5bb9b86716898e151705dc516362c325cc` |
| Normal local image SHA-256 | `e35f9fe4894e2bd0af69e31ad8eaed008402c49f50278fac65da2ca3c8519cbf` | `0c6718463b20532deb2a1bba3f5465fbdb0d83a636aa47f4b79f18ff9e47fa66` |

The previous partial comparison used different inventories, replaced arms
out of order and stopped part way through a subsequent attempt. Preserve
those results outside the new blocks. No observations carry across. r83
remains the [historical performance anchor](llama-cpp-performance-baseline-2026-11-25.md).

## Rebase and source review

The incoming range contains 181 commits. From a clean pin, each patch passed
`git apply --check` and applied in packaging order. Each intermediate tree
matched the corresponding reconstruction commit using a private index.
The normal build checks the final tree. The trace and control recipes also
bind the digest of `src/models/qwen4exp.cpp` to
`c9bd849bbd30978b77e839ff4dcc6ca7dc65a8e507a56bdd7fe27a3d4ebb7e0d`.

| Patch in application order | Resulting tree prefix | Review and reason to keep or change |
| --- | --- | --- |
| `hip-apu-host-buffer` | `3899ff7b3451` | Keep pinned transfer buffers separate from compute placement on an integrated GPU. |
| `quantized-kv-flash-attention` | `b55152ea72f7` | Keep tile dequantization scoped to the reviewed cache types. Device copies need their own tests. |
| `qwen4exp-direct-reader` | `2320f57bbd65` | Keep the explicit lazy reader for the large embedding table. Preserve upstream file paths alongside the reader's name accessor. |
| `process-allocation-policy` | `b578c3730aea` | Keep allocator opt-out in the selected process. Inspecting presets must leave the parent and sibling models unchanged. |
| `hip-strix-halo-graph-recapture` | `58bba6638556` | Maintain executable replacement after changed captures only on the selected architecture. |
| `hip-strix-halo-tiled-gdn` | `a94d7dc5e504` | Exclude raw prologue inputs at launch. Preserve upstream replay and state paths. |
| `hip-qwen4exp-qsa-kernels` | `2773a0d25c91` | Rebase selected-key kernels and operator definitions. Keep causal masking, F16 cache and the physical span guard. |
| `hip-qwen4exp-pipeline` | `ed35c0e865a4` | Preserve rollback stores, direct convolutions and HC/Q8 fusions. Drop narrow normalization and the specialized expert map. |
| `hip-qwen4exp-graph-optimizations` | `f7b15101e15e` | Retain the selected-ID intersection and explicit fallbacks for unsupported masks and layouts. |
| `topk-moe-boundaries` | `f4cdbaded834` | Keep inclusive lifetime endpoints for terminal and partial suffix graphs. |
| `hip-qwen4exp-decode` | `6dc25b618db8` | Preserve the scoped GDN and HC dispatch before upstream fallbacks. Check consumers, disjoint outputs, in-place aliases and the F32 reduction order. |
| `qwen4exp-mmq-scheduling` | `ef56335476af` | Merge upstream force-tiling and iteration order with the bounded prefetch and row-major switches. Use upstream skipped-slot stores. |
| `recurrent-moved-cell-snapshots` | `58711369243a` | Keep moved rollback bounds and snapshot planes together. Removing either part fails an independent control. |
| `server-speculative-metrics` | `1b2172a9b610` | Rebase serialization of actual verification rounds. Missing counts remain distinguishable from zeros. |
| `dflash-mtmd-position-gap` | `d4e49e5bb9b8` | Preserve the distinction between multimodal tokens and positions when aligning the draft. Require real changed-image recovery. |

The template-policy fixture follows upstream's `is_input()` method. The
[patch ledger](../upgrading.md#upgrade-llamacpp) owns removal criteria. A
clean rebase alone says nothing about dispatch, speed or model quality.

### Why short prompts caught corruption

The first candidate emitted repeated punctuation or digits even on simple
answers. Upstream `4f9c6e7` and `98c7da3` added and extended a GDN prologue
that passes raw Q/K, beta logits and gate inputs to the launcher. Our tiled
kernel expects the transformed inputs. It intercepted eligible launches before
upstream normalized or gated them. Restricting that path to `!prologue`
keeps the optimization for ordinary eligible inputs.

On the first diagnostic all ten upstream prologue graphs passed even with
the defective HIP library. In the final recipe the same defective library
also failed the upstream 65-token graph. Both results are retained.
The six new cases use 16 query/key heads, 48 value heads, dimension 128,
one sequence and no replay. On this GPU the defective path fails T=16,
17, 32 and 2047, with nonfinite values at 2047. T=15 and T=2048 pass on
both libraries. The fixed library passes all sixteen. Only the HIP library
was substituted for the diagnostic, from SHA-256 `4a1752e1…` to `9fa20629…`.
Keep these cases ahead of expensive context tests.

The earlier local narrow norm differed by one ULP on an exact oracle. It was
removed without relaxing the comparison. Upstream `d270642` adds explicit
zeroing for skipped expert slots. The old 512-expert, 10-used helper generated
indices without those writes. Its isolated routing map could pass while
leaving poisoned destinations behind. Replace that gate with whole-graph
output comparisons and retain the other Qwen optimizations.

## Build and native evidence

An independent no-cache build produced local image
`3f0ca18164bd7f7321d980aa847b674ffdce83c38e5f5a25c702415cf50787bf`.
All seven installed shared-library hashes matched the measured candidate
and the exported diagnostic builder. The image retains all four GPU targets.
Host checks, offline fixture tests, packaging checks, dependency and loader
checks, CPU-only loopback startup and removal passed. An incomplete unrelated
receipt prevented a full direct-router inventory on the original data root.
Two verified managed models in a separate data root exercised startup and
isolation without bypassing receipt checks.

| Check | Result and boundary |
| --- | --- |
| Maintained operator manifest | 560 numerical comparisons passed. Exactly three specified layouts returned unsupported. |
| GDN including replay, cache fusion and prologue | 136 passed. The first run exposed four unsupported unequal-stride Q/K inputs. Both clean and patched HIP require matching strides. Freeze padded Q and permuted K at T=4 and 65 as required rejections. |
| Expert routing | 405 upstream skipped-slot cases and 120 additional hinted 512/10 cases passed, including repeated and all-skipped IDs, offset views, broadcast and tails. |
| Top-k | 694 numerical cases and eight lifetime graphs passed with dependency callbacks. |
| Convolution | 40 rollback cases over 160 rounds and four replay cases over 16 rounds passed with ROCm matching and exact agreement. |
| Recurrent reset | The real six-graph CPU and ROCm helpers passed. Replacing the emitted clears with scale-by-zero passed four finite graphs then failed the poisoned row. An earlier diagnostic tried to set unrelated attention inputs. The corrected probe keeps recurrent inputs host-backed and pins the graph arithmetic and persistent R/S/PLE state to ROCm. |
| Moved recurrent cells | Seven synthetic architectures times five CPU cases passed with no skips. Two ABI-matched diagnostic overrides each failed only the four expected moved-cell cases. Restoring the old bound refused rollback. Omitting snapshot copies diverged. These controls cover bookkeeping. |
| Populated state smoke | 4096 deterministic tokens and two decoded tokens, save/restore and three clear/restore cycles. All comparisons had zero normalized mean squared error and the same top token. |

The longer state check additionally covered causal mode changes with zero
logit difference. Upstream `baseline`, `cp_d`, `cp_d_s` and `ps` passed
with zero skips on the tiny Qwen3 model for F16, Q8_0 and Q4_0 K/V.
The first F16 run failed `cp_d` because its relative session file was on
the read-only root. The disposable tmpfs working directory allowed the
baseline to save the required file. The separate K/V rows attention
optimization was disabled by the runtime. These are state-copy results.

The retained direct plain trace used 32,684 prompt tokens, zero cached and
eight generated. Its sixteen bulk batches contain 576 GDN direct kernels and
576 tails, 16 PLE direct kernels and 16 tails, 504 tiled and 72 upstream
prologue GDN launches, and 192 of each QSA3 rows, merge and attention kernel.
The im2col launches occur outside those bulk batches. The seven subsequent
decode passes show 252 fused GDN launches plus 252 weighted norms. Keep the
prompt's final logits pass separate. This trace gives no timing or 262144
physical-span acceptance.

## Ordinary gateway and short checks

The campaign used the same [checker](../../tools/llama-acceptance/README.md) at
`33c1711` for both arms and comparison. Its v6 binary SHA-256 was
`964ddad4a454008ab07820a74efec0f2adf51a8675e3cfe984fb650817712258`.
The engine screen was
`c7576fcdaeb9a6fde6a15cee78e43a5bd10cd8fe90ab02c0606a346298abc561`.
The two CPU-only grading images were
`227f1cdfedc99f039970f7bfd1c673313dc290b90d53aa5bd87f5332765ba35a`
(smoke) and
`c69521be6acbf221c519e3d6bb48569d1e1055ab4698e6923204b920362c5d7d`
(coding). The latter passed all eight trusted and broken controls.
The independent xhigh suite passed on both presets on both images,
including streaming and non-streaming nested-tool continuations. Matched
xhigh comparisons and the plain short comparison passed.

| Image, preset | Seven smoke cases | Go smoke generated tokens | Native tokens/s | Go drafted / accepted | xhigh integer sequence drafted / accepted |
| --- | --- | ---: | ---: | ---: | ---: |
| r97 plain | PASS | 1308 | 24.33 | absent | absent |
| r98 plain | PASS | 1500 | 24.29 | absent | absent |
| r97 DFlash2 | PASS | 1480 | 40.68 | 1506 / 977 | 246 / 195 |
| r98 DFlash2 | PASS | 1985 | 40.69 | 2151 / 1267 | 396 / 346 |

All four code answers and both tool routes were checked separately. Request IDs,
gateway inventory, native policy and effective controls were checked per
arm. The answers differ in length, so these numbers describe observed work.
Even with similar decode rates the candidate DFlash2 answer took longer
(48.78 versus 36.38 seconds of generation). The tiny programming fixture
does not establish broader coding quality.

### No-thinking replay and cold retrieval

Plain passed all 12 short cases on each image. DFlash2 **failed** the
completed-tool replay first at seed 7 on r97 and seed 42 on r98. The visible
answer was exactly `ALDER_937261\n</think>\n\nALDER_937261`. Both failures
are retained. The nonqualifying diagnostic enumeration gave the following
outcomes. These fixed cases include a greedy control, so they cannot estimate
a population failure rate.

| Image | Replay failures | Other eight diagnostic cases |
| --- | --- | --- |
| r97 DFlash2 | 7 | PASS |
| r98 DFlash2 | 42, 1234, 2026, 99 and temperature zero | PASS |

This is a wider regression within the known no-thinking symptom. Explicit
xhigh remains the preferred route. Never silently rewrite the response or
treat successful thinking-mode calls as a pass for replay.

A separate cold no-thinking check used the kit's five-key table with 1215
records, seed 42, an exact comma-separated oracle and zero cached tokens.
All four reports showed 32,903 prompt and 60 generated tokens. Both plain
images passed (r97 44.66 s, r98 43.32 s prompt processing). DFlash2 on r98
passed in 49.73 s. r97 returned the fourth value from record 909 instead of
911 in 43.76 s. That answer remains FAIL. The control's replay enumeration
ran separately after this stop. Treat those times as single observations
with a quality failure, outside the fixed-work timing comparison.

## Service behavior

All four 18-case lifecycle runs and both matched comparisons passed.
These cover slot initialization, idle history while another slot runs,
reactivation, four distinct markers, cancellation and recovery for both
stream modes, repeated red media, changed blue media and return to text.

A separate diagnostic launched four simultaneous clients against a single
resident model, one per slot, requesting the integers 1 through 64 at xhigh
with greedy decoding, seed 42, a 4,096-token cap and prompt caching off.
All four slots were observed busy together and idle before and after.
All sixteen replies finished naturally with the exact sequence and a
distinct correlated request report. The generated totals include reasoning.

| Preset | Generated | Wall seconds | Aggregate tokens/s | Requests/s | Per-request seconds by slot |
| --- | ---: | ---: | ---: | ---: | --- |
| r97 plain | 1,311 | 26.20 | 50.04 | 0.153 | 17.82, 17.99, 17.99, 26.19 |
| r98 plain | 1,088 | 15.26 | 71.28 | 0.262 | 15.26, 15.26, 15.26, 15.26 |
| r97 DFlash2 | 1,083 | 16.27 | 66.58 | 0.246 | 14.31, 15.96, 16.18, 16.26 |
| r98 DFlash2 | 1,473 | 20.58 | 71.59 | 0.194 | 13.15, 20.57, 15.74, 20.57 |

Each row is one observation. Aggregate rate divides total generated work
by client wall time. The differing reasoning lengths preclude a fixed-work
speed comparison.

## Coding at xhigh

Each run used a fresh gateway and the frozen coding suite with seed 42,
cache off and the managed thinking sampler. The Go and Python ceilings were
32,768 and 8,192 tokens. Both independent graders passed all eight controls
in every run, including six deliberately broken programs. All eight model
answers passed the first attempt, so no repair or fresh seed was triggered.
Both matched comparisons passed.

| Preset | Go tokens / generation seconds | Python tokens / generation seconds | Go drafted / accepted / steps | Python drafted / accepted / steps |
| --- | ---: | ---: | ---: | ---: |
| r97 plain | 19,339 / 830.79 | 4,670 / 197.06 | absent | absent |
| r98 plain | 21,263 / 913.84 | 2,160 / 89.86 | absent | absent |
| r97 DFlash2 | 19,456 / 577.48 | 2,746 / 75.01 | 23,952 / 11,471 / 7,984 | 3,240 / 1,666 / 1,080 |
| r98 DFlash2 | 17,137 / 482.85 | 4,777 / 140.61 | 20,484 / 10,308 / 6,828 | 6,132 / 2,732 / 2,044 |

These are native generation times. In this sample r98 DFlash2 generated
35.49 and 33.97 tokens/s. Plain took less time on Python because its answer
was shorter. Keep the two tasks separate. They establish bounded correctness
for these programs and leave broader agent behavior unmeasured.

## 128K normal-image comparison

The candidate's eight-token smoke measurements were 656.33 pp/s and
19.86 generated tokens/s for DFlash2, 710.20 and 22.79 for plain. Both
cleared the 500 and 5 floors. An eight-token tail is too short to judge
generation performance.

For each preset use one client, the same boot, inventory and host policy,
four new gateway instances per block, a byte-matched cold request with
130,852 prompt tokens and 64 greedy generated tokens. No profiling or build
work ran alongside the comparison. A denotes r97 and B denotes r98. Each
cell gives prompt and generated tokens per second. Percentages use pooled
native milliseconds per token, with positive values indicating slower work.

| Preset and block | A1 | B1 | B2 | A2 | Prefill | Decode | Decision |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| DFlash2 first | 705.37 / 29.30 | 672.38 / 31.24 | 663.19 / 33.40 | 682.94 / 29.24 | +3.93% | −9.33% | REVIEW, decode spread 6.89% |
| DFlash2 repeat | 675.80 / 29.09 | 687.76 / 32.81 | 681.78 / 33.37 | 705.70 / 29.33 | +0.83% | −11.74% | REVIEW, prefill direction changed with order |
| Plain first | 735.01 / 20.56 | 707.37 / 20.40 | 703.57 / 20.67 | 733.13 / 20.18 | +4.05% | −0.81% | REVIEW, small decode difference inside spread |
| Plain repeat | 727.96 / 20.29 | 704.65 / 20.26 | 707.65 / 20.61 | 733.61 / 20.33 | +3.49% | −0.61% | REVIEW, small decode difference inside spread |

Both first blocks triggered the one predeclared quiet repeat. Keep every
block. The combined DFlash2 comparison gave 692.20 → 676.15 prompt tokens/s
(+2.37% time) and 29.24 → 32.68 generated tokens/s (−10.54% time).
Each r97 generation accepted 36 of 77 draft tokens over 26 verification
steps. Each r98 generation accepted 39 of 69 over 23 steps. Plain gave
732.42 → 705.81 (+3.77% time) and 20.34 → 20.48 (−0.71% time) with absent
draft counters. Both comparisons remain REVIEW. No pooled block exceeded
the declared 5% regression limit. The modest plain prefill cost reproduced
in both orders. The DFlash2 decode gain is specific to this workload.

For long-term context, the historical r83 rates were 713.42 pp/s on
DFlash2 and 739.60 on plain. The r98 pooled rates imply 5.51% and 4.79%
more prompt time per token respectively. The former exceeds 5%. This
comparison spans campaigns and lacks a fresh r83 arm. Investigate the
drift separately from the measured r97 comparison.

## Cost of changing the expert map

On the immutable r97 plain libraries, compare the default helper with
`PARACETAMOL_QWEN4EXP_MOE_IDS=0`. Use the same 32,684-token cold request
and eight generated tokens for each arm. The diagnostic traces show
2,224 specialized and 173 generic dispatches with the helper, all 2,397
generic without it. Summed device durations for that family across the
trace including warmup were approximately 89 versus 1,608 ms. The retained
r98 trace has 2,256 generic calls across its full window. Do not equate
trace durations with request time.

With profiling disabled, the r97 on/off/off/on prompt times in seconds
were 40.164, 42.278, 45.900 and 40.809. All four continuations matched
exactly. Disabling the helper cost 8.90% in pooled time, with the same
direction in both orders and appreciable spread in the slower arm. This
isolates a useful optimization on r97. The 128K r98 cost includes upstream
changes as well and cannot be assigned entirely to this helper.

Keep upstream routing on r98. Any replacement must preserve neutral stores,
a valid inverse map across skipped experts and boundaries, and correct
broadcast and offset handling. Require the poisoned whole-operation cases,
an independently rejected bad control and a fresh matched comparison before
restoring it. Retain the remaining Qwen patches.

## Conditioned retrieval

Use the versioned table and four initialized slots on fresh gateways,
thinking off, with a predeclared 10% prefill tolerance. All four passed
the 32,903-token cold request, five 74K conditioning requests and their
slot probes. Each failed the exact answer at `condition-epsilon-113600`.
The extension reused 71,982 of 113,639 input tokens in every case and
returned 60 tokens with natural termination. The two middle retrievals
asked for records 2,102 and 3,153.

| Preset | Cold 32K prompt tokens/s | Returned records for the two misses |
| --- | ---: | --- |
| r97 plain | 788.38 | 2,124 and 3,197 |
| r98 plain | 761.73 | 2,122 and 3,193 |
| r97 DFlash2 | 742.99 | 2,121 and 3,191 |
| r98 DFlash2 | 733.33 | 2,121 and 3,191 |

The exact errors match across DFlash2 images. Plain misses the same
positions with different offsets. Leave all four FAIL. Neither comparison
can reach the near-pool snapshot or the aged 16K measurement. The timing
gate remains BLOCKED and the single cold observations cannot replace it.

## Near-limit xhigh history

All four cold requests found the five requested values at 247,161 input
tokens. For each preset, both images received identical cold and population
requests with managed thinking sampling (temperature 1.0, seed 42).
Population and repeat reused 247,157 tokens. The edited prompt changed
the last value and retained the middle records. Stop on the first miss.

| Image and preset | Last case | Outcome |
| --- | --- | --- |
| r97 plain | First append | FAIL. Fourth value came from record 9,142 instead of 9,147. |
| r98 plain | Second append | PASS, all six including the edit and both appends. Final input 249,291 tokens. |
| r97 DFlash2 | Edit | FAIL. Fourth value came from record 6,863 instead of 6,861. The edited value was correct. |
| r98 DFlash2 | Population | FAIL. Third value came from record 4,575 instead of 4,574. |

Both matched comparisons remain BLOCKED. The earlier DFlash2 miss on r98
is material for long cached sessions. A single pair cannot establish a
change in error rate. The [original qualification](llama-acceptance-kit-qualification.md)
also found retrieval errors at different phases.

To investigate, predeclare one further DFlash2 pair on fresh gateways
changing only temperature to zero. Both passed all six cases. r98 still
generated 2,371, 2,487 and 2,497 tokens respectively for cold, population
and repeat versus 1,204 each on r97. Correct answers at zero temperature
do not establish identical internal trajectories. Preserve the default
failures, keep plain available for long histories and require new paired
evidence before claiming reliable near-limit recall.

## QSA dispatch and span control

The original trace build loaded the expected library but emitted no spans.
The pinned server maps library info to trace verbosity, which the ordinary
gateway suppresses. That observation stopped during the first conditioning
request. The [diagnostic recipe](../../tools/llama-acceptance/trace.md) now
writes the marker directly to stderr. A warm-up-only collection confirmed
populated request indices and a clean worker CSV with 38,247 dispatches.

The first full plain capture lacked a clean profiler exit. Complete captures
unloaded the verified idle model on the isolated private router after the
last request, before normal gateway shutdown. The CSV writers alone took
2.17 and 2.12 seconds, exceeding the gateway's two-second stop grace.
Keep the partial files excluded. The traced plain trees and images were

| Arm | Patched diagnostic tree | Local image SHA-256 |
| --- | --- | --- |
| Observed r98 | `28634febc28894888b18126c308e266696291756` | `dcdc81741ad56b3f9dfde784db0882def923f9f8a63fed1b8dd3ffa050ac5854` |
| Ceiling 262140 | `431f5b8c36a610e0e3a7ada095bae65ff4c556dc` | `b86af594e4b8b8b64d4727063c4bc5431667231ef43778fbbcdf306d64c15aca` |

Both complete plain worker traces contained 1,862,161 valid dispatches,
including 2,604 each of the QSA K/V pack, rows, merge and attention kernels,
5,976 each of the short-query unique-ID, merge and WMMA partial kernels,
7,992 direct GDN convolutions and 7,524 tiled GDN launches. All 3,060
request-built span lines per arm selected the compact path. The maximum
was 261,888. Only the 96 reservation lines at 262,144 changed selection.
The control logged a ROCm host compute buffer of 1232.28 MiB versus the
1139.38 MiB estimate at teardown. Worker and profiler exited successfully.

The separate DFlash2 trace reached the same maximum, with 1,383,766 valid
worker dispatches, 2,604 launches of each QSA prefill kernel, 1,860 of each
short-query kernel and 7,992 direct GDN convolutions. Replay took a
different GDN path. None of the 3,060 request records crossed the control
ceiling. The 132 lines at 262,144 came from reservation.

All traced runs that reached the 113.6K query retained the same failing
case. Both images took the same path on real work. Leave physical-span
rejection **BLOCKED**. Skip the dependent timing experiment and retain the original ceiling. A future
qualification needs a predeclared reproducer reaching the boundary on
real request work, followed by matched uninstrumented measurements.

## Hardware and independent controls

Both controllers passed Doctor and the checkpointed host and tiny ROCm
acceptance on Strix Halo. On r98 automatic selection resolved to Strix
Halo. Forcing Strix Point or RDNA 4 was rejected at container startup.
The running gateway backend exposed just KFD and the selected render
node with no effective or bounding capabilities and no new privileges.
The host reported 125.07 GiB usable RAM, a
112 GiB TTM ceiling and 112 GiB effective GTT. The bounded benchmark used
one selected node and the same two verified presets on both images.
Each cell lists mean prompt / generation tokens per second. The tiny
Qwen3 0.6B Q8_0 row used 32 / 16 tokens once. Regular dense Qwen3.8 27B
UD-Q8_K_XL used 512 / 128 tokens three times. Batch / microbatch were
2048 / 512 with Flash Attention enabled.

| Model, depth and KV | ROCm r97 | ROCm r98 | Vulkan r97 | Vulkan r98 |
| --- | ---: | ---: | ---: | ---: |
| Tiny, 0, F16 | 2080.18 / 213.19 | 2041.52 / 215.07 | 4634.23 / 257.33 | 4450.09 / 252.34 |
| Dense, 0, F16 | 436.31 / 7.31 | 422.57 / 7.38 | 412.94 / 7.35 | 410.39 / 7.36 |
| Dense, 32768, F16 | 316.16 / 6.57 | 310.27 / 6.62 | 314.59 / 6.84 | 311.23 / 6.85 |
| Dense, 32768, Q8_0 | 312.61 / 7.01 | 307.34 / 7.07 | 305.43 / 7.05 | 307.48 / 7.06 |

All 16 cells passed the parameter, native device, catalog, image and sample
checks. The first validator rejected the r97 tiny result because the native
layer count was −1. Both source pins resolve −1 to all layers plus output.
The corrected validator verifies that policy, KV offload and no CPU MoE
override. The original observation and the complete new matrix remain
separate. These single pairs do not qualify a speed change.

Both images on both backends passed direct Chat Completions and Responses
on the tiny preset at 4096 context, one slot, seed 1234, temperature zero,
thinking and cache reuse disabled. Both required the exact marker, natural
completion and clean server interruption. The first private driver stopped
before HTTP checks on an invalid status flag. The next stopped on a busy
port. Both attempts were preserved. One-shot CLI output varied with default
sampling. r97 and the first r98 ROCm run returned the marker. The later
r98 ROCm run and r98 Vulkan run appended “Stop.” All exited normally. Keep
the extra text as a literal miss. No exact CLI equivalence is claimed.

Regular dense 27B on r98 also passed the ordinary gateway marker, xhigh
effort, nested tool requests and complete follow-ups with and without
streaming, and the integer sequence on both ROCm and Vulkan. This
diagnostic reused the kit's transport and xhigh scenarios against the
dense preset. It did not extend the checker's source-update allowlist.

The same r98 Vulkan check on plain Flash-Next passed the exact marker,
xhigh effort, both nested tool round trips and integer sequence at four
slots and 262144 shared context. The first request took 1,111 seconds
including model loading. Treat this as a functional check. Cold-start
performance against r97 remains unmeasured on this route.

## Secondary Qwen4 35B-A3B

Use the [re-pinned Q8_K_XL](qwen4-35b-a3b-q8-only-2026-12-12.md) with
the same reviewed template and explicit xhigh. The plain r98 screen
passed the first six cases, then exhausted the 2,048-token coding budget
with no code. The byte-matched r97 request passed in 1,077 tokens.
Retain the r98 **FAIL**. One separate diagnostic raised the ceiling to
8,192 and the case time allowance to 360 seconds. Its first 6,417 bytes of
reasoning matched exactly. It finished at 2,580 tokens and the same CPU
grader accepted the program. This distinguishes a budget overrun from
invalid generated code. The tracked ceiling stays fixed.

On r98 both independent xhigh suites passed. Plain short passed 12/12,
experimental MTP depth two 13/13. The latter accepted 263 of 270 draft
tokens in 135 verification steps for the xhigh sequence. Plain cold 32K
and the five 74K checks passed, including the previously missed record
684. At 113,650 input tokens it returned record 1,052 for 1,051. Keep
the exact-answer failure and prior adjacent-record warning.

### Embedded head

Use the direct diagnostic on r98 with four slots, one active, 262144
configured context, F16 KV, seed 42, temperature zero, xhigh and no cached
prompt work. Verify the effective cache-layout switch on the native process.
Calibrate the queue and cancellation packet to exactly 32,768 rendered
tokens (SHA-256 `3f1a900f374b504c20ac379a2299eec3c91785af939b44cfabd54c3280fe5d26`).
Compare decoded reasoning and content bytes, finish and tool calls for
128 generated tokens against the first plain output within each layout.
The cap was intentional. These are reasoning prefixes.

| Unified KV | Trials matching plain | Pooled prompt / generation tokens/s | Drafted / accepted / steps |
| --- | ---: | ---: | ---: |
| Plain | 3/3 including reference | 922.23 / 24.67 | absent |
| MTP depth one | 3/3 | 883.17 / 34.78 | 210 / 168 / 210 |
| MTP depth two | 3/3 | 880.12 / 38.86 | 310 / 226 / 155 |

With separate slot caches, plain agreed across all three runs but differed
from unified plain. Depth one diverged from its own plain reference on
the first trial (57 accepted of 69 drafted). Stop there. A separate
depth-two diagnostic pinned the same rendered input and the original
isolated plain reference. Its first trial also diverged (74 of 106).
Preserve both FAIL results. These differences do not by themselves prove
a full-answer defect or establish a cause. Keep MTP experimental. No
promotion or change to the deployed cache layout follows from this screen.

## Reproduction and remaining work

Use the [campaign](../../tools/llama-acceptance/campaign.md) with the
identities above. Rebuild and replay the exact source first. Run the
prologue, skipped-expert and poisoned-reset probes before the ordinary
gateway marker. Use the same frozen checker for both arms. Run smoke,
xhigh and short before the expensive suites. Treat the independent suite
observations here as bounded evidence. Neither a complete `all` pass nor
a clean performance comparison was obtained.

- **FAIL.** Retain the DFlash2 no-thinking replay, sampled history misses,
  conditioned retrieval failures, tiny CLI literal variation, Qwen4 coding
  ceiling and separate-cache divergence. On the next source change, check
  the first missed phase against r98 before extending the history campaign.
- **REVIEW.** Keep r83 as the historical anchor. Use a matched ordinary
  gateway comparison for changes to expert routing and record dispatch
  separately from throughput.
- **BLOCKED.** The QSA rejection test needs actual request work at the
  affected physical span. Other GPUs, multi-GPU,
  optional model variants, full Qwen4 MTP lifecycle, copy-first quality
  and external client integrations remain outside this acceptance. Follow
  the [cross-architecture commands](../llama-cpp-cross-architecture.md)
  for `gfx1150`, `gfx1200` and `gfx1201`. Build the same source locally
  and capture each host's resulting image ID.

Local private evidence was retained under `build/campaign/` and
`build/refresh-2026-12-12/recovery/`, including the retained r97 build,
original handoff, interrupted attempts, recipe hashes, traces, comparisons,
tests and cleanup ledger. These are operator records. A fresh clone uses
the tracked fixtures. No gateway was left running and no installation,
catalog data, old shard backup or rollback image was removed.
