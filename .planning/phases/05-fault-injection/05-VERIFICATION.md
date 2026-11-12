---
phase: 05-fault-injection
verified: 2026-11-12T00:00:00Z
status: human_needed
score: 5/5 must-haves verified
covered_digest: "v2:sha256:750d9d89a971e92f96b5d9c5a6524265538102fc7d806c9993a05410099b6370"
covered_files:
  - .planning/phases/05-fault-injection/05-01-PLAN.md
  - .planning/phases/05-fault-injection/05-01-SUMMARY.md
  - .planning/phases/05-fault-injection/05-02-PLAN.md
  - .planning/phases/05-fault-injection/05-02-SUMMARY.md
  - .planning/phases/05-fault-injection/05-03-PLAN.md
  - .planning/phases/05-fault-injection/05-03-SUMMARY.md
  - .planning/phases/05-fault-injection/05-04-PLAN.md
  - .planning/phases/05-fault-injection/05-04-SUMMARY.md
  - .planning/phases/05-fault-injection/05-05-PLAN.md
  - .planning/phases/05-fault-injection/05-05-SUMMARY.md
  - .planning/phases/05-fault-injection/05-06-PLAN.md
  - .planning/phases/05-fault-injection/05-06-SUMMARY.md
  - .planning/phases/05-fault-injection/05-07-PLAN.md
  - .planning/phases/05-fault-injection/05-07-SUMMARY.md
  - .planning/phases/05-fault-injection/05-08-PLAN.md
  - .planning/phases/05-fault-injection/05-08-SUMMARY.md
  - .planning/phases/05-fault-injection/05-09-PLAN.md
  - .planning/phases/05-fault-injection/05-09-SUMMARY.md
  - .planning/phases/05-fault-injection/05-10-PLAN.md
  - .planning/phases/05-fault-injection/05-10-SUMMARY.md
  - .planning/phases/05-fault-injection/05-11-PLAN.md
  - .planning/phases/05-fault-injection/05-11-SUMMARY.md
  - README.md
  - e2e/faults_test.go
  - e2e/web_faults_test.go
  - e2e/web_test.go
  - internal/apperr/codes.go
  - internal/cli/cli.go
  - internal/cli/cli_test.go
  - internal/control/control.go
  - internal/control/control_test.go
  - internal/control/operations.go
  - internal/engine/engine.go
  - internal/engine/faultkinds_test.go
  - internal/engine/faults_test.go
  - internal/events/events.go
  - internal/events/events_test.go
  - internal/model/derive.go
  - internal/model/faults.go
  - internal/model/faults_mech_test.go
  - internal/model/faults_tach_test.go
  - internal/model/faults_test.go
  - internal/model/noise.go
  - internal/model/plant.go
  - internal/model/tach.go
  - internal/supervisor/faults.go
  - internal/supervisor/faults_test.go
  - internal/supervisor/history.go
  - internal/supervisor/lifecycle_test.go
  - internal/supervisor/supervisor.go
  - internal/supervisor/watch_test.go
  - internal/web/guard_test.go
  - ui/ui_test.go
  - ui/web/app.css
  - ui/web/index.html
  - ui/web/js/api.js
  - ui/web/js/app.js
  - ui/web/js/faults.js
  - ui/web/js/plot.js
  - ui/web/js/store.js
  - ui/web/js/view.js
  - uitest/bench_test.go
  - uitest/faults_test.go
  - uitest/hold_test.go
  - uitest/layout_test.go
  - uitest/marks_test.go
  - uitest/parity_test.go
  - uitest/plot_test.go
behavior_unverified: 0
overrides_applied: 0
human_verification:
  - test: "Run `SIL_UI_SHOTS=<dir> make test-ui UI_RUN=TestFaultMarksLanes` and look at the scope screenshots (wash, lane strips, flags, legend, timebase offset)"
    expected: "The legend entry for FAULT matches the wash colour, the lane strips sit under the traces, flags sit on the top edge, and the marks line up with the time axis (no visible offset)"
    why_human: "Visual alignment and legibility of canvas drawing; the automated tests assert box geometry and mark data, not how it looks (05-11 flagged this)"
  - test: "Run `make test-ui UI_RUN='TestFaultMenuApply|TestFaultMenuNarrow'` with screenshots, or open the page and press a lit fault key that has parameters"
    expected: "The parameter side menu looks right (Apply in place, Clear), fits at narrow widths and does not clip or overlap the key bank"
    why_human: "Look and layout of the side menu (05-06 flagged this)"
gaps: []
---

# Phase 5: Fault Injection Verification Report

**Phase Goal:** Developer can break a simulated fan the ways real fans break, switch each fault on and off at runtime from the CLI, the JSON API and the web page, and see when and where it was active, under fixed lifecycle rules that never leave a stale fault behind.
**Verified:** 2026-11-12
**Status:** human_needed (all five roadmap success criteria are verified; two visual checks remain)
**Re-verification:** No, initial verification

