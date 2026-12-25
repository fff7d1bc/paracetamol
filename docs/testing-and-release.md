# Testing, source-revision acceptance, and housekeeping

Validation is layered so ordinary development on a host without suitable
target GPU capacity remains useful without pretending it replaces
target-hardware acceptance.

## Development and deployment

The checkout launcher keeps binaries, module and build caches, temporary
files and telemetry state below the ignored `build/` directory. `make build`
is the normal incremental path. Force the ordinary binary through publication
with `make -B build` before finishing Go or Makefile changes. `make clean`
removes only the repository's anchored `build/` tree.
It refuses a symlink or non-directory at that path before changing permissions
or deleting anything. Read-only Go cache files inside a real build directory
are made owner-writable before removal; an absent build directory is a no-op.

Normal builds use CGO, glibc and the host NSS resolver. They require a C
compiler and glibc development headers. `make static` explicitly builds the
optional pure-Go binary. It supports DNS and `/etc/hosts`, but not NSS-only
name sources such as mDNS. The optional native-Linux `make race` also uses CGO.

Normal commands use `GOTOOLCHAIN=local`, so the installed Go toolchain must
satisfy `go.mod`. Use `make GOTOOLCHAIN=auto -B build` only when automatic
toolchain selection is intentional. Its Go state stays below `build/`.

Go commands and `gofmt` use `build/go-config` as their configuration directory,
including the launcher's platform probes. This confines Go telemetry using its
default local-only mode rather than relying on ineffective `GOTELEMETRY`
environment overrides. It does not change the user's global Go configuration.
The application and test binaries retain the caller's original
`XDG_CONFIG_HOME`. Tests run fresh while reusing compiler caches, because the
Go driver's isolated environment is not the test process's config environment.
A clean-only invocation skips Go probes and does not recreate build state.

### Transfer a source checkout

For ordinary image builds and application execution, a Git-free source copy
is supported. To copy one without transferring repository-local binaries or
Go caches, use:

```bash
rsync -a -n -v --progress --delete \
  --exclude=/.git --exclude=/build/ --exclude=/archive/ --exclude=/local-content/ \
  --exclude='__pycache__/' --exclude='*.py[cod]' \
  /absolute/source-checkout/ gateway.example:src/paracetamol/
```

`gateway.example` and the paths are examples. This is a dry run for a
dedicated deployment directory, not a contribution or user-update workflow.
Review every deletion and transfer, then remove `-n` only when that directory
contains no unrelated work. Excluded Git metadata, build state, private
archives and local packs remain at the destination; do not add `--delete-excluded`.
Check other untracked/private files before transfer. Record the source commit
and dirty state separately because this copy deliberately excludes Git.

After **every actual transfer**, including the first deployment, repeated
updates and rollback, rebuild on the destination before running the launcher:

```bash
cd /absolute/destination-checkout
make -B build
./paracetamol --help
```

`rsync -a` preserves source timestamps while the excluded destination `build/`
survives. A newer existing binary can therefore look up to date to incremental
Make even when transferred source or resources changed. `make -B build`
forces the controller to match the transferred source and republishes its
normal product identity. Keep the old deployment recoverable until the new
build and relevant checks pass.

Maintainer `acceptance` and `benchmark llama-cpp speculative` runs, including
their dry runs, instead require a real Git checkout rooted at the project
directory. Their checkpoints bind the Git revision and tracked/untracked
source changes; a separately recorded revision is not a substitute. Use a
dedicated Git clone or worktree on the test host at the reviewed revision,
inspect `git status --short` there, and reproduce any intended source changes
explicitly before `make -B build`. Do not run these workflows from the Git-free
copy, place it inside an unrelated repository, or trust Git metadata retained
from an earlier destination. Source-identity validation fails before device
probes, image preparation, downloads or workloads. Ordinary CPU/application
dry runs remain available in Git-free execution copies.

### Build a custom product identity

The pre-release product identity has one definition shared by the Go packages.
For example:

```bash
make -B PRODUCT_ID=new-name DISPLAY_NAME='New Name' build
```

