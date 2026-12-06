# Target-hardware acceptance

A successful build, CPU startup or unit test is not GPU inference acceptance.
This reference defines the current bounded smoke, manual matrix and result
requirements for `gfx1150`, `gfx1151`, `gfx1200` and `gfx1201`.

The latest accepted bounded llama.cpp run is the 2026-12-06 Strix Halo r97
[decode and HC prefill stack](research/qwen4exp-decode-optimization-2026-12-06.md).
It keeps the r96 [runtime pin](research/rocm-runtime-pin-2026-12-06.md), the
r95 [PLE im2col fusion](research/qwen4exp-ple-im2col-fusion-2026-12-05.md) and
the r94 [prefill conv fusion fix](research/qwen4exp-prefill-fusion-fix-2026-12-05.md),
and adds the GDN decode matcher repair, the Q8 epilogue/prefetch work and the
HC prefill vectorization. The tested regular Flash-Next tuple passes plain
`short` and the clean ordinary-gateway 128K `perf-128k` block at 726.41 ->
751.14 pp/s and 19.72 -> 20.38 tok/s (-3.29% and -3.24% time/token, PASS); a
first block is retained as REVIEW because the baseline's own prefill spread
was 6.67%. The native groups are zero-diff for Q8 and GDN, with the HC inject
at its existing 1e-10 NMSE. The r94 Qwen4 35B-A3B Q4 short/perf controls and
CPU-only startup remain the r94 record and were not rerun. The
[r90 refresh](research/llama-cpp-refresh-2026-12-04.md) remains the
source/architecture record; its -9.02% plain-prefill exception is resolved by
the r94 cut and is not relabelled. The r83 128K anchor is not moved. DFlash2 is schedulable after installing and
verifying its pinned draft: preflight passes and `engine-smoke` passes 6/6 with
verified speculation, while DFlash2 `short` reproduces the known r90
`off-replay-seed-7` no-thinking failure and is retained as FAIL. The
Qwen4 lifecycle, experimental MTP presets, the shared native QSA/QWEN group and
the other GPU classes remain open as recorded in the
[Qwen4 integration record](research/qwen4-35b-a3b-integration-2026-12-04.md) and
the [Q8/MTP campaign](research/qwen4-35b-a3b-q8-mtp-2026-12-04.md). The r93
packaging cut and
the Qwen4 35B-A3B Q4/Q8/MTP campaign records remain historical; the MTP presets
stay experimental. The
[upstream follow-up](research/qwen4-upstream-followup-2026-12-05.md) records
the public issues/PRs that match the Qwen4/MTP faults and the diagnostics
required before another promotion attempt.

The 2026-11-25 Strix Halo r83
[refresh record](research/llama-cpp-refresh-2026-11-24.md) remains the 128K
performance baseline and prior source tuple: the tested regular Flash-Next
tuple and short controls on the `33aeb17` source, with the known near-limit
retrieval failure and deferred coding, Vulkan and broader coverage. The
earlier r79/r80 records and the 2026-11-24
[ROCm 10.2.0 upgrade](research/rocm-10.2-upgrade-2026-11-24.md) remain the
prior lineage; `gfx1150`, `gfx1200` and `gfx1201` remain deferred for the r90
tuple. See
[llama.cpp maintenance](llama-cpp-maintenance.md) for the exact baseline,
known exceptions and what must be rerun after a change.
The matrix below keeps uncompleted coverage explicit.

Keep raw logs, JSON, media and machine-specific details outside tracked source.
Repository-local evidence may live under ignored `build/`. Public summaries
must omit private identifiers, paths, prompts and logs. Record `PASS`, `FAIL`,
`BLOCKED` or `N/P`, with a capacity or policy reason for `N/P`.

Dated experiments and field-tested host observations are preserved in the
[hardware acceptance history](research/hardware-acceptance-history.md).
Retired engines and clients in that archive are not current setup or testing
requirements.

## Automated bounded smoke

Start acceptance on a new or updated host with:

```bash
./paracetamol acceptance --dry-run
./paracetamol acceptance
```

The checkpointed suite has two cases. `host-gpu` rechecks the selected
render-node access on the host and derives the profile and architecture from
KFD topology. `llama-cpp` then runs the tiny Qwen3 0.6B Q8_0 GPU-offload
benchmark through the normal native benchmark path. Both must pass; a skipped
probe is not acceptance. The checkpoint records schema
`paracetamol.hardware-acceptance.v4`.

Preserve the JSON and Markdown result below
`apps/acceptance/results/` and resume an interrupted run with `--resume`.
`--prepare` is the explicit authorization to build the missing image and
install the tiny bundle. Exit status is 0 for `PASS`, 1 for `FAIL`, and 2 for
`BLOCKED`; a `BLOCKED` value can only come from an older checkpoint.

This command is the fast recurring gate. It intentionally does not replace
the rows below: additional model families, precision
comparisons, forced-profile failures, multi-GPU selection, and sustained
performance still require the finite manual matrix.

## Host diagnostics

Complete every row on all target hosts before describing their profiles as
accepted.

