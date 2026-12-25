# llama.cpp maintainer acceptance

This opt-in developer tool runs versioned synthetic regressions through the
ordinary Paracetamol gateway. It is not a managed application, agent client,
replacement inference engine or public `benchmark` command. It never starts,
restarts or stops a gateway/backend, installs models or changes host policy.
It owns only its private evidence and exact-owned CPU grading containers.

Use [llama.cpp maintenance](../../docs/llama-cpp-maintenance.md) for the current
accepted engine and open issues, and
[source-update acceptance](../../docs/testing-and-release.md#llamacpp-source-update-acceptance)
for the complete update gate. A passing selected suite is not full upgrade
acceptance. Operator/state fixtures, image/CPU checks, other API endpoints and
applicable hardware acceptance remain separate requirements.

For the ordered clean-checkout-to-handoff workflow, use the
[inference-update campaign](campaign.md). The separate
[`llama-campaign` coordinator](runner.md) can operate a bounded selection on
two prepared builds. Only that executable supervises foreground gateways.
Use [model coverage across updates](model-coverage.md) to enroll a target,
estimate the work offline and record the results for the next update.

The kit's executable test logic, generators, prompts, independent oracles and
grading inputs live in this directory, not in a previous experiment's
`build/` path. Private results are disposable build artifacts, not the only
copy of the runner. Historical experiments and their failures remain unchanged.

## Bootstrap from a clone

Building the helper needs the normal Linux host development prerequisites:
Go 1.26, GNU Make, a C compiler and glibc development headers. It does not
require an existing `build/` tree, Podman, model weights or a GPU:

```bash
make llama-acceptance
CHECKER=./build/linux-amd64/bin/llama-acceptance
"$CHECKER" --help
"$CHECKER" self-test --source-only
```

The example binary path is for Linux amd64. Make keeps platform-qualified
binaries, module state, caches and temporary files below checkout `build/`.
`--source-only` validates tracked fixture identities and source-level oracle
controls. It starts no container and makes no inference request. It does not
claim that an executable grading sandbox or model has passed.

Generated-code grading additionally needs working rootless Podman and the
explicitly built Linux amd64 CPU grading image. Prepare its tracked recipe:

```bash
"$CHECKER" prepare-grader --out build/llama-grader-recipe
podman build -f build/llama-grader-recipe/Containerfile \
  -t localhost/paracetamol-experiment:llama-grader-v1 \
  build/llama-grader-recipe
podman image inspect --format '{{.Id}}' \
  localhost/paracetamol-experiment:llama-grader-v1
```

`prepare-grader` writes a new recipe directory; it downloads and builds
nothing. The separate build is networked preparation and may need the pinned
base image and signed package repositories. Keep it out of inference timings.
Set `GRADER_IMAGE` to the full immutable image ID printed by inspection, then
exercise trusted solutions and deliberately wrong implementations:

```bash
"$CHECKER" self-test --grader-image "$GRADER_IMAGE" \
  --out build/llama-grader-selftest
```

The recipe pins the Ubuntu base digest, Go archive/hash and Python package
versions, and retains its installed package manifest. It does not promise
byte-identical distro dependency archives. Missing pins or unavailable
packages block preparation; do not substitute the host toolchain or loosen
versions. Review provenance and licensing in
[coding provenance](internal/coding/PROVENANCE.md) before changing the recipe.

The grader has no network or GPU devices, a read-only root, no capabilities,
`no-new-privileges`, bounded tmpfs, 2 GiB memory, two CPUs, 128 PIDs and a
120-second execution lifetime. These are untrusted-code limits, not inference
deadlines. Only private staged inputs are mounted read-only. Expected answers
stay in the trusted Go controller. The tool neither installs/relabels a host
toolchain nor mounts the checkout, home directory or container socket into
generated code. A confinement, compiler or cleanup failure blocks grading.
Containers reduce execution risk; they are not a proof against kernel bugs or
adversarial manipulation of same-process ownership checks.

## Screen changes before a full build

With the reviewed upstream commit available in a local Git repository,
[replay the ordered patches](../../docs/llama-cpp-patch-maintenance.md#2-replay-in-a-disposable-source-checkout)
and record their individual trees before building.

```bash
"$CHECKER" prepare-patches --source "$SOURCE" --out build/llama-patch-replay
```

Use the absolute repository root for `SOURCE`. The command reads the
production pin from this checker's checkout, uses a private Git index and
writes `prepare-patches.json`. It never fetches missing objects or runs
Containerfile commands. Resolve conflicts and review changed guards before
proceeding.

Use the optional [early compile check](compile-check.md) to catch fixture API,
source guard and selected HIP compilation failures before spending time on a
full image. `prepare-compile` writes a recipe for a separate diagnostic target.
All normal build and native gates still apply.

## Prepare matching-source native probes

Native operator/state gates are separate from gateway answer oracles. Generate
a recipe from the **current** production Containerfile and tracked fixtures:

```bash
"$CHECKER" prepare-native --out build/llama-native-recipe --upstream-tests
./paracetamol build runtime
podman build --pull=never --layers --target llama-acceptance-native \
  -f build/llama-native-recipe/Containerfile \
  -t localhost/paracetamol-experiment:llama-native .
podman image inspect --format '{{.Id}}' \
  localhost/paracetamol-experiment:llama-native
```

`prepare-native` writes only a new recipe and `prepare-native.json`. It refuses
changed production-stage, source/install or fixture contracts. Review those
boundaries after an upgrade rather than bypassing a guard, editing generated
bytes or silently overriding build arguments. Repeat preparation in the matching
source checkout for each baseline/candidate image.

The diagnostic target inherits the normal production runtime. It compiles
`test-qwen4exp-state`, `test-topk-moe-lifetime`, `test-qwen4exp-conv-rollback`,
`test-recurrent-state-clear` and `test-fattn-masked-zero` against the builder's
exact patched headers and installed libraries. Compilation exposes no GPU.
Alongside the production builder's CPU gates, the diagnostic build runs
the masked attention CPU reference, the six-case recurrent reset oracle
and its required scale-by-zero rejection. Logs stay in `/opt/probe`.

The [Flash-Next probes](../../docs/testing-and-release.md#fast-flash-next-state-screen)
include `test-qwen4exp-state --ple-graph`. Check the 14 managed PLE graph
shapes with the bulk fusion enabled and disabled before gateway testing.

Optional `--upstream-tests` additionally compiles upstream `test-backend-ops`,
`test-llama-context` and the tracked `test-native-backend-ops` diagnostic runner.
Upstream now splits `tests/test-backend-ops/` across nine translation units.
The build hashes the group sources and shared headers, builds the upstream
executable separately and runs its CPU-only `--check-groups` registration check.
The diagnostic runner includes those same sources together to reuse their
graphs, thresholds, sentinels and CPU reference comparisons. Its
additional MoE and GDN boundary cases exist only in the diagnostic translation
unit. Neither path reconfigures or rebuilds production libraries. Preparing or
building a native image does not execute its GPU gates or establish inference
acceptance.

Set `NATIVE_IMAGE` to the inspected full diagnostic image ID. Export `/opt/probe`
from an exact temporary container without starting it:

```bash
mkdir -m 0700 build/llama-native-probes
EXPORT_ID=$(podman create --pull=never --network=none --read-only \
  --cap-drop=ALL --security-opt no-new-privileges "$NATIVE_IMAGE")
podman container inspect "$EXPORT_ID"
podman cp "$EXPORT_ID":/opt/probe/. build/llama-native-probes/
podman rm "$EXPORT_ID"
```

Check each command before proceeding; remove only that newly created exact
container ID. The exported compiler/source, fixture/binary, CMake and
`installed-libraries.sha256` manifests identify the compile closure. Compare
the installed library hashes with `/usr/local/lib` in the intended **normal**
image before binding the exported probes read-only into it. A matching tag or
upstream commit is insufficient, and `common_params` has no stable ABI.

Execute applicable probes explicitly and retain each result. GPU runs need
normal rootless, read-only, network-none confinement, only `/dev/kfd` and the
exact selected render node, and matching receipt-verified model mounts when
needed. Use the final normal image for performance and gateway acceptance.
Kernel activation still needs an independent trace where required; follow the
tracked [dispatch and physical-span protocol](trace.md), prepared with
`prepare-trace`, for source-matched `gfx1151` Qwen4Exp diagnostics.

### Execute exported probes

Confirm `podman info --format '{{.Host.Security.Rootless}}'` reports `true`.
Set `NORMAL_IMAGE_ID` to the normal runtime's full inspected ID, `RENDER_NODE`
to the exact selected device, and `PROBES` to the absolute exported probe
directory. Create a fresh private result directory below `build/` and set
`NATIVE_RESULTS` to its absolute path. With no other model work running, define
this confined invocation for the following commands:

```bash
native_probe() {
  local probe=$1
  shift
  podman run --rm --pull=never --network=none --read-only \
    --cap-drop=ALL --security-opt no-new-privileges --userns keep-id \
    --device /dev/kfd --device "$RENDER_NODE" \
    --env HOME=/tmp --env XDG_CACHE_HOME=/tmp/cache \
    --env PARACETAMOL_QWEN4EXP_QSA_GRAPH=1 \
    --env PARACETAMOL_QWEN4EXP_QSA_KERNEL=1 \
    --tmpfs /tmp:rw,nosuid,nodev,size=512m --workdir /tmp \
    --volume "$PROBES:/opt/probe:ro,Z" \
    --entrypoint /usr/bin/env "$NORMAL_IMAGE_ID" \
    -u GGML_CUDA_ENABLE_UNIFIED_MEMORY "/opt/probe/$probe" "$@"
}
```

Each GPU probe requires `ROCm0`. These commands bypass the managed
entrypoint, so they enable its QSA graph/kernel policy explicitly and unset
unified-memory mode. Leave graph capture enabled. Environment enablement does
not establish optimized-kernel activation.

Start changed-path checks with the focused GDN prologue suite, poisoned MoE
routing suite and recurrent reset oracle. Check each exit status before the
next command; preserve the first failing output:

```bash
native_probe test-native-backend-ops --suite gdn-prologue \
  > "$NATIVE_RESULTS/gdn-prologue.log" 2>&1
native_probe test-native-backend-ops --suite moe \
  > "$NATIVE_RESULTS/moe.log" 2>&1
native_probe test-fattn-masked-zero \
  > "$NATIVE_RESULTS/fattn-masked-zero.log" 2>&1
native_probe test-recurrent-state-clear \
  > "$NATIVE_RESULTS/recurrent-reset.log" 2>&1
```

On gfx1151 require
`FATTN_MASKED_ZERO_SUMMARY cases=32 patterns=3 mode=ROCm-direct PASS`.
The probe tests F16 K/V, 256-wide heads and GQA ratios 8 and 12 in two
layouts. Twelve causal cases vary only the sign of masked zero values.
Twenty asymmetric cases give another query access to a changed row.
That query must respond to a finite change. Every query that masks the row
must stay bit-identical. In four cases, queries 22 and 23
share a wave, but only 22 can see the changed row. Each case checks repeat
and restore, a visible positive control and an independent FP64 calculation.
Keep the CPU log and the version that reproduces the negative result
beside the candidate evidence.

Then run the broader `--suite gdn` and `--suite maintained` checks. These
focused screens do not replace the required lifetime, convolution, context,
full-model state, gateway or quality gates:

```bash
native_probe test-native-backend-ops --suite gdn \
  > "$NATIVE_RESULTS/gdn.log" 2>&1
native_probe test-native-backend-ops --suite maintained \
  > "$NATIVE_RESULTS/maintained.log" 2>&1
native_probe test-topk-moe-lifetime \
  > "$NATIVE_RESULTS/topk-lifetime.log" 2>&1
native_probe test-qwen4exp-conv-rollback \
  > "$NATIVE_RESULTS/convolution.log" 2>&1
```

Require eight passing lifetime cases with nonzero valid dependency callbacks,
then `CONV_ROLLBACK_SUMMARY cases=40 rounds=160 mode=ROCm-matcher-required PASS`
and `CONV_REPLAY_SUMMARY cases=4 rounds=16 mode=ROCm-matcher-required PASS`.
The replay cases cover one and four sequences; each allocation mode must
report `matcher=1 deps=3 bad_deps=0` and bit-exact fused/unmarked output.
CPU modes are separate oracles. An unavailable GPU, zero selected cases or
unexpected unsupported/skipped cases cannot pass GPU acceptance.

### Numerical case manifest

The diagnostic build enumerates each runner suite without loading a backend,
writing `manifest-maintained.txt`, `manifest-gdn.txt`,
`manifest-gdn-prologue.txt` and `manifest-moe.txt` in `/opt/probe`. To inspect
the source-defined list, use `test-native-backend-ops --suite SUITE --list`;
this option performs no GPU work. Preserve these files alongside binary and
library hashes. The ordinary upstream executable remains available for
additional reviewed `TOPK_MOE`, context and other operator gates. For the
[device-copy checks](../../docs/testing-and-release.md#llamacpp-source-update-acceptance),
mount only the verified model inputs read-only and keep the working directory
on tmpfs. The baseline writes a relative checkpoint consumed by `cp_d`.

For upstream `38eff1303a14f3a2e8fd0f8a3258622b5d633299`, the maintained
construction loops define 563 cases: 560 numerical comparisons and three
exactly identified unsupported layouts. The runner checks these group counts
before execution:

| `op_desc` names | Cases |
| --- | ---: |
| `QSA_ORDER`, `QSA_INTERSECTION`, `QSA_END_BLOCK` | 9, 7, 4 |
| `QSA_PREFILL`, `QSA_DECODE`, `QSA_MASKLESS` | 10, 5, 7 |
| `QWEN_GDN_DECODE` | 380 |
| `QWEN_HC_NORM`, `QWEN_HC_GATE_NORM` | 23, 7 |
| `QWEN_HC_INJECT`, `QWEN_HC_GATE_INJECT` | 10, 6 |
| `QWEN_GDN_CONV`, `QWEN_GDN_CONV_MUTATION` | 9, 1 |
| `QWEN_PLE_CONV`, `QWEN_PLE_CONV_MUTATION` | 14, 1 |
| `QWEN_MOE_TILES`, `QWEN_MOE_REDUCE` | 26, 6 |
| `QWEN_Q8_GROUP`, `QWEN_Q8_MMV` | 12, 26 |

The only allowed unsupported cases in `maintained` are the ratio-four interleaved
`QSA_INTERSECTION` and `QSA_MASKLESS` layouts and the 513-channel
`QWEN_GDN_CONV` layout. Their complete parameter strings are fixed in the
runner and emitted as `expected=NOT_SUPPORTED`. Every other case must return
`OK`; an empty selection, any `SKIPPED` result, any additional unsupported
case, or an unexpected status for a frozen unsupported case fails the runner.
Review the source and update the manifest deliberately when definitions or
backend support change. Retain per-case logs and the `NATIVE_SUMMARY`, not
just a successful process exit.

`gdn-prologue` contains twelve upstream prologue graphs plus six diagnostic
boundaries at T=15/16/17/32/2047/2048, with 16 q/k heads, 48 value heads,
state dimension 128, one sequence and no replay. On `gfx1151`, the MMA
selector declines fewer than 2048 tokens; therefore prologue eligibility
overlaps the tiled launch from 16 through 2047 tokens. The generic CUDA
threshold of 64 tokens does not describe this HIP branch. The diagnostic
suite checks both sides of these boundaries, output and stored state against
upstream's CPU oracle. Require the paired diagnostic control that removes
the tiled launch's `!prologue` guard to fail inside the overlap.

The broader `gdn` suite requires 101 ordinary GDN, 20 replay, nine cache-fusion
and all 18 prologue cases. This adds three BF16 input cases for each of
ordinary GDN and replay, and two for prologue. Local tiled dispatch remains
F32-only. The pinned HIP backend requires identical Q/K
strides. The four upstream graphs with padded Q or permuted K at T=4 or 65
must return `NOT_SUPPORTED`. Require 144 numerical passes and exactly those
four rejections. Neither suite permits a skipped case.

`moe` contains 120 diagnostic-only hinted 512-expert/10-used cases across
Q4_K, Q5_1 and Q8_0. They cover broadcast/non-broadcast inputs, offset ID
views, mixed/all `-1` slots, repeated/skewed routes, token boundaries
17/256/257 and an output-row tail. Result storage starts poisoned with NaNs,
so skipped-slot zeroing must actually execute. The inherited CPU oracle,
numerical thresholds and sentinels remain authoritative. Supported skipped
IDs are `-1`; arbitrary positive out-of-range IDs from the retired local
routing helper are not an upstream contract.

Numerical agreement does not prove that every optimized kernel dispatched.
Retain an independent kernel trace for changed paths, including prologue,
ordinary tiled and replay behavior where applicable. Convolution-kernel
counts alone do not establish GDN arithmetic coverage. Never use traced
timings as normal-image performance acceptance.

### GPU poisoned-reset coverage

Require both a passing `test-recurrent-state-clear` and rejection of the
paired scale-by-zero control on the selected GPU with matching final
libraries. A CPU result alone leaves this gate BLOCKED.

Default execution requires `ROCm0`, GPU backing for the actual persistent
R/S/PLE state, and GPU support for every emitted node. The real recurrent input
setter populates host-backed inputs; the scheduler copies them into the GPU
split. Every computational node is explicitly pinned to the selected backend
and checked after allocation, so CPU input ownership cannot hide fallback
arithmetic.

The fixture invokes the real hybrid constructor/input builder and production
`build_rs`, preserving allocation order and reset ownership. The six cases
cover finite new/continued sequences, a new third sequence, moved extra
states and their snapshot planes, poisoned sequence reuse, and poisoned
reuse after metadata clear. Quiet sibling/unowned words and attention/indexer
payload must remain unchanged. Poison includes NaNs and positive/negative
infinity. This is a weight-free helper test, not model inference or proof of
speculative rollback arithmetic.

The positive run must report six graphs, two poisoned clears, two empty
clears and two extra-copy rows, with `mode=ROCm-required`. Run the negative
separately under the same confinement:

```bash
if native_probe test-recurrent-state-clear --negative-scale-zero \
    > "$NATIVE_RESULTS/recurrent-reset-negative.log" 2>&1; then
  echo 'FAIL: scale-by-zero negative unexpectedly passed' >&2
  exit 1
else
  NEGATIVE_STATUS=$?
fi
test "$NEGATIVE_STATUS" -eq 1
grep -F 'PASS nonadjacent-extra-copy ' \
  "$NATIVE_RESULTS/recurrent-reset-negative.log"
grep -Fx 'FAIL independent clear/gather reference' \
  "$NATIVE_RESULTS/recurrent-reset-negative.log"
```

That control changes only the emitted production clear nodes to the former
in-place scale-by-zero operation, using the public constructor's operator
parameters. It retains inputs, views, graph order and lifetime, then applies
the same finite/ownership oracle. Require the four finite cases to pass
before rejection on poisoned reuse. A missing backend, launch/allocation
failure, unrelated assertion or unexpected successful negative is not control
qualification. `--cpu` runs the separate CPU oracle; `--cpu
--negative-scale-zero` supplies its corresponding rejected control. Preserve
both CPU and GPU logs. The full-model state probe covers different
save/restore behavior and remains required.

## Prepare an inference comparison

Run the checker on the inference host. Both gateway and private native probes
use numeric loopback HTTP addresses. There is no remote-host shortcut,
experimental proxy or alternate sampler implementation.

The inference host also needs `journalctl` and permission to read its current
boot's kernel journal. Preflight requires an actual nonempty boot/cursor;
missing visibility is BLOCKED, not a disabled monitor. During checks, the
read-only guard examines only entries after that cursor for GPU faults,
resets, ring timeouts, SVM mapping failures, nonfinite/hardware errors and
llama.cpp process segfault/OOM reports. Lost visibility, cursor loss, overflow
or a reboot also block the run. Polls and the final cursor drain are bounded
metadata probes, not inference deadlines. Only filtered reason codes,
cursor/boot/time observations are saved privately, never unrelated raw kernel
messages. The tool does not use sudo or change journal/device permissions.

An independent available-RAM guard stops the suite below 8 GiB. Keep both
guards enabled; do not change host memory, swap, kernel or power policy to
force a run through them. Lack of required capacity or read permission is a
prerequisite to resolve explicitly, not model-quality evidence.

Before inference, arrange a free target GPU, exact render node, sufficient
capacity and permission to run this bounded campaign. Build the accepted
baseline and candidate locally from their immutable recipes. Retain distinct
full image IDs, patched source-tree IDs and source revisions. A tag does not
identify a patched binary. Do not restart somebody else's workload, disable
guards or modify swap, firmware, driver or power policy to make tests fit.

Install the selected regular Flash-Next content and DFlash2 control through
the normal content installer. All required model/projector/draft bytes need
current receipts and their normal license agreements or explicit
`NOASSERTION` acknowledgment. The checker neither downloads content nor
acknowledges licenses. See [content guidance](../../docs/guides/content.md).

The checker also accepts the exact Huihui v2 UD-Q4_K_XL and OrcaRouter
Q4_K_M Flash-Next plain and DFlash2 presets. The [reviewed preset
registry](internal/models/models.go) binds each target to its own shards,
projector, sampling and native policy. Use each plain preset as its own
control. The regular copy-first experiment remains a manual checker route.
The [model guide](../../docs/guides/applications.md#flash-next) records
the different quality and access limitations. Enabling measurement leaves
admission, promotion and the regular performance anchor unchanged.

The kit also qualifies the reviewed `qwen4-35b-a3b` MoE family:
`unsloth-qwen4-35b-a3b-ud-q8-k-xl` and `...-q8-k-xl-mtp`. This is a
family-scoped content profile,
not a generic Qwen4 mode; a future Qwen4 dense or Flash family needs its own
effort matrix, speculation case and native oracle. The Q4 tuple was retired on
2026-12-12 after plain Q8 failed exact retrieval in non-thinking mode. The
`-mtp` preset is
experimental: its 2026-12-04 campaign failed required prefill and lifecycle
cases, Q8 MTP failed 247K history and the 128K floor, and it failed the
long engine-smoke coding case. Keep the plain preset as the control.

Start a dedicated ordinary gateway explicitly, using its reviewed ROCm policy
and four slots. Consult `./paracetamol run gateway --help` and the
[gateway guide](../../docs/gateway.md); do not expose native backend ports.
Warm the selected model with one bounded ordinary request so its native child
and effective arguments are observable. Wait for the gateway to be idle before
preflight. Use `podman ps --no-trunc` and exact container/image inspection to
identify the already-running gateway-owned backend. The checker revalidates
ownership, immutable image identity, model mounts, native policy and template.
It also requires the selected container's inspected `OCIConfigPath` to name a
readable, bounded regular file on this host. Preflight reconciles requested
devices and inspected mounts with effective OCI mounts/devices; unavailable
OCI metadata, GPU-tree mounts, aliases, duplicates or inconsistent records
block acceptance even when `HostConfig.Devices` lists the expected pair.
Equivalent rootless bind-mount/device representations count only once. This
non-TTY backend accepts only the standard null/zero/full/random/urandom/tty
OCI device records besides KFD and render devices, with exact character-device
identities; unknown device records cannot be assumed unrelated to the GPU.
This check neither grants device access nor changes the ordinary gateway runtime.

The fixture policy is model-scoped. Its Flash-Next arm requires ROCm, a
262144-token shared pool, four slots, F16 K/V and batch/microbatch 2048; the
speculative arm requires managed greedy DFlash2 depth three, and the plain arm
must disable speculation. The Qwen4 35B-A3B arm requires the same context,
slots and F16 K/V with `load-mode mmap`, `lazy-mode on`,
`no-unified-memory`, the CPU engram override, `device ROCm0`, Flash Attention
and the projector; it does not require the Flash-Next batch or cache-ram
options. Plain Qwen4 must have no `spec-type`; its MTP preset requires the
embedded `draft-mtp` head at the reviewed depth and no `model-draft`. Changing
these is a separately reviewed fixture policy change, not a workaround for a
candidate failure. Actual cache occupancy and newly evaluated tokens are
observations, not inferred from those configured capacities.

Set the following shell variables to your inspected values: `GATEWAY_URL`
(for example `http://127.0.0.1:7455/v1`), `CONTAINER_ID`, `IMAGE_ID`,
`DATA_DIR` (the existing absolute data root) and `GRADER_IMAGE`. These names
are local placeholders, not a saved configuration or provenance assertion.
Set `PREFILL_TOLERANCE` to the deliberately chosen time-per-token regression
percentage before running either timed arm; do not select it from the
candidate's result.
If gateway authentication is enabled, add
`--gateway-api-key-file /absolute/private/gateway.key` to preflight/check.
The checker never saves the key. Keep real addresses, native URLs, credentials
and private paths out of tracked documentation and public result summaries.

```bash
MODEL=unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl
# or, for the Qwen4 35B-A3B content profile:
# MODEL=unsloth-qwen4-35b-a3b-ud-q8-k-xl-mtp
"$CHECKER" preflight --gateway-url "$GATEWAY_URL" \
  --container-id "$CONTAINER_ID" --image-id "$IMAGE_ID" \
  --data-dir "$DATA_DIR" --model "$MODEL"
"$CHECKER" check --gateway-url "$GATEWAY_URL" \
  --container-id "$CONTAINER_ID" --image-id "$IMAGE_ID" \
  --data-dir "$DATA_DIR" --model "$MODEL" \
  --suite all --grader-image "$GRADER_IMAGE" \
  --prefill-regression-percent "$PREFILL_TOLERANCE" \
  --out build/llama-baseline-plain-1
```

`preflight` is read-only: no inference, model loading, output creation or
grading execution. Its prerequisite is an already-loaded native child.
`preflight --json` emits a `paracetamol.llama-acceptance.preflight.v1`
receipt binding the live instance and backend to the checker, selected
model and source. Its match digest covers the fields shared across arms,
including fixtures, runtime arguments except the ephemeral port, artifacts,
sampling, inventory, boot and host policy. `compare --json` uses the ordinary
comparator and emits `paracetamol.llama-acceptance.comparison.v1` with
`status`, `messages` and a `noisy` indicator for timing REVIEW. For `perf`,
`noisy` means the timing is eligible for a quiet repeat under the rule below.
Both options write one JSON object to stdout on a valid observation.
Keep checking exit status. A non-PASS comparison exits 2 and a setup or
evidence error may have no JSON output. Default output stays human-readable.

`check` needs a fresh output directory below checkout `build/`; it refuses
reuse. The default suite is only `short`, and the default model is the
`-dflash2` identity, so spell both explicitly in acceptance commands.

For a source/ROCm update, run the complete required matrix against both
baseline and candidate, with regular `MODEL` and `MODEL-dflash2` selected
separately. Warm and inspect each selected child before its run. Use unique
output paths and accurate image/container IDs for every arm. Stop only the
gateway you started, through its normal lifecycle, when switching images.
Neither the checker nor comparison owns that transition.

| Suite | Bounded coverage |
| --- | --- |
| `short` | Six thinking-off replay controls, the model-scoped effort matrix (Flash-Next `low/medium/xhigh`; Qwen4 `low/high/xhigh`), nested tool calls and complete JSON/SSE round trips. DFlash2 routes also require substantial xhigh generation with observed drafting and acceptance. A Qwen4 `-mtp` preset requires its separate `mtp-speculation` greedy case. |
| `xhigh` | Independent xhigh marker, non-streamed and streamed nested tool round trips, then a substantial exact-sequence generation. Four cases and six requests, with no thinking-off replay prerequisite. |
| `lifecycle` | A resident history reused after second-slot work, four slot-directed workers, both cancellation paths and synthetic media/history changes. Runs independently of near-limit retrieval. |
| `coding` | CPU grader self-test and original Go/Python generated-code cases with the predeclared attempt policy below. |
| `history` | Measured near-limit distributed retrieval, exact repeat, isolated edit and true appends preserving reasoning. |
| `prefill` | A valid cold 32K retrieval and measurement must pass before starting the multi-slot conditioning sequence and cold 16K work. |
| `prefill-32k` | Diagnostic only. Runs exactly the ordinary slot initialization, cold 32K retrieval and measurement. Takes no timing tolerance. Omit it when running `prefill`, which already includes this prefix. |
| `perf` | One cold 128K prompt and a 64-token decode through the ordinary gateway; pp/s, decode tok/s and draft counters; absolute floors 500 pp/s and 5 tok/s. |
| `perf-smoke` | Diagnostic Tier 0 variant of `perf` with an 8-token decode; it never qualifies an upgrade. |
| `all` | The five functional families `short`, `lifecycle`, `coding`, `history` and `prefill`, stopping further work after a deterministic failure. `xhigh` is an independent screen; `perf` is a separate timing gate. |

Run the daily-driver DFlash2 xhigh screen independently when an earlier
thinking-off replay would otherwise hide its coverage. Warm and inspect that
exact preset first, then use a fresh output directory:

```bash
MODEL=unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2
"$CHECKER" check --suite xhigh \
  --gateway-url "$GATEWAY_URL" --container-id "$CONTAINER_ID" \
  --image-id "$IMAGE_ID" --data-dir "$DATA_DIR" --model "$MODEL" \
  --out build/campaign-baseline-dflash2-xhigh-1
```

This scope checks the requested xhigh controls through correlated gateway
reports, preserves the complete assistant object across tool turns, and grades
the integer sequence independently. Run `--suite coding` separately for the
existing xhigh Go/Python tasks and CPU sandbox. An xhigh PASS does not repair a
retained thinking-off FAIL, qualify the full source update, or establish xhigh
throughput from the thinking-off `perf` sample.

Acceptance and engine-smoke share the per-report validator in
`tools/internal/draftcheck`. Completed reports require positive generated work
and reject partial, negative or contradictory draft-counter tuples. Observed
drafting requires drafted tokens, accepted tokens and accounted verification
steps together. Accepted tokens cannot exceed drafted or generated tokens;
steps cannot exceed drafted or generated work, and positive drafting requires
positive verification work. Tiny completions may omit the entire tuple or
report an all-zero tuple; they
supply no proof of speculative execution. Substantial xhigh generation and
`perf` each require their own complete observed tuple with positive drafting
and acceptance for `dflash2`, `dflash2-copy` and `mtp`. Plain controls require counters absent or
zero. The manifest freezes `speculative_route` separately from effort. Case
measurements record `draft_counters_observed`, `generated_tokens` and observed
`draft_verification_steps`; comparison requires this same per-request evidence.
Missing counters are never invented as zero. Verified cancellation can precede
generation and omit the tuple; any observed canceled-request counters must
still satisfy the same relationships. Verification steps count accounted
rounds, not every attempted verification or checkpoint replay.
The experimental `-dflash2-copy` preset remains distinct: its aggregate counters
prove speculative execution of the configured copy-first route, without
separating ngram and DFlash contributions. They cannot qualify pure DFlash2.

Run `prefill` in its own gateway observation, or before `short`/`lifecycle`
requests on the same gateway. The 32K cold retrieval case is sensitive to the
preceding slot/request state: on the unchanged r81 baseline, running `prefill`
after `short` changed `prefill-32k-cold` from PASS to a wrong-value sampled
answer with an identical request, and a fresh gateway restored PASS. This is a
kit-state requirement, not an engine-validation tolerance.

`perf` is the 128K performance gate:

```bash
"$CHECKER" check --suite perf --perf-regression-percent 5 \
  --gateway-url "$GATEWAY_URL" --container-id "$CONTAINER_ID" \
  --image-id "$IMAGE_ID" --data-dir "$DATA_DIR" --model "$MODEL" \
  --out build/campaign-baseline-perf-1
```

It sends one calibrated 128K prompt (130,560-131,584 prompt tokens) with
`cache_prompt:false`, temperature 0, `reasoning_effort:none` and exactly 64
generated tokens. It requires nonempty text, no tool calls, a `length` finish,
explicit zero cached tokens and matching input/new-prompt counts. Early stops,
missing cold-cache evidence and missing speculative execution evidence block
the sample. The case records prompt/decode work and timings, `input_tokens`,
`cache_n` and observed draft-counter evidence, and fails below 500 pp/s or
5 tok/s. This synthetic summary is a timing probe, not a correctness oracle;
the separate functional suites must pass their own answer predicates.

`compare` requires complete ABBA/BAAB blocks with at least two observations
per arm, identical performance request bytes, explicit cold-cache evidence and
the fixed 64-token decode work. More than the declared 5% increase in pooled
time per prompt or generated token is FAIL; a within-image spread above the
tolerance or disagreeing order directions is REVIEW/BLOCKED, not acceptance.
The comparator also keeps REVIEW when the pooled effect lies inside the
observed spread. For a `perf` timing REVIEW, evaluate prompt and decode
separately. A noisy metric qualifies for a quiet repeat if the slowest
observed candidate time per token divided by the fastest control time per
token reaches `1 + tolerance / 100`, or if within-arm spread exceeds the
tolerance. This uses the observed range to decide whether to spend time
on a repeat. The pooled gate and the recorded variability stay unchanged.
Small reversals inside the limit still require review.
The accepted baseline observations are in the
[performance baseline record](../../docs/research/llama-cpp-performance-baseline-2026-11-25.md).
`perf-smoke` is the diagnostic 8-token Tier 0 variant; it is marked
diagnostic and refused by `compare`. Its tiny decode may omit draft counters
and cannot establish speculative execution.

Coding tasks use protocol `paracetamol.toy-coding.v2`: Go 32768 output
tokens, Python 8192. The v1 identity used 8192 for both, which is below
Qwen's xhigh thinking length on the Go prompts. The grader image label must
match the protocol version.

Run `lifecycle` independently when a long retrieval case fails. It does not
turn that failure into success, but allows idle-slot, cancellation and media
checks to establish their own evidence. Lifecycle uses a fixed 2048-record
resident prompt rather than requiring a completed near-limit calibration.

Fresh llama.cpp slots omit prompt counters until they have processed a
request. `lifecycle` and `prefill` therefore explicitly initialize all four
idle slots with versioned bounded marker requests before requiring occupancy
observations. These use reasoning off, seed 42, cache disabled and a 128-token
budget through the same gateway defaults. The following strict native probe
must report measured counters for every slot. Missing counters are never
invented as zero. This is test preparation inside `check`, not hidden
inference in `preflight` or the build. Lifecycle requires 18 cases and 21
requests, including these four initialization cases.

Saved gateway-run summaries use `paracetamol.llama-acceptance.v6`. Version 6
adds the independent xhigh scope, explicit speculative-route identity,
per-report execution evidence and strict fixed-work/cold-cache performance
coverage. The fixture manifest includes `perf.go` and `xhigh.go`. Version 5
added the 128K `perf`/`perf-smoke` suites, `perf_regression_percent` and the
relative/absolute performance checks. Version 4 adds the explicit
non-qualifying diagnostic binding: a run created with
`--diagnostic-continue`, `perf-smoke` or `prefill-32k` records `diagnostic: true`,
and the comparator refuses it. Version 3 binds the backend to the live gateway instance; version 2
separated lifecycle coverage from history and made both mandatory in `all`.
Earlier v1-v5 results remain historical evidence; do not edit their schema or
treat them as complete v6 coverage. The current comparator rejects them. Freeze
one rebuilt v6 checker and collect fresh observations for both image arms;
relabeling old records cannot supply the new gates.
Coding task and corpus identities have not been relaxed. The 128K prompt is a
synthetic regression probe, not a task benchmark or a cross-hardware claim.
Short checks also stop at their first non-PASS case. A truncated strict
replay remains FAIL because natural completion is part of its oracle; it
does not receive the coding screen's output-ceiling REVIEW classification.

A failed short case normally stops the suite. Use
`check --suite short --diagnostic-continue` to record every short case when a
known failure would otherwise hide the rest. The run is explicitly
non-qualifying: its cases retain their real PASS/FAIL status, the summary is
marked diagnostic, the command still exits non-zero on a failure, and
`compare` refuses the run. Never use it as an acceptance arm, and never
relabel its failures as PASS.

Calibration uses the native tokenizer with a finite adjustment budget and then
requires actual request work counts. Missing token/cache/slot observations,
unestablished depth or near-pool occupancy block the affected claim. The
history cold target is 247000 measured input tokens, with an initial ceiling
of 248024. Later history inputs must not exceed 258048, reserving the full
4096-token output budget in the 262144-token pool. Append turns preserve
complete assistant history and retrieve two disjoint sets of previously
unqueried original-record values plus their turn-specific marker; returning
only a marker or repeating an earlier assistant answer cannot pass.
The conditioning sequence is a maintained reproducer, not proof of a physical
cache span or fast-kernel activation. Four launched workers alone do not prove
overlap or throughput. The versioned [trace procedure](trace.md) supplies
`prepare-trace`, concrete collection commands, source-matched dispatch names,
physical-span observations and rejected-control criteria. Numerical and matcher
tests cannot detect every silent slow fallback. `check --trace` is restricted
to diagnostic `short`/`prefill` runs and remains REVIEW; normal-image timing
and complete source-update acceptance stay separate.

## Fixed diagnostic controls

`prepare-control` preserves one deliberately changed source control, not a
production option. `qsa-host-span` narrowly reduces the host matcher span
while retaining the normal HIP backend and precision. It requires the exact
reviewed production source/owning-file guards. A future refresh needs
deliberate control review, not automatic replacement of hashes or relaxation
until the control builds.

Prepare and build the control:

```bash
CONTROL=qsa-host-span
"$CHECKER" prepare-control --control "$CONTROL" \
  --out "build/control-$CONTROL-recipe"
podman build --pull=never --layers --target llama-acceptance-control-builder \
  -f "build/control-$CONTROL-recipe/Containerfile" \
  -t "localhost/paracetamol-experiment:control-$CONTROL-builder" .
CONTROL_BUILDER_IMAGE=$(podman image inspect --format '{{.Id}}' \
  "localhost/paracetamol-experiment:control-$CONTROL-builder")
mkdir "build/control-$CONTROL-export"
EXPORT_ID=$(podman create --pull=never --network=none --read-only \
  --cap-drop=ALL --security-opt no-new-privileges \
  --entrypoint /bin/false "$CONTROL_BUILDER_IMAGE")
podman container inspect "$EXPORT_ID"
podman cp "$EXPORT_ID":/opt/control/source-tree.txt \
  "build/control-$CONTROL-export/source-tree.txt"
podman rm "$EXPORT_ID"
CONTROL_TREE=$(cat "build/control-$CONTROL-export/source-tree.txt")
podman build --pull=never --layers --target llama-acceptance-control \
  --build-arg "ACCEPTANCE_CONTROL_TREE=$CONTROL_TREE" \
  -f "build/control-$CONTROL-recipe/Containerfile" \
  -t "localhost/paracetamol-experiment:control-$CONTROL" .
CONTROL_IMAGE_ID=$(podman image inspect --format '{{.Id}}' \
  "localhost/paracetamol-experiment:control-$CONTROL")
```

Check each command and exact created container before proceeding. The second
build requires the actual tree extracted from the first builder; a remembered
tree or omitted `ACCEPTANCE_CONTROL_TREE` is rejected. Keep both image IDs and
export `/opt/control/evidence/` from an exact unstarted final-image container
using the same create/inspect/copy/remove procedure. Its source diff, compiler,
CMake, installed-library and build evidence must show the intended mutation
and only the selected payload changed. A built control is not yet a runtime
rejection or a measured slow path.

The ordinary gateway has no image-override flag. To serve a control without
touching normal tags or the checkout binary, use the existing compile-time
image namespace. Set `NORMAL_IMAGE` to the **current** normal llama.cpp image
reference from `internal/application/registry.go`/normal image inspection; do
not copy a dated version string. Keep product, state and ownership labels
unchanged. On Linux amd64:

```bash
CONTROL_NAMESPACE="localhost/paracetamol-acceptance-$CONTROL"
CONTROL_TAG="$CONTROL_NAMESPACE:${NORMAL_IMAGE##*:}"
podman tag "$CONTROL_IMAGE_ID" "$CONTROL_TAG"
CONTROL_BIN_DIR="$PWD/build/linux-amd64/control-$CONTROL-bin"
make -B IMAGE_NAMESPACE="$CONTROL_NAMESPACE" \
  BIN_DIR="$CONTROL_BIN_DIR" BIN="$CONTROL_BIN_DIR/paracetamol" build
sha256sum "$CONTROL_BIN_DIR/paracetamol"
```

This remains a normal CGO build. Do not override `PRODUCT_ID`, use the normal
`BIN` path, retag a production image or change system configuration. Record
the isolated controller hash, Git revision/dirty state and exact invocation
in private campaign notes before testing. Do not append files to an already
completed evidence directory.

The control shares the normal gateway's control socket/state namespace. Have
the owner stop any existing gateway first; never stop an unrelated workload.
With the inference prerequisites above and explicit reviewed `PROFILE` and
`RENDER_NODE`, start the isolated controller in another terminal:

```bash
"$CONTROL_BIN_DIR/paracetamol" --no-config run gateway \
  --application llama-cpp --profile "$PROFILE" --render-node "$RENDER_NODE" \
  --data-dir "$DATA_DIR" --listen 127.0.0.1 --port 7455 \
  --backend rocm --models-max 1 --slots 4 --statistics=false
```

This is the same production gateway/sampling path, not a control proxy. Warm
the selected `MODEL`, inspect its exact gateway-owned container, set
`CONTAINER_ID` and `IMAGE_ID=$CONTROL_IMAGE_ID`, and run the explicit diagnostic
check. Use `--control qsa-host-span --suite prefill` and the same predeclared
`--prefill-regression-percent` as its normal baseline. Supply the ordinary
gateway/data/model/image/container and fresh output flags shown above.

Match baseline/control content, effective policy, fixtures and same-boot
conditions. Repeat measured QSA arms in counterbalanced order and use the
offline comparison. Controls can establish a rejected regression only when
the relevant oracle or observed performance/conditioning gate actually
detects it. An unexpectedly passing or inconclusive control is retained and
investigated, not renamed a qualified gate. Explicit `--control` runs and
comparisons never qualify a normal source update: their role is diagnostic,
and comparison remains REVIEW even if their selected cases pass. Stop only
the isolated gateway you launched and retain its source/image/controller
identities alongside the evidence.

## Coding attempts and independent oracles

The public tasks are newly versioned pure algorithms, not the retired Pi
tasks or an agent/Maki evaluation. Go merges sorted `int64` streams into
unique fresh storage. Python coalesces overlapping closed intervals, including
shared endpoints but not positive gaps. Read their exact tracked prompts;
similar historical task names do not imply identical contracts.

Each task first uses xhigh, seed 42, cache disabled, omitted gateway-owned
samplers and its fixed output budget. A complete response must contain only
one bounded JSON `code` string before execution. A miss retains that attempt.
The predeclared follow-up, only after a miss, is one repair with complete
assistant history and bounded actual verifier feedback when available, plus
independent fresh prompts at seeds 1234 and 2026. No reference implementation
is sent to the model. A later pass never replaces an earlier miss or upgrades
the campaign to PASS. Do not increase budgets, pick favorable seeds or weaken
tests after observing a failure.

Keep the runner's result separate from the source-update decision. An
isolated coding miss recovered under that fixed protocol is different from
persistent failure. A maintainer may document an inherited limitation when
matched baseline/candidate evidence shows no deterioration, without changing
REVIEW to PASS. A persistently failing baseline cannot discriminate an
upgrade. This judgment cannot waive the other acceptance gates. Follow the
[coding review policy](../../docs/testing-and-release.md#bounded-coding-quality-screen).

Oracles independently compute expected values and check deterministic edge,
property and ownership cases. They do not prove the requested asymptotic
complexity or broad coding ability. Tests and solutions are public reviewer
material, withheld from model requests, not secret. See the
[scenario](internal/scenarios/PROVENANCE.md) and
[coding](internal/coding/PROVENANCE.md) provenance records. Newly authored
fixtures use the project's [BSD-3-Clause license](../../LICENSE); review
provenance and any third-party licensing before importing replacements.

## Evidence, comparison and decisions

Keep a campaign ledger in private experiment notes. Begin each applicable row
as BLOCKED and record its commands, immutable inputs, expected/observed case
counts, evidence paths and limitations. Preparation or a successful process
exit does not establish that a GPU case actually ran.

| Required coverage | Supplied by this kit |
| --- | --- |
| Image/source/runtime closure, CPU CLI/router startup and offline content | Preparation and identity checks only; retain the separate image/startup checks. |
| Native numerical, state, poisoned-reset and kernel-activation gates | Matching-source probes and a tracked [dispatch/span collection recipe](trace.md), not execution or hardware qualification of the complete matrix. CPU reset checks are not GPU reset coverage. |
| Plain and greedy DFlash2 protocol, lifecycle, coding, history and prefill | Explicit `check --suite all` for each model/image arm, with individual outcomes retained. |
| Matched repeated performance | `compare` checks saved counterbalanced observations, not an isolated rate. |
| Responses API, direct CLI/router generation and lifecycle | Separate integration checks from the source-update procedure. The kit's inference transport uses Chat Completions. |
| Real overlapping-generation throughput | Separate measurement. Four worker markers check isolation, not sustained overlap or aggregate throughput. |
| Other affected backends and hardware classes | Separate applicable hardware acceptance. The frozen kit policy targets a sufficiently capable `gfx1151` host. |

Finish with a separate maintainer decision covering every applicable row.
Explain non-applicable rows and keep unavailable hardware or unimplemented
required checks visibly BLOCKED/deferred. Neither `all` nor `compare` emits a
whole-campaign approval. The
[source-update procedure](../../docs/testing-and-release.md#llamacpp-source-update-acceptance)
owns that wider contract.

Private evidence includes requests, raw JSON/SSE responses, full assistant
objects, typed correlated gateway reports, native slot snapshots, image/source
and content identities, generated code and grader output. Request reports
retain gateway instance/inventory identities, sampler source/value, completion
evidence, cached/new work and native prompt/generation timings. Missing fields
stay absent; they are never converted into zeroes. Pre-header cancellation
uses opaque session correlation and existing bounded metadata to recover the
canceled request, not a guessed ID. Partial responses and failed attempts stay
retained. Cancellation is verified only with matching canceled-report policy,
identity/session and successfully saved evidence; an ordinary context-canceled
error alone cannot pass it. No inference or response-header timeout is imposed;
metadata probes and generated-code execution are bounded.

Use repeated baseline/candidate runs in counterbalanced order, such as ABBA,
under identical fixture hashes, model bytes, template, runtime policy, device,
hardware observations and cache-conditioning procedure. Predeclare a
`--prefill-regression-percent` tolerance before candidate timing, based on
baseline repeatability and the regression size of concern; there is no
automatic default. `prefill`/`all` require that declaration. Compare saved
summaries offline with repeated `--baseline` and `--candidate` paths. At least
two usable observations per arm are needed for a timing decision; insufficient
or equivocal evidence is REVIEW, not a speedup or acceptance claim. Changed
work counts or other uncontrolled inputs make results incomparable. Do not
sum per-request token rates or time a diagnostic image as the normal image.

Comparison also requires matching private same-boot identities. The boot hash
is retained only with local evidence, not a persistent public machine ID.
Rebooting between arms is not a matched comparison even if the kernel version
string is unchanged. The checker does not reconfigure a host to repair a
mismatch.

For example, after running plain baseline/candidate/candidate/baseline with
the same declared tolerance and distinct output paths:

```bash
"$CHECKER" compare \
  --baseline build/llama-baseline-plain-1 \
  --baseline build/llama-baseline-plain-2 \
  --candidate build/llama-candidate-plain-1 \
  --candidate build/llama-candidate-plain-2
```

Repeat the comparison separately for the DFlash2 arm. `compare` reads and
validates completed evidence directories; it performs no inference and
changes none of their files.

`PASS` means only that every required case in the selected operation has
complete passing evidence. `FAIL` records a deterministic protocol, policy or
answer-oracle failure. `BLOCKED` records missing prerequisites or required
observations. `REVIEW` preserves bounded coding misses, coding output ceilings
and unresolved performance comparisons. It does not establish an engine defect.
Only PASS exits zero. A completed non-PASS operation exits two, execution/setup
errors exit one and interruption exits 130. Read individual cases rather than
treating every nonzero result as the same failure.

A full source update still needs matching-source native fixtures, numerical
checks, all required production-path suites/controls, repeated performance
comparisons and applicable hardware acceptance. Record unavailable hardware
or required gates as BLOCKED/deferred. A targeted `short`, `xhigh`, `lifecycle`,
`coding`, `history` or `prefill` PASS cannot silently replace the missing
coverage. If the baseline fails or varies, retain it and narrow the conclusion; a candidate coding miss
is not automatically a successful-baseline-to-candidate regression.

Do not hardcode a current candidate image ID or arbitrary one-shot prose into
oracles. Preserve the recovered thinking-off literal's exact semantic value
and surrounding-whitespace tolerance, while general tool/code/history cases
use their declared structured/value contracts. Fixture changes require review
and a new identity, not automatic hash regeneration. Preserve old failed
results and historical oracles when defining successors.

Run ordinary tests and `self-test --source-only` after a fresh clone without
old `build/` artifacts. Separately run the real grader self-test and a known-bad
engine/control campaign before claiming that the full gate is runtime
qualified. Source tests and fake HTTP/Podman tests alone are not that evidence.
Back up irreplaceable private results before `make clean`; `build/` is not a
backup, and deleting it must not delete the versioned test definitions.

The [initial qualification record](../../docs/research/llama-acceptance-kit-qualification.md)
distinguishes exercised paths from failed or deferred coverage. It is dated
evidence, not permission to omit a required gate in the next source update.