This changes the built command, host-configuration environment prefix
(`NEW_NAME_*`), persistent namespace, local image namespace, container names
and ownership-label namespace together. Set `ENV_PREFIX` explicitly only when
a renamed command needs another spelling. Changing identity selects new state
and image ownership. It does not migrate an existing Paracetamol data
directory. See [identity ownership and protocol boundaries](architecture.md#command-flow)
before making a source-level product rename.

## Validation tiers

### Tier 1: static and unit checks

Run for every change:

```bash
make check
make test
make static
PYTHONPYCACHEPREFIX=/tmp/paracetamol-pycache python3 -m compileall -q applications containers evaluations tests
bash -n applications/llama-cpp/entrypoint.sh
find catalog -type f -name '*.json' -print0 | \
  xargs -0 -n1 python3 -m json.tool >/dev/null
git diff --check
```

If a shell entrypoint or JSON manifest is added, include it explicitly.

CI also runs `make llama-campaign`, `llama-acceptance self-test --source-only`,
`engine-smoke list` and `llama-campaign --help` to check executable bootstrap
without Podman, model content or inference.

### Fast development loop and release gate

Schedule gates in increasing cost order. Run host checks and source replay
before a build, then startup and the smallest native tests for each changed
path. Require the exact warm-up reply, slot marker and cheap deterministic
answers before tools, code and longer prompts. Run `--suite xhigh` for the
regular DFlash2 and plain presets separately. Keep the first failure and stop
dependent work there. Isolate a new failure on the smallest reproducer and
repeat that screen after a fix. Use diagnostic enumeration only to measure the
scope of an identified problem. A previously documented exception carries
only for the same failure, route and conditions. Retain its failing status.

The four cumulative tiers budget the remaining manual work. When running
the paired campaign, the full 128K block covers the earlier timing screens
as described below.

- **Tier 0 fail-fast (under 10 minutes):** Tier 1 static/unit checks, the
  source-only self-test, image label/startup checks, `engine-smoke`, and a
  128K `perf-smoke` (pp/s plus an 8-token decode). The image/source build is
  outside the budget; a failed build is immediate.
- **Tier 1 fast (under one hour):** Tier 0 plus the short suite for plain and
  DFlash2 with the diagnostic enumeration, one 128K `perf` observation per
  preset and the 32K prefill continuity. One observation is informative, not
  the relative gate.
- **Tier 2 normal (under three hours):** Tier 1 plus lifecycle, coding and
  the ABBA 128K `perf` comparison (two observations per arm) against the
  declared control image. A greater than 5% increase in pooled time per
  prompt or generated token is FAIL. Excessive within-image spread or
  conflicting order directions require REVIEW.
- **Tier 3 slow (up to eight hours):** the full campaign, native operator/
  state matrix, history/prefill near-limit cases, concurrency and applicable
  cross-hardware checks. Release/cut-off evidence only.

The 128K absolute floors are 500 pp/s and 5 tok/s. The synthetic prompt is a
regression probe, not a task benchmark; task-dependent throughput and quality
remain the coding and gateway suites. The accepted baseline observations are
in the
[128K performance baseline](research/llama-cpp-performance-baseline-2026-11-25.md).
Image and source builds are tracked separately from the tier budgets. A tier
boundary is a scheduling choice, not permission to drop required evidence or
relabel a FAIL.

The [paired runner](../tools/llama-acceptance/runner.md) compares the tiny
CPU router worker arguments before GPU work. It runs Flash-Next smoke,
independent xhigh, strict short, lifecycle and the full 128K timings in
uninterrupted ABBA blocks per preset. Each 64-token observation checks the
same cold prompt and absolute floors as `perf-smoke`, so no separate
eight-token diagnostic or extra single observation is needed. The runner
then records an advisory [shadow decision](../tools/llama-acceptance/runner.md#read-the-shadow-decision).
It continues the selected history, prefill and coding work, using the
diagnostic `prefill-32k` only when full conditioned prefill is deferred.
Selected Qwen4 35B checks follow the Flash-Next decision. Retain all later
misses. Compare the decisions across updates before considering a shorter
gate. Estimates cover both arms and exclude prior build/native work. The
full source-update matrix, numerical probes, integration and applicable
hardware gates stay open until separately evidenced.

### Acting on a measured regression

Keep the historical 128K reference visible alongside the previous deployed
image. Use a fresh matched comparison for attribution. Never pool old rates
with a new block. A 5% regression is an investigation threshold. Check
actual prompt work, output length, counters, cache hits and host contention.
For 128K timing REVIEW, allow one predeclared quiet repeat if the noisy
metric's slowest observed candidate time/token is at least 5% above the
fastest control or the within-arm spread exceeds 5%. Keep the original
REVIEW even when no repeat runs. Retain both blocks and their pooled
comparison when repeating. A FAIL always stands. Isolate the changed
path with a trace and a matched uninstrumented
control before proposing a performance fix.

A bounded source update can carry a modest, investigated residual cost to
keep support for new models moving. Record the measured FAIL or REVIEW,
absolute rates, quality evidence, benefit of updating, remaining uncertainty,
rollback image and next test. Keep the previous image active for a severe
unexplained slowdown, an absolute-floor failure or a new unresolved
correctness or quality regression. A bounded decision leaves the full
acceptance gate open.

For a [Flash-Next decision](llama-cpp-maintenance.md#scope-of-a-bounded-refresh),
keep Qwen4 35B-A3B results separate. A 35B-only output miss stays visible
and leaves 35B unqualified. It does not block the bounded Flash-Next
decision. A new shared correctness failure still blocks it.

### Package and fixture checks

Package-local Go tests cover catalog invariants, download command confinement,
benchmark preparation, CLI resolution, profile detection,
Podman command construction, persistent verification, and client-config exports.
Add tests for behavior and failure paths, not merely new lines or parser
choices.

Content-mutation tests use tiny local fixtures and fake Podman responses to
exercise the complete install/cleanup boundary. Cover artifact transfer and the
final readiness report under one reservation. Test both contention orders,
cancellation and failure release. Run the content, CLI and storage race tests
after changing this boundary. No model download or inference is needed for
these checks.

Downloader cleanup tests must include a name-conflict loser that created no
container. Preserve that foreign occupant, require the matching launch nonce
and captured full ID before removal, and retain staging and diagnostics after
workload failure, cancellation or failed cleanup.

Mirror tests replace or edit a candidate after preflight, including same-size
edits. Both copy and move must refuse it before transfer. Exercise real
same-filesystem moves plus deterministic cross-device copy, failed publication,
interruption and source replacement during copying or publication. No changed
source may be unlinked, no unverified payload published, and failed-copy
scratch must remain available.

Runtime startup tests must cover both contention orders with destructive data
cleanup, including cleanup paused at confirmation and startup paused during
preparation or container creation. A stopped, ownership-verified container must
be visible before admission is released. Check exact-ID start and failure
cleanup, cancellation identity, attached exit status and shell input/TTY
composition. The data reservation must be released before workload execution.
Managed benchmark and acceptance controllers must retain their separate local
lifecycle reservation through host result/checkpoint writes and inter-trial
gaps. Dry runs remain unreserved and non-mutating. Use fake subprocesses for
contention tests and a local CPU-only container for real create/start,
confinement and terminal lifecycle checks. This does not qualify GPU inference.

Detached benchmark polling tests must distinguish a live, slow-loading backend
from an exited or auto-removed one. Cover renamed originals, reused names,
changed ownership, bounded
metadata probes and cancellation. Failures must release the maintenance
reservation, retain both workload and cleanup errors, and
never reclaim a replacement container.

Checkpoint recovery tests must interrupt the parent after a child result is
published and retry from the last durable checkpoint. The next attempt must
use distinct result paths and leave the first result unchanged.
Also cover a published result followed by failed container cleanup,
failed initial checkpoint publication starting no workload, exhausted or
inconsistent attempt metadata, and intact passed entries remaining skipped.
Use fake Podman and fixture HTTP responses, not GPU workloads. Never make
resume work by replacing append-only evidence or accepting an orphan as a pass.

Acceptance path tests must cover both `--output` and `--resume`. Reject non-JSON
checkpoint names before source/device probes or data preparation. Keep the
neighboring Markdown report distinct during publication and resume, and refuse
symlink or hard-link aliases without changing either file.

For acceptance checkpoints, round-trip a failed attempt through
save, read, validation and retry. Include joined workload/cleanup errors,
multiline subprocess stderr, terminal controls and long diagnostics. Preserve
every cause and prior attempt while keeping persisted text printable, and
retain the original returned error. Do not weaken metadata validation to make
a checkpoint resumable.

Source-identity checks use a real temporary Git checkout. Test configured
external diffs and text conversion that return empty output, plus forced diff
color. They must neither hide staged/unstaged changes nor alter the fingerprint
for the same bytes. A clean checkout must still identify its exact revision.

Gateway statistics tests use temporary SQLite files and fixture HTTP responses.
They cover UTC boundaries, retention, restart and shutdown draining, streaming
and JSON usage, missing observations, queue overflow, corrupt stores, file
permissions, and private-data sentinels in the database and WAL. Run the gateway
race tests when changing the writer or shutdown lifecycle. Check both normal
and static builds after updating the SQLite driver. No inference is needed to
validate accounting.

CI explicitly uses umask `0022`. Statistics fixtures must create a dedicated
private database directory rather than assume `t.TempDir()` itself is mode
`0700`. Negative path tests must start with a valid private parent so they
exercise the intended file or schema rejection instead of failing early on
directory permissions. Streaming HTTP tests must synchronize with handler
completion before asserting final request accounting, not just receipt of
the last flushed response bytes.

The small `tests/` Python suite exercises retained container-side policy at
the source boundary: resumable downloader confinement and native model-load
policy. `make test` runs it after the
Go suite.

Gateway ownership checks need no Podman service or GPU. Temporary abstract
Unix sockets and fake subprocesses exercise duplicate startup, direct router
publication, cleanup during an unloaded gateway, long HOME paths, graceful
stop and crash release. Keep these checks at the shared ownership boundary
when changing startup, cleanup or control transport.

Gateway backend lifecycle fixtures must rename the original and reuse its name
before port lookup, readiness and shutdown. Only the captured full ID may be
used. Cover missing or malformed launch output, cancellation after creation,
renamed failed launches and changed ownership after recovery discovery.
Failed cleanup must retain its exact target or pending launch for retry, and
an unstarted lifecycle must never adopt an incumbent container.

`.github/workflows/checks.yml` runs the Go 1.26 checks, static build, the
container-owned Python and shell checks, catalog validation, and representative
CLI dry-runs without Podman.
Hosted CI does not replace local image builds, CPU startup, provider-network
checks, or target-hardware acceptance.

Image builds also run native source fixtures. Their
[regression gates](#native-build-regression-gates) are separate from the
host-only checks here.

Native Maki compatibility has an optional installed-client check. The normal
suite uses renderer and HTTP fixtures and needs no installed client.

```bash
PARACETAMOL_TEST_MAKI=/absolute/path/to/maki make test
```

It downloads generated TOML and Lua into temporary XDG directories, checks the
model listing, and performs a simulated tool round trip with native Maki.
It checks reasoning, authenticated and keyless access, replay and the absence
of sampler overrides without a GPU or real credentials. It does not touch
normal client state or prove macOS execution.

Embedded gateway page checks cover exact anonymous routes, protected data,
read-only behavior, empty inventory and separate HTTP/client reasoning defaults.
Real-browser acceptance is optional and uses an installed Chromium and
Puppeteer module. Neither is a build or runtime dependency. For example, with
browser tooling already available locally,

```bash
PARACETAMOL_TEST_BROWSER=/absolute/path/to/chrome \
PARACETAMOL_TEST_PUPPETEER=/absolute/path/to/puppeteer-core/lib/puppeteer/puppeteer-core.js \
PARACETAMOL_TEST_SCREENSHOTS="$PWD/build/web-acceptance" \
make test GO_PACKAGES=./internal/gateway
```

This starts fixture HTTP servers, never inference. It checks mobile layout,
configuration previews/downloads, model filtering, HTML-safe rendering,
clipboard fallback, failed refresh and the instructions-only auth state.
The Statistics tab also covers lazy reads, date-range races, historical model
IDs, incomplete counts, missing versus zero observations, and disabled or
unavailable storage.
Screenshots and downloaded fixtures stay under `build/`. Manually inspect
the images after layout changes. Browser automation is not a substitute for
checking native client configuration or target GPU inference.

For a Go or Makefile change, also force the ordinary checkout binary through
its atomic publication path rather than relying on an older incremental
artifact:

```bash
make -B build
```

The project tests exercise both build recipes with a fake compiler and failed
file operations, and apply the same publication checks to both developer
helpers. Source, embedded-asset and helper-fixture deletions, including whole
subtrees, must invalidate the existing executable. A successful rebuild must
return to an unchanged incremental no-op without republishing the binary.
Run these fixtures in checkout paths containing spaces. Make's `launcher-binary`
target must print only the absolute binary path. Clean must retain its
anchored-path and symlink refusal checks there too. Exercise the real Go test
wrapper and custom static output in that path, not only fake compilation.
The tests also retain older transferred source timestamps to
check that a forced deployment build replaces an otherwise up-to-date binary.
A failure or interruption must return a nonzero status,
preserve the previous executable and remove the temporary output. Only a
successful, non-empty build may replace the executable.
The actual clean recipe is also exercised in isolated scratch checkouts,
including read-only cache trees, top-level and nested symlinks, missing build
directories, and attempts to override the anchored cleanup path. Refused paths
must retain their contents and permissions.

CI uses Go 1.26.9. The `go 1.26.0` directive in `go.mod` is the language
compatibility floor, not a recommendation to run the original 1.26.0
toolchain. Keep host toolchains on a supported security patch release through
the host's package or configuration management. Normal Make targets use the
installed toolchain and do not download an update automatically.

The retired `gufo-recheck` experiment is described, with the engine pin and
restore commits, in the [Gufo retirement record](research/gufo-retirement-2026-11-24.md).

The optional native-Linux race pass is appropriate after changes to process,
signal, cleanup, checkpointing, HTTP, or other concurrent boundaries:

```bash
make race
```

### Tier 2: CLI and dry-run checks

Exercise help, catalog planning and CPU command composition without installed
models, managed images, rootless Podman or GPU devices:

```bash
./paracetamol --help
./paracetamol guide llama-cpp
./paracetamol run --help
./paracetamol doctor --help
./paracetamol content install all --dry-run
./paracetamol content install llama-cpp qwen3.8 --dry-run
./paracetamol run llama-cpp server --router \
  --profile cpu --listen 127.0.0.1 --dry-run
```

For the external-model path, replace the placeholder with an existing regular
GGUF file. Dry-run still validates the model path:

```bash
./paracetamol run llama-cpp server --model /path/to/model.gguf \
  --profile cpu --listen 127.0.0.1 --dry-run
```

With the tiny `llama-qwen-qwen3-0.6b-q8-0` bundle installed through the normal
installer and carrying current verification receipts, check managed-model CPU
composition. The router requires at least one compatible verified preset:

```bash
./paracetamol run llama-cpp server --router \
  --profile cpu --listen 127.0.0.1 --dry-run
./paracetamol benchmark llama-cpp throughput \
  --preset qwen-qwen3-0.6b-q8-0 --profile cpu --dry-run
```

The following benchmark plans also require supported GPU device access and
unambiguous render-node selection. Use an explicit `--render-node` when needed:

```bash
./paracetamol benchmark llama-cpp throughput \
  --preset qwen-qwen3-0.6b-q8-0 --compare-backends --dry-run
./paracetamol benchmark llama-cpp throughput \
  --preset qwen-qwen3-0.6b-q8-0 --context-depth 32768 \
  --cache-type-k q8_0 --cache-type-v q8_0 --flash-attn on --dry-run
```

Hardware acceptance planning requires exactly one selected GPU render node.
It reports missing images and content as preparation requirements rather than
requiring them to be ready:

```bash
./paracetamol acceptance --dry-run
```

Image export planning requires working rootless Podman and every selected
managed image already built locally. The output must not exist and its parent
must be an existing directory:

```bash
./paracetamol images export all --output /tmp/paracetamol-images.tar --dry-run
```

These plans start no workload. Record unavailable files, receipts, images,
Podman or hardware as check prerequisites, not code regressions. Do not weaken
validation to make a plan pass on an unprepared host.

For remote-import changes, also exercise one exact Hugging Face LFS file with
`content import ... --dry-run`. Confirm that
the plan shows a full Hugging Face commit,
provider size and SHA-256, the intended destination, `NOASSERTION`, and the
ignored local-pack path. The dry run must not create that pack or the selected
data directory. Treat provider/network/authentication failure as an external
acceptance limitation, not a unit-test replacement.

Inspect resolved commands for:

- correct image and container name;
- a private network namespace and exactly one TCP publication on the selected
  host IP;
- read-only root;
- dropped capabilities and `no-new-privileges`;
- `--userns keep-id` and an explicit host-derived `--umask` for commands with
  a persistent `/data` bind mount;
- only intended bind mounts;
- no GPU devices in CPU mode;
- exactly `/dev/kfd` plus the complete selected render-node set in GPU mode;
- offline/network-none behavior where promised.

Direct llama.cpp publication must warn for non-loopback and wildcard addresses
with or without an API-key file. Cover IPv4 and IPv6, keep loopback quiet, and
never print key contents. The authenticated warning must distinguish access
control from transport encryption.

For image-archive changes, additionally create a tiny disposable local image,
save it as a Docker archive, inspect it through `images import --dry-run`, remove and
load it, compare the image config ID, and remove it again. Do not use a full
Paracetamol export merely to exercise archive plumbing on every development
pass.

CLI transfer fixtures must use Podman's bare full config IDs as well as their
`sha256:`-prefixed form. Require successful export, identical imports without a
load, missing-image load followed by verification, and no load when a later
preflight entry conflicts. Malformed IDs, genuine digest mismatches and failed
save/load operations must remain failures. Check create-only publication,
temporary-output cleanup, unchanged input archives and dry-run nonmutation.

### Tier 3: image builds

Build every affected target. During ordinary iteration, force the affected
image instructions to run while retaining locally downloaded Python packages:

```bash
./paracetamol build llama-cpp --no-layer-cache
```

Before accepting shared base/dependency changes, perform a genuinely cold
build of all affected targets; for a shared runtime change, build all:

```bash
./paracetamol build all --no-cache
```

The output must show one `content` tools build, one minimal `runtime` build,
and the native application build. A cache-free
aggregate build must not reinstall a prerequisite once per application.
Native application builds reference the newly tagged runtime with
`--pull=never` and must not pull a remote base.

`--no-cache` bypasses both Podman's image-layer cache and Paracetamol's host pip
download cache. `--no-layer-cache` bypasses only the selected application's
image layers; prerequisite targets still pass through their normal layer
cache. It is suitable for repeated local build testing where downloading the
same multi-gigabyte AMD wheels adds no coverage.

Check installed dependency consistency. Read the current image references from
`internal/application/registry.go`; for the content-tools image run:

```bash
podman run --rm --entrypoint /opt/venv/bin/python CURRENT_CONTENT_TOOLS_IMAGE \
  -m pip check
```

For llama.cpp, inspect the exact labels and native runtime closure:

```bash
podman image inspect CURRENT_LLAMA_IMAGE
podman run --rm --network none --read-only --cap-drop all \
  --security-opt no-new-privileges \
  --entrypoint /usr/local/bin/llama-cli CURRENT_LLAMA_IMAGE --version
```

The image must contain `llama-cli`, `llama-server`, and `llama-bench`, have no
unresolved `ldd` entries, link both `libggml-hip` and `libggml-vulkan`, and
retain rocBLAS/hipBLASLt payloads only for `gfx1150`, `gfx1151`, `gfx1200`,
and `gfx1201`. CPU startup is not GPU inference acceptance.

For the late DFlash multimodal-position correction, retain source and payload
identity evidence separately from inference acceptance. Its patch is pinned by
SHA-256 and applied with `git apply --check` after the existing native build.
Rebuild common, server, CLI and bench through normal CMake/Ninja and installation
rules; do not use header shims, restored timestamps, copied build-control files
or configure bypasses. Every Git subprocess in the late step must inherit the
private index. The installed native-policy and serializer fixtures rerun after
installation. An isolated comparison must keep target-numerical shared
libraries and HIP/Vulkan/libllama objects byte-identical, then exercise actual
images, identical-image history reuse, changed-image rewinds and text after
images. Count MTMD tokens separately from M-RoPE positions when checking native
cache accounting. Missing or failed target evidence is not a successful image
acceptance merely because the build and CPU checks pass.

Inspect image metadata and history when pins or licenses changed:

```bash
podman image inspect CURRENT_IMAGE
podman history CURRENT_IMAGE
```

### Tier 4: CPU-only startup

CPU mode is a startup and HTTP smoke test, not an inference test:

```bash
./paracetamol run llama-cpp server --router --models-max 1 \
  --profile cpu --listen 127.0.0.1 --detach
curl --fail http://127.0.0.1:8080/health
curl --fail http://127.0.0.1:8080/v1/models
./paracetamol logs llama-cpp
./paracetamol stop llama-cpp
```

Use different ports if they are occupied. Confirm startup banners show `cpu`
and that containers disappear after stopping. Run this check from a shell with
`umask 0077` as well: immutable helper files must remain readable
to the keep-id process, temporary paths must be writable, and persistent files
must retain the private host mask.

The llama.cpp router check requires `content install llama-cpp qwen3.8`,
but does not load a model. Confirm `unsloth-qwen3.8-27b-ud-q8-k-xl` is present
and unloaded. Retired dense Qwen MTP and Muse IDs must not be advertised.
The pinned upstream router may also advertise its reserved empty `default`
preset; that is not managed content and should not be selected during the
smoke test.

For gateway changes, first run the unit and race tests for `internal/gateway`,
then start `run gateway --profile cpu`. Confirm omitted application selection
discovers only built applications with a compatible verified model, startup
loads no backend, `/v1/models` contains only the receipt-verified frozen
snapshot, `status gateway` reports `unloaded`, and Ctrl-C prints a clean stop
and exits zero without creating a backend. With an exact non-loopback `--listen`, confirm both
`127.0.0.1:PORT` and the selected address serve the same frozen inventory and
that shutdown closes both; an occupied required address must close any listener
opened earlier and fail startup. Confirm `-a llama-cpp` and
`--application llama-cpp` produce the same strict inventory and the default
llama.cpp loaded-model limit is one.
Also exercise `stop gateway` and `stop all` through the private local control
socket while unloaded. Both commands must
wait for gateway cleanup, leave no gateway listener or private backend, and
remain idempotent. `stop gateway` must work without invoking Podman; `stop all`
must drain the gateway before removing normal application containers.

### Tier 5: GPU diagnostics

On each target host, use the finite
[target-hardware acceptance matrix](hardware-acceptance.md):

```bash
./paracetamol doctor --render-node /dev/dri/renderD128
```

Verify:

- RX 9060 family cards report `gfx1200` and resolve `rdna4`;
- Radeon AI PRO R9700 and RX 9070 family cards report `gfx1201` and resolve
  `rdna4`;
- Strix Halo reports `gfx1151` and resolves `strix-halo`;
- Strix Point reports `gfx1150` and resolves `strix-point`;
- forcing either other profile fails;
- `auto` succeeds;
- multiple render nodes require an explicit complete selection;
- Doctor rejects a mixed-architecture set and reports the KFD-derived profile
  without starting a container;
- the `host-gpu` acceptance case verifies device access for the exact selected
  node, and the `llama-cpp` case completes a real GPU offload benchmark (Tier 6);
- one llama.cpp server selected on two matching cards reports managed layer
  splitting and runs a model that exercises both cards;
- device permissions work without changing host groups or broadening
  container privileges.
- enforcing SELinux hosts report `container_use_devices`, fail clearly while
  it is off, and pass the llama.cpp acceptance case after it is enabled without
  disabling container labels;
- hosts exposing AppArmor's unprivileged-user-namespace sysctl report whether
  it is active, and unreadable or invalid values remain explicit; this is
  informational and prints no global opt-out or host-policy apply command;
- Strix Halo and Strix Point diagnostics report system RAM, the active TTM
  module and ceiling, and effective GTT; undersized GTT prints the expected
  RAM-aware host recipe without changing the host. The additional KFD kernel
  warning remains specific to Strix Halo.
- an OSTree boot with rpm-ostree available receives a transactional
  `rpm-ostree kargs` TTM recipe; a conventional GRUB host receives an owned
  `/etc/default/grub.d` drop-in and `update-grub`; a conventional Fedora host
  with `grubby` receives an all-kernel boot-entry update; other conventional
  hosts retain the active-module `modprobe.d` and detected initramfs-tool
  fallback.

### Tier 6: representative inference

Run this only on suitable target hardware. For changes affecting a family, begin with the bounded checkpointed smoke:

```bash
./paracetamol acceptance
```

Keep its JSON and Markdown result. A `BLOCKED` result comes from an older
checkpoint policy; start a new run rather than resuming it. Then exercise the
additional matrix rows coupled to the change:

- each changed llama.cpp speculative preset against a non-speculative control,
  recording prompt processing, generation speed, peak memory, acceptance
  behavior, and output sanity on `gfx1150`, `gfx1151`, `gfx1200`, and
  `gfx1201` where the preset is practical;

- one dense control and one sparse or speculative variant;
- every affected quantization or KV-cache precision;
- a server, a router and a CLI mode when the change touches shared launch code;
- balanced and constrained context sizes.

Record the image tag, Git commit, profile, render-node set, model bundle,
context and result. Managed throughput and speculative JSON records much of
this for llama.cpp.

For llama.cpp, run the same catalog preset and explicit pp/tg/repetition
tuple with both ROCm and Vulkan on all target hardware classes. Preserve the
native result JSON below `apps/llama-cpp/benchmarks`; it records the selected
backend. Do not compare a catalog-pinned result with an unhashed local-model
result.

### Service and gateway inference acceptance

For llama.cpp concurrency changes, verify the running backend's slot count,
KV layout and total token pool. Use explicit worker counts, distinct request
markers and repeated turns to catch state leakage. Confirm overlapping
generation rather than merely successful requests queued through one slot.
Measure aggregate generated tokens divided by total wall time and report
per-request latency separately. Include an overflow request and long-context
retrieval without mistaking configured capacity for populated-context coverage.

These checks run real requests on suitable target hardware. They are not
CPU-only startup checks. Select the cases coupled to the change and keep
source, image, model, runtime and client identity with the results.

Repeat `stop gateway` and `stop all` with a resident backend. Both must drain
requests, wait for exact backend cleanup and leave no listener or private
backend. Also confirm clean Ctrl-C shutdown joins the backend log follower.

On suitable target hardware, cover lazy llama.cpp start, prefixed backend
output, a streamed request, client cancellation, FIFO draining, and a
router model switch. Confirm `status gateway` derives llama.cpp child residency
from a read-only private `/models` probe without `reload`, filters foreign
models and router arguments, and reports bounded fixed diagnostics on malformed
or unavailable responses. Send native Maki and generic OpenAI-compatible
reasoning and sampler payloads, then use `status gateway --requests N` to verify that client
and gateway-default values, selected policy/mode, wait/upstream/total timing,
lifetime/model aggregates, validated
session grouping, and available input/output/cached/reasoning tokens are
credible while prompts, tools, authorization, response content, invalid
session values, and forwarded peer headers are absent. Confirm the private
Paracetamol session header is not forwarded upstream. Exercise normal JSON,
fragmented SSE, client disconnect,
and concurrent backend/controller logs; correlation IDs must match start and
finish/reject lines and every physical line must retain one complete
`gateway |` or `llama-cpp |` prefix.

#### Fail-fast engine screen

`tools/engine-smoke` is an optional manual pre-screen, not a validation tier.
Build it with `make engine-smoke`, then run it against an already running
gateway with `--route` matching the started preset and an immutable
`--grader-image` built from `tools/engine-smoke/coding_fixtures/Containerfile`.
Require the exact warmup and a normal stop before the timed screen. The
seven cases cover identity, the exact `SLOT_INIT_0_271828` marker, 4K
retrieval, a literal, a tool round trip, SSE and sandboxed Go coding.
The marker reproduces a prompt that exposed a GDN prefill failure. Stop
on the first miss, before larger prompts. The default three-minute budget
starts after warmup. Keep backend startup and cold-load timing separately.

Use `--effort xhigh` and the matching `--route dflash2` or `--route off`
for regular Flash-Next. Require each response to match a unique completed
gateway report. The speculative preset must show positive drafting and
acceptance on the selected-effort coding case. A configuration flag or
activity on a tiny request cannot establish that. Inspect the running
worker independently for draft depth. This screen detects gross faults.
Use the acceptance suites below for quality, state and performance.

Request-report checks must use the ordinary inference path. Obtain the opaque
`X-Paracetamol-Request-ID`, then fetch its authenticated
`/paracetamol/v1/requests/REQUEST_ID` report. Verify receiving/waiting/upstream
metadata where observable, atomic completion, restart-safe identities, bounded
active/completed retention and explicit not-retained errors. Report reads must
not query the scheduler, start a backend, probe residency or sample resources.
Check sampler provenance alongside forwarded values, terminal `stop`/`length`
or tool finishes, SSE `[DONE]`, missing metadata, malformed/oversized events,
multiple choices and cancellation. HTTP success and gateway cancellation are
not native completion or slot-idle oracles. Preserve proxied bytes, flushing
and credential stripping, and check privacy sentinels in reports and status.
Run the gateway race tests for active/completed lookup and observer changes.

For sampling-policy changes, test every catalog-backed Qwen mode with missing,
null, partial, and explicit-zero sampler fields. Invalid or conflicting
thinking controls must return HTTP 400 before allocation. Unknown fields,
tools, messages, and large integer values must survive normalization. Models
without a policy must remain byte-preserving. Inspect llama.cpp's verbose
generation settings on real requests, not only gateway logs. Direct benchmarks
must send and record the same catalog tuple now that engine startup carries
no sampling patch or option.

Keep production-path acceptance separate from controlled engine measurements.
An external HTTP probe should use the ordinary gateway, omit sampler fields
to exercise its defaults, then send explicit overrides and inspect the
resolved policy and field provenance in the request ledger. No special gateway
test mode should bypass normalization, scheduling or backend ownership.
Direct engine probes remain useful for isolating native changes, but must
record the complete sampler tuple and any deliberate departures, such as
temperature zero. A fixed seed does not make those tests equivalent to normal
client sampling. Native `llama-bench` throughput tests do not sample language
responses and belong to the engine layer.

For llama.cpp cancellation, cover both streaming and non-streaming requests
through the native router and through the gateway. Wait until a child slot
has actually generated tokens, disconnect that client, and observe the slot
returning to idle through the private native `/slots?model=MODEL_ID` endpoint.
Keep the request's output limit high enough that natural completion cannot
masquerade as successful cancellation. Record the disconnect-to-idle time and
then check a normal follow-up request. A successful follow-up alone is not
proof that the abandoned work stopped, especially with several slots. Do not
expose this diagnostic route on the public gateway or publish the child port
outside loopback for the test.

First-output timing must ignore role-only and usage-only SSE chunks and remain
unavailable for non-streaming responses. Check text, reasoning and tool-call
streams, plus fragmented, malformed and oversized events. Cache-reuse totals
must use paired input/cache observations, not all input counts divided by a
partially reported cache count. Verify status reads only selected GPU sensors,
preserves unavailable values, reports host RAM rather than estimated model
memory, and labels APU SoC power as including the CPU. No sensor sampling may
start a backend or run in the inference proxy path.

With optional gateway authentication, test every route with missing, wrong,
duplicate and correct Bearer headers on both loopback and publication
listeners. Rejected requests must not read bodies, sample resources, query
model residency or start a backend. Confirm credentials do not reach backend
requests, logs, status or process arguments. Metadata clients must refuse
redirects, distinguish HTTP 401 from a wrong service, and bound response reads.
Check server/client key-file precedence independently, private file modes,
symlink/FIFO/empty/malformed rejection and key rotation by restart. Run native
Maki against an authenticated endpoint using temporary XDG state and
verify actual inference headers, not only generated configuration. Anonymous
operation must remain unchanged when no key is configured.

For a backend-restricted llama.cpp preset, verify direct startup automatically
selects its declared backend only when `--backend` was omitted. An explicit
incompatible choice and a managed benchmark must fail before container start.
Confirm an incompatible router and gateway omit the preset, while the declared
backend advertises and serves it. Hardware acceptance must include coherent
multi-turn output and a complete function-tool round trip. Treat a successful
load, synthetic `llama-bench` result, or short retrieval key as capacity or
performance evidence only.

For profile-scoped model allocation, also test missing/ambiguous host topology
and the independent container-side profile check. A mixed router must retain
its ordinary parent allocation policy while parsing the exceptional preset.
Load an ordinary model, switch to the exceptional model, then back again and
inspect actual child options, output and speculation. Run the build-time
`test-native-policy.cpp` checks and a non-root CPU startup through the real
entrypoint. Do not bypass bundled helper permissions by testing only the
native binary. A populated near-limit request, live-prefix reuse, cancellation
and reload are separate gates from reserving a large context at startup.

For host-configuration changes, load the complete generated example and
partial files with every table omitted in turn. Confirm unknown keys,
duplicates, oversized files, non-regular paths, invalid scalar types, and an
explicitly selected missing file fail closed. Exercise `-c` before and after a
command, preserve arguments after `--`, confirm CLI and environment precedence,
and verify `config init` creates mode `0600` once without replacing an existing
file. `--help` must remain available without loading configuration.

For native Maki integration, cover both configuration export routes. Check the
frozen inventory, tool-eligibility filtering, endpoint derivation, explicit
base-URL override, no-store responses and authentication. Requests must not
start a backend, fetch a supplied URL or export credentials. Forwarded headers
must not change the exported authority.

Use separately installed Maki 0.6.3 or newer for the optional transport fixture
above. Qwen3.8 supports off, low, medium and xhigh. Unsupported high snaps to
medium. The exported startup snippet explicitly selects xhigh, including for
Huihui. Test that default without rewriting the snippet, separately from
explicit adaptive, off and effort selections. Adaptive maps regular Flash-Next
to xhigh and Huihui or dense Qwen to medium. HTTP calls without reasoning
retain the catalog medium fallback.
Use Maki's native `always_thinking` Lua setting in print-mode tests. Its hidden
`--thinking` flag is accepted but ignored in the tested release.

On an available inference host, download the export to temporary native client
state and complete a real file-read and shell-tool round trip over the LAN
hostname. Check off and xhigh on regular Flash-Next and one other model family.
Require reasoning history to survive the tool-result request. Inspect actual
gateway request metadata and model output.
Run a native macOS smoke separately when macOS is available. Linux fixtures
do not establish DNS, permissions, keychain or runtime behavior on a Mac.

The former Pi coding-task runner is archived. Do not alter its frozen inputs
or relabel its old results as native Maki measurements. See the
[historical evaluation record](research/coding-agent-evaluation.md).

Speculative-decoding catalog changes additionally require one single-model
dry run and router INI inspection for every affected strategy. Cover an
embedded MTP draft, a separate MTP draft, and a separate DFlash draft when
those paths change. Confirm the target and draft are both hash-verified before
startup, the draft path is mounted through the existing read-only model
partition, and no speculative arguments appear for ordinary presets. CPU
startup validates argument shape only; it is not a correctness or performance
result for speculative decoding.

Changes to the llama.cpp share report require direct and router tests. Confirm
that `status llama-cpp` reports the running image ID, source labels, resolved
profile, exact PID 1 command, and redacted authentication state. In router
mode, confirm that no model selection lists the mounted preset identifiers and
that `--model PRESET` reports its context, reasoning and sampling ownership,
profile-specific cache and Flash Attention choices, and backend-specific draft
depth. Start with `auto` on target hardware so the report proves it shows the
resolved profile rather than merely echoing the request.

A context-metadata override additionally requires single-model and router
inspection for the exact `override-kv` values and disabled fitting. Hardware
acceptance must exercise prompts beyond the GGUF-declared window and compare
retrieval, output quality, memory, and speculative acceptance with the normal
metadata-backed preset. Successful allocation alone is not acceptance.

### llama.cpp source-update acceptance

Use this finite sequence after moving `LLAMA_CPP_COMMIT` or rebasing a native
backend patch. It turns the general validation tiers into a repeatable update
gate without assuming that one contributor owns every hardware class.
The [campaign runbook](../tools/llama-acceptance/campaign.md) supplies the
operational gateway, checker and baseline/candidate arm sequence; the
[patch-refresh companion](llama-cpp-patch-maintenance.md) supplies source replay,
guard review and patch add/drop mechanics. This section still owns the complete
acceptance requirements.
Use [model coverage across updates](../tools/llama-acceptance/model-coverage.md)
to select additional models, rotate full paired comparisons and record
deferred checks. A representative cannot qualify another model. The
bounded selection leaves all required gates below in force.

1. **Host-independent checks:** run Tier 1, perform the final no-cache
   `llama-cpp` build, inspect image labels and history, check the native
   runtime closure with `ldd`, and exercise CPU CLI and router startup. Confirm
   that all four GPU targets remain in the image and that no source, model, or
   web asset was fetched at runtime. Build the tracked
   [maintainer acceptance kit](../tools/llama-acceptance/README.md) and run its
   `self-test --source-only`; neither requires Podman or inference. Its
   `prepare-native` operation materializes the matching-source diagnostic
   recipe; building the recipe and executing native gates remain explicit.
2. **Primary target acceptance:** on one capable machine, run `doctor`, the
   bounded acceptance smoke, real CLI and router generation, both API
   endpoints, reasoning controls, speculative and non-speculative generation,
   and interruption cleanup. Run the kit's complete required production-path
   cases for regular Flash-Next plain and greedy DFlash2, its real CPU grader
   self-test, the 128K performance suite with its predeclared 5% relative
   tolerance and absolute floors, and matched baseline/candidate comparisons
   with a predeclared prefill tolerance. Keep matching-source numerical/state/operator fixtures
   and the benchmark matrix below for every affected backend or patch path.
3. **Cross-architecture spot checks:** on each remaining applicable hardware
   class, run `doctor`, a tiny-model GPU smoke, and the smallest representative
   benchmark that exercises the changed backend path. A profile-specific
   change does not require unrelated large-model testing, but generic HIP,
   Vulkan, device-selection, or model-loading changes do.
4. **Handoff:** record unavailable hardware as deferred rather than silently
   treating the primary machine as universal acceptance. Use the handoff
   format in [hardware-acceptance.md](hardware-acceptance.md#deferred-acceptance-handoff)
   and provide commands with every default made explicit.

Use catalog-managed models and keep the image, model, profile, render nodes,
prompt sizes, generation sizes, repetitions, batch sizes, cache types, Flash
Attention policy, and context depth identical between comparisons. The
minimum matrix is:

| Case | Purpose | Minimum comparison |
| --- | --- | --- |
| Tiny smoke | Detects basic load, offload, and generated-output failures cheaply. | ROCm and Vulkan, 32 prompt tokens, 16 generated tokens, one measured repetition. |
| Representative f16 KV | Detects ordinary dense or sparse long-context regressions. | Both backends at shallow depth and at least 32K context, 512 prompt tokens, 128 generated tokens, three repetitions. |
| Representative q8_0 KV | Exercises quantized-KV Flash Attention and its memory/performance tradeoff. | Repeat the long-context case with both K and V explicitly set to `q8_0` and Flash Attention explicitly enabled. |
| Speculative control | Separates model/runtime changes from speculative-decoding behavior. | The same managed family, prompt, and backend with MTP or DFlash enabled and disabled; record acceptance rate as well as aggregate timing. |
| Service behavior | Detects integration regressions outside `llama-bench`. | Router model selection, Chat Completions, Responses, reasoning levels, one-shot CLI exit, and clean stop or interruption. |

The exact representative model may change with the catalog. State why the
selected dense or sparse model covers the changed code, and do not substitute
a faster unrelated architecture merely because it is convenient.

The kit additionally carries the family-scoped `qwen4-35b-a3b` content
profile: `low/high/xhigh` efforts, the lazy-mmap ROCm policy with
`no-unified-memory`, and an `mtp-speculation` case for its `-mtp` preset.
`qwen4-35b-a3b` content acceptance is model admission, not a llama.cpp source
update; it neither moves the Flash-Next performance anchor nor qualifies a new
image. The plain Q8 preset is a no-speculation control and never runs the MTP
case. The Q4 tuple was retired on 2026-12-12 after plain Q8 failed exact
retrieval at 32K and 74K in non-thinking mode while plain Q4 passed; the
family is documented as low-confidence rather than re-quantized. The MTP
preset failed required prefill/lifecycle cases in the 2026-12-04 campaign, so
it remains experimental and no recipe launches it. The r93
`QWEN_NARROW_NORM` failures were a local fusion that the r98 refresh removes,
not a model-content result. A future Qwen4 dense or Flash family needs its own
profile rather than inheriting this one.

The [Qwen4 upstream follow-up](research/qwen4-upstream-followup-2026-12-05.md)
tracks the matching issues and diagnostics for a dedicated 35B investigation
or MTP promotion. Routine source updates keep 35B checks best effort.

Current source refreshes use regular Unsloth Flash-Next UD-Q4_K_XL as the
primary large-model acceptance case, with the managed greedy DFlash2 preset
and a non-speculative control. Cover populated long context, prefix reuse,
history edits, reasoning, tools and cancellation through the ordinary gateway.
Retained dense Qwen3.8 27B needs a short completion and tool round trip, not
a duplicate long-context matrix, unless a changed dense-specific path or a
failed smoke requires deeper investigation. This does not replace numerical
backend tests or the hardware-specific patch removal gates.
The kit's `short`, `lifecycle`, `coding`, `history` and `prefill` suites permit
targeted investigation, not a reduced full source-update gate. Missing required native,
production-path, performance or hardware evidence remains BLOCKED/deferred;
neither an image build nor a short PASS supplies it. Use the
[bounded coding-quality screen](#bounded-coding-quality-screen) to interpret
practical code generation separately from protocol/numerical acceptance. This
does not introduce a supported `benchmark agent` command.

Do not treat one successful tiny benchmark as acceptance of every model family.

For the quantized on-device state-copy correction, run upstream's
`test-llama-context` with `--test '^(baseline|cp_d|cp_d_s|ps)$'` on a small managed
model. Set the container working directory to the disposable writable tmpfs
(`--workdir /tmp`). Upstream saves a relative session file there for `cp_d`.
Check that the file was saved. The baseline can report success even when
the write failed. Keep the root and model mounts read-only.
Repeat with both cache types set to `f16`, `q8_0` and `q4_0`. Require
four passed cases and zero skipped cases for each run. The `ps` case checks
that partial checkpoint size does not grow with tokens for a non-SWA cache.
Also check real MTP checkpoint reuse because a plain tiny-model cache does
not exercise the target/draft combination. The `baseline` case
is a prerequisite, not an optional control. Filtering it out can produce a
successful exit with the device-copy test skipped. This optional-cache test
does not change the managed presets' F16 policy.

For the recurrent moved-cell rollback correction, build upstream's
`test-llama-context` with tests enabled and run
`--test '^(rollback|rollback_bound|moved_cell|replay|shared)$'` against the
`test-llama-archs` generated models (`deepseek4`, `inkling2`, `lfm2`, `lfm3`,
`nemotron_h`, `qwen35`, `qwen4exp`). The baseline arm must fail `moved_cell`
by refusing the rollback after the move; the patched arm must pass all five
cases. This is a CPU/graph oracle for snapshot-plane architectures; the
managed Qwen4Exp `rs_replay` path is unchanged. The [assessment
record](research/llama-cpp-rdna-boosts-assessment-2026-11-28.md) has the
build line and the baseline/fix evidence.

Compile `applications/llama-cpp/test-topk-moe-lifetime.cpp` in the matching
builder when changing the HIP top-k MoE boundary patch. Run it on the selected
GPU with the same confinement as the state fixture below. It needs no model
and checks allocation-lifetime callbacks for eight terminal or partial-suffix
graphs. Zero callbacks is a failure, not a passing skipped fusion. Follow it
with upstream's `test-backend-ops -b ROCm0 -o TOPK_MOE` numerical cases.

#### Native build regression gates

The retired HIP MMQ activation-sum compatibility policy is no longer built or
tested; upstream's corrected Q8_1 auxiliary sums are authoritative. The former
`build-mmq-activation-sum-test.sh` fixture was removed with the workaround.
Keep the numerical, routing, state, gateway and populated-context gates.
Upstream ownership of the former quantized-KV copy fix does not remove its F16,
Q8_0 and Q4_0 device-copy regression checks.

The llama.cpp build also runs `build-conv-rollback-test.sh` in CPU-only mode.
The fixture follows the pinned upstream overlapping-window/`SET_ROWS` graph
and checks all rollback slots, including cells that must remain untouched.
It deliberately fails on a different upstream pin until reviewed. Hardware
acceptance runs its forty cases and 160 rounds, plus the four replay cases and
sixteen replay rounds (one and four sequences), against the actual final runtime libraries, checking
postallocation ROCm matcher eligibility and exact agreement with an unmarked
reference. The replay cases require `deps=3` and bit-exact fused/unmarked
output. Keep graph capture enabled.

The build runs `build-chat-template-policy-test.sh` against the final
patched library after the native layers. It renders the reviewed templates
with tool definitions, checks NemoChonk effort levels and tool history,
renders a synthetic hostile template, and checks that user text
stays marked as input rather than becoming a template control token. It needs
no model or GPU. The image entrypoint verifies the reviewed template
`SHA256SUMS` at startup; a missing or modified template is fatal. The
[model admission](model-admission.md) ledger owns the review and hash records.

Matcher eligibility and numerical agreement alone do not prove optimized
kernel activation, which needs a normal model trace. Follow the tracked
[Qwen4Exp dispatch/span protocol](../tools/llama-acceptance/trace.md) for its
source-guarded diagnostic recipe, profiler qualification, expected launch
names, physical-span interpretation and rejected `qsa-host-span` control.
Host graph-construction logs are not graph-replay execution evidence;
profiling and source logging cannot supply normal-image timing acceptance.
On the 38eff130 pin, run the [native manifests](../tools/llama-acceptance/README.md#numerical-case-manifest)
including the poisoned-output 512/10 MoE cases, upstream skipped-slot
`MUL_MAT_ID` and maintained `QWEN_MOE_TILES`. The retired compact routing helper
predated upstream's skipped-slot zeroing. Its extracted ID map alone cannot
check the new output contract.

#### Retired pool corrections and remaining reset coverage

On the `e300919` pin, k-pool prefix retention, active-sequence pool scoring and
explicit recurrent-state clearing are upstream. Their local patches, exclusive
fixtures and late host-source build group were retired after the removal gates
in the [master refresh record](research/llama-cpp-master-refresh-2026-11-22.md)
passed.

- K-pool: master's `kpool_layout_update` retains cells and complete pools
  before a stale position. Same-socket prefix reuse, lifecycle slot/history
  reuse and a 71,982-token cached prefix were observed on the candidate. The
  old integer oracle cannot be mechanically extracted from the reorganized
  upstream code, so it is recorded as superseded rather than silently
  repointed.
- Active pools: upstream PR 32519 merged commit `6792507b` is an ancestor of
  the pin, and the local one-file patch reverse-applies cleanly to a clean
  `e300919` checkout. The 56-case actual-API oracle passed against the exact
  candidate image libraries; the old-policy control failed `idle-second` and
  all four production assertion guards were hit. This covers pool, mask and
  padding bookkeeping, not GPU attention arithmetic or concurrent generation.
- Recurrent reset: the six-graph actual-helper fixture was compiled against
  the new source and CPU libraries after removing only the deleted
  `llm_graph_params::hparams` assignment. It passed finite and poisoned reset
  rows, empty clears, extra-state copies, unowned recurrent words and unchanged
  attention/indexer payload.

The production image omits these diagnostic probes. The
[native kit](../tools/llama-acceptance/README.md#gpu-poisoned-reset-coverage)
builds the six-graph recurrent reset oracle against the pinned source.
Require CPU and GPU execution with matching libraries and rejection of the
old scale-by-zero behavior on poisoned rows. Save/restore is a separate gate.
Populated context, prefix reuse, edits, speculation,
concurrency, cancellation and changed-media histories remain necessary where
applicable. Never time a layout-verifier image as if it were the normal
candidate.

#### Fast Flash-Next state screen

Before a large llama.cpp refresh matrix, run
`applications/llama-cpp/test-qwen4exp-state.cpp` with `--state-smoke`.
It prefills 4096 deterministic tokens, decodes two more, saves sequence state
and compares the next token's full logits after ordinary restore and three
clear-and-restore cycles. It uses no sampler, speculative decoder, harness,
HTTP service or causal-mode transition. The default without `--state-smoke`
retains the causal-transition regression test.

Compile the fixture in the matching llama.cpp builder, against that build's
headers and libraries. Do not reuse a fixture executable across different
patch stacks. `common_params` has no stable ABI. Keep the resulting executable
below the checkout's ignored `build/` tree and bind it read-only into the
corresponding runtime image. Use the normal rootless, read-only, network-none
GPU confinement and only the selected render node.

Inside that runtime, the direct-reader invocation is

```sh
env -u GGML_CUDA_ENABLE_UNIFIED_MEMORY /opt/probe/test-qwen4exp-state \
  --state-smoke --model /models/FIRST_FLASH_NEXT_SHARD.gguf \
  --device ROCm0 --gpu-layers 999 --flash-attn on \
  --ctx-size 8192 --batch-size 2048 --ubatch-size 2048 \
  --cache-type-k f16 --cache-type-v f16 --load-mode none \
  --lazy-mode on-direct --override-tensor per_layer_token_embd.weight=CPU \
  --no-host --fit off
```

Set `PARACETAMOL_QWEN4EXP_QSA_KERNEL=1` and
`PARACETAMOL_QWEN4EXP_QSA_GRAPH=1` when testing the accepted compact-graph
stack. Leave them unset for upstream attention. The state modes print those
switches and graph-disable overrides and can also test unpatched upstream.

For the managed Flash-Next PLE convolution on `gfx1151`, set both switches
to `1` and replace `--state-smoke` with `--ple-graph`. This mode loads the
target with four unified slots and no warm-up. It reserves 14 model graphs
without decoding. For one and four sequences, require im2col at 1, 4 and 8
tokens per sequence and direct depthwise convolution at 9, 211 and 255.
At 256 only the single-sequence graph should select im2col for the bulk
fusion. Repeat with `PARACETAMOL_QWEN4EXP_PLE_CONV=0` and require that
only that last selection changes. The test checks graph construction.
Use the native operator checks, dispatch trace and xhigh gateway screen
for kernel arithmetic, activation and the coding result.

For a separate DFlash2 graph check on the managed Flash-Next target, set
both switches to `1` and replace `--state-smoke` with `--feature-capture`.
Use the same model and batch settings on `gfx1151`, with HC fusion enabled.
Check the offload log and actual kernel dispatch separately.
This mode requests the five reviewed
pre-PLE layer inputs (6, 16, 26, 36 and 46) without a draft. It crosses the
HC injection threshold on the first 292-token prompt batch, then checks the
90- and 4-token tails. Require finite, nonempty host feature rows and
bit-identical final-position logits for every batch across the plain repeat,
capture enabled and capture disabled. Retain the r98 negative control.
The check isolates target graph scheduling. It cannot certify device transfer,
proposal verification or the quality of sampled output.

For an unpatched control, replace `--lazy-mode on-direct` with
`--lazy-mode off` and check available memory first. This makes the embedding
table resident and is not the managed long-context policy. On the October 6
Strix Halo screen it reached about 109 GiB of used host memory at 8K context.
Do not substitute mmap for this control without a separate residency check.

Any nonfinite logit, top-1 mismatch or normalized squared error above `1e-6`
fails the screen. Load time and test time are printed separately. A passing
screen is permission to continue acceptance, not evidence of long-context
quality, speculative correctness or a production-ready source update.

For a prefill-convolution change, also require the 32K kernel activation: 576
`gdn_conv_direct_kernel`, 16 `ple_conv_kernel`, no prefill `im2col`, and the
matching concat tails, plus the ordinary-gateway 128K ABBA inside the 5% gate.
The r97 record gives a passing example at 726.41 → 751.14 pp/s and
19.72 → 20.38 generated tokens/s. Its first block remains REVIEW. For a
runtime change, also verify the hash-pinned locks: rebuild the runtime twice
without cache, compare the installed site-packages payload (`find` plus
`sha256sum`), and confirm a deliberately corrupted hash fails. Image IDs remain
build-instance metadata; compare content, not IDs.

For a separate cross-build logit comparison, repeat the unchanged baseline
in independent processes first. A fixed sampler seed does not establish
bit-identical inference across processes. Keep the same teacher-forced
tokens and compare full-vocabulary vectors, including a real-source input
rather than only repeated synthetic tokens. If the baseline itself varies,
record those controls before attributing a mismatch to a candidate. Do not
relax the within-process save/restore gate above. Isolated operator tests
against the unfused GPU path and CPU reference remain necessary, and a
passing retrieval answer alone is not a numerical-equivalence test.

#### Bounded coding-quality screen

Protocol/operator checks and coding quality answer different questions.
Use the tracked [llama.cpp maintainer kit](../tools/llama-acceptance/README.md)
for original public Go/Python toy tasks, independent value/ownership oracles,
explicit CPU sandbox preparation and trusted/known-bad self-tests. The kit
uses coding protocol `paracetamol.toy-coding.v2` with a 32768-token Go
ceiling and 8192 for Python; the grader image label must match. Its
predeclared first attempt, one repair when available and fresh seeds 1234/2026
after a miss retain separate results. Coding misses and coding output ceilings
remain REVIEW, not a deterministic engine defect or an erased first attempt. Sandbox
or prerequisite failures are BLOCKED. Public tests are withheld from model
requests, not secret. The kit is not a general coding benchmark, Pi runner or
Maki client; `tools/engine-smoke` is its small manual literal/tool screen.

Coding REVIEW is not an automatic source-update rejection or a requirement
for perfect one-shot code generation. Review the complete, unchanged
baseline/candidate attempt matrix, distinguishing an isolated miss recovered
by the predeclared repair or fresh attempts from persistent failure to
produce usable code. A maintainer may accept a documented inherited coding
limitation when matched evidence shows no candidate deterioration. Preserve
REVIEW and record that decision separately, never relabel the campaign PASS.
Persistent candidate failure against a usable baseline requires investigation
before acceptance. Persistent baseline failure makes this screen
non-discriminating, not evidence that the candidate is healthy. Do not change
budgets, seeds or oracles after observing results. This judgment cannot waive
protocol, sampling-policy, numerical, isolation, performance or hardware gates.

The [historical bounded screen](research/coding-quality-screen.md) preserves
its full task, attempt, oracle, toolchain and sandbox protocol. Its ignored
private kit is not available in a fresh clone. Exact reproduction requires the
complete hash-verified fixtures and toolchain manifests; otherwise declare a
new fixture identity rather than reconstructing historical bytes from prose.
The new public kit is not a recovery of that lost/private fixture identity.
Never weaken oracles, leak answers into prompts, retry after observing a
miss without a predeclared protocol, or replace an earlier miss with a later
pass. Generated-code execution needs the recorded CPU-only no-network
sandbox and exact-owned cleanup. Infrastructure failures are not model-quality
results, and a single task miss does not establish an engine defect.

## Source-revision acceptance checklist

Users build a source checkout locally; this checklist accepts the relevant
source/pin/runtime tuple, not a versioned release package. Apply checks to the
change's actual scope and record unavailable hardware or services explicitly.
Do not add tags, release branches or stable-interface obligations merely to
use this checklist.

### Source and documentation

- [ ] Working tree contains only intended changes.
- [ ] All new upstreams use full commits or image digests.
- [ ] Default image tags match the pins.
- [ ] Current guidance matches the checkout; historical versions/commands are
      explicitly labelled evidence rather than runnable current instructions.
- [ ] `THIRD_PARTY_NOTICES.md` matches built and downloaded components.
- [ ] `catalog/README.md` describes new content/license classes.
- [ ] User README quick-start and focused `docs/guides/` examples are current.
- [ ] Maintainer docs still point to real files and commands.
- [ ] Local Markdown links and section anchors pass the unit-test check.

Useful searches:

```bash
rg -n 'TODO|FIXME|WIP|latest|main' \
  Containerfile applications catalog internal docs README.md
rg -n 'localhost/paracetamol:|_COMMIT|_VERSION' .
```

`latest` or `main` may appear in explanatory prose, but must not be a stored
source revision or image base.

### Catalog and provenance

- [ ] Catalog and benchmark resources parse as JSON.
- [ ] All model revisions are full 40-character commits.
- [ ] Sizes and SHA-256 values come from pinned metadata or verified bytes.
- [ ] License URLs point to the exact relevant source/revision where possible.
- [ ] `NOASSERTION` is used for unresolved repacks/conversions.
- [ ] Every bundle is in `all` and `llama`.
- [ ] `content install all --dry-run` counts and disk totals look intentional.

### Automated and container checks

- [ ] Static checks and full unit suite pass.
- [ ] All images build from cache.
- [ ] All images build without cache after base/dependency changes.
- [ ] `pip check` passes in the content-tools and application environments.
- [ ] CPU HTTP smoke passes for the llama.cpp server and gateway.
- [ ] Batch dry-runs are confined and reference installed paths.
- [ ] No managed test container remains:

  ```bash
  podman ps -a --filter name=paracetamol
  ```

### Hardware acceptance

- [ ] The finite [target-hardware acceptance matrix](hardware-acceptance.md)
      records current results or explicit `N/P` reasons.
- [ ] `acceptance` passes, or its checkpointed result records reviewed
      failures and explicit profile-level `N/P` cases.
- [ ] RX 9060 family diagnostics and forced/auto profile tests pass.
- [ ] R9700 or RX 9070 family diagnostics and forced/auto profile tests pass.
- [ ] Strix Halo diagnostics and forced/auto profile tests pass.
- [ ] Strix Point diagnostics and forced/auto profile tests pass.
- [ ] Representative inference passes for affected presets and backends.
- [ ] Relevant managed benchmark completes and records expected metadata.
- [ ] A relevant `benchmark llama-cpp throughput --dry-run` resolves the
      intended preset and backend without starting a container.
- [ ] Speculative benchmark resume skips intact completed entries and rejects
      changed catalog/runtime inputs, rebuilt image IDs, and mismatched result
      files.

## Routine housekeeping

### Before working

```bash
git status --short
make test
podman ps -a --filter name=paracetamol
```

This distinguishes pre-existing local changes and containers from work created
in the current session.

### Periodically

- Review upstream releases and security notices for Ubuntu, ROCm, content
  download tooling, and llama.cpp.
- Review model cards and licenses at pinned revisions for later changes or
  takedowns.
- Check whether gated-model access behavior changed.
- Build without cache to expose transitive dependency drift.
- Run `pip check` in all final images.
- Run `content install all --dry-run` and compare counts/size with user
  documentation.
- Verify a rotating sample of installed bundles by full SHA-256.
- Inspect disk use:

  ```bash
  podman system df
  du -sh "${XDG_DATA_HOME:-$HOME/.local/share}/paracetamol" 2>/dev/null
  ```

- Back up user-owned persistent subtrees.

Do not automate dependency or model upgrades directly into the main branch.
Discovery may be automated; pin selection, license review, and compatibility
acceptance require maintainer judgment.

## Backup and recovery

The [persistent-data](guides/operations.md#persistent-data) and
[scoped-cleanup](guides/operations.md#scoped-cleanup) sections define what is
irreplaceable and what each cleanup scope owns. Review those paths and back up
user input, output, state, local models, and benchmark results
before any destructive source-update housekeeping. Catalog content and generated
caches are reproducible, although replacing them may be expensive.

For a safe rebuild:

1. Stop applications.
2. Back up user-owned data.
3. Build new image tags.
4. Start in CPU mode.
5. Run GPU diagnostics.
6. Test existing content and presets without reinstalling them.
7. Only then remove obsolete images.

## Failure guide

### Build-time patch no longer matches

The upstream source changed. Diff the old and new commits, understand the new
behavior, and rewrite the strict patch. Do not weaken `replace_once` or skip
the patch.

### Cleanly applied patch with a performance regression

A patch can apply cleanly and stop activating after upstream moves its
matcher, dispatcher or graph shape. Do not delete it or move the accepted
baseline on the assumption that it is broken. First confirm activation on the
focused route, then use the matched A/B/C/D attribution procedure in the
[patch-refresh companion](llama-cpp-patch-maintenance.md#attribute-a-visible-performance-regression).

### `pip check` fails

The selected pins are not a consistent environment. Fix requirements or
constraints; do not add `--no-deps` merely to complete the build.

### Catalog refuses to load

Read the exact loader error. Common causes are a short revision, invalid
SHA-256, unsafe path, duplicate destination, unknown selector, or an unknown
template or companion reference.

### Setup reports size or hash mismatch

Paracetamol will not overwrite an installed file. Determine whether it is:

- user content at a managed destination;
- an old pinned model revision;
- an incomplete manual download;
- upstream content that changed unexpectedly despite the same revision.

Move the file aside explicitly, verify provenance again, and rerun
`content install TARGET`. A remote mutation at an immutable-looking revision
is a security/provenance event and should not be normalized by updating the
hash without investigation.

An exact-size staging file that fails SHA-256 is different: Paracetamol preserves
it beside the expected path with an `.invalid-*` suffix. Retrying can then
download or reuse a verified replacement without deleting other resumable
staging. Inspect the quarantined file if the mismatch may indicate remote or
storage corruption.

### Hugging Face returns 401 or 403

Check repository visibility, gating, account acceptance, and `HF_TOKEN`.
License-risk acknowledgment in Paracetamol does not grant upstream account access,
and an HF token does not replace `--acknowledge-license-risk`.

### Preset template or companion mismatch

The llama.cpp entrypoint refuses an unknown chat template or an incomplete
target/draft/projector tuple before starting the model. Check the catalog
preset, the installed bundle readiness and the image entrypoint mapping
together. Installation never regenerates a template or a companion filename
from a host-side alias table; see
[preset fields](content-catalog.md#add-a-direct-artifact) for the reviewed
contract.

### Container already exists

Use:

```bash
./paracetamol logs APPLICATION
./paracetamol stop APPLICATION
```

If normal stop cannot recover an abandoned managed container, inspect it with
Podman before using `./paracetamol cleanup containers` and confirming its plan.
The cleanup plan includes containers with reviewed managed ownership labels,
including benchmark, diagnostic, shell and downloader roles as well as
applications. A canonical application name, exact legacy transient name or
generated downloader prefix is not an ownership exception. Unlabelled
containers require manual verification and explicit operator removal.
Cleanup never removes persistent data unless the explicit `data` scope is
selected and its plan is confirmed.

### Profile mismatch or unsupported architecture

Confirm the selected render-node set with `doctor`. A forced profile is
an assertion, not a compatibility override. Do not map an untested
architecture to the nearest known profile merely to let startup continue.
