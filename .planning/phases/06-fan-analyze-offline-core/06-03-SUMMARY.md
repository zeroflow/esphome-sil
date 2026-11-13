---
phase: 06-fan-analyze-offline-core
plan: 03
subsystem: analysis
tags: [go, replay, engine, equivalence, pulses, tests]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "replay.Run, model.Tick/FrameStep/SampleStep, Plant.Pulses, fanlib.LoadFile (06-01)"
provides:
  - "TestReplayMatchesEngine: replay.Run equals the engine's port 1 samples and rpm frames bit for bit on the Manual clock, for a pulse-tach and an ideal-tach fan"
  - "engine tick, rpmFrameStep, sampleStep as aliases of the model cadence constants"
  - "pinned replay determinism, tick-pattern independence of the pulse count, command placement and CountsOnly"
  - "pinned Plant.Pulses: cumulative, equal to the drained frames, kept-pulses-only under tach faults, 0 for an ideal tach"
affects: [06-04, 06-05, 06-06, 06-07, 06-08]

actuals:
  tokens: 4700
  tasks: 2
  commits: 2
plan_head_before: a092ce3ba9c04d28922367222989c95908dee3fb
plan_head_after: 544f438d4af83982776d56798e086a55687460e2
commits: 2

tech-stack:
  added: []
  patterns:
    - "Equivalence test lives in package engine and imports replay, so analyze code never imports engine"
    - "External test package replay_test (measure imports recording imports replay)"

key-files:
  created:
    - internal/engine/replay_equivalence_test.go
    - internal/replay/replay_test.go
    - internal/model/pulses_test.go
  modified:
    - internal/engine/engine.go

key-decisions:
  - "replay.go needed no change: the 06-01 tracer already follows the engine's per-tick order, command placement and send-on-change frame rule"
  - "The engine's first port1.rpm frame is the hello snapshot at t=0; the test checks it and compares the frames after it with the replay frames passed through the send-on-change rule from float32(0)"

patterns-established:
  - "Mutation check for a characterization test that is green on first run: break the implementation three ways and confirm the test names the first differing index"

requirements-completed: [ANLZ-03]

coverage:
  - id: D1
    description: "replay.Run reproduces the engine's port 1 sample events and port1.rpm frames exactly (t, duty, shaft rpm, tach reading, float32 frame value) for the schema 2 Arctic (ppr 2, noise 20, seed 7) and the ideal-tach v0.1.0 Arctic over a 32 s duty script"
    requirement: ANLZ-03
    verification:
      - kind: unit
        ref: "go test -race -count=3 -run '^TestReplayMatchesEngine' ./internal/engine/ (6 PASS lines)"
        status: pass
    human_judgment: false
  - id: D2
    description: "replay and engine share one set of cadence constants"
    requirement: ANLZ-03
    verification:
      - kind: unit
        ref: "make test-pkg PKG=./internal/engine/ RUN='.' (all existing engine tests unchanged)"
        status: pass
    human_judgment: false
  - id: D3
    description: "replay is deterministic, its pulse count is tick-pattern independent (0 difference at all 12051 points between 100 ms and 10 ms ticks over the 1205 s default plan; bound is 1), commands apply to the first step starting at or after them, CountsOnly drops frames and samples"
    requirement: ANLZ-03
    verification:
      - kind: unit
        ref: "go test -race -run 'TestReplay' ./internal/replay/"
        status: pass
    human_judgment: false
  - id: D4
    description: "Plant.Pulses is non-decreasing, equals the sum of drained frame pulses, counts kept pulses only (tach_dead 0, intermittent loss 0.5 about half, wrong_ppr 4 on ppr 2 about double) and is 0 for an ideal tach"
    requirement: ANLZ-03
    verification:
      - kind: unit
        ref: "go test -race -run 'TestPulses' ./internal/model/"
        status: pass
    human_judgment: false

duration: 25min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 03: Replay equals the engine Summary

