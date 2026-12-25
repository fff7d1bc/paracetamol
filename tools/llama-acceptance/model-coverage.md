# Model coverage across llama.cpp updates

Use this procedure when adding a model or planning a bounded engine refresh
on `gfx1151`. The [roster](maintenance.json) records which models participate,
which execution paths they exercise and when they last received a full
paired comparison. A catalog entry or installed model never enrolls itself.

## Estimate the next update

From the checkout root, try an offline estimate before preparing images or
reserving a GPU. This example adds a routine check of both Huihui routes to
a narrow update. Omit `extra` to see just the standing commitments.

```bash
make llama-campaign
RUNNER=./build/linux-amd64/bin/llama-campaign
SCOPE=$(mktemp build/model-scope.XXXXXX)
cat > "$SCOPE" <<'JSON'
{
  "review": "Logging change only. Also check Huihui after admission review.",
  "risks": ["normal"],
  "extra": [{"target": "huihui-flash-next", "scope": "routine"}]
}
JSON
"$RUNNER" scope --spec "$SCOPE"
```

Read the per-target reasons, minutes and previous full comparisons. A due
rotation can add conditioned prefill even to a narrow change. If prompted,
supply a defensible `prefill_regression_percent` for the listed presets
before `plan`. Use the same selection in the [complete specification](runner.md#prepare-and-review)
and inspect `plan` with both prepared builds. Only `run` and `resume` do
inference.

| Coverage for an additional target | Work on fresh baseline and candidate | One preset | Plain plus draft |
| --- | --- | ---: | ---: |
| Smoke | Warm-up, slot check, seven greedy cases including sandboxed coding | ~4 min | ~8 min |
| Routine | Smoke, independent xhigh, strict replay, effort and tool protocol, cancellation, slot reuse and media | ~13 min | ~26 min |
| Representative on a narrow change | Routine, cold 128K ABBA and 32K prefill diagnostic | ~30 min | ~60 min |
| Full paired comparison | Routine, 128K ABBA, near-limit history, conditioned prefill ABBA and extended coding | ~124 min | ~248 min |

These rounded estimates assume full-length checks at Flash-Next scale.
For example, four additional shared models with both routes add about
104 minutes on an ordinary update. If one rotates, its 248 minutes replace
its 26 minutes, bringing the additional work to about 326 minutes. Add the
regular Flash-Next selection separately. Preparation, repairs, fresh seeds,
conditional repeats and investigation cost extra. These are planning
estimates. Measure active time and wall time separately. The
[r103 projection](../../docs/research/llama-cpp-campaign-efficiency-2026-12-25.md)
used actual prior durations, including comparisons that ended early.

## Enroll a model

1. **Admit the exact content.** Follow [model admission](../../docs/model-admission.md)
   and [catalog validation](../../docs/content-catalog.md#validate-a-catalog-change).
   Record the target, projector and draft identities, template and tokenizer,
   licenses, receipt verification, effort and sampler policy. Repeat admission
   when those inputs change. Keep model changes separate from engine comparisons.
2. **Establish its own baseline.** On the accepted engine, test each intended
   preset through the ordinary gateway with a plain control for that model.
   Record startup, actual native settings and memory, smoke, efforts, tools
   and streaming, lifecycle, cold and cached retrieval, conditioned prefill,
   128K throughput, coding first attempts, prescribed repairs and fresh seeds.
   Verify real speculative activity and matched quality for each draft.
   Keep the approved CPU-only graders and independent oracles. Record limits,
   failures and outstanding [hardware checks](../../docs/hardware-acceptance.md)
   in a dated `docs/research/` record. A single-image baseline cannot count
   as a paired engine comparison.
3. **Register supported checks.** Add exact aliases and companion inputs in
   [the checker registry](internal/models/models.go) and test the real catalog
   plus mismatched inputs. New native behavior needs its own effort matrix,
   template, route checks, native expectations, fixtures and tests before
   enrollment. Leave unsupported models on their documented manual checks.
   This also applies to a future Qwen4 Flash or 27B.
4. **Choose a path and role.** Put one row per target in [maintenance.json](maintenance.json).
   List the plain alias first and every reviewed campaign route exactly once.
   Link `record` to the tracked review. Start with `experimental` while
   collecting evidence. Leave `last_full` and `incomplete_full_update` absent.
   Run `make test GO_PACKAGES='./tools/llama-acceptance/...'` and preview the
   selection. Ask for `extra` with `scope` set to `full` on a suitable engine
   comparison before promoting. Record why a role is justified when changing it.

A path groups models for scheduling expensive checks. Review the actual
architecture, tensor types and shapes, quantization and kernel dispatch,
attention, KV and history behavior, context, slots, loading, backend, draft
mechanism and depth, template, tokenizer and projector. Parameter count alone
tells us little. Distinguish any significant unrepresented behavior. For
example, regular and Huihui use UD-Q4_K_XL with BF16 projectors. OrcaRouter
uses Q4_K_M and an F16 projector. Even identical path labels transfer no
quality results, failure exceptions, timings or licenses between models.

| Role | Standing selection |
| --- | --- |
| `primary` | Regular Flash-Next keeps the [existing decision sequence](runner.md#run-and-inspect). Any additional daily driver receives full coverage every update. |
| `representative` | Exercise a distinct path with routine checks, 128K timing and context tests selected by risk. |
| `shared` | Routine checks each update. A primary or representative on the same reviewed path must remain enrolled. |
| `experimental` | Deferred unless explicitly requested. Huihui and OrcaRouter start here. Qwen4 35B remains best effort under its [specific policy](../../docs/llama-cpp-maintenance.md#scope-of-a-bounded-refresh). |

The maintenance role is separate from the gateway's experimental-preset
setting. Changing a role cannot unlock a preset or install content. A
representative or shared target with no prior full paired comparison
requires one on its next update. Keep a model with unresolved admission
gaps experimental. Promote a frequent workload to primary deliberately.

## Review each engine change

- Review upstream, patches, runtime and hardware changes. Use the
  [risk table](runner.md#choose-scope-before-timing) and escalate for the
  paths touched. Explicitly add `full` for model-specific changes that
  could escape the representative, including different quantized kernels,
  media or token handling. Record why each deferral is safe. Uncertain
  impact requires broad coverage.
- Use the same admitted bytes and settings in both arms. Every model gets
  its own fresh control. A template, artifact, projector, draft, preset or
  sampling change invalidates prior credit for that target. Revisit admission,
  link the new record and clear its two rotation fields. Adding an unrelated
  model leaves other targets' age intact. Live campaigns still require the
  same frozen inventories, tools, images and boot.
- Keep the regular Flash-Next shadow and selected decisions. For each
  additional model compare its routine decision with all later findings.
  Preserve matched baseline failures and late findings even if both verdicts
  are REVIEW. An unexplained miss stops the selection. Narrow
  the cause before continuing. For a missed regression, expand the affected
  path's routine checks or promote the model before relying on them again.
  Keep separate source, integration, native and hardware gates open until
  [their requirements](../../docs/testing-and-release.md#llamacpp-source-update-acceptance)
  are met. Full paired coverage here describes the scheduled suites only.

## Rotate and record the result

Count one update per adopted engine change, regardless of how many candidates,
runs or resumes it took. After three intervening adopted updates, a shared
or representative model becomes due. For example, a comparison on update 1
makes it eligible on update 5. On each update the runner adds one full
comparison from the due queue, oldest first, breaking ties in roster order.
With several models due, some wait longer. Explicit, first-time and risk-driven
full checks run independently of this slot. A matched miss that blocks a
comparison leaves it incomplete and moves that attempt behind older waiting
targets. A model without any full comparison still needs its first one.

1. Finish any [expansions](runner.md#expand-a-finished-campaign), verify
   `status` and use [handoff](runner.md#save-the-outcome) in a fresh private
   directory. Keep raw evidence below `build/` or in operator-managed retention.
2. Review `outcome.md`. Compare routine and total active time for each
   target and account separately for preparation, idle time, follow-ups
   and investigation. For the dated tracked summary, include the changed
   paths, adoption decision, tested and deferred models, predeclared limits,
   elapsed and active times, earlier and later verdicts, each non-PASS case
   on both arms, consequences and remaining gates. Include rejected candidates
   and new failures. Remove personal identifiers, paths and private material.
   Link the summary from the [maintenance guide](../../docs/llama-cpp-maintenance.md).
3. **Only for the adopted change**, review the proposed `maintenance.json`
   against the tracked roster. Check `completed_updates` advances once.
   For each observed full comparison, `last_full` identifies the update,
   upstream and patched trees, candidate image, ROCm, exact model input
   digest, verified progress digest and per-target status. Its late count
   is non-PASS attempts, so two matched arms count twice. A timing REVIEW
   can be fully observed and still need disposition. Missing comparisons
   keep prior credit and record `incomplete_full_update`. HOLD and BLOCKED
   yield a report only. Leave the roster unchanged for rejected or deferred
   candidates.
4. Commit the reviewed roster with the adoption record and verify the next
   `scope`. The initial counter is zero. Historical runs carry no automatic
   credit. No command edits the tracked roster, promotes a model or deploys
   the candidate.
