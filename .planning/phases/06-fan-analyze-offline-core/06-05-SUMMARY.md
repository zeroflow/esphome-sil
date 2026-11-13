---
phase: 06-fan-analyze-offline-core
plan: 05
subsystem: analysis
tags: [go, verify, tolerance, repeatability, calibration, mutants, toml]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-01 compare/estimate/replay tracer; 06-02 holdout plan, plan files, LocateTOMLError, fan2 and Noctua fixtures; 06-04 estimate.Tail, fanlib.Marshal and the fit verb (in-sample case)"
provides:
  - "compare.Verify scores every sweep point, step, start and ramp of a held-out recording: steady_up/down_<duty>, steady_bias_up/down, t90_step<i>_<from>_<to>, start_latency, start_duty, stop_duty (D-28), start_duty_rms, stop_duty_rms, rms_windowed, each with its own max(floor, k x repeatability) limit"
  - "Verdict.{Plan, Holdout, Skipped, Repeatability} and Metric.NearThreshold; repeatability from the recording's own repeat block (steady, rms, t90 classes, three pass pairs)"
  - "compare.LoadTolerance and ToleranceError (strict TOML schema 1, sha256 in the verdict); sil fan-analyze verify --tolerance FILE; apperr code tolerance_invalid"
  - "TuningSeeds, AcceptanceSeeds, RecordingSeeds (D-30), TestTrueFanPasses, TestMutantsFail, TestDutyMetricResolution, TestToleranceCalibration"
affects: [06-06, 06-07, 06-08, 07-fan-analyze-run, 08-hold-out-run]

actuals:
  tokens: 18600
  tasks: 2
  commits: 2
plan_head_before: 1ddb0c6af0f66486e6888d9cc6b9fb287546d1ed
plan_head_after: 1ad0204f7566545c381caf1a1a6137bf38dd0c21
commits: 2

tech-stack:
  added: []
  patterns:
    - "one scorer collects metrics and skips; a metric whose numbers are not finite is skipped with a reason, never emitted as NaN"
    - "threshold-adjacent sweep points (D-31) carry their own relaxed floor/k and a near_threshold flag in the verdict"
    - "calibration helpers (TuningSeeds, AcceptanceSeeds, RecordingSeeds) exported from a _test.go file for the external test package of 06-08"

key-files:
  created:
    - internal/analyze/compare/metrics.go
    - internal/analyze/compare/repeat.go
    - internal/analyze/compare/tolerance.go
    - internal/analyze/compare/compare_test.go
    - internal/analyze/compare/calibration_test.go
    - internal/analyze/compare/tolerance_test.go
    - internal/cli/analyze_verify_test.go
    - .planning/phases/06-fan-analyze-offline-core/deferred-items.md
  modified:
    - internal/analyze/compare/compare.go
    - internal/cli/analyze.go
    - internal/cli/analyze_test.go
    - internal/apperr/codes.go

key-decisions:
  - "DefaultTolerance after one tuning pass on seeds 1..20: t90.floor_s 1.2 -> 2.5, rms floor_rpm 40 -> 32 and k 2 -> 1.5; every other value is the planned starting value (below)"
  - "Arctic tau_up x2 is the weakest mutant (value/limit 1.07 by rms_windowed on both seed sets); t90 is too noisy to carry it (true-fan t90 deviations reach 2.3 s), so the rms limit does"
  - "start_latency is skipped when either series never reaches 3 pulses in the start segment (plan text 'never reached in either series'); the steady and rms metrics see such a fan"
  - "start_latency reports the t90 repeatability class (the time class); steady_bias reports steady r / mean replay rpm"
  - "start_duty is scored, not skipped, when only one series is already running before the ramp_up (that series' start is the first ramp duty); it is skipped only when both are"
  - "duty rms (start_duty_rms, stop_duty_rms) uses every 1 s window inside the ramp spans, without the 1 s settle exclusion of rms_windowed"

requirements-completed: [ANLZ-05]

