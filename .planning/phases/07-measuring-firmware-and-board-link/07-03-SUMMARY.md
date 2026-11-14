---
phase: 07-measuring-firmware-and-board-link
plan: 03
subsystem: analyze-measure-seam
tags: [golang, board-seam, fused-segment, duty-quantiser, g-wr-03, recording-spans]
status: complete

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "measure.Run / FakeBoard / recording.Span chain, the report golden, the recovery bands and the G-WR-03 finding (06-REVIEW-GAPS.md)"
provides:
  - "measure.Board{Segment(ctx, SegmentSpec, next *SegmentSpec) (Effect, []Sample, error); Info()}: one fused call per plan segment with one-segment lookahead (D-13); SetDuty and Hold are removed"
  - "measure.Run writes Cmd{T: eff.T, Duty: eff.Applied}, the duty the board reports, then the segment's samples"
  - "FakeBoard.SetDutyBits(0 | 8..16): optional PWM-resolution quantiser (float32 product, round half away from zero, clamp), default 0 = byte-identical Phase 6 output"
  - "recording.Span.Duty = plan duty, Span.CmdDuty = applied duty on the cmd line (G-WR-03 fixed, D-12); Script keeps the applied duty"
  - "sil fan-analyze simulate --duty-bits N and result field duty_bits"
affects: [07-05, 07-08, 07-12]

actuals:
  tokens: 7800
  tasks: 3
  commits: 5

plan_head_before: 2b17c25187d5ee851ed8fd06cf81de2eb3d06575
plan_head_after: b05328e2522c3dc76456b55331d1f70a18171b33

tech-stack:
  added: []
  patterns:
    - "A board owns dwell timing: one Segment call returns when the dwell has elapsed on the device, and the next segment rides along as lookahead so the switch can be armed on device time"
    - "Plan duty names and classifies, applied duty drives the model: Span.Duty vs Span.CmdDuty"
    - "A quantiser option on the fake board (not the default) keeps every Phase 6 artifact byte-identical while a quantised leg exercises what a real 11-bit board writes"

key-files:
  created:
    - internal/analyze/compare/quantised_test.go
  modified:
    - internal/analyze/measure/measure.go
    - internal/analyze/measure/fakeboard.go
    - internal/analyze/measure/measure_test.go
    - internal/analyze/recording/recording.go
    - internal/analyze/recording/recording_test.go
    - internal/cli/analyze.go
    - internal/cli/analyze_test.go

key-decisions:
  - "Board seam is Segment(seg, next) plus Info; no second primitive set is kept beside it (D-13 as amended 2026-11-14: step-to-X and hold, ramps walked by the host as 1 % stairs)"
  - "FakeBoard carries an unexported copy of the meterline.Quantise rule with a comment naming it; 07-05 replaces the copy with the meterline call; values are pinned on both sides (0.5 -> 1024/2047, 0.35 -> 716/2047)"
  - "Span.Duty is the plan segment duty; the new Span.CmdDuty is the cmd line's duty; consumers of Span.Duty (compare, fit, report) needed no edit"
  - "--duty-bits is a CLI option defaulting to 0, so TestFanAnalyzeTracer's 12153 lines and the report golden are unchanged"

patterns-established:
  - "Test the seam with a scriptBoard that reports an applied duty different from the plan duty, so a runner that echoes the plan duty fails"
  - "Regression-check a fix test by temporarily reverting the fix and confirming the test fails"

requirements-completed: [MEAS-03, MEAS-06, ANLZ-07]

