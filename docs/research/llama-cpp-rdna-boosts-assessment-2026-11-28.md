# RDNA boosts fork assessment and moved-cell rollback snapshots, 2026-11-28

This record assesses `stew675/llama-cpp-rdna-boosts` (fork HEAD
`51981150`, 2026-11-27) against the accepted `33aeb17` tuple and imports only
the recurrent moved-cell rollback correction. It does not adopt the fork's
prebuilt images, composite performance claims or whole 19-block stack.

## Claim boundary

The blog claims 35 -> 55 tok/s decode and 700 -> 1300 tok/s prefill on a
Radeon AI PRO R9700 (`gfx1201`) eGPU with a 27B Q6_K model and MTP. The fork
is built against `919794500` and ships a large composite patch stack. Those
numbers combine model, quant, MTP, hardware and several independent blocks,
so they are not transferable to the 125B Qwen4exp/QSA Q4_K_XL Strix Halo
tuple. The fork's own gfx1151 notes are much smaller: +0.6% decode for the
MMVQ table and +1.2% for batched Q6_K in its own measurements.

## Imported: moved recurrent-cell rollback snapshots

### Defect at `33aeb17`

`llama_memory_recurrent::find_slot()` relocates the cells that a new ubatch
does not use (the extra states) so that the ubatch's cells are contiguous.
`build_rs` copied only plane 0 of those states. The rollback snapshot planes
of a moved cell therefore stayed behind while the cell's metadata moved.

