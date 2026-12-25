# Early compile check

Use this optional screen when reviewed changes touch native fixtures, their
upstream APIs or one of the HIP files below. Skip it for changes outside
that scope. A failure can save a full build. A pass leaves all ordinary
[build and acceptance steps](campaign.md#3-build-and-qualify-each-normal-source-closure)
open, including final `--no-cache` qualification.

## Select the work

Run from the matching source checkout. `prepare-compile` writes a new private
directory with a recipe and `prepare-compile.json`. It starts no build,
container or download.

```bash
make llama-acceptance
build/linux-amd64/bin/llama-acceptance prepare-compile \
  --out build/compile-recipe --unit fixtures --unit gdn
```

Omitting `--unit` selects only `fixtures`. Explicit units replace the default.
Repeat the option to combine choices. Unknown or duplicate units fail.

| Unit | Coverage |
| --- | --- |
| `fixtures` | C++ syntax and API use for native policy, chat templates, state, reset, MoE, convolution rollback, masked attention and operator probes. Compiles the modified GEMM, recurrent and fusion test groups separately to catch cross-file assumptions. Runs the current convolution and chat-template helper source guards. |
| `gdn` | Production HIP `gated_delta_net.cu` object |
| `gdn-conv` | Production HIP `gdn-conv.cu` object |
| `ple-conv` | Production HIP `ple-conv.cu` object |
| `qsa-prefill`, `qsa-decode` | Selected-key attention in `qsa-prefill.cu` and `qsa-decode.cu` |
| `mmq`, `qwen4-mmq` | Upstream dispatch in `mmq.cu` and private template instantiations in `qwen4exp-mmq-prefetch.cu` |

The recipe keeps the production SDK stages, pinned checkout, early patch order
and CMake configuration through the point just before the first library build.
It checks the retained SDK requirements and copied patch hashes before fetching
source, and the fixture hashes before using them. Each HIP unit requires the
expected Ninja object and HIP compiler rule for the production configuration
with all four architectures.

## Build and inspect

Use the matching locally built runtime and an unchanged checkout. Keep the
recorded arguments and pins. Build without devices. A cold SDK or source layer
can still require network and package access. Warm layers are useful here.

```bash
(
  set -eu
  umask 077
  recipe=build/compile-recipe
  mkdir "$recipe/evidence"
  podman build --pull=never --layers --target llama-acceptance-compile \
    -f "$recipe/Containerfile" --iidfile "$recipe/image.id" . \
    > "$recipe/build.log" 2>&1
  image=$(cat "$recipe/image.id")
  cid=$(podman create --pull=never --network=none --read-only \
    --cap-drop=ALL --security-opt no-new-privileges "$image")
  trap 'podman rm "$cid" >/dev/null' EXIT
  podman cp "$cid":/opt/compile-check/. "$recipe/evidence/"
)
```

Keep the recipe, manifest, log, image ID and exported evidence. The temporary
container never starts. Inspect `pre-build-tree.txt` for the actual early
source tree, `fixtures.txt` for syntax coverage, and the compiler commands and
object hashes for each selected HIP unit. Inspect the first error in
`build.log` on failure. Review changed source contracts at their owners and
prepare a fresh directory after corrections.

This stage skips later server and speculation patches and the final production
tree guard. It links no application libraries, executes no compiled fixtures
and establishes no CPU or GPU numerical result. Keep the normal final image,
matching-source native probes and gateway campaign separate.
