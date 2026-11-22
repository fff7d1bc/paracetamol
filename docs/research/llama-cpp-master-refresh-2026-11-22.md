# llama.cpp master refresh, 2026-11-22

This record covers the `ded522f-r78` to `e300919-r79` llama.cpp source update.
It is a dated acceptance record for the tested tuple, not a new general
baseline and not evidence for any other hardware class.

## Decision

Accepted on the available `gfx1151` Strix Halo host with the scope below.
Regular Flash-Next plain and DFlash2 short and lifecycle suites pass, the
predeclared 10% time-per-token tolerance is met, all retained native probes
pass, and no new quality failure class appeared. The known near-limit
retrieval failure remains FAIL and is identical on baseline and candidate.

## Identities

| Item | Value |
| --- | --- |
| Outgoing upstream pin | `e300919cc704ddde3a8a8346a8714f57eeeee71b` |
| Outgoing patched tree | `3feef8890541d6aea680114e71b56599841b268d` |
| Candidate image | `llama-cpp-ubuntu26.04-rocm10.1-e300919-r79` |
| Candidate immutable ID | `e854998b8ebfe6f7af3c4a21cfdbd27ccea4096ee273cd84e568413cea418593` |
| Incoming upstream pin | `ded522f8304554317e7ff8f88698dbbbca5425aa` |
| Incoming patched tree | `20d5c279af454b8bb9ba78fb7a8f4a0e93ded53c` |
| Incoming image | `llama-cpp-ubuntu26.04-rocm10.1-ded522f-r78` |

The local image has 15 applied patches. Four former patches are retired
because the behavior is upstream, including the active-sequence pool scoring
from PR 32247 commit `4161abc`, which merged through PR 32519.

## Patch dispositions

Applied, rebased or unchanged: `hip-apu-host-buffer`,
`quantized-kv-flash-attention`, `qwen4exp-direct-reader`,
`process-allocation-policy`, `hip-strix-halo-graph-recapture`,
`hip-strix-halo-tiled-gdn`, `hip-qwen4exp-qsa-kernels`,
`hip-qwen4exp-pipeline`, `hip-qwen4exp-graph-optimizations`,
`hip-mmq-activation-sum-compat`, `topk-moe-boundaries`,
`hip-qwen4exp-decode`, `qwen4exp-mmq-scheduling`,
`server-speculative-metrics`, `dflash-mtmd-position-gap`.

Retired as upstreamed:

| Patch | Upstream | Removal gate |
| --- | --- | --- |
| `server-stream-keepalive.patch` | PR 30492 | PASS: two streamed completions reused the same TCP connection and local port; both gateway cancellation paths returned the slot to idle. |
| `qwen4exp-active-pools.patch` | PR 32519 (PR 32247 commit `4161abc`) | Source gate PASS: upstream merge `6792507b` is an ancestor of the pin and reverse-applies the local hunks. The actual-API CPU oracle passed 56 cases against the candidate image libraries; the old-policy negative control failed `idle-second`; four assertion guards passed. |
| `kpool-prefix-retention.patch` | PR 32137 | Source gate PASS: master's `kpool_layout_update` retains cells and complete pools before a stale position and rescans the tail. Local integer oracle recorded as superseded; behavioral evidence is lifecycle slot/history reuse, same-socket prefix reuse and 71,982 cached input tokens at 113,639 total. |
| `recurrent-state-clear.patch` | PR 31913 | Source gate PASS: `build_rs` uses `ggml_fill_inplace(..., 0.0f)`. CPU oracle PASS after adapting only the removed `llm_graph_params::hparams` assignment: six graphs, two poisoned clears, empty clears, extra-state copies and unchanged attention/indexer payload. |

`qwen4exp-mmq-scheduling.patch` is the local small-MoE row-major and Q8
prefetch subset combined with upstream #30022 stream-k/row-innermost behavior.
It is required: without it the 32K prefill probes measured 692.53, 721.42 and
681.17 token/s, outside the predeclared tolerance. Keeping it restored the
matched comparison below. No matrix precision or residual downcast is
included.

## Quality results

| Suite | Plain | DFlash2 |
| --- | --- | --- |
| Short, including six thinking-off controls | PASS 12/12 | PASS 12/12 |
| Lifecycle, including cancellation-to-idle, slot reuse, media and four-worker isolation | PASS 18/18 | PASS 18/18 |
| Same-socket streamed connection reuse | PASS | PASS |

