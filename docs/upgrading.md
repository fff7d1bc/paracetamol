# Upgrading dependencies and upstream applications

Use the [routine upgrade runbook](routine-upgrade-runbook.md) for a read-only
scan or end-to-end checklist, then select the relevant procedure here. Read
[architecture](architecture.md) before changing ownership or runtime policy and
[testing](testing-and-release.md) for the required checks. For llama.cpp,
start with [maintenance](llama-cpp-maintenance.md) to establish the accepted
baseline and open issues.

Source owns current pins and image identities. The [upgrade history](research/upgrade-history.md)
preserves dated decisions, superseded holds, rejected experiments and retired
templates without making them current instructions. Model and preset changes
follow [content catalog maintenance](content-catalog.md).

## Pin inventory

Start every upgrade by locating the current values:

```bash
rg -n '^(ARG .*VERSION|ARG .*COMMIT|ARG .*UBUNTU_IMAGE)' Containerfile
rg -n 'BuildUnit|Spec{' internal/application/registry.go
rg -n 'source_version|source_revision' catalog/catalog.json
cat go.mod
cat containers/content_tools/requirements.txt
```

The main pin classes are:

| Layer | Location | Pin type |
| --- | --- | --- |
| Ubuntu base | global `UBUNTU_IMAGE` in `Containerfile` | registry digest |
| ROCm runtime | `containers/rocm-runtime.requirements.txt`, `containers/rocm-devel.requirements.txt` | exact versions and wheel SHA-256 hashes |
| llama.cpp native build | llama stages | full commit and exact build dependencies |
| Vulkan/Mesa toolchain | llama stages | exact package versions and hashed Shaderc sources |
| Content download tools | `containers/content_tools/requirements.txt` | full exact dependency set |
| Models and presets | `catalog/` | full commits plus content hashes |
| Host SQLite driver and transitive Go modules | `go.mod`, `go.sum` | exact module versions and checksums |

AMD ROCm runtime packages belong to the tagged runtime. It is the only base
image for the llama.cpp builder and final image, so those two stages follow
`ROCM_VERSION` together. Change the runtime and native toolchain as one
compatibility unit; the independent content-tools image is not part of that
closure.

## Standard upgrade loop

Upgrade one compatibility unit at a time. Combining unrelated foundation,
application and model changes obscures failures and weakens license/patch review.

For any layer:

1. Inspect and preserve existing work, then run the baseline tests before editing.
2. Read upstream release notes, compatibility notes, license changes, and
   security advisories.
3. Resolve a full immutable commit or digest.
4. Change only the selected layer and any directly coupled tags/metadata.
5. Build the affected target without image-layer cache at least once.
6. Inspect the resulting installed versions and licenses.
7. Run CPU-only startup checks.
8. Run GPU diagnostics and representative inference on all supported hardware
   classes when the change touches ROCm, kernels, models, or runtime
   policy.
9. Update notices and documentation in the same change.

Use `git diff --word-diff` for lock/constraint changes and normal `git diff`
for source patches. A large resolver churn deserves the same review as source
code.

Use `--no-layer-cache` during repeated local upgrade iterations: it re-runs
the selected target's build instructions while checking prerequisites through
their normal layer cache and retaining downloaded Python packages. Use
`--no-cache` for the final cold validation because it also cold-builds the
prerequisite closure and bypasses the host package-download cache.

## Upgrade the host SQLite driver

`modernc.org/sqlite` is used only for local gateway usage statistics. Review
both the driver release notes and the bundled SQLite security fixes. Keep the
driver's required `modernc.org/libc` version together with it, inspect all
transitive changes, and refresh `licenses/modernc-sqlite/` from the exact module
release plus `THIRD_PARTY_NOTICES.md`. The full upstream notice distinguishes
linked components from optional extensions and test/build dependencies.

Run normal and static builds, gateway persistence tests, the race detector and
browser acceptance. Verify reopen, retention and corruption behavior with
temporary databases. Do not use a user's history as an upgrade fixture or
silently recreate a database with an unknown schema. The driver is embedded in
the host binary, so this upgrade needs no application image rebuild or system
SQLite installation.

## Check native Maki compatibility

Paracetamol does not install or pin Maki. Its maintained example targets
Maki 0.6.3 or newer. When changing the renderer or reviewing an upstream Maki
schema change, run the native transport fixture with a separately installed
client.

```bash
PARACETAMOL_TEST_MAKI=/absolute/path/to/maki make test
```

