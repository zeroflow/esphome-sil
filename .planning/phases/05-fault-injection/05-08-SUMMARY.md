---
phase: 05-fault-injection
plan: 08
subsystem: fault-injection
tags: [go, control-operations, kong, fault-clear, fault-catalog, csrf, e2e]

requires:
  - phase: 05-fault-injection
    provides: "05-01 applyChange, errRestartGap, SetFault, FaultOp/ApplyResult, model.FaultKinds, fault.set row and FaultCmd"
provides:
  - "sil fault clear [PORT [KIND]] and the fault.clear LAN row (POST /api/v1/faults/clear)"
  - "sil fault list and the faults LAN row (GET /api/v1/faults): catalog from model.FaultKinds plus active faults per port"
  - "supervisor ClearFault on the shared applyChange (nil record, restart gap is a quiet success) and Faults"
  - "control.NewFaultCatalog, the single catalog builder for the page key bank (05-05) and tests"
affects: [05-03, 05-05, 05-06, 05-07, 05-09]

actuals:
  tokens: 7300
  tasks: 2
  commits: 2
plan_head_before: a6e457bc4c86ef6d2ccc8addf22e9b3f30367e1a
plan_head_after: 9e3e7100163961a82baa27754abc104a0d0a7f5d

tech-stack:
  added: []
  patterns:
    - "Clear is idempotent for test teardown: an inactive kind, a healthy port and a repeated clear all exit 0 with changed []"
    - "One parser per verb outside inMu (parseFaultClear beside parseFaultSet, shared badFaultPort), one apply path (applyChange)"
    - "A reviewed read is added to the CSRF reads map in the same task as its GET row"

key-files:
  created: []
  modified:
    - internal/control/control.go
    - internal/control/operations.go
    - internal/control/control_test.go
    - internal/supervisor/faults.go
    - internal/supervisor/faults_test.go
    - internal/cli/cli.go
    - internal/web/guard_test.go
    - e2e/faults_test.go

key-decisions:
  - "A clear in a SimRestart gap succeeds with faults [] and changed [] for each covered port, since the restart clears every fault anyway (D-21); stopping still wins"
  - "A kind without a port is expressible only on the wire; the CLI puts the port first, so the server's invalid_argument is the single guard (D-13)"
  - "badFaultPort is shared by parseFaultSet and parseFaultClear so the bad-port error and its {port, known} detail cannot drift"

patterns-established:
  - "Clear request is {port?, kind?}; an empty body means every port (opFaultClear copies opSimRestart's empty-body handling)"
  - "Faults() reads the engine snapshot like Status does, so list and status agree on a port's faults"

requirements-completed: [FAULT-07, FAULT-08]

coverage:
  - id: D1
    description: "sil fault clear 1 stuck restores port 1: reply, clear event with no reason, shaft back to 1300 rpm through the normal start logic, firmware Fan 1 Speed above 1200"
    requirement: FAULT-07
    verification:
      - kind: e2e
        ref: "e2e/faults_test.go#TestFaultStuckTracer"
        status: pass
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestClearFaultKindPortAndAll"
        status: pass
    human_judgment: false
  - id: D2
    description: "Clearing an inactive kind, a healthy port or everything twice is a quiet success with changed [] and no event; port clear and clear-all answer one entry per port in port order"
    requirement: FAULT-07
    verification:
      - kind: e2e
        ref: "e2e/faults_test.go#TestFaultStuckTracer"
        status: pass
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestParseFaultClear,TestClearFaultKindPortAndAll"
        status: pass
    human_judgment: false
  - id: D3
    description: "A fault clear in a restart gap succeeds with empty faults and changed per covered port; a shutdown answers stopping; nothing is recorded in the supervisor"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestClearFaultInARestartGapSucceeds"
        status: pass
    human_judgment: false
  - id: D4
    description: "sil fault list prints the catalog read from model.FaultKinds in table order plus the active faults per port in activation order"
    requirement: FAULT-08
    verification:
      - kind: e2e
        ref: "e2e/faults_test.go#TestFaultStuckTracer"
        status: pass
      - kind: unit
        ref: "internal/control/control_test.go#TestNewFaultCatalog; internal/supervisor/faults_test.go#TestFaultsListsCatalogAndActive"
        status: pass
    human_judgment: false
  - id: D5
    description: "fault.clear and faults are LAN rows with the exact LAN string, the CLI strings parse, and cross-origin POSTs to fault.clear are refused with no new guard code"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/control TestOperationsTable; internal/cli TestOperationsCLI; internal/web TestCSRFCoversEveryMutatingRoute"
        status: pass
    human_judgment: false

duration: 20min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 8: Fault clear and list verbs Summary

**`sil fault clear [PORT [KIND]]` and `sil fault list` with LAN rows `fault.clear` and `faults`: a clear restores the real firmware's fan through the same `applyChange` path as set, clear-all and port clear answer one entry per port, a clear in a restart gap is a quiet success, and the list prints the catalog straight from `model.FaultKinds` plus the active faults per port.**

## Performance

- **Duration:** about 20 min (start time was not recorded precisely; estimated from the session clock)
- **Completed:** 2026-11-12T14:50Z
- **Tasks:** 2 (tracer, expansion)
- **Files modified:** 8 (0 created, 8 modified)

## Accomplishments

