---
phase: 06-fan-analyze-offline-core
plan: 11
subsystem: analysis
tags: [go, compare, verify, report, gap-closure, wr-03, wr-04, w1, anlz-05, anlz-06]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-05 compare.Verify and LoadTolerance, 06-07 report.RenderWithVerdict and the golden, 06-10 whole-recording stop profile"
provides:
  - "compare.ErrNoTach and compare.ErrNothingToScore: Verify's two refusals are exported sentinels, found by errors.Is through the report's %w wrapping"
  - "sil fan-analyze verify and report: a recording (or hold-out) with no segment verify can score is recording_invalid, exit 2, detail file = that recording, line 0; a fan without [tach] stays invalid_argument naming the fan; an unknown verify error is internal"
  - "start_latency is scored with k 0 and repeatability 0, so its limit is floor_s exactly; LoadTolerance refuses start_latency.k other than 0"
  - "report unobservable row: the fit-marked sentence for a value the kept-value probe finds bracketed; the probe's two deltas are no longer quoted"
  - "report golden regenerated for exactly one cell (start_latency repeatability 0.410 -> 0.000)"
affects: [06-12, 07-fan-analyze-run, 08-hil-calibration]

actuals:
  tokens: 21000
  tasks: 3
  commits: 8
plan_head_before: dab40cba49e82d92efd9880e3193be0d8e3fa3b0
plan_head_after: c20ca78c8f60d1687ac9d569bf747afbf35e6f77
commits: 8

tech-stack:
  added: []
  patterns:
    - "an input-specific refusal is an exported sentinel; the CLI maps it with errors.Is so the error names the file at fault (recording vs fan)"
    - "a metric with no measured repeatability is scored with repeatability 0 and its floor alone (duty metrics, now start_latency), never with another quantity's noise class"

key-files:
  created: []
  modified:
    - internal/analyze/compare/compare.go
    - internal/analyze/compare/compare_test.go
    - internal/analyze/compare/metrics.go
    - internal/analyze/compare/tolerance.go
    - internal/analyze/compare/tolerance_test.go
    - internal/cli/analyze.go
    - internal/cli/analyze_verify_test.go
    - internal/analyze/report/report.go
    - internal/analyze/report/report_test.go
    - internal/analyze/report/testdata/report.golden.html
    - internal/cli/analyze_report.go
    - internal/cli/analyze_report_test.go
    - README.md

key-decisions:
  - "start_latency is scored with k = 0 and repeatability = 0 in Verify itself, so an in-code Tolerance with StartLatency.K = 3 still gets limit = floor_s and the verdict reports K 0 (what was applied); LoadTolerance additionally refuses a file k other than 0 (assumption A-WR03, reversible: allowing a k later accepts every file accepted now)"
  - "ErrNothingToScore becomes recording_invalid with a *recording.Error (File = the recording, Line 0) through the existing recordingError, so no new error code is added and the apperr registry test is unchanged"
  - "The report maps only ErrNothingToScore to the hold-out; every other RenderWithVerdict error keeps invalid_argument naming the fan, because only the hold-out goes through Verify (D-18)"

patterns-established:
  - "Tracer first: one path (verify on a rest-only recording) proved end to end, RED then GREEN, before the tolerance and report tasks"

requirements-completed: [ANLZ-05, ANLZ-06]

