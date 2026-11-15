---
phase: 07-measuring-firmware-and-board-link
plan: 09
subsystem: run-hardening
tags: [abort, preflight, gap-rule, cross-check, bench, meas-06, meas-02, f-07]
status: complete

requires:
  - phase: 07-08
    provides: "07-FINDINGS.md dispositions (F-07 fix-now for this plan), the first real recordings"
  - phase: 07-07
    provides: "fail-safe on client loss shown on the board; the dead-link finding"
  - phase: 07-05
    provides: "the bare `sil fan-analyze run` (NativeBoard, Meter)"
provides:
  - "NativeBoard.Abort / Close: X on a fresh 2 s context, wait for fs abort, then DisconnectRequest; run arms it on every exit once the board is configured (finished, refused, failed, SIGINT/SIGTERM/SIGHUP)"
  - "measure.Preflight: 100 % hold under the reserved segment 1999, settle poll (F-07), band and other-port checks; run flags --base and --preflight-*"
  - "measure.CheckGaps / CrossCheck / SummariseGaps: fraction, hole, transient, other_port and reset rules; run flags --gap-*; `<out>.invalid`; result fields preflight, gaps, cross_check"
  - "a fix for the board's replay of the last session at subscribe (NewNativeBoard drops it behind an I barrier)"
  - "bench-gated TestBenchRun (+ TestBenchRunHelper), passed once on the real board"
affects: [07-10, 07-11, 07-12, F-01 gap plan]

actuals:
  tokens: 26600    # chars/4 over the added lines of the four code commits (before this summary's own commit); the plan estimated 100000
  tasks: 3
  commits: 4
plan_head_before: 6c0f11a89e1c0791eb73cbc95b89e1e743ef7671
plan_head_after: 6701ccb

tech-stack:
  added: []
  patterns:
    - "The cleanup of a run is a deferred Abort on a context of its own, never the run's context"
    - "The preflight uses the board's own link (a held segment, ended with X), so its records never reach the run's stats or recording"
    - "A fake device replays its retained state at subscribe, like the board, so a stale-state bug cannot hide behind the double"

key-files:
  created:
    - internal/analyze/measure/gaps.go
    - internal/analyze/measure/gaps_test.go
    - internal/analyze/measure/preflight.go
    - internal/analyze/measure/preflight_test.go
    - internal/cli/analyze_bench_test.go
  modified:
    - internal/analyze/measure/native.go
    - internal/analyze/measure/native_test.go
    - internal/analyze/measure/meter.go
    - internal/analyze/measure/meter_test.go
    - internal/analyze/measure/measure.go
    - internal/analyze/meterfake/meterfake.go
    - internal/analyze/meterline/meterline.go
    - internal/cli/analyze_run.go
    - internal/cli/analyze_run_test.go
    - analyze/README.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "F-07 solved by polling: from --preflight-settle (2 s) the port's 1 s readings are polled until two consecutive ones agree (24.8 rpm or 2 %), bounded by --preflight-settle-max (30 s), then --preflight-window (3 s) is judged; not by a 20 s fixed settle"
  - "The preflight hold is queued under segment 1999 (meterline.PreflightSeg) and ended with X, so the plan starts on an idle board"
  - "A refused preflight writes nothing (no recording exists); every other post-dial failure with at least one complete segment keeps it as <out>.invalid"
  - "The S4 precedent applies to TestBenchRun: the abort is judged on the applied level (k) within 3 s of fs=abort, the fan's own speed is logged only"

requirements-completed: []  # MEAS-06 is shared with 07-12, MEAS-02's boot clause is deferred: both stay open (see Requirements)

