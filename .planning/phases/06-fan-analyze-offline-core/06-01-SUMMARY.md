---
phase: 06-fan-analyze-offline-core
plan: 01
subsystem: analysis
tags: [go, ndjson, recording, replay, estimator, verdict, kong]

requires:
  - phase: 05-fan-model-and-engine
    provides: model.Plant tach path, fanlib strict loader, engine cadence
provides:
  - "sil fan-analyze simulate: byte-reproducible rec_schema 1 NDJSON recording of the 102-segment default plan"
  - "sil fan-analyze verify: replay through model.Plant, one shared estimator, rms_windowed verdict with the verdict-on-failure exit contract"
  - "measure.Board seam (SetDuty, Hold, Info) with the FakeBoard behind it"
  - "model.Tick/FrameStep/SampleStep and Plant.Pulses; fanlib.Parse and LoadFile"
affects: [06-02, 06-03, 06-04, 06-05, 06-06, 06-07, 06-08, 07-fan-analyze-run]

actuals:
  tokens: 15700
  tasks: 3
  commits: 6
plan_head_before: c247bdecbc181746b27cd8cc21fcff18ae9dd5ec
plan_head_after: 73bbca7853a1263792c8f98d7d60430098e40593
commits: 6

tech-stack:
  added: []
  patterns:
    - "Board interface seam: the runner knows no concrete board; FakeBoard owns virtual time, no clock or goroutine"
    - "one estimator (estimate.Rate over Grid windows) applied to measured and replayed counts alike"
    - "resultError: a failed verdict is still the one stdout value, with stderr line and exit class of its code"

key-files:
  created:
    - internal/replay/replay.go
    - internal/analyze/recording/recording.go
    - internal/analyze/measure/plan.go
    - internal/analyze/measure/measure.go
    - internal/analyze/measure/fakeboard.go
    - internal/analyze/estimate/estimate.go
    - internal/analyze/compare/compare.go
    - internal/cli/analyze.go
    - internal/cli/analyze_test.go
    - internal/model/plant_pulses_test.go
  modified:
    - internal/model/plant.go
    - internal/fanlib/fanlib.go
    - internal/apperr/codes.go
    - internal/cli/cli.go

key-decisions:
  - "D-16 resolved: tolerance_exceeded and plan_invalid exit 1; recording_invalid, recording_unreadable and output_write_failed exit 2 (machine-written file precedent)"
  - "Recording layout REC-FMT: hdr, then per segment one cmd line followed by that segment's s lines (streamed), not all cmd lines first"
  - "The reader also refuses cmd seg outside the plan, cmd or sample times that go backwards, and a recording with no cmd line, so Spans, Script and the estimator cannot index or interpolate out of range"

patterns-established:
  - "CLI maps package errors to registered codes at the call site (fanFileError, planError, recordingError)"
  - "Tests that assert a verify outcome use seeds 21 and up (D-30)"

requirements-completed: [ANLZ-02, ANLZ-03, ANLZ-05]

coverage:
  - id: D1
    description: "sil fan-analyze simulate writes a byte-reproducible versioned recording of the default plan through the Board seam"
    requirement: ANLZ-02
    verification:
      - kind: integration
        ref: "go test -race -run TestFanAnalyzeTracer ./internal/cli/ (simulate subtests)"
        status: pass
    human_judgment: false
  - id: D2
    description: "simulate refuses an unknown plan (plan_invalid) and a failed write (output_write_failed) before writing anything"
    requirement: ANLZ-02
    verification:
      - kind: integration
        ref: "go test -race -run 'TestFanAnalyzeTracer|TestPlanErrorDetail' ./internal/cli/"
        status: pass
    human_judgment: false
  - id: D3
    description: "verify replays the recording through model.Plant, compares both count series through one estimator and prints a verdict naming its tolerance; pass for the true fan, tolerance_exceeded exit 1 for a wrong-ppr fan"
    requirement: ANLZ-05
    verification:
      - kind: integration
        ref: "go test -race -run TestFanAnalyzeTracer ./internal/cli/ (verify subtests)"
        status: pass
    human_judgment: false
  - id: D4
    description: "A corrupt (rec_schema 2, malformed line) or missing recording exits 2 with a located recording_invalid or recording_unreadable error"
    requirement: ANLZ-02
    verification:
      - kind: integration
        ref: "go test -race -run TestFanAnalyzeTracer ./internal/cli/ (recording subtests)"
        status: pass
    human_judgment: false
  - id: D5
    description: "The DefaultTolerance floor 40 rpm and k 2 are provisional starting values, tuned in 06-05 and 06-08"
    requirement: ANLZ-05
    verification: []
    human_judgment: true
    rationale: "Whether the limit is right for real recordings cannot be asserted by a test; it is calibrated later and the verdict says provisional"

duration: 45min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 01: Offline Core Tracer Summary

**`sil fan-analyze simulate` writes a seeded rec_schema 1 NDJSON recording of the 102-segment default plan through the Board seam, and `sil fan-analyze verify` replays it through model.Plant, scores rms_windowed with repeat-block repeatability, and prints a verdict naming its provisional tolerance (exit 1 with the verdict on stdout when it fails).**

## Performance

