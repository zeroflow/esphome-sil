---
phase: 05-fault-injection
plan: 07
subsystem: testing
tags: [go, e2e, fault-injection, esphome-host, headless-chrome, readme]

requires:
  - phase: 05-fault-injection
    provides: "fault kinds and model overlay (05-01, 05-02), lifecycle rules and fault events (05-03, 05-04), CLI and JSON rows, exact fault history (05-09), the page's bank, menu and scope marks (05-05, 05-06, 05-11)"
provides:
  - "e2e TestFaultKinds: every one of the nine kinds observed through the real firmware's Fan N Speed entity and sil status, plus the four refusal codes"
  - "e2e TestFaultLifecycle: faults kept across sil fw restart, cleared with their reasons by fan swap, sil sim restart and sil down, next sil up healthy"
  - "e2e TestWebFaults: real Chrome presses a key, clears from the menu, scope marks equal after a reload, interval closed at its engine_stopped clear before the restart gap"
  - "README section Fault injection: CLI, JSON rows, kind table, rules, lifecycle, events and history fields, safety valve, page"
affects: [05-12, phase-05-verification]

actuals:
  tokens: 10100
  tasks: 2
  commits: 4
plan_head_before: 840fdffeb55b33964807fcf0e4adcbc4d3d45faa
plan_head_after: 0613c0440717a7ae463dfef3249275b32ce691b5

tech-stack:
  added: []
  patterns:
    - "One instance per e2e test with subtests that each clear what they set; firmware-visible values polled with budgets through api_client info/watch, never fixed sleeps"
    - "The page's marks are read through the module import of plot.js (marksFor, ringFor) in the real page, compared before and after a reload"
    - "Request audit of a real-page test: same-origin plus every /api/ and /ws request matched against the LAN rows of control.Operations"

key-files:
  created:
    - e2e/web_faults_test.go
  modified:
    - e2e/faults_test.go
    - e2e/web_test.go
    - README.md

key-decisions:
  - "The restart-gap edge reads the gap sample as the last null point of the page ring's rpm series (Ring.push renders an engine's first sample marker that way) and the engine_stopped clear time from sil history, and asserts the closed interval's t1 equals that clear and lies before the gap sample"
  - "TestFaultLifecycle drives the fans again after sil fw restart (the restarted firmware boots with its fans off) and proves the kept stuck fault by status rpm 0 at duty 0.6, the kept degraded fault by Fan 2 Speed near 650"

patterns-established:
  - "Acceptance of a phase feature lives in e2e tests that observe the value where it matters (firmware entity, real restart, real browser) and log every observed value"

requirements-completed: [FAULT-02, FAULT-03, FAULT-04, FAULT-05, FAULT-06, FAULT-07, FAULT-08, FAULT-09, FAULT-10, FAULT-11]

coverage:
  - id: D1
    description: "Every fault kind as the real firmware sees it: stuck, frozen, no_start, late_start, degraded, tach_dead, wrong_ppr, intermittent, unplugged, and refused input with its registered code"
    requirement: FAULT-02
    verification:
      - kind: e2e
        ref: "e2e/faults_test.go#TestFaultKinds (make e2e E2E_RUN='TestFaultStuckTracer|TestFaultKinds')"
        status: pass
    human_judgment: false
  - id: D2
    description: "Lifecycle rules through real restarts: kept across fw restart, cleared by fan swap, sim restart and down with their reasons, next up healthy"
    requirement: FAULT-09
    verification:
      - kind: e2e
        ref: "e2e/faults_test.go#TestFaultLifecycle"
        status: pass
    human_judgment: false
  - id: D3
    description: "The real page sets a fault with a key press, clears it from the key's menu, the scope marks the interval, the marks equal after a reload and a fault active across sim restart shows an interval closed at its engine_stopped clear before the gap"
    requirement: FAULT-11
    verification:
      - kind: e2e
        ref: "e2e/web_faults_test.go#TestWebFaults"
        status: pass
    human_judgment: false
  - id: D4
    description: "README documents sil fault set/clear/list, the JSON rows, all kinds with params and effects, rules, lifecycle, event and history fields, fault_history_full and the page"
    requirement: FAULT-10
    verification:
      - kind: other
        ref: "grep -n 'sil fault set|faults_at_start|fault_history_full' README.md"
        status: pass
    human_judgment: true
    rationale: "Documentation accuracy is reviewed by a reader; the described behaviour is pinned by the e2e and unit tests of the phase, the prose itself is not asserted (T-05-23 accepted)"

duration: 62min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 07: End-to-end fault acceptance and README Summary

**All five roadmap criteria of fault injection demonstrated against the real ESPHome firmware and a real Chrome (TestFaultKinds, TestFaultLifecycle, TestWebFaults), with the Fault injection section of the README.**

## Performance

- **Duration:** 62 min
- **Started:** 2026-11-12T15:13Z
- **Completed:** 2026-11-12T16:15Z
- **Tasks:** 2
- **Files modified:** 4 (1 created)

## Accomplishments

