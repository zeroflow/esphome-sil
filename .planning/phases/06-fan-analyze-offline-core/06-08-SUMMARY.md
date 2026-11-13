---
phase: 06-fan-analyze-offline-core
plan: 08
subsystem: analysis
tags: [go, fan-analyze, acceptance, calibration, tolerance, readme, chain-test]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-01 simulate/recording; 06-02 fan2 and pinned Noctua fixtures; 06-03 CLI; 06-04/06-06 fit and identifiability; 06-05 compare.Verify, DefaultTolerance, TuningSeeds/AcceptanceSeeds/RecordingSeeds; 06-07 report"
provides:
  - "TestFanAnalyzeChain: simulate, fit --base, simulate holdout (s+100), verify, five D-17 mutants of the fitted file, report, through the CLI for Arctic and fan2 at seeds 21 and 22 and the never-stops Noctua at seed 21"
  - "TestToleranceCalibrationFitted (tuning 1..20, acceptance 21..20+N): fitted Arctic, fan2 and noise-0 Arctic pass their hold-out, every D-17 mutant of the fitted file fails"
  - "DefaultTolerance after one tuning pass: steady floor_rpm 60, near_floor_rpm 70, steady_bias floor_rel 0.03 (still provisional)"
  - "README section 'Analysing a fan offline (sil fan-analyze)'"
affects: [07-fan-analyze-run, 08-hold-out-run]

actuals:
  tokens: 6900
  tasks: 2
  commits: 2
plan_head_before: 158188d455c601be68219065b3032a8875ea6d8d
plan_head_after: e42d2d234a3a08074020d50d389dc7ec64bd7549
commits: 2

tech-stack:
  added: []
  patterns:
    - "external test package compare_test imports fit (fit does not import compare) and reuses the exported seed helpers of the internal test files"
    - "tests that pin tuned numbers read them from DefaultTolerance (report test) instead of repeating literals"

key-files:
  created:
    - internal/cli/analyze_chain_test.go
    - internal/analyze/compare/fitted_calibration_test.go
  modified:
    - internal/analyze/compare/compare.go
    - internal/analyze/compare/compare_test.go
    - internal/analyze/compare/tolerance_test.go
    - internal/cli/analyze_verify_test.go
    - internal/analyze/report/report_test.go
    - internal/analyze/report/testdata/report.golden.html
    - README.md
    - .planning/phases/06-fan-analyze-offline-core/deferred-items.md

key-decisions:
  - "Tuning the three steady numbers is justified by the cause, not only by the worst draw: a verdict on a fitted fan compares a hold-out reading with a curve value that is itself a noisy reading (fit recording), so the error of one steady point is the difference of two independent readings; fan2 (25 rpm per 1 s reading, ppr 4) put 7 of 20 tuning seeds over a 30 rpm floor (worst 51 rpm)"
  - "The maintainer's low-end curve-point flake (fan2 seed 26 at duty 0.20) is not changed: at 20 seeds the strict D-29 band misses 2 of 440 fan2 curve points and 0 of 520 Arctic points, which is a band or plan design choice, left open with the data below"

requirements-completed: [ANLZ-02, ANLZ-03, ANLZ-04, ANLZ-05, ANLZ-06]