coverage:
  - id: D1
    description: "verify reports the full per-test metric set of a hold-out recording (11 families), every sweep point scored (19 steady metrics on the holdout plan, none skipped), threshold-adjacent points with the relaxed D-31 limit and near_threshold true"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "go test -race -run 'TestVerifyFullMetricSet|TestThresholdAdjacentPointsScored|TestSteadyBiasLeavesOutThresholdPoints' ./internal/analyze/compare/"
        status: pass
    human_judgment: false
  - id: D2
    description: "A noise-free recording verified against its own fan scores exactly 0 on every metric; quantisation alone (a fractional pulse phase) stays below every floor; the Noctua and a plan without ramps list start_duty and stop_duty in skipped with reasons"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "go test -race -run 'TestNoiseFreeScoresZero|TestQuantisationAloneNeverFails|TestDutyMetricsSkip' ./internal/analyze/compare/"
        status: pass
    human_judgment: false
  - id: D3
    description: "Boundary and precision contracts: a metric equal to its limit passes and the next float above fails; the verdict JSON round-trips value <= limit == pass; no NaN is ever emitted; skipped is an array"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "go test -race -run 'TestScoreBoundary|TestVerdictPrecisionRoundTrip' ./internal/analyze/compare/"
        status: pass
    human_judgment: false
  - id: D4
    description: "Repeatability from the recording's own repeat block over three pass pairs (steady, rms, t90), source none with zeros and limits = floors without one; hold-out flag false when the fan was fitted from the recording"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "go test -race -run 'TestRepeatability|TestHoldoutFlag' ./internal/analyze/compare/"
        status: pass
    human_judgment: false
  - id: D5
    description: "Pre-registered tolerance file: strict TOML, every key required, bounded values, file:line:col errors, sha256 and provisional flag in the verdict (tolerance_invalid exit 1)"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "go test -race -run TestLoadTolerance ./internal/analyze/compare/"
        status: pass
      - kind: integration
        ref: "go test -race -run TestFanAnalyzeVerify ./internal/cli/"
        status: pass
    human_judgment: false
  - id: D6
    description: "The true fan passes and each of the six D-17 mistakes fails on Arctic, fan2 and a noise-0 Arctic: tuning seeds 1..20 and the disjoint acceptance seeds 21..40; D-28 duty resolution pinned at exactly 0.02 (passes) and 0.03 (fails)"
    requirement: ANLZ-05
    verification:
      - kind: unit
        ref: "SIL_ANALYZE_SEEDS=20 go test -count=1 -run '^(TestToleranceCalibration|TestTrueFanPasses|TestMutantsFail|TestDutyMetricResolution)$' ./internal/analyze/compare/"
        status: pass
    human_judgment: false
  - id: D7
    description: "DefaultTolerance values are provisional starting values calibrated on synthetic fans only; real recordings may need other floors, and Phase 8 freezes a tolerance file before the hold-out run"
    requirement: ANLZ-05
    verification: []
    human_judgment: true
    rationale: "Whether the limits are right for a real fan cannot be asserted by a test on synthetic recordings; the verdict says provisional"

duration: 60min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 05: Verify acceptance mechanism Summary