## Goal Achievement

I did not rely on the SUMMARY files. I read the model, engine, supervisor, control and page code, then re-ran the Go unit suites, two real-firmware e2e suites, the real-page e2e test and five browser tests.

### Observable Truths (ROADMAP Success Criteria)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | `sil fault set <port> <kind>` makes the firmware see stuck, frozen, late start, no start, degraded | VERIFIED | `internal/model/faults.go` has the nine-row `FaultKinds` table, and `effectiveParams` implements no_start, late_start and degraded on a clone, so base params are never edited. `plant.go` `advance` handles stuck, frozen and unplugged. Re-run: `make e2e E2E_RUN='TestFaultKinds|TestFaultLifecycle'` PASS (113 s) against the real host firmware. Observed: degraded max_rpm=0.5 gives firmware Fan 2 Speed 841.9 with status airflow 50.1 and power 0.252; frozen holds 850.46 over 25 samples while duty goes 1.0 to 0.2; no_start stays at 0 rpm at duty 0.6; late_start start_duty=0.5 stays stopped at duty 0.5, delay_s=2 starts 0.45 s after the duty is set; stuck gives firmware Fan 1 Speed 0 |
| 2 | Tach and wiring faults behave like the real failure (dead tach with fan spinning, wrong ppr scaled by ppr/2, intermittent pulse loss, unplug and replug) | VERIFIED | `plant.go` `tachScale` and `keepPulses` act on the tach path only, so the shaft, airflow and power stay as they are. e2e: tach_dead shows status rpm 1300, airflow 76.47 m3/h, power 0.894 W, tach_rpm 0 and firmware Fan 1 Speed 0. wrong_ppr ppr=4 gives tach_rpm 2610 and firmware 2587.5 (2x, status rpm unchanged). intermittent loss=0.5 gives a firmware mean of 648 over 9 readings, peak 842. unplugged gives rpm, airflow and power 0 and firmware 0. After a replug rpm is 648.4 and the degraded fault still applies |
| 3 | `sil fault set/clear/list` and matching JSON rows set, clear and list per port; refused input gets a registered error code; faults show in `sil status`; every change emits a `fault` event | VERIFIED | `internal/control/operations.go` registers `faults`, `fault.set` and `fault.clear` as LAN rows, which puts them under the existing parity and CSRF guard tests (`internal/web/guard_test.go` passes). `internal/cli/cli.go` has the `FaultCmd` set, clear and list verbs. `supervisor/faults.go` `parseFaultSet` and `parseFaultClear` validate against the table. The codes `unknown_fault`, `invalid_argument`, `value_out_of_range`, `unknown_key` and `fault_history_full` are in `apperr/codes.go`. `engine.emitFault` emits a `fault` event for each change before publish, and `ports[n].faults` is in the status. e2e `refused` subtest: all four codes exit 1 and leave the faults as they were. The lifecycle test shows the watch stream carries fault lines |
| 4 | Lifecycle: kept across `sil fw restart`, cleared by `sil sim restart` and `sil down`, cleared with a `fault` event when that port's fan is swapped | VERIFIED | `engine.go` clears on a fan swap (reason `fan_swap`, also for a replug of the same fan id) and on engine stop (reason `engine_stopped`). `TestFaultLifecycle` PASS against the real firmware. fw restart: faults kept `[[stuck] [degraded] [] []]`, no fault event, and the firmware still reads 0 for stuck and 643.9 for degraded. Fan swap on port 2: the degraded clear with reason `fan_swap` comes before the fan event and port 1 stays stuck. sim restart: the stuck clear with reason `engine_stopped` comes before `sim restarted`, status is empty, `faults_at_start` is `[]`. down: cleared, and the next `up` starts healthy. Unit tests `TestFaultLifecycle*` and `TestFaultRaceWithSetAndSimRestart` pass |
| 5 | On the web page faults are set and cleared per port through the same API; each port's scope marks the intervals in which a fault was active | VERIFIED (visual look needs a human, see below) | `ui/web/js/faults.js` calls only `call("faults" / "fault.set" / "fault.clear")` through `api.js`, and the key bank is built from the catalog. `plot.js` draws wash, lanes and flags from `fault` events and the exact history (`faults`, `faults_at_start`, `faults_from`). `make e2e E2E_RUN=TestWebFaults` PASS against the real server and page: a key press sets the fault (status `[stuck]`, firmware 0, scope marks the interval), a reload reproduces the same marks, a menu clear closes the interval at 9.19 s (opened 6.83 s), and a sim restart closes it with the `engine_stopped` clear. Browser tests `TestFaultMarksLive`, `TestFaultMarksReload`, `TestFaultKeyLitOnlyFromServer`, `TestFaultMenuApply` and `TestFaultMenuClear` PASS |

