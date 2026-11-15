---
phase: 07-measuring-firmware-and-board-link
plan: 12
subsystem: fan-analyze-recovery-and-phase-gates
tags: [recovery-bands, host-leg, fake-board, quantised, docs, gates, anlz-07, meas-04, meas-05, meas-06, gap-item]
status: complete

requires:
  - phase: 07-09
    provides: "sil fan-analyze run (preflight, gap rule, .invalid output, abort behaviour)"
  - phase: 07-10
    provides: "meter-host.yaml, the host twin (SimCountSensor), the e2e meter helpers"
  - phase: 07-11
    provides: "the whole-recording threshold rule the recovery tests exercise"
  - phase: 07-13
    provides: "the firmware YAML guards"
provides:
  - "fit.CheckRecovery, fit.RecoveryRows, fit.Miss, fit.Row and the exported Phase 6 band values (internal/analyze/fit/bands.go), numerically identical to the values the test held"
  - "TestRecoveryBandsQuantised: Arctic and fan2, default seeds, FakeBoard quantising to 11 bits, in make check"
  - "TestMeterRecovery (opt-in, SIL_E2E_LONG=1) and make e2e-meter-recovery: the host-firmware leg through the real run command; reports its three recorded misses as known (gap item), fails on any other"
  - "TestMeterRecoveryKnownMisses: the known-miss classification pinned without a board (runs in make e2e)"
  - "analyze/README.md 'Measuring a fan' and README.md fan-analyze run, with placeholders only"
  - "ARCHITECTURE.md 'Phase 7 corrections'"
affects: [phase-8, phase-7.1, f-01-gap-plan]

actuals:
  tokens: 9356     # chars/4 over the added lines outside .planning/ in plan_head_before..HEAD (the plan estimated 80000)
  tasks: 3
  commits: 4       # MEASURED: git rev-list --count ${PLAN_HEAD_BEFORE}..HEAD, before this summary's own commit
plan_head_before: 141566222db3bbcda0369bedac4f67cf1d2856fb
plan_head_after: afa11aa90c3853ace80f3f7a43b8bf527ffbb6a7

tech-stack:
  added: []
  patterns:
    - "Every leg of the recovery regression judges with one exported function, so no leg has its own bands"
    - "A carried (maintainer-accepted) miss is reported as known and bounded by recorded error plus band, so it stays a regression signal instead of a permanent red or a silent skip"

key-files:
  created:
    - internal/analyze/fit/bands.go
    - e2e/meter_recovery_test.go
    - e2e/meter_recovery_known_test.go
  modified:
    - internal/analyze/fit/recovery_test.go
    - e2e/meter_test.go
    - Makefile
    - analyze/README.md
    - README.md
    - .planning/REQUIREMENTS.md
    - .planning/STATE.md
    - .planning/research/ARCHITECTURE.md
    - .planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "Bands moved unchanged into exported code; no band was widened, relaxed or tuned for the host leg (maintainer decision 2026-11-15, plan prohibition, RESEARCH A9)"
  - "Maintainer chose 'Gap item + diagnostic' for the host leg's three misses: the test stays an opt-in diagnostic, a gap item is opened for the host twin's count path"
  - "Known misses are reported, not skipped: TestMeterRecovery logs them as 'known (gap item)' and fails on any other miss or on a known value worse than recorded error plus its band"
  - "ANLZ-07 stays open (Partial): the host-firmware leg does not recover three of its parameters, so the requirement text is not met until the gap item closes"

requirements-completed: [MEAS-04, MEAS-05, MEAS-06, MEAS-02]
---

# Phase 7 Plan 12: Recovery bands, both ANLZ-07 legs, docs and the phase gates Summary

**The Phase 6 recovery bands are one exported check shared by the fake-board legs (plain and 11-bit quantised, in `make check`) and the opt-in host-firmware leg; the host leg misses three values and is carried as a gap item with the bands untouched, every gate is green, and MEAS-02/04/05/06 are complete while ANLZ-07 stays open.**

## Performance