- **Every kind through the firmware.** On the load-test fixture fan (1300 rpm at speed 60) the real firmware's Fan N Speed read: tach_dead 0 while status rpm stayed 1300 and airflow 76.47 m3/h and power 0.894 W stayed non-zero; wrong_ppr ppr=4 2612.8 (tach_rpm 2610); intermittent loss=0.5 a mean of 671 over 9 readings (peak 823, healthy 1300); degraded max_rpm=0.5 tau=2 844.1 (status rpm 851.8, airflow 50.10, power 0.252); frozen held rpm 850.45 over 25 samples while the duty went 1.0 to 0.2 and fell after the clear; no_start and late_start kept port 3 stopped and late_start started after the 2 s delay (stopped at sim 68.29 s, running at 68.74 s, duty set at 67.29 s); unplugged over degraded gave rpm/airflow/power 0 and Fan 4 Speed 0, and the replug returned rpm 648.3 with degraded still applied. The four refusals (unknown_fault, invalid_argument, value_out_of_range, unknown_key) exit 1 and change nothing; `sil fault clear` exits 0 twice.
- **Lifecycle through real restarts.** After `sil fw restart` the faults were unchanged at once and the re-driven fans read Fan 1 Speed 0 (stuck) and Fan 2 Speed 638 (degraded); `sil set port2.fan=load-test` cleared the degraded fault with reason fan_swap before the fan event, leaving port 1 stuck; `sil sim restart` cleared stuck with reason engine_stopped before `sim restarted` and `sil history` then held the set and the clear with `faults_at_start` []; `sil down` emitted the engine_stopped clear before `stopped` and the next `sil up` started healthy.
- **Real page.** A key press lit STUCK from the server's event, status showed [stuck], Fan 1 Speed reached 0 and the scope held one open mech interval; a reload gave identical marks; the lit key's menu CLEAR FAULT cleared it and closed the interval (7.14 s to 9.51 s). The restart-gap step logged: interval 2 opened at 9.57 s, closed at 9.62 s (the engine_stopped clear), gap sample at 9.72 s, nothing open, key unlit, marks equal after the second reload. Every request of the page was same-origin and a LAN row.
- **README.** New "Fault injection" section after "Fan library" with the three commands, the JSON rows, the nine-kind table (group, params with default and min..max, effect, including the seeded downward jitter of intermittent on an ideal tach), the rules, the lifecycle table, the fault event and history fields (faults_from is the window start, 300 s retention), the fault_history_full valve and the page.

## Task Commits

1. **Task 1 (tracer): every fault kind through the real firmware, plus refused input** - `a181980` (test)
2. **Task 2: lifecycle and real page tests** - `3b8b39f` (test)
3. **Task 2: README section** - `ca80dd4` (docs)
4. **Task 2 deviation: viewport for existing page tests** - `0613c04` (test)

The tracer feedback gate ran in auto/end-of-phase mode: the tracer verify (`TestFaultStuckTracer|TestFaultKinds`) was re-run end to end before expansion and passed.

## Files Created/Modified

- `e2e/faults_test.go` - TestFaultKinds, TestFaultLifecycle and their helpers (fkInst, waitFW, rpmWithin, faultKinds, faultLine)
- `e2e/web_faults_test.go` - TestWebFaults with a wfPage helper over cdptest and the LAN-row request audit
- `e2e/web_test.go` - viewport height of TestWebHold and TestWebAcceptance raised to 1308 px
- `README.md` - Fault injection section

## Decisions Made

See key-decisions in the frontmatter: how the restart-gap edge locates the gap sample and the clear time, and how the lifecycle test proves faults were kept across a firmware restart.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] USR cap tests missed the caps below the fault bank**
- **Found during:** Task 2, gate `make e2e E2E_RUN='Fault|Restart|Watch|Web'`
- **Issue:** TestWebHold and TestWebAcceptance (usr1_like_cli, usr2_long_like_cli) press the USR caps with a mouse event at the element's centre in a 1280 x 720 viewport. Since the key bank of 05-05 the port panels are taller, the caps lie below the fold and the press missed (status never showed the button down). Pre-existing since 05-05, surfaced by this plan's gate; not caused by the new tests.
- **Fix:** both tests launch Chrome at 1280 x 1308, the height TestWebFaults uses. Test-only change.
- **Files modified:** e2e/web_test.go
- **Verification:** `make e2e E2E_RUN='TestWebHold|TestWebAcceptance'` passes, and the full gate run is green
- **Commit:** 0613c04

**Total deviations:** 1 auto-fixed (1 blocking). **Impact:** test-only, no product change; the gate the plan requires is now green.

## Authentication Gates

None.

## Issues Encountered

None beyond the deviation above. Gate results: `make check` exit 0, `make test-ui` exit 0, `make e2e E2E_RUN='Fault|Restart|Watch|Web'` all 17 tests PASS (including TestFaultKinds with its five subtests, TestFaultLifecycle, TestWebFaults), `make test-contract` 7 passed. `git diff --stat 55a34b2 -- protocol/ components/` prints nothing.

## Known Stubs

None.

## Threat Flags

None. Test instances run with `--listen 127.0.0.1` (T-05-22 mitigated by the harness default); no package was installed (T-05-SC).

## Next Phase Readiness

Plan 05-12, if any remains, and the phase verification can use these tests as the demonstration of roadmap criteria 1 to 5.

## Self-Check: PASSED

- e2e/web_faults_test.go, e2e/faults_test.go, README.md and this SUMMARY exist; commits a181980, 3b8b39f, ca80dd4 and 0613c04 are in `git log`
- `grep -n 'sil fault set' README.md`, `grep -n 'faults_at_start' README.md` and `grep -n 'fault_history_full' README.md` each match
- `make e2e` acceptance lines `--- PASS: TestFaultKinds`, `--- PASS: TestFaultLifecycle`, `--- PASS: TestWebFaults` seen in the final run