**Score:** 5/5 truths verified, 0 present but behavior-unverified. The invariants in truths 1, 2 and 4 are state transitions and cleanup rules, and each is covered by a passing behavioral test run through the real firmware, so none rests on symbol presence alone.

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `internal/model/faults.go` | Fault table, set and clear rules, effective params | VERIFIED | 401 lines, substantive. The table is validated in `init()` and read by validation, the catalog, the CLI help and the key bank |
| `internal/model/plant.go`, `tach.go`, `derive.go`, `noise.go` | Overlay, tach faults, derived values | VERIFIED | `SetFaults`, `advance`, `tachScale` and `keepPulses` are wired; the healthy path skips the fault branches instead of multiplying by 1 |
| `internal/engine/engine.go` | `FaultOp`, `ApplyResult`, fault events, lifecycle clears, history valve | VERIFIED | `emitFault` is called from the fault ops, the swap path and the stop path |
| `internal/supervisor/faults.go`, `supervisor.go` | `SetFault`, `ClearFault`, `Faults` and the shared `applyChange` | VERIFIED | Wired through `control.Control`. A set in a restart gap is refused, and a clear in a gap succeeds as a no-op |
| `internal/control/operations.go`, `control.go` | `faults`, `fault.set` and `fault.clear` rows | VERIFIED | LAN rows, covered by the parity and guard tests |
| `internal/cli/cli.go` | `sil fault set/clear/list` | VERIFIED | Help lists the kinds from `model.FaultKinds` |
| `internal/events/events.go`, `supervisor/history.go` | Fault events, retention, exact fault history | VERIFIED | Retention is 300 s by time with a base fold, and `FaultRoom` is the safety valve |
| `ui/web/js/faults.js`, `plot.js`, `store.js`, `app.js`, `api.js` | Key bank, menu, marks, API calls | VERIFIED | The page is a pure client; DOM is built with `createElement` and `textContent` |
| `README.md` | Fault injection section | VERIFIED | The section covers the CLI, the API rows, the error codes and the kind table |

### Key Link Verification

| From | To | Via | Status |
|------|----|-----|--------|
| CLI `fault set` | firmware | `client.SetFault`, `/api/v1/faults/set`, `supervisor.SetFault`, `applyChange`, `Engine.Do`, `Plant.SetFaults`, bus frames | WIRED (e2e firmware readings) |
| Engine fault change | `sil watch` and page | `emitFault`, broker `Publish`, `/ws` | WIRED (e2e watch lines, UI tests) |
| Fan swap, sim restart and down | Fault clear events | engine swap path and `Stop` path, reasons `fan_swap` and `engine_stopped` | WIRED (e2e lifecycle) |
| Page key and menu | API | `faults.js`, `api.js` `call("fault.set" / "fault.clear")` | WIRED (`TestWebFaults`) |
| Page scope | Fault marks | live `fault` frames, `GET /api/v1/history` faults, `plot.js` `foldFault` | WIRED (live and reload marks are equal) |

### Data-Flow Trace (Level 4)

| Artifact | Data | Source | Real data | Status |
|----------|------|--------|-----------|--------|
| Key lit state | `ports[n].faults` | Engine snapshot, `plant.Faults()` | Yes (server state only, no local optimistic state) | FLOWING |
| Scope marks | `fault` events and history | Broker events | Yes | FLOWING |
| Status `tach_rpm`, `airflow_m3h`, `power_w` under faults | Plant derive | Plant model | Yes (e2e values above) | FLOWING |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Go unit suites | `go test -count=1 ./internal/...` | all packages ok, including model, engine, supervisor, control, events, cli and web | PASS |
| `gofmt -l .` | | no output | PASS |
| Real-firmware kinds and lifecycle | `make e2e E2E_RUN='TestFaultKinds\|TestFaultLifecycle'` | PASS (113 s) | PASS |
| Real page against the real server | `make e2e E2E_RUN='TestWebFaults'` | PASS (14 s) | PASS |
| Browser tests | `make test-ui UI_RUN='TestFaultMarksLive\|TestFaultMarksReload\|TestFaultKeyLitOnlyFromServer\|TestFaultMenuApply\|TestFaultMenuClear'` | PASS | PASS |

### Probe Execution

Step 7c: SKIPPED. No PLAN declares a probe-based check, and `scripts/*/tests/probe-*.sh` does not exist in this repo.

### Requirements Coverage

All ten phase IDs are marked `[x]` and `Complete` in REQUIREMENTS.md. None is orphaned: no other FAULT row maps to Phase 5 outside this list.

