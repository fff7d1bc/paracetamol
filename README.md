# Paracetamol

Paracetamol builds and runs local AI applications as rootless containers. It
pins the software, verifies models, and keeps persistent data outside the
images. The name is a small joke about making local AI less painful.

It currently manages one application: llama.cpp, for text inference, terminal
sessions and image-capable Flash-Next models. A lazy gateway serves one
verified llama.cpp inventory through one OpenAI-compatible API.
Application images are built locally, not downloaded from Paracetamol.

The managed AMD builds target RDNA 4 (`gfx1200` and `gfx1201`), Strix Halo
(`gfx1151`) and Strix Point (`gfx1150`). The project is pre-release. A successful
build or CPU startup does not prove GPU inference works on a particular host.
See the [hardware acceptance record](docs/hardware-acceptance.md) for tested
machines, workloads and remaining gaps.

## Why Paracetamol

- Software, application sources and models use immutable pins.
- Downloads are size- and SHA-256-verified, resumable and license-aware.
- Containers are rootless, read-only and capability-free, with only the exact
  selected GPU devices. The direct server publishes on loopback by default.
- `doctor` explains host readiness problems. `acceptance` verifies host device
  access and runs one bounded, checkpointed real GPU workload.
- The gateway loads models on demand and exports native Maki configuration.
  Other clients can use the same OpenAI-compatible API.

