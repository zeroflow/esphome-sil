---
phase: 05-fault-injection
plan: 03
subsystem: fault-injection
tags: [go, validation, boundaries, json-api, kong, race-test, error-codes]

requires:
  - phase: 05-fault-injection
    provides: "05-01 SetFault/applyChange/parseFaultSet and the fault.set row; 05-08 ClearFault, Faults, fault.clear and sil fault clear/list"
provides:
  - "Pinned refused-input contract of the fault API (registered code, exit class 1, detail keys, nothing applied)"
  - "Boundary tests built from model.FaultKinds: min, max and one representable step outside for every param"
  - "Pinned set/update/replace/no-op rules, clear forms, restart-gap and shutdown answers, and a -race test of fault ops with Set and SimRestart"
  - "Fault JSON rows that never answer null for a list or params object, whatever the Control returns"
  - "sil fault grammar, misuse, help and error pass-through tests with fakeControl SetFault/ClearFault/Faults"
affects: [05-05, 05-09, 05-06, 05-07]

actuals:
  tokens: 13100
  tasks: 2
  commits: 2
plan_head_before: b7988b15b661328c2e3619443fd8206504c14df5
plan_head_after: 17dc616f0ab7dee7f71e8fcd7833199f114ab403

tech-stack:
  added: []
  patterns:
    - "Boundary cases iterate model.FaultKinds and branch on FaultParam.Integer, so a changed table row keeps its boundaries tested"
    - "The JSON handler is the choke point that enforces the never-null list contract (wire() on the three fault results)"
    - "Mutation spot checks (flip a bound, drop the duplicate-key check) prove the new tests fail when the code is wrong"

key-files:
  created: []
  modified:
    - internal/supervisor/faults_test.go
    - internal/control/control.go
    - internal/control/operations.go
    - internal/control/control_test.go
    - internal/cli/cli_test.go

key-decisions:
  - "Never-null replies are enforced in the control handlers (FaultResult.wire, FaultsResult.wire), not left to each Control implementation"
  - "Wrong-port detail keeps known as the string 1..N that 05-01 ships; the tests pin the key and the range text, not a list form"
  - "CLI tests were added to internal/cli/cli_test.go (the plan's artifact path) rather than a new file"

patterns-established:
  - "Refusal tests assert code, exit class 1, required detail keys and an untouched engine in one table"
  - "Race test tolerates exactly one answer for a fault set during a restart (engine_failed with restarting true) and none for clear or Set"

requirements-completed: [FAULT-07, FAULT-06]

coverage:
  - id: D1
    description: "Every refused fault input answers a registered code with exit class 1 and the documented detail keys, and nothing is applied"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestSetFaultValidation,TestFaultAPIEndToEnd,TestClearFaultForms"
        status: pass
    human_judgment: false
  - id: D2
    description: "Every param of every kind is accepted at its min and max and refused one representable step outside; Integer params refuse a non-whole value with invalid_argument before the range check"
    requirement: FAULT-06
    verification:
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestSetFaultBoundaries"
        status: pass
    human_judgment: false
  - id: D3
    description: "Set, update, replace and no-op replies and fault events, clear forms, activation and port order of lists"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestSetFaultRules,TestSetFaultEvents,TestClearFaultForms,TestFaultsList"
        status: pass
    human_judgment: false
  - id: D4
    description: "Restart gap (set refused with restarting true, clear succeeds empty), shutdown (stopping) and concurrency with Set and SimRestart under -race"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/supervisor/faults_test.go#TestFaultGapAndStopping,TestFaultRaceWithSetAndSimRestart (-race -count=20)"
        status: pass
    human_judgment: false
  - id: D5
    description: "Fault JSON rows refuse malformed bodies (unknown field, wrong type, over 64 KiB) with invalid_argument before the Control, accept an empty clear body, and never answer null lists"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/control/control_test.go#TestFaultHandlers,TestFaultClientRoundTrip"
        status: pass
    human_judgment: false
  - id: D6
    description: "sil fault set/clear/list grammar: params as typed, misuse refused before any request, clear forms, help from the table, server errors keep code and exit class"
    requirement: FAULT-07
    verification:
      - kind: unit
        ref: "internal/cli/cli_test.go#TestFaultCmdSendsParamsAsTyped,TestFaultCmdMisuse,TestFaultCmdClearForms,TestFaultCmdList,TestFaultCmdHelpListsKinds,TestFaultCmdServerErrorsPassThrough,TestWatchHelpNamesEveryEventKind"
        status: pass
    human_judgment: false

duration: 5min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 03: Fault API Refusals, Boundaries and Edge Cases Summary

**The fault API's refused-input contract is pinned end to end: every bad port, kind, key, number and range answers a registered code with exit class 1 and changes nothing, every table bound is tested at and one representable step beyond its edge, and set, clear, gap, shutdown and race behaviour is fixed by tests across supervisor, JSON rows and `sil fault`.**

## Performance

- **Duration:** about 5 min of execution (measured from the first pin guard; plan reading came before)
- **Started:** 2026-11-12T14:52:28Z
- **Tasks:** 2
- **Files modified:** 5 (4 test files, 2 production files)

## Accomplishments

