# llama.cpp carried-patch status, 2026-11-17

This is a dated live upstream metadata/source review, not a source refresh or
new acceptance decision. The comparison pin is the existing
[`ded522f8304554317e7ff8f88698dbbbca5425aa`](https://github.com/ggml-org/llama.cpp/commit/ded522f8304554317e7ff8f88698dbbbca5425aa),
not current upstream `master`. No pin, patch, fixture, guard or image was
changed by this review. The [patch ledger](../upgrading.md#current-patch-contracts)
still owns scope and removal gates; the [refresh runbook](../llama-cpp-patch-maintenance.md)
and [maintenance baseline](../llama-cpp-maintenance.md) own the next workflow.

## Observation and limits

GitHub REST API retrieval began at **2026-11-17T16:01:58Z**. The first batch
completed at **2026-11-17T16:02:12Z**; associated fork PR lookups and source
comparisons followed, with the review checked at **2026-11-17T16:05:26Z**.
These are observation times, not
timestamps inferred from a local Git commit. Every patch row was reviewed on
**2026-11-17**. Queries used the primary `repos/OWNER/REPO/pulls/NUMBER`,
`pulls/NUMBER/commits`, `commits/SHA/pulls` and `compare/BASE...HEAD` endpoints,
plus PR diffs. Raw responses, command scripts, retrieval timestamps and the
local SHA-256 inventory were retained privately below ignored `build/`.
The whole fork #106 PR diff returned HTTP 406 (over GitHub's 20,000-line
limit); its PR metadata and commit list succeeded, and the exact carried
origin commit's file patches were retrieved separately. No whole-PR diff
comparison is claimed for that composite branch.

The source review inspected the pin's owning code and relevant local/upstream
diffs. GitHub compare results supplement a disposable shallow source checkout:
no negative ancestry conclusion below relies on the shallow checkout's missing
parents. `ahead` with zero `behind_by` establishes that the comparison base is
an ancestor of the pin; `behind` with zero `ahead_by` establishes the reverse;
`diverged` does not establish semantic absence or presence. Pin-specific code
observations are distinguished below from unestablished behavioral equivalence.

No native execution, model inference, service startup, performance comparison
or hardware removal gate ran for this snapshot. **No patch is cleared for
removal by this record.** An API merge state, ancestry or similarly named
operation is insufficient. In particular, new merges after the pin do not
retroactively change the pin. Existing retrieval/replay FAIL and other
REVIEW/BLOCKED/deferred gates remain unchanged.

## Live PR identities

Full API `head.sha`, actual merged SHA and `updated_at` are recorded here.
For an unmerged PR, `merge_commit_sha` can name a synthetic test merge; it is
not an actual merged commit and is deliberately not presented as one.

| Primary PR | Observed state | Head SHA | Actual merged SHA (`merged_at`) | `updated_at` (UTC) |
| --- | --- | --- | --- | --- |
| [upstream #25863](https://github.com/ggml-org/llama.cpp/pull/25863) | CLOSED, unmerged | `ce82541acbaf5c532c0727d6ccb6de2b0b0c948d` | none | `2026-09-14T18:14:16Z` |
| [upstream #28136](https://github.com/ggml-org/llama.cpp/pull/28136) | CLOSED, unmerged | `c6a9e5c9ae6d6a551217f75c9a04b2e8b1aa62dd` | none | `2026-09-25T12:49:13Z` |
| [upstream #30220](https://github.com/ggml-org/llama.cpp/pull/30220) | OPEN | `73647e8ade6fb4293d221c4b92aafb7e82976418` | none | `2026-10-24T16:04:26Z` |
| [upstream #30492](https://github.com/ggml-org/llama.cpp/pull/30492) | MERGED | `221c0b2e6c815b32b2d629a1830ad04502807ecb` | `cf9a9957dae4801dde95d174ec1ac1b4cac84bf8` (`2026-11-14T23:29:28Z`) | `2026-11-14T23:29:28Z` |
| [upstream #30602](https://github.com/ggml-org/llama.cpp/pull/30602) | MERGED | `681ae40b5688343dd1a2c6c44b903ba8d5e5ac68` | `ff5a23376725e5a889fa0bfb987b7541dc304da0` (`2026-10-18T17:48:47Z`) | `2026-10-18T17:48:51Z` |
| [upstream #31247](https://github.com/ggml-org/llama.cpp/pull/31247) | MERGED | `caa05706b0b71af64d3567ef007fcdabc1b014d4` | `8fc0376721e9662d498a5706d7ee8e7574ce99f4` (`2026-11-03T10:24:43Z`) | `2026-11-13T20:44:24Z` |
| [upstream #31913](https://github.com/ggml-org/llama.cpp/pull/31913) | OPEN, advanced beyond carried snapshot | `5f37ad6e8c560beb2c8a0c787cd9cd915d3e4648` | none | `2026-11-16T15:19:21Z` |
| [upstream #32137](https://github.com/ggml-org/llama.cpp/pull/32137) | MERGED, advanced beyond carried snapshot | `f7e4294f2e4cabe4db9bd6eba3883820c3e71980` | `08a9b358939e8c99f9e3299bb2584ffd7b285f52` (`2026-11-17T14:37:26Z`) | `2026-11-17T14:37:26Z` |
| [upstream #32247](https://github.com/ggml-org/llama.cpp/pull/32247) | OPEN, selected first commit only is carried | `54440826296a8b0cde17b3e744a6695e645d5045` | none | `2026-11-15T00:39:21Z` |
| [Strix fork #106](https://github.com/halo-box/strix-llama.cpp/pull/106) | CLOSED, unmerged | `9fbe5308fabbc79a53ddee5eadfad74ae0e4710e` | none | `2026-11-10T12:21:28Z` |
| [Strix fork #227](https://github.com/halo-box/strix-llama.cpp/pull/227) | CLOSED, unmerged | `575da5169e2fe0c587cbdced32f41174a7316ff2` | none | `2026-11-10T12:21:20Z` |
| [Strix fork #100](https://github.com/halo-box/strix-llama.cpp/pull/100) | MERGED; associated with the source snapshot commit, not a PR for every extracted optimization | `73aa8cfe333b97fae68d544fa235fce46be04dd5` | `7a9196dad8b13b70fb3420886aadaf98fc09b849` (`2026-09-28T20:01:44Z`) | `2026-11-14T07:58:46Z` |
| [Strix fork #111](https://github.com/halo-box/strix-llama.cpp/pull/111) | MERGED in fork, not an upstream merge | `f6ade7dc76c400067c2918b4132fede4198615cf` | `908824af0c4d57cc25a9a4147ade93d308e6e524` (`2026-09-30T23:18:40Z`) | `2026-09-30T23:18:43Z` |

No assertion of supersession is made from closure alone. The source commit
[`964c6f2f0b66008243883298f3f535bc99f5998c`](https://github.com/pwilkin/llama.cpp/commit/964c6f2f0b66008243883298f3f535bc99f5998c)
was retrieved successfully; its associated-PR endpoint returned an empty
array. That means no PR was identified by that lookup, not that no related PR
can exist. Local-only changes likewise have no invented PR state.

## Eighteen-patch review at the existing pin

Rows are in Containerfile application order. A patch's exact local identity
is its full SHA-256 in the next section; imported commits are provenance, not
a claim that an adapted/composite local patch has identical upstream bytes.
Known origins and deliberate subsets come from the
[ledger](../upgrading.md#current-patch-contracts),
[notices](../../THIRD_PARTY_NOTICES.md) and patch headers. PR numbers below
refer to the primary links and full live identities above.

| Patch | Carried identity / origin and live status | Equivalent at `ded522f`? Known difference and next discriminating check | Reviewed |
| --- | --- | --- | --- |
| `hip-apu-host-buffer.patch` | Adapted #25863 at `ce82541acbaf5c532c0727d6ccb6de2b0b0c948d`; CLOSED/unmerged, unchanged head. | Complete equivalence not established. [Pin buffer support](https://github.com/ggml-org/llama.cpp/blob/ded522f8304554317e7ff8f88698dbbbca5425aa/ggml/src/ggml-cuda/ggml-cuda.cu#L6693) still allows integrated host-buffer computation; separately the pin disables HIP integrated detection. That is not proof of the carried narrowly scoped policy. Compare policy/pinned allocation, then run long-input/server/CLI/tools/concurrent-slot gates on both APUs; not run here. | 2026-11-17 |
| `quantized-kv-flash-attention.patch` | Local SHA-256 below; ledger attributes HIP extraction to Nathan Wilson's abbreviated `2a24abc6`. No authoritative full origin commit/PR was resolved in this scan. | Complete equivalence not established; [pin tile dispatch](https://github.com/ggml-org/llama.cpp/blob/ded522f8304554317e7ff8f88698dbbbca5425aa/ggml/src/ggml-cuda/fattn-tile.cu) lacks the carried explicit Q8_0/Q4_0 branches. Former Vulkan half is already upstream per ledger; it is not this HIP removal gate. Recover full original source provenance, then compare HIP cache/context/performance/output matrix on applicable hardware; not run. | 2026-11-17 |
| `qwen4exp-direct-reader.patch` | Adapted #28136 at `c6a9e5c9ae6d6a551217f75c9a04b2e8b1aa62dd`; CLOSED/unmerged, unchanged head. | No equivalent carried `on-direct` option in [pin argument parser](https://github.com/ggml-org/llama.cpp/blob/ded522f8304554317e7ff8f88698dbbbca5425aa/common/arg.cpp). Carried subset excludes Gemma4 hooks and rejects unavailable explicit reads. Compare reader/dequantizer/EOF behavior and managed router/tools/populated context; not run. | 2026-11-17 |
| `process-allocation-policy.patch` | Local SHA-256 below; no originating PR identified by ledger/header. Not a closed upstream PR. | No equivalent carried `--no-unified-memory` option in the pin parser. Alternative process-policy equivalence not established. Run pure preset inspection, child allocator opt-out and router switches both directions; not run. | 2026-11-17 |
| `hip-strix-halo-graph-recapture.patch` | Local SHA-256 below; no originating PR identified. | The [pin chunk-launch function](https://github.com/ggml-org/llama.cpp/blob/ded522f8304554317e7ff8f88698dbbbca5425aa/ggml/src/ggml-cuda/ggml-cuda.cu#L3370) uses executable update for existing chunks, not the carried `gfx1151` reinstantiation. Upstream chunk-vector diagnostic is a different change. Run populated ordinary/causal/clear-restore logits and older-model/long-context controls; not run. | 2026-11-17 |
| `hip-strix-halo-tiled-gdn.patch` | Adapted [fork commit `964c6f2f0b66008243883298f3f535bc99f5998c`](https://github.com/pwilkin/llama.cpp/commit/964c6f2f0b66008243883298f3f535bc99f5998c); source retrieved, no associated PR returned. | Equivalent implementation/performance not established. Pin has other GDN kernels; local patch deliberately narrows F32 dispatch to exact accepted `gfx1151` geometry and adds reference cases. Compare owning GDN dispatch/numerics, protocol and populated near-limit timing; not run. | 2026-11-17 |
| `hip-qwen4exp-qsa-kernels.patch` | Composite adaptation of [Strix snapshot `7a9196dad8b13b70fb3420886aadaf98fc09b849`](https://github.com/halo-box/strix-llama.cpp/commit/7a9196dad8b13b70fb3420886aadaf98fc09b849), plus local sorting/deduplication and scope guards. Associated fork #100 is MERGED, not an upstream equivalence decision. | Complete equivalent not established: selected IDs, order invariance, F16 geometry, shared-cache row-list exclusion and CPU fallbacks require joint comparison. Snapshot membership alone does not identify one originating PR for the extraction. Run QSA order/prefill/decode oracles and populated correctness/performance gates; not run. | 2026-11-17 |
| `hip-qwen4exp-pipeline.patch` | Composite adaptation of `7a9196dad8b13b70fb3420886aadaf98fc09b849` plus fork #227 bounds fix `575da5169e2fe0c587cbdced32f41174a7316ff2` (CLOSED/unmerged), with local rebases/guards. | Complete equivalent not established; no single PR describes this precision-preserving extraction. Current fork #227 head is the known bounds-fix commit. Compare routing descriptors, invalid-ID skips, rollback stores, F32 injection/norm order and fallbacks; execute numerical/routing/rollback probes and actual kernel activation plus performance gates; not run. | 2026-11-17 |
| `hip-qwen4exp-graph-optimizations.patch` | Local SHA-256 below; no single originating PR identified. Local selected-ID intersection replaces earlier private cache/selection machinery. | Complete equivalent not established. Pin's selected-key/visibility facilities are not alone proof of the carried compact intersection or fallback semantics. Compare causal/sequence dependencies, `src[5]` versus `src[6]`, aliases and unsupported-layout behavior; run selected-mask/state/prefix/older-backend gates; not run. | 2026-11-17 |
| `hip-mmq-activation-sum-compat.patch` | Local compatibility reversal of part of MERGED #31247 at `8fc0376721e9662d498a5706d7ee8e7574ce99f4`; not a carried PR fix. | **Correction is already at the pin; workaround is not.** [Compare](https://github.com/ggml-org/llama.cpp/compare/8fc0376721e9662d498a5706d7ee8e7574ce99f4...ded522f8304554317e7ff8f88698dbbbca5425aa) reports `ahead`, 292/0. The local HIP floating-input sums intentionally differ, preserving quantized bytes/scales and corrected non-HIP/scalar/few-row behavior. Run unchanged compact replay, plain/speculative gateway, numerical/state, long-context and hardware gates before removal; not run. | 2026-11-17 |
| `server-stream-keepalive.patch` | #30492 at `221c0b2e6c815b32b2d629a1830ad04502807ecb`; now MERGED as `cf9a9957dae4801dde95d174ec1ac1b4cac84bf8`. | **Not included by that merge at this pin:** [compare](https://github.com/ggml-org/llama.cpp/compare/cf9a9957dae4801dde95d174ec1ac1b4cac84bf8...ded522f8304554317e7ff8f88698dbbbca5425aa) is `behind`, 0/31, and [pin SSE completion](https://github.com/ggml-org/llama.cpp/blob/ded522f8304554317e7ff8f88698dbbbca5425aa/tools/server/server-http.cpp#L775) still returns `has_next`. A future pin containing the merge needs exact same-socket follow-up, failed-write and both cancellation-to-idle gates; not run. | 2026-11-17 |
| `topk-moe-boundaries.patch` | Local composite: [fork `f6ade7dc76c400067c2918b4132fede4198615cf`](https://github.com/halo-box/strix-llama.cpp/commit/f6ade7dc76c400067c2918b4132fede4198615cf) lifetime endpoint plus local terminal/partial bounds checks. Associated #111 MERGED in fork only. | Complete upstream equivalent not established. Fork merge does not establish upstream inclusion, and the local extra bounds checks are not interchangeable with the origin's lifetime hunk. Compare matcher/lifetime callbacks; run all eight actual-dependency cases, TOPK_MOE numerics and model checks; not run. | 2026-11-17 |
| `hip-qwen4exp-decode.patch` | Composite fork #106 at `9fbe5308fabbc79a53ddee5eadfad74ae0e4710e` (CLOSED/unmerged), upstream #30602 at `681ae40b5688343dd1a2c6c44b903ba8d5e5ac68` (MERGED), plus local geometry/lifetime/precision adaptations. | **Partial origin already upstream; whole equivalent not established.** #30602 merge is an ancestor: [compare](https://github.com/ggml-org/llama.cpp/compare/ff5a23376725e5a889fa0bfb987b7541dc304da0...ded522f8304554317e7ff8f88698dbbbca5425aa) `ahead`, 652/0. Carried HC gate fold preserves larger norm/injection fusion; it is not an untouched replay of the upstream post-only fusion. Compare full GDN/HC chains, aliases, positive/fallback numerics, activation/state and matched decode benefit; not run. | 2026-11-17 |
| `server-speculative-metrics.patch` | Local SHA-256 below; header explicitly says local reporting change, not imported PR. | [Pin serializer](https://github.com/ggml-org/llama.cpp/blob/ded522f8304554317e7ff8f88698dbbbca5425aa/tools/server/server-common.cpp) emits draft tokens/accepted tokens, not the carried explicit `draft_verif_steps` field. No equivalent field established. Run matching-source serialization and gateway metadata checks; never infer verification rounds from draft-token counts; not run. | 2026-11-17 |
| `dflash-mtmd-position-gap.patch` | #30220 at `73647e8ade6fb4293d221c4b92aafb7e82976418`; OPEN, unchanged head. Local executable hunks retained, two comment lines qualified. | Full equivalent not established; [compare](https://github.com/ggml-org/llama.cpp/compare/73647e8ade6fb4293d221c4b92aafb7e82976418...ded522f8304554317e7ff8f88698dbbbca5425aa) is `diverged`, 851/1. Earlier media skips/position changes are not this zero-feature draft-gap correction. Compare owning injection/cache path; run image decode, unchanged/changed-media history, actual prefix reuse and natural recovery/slot/long-context gates; not run. | 2026-11-17 |
| `kpool-prefix-retention.patch` | #32137 frozen at `54253df818eb8941ede14647bf412988e02c8027`; now MERGED after five later commits, head `f7e4294f2e4cabe4db9bd6eba3883820c3e71980`. | **Merge postdates pin:** [compare](https://github.com/ggml-org/llama.cpp/compare/08a9b358939e8c99f9e3299bb2584ffd7b285f52...ded522f8304554317e7ff8f88698dbbbca5425aa) `behind`, 0/110; pin still rebuilds stale layouts. [Carried-to-head diff](https://github.com/ggml-org/llama.cpp/compare/54253df818eb8941ede14647bf412988e02c8027...f7e4294f2e4cabe4db9bd6eba3883820c3e71980) removes `LLAMA_KPOOL_VERIFY`, reinlines scanning and avoids a duplicate search. Review these changes deliberately; a future pin needs independent integer/broken-control/sanitizer/state/model/hardware gates, not simply a merge label; not run. | 2026-11-17 |
| `qwen4exp-active-pools.patch` | Only #32247 commit `4161abc7209db6012fe2ab4badcaa49fa3e481ab`; OPEN head contains four later commits. | **Selected commit follows pin:** [compare](https://github.com/ggml-org/llama.cpp/compare/4161abc7209db6012fe2ab4badcaa49fa3e481ab...ded522f8304554317e7ff8f88698dbbbca5425aa) `behind`, 0/2. [Later PR diff](https://github.com/ggml-org/llama.cpp/compare/4161abc7209db6012fe2ab4badcaa49fa3e481ab...54440826296a8b0cde17b3e744a6695e645d5045) adds per-token/grouped QSA row-list attention and CUDA changes outside the carried one-file pool bookkeeping subset. Do not auto-adopt. Run actual pool/mask/padding/idle/shared-owner/concurrency/device gates; not run. | 2026-11-17 |
| `recurrent-state-clear.patch` | Only shared `build_rs` hunk from #31913 at `927a48d7d17a2facbfbf20e09e969631cf814f6d`; OPEN head advanced to `5f37ad6e8c560beb2c8a0c787cd9cd915d3e4648`. | [Pin shared reset](https://github.com/ggml-org/llama.cpp/blob/ded522f8304554317e7ff8f88698dbbbca5425aa/src/llama-graph.cpp#L4010) still multiplies by zero, not explicit fill. [New head change](https://github.com/ggml-org/llama.cpp/compare/927a48d7d17a2facbfbf20e09e969631cf814f6d...5f37ad6e8c560beb2c8a0c787cd9cd915d3e4648) replaces a dedicated NaN case with existing-test `0xff` fills, still skipping hybrid models for that fill; the shared code hunk is unchanged. DeepSeek/test changes remain outside local subset. Run actual-helper poison/empty/copy/ownership checks and qualified GPU control; missing GPU coverage remains BLOCKED. | 2026-11-17 |

## Exact local patch-byte identities

Read-only `sha256sum applications/llama-cpp/*.patch` observed these bytes.
Filenames below are relative to `applications/llama-cpp/`. These hashes retain
an exact identity even where public provenance is incomplete or multiple
upstream/local changes form one patch.

```text
deb9ef4879a13e0cdb7065ed5cd5355c6124760a2b00cb93deca928876f2e034  hip-apu-host-buffer.patch
1e8f33f5a3b1ba27a00b06dfbc720872311a5fac8537dfe8504816018aa6e736  quantized-kv-flash-attention.patch
a23d8fbba2f2d8fa4c1f7254106b7051f10f68e841034360874ffbda03b53d23  qwen4exp-direct-reader.patch
bd10185aaa4f4dc88d6f410468cc1fb4ee6ce582ab4bcc2a4351257f0da1dd28  process-allocation-policy.patch
17cacc6ab13a7b6bdda15625282d450a389dc188f87ae24e78c9b8c7a6b72aa3  hip-strix-halo-graph-recapture.patch
832185e7383b0e9f288a74f1ccc654ed453f9fbe5d497d8c3f93af32708715ed  hip-strix-halo-tiled-gdn.patch
f5b238798b5f59caad034ad2ad4e374931a4d2008189a4f40cf699f7fee75dae  hip-qwen4exp-qsa-kernels.patch
407ee458ee78454facb7efa6f67fca7abab6e74e6ec3c1ae5c793c69c5a2d6f3  hip-qwen4exp-pipeline.patch
6690b3a1d7eda1a76e16c0126b0d4881f1f338cdaf5d19df5bdbe5b69d11f2c5  hip-qwen4exp-graph-optimizations.patch
827caed7300ee0555fa4bf6c1f1725aa01866ada4308344a6e9269a00a3b4baa  hip-mmq-activation-sum-compat.patch
9c9dfee31151172606979032bb94ad96611d0cfe133966420f84cb3826918730  server-stream-keepalive.patch
d0011ca7f1c3fb18fa358521d0b075816e5ab0dc0ee2992621228d17c426caff  topk-moe-boundaries.patch
9eaa490205cfa37309dbf0aa60cbdea35399f179d17452d2241507bfa04d0309  hip-qwen4exp-decode.patch
d63c34d6bcb2eb3c1d1dcd54fa6bff6f050f68f14cfe4dd68fac86dabac8ecea  server-speculative-metrics.patch
c299f24df7c580ccbe013224dbba50c6adc64eaf513afff918c9f5d8cebce91d  dflash-mtmd-position-gap.patch
dcd11fd53a7d608a628a6958aa7e89f0245826eec15fe557373953842fae0492  kpool-prefix-retention.patch
0e0819b2cfc8e65159b9a256342a3bb3df8057001aeeb845aeaaa2277ab39b56  qwen4exp-active-pools.patch
0230801b15720da628329b02693715d658a69be45fc4d03df398bed405283a61  recurrent-state-clear.patch
```

The full-origin search for the ledger's `2a24abc6` returned unrelated commits,
not an authoritative llama.cpp origin. This limitation is retained rather
than guessing a full SHA or PR. Resolving it is provenance follow-up; it does
not alter the frozen local digest or authorize source replacement.

## Resume decision

Keep the existing reviewed stack for this documentation-only delivery.
Prioritize source review of the new #32137 merge, the #30492 merge and moved
#31913/#32247 heads during a separately selected immutable source refresh.
That review may adopt, retain or replace a deliberately selected subset, but
must preserve the ledger's protected behavior and run its removal gates.
The current PR states alone do not change any accepted tuple, runtime policy
or acceptance classification. See the [campaign](../../tools/llama-acceptance/campaign.md)
for matched execution and the [qualification record](llama-acceptance-kit-qualification.md)
for outstanding evidence gaps.