This uses disposable native configuration and a fake HTTP backend. It checks
model selection, reasoning, credentials, a tool round trip and replay without
touching normal client state. Follow it with a live remote tool round trip on
an available inference host. Record the client version and distinguish native
macOS execution from Linux protocol checks.

## Upgrade content download tools

The dedicated `content-tools` image keeps content installation independent of
any application image. `containers/content_tools/requirements.txt` is a
complete exact dependency set, not merely a list of direct dependencies. When
upgrading `huggingface-hub`, resolve its full environment in a clean Python
virtual environment, review every transitive change, replace the complete pin
set, and update the content-tools image identity in
`internal/application/registry.go`.
Advance that image's revision when the bundled HTTPS helper changes too, so
an older locally built helper cannot silently satisfy the installer's image
check.

Build the independent content-tools target explicitly. A selected application
build does not include it in that application's prerequisite closure:

```bash
./paracetamol build content-tools --no-cache
podman run --rm --entrypoint /opt/venv/bin/python \
  CURRENT_CONTENT_TOOLS_IMAGE \
  -m pip check
```

Use the current tag from `internal/application/registry.go`. Then dry-run at
least one gated and one public Hugging Face artifact. A dry run
validates metadata but does not test transport; use small pinned fixtures when
transport behavior itself changed.

## Upgrade the Ubuntu base

The base is pinned by digest:

```Dockerfile
ARG UBUNTU_IMAGE=docker.io/library/ubuntu@sha256:...
```

Choose the intended Ubuntu release explicitly, resolve its current manifest
digest, record the corresponding dated Ubuntu snapshot tag in the comment
above it, and review whether package names in the `apt-get` layer changed. The
official Ubuntu image publishes dated tags such as `resolute-20261105.1` as well
as the moving `26.04` release tag. The dated tag keeps the selected snapshot
visible upstream; the digest proves its exact identity. Do not replace that
pair with a floating tag.

A digest cannot be recycled into different content. If the selected manifest
ever becomes unavailable, let the build fail and handle the current `26.04`
manifest as a normal reviewed Ubuntu-base upgrade. Do not silently fall back
to whatever the release tag resolves to, because that would make an old
checkout build from different root-filesystem bytes without a source change.

The image digest freezes the starting root filesystem, not the Ubuntu package
archive. A no-cache build resolves named `apt` packages from the archive as it
exists at build time. Review the installed package delta when exact distro
package identity matters for a reviewed source state. The project accepts
this drift for the digest-pinned LTS base and its bug/security fixes; it does
not pin individual apt versions or add an apt snapshot by default. Pin a
specific package, or build it from verified sources, only when a measured
regression or a concrete reproducibility requirement makes that package
matter.

Validate with:

```bash
./paracetamol build all --no-cache
podman image inspect CURRENT_LLAMA_IMAGE
podman run --rm --network none --read-only --cap-drop all \
  --security-opt no-new-privileges \
  --entrypoint /usr/local/bin/llama-cli CURRENT_LLAMA_IMAGE --version
```

Replace `CURRENT_LLAMA_IMAGE` with the exact tag from
`internal/application/registry.go`.

Check that rootless startup, read-only filesystems, Git certificate
validation, and the AMD wheels still work.

## Upgrade ROCm

Treat the runtime and native toolchain as one compatibility tuple:

```text
ROCM_VERSION
device extras for gfx1150, gfx1151, gfx1200, and gfx1201
rocm[devel] in the native builder
```

Consult AMD's current ROCm installation documentation
and the exact package inventory at the release's documented aggregate index.
ROCm 10.0 and later use
`https://stable.repo.amd.com/rocm/whl-next/`; older TheRock releases remain at
the legacy multi-architecture index. Confirm that the selected release still
supplies all four device extras. Ordinary upstream PyPI wheels are not a
substitute for this multi-architecture image.

Update:

- `ROCM_VERSION` and `ROCM_PACKAGE_INDEX` in `Containerfile`;
- both ROCm requirement locks, regenerated from the new resolution;
- the shared runtime and llama.cpp SDK using the same `ROCM_VERSION`;
- device extras if AMD renamed them;
- every default image tag in `internal/application/registry.go`;
- ROCm OCI labels if their structure changes;
- README requirements or kernel notes;
- tests that assert image tags or command contents.

Build all targets without cache:

```bash
./paracetamol build all --no-cache
```

Inspect the installed tuple in the runtime and in the final image:

```bash
podman run --rm --entrypoint /opt/venv/bin/python \
  CURRENT_RUNTIME_IMAGE -m pip check
podman run --rm --entrypoint /opt/venv/bin/python \
  CURRENT_LLAMA_IMAGE -m pip check
podman image inspect CURRENT_LLAMA_IMAGE
podman history CURRENT_LLAMA_IMAGE
```

The runtime installs AMD's modular `rocm[libraries,device-*]` wheel at the
exact `ROCM_VERSION` from a hash-pinned lock. The production builder adds only
the `devel` extra from its own lock, runs `rocm-sdk init`, and compiles against
the SDK's reported CMake and compiler paths. Both stages use
`pip --require-hashes` and assert that the lock's `rocm` meta package equals
`ROCM_VERSION`; a changed or missing wheel fails the build. Verify that
`llama-cli`, `llama-server` and `llama-bench` resolve, and that the final image
has no `ldd` gaps, before any hardware work.

To regenerate a lock after a reviewed ROCm change, resolve the exact extra
with pip's report in a container that matches the runtime base (the current
runtime image is sufficient for the runtime lock; the native SDK image for
the devel lock):

```bash
podman run --rm -v "$PWD/build/rocm-lock:/out:Z" \
  --entrypoint /opt/venv/bin/python CURRENT_RUNTIME_IMAGE \
  -m pip install --dry-run --ignore-installed \
  --report /out/runtime-report.json \
  --index-url https://stable.repo.amd.com/rocm/whl-next/ \
  "rocm[libraries,device-gfx1150,device-gfx1151,device-gfx1200,device-gfx1201]==VERSION"
```

Rewrite each report entry as `name==version --hash=sha256:...` and review the
diff. The hashes are the reviewed wheel bytes; do not edit them by hand.
Rebuild the runtime twice without cache and compare the installed payload
hash (`find` plus `sha256sum` over the site-packages tree). Image IDs still
differ because OCI creation metadata is not content-addressed. A deliberately
corrupted hash must fail with pip's hash-mismatch error. The runtime install
uses `--no-compile` and removes `__pycache__`, so build-time bytecode does not
change the payload.

Then run:

```bash
./paracetamol doctor --render-node /dev/dri/renderD128
```

Doctor reads host device access and the KFD topology; it does not start a
container. Complete acceptance still requires the bounded `acceptance` suite
and real inference on an RX 9060 family card, an R9700 or RX 9070 family card,
Strix Halo, and Strix Point.

## Upgrade llama.cpp

llama.cpp is the only application image. Its builder and final image both
start from the shared minimal ROCm runtime, so it follows the same
`ROCM_VERSION`. Treat these pins as one reviewed compatibility tuple:

```text
UBUNTU_IMAGE
LLAMA_CPP_COMMIT
ROCM_VERSION
ggml/src/ggml-vulkan/cmake/shaderc/sources.json (inside the llama.cpp pin)
VULKAN_VERSION, MESA_VULKAN_VERSION
```

The shared runtime installs AMD's modular `rocm[libraries,device-*]` wheel at
the exact `ROCM_VERSION`. The production builder adds only the `devel` extra,
runs `rocm-sdk init`, and compiles against the SDK's reported CMake and
compiler paths. The final image starts from the unchanged shared runtime and
must not inherit the development payload. AMD's aggregate
wheel pins its component wheels to the same version; inspect that dependency
metadata when the packaging generation changes.

The installed binaries carry RPATHs to the modular core and libraries roots.
Derive their site-packages prefix from the build interpreter rather than
hard-coding a Python minor version. `rocm-sdk test` is not an image-build gate:
its device probe needs a GPU and its mirrored-payload hardlink check is not
reliable on every container storage driver. The relevant gates are
`pip check`, SDK path checks, the real CMake build, retained-binary `ldd`, and
target-hardware inference.

