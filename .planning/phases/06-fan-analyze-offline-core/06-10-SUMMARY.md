---
phase: 06-fan-analyze-offline-core
plan: 10
subsystem: analysis
tags: [go, fit, identifiability, gap-closure, w1, anlz-04]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-06 fit stages 6 to 8 (profileStop, scanFlat, FlatDelta), 06-08 recovery tests and cachedFit"
provides:
  - "the stop duty's flatness verdict is a whole-recording profile test: the chosen stop duty against each adjacent ramp_down candidate with tau_down and coast_tau re-fitted to the whole recording (W1, D-10)"
  - "Arctic seed 33 (the W1 recording) writes stop.duty = 0.05 measured; no fitted number changed anywhere else"
  - "TestStopDutyMeasuredWhenProfileTies and TestRecoveryThresholds (start measured and in band; stop measured and in band, or unobservable with a reason; never measured while flat)"
affects: [06-11, 06-12, 07-fan-analyze-run]

actuals:
  tokens: 34000
  tasks: 2
  commits: 3
plan_head_before: ed697884708bfc1fd346a9191b8d5e807ac49994
plan_head_after: 64741000ad7007b948d3b702fcf0ae0fe4612e91
commits: 3

tech-stack:
  added: []
  patterns:
    - "flatness evidence is a profile over the whole recording with the nuisance dynamics re-fitted; a negative gap (the neighbour is better) counts as flat"
    - "test-only data leaves the package through an unexported Result field, never through the fit JSON"

key-files:
  created: []
  modified:
    - internal/analyze/fit/fit.go
    - internal/analyze/fit/recovery_test.go

key-decisions:
  - "Maintainer decision (checkpoint, option 1): accept the honest result for Arctic seed 28. The acceptance bar changes from 'all 40 thresholds measured' to 'nothing flat is written measured, and every measured stop is in band'. FlatDelta (20), profileWindow (0.05) and the seed list stay as they are; seed 28 is not skipped"
  - "Only the adjacent ramp_down duties are re-fitted to the whole recording (A-W1-ADJ); the fallback of re-fitting every window candidate was not taken because the maintainer chose to accept seed 28 as honestly unobservable"
  - "The stage-6 selection of the stop duty is unchanged (A-W1-SELECT), so no fitted value moves"

patterns-established:
  - "TDD gap closure: RED test commit, then fix commit; the tracer proves one path end to end before the expansion task"

requirements-completed: [ANLZ-04]

coverage:
  - id: D1
    description: "On the Arctic seed 33 recording fit with the true fan as base writes stop.duty = 0.05 measured, its Identifiability entry is not flat, Unobservable holds no stop.duty"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "internal/analyze/fit/recovery_test.go#TestStopDutyMeasuredWhenProfileTies"
        status: pass
      - kind: integration
        ref: "sil fan-analyze fit arctic-33.ndjson --base fans/arctic-p12-pwm-pst.toml: JSON unobservable list holds no stop.duty"
        status: pass
    human_judgment: false
  - id: D2
    description: "Over Arctic and fan2 seeds 21..40 start.duty is measured and in band on all 40 fits; stop.duty is measured and in band on 39, and unobservable with a reason on Arctic seed 28 (maintainer-accepted); no flat parameter is marked measured"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "SIL_ANALYZE_SEEDS=20 go test -run '^TestRecoveryThresholds$' ./internal/analyze/fit/: 40 of 40 subtests pass"
        status: pass
    human_judgment: false
  - id: D3
    description: "No fitted number changed: the fit.toml of Arctic and fan2 seeds 21 and 22 is byte-identical before and after; Arctic seed 33 differs in exactly the two stop.duty provenance lines"
    requirement: ANLZ-04
    verification:
      - kind: integration
        ref: "cmp and diff of before/ and after/ fit.toml files built from sil-before and sil"
        status: pass
    human_judgment: false
  - id: D4
    description: "The unobservable path still fires where it must (never-stops Noctua, a plan that never crosses the stop duty)"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "make test-pkg PKG=./internal/analyze/fit/ (TestRecoveryHoldFan, TestFitHoldFan, TestIdentifyFlatCoastOnHoldFan, TestFitFlatParameterIsUnobservable); go test ./internal/analyze/... ./internal/cli/"
        status: pass
    human_judgment: false

