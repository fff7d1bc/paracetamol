# llama.cpp refresh, 2026-11-24

This record covers the `e300919-r81` to `33aeb17-r83` llama.cpp source update.
It is a dated acceptance record for the tested tuple, not a new general
baseline and not evidence for any other hardware class.

## Decision

Accepted on the available `gfx1151` Strix Halo host with the scope below.
Upstream is followed to `33aeb17`, the fourteen retained patches are rebased,
and the temporary HIP MMQ activation-sum compatibility patch is retired in
favour of upstream's corrected Q8_1 auxiliary sums.

One scoped regression remains: the **plain** completed-tool-call replay fixture
with thinking off fails five of six sampled cases, returning the correct value,
a closing `</think>` tag and the value again. The terminal choice is a
documented near-tie and no checked arithmetic is wrong. The user workflow does
not use no-thinking. Thinking, effort, tool, lifecycle, coding and DFlash2
routes pass and remain required. The QSA switch grid in this record did not
make the graph path a demonstrated cause of the failure.

## Identities

| Item | Value |
| --- | --- |
| Outgoing upstream pin | `e300919cc704ddde3a8a8346a8714f57eeeee71b` |
| Outgoing patched tree | `3feef8890541d6aea680114e71b56599841b268d` |
| Outgoing image | `llama-cpp-ubuntu26.04-rocm10.2-e300919-r81` = `sha256:a79751f1be37d1184bad057bed946a44ad977a51a56d482441883b5457b8b4a4` |
| Incoming upstream pin | `33aeb17f85869279e3821f746bc645357139bc2c` |
| Incoming patched tree (r83) | `86116dba417f845ba928895ac77d6d1431ec76db` |
| Candidate image | `llama-cpp-ubuntu26.04-rocm10.2-33aeb17-r83` |
| Candidate immutable ID | `sha256:0a3055873ca06704375b433c8d7cb2bee1c26d7b55c1474a37e60f2af16184ce` |
| Intermediate r82 tree (with the compat patch) | `afac4ee27041f28facbf7d21f37962e7786797ba` |
| Intermediate r82 image | `llama-cpp-ubuntu26.04-rocm10.2-33aeb17-r82` = `52cc6f86853eb8dfea55d4eed3e5256c0b5951790e2a54976f8b5b231509161c` |
| Acceptance checker | `91d64a260d8905f8301fde4a2a3553fa3610424d94f2de13db80399f1e74a0d4` (schema `paracetamol.llama-acceptance.v4`) |
| CPU grader | `sha256:cc00190ffe005672cbe014e3a9aacd361d3ba3a1170cd220c4c1864518179fd7` |

The r82 image and campaign are intermediate evidence for the reworked patch
stack. The accepted candidate is r83, which removes the compat patch.

## Patch dispositions

Applied, rebased or unchanged (fourteen): `hip-apu-host-buffer`,
`quantized-kv-flash-attention`, `qwen4exp-direct-reader`,
`process-allocation-policy`, `hip-strix-halo-graph-recapture`,
`hip-strix-halo-tiled-gdn`, `hip-qwen4exp-qsa-kernels`,
`hip-qwen4exp-pipeline`, `hip-qwen4exp-graph-optimizations`,
`topk-moe-boundaries`, `hip-qwen4exp-decode`, `qwen4exp-mmq-scheduling`,
`server-speculative-metrics`, `dflash-mtmd-position-gap`.

Retired:

| Patch | Reason | Evidence |
| --- | --- | --- |
| `hip-mmq-activation-sum-compat.patch` | It is a trajectory pin, not a speed patch. It no longer preserved the frozen replay at `33aeb17`, and it made HIP MMQ diverge from upstream's corrected Q8_1 sums. | r82 carried the patch and DFlash2 failed `off-replay-seed-42`; reversing the patch also failed. With the patch removed, r83 passes DFlash2 12/12 and moves the residual sampled failure to plain. The historical mechanism record found no wrong upstream arithmetic and measured the upstream correction favourably. |

Its three build-context inputs and the build-time
`build-mmq-activation-sum-test.sh` policy fixture are removed. The `mmq-sum`
acceptance control is removed with it; the `qsa-host-span` control remains.

The refresh absorbs upstream's GDN replay-instead-of-rollback design, the
server prompt-cache changes at the pin and the other `33aeb17` changes. The
reworked patches keep the compact QSA path, the tiled GDN prefill kernel, the
fused single-token decode, the scoped pipeline fusions, the small-MoE
scheduling subset and the reporting-only speculative counter. DFlash2 enables
`rs_replay` (`n_rs_seq = draft.n_max`), so the tiled GDN and fused decode
kernels are inactive in that mode; plain mode retains tiled prefill.

## Fast-gate results

Fresh v4-checker observations on the exact images. Each suite ran in its own
gateway observation unless noted. The baseline lifecycle, coding and history
evidence is the earlier r81 campaign record because the fast gate re-ran only
the baseline short and prefill cases.

