---
phase: 07-measuring-firmware-and-board-link
plan: 11
subsystem: fan-analyze-fit-rule
tags: [fit, stop-duty, start-duty, flatness, identifiability, applied-duty, g-wr-01, g-wr-02, g-in-01, anlz-07]
status: complete

requires:
  - phase: 07-08
    provides: "the first real recordings (testdata/real) and 07-FINDINGS.md with the F-02 stop/start duty data"
  - phase: 07-05
    provides: "measure.IsPlanFile, the ResolvePlan predicate"
provides:
  - "fit.thresholdProfile: the whole-recording profile of a duty threshold with the chosen duty and each neighbour at their own minima (stop: tau_down and coast_tau; start: tau_up and the start delay); replaces stopProfileWhole"
  - "scanFlat with a move branch (gap <= -FlatDelta x sigma2: 'the whole recording prefers X'), Run applying the move and a threshold_moved warning"
  - "rampDuties: a ramp step stands for min(plan duty, applied duty), so an 11-bit board's 0.09 step (0.08989) can start the fan in the replay"
  - "TestScanFlat, TestRampDutiesAreApplied, TestStopProfileMinima, TestThresholdProfilePrefersTheBetterNeighbour, TestFitMovesAThresholdTheWholeRecordingRejects, TestRealStopDuty, TestRealStartDuty"
  - "report maps compare.ErrNoTach to invalid_argument and every other failure to internal; simulate decides its plan input with measure.IsPlanFile; all five start_latency.k rows assert the specific refusal"
affects: [07-12]

actuals:
  tokens: 10622    # chars/4 over the added lines of the three code commits outside .planning/ (the plan estimated 90000)
  tasks: 3
  commits: 3
plan_head_before: f507620a1ea1039c634cae6b2780d212e3d8c3c3
plan_head_after: 66dea1a0f6aaa5e97dbeacade708bc98b44c101e

tech-stack:
  added: []
  patterns:
    - "A threshold's flatness is judged on the profile value of two candidates, each the minimum over several simplex starts and scales, never on one run of the optimiser"
    - "A candidate threshold at a ramp step is the applied duty when the board applied below the plan, so the replay's `duty >= threshold` lands on the right side of an 11-bit duty"
    - "A finding's reason and the identifiability entry printed beside it come from one round (unobsIds)"

key-files:
  created:
    - internal/analyze/fit/stopprofile_test.go
  modified:
    - internal/analyze/fit/fit.go
    - internal/analyze/fit/curves.go
    - internal/analyze/fit/identify.go
    - internal/analyze/fit/recovery_test.go
    - internal/analyze/compare/tolerance_test.go
    - internal/analyze/report/report.go
    - internal/cli/analyze_report.go
    - internal/cli/analyze_report_test.go
    - internal/cli/analyze.go
    - internal/cli/analyze_outpath_test.go
    - .planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "The start duty is profiled like the stop duty (maintainer-accepted widening of F-02): same machinery, tau_up and the start delay are the values that trade against it"
  - "The move is judged at round 0 of stage 8 (the fit's own optimum, no stand-in); stop first when both ask; at most thresholdPasses moves"
  - "Candidates at a ramp step are the applied duty where the board applied below the plan duty (the 11-bit caveat of 07-FINDINGS)"
  - "A finding's reason and its identifiability entry come from the same round; gaps are reported at round 0"
  - "The real Arctic's thresholds stay unobservable: not the scan rule but the probe clamp (start == stop at 0.08) decides, a consequence of F-04; recorded, not worked around"

requirements-completed: []  # ANLZ-07 is also declared by 07-03 and 07-12 (07-12 not done): it stays open