- **Refusal contract (FAULT-07):** `TestSetFaultValidation` covers unknown kind, missing kind, port 0, negative and too-high ports, param on a param-less kind, unknown param, every non-number form (abc, 0x1, NaN, Inf, 1e999, empty, null, true, array, object), non-whole ppr in and out of range, and out-of-range values. Each asserts code, exit class 1, detail keys and that no port gained a fault. A 40-round loop proves keys are validated in sorted order, so the first error never depends on map order.
- **Boundaries (FAULT-06):** `TestSetFaultBoundaries` iterates `model.FaultKinds`. Non-Integer params refuse `Nextafter(min, -inf)` and `Nextafter(max, +inf)` with `value_out_of_range`; ppr refuses 0 and 17 the same way and the non-whole values (2.5, the float steps) with `invalid_argument`, pinning 05-01's check order. A mutation of the max check (`>=`) made it fail on `late_start` as intended.
- **Rules and events:** set, identical re-set (`changed: []`, no event), update keeping list position, replace (`[{old replaced},{new set}]`), defaults on a set without params; the fault event stream shows set, clear with reason replaced then set, update, and nothing for no-ops or refusals.
- **Clear forms, list, gap, shutdown, race:** whole port clears in activation order, clear-all in port order, catalog equals the table field by field, gap answers engine_failed with `restarting: true` (set) or empty success (clear), shutdown answers stopping for both, and a four-port fault/Set/SimRestart race test is clean under `-race -count=20`.
- **JSON rows and CLI:** `TestFaultHandlers` pins invalid_argument for unknown fields, string/fractional port, non-object params, empty or non-JSON set body and 64 KiB bodies, and the empty clear body; `TestFaultClientRoundTrip` pins paths and bodies; `TestFaultCmd*` pin params as typed, misuse before any request, clear forms, help read from the table, and error pass-through (exit 1, 1, 1, 2).

## Task Commits

1. **Task 1: refusal, boundary, rule, gap and concurrency matrix** - `509de7a` (test)
2. **Task 2: JSON rows and CLI, plus the never-null reply fix** - `17dc616` (feat)

**Plan metadata:** recorded in the docs commit that follows this SUMMARY.

## Files Created/Modified

- `internal/supervisor/faults_test.go` - nine new tests over the existing harnesses (TestFaultAPIEndToEnd, TestSetFaultValidation, TestSetFaultBoundaries, TestSetFaultRules, TestSetFaultEvents, TestClearFaultForms, TestFaultsList, TestFaultGapAndStopping, TestFaultRaceWithSetAndSimRestart); 05-01 and 05-08 tests kept
- `internal/control/control.go` - `faultsWire`, `FaultResult.wire`, `FaultsResult.wire`
- `internal/control/operations.go` - the three fault handlers reply through `wire()`
- `internal/control/control_test.go` - fakeControl fault methods, `TestFaultHandlers`, `TestFaultClientRoundTrip`, `serveHandler`
- `internal/cli/cli_test.go` - fakeControl `SetFault`/`ClearFault`/`Faults`, `TestFaultCmd*`, `TestWatchHelpNamesEveryEventKind`

## Decisions Made

- Enforce "faults and changed are never null" in the control handlers, so the wire contract holds for any `Control` implementation (the supervisor already honoured it).
- Keep the bad-port detail `known` as the string `1..N` that 05-01 ships; the plan text wrote `[1..n]`, so the tests pin the key and the range text only.
- Tests of the CLI live in `internal/cli/cli_test.go` to match the plan's artifact path.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical] Fault replies could carry null lists**
- **Found during:** Task 2 (TestFaultHandlers, "replies never carry null")
- **Issue:** `opFaultSet`, `opFaultClear` and `opFaults` passed the Control's result straight to JSON, so a nil `faults`, `changed`, `kinds`, `ports` or `params` went out as `null`, against the documented contract and the plan's "never null" truth. The real supervisor never returned nil, so no live path was affected.
- **Fix:** `FaultResult.wire()` and `FaultsResult.wire()` (copying, input untouched) applied in the three handlers.
- **Files modified:** internal/control/control.go, internal/control/operations.go
- **Verification:** TestFaultHandlers and TestFaultClientRoundTrip, `make check`
- **Committed in:** 17dc616

---

**Total deviations:** 1 auto-fixed (1 missing critical)
**Impact on plan:** Small and contained; no scope creep. Everything else the tests asserted already held in 05-01/05-08 code, so `internal/supervisor/faults.go` and `internal/cli/cli.go` needed no change.

## Issues Encountered

None blocking. Observation, not changed: the fault body readers use `dec.Decode` once, so a valid first JSON value followed by trailing text is accepted (as `opSet` already does); a body over 64 KiB is refused only when the cut-off makes the JSON invalid. Both are consistent with the existing rows and the T-05-08 mitigation as written.

## Known Stubs

None.

## Threat Flags

None. No new endpoints or trust boundaries; T-05-08, T-05-09 and T-05-11 mitigations are now pinned by tests.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The fault API edges are fixed, so the page (05-05) and the history/refusal work (05-09) can rely on the codes, the reply shape and the gap behaviour.
- No blockers. `internal/engine`, `internal/events` and `internal/model` needed no change.

## Self-Check: PASSED

- `internal/supervisor/faults_test.go`, `internal/control/control_test.go`, `internal/cli/cli_test.go`, `internal/control/control.go`, `internal/control/operations.go` exist.
- Commits `509de7a` and `17dc616` exist on `claude/main`.
- `make check` green; `go test -race -count=20` of the fault race test, TestSetAndSimRestartKeepRecordAndEngineEqual and TestSetRollbackDoesNotRaceSet green.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