**The engine and `replay.Run` now share `model.Tick`, `model.FrameStep` and `model.SampleStep`, and `TestReplayMatchesEngine` proves the offline replay reproduces the running engine's port 1 samples and rpm frames bit for bit on the Manual clock, for both a pulse-tach and an ideal-tach fan.**

## Performance

- **Duration:** about 25 min (estimated; the start time was not captured across shells)
- **Completed:** 2026-11-13
- **Tasks:** 2 (both TDD)
- **Files:** 1 modified, 3 created

## Accomplishments

- Engine const block: `tick = model.Tick`, `rpmFrameStep = model.FrameStep`, `sampleStep = model.SampleStep`; values unchanged (10 ms, 50 ms, 100 ms), all existing engine tests pass unchanged.
- `TestReplayMatchesEngine` (subtests `pulse_tach`, `ideal_tach`): 320 samples and the full port1.rpm frame series over 32 s compared with `==`, the pulse-tach run asserted to produce tach readings. It passes three times in a row under -race.
- `TestReplayTickIndependent` runs the whole 1205 s default plan at 100 ms and 10 ms ticks; the difference is 0 pulses at all 12051 common points (the bound is 1).
- `TestReplayCommandPlacement` pins the 105 ms, 5.005 s, 5.010 s, 5.000 s and 4.995 s cases against a hand-stepped `model.Plant` reference.
- `TestPulses*` pin the cumulative counter against the frames that drain it and against the three tach faults.

## Task Commits

1. Task 1: `cffc027` test: engine const aliases and `TestReplayMatchesEngine`
2. Task 2: `544f438` test: replay and Pulses unit tests

## TDD notes

- Task 1 is a characterization test of code written in 06-01: it was green on its first run, so there is no behavioural RED run. To show it can fail, replay.go was mutated three ways and each run failed with a located message, then replay.go was restored (no diff): command applied one tick late (`At < t`) failed at sample 24 (engine rpm 93.74, replay 84.78); frames drained every 100 ms failed with engine 265 frames against replay 151; command applied two ticks late failed at sample 24.
- Task 2 tests are pins of existing behaviour and were green on first run for the same reason; `TestPlantPulses` from 06-01 already covers the Pulses regression that 06-01 fixed.
- The plan has `type: execute`, so no plan-level RED/GREEN/REFACTOR gate is required; `gsd_run check tdd-red-evidence` was not run.

## Deviations from Plan

None - plan executed exactly as written. replay.go was not changed, as the plan allows ("only if the equivalence test exposes a difference").

Two small test-design choices within the plan's latitude:
- The engine side skips `setDuty(1, 0)` at t = 0 (duty is already 0, so the harness wait would be satisfied before the frame is processed); the replay script still carries the command.
- The Task 2 timeline helper in `replay_test.go` rebuilds the script from `measure.DefaultPlan()` segments (cumulative `dwell_s`) instead of calling `recording.Script`, which needs a full Recording.

## Known Stubs

None.

## Threat Flags

None: test code and a const alias, no new input surface. `go.mod` and `go.sum` unchanged (T-06-SC); `go list -deps ./internal/replay/ ./internal/analyze/...` lists no internal/engine.

## Verification

- `go test -race -count=3 -run '^TestReplayMatchesEngine' -v ./internal/engine/`: 6 PASS lines (2 subtests x 3).
- `make test-pkg PKG=./internal/engine/ RUN='.'`: ok.
- `make test-pkg PKG='./internal/replay/ ./internal/model/' RUN='TestReplay|TestPulses'`: ok.
- `make check`: green (gofmt, vet, all Go tests under -race, model math/rand lint, C++ tests 119 and 66 passed); `git diff --exit-code go.mod go.sum` clean.

## Next Phase Readiness

fit, verify and report (06-04 onward) can judge through `replay.Run` knowing it is the engine's own trace; its exported identifiers and signatures are unchanged.

## Self-Check: PASSED

internal/engine/replay_equivalence_test.go, internal/replay/replay_test.go and internal/model/pulses_test.go exist; commits cffc027 and 544f438 are in `git log`.
