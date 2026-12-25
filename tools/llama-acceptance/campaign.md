# Inference-update campaign

This is the operational path for a bounded llama.cpp/ROCm inference-update
campaign, not a patch-maintenance manual. The
[source-update contract](../../docs/testing-and-release.md#llamacpp-source-update-acceptance)
owns acceptance; the [kit reference](README.md) owns fixture policy and evidence.
The checker automates requests, grading, guards and evidence. Use the
[paired campaign runner](runner.md) for a bounded decision on two prepared
`gfx1151` builds. Complete sections 1–3 first, then let the runner start its
own fresh gateways for the selected checks. Skip manual launches for those
observations. The rest of this runbook covers manual work and the full gate.
Keep installation, host changes and the final maintainer decision separate.

## 1. Freeze the plan and prerequisites

For a bounded selection, [estimate model coverage](model-coverage.md)
before preparing builds. Review each execution path, any full comparisons
due for rotation and the extra checks required by this change.

Start from clean, reviewed Git checkouts: one checker checkout and separate
baseline/candidate source checkouts at their full reviewed revisions. Preserve
unrelated work; do not reset an existing checkout. On each, inspect:

```bash
git status --short
git rev-parse HEAD
rg -n '^(ARG .*VERSION|ARG .*COMMIT|ARG .*UBUNTU_IMAGE)' Containerfile
rg -n 'llama-cpp-ubuntu' internal/application/registry.go
```

Record the source revisions, intended patch/tree identities, scope, applicable
hardware classes, normal-image build commands and expected native case manifests
in a private campaign ledger. Keep raw evidence below ignored `build/`; do not
publish hostnames, private addresses/paths, credentials or unrelated logs.
Read [upgrading](../../docs/upgrading.md#upgrade-llamacpp) before changing pins;
this procedure does not authorize an unreviewed source or patch update.

Predeclare a finite matrix and `PREFILL_TOLERANCE` (percentage in 0..100), based
on accepted baseline repeatability and the regression size of concern, before
candidate timing. Freeze model/draft/projector hashes and receipts, template,
samplers/effort, seeds/budgets, cache-conditioning procedure, worker count,
profile/render node, kernel/boot and observed power policy. Do not tune these
after a miss. Regular Flash-Next is primary; plain and DFlash2 are separate arms.

Arrange explicit permission, an idle sufficiently capable `gfx1151` GPU, exact
render node, current content receipts/licenses, rootless Podman, and readable
nonempty current-boot kernel journal. The checker requires effective OCI
mount/device metadata, not merely `HostConfig.Devices`. Its 8 GiB available-RAM
and kernel-journal guards stay enabled. Fault/reset, lost journal visibility,
reboot or capacity failure stops work as BLOCKED. Never evict somebody else's
workload or change swap, power, kernel, driver, permissions or security policy.

The [original qualification record](../../docs/research/llama-acceptance-kit-qualification.md)
retains retrieval failures and coding REVIEW. An `all` run can stop at
history before reaching prefill. For each new source closure, use the
[matching native manifests and GPU reset control](README.md#prepare-matching-source-native-probes).
The active manifests come from the pinned construction loops. Preserve prior
results under their own version. Keep missing gates BLOCKED, including QSA
qualification when active graph or physical-span evidence is absent.

During patch development, a non-qualifying
`check --suite short --diagnostic-continue` enumeration records every short
case after a known failure so it cannot hide the rest. It is diagnostic only:
the summary is marked, the command still exits non-zero on a failure, and
`compare` refuses it. Use it to choose the next investigation, then run the
normal fail-fast arms for the acceptance record.

The accepted 128K performance baseline is the r83 image: plain 739.60 pp/s /
20.25 tok/s decode, DFlash2 713.42 / 29.81, with a 5% relative gate and
500 pp/s / 5 tok/s floors. The manual workflow starts with Tier 0
`engine-smoke` and `perf-smoke` (<10 min). Tier 1 adds both presets' short
suite and one 128K perf observation (<1 h). Tier 2 adds lifecycle, coding
and the ABBA perf comparison (<3 h). Tier 3 covers the full campaign (<8 h).
The [paired runner](runner.md) covers the 128K floors with its full ABBA
block, records a shadow decision and continues the selected checks. Skip
the redundant manual timing screens when using it. See
[testing and release](../../docs/testing-and-release.md#fast-development-loop-and-release-gate)
and the [baseline record](../../docs/research/llama-cpp-performance-baseline-2026-11-25.md).

## 2. Build one checker and one grader

In the clean checker checkout, bootstrap without old `build/` artifacts:

```bash
make llama-acceptance
CHECKER="$PWD/build/linux-amd64/bin/llama-acceptance"
"$CHECKER" --help
"$CHECKER" self-test --source-only
sha256sum "$CHECKER"
```

Examples target Linux amd64. Record that exact hash as `CHECKER_SHA256`, the
fixture manifest identity and checker source revision. Use this **same binary**
for every normal arm and its offline comparison; matching fixture text alone
does not satisfy `ToolSHA256`. Do not rebuild it between arms. A necessary
checker/fixture correction starts a newly identified campaign, not a silent
continuation of old observations.

The current evidence contract is v6. Keep v1-v5 records unchanged as historical
evidence; fresh v6 observations are required for both image arms. It freezes
the speculative route separately from effort, hashes the performance and xhigh
scenario sources, and requires explicit cold/fixed-work execution evidence.

Follow [grader bootstrap](README.md#bootstrap-from-a-clone) to prepare/build
the pinned CPU image explicitly. Set `GRADER_IMAGE` to its full inspected
immutable ID, then run:

```bash
"$CHECKER" self-test --grader-image "$GRADER_IMAGE" \
  --out build/campaign-grader-selftest
```

Require all eight trusted/known-bad sandbox controls to pass. Save the image
manifest and result; reuse this same grader ID across arms. Missing packages,
compiler/confinement or cleanup failures are BLOCKED, not model misses. Do not
substitute a host compiler or run generated code outside the CPU-only sandbox.

Copy the frozen checker into a fresh directory below **each** source checkout's
`build/`, using the original absolute binary path as `FROZEN_CHECKER`:

```bash
mkdir -p build
mkdir build/campaign-checker
cp "$FROZEN_CHECKER" build/campaign-checker/llama-acceptance
CHECKER="$PWD/build/campaign-checker/llama-acceptance"
sha256sum "$CHECKER"
"$CHECKER" self-test --source-only
```

Check that each copied hash equals `CHECKER_SHA256`. Stop on existing destination
or a failed command; do not overwrite old evidence. Executable-relative checkout
discovery precedes the working directory, so invoking the original checker
from a different checkout would still select the wrong resources. Use the local
byte-identical copy for matching-source preparation and runs. Keep the catalog
and policy matched across arms; a changed inventory is not a matched comparison.

## 3. Build and qualify each normal source closure

Run [offline patch replay](../../docs/llama-cpp-patch-maintenance.md#2-replay-in-a-disposable-source-checkout)
with the matching checkout's checker and reviewed upstream object store.
Retain the per-patch evidence with the private campaign ledger.

For changes affecting native fixture APIs, convolution guards or supported HIP
objects, consider the [early compile check](compile-check.md) before the full
build. Record its time as preparation. A pass leaves this section required.

In each arm's source checkout, set `ARM=baseline` or `ARM=candidate` and
`NORMAL_IMAGE` to that checkout's ordinary llama.cpp reference from the registry
(including its reviewed current suffix). Use a fresh isolated namespace without
changing product, state or ownership identity:

```bash
make -B build
NAMESPACE="localhost/paracetamol-acceptance-$ARM"
ARM_IMAGE="$NAMESPACE:${NORMAL_IMAGE##*:}"
./paracetamol --no-config build llama-cpp --no-cache --image "$ARM_IMAGE"
podman image inspect "$ARM_IMAGE"
IMAGE_ID=$(podman image inspect --format '{{.Id}}' "$ARM_IMAGE")
make -B IMAGE_NAMESPACE="$NAMESPACE" \
  BIN_DIR=build/linux-amd64/campaign-controller/bin \
  BIN=build/linux-amd64/campaign-controller/bin/paracetamol build
CONTROLLER="$PWD/build/linux-amd64/campaign-controller/bin/paracetamol"
sha256sum "$CONTROLLER"
```

This builds the ordinary production target, not a trace/control image. The
existing build-only `--image` and compile-time `IMAGE_NAMESPACE` select it;
`run gateway` has no image-override flag. Never retag a production image or
overwrite the normal binary with a customized controller. Record final image
ID, source/dirty state, patched tree, controller hash and runtime closure.
Complete [Tier 1 and image/CPU checks](../../docs/testing-and-release.md#validation-tiers)
and the source-update `ldd`, offline and CPU startup checks before inference.
Save a separate raw tiny CPU router log for the [paired worker argument
check](runner.md#prepare-and-review) on both builds.
No build or CPU startup establishes GPU acceptance.

For **each** source closure, use
[matching-source native preparation/execution](README.md#prepare-matching-source-native-probes),
including `prepare-native --upstream-tests`. Compare installed library hashes
with that arm's final normal image before running probes. A matching upstream
commit/tag is not ABI identity. Native guards that reject a candidate require
deliberate source/fixture review; do not edit generated recipes or refresh hashes
until they pass. Keep native diagnostic image/probe identities separate from
normal performance images. Follow the
[native gates](../../docs/testing-and-release.md#native-build-regression-gates)
for expected cases, full-model state, cache types and applicable backend checks.
Use the separate [trace/control protocol](trace.md) for dispatch/physical-span
qualification, never for normal timing. source controls and real grader
negative controls qualify detectors; compiling them alone does not qualify them.

## 4. Start, warm and inspect one ordinary gateway

Repeat this section for every new image/model observation. `DATA_DIR` is the
existing absolute verified data root; `PROFILE` is the reviewed hardware profile
(currently `strix-halo` for this frozen fixture), and `RENDER_NODE` is its exact
selected device. `GATEWAY_URL=http://127.0.0.1:7455/v1` is the local test endpoint.
Check the port is free and no other gateway owns the shared local reservation.
Have its owner stop any incumbent normally; do not reclaim it.

In another terminal, from the selected source checkout, run in the foreground:

```bash
"$CONTROLLER" --no-config run gateway \
  --application llama-cpp --profile "$PROFILE" --render-node "$RENDER_NODE" \
  --data-dir "$DATA_DIR" --listen 127.0.0.1 --port 7455 \
  --backend rocm --models-max 1 --slots 4 --statistics=false
```

`--no-config` ignores the optional file, not environment variables: inspect and
resolve inherited `PARACETAMOL_*` settings first, particularly API-key settings.
The example assumes no key. If authentication is selected, use the reviewed
private key file with gateway `--api-key-file`, checker
`--gateway-api-key-file`, status and curl authentication; never print the key.

In the request terminal select one model explicitly, then warm it through the
gateway. This is bounded by an output budget, not an arbitrary inference deadline;
curl's connect timeout only bounds connection establishment. Samplers are omitted
so the real gateway defaults are exercised:

```bash
MODEL=unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl
curl --fail-with-body --silent --show-error --connect-timeout 5 \
  "$GATEWAY_URL/chat/completions" -H 'Content-Type: application/json' \
  --data "{\"model\":\"$MODEL\",\"messages\":[{\"role\":\"user\",\"content\":\"Reply READY.\"}],\"reasoning_effort\":\"none\",\"max_tokens\":128,\"stream\":false}"
"$CONTROLLER" --no-config status gateway --gateway-url "$GATEWAY_URL"
curl --fail-with-body --silent --show-error --connect-timeout 5 --max-time 10 \
  "${GATEWAY_URL%/v1}/paracetamol/v1/status"
podman ps --no-trunc
```

Wait for idle. Set `CONTAINER_ID` to the inspected full ID of this gateway's
already-running llama.cpp backend, not a reusable name or router-worker PID:

```bash
podman container inspect "$CONTAINER_ID"
podman image inspect "$IMAGE_ID"
podman top "$CONTAINER_ID" pid hpid args
"$CHECKER" preflight --gateway-url "$GATEWAY_URL" \
  --container-id "$CONTAINER_ID" --image-id "$IMAGE_ID" \
  --data-dir "$DATA_DIR" --model "$MODEL"
```

Inspect the `io.github.fff7d1bc.paracetamol` labels: `.managed=true`,
`.application=llama-cpp`, `.role=gateway-backend`, the current `.gateway.instance`
matching raw status `instance_id`, and its `.launch` nonce. Confirm inspected image,
mounts/devices, worker arguments/template and plain/DFlash selection. Preflight
revalidates this binding, receipts, readable effective OCI metadata and policy;
it loads nothing, runs no inference and creates no output. Require its PASS.
The enforced policy is ROCm, F16 K/V, four slots sharing 262144 tokens,
batch/microbatch 2048, plain speculation off or greedy DFlash2 depth three.
These capacities are not observed cache occupancy or evaluated token counts.

## 5. Run explicit arms, retaining non-PASS evidence

For a fresh normal baseline plain observation:

```bash
"$CHECKER" check --gateway-url "$GATEWAY_URL" \
  --container-id "$CONTAINER_ID" --image-id "$IMAGE_ID" \
  --data-dir "$DATA_DIR" --model "$MODEL" --suite all \
  --grader-image "$GRADER_IMAGE" \
  --prefill-regression-percent "$PREFILL_TOLERANCE" \
  --out build/campaign-baseline-plain-1
```

For DFlash2 set `MODEL=unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2`,
warm/inspect/preflight again and use `build/campaign-baseline-dflash2-1`.
Candidate commands use that source checkout/controller/image and fresh
`campaign-candidate-*` paths. Never reuse a completed directory, append a note
inside it or edit manifests. Preserve failed/partial responses and all coding
attempts. The helper hashes its evidence and supplies effective sampler sources,
correlated reports, native counters and guards; reports alone omit response text.

For the DFlash2 xhigh daily-driver scope, select and inspect that exact preset,
then run its independent screen with the same explicit backend identities:

```bash
MODEL=unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2
"$CHECKER" check --gateway-url "$GATEWAY_URL" \
  --container-id "$CONTAINER_ID" --image-id "$IMAGE_ID" \
  --data-dir "$DATA_DIR" --model "$MODEL" --suite xhigh \
  --out build/campaign-baseline-dflash2-xhigh-1
```

Run the matching candidate into a fresh candidate path. The screen has four
cases and six requests: xhigh marker, JSON/SSE nested tool replay, and substantial
exact-sequence generation. Existing `--suite coding` supplies separate xhigh
Go/Python coverage with the CPU grader. Retain every thinking-off failure;
a scoped xhigh PASS neither repairs `short` nor completes source acceptance.

`all` is fail-fast, not a promise to reach every suite. A known baseline history
FAIL leaves later prefill unexecuted and cannot produce a green comparison.
Stop the acceptance sequence and classify/narrow the failure. Independently
authorized diagnostics may use `--suite xhigh`, `lifecycle`, `coding`, `history` or
`prefill` with the same explicit flags and fresh `build/campaign-diagnostic-*`
paths after confirming safe prerequisites. They preserve their own evidence;
they do not resume/repair `all`, erase its FAIL or waive a missing gate.

`all` does not include the 128K `perf` suite. Run the gate separately for the
baseline and candidate image:

```bash
"$CHECKER" check --gateway-url "$GATEWAY_URL" \
  --container-id "$CONTAINER_ID" --image-id "$IMAGE_ID" \
  --data-dir "$DATA_DIR" --model "$MODEL" --suite perf \
  --perf-regression-percent 5 \
  --out build/campaign-baseline-plain-perf-1
```

Use fresh `perf` observations for both presets and both images in an
ABBA/BAAB order (at least two per arm), then `compare` the matching perf runs.
The pooled time per prompt or generated token may increase by at most 5%
against the accepted image; the case fails below 500 pp/s or 5 tok/s. A
within-image spread above the tolerance or disagreeing order directions is REVIEW/BLOCKED, not an
acceptance claim. The perf prompt is a cold 128K synthetic document with
thinking off and exactly 64 generated tokens. Comparison requires identical
request bytes and explicit matching input/new-prompt work with zero cached
tokens. Each speculative performance sample and substantial xhigh generation
must retain generated work and the full drafted/accepted/verification tuple
from its own correlated report, with positive drafting and acceptance.
Comparison rejects missing or inconsistent verification work and accepted
counts above generated work. Tiny answers may omit the entire tuple, but
supply no execution proof.
Plain, DFlash2, experimental copy-first and MTP identities stay separate;
copy-first aggregate counters do not isolate DFlash's contribution. Performance
summaries are timing probes, not task oracles or xhigh throughput evidence.

Run the `prefill` diagnostic in its own gateway observation, or before
`short`/`lifecycle` requests on the same gateway. The 32K cold retrieval case
can change on the unchanged baseline when it follows earlier slot work; a
fresh gateway restores it. Preserve such an ordering failure as evidence.

Coding misses/output ceilings are REVIEW, with the fixed first attempt, repair
and fresh seeds retained. Review matched attempts for deterioration; an inherited
limitation may be documented without relabelling REVIEW as PASS. Persistent
baseline failure is non-discriminating. Strict replay/retrieval errors remain
FAIL; do not transfer coding's REVIEW classification to them.

## 6. Counterbalance and compare only complete matched evidence

When correctness/prerequisites allow continuation, predeclare this order for
normal image timing, restarting only your foreground gateway between observations
and repeating warm/inspection/preflight. Run the image sequence separately for
each variant; do not mix plain and DFlash2 into one comparison:

| Variant | Image order | Fresh output suffixes |
| --- | --- | --- |
| plain | baseline, candidate, candidate, baseline (ABBA) | baseline-plain-1, candidate-plain-1, candidate-plain-2, baseline-plain-2 |
| DFlash2 | baseline, candidate, candidate, baseline (ABBA) | baseline-dflash2-1, candidate-dflash2-1, candidate-dflash2-2, baseline-dflash2-2 |

If comparing **variants** as a separate experiment, hold one image fixed and
counterbalance plain/DFlash2/DFlash2/plain. Do not infer a speculation effect
from an image ABBA sequence. The comparator requires the same model identity;
do not feed mixed variants to it. Report variant observations separately.

Set `BASELINE_RESULTS` and `CANDIDATE_RESULTS` to the absolute respective source
checkout `build/` paths. After complete matched runs, compare offline:

```bash
"$CHECKER" compare \
  --baseline "$BASELINE_RESULTS/campaign-baseline-plain-1" \
  --baseline "$BASELINE_RESULTS/campaign-baseline-plain-2" \
  --candidate "$CANDIDATE_RESULTS/campaign-candidate-plain-1" \
  --candidate "$CANDIDATE_RESULTS/campaign-candidate-plain-2"
```

Repeat separately with the four `dflash2` paths. Require identical tool/grader,
fixtures, inventory, content, effective policy, same-boot hardware observations
and work-count/conditioning inputs. At least two usable observations per arm
are necessary. Changed inputs, incomplete arms, quality failures, missing timing
or equivocal intervals cannot establish accepted performance. Inspect prefill,
decode, HTTP wall time, cached/new work and draft acceptance separately; genuine
overlap throughput requires total generated tokens divided by total wall time.
Neither `all` nor `compare` approves the whole source update.

## 7. Close and hand off

For a paired run, [save the verified outcome](runner.md#save-the-outcome)
and keep rejected candidates in the dated record. Review any proposed
rotation only after deciding which update to adopt.

Interrupt only the foreground gateway you started (Ctrl-C in its terminal),
wait for clean exit, and verify its exact captured child is removed and its
listener gone. Never kill a remembered PID, remove by reusable name, prune,
delete persistent content or bypass the ownership reservation. The checker owns
only private evidence and exact-owned CPU grading containers, not that gateway.
Keep images/evidence for investigation; back up irreplaceable results before
`make clean`, which removes `build/`.

Start every applicable ledger row as BLOCKED; attach commands, expected/observed
counts and evidence paths before assigning PASS/FAIL/REVIEW. Include native
numerical/state/reset/dispatch, complete plain/DFlash2 suites and controls,
repeated performance, CPU/image/offline checks, direct CLI/router and both API
endpoints, dense-model reply/tool smoke, overlapping throughput and applicable
cross-hardware acceptance. Link the
[full contract](../../docs/testing-and-release.md#llamacpp-source-update-acceptance)
instead of treating this kit's Chat Completions coverage as all integration gates.
Only PASS exits zero; completed non-PASS exits two, setup/execution errors one,
interruption 130. Record the individual meaning, not just an exit code.

Final handoff: `baseline/candidate source+tree+image; checker/fixture/grader
identities; scope/hardware; PASS evidence; FAIL/REVIEW observations; BLOCKED or
deferred gates and next discriminating check; private evidence/backup location;
exact gateway/container cleanup state; maintainer decision and deployment state`.
Keep that public summary host-neutral. Full acceptance remains deferred while a
required gate is missing, even if selected automated operations pass.