coverage:
  - id: D1
    description: "G-WR-01: the whole-recording gap compares the chosen duty and each neighbour at their own profile minima, so the gap is a property of the recording"
    requirement: ANLZ-07
    verification:
      - kind: unit
        ref: "TestStopProfileMinima (stop and start: the neighbour is not above a fresh wider-simplex profile, the chosen not above its value at x or its fresh profile, two evaluations equal); 20 seeds: Arctic seed 21 gap 23.3 -> 114.6, seed 28 -4.2 -> 65.2 after a move"
        status: pass
    human_judgment: false
  - id: D2
    description: "G-IN-01 (stop and, maintainer-accepted, start): a gap of -FlatDelta or less moves the threshold to the neighbour and fits again, says so in its reason and in a warning; only |gap| < FlatDelta is 'cannot separate'"
    requirement: ANLZ-07
    verification:
      - kind: unit
        ref: "TestScanFlat (both thresholds, 11 rows each), TestThresholdProfilePrefersTheBetterNeighbour, TestFitMovesAThresholdTheWholeRecordingRejects (a stop and a start put one step off come back, with the warning and the unperturbed provenance)"
        status: pass
    human_judgment: false
  - id: D3
    description: "G-WR-02: removing the flat half of the rule fails a test"
    requirement: ANLZ-07
    verification:
      - kind: unit
        ref: "mutation `if whole { return id }` as the first statement of scanFlat: TestScanFlat fails (42 error lines); TestRecoveryThresholds asserts no threshold with a whole-recording gap < FlatDelta is measured"
        status: pass
    human_judgment: false
  - id: D4
    description: "The first real stop and start duty: provenance and corrected gaps pinned and copied into 07-FINDINGS.md"
    requirement: ANLZ-07
    verification:
      - kind: unit
        ref: "TestRealStopDuty (fitted stop in (0.0699, 0.0801], gap +573.7, unobservable by the one-sided probe, two runs equal), TestRealStartDuty (gap +61.8, fitted start <= 0.0899 and >= stop, unobservable)"
        status: pass
    human_judgment: false
  - id: D5
    description: "G-IN-02, G-IN-03, G-IN-04"
    verification:
      - kind: unit
        ref: "TestLoadTolerance (5 start_latency.k rows fail under the mutation), TestFanAnalyzeReport (no tach -> invalid_argument/fan; injected render failure -> internal, exit 2), TestFanAnalyzeOutIsInput (`--plan foo --out foo` is plan_invalid, `./foo.toml` stays input_write_refused)"
        status: pass
    human_judgment: false
---

# Phase 7 Plan 11: The fit rule for the duty thresholds Summary

**The stop and the start duty are judged on the whole recording with the chosen duty and each neighbour at their own minima, a neighbour the recording clearly prefers is taken instead of being called a tie, a ramp step stands for the duty the board applied, and the three Phase 6 info findings are closed. On the first real recording the scan rule now says "separated" for both thresholds (gaps +573.7 and +61.8); they are still written unobservable, because the fit puts start on stop (F-04) and the probe cannot pass the other threshold.**

## Performance

