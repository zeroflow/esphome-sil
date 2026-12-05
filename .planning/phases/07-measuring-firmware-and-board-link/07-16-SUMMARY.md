---
phase: 07-measuring-firmware-and-board-link
plan: 16
subsystem: testing
tags: [e2e, host-leg, harness-fix, fan-guard, esphome-host, anlz-07, gap-closure]

# Dependency graph
requires:
  - phase: 07-measuring-firmware-and-board-link
    provides: "07-15 diagnosis: the three host-leg misses came from newEnv's pin of the instance to the v0.1.0 flat fan"
provides:
  - "meterUp runs the embedded schema 2 Arctic (SIL_FAN_DIR= override) and refuses an instance whose fan differs from fans/arctic-p12-pwm-pst.toml"
  - "TestMeterFanGuard: the guard refuses an instance on the v0.1.0 pin by its schema"
  - "One measured host leg on the corrected fan: 31 of 32 recovery rows within band, all three former known misses cleared, stop.duty unobservable"
  - "knownRecoveryMisses emptied (type and classifyRecovery kept)"
  - "Maintainer decision on the measured leg: carry"
affects: [07-18, phase-7.1, ANLZ-07]

# Actuals (#2632): chars/4 over the realized diff (e2e, Makefile, .planning), not a harness token count
actuals:
  tokens: 5554
  tasks: 3
  commits: 4
plan_head_before: e5b46bb7400edaa126171349faaf309283d094e1
plan_head_after: 15c5ecf583ebf7b4c29fd932f1b9da54d05a5dc0

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Guard the truth side of a comparison from the instance's own JSON (sil status ports[].fan, sil fans -i entry vs control.NewFanInfo of the truth file)"
    - "Provenance of every judged path read from an offline refit of the kept recording, because an unobservable value is written as the base's number and the base is the truth"

key-files:
  created: []
  modified:
    - e2e/meter_test.go
    - e2e/meter_recovery_test.go
    - Makefile
    - .planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md

key-decisions:
  - "Maintainer decision (2026-12-05, reply `Carry`, no `no tick`): Decision (07-16): carry. The residual stop.duty provenance is carried as a named known item; the fit change (07-17) stays parked for Phase 7.1"
  - "knownRecoveryMisses lost exactly the three entries the run logged as CLEARED; nothing added or altered (P-14)"

patterns-established:
  - "Harness pins that serve one test family must be overridden and checked, not silently inherited, by the family that judges against another truth"

# ANLZ-07 is deliberately not marked complete here: the plan forbids ticking it; 07-18 does that after the recorded decision.
requirements-completed: []

coverage:
  - id: D1
    description: "meterUp overrides newEnv's v0.1.0 pin and a guard proves the instance runs the schema 2 Arctic equal to fans/arctic-p12-pwm-pst.toml"
    requirement: "ANLZ-07"
    verification:
      - kind: e2e
        ref: "e2e/meter_test.go#TestMeterFanGuard (refuses the pin with 'schema 1, want 2'); TestMeterHostRun, TestMeterContract, TestMeterHostFailsafe, TestMeterStrayConnection on the schema 2 fan"
        status: unknown
    human_judgment: true
    rationale: "The plan's make check gate runs before commits A and B have no recorded exit status and their logs are gone (see Deviations); the e2e passes are recorded in 07-FINDINGS.md but not re-run here"
  - id: D2
    description: "The corrected host leg measured once and on record in 07-FINDINGS.md, Outcome (07-16): residual: stop.duty"
    requirement: "ANLZ-07"
    verification:
      - kind: other
        ref: "07-FINDINGS.md '## Host leg after the harness fix (07-16)' (32 rows, refit provenance, Outcome line); run was make e2e-meter-recovery, once"
        status: unknown
    human_judgment: true
    rationale: "Result is recorded in the findings; the run logs are in the earlier session's scratchpad and were not re-checked in this continuation"
  - id: D3
    description: "Maintainer decision recorded: Decision (07-16): carry"
    requirement: "ANLZ-07"
    verification:
      - kind: other
        ref: "grep -cE '^Decision \\(07-16\\): (close|carry|fit-change-now|stop)$' 07-FINDINGS.md prints 1; grep -cx 'status: superseded' 07-17-PLAN.md prints 1"
        status: pass
    human_judgment: false

