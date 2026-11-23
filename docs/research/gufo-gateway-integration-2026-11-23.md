# Gufo explicit gateway integration

Dated 2026-11-23. Scope: source-built Gufo v0.35.0 with MTP served through the
ordinary Paracetamol gateway on one `gfx1151` host, regular Unsloth QFN only.
This is an explicit, experimental route: Gufo is not discovered, not the
default, and not available through `auto/` or a suffix-free route. llama.cpp
remains the default engine.

## Build and selection

The tracked image is
`localhost/paracetamol:gufo-ubuntu26.04-rocm10.1-0260e11-r2`, ID
`61382562d1969576a05a9b5c987b17201eb266be5ffe9582cf2994b30e436661`.
The entrypoint now accepts the qualified served name
`gufo/unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl`; a bounded bypass probe
confirmed that gufo accepts a `/` in `--served-model-name`. The backend exposes
`/health` and `/v1/models`.

`run gateway -a gufo` freezes exactly that one model. Discovery remains
llama.cpp-only, and Huihui is not in the gateway inventory. A gateway process
serves one engine: `-a llama-cpp` or `-a gufo`; switching requires a restart.
A request for a known model of the other engine returns `409
engine_not_selected` naming the running engine and the restart command, for
example:

```json
{"error":{"code":"engine_not_selected","message":"The gateway is serving llama.cpp; restart with ./paracetamol run gateway -a gufo to serve this model.","type":"invalid_request_error"}}
```

The reverse direction names `gufo` and `-a llama-cpp`. Unknown IDs and
same-engine unexposed IDs such as `gufo/huihui-...` remain `404
model_not_found`. The gateway starts no backend before the first request.

## Frozen long-context matrix

All nine v2 cells at each depth, through the gateway, with the managed policy.
Zero oracle errors and zero protocol errors in every cell.

| Depth | Cold | Repeat | Append | Late edit | Timing cold/warm | Literal XML | Tool | Tool SSE |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 32K | 22.9 s | 4.6 s | 5.8 s | 8.8 s | 5.5 / 5.1 s | 3.7 s | 11.3 s | 11.6 s |
| 131K | 86.8 s | 11.0 s | 6.6 s | 25.0 s | 19.1 / 5.5 s | 3.7 s | 11.3 s | 11.6 s |
| 247K | 163.1 s | 12.5 s | 8.9 s | 121.3 s | 33.7 / 6.0 s | 3.7 s | 11.2 s | 11.6 s |

Retrieval values were exact at every depth. The 247K cold prompt was 247,241
tokens. The cross-probe wrote its raw evidence to
`build/gw-acceptance/unsloth-{32768,131072,247000}-gw/`.

## Coding gate

Two tasks, three predeclared seeds each, first attempt only, graded by the
real 71-case CPU grader. All six passed.

| Task | Seed | Wall | Generated | Grade |
| --- | ---: | ---: | ---: | --- |
| `go-first` | 42 | 415.2 s | 21,801 | PASS |
| `go-first` | 1234 | 531.9 s | 27,669 | PASS |
| `go-first` | 2027 | 238.2 s | 12,022 | PASS |
| `go-repair` | 42 | 64.7 s | 3,261 | PASS |
| `go-repair` | 1234 | 428.5 s | 22,589 | PASS |
| `go-repair` | 2027 | 63.5 s | 4,041 | PASS |

Each response was a single JSON object with the complete Go source. This clears
the predeclared three-seed gate for the regular preset. It does not promote
Gufo: the route remains explicit-only, and the formal experimental switch is
still deferred.

Huihui was not exercised through the gateway. Its earlier direct coding
failure remains REVIEW. A later matched screen found the failure was specific
to Gufo MTP; the Huihui Gufo preset was removed entirely. See the
[engine attribution](huihui-engine-attribution-2026-11-23.md) record.

## Concurrency and cancellation

At 262144 context one Gufo session needs about 9.5 GiB of device state. Four
sessions need about 38 GiB; only 28.9 GiB was available, and the backend
correctly refused to load:

```text
text runner request-state claim exceeds state capacity: 4 sessions at
262144-token context need 10214609236 bytes (9.5 GiB) each, but only
31029407744 bytes (28.9 GiB) of device memory is available
```

The gateway therefore defaults an unset `--slots` to one session at full
context. An explicit higher value remains the operator's choice and can fail
in the same way.

Four clients were sent through one session:

| Round | Cache | Group wall | Aggregate | Per client |
| --- | --- | ---: | ---: | --- |
| Cold | 0 | 13.22 s | 38.7 tok/s | 3.1–13.2 s |
| Repeat | 2,292 tokens each | 8.63 s | 59.3 tok/s | 2.0–8.6 s |

The round is queued, not four parallel sessions. The earlier direct
four-session 32K test (84.9 tok/s with prefix reuse) is not a gateway number.
Cancelling a long request left the session usable: the next non-thinking
request returned `OK` with no reasoning tokens.

## Reports, status and confinement

A successful request reported `model=gufo/unsloth-...`,
`application=gufo`, input/output/cached tokens, and backend timings with
`draft_tokens` and `draft_accepted_tokens`. The report has no
`draft_verification_steps` field, and the gateway did not synthesize one.
Status reported the allocation `gufo`, `loaded` for the qualified model,
256K configured/effective context, and no llama.cpp models.

The backend container was read-only, capability-free, with
`no-new-privileges`, the exact render node and `/dev/kfd`, a pasta network,
and one ephemeral loopback publication (`127.0.0.1:42461 -> 8080`). Shutdown
removed the exact owned container. A running gateway refused a direct
`run gufo server --detach` through the retained local-operation reservation;
the lifecycle preflight also refuses a managed container of the other engine.

## Decision and limits

- The regular Unsloth gateway route clears the frozen matrix and three-seed
  coding gate. It remains explicit-only and experimental by policy; no
  default, discovery or `auto/` route is added.
- Huihui remains direct-only and REVIEW.
- The four-client evidence is a queued one-session run, not a four-session
  throughput result. A four-session gateway run requires a lower context or
  more device headroom, which this slice does not add.
- No Maki export, promotion, NPU, dense 27B or full-source acceptance is
  claimed.
- The wider system gate still notices that the pre-existing
  `TestInstallDryRunDoesNotIndexOrHashLocalMirror` inotify test can fail under
  full-suite load and pass in isolation; it is unrelated to Gufo.

## Later update: plain model IDs

The Gufo gateway model IDs were later changed from `gufo/<preset>` to the plain
preset ID. The measurements above used the qualified spelling and remain
dated evidence. The current gateway and application guides describe plain IDs
and engine selection by `-a` or a client-side provider slug.