coverage:
  - id: D1
    description: "Verify returns ErrNoTach for a fan without [tach] and ErrNothingToScore for a recording with nothing to score; both survive %w wrapping"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "internal/analyze/compare/compare_test.go#TestVerifySentinels"
        status: pass
    human_judgment: false
  - id: D2
    description: "verify of a one-0.5 s-rest recording exits 2 with recording_invalid, detail file = the recording and line 0; stderr names the file"
    requirement: ANLZ-05
    verification:
      - kind: integration
        ref: "internal/cli/analyze_verify_test.go#TestFanAnalyzeVerify/a_recording_with_no_segment_verify_can_score_is_recording_invalid"
        status: pass
    human_judgment: false
  - id: D3
    description: "start_latency carries repeatability 0 and limit == floor_s on a hold-out whose t90 repeatability is above 0, also with an in-code K of 3"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "internal/analyze/compare/tolerance_test.go#TestStartLatencyFloorOnly"
        status: pass
    human_judgment: false
  - id: D4
    description: "LoadTolerance refuses start_latency.k = 0.001, 3, 100, 101 and -1 naming start_latency.k and floor_s; k = 0 loads; a missing k is still a missing required key; DefaultTolerance unchanged"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "internal/analyze/compare/tolerance_test.go#TestLoadTolerance"
        status: pass
    human_judgment: false
  - id: D5
    description: "The golden differs from its predecessor by one line, the start_latency row, in its repeatability cell only"
    requirement: ANLZ-05
    verification:
      - kind: command
        ref: "git diff --numstat adeac08^..adeac08 -- internal/analyze/report/testdata/report.golden.html prints 1 1; TestReportGolden passes without -update"
        status: pass
    human_judgment: false
  - id: D6
    description: "The unobservable row of a value the fit marked but a probe finds bracketed starts with the fit-marked sentence and holds neither the probe's deltas nor 'does not pin'"
    requirement: ANLZ-06
    verification:
      - kind: unit
        ref: "internal/analyze/report/report_test.go#TestReportUnobservableList (a value the fit marked unobservable but a probe finds bracketed says the fit decided; a flat parameter shows why)"
        status: pass
    human_judgment: false
  - id: D7
    description: "report with a hold-out that has nothing to score exits 2 recording_invalid naming the hold-out and writes no --out file"
    requirement: ANLZ-06
    verification:
      - kind: integration
        ref: "internal/cli/analyze_report_test.go#TestFanAnalyzeReport/a_hold-out_recording_with_no_segment_verify_can_score_is_recording_invalid_and_names_it"
        status: pass
      - kind: integration
        ref: "go test -tags sil_ui -count=1 -run Report ./uitest/ (offline Chrome)"
        status: pass
    human_judgment: false

duration: about 35 min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 11: Verdict attribution, floor-only start_latency, honest unobservable text Summary

**compare.Verify's two refusals are exported sentinels mapped to recording_invalid vs invalid_argument, start_latency is judged against floor_s alone (repeatability 0, file k must be 0), and the report states "the fit marked X unobservable" instead of quoting a probe's deltas.**

## Performance

- **Completed:** 2026-11-13
- **Tasks:** 3 (one tracer, two auto, all TDD)
- **Files modified:** 13

