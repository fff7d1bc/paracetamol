# ComfyUI retirement

Dated 2026-11-24. Scope: retire the ComfyUI application, its ROCm/PyTorch base
image, every image-generation model, workflow, benchmark and license agreement
it owned, its workflow renderers, benchmark suites, probes and acceptance
cases. This record is the restart baseline: it names pins, image identities,
what survives, why the removal happened and what a future attempt must
reinstate. It is not a judgement on ComfyUI itself.

## Why

- The application was not used for months. Maintaining it still cost the
  majority of the repository: 36 of 47 bundles, 49 content artifacts, 28
  curated workflows, 28 benchmark definitions, four license agreements, a
  PyTorch base image, workflow renderers, benchmark suites with visual review,
  Civitai import, three developer probes and a large part of CI, docs and
  acceptance.
- With the engine consolidation, llama.cpp is the only text application. One
  application means one image family, one content target and one acceptance
  path; the PyTorch base existed only to serve ComfyUI.
- Research records, license provenance and measured results stay in
  `docs/research/`. Nothing is rewritten by this retirement.

## What was removed

- `applications/comfyui/` (entrypoint, constraints, model-path overlay,
  Manager patch) and `containers/python_base/`, `containers/common/`.
- The Containerfile `rocm-base` and `comfyui` stages, the `ROCM_BASE_IMAGE` and
  `TORCH_VERSION`/`TORCHVISION_VERSION`/`TORCHAUDIO_VERSION` arguments, and
  every ComfyUI image label.
- `internal/runtime/web.go` and the PyTorch diagnostic/CPU-isolation probes.
- The `ComfyUI` application, `BuildComfyUI` and `BuildPyTorchBase` units.
- Catalog `agreements`, `workflows` and `benchmarks` sections; 36 bundles,
  49 artifacts and their destinations; the Qwen/Wan/LTX/Hunyuan/Krea selector
  groups. The catalog now holds 21 artifacts, 11 llama bundles, 2 sampling
  policies and 12 llama presets.
- Workflow installation and renderers, `content workflows`, `--force-workflow`,
  `--accept-license`, the families view, `benchmark comfyui run|suite`,
  `benchmark report`, visual acceptance review, and Civitai import/probe paths.
- `tools/workflow-probe`, `tools/archive-probe`, `tools/civitai-probe`.
- The Civitai source provider and bounded ZIP archive-member/archive-collection
  transport, including `containers/content_tools/download.py` and
  `CIVITAI_TOKEN`. Content is now direct Hugging Face files only. The
  content-tools image revision advanced to
  `content-ubuntu26.04-huggingface2.4-r5`; rebuild it before the next download.
- ComfyUI and PyTorch entries in third-party notices, guides, architecture,
  acceptance and upgrade documentation.

## What survives

- llama.cpp application, gateway, content-tools downloader, all llama content
  and presets, llama throughput/speculative benchmarks, `engine-smoke`,
  `llama-acceptance`.
- Downloaded ComfyUI models and workflows under the data directory, existing
  verification receipts, locally built images and any user outputs. Paracetamol
  never deletes them; the catalog simply stops offering them.
- All historical research and acceptance records.

## Baseline for a retry

Full integration is preserved at commit `3f65d78` (the last commit before this
retirement). Recover any file with `git show 3f65d78:<path>`.

Last pinned tuple:

| Component | Pin |
| --- | --- |
| ComfyUI | 0.28.0, commit `700821e1364eaab0e8f21c538a2131719fec57bf` |
| ComfyUI-GGUF | commit `6ea2651e7df66d7585f6ffee804b20e92fb38b8a` |
| rgthree-comfy | commit `6b76ee6f2c5a007710b5a16f97c94330d6ecc871` |
| ComfyUI Manager | installed from the pinned ComfyUI `manager_requirements.txt`, then patched by `applications/comfyui/patch_manager.py` |
| PyTorch tuple | torch 2.14.0+rocm10.1, torchvision 0.29.0a0, torchaudio 2.11.0.3, ROCm 10.1.0 |
| ROCm/PyTorch base image | `base-ubuntu26.04-rocm10.1-torch2.14-r10` |
| ComfyUI image | `comfyui-ubuntu26.04-rocm10.1-0.28.0-r16` |
| Python bootstrap pins | `containers/python_base/requirements.txt`: pip 26.2, setuptools 81.0.0, wheel 0.47.0 |

Useful anchors:

- `ad9a3f0` — repository initial import with the ComfyUI and rgthree pins.
- `60d5f29` — shared Python bootstrap tooling, `r16`/`torch2.14-r10` image tags.
- `eb25869` — current Ubuntu/ROCm/PyTorch tuple.
- `git show 3f65d78:catalog/catalog.json` — the complete 47-bundle catalog.
- `git show 3f65d78:internal/cli/commands_acceptance.go` — the visual acceptance
  suite and PyTorch device-isolation probe.

## Requirements for a retry

1. Recreate the two-stage image chain: `rocm-runtime → rocm-base (torch) →
   comfyui`. The manager patch, model-path overlay and constraints file must
   come back with it; they are not optional packaging details.
2. Re-import the model catalog with exact revisions, sizes, SHA-256 and the
   four license agreements (LTX-2, Tencent HunyuanVideo 1.5, KREA 2, Gemma
   terms). Missing agreement metadata means `NOASSERTION` and an explicit risk
   gate, not an inferred license.
3. Restore the curated workflows only from pinned licensed sources, with
   source, rendered hash and license provenance, and the fail-closed renderer
   contract from `docs/extending.md` at `3f65d78`.
4. Reinstate a matched acceptance path: GPU/CPU isolation, and at least one
   image and one video workload on each target class claimed. Containerised
   PyTorch diagnostic output is evidence only when it runs the pinned tuple.
5. Reintroduce benchmark suites and visual review deliberately. They are
   user-facing evidence, not incidental tooling; see
   [testing and release](../testing-and-release.md) at `3f65d78`.
6. Decide where the application fits before adding a second concurrent
   workload path. The control plane, storage partitions, ownership labels and
   client-config export were all simplified to one text application.

## Verification of this retirement

- Host: llama.cpp gateway lists 11 models; `engine-smoke` passes on the
  Flash-Next DFlash2 tuple (77 s, speculation 1233 drafted / 952 accepted).
- `content install all --dry-run`, `content status`, `content list`,
  `acceptance --dry-run`, `doctor`, `benchmark --help` all exercised on the
  remaining surface.
- Tier 1 checks, the static build, the catalog JSON and the container-recipe
  shell syntax pass. No container image was rebuilt; the two removed stages
  cannot affect the remaining build DAG.
