---
phase: 07-measuring-firmware-and-board-link
plan: 05
subsystem: native-board-and-run
tags: [golang, meter-session, native-board, fake-device, lockstep, fan-analyze-run, lookahead, redaction]
status: complete

requires:
  - phase: 07-01
    provides: "internal/analyze/meterline: the wire grammar (ParseSamples/Event/Info, FormatQ/C, Quantise, Applied, entity names)"
  - phase: 07-02
    provides: "internal/apiclient Dial/Conn/Need/SubscribeStates/TextCommand and the apitest fake Noise server"
  - phase: 07-03
    provides: "measure.Board{Segment, Info} with one-segment lookahead, SegmentSpec/Effect, FakeBoard.SetDutyBits"
provides:
  - "measure.DialMeter / Meter (Send, Next, Info, DeviceInfo, Close), Item, MeterError, MeterOptions, RedactDevice: a Noise session whose meter entities and stock sensors were found by name, with a stale timeout on the injected clock"
  - "measure.NewNativeBoard / NativeBoard (Segment with lookahead, Info, Stats, Current), NativeOptions, BoardStats, StockReading: the real board behind the unchanged Board seam"
  - "measure.IsPlanFile, MinDwell, CheckLookahead: the lookahead bound NativeBoard needs, checked before the dial"
  - "internal/analyze/meterfake: in-process fake measuring device on lockstep virtual time with fault options"
  - "sil fan-analyze run: the first real-recording path (D-09), key from file/env/flag, redacted errors"
  - "apperr codes board_unreachable (2), board_firmware_mismatch (1), measurement_invalid (1)"
affects: [07-06, 07-08, 07-09, 07-10, 07-11, 07-12]

actuals:
  tokens: 24700
  tasks: 3
  commits: 6

plan_head_before: e3275af47fe9a6f6101e9aeb1edf7d1c717adcb1
plan_head_after: 4daef857304fff0ef7ee7641b1371e6ca636d5bd

tech-stack:
  added: []
  patterns:
    - "Completion by device stamps: a segment is over when the switch event (go of the next, or end) is seen and a record stamped at or after it has arrived, because records leave the board in stamp order"
    - "Test double with a lockstep clock: virtual time advances only while a segment runs, with one host-time wait (QueueWait) at an empty queue"
    - "Redact, then clip: board-controlled or network text is stripped of the address before it is cut"
    - "One literal apperr call per code in a switch, so the registry test sees each call site"

key-files:
  created:
    - internal/analyze/measure/meter.go
    - internal/analyze/measure/meter_test.go
    - internal/analyze/measure/native.go
    - internal/analyze/measure/native_test.go
    - internal/analyze/meterfake/meterfake.go
    - internal/cli/analyze_run.go
    - internal/cli/analyze_run_test.go
  modified:
    - internal/analyze/measure/plan.go
    - internal/analyze/measure/plan_test.go
    - internal/analyze/measure/fakeboard.go
    - internal/cli/analyze.go
    - internal/apperr/codes.go

key-decisions:
  - "NativeBoard files records by their own segment tag and completes a segment on the go event of the next one (end event for the last) plus a record stamped at or after that time; arrival order is never used"
  - "The stale timeout counts only sample and event lines, measured on the injected clock from the last one, so a board that keeps publishing stock readings but has stopped sampling is still stale"
  - "The meter state channel is 16384 deep and drained by the consumer; the fake device runs a whole segment at once, a real board runs in real time"
  - "Records tagged idle (-1) are not the run's: they are ordered (restart detection) but neither kept nor counted as holes"
  - "Holes are counted between kept records only, so Stats().Holes equals Recording.Gaps"
  - "The Meter redacts address, host, MAC and the device names from every message; RunCmd scrubs anything that did not come from a Meter"

patterns-established:
  - "RED commit for Go compile-bound tests carries signature-only stubs (IsPlanFile, MinDwell, CheckLookahead)"
  - "Mutation check of a security test: the redaction test fails with redaction removed from clip"

requirements-completed: []  # MEAS-03, MEAS-05 and MEAS-06 are also declared by sibling plans of phase 7 that have no SUMMARY yet; the shared-ID gate (requirements.ready-ids) left all three open

