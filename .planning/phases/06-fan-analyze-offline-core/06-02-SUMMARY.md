---
phase: 06-fan-analyze-offline-core
plan: 02
subsystem: analysis
tags: [go, ndjson, recording, plan-validation, holdout, fixtures, caps]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-01 tracer: recording types, Writer, Read, measure.Board/Run/FakeBoard, ResolvePlan, PlanError"
provides:
  - "recording.Read refuses every malformed, out-of-order or oversized recording with its line; caps in a fixed order; Recording.Gaps"
  - "recording.ValidateSamplePeriod, ValidatePlan, PlanRuleError: the one timing rule set shared by plan validation, the reader, measure.Run and the FakeBoard"
  - "measure.HoldoutPlan (97 segments, 1135 s, three repeat passes) and strict TOML plan files (LoadPlanFile, ResolvePlan with located errors)"
  - "fanlib.LocateTOMLError for other strict TOML files"
  - "testdata/fans-v2/analyze-fan2.toml and analyze-noctua.toml (pinned never-stops copy): the D-25 fixtures"
affects: [06-03, 06-04, 06-05, 06-06, 06-07, 06-08, 07-fan-analyze-run]

actuals:
  tokens: 24500
  tasks: 3
  commits: 6
plan_head_before: b5921e1fb3dc10b96f1e9e4603c680b39d95bc19
plan_head_after: 93247324779282230f955cc6b0d4a6705b6b930c
commits: 6

tech-stack:
  added: []
  patterns:
    - "one timing rule set in recording, called by ResolvePlan, LoadPlanFile, measure.Run, NewFakeBoard and the reader"
    - "reader decodes with encoding/json/v2 (RejectUnknownMembers): duplicate keys, invalid UTF-8 and trailing data are refused; one decode per body line"
    - "caps checked file, line, header, sample so the cap that binds is deterministic"

key-files:
  created:
    - internal/analyze/recording/recording_test.go
    - internal/analyze/measure/plan_test.go
    - internal/analyze/measure/measure_test.go
    - internal/analyze/measure/fixtures_test.go
    - internal/cli/analyze_record_test.go
    - testdata/fans-v2/analyze-fan2.toml
    - testdata/fans-v2/analyze-noctua.toml
  modified:
    - internal/analyze/recording/recording.go
    - internal/analyze/measure/plan.go
    - internal/analyze/measure/measure.go
    - internal/analyze/measure/fakeboard.go
    - internal/fanlib/fanlib.go
    - internal/cli/analyze.go

key-decisions:
  - "SEQ-GAPS: a sample seq must increase but may skip; the reader counts the skipped ones in Recording.Gaps"
  - "CAPS: line 1 MiB, file 64 MiB, 800,000 samples, 2,000 segments, 2 h of plan, checked in that order; the longest valid plan (2 h at 10 ms) is 720,000 samples and 35.7 MiB"
  - "TIMING-RULE: sample period 10..10000 ms and a multiple of 10 ms; dwell a multiple of 10 ms and at least one sample period; a violation is plan_invalid (exit 1) before anything is written"
  - "The reader decodes with encoding/json/v2: the v1 API of Go 1.27 keeps the last of a duplicate key, v2 refuses it"
  - "D25-NOCTUA: the never-stops fixture is a pinned copy of the shipped Noctua, so library edits cannot move the tests"

patterns-established:
  - "PlanError grows a Col field; the CLI plan_invalid detail carries col when set"
  - "Tests that assert a verify outcome use seeds 21 and up (D-30)"

requirements-completed: [ANLZ-02]

