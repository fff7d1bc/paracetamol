# Paracetamol Agent Notes

## Project purpose

Paracetamol bootstraps locally built, rootless ROCm application containers and
verified persistent content for AMD `gfx1150` (Strix Point), `gfx1151` (Strix
Halo), `gfx1200` (Radeon RX 9060 family), and `gfx1201` (Radeon AI PRO R9700
and Radeon RX 9070 family). It manages llama.cpp, the only supported
application and text-inference engine. The former ComfyUI application and the
opt-in Gufo engine are retired; see their
[ComfyUI](docs/research/comfyui-retirement-2026-11-24.md) and
[Gufo](docs/research/gufo-retirement-2026-11-24.md) retirement records before
proposing another application or engine.

The project does not publish or depend on prebuilt Paracetamol application
images. A successful build or CPU startup is not evidence that GPU inference
works on any target hardware class.

## Documentation routes

Read the [documentation index](docs/README.md) before a non-trivial change. It
routes user guidance, maintainer contracts, and research records without
making every document mandatory startup reading.

- Read [architecture and invariants](docs/architecture.md) before changing
  control-plane ownership, images, runtime isolation, storage, or trust
  boundaries.
- Read [testing and release](docs/testing-and-release.md) before selecting
  higher-tier checks, release acceptance, or destructive housekeeping.
- Read [upgrading](docs/upgrading.md) before changing external pins,
  dependencies, base images, ROCm, or application sources.
