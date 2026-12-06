# ROCm runtime hash pin (r2/r96), 2026-12-06

This record closes the runtime-pin follow-up from the
[r94 conv fix](qwen4exp-prefill-fusion-fix-2026-12-05.md). The shared runtime
was installed from the moving `whl-next` index with only `rocm==10.2.0`, so a
rebuild could silently change the dependency bytes. The audit also separated
the real drift from image-build metadata: the accepted `98ce94b9` runtime and
the diagnostic `612376f9` rebuild have identical installed package payloads.

## Finding

The accepted runtime (`98ce94b9`) and the diagnostic rebuild (`612376f9`):

- have the same seven ROCm distributions at version 10.2.0;
- have the same 110 apt packages by version;
- have byte-identical site-package payloads except build-time
  `__pycache__` files (the old comparison excluded them and matched exactly);
- differ in image IDs because pip pinned extracted file mtimes to the build
  time, which changed the bytecode and layer metadata.

The diagnostic runtime therefore cannot explain a cross-runtime performance
difference. The same-runtime source comparisons in the attribution remain
valid; the runtime-confound sentence in the r94 record is corrected.

## Change

- `containers/rocm-runtime.requirements.txt` and
  `containers/rocm-devel.requirements.txt` pin every resolved wheel and the
  `rocm` meta sdist by exact version and SHA-256. They are generated from
  pip's `--report` for the four device extras and the `devel` extra.
- The runtime and native SDK stages install with
  `pip install --require-hashes`, so a missing, yanked or re-uploaded wheel
  fails the build instead of drifting.
- Both stages assert that the lock's `rocm` meta package equals
  `ROCM_VERSION`, so a version bump without a regenerated lock fails closed.
- The install uses `--no-compile` and removes `__pycache__` from the venv, so
  build-time bytecode no longer changes the installed content. `pip check`
  still runs.
- The shared runtime tag moves to `runtime-ubuntu26.04-rocm10.2-r2`; the
  application image is rebuilt as `...-74e7f44-r96` on that runtime.

The lock generation procedure is in
[upgrading](../upgrading.md#upgrade-rocm). Do not edit hashes by hand.

## Reproducibility check

Three independent runtime builds (`3edd7753840e`, `f0e4980a6472`,
`2c9540033088`) produced the same installed-content manifest
`9d6db1d4b6c9a89b5e288cd25f7e2f346f0eda8c13a87306c07ce6b5ffca3023` over
5120 site-package files, with zero `__pycache__` directories. The manifest
includes the six pip `REQUESTED` markers that a fully enumerated lock adds;
without the dist-info `RECORD`/`REQUESTED` entries it is byte-identical to the
accepted `98ce94b9` payload.

Image IDs still differ between builds because the OCI creation metadata is not
content-addressed. The installed payload hash, not the image ID, is the
reproducibility check.

A negative test replaced the `rocm` hash with zeros and ran the install with
`--require-hashes`; pip failed with `THESE PACKAGES DO NOT MATCH THE HASHES
FROM THE REQUIREMENTS FILE`, exit 1.

## Acceptance (gfx1151, ordinary gateway unless noted)

| Item | Value |
| --- | --- |
| Runtime | `runtime-ubuntu26.04-rocm10.2-r2` = `sha256:2c954003308849172f2a7d097ccf8059bdd7c03624981f3b49f1a6e447d6787b` |
| Image | `llama-cpp-ubuntu26.04-rocm10.2-74e7f44-r96` = `sha256:f390da25001b73f274e842ae9fc6bdb6bbf22fc6e18487cab2fc72f294568b64` |
| Patched source tree | `1fefe6e53fa9e422e078d7d31b2d6c2528e0c354` (unchanged) |
| Build fixtures | `CONV_ROLLBACK_SUMMARY cases=40 rounds=160` PASS; `CONV_REPLAY_SUMMARY cases=4 rounds=16` PASS |

- Preflight PASS for the fixtures, gateway policy, receipts, exact image and
  runtime.
- 32K trace: `gdn_conv_direct_kernel` 576 / 0.4668 s,
  `ple_conv_kernel` 16 / 0.0140 s, `gdn_concat_tail` 576 and
  `ple_concat_tail` 16. No `im2col` in the prefill window; the ten calls are
  model load plus the 8-token decode. Traced 32K prefill 771.22 pp/s
  (diagnostic).
- Plain 128K `perf-128k`: 740.42 and 750.71 pp/s over 130,852 tokens (mean
  **745.57**), decode 19.33 and 19.29 tok/s. Against the r89 719.13 baseline
  this is +3.68%, PASS against the 5% gate; the r95 mean was 735.41. The
  difference between r95 and r96 is inside the observed repeatability and is
  not attributed to the pin.
- Plain `short`: 12/12 PASS.
- Lifecycle, coding, history, Qwen4 and DFlash2 were not rerun. Their r95/r94
  outcomes remain recorded; the runtime payload is unchanged.

## Limitations

- The lock pins the Python wheel set. The Ubuntu apt packages are
  deliberately not version-pinned: the base is digest-pinned, the distribution
  is Ubuntu 26.04 LTS, and build-time package changes are expected to be
  bug/security fixes rather than interface or performance changes. The
  compared builds installed the same 110 packages by version. A broad apt
  snapshot is not worth the maintenance; pin an individual package or build it
  from verified sources only if a measured regression or a concrete
  reproducibility requirement makes that package matter.
- Image IDs remain build-instance identities. Use the installed payload hash
  and the lock when comparing runtime content.
- The compiler is pinned through the devel lock, but the generated machine
  code is still checked by the normal source-update acceptance, not by a
  reproducible-build guarantee.
- Other GPU classes remain deferred.

## Evidence

Private, below ignored `build/runtime-pin-2026-12-06/`:

- `runtime-report.json`, `devel-report.json` and the generated locks;
- `runtime-build-1.log`, `runtime-build-2.log`, `app-build-r96.log`;
- per-file runtime manifests and payload hashes;
- `hash-negative-test.log`;
- `acceptance-perf-r96-a/`, `acceptance-perf-r96-b/`,
  `acceptance-short-r96/`, `trace-32k-r96/` and `trace-32k-r96.json`;
- `gateway.log`.

## Verdict

**Accepted for the tested Strix Halo plain Flash-Next tuple.** The runtime is
installed from hash-pinned wheels and the build fails closed on changed
content. The r96 image keeps the r95 prefill results (745.57 pp/s mean at 128K,
+3.68% vs r89, PASS; 576 GDN and 16 PLE direct calls; plain short 12/12). The
runtime-pin follow-up is resolved. The apt trade-off and the per-build image
ID are accepted and recorded, not relabelled.
