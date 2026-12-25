# Paired gateway campaign

Use `llama-campaign` to decide whether to spend more time on a prepared
llama.cpp update. A is the baseline. B is the candidate. A new failure
puts B on hold after the matched control. The coordinator never builds
images, installs content, promotes a pin or starts a research campaign.

## Prepare and review

Follow [campaign steps 1–3](campaign.md) in separate clean source checkouts.
Use a trusted local specification. It names executables that run as the
operator. Require an idle, sufficiently large `gfx1151` host, one explicit
render node, rootless Podman, current receipts, both CPU-only grading images
and readable current-boot kernel logs. Leave existing gateways and workloads
alone. Only `run` and `resume` can start gateways or run inference.

In the coordinator checkout run `make llama-campaign`. This builds the
coordinator, `engine-smoke` and `llama-acceptance` side by side. Keep the
same binaries and checkouts for the campaign. Obtain immutable local image
IDs with `podman image inspect --format '{{.Id}}' IMAGE`. Use each build's
compiled controller below its own `build/`, with the corresponding image
repository and tag. Use absolute canonical paths. Exclude symlinks.

Create a private file such as `build/review.json`. Replace all example
paths, references and ID placeholders. This example assumes a narrow change.
Include every applicable build, startup and native result in the review.

```json
{
  "baseline": {
    "checkout": "/work/base",
    "controller": "/work/base/build/linux-amd64/bin/paracetamol",
    "image": "localhost/experiment:base",
    "image_id": "<full baseline image ID>",
    "checks": [
      {"gate":"build", "file":"/work/base/build/image.log", "status":"PASS"},
      {"gate":"cpu", "file":"/work/base/build/cpu.log", "status":"PASS"},
      {"gate":"native", "file":"/work/base/build/native.log", "status":"PASS"}
    ]
  },
  "candidate": {
    "checkout": "/work/next",
    "controller": "/work/next/build/linux-amd64/bin/paracetamol",
    "image": "localhost/experiment:next",
    "image_id": "<full candidate image ID>",
    "checks": [
      {"gate":"build", "file":"/work/next/build/image.log", "status":"PASS"},
      {"gate":"cpu", "file":"/work/next/build/cpu.log", "status":"PASS"},
      {"gate":"native", "file":"/work/next/build/native.log", "status":"PASS"}
    ]
  },
  "data_dir": "/work/verified-data",
  "render_node": "/dev/dri/renderD128",
  "port": 7455,
  "smoke_grader": "<full engine-smoke grader image ID>",
  "coding_grader": "<full llama-acceptance grader image ID>",
  "review": "Flash-Next logging change. No shared kernels, cache, attention, scheduling or Qwen4 changes.",
  "risks": ["normal"],
  "quiet_repeat": false
}
```

`checks` records **maintainer verdicts** on reviewed evidence. The runner
requires all three gates for each build and hashes distinct nonempty files
below the relevant source or coordinator `build/`. It cannot determine
numerical correctness or manifest coverage from arbitrary logs. Stop if
required evidence is missing. A documented native negative control can use
`"status":"FAIL"` with a precise `"known_issue"`. Any such candidate failure
needs the same baseline issue. A retained failure keeps the final result
open for review. The optional port defaults to 7455.

## Choose scope before timing

Record the changed paths and reasons for including or deferring checks in
`review`. The runner always pairs regular Flash-Next plain and DFlash2.
Use `normal`, `shared` or `unknown` alone, or combine the specific extra
risks. Review both upstream changes and carried patches.

| Risk | Selection |
| --- | --- |
| `normal` | Default Flash-Next matrix after ruling out broader impact |
| `history` | Add near-limit cold retrieval, population, repeat, edit and appends for cache, state or long-history changes |
| `prefill` | Add conditioned prefill for attention, scheduling, cache pressure or prompt-processing changes |
| `qwen4` | Add Qwen4 Q8_K_XL plain and experimental MTP smoke, xhigh, short and coding checks |
| `shared` or `unknown` | Include all extras for common kernels, speculative paths or uncertain impact |