- **Duration:** not timed end to end (one session; the 20-seed run alone is 13.6 min, `make check` about 8 min)
- **Tasks:** 3 (task 1 a tracer, tasks 2 and 3 auto/TDD)
- **Commits:** 3 measured in `plan_head_before..HEAD` (before this summary's own commit)
- **Files:** 1 created, 11 modified (two of them outside the plan's list, see Deviations)

## Accomplishments

- **Task 1 (tracer), `7d9398c`:** `thresholdProfile` (generalises `stopProfileWhole` to both thresholds), `scanFlat` with the move branch, `Run` restructured so stages 5 and 8 repeat after a move (at most `thresholdPasses`), `rampDuties` snapping to the applied duty, reason and deltas of one finding taken from one round, `TestRealStopDuty`/`TestRealStartDuty`/`TestScanFlat`/`TestRampDutiesAreApplied`/`TestStopProfileMinima`/`TestThresholdProfilePrefersTheBetterNeighbour`/`TestFitMovesAThresholdTheWholeRecordingRejects`, the real figures in 07-FINDINGS.md.
- **Task 2, `456d7de`:** `TestRecoveryThresholds` asserts on `stopGap` and `startGap` (gap below `FlatDelta` never measured, and a gap must exist), the mutation proof, the 20-seed re-measurement.
- **Task 3, `66dea1a`:** G-IN-02, G-IN-03, G-IN-04.

## The real recording (testdata/real/arctic-p12-default-r1.ndjson, base = shipped Arctic)

| | before 07-11 | after 07-11 |
|---|---|---|
| fitted stop / start (own thresholds, before stand-ins) | 0.07 / 0.07 | 0.08 / 0.08 |
| whole-recording gap, stop | 1092 (one simplex run, 0.07 against 0.06) | **+573.7** (0.08 against 0.06986) |
| whole-recording gap, start | none | **+61.8** (0.08 against 0.08989) |
| provenance of `stop.duty`, `start.duty` | unobservable, stand-ins 0.05 / 0.10 | unobservable, stand-ins 0.05 / 0.10 |
| a move taken | none | none |
| fit wall time | 7.2 s | 9.4 s (1.3x) |

The 07-FINDINGS.md section "After 07-11" has the table with the 07-08 figures and the reading. Short version: the expectations of "Inputs from 07-08 findings" (stop 0.05 -> 0.07 by -572.4, start 0.10 -> lower by -610.5) were one-at-a-time probes from the stand-in state; at the fit's own thresholds no neighbour is better, so the move branch is not taken on the real data. It is exercised on synthetic data. The thresholds stay unobservable because `Identify` cannot probe a threshold past the other one and the fit has start == stop (the model catches up a rate-limited spin-up by starting one step early, F-04); the recording itself says stop in (0.0699, 0.0801], start in (0.0801, 0.0899].

## Budget

Fit wall time, synthetic Arctic seed 21, default plan, three runs each (no `-race`): **9.0 s and 1762 replays before, 10.4 s and 2887 replays after (1.15x)**; the real recording 7.2 s -> 9.4 s (1.3x). Far under the 3x the plan asked to report. The profile now runs up to four simplex runs per candidate for the stop duty (starts {x, own stage-6 optimum} x two scales) and two for the start duty, concurrently.

## The 40 synthetic fits (`SIL_ANALYZE_SEEDS=20`, `-race`, 817 s)

Whole-recording gaps in noise variances after the correction (stop / start). FlatDelta 20, the bands, `DefaultTolerance`, the seeds and the plans are unchanged.

| seed | Arctic stop | Arctic start | fan2 stop | fan2 start | | seed | Arctic stop | Arctic start | fan2 stop | fan2 start |
|---|---|---|---|---|---|---|---|---|---|---|
| 21 | 114.6 | 509.4 | 256.8 | 1632.2 | | 31 | 70.3 | 470.7 | 376.3 | 1664.4 |
| 22 | 58.0 | 577.7 | 343.3 | 1706.1 | | 32 | 88.7 | 540.6 | 276.6 | 1945.4 |
| 23 | 64.2 | 509.6 | 242.1 | 1751.7 | | 33 | 140.8 | 545.3 | 254.2 | 1794.0 |
| 24 | 126.9 | 480.4 | 309.6 | 1840.5 | | 34 | 79.3 | 657.6 | 292.0 | 1630.6 |
| 25 | 81.4 | 675.4 | 311.5 | 1683.6 | | 35 | 68.8 | 434.5 | 324.7 | 1743.5 |
| 26 | 103.3 | 484.6 | 309.7 | 1644.2 | | 36 | 93.8 | 592.7 | 316.0 | 1665.1 |
| 27 | 127.2 | 525.3 | 329.5 | 1707.4 | | 37 | 102.7 | 610.1 | 316.0 | 1822.1 |
| 28 | 65.2 (moved) | 523.5 | 277.5 | 1798.4 | | 38 | 154.1 | 547.0 | 357.8 | 1814.6 |
| 29 | 97.5 | 533.9 | 294.8 | 1893.4 | | 39 | 67.1 | 554.0 | 270.4 | 1673.3 |
| 30 | 77.9 | 657.8 | 445.1 | 2002.0 | | 40 | 55.8 | 444.0 | 317.7 | 1852.4 |

- **Every threshold of all 40 fits is measured and within one ramp step of the truth** (`TestRecoveryThresholds` 40/40 pass). The smallest stop gap is 55.8 (Arctic seed 40); nothing is near the bar of 20 any more.
- **Verdict changes against the Phase 6 record:** Arctic seed 28 (gap -4.2, written unobservable, the case the 06-10 checkpoint accepted) is now **measured**: stage 6 chose 0.06 for the true 0.05, the whole recording prefers 0.05 by 31.3 noise variances (06-REVIEW-GAPS predicted 31.4 for the re-optimised neighbour), the fit moves there, records a `threshold_moved` warning and gives stop 0.05. Arctic seed 21 (23.3, "thin") is 114.6 and seed 33 stays measured (140.8; 109.5 before; `TestStopDutyMeasuredWhenProfileTies` passes unchanged). Nothing else changed provenance; no verdict was tuned.
- **`TestRecoveryBands` at 20 seeds:** the two accepted fan2 misses only, same two seeds as before (W2): fan2 seed 26 `curve.up` at 0.2: 549 rpm, true 583 (band 30); fan2 seed 34 `curve.down` at 0.15: 368 rpm, true 400 (band 30). The Arctic seeds all pass the bands, including the stop duty measured on all 20.
- **Golden and pinned fits:** no Phase 6 artifact changed. The report golden (`internal/analyze/report/testdata/report.golden.html`) and every pinned fit pass untouched; GOLDEN-MAY-MOVE did not trigger, no golden was regenerated.

## Mutation proof

With `if whole { return id }` inserted as the first statement of `scanFlat` (scratch copy of the file, restored by copying back and checked with `git diff`), `TestScanFlat` fails with 42 error lines (every whole-recording row of both thresholds). The mutation of 06-REVIEW-GAPS (the suite getting greener when the honesty rule is removed) is therefore caught without a fit. A second mutation, for G-IN-02 (the `start_latency.k` case deleted in `LoadTolerance`), fails all five rows of `TestLoadTolerance` (it failed three before).

## Deviations from Plan

### Maintainer-accepted scope widening

**1. [F-02, accepted 2026-11-15] The move rule covers `start.duty` as well as `stop.duty`.**
- 07-FINDINGS.md "Inputs from 07-08 findings" and the maintainer's "Accept" at the 07-08 checkpoint widen G-IN-01 from the stop duty to both thresholds, because both go through `scanFlat`.
- **What was done:** `thresholdProfile` serves both (`threshold{path, idx}`); `Run` profiles the start duty too (neighbours: the adjacent ramp_up candidates at or above the stop duty); `scanFlat` signals the move for either path; `TestScanFlat` has the same 11 rows for both; `TestStopProfileMinima`, `TestThresholdProfilePrefersTheBetterNeighbour` and `TestFitMovesAThresholdTheWholeRecordingRejects` run for both; `TestRealStartDuty` reads the start candidates from the real recording.
- **Consequence for the synthetic start duty:** its flatness is now judged on the whole-recording profile instead of the grid scan; all 40 fits give gaps of 434 to 2002, so no start duty changed.

### Auto-fixed Issues

**2. [Rule 1 - Bug] A ramp-step candidate was compared with the applied duty on the wrong side (the 11-bit caveat of 07-FINDINGS)**
- **Found during:** Task 1, reading the real fit's rounds. The plan's 0.09 ramp_up step is applied as 0.08989; a start of 0.09 does not start the replayed fan there (the model starts at `duty >= StartDuty`), so no start candidate could land on the 0.09 step and 0.07 / 0.08 tied (both start the replay at the 0.08 step).
- **Fix:** `rampDuties` returns min(plan duty, lowest applied duty of the steps at that duty). A simulated board applies the plan duty exactly, so every Phase 6 recording keeps its plan duties (`TestRampDutiesAreApplied`). This is the fix 07-FINDINGS asks for ("must land on the right side"), made where the candidates are made. **Files:** `curves.go`. **Commit:** `7d9398c`.

**3. [Rule 1 - Bug] The two figures printed for one neighbour (reason 2.2e+03, `identifiability` 1126.2)**
- **Found during:** Task 1. The finding's reason is the first round's text (the fit's own optimum) and `Identifiability` was the last round's entry (at the stand-ins). A reason and its deltas came from different points.
- **Fix:** `unobsIds` keeps the entry whose reason a finding carries; the final entry of an unobservable path is that one. Gaps and the move are judged at round 0. After the fix the real stop reads "moving it to 0.05 or 0.08 changes the fit objective by 1.16e+03 and 0" beside `delta_lo` +1157.2 / `delta_hi` 0. A first version that replaced every entry by round 0's broke `TestFitFlatParameterIsUnobservable` (a value flat at round 0 and measured after the stand-ins), which is why it is per finding. **Files:** `fit.go`. **Commit:** `7d9398c`.

**4. [Rule 3 - Blocking] `report` could not map a missing tach table to `invalid_argument`**
- **Found during:** Task 3. `report.RenderWithVerdict`'s own check returned a plain error, not `compare.ErrNoTach`; with G-IN-03's mapping (everything else internal) a fan without a [tach] table would have become `internal`.
- **Fix:** `noTachError` in `report.go` (same message, `Is(compare.ErrNoTach)`). **Files:** `internal/analyze/report/report.go` (not in the plan's list). **Commit:** `66dea1a`.

### Additions the plan did not list

- An unexported `Options.afterStage6` hook and the unexported `Result` fields `startGap`, `fittedStop`, `fittedStart` (test hooks, never in the fit's JSON), next to the existing `stopGap`; `Ident` gets unexported `move`/`moveTo`.
- A `threshold_moved` warning (code in `Result.Warnings`, free text) when a move is applied, so the move is visible in `fit`'s JSON; the plan said "says so in its reason", which for a value that is measured after the move has no unobservable finding to live in.
- A package-level `renderReport` (= `report.RenderWithVerdict`) in `analyze_report.go` as the injection point for the render-failure test.
- Plan files outside its `files_modified`: `curves.go`, `identify.go`, `report.go`, `07-FINDINGS.md`, `deferred-items.md`.

### Interpretations

- "the same two-parameter Nelder-Mead ... minimum over the starts {stage-6 optimum, the neighbour's own optimum}": each candidate (the chosen one too) starts from {x, its own stage-6 optimum} (deduplicated); the start duty has no stage-6 optima and starts from x only.
- The chosen duty's value is min(its value at x, its profile), as in the planning notes.
- A move is judged at round 0 of stage 8 only; later rounds are at the stand-ins, where the noise variance is larger and the objective is not the fit's.

## Interaction with the accepted 07-FINDINGS dispositions

- **F-02 (this plan):** the rule defect is fixed and pinned; the real thresholds are still unobservable for the reason in the section above (the probe cannot pass the other threshold while the fit has start == stop). Not a defect of this plan's rule, but F-02 is not visibly "resolved" on the real fan: the written file still carries the stand-ins 0.05 / 0.10 (of the wrong fan, F-03). See Follow-ups.
- **F-04 (decimal phase 7.1):** the start threshold the fit prefers (0.08, one step below the observed start) is the model-form compromise of F-04; it is why a move rule cannot make the real start correct. The pinned gap (+61.8) will change when F-04's model iteration changes the spin-up.
- **F-03 (Phase 8):** untouched. The base is still the plain P12; its stand-ins are what the unobservable thresholds receive.
- **F-01 (gap plan), F-06, F-08, F-09 (Phase 8), F-05:** not touched. `compare.startDuty` and the verdict are unchanged; `TestRealRecordings` (fit, verify in-sample and hold-out, report on the real recordings) passes unchanged in `make check`.
- **F-07 (07-09):** not related.

## Follow-ups (for the maintainer, not done here)

- **Real thresholds stay stand-ins.** Options: (a) let `Identify` probe a duty threshold past the other one by moving both (a joint probe), so start == stop does not make both flat; (b) let F-04's model iteration remove the reason start sits on stop; (c) accept stand-ins until Phase 8. I recommend (b) with (a) as a small gap item if 7.1 is late. Recorded in `deferred-items.md`.
- **No other open item from this plan.**

## Requirements

- **ANLZ-07 stays open:** also declared by 07-03 and 07-12 (07-12 not done). This plan delivers the fit-rule part (D-12, G-WR-01/02, G-IN-01) and closes the Phase 6 gap review: G-WR-01, G-WR-02, G-IN-01 (here), G-IN-02, G-IN-03, G-IN-04 (here), G-WR-03 (07-03). All seven findings of 06-REVIEW-GAPS.md are closed; `06-REVIEW-GAPS.md` and the Phase 6 `deferred-items.md` are not edited.

## Authentication gates

None. The bench was not used: no board address, key, SSID or MAC was read or written; nothing was flashed.

## Known Stubs

None.

## Threat Flags

None beyond the register: T-07-31 mitigated (both candidates at their minima, `TestScanFlat`, the gap assertion in `TestRecoveryThresholds`, the mutation proof); T-07-SC mitigated (`git diff --exit-code go.mod go.sum` clean).

## Issues Encountered

- `make check` passed on the first run (exit 0); none of the known engine or supervisor flakes appeared.
- A first full run of the fit package (before the reason/entry fix) failed `TestFitFlatParameterIsUnobservable` ("start.duty is flat and measured"): see deviation 3. A first `TestThresholdProfilePrefersTheBetterNeighbour` put the stop at `0.01 + 0.05 = 0.060000000000000005`, which is not a candidate (a test bug, the candidate is now taken from `rampDuties`). A first `TestFitMoves...` asserted `measured` after the move and found `unobservable` (gap 13.5 on that perturbed run, below the bar): the test now compares with the unperturbed fit instead.
- No process is left running; no worktree was used.

## Self-Check

## Self-Check: PASSED

Found: `internal/analyze/fit/stopprofile_test.go`, `func (pr *problem) thresholdProfile` and `func scanFlat(` in `internal/analyze/fit/fit.go`, `noTachError` in `internal/analyze/report/report.go`, `measure.IsPlanFile(` in `internal/cli/analyze.go`, `renderReport` in `internal/cli/analyze_report.go`, the section "After 07-11" in 07-FINDINGS.md; commits `7d9398c`, `456d7de`, `66dea1a`; `go.mod` and `go.sum` unchanged.
