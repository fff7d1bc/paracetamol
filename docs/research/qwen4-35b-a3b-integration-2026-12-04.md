# Qwen4 35B-A3B initial integration, 2026-12-04

This record covers the first managed Qwen4 content tuple and the r91–r93
template/allocation packaging cuts. It is not a source update: the llama.cpp
commit, source tree, patches and accepted r90 performance baseline are
unchanged. It is also not a claim that the model has reached steady-state
performance or full hardware coverage.

## Inputs

| Item | Value |
| --- | --- |
| Repository | `unsloth/Qwen4-35B-A3B-GGUF` |
| Revision | `85a51187d937d87d799be9a10fa30732ee31432c` |
| License | Apache-2.0, verified from the pinned `LICENSE` |
| Base model | `Qwen/Qwen4-35B-A3B` @ `849378c8db0d4537b7c6731738147378729d8920` |
| Target shard 1 | `UD-Q4_K_XL/Qwen4-35B-A3B-UD-Q4_K_XL-00001-of-00002.gguf`, 24,719,106,144 bytes, `c70ce391c1a6bb464837e52c5c5648292cb48b7ab38fb01b2238ed0676b97cb8` |
| Target shard 2 | `UD-Q4_K_XL/Qwen4-35B-A3B-UD-Q4_K_XL-00002-of-00002.gguf`, 11,520,258,240 bytes, `419b93856e79a6f2338160d98d3b6b75042c57786af92c3010405b7b808dc4b4` |
| Vision projector | `mmproj-BF16.gguf`, 902,822,144 bytes, `db3ccef727493272bd338ca87a3e186caaf5fe442118de1c561f7e07ac15a70e` |
| Total install | 37,142,186,528 bytes (34.6 GiB) |
| llama.cpp | `74e7f44650e264c311e777cd894e24f9847dc050` (the Qwen4 merge, `#33626`) |
| Source tree | `f453c431d918bbdbed4a1a4050d1f0b033da0510` |
| Final image | `localhost/paracetamol:llama-cpp-ubuntu26.04-rocm10.2-74e7f44-r93` |
| Final image ID | `sha256:b960c25d856583ca69c2f2232685c5d6962f87fd605b353e2077e0a0dcf52c46` |

The source tree and fifteen patches are identical to r90. r91 added the
reviewed template and the content; r92 added the direct-path ROCm allocation
fix; r93 added the same fix to the router path after the gateway reproduced
the corruption. The r90 source acceptance and the r83 128K anchor remain in
force.

## Admission

- `huggingface-probe` returned the expected full revision, sizes and LFS
  SHA-256 values for the three files; the `LICENSE` blob is Apache-2.0.
- The uploaded GGUF metadata `tokenizer.chat_template` (11,373 bytes, SHA-256
  `50383841da44f207c2963a785171af043576cd160e905140878537cf72dd4e78`) is
  byte-identical to llama.cpp's `models/templates/Qwen4-35B-A3B.jinja` at
  `74e7f44`.
- The reviewed `qwen4.jinja` is that canonical file with only the
  omitted-effort default changed from `high` to `xhigh`, plus a provenance
  comment. Its SHA-256 is
  `084d94b8f4e1276af930bdd4cf231991289e596ee16822cb20e6a809d34f585b`.
  The native effort set remains `xhigh`, `high`, `low` and `off`; `medium`
  is rejected exactly as upstream declares.
- Static audit of the installed files:

| File | Tensors | Alignment | Data end | Trailing bytes | Non-zero padding/gaps | Embedded template |
| --- | ---: | ---: | --- | --- | --- | --- |
| Target shard 1 | 911 | 32 | file end | 0 | none | 11,373 bytes, canonical hash |
| Target shard 2 (engram) | 1 | 32 | file end | 0 | none | none |
| Projector | 334 | 32 | file end | 0 | none | none |

Target metadata: `qwen4exp`, 41 blocks (40 layers plus the unused MTP head),
1,048,576 native context, 16/2 attention heads, key/value length 256,
256 experts with 8 used, `gpt2` tokenizer with `qwen4` pre-tokenizer and EOS
`248046`. The engram tensor is `per_layer_token_embd.weight`, 128 ×
160,003,584, IQ4_NL, 11,520,258,048 bytes. A full zero-scale/block scan was
not performed; that remains a residual audit limitation, not a clean verdict.

The catalog records all three artifacts as Apache-2.0 verified, with no
license-risk acknowledgment.

## Template review

The canonical template documents its deliberate compatibility limits:
tool-result ordering is defined only for text-only runs with explicit
`tool_call_id`; tool-call arguments are read as a dict; media ordering is
delegated to the processor. llama.cpp parses string arguments into an object
before rendering (`func_args_not_string`) when the template declares object
arguments, so the managed path exercises the mapping form.

The CPU-only template fixture was extended to cover Qwen4:

- a system + user tool turn renders `<|im_start|>`, the tool schema and
  `<tool_call>`, with `Reasoning effort is set to xhigh.` when effort is
  omitted;
- an explicit `high` renders the native high preamble;
- thinking off emits the compact `<|im_start|>assistant\n<think></think>`
  generation prompt used by the server's Qwen4 reasoning detection;
