# Copy-first DFlash2 decode for Flash-Next

Dated 2026-11-22. Scope: regular Qwen3.8 Flash-Next Q4_K_XL on `gfx1151`,
F16 KV, four slots, 262144 pool, batch/microbatch 2048, DFlash depth three.
This record makes copy-first decoding the regular DFlash2 default and keeps
an explicit copy-opt-out preset.

## Mechanism

llama.cpp accepts an ordered speculative chain. `ngram-simple` proposes a
copy of the continuation after an exact 12-token history match, and the chain
falls back to `draft-dflash` when no match exists. The target still verifies
every proposed token, so greedy output is unchanged by construction. The
regular preset sets `speculative_ngram_first`; the opt-out preset omits it.
Both reuse the same target shards and Inco Q8_0 draft.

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

### Coding gate and output budget

The coding suite uses an 8192-token ceiling per Go task. At that ceiling the
copy-first and DFlash-only arms both REVIEW: the copy-first repair case spent
the whole budget in reasoning and returned no content, while the DFlash-only
repair case stopped after 90 tokens with no content. Both are non-graded
outcomes, not a PASS/FAIL difference.

A separate probe sent the same frozen repair prompt with a 32768-token
allowance through the gateway:

| Arm | finish | completion | reasoning chars | content chars | gen tok/s | drafts/token |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| copy-first | stop | 11563 | 41037 | 1588 | 30.45 | 1.48 |
| DFlash-only | stop | 10734 | 37856 | 989 | 30.11 | 1.28 |

Both submitted code, and both passed the real 71-case `go-merge-unique-v1`
grader. The earlier 12,164-versus-135 draft counts compared different output
lengths; drafts per generated token are in the same range. The 8192 ceiling
sits below Qwen's xhigh thinking length on this task, in both arms.

## Decision

Promote copy-first to the regular `-dflash2` default and add
`unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2-no-copy` as the
explicit opt-out. Both reuse the installed bundle and draft; no new download.
Greedy output is unchanged, the short and lifecycle suites pass, mixed
traffic is neutral, and the 32K coding probe passes the real grader.

The tracked coding suite's Go ceiling remains a separate maintenance issue:
8192 tokens is below the model's thinking length at xhigh, so those cases
REVIEW for either drafter. Raising it changes a frozen fixture and needs its
own provenance and baseline comparison; do not fold that into this change.

This is not a general speed claim. The pool of fixtures is small, the copy
gain depends on how much the continuation repeats, and the short suite is
not a broad coding-quality evaluation. Four-client throughput, near-limit
copy-heavy histories and non-Strix-Halo backends were not screened.

## Wall-clock follow-up (2026-11-23)

The promoted default was compared with the copy opt-out at a 32768-token
ceiling, xhigh, using the five tracked coding requests. Both arms ran one
round; the intended second round was skipped because the harness reused
filenames, so the medians have one observation per task.

| Task | Copy wall, s | DFlash-only wall, s | Copy grade | DFlash-only grade |
| --- | ---: | ---: | --- | --- |
| go-first | 351.3 | 376.5 | PASS | PASS |
| go-repair | 389.4 | 12.2 | PASS | REVIEW, no content |
| go-fresh-1234 | 799.6 | 941.7 | PASS | PASS |
| go-fresh-2026 | 687.3 | 613.3 | PASS | PASS |
| python-first | 202.4 | 161.8 | PASS | PASS |

Copy was faster on two tasks and slower on two. Its median was 389.4 s
against 376.5 s including the failed repair (+3.4%), or 494.9 s across the
four DFlash-only successes. On the four tasks both completed, copy was 2.5%
faster overall. Copy passed all five; DFlash-only abandoned the repair after
24 tokens.

Thinking-off repair: copy 16.8 s versus DFlash-only 27.1 s, both PASS.
Copy-heavy wall cells kept their decode gain (repeat 135 versus 36 tok/s;
code rewrite 74 versus 43). Mixed 32K and 100K stayed neutral (100K:
150.4 versus 146.2 s, prefill 688.9 versus 708.8 tok/s, decode 47.0 both).

The predeclared 5% regression rule was not met, but the result was a wash on
the default xhigh workload with a materially different sampled trajectory.
After review, copy-first was demoted from the default: the regular
`-dflash2` preset is DFlash-only again, and copy-first remains as the
experimental `-dflash2-copy` preset behind `PARACETAMOL_EXPERIMENTAL=1`.
The second round remains a limitation of this record, not a result.

The coding protocol advanced to `paracetamol.toy-coding.v2` (Go 32768,
Python 8192, new grader label and image). Both presets pass the v2 coding
suite on their first attempt.

## Evidence

`build/qfn-ngram-20261122/` retains the fixtures, arm logs, gateway reports,
short-suite output and image identity. The raw arm logs include the draft
proposal and acceptance counters.
