---
phase: 05-fault-injection
plan: 01
subsystem: fault-injection
tags: [go, model-overlay, engine-inbox, control-operations, kong, esphome-host, e2e]

requires:
  - phase: 04-fan-model-v2
    provides: model.Plant with the tach path, the engine's single inbox Change, noise seed, load events
  - phase: 03.1-address-tech-debt-sim-restart-button-release-set-simrestart
    provides: Set's rollback and restart-gap fixes (F1, F2, F3, F6, F7) that applyChange must keep
provides:
  - model.FaultKinds table (nine kinds, three groups) and the Faults overlay in model.Plant
  - stuck fault end to end - sil fault set 1 stuck blocks the rotor and the real firmware reads 0 rpm
  - supervisor.applyChange shared by Set and the fault operations
  - engine FaultOp (set, kind clear, whole-port clear), ApplyResult, fault events before publish
  - ports[n].faults in status and the watch snapshot, fault event kind, fault.set LAN row, unknown_fault code
affects: [05-02, 05-03, 05-04, 05-05, 05-08, 05-09]

actuals:
  tokens: 15900
  tasks: 1
  commits: 2
plan_head_before: 6a304d51f196f9bd136fc83d9151cd9b6f433c54
plan_head_after: 9abc0e5b1f7d9743910bc3b26801f8ddf04d1bb1

tech-stack:
  added: []
  patterns:
    - "Table is identity: model.FaultKinds drives validation, CLI help and (later) catalog and key bank"
    - "Faults are an overlay on model.Plant (SetFaults, eff vs params); loaded params are never edited"
    - "Engine computes the reply of a change inside the same inbox event (Engine.Do), events before publish before reply"
    - "One supervisor apply path (applyChange) with a gapStands switch: Set stands in a restart gap, a fault set is refused"

key-files:
  created:
    - internal/model/faults.go
    - internal/model/faults_test.go
    - internal/supervisor/faults.go
    - internal/supervisor/faults_test.go
    - internal/engine/faults_test.go
    - e2e/faults_test.go
  modified:
    - internal/model/plant.go
    - internal/engine/engine.go
    - internal/events/events.go
    - internal/control/control.go
    - internal/control/operations.go
    - internal/control/control_test.go
    - internal/supervisor/supervisor.go
    - internal/apperr/codes.go
    - internal/cli/cli.go

key-decisions:
  - "applyChange was extracted in its own no-behaviour-change commit and the five pinned 3.1 tests stayed green under -race -count=50 before any fault code existed"
  - "A fault op records nothing in the supervisor (D-20); an ErrStopped in a restart gap returns errRestartGap and SetFault maps it to engine_failed with detail restarting true (D-21)"
  - "Setting an active kind with identical params is a silent no-op with changed [] (A3); a replacement is reported as replaced in the reply and as a clear event with reason replaced"
  - "Stuck = rest state each step (State with LastDuty/Falling kept); clearing restores Initial(params) so the normal start logic and start delay decide (D-12)"

patterns-established:
  - "Fault events use Event.ID for the kind plus new Group and Action fields; V is always a params object, {} when none"
  - "Fault reply shape is {ports:[{port, faults, changed}]} for set, per-port clear and clear-all (A8)"

requirements-completed: [FAULT-02, FAULT-07, FAULT-08]

coverage:
  - id: D1
    description: "sil fault set 1 stuck drops the shaft to 0 rpm at once, the real firmware's Fan 1 Speed reads 0 at a duty that spun it at 1300 rpm"
    requirement: FAULT-02
    verification:
      - kind: e2e
        ref: "e2e/faults_test.go#TestFaultStuckTracer"
        status: pass
      - kind: unit
        ref: "internal/model/faults_test.go#TestFaultStuck"
        status: pass
    human_judgment: false
  - id: D2
    description: "FaultKinds table, Faults set/clear rules (one per group, activation order, update in place, replace) and the healthy path staying bit-identical after a cleared fault"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/model/faults_test.go#TestFaultKindsTable,TestFaultsSetRules,TestFaultsClearRules,TestFaultHealthyPathUnchanged"
        status: pass
    human_judgment: false
  - id: D3
    description: "Every fault change is visible: ports[n].faults in status (never null) and a fault event per change before publish"
    requirement: FAULT-08
    verification:
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultOpsSetReplaceClear"
        status: pass
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestSetFaultShowsInStatus"
        status: pass
      - kind: e2e
        ref: "e2e/faults_test.go#TestFaultStuckTracer"
        status: pass
    human_judgment: false
  - id: D4
    description: "applyChange shared by Set and SetFault keeps the Phase 3.1 concurrency fixes; fault set in a restart gap is refused"
    verification:
      - kind: unit
        ref: "internal/supervisor/supervisor_test.go#TestSet(RollbackDoesNotRaceSet|InTheShutdownWindowIsStopping|CancelledByShutdownRollsBack|AndSimRestartKeepRecordAndEngineEqual|InARestartGapIsKept) -race -count=50"
        status: pass
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestSetFaultInARestartGapIsRefused"
        status: pass
    human_judgment: false
  - id: D5
    description: "fault.set LAN row, input validation (unknown_fault, invalid_argument, unknown_key, value_out_of_range) and sil fault set CLI with help read from the table"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestParseFaultSet; internal/control TestOperationsTable/TestOperationsCLI; internal/web TestCSRFCoversEveryMutatingRoute"
        status: pass
    human_judgment: false

duration: 15min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 1: Stuck fault tracer Summary

**`sil fault set 1 stuck` blocks port 1's rotor end to end: a nine-row `model.FaultKinds` table and `Faults` overlay in `model.Plant`, a fault op in the engine's single inbox change with fault events before publish, `ports[n].faults` in status, the `fault.set` LAN row and CLI verb, and a supervisor `applyChange` shared with `Set` with every Phase 3.1 race test intact.**