The 113,639-input-token near-limit suite fails only
`condition-epsilon-113600` (`113,639` input, `71,982` cached, `41,657` new).
The baseline fails the same oracle with the same failure class; this remains a
known near-limit retrieval limitation, not a candidate regression and not a
qualified gate. `prefill-32k-cold` and the slot-initialization measurement
cases pass on the candidate.

The coding-quality screen was not run in this refresh and remains deferred; no
coding claim is made.

## Performance comparison

Predeclared tolerance: 10% change in time per token, chosen before candidate
timing because the baseline 32K prefill observations spanned 4.7%. Same model
bytes, F16 KV, four slots, 262144-token pool, batch/microbatch 2048, render
node, prompt and 60 generated tokens. Each observation follows a gateway
restart.

| Arm | Observation (prompt token/s) | Mean | Change |
| --- | --- | --- | --- |
| Baseline plain | 759.69, 796.26, 778.07 | 778.01 | — |
| Candidate plain | 790.75, 812.16, 809.36 | 804.09 | +3.35% |
| Baseline DFlash2 | 800.34, 791.39 | 795.86 | — |
| Candidate DFlash2 | 774.37, 779.54 | 776.96 | -2.36% |

Decode remained within 2% in both arms (plain about 22.3 versus 22.6 token/s;
DFlash2 about 39.7 versus 39.2 token/s). The comparison is a bounded 32K
prefill screen with two or three observations, not a sustained throughput
claim. Broader prompt/repetition matrices remain deferred.

The reduced pipeline without `qwen4exp-mmq-scheduling.patch` measured 692.53
token/s plain and 721.42/681.17 DFlash2, which is why the subset was added back
before the recorded comparison.

## Native probes

The diagnostic image was prepared from the current production recipe with
tracked fixtures and built to
`localhost/paracetamol-experiment:llama-native-e300919`, ID
`1b18fe0927ca9b44aab85e6fa8ffefcb3132d0eb288038fee9e4380ea777ccab`.
`installed-libraries.sha256` matched the normal candidate image byte for byte
for all seven listed libraries, so the probes were executed with the normal
candidate image as the confined runtime.

| Probe | Result |
| --- | --- |
| `test-topk-moe-lifetime` | PASS, 8/8 suffix/scaled cases, all dependency counts nonzero |
| `test-qwen4exp-conv-rollback` | PASS, 40 cases / 160 rounds, `mode=ROCm-matcher-required` |
| `test-qwen4exp-state --state-smoke` | PASS, restore and three clear-restore cycles, `nmse=0` |
| `test-qwen4exp-state` default causal mode | PASS, restore, causal-restore and clear-restore, `nmse=0` |
| `test-backend-ops -b ROCm0 -o 'QSA_.*,QWEN_.*'` | PASS 503/503 executed cases, with the exact three frozen unsupported layouts |

The 506-case source-defined manifest is unchanged from the previous pin:
503 executed cases plus three declined layouts. This group is a maintained
numerical comparison against CPU references, not the full backend matrix, and
numerical agreement alone does not prove kernel dispatch.

`test-qwen4exp-active-pool` was executed as a CPU oracle against the exact
candidate image libraries: 56 cases passed, the old-policy control was
rejected and four assertion guards were hit. This covers pool/mask/padding
bookkeeping, not GPU attention arithmetic. GPU poisoned-reset coverage remains
BLOCKED; the CPU recurrent oracle does not substitute for it.

## Coverage limits

- Physical acceptance covers `gfx1151` only. `gfx1150`, `gfx1200` and `gfx1201`
  remain deferred.
- Vulkan, dense 27B and populated near-256K retrieval were not rerun in this
  refresh. The known epsilon retrieval failure is retained.
- The performance screen is one prompt shape and 32K context, not sustained
  throughput, concurrency or long-context timing.
- The coding screen is deferred.
- The full custom numerical matrix was enumerated and the maintained QSA/QWEN
  group was executed; the wider backend matrix was not.
- Kernel dispatch tracing was not rerun for this source update; changed paths
  should use the tracked dispatch/span protocol where required.

## Evidence

Private evidence is under `build/llama-refresh-20261122/`: frozen baseline
identities and performance, master replay and verification trees, build logs,
short/lifecycle/prefill reports, same-socket probe, removal-gate record,
native probe export and runs, and the master-adapted active-pool and recurrent
CPU gates. Selected artifacts are retained in the ignored root
`archive/llama-master-refresh-2026-11-22/` with an index and checksums; this
record does not depend on private files as inputs.
