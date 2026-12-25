# Upgrade notes

[Documentation index](../README.md)

Paracetamol is pre-release. Commands, model selectors and checkpoint formats
can change before stable interfaces are promised. Read the notes relevant to
your existing setup before updating. Updates never automatically delete old
models, application state, client sessions or evaluation results.

## Update an existing checkout

Preserve local work and back up irreplaceable application data before updating.
Record the working source revision and whether it has local changes:

```bash
git rev-parse HEAD
git status --short
./paracetamol --version
```

Do not discard local changes to make an update succeed. Stop running services
with the old checkout before switching source, especially a retired application
that the new checkout no longer manages. Keep the image identities from a live
runtime report and, if needed, an [image backup](operations.md#image-backups-and-transfer).

To follow `master` from a clean checkout on that branch:

```bash
git pull --ff-only
```

Alternatively, choose an inspected full commit rather than a moving branch.
Fetch it from the project's configured remote if it is not already local,
then substitute its complete commit hash for `REVISION`:

```bash
git fetch origin
git switch --detach REVISION
```

A full commit selects the controller, application source/dependency pins and
catalog together. It does not promise byte-identical rebuilt images, continued
availability of upstream bytes, or GPU acceptance on your host. After either
source-selection path, build from that checkout:

```bash
./paracetamol doctor
./paracetamol build all
```

Rerun the normal content installer for the recipes or bundles you use when
their required artifacts change. Verified unchanged files are reused. Restart
the gateway to refresh its frozen inventory, then refresh client configuration.
See [content verification](content.md) and [native Maki setup](remote-maki.md).
On suitable target hardware, follow the
[smoke acceptance walkthrough](operations.md#target-hardware-smoke-acceptance).
A build or CPU startup alone is not GPU inference acceptance.

To return to a known working source revision, stop the current services,
preserve local changes, select its full commit and rebuild or import matching
managed images. Read the instructions in that revision. A source rollback does
not revert application state, content destinations, client configuration or
checkpoint formats. Restore those only from an appropriate backup, never by
assuming that an older checkout migrates them backward. See
[source and image identity](operations.md#source-and-image-identity) when
recording a reproducible report.

## llama.cpp r104 (2026-12-25)

When upgrading from r103 or earlier, run `./paracetamol build llama-cpp`
before restarting the gateway or a direct server. This packages the reviewed
[NemoChonk Nano Preview template](applications.md#trying-nemochonk-nano-preview) on the same
llama.cpp revision and ROCm version as r103. Existing Qwen installations
keep their files and settings.

The optional `nemochonk-nano` recipe installs the same bundle as the initial
preview. Serving it on Strix Halo with ROCm no longer requires
`PARACETAMOL_EXPERIMENTAL=1`. If you already have r104 and the verified
bundle, reuse the image and model files. Restart the gateway and
[refresh your Maki provider](remote-maki.md#refreshes-and-alternative-addresses).

## llama.cpp r103 (2026-12-25)

Stop the old gateway or direct server, update the checkout, then run
`./paracetamol build llama-cpp` and restart the service. This update uses
the same ROCm 10.2.0 runtime, model IDs and verified files as r98. Keep
the previous checkout revision and r98 image for [rollback](#update-an-existing-checkout).

On Strix Halo with ROCm, use regular [Qwen3.8 Flash-Next](applications.md#flash-next)
with greedy DFlash2 and explicit `reasoning_effort` set to `xhigh` for
coding and tools. Both plain and DFlash2 passed these checks. For very
long cached conversations, prefer plain and check exact values against
the source. DFlash2 missed a value when reusing a 247K history and can
repeat a completed tool answer with thinking off. Both presets missed a
value in a separate 113.6K test after earlier prompts.

The same image serves other presets. Qwen4 35B-A3B still gives inconsistent
short answers. Its MTP variant remains experimental.

## llama.cpp r98 (2026-12-13)

Stop the old gateway or direct server and rebuild the application from the
updated checkout.

```bash
./paracetamol build llama-cpp
```

Restart the service after following any applicable content notes below.
Keep the previous r97 image and checkout revision until you have tested your
workload. To roll back, follow the [source rollback steps](#update-an-existing-checkout).

On Strix Halo, regular Qwen3.8 Flash-Next 125B with DFlash2 and explicit
`reasoning_effort` set to `xhigh` passed the coding and tool checks.
With thinking disabled, replaying an already completed tool call can
duplicate its answer around a closing `</think>` tag. This happened more
often in the r98 test cases. Use thinking for tool workflows. For very long
cached histories, check exact values against the original input. The plain
preset passed a 247K history where DFlash2 missed a value. Both missed
values in a separate 113.6K retrieval test.

## Model IDs and required companions

Public text model IDs now begin with the publisher of the pinned GGUF, such
as `unsloth-` or `huihui-ai-`. Update literal `model` IDs in OpenAI-compatible
clients and exact bundle selectors. Inspect the current names with:

```bash
./paracetamol content list models
```

An ID change alone does not mean the weight bytes changed. Follow the normal
installer's verification and destination checks. When paths change, the
[local mirror workflow](content.md#local-mirror-migration) can reuse matching
bytes without downloading them again.

### Qwen4 35B-A3B Q4 retirement (2026-12-12)

The `qwen4-35b-a3b-q4` recipe and both Q4 presets are retired. The family now
ships one quantization, `unsloth-qwen4-35b-a3b-ud-q8-k-xl`, plus its
experimental `-mtp` variant. On the same image and suite, plain Q4 passed the
32K and 74K exact-retrieval conditioning cases that plain Q8 fails in
non-thinking mode, so keeping two quantizations implied a quality claim the
evidence did not support; the family is documented as low-confidence instead.

The shared BF16 projector moved to the family directory. The first Q8
shard has a new hash at the same path after the MTP update. The installer
will refuse to overwrite the previous 40.5 GB file. If you have the old Q8
shard, stop workloads using it and move just that file to a fresh backup
directory. Set `DATA_DIR` to your [persistent data directory](operations.md#persistent-data)
if you changed it from the default.

```bash
DATA_DIR=${XDG_DATA_HOME:-$HOME/.local/share}/paracetamol
MODEL_DIR="$DATA_DIR/content/llama-cpp/models/unsloth-qwen4-35b-a3b-ud-q8-k-xl"
BACKUP=$(mktemp -d "$DATA_DIR/qwen4-q8-backup.XXXXXXXX") &&
  mv -- "$MODEL_DIR/unsloth-Qwen4-35B-A3B-UD-Q8_K_XL-00001-of-00002.gguf" "$BACKUP/"
```

For both upgrades and fresh installs, run the normal installer. It verifies
the unchanged second shard and installs the projector at its new location.

```bash
./paracetamol content install llama-cpp qwen4-35b-a3b-q8
```

Keep the backup until verification succeeds. The installer leaves the backup
and the retired Q4 directory alone.

### Qwen4 recipes and Q8 (2026-12-04, superseded)

The catch-all `qwen4` recipe was split into `qwen4-35b-a3b-q4` and
`qwen4-35b-a3b-q8` on 2026-12-04; the Q4 half is retired by the entry above.
The old recipe ID no longer resolves.

The Q8 recipe added 58.0 GiB of new shards and reused the installed shared
BF16 projector; its bundle totals 58.9 GiB. At that time both recipes launched
the plain preset for their quantization. The embedded-head MTP presets
(`unsloth-qwen4-35b-a3b-ud-q4-k-xl-mtp` and `...-q8-k-xl-mtp`) were
experimental and required `PARACETAMOL_EXPERIMENTAL=1`. They were never recipe
defaults because their full campaign did not pass. See the
[Q8/MTP record](../research/qwen4-35b-a3b-q8-mtp-2026-12-04.md).

Flash-Next's regular and Huihui presets now require their matching pinned
vision projector, including for text-only use. Run the selected bundle's
normal installer again. Existing verified target shards are reused. The
projector retains an explicit `NOASSERTION` license gate. There is no separate
vision switch or new model ID. The [application guide](applications.md#llamacpp)
covers image input limits and setup.

Qwen3.6, Muse Glimmer, the Swift adaptations, dense Qwen MTP presets,
KAT-Coder, Shisa V2.1, TranslateGemma and HY-MT1.5 are retired from the managed
catalog and client exports. Existing downloads remain untouched. Choose a
current model from the
[managed preset guide](applications.md#choosing-a-managed-qwen-preset), update
literal IDs and refresh generated client configuration.
The [Swift retirement record](../research/swift-retirement.md) preserves the observed
coding failure and the limits of that comparison.

## Native clients replace managed launchers

Managed Pi support, the Pi and Maki launchers, their bubblewrap sandbox and
`benchmark agent` are retired. Install Maki separately and use the
[gateway configuration export](remote-maki.md). Native Maki has normal user
access, not the former launcher's filesystem or network isolation. Review
project configuration and client permissions accordingly.

Existing runtime, session, credential and evaluation trees are left in place.
They are not automatically imported into native Maki. Back them up before
manual cleanup. See [archived client data](operations.md#coding-agent-evaluation)
and the [historical evaluation protocol](../research/coding-agent-evaluation.md).

The exported `init.lua` now starts new sessions at explicit `xhigh`, including
Huihui. Merge `always_thinking = "xhigh"` into an existing configuration to
adopt it. Adaptive and lower levels remain selectable. Qwen HTTP requests that omit
reasoning still use the model's `medium` fallback. The
[native client guide](applications.md#native-clients) keeps the complete
model preferences, reasoning mappings and sampling policy.

## Retired Gufo engine

Gufo is retired, and llama.cpp is again the only managed text-inference
engine. Before updating from a checkout that includes it, stop any running
Gufo server or `run gateway -a gufo` process with that checkout. `run gufo`,
`-a gufo`, `content install gufo …`, the `gufo` image targets and the Gufo
catalog preset no longer exist.

Downloaded GGUFs, verification receipts and locally built `paracetamol:gufo-*`
images are untouched. The target shards and projector remain valid llama.cpp
content; only the shared MTP head and the publisher MTP draft are no longer
catalogued. Remove `gufo` from saved application selections, scripts and
user-owned content packs, and use a llama.cpp preset instead. The
[Gufo retirement record](../research/gufo-retirement-2026-11-24.md) keeps the
engine pin, evidence, failures and restore commits.

## Retired DwarfStar application

DwarfStar was retired earlier; llama.cpp remains the managed engine for its
replacement path. Before updating from a checkout that includes DwarfStar,
stop any running instance with that checkout. Remove `dwarfstar` from saved
application selections and user-owned content packs. Its existing models,
state and images remain untouched.

## Retired image-generation application

The image-generation application, its framework base image, and the models,
workflows, benchmark suites and license agreements it owned are retired.
llama.cpp is the only managed application. Commands and image targets that
belonged to the retired application no longer exist.

Downloaded models, workflows, verification receipts, outputs and locally built
images are untouched, and no current command deletes them. Back up anything
under `apps/comfyui/` or `content/comfyui/` before manual cleanup, remove the
retired application from saved selections and scripts, and see the
[retirement record](../research/comfyui-retirement-2026-11-24.md) for the
removed command names, pins, image identities and reinstatement requirements.

## State identity and checkpoint compatibility

The Paracetamol command, configuration prefix, default data directory, image
and container names and ownership labels use the Paracetamol identity. A
differently named checkout has no automatic aliases or state migration. To
reuse managed content, explicitly select the intended `data_dir` and run the
normal installer so it can validate the bytes. Existing files are not deleted.
See [persistent data](operations.md#persistent-data) before moving any state.

The Go transition changed command shapes and checkpoint formats. `acceptance`
is a direct leaf command. Benchmarks are `llama-cpp throughput` and
`llama-cpp speculative`. Older benchmark and
acceptance JSON remains historical evidence but cannot resume a current run.

Hardware acceptance checkpoints now use schema
`paracetamol.hardware-acceptance.v4`, with two cases and durable
per-workload attempt identities and previous-attempt history. Start a new run
instead of passing an older checkpoint to `--resume`. Existing checkpoint
files and child results remain untouched. Native throughput and speculative
result formats are unchanged.
