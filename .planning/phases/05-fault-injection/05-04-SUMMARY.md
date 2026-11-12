---
phase: 05-fault-injection
plan: 04
subsystem: fault-injection
tags: [go, engine-lifecycle, fault-events, watch-stream, race-tests]

requires:
  - phase: 05-fault-injection
    provides: Plant.Faults, Faults.ClearAll, Plant.SetFaults, emitFault, Engine.Do, fault events before publish (05-01); model behaviour of all nine kinds (05-02)
provides:
  - fan swap (also to the same fan id) clears the port's faults with fault clear events, reason fan_swap, before the fan event
  - a stopping engine (sim restart, sil down, an engine that dies on its own) clears every fault with reason engine_stopped before its final snapshot
  - Engine.Snapshot() hands every caller its own deep copy of the fault lists
  - engine and supervisor lifecycle tests (event order, publish before reply, firmware restart keeps faults, set racing a sim restart)
affects: [05-05, 05-09]

actuals:
  tokens: 7500
  tasks: 1
  commits: 1
plan_head_before: c438c026183adb6db197d55958fbb26a1a7e1c66
plan_head_after: ba1c363c097ab38a2e93274397bbe2b83ac90ae9

tech-stack:
  added: []
  patterns:
    - "Lifecycle clears are the engine's: handleApply (fan swap) and stopped() emit the clear events, the supervisor records nothing (D-20)"
    - "Snapshot() clones fault lists only for ports that have faults, so the healthy path allocates nothing extra"

key-files:
  created:
    - internal/supervisor/lifecycle_test.go
  modified:
    - internal/engine/engine.go
    - internal/engine/faults_test.go

key-decisions:
  - "Engine.Snapshot() deep-copies the fault lists per call (Rule 2, T-05-15): the stored snapshot's params maps were shared by every reader, so two readers that edited what they got raced"
  - "A fault clear by a lifecycle rule is always an event with its reason; the state and load events the clear produced follow it before the final publish"

requirements-completed: [FAULT-08, FAULT-09]

coverage:
  - id: D1
    description: "A fan swap (same id included) clears the port's faults with fan_swap events before the fan event; the other ports keep theirs"
    requirement: FAULT-09
    verification:
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultFanSwapClears"
        status: pass
      - kind: unit
        ref: "internal/supervisor/lifecycle_test.go#TestFaultLifecycleFanSwapClears"
        status: pass
    human_judgment: false
  - id: D2
    description: "sil sim restart and sil down clear every fault with engine_stopped events before sim restarted / stopped; status in the gap and after shows faults []; the new engine starts healthy"
    requirement: FAULT-09
    verification:
      - kind: unit
        ref: "internal/supervisor/lifecycle_test.go#TestFaultLifecycleSimRestartClears,TestFaultLifecycleDownClears"
        status: pass
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultStoppedClears"
        status: pass
    human_judgment: false
  - id: D3
    description: "An engine that dies on its own (bus server closed, context not cancelled) clears its faults the same way"
    requirement: FAULT-09
    verification:
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultStoppedClearsWhenTheBusDies"
        status: pass
    human_judgment: false
  - id: D4
    description: "A fault set racing a sim restart lands on the old engine (clear before the restart line), on the new engine or is refused as restarting; never a stale fault in the next engine, no call hangs, clean under -race"
    requirement: FAULT-09
    verification:
      - kind: unit
        ref: "internal/supervisor/lifecycle_test.go#TestFaultLifecycleSetDuringSimRestart (-race -count=8, all three outcomes hit)"
        status: pass
    human_judgment: false
  - id: D5
    description: "sil fw restart keeps every fault: faults stay in the snapshot, no fault event, and the hello in-snapshot carries port1.rpm 0 for a stuck port"
    requirement: FAULT-09
    verification:
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultSurvivesFirmwareReconnect"
        status: pass
    human_judgment: false
  - id: D6
    description: "Fault events reach the stream before Do returns, followed by state and load, with a replace as clear (replaced) then set at the same t, and t never decreasing with seq (the property 05-09's exact history rests on)"
    requirement: FAULT-08
    verification:
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultEventsBeforeReply,TestEngineFaultReplaceOrder,TestEngineFaultLoadFollows"
        status: pass
    human_judgment: false
  - id: D7
    description: "Snapshots share no fault params with the engine, the reply or each other"
    verification:
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultSnapshotsDoNotShare (-race)"
        status: pass
    human_judgment: false

duration: 5min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 4: Fault lifecycle clears Summary

**A fan swap, `sil sim restart` and `sil down` now clear every fault with announced `fault` clear events (reasons `fan_swap`, `engine_stopped`) ordered before the fan, `sim restarted` and `stopped` lines, a firmware restart keeps faults, and `Engine.Snapshot()` gives every reader its own copy of the fault lists.**

## Performance

