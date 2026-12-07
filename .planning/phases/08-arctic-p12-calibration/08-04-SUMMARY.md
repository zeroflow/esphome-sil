---
phase: 08-arctic-p12-calibration
plan: 04
subsystem: analyze
tags: [go, calibration, tolerance, pre-registration, fan-analyze, cli]

requires:
  - phase: 08-arctic-p12-calibration
    provides: PD-04 (min t90 step, threshold margin) and PD-05 (tolerance rule) of 08-FINDINGS.md / 08-01-PLAN.md
provides:
  - compare.Between, the verify scorer run on measured against measured with the second recording re-timed onto the first one's segments
  - compare.Rule, compare.CalibrationRule, compare.Derivation, compare.DeriveTolerance, compare.MarshalTolerance
  - "sil fan-analyze repeat FAN REC REC [REC...] --out FILE", which writes a schema 1 tolerance (provisional = false) that LoadTolerance and verify --tolerance accept
  - analyze/README.md section "Pre-registered tolerance (sil fan-analyze repeat)"
affects: [08-05 pre-registration commit and hold-out verdict, 08-06 promotion, 08-07]

actuals:
  tokens: 13400   # chars/4 over the realized diff (48226 chars of Go and 5.3 kB of README)
  tasks: 3
  commits: 5
plan_head_before: d8964226beb30a5600e7748de5e52681e07c3627
plan_head_after: f80f26a7205466c9746271d8c7a3efecd08036e5
commits: 5

tech-stack:
  added: []
  patterns:
    - "the rule is data (compare.CalibrationRule) applied by one pure function (derive) that the unit tests drive with fixed numbers and DeriveTolerance drives with recordings"
    - "a derived tolerance names its inputs: sha256 of the fan and of every recording in the file header"

key-files:
  created:
    - internal/analyze/compare/between.go
    - internal/analyze/compare/derive.go
    - internal/analyze/compare/between_test.go
    - internal/analyze/compare/derive_test.go
    - internal/cli/analyze_repeat.go
    - internal/cli/analyze_repeat_test.go
  modified:
    - internal/cli/analyze.go
    - analyze/README.md

key-decisions:
  - "Between and DeriveTolerance duplicate the few lines that assemble a Verdict instead of refactoring Verify, because compare.go and metrics.go must stay byte-identical (P-09, no scorer change)"
  - "Plan mismatch is a typed *PlanMismatchError (0-based segment index, field, both values), mapped to invalid_argument by repeat; no new error code"
  - "A derived number a tolerance file cannot hold (a floor above 100000 rpm, k above 100) is ErrNotRepeats, refused rather than clipped"
  - "The RED test was committed (test(08-04)) before the implementation, as the TDD reference asks; the plan said 'commit nothing yet'"

requirements-completed: [CAL-01]

coverage:
  - id: D1
    description: "compare.Between scores a recording against another of the same plan through verify's scorer; a recording against itself gives Value 0 for every metric; two seeds differ with finite values and the same metric names as Verify; a different plan is refused naming segment and field"
    requirement: CAL-01
    verification:
      - kind: unit
        ref: "internal/analyze/compare/between_test.go#TestBetweenSelfIsZero, TestBetweenTwoSeeds, TestBetweenRefusesOtherPlan"
        status: pass
    human_judgment: false
  - id: D2
    description: "CalibrationRule and DeriveTolerance implement PD-05 exactly: floors, k, k = 0 families, relative floors, min_step_rpm (r_rms 10.4 gives 320), threshold_margin, rounding up, empty families"
    requirement: CAL-01
    verification:
      - kind: unit
        ref: "internal/analyze/compare/derive_test.go#TestDeriveRule, TestDeriveEmptyFamily"
        status: pass
    human_judgment: false
  - id: D3
    description: "MarshalTolerance writes a file LoadTolerance reads back to an equal Tolerance, with # header lines and no negative zero"
    requirement: CAL-01
    verification:
      - kind: unit
        ref: "internal/analyze/compare/derive_test.go#TestMarshalToleranceRoundTrip"
        status: pass
    human_judgment: false
  - id: D4
    description: "sil fan-analyze repeat derives a tolerance from three simulated recordings that verify --tolerance accepts, and refuses one recording, --out equal to an input and --out inside a fan library without writing a file"
    requirement: CAL-01
    verification:
      - kind: integration
        ref: "internal/cli/analyze_repeat_test.go#TestRepeatEndToEnd, TestRepeatRefusals"
        status: pass
    human_judgment: false
  - id: D5
    description: "analyze/README.md documents the verb, the rule table, the min-step and margin rules and the commit-before-hold-out order"
    verification: []
    human_judgment: true
    rationale: "prose; the rule table numbers were taken from the `rule` object of a real `repeat` run, but whether the text is clear is a reader's judgment"

