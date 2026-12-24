# llama.cpp r100 refresh on Strix Halo, 2026-12-24

## Decision

**HOLD. Keep r98 deployed.** On the regular Flash-Next 125B plain preset,
r98 returned Go code that passed the independent sandbox. The candidate
reached the 2,048-token limit with no visible answer. This is a new xhigh
failure on the primary model. The predeclared Qwen4 plain coding exception
does not apply. See [regression policy](../testing-and-release.md#acting-on-a-measured-regression)
and the [accepted baseline](../llama-cpp-maintenance.md#accepted-baseline-and-open-issues).

The [paired runner](../../tools/llama-acceptance/runner.md) reached the
decision in **4 min 23 s** after **46 min 20 s** of measured preparation
including the patch port, builds and native checks. Total time to decision
was **50 min 43 s**. The first pair stopped the campaign with 25 of 26
groups deferred. The full selection had an estimate of 4 h 52 min before
follow-ups. No timing block or repeat ran.

## First pair

Use the [seven-case screen](../../tools/engine-smoke/README.md) with its
warm-up, one client, the ordinary authenticated gateway and a fresh backend
per arm. The preset was `unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl`
with speculation off, four slots, F16 KV, a shared 262,144-token context and
2,048 batch and microbatch. The two gateways reported the same inventory
and matched preflight. The logged backend arguments differed only in the
ephemeral port. Both exited cleanly and the managed router file retained its
original hash.

| Measurement | r98 | r100 |
| --- | --- | --- |
| Identity, prefill marker, 4K retrieval, XML literal, tool round trip, stream | All six passed | All six passed |
| `coding-short` | PASS, sandbox accepted | FAIL, no code to grade |
| Coding input and cached tokens | 211 and 0 | 211 and 0 |
| HTTP status and finish | 200, `stop` | 200, `length` |
| Generated tokens | 1,500 | 2,048 |
| Visible characters | 331 | 0 |

The saved coding requests and observed controls matched, including explicit
`xhigh`, temperature zero and the same cap. Both used slot 2 without context
truncation. Offline, the matching `libllama-common` and `libllama` builds
rendered the same 1,007 bytes with the reviewed template and vocabulary.
The 211 little-endian 32-bit prompt token IDs hashed to
`eb19ebb9c4c07899988bf8c5264bf5f247fcf21044f6c23b5e867323bd317555`.
Retokenizing the saved reasoning fields with the candidate vocabulary
gave a common prefix of 262 tokens. This is an offline estimate. The
original decode token IDs and logits were not captured.

The earlier XML and tool cases passed despite different generated lengths.
The tool result request includes the previous response, so the two sessions
had different histories before the identical coding request. The evidence
does not isolate a particular patch, upstream commit or numerical error.

The December 14 r98 run on Linux 7.2.15 returned the same coding message
and token counts as the fresh control. Its reported generation rate was
24.11 tok/s versus 24.39 tok/s on 7.3.10. These are single requests on
different boots and local image builds. They cannot establish a kernel
speedup. The candidate's longer, incomplete output is unsuitable for a
throughput comparison.

## Frozen inputs

Paracetamol `714761d` supplied the coordinator, the checkers and the r98
checkout. Candidate `90c14d8` on `refresh/llama-20261224` updates
[llama.cpp to 38eff130](https://github.com/ggml-org/llama.cpp/commit/38eff1303a14f3a2e8fd0f8a3258622b5d633299).
The range from `0bc838c75ca2daedab8791077f954a0b8eff0c15` covers 548 commits
and 1,619 changed files with rename detection. Both builds used ROCm
10.2.0 and the same Ubuntu 26.04 base, receipts, templates and catalog.
No models were added.

Both arms ran on one Strix Halo `gfx1151` render node with 125 GiB RAM,
112 GiB GTT, swap off, the performance platform profile and the powersave
CPU governor. The fresh r98 control and candidate ran on the same
Linux 7.3.10 boot.

| Image | Local image ID | Patched tree |
| --- | --- | --- |
| A, deployed r98 | `724e3bf6d6fecf45fbe08178b1d0aed5ff12fd753eee33af41ee46cb9e51592b` | `d4e49e5bb9b86716898e151705dc516362c325cc` |
| B, r100 | `f4be54754cc5d04f07b3aef9db8c2f37099d9289678d43c74e9b3b4c02e22662` | `21cb407b15afc8e70b5398781ca5b053b877eae7` |

## Source and build

Each patch applied with `git apply --index --check` and `git apply --index`
from its immediate predecessor. The [patch contracts](../upgrading.md#current-patch-contracts)
own the removal criteria.

| Patch in build order | SHA-256 prefix | Resulting tree | Decision |
| --- | --- | --- | --- |
| `hip-apu-host-buffer` | `bb303f515b00` | `a59b4e47285e` | Unchanged. Keep host transfer buffers separate from compute placement on integrated GPUs. |
| `quantized-kv-flash-attention` | `440407758681` | `2f170f4cbbc9` | Keep the 64/128/256 symmetric head, grouped-query policy. Upstream `fe1563f3` supplies the Q4_0 and Q8_0 loaders. Row lists and indexed bias decline the local preference. |
| `qwen4exp-direct-reader` | `59476f01b32c` | `366470ade195` | Rebase lazy embedding reads, preserving the upstream graph without a memory context. |
| `process-allocation-policy` | `2921b65ca0ca` | `d4723407e5a0` | Unchanged. Keep per-process allocation policy. |
| `hip-strix-halo-graph-recapture` | `7a3072de7ee7` | `1e84e491a620` | Unchanged. Keep the Strix Halo graph recapture guard. |
| `hip-strix-halo-tiled-gdn` | `0ade4864ce1c` | `5f9d5ead8e2e` | Limit local tiled execution to F32. Keep BF16 on the upstream path and exclude raw prologue inputs. |
| `hip-qwen4exp-qsa-kernels` | `c11d8e5eb437` | `0610a2c789a3` | Follow the split HIP headers and new attention API. Keep selected IDs on source 8, separate from row lists and indexed bias. |
| `hip-qwen4exp-pipeline` | `b4f82e742eee` | `23b74119f12d` | Follow the GEMM source split. Preserve the F32 im2col path for the exact managed PLE convolution shape. Keep whole-graph MoE tests with their GEMM base. |
| `hip-qwen4exp-graph-optimizations` | `7e175ba8e0da` | `8acd9a770e53` | Only select the shared mask with the supported cache geometry. Keep row lists available for other shapes and with the QSA kernel off. |
| `topk-moe-boundaries` | `b2380b6fce62` | `a1dfad8a2c15` | Rebase the lifetime and boundary checks at the new matcher location. |
| `hip-qwen4exp-decode` | `661e5b3d1950` | `b9501f95bba0` | Check the raw F32 view type and port the fusion tests. |
| `qwen4exp-mmq-scheduling` | `f48fd98e778a` | `d18e88597cb2` | Keep local F32 kernel instantiations in the private translation unit. Use the upstream destination offset and staged-memory layout. |
| `recurrent-moved-cell-snapshots` | `9a62f22e49ba` | `5a311302c594` | Rebase the moved recurrent-cell snapshot correction and its rollback fixture. |
| `server-speculative-metrics` | `6ccd9e28ee2f` | `1af43249b83e` | Unchanged. Count verification rounds separately from draft tokens. |
| `dflash-mtmd-position-gap` | `7d7bd8bde63d` | `21cb407b15af` | Unchanged. Preserve draft positions across image turns and the frozen patch digest. |

Upstream [Vulkan change 33639](https://github.com/ggml-org/llama.cpp/pull/33639)
replaces build-time glslc with an embedded compiler. The candidate checks
the [four-source manifest](https://github.com/ggml-org/llama.cpp/blob/38eff1303a14f3a2e8fd0f8a3258622b5d633299/ggml/src/ggml-vulkan/cmake/shaderc/sources.json)
before CMake verifies archive hashes. The installed notices include
Shaderc and Wuffs. Runtime images contain neither the SDK nor the probes.

A wider HIP compile check caught a missing launch header. The first native
registration check caught 32 whole-graph MoE tests assigned to the wrong
group after the upstream split. Two group declarations and a comment
correction in `tests/test-backend-ops/gemm.cpp` account for the entire tree
difference from the initial build `e6faeca2d4b4988001cfb766001356ed01c02c80`.
All 36,008 registrations then passed. All seven selected HIP objects matched
across the correction. Six installed libraries and 236 HIP, Vulkan and llama
objects matched before and after the late DFlash correction on both builds.

The independent `--no-cache` build
`2b8eb0abccb5c8700d5d2932da129a22188792dc9118ab1f51412b10efbb94df`
matched B on installed package versions, hashes of regular files under
`/usr/local` and symlink targets. Tier 1 in both checkouts, CPU-only loopback
router and direct startup, cleanup, dependency checks and the hardware smoke
passed. Each arm's seven native library hashes matched its normal image.

## GPU and integration checks

| Test on the selected render node | A | B |
| --- | --- | --- |
| GDN prologue guard | 16/16 | 18/18 |
| GDN including replay, fusion and prologue | 136 passed, 4 expected stride rejections | 144 passed, same 4 rejections |
| QSA and Qwen4Exp | 560 passed, 3 expected unsupported | Same |
| MoE poisoned destinations | 120/120 | 120/120 |
| Upstream skipped expert slots | 405/405 | 488/488 supported, 5 new unsupported |
| Upstream TOPK_MOE and local lifetime | 694 and 8 passed | Same |
| Other attention shapes | 4/4 | 4/4 |
| Convolution rollback and replay | 40 and 4 passed | Same |
| Recurrent reset | 6 passed | Same |
| F16, Q8_0 and Q4_0 KV copies | Four per type, saved sessions, zero skips | Same |
| Flash-Next 125B state at 8K | Four smoke and three full restores, zero normalized error and equal top token | Same |
| Masked attention | FAIL, 98 rows | FAIL, byte-identical rows |
| Feature capture | FAIL, 744,959 of 744,960 logits changed with capture enabled | FAIL, same count |

The eight new BF16 input cases comprise three ordinary GDN, three replay
and two prologue graphs. The first skipped-expert count check expected
493 numerical passes. Review of the saved 493 rows against the CPU-only graph
list found all 405 earlier passes and 83 new passes. Upstream HIP explicitly
rejects four new BF16 **output** cases and omits the new PTQ1_0 weight type
from its support list. The [pinned support check](https://github.com/ggml-org/llama.cpp/blob/38eff1303a14f3a2e8fd0f8a3258622b5d633299/ggml/src/ggml-cuda/ggml-cuda.cu)
explains all five. They remain unsupported.

The scale-by-zero reset control failed on both arms. Removing the prologue
guard failed at 16, 17, 32 and 2,047 tokens on each arm. The CPU-only
synthetic rollback run on the initial source passed all 35 cases. Removing
the snapshot copy alone and removing the whole correction each failed the
same four moved-cell cases. No production code changed after that run.

The [r98 masked-attention and capture failures](llama-cpp-reliability-2026-12-14.md)
remain open. The 98 failing rows hash to
`7968e43ea331e076f3656f339c3ef53d18ba4a65168e212098c3d4b1c3e51353`.
The plain repeat changed zero logits on both builds. Equal failure counts
do not establish equal logits across images.

Both backends ran the tiny Qwen3 0.6B model on both images. Temperature-zero
Chat Completions and Responses returned the exact requested marker. Direct
servers exited cleanly on interrupt. The sampled CLI checks verified one-shot
exit only. Some answers included punctuation or a stop word.

The diagnostic builder produced the normal trace, rejected trace and
uninstrumented host-span control. The matcher owner
`src/models/qwen4exp.cpp` hashed to
`5ece3243abbfe5e0bf90e546d8595ede190bfe492427d0d3633f142f907968cc`.
The control changed the physical-span ceiling from 262,144 to 262,140.
Building these images alone leaves [dispatch and physical-span
qualification](../../tools/llama-acceptance/trace.md) open.

## Reproduction and remaining work

Use the [paired campaign procedure](../../tools/llama-acceptance/runner.md)
with the revisions above. Use each checkout's own native recipe because
the backend tests changed layout. The shared selection covered both
Flash-Next routes, Qwen4 plain and experimental MTP. The conditioned
prefill tolerance was 10% and one quiet repeat was available only for
a timing REVIEW. The plan required an exact fresh match for the Qwen4
plain coding limit, five DFlash2 thinking-off replay misses, two conditioned
retrieval misses and the DFlash2 history population miss. None was reached.
The runner kept both native failures visible.

| Frozen executable or grader | SHA-256 |
| --- | --- |
| Paired runner | `51d7f1da1ed6b982353152724e873d284e65e64e03daf8522e0b893a6f46bc13` |
| Engine smoke | `fee7f62e71e362fa5c95146fd84233b835f061b86a362cb28ec06fff88577c10` |
| Acceptance checker | `27b75d2bf6ac9482929362e43a91e616344dbf82edc2634af4dea8930e7e01b0` |
| Smoke grader | `f8c7f34997e4cc35482900849e5c6ad367016d1d7681ba9594e9f67985038d48` |
| Coding grader | `6e280dce75965c052fbdf3d0cf9fa60e4046c35821c17b2af652749208ee2a18` |

For a separate [investigation](../llama-cpp-maintenance.md#investigate-a-regression),
send the coding request first in a fresh process, then compare with a
separate run including the full preceding sequence. Hold the model,
settings and budget fixed to test for dependence on earlier turns. Retain
the first attempts and start a new campaign for a corrected build.

Full acceptance remains **BLOCKED**. The other smoke pairs, independent
xhigh and short suites, history, conditioned retrieval, lifecycle, repeated
coding, 128K timings, dense-model matrix and hardware dispatch checks are
deferred. After the primary hold is resolved, use the
[cross-architecture commands](../llama-cpp-cross-architecture.md) on
`gfx1150`, `gfx1200` and `gfx1201` for the shared loader, GDN, attention
and expert changes. Record local image IDs, offload and correctness evidence
under `build/` for the tiny Qwen3 preset and a representative supported
model within capacity. No new acceptance is claimed for any of those devices.