| Check | RX 9060 family / `gfx1200` | R9700 or RX 9070 family / `gfx1201` | Strix Halo / `gfx1151` | Strix Point / `gfx1150` |
| --- | --- | --- | --- | --- |
| `doctor` reports the exact architecture | pending | pending | pending | pending |
| `auto` resolves the expected profile | pending | pending | pending | pending |
| forcing the expected profile succeeds | pending | pending | pending | pending |
| forcing either other profile fails closed | pending | pending | pending | pending |
| exactly the selected render-node set is exposed | pending | pending | pending | pending |
| CPU mode exposes no GPU devices | pending | pending | pending | pending |
| device access needs no broader container privileges or disabled SELinux labels | pending | pending | pending | pending |
| RAM, TTM module/ceiling, and effective GTT are reported | N/P: dedicated VRAM | N/P: dedicated VRAM | pending | pending |

Record for each host:

```text
Date:
Git commit:
Kernel and distribution:
GPU and system RAM:
Render node:
ROCm runtime image ID:
Application image IDs:
Persistent-data location:
Result/log location:
```

## Representative application gate

Use the catalog-owned preset and its default runtime policy unless
the row says otherwise. For every inference row, inspect output sanity as
well as successful process completion, and compare a non-speculative control
whenever the row exercises speculation. Keep the model, profile, backend,
render-node set, token counts, context depth and repetition count identical
across hardware classes so the rows remain comparable.

| Workload | Exact content or comparison | RX 9060 family | R9700 or RX 9070 family | Strix Halo | Strix Point |
| --- | --- | --- | --- | --- | --- |
| llama.cpp offload smoke | `llama-qwen-qwen3-0.6b-q8-0`, ROCm and Vulkan, 32 prompt / 16 generated tokens | pending | pending | pending | pending |
| llama.cpp regular Flash-Next DFlash2 | `unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2`, greedy depth three; populated retrieval, history, tools, reasoning, cancellation and vision | N/P by backend/profile policy | N/P by backend/profile policy | accepted 2026-11-25 within the [r83 refresh scope](research/llama-cpp-refresh-2026-11-24.md); 12/12 short cases, lifecycle and coding passed; the r94 DFlash2 rerun, after installing and verifying the pinned draft, passes engine-smoke 6/6 with verified speculation but reproduces the r90 `off-replay-seed-7` no-thinking case, retained as FAIL | N/P by backend/profile policy |
| llama.cpp regular Flash-Next plain control | `unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl`, same target without speculation; ROCm protocol/cancellation control and short Vulkan reply/tool smoke | ROCm N/P by model policy, Vulkan requires high-memory host offload | ROCm N/P by model policy, Vulkan requires high-memory host offload | accepted 2026-12-06 for the [r97 decode and HC prefill stack](research/qwen4exp-decode-optimization-2026-12-06.md) on the r96 runtime pin, r95 PLE im2col fusion and r94 conv fix: plain `short` and the clean 128K `perf-128k` block 726.41 -> 751.14 pp/s and 19.72 -> 20.38 tok/s (-3.29%/-3.24%, PASS; a first block is retained as REVIEW from the host prefill spread); Q8 26/12 and GDN 380/8 native groups zero-diff, HC inject at 1e-10; lifecycle and Qwen4 controls remain the r94 record; the r83 control remains historical; not a full Vulkan matrix | ROCm N/P by model policy, Vulkan pending |
| llama.cpp regular dense Qwen3.8 | `unsloth-qwen3.8-27b-ud-q8-k-xl`, short completion and nested tool round trip without speculation | pending, subject to model/context capacity | pending, subject to model/context capacity | short ROCm reply/tool control accepted 2026-11-14; not full dense-model acceptance | pending |
| llama.cpp Huihui dense Qwen3.8 | `huihui-ai-qwen3.8-27b-abliterated-ud-q8-k-xl`, ordinary dense policy without MTP | pending | pending | accepted 2026-10-22 for ROCm 32K retrieval and short Vulkan/API compatibility at 256K allocation; native Maki off passes, xhigh final-answer miss recorded | pending |
| llama.cpp Huihui Flash-Next | `huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl`, shared regular Flash-Next policy with off, low, medium and xhigh | ROCm N/P by model policy, Vulkan requires high-memory host offload | ROCm N/P by model policy, Vulkan requires high-memory host offload | accepted 2026-10-16 on ROCm at 256K capacity and Vulkan at 32K input | ROCm N/P by model policy, Vulkan pending |
| llama.cpp Qwen3.8 Q4 optional path | `unsloth-qwen3.8-27b-ud-q4-k-xl`, non-speculative completion/tool control; deeper comparison when this path changes | pending | pending | pending for this non-MTP preset; historical MTP results do not transfer | pending |
| llama.cpp Gemma 4 MTP draft | `ggml-org-gemma4-31b-it-q8-0-mtp`, short completion and function-tool round trip | pending | pending | pending | pending |

