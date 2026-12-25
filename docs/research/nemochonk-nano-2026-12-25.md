# NemoChonk Nano Preview on Strix Halo, 2026-12-25

**Initial decision.** Admit one opt-in text and function-tool preset. It passed
the first seven-case screen, a native Maki read and a separate 34,923-token
lookup. This is enough for an interactive trial. Quality parity with
Flash-Next, repeated coding seeds, long chat reuse and unattended agent
work remain open. No source refresh, roster change, guided recipe, vision
projector, draft or MTP was part of the initial admission.

**Follow-up.** After the [coding trial](#coding-trial), we made the same
preset available without experimental opt-in and added the
[`nemochonk-nano` recipe](../guides/applications.md#trying-nemochonk-nano-preview).
The hardware scope, preferred Maki model and recurring llama.cpp checks
stay unchanged. See the [model admission policy](../model-admission.md).

## Artifact review

Reviewed the [Unsloth conversion](https://huggingface.co/unsloth/NemoChonk-Nano-95B-A7B-Preview-GGUF/tree/230bd63684ec5070de38c6feecec8ce2767de429)
at `230bd63684ec5070de38c6feecec8ce2767de429` against
[Mistral's original release](https://huggingface.co/mistralai/NemoChonk-Nano-95B-A7B-Preview/tree/001e8a39c5a0559a4da5683056bcc5547f0a2a18)
at `001e8a39c5a0559a4da5683056bcc5547f0a2a18`. Unsloth is a known
third-party converter. The [conversion guide](https://unsloth.ai/docs/models/mistral-5-nemochonk)
describes this variant as lossless. The scan confirms the tensor types.
No comparison of every weight with the original checkpoint was performed.

Preset `unsloth-nemochonk-nano-95b-a7b-preview-ud-q8-k-xl` names the first
shard. Its [catalog](../../catalog/catalog.json) artifact IDs append
`-1` and `-2`. The two files under `UD-Q8_K_XL/` are the full target.
The license ID is `mistralai-nemochonk-nano-95b-a7b-preview-license`.
All three downloads matched independent size and SHA-256 checks and the
normal local-mirror installer verified the destination bytes.

| Artifact | Bytes | SHA-256 |
| --- | ---: | --- |
| 00001-of-00002 | 49,963,182,176 | `6ec65a7884ab65aa334d30bdfd8f918a779ee9d35745221f1950abf883701392` |
| 00002-of-00002 | 8,061,577,568 | `9186494fce5b6b12c1dd8a3dfc8ce05d28cc10bd8b6d5e82c95be21d1b286c26` |
| Mistral LICENSE.md | 3,010 | `6fe2ba6703c7530629e338d7e6cbb5e31a3bce8140872798fd75f21f2f70d38b` |

The [Unsloth card](https://huggingface.co/unsloth/NemoChonk-Nano-95B-A7B-Preview-GGUF/blob/230bd63684ec5070de38c6feecec8ce2767de429/README.md)
names the Mistral 5 Ecosystem Open-Weight License. The relative link on
the card has no file in that revision. Crucially, the conversion itself
sets `general.license.name` to `mistral-5-ecosystem-open-weight-license`
and `general.license.link` to Mistral's `blob/main/LICENSE.md`. This is
direct evidence from Unsloth's GGUF. The bundle pins the linked
[notice and terms](https://huggingface.co/mistralai/NemoChonk-Nano-95B-A7B-Preview/blob/001e8a39c5a0559a4da5683056bcc5547f0a2a18/LICENSE.md)
separately. Review them before deployment.

### Static audit

Both files use GGUF v3 with implicit 32-byte alignment. Split indices 0
and 1 agree on 1,048 unique tensors. The first file has 341 tensors
from offset 19,215,520 and the second has 707 from offset 56,704. Both
end exactly at EOF. All 21 and 14 header pad bytes and 1,588 and 3,888
inter-tensor pad bytes respectively are zero. No overlapping or misaligned
data, invalid row lengths or trailing payloads were found.

- Architecture `nemochonk`, 40 blocks, 95,192,439,439 values. Across 56
  MXFP4 tensors, the 2,818,572,288 blocks had E8M0 exponents 61 through
  125. No invalid exponent or all-zero block appeared. This scale encoding
  has no signed or unsigned zero scale. Both zero codes occur in the
  quantized values.
- 394 BF16 and 598 F32 tensors. No nonfinite weights. The 1,913 BF16
  negative zeros were weight values. There are no Q8_0 blocks.
- Tokenizer `gpt2` / `tekken-num3`, 262,144 tokens including 1,000
  control tokens. UNK 0 `<unk>`, BOS 1 `<s>`, EOS 2 `</s>`, PAD 11
  `<pad>`. All 15 template control literals resolve uniquely. No empty,
  duplicate or NUL-containing token. Nine unusually long entries decode
  to spaces and one to repeated U+200B.
- Only shard one has an embedded template. Its 10,060 bytes hash to
  `efbd88e232fd71fa7cdf80842031aa757bc98fe8c97a01c94dd592ee6b57df76`.
  It adds media rearrangement, suffix scans over repeated roles, assistant
  trimming, a reasoning alias and response-format handling compared with
  the reviewed template. One nonrecursive macro, input-bounded loops,
  nested result ordering and three validation exceptions were visible.
  No hidden directive, command, URL, encoded payload or file access was
  identified. A static review cannot rule out defects in the weights.

### Reviewed prompt and runtime

Use llama.cpp's [unaltered MIT template](https://github.com/ggml-org/llama.cpp/blob/38eff1303a14f3a2e8fd0f8a3258622b5d633299/models/templates/mistralai-NemoChonk.jinja)
as `nemochonk.jinja`, SHA-256
`4cd6d842cba2a13e460a2049cc8ced4a0dfcae4daf37648e20240170dc368986`.
The CPU fixture passed in a networkless, read-only builder with a 20-second
render timeout and again against the final patched library. It checked
exact prompt text for long, consecutive and typed input, apparent role and
media markers, input marking, ordered tool results, preserved reasoning
and unsupported roles and efforts. Live rendering confirmed that the
settings select low, high or max, with high for omission.

Paracetamol base `dbc2280` plus this change, Linux 7.3.10, ROCm 10.2.0,
one `gfx1151` render node, 125 GiB RAM and 112 GiB GTT. Image
`38eff130-r104`, local ID
`f9baaa8e3c454b510835f48b86697305e41124897ddab863f0c44582723c9d56`.
The llama-server, llama-common and HIP library hashes matched r103.
[Upstream model support](https://github.com/ggml-org/llama.cpp/pull/35028)
and the [small-K GPU fix](https://github.com/ggml-org/llama.cpp/pull/35314)
are in the pin. The [sparse attention hint](https://github.com/ggml-org/llama.cpp/pull/35176)
was still open. No extra patches were applied.

The first direct check used r103 binaries with the reviewed template and
entrypoint while the build ran. It passed the exact marker, a nested
lookup and the returned status. All comparisons below use the completed
r104 image. The CPU startup check retried after a connection reset during
startup and passed with no GPU devices. The tiny ROCm offload check passed.
The gateway and direct server used only the selected node and KFD.
No GPU reset, page fault or OOM appeared in the kernel log.

## First gateway screen

One client, four slots, 65,536 shared tokens, resident loading, Flash
Attention, F16 K/V, reasoning preserved and speculation off. The experimental
gateway rejected none, medium and xhigh with HTTP 400 before loading.
The worker loaded in 19.8 s. The exact warmup took 22.2 s including startup.

The [seven-case screen](../../tools/engine-smoke/README.md) normally
requests off for warmup, marker, retrieval and streaming. For this
reasoning-required model a private Go overlay changed just these four
requests to low with a 384-token cap before testing. The other cases
used high, with unchanged caps, greedy sampling, timeouts, grading and
first-failure rules. The result is specific to this adaptation. It is
outside the source-update campaign.

- **7/7 first attempt in 91.0 s including warmup.** Identity, exact
  slot marker, six-value retrieval (2,484 actual input tokens), literal
  XML, tool round trip, SSE and sandboxed Go coding all passed. Eight
  completed request reports showed zero drafting. The CPU-only grader
  compiled and tested the first solution. Coding used 771 generated
  tokens and took 45.3 s including grading.
- The ordinary gateway also streamed a nested object tool call followed
  by the exact final status with the complete assistant message replayed.
  Maki 0.8.0 used the generated provider in a disposable filesystem,
  with only the read tool and explicit max. It read the synthetic file
  once and returned its exact code. Both requests carried max and the
  gateway filled all six samplers. The client's xhigh preference maps to
  high for this ladder. No other client is accepted by this test.

## Same task on Flash-Next and Nano

One client, two warm requests per preset on the same gateway. Each used
slot 0, seed 42, temperature 0, low effort, 640 output tokens maximum
and prompt caching disabled. All six responses stopped normally, used
zero cached tokens and returned the same six codes exactly. The regular
Flash-Next target revision was `c8b5954a88c2775c546b92593eda40ea041d3176`
and DFlash2 used greedy depth three with draft
`4f5a39be8f0a9e9a573ac9824251830a8f4096d9`.

| Preset | Input / output tokens | Prompt tok/s | Decode tok/s | Wall seconds | Available RAM |
| --- | ---: | ---: | ---: | ---: | ---: |
| Nano plain | 5,117 / 136 | 782, 781 | 18.25, 18.27 | 13.96, 13.95 | 63.2 GiB |
| Flash-Next plain | 7,675 / 222 | 765, 769 | 23.28, 23.65 | 19.53, 19.32 | 29.7 GiB |
| Flash-Next DFlash2 | 7,675 / 222 | 764, 764 | 50.17, 50.94 | 14.46, 14.38 | 28.4 GiB |

The input was a synthetic table of 420 lines. For row i from 0, format
`BIN-%03d = FX%05d-%04d` using i, (8393i + 78157) mod 100000 and
(471i² + 5984) mod 10000. Request the codes at indices 217, 8, 398,
123, 292 and 63 in order with comma separators and no spaces.
The same text produced different token counts. Each DFlash2 run accepted
159 of 186 proposed tokens. Native templates, tokenizers and managed load
policies differ. Flash-Next uses 262,144 tokens and streams embeddings.
The comparison measures this one task at each preset's default allocation.
It cannot establish a kernel speedup or a general quality ranking.

RAM is mean host-wide `MemAvailable` sampled every 0.5 s during the
requests, from 120.3 GiB idle. The reductions were about 57, 91 and
92 GiB respectively. The processes use different allocation paths, so
neither process RSS nor driver GTT counters alone give a comparable total.

One separate direct r104 run allocated 262,144 shared tokens for Nano.
It retrieved all six codes from 34,923 input tokens using 2,680 rows,
four-digit indices 1371, 21, 2622, 825, 1973 and 380, and the same
generation controls. Prompt processing took 51.26 s at 681 tok/s and
140 output tokens took 7.77 s at 17.88 tok/s. Available memory averaged
61.7 GiB from 120.6 GiB before startup. The run did not populate 256K
or the advertised 1M context.

## Coding trial

At `9cc9923` we used Maki 0.8.0 through the r104 gateway to give Nano two
historical Go bugs in separate sessions. Each session exposed the bug
report, one unfixed file and the read, edit and multiedit tools. We used
low effort and allowed up to six turns with 4,096 output tokens per
response. The model received no test feedback.

- Streamed token accounting (`observability.go` at `ced7b773`) passed
  18 tests in each of three CPU runs. The session took 5m 27s.
- Failed backend cleanup (`scheduler.go` at `12b5dc13`) passed eight
  tests in each of three CPU runs. The session took 11m 07s.

The grader combined regression tests from `767e814` and `91a0f7b` with
additional cases for fragmented streams and concurrent shutdown. We
graded one low-effort patch per task three times. These results support
interactive use. They leave repeatability across generations and
compaction untested.

## Verification after promotion

With the experimental flag unset, a fresh gateway listed Nano and exported
it to Maki alongside the preferred Flash-Next DFlash2. Using that export
unchanged in an isolated session, Maki read a synthetic file once and
returned its exact code. Both requests used high effort. A separate direct
server at the default 65,536 tokens returned the requested marker at low
effort.

Private evidence is under `build/nemo-20261225/` in `audit/`,
`screen/`, `gateway/`, `maki/`, `matched/`, `direct-large/`, `code-trial/`
and `promotion/`.
Re-audit on artifact or template changes. Before widening backend or
profile support, repeat the tool and multi-turn checks on that tuple.
Use [model enrollment](../../tools/llama-acceptance/model-coverage.md#enroll-a-model)
before assigning recurring coverage.