- For llama.cpp refreshes or inference regressions, start with
  [llama.cpp maintenance](docs/llama-cpp-maintenance.md) for the accepted
  baseline, open issues, test sequence and evidence needed to resume work.
  Use the tracked [maintainer acceptance kit](tools/llama-acceptance/README.md)
  for production-path regression cases; a short suite alone is not source-update
  acceptance, and missing required gates remain BLOCKED/deferred.
  Prioritize regular Qwen3.8 Flash-Next 125B plain and greedy DFlash2.
  Keep [Qwen4 35B-A3B runs and fixes](docs/llama-cpp-maintenance.md#scope-of-a-bounded-refresh)
  best effort. Check for shared failures, then defer 35B-only tuning.
  Assess future Qwen4 Flash or 27B models independently.
- Read [content catalog maintenance](docs/content-catalog.md) before changing
  models, bundles, recipes, licenses, or benchmark resources.
- New or changed GGUF content also needs the
  [model admission](docs/model-admission.md) audit and the reviewed-template
  ledger.
- Read [extension points](docs/extending.md) before adding or changing an
  application, command family, mode, or profile.
- Read the [archived coding-agent evaluation record](docs/research/coding-agent-evaluation.md)
  before changing frozen tasks or hidden fixtures. The Pi runner is retired.
- Read [hardware acceptance](docs/hardware-acceptance.md) before making a new
  GPU, profile, ROCm, memory-policy, or inference claim.

Research and case-study records remain discoverable through the documentation
index. Read only the record relevant to the current task.

Source files and tests are authoritative. The documentation index maintains
one [source-ownership map](docs/README.md#source-ownership). Use it to find the
owning boundary rather than duplicating a rule at callers. When behavior,
counts, versions, commands or defaults change, update the affected prose in
the same change.

Keep `README.md`, `docs/guides/` and `docs/gateway.md` user-facing. The other
live references directly below `docs/` are maintainer-facing. Dated evidence
belongs under `docs/research/`, with exact inputs, limitations and links back
to current policy. Do not turn temporary analysis or a historical experiment
into a current source of truth.

`tools/llama-acceptance/` is an opt-in
maintainer gate using the ordinary gateway, with tracked fixtures and private
results below `build/`. The checker owns no backend lifecycle. The separate
[`llama-campaign` coordinator](tools/llama-acceptance/runner.md) supervises only
its own foreground gateways on prepared builds. Generated-code execution
requires the explicit CPU-only grading sandbox. `tools/engine-smoke/` is the
small manual pre-acceptance screen beside it: seven greedy cases and a CPU-only
coding sandbox, no lifecycle, evidence below `build/`. Preserve first attempts,
predeclared repairs/fresh seeds and independent oracles. A public oracle is
withheld from model requests, not secret. `evaluations/coding/` remains
archived evidence, not an active Pi runner. Native Maki configuration export
does not own client execution, installation, sandboxing, credentials or user state.

Selected private evidence may be copied from `build/` into the ignored root
`archive/` for operator-managed retention and backup. Never use it as a required
test input, build output directory, deployment input or cleanup target.

## Behavior to preserve

Treat these as architectural invariants unless the task explicitly redesigns
them:

- Application images are built locally from immutable base, source, and
  dependency pins. Separate applications have separate final images. Every
  managed GPU application derives from the explicitly tagged minimal ROCm
  runtime and does not inherit an unrelated application or build payload.
- Every managed GPU application follows the single project `ROCM_VERSION`.
  Native build tooling does not permit a second ROCm release. Upgrade the
  shared runtime, application tags, and native toolchains together, then
  accept the resulting tuple on the applicable hardware classes.
- Managed containers are rootless, read-only, capability-free, and use
  `no-new-privileges`. Each application receives only its own writable
  `/data`; managed content is mounted separately and read-only below
  `/content`; temporary writes use explicit `tmpfs` mounts.
- GPU runs expose `/dev/kfd` and only the exact selected render-node set. CPU
  mode exposes neither. Multiple render nodes are never guessed, and an
  application must explicitly declare support before one workload may receive
  more than one.
- Forced profiles are checked against the architecture applications see.
  Host profile identities come from `internal/platform/`; Containerfile target
  lists and container-side Python or shell mappings must agree with it.
- Network-facing applications use private rootless networking and publish
  exactly one TCP port. The default host address is `127.0.0.1`. An explicit non-loopback
  address must remain visibly warned about. Direct applications remain
  unauthenticated unless their reviewed mode explicitly provides it. The
  gateway supports optional Bearer authentication, which does not encrypt HTTP
  or protect private backend ports from untrusted local processes.
- One text engine is supported: llama.cpp. A second engine would need its own
  matched quality matrix, including repeated coding seeds; speed alone never
  promotes an engine, and a repeated or deterministic quality failure removes
  the route rather than keeping a faster-but-worse option. The retired Gufo
  experience and its restart requirements are recorded in
  `docs/research/gufo-retirement-2026-11-24.md`.
- The foreground inference gateway exposes only its selected applications and
  a frozen receipt-verified startup inventory. Omitted application selection
  discovers every built application with at least one schedulable verified
  model; any explicit selection is strict and replaces discovery. It eagerly
  loads no backend, keeps one application allocation resident, publishes
  backend containers only on ephemeral loopback ports, and removes only an
  exact current-instance container bearing all gateway ownership labels.
  Startup never reclaims another process's backend or infers staleness from
  its instance label. Gateway startup, direct llama.cpp launches and cleanup
  affecting gateway resources share a retained local ownership reservation,
  including while the gateway has no loaded backend. Data deletion must not
  remove or bypass that reservation.
- Downloads use full Hugging Face revisions, plus exact byte sizes and SHA-256
  hashes. Applications must not silently fetch unpinned model content.
- Managed content is runtime-ready only with a current verification receipt.
  Missing or stale receipts require a normal installer pass; runtime gates do
  not silently hash large files.
- Remote imports remain one-file, allowlisted, schema-valid content packs and
  reuse the normal installer; they never become an arbitrary URL downloader.
- Missing or ambiguous license information remains `NOASSERTION` and requires
  explicit acknowledgment. Do not infer a repack's license from its upstream
  base model.
- Source patches, catalog validation, and benchmark transformations fail
  closed when upstream structure or pinned bytes change.
- Cleanup is scoped to Paracetamol-owned resources. Direct-application stop
  and confirmed container cleanup verify ownership labels and remove captured
  full container IDs, not reusable names. Failed application or benchmark
  launches may remove only their own launch instance. Never introduce a general
  Podman or system prune.

Use project terminology precisely:

- a **profile** selects hardware behavior;
- an **application** is an independently built image or service;
- a command **mode** is an operation such as llama.cpp `server` or `cli`;
- a **bundle variant** selects model precision or behavior.

Keep these dimensions orthogonal instead of encoding their cross-product in
top-level commands or profile names.

For llama.cpp, keep guided content recipes organized by model family. A
recipe may install multiple reviewed variants from the same family when they
form one practical selection. Give unrelated families
separate recipes even when they share a use case; do not group them under
subjective role names such as `agents`, `assistants`, or `coding-models`.
Precision, MTP, and other advanced controls may remain exact bundles when they
would only clutter the guided menu.

## Working agreements

### Current project phase: public pre-release

Paracetamol is public but has not yet promised stable interfaces. Backward
compatibility is a design consideration, not a release constraint. Avoid
arbitrary interface churn, but do not preserve an awkward command, state
layout, module boundary, schema, image structure, or internal API merely
because it already exists. Breaking changes must be deliberate, coherent, and
documented for current users.

When the existing structure obstructs a feature, creates conceptual overlap,
or makes the system harder to maintain, actively consider a coherent refactor
or breaking redesign, including changes with a large blast radius. Prefer
making the whole design fit together now over accumulating compatibility
layers before a stable release. Reassess this policy before declaring stable
interfaces or when this section is removed. This does not relax the project's
mutation safety, verification, licensing, isolation, or testing requirements.

- Preserve existing user changes and untracked files. Inspect
  `git status --short` before editing and keep unrelated work out of the diff.
- Keep personal infrastructure details out of tracked files and commit
  messages, including examples, tests, logs, and research notes. Use fictional
  addresses and generic paths unless publication is explicitly requested.
  Permission to access a machine or inspect local data does not imply
  permission to publish its identifiers.
- Prefer the smallest direct design that satisfies the current need. Do not
  add speculative layers, flags, configuration, applications, or dependency
  machinery for possible future use.
- Delegate suitable independent work to `gpt-6.1-sol` subagents at `high`
  reasoning effort without asking each time. The main agent owns the plan,
  integration, review, and acceptance, and should handle work itself when
  delegation would not help. Keep worker file ownership explicit.
- Fix a shared invariant at its owning boundary rather than duplicating
  defensive checks at callers.
- Preserve Go 1.26 compatibility. The host control plane should prefer the Go
  standard library; add a module dependency only for a concrete need that
  cannot be met cleanly by existing facilities. Python is allowed for
  container-owned application logic, pinning and download tooling, and frozen
  evaluation fixtures, not for the host control plane.
- Keep all generated Go binaries, caches, module state, and temporary build
  files below the anchored ignored `/build/` directory.
- Container dependencies must be pinned and consistent. Do not loosen pins,
  add `--no-deps`, or weaken `pip check` merely to make an image build.
- New build-context inputs must be added to the `.containerignore` allowlist.
- Keep application, profile, mode, and bundle changes in their documented
  extension points. Do not expose an upstream command surface
  wholesale.
- Update user documentation when commands, flags, defaults, state locations,
  exit behavior, or requirements change. Update maintainer docs when ownership
  or maintenance procedure changes.

## Host build and development commands

The host control plane currently supports Linux. Platform-qualified paths
below `build/` separate local artifacts and caches; they do not claim that the
complete controller is portable to another operating system.

- `make build` incrementally builds the checkout binary; use `make -B build`
  for final verification of Go or Makefile changes.
- `make check`, `make test`, and `make static` are the routine host checks.
- Normal builds use CGO, glibc, and the host NSS resolver. They require a C
  compiler and glibc development headers. `make static` is the explicit
  pure-Go build and does not support NSS-only name sources such as mDNS.
- `make race` is an optional native-Linux Go race-detector pass using the same
  CGO toolchain as the normal build.
- `make clean` removes only the anchored repository-local `build/` tree.

Normal targets use the installed Go 1.26 toolchain through
`GOTOOLCHAIN=local`. Use an explicit override such as
`make GOTOOLCHAIN=auto -B build` only when automatic toolchain selection is
intentional; Go module, cache, temporary, and telemetry state remains below
`build/`.

Use `./paracetamol` for normal execution. The binary resolves catalog,
Containerfile, and other runtime resources from its source checkout, so a bare
copied binary is not an installation contract.

## Commit discipline

A feature, bug fix, or other requested file-changing delivery is not complete
until its intended changes have been committed. Create one or more focused,
independently reviewable commits before reporting completion; do not wait for
the user to ask for a commit. Read-only reviews and brainstorming remain
non-mutating and must not create an empty or unrelated commit.

Before every commit:

- inspect `git status --short` and the complete working-tree diff, including
  every untracked file intended for the commit;
- run `git diff --check`, focused tests, and the relevant broader checks;
- stage only explicit intended paths, never `git add .` or `git add -A`;
- inspect the complete staged diff and `git diff --cached --name-only`; and
- keep unrelated user changes and untracked files out of the commit.

After every commit, inspect `git show --stat HEAD` and `git status --short`.
Do not amend, squash, rebase, or otherwise rewrite commits unless the user
explicitly requests it.

## CLI, subprocess, and mutation safety

- Keep parsing and subcommand structure explicit and covered by focused tests.
  Usage text, copyable examples, defaults, environment precedence, and README
  examples must agree.
- Use explicit subprocess argument lists, never shell strings containing
  user-controlled values. Prefer structured external output over parsing
  human-oriented output.
- Do not impose arbitrary deadlines on builds, downloads, inference, or other
  intentionally long operations. Bounded probes and local HTTP checks should
  have appropriate timeouts and controlled errors.
- Keep filesystem, process, clock, network, and device boundaries small enough
  to substitute in tests.
- Validate the complete content or cleanup plan before mutation when
  practical. Refuse unsafe paths, collisions, unexpected file types, size/hash
  mismatches, and ambiguous device selection before destructive work.
- Preserve resumable staging and atomic installation. A partial download must
  not look installed; installed bytes must be validated before staging is
  moved or removed.
- Local mirror reuse must remain size- and SHA-256-gated. Never move a
  candidate outside the validated mirror root, allow mirror/data overlap, or
  remove failed or interrupted staging.
- Destructive persistent-data operations require an explicit scope and
  confirmation. Preserve irreplaceable `custom-loras`, `input`, `output`,
  `state`, `user`, and benchmark data unless the selected operation clearly
  owns them.
- Make child-container, temporary-cache, and benchmark cleanup explicit.
  Preserve `finally`-style cleanup and suite checkpointing when failures or
  interruptions occur.
- Keep dry runs honest: use the real planning and validation paths, start no
  workload, download nothing, delete nothing, and do not create the persistent
  data directory.
- When partial success is possible, report what completed, what remains, and
  whether retrying resumes or repeats the work.

Paracetamol's CLI is currently human-oriented. Do not silently introduce a
machine-readable stdout contract or move established output between stdout and
stderr as incidental cleanup; define and test such a contract deliberately.

## Testing and verification

Test behavior and failure paths in proportion to risk. Prefer package-local Go
tests, `t.TempDir`, small fixtures, and fakes at network, Podman, process,
clock, and filesystem boundaries.

For every change, run the applicable Tier 1 checks:

```sh
make check
make test
make static
PYTHONPYCACHEPREFIX=/tmp/paracetamol-pycache python3 -m compileall -q applications containers evaluations tests
bash -n applications/llama-cpp/entrypoint.sh
find catalog -type f -name '*.json' -print0 | \
  xargs -0 -n1 python3 -m json.tool >/dev/null
git diff --check
```

Also apply the relevant higher tier:

- CLI changes: inspect `--help`, incomplete-command guidance, and affected
  CPU/dry-run command composition.
- Catalog changes: load the full catalog and run
  `./paracetamol content install all --dry-run`; check counts, sizes,
  licenses, relationships and hashes.
- Container, dependency, patch, or entrypoint changes: build every affected
  target and run `pip check`; build all targets without cache for shared-base
  or release-sensitive changes.
- Application startup changes: perform CPU-only startup on loopback and
  confirm clean stop/removal. CPU mode is not inference acceptance.
- Runtime security changes: assert read-only root, dropped capabilities,
  exact mounts, networking, device exposure, and CPU device absence.
- Benchmark changes: use deterministic dry-runs first, preserve result/suite
  compatibility rules, and test cleanup and resume failure paths.
- Profile, ROCm, memory-policy, or inference changes: perform hardware
  acceptance on `gfx1150`, `gfx1151`, `gfx1200`, and `gfx1201` as applicable.

Ordinary development checks on a host without suitable target GPU capacity
must not run AI inference. Podman image builds, unit tests, catalog checks, CPU
startup, and non-inference diagnostics remain appropriate. Distinguish code
failures from unavailable hardware, host permissions, external services, or
gated content.

## Performance and maintenance rationale

Measure before optimizing. Compare the same image, catalog pins, profile,
render-node set, seeds, run count, cache mode, and runtime policy. Keep
benchmark inputs deterministic and machine-specific results out of catalog
source.
Performance acceptance belongs on representative target hardware.

For concurrent llama.cpp server measurements, make the client worker count
explicit and inspect the running server's slot and context settings. Report
aggregate generated tokens divided by total wall time, lines or requests per
second, and per-request latency. Do not sum per-request token rates. Validate
output quality and truncation because a throughput improvement is not useful
when it changes the workload's result.

During non-trivial changes, keep concise rationale near code where a plausible
refactor could break hidden behavior. Important hotspots include:

- duplicated host/container profile validation;
- exact-match upstream patching;
- Podman confinement argument ordering and ownership;
- content-addressed tree links and regular-file refusal;
- resumable staging, atomic moves, and approximate progress accounting;
- benchmark signature inputs, incremental suite state, and cleanup.

Comments should explain intent, coupling, operational limits, or revisit
conditions—not restate code or invent history.
