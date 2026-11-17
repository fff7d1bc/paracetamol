# Deferred llama.cpp cross-architecture checks

Use this handoff after the primary inference-update campaign when an affected
hardware class was unavailable. These commands are instructions, not acceptance
results. No new `gfx1150`, `gfx1200` or `gfx1201` hardware acceptance was
performed for the 2026-11-17 handoff. Keep those classes deferred until the
applicable checks actually run.

The [source-update contract](testing-and-release.md#llamacpp-source-update-acceptance)
owns required coverage. The [patch companion](llama-cpp-patch-maintenance.md)
routes each changed path to its focused tests, and the
[campaign](../tools/llama-acceptance/campaign.md) covers primary Flash-Next
production-path acceptance. A tiny-model smoke cannot qualify Flash-Next.

## Select one exact device and matching images

Run from the reviewed Git checkout on the target host with permission to use
an idle GPU. Preserve other workloads and host configuration. Do not change
device permissions, SELinux, swap, firmware, kernel or power policy as test
preparation. Use separate, matched baseline/candidate image IDs and output
directories when comparing an update.

| Observed architecture | Explicit profile |
| --- | --- |
| `gfx1150` | `strix-point` |
| `gfx1200` | `rdna4` |
| `gfx1201` | `rdna4` |

Set these values from inspection. `RENDER_NODE` is the exact selected device,
not an inferred GPU index. `DATA_DIR` is the absolute verified data root.
`LLAMA_IMAGE` is the immutable normal llama.cpp image under test, and
`DOCTOR_IMAGE` is an already-built managed ROCm/PyTorch diagnostic image.
Doctor's image is not interchangeable with the native llama.cpp image.

```bash
ARCH=gfx1201
RENDER_NODE=/dev/dri/renderD128
DATA_DIR=/absolute/verified/data
LLAMA_IMAGE=sha256:REVIEWED_LLAMA_IMAGE_ID
DOCTOR_IMAGE=sha256:REVIEWED_PYTORCH_IMAGE_ID
case "$ARCH" in
  gfx1150) PROFILE=strix-point ;;
  gfx1200|gfx1201) PROFILE=rdna4 ;;
  *) printf '%s\n' 'Choose a supported deferred architecture.' >&2; exit 2 ;;
esac
make -B build
./paracetamol --no-config doctor --render-node "$RENDER_NODE" \
  --data-dir "$DATA_DIR" --image "$DOCTOR_IMAGE"
```

Require Doctor's observed architecture to match `ARCH` and a passed GPU tensor
operation. A zero exit with the GPU probe skipped is not acceptance. If the
diagnostic image, access or capacity is unavailable, record BLOCKED and the
missing prerequisite. Build any required image explicitly through the normal
build procedure, not by silently substituting another ROCm release.

## Tiny smoke and representative measurement

Install the tiny bundle through the normal installer if it lacks a current
receipt. Review its license before running the mutating command:

```bash
./paracetamol --no-config content install llama-qwen-qwen3-0.6b-q8-0 \
  --data-dir "$DATA_DIR" --accept-license --non-interactive
```

Select `REPRESENTATIVE_PRESET` from the current catalog to exercise the
changed path and fit this hardware. For generic loading/backend checks the
tiny `qwen-qwen3-0.6b-q8-0` preset is a usable starting point. It does not
cover every quantizer, large-MoE shape, speculation path or family-specific
fusion. Native operator/state tests remain necessary. A change restricted
to `gfx1151` Qwen4Exp dispatch may make that optimized path N/P elsewhere,
but does not waive checks for a simultaneous generic HIP change. Do not force
the Strix-Halo-only ROCm Flash-Next preset onto a different profile.

The smoke uses 32 prompt tokens, 16 generated tokens and one repetition.
The representative measurements use shallow and 32K depths, F16 K/V,
explicit Flash Attention and three repetitions. Keep all parameters identical
across baseline/candidate arms. Each result path must be new.

```bash
(
set -eu
REPRESENTATIVE_PRESET=qwen-qwen3-0.6b-q8-0
RESULTS="$PWD/build/cross-$ARCH-$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -m 0700 "$RESULTS"
for BACKEND in rocm vulkan; do
  ./paracetamol --no-config benchmark llama-cpp throughput \
    --preset qwen-qwen3-0.6b-q8-0 --profile "$PROFILE" \
    --render-node "$RENDER_NODE" --data-dir "$DATA_DIR" --image "$LLAMA_IMAGE" \
    --backend "$BACKEND" --prompt-tokens 32 --generation-tokens 16 \
    --context-depth 0 --repetitions 1 --batch-size 512 --ubatch-size 512 \
    --cache-type-k f16 --cache-type-v f16 --flash-attn on \
    --output "$RESULTS/smoke-$BACKEND.json"
  ./paracetamol --no-config run llama-cpp cli \
    --preset qwen-qwen3-0.6b-q8-0 --profile "$PROFILE" \
    --render-node "$RENDER_NODE" --data-dir "$DATA_DIR" --image "$LLAMA_IMAGE" \
    --backend "$BACKEND" --context 4096 --prompt 'Reply with READY.'
  for DEPTH in 0 32768; do
    ./paracetamol --no-config benchmark llama-cpp throughput \
      --preset "$REPRESENTATIVE_PRESET" --profile "$PROFILE" \
      --render-node "$RENDER_NODE" --data-dir "$DATA_DIR" --image "$LLAMA_IMAGE" \
      --backend "$BACKEND" --prompt-tokens 512 --generation-tokens 128 \
      --context-depth "$DEPTH" --repetitions 3 \
      --batch-size 2048 --ubatch-size 2048 \
      --cache-type-k f16 --cache-type-v f16 --flash-attn on \
      --output "$RESULTS/representative-$BACKEND-$DEPTH.json"
  done
done
printf 'Results: %s\n' "$RESULTS"
)
```

The subshell stops at the first failed command. Preserve its output. Inspect
actual backend/device/offloaded-layer observations, finite results and complete
work counts. A CPU fallback, skipped case, clipped answer or successful
container launch is not a GPU pass. Retain the CLI answer and warnings too.
Repeat the explicit quantized-KV, speculative and native matrix when the
changed path requires it. If a backend cannot run, record the reason rather
than silently omitting it or substituting CPU. These lower-level benchmarks
do not replace gateway policy, tool, history or cancellation checks.

## Return a bounded handoff

Fill this version of the [deferred-acceptance template](hardware-acceptance.md#deferred-acceptance-handoff).
Store raw evidence privately below `build/`, then retain selected evidence in
`archive/` before cleanup. Keep public summaries host-neutral.

```text
Change under test: REVIEWED_CHANGE and affected patch/backend paths
Source commit and application image ID: FULL_COMMIT, FULL_LLAMA_IMAGE_ID
Already accepted on: PRIMARY_ARCH and links to its bounded evidence
Deferred architecture/profile: ARCH / PROFILE from the table above
Behavior requiring coverage: SPECIFIC_CHANGED_PATH, or reason path is N/P
Required content: llama-qwen-qwen3-0.6b-q8-0 and REPRESENTATIVE_BUNDLE
Exact commands: blocks above with all variables resolved in private evidence
Expected success: matching Doctor architecture and GPU operation, correct GPU
  offload, coherent CLI reply, finite complete benchmarks, required native cases
Result and log destination: private RESULTS directory plus selected archive copy
Known limits: CAPACITY, MISSING_BACKEND, or OTHER_REQUIRED_GATES
Observed status: PASS / FAIL / BLOCKED / N/P for each applicable row
Next action: SMALLEST_MISSING_CHECK and responsible operator
```

Update the hardware matrix only with observed results. Keep unavailable
hardware deferred. Do not describe these commands as executed simply because
their flags, profiles and content IDs were checked against source and help.
