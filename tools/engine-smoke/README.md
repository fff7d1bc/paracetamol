# engine-smoke

`engine-smoke` is a fail-fast screen for one already-running Paracetamol
gateway. It detects gross faults in a few minutes — empty or truncated output,
wrong retrieval, a missing or repeated tool call, broken streaming, speculation
silently off, and a model whose code does not compile — before a long
acceptance run or after an engine, image, or content change.

It is not a quality gate, a drift baseline, or a ranking. Seven cases cannot find
a quality tail; only the tracked acceptance suite can. Speed reported here is
informational.

## Requirements

- A running `./paracetamol run gateway` session, already serving
  the model to screen.
- A local CPU-only sandbox image for the coding case, built once:

  ```sh
  podman build -t localhost/paracetamol-engine-smoke:grader \
    -f tools/engine-smoke/coding_fixtures/Containerfile \
    tools/engine-smoke/coding_fixtures
  GRADER_IMAGE=$(podman image inspect --format '{{.Id}}' localhost/paracetamol-engine-smoke:grader)
  ```

  The fixtures directory is the whole build context: the recipe copies nothing
  from the repository, so the image cannot inherit checkout files.

  The tool accepts a full immutable image ID with an optional `sha256:` prefix, so a
  rebuilt or relabelled image cannot silently grade. The image carries a pinned
  Ubuntu base and a checksum-verified Go toolchain; generated code is never
  compiled or executed on the host.

## Usage

```sh
make engine-smoke
./build/linux-amd64/bin/engine-smoke run \
  --gateway http://127.0.0.1:7455/v1 \
  --model unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2 \
  --route dflash2 --effort xhigh \
  --grader-image "$GRADER_IMAGE" \
  --out build/engine-smoke-dflash2-xhigh
```

`--route` is `mtp`, `dflash2`, or `off` and must match how the model was
started. For the Qwen3.8-Flash-Next-125B regression screen, start the ordinary
gateway with DFlash2 at draft depth 3 and use `--route dflash2 --effort xhigh`.
Run the plain model separately with `--route off --effort xhigh` and a new
output directory. Record the gateway startup configuration and immutable image
identity alongside both results: this screen observes actual drafting but the
request-report API does not expose configured draft depth. The example binary
path is for Linux amd64; other host architectures use their platform directory.

`--api-key-file` supplies a Bearer key when the gateway enables authentication. `--timeout` bounds the measured cases (default three minutes)
and every case also carries its own budget. `--warmup` (default twenty
minutes) requires an exact `OK` completion with `finish_reason=stop` first,
because a gateway starts its backend lazily and loading a 100 GiB target
should not consume the measured-case budget; `--warmup 0` disables that request. `--effort` selects the native
thinking level for the measured cases (`low`, `medium`, `high`, or `xhigh`;
default `medium`); use a level the selected preset advertises. `engine-smoke
list` prints the cases without any request.

Exit status is 0 only when every case passes, 1 on a case failure, and 2 on
usage error. There are no retries.

## Cases

| Case | What it proves | Budget |
| --- | --- | ---: |
| identity | the requested model is advertised once and the gateway reports a single engine for it | 5 s |
| prefill-marker | exact `SLOT_INIT_0_271828` from the acceptance prefill initializer, before expensive cases | 20 s |
| retrieval-4k | six exact values from a synthetic 150-record table | 30 s |
| literal-xml | one exact literal, with no tool call | 20 s |
| tool-once | exactly one `read` call, then the exact literal | 30 s |
| stream | SSE content, `finish_reason=stop`, and `[DONE]` | 20 s |
| coding-short | one JSON `code` object that compiles and passes a tracked oracle | 90 s |

The gateway lists every verified preset of the selected application, so the
identity case proves "one engine" from the authenticated status application
map, not from the length of `/v1/models`. A `dflash2` route additionally
requires the llama.cpp engine.

The marker preserves the acceptance initializer's exact prompt, seed 42, slot
0, disabled prompt cache, no thinking and 128-token cap. It is the first
inference request after warmup; identity performs only read-only metadata
queries. A wrong marker stops the screen before retrieval or coding.

Requests are greedy (`temperature: 0`) so repeat runs are comparable. Thinking
is disabled only where speed matters and the answer is a literal; the literal,
tool, and coding cases run at the selected `--effort` level.

## Speculation evidence

Every completion must carry one valid `X-Paracetamol-Request-ID` and one
matching gateway instance header. IDs must be unique. Before another case
runs, the screen correlates the completed request report with the startup
instance and inventory, requested model, llama.cpp application, streaming
mode, successful outcome, finish metadata and requested reasoning effort.
Only the bounded report-publication poll repeats; inference never retries.

Draft counters come from `GET /paracetamol/v1/requests/<id>`, not the
completion body. Generated-token counts must be present and positive.
The shared validator in `tools/internal/draftcheck` rejects partially missing,
negative or inconsistent draft tuples immediately. Accepted tokens cannot
exceed drafted or generated tokens. Accounted verification steps must be
positive when drafting occurs and cannot exceed drafted or generated work.
The saved correlated reports preserve those counts; absent tuples remain
absent. Accounted steps do not count every verification attempt or checkpoint
replay.
Upstream omits all draft fields when no drafting occurred, which is permitted
for tiny warmup, marker and literal requests. For `mtp` and `dflash2`, the
meaningful `coding-short` request at the selected `--effort` must expose
drafted, accepted and verification counters; drafting and acceptance must
both be positive. Drafting only on `none` requests cannot pass an `xhigh`
screen. The plain `off` route requires draft counters absent or zero.
There is no unobservable-counter bypass.

## Evidence

`--out` must not exist. The tool creates it and writes:

- `result.json` — tracked `paracetamol.engine-smoke.v2` results;
- `summary.txt` — one line per case;
- `requests.jsonl` — first-attempt requests, responses, response headers,
  request IDs and correlated gateway reports, including failed attempts;
- `sandbox/solution.go`, `harness.go`, `go.mod`, `sandbox.json` when the coding
  case ran, so a rejection can be inspected without re-running inference.

The shared Go types for `result.json` are in `tools/internal/smokereport`.
Failed cases can include a `failure` field. The value `answer` means the request
was correlated successfully and an explicit answer/code oracle rejected it,
including a generated-token ceiling. `infrastructure` covers timeouts,
interruption, grading setup or confinement problems, invalid transport or
report evidence, missing observability, and uncertain failures. Passed and
skipped cases omit this field. Older v2 reports may lack it. Treat an absent
or unknown value as unclassified. The field does
not change the first-attempt failure or authorize retries. Stop further model
requests on infrastructure failures.

The screen never starts, stops, installs, or verifies a backend or content. It
is a manual pre-acceptance step; `tools/llama-acceptance` remains the quality
gate.