coverage:
  - id: D1
    description: "Aborting `run` at any point commands 100 % on all ports before it disconnects: X on a fresh 2 s context, acknowledged by fs abort; unacknowledged X is said on stderr; the partial recording goes to <out>.invalid and --out is not written"
    requirement: MEAS-06
    verification:
      - kind: integration
        ref: "TestFanAnalyzeRunAbort (interrupted, board_error, unacknowledged): the fake's command log shows X while connected and all four duties 1.0 at the disconnect"
        status: pass
      - kind: other
        ref: "TestBenchRun/SIGINT on the real board: fs=abort observed, 60 of 60 records within 3 s of it at the full applied level, info text fs=abort"
        status: pass
    human_judgment: false
  - id: D2
    description: "Preflight refuses a port without a plausible fan or with counts on another port, settles before it judges, and writes nothing"
    requirement: MEAS-06
    verification:
      - kind: unit
        ref: "TestPreflightBand, TestPreflight (both sides of each band edge, climbing fan not judged at its first window, no settle inside the bound), TestFanAnalyzeRunPreflight"
        status: pass
      - kind: other
        ref: "TestBenchRun on the real board: port 1 2008 rpm in 1260..2340; port 2 (empty) refused with 0 rpm and nothing written"
        status: pass
    human_judgment: false
  - id: D3
    description: "A lossy or contaminated recording is refused with the violations listed and kept as <out>.invalid; holes below the limits stay holes; the stock cross-check is reported"
    requirement: MEAS-06
    verification:
      - kind: unit
        ref: "TestCheckGaps, TestCrossCheck, TestFanAnalyzeRunGaps, TestFanAnalyzeRunCrossCheck"
        status: pass
    human_judgment: false
  - id: D4
    description: "A dead link ends the run as board_unreachable (stale), exit 2, with the partial recording kept"
    requirement: MEAS-06
    verification:
      - kind: integration
        ref: "TestFanAnalyzeRunDeadLink, TestNativeBoardStale, TestMeterStaleAfterConsumerStall"
        status: pass
    human_judgment: false
---

# Phase 7 Plan 9: Run hardening Summary

**`sil fan-analyze run` now preflights the port (polling the speed until it settles, F-07), refuses lossy or contaminated recordings into `<out>.invalid`, reports the stock cross-check, and on every way out commands 100 % with an X before it disconnects; proved once on the real board, where it also exposed and fixed a stale-replay bug in the session start.**

## Performance