**`sil fan-analyze verify` now scores every sweep point, step, start and ramp of a held-out recording against its own max(floor, k x repeatability) limit (repeatability from the recording's repeat block), takes a pre-registered `--tolerance` file whose sha256 is named in the verdict, and a calibration over 3 fans x 20 tuning seeds plus 20 disjoint acceptance seeds shows the true fan passing and all six D-17 mistakes failing.**

## Performance

- **Duration:** about 60 min (estimated; the start time was not captured across shells)
- **Completed:** 2026-11-13
- **Tasks:** 2 (both `tdd="true"`, see deviation 1)
- **Files:** 12 created or modified

## Accomplishments

- Metric set: per sweep dwell `steady_up_<duty>` / `steady_down_<duty>` (5 s tail via `estimate.Tail`, none skipped for its duty), `steady_bias_up/down`, `t90_step<i>_<from>_<to>` (2 s windows at 0.1 s stride, steps of at least 500 rpm), `start_latency` (3 pulses, interpolated), `start_duty` and `stop_duty` (D-28 direct detectors, value rounded to 1e-6 so two 0.01 ramp steps equal the literal 0.02), `start_duty_rms`, `stop_duty_rms`, `rms_windowed`.
- D-31: a sweep point within 0.03 (+1e-9) of the verified fan's own start duty (up) or stop duty (down) takes floor max(60 rpm, 10 % of the replay rpm), k 3 and `near_threshold: true`. On the holdout plan this relaxes Arctic `steady_up_0.12`, fan2 `steady_up_0.18` and `steady_down_0.12`, and the Noctua's `steady_up_0.18`; none is skipped. The 0.03 / 0.04 boundary is tested on a plan file.
- Repeatability (D-13/D-32): steady (5 s tails), rms (1 s windows aligned from each pass start) and t90 classes, each r = sqrt(mean((a-b)^2/2)) pooled over the three pass pairs; source `none` with zeros and limits equal to floors without a repeat block.
- The verdict also carries `plan`, `holdout` (false iff `[measured].recording_sha256` equals the recording's sha256, with an "in-sample" note on stderr), `skipped` (always an array) and the tolerance source, sha256 and provisional flag; the stderr line repeats them.
- `LoadTolerance`: strict TOML (schema 1, `provisional`, `[steady]`, `[steady_bias]`, `[t90]`, `[start_latency]`, `[duty]`, `[duty_rms]`, `[rms]`), every key required, finite and bounded values, 64 KiB cap, located errors; `tolerance_invalid` exits 1.
- Noise-free self-verification scores exactly 0 on every metric (default and holdout plan, Arctic and fan2).

## Final DefaultTolerance (provisional)

| Block | Values |
|-------|--------|
| steady | floor_rpm 30, floor_rel 0.03, k 3, threshold_margin 0.03, near_floor_rpm 60, near_floor_rel 0.10, near_k 3 |
| steady_bias | floor_rel 0.02, k 0 |
| t90 | floor_s **2.5** (start 1.2), floor_rel 0.35, k 3, min_step_rpm 500 |
| start_latency | floor_s 0.5, k 0 |
| duty | floor 0.02, k 0 (fixed, D-28) |
| duty_rms | floor_rpm 40, k 0 |
| rms | floor_rpm **32** (start 40), k **1.5** (start 2) |

**Tuning passes used: 1 of 5.** The first run on the starting values (not a pass) failed on tuning seeds 4, 7, 11, 15, 18: the true Arctic failed `t90_step2_0.45_0.8` twice (value 2.3 s against a limit of 1.2 s) and the Arctic `tau_up x2` mutant passed three times (every metric under its limit; best rms_windowed 42 rpm against limits of 44 to 53 rpm). Pass 1 changed only floors and k: t90 floor_s 1.2 to 2.5 and rms floor 40 to 32 rpm with k 2 to 1.5. It held on the tuning seeds, and the out-of-sample run on seeds 21..40 held without further change. threshold_margin, the method constants and the duty floor 0.02 were not touched.

## Margins (value / limit; 1.00 is the limit)

Tuning seeds 1..20 (TestToleranceCalibration), true fans, worst over seeds: Arctic rms_windowed 0.78, steady_down 0.84, steady_up 0.80, t90 0.92, stop_duty_rms 0.75, start_duty_rms 0.62, steady_bias_down 0.47, **steady_near 0.30**, start_duty and stop_duty 0.00; fan2 **steady_down 1.00 (seed 10, at the limit, passes)**, steady_up 0.86, rms_windowed 0.74, stop_duty_rms 0.74, t90 0.69, steady_bias_down 0.44, **steady_near 0.40**; noise-0 Arctic 0.00 everywhere. Mutants, weakest seed (largest value/limit, metric): Arctic tau_up x2 **1.07** (rms_windowed), noise-0 Arctic tau_up x2 1.20, fan2 tau_up x2 2.03 (rms_windowed); start delay +1 s 1.90 / 2.00 / 1.80 (start_latency); curves swapped 2.03 / 2.28 / 2.66 (steady_bias_down); curves +10 % about 4.4 (steady_bias); ppr x2 about 25 and ppr /2 about 49 (steady_bias). steady_near on mutants (min..max over seeds): Arctic tau_up 0.00..0.30, curves +10 % 0.50..0.90, curves swapped 0.00..0.40, ppr /2 3.17..5.80; fan2 curves +10 % 0.50..1.10, curves swapped 0.90..1.50.

Acceptance seeds 21..40 (TestTrueFanPasses, TestMutantsFail, TestDutyMetricResolution; run once at SIL_ANALYZE_SEEDS=20), true fans: Arctic rms_windowed 0.78, steady_down 0.73, steady_up 0.75, t90 0.52, stop_duty_rms 0.71, **steady_near 0.20**; fan2 steady_down 0.88, rms_windowed 0.77, steady_up 0.67, t90 0.69, **steady_near 0.50**; noise-0 Arctic 0.00. Mutants, weakest seed: Arctic tau_up x2 **1.07** (seed 22), noise-0 Arctic tau_up x2 1.20, fan2 tau_up x2 2.08; start delay 1.80 / 2.00 / 1.90; curves swapped 1.91 / 2.28 / 2.54; curves +10 % about 4.4; ppr x2 about 25, ppr /2 about 49. steady_near on mutants: Arctic tau_up 0.00..0.20, curves +10 % 0.40..0.80, curves swapped 0.10..0.50; fan2 tau_up 0.29..1.10, curves swapped 0.83..1.65.

Two margins are thin and worth a maintainer's eye: the Arctic `tau_up x2` mutant sits at 1.07 on both seed sets (only rms_windowed catches it on some seeds), and one fan2 true-fan steady_down point reached exactly the limit on tuning seed 10.

## Task Commits

1. Task 1: `6f6786f` feat(06-05) verify scores every sweep point, step, start and ramp (metrics, repeat block, verdict fields, 10 tests, the one-line change in `TestFanAnalyzeTracer`)
2. Task 2: `1ad0204` feat(06-05) tolerance file, `--tolerance`, `tolerance_invalid`, calibration and mutant tests, tuned `DefaultTolerance`

## Deviations from Plan

**1. [Process] TDD red step not committed separately.** Both tasks are `tdd="true"` in a `type: execute` plan. I wrote the implementation and its tests together and committed once per task, so there is no RED-only commit and no recorded failing run for the contract tests (`gsd_run check tdd-red-evidence` was not run; the plan-level TDD gate file is not required for `type: execute`). The first calibration run on the starting values did fail, which is the one real red-to-green cycle (tuning pass 1).

**2. [Rule 3 - Missing artifact] `tolerance_test.go` added.** The plan lists `TestLoadTolerance` but no file for it; it lives in `internal/analyze/compare/tolerance_test.go`. `deferred-items.md` was added for the two pre-existing flakes below.

**3. [Plan detail] In-sample CLI case uses the mini plan.** The plan says simulate the default plan, fit, verify. The CLI test uses the 99 s mini plan of `analyze_fit_test.go` (`writeRecording` + `fit --base`), which costs about a second instead of several; the in-sample flag logic is identical. The reverse (same fitted file against the holdout recording gives `holdout: true`) is asserted as well.

**4. [Disclosure] Acceptance seeds seen before tuning.** My first run of the new tests used the default N = 4 (seeds 21..24), so I saw their margins (the Arctic tau_up x2 mutant passing on two) before the tuning run. The tuning decision (pass 1) was taken from the tuning-seed run alone, which showed the same failures, and nothing was tuned against seeds 21 and up. The out-of-sample run on 21..40 was made once, after the pass.

**5. [Interpretation] start_latency skip rule.** "never reached in either series is skipped" is read as: skipped when either series never reaches 3 pulses in the start segment (the metric is a difference, so one missing side has no value).

**Total deviations:** 5 (one process, one missing artifact, three interpretations/details). **Impact:** none on the plan's contracts.

## Known Stubs

None.

## Threat Flags

None beyond the plan's register. T-06-11 (tolerance tampering): strict decode, every key required, bounded values, 64 KiB cap, sha256 and provisional flag printed in the verdict and on stderr (`TestLoadTolerance`, `TestFanAnalyzeVerify`). T-06-12 (in-sample as hold-out): `Verdict.Holdout` false and a stderr note (`TestHoldoutFlag`, CLI in-sample case). T-06-21 (D-31 relaxation): applies only within threshold_margin 0.03, values are named constants and required file keys, each relaxed metric prints floor, k and `near_threshold`, all six mutants still fail (`TestThresholdAdjacentPointsScored`, `TestMutantsFail`). T-06-SC: `git diff --exit-code go.mod go.sum` is clean.

## Issues Encountered

Two pre-existing flaky tests outside this plan's files (logged in `deferred-items.md`): `internal/engine` `TestEngineSnapshotCarriesCurrentRPM` failed once in the first parallel `make check` (passes alone, 5 of 5, and on the rerun), and the `internal/web` test binary hung once in the second parallel `make check` (it passes alone in 6 s). The complete `make check` was therefore not obtained in one clean run: the first run had every other package green, the second was cut off at `internal/web`; that package, `fmt-check`, `vet` and `test-cpp` were then run alone and pass. `git diff --exit-code go.mod go.sum` is clean.

## Verification

- `make test-pkg PKG='./internal/analyze/compare/ ./internal/cli/ ./internal/apperr/' RUN='TestTolerance|TestTrueFanPasses|TestMutantsFail|TestDutyMetricResolution|TestFanAnalyzeVerify|TestFanAnalyzeTracer|TestRegistry|TestLoadTolerance'` passes under -race.
- `SIL_ANALYZE_SEEDS=20 go test -count=1 -run '^(TestToleranceCalibration|TestTrueFanPasses|TestMutantsFail|TestDutyMetricResolution)$' ./internal/analyze/compare/` passes (no SKIP, 60 + 60 + 60 + 40 subtests).
- Task 1 verify command (compare + cli, TestVerify..TestFanAnalyzeTracer) passes under -race; `TestRegistryMatchesCallSites` passes with `tolerance_invalid` registered as ExitFailed.

## Next Phase Readiness

06-06 (fit recovery) and 06-08 (fitted calibration) can call `TuningSeeds`, `AcceptanceSeeds` and `RecordingSeeds` from package compare's test exports; 06-07's report can print every verdict metric row (unit `duty` for start_duty and stop_duty, `near_threshold` per row). Phase 8 still has to freeze a tolerance file before the hold-out run.

## Self-Check: PASSED

All created files exist (compare/{metrics,repeat,tolerance,compare_test,calibration_test,tolerance_test}.go, cli/analyze_verify_test.go, deferred-items.md) and commits 6f6786f and 1ad0204 are in `git log`.
