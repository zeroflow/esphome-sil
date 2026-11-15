---
phase: 07-measuring-firmware-and-board-link
plan: 07
subsystem: bench-spikes
tags: [bench, fail-safe, esp32-c6, native-api, flash-audit, meas-01, meas-02]
status: complete

requires:
  - phase: 07-06
    provides: "benchMeter, S0.json, 07-SPIKES.md S0..S3, S5, S6, the run defaults"
  - phase: 07-13
    provides: "TestFirmwareConfig guards on the fail-safe wiring and the no-flash rules"
provides:
  - "internal/analyze/measure/bench_failsafe_test.go: TestBenchFailsafeDisconnect, Abort, Silent, StrayConnection, FlashAudit (pass on the real board), TestBenchFailsafeBoot (deferred, skips without the env), TestBenchHelperClient"
  - "07-SPIKES.md complete: S4 rows with measured latencies, S4a deferred (maintainer), Decisions section, open items for 07-FINDINGS"
  - "the fail-safe on client loss shown on hardware: kill, abort and silent link"
affects: [07-08, 07-09, 07-12]

actuals:
  tokens: 18700
  tasks: 3
  commits: 5
plan_head_before: bb10a714c92e362ec85af38f119e17cadafc3f2b
plan_head_after: b4a0a3eec57fd9e5b5bfd51894421ed7297295a1

tech-stack:
  added: []
  patterns:
    - "The S4 limits are judged on the applied level k the board reports in its own records, not on what the fan does with it"
    - "A bench test that depends on a human stimulus detects the missing stimulus itself and fails with a message that tells a missed cycle from a missed detection"

key-files:
  created:
    - internal/analyze/measure/bench_failsafe_test.go
    - .planning/phases/07-measuring-firmware-and-board-link/07-07-SUMMARY.md
  modified:
    - .planning/phases/07-measuring-firmware-and-board-link/07-SPIKES.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "S4 fan-speed limits are judged on the applied level k (maintainer chose 'Judge applied level' after S4b failed as written on the fan's own spin-up of about 10 s)"
  - "S4a boot and the second-boot flash audit are permanently deferred by the maintainer: 'Not at the board. Mark as permanent deferred'"
  - "No Wi-Fi-loss trigger (D-18, OQ2-WIFI): the silent link is bounded by the keepalive path, 143.6 s measured against 155 s"
  - "No overlapped-record loss insurance (D-15, OQ3): S2 lost no record in 47,840"
  - "Counts are sufficient (MEAS-07 not needed); 50 ms x 10 stands"

requirements-completed: []  # MEAS-01 is also declared by 07-04, 07-06 and 07-08; MEAS-02 by 07-01, 07-04, 07-09 and 07-13 (07-09 not done): both stay open. MEAS-02's boot clause has no hardware evidence (deferred by the maintainer).

coverage:
  - id: D1
    description: "Kill -9, abort and a silently dead client bring every fan to 100 % on the real board, judged on the applied level"
    requirement: MEAS-02
    verification:
      - kind: other
        ref: "TestBenchFailsafeDisconnect, TestBenchFailsafeAbort, TestBenchFailsafeSilent against the board: fs=disconnect, applied level at max 97 ms after a kill (limit 3 s), 80 ms after X (limit 2 s), fs=disconnect 143.6 s after the last record of a stopped client (limit 155 s)"
        status: pass
    human_judgment: true
    rationale: "The fan itself needs about 10 s to reach 90 % of its 100 % speed (ACFAN00350A); the maintainer accepted judging the board's applied level instead of the fan's speed"
  - id: D2
    description: "A stray connection neither changes a duty nor trips the fail-safe; no flash writes after a first boot"
    requirement: MEAS-02
    verification:
      - kind: other
        ref: "TestBenchStrayConnection and TestBenchFlashAudit against the board: 0 off-level records, 0 fs events; 190 log lines, 0 sync lines, written 0"
        status: pass
    human_judgment: false
  - id: D3
    description: "100 % on boot on the real board, and no flash writes after a second boot"
    requirement: MEAS-02
    verification:
      - kind: other
        ref: "TestBenchFailsafeBoot: two attempts, both void (no measurement); deferred by the maintainer"
        status: deferred
    human_judgment: true
    rationale: "Deferred by the maintainer, 'Not at the board. Mark as permanent deferred'. Supported only by the boot code path (FanMeter::setup), the 07-13 YAML guards and the first-boot-era audit (0 written); no hardware evidence"
  - id: D4
    description: "07-SPIKES.md complete: decisions the firmware design follows from, a route or maintainer decision for every row that is not a plain pass"
    requirement: MEAS-01
    verification:
      - kind: other
        ref: "07-SPIKES.md Results table, S4, Decisions; grep against the bench.env values, a MAC pattern and an IPv4 pattern before each commit"
        status: pass
    human_judgment: false
