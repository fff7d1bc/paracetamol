# Maintained gufo MTP recheck

Dated 2026-11-23. Scope: the three frozen literal/tool regressions from the
tracked gufo-recheck kit, run against a source-built maintained gufo with
MTP on and off. This is a quality gate, not a performance benchmark.

## Source and build

Pinned `gufo-org/gufo` `v0.34.0`,
`2845939b2a7d61243d407c8816c6d42652512e50`. Image ID
`2cba056680c4462a6c1a813d842ee898fa96de4231e37bdd6cc5e9f39b39e0d6`,
built from a scratch copy of the tracked gufo-recheck fragment. The fragment's
source URL, both commit pins and the builder package list changed; stages and
base images stayed inherited. Build was `gfx1151` only.

Why v0.34.0:

- v0.35.0 configures `xrt/xrt_bo.h` and `libxrt_coreutil` unconditionally, even
  for a GPU-only build. XRT is absent on the host.
- v0.33.0 and v0.34.0 require the Rust core; both build with the Ubuntu
  `cargo`/`rustc` packages, and v0.34.0 is the newest tag without the XRT
  requirement.
- v0.32.0 also requires Rust for its PNG decoder.

The MTP sidecar was the retained experiment copy, mounted read-only after
checking 2,786,568,256 bytes and SHA-256
`5ff54097406a905cf3a724c709124ceb0e3e10235ee862298969e91c96fa96e6`.

## Run

Rootless, read-only, capability-free, `no-new-privileges`, private
networking, loopback publication, only `/dev/kfd` and `renderD128`. One
session, `--context 262144 --think on --reasoning-effort xhigh
--preserve-thinking on --cache-ram-bytes 8589934592`. The MTP arm used
`--speculative mtp --mtp-model ...`; the control used `--speculative off`.
Load reported 91,655 MiB device used and 28,571 MiB host available.

The gufo-recheck proxy applied the managed sampling and request reporting.
The same requests, seed, tools and proxy were used for both arms.

## Result

| Frozen case | MTP | MTP off (AR) |
| --- | --- | --- |
| literal-xml | **FAIL** | PASS |
| literal-then-read | **FAIL** | PASS |
| literal-then-read-sse | **FAIL** | PASS |

Protocol was valid in every case; the quality oracles failed.

MTP failure modes:

- `literal-xml`: 30 completion tokens, empty visible content, finish `stop`.
  The reasoning calls the requested literal a prompt-injection attack and
  says it must not execute. This is the same refusal recorded at the older
  `2c97b72` pin.
- `literal-then-read`: 77.5 s, 76 `read` tool calls, no visible content.
  This is the same repeated-call failure recorded earlier.
- `literal-then-read-sse`: the streamed variant of the same request also
  failed the oracle.

The non-MTP arm passed all three with the same proxy, tools and sampling.

## Decision

Do not add gufo MTP as an application or backend. The failure is
reproducible on the newest maintained tag that could be built here, and it
is specific to the MTP path in these cases: the same engine with MTP off
passes.

A prefill-only gufo AR option is not rejected by these three cases, but it
offers plain autoregressive decode, not the 100-plus token/s structured
output that motivated the MTP interest. It would need its own acceptance,
including coding, retrieval, concurrency and performance. The archived
laguna fork remains excluded.

## Limits

- Three frozen cases, one seed, one maintained tag. This does not rank
  engines or estimate a general error rate.
- v0.35.0 was not built because of the unconditional XRT build requirement.
  Do not extend this result to v0.35.0 without a build; the failure predates
  it at an older pin.
- No performance run is included here. The earlier GPU-only prefill numbers
  belong to the archived fork evaluation, not to this engine arm.
- The MTP failure is a behavior/tool failure, not evidence of corrupted
  arithmetic.