coverage:
  - id: D1
    description: "The Board seam is exactly Segment and Info; Run passes the next plan segment as lookahead (nil for the last), writes the cmd line with the device time and the applied duty the board reports, and still validates the plan and sample period before the first byte and the first Segment call"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "internal/analyze/measure/measure_test.go#TestBoardSeamMethods,TestRunUsesOnlyTheBoardInterface,TestRunnerNamesNoBoardImplementation"
        status: pass
    human_judgment: false
  - id: D2
    description: "simulate --duty-bits 11 writes cmd duties that are k/2047 and drives the plant with them; --duty-bits 0 (default) writes the plan duty exactly and every Phase 6 artifact is unchanged; 7, 17 and -1 are invalid_argument with detail duty_bits and write nothing"
    requirement: ANLZ-07
    verification:
      - kind: unit
        ref: "internal/cli/analyze_test.go#TestFanAnalyzeQuantised,TestFanAnalyzeTracer; internal/analyze/measure/measure_test.go#TestFakeBoardSegment"
        status: pass
      - kind: command
        ref: "make check (3 m 17 s) with git diff --exit-code go.mod go.sum internal/analyze/report/testdata/report.golden.html"
        status: pass
    human_judgment: false
  - id: D3
    description: "G-WR-03: verify of an 11-bit recording gives the same metric names in the same order as the exact one, start_latency included; a rest cmd duty of 0.004 before the start segment still scores start_latency; no metric name has more than three decimals"
    requirement: MEAS-06
    verification:
      - kind: unit
        ref: "internal/analyze/compare/quantised_test.go#TestQuantisedCmdDuty; internal/analyze/recording/recording_test.go#TestSpansPlanDuty"
        status: pass
    human_judgment: false
  - id: D4
    description: "A real 11-bit board records the same plan-named metric set (the seam is proven against the fake board only)"
    requirement: MEAS-03
    verification:
      - kind: other
        ref: "07-05 NativeBoard and 07-08 first real recording"
        status: unknown
    human_judgment: true
    rationale: "No hardware in this plan; the plan assigns the NativeBoard to 07-05 and the first real recording to 07-08"
---

# Phase 7 Plan 3: Board Seam, Duty Quantiser and G-WR-03 Summary

**The measure.Board seam is now one fused `Segment(seg, next)` call plus `Info` (D-13), FakeBoard can apply duties like an N-bit PWM (`simulate --duty-bits 11`, D-17), and recording.Span carries the plan duty for names and the applied duty separately, so verify names a quantised recording on the plan grid (G-WR-03, D-12).**

## Performance

- **Duration:** about 25 min (wall clock not recorded at start; estimated from commit times). `make check` wall time: **3 m 17 s** (fit 192 s and cli 188 s run in parallel and dominate), for later plans to compare.
- **Tasks:** 3 (tracer, TDD auto, auto)
- **Commits:** 5 measured in the ledger range, of which 3 are this plan's (see Issues Encountered)
- **Files:** 1 created, 7 modified

## Accomplishments

- `measure.go`: `SegmentSpec{Index, Duty, Dwell}`, `Effect{T, Applied}` and a `Board` of exactly `Segment` and `Info`. `Run` builds the specs once, passes `&specs[i+1]` (nil for the last) as lookahead, writes `Cmd{Seg: i, T: eff.T, Duty: eff.Applied}` and then the samples. Validation before the first byte, the `segment %d:` wrapping and the Summary are unchanged. The package doc says Phase 7's run swaps only the Board.
- `fakeboard.go`: `Segment` is the old SetDuty then Hold with `Applied` set to the quantised duty when `SetDutyBits` asked for it; `SetDutyBits` accepts 0 or 8..16. The quantiser is an unexported copy of the `meterline.Quantise` rule (float32 product, round half away from zero, clamp; negative and NaN give 0) with a comment naming it for 07-05 to replace.
- `recording.go`: `Span.Duty` is the plan duty, new `Span.CmdDuty` is the cmd line's duty; `Script` still uses the cmd duty, so the model replays what was applied. No consumer of `Span.Duty` in compare, fit or report needed an edit; the only other read of a cmd (`excludeAfterSteps`) uses time, not duty.
- `analyze.go`: `--duty-bits` flag (default 0) calls `SetDutyBits` before `measure.Run`; a bad value is `invalid_argument` with detail `duty_bits` and nothing is written; the result has `duty_bits`.
- Tests: `TestFanAnalyzeQuantised`, `TestBoardSeamMethods`, `TestFakeBoardSegment`, `TestSpansPlanDuty`, `TestQuantisedCmdDuty` (new file `compare/quantised_test.go`) plus the rewritten `TestRunUsesOnlyTheBoardInterface`. Mutation check: with `Span.Duty` set back to the cmd duty, `TestSpansPlanDuty` and `TestQuantisedCmdDuty` (three subtests) fail; with the fix they pass.
- Task 3: `make check` passes (fmt, vet, race tests of every package, C++ tests) and `git diff --exit-code go.mod go.sum internal/analyze/report/testdata/report.golden.html` is clean. The fit recovery bands, the report golden and the tracer's 12153 lines needed no change, so no golden was regenerated.

## Task Commits

