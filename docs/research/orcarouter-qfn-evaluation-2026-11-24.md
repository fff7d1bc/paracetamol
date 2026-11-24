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

Four catalogued artifacts, two bundles and two presets:

- `llama-orcarouter-qwen3.8-flash-next-uncensored-q4-k-m` — three shards and
  the F16 projector;
- `llama-orcarouter-qwen3.8-flash-next-uncensored-q4-k-m-dflash2` — the same
  plus the existing `incoai-qwen3.8-flash-next-dflash2-q8-0-gguf` draft.

The Gufo bundle and the publisher `MTP-draft` artifact were removed after the
load failure described below, so the presets are llama.cpp-only. The Gufo preset that was briefly catalogued
used the publisher MTP draft; it was removed after the load failure below.

## Acceptance

Host: one Strix Halo `gfx1151` machine, image
`llama-cpp-ubuntu26.04-rocm10.1-e300919-r80`, OrcaRouter content installed and
receipt-verified through the ordinary installer. Screen build:
`tools/engine-smoke` (`61288df`), grading sandbox image
`3e65001203531156d5573aa6d076ee067dc2cc35d19870c45f3c060da9990843` built from
`tools/engine-smoke/coding_fixtures/Containerfile`.

### Fail-fast screen

| Route | Model ID | Result | Speculation |
| --- | --- | --- | --- |
| llama.cpp DFlash2 | `orcarouter-...-q4-k-m-dflash2` | PASS in 68.5 s (7 reports) | verified, 1164 drafted / 972 accepted |
| Gufo MTP | `orcarouter-...-q4-k-m` | BLOCKED at model load | not reached |

The screen was first validated against both installed engines, so a failure
means the tuple, not the tool:

- Unsloth Flash-Next DFlash2: PASS in 36.2 s, speculation verified (1230/953).
- Unsloth Flash-Next Gufo MTP: PASS in 47.9 s, speculation verified
  (1227/954). Gufo does expose draft counters through the gateway request
  report, so no warning opt-in was needed.
- Negative control: the DFlash2 backend screened with `--route off` failed with
  `route off still drafted 1230 tokens (953 accepted)`, proving the counter
  check rejects a mismatched route.
- An initial 900-token coding budget was too small for the managed `medium`
  effort; the case now allows 2048 tokens and completes in about 27 s.

### Gufo load failure

Gufo refuses the target before any request:

```
Error loading model '.../orcarouter-...-Q4_K_M-00001-of-00003.gguf':
No text provider found for model architecture
```

The architecture metadata is not the cause. Both publishers declare
`general.architecture = qwen4exp`, and every `qwen4exp.*` key and value type is
identical to the Unsloth tuple. Gufo's `ProbeFlashNextGguf` also validates the
expert tensor formats of the split model and accepts only `Q4_K`, `Q5_K`,
`Q6_K`, `Q5_1`, and `Q8_0`. This conversion stores 24
`blk.N.ffn_down_exps.weight` tensors as `Q5_0`
(layers 6, 7, 9, 10, 12, 13, 15, 16, 18, 19, 21, 22, 24, 25, 27, 28, 30, 31,
33, 34, 36, 37, 39, 40), so the probe fails and the backend reports no
provider. The Unsloth conversion uses `Q4_K`/`Q5_1`/`Q5_K`/`Q8_0` experts and
passes the same probe.

The publisher MTP draft is not the problem: it probes as Flash-Next and fails
only on a context constraint when used as a target. Loading it as the draft for
this target is unreachable while the target cannot load. Adding `Q5_0` expert
support to Gufo would be a new engine and kernel claim with its own numerical
acceptance; it is not part of this slice.

The catalog therefore keeps only the two llama.cpp presets. The Gufo bundle,
Gufo preset and MTP-draft artifact were removed; the already downloaded draft
file stays on disk as user data.

### Decision

The plan retires the non-promoted Huihui 125B tuple only when both intended
routes pass. The Gufo MTP route is blocked by a target-format limit, so:

- **Huihui is not retired** and remains selectable and non-promoted.
- **OrcaRouter is not promoted and not default.** It stays an explicit
  llama.cpp option with a passing fail-fast screen.
- The three-seed coding gate on the llama.cpp route was not run: it cannot
  satisfy the two-route retirement rule, and running it would imply a
  promotion path this result does not have. It remains available if a later
  decision accepts a llama.cpp-only replacement.