## Performance

- **Duration:** about 15 min (start time was not recorded; estimated from the session clock)
- **Completed:** 2026-11-12T14:30Z
- **Tasks:** 1 (tracer)
- **Files modified:** 15 (6 created, 9 modified)

## Accomplishments

- Real-firmware proof: `TestFaultStuckTracer` sets `sil fault set 1 stuck` on a fan spinning at 1300 rpm; status shows `rpm 0`, `state stopped`, `faults [{stuck, {}}]` at once, the watch stream carries `{k: fault, port 1, id stuck, group mech, action set, v {}}` and a `state stopped` line, and the firmware's `Fan 1 Speed` reads 0 (duty unchanged at 0.60). Unknown kind answers `unknown_fault` (exit 1), port 9 `invalid_argument` (exit 1).
- `applyChange` extracted from `Set` in its own commit with no behaviour change; the five pinned 3.1 tests pass under `-race -count=50` before and after the fault code.
- `model.FaultKinds` freezes all nine kinds (labels, groups, params, descriptions) with init-time validation so 05-02/03/04/05/08 read it without changing rows; only `stuck` has behaviour here.
- The healthy path is bit-identical: `TestFaultHealthyPathUnchanged` compares a set-then-cleared plant against a fresh one over 10 000 ticks for a schema 1 fan and a tach fan.

## Task Commits

1. **Task 1 step 1: share Set's apply path as applyChange** - `aba90f3` (refactor, touches only engine.go and supervisor.go)
2. **Task 1 steps 2-11: stuck fault end to end** - `9abc0e5` (feat)

**Plan metadata:** committed with this SUMMARY (docs: complete plan)

## Files Created/Modified

- `internal/model/faults.go` - FaultKinds table, Fault/Faults/FaultChange with pure Set/Clear/ClearAll
- `internal/model/plant.go` - Plant.faults/eff, SetFaults, fault-aware advance wrapper (3 call sites)
- `internal/engine/engine.go` - ApplyResult, Engine.Do, FaultOp, PortFaults, fault branch of handleApply, emitFault, PortState.Faults
- `internal/events/events.go` - `fault` kind, Group and Action fields
- `internal/control/control.go`, `operations.go` - fault wire types, PortStatus.Faults, HistoryResult fault fields (declared for 05-09), SetFault, `fault.set` row
- `internal/supervisor/supervisor.go`, `faults.go` - applyChange, errRestartGap, SetFault, parseFaultSet, faultResult, statusFrom faults
- `internal/apperr/codes.go` - `unknown_fault`
- `internal/cli/cli.go` - `sil fault set` with help generated from the table; `fault` listed in `watch --kind` help
- Tests: `internal/model/faults_test.go`, `internal/engine/faults_test.go`, `internal/supervisor/faults_test.go`, `internal/control/control_test.go`, `e2e/faults_test.go`

## Decisions Made

- Followed the plan's decisions (A1, A3, A6, A8, D-20, D-21). Params for `late_start`, `degraded`, `wrong_ppr`, `intermittent` are fixed as in assumption A1 and are CLI/JSON surface from now on.
- A bad port reports `known` as the string `"1..N"` in the error detail (the plan asked only to name the known ports).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical functionality] Added engine and supervisor unit tests**
- **Found during:** Task 1
- **Issue:** The plan listed only model tests and the e2e; the engine fault op (events before publish, snapshot copies, replacement events), `parseFaultSet` validation and the restart-gap refusal (D-21) had no direct unit test.
- **Fix:** Added `internal/engine/faults_test.go` and `internal/supervisor/faults_test.go` (not in the plan's `files_modified`), plus `TestFaultStuckTachReads` in the model tests.
- **Verification:** all pass under `-race`; part of `make check`.
- **Committed in:** 9abc0e5

---

**Total deviations:** 1 auto-fixed (1 missing critical: test coverage)
**Impact on plan:** Additive tests only; no scope creep in production code.

## Issues Encountered

- A first run of the engine test failed because the build() edit had not applied (a Python string replace with the wrong indentation silently matched nothing while the code still compiled). The unit tests caught it before the e2e; fixed in the same task.
- `Engine.Snapshot()` returns a shallow copy of the stored snapshot, so two readers of one snapshot share fault params maps; a fresh copy is made per published snapshot, which is what the test now asserts.

## Known Stubs

- `internal/model/faults.go`: `frozen`, `no_start`, `late_start`, `degraded`, `tach_dead`, `wrong_ppr`, `intermittent` and `unplugged` are rows of the table (so they can be listed and validated) but `Plant` gives them no behaviour yet: `sil fault set 1 frozen` succeeds and shows in status and as an event, yet the fan behaves healthily. Behaviour arrives in 05-02 and the firmware-visible acceptance in 05-07. Recorded in `.planning/WINDOWS.md`.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 05-02 (model behaviour of the other eight kinds), 05-04 (lifecycle) and 05-08 (clear and list verbs) can run in wave 2; the engine already applies kind and whole-port clear ops and the model restarts a cleared stuck fan from rest.
- `control.HistoryResult` already declares `faults`, `faults_at_start`, `faults_from` for 05-09; until then they are empty/0.
- No new Go dependency; `protocol/`, `components/`, `go.mod`, `go.sum` untouched.

## Self-Check: PASSED

Verified: created files exist, both commits exist (`aba90f3`, `9abc0e5`), `make check` exit 0, `make e2e E2E_RUN=TestFaultStuckTracer` PASS, five pinned 3.1 tests green at `-race -count=50`, `grep -c 'pl.advance(' internal/model/plant.go` = 3, `unknown_fault` registered once, `git diff --stat 55a34b2 -- protocol/ components/` empty.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