duration: 30min
completed: 2026-12-07
status: complete
---

# Phase 8 Plan 04: Pre-registration tool Summary

**`sil fan-analyze repeat` derives the PD-05 tolerance mechanically from repeated recordings (every ordered pair scored through the verify scorer by `compare.Between`) and writes a schema 1, non-provisional tolerance file that `verify --tolerance` accepts.**

## Performance

- **Duration:** about 30 min (plan base recorded 17:17Z, last commit 17:44Z)
- **Started:** 2026-12-07T17:17:17Z
- **Completed:** 2026-12-07T17:50:00Z
- **Tasks:** 3 of 3
- **Files modified:** 8 (6 created, 2 modified)

## Accomplishments

- `compare.Between(ref, other, fan, tol)` runs the verify scorer with ref's counts as the measurement and other's counts, shifted span by span onto ref's segment starts, as the replay. Plans must match (segment count, role, group, duty within one 11-bit step, dwell within one sample period), else a `*PlanMismatchError` names the first differing segment and field. A recording against itself is exactly 0 for every metric.
- `compare.CalibrationRule` holds PD-05 as data (factor 2, k step 0.5, the eight resolutions, 30 sigma / 10 min-step rule, margin 0.03, rounding units), each with a reason comment. `DeriveTolerance` scores every ordered pair, takes the largest repeat-block r_rms for `t90.min_step_rpm`, and returns the tolerance plus a `Derivation` (per-pair metric values, per-family maxima, floors, k, empty families, the r_rms source).
- `MarshalTolerance` writes the file in `LoadTolerance`'s key order with the rule, the per-family result and the sha256 of the fan and of every recording as `#` header lines (T-08-12).
- `repeat` is registered in `FanAnalyzeCmd`, guards (fewer than two recordings, library path, `--out` equal to an input) run before any read, and the file is written only after the derivation succeeded. On three simulated analyze-fan2 recordings of the short plan it takes about 0.2 s.
- README section documents the command, the rule table, the min-step and margin rules and the commit-before-hold-out order (F-09).

## Task Commits

1. **Task 1 (tracer): `repeat` end to end**
   - RED: `2dc2938` test(08-04): TestRepeatEndToEnd and TestRepeatRefusals; before the code the verb was unknown (`unexpected argument repeat`), so both tests failed on the planned assertion (exit 1 instead of 0, and the wrong refusal codes).
   - GREEN: `e10170c` feat(08-04): between.go, derive.go, analyze_repeat.go, analyze.go.
2. **Task 2: rule invariants pinned**
   - `b1eb367` fix(08-04): `minStepRPM` returned negative zero (see Deviations).
   - `b66920e` test(08-04): six tests in between_test.go and derive_test.go.
3. **Task 3: documentation**
   - `f80f26a` docs(08-04): analyze/README.md only.

**Plan metadata:** the docs(08-04) commit that follows this SUMMARY.

## Files Created/Modified

- `internal/analyze/compare/between.go` - `Between`, `PlanMismatchError`, plan match and re-timing.
- `internal/analyze/compare/derive.go` - `Rule`, `CalibrationRule`, `Derivation`, `DeriveTolerance`, `MarshalTolerance`, the pure helper `derive`, the family mapping.
- `internal/cli/analyze_repeat.go` - `RepeatCmd`.
- `internal/cli/analyze.go` - one line registering the verb.
- `internal/analyze/compare/between_test.go`, `derive_test.go`, `internal/cli/analyze_repeat_test.go` - tests.
- `analyze/README.md` - the new section.

## Decisions Made