coverage:
  - id: D1
    description: "sil fan-analyze run measures a plan on a board through Meter and NativeBoard behind the Board seam and writes a rec_schema 1 recording that recording.ReadFile and verify read unchanged"
    requirement: MEAS-06
    verification:
      - kind: unit
        ref: "internal/cli/analyze_run_test.go#TestFanAnalyzeRunTracer (make test-pkg, -race)"
        status: pass
    human_judgment: false
  - id: D2
    description: "On a lossless link NativeBoard writes the same cmd and s lines as FakeBoard with SetDutyBits(11) for the same fan, seed and plan"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "internal/analyze/measure/native_test.go#TestNativeBoardEquivalence"
        status: pass
    human_judgment: false
  - id: D3
    description: "Gaps are kept, never filled: a lost publish is a hole in seq and in the recording, counted in Stats; the other ports' counts are in Stats and not in the recording"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "native_test.go#TestNativeBoardGapsKept,TestNativeBoardOtherPorts"
        status: pass
    human_judgment: false
  - id: D4
    description: "A board that cannot carry a measurement stops the run with its registered code and nothing is written: unreachable, silent (stale on the injected clock), restarted, ended early, wrong firmware, plaintext, wrong key, skewed levels, interrupted"
    requirement: MEAS-05
    verification:
      - kind: unit
        ref: "native_test.go#TestNativeBoardEndEarly,Stale,Reboot,FirmwareMismatch,AppliedDuty; analyze_run_test.go#TestFanAnalyzeRunBoardFailures"
        status: pass
    human_judgment: false
  - id: D5
    description: "Key, address and MAC never appear in a recording, result, message or log line; the header names the board by the fixed board id"
    requirement: MEAS-06
    verification:
      - kind: unit
        ref: "TestNativeBoardHeaderIdentity, TestMeterErrorRedactsBeforeClipping, noLeak/noSecrets assertions in the TestFanAnalyzeRun* tests"
        status: pass
    human_judgment: false
  - id: D6
    description: "run refuses every bad input and every lookahead-breaking plan before it dials; the bound is inclusive and exempts the first and last segment"
    requirement: MEAS-06
    verification:
      - kind: unit
        ref: "analyze_run_test.go#TestFanAnalyzeRunRefuses,TestFanAnalyzeRunRefusesShortDwell,TestFanAnalyzeRunKeySources; plan_test.go#TestPlanLookahead,TestPlanMinDwell,TestPlanIsPlanFile"
        status: pass
    human_judgment: false
  - id: D7
    description: "The Meter and NativeBoard work against the real measuring firmware on a real Rev 4.0 board, not only against the fake device"
    requirement: MEAS-05
    verification:
      - kind: other
        ref: "07-06 spikes and 07-08 first real recording; 07-10 contract test against the host firmware"
        status: unknown
    human_judgment: true
    rationale: "The fake device is written from the same grammar package as the client; whether the real firmware's timing (tie order, late switch stamps, idle sampling) matches the assumptions needs the bench"
---

# Phase 7 Plan 5: Meter session, NativeBoard and `sil fan-analyze run` Summary

**A Noise Meter session, a NativeBoard behind the unchanged Board seam (one-segment lookahead, completion by device stamps and segment tags), an in-process fake measuring device and a bare `sil fan-analyze run` that writes a recording `fit`, `verify` and `report` read unchanged.**

## Performance

- **Duration:** about 1 h 15 min of this executor's run (started about 21:30Z, last code commit 22:50Z, 2026-11-14)
- **Tasks:** 3 (1 tracer, 2 TDD), plus one fix commit requested by the coordinator
- **Commits:** 6 measured in `plan_head_before..HEAD`
- **Files:** 7 created, 5 modified (12 files, 2763 insertions)

## Accomplishments

- `meter.go`: `DialMeter` finds the four meter entities by name and whichever stock sensors exist (at least one), subscribes, waits for the info text and refuses anything but proto 1. `Next` decodes by entity key and skips missing and empty states; the stale timeout is measured on the injected clock from the last sample or event line. Every failure is a `*MeterError` with a code and a message from which address, host, MAC and device name were removed.
- `native.go`: `NewNativeBoard` sends `C` and waits for the cfg event. `Segment` queues the segment and its successor, then waits for the go event of the successor (end event for the last segment) and a record stamped at or after it; it returns the Effect of the go event and the records tagged with the segment. Holes, other-port count increases and stock readings are kept in `Stats`; restarts, early ends, fail-safe and err events, a go event for the wrong port, a record whose level differs from its go event and an applied duty more than one step from the asked one are `measurement_invalid` or `board_unreachable`.
- `meterfake`: an `apitest` server with the meter entities, lockstep virtual time, 11-bit quantised duty, a `model.Plant`, events flushed after partial batches, the go event ahead of the record of the same stamp, stock readings every second and the disconnect fail-safe. Fault options: `DropPublishes`, `EndEarlyAt`, `RebootAt`, `Silent`/`SilentAfter` (+ `Silenced()`), `OmitEntity`, `Proto`, `StockPorts`, `OtherPortPulsesPerS`, `SkewRecordK`.
- `analyze_run.go`: `RunCmd` with key from `--key-file`, else `SIL_BENCH_KEY`, else `--key` (stderr warning); validation before any dial; `IsPlanFile`, `ResolvePlan`, the board's cfg grammar and `CheckLookahead` in that order; one literal `apperr` call per Meter code; interrupted runs are `measurement_invalid` with `reason: interrupted` and the segment.
- `plan.go`: `IsPlanFile` (ResolvePlan uses it), `MinDwell` (batch x sample_ms + 1 s) and `CheckLookahead` (segments 2..n-1, whole milliseconds, inclusive); the built-in plans pass at the largest configuration the core accepts.
- `FakeBoard` now quantises with `meterline.Quantise`/`Applied`, byte-identical (`TestFanAnalyzeQuantised` unchanged and green).

