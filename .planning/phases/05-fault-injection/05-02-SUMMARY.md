---
phase: 05-fault-injection
plan: 02
subsystem: fault-injection
tags: [go, model-overlay, effective-params, tach-path, seeded-hash, e2e]

requires:
  - phase: 05-fault-injection
    provides: model.FaultKinds table, the Faults overlay in model.Plant (SetFaults, eff vs params), stuck end to end, Engine.Do
provides:
  - model behaviour of frozen, no_start, late_start, degraded and unplugged (effectiveParams, held and rest branches)
  - locked-rotor power under stuck and 0/0 outputs under unplugged (D-11, A10)
  - model behaviour of tach_dead, wrong_ppr and intermittent on the tach path only (pulse tach and ideal tach)
  - dropU / gateJitterU hash streams with their own domains, Tach.ordinal
affects: [05-03, 05-04, 05-05, 05-07, 05-08, 05-09]

actuals:
  tokens: 17500
  tasks: 2
  commits: 2
plan_head_before: c81783fbaf702aefb8e21bd24973cce3015d8c8e
plan_head_after: fc3fcc6602ec28485d1ad0e95636eae32b80aec7

tech-stack:
  added: []
  patterns:
    - "effectiveParams returns the loaded params value itself when no param-editing fault is active (no Clone), so the healthy path is bit-identical"
    - "Tach faults act where pulses (or the ideal gate area and frame value) enter the accumulator; the scale is skipped, not multiplied by 1, when no tach fault is active"
    - "One keyed-hash stream per purpose: z untouched, dropU keyed on the pulse ordinal, gateJitterU on the gate index, each with its own domain constant"

key-files:
  created:
    - internal/model/faults_mech_test.go
    - internal/model/faults_tach_test.go
    - internal/engine/faultkinds_test.go
  modified:
    - internal/model/faults.go
    - internal/model/plant.go
    - internal/model/derive.go
    - internal/model/tach.go
    - internal/model/noise.go

key-decisions:
  - "frozen is a held branch of Plant.advance: state unchanged, Integral of the held rpm (so the tach keeps counting); a coast or a pending start is held with it and resumes on clear"
  - "A replug under frozen restarts from Initial(params) and frozen holds that rest state at 0 rpm until it is cleared (D-07 amendment 2026-11-12, TestFaultUnpluggedThenFrozen)"
  - "no_start is StartDuty = 2 on the effective params, so a running fan keeps running; late_start clamps the effective start duty at 1; degraded freezes the coast tau at the healthy value (A5)"
  - "Ideal-tach intermittent: per-gate kept fraction (1-loss) + min(loss,1-loss)(2u-1) clamped to [0,1] from gateJitterU, never above the shaft (A4)"
  - "tachFault returns the active fault without copying its Params (read-only, read on every step)"

requirements-completed: [FAULT-02, FAULT-03, FAULT-04, FAULT-05, FAULT-06]

coverage:
  - id: D1
    description: "frozen, no_start, late_start, degraded and unplugged change the shaft as their catalog rows say, incl. frozen during a coast or a start delay, an unplug during a start delay, and a replug under frozen holding 0 rpm"
    requirement: FAULT-03
    verification:
      - kind: unit
        ref: "internal/model/faults_mech_test.go#TestFaultFrozenHoldsShaft,TestFaultFrozenDuringCoastAndStartDelay,TestFaultNoStart,TestFaultLateStart,TestFaultDegraded,TestFaultUnplugged,TestFaultUnpluggedDuringStartDelay,TestFaultUnpluggedThenFrozen"
        status: pass
    human_judgment: false
  - id: D2
    description: "Airflow and power follow the shaft by the fan laws; stuck shows locked-rotor power, unplugged 0/0 as numbers, null stays null without a datasheet; tach faults leave outputs untouched"
    requirement: FAULT-02
    verification:
      - kind: unit
        ref: "internal/model/faults_mech_test.go#TestFaultOutputs"
        status: pass
    human_judgment: false
  - id: D3
    description: "A fault never edits the loaded fan params (Plant.Params() deep-equals the build params after any fault set and cleared); degraded points equal loaded rpm x max_rpm exactly"
    requirement: FAULT-06
    verification:
      - kind: unit
        ref: "internal/model/faults_mech_test.go#TestFaultParamsNeverEdited,TestFaultDegraded"
        status: pass
    human_judgment: false
  - id: D4
    description: "tach_dead, wrong_ppr and intermittent change only what the tach path reads, on pulse-tach and ideal-tach fans, reproducibly under the run seed, tick-timing independent, shaft equal to a healthy twin"
    requirement: FAULT-04
    verification:
      - kind: unit
        ref: "internal/model/faults_tach_test.go#TestFaultTachDead,TestFaultWrongPPR,TestFaultIntermittent,TestFaultIntermittentIdealJitter,TestFaultIntermittentBounds,TestFaultTachShaftTwin,TestFaultTachReadersAgree,TestFaultTachMidGate"
        status: pass
    human_judgment: false
  - id: D5
    description: "Each kind applied through Engine.Do reaches the snapshot and the firmware's port1.rpm frames (degraded, frozen, unplugged and replug; tach_dead, wrong_ppr, intermittent)"
    requirement: FAULT-05
    verification:
      - kind: unit
        ref: "internal/engine/faultkinds_test.go#TestEngineFaultKindsMech,TestEngineFaultKindsTach"
        status: pass
    human_judgment: false
  - id: D6
    description: "The healthy model and the tach noise stream stay bit-identical to Phase 4: every Phase 4 model test passes unmodified and noise.go only gained lines"
    verification:
      - kind: command
        ref: "make check; git diff --numstat 55a34b2 -- internal/model/noise.go (37 0)"
        status: pass
    human_judgment: false