---

# Phase 7 Plan 7: Bench fail-safe S4 and the spike decisions Summary

**On the real board the fail-safe on client loss works and is measured (kill -9: applied level at max 97 ms after the fail-safe, abort 80 ms, a silently dead client 143.6 s after its last record, strays ignored, no flash writes); the boot fail-safe was never measured and is permanently deferred by the maintainer, so SC3's "100 % on boot" has no hardware evidence.**

## Performance

- **Duration:** not timed end to end: the plan ran over three sessions around bench waits (the 180 s flash audit, the 200 s silent-link wait and two 600 s boot holds); this final session about 25 minutes of doc work plus a 3.5 min `make check`
- **Tasks:** 3 (task 1 a tracer, task 2 a human-action that did not happen, task 3 partly done)
- **Commits:** 5 measured in `plan_head_before..HEAD` (before this summary's own commit)
- **Files:** 1 created (test file) plus this summary, 2 documents modified

## Accomplishments

- `bench_failsafe_test.go`: the test binary re-runs itself as the child client (`TestBenchHelperClient`, env `SIL_BENCH_HELPER`), which the parent kills (SIGKILL), stops (SIGSTOP) or asks to abort; every child is reaped in cleanup and every test ends with X.
- S4b, S4c, S4d, stray and the flash audit pass on the board under the maintainer-approved applied-level criterion.
- 07-SPIKES.md has the S4 rows, the S4a deferral with both attempts and the maintainer's words verbatim, and a Decisions section with one line per decision, a table for every row that is not a plain pass, the dead-link finding for 07-09, and the open items for 07-FINDINGS.

## Spike results (07-SPIKES.md has the tables)

| Sub-row | Result |
|---------|--------|
| S4b kill -9 | `fs=disconnect` 103 ms after the client's last record; applied level k at max 97 ms after the fail-safe (limit 3 s); the fan reached 90 % of S0 after about 9.8..10.1 s (recorded, not judged) |
| S4c X | `fs=abort`, k at max 80 ms (limit 2 s) |
| S4d silent link | `fs=disconnect` 143.6 s after the last record (limit 155 s); k at max in every record after the dial |
| stray | 100 records over 9.9 s, none off the held level, 0 fs events |
| flash audit (first-boot era) | 190 log lines, 0 sync lines, written 0 |
| S4a boot, second-boot audit | `deferred (maintainer)`: not measured |

## Task Commits

1. **Task 1** (tracer): `32f855c` bench fail-safe tests, S4b misses the 3 s fan limit as written (route R-S4-FAILSAFE); `7760995` limits judged on the applied level, five tests pass on the board
2. **Task 2** (human-action): not carried out; see Deviations 2
3. **Task 3** (auto): `23405fd` boot test detects a silent session itself, S4a attempt 1 recorded as void; `20d424c` TestBenchFailsafeBoot commented as deferred; `b4a0a3e` S4a deferral, complete Decisions, deferred-items entry

## Deviations from Plan

### Maintainer decisions

**1. [Criterion change, route R-S4-FAILSAFE] S4 limits judged on the applied level, not the fan's speed.** The first S4b run failed as written: the board did its part in milliseconds (fs=disconnect 87 ms after the last record, k at max 13 ms later) but the ARCTIC P12 Pro PST LN needs about 10 s to reach 90 % of its 100 % speed from the ~900 rpm of a held 0.2, against a 3 s limit written for a fan that spins up in a second or two. The route's action (debug the fail-safe wiring) did not fit the evidence, so the maintainer was asked and chose "Judge applied level" (2026-11-15). S4b (3 s) and S4c (2 s) pass when k reaches max in time, the fan's time to 90 % is recorded as a property of the fan, and a steady rise of the fan's speed is asserted (no 1 s window more than 60 rpm below the best earlier one). The same reading applies to S4a (never judged) and to the 90 % reading S4d had added. No other limit changed (3 s, 2 s, 155 s, written = 0, stray: no change). Nothing in the firmware was changed or flashed. What this does not show: that the fan reaches full speed within 3 s. Commit `7760995`.

**2. [Checkpoint not met, maintainer decision] S4a boot and the second-boot flash audit are permanently deferred.** Task 2 needed the maintainer to power-cycle the board. Attempt 1: the maintainer cycled the power but the test did not notice (it ended after 600 s with data still arriving), no boot record was taken, and the cause is not established; attempt 2 (after the test fix): no power cycle in the 600 s window, the test failed with "the board did not go away in the window" (longest silence 0.51 s, 6008 records). Both are void. The maintainer decided: "Not at the board. Mark as permanent deferred". Verdict `deferred (maintainer)`, neither pass nor fail. The 07-SPIKES.md Decisions section says plainly that SC3's "100 % on boot" has no hardware evidence and lists what supports it: the boot code path (`FanMeter::setup`), the 07-13 YAML guards and the first-boot-era audit (0 written). TestBenchFailsafeBoot stays in the code with a comment on how a maintainer runs it; `deferred-items.md` carries the item. Commits `20d424c`, `b4a0a3e`.

### Auto-fixed Issues

**3. [Rule 1 - Bug] The boot test could not tell a dead board from a live one.** Found during: Task 3 after attempt 1. Issue: the test only waited for the pump to report an error, with no check of its own that data was still arriving. Fix: the test treats the session as lost when no record or event has arrived for `bootLossGap` (3 s, six missed batch periods, under the meter's 5 s stale timeout), closes the old meter and redials; it records the longest silence and how the loss was detected, and fails with the longest silence in the message when data is still arriving at the end of the hold. No production code touched. Commit `23405fd`.

### Findings for later plans

**4. Dead-link handling of the apiclient connection (for 07-09; no production code changed).** `apiclient.Dial` clears the socket deadline after the handshake and the client never pings, so a board that loses power (no FIN, no RST) is invisible to a bare `apiclient.Conn` consumer. The measuring path is covered by `Meter.StaleTimeout` (5 s; `sil fan-analyze run` dials with `MeterOptions{}`), which should surface as `board_unreachable` (reason `stale`). 07-09 should confirm the exit code and partial-result handling, that the stale timer only runs while `Next` is called, and that a consumer of `apiclient.Conn` without a Meter has no dead-link detection. Recorded in `deferred-items.md` and in the Decisions section.

## Requirements

None marked complete. MEAS-01 is also declared by 07-04, 07-06 and 07-08 (07-08 not done); MEAS-02 is also declared by 07-01, 07-04, 07-09 and 07-13 (07-09 not done), so both stay open under the shared-ID rule. MEAS-02's clause "on boot" has no hardware evidence (deferred by the maintainer); the client-loss and no-flash clauses are shown on hardware.

## Auth gates

None.

## Known Stubs

None.

## Threat Flags

None. T-07-20 (silent link) accepted and measured: 143.6 s inside the keepalive bound. T-07-21 (disclosure in the spike record): only sync-line counts are recorded, and 07-SPIKES.md, deferred-items.md and the test file were scanned against the bench.env values, a MAC pattern and an IPv4 pattern before each commit (no hit). T-07-22 (children): reaped in cleanup.

## Issues Encountered

- `make check` passed (exit 0, 3.5 min) on the final tree; the known engine and supervisor flakes in `deferred-items.md` did not trigger. Earlier in the plan `TestFaultLifecycleSetDuringSimRestart` failed once and is logged there.
- With the bench env loaded, `TestBenchFailsafeBoot` holds for the full 10 minutes and fails if nobody cycles the power, so a broad `-run TestBench` with the env loaded runs into it. Its comment says so; no separate opt-in variable was added (not asked for).

## Leftover state

The board is running the measuring firmware, no client of this plan attached. `bench.env` and `secrets.yaml` stay in place for 07-08. No flash or OTA was done in this plan. No child process of the tests remains.

## Self-Check

## Self-Check: PASSED

Found: `internal/analyze/measure/bench_failsafe_test.go`, `07-SPIKES.md`, `deferred-items.md`; commits `32f855c`, `7760995`, `23405fd`, `20d424c`, `b4a0a3e`.