## Task Commits

1. **Task 1 (tracer): Meter, NativeBoard, meterfake, run, two codes** - `2af344a` (feat)
2. **Coordinator fix: redact before clipping** - `522ea97` (fix)
3. **Task 2 RED: ten NativeBoard behaviours, fake fault options** - `6901491` (test); six of ten failed on assertions
4. **Task 2 GREEN: holes, restart, early end, skewed levels, other ports, stock stats, quantiser swap** - `c83ca82` (feat)
5. **Task 3 RED: refusals, lookahead, board failures, plan unit tests** - `bbd3d72` (test); stubs for `IsPlanFile`, `MinDwell`, `CheckLookahead`
6. **Task 3 GREEN: early validation, lookahead bound, failure mapping, `measurement_invalid`** - `4daef85` (feat)

Tracer gate: the tracer `<verify>` is automated-only and `human_verify_mode` is `end-of-phase`, so `TestFanAnalyzeRunTracer`, `TestRegistryMatchesCallSites`, `TestRunnerNamesNoBoardImplementation` and `TestNoWallClock` were re-run under `-race` before expanding; all passed.

## TDD evidence

- Task 2 RED (`6901491`): `TestNativeBoardGapsKept` (Holes 0, want 5), `EndEarly` (stale error after 5 s instead of measurement_invalid), `Reboot` (the run completed without error), `FirmwareMismatch/one_stock_sensor_on_port_1` (no stock readings), `AppliedDuty/skewed_records` (no error), `OtherPorts` (OtherPulses 0). Equivalence, Stale, header identity, empty states and three of the mismatch cases passed already: the Meter parts (entity checks, stale, redaction) were part of the tracer, so those tests are characterization.
- Task 3 RED (`bbd3d72`): 9 subtests of the three CLI tests failed (no early cfg check, no lookahead check, `measurement_invalid`/`plaintext_api`/`handshake_rejected` unmapped, interrupted run mapped to `internal`) and the three plan unit tests failed against the stubs. Refusals already implemented by the tracer (port, board id, key, out-is-input) passed at once.
- I did not run `check tdd-red-evidence`; the failing assertions above are the evidence.
- `-race -count=2 -cpu 1,4` of `TestNativeBoard|TestMeter` passed (no flake at one CPU).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical functionality] Redaction ran after clipping (coordinator security review)**
- **Found during:** Task 2 (after the tracer commit), reported by the orchestrator
- **Issue:** `errf` redacted after `clip` had cut error text at 160 bytes; a cut inside the address left a fragment the redactor no longer matched, leaking part of the address
- **Fix:** `clip` became `(*Meter).clip` and redacts first, cuts afterwards; test `TestMeterErrorRedactsBeforeClipping` slides the address across every cut position (pad 140 to 160) and fails when the redaction is removed from `clip`
- **Files modified:** internal/analyze/measure/meter.go, internal/analyze/measure/meter_test.go
- **Commit:** `522ea97`

**2. [Rule 3 - Blocking] `measurement_invalid` registered with Task 3, not before**
- **Found during:** Task 3 (`make check`, `TestRegistryMatchesCallSites`)
- **Issue:** the code was registered only after the first full `make check`, which flagged the two new call sites
- **Fix:** registered in `codes.go` in the commit of its call sites (`4daef85`)

### Other differences from the plan text (no behaviour risk)