coverage:
  - id: D1
    description: "The whole chain (simulate, fit --base, simulate holdout with another seed, verify, report) runs through the CLI on the Arctic and fan2 at seeds 21 and 22 and on the never-stops Noctua at seed 21: verify of the fitted file exits 0 with holdout true, start_duty and stop_duty at most 0.02 (skipped for the Noctua), 19 steady_ metrics with none skipped, the threshold-adjacent points near_threshold and passing, fitted values inside the D-22/D-23/D-29 bands, Noctua start.duty/start.delay_s/coast_tau_s unobservable, report verdict pass with no http(s) reference"
    requirement: ANLZ-05
    verification:
      - kind: integration
        ref: "make test-pkg PKG=./internal/cli/ RUN=TestFanAnalyzeChain (5 subtests, -race, 63 s)"
        status: pass
    human_judgment: false
  - id: D2
    description: "Each D-17 mistake applied to the fitted Arctic and fan2 file (tau_up x2, start delay +1 s, both curves +10 %, up/down swapped, ppr x2), written with fanlib.Marshal, exits 1 with code tolerance_exceeded"
    requirement: ANLZ-05
    verification:
      - kind: integration
        ref: "internal/cli/analyze_chain_test.go TestFanAnalyzeChain/{arctic,fan2}_seed{21,22}"
        status: pass
    human_judgment: false
  - id: D3
    description: "Fitted Arctic, fan2 and noise-0 Arctic pass verify on their hold-out recordings at 20 seeds (tuning 1..20 and acceptance 21..40), start_duty and stop_duty and every threshold-adjacent point included, and every D-17 mutant of the fitted fan fails in both halves; the true-fan calibration (TestToleranceCalibration, TestTrueFanPasses, TestMutantsFail) still holds"
    requirement: ANLZ-05
    verification:
      - kind: integration
        ref: "SIL_ANALYZE_SEEDS=20 go test -run '^(TestToleranceCalibrationFitted|TestToleranceCalibration|TestTrueFanPasses|TestMutantsFail)$' ./internal/analyze/compare/ (236 s, all PASS incl. TestToleranceCalibrationFitted/tuning and /acceptance)"
        status: pass
    human_judgment: false
  - id: D4
    description: "The built binary runs simulate, fit, simulate holdout, verify and report in a temp directory with CHAIN_OK, no http(s) in report.html and no change under fans/; make check and make test-ui are green and go.mod/go.sum are untouched"
    requirement: ANLZ-06
    verification:
      - kind: e2e
        ref: "make check; make test-ui; git diff --exit-code go.mod go.sum; the binary smoke command of Task 2 prints CHAIN_OK"
        status: pass
    human_judgment: false
  - id: D5
    description: "README documents sil fan-analyze (four verbs, plans, recording format, what fit copies and marks unobservable, the library rule, the verdict families with the D-28 and D-31 rules, repeatability, the provisional tolerance and --tolerance, exit codes)"
    requirement: ANLZ-02
    verification: []
    human_judgment: true
    rationale: "Prose accuracy and tone are read by a person; the commands in it were run, the text is not asserted by a test"
  - id: D6
    description: "How the report.html of the binary smoke run reads in a browser with the network off (inputs header, four plot groups with residual strips, parameter table, base-vs-fitted table, unobservable list, PASS verdict)"
    requirement: ANLZ-06
    verification:
      - kind: e2e
        ref: "make test-ui UI_RUN=TestReportOffline (offline render, 16 canvases, no request, no console error)"
        status: pass
    human_judgment: true
    rationale: "The plan's human-check (end-of-phase mode) is a person looking at the page; the smoke report is kept at /tmp/claude-1002/-home-claude-esphome-sil/9525a20f-96df-491e-8455-8ee87f4f47d4/scratchpad/smoke-report.html (reproduce with the Task 2 smoke command)"

duration: 90min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 08: Acceptance chain, fitted-fan calibration and README Summary

**The whole offline chain (simulate, fit, verify, report) passes through the CLI and the built binary on the Arctic, fan2 and the never-stops Noctua; the D-17 mistakes fail on fitted files; the provisional tolerance holds for fitted fans at 20 seeds after one tuning pass on seeds 1..20 (steady floor 30 to 60 rpm, near floor 60 to 70 rpm, bias floor 2 to 3 %), with the acceptance seeds untouched and green; `sil fan-analyze` is documented in the README.**

## Performance

- **Duration:** about 90 min (estimated; the start time was not captured, and the 20-seed calibration runs of 4 min each, `make check` of 3 min and `make test-ui` of 1.7 min dominate)
- **Completed:** 2026-11-13
- **Tasks:** 2
- **Files:** 2 created, 8 modified (including the report golden and `deferred-items.md`)

## Accomplishments

