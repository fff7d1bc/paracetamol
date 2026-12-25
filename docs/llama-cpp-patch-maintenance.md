# Refresh the llama.cpp patch stack

This is the practical source-editing companion to
[llama.cpp maintenance](llama-cpp-maintenance.md), not another acceptance
policy or an end-to-end inference manual. Use it when moving the upstream pin,
rebasing a carried patch, or adding/removing one. The
[patch ledger](upgrading.md#current-patch-contracts) owns each patch's scope,
provenance and removal gate; [source-update acceptance](testing-and-release.md#llamacpp-source-update-acceptance)
owns the complete delivery gate. A clean apply, CPU fixture or successful build
does not satisfy those gates.

## Maintainer policy decisions — recovered 2026-11-17

These decisions were recovered from the existing workflow, not invented for
this runbook. They clarify how to use the gates; they do not relax them.

| Decision | Recovered answer |
| --- | --- |
| Candidate selection | Select a reviewed immutable full upstream commit, aiming to stay current but holding a known-bad head when necessary. Neither unconditional master-tip adoption nor mandatory release-tag selection is established policy. |
| PR adoption | Keep the reviewed commit or deliberately selected subset. Review newer PR changes and adopt relevant changes only after scope review and revalidation. A moved head, closure or merge is not automatic adoption or proof that the local patch can be dropped. Re-evaluation is not restricted to removal-gate changes. |
| Upstream equivalence and performance | There is no universal allowed slowdown or minimum gain. Follow the affected patch's removal gate and predeclare comparison tolerance from baseline repeatability and the regression size of concern. A repeated negligible gain does not justify maintenance merely because a numerical check passes. Historical decisions such as the r76 prefill tradeoff are not standing allowances. |
| Known baseline failures | Keep strict retrieval/replay failures as FAIL. A matched baseline miss is not proof of a candidate regression, but matching misses do not qualify the gate or waive new candidate failures. Coding misses remain REVIEW under the existing policy. Do not relabel retrieval FAIL as REVIEW or make the full campaign green by weakening the oracle. Full acceptance remains incomplete where required evidence is failing or missing. |
| Go toolchain | `go.mod` sets the Go 1.26 compatibility floor. Go 1.26.9 is the reviewed CI patch-level pin, not an exclusive build requirement. The frozen PNG fix removes the encoder dependency. Do not claim every future Go version is verified. |

Evidence: [earlier source refreshes](research/upgrade-history.md#earlier-source-refresh-records),
[HIP MMQ refresh](research/upgrade-history.md#llamacpp-hip-mmq-compatibility-refresh-2026-11-13),
[J48/activation-prefetch screen](research/strix-llama-reverse-ablation.md#independent-j48-and-activation-prefetch-screen),
[acceptance-kit qualification](research/llama-acceptance-kit-qualification.md),
[patch contracts](upgrading.md#current-patch-contracts) and
[evidence/comparison decisions](../tools/llama-acceptance/README.md#evidence-comparison-and-decisions).

## 1. Inventory the identities before editing

Preserve existing work and establish the accepted baseline and open issues in
the maintenance guide. From the repository root:

```bash
git status --short
rg -n 'LLAMA_CPP_COMMIT|git apply|git write-tree|sha256sum' Containerfile
rg -n 'llama-cpp-ubuntu' internal/application/registry.go
rg -n 'rev-parse HEAD|write-tree|digest|sha256|HasSuffix|controlCommit|controlBaseTree' \
  applications/llama-cpp/build-*.sh \
  internal/application/*patch_test.go tools/llama-acceptance/native.go \
  tools/llama-acceptance/negative.go tools/llama-acceptance/trace.go \
  tools/llama-acceptance/*.Containerfile.fragment \
  tools/llama-acceptance/{native,negative,trace}_test.go
```

Also search for the actual outgoing pin and tree IDs. Inspect every hit before
changing it; unrelated historical references are not active guards.

| Identity or boundary | Owning files to inspect |
| --- | --- |
| Full upstream pin, fetched `HEAD`, patch order, late-stage placement, patch SHA-256, intermediate/final trees and OCI patch list | [Containerfile](../Containerfile) |
| Application image reference and short-pin/`rN` suffix | [registry.go](../internal/application/registry.go); the native suffix assertion in [native_patch_test.go](../internal/application/native_patch_test.go) |
| Build-context inputs | [.containerignore](../.containerignore) and explicit `COPY` instructions |
| Frozen patch bytes, permitted subsets and packaging/ABI ordering | [native_patch_test.go](../internal/application/native_patch_test.go) and the current Containerfile guards |
| Convolution rollback extraction, pin and region guards | `applications/llama-cpp/build-conv-rollback-test.sh` and its fixture |
| MMQ scheduling and native/QSA operator fixtures | `applications/llama-cpp/qwen4exp-mmq-scheduling.patch`, the tracked native fixtures and the numerical manifest |
| Matching-source native recipe, final-tree and fixture contracts | [native.go](../tools/llama-acceptance/native.go) and [native fragment](../tools/llama-acceptance/native.Containerfile.fragment) |
| Frozen QSA control, mutation scope, owning-file and unaffected-library guards | [negative.go](../tools/llama-acceptance/negative.go) and [control fragment](../tools/llama-acceptance/negative.Containerfile.fragment) |
| Owning-source/tree guards for dispatch and physical-span diagnostics | [trace.go](../tools/llama-acceptance/trace.go), [trace fragment](../tools/llama-acceptance/trace.Containerfile.fragment) and [trace protocol](../tools/llama-acceptance/trace.md) |
| Current accepted baseline/open issues and third-party attribution | [llama.cpp maintenance](llama-cpp-maintenance.md) and [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md) |

The fixed `controlCommit`/`controlBaseTree` in `negative.go` guard control
and trace preparation. Both check `qsaOwnerSHA256` in the same file against
the unmodified matcher before patching. Rebuild both recipes on the real
source and check the exported diffs and installed library hashes. Review recipe contracts with
[native_test.go](../tools/llama-acceptance/native_test.go),
[negative_test.go](../tools/llama-acceptance/negative_test.go) and
[trace_test.go](../tools/llama-acceptance/trace_test.go), not just generated
Containerfiles. These generators prepare recipes; they run no build or inference.

A patch digest identifies file bytes, a Git tree identifies the reviewed source
snapshot, and installed-library hashes identify a native ABI/runtime closure.
None substitutes for the others. Do not search-and-replace hashes or update
guards merely to get past their rejection. Explain and review the changed
source/fixture boundary first; preserve independent oracles and thresholds.

For each ledger row, record one disposition in a private refresh note below
`build/` using the [copy-paste template](#private-refresh-note-template):
**unchanged**, **rebased**, **replaced upstream**, or **blocked**.
Attach the incoming/outgoing source identity, patch digest and focused evidence.
An apply conflict is blocked work, not evidence of upstream replacement.

## 2. Replay in a disposable source checkout

Start with an offline replay from the integration checkout. Set `SOURCE`
to the absolute root of a trusted local upstream Git worktree or bare
repository containing the reviewed `LLAMA_CPP_COMMIT` and its source objects.
Its checked-out revision, staged changes and working files are irrelevant
to this replay. Use a fresh output outside that repository.

```bash
make llama-acceptance
CHECKER=./build/linux-amd64/bin/llama-acceptance
"$CHECKER" prepare-patches --source "$SOURCE" --out build/patch-replay
```

The checker reads the integration checkout's production recipe, freezes the
Containerfile and patch bytes, and replays its checked Git apply pairs in
order, including the late server and DFlash patches. It uses an isolated
bare repository and index with read-only access to the supplied object
store. It checks the recipe's patch digests, whitespace at each step and
the final tree. Review `build/patch-replay/prepare-patches.json` for the
pin, per-patch SHA-256, before/after trees, first failure and observed tree.
A stale final guard remains a failure. Review the diff before changing it.
Keep the local object store available for further inspection of the trees
under `build/patch-replay/git`. The report and frozen inputs stand alone.

This checks Git patch compatibility only. Submodules, other source guards,
compilation, activation and the production build still require the checks
below. The command never fetches, edits a source checkout, regenerates
patches or changes a guard. Use the manual steps below for a conflict,
regeneration or independent worktree inspection.

Keep experiment source, generated patches and logs below ignored `build/`.
Use a fresh clone/worktree of the reviewed upstream source, detached at the
full candidate commit; never reset an existing user checkout. `SOURCE` below
is its absolute path and `REPO` is this integration checkout's absolute path.
Resolve submodules as the Containerfile does and verify the selected commit:

```bash
git -C "$SOURCE" rev-parse HEAD
git -C "$SOURCE" status --short
rg -n 'git apply (--check )?' "$REPO/Containerfile"
```

Compare `HEAD` with the reviewed full `LLAMA_CPP_COMMIT`. Start clean. Replay
the actual `git apply` order, not alphabetical filenames, `COPY` order or
ledger order. The validation table below is in current application order.
For reviewable before/after trees, initialize a private index once in the
fresh scratch directory (`REFRESH_DIR` is its absolute path below `build/`):

```bash
export GIT_OPTIONAL_LOCKS=0 GIT_INDEX_FILE="$REFRESH_DIR/source.index"
test ! -e "$GIT_INDEX_FILE"
git -C "$SOURCE" read-tree HEAD
git -C "$SOURCE" update-index --refresh
```

`read-tree` populates source entries, but the new private index also needs
working-tree stat metadata before `apply --check --index`. Refreshing it does
not change the source tree; omitting it can fail with “does not match index”
even in a clean checkout.

For each retained patch, check and apply to the accumulated preceding source.
Keep both printed tree IDs with that patch's evidence:

```bash
PATCH="$REPO/applications/llama-cpp/REVIEWED_PATCH.patch"
git -C "$SOURCE" write-tree
git -C "$SOURCE" apply --check --index "$PATCH"
git -C "$SOURCE" apply --index "$PATCH"
git -C "$SOURCE" diff --cached --check
git -C "$SOURCE" write-tree
```

The private index follows only the reviewed source changes; do not stage build
outputs. `git diff BEFORE_TREE AFTER_TREE -- REVIEWED_PATH` isolates one
patch's change. When finished, `unset GIT_INDEX_FILE GIT_OPTIONAL_LOCKS` before
working in the integration checkout. Production `HEAD` remains the immutable
upstream commit: patch trees are not commits. Any scratch commits used for
regeneration are bookkeeping, not the candidate pin, and will not satisfy
helpers that check the exact upstream `HEAD`.

`apply --check` alone does not change the working tree or apply earlier
dependencies. Stop on failure and retain the failing state/log. Do not add
`--reject`, whitespace relaxation or three-way fallback to production builds.
If useful for manual resolution, try `git apply --3way` only in a separate
disposable checkout with the requisite base objects and a matching index.
It can update the index and leave conflicts; review the resolved semantics,
then regenerate and replay the resulting ordinary patch from clean source.
It is not acceptance or a replacement for the build's `--check`.

Source-only replay can traverse all current patches, but it does not reproduce
the build's CPU controls, cache boundaries or ABI ordering. Preserve these
production stages in `Containerfile`:

1. The first thirteen patches precede GPU compilation. MMQ extraction runs
   before that compilation. Native policy, chat template and rollback CPU checks
   follow installation.
2. Apply `server-tool-hints.patch` and `server-speculative-metrics.patch`
   after the native checks. Both touch only the server and share one rebuild.
   Run the matching-source serialization fixture after installing it.
3. `dflash-mtmd-position-gap.patch` follows the metrics step. Keep its digest,
   private Git index and normal CMake/Ninja rebuild/install, then rerun policy
   and serialization checks. Do not use header shims, restored timestamps or
   configure bypasses to preserve objects.

### Resolve and regenerate only the changed patch

Keep a reviewed before/after snapshot for each patch so regeneration contains
only that change, not the cumulative stack. Inspect `git diff --stat`, every
hunk and `git diff --check` against that immediate predecessor. Substitute
the captured tree IDs and exact reviewed path(s) in this plain-diff example:

```bash
git -C "$SOURCE" diff --binary --full-index BEFORE_TREE AFTER_TREE \
  -- REVIEWED_PATH > "$REFRESH_DIR/REVIEWED_PATCH.diff"
```

A plain diff may suit a plain-diff patch. An attributed commit workflow may
instead need `git format-patch -1 --stdout REVIEWED_PATCH_COMMIT`, naming the
reviewed patch commit explicitly, not the upstream `HEAD`. Such a commit is
scratch bookkeeping as described above. Inspect the existing format first;
neither command is a universal rewrite recipe for this directory.

In particular, the retired active-pool patch was the exact one-file
bookkeeping commit and did not include later attention or NVIDIA row-list
changes. The DFlash patch has locally qualified comment text and a frozen
digest. These constraints are patch-specific, not a rule that
every patch must have one diff or a format-patch header.

Preserve attribution, dependency notes and intentional exclusions. A rebased
mail header must not misleadingly present changed code as untouched upstream
bytes. If a refresh deliberately changes a frozen subset or its representation,
review and update its owning test/contract together rather than deleting the
test. Regenerated bytes require the applicable digest guards to be reviewed,
but unchanged patches should remain byte-for-byte unchanged.

That preservation rule applies to the original patch, not to a rehearsal's
serialization. For an unchanged-patch rehearsal, retain its original bytes and
SHA-256, and write the regenerated diff to a new scratch file. Apply it in a
second clean disposable checkout at the **identical immediate predecessor**
tree, using a separate private index and the same `--check --index` / `--index`
sequence above. Compare the resulting `git write-tree` with the original
patch's recorded after-tree, then run its protected-behavior checks. Mail
headers, abbreviated/full blob IDs, index lines and Git formatting can differ;
record those representation differences. Byte-identical serialization is not
required. Do not replace the original patch or update a frozen digest to match
a rehearsal rendering. A different source tree or changed protected behavior
is a discrepancy to investigate, not a formatting exemption.

### Retired late-stage group

The former host-pool group no longer exists on the current pin. K-pool prefix
retention, active-sequence pool scoring and recurrent-state clearing moved
upstream. Their old intermediate tree guards, shared-library before/after
manifests and old/new private-ABI controls were removed together; do not
preserve those steps as ceremonial checks. The removal evidence and current
reset requirements are recorded in
[testing](testing-and-release.md#retired-pool-corrections-and-remaining-reset-coverage)
and the [master refresh record](research/llama-cpp-master-refresh-2026-11-22.md).

## 3. Route each patch to its focused checks

This table routes validation while retaining/rebasing a patch. It does **not**
replace the ledger's stronger removal conditions or full source-update gates.
Paths without a directory prefix are below `applications/llama-cpp/`.
Use matching source, final installed libraries and normal GPU confinement as
described in the [native probe procedure](../tools/llama-acceptance/README.md#prepare-matching-source-native-probes).
Commands naming a native executable run inside that prepared environment,
not against an arbitrary host library set.

Run convolution rollback explicitly after compiling it. Upstream now owns
expert-ID mapping and skipped-row clearing. Use the diagnostic
`test-native-backend-ops --suite moe` for the hinted 512/10 shapes, including
mixed and all-skipped rows with poisoned destinations.

| Patch, in application order | Focused validation route |
| --- | --- |
| `hip-apu-host-buffer.patch` | Inspect integrated-GPU buffer ownership and pinned allocation; run the ledger's long-input server/CLI/tool/concurrent-slot checks on both APU architectures. A `gfx1151` result does not cover `gfx1150`. |
| `quantized-kv-flash-attention.patch` | Run the [source-update cache/backend matrix](testing-and-release.md#llamacpp-source-update-acceptance), including F16/Q8_0/Q4_0 state-copy checks: `test-llama-context --test '^(baseline|cp_d|cp_d_s|ps)$'`, four passed and zero skipped per cache type, plus real MTP checkpoint reuse. Preserve separate HIP quantized-attention coverage. |
| `qwen4exp-direct-reader.patch` | Containerfile's `test-native-policy.cpp` requires 50 reader dequantizer/EOF checks plus allocation-policy isolation. Follow with the managed reader [state screen](testing-and-release.md#fast-flash-next-state-screen) and production router/tools/populated-context cases. |
| `process-allocation-policy.patch` | Run the same native-policy fixture; recheck preset inspection without parent/sibling environment mutation and actual child allocator opt-out. Exercise ordinary-model/Flash-Next router switches in both directions. |
| `hip-strix-halo-graph-recapture.patch` | `test-qwen4exp-state --state-smoke` and its default causal-transition mode: ordinary restore, clear/restore and populated logits with graph capture retained; then long-context/older-model checks. |
| `hip-strix-halo-tiled-gdn.patch` | Run `test-native-backend-ops --suite gdn-prologue` first, including its rejected unguarded HIP control, then `--suite gdn` for ordinary, cache, snapshot and replay coverage. Check exact dispatch geometry/fallback and managed Flash-Next state/protocol/performance. |
| `hip-qwen4exp-qsa-kernels.patch` | [Numerical manifest](../tools/llama-acceptance/README.md#numerical-case-manifest): `QSA_ORDER` 9, `QSA_PREFILL` 10, `QSA_DECODE` 5; independent order/numerical oracles plus actual dispatch and normal-image populated-context/prefill comparison. |
| `hip-qwen4exp-pipeline.patch` | `QWEN_MOE_TILES` 26, `QWEN_MOE_REDUCE` 6, `QWEN_Q8_GROUP` 12, `QWEN_Q8_MMV` 26, convolution/HC groups in the manifest. Rollback fixture requires 40 cases/160 rounds plus the 4 replay cases/16 replay rounds (one and four sequences) on ROCm, followed by observed kernel activation, not just a safe fallback. The non-replay conv state must be gathered with `build_rs(..., gathered=true)` before the history store; verify 576 `gdn_conv_direct_kernel`, 16 `ple_conv_kernel`, their concat tails and no prefill `im2col` in the 32K trace; the native `QWEN_PLE_CONV` and `QWEN_GDN_CONV` groups must pass bit-exactly. The replay layout is eligible only for the exact QSA graph/shape and the no-concat-tail path; other shapes fall back. The PLE matcher follows upstream #33380's reshape/im2col/mul_mat/permute/cont/reshape chain and triggers the direct kernel at IM2COL. For short batches, review the AMD F32 cutoff in `mmvf.cu` and `MMVF_MAX_BATCH_SIZE` in `mmvf.cuh`. The two-pair reduction differs from serial FMA through eight tokens per sequence. Retain the one-token `auto_fcdw` device probe and run [both PLE graph checks](testing-and-release.md#fast-flash-next-state-screen) plus the plain xhigh coding case. |
| `hip-qwen4exp-graph-optimizations.patch` | `QSA_INTERSECTION` 7, `QSA_END_BLOCK` 4, `QSA_MASKLESS` 7; independent selected-mask oracle, unsupported-layout fallback, populated restore/prefix reuse, older-model/backend checks and [dispatch/span protocol](../tools/llama-acceptance/trace.md). |
| `topk-moe-boundaries.patch` | `test-topk-moe-lifetime`: eight cases with nonzero valid dependency callbacks; `test-backend-ops -b ROCm0 -o TOPK_MOE`, then model-level checks. See [native execution](../tools/llama-acceptance/README.md#execute-exported-probes). |
| `hip-qwen4exp-decode.patch` | `QWEN_GDN_DECODE` 380, HC positive/fallback cases; check shapes, consumers, aliases/lifetimes, actual decode activation, state restore, older-model controls and matched normal-image decode timing. |
| `qwen4exp-mmq-scheduling.patch` | The convolution fixture, `QWEN_MOE_TILES`/`QWEN_MOE_REDUCE`/`QWEN_Q8_GROUP`/`QWEN_Q8_MMV` operator cases, observed tensor paths where the schedule changed, and the matched 32K prefill comparison. Remove only if the matched tolerance and quality gates still pass without it. |
| `recurrent-moved-cell-snapshots.patch` | Build `test-llama-context` with tests enabled and run `--test '^(rollback|rollback_bound|moved_cell|replay|shared)$'` on generated `deepseek4`, `inkling2`, `lfm2`, `lfm3`, `nemotron_h`, `qwen35` and `qwen4exp` models: all pass. The baseline arm must fail `moved_cell` with a refused moved rollback, and removing the snapshot copy while keeping the bound must diverge. This is a graph/memory oracle; the production Qwen4Exp `rs_replay` path is unchanged, so it does not replace 128K or quality acceptance when the pin changes. |
| `server-tool-hints.patch` | Compare direct and routed [tool follow-ups](llama-cpp-maintenance.md#accepted-baseline-and-open-issues) with r98 and explicit opt-in, then check prefix reuse and identical paired worker arguments. Keep ordered Qwen4 35B plain and MTP screens [best effort](llama-cpp-maintenance.md#scope-of-a-bounded-refresh). |
| `server-speculative-metrics.patch` | Containerfile's `test-server-speculative-metrics.cpp` checks matching-source serialization. Recheck optional gateway `timings.draft_verif_steps` reporting; do not infer rounds from draft-token counts. |
| `dflash-mtmd-position-gap.patch` | [Late native image checks](testing-and-release.md#tier-3-image-builds), policy/serializer reruns, image decode, identical/changed-image histories, actual prefix reuse and natural text recovery; distinguish MTMD tokens from M-RoPE positions. |

The [numerical manifest](../tools/llama-acceptance/README.md#numerical-case-manifest)
defines 563 maintained cases, including three precisely identified unsupported
layouts. Run `test-native-backend-ops --suite maintained` and preserve every
result. Separately require the 148 GDN cases, 120 hinted MoE cases, upstream
skipped-slot and top-k operations, and cache/state probes. Grouped parentheses
with `-o` can silently select zero cases. Check the actual selection and the
manifest's exact unsupported layouts.

## 4. Check upstream equivalence and add/drop coherently

For a patch originating in a PR, inspect the selected PR's current state and
the exact merged commit/diff when available. A closed or merged label alone
does not establish inclusion or equivalence at the chosen candidate pin.
In the reviewed upstream checkout, `git merge-base --is-ancestor MERGED_COMMIT
CANDIDATE_COMMIT` checks ancestry when the original commit was retained.
Squash/rebase merges need a diff/behavior comparison instead. Compare owning
functions, supported shapes/backends, fallback and negative controls; upstream
may contain only part of the required fix or may have subsequently changed it.

Record the resolved full commits, comparison and unchanged protected-behavior
results in the refresh note. Apply the ledger's removal gate before dropping a
patch. Do not replace it with “upstream has a similarly named feature,” or
delete tests just because the local patch is gone. Choosing a release tag or
another full upstream commit is a review decision, not a mandatory branch rule.

### Inspect a moved or merged PR in scratch

Use only the fresh upstream `SOURCE` clone from section 2; do not reset or
fetch into a user's integration checkout. `origin` must be the reviewed
upstream URL. These examples use the optional GitHub CLI for the public API;
retain the response without printing credentials. Set `PR` to the reviewed
number and `REFRESH_DIR` to a fresh private evidence directory below `build/`:

```bash
PR=REVIEWED_PR_NUMBER
git -C "$SOURCE" remote get-url origin
git -C "$SOURCE" ls-remote origin "refs/pull/$PR/*" \
  > "$REFRESH_DIR/pr-$PR-refs.txt"
gh api "repos/ggml-org/llama.cpp/pulls/$PR" \
  --jq '{number,state,merged,merged_at,updated_at,head_sha:.head.sha,base_sha:.base.sha,merge_commit_sha}' \
  > "$REFRESH_DIR/pr-$PR-api.json"
git -C "$SOURCE" fetch --no-tags origin \
  "refs/pull/$PR/head:refs/refresh/pr-$PR/head"
git -C "$SOURCE" rev-parse "refs/refresh/pr-$PR/head^{commit}"
```

If `pr-PR-refs.txt` lists `refs/pull/PR/merge`, fetch and identify it separately:

```bash
git -C "$SOURCE" fetch --no-tags origin \
  "refs/pull/$PR/merge:refs/refresh/pr-$PR/test-merge"
git -C "$SOURCE" rev-parse "refs/refresh/pr-$PR/test-merge^{commit}"
```

`refs/pull/PR/merge` is GitHub's synthetic **test merge**, not evidence of an
actual merge. It can be absent or stale. Likewise, the API's
`merge_commit_sha` before `merged: true` can name a test merge. Only after
`merged: true` use the API's full `merge_commit_sha` as the actual integration
identity, interpreting it according to merge/squash/rebase strategy. See the
[GitHub pull-request API contract](https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request).
Check the fetched head against the API/advertised head; if they differ, retain
the observation and repeat into a new scratch namespace rather than silently
mixing snapshots.

Copy the full SHAs from the retained API response and the reviewed patch
ledger, not a branch name or abbreviated mail header. Fetch missing objects,
including original patch/base objects required for comparison or three-way
resolution. A shallow/missing-object failure is not an ancestry result:

```bash
PR_HEAD=FULL_HEAD_SHA_FROM_API
PR_BASE=FULL_BASE_SHA_FROM_API
CARRIED=FULL_ORIGINAL_CARRIED_COMMIT
CANDIDATE=FULL_REVIEWED_CANDIDATE_COMMIT
git -C "$SOURCE" fetch --no-tags origin \
  "$PR_HEAD" "$PR_BASE" "$CARRIED" "$CANDIDATE"
git -C "$SOURCE" rev-parse "$PR_HEAD^{commit}" "$CANDIDATE^{commit}"
PR_DIFF_BASE=$(git -C "$SOURCE" merge-base "$PR_BASE" "$PR_HEAD")
git -C "$SOURCE" diff --binary --full-index "$PR_DIFF_BASE" "$PR_HEAD" \
  -- REVIEWED_PATH > "$REFRESH_DIR/pr-$PR-head.diff"
git -C "$SOURCE" diff --binary --full-index BEFORE_TREE AFTER_TREE \
  -- REVIEWED_PATH > "$REFRESH_DIR/pr-$PR-carried.diff"
git -C "$SOURCE" merge-base --is-ancestor "$CARRIED" "$CANDIDATE"
```

For the ancestry check, exit 0 means retained ancestry, 1 means not an
ancestor, and any other error must be resolved. An excluded local subset still
requires semantic comparison even if its original commit is an ancestor.
If an old commit is no longer fetchable by SHA, obtain it from the reviewed
contributor remote/archive into this scratch clone or record the comparison
as blocked; do not substitute a newer commit.

Only for an API-confirmed actual merge:

```bash
ACTUAL_MERGE=FULL_MERGE_COMMIT_SHA_FROM_MERGED_API_RESPONSE
git -C "$SOURCE" fetch --no-tags origin \
  "$ACTUAL_MERGE:refs/refresh/pr-$PR/actual-merge"
git -C "$SOURCE" show --no-patch --format=fuller "$ACTUAL_MERGE"
git -C "$SOURCE" rev-list --parents -n 1 "$ACTUAL_MERGE"
git -C "$SOURCE" merge-base --is-ancestor "$ACTUAL_MERGE" "$CANDIDATE"
MERGED_RANGE_BASE=FULL_REVIEWED_PRE_PR_COMMIT
git -C "$SOURCE" diff --binary --full-index "$MERGED_RANGE_BASE" "$ACTUAL_MERGE" \
  -- REVIEWED_PATH > "$REFRESH_DIR/pr-$PR-merged.diff"
diff -u "$REFRESH_DIR/pr-$PR-carried.diff" "$REFRESH_DIR/pr-$PR-head.diff"
diff -u "$REFRESH_DIR/pr-$PR-carried.diff" "$REFRESH_DIR/pr-$PR-merged.diff"
```

For a merge or squash, the actual merge's first parent normally supplies
`MERGED_RANGE_BASE`; inspect it. For a rebase, identify the parent of the
first rebased PR commit, not merely the last commit's parent. Record the
reviewed range and inspect all owning-path hunks. Textual diff inequality can
reflect context or an intentional subset; equality still does not establish
the removal gate. Record PR state, observation date, head/test-merge/actual
merge full SHAs (or unavailable), candidate inclusion, known differences,
protected-behavior results and the freeze/adopt/drop decision in the note.

For an added or removed patch, inspect this focused checklist:

- Patch attribution, purpose, dependencies, scope and removal condition in
  the ledger; applicable fixtures and expected positive/negative behavior.
- Explicit Containerfile `COPY`, apply/check position, relevant digest/tree
  guards and final OCI patch provenance list.
- `.containerignore` allowlist, any new fixture/helper inputs and ownership
  tests; no native regression executable in the production runtime payload.
- Old/new ABI ordering and installed-library identities; native/trace recipe
  guards and manifests where affected. Retain useful upstream-owned regressions.
- [Image identity policy](upgrading.md#update-image-tags): update the registry
  suffix for a material patch change and its native packaging suffix assertion.
  Do not change unrelated shared runtime/ROCm identities for a patch-only edit.
- Current maintainer prose, [third-party notices](../THIRD_PARTY_NOTICES.md)
  and acceptance coverage; do not rewrite
  dated evidence or frozen coding fixtures to make a candidate pass.

## 5. Finish the refresh in increasing cost order

1. Review the complete source/patch diff and classifications. Replay from a
   clean candidate again; review pin, per-patch digests, intermediate/final
   trees and every deliberately changed guard at its owner.
2. Run [Tier 1](testing-and-release.md#tier-1-static-and-unit-checks), including
   packaging tests (`make test GO_PACKAGES=./internal/application` is a focused
   iteration check, not the whole tier). Bootstrap the kit and run its
   `self-test --source-only` and prepare matching-source probes without bypasses.
   Where relevant, use the [early compile check](../tools/llama-acceptance/compile-check.md)
   to catch fixture API, source guard or selected HIP object failures first.
3. Perform the ordinary final `./paracetamol build llama-cpp --no-cache`,
   inspect labels/history, `pip check`, retained binaries/`ldd`, offline
   behavior and CPU CLI/router startup. Follow the coupled refresh procedure
   if the change also touches ROCm or other shared pins.
4. Execute the applicable matching-source native cases and qualified dispatch
   diagnostics, then the [inference-update campaign](../tools/llama-acceptance/campaign.md)
   and remaining source-update integration/hardware checks. Keep diagnostic
   images separate from normal timing images and use the campaign's existing
   predeclared comparison policy; this companion adds no performance threshold.
5. Record the decision, exact source/tree/image and fixture identities,
   commands/counts, non-PASS evidence, cleanup and deployment state in the
   [refresh note](#private-refresh-note-template).
6. Before the final commit, update the maintenance guide's
   [accepted baseline/open issues](llama-cpp-maintenance.md#accepted-baseline-and-open-issues)
   with the observed source, patch set, image identity, accepted results and
   remaining REVIEW/BLOCKED gates. Update [hardware acceptance](hardware-acceptance.md)
   only with results actually observed on the named hardware; leave unavailable
   classes pending/deferred. Link new qualification/campaign evidence instead
   of pasting raw logs. Do not overwrite dated research records or turn a
   selected-suite PASS into full acceptance. Make the focused implementation
   commit only after the required review/checks.

For deployment/revision selection and rollback limits, follow
[upgrade notes](guides/upgrade-notes.md). For still-deferred hardware, use the
[cross-architecture commands and handoff](llama-cpp-cross-architecture.md).

Consult the current [qualification summary](llama-cpp-maintenance.md#acceptance-kit-qualification-2026-11-15-and-2026-11-16)
and its [dated evidence](research/llama-acceptance-kit-qualification.md) before
treating the campaign as executable complete acceptance. Check the current source record for GPU reset, numerical,
performance and rejected-control evidence. Missing gates stay blocked.
Record exact retrieval errors as FAIL even if the baseline also misses. Record unavailable `gfx1150`, `gfx1151`, `gfx1200` or `gfx1201` coverage
explicitly as applicable. A completed patch rebase is not a claim that those
GPU or inference gates passed.

### Attribute a visible performance regression

A patch can still apply cleanly after upstream moves the matcher, dispatcher or
graph shape it was written against, while the reused path no longer activates.
Do not treat `git apply --check` as evidence that the patch runs. Run this
attribution only when a declared performance gate fails or a visible regression
is otherwise worth investigating; a routine refresh does not need a per-patch
timing run.

Use matched arms with identical image/model/draft/projector, content receipts,
cache type, context depth, prompt, seeds, samplers, slot count, worker count,
profile, render node and power policy:

- **A: accepted baseline.** The previous accepted image or source tree.
- **B: candidate stack.** The current full patch set.
- **C: candidate minus the suspect patch.** Reverse only that patch on the same
  source tree where practical; rebuild only when its compilation changes.
- **D: dependency control.** If removing the suspect patch alone breaks a
  prerequisite or changes the graph globally, use the smallest coherent subset
  that contains its prerequisite patches, and compare that subset with and
  without the suspect patch.

Read the result before changing anything:

- `B` better than `C`, and `B` within the gate of `A`: the patch is working and
  is not the regression cause.
- `B` and `C` equal, or `B` worse than `C`: the patch is not helping at this
  pin. Before deleting it, verify activation on the focused route from the
  routing table: observed kernel/dispatch and tensor-path evidence, positive
  and negative operator cases, and the exact shape/guard conditions. An
  inactive patch is broken or obsolete, not a speed win.
- `A` and `C` agree while `B` regresses: the suspect patch is implicated; keep
  the evidence and do not move the baseline to hide the difference.
- `A`, `B` and `C` all regress together: the cause is upstream, another patch,
  or the host/workload, not the removed patch. Continue attribution with the
  next coherent subset.

Never remove a prerequisite patch and attribute the result to the removed one.
Prefer reversing one patch on the candidate source over rebuilding an
unrelated unpatched image. Record A/B/C/D identities, commands, per-arm
observations, non-PASS results and activation evidence in the refresh note;
a neutral result is evidence. Do not relabel a regression PASS because a patch
was expected to help, and do not tune the timed workload around a path that is
not firing.

## Private refresh-note template

Copy this into a fresh note below ignored `build/`, not into a tracked results
page. Replace every placeholder and retain exact commands/output links relative
to the evidence directory. Keep private identifiers out of published summaries.
Every current patch is listed in application order; add a row for
every proposed addition. Use `not run — reason` or `not applicable — reason`,
never a blank interpreted as PASS. Old/new trees mean each patch's immediate
before/after source trees in the incoming and outgoing stacks, not commits.

```markdown
# llama.cpp refresh — DATE

- Date / owner: DATE / OWNER
- Incoming / outgoing full upstream pin: FULL_SHA / FULL_SHA
- Candidate-selection rationale, reviewed scope and held known-bad heads: DETAILS
- Decision / evidence index: DETAILS / RELATIVE_LINK
- Source dirty state, final incoming / outgoing patched trees: DETAILS / TREE / TREE

Disposition: unchanged / added / rebased / replaced upstream / blocked.
Record both digests for every patch and explain any missing old or new value.

| Patch | Disposition | Old / new SHA-256 | Old before→after / new before→after trees | Validation commands / results / evidence | Removal-gate status |
| --- | --- | --- | --- | --- | --- |
| hip-apu-host-buffer.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| quantized-kv-flash-attention.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| qwen4exp-direct-reader.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| process-allocation-policy.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| hip-strix-halo-graph-recapture.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| hip-strix-halo-tiled-gdn.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| hip-qwen4exp-qsa-kernels.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| hip-qwen4exp-pipeline.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| hip-qwen4exp-graph-optimizations.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| topk-moe-boundaries.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| hip-qwen4exp-decode.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| qwen4exp-mmq-scheduling.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| recurrent-moved-cell-snapshots.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| server-tool-hints.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| server-speculative-metrics.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |
| dflash-mtmd-position-gap.patch | TODO | TODO / TODO | TODO→TODO / TODO→TODO | TODO | TODO |

## Guard review — duplicate for EVERY changed guard; or state none

| File / guard | Old value | New value | Source/fixture review evidence and guard-test result |
| --- | --- | --- | --- |
| TODO | TODO | TODO | TODO |

## PR observations — duplicate for every carried PR; local-only rows say so

| Patch / PR | State / reviewed date | Carried / head / test-merge / actual-merge full SHAs | Equivalent at candidate? / compared range / differences | Freeze/adopt/drop decision / evidence |
| --- | --- | --- | --- | --- |
| TODO | TODO | TODO | TODO | TODO |

## Build and checker identities — separate baseline/candidate and diagnostics

| Arm / purpose | Image tag | Immutable image ID | Controller SHA-256 | Checker source / SHA-256 | Grader image ID | Fixture / installed-library manifests |
| --- | --- | --- | --- | --- | --- | --- |
| baseline normal | TODO | TODO | TODO | TODO | TODO | TODO |
| candidate normal | TODO | TODO | TODO | TODO | TODO | TODO |
| diagnostic / control | TODO | TODO | TODO | TODO | TODO | TODO |

## Checks — retain non-PASS observations and exact counts/skips

| Gate | Exact commands / frozen inputs | Result / counts / evidence | Next discriminating check |
| --- | --- | --- | --- |
| Tier 1 / kit source-only | TODO | TODO | TODO |
| Replay / unchanged regeneration / add-drop rehearsal | TODO | TODO | TODO |
| Native / ABI / numerical / state / dispatch / controls | TODO | TODO | TODO |
| Image build / closure / offline / CPU startup | TODO | TODO | TODO |
| Campaign plain / DFlash2 / coding / service / history | TODO | TODO | TODO |
| Matched comparison / predeclared tolerance / repeatability | TODO | TODO | TODO |
| Hardware gfx1150 | TODO | TODO | TODO |
| Hardware gfx1151 | TODO | TODO | TODO |
| Hardware gfx1200 | TODO | TODO | TODO |
| Hardware gfx1201 | TODO | TODO | TODO |

## Remaining gates and closeout

- Every FAIL / REVIEW / BLOCKED / deferred gate, reason, owner and next
  discriminating check: TODO (matching retrieval/replay FAIL remains FAIL)
- Cleanup: exact owned resources removed / retained, failures, ownership: TODO
- Deployment: built only or installed; image/controller verified; services left
  running; recoverable previous revision/image and rollback limits: TODO
- Live maintenance baseline/open issues and observed hardware rows updated:
  TODO; qualification/campaign evidence links: TODO
- Selected private evidence archived / index and checksums / backup status: TODO
- Final reviewed integration commit(s): TODO
```