# Metrics
duration: 57min active (2026-11-16T23:13 to 2026-11-17T00:10), decision recorded 2026-12-05
completed: 2026-12-05
status: complete
---

# Phase 7 Plan 16: Host leg after the harness fix Summary

**The measuring-firmware host instance now runs the embedded schema 2 Arctic behind a guard that reads the instance's own `sil status` and `sil fans` JSON; the one measured host leg clears all three former known misses and leaves only the `stop.duty` provenance, which the maintainer decided to carry (`carry`).**

## Performance

- **Duration:** about 57 min of execution (2026-11-16T23:13 to 2026-11-17T00:10, commits A to C), plus the maintainer's reply on 2026-12-05 (commit D)
- **Tasks:** 3 of 3 (Task 3 is the checkpoint:decision, answered)
- **Files modified:** 4 (`e2e/meter_test.go`, `e2e/meter_recovery_test.go`, `Makefile` comment only, `07-FINDINGS.md`)
- **SCRATCH / PLAN_HEAD_BEFORE:** `SCRATCH=/tmp/claude-1002/-home-claude-esphome-sil/541b7316-9b09-4ef0-8dc0-52a6d14cb3dc/scratchpad/07-16`, `PLAN_HEAD_BEFORE=e5b46bb7400edaa126171349faaf309283d094e1`

## Accomplishments

- Harness fix: `meterUp` appends `SIL_FAN_DIR=` so every measuring-firmware host instance runs the embedded schema 2 Arctic. `e2e/harness_test.go` and its pin are unchanged.
- Guard: `meterFanMismatch` compares `ports[0].fan` and the whole `sil fans -i` entry with `control.NewFanInfo` of `fans/arctic-p12-pwm-pst.toml`; `TestMeterFanGuard` shows it refuses an instance on the v0.1.0 pin (`schema 1, want 2`). `TestMeterRecovery` also requires `sim.seed` 21.
- One measured host leg (1228.8 s test time, 24100 samples, 0 holes): 31 of 32 recovery rows within band. `dynamics.coast_tau_s` 5.99 (truth 6), `start.delay_s` 0.394 (0.4), `tach.noise_rpm` 25.9 (20) are all CLEARED, so the 07-15 diagnosis held.
- The one miss is the provenance of `stop.duty`: unobservable, gap 15.5 noise variances against FlatDelta 20 (the offline twin of 07-15 predicted 17.5). The run measured the symptom; the entry-coast cause is the twin's reading and was not isolated.
- Truth verdict on the host recording: verify exits 1, 2 of 36 metrics (`start_duty` 0.08, `rms_windowed` 93.49), against 1 of 36 for 07-15's v0.1.0 baseline. Evidence for the F-01 replay-entry question, recorded in 07-FINDINGS.md.
- Decision: `Decision (07-16): carry`, reply `Carry` on 2026-12-05, no `no tick` added.

## Task Commits

1. **Task 1: harness fix and fan guard (commit A)** - `a19635d` (fix)
2. **Task 2: knownRecoveryMisses emptied after the measured run (commit B)** - `a0e2a18` (test)
3. **Task 2: findings recorded, Outcome (07-16): residual: stop.duty (commit C)** - `d51ef8b` (docs)
4. **Task 3: maintainer decision carry (commit D)** - `15c5ecf` (docs, 07-FINDINGS.md only, no code file)

**Plan metadata:** the commit of this SUMMARY follows commit D and is not counted in `commits: 4` above, which was measured with `git rev-list --count e5b46bb..15c5ecf`.

## Files Created/Modified

- `e2e/meter_test.go` - `meterFanID`, `meterFanFile`, `meterFanMismatch` (the guard), `TestMeterFanGuard`; `meterUp` overrides the pin and checks the instance, logging the `truth side:` line
- `e2e/meter_recovery_test.go` - fits against `meterFanFile(t)`, requires seed 21; the known list is empty; comments name the real cause; `classifyRecovery` byte-identical
- `Makefile` - comment above `e2e-meter-recovery` only
- `.planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md` - `## Host leg after the harness fix (07-16)` and `### Maintainer decision on the measured host leg (07-16)`

