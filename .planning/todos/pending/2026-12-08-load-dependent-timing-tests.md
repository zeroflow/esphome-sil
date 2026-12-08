---
created: 2026-12-08
title: Timing tests that fail only under full-suite load
area: e2e, internal/engine, internal/cli
source: maintainer, during openspec change p12-pro-model task 9.1 ("treat as flake")
---

## Problem

These tests failed once in a full `make check` or `make e2e` run and passed every time when run alone
(`go test -run <name>`, with and without `-race`):

- `e2e` TestLEDFrames: `rainbow_rate` saw frame 49 at 49000 us after frame 48 (want >= 50000, the 20 Hz cap);
  in another run `pulse_rate` failed as well. Logs: `reports/p12/e2e-9.1.log`, `reports/p12/e2e-9.1b.log`
  (gitignored, local only).
- `internal/engine` TestReplayMatchesEngine, TestEngineReplugStopFanBelowStartDutyStaysStopped,
  TestEngineSetButtonSendsOneFrameAtTheEdge,
  TestEngineReplugSwapsFanAndResetsToRest.
- `internal/supervisor` TestSetRollbackDoesNotRaceSet ("the simulator engine did not start", once in
  `go test -short ./...`).
- `internal/cli` TestFanAnalyzeRunAbort: about 1 failure in 4 runs, already at f1463ba (before p12-pro-model).

## Worth checking first

The LED gap is exactly 49000 us, a whole number of milliseconds. That points at the firmware's rate cap
comparing `millis()` values, where two frames 49.x ms apart pass a `>= 50 ms` check after rounding, rather
than at pure scheduler load. If so the fix is in the cap (or in the test's tolerance), not in the runner.

## Wanted

Each test is deterministic under load, or its tolerance states why it is what it is.