| Requirement | Description | Status | Evidence |
|-------------|-------------|--------|----------|
| FAULT-02 | Stuck/blocked and frozen | SATISFIED | e2e: stuck gives firmware 0; frozen holds 850.46 while the duty changes |
| FAULT-03 | Late start and no start | SATISFIED | e2e `start` subtest |
| FAULT-04 | Tach dead, wrong ppr, intermittent loss | SATISFIED | e2e `tach` subtest |
| FAULT-05 | Unplug and replug | SATISFIED | e2e `unplugged` subtest |
| FAULT-06 | Degraded with parameters | SATISFIED | e2e: max_rpm=0.5 tau=2 gives 850 rpm and half the airflow |
| FAULT-07 | `sil fault set/clear/list`, JSON rows, registered codes | SATISFIED | `operations.go`, `cli.go`, `codes.go`; e2e `refused` subtest |
| FAULT-08 | Faults in status, `fault` event in watch | SATISFIED | status `faults`, e2e watch lines |
| FAULT-09 | Lifecycle rules | SATISFIED | e2e `TestFaultLifecycle`, 4 subtests |
| FAULT-10 | Web switching through the same API | SATISFIED | `faults.js` and `api.js`; `TestWebFaults` |
| FAULT-11 | Scope marks when a fault was active | SATISFIED | `plot.js`, `TestWebFaults`, `TestFaultMarks*` |

### Anti-Patterns Found

I grepped the files changed since the plan head before 05-01 (46 non-planning files) for `TBD`, `FIXME` and `XXX`. There are no unreferenced debt markers, and no stub or placeholder return reaches output.

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| `ui/web/js/plot.js` | 385-402 (`drawFlags`) | WR-01: a flag older than the window start is drawn at the left edge (`Math.max(f.t, xmin)`) | Warning | Confirmed in code. For about 2 s (60 to 62 s of retention) a stale triangle and label appear at the window start. The intervals themselves are clipped correctly, so criterion 5 holds. Cosmetic |
| `internal/control/operations.go` | 301-319 (`opFaultClear`) | WR-02: `null`, `{}` and trailing junk after the first JSON value are accepted as "clear every port" | Warning | Confirmed in code. The documented empty-body rule is intended, but a malformed non-empty body clears every port. It does not violate a success criterion, since no criterion lists such a body as refused input. Worth tightening |
| `internal/model/faults.go`, `internal/events/events.go`, `internal/control/control.go` | various | IN-01: stale "behaviour comes with plan 05-0x" comments | Info | Comments misstate current behaviour |
| `internal/events/events.go` | 324-326 | IN-02: no fault history is served while the sample ring is empty | Info | Affects roughly the first 100 ms of an engine |
| `ui/web/js/app.js`, `plot.js` | | IN-03 to IN-05: marks stay hidden if the socket drops during the join, test helpers exported from production modules, unescaped selector strings | Info | Cosmetic or robustness only |

`05-REVIEW-DISPOSITION.md` still lists all seven findings as `open`. Both warnings are recommended for a fix before ship, but neither is a gap against the phase goal.

### Notes

- `TestStalledBodyIsClosed` (Phase 3, `internal/web`) passed in my full `go test ./internal/...` run. The orchestrator saw it flake once under load, so it is not a Phase 5 regression.
- `deferred-items.md` records the header at 1024 to 1279 px scrolling sideways. It predates Phase 5, the fault bank does not cause it, and it is not a goal gap.
- I did not run the full `make test-ui` or `make test-contract` suites. The 05-07 summary claims they pass, and I only spot-checked the fault tests listed above.

### Human Verification Required

#### 1. Scope marks look (05-11)

**Test:** `SIL_UI_SHOTS=<dir> make test-ui UI_RUN=TestFaultMarksLanes`, then view the screenshots.
**Expected:** The FAULT legend swatch matches the wash colour, the lane strips sit under the traces, flags sit on the top edge, and the marks line up with the time axis without a visible timebase offset.
**Why human:** This is canvas rendering. The tests assert box geometry and mark data, not how it looks.

#### 2. Parameter side menu look (05-06)

**Test:** `make test-ui UI_RUN='TestFaultMenuApply|TestFaultMenuNarrow'` with screenshots, or press a lit key that has parameters on the live page.
**Expected:** The menu (Apply in place, Clear) looks right, fits at narrow widths and does not overlap the key bank.
**Why human:** Visual layout.

### Gaps Summary

No gaps. All five roadmap success criteria and all ten requirement IDs are backed by code I read and by tests I re-ran against the real firmware and the real page. The status is `human_needed` only because of two visual checks that the executors flagged and that grep or geometry tests cannot settle. WR-01 and WR-02 are real, confirmed defects of warning severity, and they should be fixed or accepted in `05-REVIEW-DISPOSITION.md`.

---

_Verified: 2026-11-12_
_Verifier: Claude (gsd-verifier)_