- **QueueWait default is 1 s, not 200 ms.** The fake device waits 1 s of host time on the injected clock at an empty queue (`Options.QueueWait`, `Options.Clock`), because 200 ms flakes when the host is starved (the box has hit one-CPU hangs before). It costs 1 s only when the last segment does not end on the sample grid; on a grid-aligned plan the host completes the last segment on the end event and closes first. The LOCKSTEP assumption stays as written otherwise.
- **`EndEarlyAt` 0 means off** (the Go zero value cannot be told from "segment 0"), so the first segment cannot be ended early; values above 0 end the queue at the end of that segment index.
- **The fake publishes one idle-tagged record after `end`** (the sampler of a real board runs while idle), which is what proves the end of the last segment on the stamp-order rule.
- **Additive API beyond the interfaces block:** `NativeOptions.AckTimeout`, `NativeBoard.Current()`, `measure.RedactDevice`, `Meter` code constants, `meterfake.Device.Silenced()`, `Options.QueueWait/Clock/Silent/SilentAfter`.
- **Extra checks (Rule 2):** a go event for another port or another full scale, a duplicate go event, a go event the board never sent, a record stamped outside its segment, and an applied duty more than one step from the requested one are `measurement_invalid`. `fs` events other than boot before the first Q are ignored (a late event of the previous client).
- **`codes.go` diff is large** because gofmt re-aligned the whole block for the longer key `board_firmware_mismatch`.
- **Idle-tagged records** before and after the run are ordered but neither kept nor counted as holes.

**Total deviations:** 2 auto-fixed (1 Rule 2 on the coordinator's report, 1 Rule 3). **Impact:** none on the plan's contracts; `measure.go` is unchanged.

## Issues Encountered

- `make check` failed once in `internal/engine` (`TestEngineReplugHoldFanClimbsToMinRPM`: "Fail in goroutine after test has completed", `engine_test.go:64`) while `internal/cli` ran in parallel. The package is not touched by this plan and passes `-race -count=3` on its own. Logged as a deferred item (a flaky test that fails the process when the firmware double reports after the test ended). The `test-cpp` leg of `make check` (never reached because `test` failed first) was run separately: 66 and 140 checks pass. `make vet`, `fmt-check` and `git diff --exit-code go.mod go.sum` are clean; every other package of `go test -race ./...` passed.
- `internal/cli` takes about 195 s in `make check` (under parallel load).

## Known Stubs

None.

## Threat Flags

None beyond the plan's register. T-07-14 (leak): key never in argv unless `--key` (warning), never echoed; redaction before clipping; tests assert no address, host, MAC, device name or key in stdout, stderr, detail, file. T-07-15: state channel and caps bound the buffer, stale timeout on the injected clock. T-07-16: entity and proto checks plus the applied-level check. T-07-17: out-is-input guard for plan and key files, file written only after a complete run, holes kept. T-07-SC: `go.mod`/`go.sum` unchanged.

## Next Phase Readiness

- 07-06 (spikes): `NativeBoard.Stats().Stock` carries the stock cross-check readings with `AfterT`; the lookahead bound for the batch and sample period S2 picks is `measure.MinDwell`, to be recorded there. `--sample-ms`/`--batch` are flags.
- 07-09 (hardening): preflight, explicit X on abort and the gap rule hook into `RunCmd.Run` between `NewNativeBoard` and `measure.Run` using `Stats().Holes` and `OtherPulses`; `failure()` already maps interruption.
- Real-board risks the fake cannot show (D7): tie order of go events and records, switch stamps later than planned (handled by using the next go time as segment end), idle sampling after the end event.
- The maintainer's cross-check layout decision (one stock channel on port 1 or one per port) is accepted by the Meter either way (`TestNativeBoardFirmwareMismatch/one_stock_sensor_on_port_1`).

## Self-Check: PASSED

- Files exist: meter.go, meter_test.go, native.go, native_test.go, meterfake.go, analyze_run.go, analyze_run_test.go (created); plan.go, plan_test.go, fakeboard.go, analyze.go, codes.go (modified).
- Commits `2af344a`, `522ea97`, `6901491`, `c83ca82`, `bbd3d72`, `4daef85` exist; `git rev-list --count e3275af..HEAD` = 6.
- Acceptance criteria re-run on the final tree: `TestFanAnalyzeRunTracer`, `TestRegistryMatchesCallSites`, `TestRunnerNamesNoBoardImplementation`, the ten NativeBoard/Meter tests, `TestFakeBoardSegment`, `TestFanAnalyzeQuantised`, `TestFanAnalyzeRun*`, `TestPlan*` pass under `-race`; `grep -n 'CheckLookahead\|DialMeter'` lists CheckLookahead (line 89) before DialMeter (line 99); `measure.go` has no diff; go.mod/go.sum clean; `make check` otherwise green except the unrelated engine flake above.
