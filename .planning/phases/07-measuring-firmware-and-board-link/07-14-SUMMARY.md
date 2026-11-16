---
phase: 07-measuring-firmware-and-board-link
plan: 14
subsystem: analyze
tags: [fan-analyze, verify, start_duty, gap-rule, F-01, F-06]
requires:
  - phase: 07-measuring-firmware-and-board-link
    provides: real recordings and the F-01 / F-06 findings (07-08), the run gap rule (07-09)
provides:
  - compare.startDuty judges "running" on the tail window of the span before the first ramp_up
  - a skipped line (with step and limit) for every t90 step under t90.min_step_rpm
  - measure.EntryDuty = 1.0 and a CheckGaps that judges segment 0 as a step from it
affects: [07-15, phase 7.1, phase 8]
tech-stack:
  added: []
  patterns: ["method change keeps method constants: tailNominal reused, no tolerance moved"]
key-files:
  created:
    - internal/analyze/compare/startduty_test.go
    - internal/analyze/compare/t90skip_test.go
  modified:
    - internal/analyze/compare/metrics.go
    - internal/analyze/measure/gaps.go
    - internal/analyze/measure/gaps_test.go
    - internal/analyze/report/testdata/report.golden.html
    - internal/cli/analyze_real_test.go
    - internal/cli/analyze_run_test.go
    - internal/cli/analyze_verify_test.go
    - .planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md
    - .planning/STATE.md
key-decisions:
  - "F-01 closed by the tail rule alone (estimate.Tail, 5 s); the replay contract is unchanged, the replay-entry half is left to 07-15"
  - "measure.EntryDuty is the one named fact for the duty a board holds before segment 0; any later replay-entry rule must read it"
requirements-completed: []  # MEAS-06 is also declared by sibling plans of phase 7; the shared-ID gate decides
duration: 62 min
completed: 2026-11-16
status: complete
commits: 3
plan_head_before: 6d5ab41b5b4d1018982176a45bb897cc7aa35aa0
plan_head_after: c93f1573708db1682fc2bed829983a62274208e1
actuals:
  tokens: 11600
  tasks: 3
  commits: 3
---

# Phase 7 Plan 14: F-01 start_duty tail rule, F-06 skip line, CheckGaps entry Summary

**`start_duty` is now scored as a start from rest on both real Arctic recordings (0.01, limit 0.02, pass), by judging "running" on the last 5 s of the rest instead of the fail-safe pulses of its first 0.23 s.**

`commits:` counts the three task commits (5471234, 6618edc, c93f157); the SUMMARY commit that follows is not in the ledger value.

## Accomplishments

- **F-01 (Task 1, tracer):** `startDuty` reads the increase over `estimate.Tail(p.From, p.To, tailNominal)` of the span before the first ramp_up (whole span when there is no tail window). Same function for the measured and replayed series. Real recordings: `start_duty` 0.08 -> 0.01 in-sample, 0.07 -> 0.01 hold-out, both pass.
- **F-06 rider (Task 2):** `scorer.t90` lists a step the replay moves by less than `t90.min_step_rpm` in `skipped` ("the replay moves 427 rpm, under t90.min_step_rpm 500"). Every step span after the first now has exactly one of a metric or a skip. The "tail windows outside the recorded counts" reason is kept separate (`reasonOutside`) so it is not mislabelled as a small step.
- **07-09 rider (Task 2):** `measure.EntryDuty = 1.0`; `CheckGaps` starts its transient loop at segment 0 with `EntryDuty` as the previous duty. It only adds violations.
- **Records (Task 3):** 07-FINDINGS.md "After 07-14 (F-01, F-06)", F-01 marked fixed; deferred-items.md and STATE.md updated.

## Task Commits

| Task | Commit | Type |
|------|--------|------|
| 1 tracer: tail-window running rule + TestStartDutyFailsafeEntry + TestRealRecordings start_duty | 5471234 | fix(07-14) |
| 2: t90 skip line, EntryDuty, tests, golden | 6618edc | feat(07-14) |
| 3: FINDINGS, deferred-items, STATE | c93f157 | docs(07-14) |

## Observed numbers

Built binary, fit on the default recording with the shipped Arctic as base, builtin provisional tolerance:

| Verdict | start_duty before | after | failing before | failing after |
|---------|------------------|-------|----------------|---------------|
| in-sample | 0.08 | 0.01 (limit 0.02, pass) | 5 of 35 | 4 of 35 (`steady_up_0.15` 66.0, `start_duty_rms`, `stop_duty_rms`, `rms_windowed`) |
| hold-out | 0.07 | 0.01 (limit 0.02, pass) | 4 of 32 | 3 of 32 (`start_duty_rms`, `stop_duty_rms`, `rms_windowed`) |

