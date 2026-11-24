# Gufo retirement

Dated 2026-11-24. Scope: retire the managed Gufo text engine, its direct and
gateway commands, its image targets, its catalog preset and its developer
recheck tool. This record is the restart baseline: it names the pins, the
evidence, the failures and the exact commits a future attempt should begin
from. It does not claim that Gufo is a bad engine — only that it did not carry
its own weight here.

## Why

- **Two content routes failed on the engine, not on the model choice.** The
  Huihui abliterated v2 MTP route stopped early on a frozen literal/tool case
  ([attribution](huihui-engine-attribution-2026-11-23.md)), and the OrcaRouter
  Q4_K_M target cannot load at all because Gufo's Flash-Next provider accepts no
  `Q5_0` expert tensors ([evaluation](orcarouter-qfn-evaluation-2026-11-24.md)).
  The same tuples run on llama.cpp.
- **It cost engine branching at every boundary** — catalog preset type,
  textmodel backend, gateway registry, lifecycle, residency, scheduler,
  sampling, request reporting, CLI, configuration, storage and ownership —
  while remaining explicit-only and never eligible for `auto/`.
- **Quality never justified a second engine.** Gufo's own advantage was MTP
  decode speed, but speed alone has never promoted a route here, and the
  matched quality screens did not pass.
- **The project is pre-release** and prefers one coherent design over dormant
  code paths. Retiring removes maintenance drag instead of hiding it behind a
  flag that still needs tests and review.

## What was removed

- `applications/gufo/` — entrypoint and the GPU-only CMake patch.
- The Containerfile `gufo-sdk`, `gufo-builder` and `gufo` stages, the
  `GUFO_SOURCE_COMMIT` pin, the image labels and the `.containerignore`
  allowlist entries.
- `internal/runtime/gufo.go`, `internal/cli/commands_gufo.go`, the Gufo
  application and build unit, the Gufo recipe, the `gufo_presets` catalog map,
  the `gufo` bundle, the shared-Q8_0 MTP artifact, and every `gufo` branch in
  the catalog, textmodel, gateway, config, storage, ownership, image archive
  and CLI code.
- Cross-engine machinery that only existed for two engines: the `Foreign`
  model index and the `engine_not_selected` 409 restart hint, Gufo residency
  probing, Gufo slot defaults and warnings, `-a gufo`, and the Gufo engine
  exclusion tests.
- `tools/gufo-recheck/` — the opt-in image/probe harness.
- `make gufo-recheck` and its Makefile assets.

Downloaded Gufo-related files under the data root were **not** deleted. The
Unsloth Flash-Next shards and projector are shared with llama.cpp and remain
installed; only the catalog stops offering the MTP head. A locally built
`paracetamol:gufo-*` image, if present, is no longer referenced by the product
and can be removed by the operator.

## Restore map

The complete integration is in git history. A future attempt should start from
these commits rather than reconstructing the design:

| Commit | Content |
| --- | --- |
| `7766403` | tracked source-built Gufo image (v0.35.0, GPU-only patch, gfx1151 only) |
| `9800012` | direct opt-in Gufo application, catalog preset, runtime, ownership, managed sampling |
| `1c3dede` | textmodel Gufo backend |
| `085978f` | gateway Gufo inventory, MTP verification, foreign index |
| `7c7209a` | Gufo lifecycle, ownership, residency, cross-engine preflight |
| `f592581` | explicit `-a gufo`, `engine_not_selected`, one-session default, image `-r2` |
| `0a54379` | gateway acceptance record (frozen 32K/131K/247K cells, six coding seeds) |
| `6570344` | removal of the Huihui Gufo route after its MTP-only failure |

Useful command:

```sh
git show 9800012:applications/gufo/entrypoint.sh
git show 7766403:applications/gufo/gufo-gpu-only.patch
git show 9800012:catalog/catalog.json | grep -A30 gufo_presets
```

The image recipe was the Containerfile section deleted here; the pin, build
options and labels are visible in `git show 7766403:Containerfile`.

## Accepted evidence

- Engine: `gufo-org/gufo` v0.35.0, commit
  `0260e1162f8713caee4d3f4ff77e017de7165f9c`, MIT, built from source for
  `gfx1151` only. Final image
  `gufo-ubuntu26.04-rocm10.1-0260e11-r2`, digest
  `61382562d1969576a05a9b5c987b17201eb266be5ffe9582cf2994b30e436661`.
- Long-context behavior: [Gufo QFN long-context acceptance](gufo-qfn-long-acceptance-2026-11-23.md)
  and [gateway integration](gufo-gateway-integration-2026-11-23.md) recorded
  frozen 32K/131K/247K cells and six passing coding seeds on the Unsloth
  tuple.
- MTP recheck: [maintained Gufo MTP recheck](gufo-mtp-recheck-2026-11-23.md).
- Engine attribution: [Huihui engine attribution](huihui-engine-attribution-2026-11-23.md).
- Optimization work: [Gufo source extraction and engine recheck](qwen3.8-flash-next-gufo-optimization-screen.md)
  and [Gufo-laguna prefill evaluation](gufo-laguna-prefill-evaluation-2026-11-23.md).

Fail-fast screens before retirement, with `tools/engine-smoke`: Unsloth Gufo
MTP passed in 47.9 s with verified draft counters (1227 drafted, 954 accepted
across seven request reports). Gufo therefore did expose the counters the
screen needs.

## Failures to remember

- **Q5_0 expert tensors are unsupported.** `ProbeFlashNextGguf` accepts only
  `Q4_K`, `Q5_K`, `Q6_K`, `Q5_1`, `Q8_0`; OrcaRouter's Q4_K_M uses `Q5_0` for
  24 `ffn_down_exps` tensors. Gufo then reports `No text provider found for
  model architecture`, which is misleading because the architecture metadata
  is identical. Check quant formats before blaming a draft.
- **One model per backend process.** Gufo loads one target with one MTP
  sidecar; the gateway had to expose exactly one preset, and a second preset
  needed a lifecycle change. The catalog preset cut did not by itself make a
  second model servable.
- **The MTP route failed a frozen literal/tool screen** on the Huihui repack
  while llama.cpp passed the same audit. Do not attribute a modified repack's
  failure to the engine without that matched screen.
- **Full 262144 context needs about 9.5 GiB of device state per session**, so
  the gateway defaulted to one session. Loading a second session at that
  context could fail.
- **Managed sampling was mandatory.** Gufo's own defaults failed a frozen
  literal/tool case; the gateway had to inject the reviewed thinking policy.

## What a retry needs

1. A content tuple whose expert tensors are in the accepted format set
   (`Q4_K`/`Q5_K`/`Q6_K`/`Q5_1`/`Q8_0`), verified with the probe rather than the
   publisher's description.
2. A matched quality gate, not a speed comparison: the frozen literal/tool
   cells plus the coding seeds on both engines, first attempts only.
3. A decision about scope before wiring the gateway: one preset per process is
   the current lifecycle contract; a second preset needs either a selection
   flag or a per-model backend lifecycle.
4. Evidence through `tools/engine-smoke` and the gateway request report; both
   exist today and work for any single-engine llama.cpp inventory.
