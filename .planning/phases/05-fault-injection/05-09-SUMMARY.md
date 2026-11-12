---
phase: 05-fault-injection
plan: 09
subsystem: fault-injection
tags: [go, event-broker, history, fault-events, safety-valve, race-tests]

requires:
  - phase: 05-fault-injection
    provides: HistoryResult fault fields and fault events (05-01), lifecycle clears with reasons and t never decreasing with seq (05-04), ClearFault (05-08)
provides:
  - broker retains fault events by time (300 s of sim time) and folds older ones into a per-(port, kind) base
  - Broker.HistoryWithFaults and sil history / GET /api/v1/history keys faults, faults_at_start, faults_from, exact for every window the API accepts
  - Broker.FaultRoom and engine.Config.FaultRoom, the safety valve that refuses fault sets and updates with the new code fault_history_full
affects: [05-11]

actuals:
  tokens: 12100
  tasks: 2
  commits: 2
plan_head_before: 946a3bb0376a9c9ce97892fece8c4f0cf5ba640c
plan_head_after: 9449627dbbc5f07b5fc35af01fc8b6fa51a4628d

tech-stack:
  added: []
  patterns:
    - "Fault events are recorded in Publish's critical section (the one that assigns seq), so samples, faults and faults_at_start are consistent with one returned seq"
    - "Retention is by time behind a cutoff min(oldest sample t, newest sample t - FaultRetention) that never decreases; folding is never by count"
    - "The engine asks FaultRoom for a whole Change before applying any of it; a refusal applies and emits nothing"

key-files:
  created: []
  modified:
    - internal/events/events.go
    - internal/events/events_test.go
    - internal/supervisor/history.go
    - internal/supervisor/lifecycle_test.go
    - internal/supervisor/supervisor.go
    - internal/engine/engine.go
    - internal/engine/faults_test.go
    - internal/apperr/codes.go

key-decisions:
  - "D-19 as amended 2026-11-12 (Always exact): fault events kept for FaultRetention = 300 s of sim time, older ones folded into a base; from always equals the window start"
  - "A11: FaultHistoryMax = 32768 with the new registered code fault_history_full (exit 1); clears never ask, so the history never becomes inexact"
  - "The room check covers the whole Change in a pre-pass (faultAdds) before anything is applied, so a refused call leaves temperature, fans and faults untouched, not only the refused op"

requirements-completed: [FAULT-08, FAULT-11]

coverage:
  - id: D1
    description: "sil history returns faults, faults_at_start and faults_from for the window, consistent with one seq, never null, as arrays and a number in JSON"
    requirement: FAULT-11
    verification:
      - kind: unit
        ref: "internal/supervisor/lifecycle_test.go#TestFaultLifecycleHistoryResult"
        status: pass
      - kind: unit
        ref: "internal/events/events_test.go#TestFaultHistoryNeverNil,TestFaultHistorySeq,TestFaultEventJSON"
        status: pass
    human_judgment: false
  - id: D2
    description: "faults and faults_at_start equal a brute-force fold of every fault event ever published for eight windows (0, 4 s, 5 s, 120 s, 119.99 s, 150 s, 300 s, 600 s served as 300 s) including a 3000-event flood inside one window and an event exactly at the cutoff"
    requirement: FAULT-11
    verification:
      - kind: unit
        ref: "internal/events/events_test.go#TestFaultHistoryExact (W0 to W7),TestFaultHistoryWindow,TestFaultHistoryEventAtTheCutoff"
        status: pass
    human_judgment: false
  - id: D3
    description: "Retention is by time: an untouched fault stays in faults_at_start of every window from the base after 600 s, and a sample pause (restart gap) keeps every window exact; FaultRetention >= control.MaxHistoryWindow"
    requirement: FAULT-11
    verification:
      - kind: unit
        ref: "internal/events/events_test.go#TestFaultHistoryRetentionByTime"
        status: pass
      - kind: unit
        ref: "internal/supervisor/lifecycle_test.go#TestHistoryRetentionCoversTheAPI"
        status: pass
    human_judgment: false
  - id: D4
    description: "A sim restart's engine_stopped clears are in history, so a reloaded page draws the interval closed and nothing open after it"
    requirement: FAULT-08
    verification:
      - kind: unit
        ref: "internal/supervisor/lifecycle_test.go#TestFaultLifecycleHistoryClosesIntervals"
        status: pass
    human_judgment: false
  - id: D5
    description: "Safety valve: with no room a fault set or update (a replace asks for 2) is refused with fault_history_full (exit 1), nothing applied or emitted; clears, fan swap clears and engine stop clears always pass; nil FaultRoom means always room; the broker keeps clears past its cap and frees room as sim time passes"
    requirement: FAULT-11
    verification:
      - kind: unit
        ref: "internal/events/events_test.go#TestFaultHistoryCap"
        status: pass
      - kind: unit
        ref: "internal/engine/faults_test.go#TestEngineFaultHistoryFullRefusesSet,TestEngineFaultNilRoomAlwaysAccepts"
        status: pass
      - kind: unit
        ref: "internal/supervisor/lifecycle_test.go#TestFaultLifecycleHistoryFull"
        status: pass
      - kind: unit
        ref: "internal/apperr#TestRegistryMatchesCallSites"
        status: pass
    human_judgment: false

