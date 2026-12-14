# Flash-Next and Qwen4 reliability on Strix Halo, 2026-12-13 to 2026-12-14

This investigation uses the [r98 baseline](llama-cpp-refresh-2026-12-12.md)
with ROCm 10.2.0 on one `gfx1151` system. See
[maintenance](../llama-cpp-maintenance.md) for deployment status and
[testing and release](../testing-and-release.md#llamacpp-source-update-acceptance)
for the remaining gates.

## Decision

Keep r98 deployed. The r99 candidate corrected masked attention,
cleared stale MTP state at sequence start and preserved target logits
during DFlash2 feature capture. It also lost a previously passing
Qwen4 coding case and missed a Flash-Next retrieval on the first
247K request. Keep the candidate separate and MTP experimental.

- Use explicit xhigh for the measured Flash-Next workflow. Both builds
  passed all 29 answer and tool-call checks on both presets, and all
  eight coding runs passed on the first attempt. Preserve
  the no-thinking failures. The changes tested in that mode moved
  failures between prompts and seeds.
- Prefer plain for [near-limit histories](#near-limit-xhigh-history).
  Both plain builds passed all six checks through 249,291 input tokens.
  DFlash2 missed during cache population on r98 and on cold input on r99.
- At [128K](#flash-next-timing-at-128k) DFlash2 generation time per
  token rose 11.27% with thinking disabled. The separate xhigh change
  was +3.35% for DFlash2 and −0.13% for plain.
- [Qwen4](#qwen4) repeated the matched 320-token tests exactly on r99.
  Grouping the same prior tokens differently produced three different
  next-token choices even without speculation. Writing and coding
  failures remained.
- Keep the existing Q8_1 sums. Reversing the change failed to reproduce
  the reported gain on this hardware and model.
- Use the new [masked attention](../../tools/llama-acceptance/README.md)
  and [feature-capture](../testing-and-release.md#fast-flash-next-state-screen)
  checks to detect regressions before running the long suites.
  The r98 results are known negative controls.

## Scope

The baseline is `0bc838c75ca2daedab8791077f954a0b8eff0c15` with patched
tree `d4e49e5bb9b86716898e151705dc516362c325cc`. The two principal
workloads use the r98 catalog and F16 KV.

- Regular Flash-Next 125B-A6B UD-Q4_K_XL with greedy DFlash2 at depth
  three and plain as its control. Evaluate explicit xhigh separately
  from the completed-tool no-thinking failure.
- Qwen4 35B-A3B UD-Q8_K_XL, plain and experimental MTP at depth two.
  Compare exact output and draft work on the same slot and cache state
  before comparing different prompt layouts.

Ordinary requests used the gateway with one client, four slots and
262,144 context. Direct tests controlled slot and cache history. The
operator probes, library substitutions, logging builds, forced router
replays and perplexity runs below are diagnostics. Retain the original
token budgets, seeds and first failures.

## Flash-Next

### The proposed Q8_1 sum change

The [upstream report](https://github.com/ggml-org/llama.cpp/pull/31247#issuecomment-7669620167)
prompted a comparison of the quantized activation sums against the
previous sums of floating-point activations. Reverse the ordinary MMQ,
scalar and small-batch paths separately and all three together.
Use the six frozen completed-tool replays (seeds 42, 1234, 2026, 7
and 99 plus a temperature-zero control) and an independent 24-case
panel. A correct answer requires just the expected final text and a
proper stop.

| Configuration | Six replays | Panel | New 20-case set with tools declared |
| --- | ---: | ---: | ---: |
| r98 plain | 6/6 | 18/24 | 17/20 |
| r98 DFlash2 | 1/6 | 17/24 | 18/20 |
| DFlash2, ordinary MMQ reversal | 5/6 | 17/24 | unmeasured |
| DFlash2, scalar reversal | 1/6 | 16/24 | unmeasured |
| DFlash2, small-batch reversal | 1/6 | 17/24 | unmeasured |
| DFlash2, all three reversals | 5/6 | 16/24 | unmeasured |
| DFlash2, delayed feature branch only | 5/6 | 18/24 | 16/20 |
| Combined candidate, plain | 6/6 | 18/24 | 17/20 |
| Combined candidate, DFlash2 | 5/6 | 18/24 | 16/20 |

Seed 7 was the only r98 DFlash2 success on the six replays. The
ordinary MMQ and all-path reversals lost it. On the separate panel
the ordinary MMQ reversal gained two successes and lost two. The
scalar reversal gained one and lost two. The small-batch reversal
reproduced all 24 raw outputs. That alone cannot establish dispatch.

On four 512-token chunks of independent text,
the all-path reversal increased mean KL divergence against the
FP32 expert diagnostic from 0.02838 to 0.03197 and reduced top-1
agreement from 91.86% to 89.90%. This reference keeps quantized
weights and changes the Q4_K and Q5_1 expert computation. It cannot
establish accuracy against an unquantized model. The corpus interleaves
96-word passages from the README, the content and operations guides
and the architecture reference at Paracetamol `15d5f93`, in that order.
The normalized input SHA-256
is `d499369e04bd406e469e502a425b35cfe8f63543989c38215e153e0af333f593`.

The independent [WikiText-2 raw test split](https://huggingface.co/datasets/ggml-org/ci/blob/927b3642933080f1b0e811e2f916e14c292992f9/wikitext-2-raw-v1.zip)
has SHA-256
`173c87a53759e0201f33e0ccf978e510c2042d7f2cb78229d9a50d79b9e7dd08`.
Use consecutive 2,048-token chunks and a 512-token batch and microbatch.
On the first eight chunks with F16 KV, verify all 4,352 reference
expert operations across 32 microbatches. The first two microbatches
in each chunk have no scored outputs and skip two final projections.
Score 8,184 positions using the complete F32 vocabulary and FP64
log-softmax. The all-path reversal increased mean forward KL on every
chunk, from 0.018765 to 0.022002 overall. Top-1 agreement changed
from 96.52% to 96.43%. Perplexities were 2.0032 on r98, 2.0055 on
the reversal and 2.0019 on the expert diagnostic. The small differences
in perplexity alone do not establish which path gives better answers.

For the longer native perplexity screen keep the same context and
batch sizes and use the first 40 chunks. Repeat with Q8_0 K and V
to match the report's cache type.

| Flash-Next plain | r98 | All three sums reversed | Relative change |
| --- | ---: | ---: | ---: |
| F16 KV | 3.3166 | 3.3196 | +0.09% |
| Q8_0 KV | 3.3183 | 3.3215 | +0.10% |

The [reported CUDA run](https://github.com/ggml-org/llama.cpp/pull/31247#issuecomment-7669620167)
used Qwen3.5 9B Q4_K_M and a Pascal GPU. Neither cache setting
reproduced its improvement on this model and GPU. Retain the r98
arithmetic. These comparisons do not resolve the other configuration.

### Feature capture

Plain evaluation with just the five DFlash2 target taps reproduced
the changed distribution even without any proposals. On layers 6,
16, 26, 36 and 46, expanding a side branch for the layer-input mean
interrupted the target HC fusion. On the 292-token graph the number
of fused chains fell from 93 to 88. Delaying expansion until the
attention input had entered the graph restored all 93. The mean is
still taken before per-layer embedding injection. All 4,940,800
feature elements across 292 + 90 + 4 tokens matched the reference.

On layer 6, 1,140 of 1,168 projection outputs differed between the two
computations. Both were close to a double-precision dot product, with
normalized squared error of 3.18e-15 fused and 1.74e-12 unfused.
The [feature-capture control](../testing-and-release.md#fast-flash-next-state-screen)
compares target logits across clean repeats and capture changes with
no draft proposals. On r98 identical plain repeats matched and
enabling capture changed 744,959 of 744,960 logits.

With proposals disabled and rollback depth matched, delaying the branch
restored the plain top-20 results. Ordinary plain has different rollback
settings. With real proposals, the 20-case no-thinking set gained
one success and lost three. The new misses included a closing marker,
a tool call in the text and an unsolicited explanation. On r98,
omitting tool declarations when no further tool was needed raised
this score to 19/20 on each route, with a new miss. Omitting tools
also broke both positive tool-call controls. The 24-case panel and
the 20 declared-tool cases on the combined candidate exactly reproduced
the raw outputs of the delay-only diagnostic on DFlash2 and of r98 on
plain. Keep the client’s tool declarations, template, raw errors and
exact answer checks intact.

### Where the duplicate begins

On the delayed-capture diagnostic, log all proposal IDs, row indices,
target choices and per-row hashes. The instrumented server reproduced
the uninstrumented final responses, slot and draft counts. With seed 7
it emitted 22 tokens from 18 proposals, accepting 15 over six rounds.
The first five blocks accepted all three proposals. In particular,
on the third block the target itself sampled the closing marker and
the start of the repeated answer. The first early stop was a matching
end-of-generation token at the end of the repeated answer. No rollback
preceded the duplicate.

The temperature-zero control used the same first three verification
blocks. The target logit hashes agreed through all twelve rows. It
chose end-of-generation in place of the closing marker. This gives
a suffix rejected at temperature zero and accepted at seed 7.
Replay the 386 prompt tokens as `292 + 90 + 4` on slot one,
with four slots, unified F16 KV, device capture and
three recurrent snapshots. Verify the prompt and all twelve full-row
hashes against the server. Save state before the third block at
position 394 and require an identical unmodified replay.

Keep the first two input tokens fixed. Change each of the two rejected
inputs separately and then together. The changed suffix affected
496,640, 248,320 and 496,640 logit elements respectively. Every
protected logit was identical. After removing the two rejected
positions and decoding the same continuation token all 248,320 logits
also matched exactly in all three trials. This excludes rejected
suffix leakage as the explanation for this decision on the tested path.
With and without actual proposals, the temperature-zero top-20
probabilities first diverged on the fifth generated row. The replay
does not establish equivalence across those two shapes or validate
the sampler's entire random-number and penalty history.

### Explicit xhigh

For the primary comparison use seven previously difficult completed
tool histories, all twenty additional declared-tool cases and two
requests that require a tool call. Set explicit xhigh and a 4,096-token cap.
Keep the messages, declared tools, sampling parameters and seeds.
Require a unique exact final answer with a natural stop, or the
specified function and arguments for the two live requests.

| Configuration | Seven replays | Further answers | Required calls |
| --- | ---: | ---: | ---: |
| r98 DFlash2 | 7/7 | 20/20 | 2/2 |
| Combined candidate DFlash2 | 7/7 | 20/20 | 2/2 |
| r98 plain | 7/7 | 20/20 | 2/2 |
| Combined candidate plain | 7/7 | 20/20 | 2/2 |

The raw model text matched across images on five of 29 DFlash2
requests and on all 29 plain requests. The visible answers and required
actions held throughout. This comparison supports the explicit xhigh
workflow. Keep the no-thinking failures as separate observations.

## Qwen4

### Repeated requests

After a fresh launch, run A, A, B, A on slot zero with no preceding
inference and no prompt cache. A is the xhigh request `List three colors.`
and B is `Explain how a stack differs from a queue. Give examples
involving books and a ticket line.`
Render each as a single user message through the managed template.
Use both the requested effort and template effort set to xhigh,
thinking enabled and the generation prompt included. Verify 27 and 42
input tokens respectively, all fresh. Force 320 tokens, ignore EOS and
use seed 42, temperature 1, top-k 20, top-p 0.95 and min-p zero with
penalties disabled. Sample in top-k, top-p, min-p, temperature order.
Compare IDs, decoded bytes, proposed and accepted counts and verification
steps. This tests repeatability. Answer quality needs separate natural
stops.

On r98 the two later A requests first diverged from the initial A at
tokens 4 and 61 on plain. Both MTP repeats diverged at token 49.
Token numbering starts at one. Two independent mechanisms contributed.

1. With 23 current tokens and four old rows, changing only the sign
   of masked V values reproduced all 123 changed attention outputs
   at the first discrepancy in layer 3. Changing only K did not.
   A separate half-precision matrix test with a zero weight and seven
   active keys changed 380 of 1,048,576 outputs when the hidden value
   changed sign. This is an observation on the tested GPU and compiler.
2. An MTP hidden row survived into a new sequence. The
   [sequence-start change](https://github.com/ggml-org/llama.cpp/pull/34213)
   at `16d749acb1523505a568aaca38df24e5d1dbf174` clears the carry
   before either consumer only for slots starting at position zero.
   Absent slots and nonzero continuations retain their state. The change
   alone left both token-49 differences. The early attention correction
   alone still diverged at tokens 113 and 244 with MTP.

### Masked attention

The test varies a hidden row while allowing a separate witness query
to see it. Compare every protected query exactly, repeat the visible
controls and check numerical error independently. A wave-wide decision
is insufficient when neighboring queries have different visibility.

| Grouped D256 test on ROCm | Failed comparisons out of 116 |
| --- | ---: |
| r98 | 98 |
| Tied accumulator alone | 98 |
| Clear rows hidden from the entire wave | 80 |
| Clear rows per query and preserve the packed accumulator | 0 |

The per-query implementation clears invisible V operands to positive
zero in registers. Uniform masks share one product. Mixed masks reuse
the original accumulator for each distinct query in the wave. For
packed output the two half updates must preserve each other. In an
isolated multiple-consumer loop the untied pair lost 256/256 odd
outputs twice. Tied updates and explicit packing both passed. On
unmodified r98, changing only this helper yielded identical library
bytes and results. The helper is needed when the new code shares an
input accumulator. See the [Clang AMDGPU builtin reference](https://releases.llvm.org/23.1.0/tools/clang/docs/AMDGPUBuiltinReference.html).

The per-query variant passed 10 targeted, 280 additional and 240
mixed-mask cases, 28 multi-sequence controls including sinks, and
36 required converted-KV cases with twelve additional observations.
All 96 converted-KV sign comparisons were exact. Sixteen maskless
controls matched r98. At 512 queries and 32,768 keys, 96 sampled
rows had normalized squared error 1.10e-5 against FP64. The tested
kernel used 40,064 bytes of shared memory. The occupancy API reported
a maximum of three active blocks. In a six-run counterbalanced
operator test, time rose 5.71% and 7.65% on two 2,048-by-2,048 shapes
and fell 6.17% and 6.74% on two 2,048-by-32,768 shapes. These are
isolated attention timings.

### Repeated requests on the combined diagnostic image

The replayed 17-patch tree
`4ab31854211edc161e6779ccd87fcff573bc2d1d` includes the delayed
feature branch, per-query attention correction and sequence-start
change. The diagnostic image used matching library substitutions.
At depth two the three A prefixes matched exactly including 323
drafted tokens, 156 accepted tokens and 162 verification steps each.
Plain also repeated exactly. On a separate greedy 128-token gateway
test with five A requests and an intervening B, plain went from four
distinct sequences on r98 to one on the candidate.

The original comparison of continuations **still failed** on both
routes. The cached request reused 346 tokens and processed one new
token. The cold request processed all 347. With matched work the
three repeated A-to-cached-continuation cycles on each route agreed
exactly, including after an intervening B. A separate depth-one MTP
diagnostic changed only the draft depth, verified in server arguments.
All three cold A results agreed with each other, with 194 drafted,
125 accepted and 194 verification steps each. The matched cached
cycles also agreed. The unequal-work test still failed. Keep MTP
experimental.

### Four practical reasoning cases

Run invoice, lookup, recurrence and subset selection with explicit
xhigh and the original 2,048-token cap. Use the same warm-up, xhigh
and short suites first. The tool calls in those suites can differ,
but the four task requests within each route were byte-identical.
The subset prompt had 815 fresh tokens on slot zero.

| Route | r98 exact answers | Candidate exact answers | Subset completion tokens on r98 and candidate |
| --- | ---: | ---: | --- |
| Q8 plain | 3/4 | 4/4 | 2,048 (limit) and 1,896 |
| Q8 with MTP at depth two | 4/4 | 4/4 | 1,749 and 1,398 |

Both r98 plain runs, one with the preliminary suites and one without
them, had identical token IDs for each request. The separate 8,192-token
diagnostic completed at 2,487 but diverged within the original
prefix. Keep the 2,048-token failure. The four tasks provide a bounded
comparison, with no basis to claim general model improvement.

### Independent xhigh holdout

Use eight additional tasks with explicit xhigh, seed 42, slot zero,
no prompt cache, ordinary managed sampling and a 4,096-token cap.
The first five exact answers passed on both images. On the sixth,
a Go trace with overlapping slice copies, both reached 4,096 tokens
without a final answer. Preserve the failed run on each. In a separate
supplement both returned the exact last two answers. No budgets or
seeds changed.

### Long retrieval with explicit xhigh

For Q8 plain, retain the two conditioned retrieval prompts and change
only the effort to xhigh on both images. On the first request all
74,041 input tokens were fresh. The second reused 73,525 tokens and
processed 40,125 new ones. The two images received byte-identical
requests. Each generated 165 tokens on the first and 273 on the second,
returning the exact values both times.
The [earlier default-effort miss](llama-cpp-refresh-2026-12-12.md#secondary-qwen4-35b-a3b)
remains a failure. The r98 control already passed with explicit xhigh.

### Polish and English writing

Run eight Polish and two English writing tasks through the gateway
with explicit xhigh, seed 42, slot zero, no cache and a 2,048-token
cap. These are qualitative controls. Three of the ten visible answers
matched byte for byte between the baseline and the combined candidate.

The bicycle-service prompt stated only Thursday afternoon. The r98
answer invented a 15:00 pickup time. The candidate invented a 14:00
pickup and an 18:00 closing time. Both supplied alternatives on the
one-sentence tram notice and the English reading-room notice. In a
Polish entrance notice r98 switched briefly to English, then rewrote
the notice. The candidate stayed in Polish but used awkward phrasing.
Restoring same-work repeatability did not resolve these failures.

### Splitting the same input

A cache hit changes the actual computation. In separate teacher-forced
diagnostics, split a 512-token chunk into two 256-token microbatches.
The unordered top-eight expert set changed on 5,431 of 20,224 router
rows. Forward KL against the unsplit output was 0.01417 on the 255
scored positions. Replaying all consumed expert IDs and weights from
the other geometry reduced this to 0.000458. The reverse comparison
fell from 0.01420 to 0.000457. Strict self-replay matched bit for bit.

Replaying only rows where membership changed removed 65–75% of the
difference. Replaying the complementary set removed 38–43%. The effects
interact. A change to the BF16 projection output removed an initial
layer-0 difference but, with the tested per-query mask variant, still
left 3,208 membership changes and KL 0.01371. Lower drift between
layouts does not establish a better answer. Keep batch size, precision,
slot, checkpoint and actual reused-token counts in comparisons.

The [raw and chat routes](https://github.com/ggml-org/llama.cpp/issues/33751)
can run different graphs even with zero cached tokens. On four
no-thinking tasks, two identical cold requests produced the same
output within each route. All four tasks failed the exact
answer requirement on each route. For example, raw invoice gave
the right total, 212, with an unsolicited equation. Chat gave 363.
Logging at verbosity five reproduced tokens, log probabilities and
stops. Both inputs had 717 identical tokens. Raw evaluated `201 + 512 + 4`.
Chat evaluated `13 + 188 + 512 + 4`. The extra checkpoint at the
start of the user message follows the server's chat span logic.
Disabling checkpoints just for this diagnostic produced equal token
IDs and selected log probabilities across both routes on all four
tasks. All four still failed. Keep checkpoints enabled in production.

In the BF16 projection diagnostic, the run with graph logging
reproduced the full logits of each corresponding run without logging.
At layer 3 the query, visible key and value inputs and every shared
mask entry matched. The extra columns in the longer mask were
negative infinity. Attention outputs first differed at zero-based
position 152. The first change in expert set appeared at 450.
In total 192 positions changed on all 16 heads, including 152–247
and twelve eight-token groups in the second half. This is separate
from changing hidden values within one shape.

A standalone replay of the captured inputs reproduced all three
attention outputs exactly. The query and key counts were 512 and
512 for the full input, 256 and 256 for the first half, and 256 and
512 for the second half. With normal Stream-K reduction, joining the
two halves differed from the 512-token call in 786,371 elements.
For this operator alone, lower the reported occupancy ceiling from
three to two blocks. Both shapes then process whole output tiles and
the joined result matches the full result exactly. Against a direct
FP64 reference over the same inputs, normalized squared error was
9.79e-7 for the original full shape and 7.40e-7 for the combined
halves. The repeatable whole-tile result was slightly less accurate
at 1.19e-6. Retain the normal dispatch. This control isolates one
source of rounding differences without establishing equivalence of
whole-model results across batches.

## Rebuild and verification

Build both normal images with `build llama-cpp --no-cache` in
separate namespaces. Keep the upstream revision, ROCm pin and model
catalog fixed. The baseline uses 15 patches. The 17-patch candidate
adds per-query value masking on `gfx1151` and the sequence-start
correction. It changes layer-input expansion in the existing pipeline
patch and updates offsets in the following graph patch. Both trees
replayed from the pinned source with checked application in order.

| Normal image | Local image ID |
| --- | --- |
| r98 | `4aec6ce6ea34236ceb91e97f496337e7c4b3014442a6febc9931cdbfd6e400ce` |
| Candidate | `c9ba1e8ae957800d5abb9f78ce405c8b032717009a03c84b0baf9aeeba1c6b24` |

For each normal image all seven installed library hashes matched its
diagnostic control. Verify the patch labels, loader dependencies,
`pip check`, CPU router and direct startup, device absence, root
filesystem, privileges, health and exact removal. Both passed.
The candidate ran all eight sequence-start fixture cases against
the extracted upstream preamble during its build. The preamble
digest also rejected the uncorrected source in a separate control.

Both builds started at Paracetamol `a4831c0`. The r98 checkout was
clean. The candidate included the working changes later committed
locally as `093c1e4` on `reliability/r99`. All 34 recorded
build input hashes matched that commit. Both used the same compiler,
all four declared targets and the same ROCm release. The probes for
each source tree ran against the libraries from the corresponding
image. Only `gfx1151` was available for GPU runs.

| Matched native check | r98 | Candidate |
| --- | --- | --- |
| Masked attention, 32 shapes and 116 protected comparisons | 98 failures | All exact |
| Capture enabled, 744,960 logits | 744,959 differences | All exact |
| D64, D96, D128 and K192/V128 grouped attention | 4/4 | 4/4 |
| GDN prologue and GDN operations | 16 and 136 passed, 4 expected unsupported | Same |
| MoE, skipped rows, top-k | 120, 405, 694 passed | Same |
| Maintained operator groups | 560 passed, 3 expected unsupported | Same |
| Convolution rollback and replay | 40 and 4 passed | Same |
| F16, Q8_0 and Q4_0 context copies | 4 per type passed | Same |

Both passed all eight lifetime controls and the recurrent-state
test. Its deliberate negative failed the independent reference.
Populated Flash-Next state restored with zero measured error on both
images, including the causal rollback and clear controls. The
candidate also restored exact logits after capture was disabled again.

## Production gateway and repeat checks

Use the same frozen checkers on both normal builds. The acceptance
binary SHA-256 is
`b2c22713c993bb5fa1fc244857279b4d29a093fa8ae0ad92ac872e805d01c409`
and the smoke checker SHA-256 is
`d0c573e2dbb663574f372d9fc85c40d69739c0a05bf19bbe97594414d253cf80`.
Both Strix Halo host checks passed. Start a fresh gateway for each
observation. Use the same model, four slots, one client, F16 KV,
the correlated reports and CPU-only code grading.

Flash-Next passed the seven-case smoke and the independent four-case
xhigh suite on both images with both presets. Both matched xhigh
comparisons passed. The smoke coding case finished in 1,985 and 1,459
generated tokens on DFlash2, and 1,500 on each plain image. On the
xhigh sequence test DFlash2 accepted 346 of 396 draft tokens in
132 verification steps on r98 and 346 of 399 in 133 steps on the
candidate. Total generation was 478 and 480 tokens. Plain generated
278 tokens on each image without draft counters.

On the normal direct Qwen4 servers the identical A/A/B/A sequence
reproduced the diagnostic observations including content, token hashes
and draft work. Both candidate routes passed the fresh repeats and
matched cached cycles. The strict cached-versus-recomputed continuation
still failed at the first token on plain and the thirteenth token with
depth-two MTP. Neither case permits a cache-layout equivalence claim.

### Qwen4 coding limit

Keep the seven-case smoke separate from the independent four-case xhigh
suite. All four Qwen4 configurations passed the latter on fresh gateways
and both paired comparisons passed. MTP accepted 263 of 270 proposals
in 135 verification steps on r98 and 262 of 268 in 134 steps on the
candidate's sequence test.

On smoke both routes passed the six cases preceding coding. All four
coding requests used slot three and 182 fresh tokens. The coding
request was identical within each route. It used greedy xhigh,
a 2,048-token limit and the same CPU-only grader.

| Route | r98 | Candidate |
| --- | --- | --- |
| Plain | FAIL at 2,048 | FAIL at 2,048 |
| MTP depth two | PASS at 1,248 | FAIL at 2,048 |

None of the failures returned any code. The plain outputs first
differed at byte 455 and MTP at byte 222, counting from one.
The [earlier r98 plain overrun](llama-cpp-refresh-2026-12-12.md#secondary-qwen4-35b-a3b)
remains a failure.

For MTP, compare the two candidate changes independently using
the same frozen smoke checker and verified diagnostic libraries.
The sequence-start change alone reproduced the complete r98 reply
and draft counts (697 accepted of 1,100 in 550 steps). The per-query
attention correction alone reproduced the candidate reply and counts
(1,139 of 1,814 in 907 steps). This isolates the change sufficient
to reproduce the budget miss in this comparison.

For each affected candidate route run one separate diagnostic with
the earlier 8,192-token and 360-second coding limits. Allow 480 seconds
for the whole suite. Only the output cap changed in the coding
request. Check that the slot, input work and entire decoded prefix
match the scored run. MTP matched all 7,566 prefix bytes and
finished in 2,339 tokens. Plain matched all 6,946 and finished in
3,967. Both programs passed the same sandboxed CPU grader. The scored
screen keeps its original limits and failures. The change in generation
length matters even when the eventual program passes.

### Qwen4 at 32K with explicit xhigh

In the 320-token repeat check, MTP on r98 used 128, 154 and 153
verification steps for A. The candidate used 162 every time. Each step
took about 54–55 ms across the two images. Equal token budgets can
require different amounts of work.

For a separate greedy check use the
[original r98 packet](llama-cpp-refresh-2026-12-12.md#embedded-head).
Verify the 32,768 input tokens, rendered prompt text SHA-256
`3f1a900f374b504c20ac379a2299eec3c91785af939b44cfabd54c3280fe5d26`,
xhigh, seed 42, slot zero and zero cache hits. Keep the ordinary
shared pool and both F16 caches. Compare the decoded bytes and
finish at 128 generated tokens. These are bounded prefixes.

On plain, use four fresh servers in baseline, candidate, candidate,
baseline order and two cold requests on each. All four r98 prefixes
matched the earlier reference. All four candidate prefixes matched
each other and first differed from r98 at decoded byte 218.
Pooling the native times gives 919.18 and 904.12 prompt tokens/s
and 24.68 and 24.54 generated tokens/s, respectively. Time per token
rose 1.66% on input and 0.57% on generation. The output lengths
match but the computations follow different continuations.

Stop the MTP comparison on the first discrepancy in each build.
The two r98 prefixes matched plain, but accepted 76 of 102 draft
tokens in 51 steps and 75 of 104 in 52 steps, respectively. Both
counter patterns also occurred in the prior r98 screen. On the first
candidate request MTP accepted 74 of 104 in 52 steps. Its prefix
differed from its own plain control at decoded byte 294, despite the
identical prompt token IDs. Preserve the counter and prefix failures
separately. There is no paired MTP timing result.

### Why the MTP prefix changed

On the frozen packet, the MTP sequence-start change alone reproduced
the r98 prefix. The per-query attention change alone reproduced the
candidate MTP prefix and counters. A separate depth-one candidate
diagnostic accepted 56 of 71 in 71 steps. Its prefix also diverged
from candidate plain at byte 294.

For the normal builds, repeat the same cold requests with the eight
highest pre-sampling probabilities. Verify the decoded prefixes and
compare token IDs. Plain first changed across builds at token 55.
Candidate MTP first differed from candidate plain at token 69.
On r98 both routes returned the same 128 IDs.

In a separate candidate diagnostic, trace the F32 target rows
before sampling. Check row indices, positions, proposals, chosen IDs and
verification steps. Keep the original request without probability
reporting. Verify the same prefixes, all 128 IDs and the original
candidate draft counters. Compare the top two IDs and logit gap for
each emitted token to the independent probability run. Both routes
agreed throughout, with gaps within 1e-5. The first target-row hashes
already differed between routes before any proposal.

All 68 IDs before the split matched. At token 69, plain evaluated one
input row and chose token 14040 by 0.08798 logits over token 69892.
MTP evaluated three rows in its thirtieth verification step. On the
first row the target ranked the proposed 26388 first, 0.12079 logits
above the same runner-up. Each emitted token was its own target's
highest-ranked token, including this one. This rules out accepting a
lower-ranked proposal at the split. It establishes a difference in
the target computations without determining which output is better.

### Separating capture from verification

Qwen4 needs all pre-head residual rows for MTP. With this export
enabled, the target can defer the final-layer row selection until
after the last feed-forward block. Isolate that difference on the
same cold packet in two diagnostic launches. First request the device
rows on the plain target without a draft. Then run MTP with a minimum
of three proposals required for verification and the draft length
capped at two. No proposal can enter target verification. Confirm the
activation, settings and 128 single output rows without any
verification blocks.

All 128 full-row hashes matched across those two diagnostics. They
reproduced the first MTP hash and the remaining 127 plain hashes.
Both kept all 128 plain token IDs. Thus the initial change can be
reproduced by hidden export alone and does not explain the later
change of winner. With real MTP verification, hashes started
differing from that export control at token two.

### Crossing history and verification width

Replay the exact prompt on the matching candidate libraries. Use
slot zero, two recurrent snapshots, unmasked device export and the
server's checkpoint splits of 38, fifteen times 2,048, 1,494, 512
and 4 tokens with 512-token microbatches. Check the original prompt
row and identical input IDs. Processing single tokens reproduced
all 69 hashes from the capture control. Replaying 30 groups of
three tokens reproduced all 90 verification-row hashes, including
the rejected rows.

Save each state at position 32,835 after 67 generated tokens have
been processed. The next input is the shared 68th token. Evaluate
that token alone and with the two recorded proposals after restoring
each snapshot. Verify the unchanged replays exactly.

| Earlier work | Current input rows | Winner at token 69 | Margin over runner-up |
| --- | ---: | ---: | ---: |
| Single tokens | 1 | 14040 | 0.08798 |
| Single tokens | 3 | 14040 | 0.05031 |
| 29 verification blocks | 1 | 26388 | 0.11203 |
| 29 verification blocks | 3 | 26388 | 0.12079 |

Changing width at the decision changed 248,318 of 248,320 logits
in each history. Changing history switched the winner at either
width. Replacing the two future inputs separately and together
preserved the protected rows. On another replay, perturb all 20
rejected inputs in the earlier 13 partial blocks. The affected rows
changed but all 67 retained rows and all three rows of the next
verification remained exact after rollback. This excludes the
values of those rejected tokens as the explanation for the split.

Finally replay the same 67 inputs without any rollback. At the
decision always process one token. All four schedules share the same
prompt snapshot and preceding token IDs.

| Processing of the previous 67 inputs | Rollbacks | Winner | Margin |
| --- | ---: | ---: | ---: |
| Only the committed part of each of the 29 blocks | 0 | 14040 | 0.07228 |
| 33 pairs, then one token | 0 | 69892 | 0.00915 |
| 22 triples, then one token | 0 | 69892 | 0.19524 |
| One token, then 22 triples | 0 | 26388 | 0.07209 |

The last two schedules have the same number of batches of
each size. Changing their order changes the winner. In an additional
control, process triples, retain just one token each time, and
replace both unused inputs on every step. All 134 changed inputs
had measurable effects on their own rows. All 67 protected rows
and the following decision matched exactly. Grouping by itself can
therefore change the winner without an acceptance or rollback error.
This one prefix cannot establish general equivalence of speculative
state or the quality of the resulting answers.

## Flash-Next service behavior

Each ordinary gateway passed all 18 lifecycle cases and both matched
comparisons passed. They cover idle and active slot reuse,
cancellation, workers and media changes.

For the concurrent check, warm the backend and preflight first.
Launch four xhigh clients together, one per slot, with the shared
262,144-token context. Confirm all four slots busy and then idle.
Each client requests the integers 1 through 64 separated by single
spaces, with 82 fresh prompt tokens, greedy sampling, seed 42, prompt
cache disabled and a 4,096-token cap. Check exact final text, stop
and four distinct correlated reports. All sixteen answers passed.

| Build and preset | Generated | Wall s | Aggregate tokens/s | Requests/s | Per-client seconds in slot order |
| --- | ---: | ---: | ---: | ---: | --- |
| r98 DFlash2 | 1,714 | 26.18 | 65.46 | 0.153 | 16.78, 26.03, 26.03, 26.17 |
| Candidate DFlash2 | 1,699 | 23.80 | 71.38 | 0.168 | 23.42, 23.80, 15.36, 23.80 |
| r98 plain | 1,088 | 15.32 | 71.04 | 0.261 | 15.31, 15.31, 15.31, 15.31 |
| Candidate plain | 1,088 | 15.31 | 71.04 | 0.261 | 15.31, 15.31, 15.31, 15.31 |

Divide all generated tokens, including reasoning, by elapsed wall
time. DFlash2 produced more tokens to answer the same question.
These single observations exercise concurrent correctness. The
different work and slot histories limit performance comparisons.

## Independent xhigh coding

Use the [version-two policy](../../tools/llama-acceptance/README.md)
with the 32,768-token Go and 8,192-token Python tasks. Require the
grader’s own positive and negative controls and execute generated
code only in the CPU grading sandbox. Keep the first attempt, and
any prescribed repair or fresh seed, including unsuccessful attempts.
The tasks and ceilings are separate from the seven-case smoke.

All eight Flash-Next first attempts passed the deterministic value
and ownership tests with a normal stop. Both paired comparisons
passed. Within each preset the requests, complete replies, token
counts and draft counters matched across builds.

| Preset | Go tokens | Python tokens | Go decode seconds, r98 and candidate | Python decode seconds, r98 and candidate |
| --- | ---: | ---: | --- | --- |
| DFlash2 | 17,137 | 4,777 | 488 and 479 | 142 and 139 |
| Plain | 21,263 | 2,160 | 913 and 913 | 90 and 90 |

Prompt work was 252 fresh tokens for Go and 238 for Python. DFlash2
accepted 10,308 of 20,484 proposals over 6,828 verification steps
on Go and 2,732 of 6,132 over 2,044 steps on Python. The route that
completed sooner changed with the task.

### Qwen4 coding review

All first requests and the paired fresh prompts were byte-identical
within their route across builds. Both plain Go first attempts missed,
triggering the prescribed repair and fresh attempts. All answers
stopped normally within the output limits.

| Route | Go first, 42 | Go repair | Fresh 1234 | Fresh 2026 | Python first, 42 |
| --- | --- | --- | --- | --- | --- |
| r98 plain | Miss, 3,971 | Pass, 1,811 | Pass, 3,611 | Pass, 8,477 | Pass, 2,337 |
| Candidate plain | Miss, 5,852 | Miss, 6,239 | Pass, 2,751 | Pass, 6,446 | Pass, 2,811 |
| r98 MTP | Pass, 8,012 | — | — | — | Pass, 1,869 |
| Candidate MTP | Pass, 4,386 | — | — | — | Pass, 2,751 |

Numbers count generated tokens. The r98 Go program used the source
index as the element index and could repeatedly enqueue the same
element. The grader stopped it at 120 seconds. The candidate removed
the heap root and then tried to replace it, indexing an empty heap.
Its repair added a prohibited `main` function and failed to compile
with the harness. Both plain runs and their matched comparison remain
REVIEW. Both MTP arms and their comparison passed. This result is
specific to these tasks. The short smoke failure, 32K prefix mismatch
and unequal-cache failures still apply.

## Flash-Next timing at 128K

### Fixed token-count gate

Use the [separate perf gate](../../tools/llama-acceptance/campaign.md)
with the 5% time-per-token threshold. The synthetic performance
document has 130,852 fresh input tokens. It uses thinking off, seed 42,
temperature zero, no cache and exactly 64 generated tokens. These
are deliberate cutoffs. The check measures timing only. Use four
fresh servers per block in baseline, candidate, candidate, baseline
order. Keep the 5% threshold and a single further block for REVIEW.
Pool native times. A positive change in time per token is slower.

| Preset and block | Prompt tokens/s, r98 to candidate | Change | Generated tokens/s, r98 to candidate | Change | Verdict |
| --- | --- | ---: | --- | ---: | --- |
| DFlash2 | 682.63 to 678.88 | +0.55% | 33.39 to 30.01 | +11.27% | FAIL |
| Plain 1 | 710.17 to 696.91 | +1.90% | 20.48 to 20.42 | +0.28% | REVIEW |
| Plain 2 | 704.78 to 715.10 | −1.44% | 20.44 to 19.47 | +4.98% | REVIEW |
| Plain pooled | 707.47 to 705.88 | +0.22% | 20.46 to 19.94 | +2.64% | REVIEW |

All eight plain replies matched exactly. Keep the 3,448 ms
candidate generation in the second block. The other seven took
3,118–3,143 ms. The pooled generation spread was 10.34% and the
two order directions disagreed. Do not infer a repeatable small
difference from the pooled change.

DFlash2 generation took about 216 ms more per 64 tokens on average.
All four requests were byte-identical. Both replies agreed within
each build but differed between builds at byte 200. Each r98
request accepted 39 of 69 draft tokens in 23 verification steps.
The candidate accepted 37 of 74 in 25 steps. This adds 8.70% more
verification steps. Total generation time divided by step count
rose from 83.34 to 85.31 ms, or 2.36%. This normalization includes
drafting and other generation work. It does not measure isolated
kernel time. Preserve the gate failure.

To isolate the change in draft work, send the same cold request to
each of two diagnostic images. Delayed feature capture alone reproduced
the candidate's exact 64-token output and all three counters. The
attention change alone reproduced the r98 output and counters. The
change in verification work is reproducible with delayed capture.
One run per diagnostic cannot isolate a change in kernel speed.

### Separate xhigh timing

For the primary usage pattern repeat the same cold experiment on
the normal builds. Change only `reasoning_effort` from `none` to
`xhigh` in the request. The template now produces 130,892 input
tokens. Retain four slots, one client, the same order, zero cache
hits and a 64-token cutoff. Check the correlated gateway reports,
backend timings and stop on length. Use one additional block in
reverse order only if the pooled slowdown or within-build spread
exceeds 5%. This is a timing diagnostic. It cannot assess answer
quality or replace the fixed token-count gate.

| Preset | Prompt tokens/s, r98 to candidate | Change | Generated tokens/s, r98 to candidate | Change |
| --- | --- | ---: | --- | ---: |
| DFlash2 | 664.07 to 674.17 | −1.50% | 32.61 to 31.56 | +3.35% |
| Plain | 712.94 to 709.38 | +0.50% | 20.88 to 20.91 | −0.13% |

The two DFlash2 runs on each image had identical output and counters.
The two builds first differed at byte 208. On r98 each request accepted
38 of 69 in 24 steps. The candidate accepted 37 of 74 in 25.
Generation time divided by verification steps went from 81.77 to
81.13 ms (−0.78%). Within-build spread on prompt and generation
stayed under 0.65%. The additional step accounts for the direction
of the change in this sample.

All eight requests were identical after removing the preset name.
The four plain prefixes matched each other and the two r98 DFlash2
prefixes. The largest within-build spread on plain was 1.77%. Neither
xhigh timing comparison triggered a second block. All eight stopped
during reasoning. Use the complete coding and tool-call checks above
for answer quality.

## Near-limit xhigh history

Use the [history suite](../../tools/llama-acceptance/README.md)
on a fresh gateway per preset and image with seed 42, explicit xhigh
and the managed thinking temperature of 1.0. The table contains 9,149
records. Ask for the same five values on a cold request, a cache-enabled
population and an exact repeat. Change the final value, then append two
new requests for disjoint sets of four older values plus a marker.
Preserve the complete assistant history on both appends. Stop each
run on its first miss.

The r98 DFlash2 cold and population requests and the full response
choices reproduced the [previous result](llama-cpp-refresh-2026-12-12.md#near-limit-xhigh-history)
exactly. The cold answer passed. The population request reused 247,157
of 247,161 tokens and returned the value from record 4,575 for the
third requested key, 4,574.

The candidate DFlash2 request was byte-identical to the r98 cold
request, including the table and requested keys. It stopped normally
after 547 tokens and returned record 9,147 for the last requested
key, 9,148. The first four records were correct. All input was fresh.
The two individual results are FAIL and the paired comparison is
BLOCKED.

Both plain builds passed all six cases and their matched comparison.
The requests, complete response choices, measured input, cache and
output counts were identical across builds. The earlier r98 plain
requests and choices also matched. On each build the last input reached
249,291 tokens.

| Plain phase | Input | Reused | Generated |
| --- | ---: | ---: | ---: |
| Cold | 247,161 | 0 | 769 |
| Population | 247,161 | 247,157 | 769 |
| Repeat | 247,161 | 247,157 | 769 |
| Edit | 247,161 | 245,113 | 1,146 |
| First append | 248,406 | 248,306 | 786 |
| Second append | 249,291 | 249,191 | 865 |

In two separate diagnostic launches, retain the same checker,
history suite, sampling and stop rules. Delayed feature capture alone
reproduced the candidate cold miss. The per-query attention change
alone reproduced the r98 cold success and subsequent population miss.
Each match included the request, full response choices, token counts,
draft counts and verification steps. Delaying capture sufficed to
move the failure earlier on this history, even though it fixed the
short native graph check. One history cannot establish a change in
general error rate. Prefer plain for the measured near-limit workflow.

## ROCm and Vulkan controls

Use the same selected Strix Halo device for each of the 16 sequential
throughput commands. Both normal builds passed all checks of image,
catalog bytes, parameters, backend, native device, GPU layer policy,
KV offload, sample counts and finite positive timings. A Qwen3 0.6B
Q8_0 control used 32 prompt and 16 generated tokens once per backend
and build. Treat these four small runs as execution checks only.

Use dense Qwen3.8 27B UD-Q8_K_XL for 512 prompt and 128 generated
tokens with three repetitions per cell. Set Flash Attention on and
batch and microbatch to 2,048 and 512. The table shows total tokens
divided by total native sample time for each operation, with changes
in time per token calculated before rounding. Both caches use the
indicated type.

| Backend | Depth | KV | Prompt tokens/s, r98 to candidate | Change | Generated tokens/s, r98 to candidate | Change |
| --- | ---: | --- | --- | ---: | --- | ---: |
| ROCm | 0 | F16 | 423.73 to 424.47 | −0.17% | 7.38 to 7.39 | −0.10% |
| Vulkan | 0 | F16 | 406.87 to 403.41 | +0.86% | 7.36 to 7.37 | −0.16% |
| ROCm | 32,768 | F16 | 311.86 to 310.09 | +0.57% | 6.62 to 6.63 | −0.04% |
| Vulkan | 32,768 | F16 | 310.98 to 305.09 | +1.93% | 6.85 to 6.85 | +0.08% |
| ROCm | 32,768 | Q8_0 | 307.63 to 303.86 | +1.24% | 7.03 to 7.07 | −0.54% |
| Vulkan | 32,768 | Q8_0 | 302.97 to 303.58 | −0.20% | 7.06 to 7.06 | +0.07% |

No dense case triggered the 5% investigation threshold. These single
pairs check execution and screen for large regressions. They cannot
qualify a speed change or establish model quality.

## Reproduction and remaining work

Use the [matching native probes](../../tools/llama-acceptance/README.md#prepare-matching-source-native-probes)
and [campaign](../../tools/llama-acceptance/campaign.md). The masked
attention and capture checks are opt-in. Run them on r98 first to
confirm the two known failures. A proposed correction should retain
the visible mutations and restore the protected outputs exactly.
Then repeat the same cold and cached requests, the bounded coding
screen and the first failed history phase before spending time on the
longer suites. Keep the two Qwen4 fixes separate from the Flash-Next
capture change when testing alternatives.

The tracked kit supplies the native probes and ordinary campaign
fixtures. The supplemental replays, diagnostic builds, score tables
and raw observations are private operator evidence. Independent
suites here do not constitute a complete `all` pass. Keep the earlier
no-thinking, conditioned retrieval and QSA physical-span limitations
open. Full MTP lifecycle, other cache layouts, multi-GPU and
[`gfx1150`, `gfx1200` and `gfx1201`](../llama-cpp-cross-architecture.md)
remain unqualified by these results.

The deployed r98 image remained unchanged. No gateway or benchmark
container was left running.