- No scorer change (P-09): `compare.go`, `metrics.go` and `tolerance.go` have an empty diff against the plan base, so Between assembles its own Verdict.
- The pure helper `derive(rule, rrmsMax, pairs)` is the single place floors and k are computed. `TestDeriveRule` runs it on fixed numbers, `DeriveTolerance` runs it on recordings.
- Ranges are checked in `derive` with the same limits as `LoadTolerance` (100000 rpm, 600 s, 1, k 100), so `repeat` never writes a file that `verify` would refuse.
- The header's measured numbers are printed to four digits; the rule's constants exactly.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] `minStepRPM` returned -0 for an r_rms of 0**
- **Found during:** Task 2 (TestDeriveEmptyFamily printed `MinStepRPM:-0`; the earlier CLI run on fan2 showed `k = -0` for empty families, fixed in `roundUp` before the Task 1 commit)
- **Issue:** `ceil(0 - 1e-9)` is -0, so a recording without a repeat block would have written `min_step_rpm = -0`.
- **Fix:** return 0 when the ceiling is not positive; `TestMarshalToleranceRoundTrip` fails on any file ending a line in `-0`.
- **Files modified:** internal/analyze/compare/derive.go
- **Committed in:** `b1eb367` (a correction of Task 1's derive.go, as the plan's Task 2 anticipated)

**2. [Process] RED test committed**
- The plan's Task 1 step 1 said "Commit nothing yet" for the RED test; the executor instructions and the TDD reference require a RED test commit before the implementation, so `2dc2938` holds it.

---

**Total deviations:** 1 auto-fixed (1 bug), 1 process note.
**Impact on plan:** none on scope or files; one extra commit.

## TDD Gate Compliance

RED `2dc2938` (`test(08-04)`) precedes GREEN `e10170c` (`feat(08-04)`). Both gates present. The RED run failed because the verb was unknown, on the asserted exit code and refusal codes, not on a compile error or zero tests. One subtest (`one recording is invalid_argument`) passed in RED by accident, because kong rejects the unknown verb with the same code; it asserts the real guard after GREEN.

## Issues Encountered

- `make check` takes about 6 minutes, most of it the race-enabled cli package; it was run as `GOFLAGS=-p=1 make check` and passed (exit 0) on the tree of the final code commit.
- Task 2's verify counts passing lines with an unanchored grep, so the six test functions use no `t.Run` subtests (each subtest line would be counted); the extra boundary and refusal checks live inside `TestDeriveRule`.
- Output on a synthetic run (analyze-fan2, seeds 21..23, short plan): `near` and `t90` have no metric because the short plan's steps are smaller than the derived `min_step_rpm` of 1340 rpm for that noisy fan; `repeat` reports both as empty families. This is a property of the synthetic fan and plan, not a rule finding; 08-05 runs the real recordings.

## User Setup Required

None - no external service configuration required.

## Known Stubs

None.

## Threat Flags

None. `repeat` reads files and writes one file under the guards of T-08-10 (input and library refusals, tested), T-08-11 (the verify reader and the 64 KiB cap of `LoadTolerance`) and T-08-12 (inputs named by sha256 in the header). No dependency was added (`go.mod` and `go.sum` unchanged).

## Next Phase Readiness

- 08-05 can run `sil fan-analyze repeat <fit-r1.toml> r1 r2 r3 --out <tolerance>` on the real recordings with its own frozen copy of the binary and commit the file before the hold-out.
- The bench holder was not touched; nothing in this plan connected to the board.

---
*Phase: 08-arctic-p12-calibration*
*Completed: 2026-12-07*

## Self-Check: PASSED

- Created files exist: between.go, derive.go, between_test.go, derive_test.go, analyze_repeat.go, analyze_repeat_test.go (checked with `[ -f ]`).
- Commits exist: 2dc2938, e10170c, b1eb367, b66920e, f80f26a.
- Acceptance greps of Task 1 and Task 3 pass; P-09 diff check passes; `git diff --exit-code base -- metrics.go compare.go` passes; the docs commit holds only analyze/README.md.
- `-run` patterns were checked with `-v`: TestRepeatEndToEnd, TestRepeatRefusals (and their three subtests) and the six Between/Derive/MarshalTolerance tests ran and passed (grep count 6).
- `GOFLAGS=-p=1 make check` exit 0.