coverage:
  - id: D1
    description: "Every malformed, out-of-order or truncated recording is refused with file:line (recording_invalid, exit 2); gaps counted; Writer then Reader is the identity and SHA256 is the file's"
    requirement: ANLZ-02
    verification:
      - kind: unit
        ref: "go test -race -run 'TestReadRefuses|TestReadGaps|TestWriteReadRoundTrip|TestReadSHA256' ./internal/analyze/recording/ (48 refusal cases)"
        status: pass
      - kind: integration
        ref: "go test -race -run TestFanAnalyzeRecordingRefused ./internal/cli/"
        status: pass
    human_judgment: false
  - id: D2
    description: "Caps at the limit and one over (line, file, sample, segment, plan duration), each asserting the cap that binds; the longest valid plan fits"
    requirement: ANLZ-02
    verification:
      - kind: unit
        ref: "go test -race -run TestReadCaps ./internal/analyze/recording/ (about 20 s under -race)"
        status: pass
    human_judgment: false
  - id: D3
    description: "holdout plan and strict TOML plan files; sample period recorded in the header and read back; verify passes the true fan at 50, 100 and 200 ms (seeds 21..23)"
    requirement: ANLZ-02
    verification:
      - kind: unit
        ref: "go test -race -run 'TestPlan' ./internal/analyze/measure/"
        status: pass
      - kind: integration
        ref: "go test -race -run TestFanAnalyzePlanAndPeriod ./internal/cli/"
        status: pass
    human_judgment: false
  - id: D4
    description: "One timing rule for plan validation, runner and Board: every accepted (dwell, period) pair records and reads back, every refused pair is a located plan_invalid with nothing written"
    requirement: ANLZ-02
    verification:
      - kind: unit
        ref: "go test -race -run 'TestValidatedPlansRecord|TestValidatePlan|TestRunRefusesShortDwell|TestFakeBoardRefuses' ./internal/analyze/..."
        status: pass
    human_judgment: false
  - id: D5
    description: "The runner uses only the Board interface (scripted non-Fake board; measure.go names no concrete board)"
    requirement: ANLZ-02
    verification:
      - kind: unit
        ref: "go test -race -run 'TestRunUsesOnlyTheBoardInterface|TestRunnerNamesNoBoardImplementation' ./internal/analyze/measure/"
        status: pass
    human_judgment: false
  - id: D6
    description: "D-25 fixtures: fan2 values and the pinned never-stops Noctua; each records both plans on Arctic, fan2 and Noctua; the Noctua rests above 300 rpm"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run TestFixture ./internal/analyze/measure/"
        status: pass
    human_judgment: false

duration: 75min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 02: Strict Recording Reader, Holdout Plan and Plan Files Summary

**`recording.Read` now refuses every malformed, out-of-order or oversized recording with its line under ordered caps, one timing rule set (`ValidateSamplePeriod`, `ValidatePlan`) governs plans, the runner, the FakeBoard and headers, and the holdout plan, TOML plan files and the D-25 fixtures (fan2, pinned never-stops Noctua) are in place.**

## Performance

- **Duration:** about 75 min (estimated; start time not captured across shells)
- **Completed:** 2026-11-13
- **Tasks:** 3 (all TDD, RED commit then GREEN commit each)
- **Files:** 6 modified, 7 created

## Accomplishments

- Reader: 48 refusal cases each assert the exact 1-based line; missing keys, foreign keys, negative or out-of-range values, backwards time, a span without a sample and a truncated recording are all located. Duplicate keys are refused.
- Caps: line 1 MiB, file 64 MiB (also from `os.Stat` in `ReadFile`), 800,000 samples, 2,000 segments and 2 h of plan, each at the limit and one over. The longest valid plan (2 h at 10 ms) is 720,000 samples and 35.7 MiB, under the 48 MiB bound the test asserts.
- Timing rule: `ValidateSamplePeriod` and `ValidatePlan` are called by `ResolvePlan`, `LoadPlanFile`, `measure.Run`, `NewFakeBoard` and the reader. A violation is `plan_invalid` (exit 1) with `detail.flag`, `detail.segment` or `detail.file`/`line` before any byte is written; `TestValidatedPlansRecord` shows every accepted pair records and reads back.
- Holdout plan: 97 segments, 1135 s, no sweep duty shared with the default plan, three repeat passes (D-32). Plan files: strict TOML (`name`, `[[segment]]` with `role`, `duty`, `dwell_s`, `group`), 64 KiB cap, regular files only; the header carries the segment list, so the recording reads back without the file.
- Verify passes the true Arctic on holdout recordings at 50, 100 and 200 ms (seeds 21, 22, 23): the period is read from the file.
- Fixtures: `analyze-fan2.toml` (ppr 4, noise 25, coast 8 s, start delay 0.9 s) and `analyze-noctua.toml`, a pinned copy of the shipped Noctua (only the first comment line and the name differ).

## Task Commits