- **TestFanAnalyzeChain** (5 subtests, 63 s under `-race`): per fan and seed it simulates the default plan, fits with the true file as base, simulates the hold-out plan at s+100, and asserts verify of the fitted file (exit 0, `holdout` true, `start_duty`/`stop_duty` present and at most 0.02 or skipped for the Noctua, 19 `steady_` metrics and none skipped, `near_threshold` on exactly the expected points and passing). Arctic and fan2 are checked against the D-22/D-23/D-29 bands of the true file (taus 15 %, delay 0.2 s, duties one step, curve points 60 rpm or 10 % within 0.01 of a threshold, otherwise 30 rpm or 3 %), the five mutants of the fitted file exit 1 with `tolerance_exceeded`, the Noctua fit lists `start.duty`, `start.delay_s` and `dynamics.coast_tau_s` as unobservable, and `report` writes a page with verdict pass and no `http://` or `https://`.
- **TestToleranceCalibrationFitted** (tuning on `TuningSeeds()` 1..20, acceptance on `AcceptanceSeeds()` 21..20+N, both recorded through `RecordingSeeds`; no seed of its own): 60 fits per half; each fitted fan must pass its hold-out and each of six mutants must fail; margins per family are printed with `steady_near` on its own.
- **One tuning pass** (see below) made both halves green; the acceptance half passed on its first and only run after tuning.
- **README**: a worked example, the plan format, the recording format, what fit copies and marks unobservable, the library rule (D-09), the verdict families with the two-ramp-step duty rule (D-28) and the near-threshold relaxed limit (D-31), repeatability (D-32), the provisional tolerance and `--tolerance`, and the exit codes.
- **Binary smoke** (`make build`, seeds 21 and 22): `CHAIN_OK`, report 96 KB, no `fans/` change.

## Tolerance tuning (D-30, A7-FIT, T-06-19)

Starting run on the 06-05 values, tuning seeds 1..20 (this is not a pass): true fans passed (`TestToleranceCalibration` green), the fitted Arctic and noise-0 Arctic passed, **fitted fan2 failed on 7 of 20 seeds** (6, 9, 10, 12, 13, 14, 16): `steady_down_0.18` 51/36/33/39 rpm, `steady_down_0.25` 33/36 rpm against 30, `steady_down_0.12` 63 against the near limit 60, `steady_bias_down` 0.0238 against 0.02. All mutants already failed. Acceptance (seeds 21..40) of the same values failed twice (Arctic seed 22 `steady_down_0.18` 36 against 35.6, fan2 seed 22 `steady_down_0.25` 45 against 30); these were looked at but not tuned against.

**Pass 1 (the only one, of 5 allowed)**, changing floors only:

| Constant | Before | After |
|----------|--------|-------|
| `Steady.FloorRPM` | 30 | 60 |
| `Steady.NearFloorRPM` | 60 | 70 |
| `SteadyBias.FloorRel` | 0.02 | 0.03 |

Unchanged: `Steady.FloorRel` 0.03, `Steady.K` 3, `ThresholdMargin` 0.03, `NearFloorRel` 0.10, `NearK` 3, `Duty` {0.02, 0}, every t90, latency, duty_rms and rms number, `Provisional` true. Why these three: the cause is that a fitted curve value is a noisy 5 s tail reading of the fit recording, so a hold-out steady point differs from the model by two independent readings (about 1.4 times the single-reading error); fan2 (25 rpm noise per 1 s reading, ppr 4) shows that as 33 to 51 rpm at its low steady points. The rms floors were not touched because the weakest mutants (below) are caught there.

Margins after the pass (value/limit; below 1 is a pass for fans, above 1 a fail for mutants):

