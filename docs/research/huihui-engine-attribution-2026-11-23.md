# Huihui engine attribution

Dated 2026-11-23. Scope: the same installed Huihui abliterated v2 QFN
UD-Q4_K_XL shards and BF16 projector under Gufo and llama.cpp on one
`gfx1151` host. This answers whether the earlier Huihui Gufo coding failure
was engine-specific and decides the Huihui Gufo route. It is a screen, not a
three-seed promotion gate.

## Evidence before the screen

The only Huihui coding evidence was under Gufo with MTP:

- `go-first` seed 42: FAIL. `finish=stop`, 13,796 generated tokens, the JSON
  object closed, `MergeSortedUnique` unclosed. The grader rejected the
  incomplete source. This was an early model stop, not a token-cap or
  transport truncation.
- `go-first` fresh seed 1234: PASS 71/71.
- `go-repair` seed 42: PASS 71/71.

No llama.cpp Huihui coding run existed. The llama.cpp Huihui records cover
retrieval and vision, not generated-code grading.

## Matched screen

Same target shards and projector, same `go-first` prompt, seed 42, first
attempt, `reasoning_effort xhigh`, managed sampling (temperature 1.0,
top_p 0.95, top_k 20, min_p 0.05, presence 0.0, repeat 1.0), 262144 context,
and the real 71-case CPU grader
`cc00190ffe005672cbe014e3a9aacd361d3ba3a1170cd220c4c1864518179fd7`.
Gufo used the tracked `r2` image
`61382562d1969576a05a9b5c987b17201eb266be5ffe9582cf2994b30e436661`.

| Arm | Engine/speculation | Wall | Generated | Grade |
| --- | --- | ---: | ---: | --- |
| A | Gufo MTP | 258.6 s | 13,796 | **FAIL** (compile) |
| B | Gufo AR, MTP off | 591.5 s | 17,476 | PASS 71/71 |
| C | llama.cpp plain, AR | 839.3 s | 18,395 | PASS 71/71 |
| D | llama.cpp DFlash2 | 574.9 s | 16,285 | PASS 71/71 |

Arm A reproduced the known early stop on the tracked image. Arm B removed
`PARACETAMOL_GUFO_MTP_MODEL` from the same managed command; its banner showed
`Speculation off` and `draft_n=0`. C and D used the ordinary llama.cpp gateway
with the managed policy.

## Conclusion

The failure is **specific to Gufo MTP on Huihui**, not to the Huihui GGUF, and
not to the non-speculative Gufo engine:

- Gufo AR passes the same seed that Gufo MTP fails.
- Both llama.cpp Huihui routes pass the same seed.
- Unsloth Gufo MTP already passes the same task and six coding seeds, so this
  is not a general Gufo MTP defect.

The exact cause of the Huihui-specific MTP degradation is not established.
The shared-Q8_0 head is the Unsloth head and works for Unsloth; this screen
does not separate head/target interaction from engine arithmetic. That is a
follow-up question, not a reason to keep the route.

## Decision

The Huihui Gufo preset and its Gufo bundle were removed from the managed
catalog. Gufo remains Unsloth-only. The shared MTP artifact stays because
Unsloth uses it. The Huihui llama.cpp presets and bundles are unchanged; D
passes this screen, but that is one seed, not a three-seed llama.cpp
acceptance.

This follows the user decision: an MTP-specific Huihui failure is a hard pass
for the Huihui Gufo route, not an AR-only fallback. Speed does not override the
result.

## Limits

- One seed and one task for arms C and D; one reproduced failure and one
  passing AR sample for A and B. The three-seed expansion was not run because
  the route is removed, not promoted.
- One host and one model tuple. No arithmetic or numerical-parity claim.
- Gufo renders its own Qwen template; llama.cpp uses the managed `qwen3.8`
  template. The screen does not separate template from engine/speculation.
- Arm B is a private experiment command, not a product flag. It used the same
  image, model, context, sessions, reasoning and sampling with MTP disabled.
- Private raw evidence is under `build/huihui-ab-20261123/`; it is not a
  tracked test input.

## Follow-ups

- If Huihui is to be promoted through llama.cpp, run the full three seeds for
  both coding tasks on the plain and DFlash2 routes.
- If the Huihui MTP interaction is ever investigated, keep the shared artifact
  and test a Huihui-specific head separately; do not weaken Unsloth MTP.
