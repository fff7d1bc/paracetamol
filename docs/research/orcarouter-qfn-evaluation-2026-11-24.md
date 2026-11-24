# OrcaRouter Qwen3.8 Flash-Next Uncensored evaluation

Dated 2026-11-24. Scope: whether the OrcaRouter Qwen3.8 Flash-Next Uncensored
Q4_K_M repack can replace the non-promoted Huihui abliterated v2 tuple on
`gfx1151` for both intended routes — Gufo with its publisher MTP draft and
llama.cpp with the existing Inco DFlash2 draft. A replacement requires both
routes to pass the fail-fast screen, the frozen behavior cells and the full
three-seed coding gate. This record states the accepted evidence; a partially
passed route is reported as such and does not retire anything.

## Content identity

- Repository: `orcarouter/Qwen3.8-Flash-Next-Uncensored-GGUF`, revision
  `98eb3357afd966c25cadd082c7f830eafde7aa52`.
- Access: `gated: auto`, not private. An authorized `HF_TOKEN` reads the pinned
  revision; `content install` requires that token.
- License: the card frontmatter and its only license tag declare
  `apache-2.0`, but the pinned tree contains no license file, while the base
  model is `Qwen/Qwen3.8-Flash-Next` under the Qwen Community License. Every
  selected file is catalogued as `NOASSERTION`, `unverified`, with the Qwen
  license recorded as lineage only, and requires
  `--acknowledge-license-risk`.
- The weights are abliterated (refusal-removed). This record makes no safety,
  quality or upstream-endorsement claim.

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| `Qwen3.8-Flash-Next-Uncensored-Q4_K_M-00001-of-00003.gguf` | 44,598,509,600 | `fa6b8ea03042a47575c039b84af57e0169e0f1ceab539ab9edba08937bb237ef` |
| `Qwen3.8-Flash-Next-Uncensored-Q4_K_M-00002-of-00003.gguf` | 44,693,535,520 | `6fb88b39f4b6e15d8acac6172faf65fcc2503703375440eb71d557161ed20df8` |
| `Qwen3.8-Flash-Next-Uncensored-Q4_K_M-00003-of-00003.gguf` | 29,858,677,824 | `f2fc849eb4c14ac58253cc326f057b2f606f394004c1172e6c61c56dd0b0a075` |
| `Qwen3.8-Flash-Next-Uncensored-MTP-draft.gguf` | 4,135,893,632 | `ff803fb437e90567c27991fecae2537ea1ed63e8842b0399aa53820f02ae8882` |
| `mmproj-Qwen3.8-Flash-Next-Uncensored-F16.gguf` | 907,543,296 | `f0f352a97a62a057f3aecdb597cac664762cea2ca23f7b16ec92eee28c5572d9` |

The target totals 110.97 GiB; with the draft and projector it is 115.66 GiB,
about 11.1 GiB more than the Huihui tuple (104.53 GiB). Documented alternatives
that were **not** selected are Q4_K_S (104.09 GiB) and IQ4_XS (90.78 GiB), and
the single-file `Q8_0-MTP` and `IQ4_XS-MTP` variants, which embed the MTP head
and require a llama.cpp build this pin is not verified against.

## Catalog wiring

Five artifacts, three bundles and three presets:

- `llama-orcarouter-qwen3.8-flash-next-uncensored-q4-k-m` — three shards and
  the F16 projector;
- `llama-orcarouter-qwen3.8-flash-next-uncensored-q4-k-m-dflash2` — the same
  plus the existing `incoai-qwen3.8-flash-next-dflash2-q8-0-gguf` draft;
- `gufo-orcarouter-qwen3.8-flash-next-uncensored-q4-k-m` — the same plus the
  publisher `MTP-draft` file.

The regular preset ID is shared by `llama_presets` and `gufo_presets`, matching
the established plain-ID policy; the engine is chosen by `-a` or the client
provider. The Gufo route uses only the publisher draft. Substituting the
Unsloth shared head would be a separate compatibility and quality claim.

## Acceptance

The `tools/engine-smoke` screen and the frozen/long gates are recorded below as
they are completed on the Strix Halo host. Until both routes pass everything in
the plan, Huihui remains selectable and OrcaRouter is not a default.