At `33aeb17` the visible behaviour is a **refused rollback**, not silent wrong
text: `find_slot` swaps `rs_max` (upstream #31368) and then zeroes the bound
of the moved-out cell under `if (!rs_replay)` because the snapshots were not
relocated. The fork's upstream candidate was cut against an older base that
did not zero the bound, where the same move read another sequence's snapshot
and produced silent wrong text.

The zeroing explains why the defect survived single-sequence tests: a move
needs at least three cells, and a legal rollback after the move needs a
K-token verify batch on the sequence that gets relocated. Upstream's
`rollback_bound` case uses one sequence and never moves a cell.

### Change

- `llm_graph_input_rs` gains `s_copy_extra`, an I32 plane-major gather of
  rows `plane*n_rows + src` for the extra states.
- `llm_graph_input_rs::set_extra_input()` fills it from the new `s_src()`
  accessor. `s_copy()` cannot be used because it consumes the sequence's
  pending rollback index.
- `build_rs` also copies planes `1..n_rs_seq` from the source rows to the
  destination rows. The copy is expanded **before** the ubatch's own snapshot
  writes; node order is the only ordering guarantee, because two views of the
  same tensor create no dependency edge.
- `find_slot` keeps the moved cell's rollback bound instead of zeroing it.
- `rs_replay` is unchanged: it keeps one state plus pending inputs rather
  than snapshot planes, so the graph and the production Qwen4Exp 125B path
  are untouched. `s_copy_extra` is not even allocated there.
- The graph is unchanged when `n_rs == n_seqs` (every single-sequence batch
  on a one-cell context and a two-cell cache).

Patch: `applications/llama-cpp/recurrent-moved-cell-snapshots.patch`,
sha256 `9772924733da62434ce9df6414f3684100cd091c47e30489334c8e35d14ac151`.
It carries the fork's `s_copy_extra` shape and adds the `rs_max` zeroing
removal that the newer base needs.

### Regression gate

The new `moved_cell` case in `tests/llama-context/cases-rs.cpp` uses three
sequences and `n_rs_seq = 4`. The prefixes are decoded in order seq 0, seq 2,
seq 1, so cells 0 and 1 belong to seq 0 and seq 2 and seq 1 owns cell 2.
Seq 2 verifies a K-token batch on cell 1. A single ubatch then decodes seq 0
and seq 1; the consecutive sequence ids are required because the recurrent
batch splitter accepts only `last_seq_id + 1`. The ubatch spans cells 0..2
and `find_slot` moves seq 2 from cell 1 to cell 2. The reference context
decodes the same two tokens as separate single-sequence ubatches, so seq 2 is
never moved. Both contexts then roll seq 2 back by `r` = 1..4 tokens and
compare the replay logits exactly.

The fork's original `[seq 0, seq 2]` batch does not work on this tree: the
sequential splitter sees 0 then 2, rejects the second sequence and produces
two single-sequence ubatches. The test therefore moves seq 2 with `[seq 0,
seq 1]` and decodes the prefixes out of order.

Build and run (CPU is enough for the logit oracle; the graph copy and the
memory bookkeeping are backend-independent):

```sh
cmake -S llama.cpp -B build-tests -G Ninja \
  -DCMAKE_BUILD_TYPE=Release -DGGML_HIP=OFF -DGGML_VULKAN=OFF \
  -DGGML_RPC=OFF -DLLAMA_BUILD_TESTS=ON -DLLAMA_BUILD_EXAMPLES=OFF \
  -DLLAMA_BUILD_SERVER=OFF -DLLAMA_BUILD_UI=OFF -DLLAMA_CURL=OFF
cmake --build build-tests --target test-llama-archs test-llama-context
mkdir -p models
build-tests/bin/test-llama-archs -a '^(deepseek4|inkling2|lfm2|lfm3|nemotron_h|qwen35|qwen4exp)$' -o models
build-tests/bin/test-llama-context --models models \
  --test '^(rollback|rollback_bound|moved_cell|replay|shared)$'
```

Observed on the generated models (`gfx1151` host, CPU backend):

| Model | Baseline `moved_cell` | With the patch |
| --- | --- | --- |
| `deepseek4-moe` | OK | OK |
| `inkling2-moe` | FAIL, moved rollback refused | OK |
| `lfm2-dense` | FAIL, moved rollback refused | OK |
| `lfm3-dense` | FAIL, moved rollback refused | OK |
| `nemotron_h-dense` | FAIL, moved rollback refused | OK |
| `qwen35-dense` | OK (replay path) | OK |
| `qwen4exp-moe` | OK (replay path) | OK |

The other four RS cases (`rollback`, `rollback_bound`, `replay`, `shared`)
pass on every row in both arms. The focused run also passes with
`GGML_SCHED_DEBUG_REALLOC=1`, so the extra `GET_ROWS` and `CPY` nodes fit the
reserved graph and do not force a reallocation.

Negative control: keeping the bound but **not** copying the planes makes the
rollback legal and the logits diverge, which proves the copy is required and
not merely a way to unlock the bound:

```text
moved_cell FAIL rollback 1 after the cell move diverged
  (max diff 0.003832, nmse 0.000125)
```

A per-model run of the five RS cases over all 149 generated models exits 0
for 148 of them. `kimi-linear-moe` aborts in the test harness's fill probe
(`init_ctx` decodes a dummy ubatch before the case) and `mamba-dense` does
the same in the parallel full sweep. Both architectures do not support
recurrent rollback (`llm_arch_supports_rs_rollback` excludes them), so the
patch's path is not reached; these are recorded as pre-existing generated
model/harness limits, not failures of this change.

Evidence: `build/llama-context-test-20261128/rs-base2.out`,
`rs-fix3.out`, `rs-matrix.txt`, `logs-rs-base2/`, `logs-rs-fix3/` and
`moved-cell-fix-final.diff`.

## Not imported: block 07 k-quant boosts

The only gfx1151-relevant remainder is the RDNA3.5 MMVQ parameter table
(`nwarps` 2 for Q8_0, 1 otherwise, measured +0.6% decode on 35B-A3B Q8_0) and
Q4_K/Q5_K/Q8_0 VDR. Q6_K VDR=2 is already in `33aeb17` from upstream #30517.
The rest of the block is the RDNA4 WMMA verify family, Q1_0, grid padding,
test shapes and tuning (about 1,570 lines) and conflicts with
`qwen4exp-mmq-scheduling.patch` in the same files. Its expected effect on the
Q4_K_XL 125B decode path is a few percent at best and it changes accumulation
order. It is not accepted without the 128K performance gate, the quality
suite and a matched hardware A/B. Deferred, not rejected: revisit when decode
is the measured bottleneck and a hardware slot is available.

## Not imported: other blocks

- **Block 03 chunked GDN:** +3.2% over upstream MMA on gfx1151 in the fork's
  own A/B, with a BF16 chunked path that had a prefill-logit KLD issue and
  Apache-2.0 `libr4d`/radiance kernels (NOTICE required). The accepted tiled
  F32 GDN already covers managed prefill and preserves the F32/no-thinking
  invariants.
- **Block 06 MMB:** the broadest prefill candidate, but about 3,000 lines of
  new quantized/BF16 dense prefill GEMM that directly competes with the
  Qwen4exp MMQ/Q8 pipeline. Treat as a separate prefill project with
  prefill-logit and 128K gates.
- **Block 00 GLU in place and allocator:** generic and low risk, but the
  measured saving (about 150 MiB on a 27B) is not material on the 128 GiB
  tuple and the allocator changes overlap the graph-recapture policy.
- **Block 16 server prompt admission:** changes the four-sequence split that
  the r87 replay fusion relies on; a gateway fairness study, not a drop-in.
- **Blocks 02/13 MTP, 11 qwen4exp:** a 27B MTP preset and QSA/HC/PLE
  fusions that our patches already cover are not needed for the DFlash2
  route.
- Outright skip: multi-GPU all-reduce, BF16 KV, FA band, host MoE, UMA GTT,
  streamed KV, ternary, relaxed split, mixed K/V types and the withdrawn
  two-arm server.

The fork's licensing is MIT except the block 03 Apache-2.0 kernels; a future
port must carry the NOTICE.

## Other upstream candidates reviewed

- `dflash-draft-reserve`: reserves a DFlash draft's KV injection at `n_ubatch` and
  its decoder at `n_seq_max x block` instead of the lm_head over the whole
  ubatch, saving about 1.9 GiB of draft compute at `-ub 2048`. It is a pure
  reserve change and a plausible follow-up, but it is outside this correctness
  cut and needs its own managed-context and memory evidence. Deferred.
- `ggml-alloc-unused-view`: a real `ggml-alloc` leak for a side-effect copy
  whose view is never consumed. The new moved-cell copy targets preallocated
  recurrent-cache rows, not compute-arena view sources, and the focused suite
  passes with `GGML_SCHED_DEBUG_REALLOC=1`; the allocator fix stays a separate
  change with its own repro and allocator tests.
- `tool-text`: special-token strings in tool results and tool arguments
  tokenized as text to stop a tool from forging a turn. This is a server
  security change, not a performance patch, and needs its own threat-model
  review before adoption.
- FA heuristic, host-expert, multi-GPU, quantized-KV and lazy-load candidates
  target paths this tuple does not use (single gfx1151 GPU, F16 KV, QSA
  attention, Q4_K_XL weights). Not applicable.

## Packaging and Tier 0

The r88 image built in the normal Containerfile path, including the source
tree guard, the native-policy/routing/rollback CPU fixtures and the late
server/multimodal build. The label check reports
`source-tree=e137dfc6...` and the fifteen-patch list in application order.

Tier 0 on the managed Strix Halo gateway with the preferred DFlash2 preset:

- `engine-smoke` PASS against the r88 backend; preflight confirms the exact
  image, instance and local receipts.
- `perf-smoke` PASS: 130,852 prompt tokens at 701.8 pp/s (186,449 ms) and an
  8-token diagnostic decode at 18.75 tok/s. This is the Tier 0 probe, not the
  64-token `perf` gate and not a new baseline. The accepted r83 DFlash2 anchor
  is 713.42 pp/s / 29.81 tok/s; the smoke value is inside the relative gate
  but the relative comparison requires the ABBA block.
- Clean stop: no remaining backend container and port 7455 is closed.

The runner takes the bare image ID for its backend-binding check; passing a
`sha256:` prefix fails that check before any inference.

## r88 acceptance

The 128K ABBA used four fresh gateways per preset in `B C C B` order (r83,
r88, r88, r83), each with a cold 130K-token prompt and a 64-token decode.
`compare` returns **REVIEW** for both presets, not PASS:

| Preset | Prefill r83 -> r88 | Decode r83 -> r88 | Review cause |
| --- | --- | --- | --- |
| Plain | 732.39 -> 736.98 tok/s (-0.62% time/token) | 19.92 -> 20.06 tok/s (-0.66% time/token) | 1.4-1.8% within-image spread; directions disagree |
| DFlash2 | 697.87 -> 728.43 tok/s (-4.19% time/token) | 28.28 -> 29.67 tok/s (-4.67% time/token) | baseline decode outlier at 26.78 tok/s, 11.92% spread; directions disagree |

The candidate is not slower. DFlash2's point estimate is about 4.4% faster
prefill and 4.9% faster decode, consistent with the r87 replay work, but the
short decode sample cannot qualify it. r88 is not promoted to a performance
baseline.

Functional runs, each on a fresh gateway with the current v5 checker:

- DFlash2 `short`: PASS (9/9).
- Plain `short`: FAIL `off-replay-seed-99` and
  `off-replay-temperature-zero`. The r83 baseline with the same checker fails
  the same two cases, so this is the known plain no-thinking limitation.
- `prefill`: FAIL `condition-epsilon-113600` (wrong-value near-limit
  retrieval) for both presets. The r83 v5 baseline fails the same case for
  both presets, and the other eight prefill cases pass, so the failure is
  non-discriminating.

Every run stopped cleanly with no backend container or listener. Evidence:
`build/r88-acceptance-20261128/` and the matching
`build/llama-refresh-2026-11-24/fast-gate/*r88{p,d,f}*` directories.

## Decision

Import the moved-cell correction as a standalone correctness patch. Leave the
performance blocks out until a matched A/B on our tuple has a concrete budget
and a gate. The r88 ABBA is REVIEW and every functional failure is reproduced
on the r83 baseline, so no performance or capability regression is attributed
to the patch. r83 remains the accepted 128K performance anchor; r87 and r88
remain REVIEW candidates and are not relabelled. The new packaging is
`llama-cpp-ubuntu26.04-rocm10.2-33aeb17-r88` =
`sha256:57488d0b5c902f0253b5fcc3f842a5ff8804d90aee60545848653f2a5ba7f4cc`,
source tree `e137dfc6e6c4c7de58c4376c99f95dd3ae29eb1e`; it is a correctness
cut, not a new performance baseline. The image labels and the Containerfile
tree guard were verified by the build.