## Accomplishments
- WR-04: `compare.ErrNoTach` and `compare.ErrNothingToScore` replace two anonymous errors. `VerifyCmd.Run` maps them with `errors.Is`: nothing to score is `recording_invalid` (exit 2, detail `file` = the recording, `line` 0), a missing `[tach]` stays `invalid_argument` with detail `fan`, anything else is `internal`. `ReportCmd.Run` maps `ErrNothingToScore` (found through `RenderWithVerdict`'s `%w`) to `recording_invalid` naming the hold-out, with no `--out` file written. No new error code; the apperr registry test passes.
- WR-03: `start_latency` is scored with k 0 and repeatability 0 (the repeat block holds no start from rest, so there is nothing to pool; the t90 class was the noise of another quantity). Its limit is `floor_s` exactly, also on a hold-out whose t90 repeatability is 0.85 and also for an in-code `StartLatency.K = 3`. `LoadTolerance` still requires the key but refuses anything other than 0 with a message naming `start_latency.k` and `floor_s`.
- W1 text: in `unobservableRows`, a value the fit marked unobservable that `fit.Identify` finds bracketed now reads "the fit marked X unobservable, so the file keeps the base or template value; a probe of this value alone does not show why ...". The old sentence with the probe's two deltas is gone (`grep -c 'moving that value alone'` is 0).
- Golden regenerated deliberately and once (`adeac08`): one line changed, the `start_latency` row's repeatability cell `0.410` to `0.000`. tracerLines (12153) is not affected; `DefaultTolerance` unchanged.

## Task Commits

1. **Task 1 (tracer): nothing to score is recording_invalid through verify** - `1dad19d` (test, RED), `89ad2f3` (fix, GREEN)
2. **Task 2: start_latency floor-only** - `27a9606` (test, RED), `d448735` (fix, GREEN), `adeac08` (golden, one cell), `a8d76d1` (docs: README row)
3. **Task 3: fit-marked sentence and the report hold-out mapping** - `29e2518` (test, RED), `c20ca78` (fix, GREEN)

**Plan metadata:** committed separately as `docs(06-11)` after this file.

## Files Created/Modified
- `internal/analyze/compare/compare.go` - sentinels; `LatencyTol` doc says floor-only
- `internal/analyze/compare/metrics.go` - `latency()` scores with k 0 and repeatability 0
- `internal/analyze/compare/tolerance.go` - refusal of `start_latency.k` other than 0; doc comment
- `internal/cli/analyze.go`, `internal/cli/analyze_report.go` - `errors.Is` mapping of the sentinels
- `internal/analyze/report/report.go` - the fit-marked sentence; doc comment
- `internal/analyze/report/testdata/report.golden.html` - one cell
- Tests: `TestVerifySentinels`, `TestStartLatencyFloorOnly`, `TestLoadTolerance` rows, the verify and report CLI subtests, the report fit-marked subtest and the adjusted "a flat parameter shows why"
- `README.md` - the `start_latency` row says its limit is `floor_s` alone

## Decisions Made
- See key-decisions. The one that goes beyond the plan text: Verify scores start_latency with k 0 itself (not only repeatability 0), so a verdict never reports a K that was not applied.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical functionality] README still described every limit as max(floor, k x repeatability)**
- **Found during:** Task 2
- **Issue:** the user-facing metric table gave no hint that start_latency's limit is floor-only or that `start_latency.k` must be 0 in a tolerance file; a maintainer writing a Phase 8 file would meet the refusal without warning.
- **Fix:** one clause added to the `start_latency` row.
- **Files modified:** README.md (not in the plan's files_modified list)
- **Commit:** `a8d76d1`

**Total deviations:** 1 auto-fixed (1 doc accuracy). **Impact:** none on code or pinned artifacts.

## Issues Encountered
None. The hand-marked stop.duty in the report test reproduces the seed 28 shape (a value the fit marked unobservable but whose probe is bracketed, deltas 225 and 595) without needing the fit to produce it.

## Known Stubs
None.

## Threat Flags
None. T-06-26 (start_latency limit from another quantity's noise), T-06-27 (error attribution) and T-06-28 (report text) are mitigated as planned; T-06-SC: `go.mod` and `go.sum` unchanged.

## Next Phase Readiness
Ready for 06-12. The assumption EDGE-ANLZ-06-unclassified stays flagged for the verifier: this plan authored only the two report edges it touches (the bracketed fit-marked row, the one-cell golden). A real start_latency repeatability needs a repeated from-rest start in the repeat block, a plan change (it would move tracerLines, the plan length and the golden) left to a maintainer choice for Phase 8.

## Self-Check: PASSED

- FOUND: all 13 modified files on disk (tests ran against them)
- FOUND commits: 1dad19d, 89ad2f3, 27a9606, d448735, adeac08, a8d76d1, 29e2518, c20ca78
- `git rev-list --count dab40cb..HEAD` = 8 at SUMMARY time
- Plan verification: `go test -count=1 ./internal/analyze/... ./internal/cli/` green, `make vet` clean, `go test -tags sil_ui -count=1 -run Report ./uitest/` green, race runs of the task verify commands green
- Golden commit `adeac08` changes 1 line (numstat `1 1`), the start_latency row

---
*Phase: 06-fan-analyze-offline-core*
*Completed: 2026-11-13*