| Gate | Baseline r81 | Candidate r83 |
| --- | --- | --- |
| Short diagnostic, plain | 12/12 PASS | 6/12: `off-replay` seeds 42, 1234, 2026, 99 and temperature-zero FAIL with the terminal-tag/repeat pattern; seed 7, effort low/medium/xhigh, omitted-effort and both nested-tool cases PASS |
| Short diagnostic, DFlash2 | 12/12 PASS | 12/12 PASS |
| 32K cold prefill, plain | 32,903 tokens, 42,960.75 ms, 765.89 tok/s | 32,903 tokens, 42,813.82 ms, 768.51 tok/s (0.34% faster; inside the predeclared 10% tolerance) |
| Lifecycle, plain | 18/18 (r81 campaign) | 18/18 |
| Lifecycle, DFlash2 | 18/18 (r81 campaign) | 18/18 |
| Coding v2 first attempts, plain | both tasks PASS (r81 campaign) | both tasks PASS; 8/8 grader self-tests |
| Coding v2 first attempts, DFlash2 | both tasks PASS | both tasks PASS; 8/8 grader self-tests |
| History | known `history-cold` near-limit FAIL | `history-cold` output-limit; same known near-limit class |
| Prefill conditions | known `condition-epsilon-113600` FAIL | same known failure; all other condition cases PASS |

The five plain `off-replay` failures are the scoped acceptance below. No new
failure class, no truncation outside the declared output budget, and no
infrastructure, guard, reset or cleanup failure occurred.

The DFlash2 32K prefill residual was investigated after this record. Matched
fresh observations, the rejected tiled-GDN and pending-store attempts and the
replay-convolution attribution are in the
[DFlash2 prefill record](llama-cpp-dflash2-prefill-2026-11-25.md). The r83
baseline is accepted with that residual; plain 32K prefill is flat, and the
record holds the 100K direct pp/s baseline and the DFlash2 100K residual.

### Prefill ordering observation

Running `prefill` after the short diagnostic on the same gateway changed
`prefill-32k-cold` from PASS to a wrong-value sampled answer on the unchanged
r81 baseline, with an identical request. Running the same suite in a fresh
gateway restored PASS. The factor is the preceding slot/request state, not the
engine. The `*-prefill-after-short` evidence path preserves the failed ordering.
The kit must run the prefill suite in its own gateway observation, or before
short/lifecycle requests, until the slot-state dependence is removed. This is a
kit-state observation, not a source regression.

## Known limitation: plain thinking-off completed-tool-call replay

The fixture is one 386-token completed tool-call replay with the managed
non-thinking sampler policy (temperature 0.7). The failing reply contains the
exact requested value, a closing `</think>` tag and the value again, then
terminates naturally. It is not a retrieval miss, truncation, forced stop or
infrastructure failure.

The recorded mechanism is a near-tie, not a wrong operation:

- after ten identical sampled tokens the `</think>`-minus-EOS margin changes
  from `+3.26` to `-2.88`; every sampler, including greedy, flips;
- the fused HC projection matches an independent F32 FMA tree and is closer
  to the FP64 reference on 1125 of 1168 captured dots;
- the upstream maintainer's KLD measurement favours the corrected sum, and
  pristine upstream passes both corrected and reversed arms;
- the earlier source-level and same-binary controls isolate the MMQ auxiliary
  values and the site-six HC injection projection as trajectory-changing, not
  as demonstrated arithmetic defects.

The compat-patch removal flips the same near-tie from DFlash2 to plain. The
r82 campaign failed DFlash2 with the patch; r83 fails plain without it, while
DFlash2 passes 12/12. Neither state pins both, and no further pin is adopted.

Scope: the acceptance applies to the plain completed-tool-call replay family
with thinking off. Other no-thinking prompts are not waived. Any new failure
in a thinking, effort, tool, lifecycle, coding, history, prefill or DFlash2
case blocks. Revisit if upstream changes the QSA/speculative path or a new
structural symptom appears. Do not use it to excuse a new failure or relabel a
FAIL as PASS.

## QSA switch grid (2026-11-25)

The grid ran on the r83 image through a private direct-launch diagnostic
server (plain model, one slot, the managed router preset) with the six saved
`off-replay` requests in the same order per mode.

| Kernel | Graph | Failing cases |
| --- | --- | --- |
| 1 | 1 | seed 42, seed 1234, seed 99, temperature zero (4/6) |
| 1 | 0 | seed 7 (1/6) |
| 0 | 0 | seed 42, seed 1234, seed 99, temperature zero (4/6) |

The compact graph path did not add any failure over the fully disabled mode;
the same failure set appears with both QSA switches off. The selected-key
kernel with the dense selection mask produced the fewest failures but a
different trajectory (seed 7). The direct server's one-slot state differs from
the four-slot managed gateway, so the exact per-seed sets are not comparable
across the two harnesses; the graph-vs-disabled comparison is internally
matched.

Conclusion: no graph-path-specific structural defect is demonstrated on
`33aeb17`. The failure persists on the upstream selected-key path, supporting
the near-tie explanation and the scoped plain limitation. The planned
per-layer selected-ID/mask dump was not built because its decision gate (the
graph path being the severe lever) was not met. Revisit only if upstream
changes the QSA/speculative path or a new structural symptom appears.
not waived.

## Evidence

Private evidence stays below ignored `build/llama-refresh-2026-11-24/`:
the r82 campaign summaries, the r83 build log, the frozen v4 checker, the
fast-gate per-suite summaries and the ordering-failure copy. No private host
identifier or user prompt is published here.