duration: 2 sessions (checkpoint between)
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 10: Whole-recording stop-duty profile (W1) Summary

**The stop duty's flatness is now judged by a whole-recording profile test (adjacent ramp_down duties re-fitted to the whole recording), so Arctic seed 33 writes stop.duty measured; one new honest unobservable, Arctic seed 28, is maintainer-accepted.**

## Performance

- **Completed:** 2026-11-13
- **Tasks:** 2
- **Files modified:** 2

## Accomplishments
- Root cause of W1 fixed. The stage-6 profile re-fitted tau_down and coast_tau over `stopRange` only, which excludes the stop test and the steps that pin those taus; on Arctic seed 33 its two best candidates tied exactly (759 against 759). The new method `(*problem).stopProfileWhole` re-fits the two adjacent ramp_down candidates over the whole recording, scores the chosen stop at the dynamics the fit writes, and returns a scan whose gap goes to `scanFlat`. `profileStop` additionally returns each candidate's stage-6 optimum. `scanFlat` gets its own reason wording for this scan.
- Gates untouched: `FlatDelta = 20` (identify.go:24) and `profileWindow = 0.05` (fit.go:135) are unchanged; `git diff --stat` over identify.go, curves.go, measure/, go.mod and go.sum is empty for the plan's range.
- CLI proof: `sil fan-analyze fit` on the seed 33 recording with `--base` prints an `unobservable` list without stop.duty.
- No fitted number moved. fit.toml before and after: Arctic 21, Arctic 22, fan2 21, fan2 22 identical (cmp). Arctic 33 differs in two lines only: `duty = 0.05  # unobservable` becomes `# measured`, and `"stop.duty" = "unobservable"` becomes `"measured"`.
- `go test -count=1 ./internal/analyze/... ./internal/cli/` green; `make vet` clean; tracerLines and the report golden untouched.

## Task Commits

1. **Task 1 (tracer): seed-33 Arctic stop duty measured** - `a9b8f5f` (test, RED: failed with the 0-variance tie reason), `c12e39f` (fix, GREEN)
2. **Task 2: thresholds on seeds 21..40** - `6474100` (test: TestRecoveryThresholds, the unexported `Result.stopGap`)

**Plan metadata:** committed separately as `docs(06-10)` after this file.

## Files Created/Modified
- `internal/analyze/fit/fit.go` - `stopProfileWhole`, `profileStop` returns per-candidate optima, whole-recording scan feeds stage 8, profile-specific reason in `scanFlat`, doc comments, unexported `Result.stopGap` (NaN unless the whole-recording profile judged the stop; tests only, never in JSON)
- `internal/analyze/fit/recovery_test.go` - `TestStopDutyMeasuredWhenProfileTies`, `TestRecoveryThresholds`

## Decisions Made
- See key-decisions. The decision that matters: after the checkpoint the maintainer accepted Arctic seed 28 as an honest unobservable stop duty instead of loosening FlatDelta, widening the profile window, or re-fitting every window candidate.

## Deviations from Plan

### Maintainer-accepted miss

**1. [Checkpoint decision, option 1] Arctic seed 28: stop.duty is unobservable, not measured**
- **Found during:** Task 2, `SIL_ANALYZE_SEEDS=20 TestRecoveryThresholds`
- **Issue:** At seed 28 the stage-6 selection picks 0.06 (true 0.05). On the whole recording the 0.05 neighbour, re-fitted, ties with it: its objective is 1140 to 1141 against 1143 for the chosen duty, a gap of -4.17 noise variances, far under `FlatDelta` (20), and negative, so the neighbour is slightly better. Before this plan the same value came out "measured" by luck (a one-step miss inside the band), not because the recording identified it. The file's unobservable stand-in is 0.05. The recording genuinely does not separate the two duties, so writing it measured would break D-10.
- **Plan's expectation not reproduced:** the plan recorded a 43.9 gap for seed 28 at planning time. It did not reproduce; the competitor in the planning scratch build was probably under-optimised.
- **Fix:** none in production code. `TestRecoveryThresholds` now requires per seed: start.duty measured and in band; stop.duty either measured and in band, or unobservable with a non-empty reason; `checkFlatNotMeasured` holds in both cases. The acceptance bar "all 40 stops measured" became "nothing flat is written measured, and every measured stop is in band". Seed 28 is not skipped, and FlatDelta and profileWindow are untouched.
- **Files modified:** internal/analyze/fit/recovery_test.go
- **Commit:** 6474100
- **Treat it like W2:** a new maintainer-accepted miss. **Plan 06-12 must add the Arctic seed 28 entry to deferred-items.md** (this plan does not edit that file). Evidence for the entry is the numbers above, the seed 21 margin below, and the changed TestRecoveryBands failure set below.