- **Duration:** not timed end to end (one session; about 10 minutes of bench time in total: four runs of `TestBenchRun` (two of them failing before the fix) and two scratch loops)
- **Tasks:** 3 (task 1 a tracer, tasks 2 and 3 auto/TDD) plus one bug fix found on the bench
- **Commits:** 4 measured in `plan_head_before..HEAD` (before this summary's own commit)
- **Files:** 5 created, 11 modified

## Accomplishments

- **Task 1 (tracer), `a49b6b4`:** `NativeBoard.Abort`/`Close`; `run` arms `Abort` then `Close` right after the board is configured, so a finished, refused, failed or interrupted run ends with X on a fresh 2 s context and waits for `fs abort`. An unacknowledged X is said on stderr ("its disconnect fail-safe applies"). A post-dial failure with at least one complete segment writes `<out>.invalid` (atomic) and names it as `invalid_out`; `--out` is never written. `measure.Run` flushes whole lines on an early stop; `Meter.recv` checks a cancelled context before it reads a backlog.
- **Task 2, `0de91cd`:** `measure.CheckGaps` (rules fraction, hole, transient, other_port, reset; strict "over"), `CrossCheck`, `SummariseGaps`, flags `--gap-max-fraction/-hole/-transient-step`, result fields `gaps` and `cross_check` (null with `cross_check_reason: no_stock_channel`). A count going back on any port is a restart.
- **Task 3, `365ea46`:** `measure.Preflight`, the flags `--base` and `--preflight-*`, result field `preflight`, refusal detail `{preflight: {port, rpm, band, others, reason, readings}}`, README section, `TestBenchRun`.
- **Bench-found fix, `6701ccb`:** see Deviations.

## F-07 (maintainer-accepted fix-now, applied)

The plan's fixed 2 s settle would read a stopped ARCTIC P12 Pro PST LN at about 930 rpm and refuse it against the base fan's 1260 rpm lower band edge. The preflight polls instead of using a fixed time: it reads the chosen port in 1 s windows from the end of `--preflight-settle` (default 2 s) until two consecutive windows agree (24.8 rpm, about 2 x the 12.4 rpm noise of 07-FINDINGS, or 2 %), at most `--preflight-settle-max` (30 s), then judges the next `--preflight-window` (3 s). A fan that does not settle in the bound is refused with its readings (`reason: settle`). The poll is preferred over a 20 s settle because it charges nothing to a fan that is already at speed. The test the finding asked for is `TestPreflight/a_fan_that_is_climbing_is_not_judged_until_it_has_settled`: a fake fan whose rpm climbs over about 11 s (readings 32, 330, 660, ... 1530) is not judged at the first window (below the band), is judged after it settled at 11 s, and passes. The settle rule and the 16 s spin-up are stated in `analyze/README.md`.

On the real board the poll was seen working outside the committed test: in a scratch loop (deleted), a preflight right after a plan that ended with a 3 s rest at 0 duty (fan nearly stopped) settled after 12 to 13 s at 1964 to 1980 rpm, against 2 s at 2014 rpm when the fan was already at speed. A fixed 2 s settle would have refused those runs.

## Bench evidence (TestBenchRun, board and fan as in 07-08; no address, key, SSID or MAC recorded)

| Case | Result |
|------|--------|
| Port 1, `--base fans/arctic-p12-pwm-pst.toml`, 3-segment plan | exit 0; preflight 2008 rpm in the band 1260..2340, settled after 2 s, others 0/0/0; recording written, 0 holes (fraction 0), `cross_check` empty (no top segment) |
| Port 2 (empty) | exit 1 `measurement_invalid`; preflight rpm 0, reason band, port 1 counted 143 pulses (the fan, reported as `others`); neither `--out` nor `.invalid` written |
| SIGINT 5 s into a 90 s step at 0.5 duty (child process of the test binary; a second client observed the board) | child exit 1 `measurement_invalid`, reason interrupted, segment 1, `.invalid` written, `--out` absent; the observer saw `fs,abort`, then 60 of 60 records within 3 s of it at the full applied level (112 records of segment 1 below 90 % before it); the info text still said `fs=abort` after the child's disconnect; fan speed 916 rpm in the second before, 1058 rpm 0..3 s after, 1841 rpm 7..10 s after (logged, not judged) |

Abort latency is judged on the applied level, as the S4 criteria are (07-SPIKES): every record stamped within 3 s after `fs,abort` carried the full level; the fan itself needs about 10 s to climb. `TestBenchRun` skips without `SIL_BENCH_DEVICE`, so `make test` runs none of it.

## Dead-link finding (deferred-items.md, for 07-09)

1. **Confirmed:** a silent board ends `run` as `board_unreachable` (reason `stale`) with exit 2 after the stale timeout; the partial recording is kept as `<out>.invalid`, `--out` is not written, and the cleanup still sends X and says when the board does not acknowledge (`TestFanAnalyzeRunDeadLink`).
2. **The stale timer is not lost by a pause in `Next`:** it is evaluated against the clock at every call, so the first `Next` after a pause longer than the timeout, on a silent board, returns stale at once (`TestMeterStaleAfterConsumerStall`). No code in `run`, `Preflight` or `Abort` pauses between `Next` calls. Nothing was changed for it. A residual, not fixed because it is outside this plan: the timer restarts when a line is read, not when it arrived, so after a long pause a still-buffered backlog is read first and a board that died during the pause is noticed up to the pause plus one timeout late.
3. A bare `apiclient.Conn` consumer outside `internal/analyze` still has no dead-link detection (unchanged).
Both residuals are in `deferred-items.md`.

## Deviations from Plan

### Accepted by the maintainer

**1. [F-07, maintainer-accepted fix-now] Preflight settle is polled, not fixed at 2 s**
- **Found during:** reading 07-FINDINGS.md "Inputs from 07-08 findings", before coding.
- **Fix:** as described above; two flags the plan did not list (`--preflight-settle`, `--preflight-settle-max`); fake-board test with a fan that climbs; README text.
- **Files:** `preflight.go`, `preflight_test.go`, `analyze_run.go`, `analyze/README.md`.
- **Commit:** `365ea46`.

### Auto-fixed Issues

**2. [Rule 1 - Bug] A new session filed the board's replay of the last session as its own data**
- **Found during:** Task 3, `TestBenchRun` on the real board: the third subtest failed with "the board never acknowledged segment 0 (a record of it came without a go event)". A scratch loop of preflight + plan reproduced it deterministically after a session that ended with a preflight hold.
- **Issue:** when a client subscribes, the board replays the last S line and the last event it published, possibly an earlier client's. `NativeBoard` filed 10 records of the earlier hold (segment 1999) as the run's. It was latent since 07-05; 07-09's cleanup (X then an immediate disconnect) makes it systematic. The fake device did not replay, which hid it.
- **Fix:** `NewNativeBoard` sends `I` and reads and drops everything up to the info text the board answers with (the board answers a client's requests in order), before `C`. `meterfake` now replays its last S line and event at subscribe. `TestNativeBoardIgnoresRetainedState` is red without the fix (10 records filed) and green with it, including a session after a cut-short plan.
- **Files:** `native.go`, `native_test.go`, `meterfake.go`. **Commit:** `6701ccb`.

**3. [Rule 2 - Missing critical functionality] A count going back on any port is a restart (reset rule)**
- The plan's gap rule lists "device time or count going back"; `NativeBoard.absorb` only checked time and sequence. It now also refuses a count that goes back on any port (`TestNativeBoardCountWentBack`) and records the reason in `BoardStats.Reset`. This landed in `0de91cd`; the message of `a49b6b4` mentions it by mistake.

**4. [Rule 2] Smaller additions**
- `Meter.recv` checks a cancelled context before it reads a backlog, so SIGINT is not held up by buffered states; `Meter.HasStock`; `measure.Run` flushes whole lines on an early stop (needed for `.invalid`); `--preflight-*` and `--gap-*` flags are validated before the board is dialled (`invalid_argument`).

### Interpretations (not deviations, recorded for the maintainer)

- "Port 1 back at >= 90 % of its max within 3 s of device time" is judged on the applied level `k`, as the S4 criteria are (maintainer's "Judge applied level", 2026-11-15); the fan reaches full speed in about 10 s and its speed is only logged.
- The gap rule's transient check has no previous segment for segment 0 and exempts it (the board's entry state is 100 %); recorded in `deferred-items.md` for the F-01 gap plan.
- `--preflight-tolerance` and the band: the band ends are rounded to a millionth of an rpm so that 1 - 0.30 does not print as 2029.9999999999998; ends are inclusive.

## Requirements

- **MEAS-06 stays open:** also declared by 07-12 (and 07-03, 07-05, 07-08, all done), which is not done. This plan delivers the preflight, gap rule, abort and `.invalid` parts and the real-board proof of them.
- **MEAS-02 stays open:** this plan covers the abort path (X before disconnect, shown on the board). Its boot clause is deferred by the maintainer (S4a) and 07-13 and 07-01 also declare it; the milestone audit should list "on boot" as met by code path and guards only.

## Authentication gates

None. The key and address came from `bench.env` through the environment; the bench output was redacted before it was read, and every test asserts that no address, host, MAC, name or key is in stdout, stderr, the details or the `.invalid` files.

## Known Stubs

None.

## Threat Flags

None beyond the register (T-07-25..28 mitigated: deferred X on every exit path, the board's disconnect fail-safe as the second layer, redaction asserted in tests, `--out` only for a recording that passed the gap rule, `--base` and the plan file as guarded inputs). One new fact for the register: with another state-subscribed client attached, the board does not run its disconnect fail-safe when the run client leaves (seen in `TestBenchRun`), so the explicit X is the only protection then; the README bench rule already tells the user to attach no other client.

## Issues Encountered

- `make check` passed (exit 0, `internal/cli` 250 s) on the third run on the final tree; `go.mod` and `go.sum` unchanged. The first two runs each stopped on a known engine timing flake (`TestReplayMatchesEngine/ideal_tach`, then `TestEngineReplugStopFanBelowStartDutyStaysStopped` with the partial-line teardown message of the third flake in `deferred-items.md`); both pass alone (`-count=3`) and this plan changed no engine or supervisor file. Not fixed, as instructed.
- The scratch loop that reproduced the replay bug and its test file were deleted; nothing of it is committed.
- Known flakes in `deferred-items.md` were not touched.

## Leftover state

The board is running the measuring firmware with no client attached (all fans at 100 %), the fan on port 1. No flash or OTA was done. `bench.env` and `secrets.yaml` are as before; no value of them is in any file.

## Self-Check

## Self-Check: PASSED

Found: `internal/analyze/measure/gaps.go`, `gaps_test.go`, `preflight.go`, `preflight_test.go`, `internal/cli/analyze_bench_test.go`, `analyze/README.md`; `NativeBoard.Abort`, `CheckGaps`, `Preflight` and the `--preflight-*` flags in the sources; `.Abort(`, `measure.Preflight(` and `measure.CheckGaps(` in `analyze_run.go`; commits `a49b6b4`, `0de91cd`, `365ea46`, `6701ccb`.