| Set | Fitted fans, worst per family | Mutants, weakest seed |
|-----|-------------------------------|-----------------------|
| Tuning 1..20 | arctic `steady_down` 0.50, `steady_up` 0.50, `steady_near` 0.34, `steady_bias_down` 0.61, `t90` 0.92, `rms_windowed` 0.82; fan2 `steady_down` 0.85, `steady_up` 0.67, **`steady_near` 0.90**, `steady_bias_down` 0.79, `rms_windowed` 0.85; arctic-noise0 all at most 0.49 | smallest largest-ratio: Arctic `tau_up x2` 1.03 (`rms_windowed`), Arctic `up and down curves swapped` 1.10, arctic-noise0 `tau_up x2` 1.26, fan2 `tau_up x2` 2.03, fan2 `swapped` 2.36 (`steady_down_0.12`) |
| Acceptance 21..40 | arctic `steady_down` 0.60, `steady_up` 0.50, `steady_near` 0.17, `stop_duty` 0.50, `rms_windowed` 0.82; fan2 `steady_down` 0.75, `steady_near` 0.73, `steady_bias_down` 0.56, `rms_windowed` 0.84 | Arctic `tau_up x2` 1.01 (`rms_windowed`, seed 22), Arctic `swapped` 1.19, fan2 `swapped` 1.69 (`steady_near` 1.41 at its weakest) |
| True fans, tuning (06-05 test) | steady_near 0.26 (Arctic), 0.34 (fan2), steady_down 0.50 / 0.65 | Arctic `tau_up x2` 1.07 |
| True fans, acceptance | steady_near 0.17 / 0.43, steady_down 0.50 / 0.50 | Arctic `tau_up x2` 1.07 |

**Honest reading:** the detection of the Arctic `tau_up x2` mistake is on the edge in every set (1.01x to 1.07x of its `rms_windowed` limit, with the 32 rpm floor and k 1.5 that were already in place); it passed every one of the 120 fitted and 60 true-fan seeds, but it is not a comfortable margin, and this plan neither created nor widened it. Phase 8 should treat it as the first metric to revisit.

## Low-end curve-point misses across seeds (maintainer decision of 2026-11-13)

`SIL_ANALYZE_SEEDS=20 go test -run '^TestRecoveryBands$' ./internal/analyze/fit/` (seeds 21..40, 40 fits, 79 s plain): **37 pass, 3 fail**.

| Fit | Failure |
|-----|---------|
| fan2 seed 26 | `curve.up` at 0.20: 549 rpm, true 583 (-34, strict band 30). The known flake. |
| fan2 seed 34 | `curve.down` at 0.15: 368 rpm, true 400 (-32, band 30). New. |
| arctic seed 33 | `stop.duty` written `unobservable` ("the ramp cannot separate duty 0.05 from 0.06: the fit objective differs by 0 noise variances (< 20)"). New, and a different cause (the flatness rule), not a band miss; the copied base value is the true 0.05. |

So the strict band misses 2 of 440 fan2 curve points (0.45 %) and 0 of 520 Arctic points, always at the lowest strict-band sweep point of a curve and by 32 to 34 rpm against 30 (a 25 rpm, ppr 4 fan; about 2.8 sigma). I did **not** change a band or the default plan: widening the maintainer's D-29 band, a sigma-based band for the lowest curve points, or a longer low dwell (fan2's 0.15 down point already has a 30 s dwell, so a longer dwell is not clearly the cure) are design choices, and a plan change also moves pinned artifacts (`tracerLines` 12153, the report golden). **Left open for the maintainer**, with this data and the `fit.Identify` finding in `deferred-items.md`. The fitted-fan calibration saw the same fan2 low-end noise as steady-point misses, which the tuning pass above absorbs in the verdict (not in the fit bands).

## Task Commits

1. **Task 1: chain test, fitted calibration, one tuning pass** - `c6af8f3` (test)
2. **Task 2: README section for `sil fan-analyze`** - `e42d2d2` (docs)

**Plan metadata:** the final docs commit (SUMMARY, STATE, ROADMAP, REQUIREMENTS, deferred-items).

## Files Created/Modified

- `internal/cli/analyze_chain_test.go` - TestFanAnalyzeChain
- `internal/analyze/compare/fitted_calibration_test.go` - TestToleranceCalibrationFitted (external package, own fan/mutant/verdict helpers because the internal ones are unexported)
- `internal/analyze/compare/compare.go` - the three tuned numbers
- `internal/analyze/compare/compare_test.go`, `tolerance_test.go`, `internal/cli/analyze_verify_test.go` - literals that pinned the 06-05 values now follow the tuned ones
- `internal/analyze/report/report_test.go`, `testdata/report.golden.html` - the near floor is read from `DefaultTolerance`; the golden changed only in the limit columns (floor 60 and bias 0.030), reviewed in the diff
- `README.md` - the fan-analyze section
- `.planning/phases/06-fan-analyze-offline-core/deferred-items.md` - the open items below