- Real-firmware proof: `TestFaultStuckTracer` clears the stuck fault of port 1 with `sil fault clear 1 stuck`; the reply is `{ports:[{port:1,faults:[],changed:[{stuck,clear}]}]}`, the watch stream carries one clear event with no reason, status returns to 1300 rpm and the firmware's `Fan 1 Speed` reads 1294 to 1303 (above 1200). A second clear exits 0 with `changed: []` and no fault line arrives within 2 s.
- The list and the clear forms end to end: `sil fault list` prints nine kinds in table order (label, group, description, params with default/min/max/integer) equal to `model.FaultKinds`, and port 1 stuck while the other ports show `faults: []`. `sil fault clear 1` leaves a stuck port 2 alone, `sil fault clear` answers four entries in port order, and a second one answers four empty `changed`.
- `ClearFault` shares `applyChange` with `Set` and `SetFault` (nil record, `gapStands` false); `parseFaultClear` runs outside `inMu`, each error code a literal at its call site. Bad port answers `invalid_argument` naming `1..N`, an unknown kind `unknown_fault`, a kind without a port `invalid_argument`.
- `TestCSRFCoversEveryMutatingRoute` covers `fault.clear` with no new guard code; `faults` is on the reviewed read list; `recControl` counts SetFault/ClearFault as changes and Faults as none.

## Task Commits

1. **Task 1: End to end `sil fault clear 1 stuck` (tracer)** - `7eb6785` (feat)
2. **Task 2: `sil fault list` and the port/all clear forms (expansion)** - `9e3e710` (feat)

**Plan metadata:** committed with this SUMMARY (docs: complete plan)

The tracer gate ran in default mode (`end-of-phase`, automated-only verify): the tracer `<verify>` passed (`make check`, the package tests and `make e2e E2E_RUN=TestFaultStuckTracer`) before expansion started.

## Files Created/Modified

- `internal/control/control.go` - FaultClearRequest, FaultParamInfo, FaultKindInfo, PortFaultList, FaultsResult, NewFaultCatalog, Control.ClearFault/Faults, Client.ClearFault/Faults
- `internal/control/operations.go` - rows `faults` and `fault.clear`, handlers opFaults and opFaultClear (empty body is clear-all)
- `internal/supervisor/faults.go` - ClearFault, Faults, parseFaultClear, shared badFaultPort
- `internal/cli/cli.go` - FaultClearCmd, FaultListCmd under FaultCmd; HistoryCmd help names the fault fields
- `internal/control/control_test.go`, `internal/web/guard_test.go`, `internal/supervisor/faults_test.go`, `e2e/faults_test.go` - table rows and LAN string, reviewed read, recControl, unit tests, extended tracer

## Decisions Made

- Followed the plan (D-04, D-13, D-14, D-15, D-16a, D-20, D-21). The restart-gap clear answers `faults: []` for each covered port without asking the engine, as the maintainer decided on 2026-11-12.
- Refactored the bad-port error of `parseFaultSet` into `badFaultPort` so set and clear share one message and detail.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical functionality] Added unit tests for the new supervisor and control code**
- **Found during:** Task 1 and Task 2
- **Issue:** The plan listed only the table/CSRF/e2e checks; `parseFaultClear` validation, clear-all ordering, the restart-gap and shutdown behaviour, `NewFaultCatalog` and `Supervisor.Faults` had no direct unit test.
- **Fix:** Added `TestParseFaultClear`, `TestClearFaultKindPortAndAll`, `TestClearFaultInARestartGapSucceeds`, `TestFaultsListsCatalogAndActive` (internal/supervisor/faults_test.go) and `TestNewFaultCatalog` (internal/control/control_test.go). `faults_test.go` was not in `files_modified`.
- **Files modified:** internal/supervisor/faults_test.go, internal/control/control_test.go
- **Verification:** pass under `-race`; part of `make check`.
- **Committed in:** `7eb6785`, `9e3e710`

---

**Total deviations:** 1 auto-fixed (1 missing critical: test coverage)
**Impact on plan:** Additive tests only; no production scope creep.

## Issues Encountered

- A test helper `intp` already existed in `policy_test.go`; the duplicate in the new tests was removed.
- The Task 1 commit message has a garbled phrase ("kind kinds without port refused"); the code and tests are unaffected and history was not rewritten.

## Known Stubs

None added by this plan. The eight kinds without model behaviour at 05-01 are 05-02's work (already complete); nothing here stubs data into the UI.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 05-03 (refused input), 05-05 (page key bank reads `NewFaultCatalog` and the two rows), 05-06 (menu Clear) and 05-07 (acceptance) can build on `fault.clear` and `faults`. `HistoryResult` fault fields are untouched for 05-09.
- No new Go dependency; `protocol/`, `components/`, `go.mod` and `go.sum` untouched (`git diff --stat 55a34b2` over them is empty).

## Self-Check: PASSED

Verified: both commits exist (`7eb6785`, `9e3e710`); LAN string grep matches one line in control_test.go; `"faults": true` matches one line in guard_test.go; `func (s *supervisor) ClearFault(` matches one line and `s.applyChange(` appears twice in faults.go; `make check` exit 0 (TestOperationsCLI parses `fault clear 1 stuck` and `fault list`); `make e2e E2E_RUN=TestFaultStuckTracer` PASS (21 s) with the clear, restored Fan 1 Speed, no-op clear, list, port clear and clear-all steps logged.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