- **Duration:** not timed end to end (the host leg alone ran 1231 s; `make e2e E2E_RUN=TestMeter` 263 s; `make check` about 6 to 9 min)
- **Tasks:** 3 (task 1 a tracer, task 2 TDD, task 3 gates and records)
- **Commits:** 4 measured in `plan_head_before..HEAD` (before this summary's own commit)
- **Files:** 3 created, 10 modified

## Accomplishments

- **Task 1 (tracer), `4f583cc`:** `fit/bands.go` (`CheckRecovery`, `RecoveryRows`, `Miss`, `Row`, `CurveBand`, the D-22/D-23/D-29 numbers as exported constants), `recovery_test.go` switched to it with no change of outcome at the default seeds, `e2e/meter_recovery_test.go`, the `e2e-meter-recovery` target. The first end-to-end run FAILED the gate on three values (below) and went to the maintainer as a checkpoint, as the plan requires.
- **Task 2, `00b7987`:** `TestRecoveryBandsQuantised` (Arctic and fan2, default seeds, `SetDutyBits(11)`, the same bands, nothing relaxed); `analyze/README.md` "Measuring a fan" and the `run` entry in `README.md`.
- **Task 3 (this continuation), `1ad4f7e` and `afa11aa`:** the maintainer decision applied (below), all gates run and recorded, requirements, state, findings, deferred items and the ARCHITECTURE.md "Phase 7 corrections" note committed.

## The host leg (ANLZ-07), the decision and how it is carried

Synthetic Arctic, seed 21, `meter-host.yaml` under `sil up` (ports 2 to 4 unplugged), the real `sil fan-analyze run` with preflight and gap rule on, default plan, fit against the shipped Arctic, `fit.CheckRecovery`. One run, 1231 s, a clean recording (0 holes, p99 |dt - 50 ms| = 4.4 ms). Three misses; all 22 curve points and every other parameter are within band:

| Parameter | Truth | Fitted | Band |
|---|---|---|---|
| `dynamics.coast_tau_s` | 6 | 2.53 | +/-0.9 |
| `start.delay_s` | 0.4 | 0.104 | +/-0.2 |
| `tach.noise_rpm` | 20 | 0 | +/-6 |

Hypothesis, not confirmed: `SimCountSensor` integrates the 50 ms whole-pulse frames piecewise-constant and the 5 ms host loop samples that count, aliasing against the 50 ms grid.

**Maintainer decision: "Gap item + diagnostic (Recommended)"** (record the 3 misses as known; TestMeterRecovery stays an opt-in diagnostic; bands unchanged; gap item for the host twin's count path, to be diagnosed with `SIL_E2E_KEEP_DIR`; Phase 7 can close).

**How the misses are kept from reading as a regression (the first of the two options, chosen because it keeps a signal).** `TestMeterRecovery` runs the full `fit.CheckRecovery` (through `fit.RecoveryRows`) and logs every row with truth, fitted and band. `knownRecoveryMisses` lists the three paths with the value the recorded run fitted. A missed row on that list is logged as `known (gap item)`; the test **fails** on (a) any other missed row, and (b) a known parameter whose error exceeds the recorded error plus its band (coast tau worse than 4.37 s off, start delay worse than 0.496 s off, noise worse than 26 rpm off). A known row back inside its band logs `CLEARED`, the signal to empty the list and close the gap item. `TestMeterRecoveryKnownMisses` pins that classification without a board (four subtests: the recorded run, another parameter missing, a known miss getting worse, a known miss clearing). The host leg stays opt-in: it is not in `make check`, and the default `make e2e` runs only the instant classification test while `TestMeterRecovery` skips without `SIL_E2E_LONG`. No band, tolerance, plan or fit rule was changed.

The host leg was **not rerun**: the change only reclassifies how the existing rows are reported, and the classification is unit-tested against the recorded numbers. The recorded run did not keep its recording, so the gap item's first step is one `SIL_E2E_KEEP_DIR=<dir> make e2e-meter-recovery`.

## Gate results

| Gate | Result |
|---|---|
| `make test-cpp-image` | exit 0 (protocol 140 passed, txcap 66 passed, sim_count 33 passed) |
| `make e2e E2E_RUN='TestMeter'` | exit 0, 263 s: TestMeterHostRun, TestMeterContract, TestMeterHostFailsafe, TestMeterStrayConnection, TestMeterRecoveryKnownMisses PASS; TestMeterRecovery SKIP (opt-in) |
| `ANALYZE_SECRETS=example make analyze-firmware-offline-check` | exit 0 (offline rebuild succeeded) |
| `git diff --exit-code go.mod go.sum` | exit 0 (no dependency added) |
| bench-gated tests without the env | all `TestBench*` SKIP, exit 0 |
| `make check` | first run FAILED `TestFanAnalyzeRunDeadLink` (load flake, below); rerun exit 0 |
| `make e2e-meter-recovery` | ran once (Task 1): FAIL on the three misses above, now carried as a gap item; not a green gate, by the maintainer's decision |

## Deviations from Plan

**1. [Maintainer decision] The host leg is not a passing gate.** The plan's truth and acceptance criterion ("TestMeterRecovery passed via `make e2e-meter-recovery`") are not met; the maintainer chose "Gap item + diagnostic". Carried as `knownRecoveryMisses`, the gap item and the findings section. Bands unchanged.

**2. [Rule 3 - out-of-scope flake, not fixed] `TestFanAnalyzeRunDeadLink` failed once in the first `make check`** (`analyze_run_test.go:827/832`, no `.invalid` kept: the 400 ms stale timeout fired before the first complete segment while `internal/cli` took 345 s under load). Passes alone ten times with `-race` and the second full `make check` was green. Logged in `deferred-items.md`; 07-12 changed no `internal/cli` file. The known engine and supervisor flakes did not appear.

**3. [Scope] `e2e/meter_test.go` is touched** (7 lines, `meterUp` takes extra args for the seed) beyond the plan's file list; Task 1, `4f583cc`.

## Requirements

- **MEAS-04, MEAS-05, MEAS-06: complete** (all declaring plans done; offline rebuild gate green, contract tests green, `run` documented and exercised end to end on the sim).
- **MEAS-02: marked complete with an explicit note:** the "on boot" clause has **code-path and guard evidence only** (`FanMeter::setup` as the boot trigger, the 07-13 firmware YAML guards, a first-boot flash audit with 0 writes). S4a (`TestBenchFailsafeBoot`) and the second-boot flash audit were deferred permanently by the maintainer (07-07, 2026-11-15); the disconnect clause is met on the host twin and by `run`'s explicit X. The milestone audit should list the boot clause as not measured on hardware.
- **ANLZ-07: left OPEN (Partial).** Its text says the fitter recovers known parameters from synthetic fans measured through the sim, on the fake board **and** through the host firmware. The fake-board legs pass; the host-firmware leg does not recover coast tau, start delay or noise. It closes when the host leg passes the unchanged Phase 6 bands (gap item "host-twin count path").
- MEAS-01 and MEAS-03 were already complete.

## Open items handed on

- **Gap item: host-twin count path** (`deferred-items.md`, STATE.md Pending Todos): diagnose with `SIL_E2E_KEEP_DIR`; done when the host leg passes the unchanged bands and `knownRecoveryMisses` is empty.
- **F-01 gap plan, decimal phase 7.1, Phase 8 routes:** unchanged, in STATE.md Pending Todos.
- **Open maintainer question (07-11, F-02 residual), unanswered:** the real Arctic's `stop.duty` and `start.duty` are still `unobservable`. Options: fold into 7.1 (orchestrator recommends), a joint probe in `Identify`, or keep the stand-ins until Phase 8. Recorded in STATE.md Pending Todos.

## Known Stubs

None.

## Threat Flags

None. The docs carry placeholders only (no board address, key, SSID or MAC); `go.mod` and `go.sum` are unchanged; the bands are shared by both legs and were not changed (T-07-32, T-07-33, T-07-SC mitigated).

## Self-Check: PASSED

- Files exist: `internal/analyze/fit/bands.go`, `e2e/meter_recovery_test.go`, `e2e/meter_recovery_known_test.go`, this summary.
- Commits exist: `4f583cc`, `00b7987`, `1ad4f7e`, `afa11aa`.