The Vulkan tuple is separate from AMD's packages but just as observable.
Review Ubuntu's Vulkan loader and Mesa RADV alongside the compiler inputs
in the pinned llama.cpp tree. Since upstream
[PR 33639](https://github.com/ggml-org/llama.cpp/pull/33639), Vulkan compiles
shaders on demand. The builder checks the SHA-256 of `sources.json` before
configuration. Upstream CMake verifies each downloaded Shaderc, glslang,
SPIRV-Tools and SPIRV-Headers archive against that manifest. Review all four
full revisions, archive hashes and license notices before changing the guard.
The compiler links into the backend. Verify GPU startup with networking
disabled and a read-only root, including the first shader compilation.

### Source-update performance and tier gate

Every source refresh runs the four cumulative tiers in
[testing and release](testing-and-release.md#fast-development-loop-and-release-gate).
Tier 0 is the fail-fast screen: host static/unit checks, `engine-smoke` and a
128K `perf-smoke`. Tiers 1-3 add the short suite, one 128K observation per
preset, lifecycle/coding, the ABBA performance comparison and finally the full
campaign. In the [paired runner](../tools/llama-acceptance/runner.md), use
the full 64-token ABBA block for the absolute floors and the relative gate.
It covers the earlier timing screens directly. Continue the selected
checks after the runner records its shadow decision.

Freeze the deployed image as the 128K control. For plain and DFlash2
separately, use ABBA or BAAB with at least two observations per arm.
A pooled time increase above 5% per prompt or generated token is FAIL.
The absolute floors are 500 pp/s and 5 tok/s. The historical r83 baseline
is plain 739.60 pp/s / 20.25 tok/s decode and DFlash2
713.42 / 29.81 (130,852-token cold prompt, 64-token decode). The
[baseline record](research/llama-cpp-performance-baseline-2026-11-25.md) owns
the observations and limitations. Follow the
[regression procedure](testing-and-release.md#acting-on-a-measured-regression)
for a failure, excess spread or conflicting order directions. Preserve
the baseline and measured result when documenting an exception.

### llama.cpp HIP MMQ compatibility retirement (2026-11-25)

The temporary HIP MMQ activation-sum compatibility patch was retired with the
`33aeb17-r83` refresh. The image now keeps upstream's corrected Q8_1 auxiliary
sums; its source, patch list and image identity are recorded in the
[refresh record](research/llama-cpp-refresh-2026-11-24.md). The old workaround
reproduced the frozen replay only while it happened to pin a trajectory, and it
no longer preserved that trajectory at `33aeb17`. Removing it is an
upstream-following decision, not a finding that the corrected formula is
inaccurate: the upstream reference measurements favour the correction, and the
historical mechanism record found no wrong arithmetic.

The scoped consequence is the no-thinking completed-tool-call replay failure
documented in the [refresh record](research/llama-cpp-refresh-2026-11-24.md)
and [llama.cpp maintenance](llama-cpp-maintenance.md). Thinking, effort, tool
and lifecycle routes remain required. The older
[compatibility investigation](research/upgrade-history.md#llamacpp-hip-mmq-compatibility-refresh-2026-11-13)
remains historical evidence; do not reintroduce the patch without a new
reviewed source and its own acceptance.

### llama.cpp downstream patch ledger

The current image carries sixteen patches. Four former corrections are now
upstream and their local patches were retired after their removal gates passed.
The temporary HIP MMQ activation-sum compatibility patch was retired on
2026-11-25; see the [refresh record](research/llama-cpp-refresh-2026-11-24.md).
The [contracts](#current-patch-contracts) below define scope and removal gates;
the Containerfile owns exact application order.
[Historical packaging and source reviews](research/upgrade-history.md) do not
override these contracts or current hardware acceptance.

#### Current patch contracts

Treat every row as part of the pinned source rather than as incidental build
machinery. On an update, classify each patch as unchanged, rebased, replaced
upstream, or blocked. A patch that stops applying has not proved that its
protected behavior is fixed.

| Patch | Protected behavior and scope | Removal gate |
| --- | --- | --- |
| `hip-apu-host-buffer.patch` | Prevents unsafe direct computation on `ROCm_Host` buffers on HIP integrated GPUs while retaining pinned allocation. Relevant to `gfx1150` and `gfx1151`. | The selected upstream pin contains an equivalent to [PR 25863](https://github.com/ggml-org/llama.cpp/pull/25863), and long-input server, CLI, tool-call, and concurrent-slot checks remain correct on both APU architectures. |
| `quantized-kv-flash-attention.patch` | Upstream `fe1563f3` owns the HIP q8_0/q4_0 dequantizing tile loaders and workspace. The remaining policy from Nathan Wilson's `2a24abc6` restricts symmetric heads to 64/128/256, excludes row lists and indexed bias, and prefers the tile for eligible grouped queries. Upstream owns Vulkan q8_0 at `dc72703fc`. | Matching upstream HIP code passes the same f16, q8_0, and q4_0 cache, context-depth, performance, and output checks on every applicable hardware class. |
| `hip-strix-halo-graph-recapture.patch` | Reinstantiates each HIP executable chunk after a changed capture on exact `gfx1151`, retaining ordinary graph replay. This corrects the populated direct-reader clear/restore failure isolated during the October source screens. Other architectures retain upstream executable updates. Upstream now owns the legacy-pool chunk-vector diagnostic. | The unpatched upstream path passes populated ordinary, causal-transition and clear/restore logit checks with the managed reader, followed by long-context and older-model checks. |
| `hip-strix-halo-tiled-gdn.patch` | Adds the F32 tiled GDN prefill kernel from Piotr Wilkin's commit `964c6f2f0`, narrowed to exact `gfx1151`, 48 value heads, state dimension 128, one sequence and 16 through 32768 operation tokens. Only preprocessed inputs qualify. Raw prologue inputs require upstream normalization and gate transforms, and replay uses its own kernel. Require the paired prologue regression screen plus CPU-reference shape and snapshot tests. | The selected upstream implementation passes the numerical operator cases, managed Flash-Next protocol checks and populated near-256K comparison with equivalent performance. Other GPU architectures need their own acceptance before broadening dispatch. |
| `qwen4exp-direct-reader.patch` | Carries the explicit buffered embedding reader from PR 28136 at `c6a9e5c9ae6d6a551217f75c9a04b2e8b1aa62dd`, with Gemma4 hooks omitted and unavailable explicit reads rejected instead of silently reverting to mmap. | Upstream's reader passes the same CPU dequantizer/EOF cases and managed Flash-Next router, tools and populated near-256K checks with the accepted allocation policy. |
| `hip-qwen4exp-qsa-kernels.patch` | Adds selected-key F16 QSA prefill and short-query kernels adapted from `halo-box/strix-llama.cpp` at `7a9196dad8b13b70fb3420886aadaf98fc09b849`. Dispatch requires exact `gfx1151` geometry. Canonical sorting and deduplication make attention independent of upstream top-k ordering. The Qwen4exp graph supplies selected IDs only when `PARACETAMOL_QWEN4EXP_QSA_KERNEL=1`; the entrypoint enables it by default only for Strix Halo ROCm. A container-level value of `0` disables it. | Upstream provides equivalent selected-key attention with the order-invariance and numerical operator tests, Flash-Next correctness, near-256K checks, and paired prefill gain intact, without changing older Qwen paths. |
| `process-allocation-policy.patch` | Adds a native `--no-unified-memory` startup option. Preset inspection is pure, while the selected model process removes the inherited CUDA/HIP allocation variable before loading. | Upstream supports an equivalent per-model allocator opt-out without modifying sibling processes. Recheck ordinary models before and after a Flash-Next router switch. |
| `hip-qwen4exp-graph-optimizations.patch` | Intersects upstream's visibility-filtered selected IDs with its shared causal/sequence mask, avoiding a dense per-layer selection mask. Uses upstream pooled-cache state rather than a private prefix or derived-key cache. Requires supported single-stream F16 geometry and both QSA switches. Selected IDs use source 8 and leave upstream row lists on source 5 and indexed bias on sources 6 and 7. Other shapes and kernel-off requests retain the upstream row-list path when available. CPU fallback honors the intersection, and unsupported accelerators decline it. A container-level `PARACETAMOL_QWEN4EXP_QSA_GRAPH=0` disables this and the scoped pipeline fusions. | Upstream equivalents pass the independent selected-mask oracle, unsupported-layout fallback, populated state restore, near-256K retrieval and prefix reuse, and older-model/backend checks. Never silently substitute a private reduced-precision matrix path or persistent derived cache. |
| `hip-qwen4exp-pipeline.patch` | Scoped Qwen4exp convolution, normalization/injection, expert reduction and Q8 scheduling on `gfx1151`. Retains F16 KV and F32 residuals. Upstream owns the corrected Q8_1 auxiliary sums. The injection dot product remains F32 with numerical reference tests. Upstream owns expert routing, including zeroing skipped (`-1`) destinations. The retired 512/10 helper lacked these stores. Test poisoned outputs, offset IDs, broadcast, repeated experts and tails on hinted shapes. Selected MMQ shapes traverse those descriptors in folded row-major order without repacking or changing tile arithmetic. The convolution matcher recognizes current overlapping rollback windows and preserves their `SET_ROWS` stores. The non-replay conv state is always gathered (`build_rs(..., gathered=true)`) before the history store so the ordinary direct matcher stays active; the silent alias guard prints a reason. For managed F32 PLE on gfx1151, keep im2col and matmul through eight tokens per sequence to preserve the two-pair MMVF reduction. The one-token device probe still checks upstream direct convolution. At 256 or more tokens on a single sequence, the enabled PLE matcher needs the im2col chain and its history-store tail. Its kernel uses serial FMA to match bulk matmul. Other shapes follow upstream #34164's convolution policy. The replay builder emits the matcher's ordinary time-first concat only for the exact fused shape and managed graph policy; the history window is transposed explicitly and the committed tail is copied from x. The replay matcher and direct kernel are sequence-aware for that no-concat-tail path; other replay users and the PLE conv keep the upstream channels-first or single-sequence layout. Unsupported shapes, precision overrides and unsafe fusions fall back. | Upstream equivalents pass the operator and fusion-lifetime checks, current rollback-window fixture and observed kernel activation, near-256K retrieval, state/cancellation screens, and older-model/backend regression checks. The S=1/S=4 replay fixture, four-slot `gdn_conv_direct_kernel` trace and ABBA 128K comparison are recorded; the r94 32K trace restores 576 direct GDN/576 tail, the 128K `perf-128k` measured 708.23 vs 719.13 (-1.51%, PASS); the r95 32K trace restores 576 GDN and 16 PLE direct calls with no prefill im2col, and the 128K `perf-128k` measures 731.40/739.41 vs 719.13 (+2.26%, PASS). The normal concat-tail path remains single-sequence. No BF16/F16 matrix or residual downcast belongs in this precision-preserving patch. |
| `topk-moe-boundaries.patch` | Uses the inclusive allocation-lifetime endpoint from Strix fork commit `f6ade7dc76c400067c2918b4132fede4198615cf`. Local bounds checks protect terminal and partial normalization groups in the same matcher. No kernel arithmetic or fusion eligibility is widened. | Upstream passes `test-topk-moe-lifetime.cpp` with actual dependency callbacks in all eight terminal/suffix cases, plus numerical top-k MoE and model-level checks. |
| `hip-qwen4exp-decode.patch` | Fuses the single-token Qwen4exp convolution, q/k normalization, gates, recurrent update and weighted norm on exact `gfx1151`. Folds HC gates into the existing norm/injection fusion. Uses upstream narrow normalization and retains F16 KV and the existing QSA policy, with explicit shape, consumer, lifetime and alias guards. | An upstream equivalent passes the positive and fallback operator cases, actual model activation, populated state restore, near-256K requests and older-model controls while retaining the measured decode benefit. Do not substitute a post-only HC fusion that displaces the larger prefill fusion. |
| `qwen4exp-mmq-scheduling.patch` | The private template instantiations live in `qwen4exp-mmq-prefetch.cu` and require F32 destinations. The performance subset derived from `halo-box/strix-llama.cpp` uses row-major traversal for the exact `gfx1151` 512-expert/10-used small-MoE geometry plus the Q8_0 prefetch path, combined with upstream #30022 stream-k/row-innermost behavior. No matrix precision, shadow-weight or residual downcast changes. | Removing it must keep the matched Qwen4Exp prefill comparison within the declared tolerance and pass the convolution rollback, numerical operator, state and populated-context checks. Do not replace it with a broader fork scheduling import. |
| `recurrent-moved-cell-snapshots.patch` | Relocates the rollback snapshot planes of an extra recurrent cell that `find_slot` moves with `s_copy_extra`, filled from `s_src()` before the ubatch writes its own snapshots, and keeps the cell's rollback bound. `rs_replay` and `n_rs == n_seqs` graphs are unchanged; the production Qwen4Exp 125B path is `rs_replay`. Ported from the `llama-cpp-rdna-boosts` upstream candidate (overdoingism's PR #261) with the newer base's `rs_max` zeroing removed. | The upstream pin either carries an equivalent relocation or the moved-cell case is re-derived: `test-llama-context` `moved_cell` plus `rollback`, `rollback_bound`, `replay` and `shared` pass on the generated snapshot and replay architectures, and the no-copy negative control diverges. Do not keep the patch merely because a moved rollback is refused safely. |
| `server-tool-hints.patch` | Set `prompt_hints` to false before server argument parsing. Preserve the last user message when a follow-up disables tools and keep explicit per-request opt-in. The CLI and other common-parameter users keep their upstream defaults. | Upstream preserves the reviewed user prefix by default on both direct and routed launches. Check explicit opt-in, cached tokens and ordered Flash-Next tool calls on matched normal images. Keep the separate Qwen4 35B smoke best effort. |
| `server-speculative-metrics.patch` | Local reporting-only change exposing the existing `n_draft_verif_steps` as `timings.draft_verif_steps`. The gateway records it as optional request metadata. This counts accounted rounds, not every verification attempt or replay. | Upstream exposes the equivalent explicit counter and the matching-source CPU serialization fixture passes. Do not estimate it from draft-token counts. |
| `dflash-mtmd-position-gap.patch` | Carries [PR 30220](https://github.com/ggml-org/llama.cpp/pull/30220) at `73647e8ade6fb4293d221c4b92aafb7e82976418`. Seeds missing DFlash draft-cache logical positions with zero target-feature rows after M-RoPE media bypasses draft injection. Target image encoding, target verification, model bytes, samplers and precision remain unchanged. | The selected upstream pin fills the equivalent draft-cache gaps and passes image decoding, unchanged/changed-media history, actual prefix reuse, natural text recovery, populated near-256K and relevant slot/rewind checks without draft-process errors. Requalify remaining cross-request/slot limitations; do not remove it merely because the earlier pinned-image skip or `pos_next()` change is present. |

The former k-pool prefix-retention, active-sequence pool-scoring and
recurrent-state-clear corrections are upstream at `e300919`; their local
patches and packaging were retired after the removal gates in the
[master refresh record](research/llama-cpp-master-refresh-2026-11-22.md)
passed. The old late host-source build group no longer exists; do not re-add
its tree-guard sequence without a new reviewed patch and its own ordering
review.

Requalify optimized Qwen4Exp activation after a matcher/source refresh using
the tracked [dispatch and physical-span protocol](../tools/llama-acceptance/trace.md).
Its preparation fails closed on a changed owning source or patched tree.
Retain actual worker dispatches, not merely matcher eligibility, and qualify
the narrowly reduced `qsa-host-span` control against observed physical spans.
Source markers, diagnostic timing and CPU fixtures cannot replace that
evidence or the [GPU poisoned-reset control](../tools/llama-acceptance/README.md#gpu-poisoned-reset-coverage).

### Source-update procedure

The [patch-refresh companion](llama-cpp-patch-maintenance.md) supplies the
guard inventory, scratch replay/rebase mechanics and validation routes for
this procedure. The ledger above remains authoritative for patch scope and
removal gates.

For an upstream source update:

1. Resolve and review a full llama.cpp commit and its license.
2. Inspect CMake option changes, server/CLI flags, offline behavior, automatic
   layer fitting, unified-memory controls, HIP/Vulkan device naming, and GGUF
   compatibility.
3. Review every downstream patch against the ledger above. Record its
   classification and evidence. Keep `git apply --check` fail-closed behavior
   for each retained or rebased patch.
4. Keep both `GGML_HIP` and `GGML_VULKAN` enabled,
   `gfx1150;gfx1151;gfx1200;gfx1201`, RPC disabled, examples/tests disabled,
   and `LLAMA_CONNECT` disabled. Keep both `LLAMA_BUILD_UI` and
   `LLAMA_USE_PREBUILT_UI` disabled unless a separately pinned UI supply
   chain is deliberately added.
5. Update the short commit and policy revision in the application image tag.
6. Build `llama-cpp` without cache and confirm the build makes no unpinned
   asset download.
7. Inspect `ldd` for all retained binaries and libraries, including
   `libggml-hip`, `libggml-vulkan`, and the Vulkan loader.
8. Verify that the final Python environment contains core, libraries, and
   exactly the four supported device wheels, but no devel or extra framework
   package. Confirm that the image retains exactly the intended binaries.
9. Run CPU `--version`, then real server/CLI and `llama-bench` acceptance with
   both backends on all supported hardware classes.

Also compare upstream router preset syntax and controlled arguments
(`--models-preset`, `--models-max`, offline mode, model aliases) with
`applications/llama-cpp/entrypoint.sh` and the catalog renderer. A syntax or
precedence change must fail closed in CPU router startup tests before the pin
moves.
For managed speculative presets, confirm `llama-server` and `llama-cli` still
expose `--spec-type`, `--spec-draft-n-max`, and `--model-draft`, and that the
router accepts the corresponding INI keys without changing their precedence.
Exercise both allowlisted strategies: embedded and separate-draft
`draft-mtp`, plus separate-draft `draft-dflash`. Re-run representative
generation with and without speculative decoding: regressions can affect
speed, memory, or committed output even when startup succeeds.
For presets with `context_override_architectures`, also confirm that
`--override-kv` remains valid in direct launches and router INI sections, that
`--fit off` retains its meaning, and that the target and draft architecture
keys have not changed.
For every preset, confirm that `llama-server` and `llama-cli` still expose
`--reasoning-preserve` and `--no-reasoning-preserve`, that router INI accepts
`reasoning-preserve = true` and `reasoning-preserve = false`, and that a
multi-turn exchange follows the intended reasoning-history policy. Do not
replace this with or infer support for the
separate model-native reasoning controls or their server compatibility bridge.
Inspect `llama-bench --help`, `--list-devices`, and JSON output as well.
Changes to option names, backend device names, result shape, or progress
streams require coordinated updates to
`internal/runtime/llama.go`, `internal/benchmark/`, its benchmark and comparison schema
versions, and tests.

### Managed templates and sampling

Only the templates allowlisted by `internal/catalog/` and
`applications/llama-cpp/entrypoint.sh` are current image inputs. Their files
live in `applications/llama-cpp/chat-templates/`; source/license provenance is
recorded in `THIRD_PARTY_NOTICES.md` and the
[historical template review](research/upgrade-history.md#earlier-extraction-provenance).
Retired Qwen3.6 and Muse templates have no current rebase requirement.

Compare the pinned base-model and selected GGUF templates independently of
tensor bytes before changing an override. Render every supported reasoning
level and off mode, ordinary and non-string history, and complete a multi-turn
tool exchange. Do not import community-template prompt policy as an incidental
compatibility fix. The catalog owns model-specific thinking/non-thinking sampler
tuples; the gateway fills missing values and preserves explicit overrides.
Recheck native parsing and actual generation settings, not only reports.
Client preferences do not change the omitted-reasoning HTTP fallback.

## Upgrade ordinary Python dependencies

Do not mix opportunistic dependency upgrades into an unrelated feature.

For each changed package:

- determine why it is present and which image imports it;
- read breaking changes and supported Python versions;
- retain an exact version;
- check wheel availability for the base architecture;
- review license metadata;
- rebuild from a clean resolver state;
- run `pip check`, import smoke tests, and the relevant application path.

A dependency needed by only one application belongs in that application's
requirements or constraints file.

## Upgrade Hugging Face tooling

There is one Hugging Face role: the dedicated content-tools image's `hf` CLI
performs all managed Hugging Face artifact downloads. No application image
links the Hub at runtime; managed presets read already installed content.

When changing the content-tools `huggingface-hub` pin, verify the exact command
shapes constructed by `internal/content/`:

```text
hf download REPOSITORY PATH --revision COMMIT --local-dir DIRECTORY
```

Confirm that the new CLI still supports:

- exact revisions;
- resumable local-directory downloads;
- `--max-workers`;
- `HF_TOKEN` inherited only when the host supplies it;
- `HF_HUB_DISABLE_TELEMETRY`.

Use a small public file at a pinned revision for an actual downloader smoke
test before trusting a multi-hundred-GiB installation. Include a nested
repository path so relative staging paths are verified.

For a direct llama.cpp run, keep its network policy intact and prove that it
loads local paths without contacting the Hub.

Model repository revisions, file metadata, and license changes are catalog
work, not Python dependency work. Follow
[content-catalog.md](content-catalog.md) for those upgrades.

## Update image tags

Default image tags are an internal cache boundary owned by
`internal/application/registry.go`, not a promise of versioned project releases.
Change the affected application or prerequisite identity after material base,
source, dependency, patch, entrypoint or bundled-helper changes. Keep managed
prerequisite defaults in `Containerfile` aligned with the registry.
A short `rN` suffix distinguishes packaging changes without moving upstream.
Add every new build-context input to the `.containerignore` allowlist.

Search for stale tags:

```bash
rg -n 'localhost/paracetamol:|rocm[0-9]|_COMMIT' .
```

Old locally built images are not removed automatically by a tag change.
Inspect with `podman images localhost/paracetamol` and remove obsolete images
only as an explicit housekeeping action.

Managed image archives are deliberately tied to these exact current tags.
Import an older backup with the matching Paracetamol source revision, or use
Podman directly for manual recovery. The current launcher does not silently
retag an obsolete archive as a newer build.

## Historical precision-preserving screen

### Precision-preserving ROCm follow-up (2026-11-03)

The [archived follow-up](research/upgrade-history.md#precision-preserving-rocm-follow-up-2026-11-03)
records routing hardening and the rejected isolated performance extractions.
Current protected behavior and removal gates are in the patch contracts above.