duration: 9min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 2: Model behaviour of the other eight fault kinds Summary

**Frozen, no_start, late_start, degraded and unplugged now act on the shaft through held and rest branches and an effective-params clone, and tach_dead, wrong_ppr and intermittent act only on the tach path (a per-pulse seeded drop for pulse tachs, a seeded per-gate kept fraction for ideal tachs), with the healthy model and the tach-noise stream bit-identical to Phase 4.**

## Performance

- **Duration:** about 9 min (start time was not recorded by the run; taken from the plan's commit ledger file, which was created at the first task)
- **Completed:** 2026-11-12T14:40Z
- **Tasks:** 2 (a tracer and an auto task)
- **Files modified:** 8 (3 created, 5 modified)

## Accomplishments

- Mechanical and plug faults: `effectiveParams` builds a deep-copied param set for no_start (`StartDuty = 2`, so a running fan keeps running), late_start (start duty clamped at 1, delay added) and degraded (curve rpm, flat min/max times max_rpm, taus times tau, coast tau kept at the healthy value). `Plant.advance` gained the held branch for frozen (state unchanged, integral of the held rpm so the tach keeps counting; a coast or a pending start is held and resumes on clear) and `SetFaults` rests the fan on unplug, hold fans and a pending start included.
- Replug under frozen follows the maintainer's 2026-11-12 amendment: the replug restarts from `Initial(params)` and frozen holds that rest state at 0 rpm (no pulses, airflow and power 0) until it is cleared, then the normal start logic runs (`TestFaultUnpluggedThenFrozen`, stop and hold variants).
- Outputs: unplugged gives `(0, 0, true)`, stuck gives the datasheet power with airflow 0 (locked rotor), everything else follows the shaft by the fan laws; no datasheet stays null under every fault.
- Tach faults: `Tach.ordinal` numbers every pulse, `dropU` (own domain) decides each intermittent loss, `wrong_ppr` changes the ppr the accumulator counts, `tach_dead` keeps no pulse. For an ideal tach `tachScale` multiplies the gate area and the Frame/Current value (tach_dead 0, wrong_ppr ppr/2, intermittent the seeded kept fraction from `gateJitterU`), time-weighted when set mid-gate and skipped when no tach fault is active.
- End to end: `TestEngineFaultKindsMech` and `TestEngineFaultKindsTach` apply each kind through `Engine.Do` and read the snapshot and the `port1.rpm` frames the fake firmware received (degraded 850 rpm, frozen holds 850 at duty 0.2, unplugged 0/0/0 then replug rises to 1700, tach_dead frames 0 within 100 ms, wrong_ppr 4 reads 3400, intermittent 0.5 reads about 850, shaft and load unchanged).

## Task Commits

1. **Task 1 (tracer): mechanical and plug faults** - `2aaf6bc` (feat)
2. **Task 2: tach faults** - `fc3fcc6` (feat)

Tracer gate (auto-mode off, `human_verify_mode` end-of-phase, automated-only `<verify>`): the tracer's verify commands were re-run end to end before Task 2 and passed, so expansion continued without a checkpoint.

**Plan metadata:** committed with this SUMMARY (docs: complete plan)

## Files Created/Modified

- `internal/model/faults.go` - `effectiveParams`, `restFault` (stuck or unplugged), `heldFault`, `tachFault`
- `internal/model/plant.go` - `SetFaults` rebuilds `eff` and handles unplugged, held branch in `advance`, `stepTach` fault hooks (`keepPulses`), `tachScale`/`idealRPM` for ideal tach, scaled `stepIdeal`, `Frame`/`Current` for ideal tach
- `internal/model/derive.go` - Outputs under unplugged and stuck
- `internal/model/tach.go` - `Tach.ordinal`
- `internal/model/noise.go` - `dropU`, `gateJitterU`, `keptFraction`, `dropDomain`, `jitterDomain` (37 lines added, none changed or removed)
- Tests: `internal/model/faults_mech_test.go`, `internal/model/faults_tach_test.go`, `internal/engine/faultkinds_test.go`

## Decisions Made

- Followed the plan's decisions (D-01, D-05..D-12, A4, A5, A10 and the two 2026-11-12 maintainer amendments).
- `tachFault` returns the active fault with its shared, read-only `Params` map instead of a clone, because the plant reads it on every step; the plant never writes to it.

## Deviations from Plan

### Auto-fixed Issues

None in production code. Test-level adjustments, all inside the plan's intent:

**1. [Plan wording] Engine degraded settle time**
- **Found during:** Task 1 (`TestEngineFaultKindsMech`)
- **Issue:** The plan says the snapshot rpm is within 1 of 850 after 10 s of degraded. The fan falls from 1700, so it follows the down branch with `TauDown` x 2 = 1.6 s, which is still 1.6 rpm off after 10 s.
- **Fix:** The test lets the plant settle for 15 s before the 1 rpm check; the 30 rpm frame-mean check is unchanged.
- **Commit:** 2aaf6bc

**2. [Plan wording] Replug under frozen in the engine test**
- **Found during:** Task 1
- **Issue:** The plan clears unplugged while frozen is still active and expects the snapshot to rise towards 1700; under the maintainer's D-07 amendment that replug holds 0 rpm.
- **Fix:** The engine test clears frozen first (while unplugged), then clears unplugged at duty 1.0.
- **Commit:** 2aaf6bc

**3. [Plan wording] Ideal-tach tick-pattern equality**
- **Found during:** Task 2
- **Issue:** The plan asks for identical (`==`) ideal-tach reading logs over every tick pattern; the gate area is a float sum whose order depends on the pattern.
- **Fix:** Ideal-tach logs compare with `relDiff <= 1e-9`, as the existing Phase 4 ideal tests do; pulse-tach logs (integers) still compare with `==`.
- **Commit:** fc3fcc6

**4. [Rule 2 - Missing critical functionality] Test that the pulse ordinal is counted without a fault**
- **Found during:** Task 2
- **Issue:** The plan pins the ordinal's meaning (a fault switched on later sees the same pulse sequence) but no test proved it.
- **Fix:** Added `TestFaultIntermittentKeyedOnThePulse` (additive test only).
- **Commit:** fc3fcc6

**5. [Plan wording] Healthy airflow/power in the engine tach test**
- **Issue:** The healthy values were sampled 10 s into the spin-up (not exactly settled), so strict equality failed at the 1e-9 level.
- **Fix:** Compared within 0.01 m3/h and 0.001 W.
- **Commit:** fc3fcc6

---

**Total deviations:** 5 test-level wording adjustments (4 plan wording, 1 additive test)
**Impact on plan:** None on production behaviour; every acceptance criterion of the plan holds.

## Issues Encountered

- The first run of `TestEngineFaultKindsTach` waited for a 0 frame that could not come: tach faults were still unimplemented because the test had been written ahead of Task 2. The tach half of the file was held back and added in the Task 2 commit.
- Mutation checks (disable the held branch, no_start, the intermittent drop, the ideal jitter scale, the wrong_ppr scale) each make the matching tests fail, so the new tests are sensitive to the behaviour they pin.

## Known Stubs

None. The stub recorded by 05-01 in `.planning/WINDOWS.md` (entry 3: the eight kinds had no model effect) is marked fixed.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- All nine kinds behave in the model, so `sil fault set <port> <kind>` is usable end to end for each; firmware-visible acceptance per kind arrives in 05-07 and the lifecycle rules in 05-04.
- 05-04 keeps the 05-01 contract it relies on: `SetFaults(nil)` leaves a healthy plant (`eff = params`, `Initial(params)` when a rest fault ends).
- `go.mod`, `protocol/` and `components/` untouched.

## Threat Flags

None. No new network endpoint, auth path, file access or schema change; T-05-06 is mitigated as planned (range-checked params only, start duty clamped at 1, degraded scales by a positive factor).

## Self-Check: PASSED

Verified: created files exist, both commits exist (`2aaf6bc`, `fc3fcc6`), `make check` exit 0, the plan's three `-run` verification commands pass, `git diff --numstat 55a34b2 -- internal/model/noise.go` shows `37 0`, Phase 4 regression guards (`fan_v010_test.go`, `startstop_test.go`, `derive_test.go`, `fan_test.go`, `tach_test.go`, `s7_test.go`) unmodified, `git diff --stat 55a34b2 -- protocol/ components/ go.mod` empty.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
