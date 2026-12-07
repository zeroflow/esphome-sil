---
phase: 08-arctic-p12-calibration
plan: 08
subsystem: testing
tags: [go, uitest, chrome, fanlib, lifecycle, pytest]

requires:
  - phase: 08-arctic-p12-calibration
    provides: "08-06 will move fanlib.DefaultFan and the library in one commit; this plan removes the tests' literal dependence on the current default"
provides:
  - "Browser tests and the fake bench take the default fan from fanlib.DefaultFan and its max_rpm from fanMax(t, arctic)"
  - "TestResolveFan expects fanlib.DefaultFan and a sorted known list that contains it"
  - "Contract formula comment names the file the contract session really loads"
affects: [08-03 swap dry run, 08-06 default swap]

actuals:
  tokens: 625
  tasks: 2
  commits: 2
plan_head_before: 106937a7cf9de700f2bbf8d46490c3460dcbdea6
plan_head_after: 854c53fe70debce31450249bbe4c017d645fcad7

tech-stack:
  added: []
  patterns:
    - "A test that means 'the library default' reads it from fanlib.DefaultFan / fanMax at test time instead of spelling the id or its max_rpm"

key-files:
  created: []
  modified:
    - uitest/bench_test.go
    - uitest/inputs_test.go
    - uitest/live_test.go
    - uitest/plot_test.go
    - internal/lifecycle/lifecycle_test.go
    - tests/test_contract.py

key-decisions:
  - "Only the default fan's id and its scale maximum became expressions; every other expected number stayed literal (P-13)"
  - "The invalid-id strings of TestResolveFan stay exactly as written, since they test input rejection"
  - "The test_contract.py comment was split over two lines to keep the line short; no Python statement changed"

patterns-established:
  - "Default-fan expectations: fanlib.DefaultFan for the id, fanMax(t, arctic) for the RPM axis maximum"

requirements-completed: [CAL-01]

coverage:
  - id: D1
    description: "The fake bench's ports, the fan select check and the plot scale checks of the browser tests expect the library default through fanlib.DefaultFan and fanMax"
    requirement: CAL-01
    verification:
      - kind: automated_ui
        ref: "make test-ui (TestFixedAxes, TestFanSelect, TestOfflineLoadAndLive, plot gap and tach tests)"
        status: pass
    human_judgment: false
  - id: D2
    description: "TestResolveFan expects fanlib.DefaultFan and a sorted known list of at least two ids that contains it"
    requirement: CAL-01
    verification:
      - kind: unit
        ref: "internal/lifecycle/lifecycle_test.go#TestResolveFan"
        status: pass
    human_judgment: false
  - id: D3
    description: "The contract formula comment names testdata/fans-v0.1.0/arctic-p12-pwm-pst.toml; no Python statement changed"
    requirement: CAL-01
    verification:
      - kind: other
        ref: "git diff of tests/test_contract.py against the plan base shows only comment lines"
        status: pass
    human_judgment: false
  - id: D4
    description: "Each commit is green on the branch with no test skipped; the swap side is checked by 08-03's dry run"
    requirement: CAL-01
    verification:
      - kind: integration
        ref: "GOFLAGS=-p=1 make check and make test-ui on the final state"
        status: pass
    human_judgment: false

duration: 20min
completed: 2026-12-07
status: complete
---

# Phase 8 Plan 08: Default-Fan Test Expectations Summary

**Browser, lifecycle and contract tests now mean "the library default" in code (fanlib.DefaultFan, fanMax), so the 08-06 swap no longer turns them red.**

## Performance

- **Duration:** about 20 min (most of it the two long gates)
- **Started:** 2026-12-07T17:45Z
- **Completed:** 2026-12-07T18:06Z
- **Tasks:** 2
- **Files modified:** 6

## Accomplishments
- The fake bench's two port-status blocks run `fanlib.DefaultFan`; `arctic` in inputs_test.go is `fanlib.DefaultFan` (still a const).
- live_test.go builds its fan-select expression with `fmt.Sprintf` and `%q`; the three port-1 scale checks in plot_test.go expect `fanMax(t, arctic)` instead of 1800, as TestTachFixedAxis already did.
- TestResolveFan compares `resolveFan("")` with `fanlib.DefaultFan` and requires `detail.known` to be sorted, at least two long and to contain the default. The invalid-id list is unchanged.
- The contract formula comment names `testdata/fans-v0.1.0/arctic-p12-pwm-pst.toml`.
- Every edit evaluates to today's default on the branch, so each commit is green; none of the six files names the measured fan's id and no test is skipped.

## Task Commits

1. **Task 1: page tests take the default fan from fanlib.DefaultFan (tracer)** - `f373a18` (test)
2. **Task 2: TestResolveFan expects the library default; contract comment names its v0.1.0 file** - `854c53f` (test)

**Plan metadata:** committed separately (docs: complete plan)

## Files Created/Modified
- `uitest/bench_test.go` - both fake-bench ports run fanlib.DefaultFan
- `uitest/inputs_test.go` - `arctic = fanlib.DefaultFan` with a one-line comment
- `uitest/live_test.go` - fan-select expectation built from fanlib.DefaultFan
- `uitest/plot_test.go` - three port-1 scale checks read fanMax(t, arctic)
- `internal/lifecycle/lifecycle_test.go` - TestResolveFan on fanlib.DefaultFan, sorted and containing known list
- `tests/test_contract.py` - formula comment only

## Decisions Made
None beyond the plan. The only judgement call: the new contract comment is two comment lines instead of one, to keep the line short.

## Verification evidence
- Task 1: `make test-ui` exit 0 (96 PASS, no FAIL, TestFixedAxes PASS), `make vet` exit 0, the negative grep for the plain-P12 id, `=== 1800` and the measured fan's id is clean.
- Task 2: `go test -race -count=1 -v -run '^TestResolveFan$' ./internal/lifecycle/` ran and passed; `GOFLAGS=-p=1 make check` exit 0 and `make test-ui` exit 0 on the final state; none of the six files was modified after the gates' start stamp and all six were clean against HEAD before the Task 2 commit.
- Acceptance checks: both task commits hold exactly their planned files; fans/, internal/fanlib/, e2e/ and uitest/report_test.go are unchanged against the plan base (P-19); no `t.Skip` added (P-20); tests/silbench.py unchanged.
- The swap side (the edits holding after 08-06) is left to 08-03's dry run, as planned.

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered
None. `GOFLAGS=-p=1 make check` ran about 14 minutes (the internal/cli package dominates); no flakes.

## Known Stubs
None.

## Threat Flags
None. Only test files and a comment changed; no new surface.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- 08-06 does not need to touch these six files.
- 08-03's swap dry run (wave 2) should confirm the expressions hold with the measured fan as default.
- `tests/test_contract.py:80` still asserts the literal `arctic-p12-pwm-pst` for port 1. It is outside this plan's scope (the plan limits that file to the comment) and the contract session loads the v0.1.0 library, so it should stay true after the swap; 08-03's dry run runs `make test-contract` and will show it.

---
*Phase: 08-arctic-p12-calibration*
*Completed: 2026-12-07*

## Self-Check: PASSED

- Modified files present; commits `f373a18` and `854c53f` found in `git log`.
- `git rev-list --count 106937a..HEAD` = 2, matching `commits: 2`.
- Both tasks' acceptance criteria re-run and passing.
