# Third-party notices

Paracetamol's own source code is licensed under BSD-3-Clause. A locally built
container and content downloaded by `paracetamol content install` contain
independent third-party components under their own licenses.

Paracetamol does not distribute model weights or a prebuilt Paracetamol image.
Model artifacts are downloaded directly from the repositories and immutable
revisions recorded in `catalog/catalog.json`.

## Developer-only experiments

The optional `tools/gufo-recheck/` recipe builds
[Gufo](https://github.com/gufo-org/gufo) from its reviewed immutable source
pin. That revision is MIT-licensed, and the recipe retains its license at
`/usr/local/share/licenses/gufo/LICENSE` in the locally built experimental
image. Gufo is not linked into the host controller or registered as a managed
application. The kit distributes neither an image nor model weights.

## Direct components

- The host gateway uses `modernc.org/sqlite` v1.61.1, under BSD-3-Clause,
  for local usage statistics. It embeds SQLite 3.54.1, which is public domain,
  without depending on system SQLite or CGO. Module versions and checksums
  are pinned in `go.mod` and `go.sum`. The driver license and its full upstream
  third-party notices are retained in `licenses/modernc-sqlite/`. That upstream
  notice distinguishes linked components from test and build-tool dependencies.
  Paracetamol does not import the optional vector-search or VFS extensions.
- ComfyUI is pinned to an exact source revision and is licensed under
  GPL-3.0. Its source and license are present at `/opt/ComfyUI` in the locally
  built image.
- ComfyUI Manager 4.2.2 is installed from the exact requirement declared by
  the pinned ComfyUI source and is licensed under GPL-3.0. It is disabled
  unless the user passes ComfyUI's `--enable-manager` flag.
- ComfyUI workflow templates are licensed under MIT. Derived installed
  workflows carry their source, modification status, and license notice in
  `extra.paracetamol`. Managed benchmark graphs are mechanically exported from
  those same rendered templates.
- ComfyUI-GGUF is pinned to an exact source revision and licensed under
  Apache-2.0. Its source and license remain in the locally built image under
  `/opt/paracetamol/custom_nodes/ComfyUI-GGUF`. The pinned `gguf` package
  declares MIT and `protobuf` declares BSD-3-Clause.
- rgthree-comfy is pinned to an exact source revision and licensed under MIT.
  Its source remains in the locally built image under
  `/opt/paracetamol/custom_nodes/rgthree-comfy`, with its license copied to
  `/usr/share/licenses/paracetamol/rgthree-comfy`.
- llama.cpp is built from the MIT-licensed `ggml-org/llama.cpp` repository at
  commit `e300919cc704ddde3a8a8346a8714f57eeeee71b`. The license is installed
  at `/usr/local/share/licenses/paracetamol/llama-cpp/LICENSE`. Paracetamol builds
  the server, CLI, and benchmark binaries locally. RPC, remote UI assets and
  optional prebuilt llama-connect helper downloads are disabled. It applies
  the narrowly scoped host-buffer correction from
  upstream PR 25863 at commit
  `ce82541acbaf5c532c0727d6ccb6de2b0b0c948d` to avoid unsafe direct
  `ROCm_Host` computation on integrated HIP devices while preserving pinned
  host allocation.
  The router disconnect correction is included upstream through PR 29707 at
  `4e201388c319fc9f747fbe6a666793e2dc2a6d8e`. It closes the child connection
  when the proxy request ends and bounds the response queue's wait across
  unrelated wakeups. No separate router source patch is applied.
  The quantized on-device KV-state copy correction is included upstream at
  `e56f006ed6b416ae8b7ccb5243b204743f09df1e`, also under MIT.
  It counts tensor elements rather than quantization blocks when copying
  saved sequence state. No separate state-copy patch is applied. Managed
  presets still use F16 KV.
  A temporary local HIP-only MMQ compatibility patch preserves the auxiliary
  activation-sum calculation preceding upstream PR 31247 at
  `8fc0376721e9662d498a5706d7ee8e7574ce99f4`. The scalar quantizer and non-HIP
  paths retain the upstream correction. This is a downstream compatibility
  workaround, not a claim that the upstream correction is incorrect.
  A local server-only reporting patch exposes the existing speculative
  verification-round counter in completion timings. It does not change
  inference, sampling, counters or arithmetic.
  The DFlash multimodal logical-position gap correction comes from upstream
  PR 30220 at `73647e8ade6fb4293d221c4b92aafb7e82976418`, also under MIT.
  It fills missing draft-cache positions with zero target-feature rows before
  ordinary text injection resumes. It does not replace image encoding or the
  target verifier. The proposal remains unmerged upstream; its provenance and
  removal gate are recorded in `docs/upgrading.md`. Only two comment lines are
  qualified locally to avoid an unbounded output-correctness guarantee; its
  executable code and the global cache-consecutivity guards are unchanged.
  The top-k MoE allocation-lifetime endpoint correction derives from the
  MIT-licensed Strix fork commit `f6ade7dc76c400067c2918b4132fede4198615cf`.
  Local bounds checks also protect terminal and partial normalization groups.
  A local gfx1151 correction reinstantiates each HIP executable graph chunk
  after a changed capture, while retaining ordinary unchanged graph replay.
  Upstream now owns the chunk-vector compatibility correction in the
  legacy-pool diagnostic. That obsolete downstream hunk is removed.
  The HIP build also carries the tiled F32 gated-delta-net prefill kernel
  from Piotr Wilkin's MIT-licensed llama.cpp fork at commit
  `964c6f2f0b66008243883298f3f535bc99f5998c`. Paracetamol restricts its dispatch
  to the accepted Strix Halo shape, removes diagnostic logging, and adds
  numerical operator regression cases.
  The explicit Qwen4exp embedding reader derives from llama.cpp PR 28136
  at `c6a9e5c9ae6d6a551217f75c9a04b2e8b1aa62dd`, also under MIT.
  Paracetamol omits its Gemma4 hooks and rejects an unavailable explicit reader
  instead of falling back to mmap. A separate local startup option lets one
  model process opt out of inherited CUDA/HIP managed allocation without
  changing the router parent's policy.
  The gfx1151 selected-key Qwen4exp attention kernels are adapted from the
  MIT-licensed `halo-box/strix-llama.cpp` snapshot
  `7a9196dad8b13b70fb3420886aadaf98fc09b849`. Paracetamol narrows their
  dispatch to the accepted F16 shape and leaves other models on the existing
  attention path.
  Local canonical sorting and deduplication keep selected-key attention
  independent of upstream top-k output order. A smaller local graph patch
  intersects those IDs with upstream's causal mask, reusing upstream pooled
  keys and visibility filtering. It replaces the former private prefix,
  derived-key-cache and selection machinery. The separate generic QSA gather
  patch is retired in favor of the backend attention paths.
  The scoped Q8 matvec prefetch and small MoE tiles remain in the pipeline
  extraction. They use existing upstream quantized kernels rather than the
  fork's global tile table changes. Dispatch stays limited to reviewed
  Qwen4exp graphs on exact `gfx1151`. The fork's BF16 shadow weights,
  residual downcasts, and physical-cell pooled-key cache are not included.
  The pipeline extraction adapts the same snapshot's direct convolutions,
  grouped Q8 decode launches, compact expert routing, vectorized reduction,
  narrow normalization and register-prefetched Q8 matrix tiles. Its combined
  hyper-connection normalization targets upstream's HC operation and retains
  its F32 reduction order. The fused injection uses an ordinary parallel F32
  dot product and preserves the public residual labels used by control vectors
  and imatrix. This patch does not include the separate BF16 or
  F16 matrix experiments, shadow weights or reduced-precision residuals.
  The compact routing helper's invalid-expert bounds checks derive from
  Strix fork PR 227 at `575da5169e2fe0c587cbdced32f41174a7316ff2`, under MIT.
  Valid expert IDs keep the original routing and arithmetic.
  The single-token Qwen4exp GDN decode fusion derives from Strix fork
  PR 106 at `9fbe5308fabbc79a53ddee5eadfad74ae0e4710e`, under MIT.
  Paracetamol retains the pinned upstream eight-lane F32 recurrent reduction
  and adds scoped graph, lifetime and alias checks with fallback tests.
  HC gate folding derives from llama.cpp PR 30602 at
  `681ae40b5688343dd1a2c6c44b903ba8d5e5ac68`, also under MIT. It is adapted
  to preserve the existing combined normalization and injection path.
- Gufo is built from the MIT-licensed `gufo-org/gufo` repository at v0.35.0,
  commit `0260e1162f8713caee4d3f4ff77e017de7165f9c`. Its license is installed
  at `/usr/local/share/licenses/gufo/LICENSE`. The engine and HIP kernels are
  compiled from source. The image is GPU-only and applies a local Paracetamol
  CMake option patch, under BSD-3-Clause, that guards the XRT lookup and the
  `gufo_npu_xrt` module and configures them off; no XRT, NPU driver, prebuilt
  binary or package is included. The image is built for `gfx1151` only and its
  entrypoint rejects every other architecture.
- PyTorch is BSD-3-Clause. ROCm components have component-specific licenses
  supplied with AMD's packages. Python packages retain the license metadata
  installed with their distributions.
- Qwen Image, Qwen Image Edit, and the selected lightx2v acceleration LoRAs
  declare Apache-2.0 at the pinned Hugging Face revisions in the catalog.
- The managed Qwen3 0.6B Q8_0 GGUF is downloaded directly from Qwen's pinned
  official Hugging Face revision and declares Apache-2.0. The llama.cpp image
  includes Qwen's Apache-2.0 chat template from base-model revision
  `7e4ae267688d671ddfca3122e4528ee980cf3234` so the older unchanged GGUF
  receives the later content-type and tool-response hardening.
- The managed Qwen3.8 27B Dynamic Q8_K_XL and Q4_K_XL GGUFs are downloaded
  from full pinned Unsloth revisions whose model cards declare Apache-2.0.
  Paracetamol records each file's exact size and SHA-256 and does not
  redistribute the weights.
  The llama.cpp image includes an Apache-2.0 adaptation of Qwen's chat template
  from base-model revision
  `1d4bf0f2ff6012fd82039f2fa52739d0dd7c60c0`; it changes the omitted-effort
  fallback from native xhigh to native medium.
- Huihui Qwen3.8 27B abliterated UD-Q8_K_XL is downloaded from
  `huihui-ai/Huihui-Qwen3.8-27B-abliterated-GGUF` at
  `1c69098e9c32db6dc06fc48f1d6cc75ad07da89e`. That repository's pinned
  model card declares Apache-2.0 and identifies Unsloth's UD conversion as
  its source, separately from Swift and other series in the same repository.
  Its modified weights have a separate size/hash identity and reuse the
  managed dense Qwen3.8 template. Paracetamol does not redistribute weights
  or claim that abliteration preserves the original model's quality.
- Qwen3.8 Flash-Next 125B-A6B Dynamic Q4_K_XL is downloaded in four shards
  from one full pinned Unsloth revision.
  That repository declares the Qwen
  Community License in metadata but does not contain the referenced license
  text at the pinned revision. Paracetamol therefore records the conversion
  as `NOASSERTION`, preserves the official Qwen source-model license as
  lineage only, and requires explicit acknowledgment before downloading it.
  The managed Qwen3.8 template also matches Qwen3.8 Flash-Next revision
  `de4b8e4d43b917e7706784d8bb445c9af86a3540` before Paracetamol's common
  medium-default adaptation.
- Huihui Qwen3.8 Flash-Next abliterated v2 uses the four Unsloth-derived
  UD-Q4_K_XL shards from `huihui-ai/Huihui-Qwen3.8-Flash-Next-abliterated-v2-GGUF`
  at `43b4c1a8871afcc27e37bf996a431528b3d957e5`. Its model card explicitly
  distinguishes these from the separate Swift-derived files. The card names
  the Qwen Community License but its linked LICENSE file is absent, so the
  modified conversion remains `NOASSERTION` with an explicit acknowledgment
  gate. The official Qwen license is recorded as lineage only. Every shard
  has its own size and SHA-256 pin. Paracetamol does not redistribute the
  weights, and uses its existing Qwen3.8 template without modification.
- Each Flash-Next publisher also supplies its matching BF16 vision projector
  at the same pinned revision as its target. Plain and DFlash2 sibling bundles
  share that publisher's one projector file. Both converted projectors retain
  `NOASSERTION`, immutable source/hash pins and explicit license-risk
  acknowledgment. Their upstream Qwen license links are lineage, not a claim
  that the conversion's terms have been verified.
- OrcaRouter Qwen3.8 Flash-Next Uncensored Q4_K_M is downloaded in three shards,
  with its F16 projector and its dedicated MTP draft, from
  `orcarouter/Qwen3.8-Flash-Next-Uncensored-GGUF` at
  `98eb3357afd966c25cadd082c7f830eafde7aa52`. The repository is gated (`auto`),
  so an authorized Hugging Face token is required before download. Its model
  card declares Apache-2.0 but the pinned revision contains no license text,
  while the base model is distributed under the Qwen Community License;
  Paracetamol therefore records every file as `NOASSERTION` with the official
  Qwen license as lineage only and requires explicit license-risk
  acknowledgment. The publisher MTP draft and the Gufo route are not
  catalogued because the pinned conversion uses `Q5_0` expert tensors that the
  managed Gufo engine refuses to load. The weights are an abliterated
  (refusal-removed) build:
  Paracetamol makes no safety, quality or upstream-endorsement claim, does not
  redistribute the weights, and pins each file's exact size and SHA-256.
  The managed Qwen3.8 template applies unchanged.
- The Flash-Next DFlash2 presets share Inco AI's Q8_0 draft from
  `incoai/Qwen3.8-Flash-Next-DFlash2-GGUF` at
  `4f5a39be8f0a9e9a573ac9824251830a8f4096d9`. Its own pinned model card
  declares Apache-2.0 and identifies
  `incoai/Qwen3.8-Flash-Next-DFlash2` as the source checkpoint. This license
  does not change the separate terms or unresolved conversion-license gates
  of either target. Paracetamol pins the draft's exact size and SHA-256,
  downloads it separately, and does not redistribute the weights.
- The managed Gemma 4 31B IT Q8_0 target and matching Q8_0 MTP draft are
  downloaded together from one full pinned llama.cpp project revision. The
  repository declares Apache-2.0. Paracetamol records both files' exact sizes
  and SHA-256 hashes and does not redistribute them.
- lightx2v's Wan 2.2 Lightning LoRAs declare Apache-2.0. The Comfy-Org
  FP8/FP16 repack used by optional ComfyUI Wan bundles does not currently
  declare a license. Paracetamol records it as `NOASSERTION`, retains its
  Wan-AI upstream lineage, does not redistribute it, and requires explicit
  risk acknowledgment before downloading it.
- LTX-2 artifacts from Lightricks use the LTX-2 Community License. The selected
  Gemma-derived text encoder is also subject to the Gemma terms; the Comfy
  conversion declares no license and is recorded as `NOASSERTION`.
- HunyuanVideo 1.5 uses Tencent's HunyuanVideo 1.5 Community License, which
  defines territorial and use restrictions. The selected Comfy conversion
  declares no license and is recorded as `NOASSERTION`.
- Krea 2 Turbo is downloaded from Comfy-Org's exact hosted revision under the
  KREA 2 Community License Agreement. Paracetamol presents the pinned agreement
  URL and requires explicit acceptance before downloading it.

The catalog is the authoritative per-artifact provenance record, including
repository, revision, path, size, SHA-256, license status, and upstream
lineage.

AMD ROCm™ is a trademark of Advanced Micro Devices, Inc. Paracetamol is an
independent project and is not affiliated with or endorsed by AMD.