- **Duration:** about 5 min by the session clock (start time taken from the plan's commit ledger file, created at the first commit step)
- **Completed:** 2026-11-12T14:45Z
- **Tasks:** 1 (tracer)
- **Files modified:** 3 (1 created, 2 modified)

## Accomplishments

- `handleApply`: before a port's plant is replaced, the old plant's faults are taken with `ClearAll` and emitted as clear events with reason `fan_swap`, before the `fan` event. Same fan id included: a replug is a new plant. The new plant starts healthy by construction (D-20).
- `stopped()`: after the button releases and before the final `publish()`, every active fault of every port is cleared (`SetFaults(nil)`), announced with reason `engine_stopped`, and followed by the state and load events the clear produced. Sim restart, down and an engine that dies on its own share this path (Run's `served` arm).
- Firmware restart needs no code: the engine is untouched, `TestEngineFaultSurvivesFirmwareReconnect` proves the faults stay, no fault event is emitted and the hello in-snapshot carries 0 for the stuck port.
- Supervisor end to end: the stream shows `fault clear engine_stopped` before `sim restarted` (and before `stopped` for down, and `fault clear fan_swap` before `fan`), status in the restart gap and after it shows `faults: []`, the new engine is healthy.
- `TestFaultLifecycleSetDuringSimRestart` races `SetFault` against `SimRestart` for 10 rounds; the set lands on the old engine (its clear precedes the restart line), on the new engine, or is refused as `engine_failed` with `restarting: true`. Run at `-race -count=8`, all three outcomes were hit (the set is spread over the restart with short real-clock sleeps).
- RED/GREEN: with the engine change reverted, the four lifecycle engine tests and all four supervisor lifecycle tests fail; with it they pass.

## Task Commits

1. **Task 1 (tracer): lifecycle clears with events, engine and supervisor tests** - `ba1c363` (feat)

Tracer gate: `human_verify_mode` end-of-phase, automated-only `<verify>`; it was the plan's only task, and its verify commands (`make test-pkg ...`, `make check`) were run end to end and pass.

**Plan metadata:** committed with this SUMMARY (docs: complete plan)

## Files Created/Modified

- `internal/engine/engine.go` - fan_swap clears in the replug path, engine_stopped clears in `stopped()`, `Snapshot()` deep copy of fault lists, doc comments on `Change`, `FaultOp` and `stopped()`
- `internal/engine/faults_test.go` - `TestEngineFaultEventsBeforeReply`, `ReplaceOrder`, `LoadFollows`, `FanSwapClears`, `StoppedClears`, `StoppedClearsWhenTheBusDies`, `SurvivesFirmwareReconnect`, `SnapshotsDoNotShare` (helpers prefixed `ef`)
- `internal/supervisor/lifecycle_test.go` - `TestFaultLifecycleSimRestartClears`, `SetDuringSimRestart`, `FanSwapClears`, `DownClears` (helpers prefixed `lc`)

## Decisions Made

- Followed the plan's decisions (D-02, D-05, D-20, D-21, FAULT-08, FAULT-09).
- `Snapshot()` clones the fault lists only for ports that have any, so snapshots of healthy engines cost nothing more.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical functionality] Engine.Snapshot() returned shared fault params maps**
- **Found during:** Task 1 (`TestEngineFaultSnapshotsDoNotShare` under -race: `fatal error: concurrent map read and map write`)
- **Issue:** `Snapshot()` returned a shallow copy of the stored snapshot, so every reader of one published snapshot shared the same fault params maps; a reader that edited its copy raced the others. Threat T-05-15 ("snapshots carrying faults must not share") and the plan's test (readers mutate the returned maps, clean under -race) require independent copies.
- **Fix:** `Snapshot()` clones `Ports` and each port's `Faults` (deep) when any port has faults.
- **Files modified:** internal/engine/engine.go
- **Verification:** `TestEngineFaultSnapshotsDoNotShare` passes under -race; reverting the clone makes it fail.
- **Commit:** ba1c363

### Test-level adjustments inside the plan's intent

**2. [Plan wording] Healthy faults list at engine level**
- The engine snapshot's `Faults` is nil for a healthy port (the `[]` is made by the supervisor's status); the engine tests assert length 0, the supervisor tests assert a non-nil list in status.

**3. [Plan wording] TestEngineFaultLoadFollows uses the datasheet fan**
- The default Arctic fan has no datasheet, so airflow/power stay null under stuck and no load event is due. The test uses `fkHarness` (05-02's `load-test` fan) so the fault changes airflow and power; it compares the load event with the snapshot, no constant.

**4. [Plan wording] Bus-death test and Run's return**
- The harness does not expose Run's result. The test closes `h.eng.srv` without cancelling, waits for the engine's `done`, and the harness cleanup (which fails on a non-nil Run result) covers the nil return.

---

**Total deviations:** 1 auto-fixed (Rule 2), 3 test-level wording adjustments.
**Impact on plan:** None on the behaviour contract; every acceptance criterion holds.

## Issues Encountered

- First draft of `TestFaultLifecycleSetDuringSimRestart` only ever hit the old-engine and refused outcomes because both calls start together; a small real-clock spread of the set (0 to 600 microseconds) now reaches all three.

## Known Stubs

None.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 05-09 can build its exact history on these clear events: every lifecycle clear is on the stream with its reason, and `TestEngineFaultEventsBeforeReply` pins that fault event `t` never decreases with `seq`.
- `internal/supervisor/lifecycle_test.go` and `internal/engine/faults_test.go` are ready for 05-09 to append its history tests (helpers prefixed `lc` and `ef`).
- `go.mod`, `protocol/` and `components/` untouched.

## Threat Flags

None. No new endpoint, auth path or schema; T-05-14 (lifecycle clears are events with reasons) and T-05-15 (snapshot copies, -race) are mitigated as planned.

## Self-Check: PASSED

Verified: `internal/supervisor/lifecycle_test.go` exists, commit `ba1c363` exists, `grep '"fan_swap"'` and `grep '"engine_stopped"'` match in engine.go, the plan's three test commands pass (`make test-pkg` for both packages, `go test -race -count=5` for the two named tests), `make check` exit 0.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