## Decisions Made

- One tuning pass was enough; the number of passes used is 1 of 5. Provisional stays true.
- The 06-04/06-06 recovery bands, the plan and the metric set were not touched.
- The seed 26 flake and its two siblings are reported with data and left open.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Tests of earlier plans pinned the pre-tuning numbers**
- **Found during:** Task 1 (after the tuning pass)
- **Issue:** `TestThresholdAdjacentPointsScored` asserted the near constants "before tuning" (60), `TestLoadTolerance` looked for the text `floor_rpm = 30`, `TestReportStructure` expected the floor 60.0 on the near row, `TestReportGolden` pinned the old limits, and the `validTolerance` constant of the CLI verify test claimed to be the built-in values.
- **Fix:** the literals follow the tuned values; the report test reads the near floor from `DefaultTolerance` so the next tuning does not touch it; the golden was regenerated with `-update` after reading the diff (only the limit columns of the steady rows and the two bias rows changed).
- **Files modified:** `internal/analyze/compare/compare_test.go`, `tolerance_test.go`, `internal/cli/analyze_verify_test.go`, `internal/analyze/report/report_test.go`, `internal/analyze/report/testdata/report.golden.html` (files of 06-05 and 06-07, outside this plan's `files_modified`)
- **Verification:** `make check` green (fit 167 s, cli 172 s under `-race`), `make test-ui` green
- **Committed in:** `c6af8f3`

---

**Total deviations:** 1 auto-fixed (Rule 3). **Impact:** tuning the tolerance necessarily touches the tests that pin it; no product code besides the three numbers changed.

## Issues Encountered

- `TestToleranceCalibrationFitted` has to carry its own helpers: `loadFan`, `simulate`, `fans`, `mutants` live in the internal test package and are unexported, so only the three seed helpers are shared, as the plan intends.
- No flake in the gates this run: `make check` and `make test-ui` passed on the first run; `TestFaultBankCatalogStates` and the engine timing tests of the deferred list did not fail.

## Open items for the maintainer

1. **Low-end curve points and the seed 26 flake** (data above): decide between a sigma-based band for the lowest strict-band curve points, a band of 40 rpm, or a plan change. Not decided here.
2. **`arctic/seed33` stop.duty `unobservable`** at 20 seeds: a flatness-rule false positive in `fit.Identify` (06-06), harmless to verify (the base value is copied) but contrary to SC3; needs a look before Phase 8 relies on `measured` stop duties.
3. **Thin mutant margins** (Arctic `tau_up x2` 1.01x to 1.07x on `rms_windowed`, `swapped` 1.10x to 1.19x): the provisional tolerance is not a safe place to loosen rms; Phase 8 freezes the file.
4. **Human look at a real report.html** (the plan's end-of-phase human-check): `/tmp/claude-1002/-home-claude-esphome-sil/9525a20f-96df-491e-8455-8ee87f4f47d4/scratchpad/smoke-report.html` or reproduce with the Task 2 smoke command; the offline render and its canvases are asserted by `make test-ui`.

## User Setup Required

None - no external service configuration required.

## Known Stubs

None.

## Threat Flags

None. T-06-19 (tuning bounded to floors, both calibrations hold, values labelled provisional, change recorded with margins above) and T-06-SC (`git diff --exit-code go.mod go.sum` clean) are mitigated.

## Next Phase Readiness

Phase 6 is complete: SC1 to SC5 hold together through the CLI and the built binary. Phase 7 (`sil fan-analyze run` against a board) can reuse `simulate`'s recording format and the verbs unchanged. Phase 8 needs the open items above settled first, in particular a frozen tolerance file.

## Self-Check: PASSED

Files exist: `internal/cli/analyze_chain_test.go`, `internal/analyze/compare/fitted_calibration_test.go`, `README.md` section "Analysing a fan offline (sil fan-analyze)". Commits `c6af8f3` and `e42d2d2` are in `git log`; `git rev-list --count 158188d..HEAD` is 2 at write time (the docs commit follows).
