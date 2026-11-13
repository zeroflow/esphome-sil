---
phase: 06-fan-analyze-offline-core
plan: 09
subsystem: analysis
tags: [go, ndjson, recording, reader, gap-closure, cr-01, wr-02]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-02 recording.Read / ReadFile, *recording.Error, recordingError mapping to recording_invalid exit 2"
provides:
  - "a recording whose line 1 has no kind ({}, null, {\"rec_schema\":1}, {\"k\":null,...}) is a located *recording.Error at line 1, recording_invalid exit 2 through verify, fit and report, never a panic (CR-01, SC1)"
  - "cmdDutyTol (0.005): a cmd line whose duty differs from its plan segment's by more than the tolerance is a located refusal (WR-02)"
affects: [06-10, 06-11, 06-12, 07-fan-analyze-run]

actuals:
  tokens: 3169
  tasks: 3
  commits: 5
plan_head_before: 9df2902fc0dbbd01b734f3afb71dce9e042ec4de
plan_head_after: 5b68d9f2ad8db2a5c1aab5aba5c6ca20491fe0b0
commits: 5

tech-stack:
  added: []
  patterns:
    - "line 1 and the body path share one message for one problem: line has no \"k\""
    - "cmd line checks run in a fixed order: count, seg order, 0..1 range, then agreement with the plan segment, then time"

key-files:
  created: []
  modified:
    - internal/analyze/recording/recording.go
    - internal/analyze/recording/recording_test.go
    - internal/cli/analyze_record_test.go

key-decisions:
  - "cmdDutyTol = 0.005 with a 1e-9 float tolerance: half the 0.01 ramp step of the built-in plans, wider than a 10-bit PWM's 1/1024; loosening later accepts every file accepted now"
  - "the range check stays before the plan comparison so 1.5 and -0.1 keep their range message"
  - "the optional dwell-spacing warning of WR-02 is not added (outside the gap scope; 06-12 records it)"

patterns-established:
  - "TDD gap closure: RED test commit, then fix commit; the tracer proves one path end to end before the expansion rows"

requirements-completed: [ANLZ-02]

coverage:
  - id: D1
    description: "A recording whose first line has no k is refused by recording.Read and ReadFile with a *Error at line 1 saying the line has no \"k\"; no panic, for {}, null, {\"rec_schema\":1} and {\"k\":null,\"rec_schema\":1}"
    requirement: ANLZ-02
    verification:
      - kind: unit
        ref: "internal/analyze/recording/recording_test.go#TestReadRefuses (line 1 is ... rows) and TestReadFileKindlessHeader"
        status: pass
    human_judgment: false
  - id: D2
    description: "sil fan-analyze verify, fit and report (as --fit and as --holdout) exit 2 with one JSON value, recording_invalid, detail file and line 1, a <path>:1: stderr line, no panic text, and no --out file"
    requirement: ANLZ-02
    verification:
      - kind: integration
        ref: "internal/cli/analyze_record_test.go#TestFanAnalyzeRecordingRefused (first line without k subtests)"
        status: pass
    human_judgment: false
  - id: D3
    description: "A cmd line whose duty differs from its plan segment's by more than cmdDutyTol is a located recording_invalid; exactly 0.005 is accepted; every FakeBoard recording reads back"
    requirement: ANLZ-02
    verification:
      - kind: unit
        ref: "internal/analyze/recording/recording_test.go#TestReadCmdDutyMatchesPlan and TestReadRefuses/cmd_duty_differs_from_the_plan"
        status: pass
      - kind: integration
        ref: "internal/cli/analyze_record_test.go#TestFanAnalyzeRecordingRefused/a_cmd_duty_off_its_plan; go test ./internal/analyze/... ./internal/cli/"
        status: pass
    human_judgment: false

duration: 4min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 09: Kind-less first line and cmd-duty-versus-plan refusals Summary

**The recording reader now refuses a first line without "k" with a located recording_invalid (exit 2) instead of a nil-pointer panic, and refuses any cmd line whose duty disagrees with its plan segment by more than 0.005.**

