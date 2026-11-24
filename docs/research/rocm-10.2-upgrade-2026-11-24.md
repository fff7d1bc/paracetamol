# ROCm 10.2.0 upgrade

Dated 2026-11-24. Scope: move the shared ROCm tuple from 10.1.0 to 10.2.0 and
accept the rebuilt `gfx1151` image. This is a runtime change, not a llama.cpp
source update: the llama.cpp commit and the fifteen-file patch stack are
unchanged. Cross-architecture acceptance remains deferred.

## Tuple

| Item | Previous | Current |
| --- | --- | --- |
| `ROCM_VERSION` | 10.1.0 | **10.2.0** |
| `ROCM_PACKAGE_INDEX` | `https://stable.repo.amd.com/rocm/whl-next/` | unchanged |
| Device extras | `gfx1150`, `gfx1151`, `gfx1200`, `gfx1201` | unchanged |
| Runtime image | `runtime-ubuntu26.04-rocm10.1-r6` | `runtime-ubuntu26.04-rocm10.2-r1` |
| llama.cpp image | `llama-cpp-ubuntu26.04-rocm10.1-e300919-r80` | `llama-cpp-ubuntu26.04-rocm10.2-e300919-r81` |
| llama.cpp source | `e300919cc704ddde3a8a8346a8714f57eeeee71b` | unchanged |

Image IDs:

- runtime: `dd4e75b0352b96ab4896b796042cb7f26710d2be4c97b626ba5b52e96034297b`
- llama.cpp: `a79751f1be37d1184bad057bed946a44ad977a51a56d482441883b5457b8b4a4`

The 10.2.0 wheel set keeps the aggregate extras (`libraries`, `devel`,
`device-gfx*`) and the `rocm-sdk` layout used by the builder, so the images
needed only the version and tag changes. Installed runtime packages report
`rocm`, `rocm-sdk-core` and `rocm-sdk-libraries` at 10.2.0; the SDK stage
installs `rocm-sdk-devel==10.2.0` and passes `pip check`.

## Build

Both affected targets were rebuilt without cache:

```text
./paracetamol build runtime --no-cache      built runtime   rocm10.2-r1
./paracetamol build llama-cpp --no-cache    built llama-cpp rocm10.2-r81
```

The llama.cpp build completed all 751 ninja steps, including the HIP template
instances and the local Qwen4exp/QSA/DFlash kernel patches, with no patch
rebasing. Image labels report `rocm.version=10.2.0` and
`gpu.targets=gfx1150,gfx1151,gfx1200,gfx1201`.

## Acceptance on `gfx1151` (Strix Halo)

Host: kernel 7.2.15, Podman 6.1.3 rootless, `/dev/dri/renderD128`, profile
`strix-halo`, 112 GiB TTM/GTT.

- GPU offload smoke: Qwen3 0.6B Q8_0 CLI generation, 697 prompt t/s and
  194.5 generation t/s. This proves device execution, not model quality.
- `tools/engine-smoke` on the regular Flash-Next DFlash2 tuple: **PASS** in
  about 78 s; retrieval, literal, tool round trip, SSE and the sandboxed Go
  case passed; speculation verified with 1233 drafted / 952 accepted tokens
  across seven request reports.
- `./paracetamol acceptance`: **pass**, schema
  `paracetamol.hardware-acceptance.v4`, cases `host-gpu` and `llama-cpp`,
  bound to image `a79751f1be37`. Checkpoint kept below `build/`.

## Deferred and not claimed

- `gfx1150` (Strix Point), `gfx1200` and `gfx1201` were not exercised on this
  host. A ROCm runtime change needs the automated acceptance smoke on each
  class; those rows stay `BLOCKED/deferred`, so this record claims only
  `gfx1151`.
- Vulkan was not rebuilt or rerun. The change is HIP-side, but a backend claim
  still needs its own evidence.
- The 71-case `tools/llama-acceptance` campaign and the matched performance
  matrix were not run. Source, sampling policy, patch stack and model pins are
  identical, so this is a runtime swap; it still does not establish long-context
  numerics or throughput parity beyond the bounded screen above.
- No cross-architecture or performance comparison against 10.1 is implied.

## Rollback

The 10.1 images remain locally tagged (`runtime-ubuntu26.04-rocm10.1-r6`,
`llama-cpp-ubuntu26.04-rocm10.1-e300919-r80`). Revert the four pin/tag edits in
`Containerfile` and `internal/application/registry.go` to restore the previous
tuple; no content or state migration is involved.

## Files changed

- `Containerfile`: `ROCM_VERSION`, default runtime image tag.
- `internal/application/registry.go`: runtime and llama.cpp image tags.
- Acceptance fixtures and trace documentation: pinned version references.
- `docs/hardware-acceptance.md`, `docs/research/README.md`: current pointer.