Skipped t90 steps now listed: in-sample steps 3 (427 rpm) and 8 (405 rpm); hold-out steps 2 (375), 4 (465), 7 (444), 9 (479), 10 (227).

Report golden diff: one skipped-table row (`t90_step2_0.4_0.8`, "the replay moves 405 rpm, under t90.min_step_rpm 500") replacing "none: every metric could be computed". Nothing else.

## TDD Gate Compliance

RED was run and observed failing on the intended assertions before each change (Task 1: "fail-safe entry" and "boundary, 3 pulses one before the tail window"; Task 2: TestT90SkipsSmallSteps and the entry-hole case of TestCheckGaps). Per the plan's commit boundary (every commit green under `make check`), the red tests were not committed alone: each test is in the same commit as its change. There is therefore no separate `test(07-14)` commit; this is the plan's stated rule, not a violation of it.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug in plan assumption] TestFanAnalyzeVerify "skipped is empty" no longer true**
- **Found during:** Task 2 (CLI subset)
- **Issue:** the plan's note said the synthetic hold-out drops no t90 step. With the tolerance file of that test (`min_step_rpm = 500`) the true Arctic on the hold-out plan moves `t90_step10_0.5_0.3` by 360 rpm, so it is (correctly) listed in `skipped` now.
- **Fix:** the assertion now requires that anything skipped is a `t90_step*` entry with the min_step_rpm reason (nothing else skipped). No limit or tolerance changed.
- **Files modified:** internal/cli/analyze_verify_test.go
- **Commit:** 6618edc

**2. [Rule 1 - Consequence of the intended change] TestFanAnalyzeRunGaps "a hole after a duty step"**
- **Found during:** Task 2 (CLI subset)
- **Issue:** the gap plan's first rest is 2 s; its step to segment 1 at 2 s now lies at the edge of segment 0's entry window (inclusive edge, as the existing window-edge tests define), so the same hole yields two transient violations (segments 0 and 1) instead of one.
- **Fix:** the test expects `transient, transient` with segments `[0 1]`.
- **Files modified:** internal/cli/analyze_run_test.go
- **Commit:** 6618edc

**3. [Rule 1 - Defensive] t90 skip must not relabel a "no counts" case**
- **Found during:** Task 2
- **Issue:** `t90Of` returns step 0 with a reason when the tail windows lie outside the counts; a naive min-step skip would have reported "moves 0 rpm".
- **Fix:** `reasonOutside` constant; the min-step skip is bypassed for it (it falls through to the existing "replay: ..." skip, which was previously silent).
- **Files modified:** internal/analyze/compare/metrics.go
- **Commit:** 6618edc

**Total deviations:** 3 auto-fixed (all Rule 1). **Impact:** two CLI tests outside the plan's file list were updated to the intended new behaviour; no limit, tolerance, band, seed or plan moved.

## make check at every commit

- **Task 1 (5471234):** `make check` exit 0 on the committed tree (first run).
- **Task 2 (6618edc):** the first full run failed on two known load flakes (`TestFanAnalyzeRunDeadLink`, `TestReplayMatchesEngine`, both logged in deferred-items.md; both pass alone); a full rerun of the same tree was green and the commit was made after it.
- **Task 3 (c93f157):** the Go code is identical to Task 2's tree (docs only). Full runs hit one flake each time under the 346 s load of `internal/cli`: `TestSetAndSimRestartKeepRecordAndEngineEqual` (new name, logged in deferred-items.md, passes alone x3) and `TestEngineEnvResendEvery10s` (known, passes alone). `GOFLAGS=-p=2 make check` was green with 0 failures, and the commit was made after it. The plain `make check` was not green in one single run on this tree.

## Self-check on prohibitions

- P-09: `git diff --exit-code 6d5ab41 -- internal/analyze/compare/tolerance.go internal/analyze/measure/plan.go internal/analyze/fit/bands.go go.mod go.sum` exits 0; `DefaultGapLimits` line unchanged (grep count 1).
- P-11: start_duty is scored on both real verdicts, same rule for both series, no counts edited.
- P-12: CheckGaps change only adds violations.

## Known Stubs

None.

## Threat Flags

None. T-07-38..40 mitigated as planned (still-turning and short-span subtests, golden diff limited to a skipped row, no dependency change).

## Open for 07-15 and beyond

- Replay-entry half of F-01: a slow-coast fan still turning at the end of the first rest stays "running" in the measured series while the replay starts from rest (07-15's diagnosis).
- Phase 7.1 insertion and the F-02 question stay with the orchestrator (`/gsd-phase --insert 7.1`), recorded as open in STATE.md.

## Self-Check: PASSED

Created files found (startduty_test.go, t90skip_test.go); commits 5471234, 6618edc, c93f157 found; acceptance greps and the byte-identical checks re-run above.