duration: 25min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 9: Exact fault history Summary

**`sil history` and GET /api/v1/history now carry `faults`, `faults_at_start` and `faults_from`, exact for every window the API accepts from a broker that keeps fault events for 300 s of sim time and folds older ones into a per-(port, kind) base, bounded by a `fault_history_full` valve that refuses new fault sets instead of ever dropping history.**

## Performance

- **Duration:** about 25 min by the session clock
- **Completed:** 2026-11-12T15:15Z
- **Tasks:** 2 (1 tracer, 1 auto)
- **Files modified:** 8 (none created; tests appended to 05-04's files)

## Accomplishments

- `events.Broker` records fault events in `Publish`'s critical section, evicts (folds) the front events whose t is below `min(oldest sample t, newest sample t - FaultRetention)` and never by count. `HistoryWithFaults` returns samples, faults, faults_at_start (sorted by seq) and `from` together with one seq; `History` is now a wrapper with its old signature.
- `supervisor.History` fills `HistoryResult.Faults`, `FaultsAtStart` and `FaultsFrom`; lists are never nil and the lifecycle clears (fan swap, sim restart) appear like any other event.
- `engine.Config.FaultRoom` is asked once per Change for the number of events its set and update ops would add (a replace asks for 2, an identical set asks nothing). With no room the Change is refused as a whole with `fault_history_full` before anything is applied or emitted; the supervisor passes `broker.FaultRoom`.
- Exactness is tested against a brute-force oracle (one shared fold over every published event) with deep equality: eight windows including the 300 s maximum, a window start exactly on a flood toggle and between two toggles, 600 s served as 300 s, a 30 s sample pause, a small cap, and an event exactly at the cutoff.
- Mutation check: folding with `<=` instead of `<` at the cutoff failed `TestFaultHistoryEventAtTheCutoff`; the first draft of the cutoff test did not catch it (no event on the cutoff), so the dedicated test was added.

## Task Commits

1. **Task 1 (tracer): exact fault history in `sil history` from a time-retained broker store** - `4e85a77` (feat)
2. **Task 2: fault_history_full safety valve** - `9449627` (feat)

Tracer gate: `human_verify_mode` end-of-phase with an automated-only `<verify>`; the verify (`make test-pkg ...` and `make check`) was run end to end after Task 1 and passed before expansion.

**Plan metadata:** committed with this SUMMARY (docs: complete plan)

## Files Created/Modified

- `internal/events/events.go` - `FaultEventKind`, `FaultRetention`, `FaultHistoryMax`, fault queue and base in `Broker`, `recordFault`, `evictFaults`, `foldFault`, `FaultRoom`, `HistoryWithFaults`, `History` wrapper, doc comments
- `internal/events/events_test.go` - `TestFaultHistoryWindow`, `Exact` (W0 to W7), `EventAtTheCutoff`, `RetentionByTime`, `Cap`, `Seq`, `NeverNil`, `TestFaultEventJSON`
- `internal/supervisor/history.go` - fills the three fault fields from `HistoryWithFaults`
- `internal/supervisor/lifecycle_test.go` - `TestFaultLifecycleHistoryResult`, `HistoryClosesIntervals`, `TestHistoryRetentionCoversTheAPI`, `TestFaultLifecycleHistoryFull` (helpers prefixed `lc`)
- `internal/supervisor/supervisor.go` - `FaultRoom: broker.FaultRoom` in the production engine config
- `internal/engine/engine.go` - `Config.FaultRoom`, `faultAdds`, the refusal at the top of `handleApply`, `ApplyResult.err`
- `internal/engine/faults_test.go` - `TestEngineFaultHistoryFullRefusesSet`, `TestEngineFaultNilRoomAlwaysAccepts` (helpers prefixed `ef`)
- `internal/apperr/codes.go` - `fault_history_full` (ExitFailed)

## Decisions Made

- Followed the plan's decisions (D-19 amended, A9, A11, D-20).
- The valve is checked for the whole Change before any op applies (the plan sketched a per-op check inside the fault branch). The supervisor sends one set op per Change, so the behaviour is the same for every current caller, and a refused call can never leave half of a mixed Change applied.
- The queue of retained events is compacted when the folded head passes half its length, so memory follows the number of retained events.

## Deviations from Plan

### Test-level and design adjustments inside the plan's intent

**1. [Plan wording] Whole-Change pre-pass instead of a per-op check**
- **Found during:** Task 2
- **Issue:** A per-op check in the fault branch would leave temperature, fan swaps and earlier fault ops of the same Change applied when a later set is refused, contradicting "nothing applied".
- **Fix:** `faultAdds` simulates the set, update and clear ops on copies of the fault sets (starting healthy for a port whose fan the Change swaps) and the room is asked once for the total before anything runs. Identical behaviour for single-op Changes; `TestEngineFaultHistoryFullRefusesSet` covers a mixed Change with a temperature.
- **Files modified:** internal/engine/engine.go
- **Commit:** 9449627

**2. [Plan wording] FaultRoom installed after harness start in the engine test**
- The shared harness builds its config without FaultRoom, so the test sets `h.eng.cfg.FaultRoom` before the first `Do` (ordered by the inbox channel send; clean under `-race`), instead of editing `engine_test.go`.

**3. [Plan wording] Window and test wording**
- `TestFaultHistorySeq` uses a 0.5 s window so the update event lands in `faults_at_start` (a 2 s window would put it in `faults`), which is what exercises the seq-versus-port ordering.

---

**Total deviations:** 0 behavioural auto-fixes, 3 design or test-level adjustments inside the plan's intent.
**Impact on plan:** None on the behaviour contract; every acceptance criterion holds.

## Issues Encountered

- The first mutation run (cutoff made more aggressive) did not fail the exactness tests because the sample ring itself bounds the cutoff at the oldest sample; the `<=` mutation exposed the real gap (no event on the cutoff), closed by `TestFaultHistoryEventAtTheCutoff`.

## Known Stubs

None.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 05-11 (page) can redraw fault marks after a reload from `faults`, `faults_at_start` and `faults_from` unconditionally, with `faults_from` the window start.
- `fault_history_full` is a new registered code (exit class 1); any CLI or page text that lists codes can show it.
- `go.mod`, `protocol/` and `components/` untouched.

## Threat Flags

None. T-05-12, T-05-13 and T-05-26 are mitigated as planned (time retention plus valve, oracle-checked exactness); T-05-27 accepted (only set flooders are refused, clears always pass).

## Self-Check: PASSED

Verified: commits `4e85a77` and `9449627` exist, `grep` of the plan's acceptance patterns matches (`FaultRoom: broker.FaultRoom`, `"fault_history_full":`, the unchanged `History` signature, `FaultRetention = 300 * time.Second`), the per-task test commands pass (including `-race -count=4` for the engine and supervisor fault tests, W0 to W7 each `--- PASS`), and `make check` exits 0.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