1. **Task 1 RED: failing test for the quantised simulate path** - `1a159f7` (test)
2. **Task 1 GREEN (tracer): Segment seam, quantiser, plan-duty spans, `--duty-bits`** - `e37f416` (feat)
3. **Task 2: seam, quantiser and plan-duty span tests** - `b05328e` (test)
4. **Task 3: no code change, `make check` green** - no commit (nothing to commit; the plan's "Committed" has no content because the golden and recovery artifacts came back byte-identical)

Tracer gate: the tracer `<verify>` is automated-only and `human_verify_mode` is `end-of-phase`, so it was re-run end to end before expanding (`TestFanAnalyzeQuantised`, `TestFanAnalyzeTracer`, `TestFanAnalyzeChain`, `TestRun*` under `-race`: all pass).

## TDD evidence

RED (`1a159f7`): `TestFanAnalyzeQuantised` failed on assertions for the planned behaviour (`unknown flag --duty-bits`, missing `duty_bits` detail), not on the build. I did not run `gsd_run check tdd-red-evidence` on it (no record file was produced); the failure output above is the evidence. GREEN (`e37f416`) passes it. Task 2 is the plan's characterization pass: its tests go green at once against the Task 1 implementation, which I verified are real by the revert-the-fix check above. No REFACTOR commit.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] `--duty-bits -1` parsed as a flag by kong**
- **Found during:** Task 1 (GREEN)
- **Issue:** my RED test passed `-1` as a separate argument, which kong reads as an unknown flag, so the detail assertion failed for a reason unrelated to the product.
- **Fix:** the test passes `--duty-bits=-1`. No production change.
- **Files modified:** internal/cli/analyze_test.go
- **Commit:** e37f416

**2. [Rule 1 - Bug] NaN duty through the quantiser**
- **Found during:** Task 1
- **Issue:** the first draft clamped with `math.Max`/`math.Min`, which propagates NaN, unlike `meterline.Quantise` (NaN gives 0).
- **Fix:** the copy now returns 0 for `!(p > 0)` before rounding, matching the shared rule.
- **Files modified:** internal/analyze/measure/fakeboard.go
- **Commit:** e37f416

### Other differences from the plan text (no behaviour risk)

- `TestFakeBoardRefuses` called `FakeBoard.Hold` directly; it now calls `Segment` with a bad dwell and a cancelled context (same two checks). Test file only.
- The `scriptBoard` applies 0.999 for a plan duty of 1, as the plan's behaviour block asks, and the expected cmd line carries 0.999.
- Task 2 needed no re-opening of production files: the tests it adds exposed no gap.

**Total deviations:** 2 auto-fixed (both bug, one in a test argument, one in a first draft). **Impact:** none on the plan's contracts.

## Known Stubs

None.

## Issues Encountered

- The `commits: 5` in the frontmatter is the measured count of `plan_head_before..HEAD` (#3968). Only three are this plan's (`1a159f7`, `e37f416`, `b05328e`); the other two (`c001f10`, `39c1c83`) are 07-02 fix and summary commits that landed on the same branch while this plan ran. Files of 07-02 (`internal/apiclient/apitest/server.go`, `conn_test.go`) showed as modified in my working tree during the run and were never staged by this plan.
- `make test-pkg` for `./internal/cli/` takes about 70 s and the full `make check` 3 m 17 s, longer than the default tool timeout, so both were run in the background.

## Next Phase Readiness

Ready for 07-04 and 07-05: a NativeBoard implements `Segment` and `Info` against the same runner and swaps `quantiseDuty` for `meterline.Quantise`. 07-12 can add a quantised fake-board recovery leg using `SetDutyBits(11)`.

## Self-Check: PASSED

- Created and modified files exist (`internal/analyze/compare/quantised_test.go`, `measure.go`, `fakeboard.go`, `recording.go`, `analyze.go`).
- Commits `1a159f7`, `e37f416`, `b05328e` exist on `claude/main`.
- Acceptance criteria re-run: Board declares exactly Segment and Info (`TestBoardSeamMethods`); `func (b *FakeBoard) Segment(` and `SetDutyBits(` present; recording.go has `Duty: seg.Duty` and `CmdDuty: c.Duty` and `Script` uses `c.Duty`; the five named tests and `TestRunnerNamesNoBoardImplementation` pass under `-race`; `make check` passes; golden, go.mod and go.sum unchanged.