## Performance

- **Duration:** 4 min
- **Started:** 2026-11-13T21:33:32Z
- **Completed:** 2026-11-13T21:37:30Z
- **Tasks:** 3
- **Files modified:** 3

## Accomplishments
- CR-01 closed: `addHeader` checks the probe's K for nil before dereferencing it, with the same wording as the body path (`line has no "k"`). Read wraps it into `*Error{Line: 1}`, and the CLI mapping needed no change. A scratch build of `sil fan-analyze verify` on `{}`, `null` and `{"rec_schema":1}` each printed one `recording_invalid` JSON object, exit 2, no panic.
- WR-02 closed: `cmdDutyTol` (0.005, plus 1e-9) is compared in `addCmd` after the seg-order and 0..1 range checks, so the range rows keep their message. Boundary rows: 0.995 against 1 and 0.005 against 0 read back; 0.9949 and 0.0051 are refused at their cmd line.
- CLI proof: verify with three spellings, fit (no --out written), report as --fit and as --holdout (no --out written), and a cmd duty off its plan through verify; each asserts exit 2, one JSON value, code, detail file and line, the stderr `<path>:<line>:` prefix and no `panic:` or `goroutine ` text.
- `go test -count=1 ./internal/analyze/... ./internal/cli/` is green, so tracerLines (12153) and the report golden are untouched; `go.mod` and `go.sum` unchanged; `make vet` clean.

## Task Commits

1. **Task 1: tracer, first line without k through verify** - `0ef0f3c` (test, RED, panic observed), `6eee951` (fix, GREEN)
2. **Task 2: every kind-less spelling through verify, fit and report** - `e35bef9` (test; passed on the Task 1 code, no production change needed)
3. **Task 3: cmd duty must agree with the plan segment** - `4f66f36` (test, RED: 4 failing rows), `5b68d9f` (feat, GREEN)

**Plan metadata:** committed separately as `docs(06-09)` after this file.

## Files Created/Modified
- `internal/analyze/recording/recording.go` - nil check on `pr.K` in `addHeader`; `cmdDutyTol` and the cmd-duty-versus-plan rule in `addCmd`; doc comments of `addHeader`, `addCmd` and `Read` updated
- `internal/analyze/recording/recording_test.go` - four `line 1 is ...` rows and one `cmd duty differs from the plan` row in TestReadRefuses; `TestReadFileKindlessHeader`; `TestReadCmdDutyMatchesPlan`
- `internal/cli/analyze_record_test.go` - CLI subtests for a kind-less first line (verify x3, fit, report --fit, report --holdout) and a cmd duty off its plan

## Decisions Made
- cmdDutyTol = 0.005 as planned (assumption CMD-DUTY-TOL, resolved): half the ramp step of the built-in plans, wider than 10-bit PWM quantisation. A user plan with steps finer than 0.01 is not told apart at this tolerance; accepted, the rule guards role confusion, not plan resolution.
- The optional dwell-spacing warning from WR-02 is not implemented; 06-12 records it in deferred-items.md.

## Deviations from Plan

None - plan executed exactly as written. Task 2's tests passed on the Task 1 code, so there was no second kind-less path to fix.

## Issues Encountered
None.

## Known Stubs
None.

## Threat Flags
None. T-06-22 (kind-less first line) and T-06-23 (cmd versus plan) are mitigated as planned; T-06-SC: no dependency added.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
Ready for 06-10. The edge assumption EDGE-ANLZ-02-unclassified stays flagged for the verifier: this plan authored only the edges its two fixes touch; the other ANLZ-02 edges remain in 06-02.

## Self-Check: PASSED

- FOUND: internal/analyze/recording/recording.go, recording_test.go, internal/cli/analyze_record_test.go
- FOUND commits: 0ef0f3c, 6eee951, e35bef9, 4f66f36, 5b68d9f
- `git rev-list --count 9df2902..HEAD` = 5 at SUMMARY time (test before fix in both RED/GREEN pairs)

---
*Phase: 06-fan-analyze-offline-core*
*Completed: 2026-11-13*