## Decisions Made

- **carry (maintainer, 2026-12-05).** The recorded outcome is residual, so `close` was not on offer. The `stop.duty` provenance is carried as a named known item. The fit change stays parked: 07-17 keeps `status: superseded` and is the starting point of Phase 7.1. No `no tick` was added, so 07-18 may tick ANLZ-07 with the carried item named in its note.
- The list edit removed exactly the three CLEARED entries and added nothing; the `stop.duty` miss was not put on the list by this plan (P-14). The opt-in `TestMeterRecovery` therefore fails on `stop.duty` until 07-18 carries it.

## What runs next

- **07-18** (close-out for `carry`): adds each row the 07-16 run still misses to `knownRecoveryMisses` with its measured value, cause and owner (Phase 7.1), names any judged path not measured, ticks ANLZ-07 with the item named, and does not run the host leg again.
- **07-17** stays parked (`status: superseded`) for Phase 7.1. It is not activated, executed or edited.

## Deviations from Plan

### Unverified gate runs

**1. [Process - unverified] The `GOFLAGS=-p=1 make check` runs before commits A and B have no recorded exit status**
- **Found during:** continuation, while writing this SUMMARY
- **Issue:** The plan requires one `make check` run exiting 0 on the tree before each of the code commits A (`a19635d`) and B (`a0e2a18`) and asks for the duration and exit status of every gate run in the SUMMARY. Neither 07-FINDINGS.md nor the commit messages record an exit status or duration for those runs, and the logs of the earlier session are gone.
- **Fix:** None possible. This continuation did not run `make check` or the host leg, as instructed. The gate runs are recorded here as **unverified**, not as green. Commits A and B stand on the earlier session's conduct of the gate, which this SUMMARY cannot confirm.
- **Impact:** The D1 coverage entry is `status: unknown` with `human_judgment: true`. Anyone relying on commits A and B being gate-clean should re-run `GOFLAGS=-p=1 make check` on `15c5ecf` (the only differences from the gated trees are docs under `.planning/`).
- **Files modified:** none

### Other

- The `TestMeterFanGuard` reasons, the e2e run duration for `make e2e E2E_RUN='TestMeter'` and the per-step gate durations that the Task 1 acceptance criteria ask the SUMMARY to record could not be recovered for the same reason. What is on record is in 07-FINDINGS.md "Truth side": the guard refuses the pinned instance with "schema 1, want 2" and the four host contract tests pass on the schema 2 fan.

**Total deviations:** 1 process deviation (unverified gate), no auto-fixed code issues.
**Impact on plan:** Scope held. The only files changed since `plan_head_before` are the two e2e files, a Makefile comment and files under `.planning/`; no band, tolerance, FlatDelta, plan, fit, replay, compare, engine, model, measure, firmware or dependency change.

## Issues Encountered

- A fix-attempt limit never came into play. Task 1 and Task 2 ran to their ends in the earlier session; the host leg ran once (P-17) and was not repeated.
- The offline twin (`hostLegOpen`, internal/analyze/fit/recovery_test.go) is left as 07-15 set it and disagrees with the host leg on whether `stop.duty` is judged measurable. The two figures are close (gap 17.5 and 15.5 against FlatDelta 20) and both fall on the unobservable side. Phase 7.1 explains the difference.

## Known Stubs

None. No placeholder values or unwired data in the files changed.

## Threat Flags

None. Test code and docs only; no new network endpoint, auth path or schema at a trust boundary.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 07-18 can run: the decision line is recorded and 07-17 is still parked.
- Open: the `stop.duty` provenance (carried, owner Phase 7.1), the F-01 replay-entry question (verify fails `start_duty` and `rms_windowed` on the true Arctic recording), the unverified gate runs above.

---
*Phase: 07-measuring-firmware-and-board-link*
*Completed: 2026-12-05*