For llama.cpp, Paracetamol deliberately keeps a pinned upstream base and a
reviewed, broken-out patchset rather than adopting a performance fork wholesale.
That keeps local changes visible and lets us compare upstream with selected
patches when investigating regressions. The
[design rationale](docs/architecture.md#upstream-base-and-broken-out-patches)
explains the benefits and maintenance costs.

## Requirements

The Linux host needs rootless Podman, GNU Make, Go 1.26 or newer, a C compiler
and glibc development headers. The checkout launcher builds its local binary
automatically. Binaries, Go caches and temporary build state stay below the
ignored `build/` directory. Use the checkout, not a copied bare binary.

Development hosts have used conventional Fedora, Fedora Kinoite 44,
Ubuntu 26.04 and SteamOS 3.8. The Strix Halo host now runs conventional Fedora
45. These are host observations, not distribution-wide certification or fresh
inference acceptance after a firmware or OS upgrade.

GPU use needs read/write access to `/dev/kfd` and the selected
`/dev/dri/renderD*` nodes. Run `doctor` before changing permissions or kernel
settings. See [host GPU access and memory setup](docs/guides/tuning.md#host-gpu-access)
for remediation. Remote clients need only their own application and network
access to the GPU host, not a Paracetamol checkout.

## Quick start

Clone the source, inspect the host and build its images locally.

```bash
git clone https://github.com/fff7d1bc/paracetamol.git
cd paracetamol
./paracetamol --version
./paracetamol doctor
./paracetamol build all
./paracetamol doctor
```

`build all` builds the llama.cpp image and the independent `content-tools`
downloader. You can instead build only what you need with `build llama-cpp`;
in that case also run `./paracetamol build content-tools` before installing
models. Application-only builds do not include the downloader.

Persistent data defaults to
`${XDG_DATA_HOME:-$HOME/.local/share}/paracetamol`. Before a large install,
choose a filesystem with enough space. To change the location, run
`./paracetamol config init` and edit `[storage].data_dir` before downloading.
Existing data is never migrated automatically. See
[persistent data](docs/guides/operations.md#persistent-data) for precedence
and safe moves.

Choose models before downloading. Recipes range from hundreds of MiB to more
than 100 GiB, so inspect the plan and license requirements first.

```bash
./paracetamol content list
./paracetamol content install llama-cpp qwen3.8 --dry-run
```

Set `HF_TOKEN` when needed for Hugging Face access. Authentication does not
replace the license-risk acknowledgment. The
[content guide](docs/guides/content.md) covers recipes, exact bundles,
verification, mirrors and imports.

### Text inference through the gateway

Start with the dense Qwen3.8 27B recipe if the model and its runtime memory
fit your host. It installs a 29.30 GiB Dynamic Q8_K_XL GGUF.

```bash
./paracetamol content install llama-cpp qwen3.8
./paracetamol run gateway
```

Open `http://127.0.0.1:7455/` for connection instructions, the searchable model
list and Maki configuration downloads. The gateway exposes a frozen inventory
of compatible, receipt-verified models and starts no backend until the first
inference request. It allows one loaded model at a time by default.

Install Maki separately on macOS or Linux and follow the
[native Maki guide](docs/guides/remote-maki.md). Other OpenAI-compatible clients
can use `http://127.0.0.1:7455/v1` and a model ID from the gateway page.

For high-memory Strix Halo hosts, the separate Qwen3.8 Flash-Next recipe offers
plain and DFlash2 variants with image input. It needs more than 100 GiB of
model storage, fast local storage and explicit license-risk review. Regular
Flash-Next DFlash2 at `xhigh` is the Maki export's preferred model when present.
Dense Q4 and other optional variants remain available. See
[choosing a managed model](docs/guides/applications.md#choosing-a-managed-qwen-preset)
for commands, memory limits and measured tradeoffs.

On Strix Halo with ROCm, [NemoChonk Nano Preview](docs/guides/applications.md#trying-nemochonk-nano-preview)
supports text and function tools with 54.04 GiB of weights. Install it with
`./paracetamol content install llama-cpp nemochonk-nano`.

For an isolated direct server or interactive terminal instead of the gateway:

```bash
./paracetamol run llama-cpp server --preset unsloth-qwen3.8-27b-ud-q8-k-xl
./paracetamol run llama-cpp cli --preset unsloth-qwen3.8-27b-ud-q8-k-xl
```

Run those alternatives separately. The direct server uses port 8080. The
[llama.cpp guide](docs/guides/applications.md#llamacpp) covers contexts,
reasoning, tool calls, ROCm/Vulkan, local GGUFs and multi-GPU runs.

## Everyday use

Let the default `auto` profile select hardware. Inspect local state and the
gateway's live allocation with:

```bash
./paracetamol status
./paracetamol status gateway
./paracetamol status gateway --requests 10
```

Foreground runs own their lifecycle. Ctrl-C stops the service and removes its
owned containers. The [operations guide](docs/guides/operations.md#status-logs-and-stop)
also covers detached runs, logs, stop commands and shareable llama.cpp reports.

For remote access, publish only on intended trusted addresses, restrict the
port with your firewall and consider
[Bearer authentication](docs/gateway.md#optional-authentication).
HTTP does not encrypt credentials or prompts. Direct applications are
unauthenticated unless their reviewed mode explicitly provides authentication.

```bash
./paracetamol run gateway --listen 192.0.2.10 --port 7455
```

`192.0.2.10` is a documentation address. Substitute the host's intended address.
Repeat gateway `--listen` for additional exact IPv4 or IPv6 addresses on the
same port. Local IPv4 loopback remains available. Direct application servers
still accept one address. See [gateway configuration](docs/gateway.md#configuration)
for address lists and precedence.
See [remote client setup](docs/guides/remote-maki.md) before exposing a service.

Before updating, review the [upgrade notes](docs/guides/upgrade-notes.md) for
retired applications, model ID changes and client refreshes. You can follow
`master` or select a full Git commit and build its pinned software and catalog.
Record the working revision before changing it. Selecting an older commit
does not roll back persistent data or guarantee byte-identical image rebuilds.

After onboarding or updating a suitable GPU host, inspect and run the bounded
smoke suite. It verifies host GPU access and runs one real GPU benchmark, not
just startup checks.

```bash
./paracetamol acceptance --dry-run
./paracetamol acceptance
```

The [acceptance walkthrough](docs/guides/operations.md#target-hardware-smoke-acceptance)
explains prerequisites and resume. Use the
[tuning and benchmark guide](docs/guides/tuning.md#benchmarks) for repeatable
performance comparisons rather than treating smoke success as a speed claim.

## Documentation and development

The [documentation index](docs/README.md) routes user guides, maintainer
contracts and research records. Start with:

- [Applications](docs/guides/applications.md) for the llama.cpp application,
  managed models, APIs and clients.
- [Content](docs/guides/content.md) for downloads, licensing, recipes and
  exact bundles.
- [Operations](docs/guides/operations.md) for builds, caches, image transfer,
  persistent state and scoped cleanup.
- [Tuning and benchmarks](docs/guides/tuning.md) for GPU access, device
  selection, APU memory, hardware limits and measurement.
- [Upgrade notes](docs/guides/upgrade-notes.md) before updating an older setup.

Built-in guides provide copyable walkthroughs. Command-specific help is the
authoritative interface reference.

```bash
./paracetamol guide
./paracetamol --help
./paracetamol run --help
```

For development, run `make check`, `make test` and `make static`. See
[CONTRIBUTING.md](CONTRIBUTING.md) for the full baseline and bug-report guidance,
and [development and deployment](docs/testing-and-release.md#development-and-deployment)
for build variants, checkout transfer and custom product identities.
Report security issues through the private path in [SECURITY.md](SECURITY.md).

## License

Paracetamol source uses the [BSD 3-Clause License](LICENSE). Downloaded models
and third-party components retain their own terms. See
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and
[catalog policy](catalog/README.md) before using them.
