# engine-smoke

`engine-smoke` is a fail-fast screen for one already-running Paracetamol
gateway. It detects gross faults in a few minutes — empty or truncated output,
wrong retrieval, a missing or repeated tool call, broken streaming, speculation
silently off, and a model whose code does not compile — before a long
acceptance run or after an engine, image, or content change.

It is not a quality gate, a drift baseline, or a ranking. Six cases cannot find
a quality tail; only the tracked acceptance suite can. Speed reported here is
informational.

## Requirements

- A running `paracetamol gateway` or `paracetamol run` session, already serving
  the model to screen.
- A local CPU-only sandbox image for the coding case, built once:

  ```sh
  podman build -t localhost/paracetamol-engine-smoke:grader \
    -f tools/engine-smoke/coding_fixtures/Containerfile \
    tools/engine-smoke/coding_fixtures
  podman image inspect --format '{{.Id}}' localhost/paracetamol-engine-smoke:grader
  ```

  The fixtures directory is the whole build context: the recipe copies nothing
  from the repository, so the image cannot inherit checkout files.

  The tool accepts only a full immutable `sha256:` image ID, never a tag, so a
  rebuilt or relabelled image cannot silently grade. The image carries a pinned
  Ubuntu base and a checksum-verified Go toolchain; generated code is never
  compiled or executed on the host.

## Usage

```sh
make engine-smoke
./build/engine-smoke run \
  --gateway http://127.0.0.1:7455/v1 \
  --model unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2 \
  --route dflash2 \
  --grader-image sha256:<image-id> \
  --out build/engine-smoke-20261124-dflash2
```

`--route` is `mtp`, `dflash2`, or `off` and must match how the model was
started. `--api-key-file` supplies a Bearer key when the gateway enables
authentication. `--timeout` bounds the measured cases (default three minutes)
and every case also carries its own budget. `--warmup` (default twenty
minutes) sends one tiny request first, because a gateway starts its backend
lazily and loading a 100 GiB target should not be charged to the identity
case; `--warmup 0` disables that request. `--effort` selects the native
thinking level for the measured cases (`low`, `medium`, `high`, or `xhigh`;
default `medium`); use a level the selected preset advertises. `engine-smoke
list` prints the cases without any request.

Exit status is 0 only when every case passes, 1 on a case failure, and 2 on
usage error. There are no retries.

## Cases

| Case | What it proves | Budget |
| --- | --- | ---: |
| identity | the requested model is advertised once and the gateway reports a single engine for it | 5 s |
| retrieval-4k | six exact values from a synthetic 300-record table | 30 s |
| literal-xml | one exact literal, with no tool call | 20 s |
| tool-once | exactly one `read` call, then the exact literal | 30 s |
| stream | SSE content, `finish_reason=stop`, and `[DONE]` | 20 s |
| coding-short | one JSON `code` object that compiles and passes a tracked oracle | 90 s |

The gateway lists every verified preset of the selected application, so the
identity case proves "one engine" from the authenticated status application
map, not from the length of `/v1/models`. A `dflash2` route additionally
requires the llama.cpp engine.

Requests are greedy (`temperature: 0`) so repeat runs are comparable. Thinking
is disabled only where speed matters and the answer is a literal; the literal,
tool, and coding cases run at the selected `--effort` level.

## Speculation evidence

Draft counters are read from the gateway, not from the completion body: the
gateway retains a closed subset of upstream timings and publishes them at
`GET /paracetamol/v1/requests/<id>`, keyed by the `X-Paracetamol-Request-ID`
response header. `mtp` and `dflash2` require non-zero drafted and accepted
tokens; `off` requires them absent or zero.

llama.cpp reports the counters through its timings block. If a backend exposes
none at all, the screen reports `unobservable` and fails unless
`--allow-unobservable-speculation` is passed, which records the limitation in
`result.json` instead of implying a verified counter check.

## Evidence

`--out` must not exist. The tool creates it and writes:

- `result.json` — tracked `paracetamol.engine-smoke.v1` results;
- `summary.txt` — one line per case;
- `requests.jsonl` — every request, response, and request ID;
- `sandbox/solution.go`, `harness.go`, `go.mod`, `sandbox.json` when the coding
  case ran, so a rejection can be inspected without re-running inference.

The screen never starts, stops, installs, or verifies a backend or content. It
is a manual pre-acceptance step; `tools/llama-acceptance` remains the quality
gate.
