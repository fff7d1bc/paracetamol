# llama.cpp DFlash2 confidence-cut screen

Dated 2026-11-23. Scope: the managed regular Flash-Next target with the
Inco DFlash2 head on `gfx1151`, comparing the current `draft-dflash` path
with upstream `draft-dflash2` and its selector-confidence cutoff
(`--spec-draft-p-min`). No product change.

## Why

The maintained gufo engine uses a DFlash2 selector-confidence cut and
reports much faster thinking-heavy decode. llama.cpp already implements the
cut for `draft-dflash2`: it softmaxes the selector row at the argmax and
truncates the draft when the argmax confidence falls below `p_min`
(`common/speculative.cpp`). The managed preset selects `draft-dflash` and
never reads the selector, so the cut was never active.

## Setup

Image `llama-cpp-ubuntu26.04-rocm10.1-e300919-r80`. The draft model is the
managed Inco Q8_0 head. The direct server used the production entrypoint
policy with an empty managed speculative type and a later explicit tuple:
`--spec-type draft-dflash2 --model-draft ... --spec-draft-n-max 3
--spec-draft-sampling greedy --spec-draft-p-min {0,0.7}`.

Requests: the two tracked 32K coding prompts with an explicit greedy target
(`temperature 0`, `top_k 1`, seed 42), plus the mixed 32K and copy fixtures.

## Results

Greedy coding requests, one sample each:

| Arm | Task | Wall, s | Completion | Content chars | Drafts | Decode tok/s |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| control, `draft-dflash` | go-first | 599.2 | 21,484 | 2,047 | 23,214/13,745 | 35.9 |
| control, repeat | go-first | 601.4 | 21,484 | 2,047 | 23,214/13,745 | 35.8 |
| `draft-dflash2`, p_min 0.7 | go-first | 883.9 | **32,768** | **0** | 22,151/20,479 | 37.1 |
| control | go-repair | 166.0 | 5,751 | 1,360 | 5,958/3,764 | 37.2 |
| `draft-dflash2`, p_min 0.7 | go-repair | 333.4 | 10,284 | 1,851 | 6,464/5,704 | 31.9 |

The repeat control is byte-for-byte identical in completion, content and
draft counts, so the greedy target is deterministic in this setup.

Mixed 32K, repeat and code-rewrite cells stayed within noise (mixed 43.7 vs
42.9 s; repeat 127.7 vs 127.1 s; code rewrite 67.5 vs 67.2 s). The cut
raised draft acceptance but produced longer thinking trajectories.

`draft-dflash2` with `p_min 0` matched the control exactly on the sampled
fixtures, so the type switch alone is inert; the cutoff changes behavior.

## Decision

Do not enable the confidence cut. It changes the deterministic greedy
output on `go-first`, exhausts the 32K budget with no visible answer, and
increases wall time on both coding tasks despite fewer proposals. That is a
correctness/behavior regression, not a speed win.

The managed preset stays on `draft-dflash` with no cutoff. This does not
change the accepted image, catalog or default.

## Possible upstream issue

With a deterministic greedy target, speculative verification should produce
the same accepted tokens regardless of draft length. The cutoff changing the
output suggests a verifier or sampler-state interaction in the
`draft-dflash2` cutoff path when `p_min > 0`. This record does not isolate
the cause and does not claim a general upstream bug; it is a reason not to
use the cutoff here.

## Limits

- Two coding prompts, one seed, one head and image.
- Direct server, not the gateway; the greedy request fields are explicit.
- The sampled-target arms were confounded by trajectory changes and are not
  used for the decision.