- **Duration:** about 45 min (estimated; the start time was not captured across shells)
- **Completed:** 2026-11-13
- **Tasks:** 3 (Task 1 tracer, Tasks 2 and 3 TDD)
- **Files:** 14 created or modified, plus one added test file

## Accomplishments

- Simulate: 1205 s default plan, 12050 samples at 100 ms, header + 102 cmd + 12050 s lines; same fan, seed and plan give identical bytes, another seed differs; the 1 s reading `r` is on 1205 lines.
- Verify: the true Arctic fan passes seeds 21 to 24 with rms_windowed about 24 rpm against a limit of about 46 rpm (pooled repeatability about 23 rpm); a `ppr = 4` copy fails with exit 1.
- Verdict-on-failure contract (`resultError`): stdout is the verdict, stderr `sil: tolerance_exceeded: ...`, exit 1.
- Strict recording reader with located errors; `internal/replay` depends only on `internal/model`; `internal/analyze/*` does not import engine or supervisor; go.mod and go.sum unchanged.

## Task Commits

1. Task 1 (tracer): `bd46b28` feat simulate happy path
2. Task 2 RED: `df8bd60` test; GREEN: `3b49fb2` feat (--plan, --sample-ms, plan_invalid, output_write_failed)
3. Task 3 RED: `f434236` test; GREEN: `73bbca7` feat (verify, reader, replay, estimator, compare, resultError)
4. Fix: `7f9b308` Plant.Pulses increment (see deviations)

The tracer feedback gate ran after Task 1 (auto-verifiable `<verify>` only, end-of-phase mode): the verify commands passed, so expansion continued.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Plant.pulses total was never incremented**
- **Found during:** Task 3 (verify returned rms 0 and repeatability 0 for any fan)
- **Issue:** Task 1's edit to add `pl.total += kept` in stepTach did not apply (indentation mismatch in my patch), so `Pulses()` stayed 0 and every recording had `n: 0`. Task 1's tests only counted lines and fields, so they did not notice.
- **Fix:** added the increment after `g.gatePulses += kept`; added `TestPlantPulses` (cumulative count, not drained by Frame, 0 at rest and for an ideal tach, 0 under tach_dead).
- **Files modified:** internal/model/plant.go, internal/model/plant_pulses_test.go (new)
- **Commit:** 7f9b308

**2. [Rule 1 - Plan inconsistency] Line layout of the recording**
- **Found during:** Task 1 test
- **Issue:** the plan's test text says "the next 102 lines are cmd and the rest s", but the runner it specifies writes each segment's cmd line followed by that segment's samples.
- **Fix:** kept the streaming layout (it matches the runner and the plan's REC-FMT description) and asserted the counts instead: 1 hdr, 102 cmd, 12050 s, first line after the header is a cmd.
- **Files modified:** internal/cli/analyze_test.go

**3. [Rule 2 - Missing validation] Reader sanity checks beyond the plan's tracer list**
- **Issue:** Spans and Script index `Header.Plan.Segments[cmd.Seg]` and `Cmds[0]`; Counts.At assumes strictly increasing times.
- **Fix:** the reader also refuses a cmd seg outside the plan, backwards cmd times, non-increasing sample times, a second header and a recording without a cmd line. 06-02 still owns the full refusal list and caps.
- **Files modified:** internal/analyze/recording/recording.go

**4. [Plan detail] One extra gofmt realignment**
- `internal/cli/cli.go`: registering `FanAnalyze` made gofmt realign the `Serve` field line.

**Total deviations:** 4 (2 Rule 1, 1 Rule 2, 1 cosmetic). **Impact:** none on the plan's contracts.

### RED evidence (Tasks 2 and 3)

The plan has `type: execute`, so the plan-level TDD gate file is not required; the per-task RED runs failed on behaviour assertions: Task 2 `unknown flag --plan` instead of plan_invalid, directory `--out` giving `internal` instead of output_write_failed, `planError` stub returning nil; Task 3 `unexpected argument verify` instead of verdicts and recording errors. `gsd_run check tdd-red-evidence` was not run.

## Known Stubs

None. The `period` argument of `measure.ResolvePlan` is accepted but unused until 06-02 validates it (documented in the function comment).

## Threat Flags

None beyond the plan's register: the reader caps a line at 1 MiB and a file at 64 MiB (T-06-01), `writeFileAtomic` uses a temp file and rename and refuses a directory (T-06-02), the header holds only fixed fields (T-06-03), no new dependency (T-06-SC).

## Verification

- `make test-pkg PKG=./internal/cli/ RUN=TestFanAnalyzeTracer` passes under -race with 16 PASS subtests; TestPlanErrorDetail and the apperr registry test pass.
- apperr, fanlib, model, lint, engine tests, `make vet`, `make fmt-check` pass; `go test ./...` is green; the replay and analyze dependency checks and `git diff --exit-code go.mod go.sum` pass.
- Acceptance criteria of all three tasks re-run and met. internal/model/tach.go is unchanged.

## Next Phase Readiness

06-02 (reader caps and full refusal list, holdout plan, plan files) and 06-03 (replay equals the engine on the Manual clock) can build on these contracts unchanged.

## Self-Check: PASSED

All created files exist on disk and commits bd46b28, df8bd60, 3b49fb2, f434236, 7f9b308 and 73bbca7 are in `git log`.
