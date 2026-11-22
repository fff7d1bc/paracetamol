# Copy-first DFlash2 decode for Flash-Next

Dated 2026-11-22. Scope: regular Qwen3.8 Flash-Next Q4_K_XL on `gfx1151`,
F16 KV, four slots, 262144 pool, batch/microbatch 2048, DFlash depth three.
This record adds an **optional** preset; the accepted DFlash2 preset and its
policies are unchanged.

## Mechanism

llama.cpp accepts an ordered speculative chain. `ngram-simple` proposes a
copy of the continuation after an exact 12-token history match, and the chain
falls back to `draft-dflash` when no match exists. The target still verifies
every proposed token, so greedy output is unchanged by construction. The
new preset sets `speculative_ngram_first` and reuses the same target shards
and Inco Q8_0 draft.

The llama.cpp feature is upstream, not a port from another engine. Copy
defaults are `size_n=12`, `size_m=48`, `min_hits=1`.

## Screen

Two new frozen 32K fixtures plus the accepted mixed retrieval requests, run
as cold single requests in the production entrypoint policy. The control is
the accepted DFlash2 tuple.

### Repetitive and coding fixtures, tokens/s

| Arm | repeat greedy | repeat sampled | coding greedy | coding sampled |
| --- | ---: | ---: | ---: | ---: |
| DFlash control | 37.0 | 36.5 | 48.7 | 47.2 |
| copy-first chain, defaults | **145.8** | **136.3** | **65.5** | **74.5** |
| copy only | 145.5 | 136.5 | 55.7 | 74.7 |
| copy-first, min_hits 3 + size_m 64 | 166.5 | 157.9 | 60.3 | 57.1 |
| copy-first, size_m 64 | 169.2 | 151.6 | 61.4 | 57.3 |

Greedy outputs of the control and the default chain were byte-identical on
both fixtures, in the raw harness and through the gateway. The tuned
parameters help the pure-copy cell and hurt the realistic sampled coding
cell, so the default parameters are the shipped choice.

### Gateway acceptance

Image `llama-cpp-ubuntu26.04-rocm10.1-e300919-r80`, ID
`e128034785b4ad5602e883e89a72128d5e2b15735d04e3b8e29cd3ca3e60894d`.

- Short suite: PASS, 12/12.
- Copy fixtures through the gateway: repeat 145/136, coding greedy 72-79,
  coding sampled 56-75. The sampled coding spread is expected: the draft
  distribution changes the sampled trajectory, and the text length differed.
- Mixed 32K: prompt 787.8/794.3 control vs 795.5/796.9 chain; generated
  38.4/38.3 vs 39.6/39.9. Neutral.
- Mixed 100K in the raw harness: generated 50.0 both arms; prompt within the
  observed drift. No 100K copy fixture was measured.

## Decision

Ship as the opt-in preset
`unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2-ngram`. Keep the
existing `-dflash2` preset byte-identical and keep the plain control. The
preset reuses the installed bundle and draft; no new download.

This is not a general speed claim. The pool of fixtures is small, the copy
gain depends on how much the continuation repeats, and the short suite is
not a broad coding-quality evaluation. Four-client throughput, near-limit
copy-heavy histories and non-Strix-Halo backends were not screened.

## Evidence

`build/qfn-ngram-20261122/` retains the fixtures, arm logs, gateway reports,
short-suite output and image identity. The raw arm logs include the draft
proposal and acceptance counters.