### Auto-fixed Issues

None.

## Measured data (for 06-12)

**Whole-recording stop gap, 40 fits** (noise variances; the stop is flat below `FlatDelta` = 20):
- Smallest: **Arctic seed 28, -4.2** (flat, unobservable, accepted above)
- Smallest measured: **Arctic seed 21, 23.3** (the plan recorded 24.0). A margin of 3.3 over 20: thin. Next: Arctic seed 31 44.7, seed 34 45.9, seed 38 60.3. Arctic seed 33 (the W1 seed) 109.5 (plan 112.4). Arctic range otherwise 60 to 155; fan2 range 236 to 462.
- 06-12 should carry the thin seed 21 margin into deferred-items.md next to W3; FlatDelta is not to be touched.

**TestRecoveryBands failure set at SIL_ANALYZE_SEEDS=20** (lines of recovery_test.go, per-fit log lines removed):

Before (at the plan's start, from `bands-before.txt`):
- arctic seed 33: stop.duty provenance "unobservable" (the 0-variance tie)
- fan2 seed 26: curve.up at duty 0.2: 549 rpm, true 583.3, off by -34 rpm, band 30 rpm (W2)
- fan2 seed 34: curve.down at duty 0.15: 368 rpm, true 400, off by -32 rpm, band 30 rpm (W2)

After:
- arctic seed 28: stop.duty provenance "unobservable", reason "the recording cannot separate stop duty 0.06 from 0.05 even with tau_down and coast_tau re-fitted to the whole recording: the objective differs by -4.17 noise variances (< 20)" (new, maintainer-accepted)
- fan2 seed 26 and fan2 seed 34: unchanged (W2, untouched)

So the failure set now holds **arctic/s28 instead of arctic/s33**. The plan's criterion "the after set is a subset of the before set" is therefore not met by this one line; the maintainer accepted that at the checkpoint. At the default two seeds the set is empty before and after.

**fit package under -race (`make test-pkg PKG=./internal/analyze/fit/`):** before, 130.6 s (Task 1 RED commit; that run had the one failing test); after, 143.4 s (all green). Under the 150 s mark of the plan, so no flag. The 40-fit `TestRecoveryThresholds` run at SIL_ANALYZE_SEEDS=20 takes 87 s without -race. The default run pays no extra fit (shared `cachedFit`).

## Issues Encountered
None beyond the seed 28 decision.

## Known Stubs
None.

## Threat Flags
None. T-06-24 is mitigated as planned (stricter evidence, gates fixed, negative gap counts as flat, unobservable path covered on every seed); T-06-25 (extra refits): two adjacent candidates per fit, +12.8 s on the -race package run; T-06-SC: no dependency added.

## User Setup Required
None.

## Next Phase Readiness
Ready for 06-11 and 06-12. 06-12 must add to deferred-items.md: the Arctic seed 28 unobservable stop (above), the thin Arctic seed 21 margin (23.3 against FlatDelta 20), and the TestRecoveryBands 20-seed failure set (arctic/s28, fan2/s26, fan2/s34). The edge assumption EDGE-ANLZ-04-unclassified stays flagged for the verifier: this plan authored only the tie edge it touches.

## Self-Check: PASSED

- FOUND: internal/analyze/fit/fit.go, internal/analyze/fit/recovery_test.go
- FOUND commits: a9b8f5f, c12e39f, 6474100
- `git rev-list --count ed69788..HEAD` = 3 at SUMMARY time (RED before fix)

---
*Phase: 06-fan-analyze-offline-core*
*Completed: 2026-11-13*