For the usual [bounded Flash-Next refresh](../../docs/llama-cpp-maintenance.md#scope-of-a-bounded-refresh)
touching shared paths, use `"risks": ["history", "prefill"]` and describe
the deferred 35B coverage in `review`. Run any best-effort Qwen4 35B-A3B
[smoke](../engine-smoke/README.md) separately. Selecting `qwen4`, `shared`
or `unknown` includes the 35B groups in the same decision and a new miss
there will stop it.

For conditioned prefill only, include `"prefill_regression_percent": 10`
with the percentage replaced by the predeclared baseline tolerance in
0..100. The complete sequence includes cold 32K continuity, so the shorter
screen is omitted. Broad scope still leaves the separate release matrix open.

## Run and inspect

```bash
RUNNER=./build/linux-amd64/bin/llama-campaign
"$RUNNER" plan --spec build/review.json
"$RUNNER" run --spec build/review.json --out build/update-01
"$RUNNER" status build/update-01
"$RUNNER" resume build/update-01
```

`plan` probes local inputs, device, memory, journal, port and image labels.
It checks both receipt-backed inventories and templates without starting
workloads, downloading files or creating directories. Estimates cover both
arms on the selected host class. Builds, native checks and conditional
follow-ups are additional. There is no campaign timeout.

`run` repeats validation and freezes a new plan. Each observation uses a
fresh authenticated loopback gateway, ordinary HOME and lifecycle reservation,
four slots, one loaded allocation and one exact render node. Only the MTP
gateway opts into experimental presets. Normal gateway startup may regenerate
the managed router configuration. The coordinator never uses another
instance's stop socket or reclaims a container. It signals its own child,
waits for shutdown and verifies removal of the captured backend, absence of
owned instances and release of the listener. It removes the temporary key.
Kernel and 8 GiB available-memory guards cover startup through shutdown.

1. Run the existing smoke warm-up and seven greedy cases on every selected
   preset. Retain the original case budgets and CPU-only coding sandbox.
   Check the live image, backend, receipts, host, inventory and policy.
2. Run independent xhigh before strict short replay and protocol checks.
   Each further suite starts from a fresh gateway, a verified slot marker and
   a matched live preflight. Compare eligible completed pairs automatically.
3. Screen Flash-Next using 128K `perf-smoke`, then `prefill-32k` when selected.
   Both are diagnostics. Run the selected history and conditioned prefill
   gates, Flash-Next lifecycle, all selected coding arms with prescribed
   repairs and fresh seeds, then the 128K `perf` gate.
4. Collect timing per preset in uninterrupted ABBA blocks. The ordinary
   comparator checks actual windows, work and order. The 128K gate retains
   500 pp/s and 5 tok/s floors, 64 generated tokens and a 5% time/token
   limit. Set `quiet_repeat` only when a further quiet block is available.
   A noisy 128K timing REVIEW then schedules one additional ABBA. Retain
   both individual comparisons and the pooled comparison. A FAIL cannot
   trigger a repeat or be erased by one.

## Known failures and stopping

Omit `known` by default. To retain a specific prior miss, declare the exact
preset, suite, case and symptom in advance. For example, the following
top-level field describes a Qwen4 plain smoke case.

```json
{
  "known": [
    {"preset":"qwen4", "suite":"smoke", "case":"coding-short", "symptom":"empty-code-at-limit"}
  ]
}
```

This requires reasoning, empty visible code, no tools and a length finish
at exactly 2,048 generated tokens. For a strict short `off-replay-…`, history
or conditioned prefill exact-answer miss, use `answer-sha256:` followed by
the lower-case digest of the original visible answer, including whitespace.
For a saved single-choice response, use
`jq -j '.choices[0].message.content' CASE.response.json | sha256sum`.

A candidate miss must reproduce the fresh baseline case, request bytes,
input, cached and generated counts, reasoning presence and declared symptom.
A repaired case can continue. A different case, phase, symptom or previously
passing control triggers HOLD. Both originals remain in the record. After
a matched short failure, run diagnostic enumeration only on arms truncated
by fail-fast. This cannot qualify short. Additional thinking-off experiments
and root-cause research remain separate.

`status` verifies evidence offline and prints completed attempts, active
and elapsed time, follow-up and interrupted work, outstanding groups and the
decision. Record preparation and separately requested research time alongside
this output. The coordinator and both source checkouts hold private evidence
below `build/`. Keep the printed paths together. Never edit or add files to
a published attempt. Hashes detect drift in trusted local records.

| Result | Meaning |
| --- | --- |
| COMPLETE (0) | Selected checks finished without retained misses |
| REVIEW (2) | Selected checks finished with retained non-PASS evidence |
| HOLD (2) | New failure or comparison requires investigation. Remaining work is deferred |
| BLOCKED (1) | Infrastructure, guard, cleanup or evidence failure. Investigate before further work |
| Interrupted (130) | Inspect `status` before `resume`. Readable `status` itself exits 0 |

Interrupt once and allow cleanup to finish. `resume` verifies the frozen
plan, boot, inputs, tools and evidence. It reuses complete observations and
restarts interrupted stateful suites or incomplete timing blocks from the
beginning. It cannot undo a hold, replace scored coding work, adopt an
unverified process after a crash or splice timings. Preserve ambiguous
attempts for manual review. Use a fresh campaign if inputs change.

No runner result approves an update. Record the separate
[full source-update gates](../../docs/testing-and-release.md#llamacpp-source-update-acceptance),
including `all`, native numerical checks, integration and applicable hardware
coverage. Keep outstanding work deferred or BLOCKED.
