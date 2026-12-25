# Qwen3.8 Flash-Next on llama.cpp r103, 2026-12-24 to 2026-12-25

## Decision

Adopt `38eff130-r103` for the tested Strix Halo ROCm deployment.
Keep `0bc838c7-r98` available for rollback. The original Flash-Next
xhigh coding failure is fixed on plain and greedy DFlash2. Both passed
the first attempts of the larger Go and Python tests, nested tools,
cancellation, slot reuse and changed media. The [bounded decision](../testing-and-release.md#acting-on-a-measured-regression)
covers regular Flash-Next 125B UD-Q4_K_XL. The application uses one
image for all models. This does not qualify every preset or device.

The fresh Flash-Next campaign finished all 18 groups with **REVIEW**.
Known thinking-off replay, history, conditioned retrieval and native
failures remain. The earlier shared campaign remains **HOLD** on
Qwen4 35B-A3B. Keep its experimental MTP separate. Full source and
hardware acceptance remains **BLOCKED**.

## Inputs

Use the [r100 comparison's control and host](llama-cpp-refresh-2026-12-24.md#frozen-inputs),
including r98 image
`724e3bf6d6fecf45fbe08178b1d0aed5ff12fd753eee33af41ee46cb9e51592b`.
All builds in this investigation used
[upstream 38eff130](https://github.com/ggml-org/llama.cpp/commit/38eff1303a14f3a2e8fd0f8a3258622b5d633299)
for the candidate. Keep ROCm 10.2.0, Ubuntu 26.04, the catalog,
reviewed templates, shared 262,144-token context, four slots, F16 KV,
2,048 batch and microbatch, one render node and the same Linux 7.3.10
boot. Use the ordinary authenticated gateway and one fresh backend per
suite. Compare the plain preset and its greedy `-dflash2` variant at
depth three separately. This isolates the stack update on this host.
There is no kernel speed comparison.

## Reproducing the r100 failure

The [original comparison](llama-cpp-refresh-2026-12-24.md#first-pair)
left open whether earlier turns influenced the result. A fresh gateway
and backend received the recorded coding request first on the plain
preset. Both arms kept explicit xhigh, temperature zero, the 2,048-token
cap and the CPU-only Go grader. The request bytes, returned message and
token counts matched each arm's first scored attempt, even in slot 0
instead of slot 2. Earlier requests were unnecessary to reproduce the miss.

| Diagnostic change to r100 | Finish | Generated tokens | Grader |
| --- | --- | ---: | --- |
| None | Length | 2,048 | No code |
| Restore the earlier convolution graph for all lengths | Stop | 1,500 | PASS |
| Restore it only through eight tokens per sequence | Stop | 1,500 | PASS |
| Restore it only **above** eight | Length | 2,048 | No code |
| Apply the scoped r101 condition and log graph selection | Stop | 1,500 | PASS |

These were diagnostic library substitutions on the matching images.
Each passing response matched r98, including all 331 visible characters.
Each miss matched r100. The model processed the 211 input tokens in chunks
of 42, 165 and 4. The short path affects the last prompt chunk and
one-token generation. These runs do not separate the two contributions.

A second control recorded the top two scores before sampling, the sampled
token and a 64-bit fingerprint over the bit patterns of all 248,320 F32
scores at each of the first 276 generation steps. Instrumentation preserved
both control answers. All scores were finite and all choices were greedy.
The r98 and r100 fingerprints differed from step one. They chose the same
first 262 tokens. At step 263 the top two traded places, with margins of
0.03256 on r98 and 0.03663 in the other direction on r100. The short
restoration and the scoped fix each matched all 276 r98 fingerprints and
choices. The score comparison covers only those 276 steps.

## Rounding in the per-layer embedding convolution

The PLE module processes n-gram embeddings in the Flash-Next graph.
[Upstream #34164](https://github.com/ggml-org/llama.cpp/commit/d820375bd384e53ccbe9b454620eb344b2c03556)
uses direct depthwise convolution when placement permits. The r100 port
kept the earlier im2col graph for the single-sequence bulk fusion. It
accepted the direct path for small batches. Both graphs compute the
same real-valued expression. They round it differently on this GPU.

Compare both graphs on ROCm0 with F32 inputs and weights, 10,240 channels,
four taps, dilation three and nine history entries. The standalone probe
used a deterministic xorshift32 stream seeded with `0x34944a17`, an
independent double-precision reference, a wrong-dilation control, exact
one-hot cases and repeated execution. Keep the bulk graph matcher out of
this operator comparison. With one token and one sequence, **4,124 of
10,240** raw outputs differed, by at most 2.385e-7. Both were within
2.01e-7 of the double reference.

* From one through eight tokens per sequence, HIP matrix-vector
  multiplication (MMVF) accumulated two pairs of taps separately with
  fused multiply-add, then added the pair sums. The direct operation
  accumulated all four in order. The corresponding F32 predictions
  matched the raw results exactly with both one and four sequences.
* With one sequence, the two paths agreed at 9, 10, 12, 16, 32, 211,
  255 and 256 tokens. With four sequences, switching all sizes back to
  the new build's generic matrix multiplication also changed the r98
  result at 9 and 211. The direct operation matched r98 at those sizes.
  That is why the fix stops at eight tokens **per sequence**.

The [pipeline patch](../upgrading.md#current-patch-contracts) selects
im2col and matrix multiplication through eight for managed F32 PLE, even
with the bulk fusion disabled. It leaves the one-token device placement
probe and long-prompt fusion policy intact. No sampler, template, request,
model, grader or runtime setting changed. The new
[model graph test](../testing-and-release.md#fast-flash-next-state-screen)
rejected r100 on the first single-token graph.

## Why the server default also changed

r101 (`8df1ec3`) changed only the pipeline patch in the
[r100 patch series](llama-cpp-refresh-2026-12-24.md#source-and-build).
The patch has SHA-256
`1d404b8eac6055938ba49115065e83f60b23eb3fc6feeb3e9dbf0b8f36b5a2e0`.
The resulting tree is `5ed6f1af594838bc8ddfe8a065133d105fef5313`. Only
`src/models/qwen4exp.cpp` changed in the patched source.
The [paired run](../../tools/llama-acceptance/runner.md) passed both
Flash-Next screens on the clean image
`a712a7bdf95933e8075fc5faf8db708aed3f0a3200d9ac7130abac75b449cf0d`.
The coding messages matched the r98 controls in 1,500 and 1,985 tokens.

The run stopped at four of 26 groups. Qwen4 35B-A3B plain passed in 647
tokens where r98 failed at 2,048. On experimental MTP r98 passed in
1,248 tokens and r101 returned no code at the cap. This model uses F16
convolution weights and skips the new F32 branch. Running the MTP coding
request first missed the failure.

[Upstream #33394](https://github.com/ggml-org/llama.cpp/commit/2bd161d32aa96d469a4ed7d2ad096bde934d1765)
can append an instruction to the earlier user message when a tool
follow-up disables tool use. Turning off just this default on r101
changed the ordered Qwen4 test from 275 input tokens with 188
cached to 246 with 201 cached, matching r98. The later MTP coding request
passed in 1,766 tokens. All four diagnostic screens passed. This isolates
a sufficient change for this sequence. A separate masking experiment
repaired that MTP case but broke plain Qwen4 tool use. The normal image
contains no such attention change.

r102 (`dd16afc`) added `--prompt-hints off` to the launch arguments.
The image ID was
`2464324b9141097206fb6143d95dfa72398d6b19c8e771587dee01040b553f61`.
Flash-Next plain passed in both arms. The comparator correctly reported
**BLOCKED** before crediting a pair. That option is absent on r98 and
the worker arguments must match except for the ephemeral port.
The same discrepancy is detectable with the tiny CPU router before
loading the large model.

## Server default on r103

The standalone server sets `params.prompt_hints = false` before
parsing its options. Both direct launches and router workers pass through
this function. Explicit options still override the default. The request
handler still reads `prompt_hints` when supplied. This deliberately
differs from the upstream omitted-option expectation in
`test_template.py::test_prompt_hints`. The embedded CLI and common chat
template defaults are unchanged.

The entrypoint is byte-identical to r101. All fifteen previous patch
files are unchanged. Applying `server-tool-hints.patch` after the thirteen
early patches and before server metrics lets both server changes share
one rebuild. Relative to r101 the final tree adds only two lines to
`tools/server/server.cpp`. The trace and span controls now require the
new tree and retain the r101 matcher hash. The paired runner, scoring
tools, worker argument comparison, fixtures and predeclared exceptions
are unchanged.

| r103 input | Identity |
| --- | --- |
| Server patch SHA-256 | `5a85cff415f6faec8f0ca2a82a12807365e0915e626099b2bdff3837f1694fde` |
| Tree before and after the new patch | `b21e7ed8fd5094facb575025b16dee2c382e11e5` → `74f55afbaaaf27620b233fbb2cb0b1366fc6a739` |
| Tree after metrics | `5b578385d68f641084440e3bb3b008ea64176a0e` |
| Final patched tree | `b9c7e8537bc41f2a2f2d8a46893554ebf4b1bcd5` |
| Native diagnostic image | `a9e74cc168467f636935d4db7c9bd21d28071fa8343c1de6cbd31a5801d98da9` |
| Normal local image, no cache | `02967dd09d386701590292d7de187e5bc8901db08386903e2ea7dd9a2c7c4e28` |

The clean build took 8 min 51 s. Tier 1, focused entrypoint and packaging
checks, source replay, the compile checks and the source-only self-test
passed. Of the installed packages, files under `/usr/local` and symlink
targets, only `libllama-server-impl.so` changed compared with r101. All
seven model and backend libraries matched between the new normal and
diagnostic images. The exported probes matched r101. The three
instrumentation and control builds passed their identity checks.
Their dispatch and span tests remain open.

Before loading the 125B target, compare the tiny Qwen3 router's worker
arguments using the same port normalization. r98 and r103 matched all 25
arguments. r102 had 27. Direct and routed templates agreed for the
same completed tool turn with a tool definition and `tool_choice` set
to `none`. On loopback, `/apply-template` matched r98 by default.
Explicit `false` matched the default, and `true` restored r101's hint. The
automatic tool-choice control still omitted the hint. The CPU CLI and
both servers exited cleanly. The hardware smoke passed, and both ROCm
and Vulkan completed the tiny CLI, Chat Completions, Responses,
interruption and benchmark checks.

The repeated r103 native checks matched the r100 results, including the
[existing failures and unsupported cases](llama-cpp-refresh-2026-12-24.md#gpu-and-integration-checks).
In particular, masked attention still failed 98 rows, and feature
capture changed 744,959 of 744,960 logits against zero on plain repeat.
All 28 PLE graph cases passed. Disabling bulk fusion changed only the
256-token single-sequence graph. The seven populated state restores
were exact. Matching library digests, graph tests and state restores
do not establish quality. For that, use the normal server in the
production gateway.

## Shared comparison

Compare `f4fc0814bb839257610c5bd3cb388f942dcbccf4` with the same r98
control. Use the same [checker, graders and predeclared exceptions](llama-cpp-refresh-2026-12-24.md#reproduction-and-remaining-work).
The plan validated 45 evidence files for r98 and 80 for r103.
Both arms used a fresh gateway for each scored suite.

All four r103 smoke screens passed, with matching worker arguments
after normalizing the port. The first four comparisons took 12 min 5 s.
The r98 Qwen4 plain failure reproduced its predeclared symptom. These are
first attempts with the original 2,048-token cap.

| xhigh coding, generated tokens | r98 | r103 |
| --- | ---: | ---: |
| Flash-Next plain | PASS 1,500 | PASS 1,500 |
| Flash-Next DFlash2 | PASS 1,985 | PASS 1,985 |
| Qwen4 plain | FAIL 2,048 | PASS 647 |
| Qwen4 MTP | PASS 1,248 | PASS 1,766 |

Both Flash-Next coding messages matched r98 byte for byte. DFlash2
accepted 1,431 of 2,337 proposals across eight reports on **each**
arm. For both Qwen4 routes the tool follow-up once again consumed 246
tokens and reused 201 on both arms.

All four independent xhigh comparisons passed, including streamed and
non-streamed nested tools. Plain Flash-Next passed all 12 short checks.
The two DFlash2 arms failed the same five thinking-off replays in the
diagnostic enumeration. The remaining eight cases passed.

**HOLD at group 11 of 26** after 25 min 7 s of active checks. In the
Qwen4 plain short suite, r98 added prose to the streamed tool result.
r103 added a period to the xhigh marker earlier in the sequence. Each
failed its own exact-answer check again in an independent enumeration.
Both scored attempts remain FAIL. The earlier r98 record ran short after
xhigh on one gateway. This comparison used fresh gateways per suite.

Two requests in one fixed slot reproduced the r103 miss. Send the high
effort marker followed by the xhigh marker, with prompt reuse off and
seed 42. The second answer added the period in 89 generated tokens.
In a diagnostic build, copying released F16 attention values back
unchanged retained the failure. Clearing just released keys also retained
it. Clearing released values yielded the exact marker in 56 tokens.
This is evidence of sensitivity to earlier cache contents even with zero
prompt tokens reused. See the [earlier masking work](llama-cpp-reliability-2026-12-14.md#repeated-requests).
The diagnostic builds are excluded. Qwen4 qualification remains open.

## Flash-Next comparison

Start a fresh [bounded comparison](../llama-cpp-maintenance.md#scope-of-a-bounded-refresh)
on the same boot, images, verified receipts and binaries, with
`"risks": ["history", "prefill"]`. Retain both native failures. Keep
the eight exact Flash-Next exceptions, 10% conditioned prefill tolerance
and one optional quiet repeat for a noisy 128K timing comparison. The
separate shared HOLD stands. No earlier gateway runs count toward the
18 groups.

Both seven-case screens reproduced the shared Flash-Next results,
including complete coding messages and DFlash2 counters. Both independent
xhigh comparisons passed all four cases, including both nested tool
streaming modes. The plain short suite passed all 12 cases. DFlash2 stopped
at `off-replay-seed-42` on both images. Separate enumeration failed
seeds 42, 1234, 2026 and 99 and the temperature-zero replay on both
images. The eight remaining cases passed. Keep the two original short
results as **FAIL**.

Every cold 128K screen processed 130,852 tokens and generated eight, with
zero cache reuse. Plain processed 725.12 and 731.57 prompt tokens/s on
r98 and r103. DFlash2 processed 692.69 and 695.55. All four passed the
500 prompt and 5 generated tokens/s floors. Keep those screens separate
from the 64-token measurements.

### Long histories

Plain passed all six xhigh turns. Both images returned the same complete
messages, from the 247,161-token cold request through the edit and the
second append at 249,291 tokens. The edit reused 245,113 tokens.
DFlash2 passed cold on both arms, then failed `history-populate` after
reusing 247,157 of 247,161 tokens. Both arms generated 1,169 tokens cold
and 400 on the failed turn. Both complete messages matched across images.
Later DFlash2 history turns remain untested. Prefer plain for this workload.

For both presets, both images passed slot initialization, cold 32K
retrieval, measurement, five 74K requests and their slot checks.
`condition-epsilon-113600` missed the exact value after reusing
71,982 of 113,639 tokens. Each preset returned the same messages
across images for all six conditioned requests. The two presets
gave different incorrect answers. Each prefill comparison stopped
after A and B. The 10% relative prefill gate remains blocked.

Across both presets, all eight declared misses matched the fresh
r98 controls on request conditions and visible answer. They remain
failures. A matched miss supplies no evidence for later skipped cases.

### Lifecycle and xhigh coding

All four runs passed 18 lifecycle cases, including resident history
reuse after other slot work, four-worker isolation, streaming and
non-streaming cancellation, repeated and changed media and a return to
text. Both matched comparisons passed.

On each of four fresh gateways, the CPU-only graders passed all eight
controls. Keep seed 42, prompt reuse off, the thinking sampler and the
32,768-token Go and 8,192-token Python ceilings. All eight solutions
passed on the first attempt. No repair or additional seed was triggered.
Both comparisons passed. Within each preset the entire returned messages
and token counts matched the control.

| Preset and task | Output tokens | r98 generation (s) | r103 generation (s) | Drafted / accepted / steps on each |
| --- | ---: | ---: | ---: | --- |
| Plain Go | 21,263 | 908.53 | 895.41 | Off |
| Plain Python | 2,160 | 89.53 | 87.92 | Off |
| DFlash2 Go | 17,137 | 480.07 | 476.89 | 20,484 / 10,308 / 6,828 |
| DFlash2 Python | 4,777 | 140.07 | 138.88 | 6,132 / 2,732 / 2,044 |

These are native generation times for individual tasks. Prompt processing
and grading are excluded. The code and response lengths differ across
presets. Use the fixed-work comparison for timing.

### 128K timings

Use the [normal-image procedure](../../tools/llama-acceptance/campaign.md)
with thinking off, A = r98 and B = r103. Each observation had 130,852
fresh input tokens, zero cached and 64 generated tokens. Each cell below
lists prompt and generation tokens/s. Calculate time per token from the
summed times and token counts on each arm. Keep the 5% regression limit,
the absolute floors and the individual verdicts.

| Block | A | B | B | A | Prompt time/token | Generation time/token | Comparison |
| --- | --- | --- | --- | --- | ---: | ---: | --- |
| Plain | 726.87 / 20.50 | 735.41 / 20.41 | 730.49 / 20.33 | 711.63 / 20.27 | −1.88% | +0.07% | REVIEW |
| Plain repeat | 728.48 / 20.51 | 734.26 / 20.48 | 730.52 / 20.36 | 728.70 / 20.47 | −0.52% | +0.32% | REVIEW |
| DFlash2 | 691.37 / 33.91 | 697.77 / 32.97 | 695.82 / 33.79 | 692.53 / 33.25 | −0.70% | +0.60% | REVIEW |
| DFlash2 repeat | 694.86 / 33.86 | 696.21 / 33.55 | 694.90 / 33.76 | 695.73 / 34.04 | −0.04% | +0.87% | REVIEW |

Plain pooled rates were 723.85 → 732.67 for prompts and 20.43 → 20.39
for generation. Time per token changed by −1.20% and +0.19%. Both
changes were smaller than the within-image spreads of 2.40% and 1.17%.
Generation direction also changed with order. Retain REVIEW.

DFlash2 pooled rates were 693.62 → 696.17 for prompts and 33.76 → 33.51
for generation. Time per token changed by −0.37% and +0.73%. Both
changes were smaller than the within-image spreads of 0.63% and 2.49%.
Both changed direction with order. All eight observations accepted 39
of 69 proposals over 23 verification steps. Retain REVIEW.

No arm missed an absolute floor. Neither preset crossed the relative
slowdown threshold. These runs do not establish a speedup. Separately,
against the [r83 anchor](llama-cpp-performance-baseline-2026-11-25.md),
r103 prompt and generation times per token differed by +0.95% and
−0.71% for plain, +2.48% and −11.05% for DFlash2. Those historical
observations are outside this comparison.

## Time and cleanup

The first [r100 decision](llama-cpp-refresh-2026-12-24.md#decision)
took 50 min 43 s including preparation. Keep the subsequent repair work
separate. The r101, r102 and shared r103 campaigns took 12 min 22 s,
3 min 59 s and 25 min 10 s elapsed, respectively. Their times exclude
investigation and image builds.

The fresh Flash-Next run took **3 h 58 min 59 s** elapsed, including
3 h 58 min 53 s of active checks. Of that active time, 31 min 25 s
covered diagnostic enumeration and the two quiet repeats. The plan
estimated 3 h 34 min for both builds before follow-ups. All 50 gateway
sessions shut down cleanly, their temporary keys were removed and the
managed router configuration matched its original hash.

## Scope and next checks

This update incorporates the [upstream port](llama-cpp-refresh-2026-12-24.md#source-and-build)
and restores Flash-Next xhigh coding while preserving the previous
server prompt behavior. Retain the r98 rollback image and the exact
failures above. For future updates, [separate the optional 35B check](../llama-cpp-maintenance.md#scope-of-a-bounded-refresh)
before starting the paired run. A 35B-only miss does not justify
repeating the primary campaign.

Keep the [full source matrix](../testing-and-release.md#llamacpp-source-update-acceptance)
open. In particular, the failed required cases, native probes, real
request [dispatch and span controls](../../tools/llama-acceptance/trace.md),
dense-model coverage, Vulkan Flash-Next, precision comparisons and
other hardware still need evidence. Use the
[cross-architecture handoff](../llama-cpp-cross-architecture.md) for
`gfx1150`, `gfx1200` and `gfx1201`. No new coverage is claimed there.