- `medium` raises, proving no compatibility alias was introduced;
- out-of-order tool results with explicit IDs are reordered by the reviewed
  template;
- hostile text and control-token spelling remain marked as input.

The r91 image build ran that fixture and printed `chat template policy checks
passed`. r92/r93 reuse the cached template layer.

## ROCm allocation finding

The first managed gateway load used the reviewed lazy engram policy
(`--load-mode mmap --lazy-mode on --override-tensor
per_layer_token_embd.weight=CPU`) with the Strix Halo unified-memory
allocation. The model produced one correct token and then repeated `3`
indefinitely, in both resident and lazy modes and with all Qwen4exp patch
toggles disabled. Vulkan produced coherent output on the same files. A
resident ROCm run with `GGML_CUDA_ENABLE_UNIFIED_MEMORY` removed produced
coherent output, identifying the allocation path rather than the weights,
template or Qwen4exp kernels.

The fix keeps the reviewed lazy engram policy but passes
`--no-unified-memory` for ROCm in both direct startup and the router INI.
Vulkan is unchanged. The managed r93 gateway then produced coherent output.
This is an explicit allocation correction, not a silent switch to a different
load policy.

## Validation on `gfx1151`

The r93 image passed the following bounded checks through the ordinary
gateway unless noted. These are initial-integration results, not a
source-update acceptance.

| Check | Result |
| --- | --- |
| `engine-smoke` (`--route off --effort high`, six cases plus coding sandbox) | **PASS 6/6** in 36.5 s; coding-short 25.8 s; no draft counters, as expected |
| Default effort (omitted) | xhigh, 12 reasoning tokens, answer `391` |
| `low`, `high`, `xhigh` | native levels accepted, answer `391` |
| `medium` | HTTP 400, unsupported, consistent with the catalog |
| Top-level `none` | no reasoning, answer `391` |
| One tool call + tool result + final answer | `read` call with `/etc/hostname`, then exactly `TOOL_OK` |
| Streaming | SSE content, `finish_reason=stop`, `[DONE]` |
| 4K retrieval (6,985 prompt tokens) | exact value; cold prefill 1,226 tok/s; 12-token decode 39.7 tok/s |
| 32K retrieval (33,625 prompt tokens) | exact value; cold prefill 1,010 tok/s (33.3 s); 13-token decode 35.0 tok/s |
| 32K warm prefix | 33,621 cached prompt tokens, 62 ms prompt, 0.41 s wall |
| 262K default context startup | loaded; 256K configured/effective; 33.7 GiB reported model size; no OOM |
| Two concurrent requests | both returned the exact requested literals |
| Vision single-image request | 64×64 red PNG returned `red`; projector loaded |
| CPU startup + inference (profile cpu, 4K, one slot) | `CPU_OK`; 104 pp/s prompt, 26.4 tok/s decode; clean stop/removal |

The 32K “cold” figure is a cold prompt/KV cache on a warm page cache; the
engram table was not deliberately evicted from RAM and the host cache was not
dropped. The data root is on a local NVMe SSD with XFS. The lazy engram and a
resident control produced the same greedy 16-token text
(` Paris. The capital of France is not London. Therefore, the capital of France`)
at essentially the same 5-token prompt and decode rate, which is the
numerical-equivalence check for the CPU engram placement.

## Evidence

Private evidence is below the ignored `build/qwen4-2026-12-04/` tree:
`install-final.log`, the `audit/` GGUF summaries, `image-build-r91.log`,
`image-build-r92.log`, `image-build-r93.log`, `gateway-r93.log`,
`effort-matrix.log`, `tool-roundtrip.log`, `stream.sse`,
`retrieval-4k.log`, `retrieval-32k.log`, `vision-smoke.log`,
`concurrent.log`, `cpu-smoke.json` and the `engine-smoke/` result directory.
The records are disposable build artifacts; the tracked fixture, catalog and
this summary are the durable inputs.

## Follow-up

The Q8_K_XL and embedded-MTP continuation is recorded separately in the
[Q8 and MTP campaign](qwen4-35b-a3b-q8-mtp-2026-12-04.md). It did not reach
full support; this day-1 record remains the accepted Q4 integration history.

## Limitations and follow-ups

- No MTP and no managed speculative decoding on day 1. The embedded MTP head
  is present and unused; depth-two MTP is the next engine experiment.
- No Q8_K_XL and no engram-precision swap. The Q8_0 table and `--ple` are not
  exposed by the entrypoint yet.
- Vision has the pinned BF16 projector and a single-image smoke, but full
  image input, image-history replay and text-after-image acceptance remain
  deferred. Treat image input as provisional.
- Context evidence is bounded to 32K and a 262K startup; 128K/1M retrieval and
  memory acceptance are deferred.
- ROCm Strix Halo is the measured profile. Vulkan is functional as a control
  but not performance-accepted; the other GPU classes are not claimed.
- The tuned direct-reader `stream-token-embedding` policy remains limited to
  its accepted Flash-Next tuple. Qwen4 uses the reviewed lazy-mmap policy with
  the ROCm allocation correction.
- The 128K Flash-Next performance anchor and the r90 source acceptance are not
  moved.