1. Task 1 RED `959dda5` test; GREEN `6548da3` feat (strict reader, caps, gaps, ValidatePlan)
2. Task 2 RED `64e3d16` test; GREEN `c658162` feat (holdout, plan files, one timing rule, Board seam tests)
3. Task 3 RED `47fc8c3` test; GREEN `9324732` feat (D-25 fixtures)

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] encoding/json (v1 API) does not refuse duplicate keys in Go 1.27**
- **Found during:** Task 1 (the duplicate-key refusal case)
- **Issue:** the plan, RESEARCH and the project stack notes say Go 1.27's v2-backed `encoding/json` refuses duplicate object names. In this toolchain `json.Unmarshal` into a struct keeps the last value, so `"seq":1,"seq":2` was accepted.
- **Fix:** the reader decodes with `encoding/json/v2` (`jsonv2.Unmarshal`, `RejectUnknownMembers(true)`), which refuses duplicates, invalid UTF-8 and trailing data. The Writer still uses the v1 encoder (byte-identical output, 06-01 recordings unchanged).
- **Files modified:** internal/analyze/recording/recording.go
- **Commit:** 6548da3

**2. [Rule 2 - Missing validation] t_us bounded to 4 h after the first cmd, negative t_us and seq refused**
- **Found during:** Task 1 (T-06-04 review of `replay.Run`, which allocates `End/Tick` entries)
- **Issue:** the plan's rule list orders time but does not bound it, so a recording with one sample at t_us 9e18 passed the reader and made verify allocate for billions of ticks.
- **Fix:** a line more than 4 h (twice the plan cap) after the first cmd is refused; negative t_us and negative seq are refused. A replay is then at most 1.44 million ticks.
- **Files modified:** internal/analyze/recording/recording.go (TestReadRefuses covers them)
- **Commit:** 6548da3

**3. [Rule 2 - Missing validation] A cmd or sample line must carry every key; the other kind's keys are refused**
- **Issue:** a missing `n`, `t_us` or `duty` decoded as 0 and could pass the ordering rules.
- **Fix:** both kinds decode into one struct of pointers (one decode per line); a missing key or a key of the other kind is a located error. This also halved the read time of the 800,000-sample case.
- **Commit:** 6548da3

**4. [Plan detail] PlanError.Col, `detail.col` and the `--plan` help text**
- The plan's behavior list asks for a PlanError with Line and Col, but `PlanError` had no Col. Added `Col` (rendered `file:line:col:`) and `detail.col` in `planError`; the plan said no CLI source file changes, so `internal/cli/analyze.go` got these two small edits plus the `--plan` help naming `holdout` and plan files.
- **Commit:** c658162

**5. [Plan detail] Segment messages not prefixed with the plan name**
- The plan says segment errors carry `Msg: "plan <name>: ..."`. `PlanError.Error` already renders `plan: segment N: msg` for a segment, so only whole-plan messages are prefixed with the plan name; a plan-file segment message is prefixed `segment N:` (the file's Error form has no other place for it).

**6. [Plan detail] Wall-clock lint**
- The first TestReadCaps logged its runtime with `time.Now`; `TestNoWallClock` refused it (it covers tests). The timing is now read off `go test`'s own `ok` line (about 20 s under -race, under the 30 s the plan allows).

**Total deviations:** 6 (1 Rule 1, 2 Rule 2, 3 plan details). **Impact:** none on the plan's contracts; no exported identifier of 06-01 was renamed (`PlanError` gained a field).

### RED evidence

The plan has `type: execute`, so the plan-level TDD gate file is not required. Each task's RED commit failed on behaviour, not on compilation: Task 1 (the reader and ValidatePlan cases failed against stubs), Task 2 (invalid plans reached the Board, plan files and holdout missing), Task 3 (fixture files absent). `gsd_run check tdd-red-evidence` was not run.

## Known Stubs

None.

## Threat Flags

None beyond the plan's register: T-06-04 (caps in fixed order, plan file 64 KiB), T-06-05 (finite and range checks), T-06-06 (control characters and lengths in header and plan strings), T-06-20 (one timing rule) and T-06-SC (go.mod and go.sum unchanged; `encoding/json/v2` is the standard library) are mitigated. The 4 h span bound (deviation 2) is an addition to T-06-04.

## Verification

- `make check` is green (gofmt, vet, every test under -race, the C++ tests); `git diff --exit-code go.mod go.sum fans/` is clean.
- TestFanAnalyzeTracer (06-01) passes unchanged: a FakeBoard recording satisfies every new rule.
- TestReadCaps takes about 20 s under -race (two reads of 800,000 samples).

## Next Phase Readiness

06-03 (replay equals engine) and 06-04 can import the contracts unchanged. The holdout plan, plan files, the sample-period parameter and both fixtures are ready for 06-05..06-08.

## Self-Check: PASSED

All created files exist on disk and commits 959dda5, 6548da3, 64e3d16, c658162, 47fc8c3 and 9324732 are in `git log`.
