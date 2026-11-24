# Applications

[Documentation index](../README.md)

Every application follows the same basic path:

```text
build  ->  content install  ->  run
```

Use the [README quick start](../../README.md#quick-start) when you just want one
working setup. This page is for choosing between the applications and
understanding the bits that differ once they are running.
Network examples use the documentation address `192.0.2.10` and hostname
`gateway.example`; substitute your server's real address.

For a shorter walkthrough made of copyable commands, use the built-in guide:

```bash
./paracetamol guide
./paracetamol guide comfyui
./paracetamol guide llama-cpp
```

## ComfyUI

ComfyUI is the flexible option. Use it for graph workflows, the broadest
Paracetamol model selection, and imported models or workflows.

Prepare and run the default image-generation recipe:

```bash
./paracetamol build comfyui
./paracetamol build content-tools
./paracetamol content install comfyui image
./paracetamol run comfyui
```

The image includes pinned ComfyUI-GGUF, rgthree-comfy, and the exact Manager
version required by the pinned ComfyUI source. These copies move with the
locally built image, so a routine Paracetamol update does not depend on a custom
node updating itself at startup. Enable Manager through ComfyUI's upstream
flag after the argument separator:

```bash
./paracetamol run comfyui -- --enable-manager
./paracetamol run comfyui \
  --listen 192.0.2.10 \
  -- --enable-manager
```

Arguments before `--` belong to Paracetamol; arguments after it are passed to
ComfyUI. Paracetamol rejects forwarded versions of options it owns, including
listen addresses, ports, data directories, and `--cpu`.

The image remains read-only. Manager stores custom-node source under
`apps/comfyui/custom_nodes/` and installs its Python dependencies into the
separate persistent environment at `apps/comfyui/custom-node-python/`. That
environment can override an image package for ComfyUI runs, but cannot modify
the pinned environment inside the image. Custom nodes still execute arbitrary
third-party code, so review what Manager proposes before installing it.

A persistent custom node with the same directory name as a bundled node takes
precedence. The startup summary reports it under `persistent overrides`.
This keeps an existing Manager-installed copy usable and avoids loading two
copies of the same node. Remove or relocate that persistent directory when
you want the image-pinned copy to take over again.

Manager decides whether installation is safe from the host address Paracetamol
publishes, rather than ComfyUI's unavoidable wildcard bind inside the private
container network. Registered custom-node installation is available when the
host publication is loopback. A non-loopback listener can run already
installed nodes, but Manager keeps software installation disabled because
Paracetamol does not add authentication to ComfyUI.

For remote administration, keep the default loopback publication and carry it
through SSH:

```bash
# On the GPU host:
./paracetamol run comfyui -- --enable-manager

# On the workstation where the browser runs:
ssh -N -L 8188:127.0.0.1:8188 gateway.example
```

Then open `http://127.0.0.1:8188`. Stop ComfyUI before switching between this
loopback administration run and a deliberately exposed non-loopback run.

Other ComfyUI options can be forwarded in the same way:

```bash
./paracetamol run comfyui --profile rdna4 -- --lowvram
./paracetamol run comfyui --disable-bundled-extensions
```

`--disable-bundled-extensions` disables both ComfyUI-GGUF and rgthree-comfy.
It does not disable nodes installed persistently through Manager.

To expose two cards to one ComfyUI process, select both explicitly:

```bash
./paracetamol run comfyui \
  --render-node /dev/dri/renderD128 \
  --render-node /dev/dri/renderD129
```

Simply exposing both cards does not change an existing graph. Use ComfyUI's
built-in nodes under `Advanced > multigpu` to make the graph place work:

- `Select Model Device`, `Select CLIP Device`, and `Select VAE Device` put
  those components on chosen cards. Splitting components this way is the
  useful option when the complete workflow is too large for one card.
- `MultiGPU CFG Split` distributes CFG work across cards. Add it after LoRA
  loaders and other model-changing nodes so every worker sees the final model.
  It clones the model to each selected card, so it is a throughput tool rather
  than pooled VRAM for one oversized diffusion model.

Use only cards with the same supported architecture in one process. Paracetamol
checks that condition at startup.

See [Content](content.md#comfyui-content) for curated and imported workflows,
model families, and exact bundle installation.

## llama.cpp

Use llama.cpp for local text models, an OpenAI-compatible API, or an
interactive terminal session. The regular and Huihui Flash-Next presets also
include their matching pinned BF16 vision projector for image input.

For the dense model on smaller hosts:

```bash
./paracetamol build llama-cpp
./paracetamol build content-tools
./paracetamol content install llama-cpp qwen3.8
./paracetamol run llama-cpp server \
  --preset unsloth-qwen3.8-27b-ud-q8-k-xl
```

Startup prints the matching inspection command. While the server is running,
use it to produce one block suitable for a bug report or a discussion of the
exact model configuration:

```bash
./paracetamol status llama-cpp \
  --model unsloth-qwen3.8-27b-ud-q8-k-xl
```

This reports the live image, resolved GPU profile, GGUF provenance, context,
template, reasoning and sampling ownership, MTP or DFlash depth, cache and
Flash Attention choices, model-load policy, and the exact running llama.cpp
command. Gateway sampling policy is identified separately from native engine
defaults. Inspect `status gateway --requests N` for the values actually
supplied on a request.

For Flash-Next, status also reports the actual projector path and catalog
provenance. Both plain and DFlash2 variants require that companion's current
verification receipt, including for text-only use. Existing installations
must rerun the selected bundle's normal content installer; verified model
shards are reused. The extra projector remains `NOASSERTION`, requiring the
same explicit license-risk review as the repack rather than an inferred
upstream license. There is no separate vision switch or new model ID.
Through the gateway, image inputs must be inline base64 image content parts;
remote/file URLs and audio/video are rejected. The 16 MiB request limit
includes image encoding. Refresh generated Maki configuration after restarting
the gateway so its frozen vision capability reaches the client.

The plain dense Qwen3.8 Q8 preset starts at 262144 tokens. The recommended
Flash-Next DFlash2 preset also starts at 262144 tokens and uses greedy
depth-three proposals from a separate draft. Every managed preset retains F16
target K/V cache. `--context` overrides the catalog default. This is a ceiling, not an
amount of prompt text fed to the model. Request work follows the tokens sent.

Use 128K or 64K when memory matters more than the full native window:

```bash
# Smaller working set:
./paracetamol run llama-cpp server \
  --preset unsloth-qwen3.8-27b-ud-q8-k-xl \
  --context 65536

# Reduced but still substantial working set:
./paracetamol run llama-cpp server \
  --preset unsloth-qwen3.8-27b-ud-q8-k-xl \
  --context 131072
```

In router mode, `--context` overrides every loaded preset, not only the model
named by the next request. That is reasonable for a router containing only
256K agent presets. Omit it for a mixed router so smaller-context presets
retain their catalog-owned limits.

The native Maki export describes each model's catalog context, including the
dense Q4 preset's 128K limit. A direct server's manual `--context` override does
not rewrite client metadata. Keep a manually configured client within the
server's actual limit. Gateway exports describe the running gateway's frozen
inventory, not a separate direct server.

### Models, presets, and request settings

A model and a Paracetamol preset are related, but they are not interchangeable:

| Layer | What it owns | Examples |
| --- | --- | --- |
| GGUF model | Architecture, trained weights, and quantization | Dense Qwen3.8 27B Dynamic Q8_K_XL or Flash-Next Dynamic Q4_K_XL |
| Paracetamol preset | Model artifact, context size, and required model runtime policy | Chat template, Jinja, profile-specific Flash Attention, K/V cache and model loading, MTP or DFlash settings |
| Server launch | Machine and service policy for this run | ROCm or Vulkan, hardware profile, render nodes, listen address, port |
| API request or client | The current task and generation behavior | System message, conversation history, temperature, top-p, maximum tokens |

The API calls the router selector `model`, but its value is a Paracetamol preset
identifier. It selects both the GGUF and the runtime policy Paracetamol has
validated for it. The task instructions and output rules remain part of the
request messages.

Text preset IDs start with the pinned GGUF publisher's Hugging Face account.
For example, `unsloth-` identifies Unsloth's Qwen conversion, and `huihui-ai-`
identifies the optional modified weights. The prefix
names the artifact source, not necessarily the base-model developer. Old
unprefixed API model IDs and exact bundle selectors no longer work. Installed
artifacts and verification receipts keep their original paths and IDs.

### Choosing a managed Qwen preset

Regular Unsloth Flash-Next DFlash2 at `xhigh` is the exported Maki default
when advertised by the gateway. Plain Flash-Next is the next preference,
then plain dense Qwen3.8 Q8. Adaptive reasoning maps regular Flash-Next to xhigh
and dense Qwen to medium. The [native-client section](#native-clients) explains
the distinction from the explicit xhigh startup preference.
For retired models, see the [upgrade notes](upgrade-notes.md).

| Preset | What changes | Good use |
| --- | --- | --- |
| `qwen-qwen3-0.6b-q8-0` | Tiny 0.6B model | Startup, API, and GPU-offload smoke tests |
| `unsloth-qwen3.8-27b-ud-q8-k-xl` | Dense 27B Dynamic Q8_K_XL | Qwen3.8 non-speculative control |
| `huihui-ai-qwen3.8-27b-abliterated-ud-q8-k-xl` | Huihui modified weights from Unsloth's Dynamic Q8_K_XL | Optional non-MTP dense variant with the same runtime policy |
| `unsloth-qwen3.8-27b-ud-q4-k-xl` | Dense 27B Dynamic v3 Q4_K_XL at 128K | Optional smaller non-speculative control |
| `unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl` | Sparse 125B-A6B Dynamic Q4_K_XL, no speculation | Plain fallback and parallel-throughput alternative |
| `unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2` | Same target with Inco's Q8_0 draft and greedy depth-three proposals | Maki default at xhigh on ROCm Strix Halo |
| `unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2-copy` | Same target and draft with the prompt-copy matcher tried first | Experimental; requires `PARACETAMOL_EXPERIMENTAL=1` |
| `huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl` | Huihui abliterated v2, Unsloth-derived Dynamic Q4_K_XL | Optional modified weights with the same Flash-Next runtime policy |
| `huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl-dflash2` | Same Huihui target with the shared Inco draft and greedy depth-three proposals | Optional speculative counterpart, not a new target quantization |
| `orcarouter-qwen3.8-flash-next-uncensored-q4-k-m` | OrcaRouter abliterated Q4_K_M, gated download | Optional modified weights, screened but not promoted |
| `orcarouter-qwen3.8-flash-next-uncensored-q4-k-m-dflash2` | Same OrcaRouter target with the shared Inco draft and greedy depth-three proposals | Optional speculative counterpart, screened but not promoted |

Keep whichever model succeeds on representative tasks rather than choosing
from the parameter count or quantization name alone.

#### Dense variants

The guided `qwen3.8` recipe installs one 29.30 GiB Dynamic Q8_K_XL GGUF. Use
`./paracetamol content install llama-unsloth-qwen3.8-27b-ud-q4-k-xl` when the 16.35 GiB
Dynamic v3 Q4_K_XL capacity and throughput tradeoff is useful. The Q4 presets
do not change the recommended model or any client default.
Dense DFlash2 candidates did not show useful acceleration in the
[Strix Halo retest](../research/qwen3.8-dflash2-strix-halo-feasibility.md#dense-27b-retest-2026-10-23),
so there are no managed dense `-dflash2` presets.

For historical quality tradeoffs, see the [Qwen3.8 Dynamic Q4-preview/MTP
versus Q8 coding-agent comparison](../research/qwen3.8-dynamic-quant-comparison.md).
It tested retired MTP presets and an older Q4 preview, not today's plain
presets or every Q4 and Q8 model. Dedicated 32 GiB GPU capacity still
needs hardware acceptance. The dated measurements in the
[hardware record](../hardware-acceptance.md) do not establish performance of
the current plain presets.

Huihui's dense 27B variant is a separate 29.30 GiB download, not a patch to
the installed Unsloth model:

```bash
./paracetamol content install llama-huihui-ai-qwen3.8-27b-abliterated-ud-q8-k-xl
```

Select `huihui-ai-qwen3.8-27b-abliterated-ud-q8-k-xl` in Maki or an HTTP
request after restarting the gateway. It shares the regular dense model's
managed template, off/low/medium/xhigh reasoning, preserved history,
mode-dependent sampling, 256K context and F16 KV. This preset does not use
MTP. The [pinned model card](https://huggingface.co/huihui-ai/Huihui-Qwen3.8-27B-abliterated-GGUF/blob/1c69098e9c32db6dc06fc48f1d6cc75ad07da89e/README.md)
identifies its Unsloth UD lineage and declares Apache-2.0. It is not the
Swift-derived variant. Modified weights can change task quality even when
the serving policy is identical. Regular Flash-Next remains the default.
The [acceptance record](../research/hardware-acceptance-history.md#huihui-dense-qwen-and-catalog-retirement-2026-10-22)
includes a native Maki xhigh task that produced the correct file but the wrong
final answer. API compatibility is not a claim of equal coding reliability.

#### Flash-Next

The Flash-Next family has its own guided recipe because it has a different
architecture and operating envelope. The recipe installs the accepted
103.7 GiB, four-shard Dynamic Q4_K_XL target, a shared 652 MB DFlash2 draft and
a matching 908 MB BF16 vision projector. It needs a high-memory Strix Halo host
with fast local SSD storage and explicit license-risk review. The repack's
referenced license text is absent, so it remains `NOASSERTION`. Its projector
has its own license-risk gate.

The built-in `guide llama-cpp` walkthrough uses this high-memory ROCm Strix
Halo selection, not a model that fits every supported host. On other hardware,
use `./paracetamol content install llama-cpp` to choose a suitable family and
variant, and inspect its `--dry-run` plan before downloading. This does not
change the exported Maki preference for Flash-Next when it is available.

```bash
./paracetamol content install llama-cpp qwen3.8-flash-next \
  --accept-license --acknowledge-license-risk
./paracetamol run llama-cpp server \
  --preset unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2
```

Flash-Next has 125B total parameters, about 6B active model parameters, and a
large ngram token embedding, as described by the pinned
[official model card](https://huggingface.co/Qwen/Qwen3.8-Flash-Next/blob/de4b8e4d43b917e7706784d8bb445c9af86a3540/README.md).
On the accepted Strix Halo profile, ROCm uses buffered CPU reads for
`per_layer_token_embd.weight`. The rest of the weights use device allocation
with inherited unified-memory allocation disabled for this model process.
The policy also selects a 2048-token microbatch and no RAM prompt archive.
Four request slots share a 262144-token KV pool by default. This allows
concurrent conversations, not four independent 256K allocations. A lone
conversation can still use the full ceiling. `--slots 1` restores the
single-request, non-unified-cache policy. Reuse of the current live prefix
still works. F16 K/V precision and Flash Attention are retained. See
[gateway concurrency](../gateway.md) for the distinction from `--models-max`.
Use a smaller `--slots` value to reduce per-sequence memory overhead further.
Scoped ROCm optimizations apply automatically on Strix Halo while retaining
F32 residuals and F16 K/V. The [hardware record](../hardware-acceptance.md)
contains the implementation-specific measurements and correctness limits.

Direct startup selects ROCm on Strix Halo, and a ROCm router or gateway
includes the verified preset. Keep `--models-max 1` on a 128 GB host so the
native router replaces its resident model when you switch. The model count
does not predict whether two models fit. Other models retain their normal
allocation, microbatch and cache settings, including after a switch back
from Flash-Next.

`--backend vulkan` keeps the earlier CPU lazy-mmap embedding path. The ROCm
exception is restricted to Strix Halo, validated on the host's exact selected
render node and again inside the container. Unknown hardware detection does
not enable it. Ordinary ROCm allocation still corrupts meaningful output for
this model, so do not transfer these results to a different allocation recipe.
Native `benchmark llama-cpp throughput` refuses this ROCm preset because llama-bench
does not apply the accepted server/CLI allocation policy. The [acceptance
record](../research/qwen3.8-flash-next-direct-reader-feasibility.md) explains the
memory saving and modest high-context prefill gain, without claiming faster
decode or general coding quality.

The preset starts at the model's native 262144-token context and exposes off,
low, medium and xhigh reasoning. There is no managed Flash-Next MTP variant.
Q4_K_XL fits the accepted 128 GB Strix Halo system, not practical 32 or 64 GB
hosts. The [hardware record](../hardware-acceptance.md) preserves the
quantization comparison and measured memory margins. See
[native clients](#native-clients) for reasoning and sampling defaults.

Huihui's abliterated v2 is a separate weight option based on Unsloth's
UD-Q4_K_XL conversion, not the Swift-derived series in the same repository.
It uses the same `qwen3.8.jinja`, native reasoning choices, preserved history,
gateway sampling policy, 256K context and F16 KV. The ROCm reader and all
Flash-Next optimizations are shared. There is no Huihui-specific engine patch.
Its four shards are another 103.7 GiB download, not a patch to the regular
weights. Its matching 908 MB projector is separate from the regular target's.

```bash
./paracetamol content install llama-huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl \
  --acknowledge-license-risk
```

Select `huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl`
in Maki or an HTTP request. It stays non-default and keeps the medium
HTTP fallback. Choose its reasoning level in the client. It does not imply
equal coding quality to the original. A three-seed llama.cpp gate recorded two
first-attempt failures on 2026-11-23: DFlash2 `go-repair` seed 1234 returned no
code, and plain `go-first` seed 1234 did not compile. Keep Huihui experimental;
it is not promoted.
The [pinned model card](https://huggingface.co/huihui-ai/Huihui-Qwen3.8-Flash-Next-abliterated-v2-GGUF/blob/43b4c1a8871afcc27e37bf996a431528b3d957e5/README.md)
describes modified weights with reduced refusal behavior. Its linked license
file is absent, so the download retains the explicit `NOASSERTION` gate.
The [hardware acceptance log](../hardware-acceptance.md) records the tested
scope rather than treating protocol compatibility as a quality benchmark.

#### OrcaRouter Flash-Next Q4_K_M

OrcaRouter publishes an Apache-2.0-declared, abliterated Q4_K_M repack of the
same Qwen3.8 Flash-Next base in three shards plus a matching F16 projector. The
repository is **gated** (`auto`), so
`content install` needs an authorized `HF_TOKEN`. Its model card declares
Apache-2.0 but the pinned revision has no license text while the base model is
distributed under the Qwen Community License; every file is therefore
`NOASSERTION` with Qwen's license recorded as lineage only.

```bash
./paracetamol content install llama-orcarouter-qwen3.8-flash-next-uncensored-q4-k-m \
  --acknowledge-license-risk
./paracetamol content install llama-orcarouter-qwen3.8-flash-next-uncensored-q4-k-m-dflash2 \
  --acknowledge-license-risk
```

The target is 110.97 GiB and 111.8 GiB with its projector, about 7 GiB more
than the Huihui tuple. The `-dflash2` bundle adds the existing 652 MB Inco
draft. Both presets use the managed `qwen3.8.jinja`, the shared
`qwen3.8-flash-next` sampling policy, native off/low/medium/xhigh reasoning,
256K context, F16 KV, and the Strix Halo
streamed token-embedding policy. The `-dflash2` preset reuses the same Inco
Q8_0 draft as the other Flash-Next targets and is limited to ROCm on Strix
Halo. No preset is default or auto-discovered, and Maki adaptive selects medium
because these IDs are not the recommended default. See the
[engine screen record](../research/orcarouter-qfn-evaluation-2026-11-24.md) for
the acceptance status before relying on them.

#### Greedy Flash-Next DFlash2

The `-dflash2` presets keep the same target shards, template, reasoning
controls, gateway sampling, 256K context and F16 KV. They add one shared
652 MB Inco Q8_0 draft and explicitly select greedy proposals at depth three.
They are limited to ROCm on Strix Halo. There is no managed probabilistic
proposal mode. Regular Flash-Next DFlash2 is the Maki default at xhigh.
The plain variant remains available without speculation.

The regular `-dflash2` preset keeps DFlash-only decoding. The experimental
`-dflash2-copy` preset asks llama.cpp's prompt-copy matcher for a draft
first and falls back to the Inco draft when the recent history has no
repeated sequence. Greedy output matched the DFlash-only tuple byte for byte
in the bounded screen; sampled text can differ because the proposals differ,
while target sampling is unchanged. Gains depend on the workload: a repeated
block and a re-written code file were faster, while the xhigh coding wall
clock was a wash and mixed retrieval was neutral. The preset is hidden from
the model list and refused by preset selection unless
`PARACETAMOL_EXPERIMENTAL=1` is set when the gateway or CLI starts. Both
presets reuse the same installed bundle and draft file.

Install either exact bundle, or both:

```bash
./paracetamol content install llama-unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2 \
  --accept-license --acknowledge-license-risk
./paracetamol content install llama-huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl-dflash2 \
  --acknowledge-license-risk
```

Already installed target shards are reused, not downloaded into another
directory. The two options also share the same draft file. Restart the
gateway to refresh its frozen inventory, then refresh Maki's generated
provider configuration as described in [Remote Maki](remote-maki.md). Select
the corresponding `-dflash2` ID and choose the reasoning level normally.
Both retain the medium HTTP fallback. Maki adaptive selects xhigh for regular
Flash-Next, with or without DFlash2, and medium for the Huihui variants.

This is not a universal speed upgrade. In the regular target's bounded
tests, cached single-request generation takes about 20 to 25% less wall time,
but prefill does not improve. Four-client xhigh throughput falls about 35%
with greedy drafting, and available memory falls by about 5 GiB. The
[DFlash2 research record](../research/qwen3.8-dflash2-strix-halo-feasibility.md)
keeps the measurements, independent Huihui checks and limitations. Prefer
the ordinary preset when parallel throughput or memory headroom matters.

#### Shared template and request policy

Qwen3.8 uses Paracetamol's reviewed copy of the pinned official base-model Jinja
template, with medium as the omitted-effort fallback rather than upstream
xhigh. It retains the official message and tool protocol. Dense presets remain
text-only. Flash-Next's projector and image capability do not apply to them.
The [pinned dense model card](https://huggingface.co/Qwen/Qwen3.8-27B/blob/1d4bf0f2ff6012fd82039f2fa52739d0dd7c60c0/README.md)
provides upstream provenance, not acceptance of a local quantization or client.
Template comparisons and their limitations remain in the
[upgrade ledger](../upgrading.md) and [hardware record](../hardware-acceptance.md).

MTP is a decoding optimization, not a reasoning mode or a more capable model.
Its prediction heads propose several future tokens and the main model verifies
them. Accepted drafts can reduce generation time; poor acceptance can erase
the gain. MTP does not accelerate prompt ingestion, and the client's
reasoning selection is independent of it.

For an MTP comparison, use the server API and measure complete response wall
time, output validity, and draft acceptance on the same prompts. The native
`benchmark llama-cpp throughput` path deliberately rejects managed speculative presets
because `llama-bench` does not apply their MTP or DFlash policy. A matching
non-speculative preset remains the useful control.

See the launch policy and catalog footprint for every installed managed
preset:

```bash
./paracetamol content list models --details
```

Paracetamol presets do not store a general system prompt or persona. Ordinary
task sampling belongs in the caller because it can change without changing the
model's safe runtime setup. Qwen3.8 is a deliberate model-policy
exception. Its gateway presets select model- and mode-specific defaults
for each Chat Completions request. Direct engine endpoints do not apply that
catalog policy. Send a `system`
message and any sampling overrides in the OpenAI-compatible request, and send
the complete message history when the conversation should continue:

```json
{
  "model": "unsloth-qwen3.8-27b-ud-q8-k-xl",
  "messages": [
    {
      "role": "system",
      "content": "You translate technical Japanese into concise English."
    },
    {
      "role": "user",
      "content": "Translate this text..."
    }
  ],
  "temperature": 0.2,
  "max_tokens": 1024
}
```

Use an OpenAI-compatible API client or a small task-specific harness for
automation, system messages, sampling controls, and conversation history. A
new managed preset makes sense when a model requires stable context, template,
Jinja, Flash Attention, or speculative-decoding policy. A reusable writing
persona or summarization instruction does not need a catalog preset. Do not
add a hardware profile for task tuning either. In Paracetamol, profiles describe
GPUs such as Strix Halo or RDNA 4.

For Qwen3.8, the gateway selects the catalog's thinking or non-thinking
sampling policy, so native clients receive the same defaults without
duplicating them. Explicit request fields remain authoritative.

For a quick human check without an API client, run the model directly in a
terminal:

```bash
./paracetamol run llama-cpp cli --preset unsloth-qwen3.8-27b-ud-q8-k-xl
```

CLI mode owns an interactive conversation in that terminal. API callers must
send the complete message history when they want a conversation to continue.

List the exact managed variants and their launch policy before installing a
large model:

```bash
./paracetamol content list models --details

# Install every managed llama.cpp model in one resumable operation.
./paracetamol content install llama-cpp all

# Or install the tiny startup and GPU-offload smoke test.
./paracetamol content install llama-qwen-qwen3-0.6b-q8-0
./paracetamol run llama-cpp server --preset qwen-qwen3-0.6b-q8-0
```

The Gemma 4 preset starts at its native 256K and is maintained for agent use:

```bash
./paracetamol content install llama-ggml-org-gemma4-31b-it-q8-0-mtp
./paracetamol run llama-cpp server --preset ggml-org-gemma4-31b-it-q8-0-mtp
```

Use `--context 131072` or `--context 65536` when the full KV cache leaves too
little memory for the model, runtime buffers, or other workloads. Its
official embedded template handles developer instructions, structured tool
calls, tool results, and reasoning turns through llama.cpp's chat-template
path. It appears in the native Maki export and supports the same
function-tool protocol. Paracetamol does not advertise a model-native reasoning
selector for Gemma 4.

### Tool-using clients

Managed Qwen and Gemma 4 agent presets enable llama.cpp's Jinja
engine. This is required for structured OpenAI-style tool calls. Every Qwen3.8
preset, including Huihui, selects the same managed `qwen3.8.jinja` and retains
reasoning history. Gemma 4
uses Google's canonical embedded template. Paracetamol does not replace these
model-specific protocols with a generic one.

The Qwen3 0.6B preset follows the same protocol and is useful for a cheap API
smoke test, but it is too small to treat as a dependable repository agent.
Template support means a client and server can exchange tool calls; it does
not make every Qwen variant equally capable of choosing and using tools.

### Inference gateway

Agents and small application integrations normally send a model name with
every request. Use the native gateway as their shared, least-ambiguous entry
point:

```bash
./paracetamol run gateway
```

With no application option, the gateway discovers llama.cpp when its image is
built and at least one compatible verified model is present. Select it
explicitly with `-a` or `--application` to require it:

```bash
./paracetamol run gateway -a llama-cpp
```

The gateway advertises a frozen receipt-verified snapshot, but starts no
backend until the first Chat Completions request. It keeps one private llama.cpp
router allocation resident. The foreground terminal
follows the active container's output with an application prefix. `status
gateway` reports the snapshot, current allocation, and process-lifetime
privacy-safe usage totals. Add `--requests N` for recent session and request
details. Direct llama.cpp server commands remain useful for engine diagnostics, isolated
benchmarks, and API features outside the gateway's intentionally small
surface. The complete lifecycle and failure policy is in the [gateway
design](../gateway.md).

The gateway starts its llama.cpp router with one loaded model allowed. The
limit counts model children and is not a memory-fit calculation. Use
`--models-max 2` only when the exact pair of weights and contexts is known to
fit; otherwise the one-model default unloads the idle child before loading a
different preset.

### Native clients

Maki is the maintained configuration example. Install Maki 0.6.3 or newer
separately on macOS or Linux, then download the native provider and startup
preferences from the gateway. The [Maki setup guide](remote-maki.md) covers
fresh configuration, merging into an existing setup, credentials and refreshes.
No Paracetamol installation is needed on the client.

The export lists only verified coding-capable models from the running gateway's
frozen inventory. It includes their context limits, output ceilings and native
reasoning choices. Refresh the files explicitly when that inventory changes.
Newly installed content first requires a gateway restart.

Publish only on intended trusted addresses and restrict the shared port with
the host firewall. Repeat `--listen` for multiple exact IPv4 or IPv6 addresses.
The same port remains available on local IPv4 loopback.

```bash
./paracetamol run gateway \
  --listen 192.0.2.10 --listen 198.51.100.20 --port 7455
```

Using `--port` without `--listen` selects loopback for that invocation, even
when configuration or the environment normally publishes other addresses.
CLI listen flags replace that entire address list. See [gateway
configuration](../gateway.md#configuration) for environment and TOML lists;
direct web applications still accept only one address.
Use both flags when changing a remote publication. Optional
[Bearer authentication](../gateway.md#optional-authentication) protects both
inference and configuration downloads. Plain HTTP still exposes credentials
and prompts to the network.

Native Maki runs with normal user access. There is no Paracetamol filesystem
or network sandbox, runtime installation, credential store or session manager.
Maki's permission prompts and folder trust are not equivalent to the former
bubblewrap boundary. Keep backups and review executable project configuration.

The example prefers Unsloth Flash-Next DFlash2, then plain Flash-Next,
then plain dense Q8 and the first available coding-capable model. Its exported
`init.lua` starts new sessions at explicit xhigh, including Huihui, rather than
adaptive. Merge `always_thinking = "xhigh"` into the existing setup to adopt it.
It limits concurrent task subagents to two per Maki process without rewriting
saved tier assignments or provider definitions. Use Maki's model picker and
`/thinking` to choose another model or reasoning mode. This startup preference
does not force compaction or subagents to use xhigh.

| Family | Native control | Choices | Adaptive mapping |
| --- | --- | --- | --- |
| Qwen3.8 27B | reasoning effort | off, low, medium, xhigh | medium |
| Regular Qwen3.8 Flash-Next DFlash2 | reasoning effort | off, low, medium, xhigh | xhigh |
| Plain regular Qwen3.8 Flash-Next | reasoning effort | off, low, medium, xhigh | xhigh |
| Huihui Flash-Next abliterated v2 | reasoning effort | off, low, medium, xhigh | medium |
| Huihui Flash-Next DFlash2 | reasoning effort | off, low, medium, xhigh | medium |
| OrcaRouter Flash-Next Q4_K_M | reasoning effort | off, low, medium, xhigh | medium |
| OrcaRouter Flash-Next Q4_K_M DFlash2 | reasoning effort | off, low, medium, xhigh | medium |

Qwen3.8 has no native high level. The reviewed template uses medium when HTTP
reasoning is omitted. Maki maps unsupported high to medium. Adaptive remains
an explicit choice with the mappings above, not the startup default.

The provider sends Qwen's `reasoning_effort`, not a numeric thinking budget.
Qwen off is `reasoning_effort: none`.
The exported configuration adds no sampler overrides. For Qwen, the gateway
fills missing or null sampler fields according to the requested thinking mode.

| Model family / condition | Temperature | Top-p | Top-k | Min-p | Presence penalty | Repeat penalty |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Qwen3.8 27B, thinking | 1.0 | 0.95 | 20 | 0 | 0 | 1 |
| Qwen3.8 27B, off | 0.7 | 0.8 | 20 | 0 | 1.5 | 1 |
| Flash-Next, regular, Huihui, and OrcaRouter, thinking | 1.0 | 0.95 | 20 | 0.05 | 0 | 1 |
| Flash-Next, regular, Huihui, and OrcaRouter, off | 0.7 | 0.8 | 20 | 0 | 1.5 | 1 |

Explicit request values take precedence field by field. Models without a catalog
sampling policy retain backend defaults. Direct engine endpoints also use
native defaults. See [gateway sampling policy](../gateway.md#model-aware-sampling-defaults).

Maki and other OpenAI-compatible clients use `/v1/chat/completions` for function
tools. Configure the real starting context rather than advertising a larger
limit. The export caps long-context llama.cpp models at 16K output per turn,
leaving more room for history before compaction. This is not a reasoning budget.

Before granting a new model unattended write access, test a complete read,
edit, command and tool-result loop. A plain chat response does not validate
tool handling. Other clients can use the same API without the Maki example.
Clients may send a UUID in `X-Paracetamol-Session-ID` for correlation, but the
export deliberately does not insert a shared or invented session identifier.

### Backend selection

ROCm is the default llama.cpp backend. The same locally built image also has
Vulkan, so a server, terminal session, or benchmark can select it explicitly:

```bash
./paracetamol run llama-cpp cli \
  --preset unsloth-qwen3.8-27b-ud-q8-k-xl \
  --backend vulkan
```

If you do not know which one to use, run them back to back:

```bash
./paracetamol benchmark llama-cpp throughput \
  --preset unsloth-qwen3.8-27b-ud-q8-k-xl \
  --compare-backends
```

The comparison runs unattended, shows the prompt and generation winners
separately, and estimates the combined time for the selected pp/tg ratio. Use
the winning backend with `run llama-cpp ... --backend`.

This is useful for measuring the machine in front of you, not a claim that one
backend always wins. Benchmark every preset you plan to use instead of carrying
one result across a model family. Sparse Q4_K_XL can favor Vulkan while dense
Q6_K favors ROCm on the same machine. Quantization, dense or
mixture-of-experts layout, and active parameter count all change the work each
backend sees.

Keep the model, context, profile, and render-node set the same when comparing
them. The switch belongs to llama.cpp. ComfyUI uses PyTorch and remains a
ROCm application.

### Multiple GPUs

llama.cpp can divide one model across an explicitly selected GPU set. Repeat
the option once per card:

```bash
./paracetamol run llama-cpp server \
  --model /path/to/large-model.gguf \
  --render-node /dev/dri/renderD128 \
  --render-node /dev/dri/renderD129
```

Paracetamol enables llama.cpp's compatible layer split automatically whenever
more than one card is selected. The same selection works with `cli`, the
managed router, and `benchmark llama-cpp throughput`. It is still worth leaving capacity
on every card for the KV cache and runtime buffers. Paracetamol does not enable
the experimental tensor split or add an RCCL dependency.

### MTP models

The retained Gemma `-mtp` preset enables llama.cpp's `draft-mtp` speculative
decoder from catalog-owned settings with a separate pinned draft.
Performance and output behavior depend on the llama.cpp
revision, context, backend, and hardware. Use the server API for end-to-end MTP
measurements.

Dense Qwen3.8 and Flash-Next have no managed MTP presets. All managed models
retain F16 target K/V.
Inspect the resolved policy with `content list models --details`
instead of inferring cache precision from the weight quantization in a preset
name.

### Retired Muse Glimmer

Muse Glimmer is no longer in the catalog, image templates, recipes or client
exports. Existing files are left untouched. Its historical measurements remain
in the [archived feasibility record](../research/muse-glimmer-llama-cpp-agent-feasibility.md),
not current setup instructions.

### Router mode and local GGUF files

Expose every completely installed preset through the multi-model router:

```bash
./paracetamol run llama-cpp server \
  --router --models-max 2
```

Inspect the router itself, or select one configured child policy:

```bash
./paracetamol status llama-cpp
./paracetamol status llama-cpp --model unsloth-qwen3.8-27b-ud-q8-k-xl
```

Select a preset using the OpenAI API `model` field. Missing models are skipped;
an absent optional draft does not prevent serving its verified base target.
Partial targets or invalid draft files for installed targets stop startup.
The generated router INI and model
partition are mounted read-only.

An ordinary Chat Completions request selects the router preset through
`model`:

```bash
curl -sS http://127.0.0.1:8080/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "unsloth-qwen3.8-27b-ud-q8-k-xl",
    "messages": [{"role": "user", "content": "Explain unified memory."}],
    "max_tokens": 512
  }' | jq -r '.choices[0].message.content'
```

Any local regular `.gguf` file can also be used:

```bash
./paracetamol content list models --scan /path/to/model-directory
./paracetamol build llama-cpp
./paracetamol run llama-cpp server --model /path/to/model.gguf

./paracetamol run llama-cpp cli \
  --model /path/to/model.gguf \
  --prompt 'Explain unified memory briefly.'
```

Only the selected model file is mounted read-only, not its parent directory.
For split GGUF models, select `NAME-00001-of-NNNNN.gguf`: every numbered shard
must exist as a regular file beside it; sibling shard symlinks are refused.
Only those exact shards are mounted. On enforcing SELinux hosts, Podman applies
the shared container label to the selected files, never recursively to their
parent directory. Local model paths containing `:` are refused because they
cannot be represented safely in a Podman volume. Native throughput benchmarks
use the same file-scoped mounts and validation. Dry runs only inspect files.
A CLI invocation with `--prompt` answers once and exits; omit it for
an interactive terminal conversation. The server exposes an OpenAI-compatible
API on port 8080. Remote model fetching and the mutable upstream embedded web
UI are disabled. Non-loopback publication has no authentication unless
`--api-key-file` names a readable key file. Both authenticated and anonymous
non-loopback publication print a warning. An API key does not encrypt HTTP
traffic, so use a trusted network or a TLS reverse proxy to protect keys and
prompts.

On Strix Halo and Strix Point the entrypoint enables unified-memory policy and
non-mmap model loading. RDNA 4 discrete GPUs use normal automatic layer
placement.

## Gufo

Gufo is an opt-in native text engine for ROCm Strix Halo (`gfx1151`) with
MTP speculative decoding. It is not the default and it is not discovered by
the gateway. Run it directly, or select it explicitly with
`run gateway -a gufo`. Run only one text engine at a time: a direct launch
refuses while a managed container of the other engine exists, and direct
launches and the gateway share the local reservation.

```bash
./paracetamol build gufo
./paracetamol build content-tools
./paracetamol content install gufo qwen3.8-flash-next \
  --accept-license --acknowledge-license-risk
./paracetamol run gufo server \
  --preset unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl
```

For the ordinary gateway path:

```bash
./paracetamol run gateway -a gufo
```

The gateway exposes the regular preset as
`unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl`, the same ID the direct server
uses. The engine is chosen by `-a`, not by the model ID. It starts the Gufo
backend with the first request and does not start llama.cpp. One gateway
process serves one engine: restart with `-a llama-cpp` to switch back. A
request for a model known only to the other engine returns a 409 naming the
running engine and the restart command. Huihui is not a Gufo preset; use
llama.cpp for it.

The recipe reuses the managed Unsloth Flash-Next Q4_K_XL shards and BF16
projector already used by llama.cpp. It adds the shared-Q8_0 MTP head,
2,786,568,256 bytes, used by the regular preset.

The Huihui abliterated repack is **not** a Gufo preset. A matched screen found
that its Gufo MTP route stopped early on `go-first` seed 42 with an unclosed Go
function, while Gufo AR and both llama.cpp Huihui routes passed the same
audit. The Huihui Gufo route was removed. Use the llama.cpp Huihui presets for
that repack.

The OrcaRouter repack has **no Gufo preset**. Its `Q4_K_M` conversion stores 24
`ffn_down_exps` expert tensors as `Q5_0`, and Gufo's Flash-Next provider accepts
only `Q4_K`, `Q5_K`, `Q6_K`, `Q5_1`, and `Q8_0` experts, so the backend refuses
the file before loading. This is a format limit of the engine, not a runtime
tuning result; the repack stays a llama.cpp-only option until a conversion
without `Q5_0` experts is evaluated. The publisher MTP draft is also not
catalogued. See the
[engine screen record](../research/orcarouter-qfn-evaluation-2026-11-24.md).

Managed defaults are 262144 context, an 8 GiB RAM cache budget, one session,
MTP, and reasoning `medium` with `xhigh` and `off` available. The gateway also
defaults an unset `--slots` to one session: each full-context session needs
about 9.5 GiB of device state, so `--slots` above 1 warns and may fail at
load. The server also
applies the preset's reviewed thinking-mode sampling values to requests that
omit them; gufo's own defaults failed a frozen literal/tool case. Clients can
override every sampler per request. The gateway applies the separate
non-thinking policy when a request disables reasoning. Use `--context`,
`--output-tokens`, `--cache-ram-bytes`, `--sessions`, `--reasoning`,
`--listen`, and `--port` to change them. The OpenAI-compatible endpoint uses
the preset identifier as its model name and publishes one port, loopback by
default. Non-loopback publication has no authentication and prints a warning.

The image is built from pinned Gufo v0.35.0 source for `gfx1151` only. It
contains no XRT, NPU module, prebuilt binary, or package. The entrypoint
rejects every other architecture and profile. The gateway never discovers
Gufo: it is reachable only with an explicit `-a gufo` selection. The direct
server and the gateway hold the same local text-engine reservation; a gateway
preflight refuses a managed container of the other engine, including a
detached direct server.

Inspect and stop the direct server by its application name:

```bash
./paracetamol status gufo
./paracetamol logs gufo --follow
./paracetamol stop gufo
```

`--dry-run` validates the preset, installed content, devices, and resolved
Podman command without starting a server.