For a llama.cpp source update, follow the
[source-update acceptance procedure](testing-and-release.md#llamacpp-source-update-acceptance).
Regular Unsloth Flash-Next is the primary large-model case, with greedy
DFlash2 and its matching plain target. Keep the default F16 K/V, four slots,
262144-token shared pool and gateway-owned sampling policy fixed. ROCm
Flash-Next is restricted to Strix Halo; its DFlash2 presets do not support
Vulkan. Dense 27B controls need a short completion and tool round trip, not
another full long-context matrix, unless the changed path or a failed control
requires it. Optional variants retain their own acceptance evidence; passing
the regular model does not accept different weights or a different preset.

Through the ordinary gateway, verify the selected model and native runtime
settings, then send a developer message and a tool schema with a nested
object. Require a structured tool call, return its result as a tool message,
and require a final answer. Preserve complete assistant history, including
reasoning, and repeat with streaming enabled. Exercise supported reasoning
levels and the original nonthinking replay without weakening their oracles.
Compare DFlash2 with the matching plain target to separate protocol handling
from speculative decoding. Only after raw API checks pass should a separately
installed native Maki client be used for an integration round trip. Its
normal user access and permission prompts are not a Paracetamol sandbox.

Muse and dense Qwen MTP presets, the managed Pi client and the coding-agent
runner are retired. Their dated records remain historical evidence,
not current acceptance requirements. Updating a preset ID here does not
transfer an older variant's acceptance to its replacement.

For a future agent comparison, declare explicit model-native selectors rather
than treating one label as equivalent across families. Run every candidate
through the same harness, tasks, repetition count, and hardware/runtime inputs.
Keep edit and shell approvals equivalent across runs. Compare structured
results only after all candidates complete; record quality, protocol,
state-corruption, or truncation failures instead of treating wall time as the
sole rank. Run per-model native-level sweeps as a separate experiment.

Keep the first Qwen3.8 pass on Paracetamol's pinned official-template adaptation.
Do not replace it mid-comparison in response to anecdotal release reports. The
froggeric community template is a separate candidate because it changes
history rendering, role handling, tool serialization, control tags, and
failure-recovery prompt policy. If the official-template baseline exposes a
matching failure, run a Qwen3.8-only A/B with the target GGUF, image, native
reasoning choice, sampling, task, and repetition count fixed; identify the
template revision in the result notes.

For a host with two matching GPUs, add these single-workload checks:

| Multi-GPU path | Check |
| --- | --- |
| Doctor | select both render nodes; verify both named devices and one architecture |
| Host device access | the `host-gpu` acceptance case passes for the exact selected node |
| llama.cpp | run one server with both render nodes; verify managed layer split, activity on both cards, successful generation, and enough per-card headroom for KV/runtime buffers |

## Backend and precision coverage

The representative gate above establishes application and task behavior. Add
these comparisons before making performance or memory recommendations:

| Comparison | RX 9060 family | R9700 or RX 9070 family | Strix Halo | Strix Point |
| --- | --- | --- | --- | --- |
| ROCm versus Vulkan for one representative preset | pending | pending | pending | pending |
| F16 versus `q8_0` KV at populated 32K context | pending | pending | pending | pending |
| Flash-Next plain versus greedy DFlash2 with identical prompts | pending | pending | pending | pending |
| Dense Qwen3.8 Q8_K_XL versus Q4_K_XL on the same tasks | pending | pending | pending | pending |
| Gemma 4 MTP versus its matching non-speculative control | pending | pending | pending | pending |

Use the same image, catalog commit, preset, backend, profile, prompt, token
counts, context depth, cache policy and render-node set for each comparison.
Performance conclusions require repeated measurements, not merely successful
inference.

## Per-run result

For a manual inference result that is not already captured by managed
benchmark JSON, record:

```text
Status:
Date:
Git commit:
Application image ID:
Catalog bundle and source revisions:
Profile, backend and render-node set:
Runtime policy:
Prompt/input identity:
Prompt and generation tokens, context depth and repetitions:
Peak memory:
Prompt/generation timing:
Output sanity:
Warnings or deviations:
Result/log location:
```

## Deferred acceptance handoff

The [cross-architecture command block](llama-cpp-cross-architecture.md)
supplies the current llama.cpp Doctor, tiny-smoke and representative benchmark
handoff for `gfx1150`, `gfx1200` and `gfx1201`. It records no new acceptance.

When one contributor cannot reach every required hardware class, leave a
bounded, reproducible handoff instead of a generic request to “test on another
GPU.” Keep hostnames and personal infrastructure out of this document; record
the architecture and observable requirements.

```text
Change under test:
Source commit and application image ID:
Already accepted on:
Deferred architecture/profile:
Behavior or patch path requiring coverage:
Required managed content:
Exact commands:
Expected success criteria:
Result and log destination:
Known warnings or capacity constraints:
```

Commands must name the profile, render-node set, backend, preset, context,
cache policy, prompt and generation sizes, and repetition count whenever those
values affect the conclusion. The person completing the handoff should append
the observed result to the original change or its review record and retain
the generated JSON rather than returning only “works for me.”

The first publication may call uncompleted rows experimental, but it must not
present them as accepted. A later dependency, runtime-policy, ROCm or
model change invalidates only the coupled rows; repeat those rows on every
hardware class where practical.
