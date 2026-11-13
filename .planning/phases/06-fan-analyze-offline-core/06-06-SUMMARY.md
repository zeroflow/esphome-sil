---
phase: 06-fan-analyze-offline-core
plan: 06
subsystem: analysis
tags: [go, fit, identifiability, never-stops, ramp-tails, stop-profile, recovery-bands]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-02 fan2 and pinned Noctua fixtures; 06-04 fit pipeline (Run, objective, NelderMead, Marshal), estimate.Tail"
provides:
  - "fit.Identify(rec, p, ppr), fit.Ident{Path, DeltaLo, DeltaHi, Flat, Reason}, fit.FlatDelta = 20, Result.Identifiability"
  - "never-stops path: a rest that still turns and holds its rate gives a floor point at duty 0 on both curves, below_min hold, start.duty/start.delay_s/coast_tau_s unobservable"
  - "stage 6 stop-duty profile, stage 7 ramp-step tails, stage 8 flatness to unobservable with the base value (Template.StopDuty added for the no-base case)"
  - "fit JSON identifiability [{path, delta_lo, delta_hi, flat}] and one stderr line per unobservable path with its reason"
  - "TestRecoveryBands, TestRecoveryHoldFan, TestCurveBand (D-29 helper curveBand), TestIdentify*, TestFitHoldFan, TestFitFlatParameterIsUnobservable, TestNeverStopsNeedsASteadyRest, TestFanAnalyzeFitHoldFan"
affects: [06-07, 06-08, 07-fan-analyze-run, 08-hold-out-run]

actuals:
  tokens: 12800
  tasks: 2
  commits: 3
plan_head_before: 0ebaf6050d1561b19325c7e5e3fb1b7106b6cc73
plan_head_after: afa456addb0164416cb2a28d818c7255a355a64c
commits: 3

tech-stack:
  added: []
  patterns:
    - "flatness test: objective rise in noise variances (sigma^2 = max(min/windows, 1/12)) for each value moved alone; the flat set is recomputed at the stand-in values until it repeats"
    - "noise of a 1 s reading is read against the fitted model (window rates minus replayed rates), so settling after a step is not counted as noise"
    - "profile candidates run concurrently into index-ordered slots; scans and profile are deterministic"

key-files:
  created:
    - internal/analyze/fit/identify_test.go
    - internal/analyze/fit/recovery_test.go
  modified:
    - internal/analyze/fit/identify.go
    - internal/analyze/fit/fit.go
    - internal/analyze/fit/curves.go
    - internal/analyze/fit/optimize.go
    - internal/cli/analyze_fit.go
    - internal/cli/analyze_fit_test.go

key-decisions:
  - "A duty threshold is flat when it is not bracketed on both sides (min of the two deltas below 20, or a side that could not be moved); taus and delay are flat when max of the two is below 20. The plan's max rule alone cannot call a stop duty flat when the ramp never crosses it."
  - "Noise is estimated against the fitted model instead of the dwell mean: fan2's +50 % (tau_down 4 s still settling 7 s after a step) is gone (24 to 26 against 25, Arctic 17.6 to 22.6 against 20)."
  - "Ramp tails are built from the fitted thresholds, not rebuilt per stop candidate: rebuilt per candidate they absorb the coast and make the stop duty unidentifiable."
  - "The stop-duty profile re-fits tau_down and coast_tau only (tau_up and the delay stay), over the range the stop is judged over."

requirements-completed: [ANLZ-04]

coverage:
  - id: D1
    description: "A never-stops fan (pinned Noctua) fits to stop.duty 0 with both curves starting at duty 0 near 450 rpm; start.duty, start.delay_s and coast_tau_s are unobservable with the base values and a reason; tau_up and tau_down within 15 %"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run 'TestFitHoldFan|TestRecoveryHoldFan|TestIdentifyFlatCoastOnHoldFan' ./internal/analyze/fit/ (seeds 21..24 at SIL_ANALYZE_SEEDS=8)"
        status: pass
    human_judgment: false
  - id: D2
    description: "A plan that never lets the fan coast or cross its stop duty yields coast_tau_s and stop.duty unobservable on the Arctic with the base values, flat in Identifiability, never measured"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run TestFitFlatParameterIsUnobservable ./internal/analyze/fit/"
        status: pass
    human_judgment: false
  - id: D3
    description: "Identify on the Arctic default plan reports all six scalars identified (max delta >= 20, not flat); the D-29 band helper returns 60 rpm/10 % at exactly 0.01 from the true start or stop duty and 30 rpm/3 % at 0.02"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run 'TestIdentifyArcticAllIdentified|TestCurveBand' ./internal/analyze/fit/"
        status: pass
    human_judgment: false
  - id: D4
    description: "Recovery bands (D-22/D-23/D-29) on the Arctic and fan2, default run seeds 21 and 22: taus 15 %, delay 0.2 s, start and stop duty one ramp step with the stop duty measured, noise 30 %, every curve point in its per-point band, fan2 ramp tail at 0.19. At seeds 21..28 all 16 fits pass except fan2 seed 26 (see Blockers)"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run 'TestRecoveryBands' ./internal/analyze/fit/ (default 2 x 2 seeds pass; SIL_ANALYZE_SEEDS=8: 15 of 16 pass)"
        status: pass
    human_judgment: true
    rationale: "The seed-8 run has one failing point (fan2 seed 26, curve.up at duty 0.20, off by 34 rpm against 30): the maintainer decides between a band tolerance and a longer dwell for that point; the bands are not mine to widen."
  - id: D5
    description: "fit JSON carries identifiability [{path, delta_lo, delta_hi, flat}] (never null), the stderr summary lists each unobservable path with its reason, and the written file's [provenance] agrees"
    requirement: ANLZ-04
    verification:
      - kind: integration
        ref: "go test -race -run 'TestFanAnalyzeFitHoldFan|TestFanAnalyzeFit' ./internal/cli/"
        status: pass
    human_judgment: false

duration: 195min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 06: Honest fit and recovery bands Summary

**`fit` now writes what the recording cannot see as `unobservable` with the base value and a reason (a flatness probe in noise variances, `fit.Identify`), handles never-stops fans, profiles the stop duty and fills the low curve ends from the ramp steps; the Arctic and fan2 land inside the D-22/D-23/D-29 bands on the default seeds, with one outlier point at 8 seeds that is reported, not tuned away.**

## Performance

- **Duration:** about 195 min (estimated; the start time was not captured across shells)
- **Completed:** 2026-11-13
- **Tasks:** 2 (TDD: RED commits first, one GREEN commit for both because stages 6 to 8 share fit.go)
- **Files:** 6 modified, 2 created

## Accomplishments

- **Identify (D-10):** each of stop and start duty, start delay and the three taus is moved alone (taus x0.5/x2, delay +-0.3 s, duties +-0.03, clamped to the loader ranges and start >= stop) and the rise of the objective is reported in noise variances sigma^2 = max(min / windows, 1/12). On the Arctic all six are identified. The flat set is recomputed at the stand-in values until it repeats, so a coast that only mattered through a stop duty the recording never crossed is flat as well, and a start duty that looked untestable only because that stop sat next to it is not.
- **Never-stops fans:** a rest after the last sweep_down whose last 10 s turn above 50 rpm and do not decay gives the floor; the replay uses below_min hold, the threshold scans are skipped, both curves start at duty 0, start.duty/start.delay_s/coast_tau_s are unobservable with the base values and "a fan that never stops has no start or coast to observe". The Noctua's taus come out within 15 % on seeds 21..24.
- **Stage 6 (stop profile):** for every ramp_down duty within 0.05 of the scan's best, tau_down and coast_tau are re-fitted (one Nelder-Mead, scale 0.15, at most 200 evaluations, over the range the stop is judged over); the scan's stop stands unless a candidate is better. Arctic: stop 0.05 exact on seeds 21 to 27, 0.06 on seed 28; fan2 0.12 exact.
- **Stage 7 (ramp tails, A5):** up points from ramp_up steps at or above start + 0.01 below the lowest sweep point, down points likewise above stop + 0.01, each over `estimate.Tail(step, 3 s)`. fan2's up curve has the 0.19 point and no flat extrapolation.
- **Noise:** estimated against the fitted model. fan2 was +50 % (37.5 against 25) because a 4 s tau is still moving 7 s after a step; now 24 to 26. Arctic 17.6 to 22.6 against 20.
- **CLI:** `identifiability` in the JSON result, one stderr line per unobservable path with its reason.

## Task Commits

1. RED, Task 1: `495ab1d` test: identify, hold-fan, flat-plan and CLI hold-fan tests against empty `Identify`/`Result.Identifiability` stubs (fail on assertions)
2. RED, Task 2: `0f10f1a` test: `TestCurveBand`, `TestRecoveryBands`, `TestRecoveryHoldFan`; run against the committed fit they fail (fan2 noise 37.5 and 38.2 against 25 with a 30 % band, no 0.19 tail, the Noctua fitted as a stopping fan)
3. GREEN, Tasks 1 and 2: `afa456a` feat: `Identify`, never-stops path, stages 6 to 8, model-based noise, CLI identifiability, `TestNeverStopsNeedsASteadyRest`

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] A duty threshold needs bracketing on both sides**
- **Found during:** Task 1 (flat-plan test)
- **Issue:** "flat when max(Delta_lo, Delta_hi) < 20" cannot call the stop duty flat when the ramp never crosses it: moving it down changes nothing (Delta 0) but moving it up changes a lot, so max is large. The plan's own truth ("stop.duty unobservable on the Arctic") needs a one-sided rule.
- **Fix:** taus and delay keep the max rule; stop and start duty are flat when min of the two deltas is below 20 or a side could not be moved (stop equal to start cannot go up). Also, the grid scans' best-versus-next rule (20 sigma^2) and the stop profile's best-versus-next feed the same flag.
- **Files modified:** internal/analyze/fit/identify.go, fit.go
- **Commit:** afa456a

**2. [Rule 1 - Bug] A coasting rest was taken for a never-stops fan**
- **Found during:** Task 1 (the 99 s mini plan of 06-04 rests only 10 s after a sweep at 0.3, still above 50 rpm)
- **Fix:** the plan's "rate above 50 rpm in the last 10 s of the rest" also requires the second half of that window to hold at least 0.9 of the first half. `TestNeverStopsNeedsASteadyRest` pins flat 450 rpm (hold), a 6 s coast, a stopped fan and a flat 40 rpm.
- **Commit:** afa456a

**3. [Rule 1 - Bug] fan2 noise read +50 % (06-04 handoff)**
- **Issue:** the pooled sd of the last 8 s of each dwell counted the settling after the step as noise; the plan's 30 % band fails on fan2.
- **Fix:** the noise is the pooled sd of (measured window rate minus the replayed rate of the fitted model), less q^2/3 for the two independent count quantisations.
- **Commit:** afa456a

**4. [Rule 3 - Blocking] Stage order, ramp tails and cost**
- **Issue:** (a) the tails depend on the thresholds and the thresholds on the curves; on a plan with a sparse low end (the flat plan has no sweep below 0.3) the first scan was junk (start 0.11, stop 0.11, coast 32 s). Tails built per stop candidate ("rebuild per stop candidate") absorb the coast and make the stop unidentifiable (stop 0.02 and 0.05 on fan2, Arctic stop flat), so the tails are built from the fitted thresholds and the scans are repeated under them (at most 3 passes). The profile runs after the tails, and a stop it moves reads the tails again. (b) The plan's cost note (a profile of 1.7 to 3 s) is out by about 15x: a replay costs 11.5 ms (06-04 deviation 1). The profile re-fits tau_down and coast_tau only, which halves its evaluations (61 each instead of 125 for ten candidates), and runs the candidates concurrently.
- **Commit:** afa456a

**5. [Rule 2 - Missing critical] Stand-in refits and an honest `Identifiability`**
- A path in `Unobservable` is also reported flat in `Identifiability` (the entry at the stand-in could say otherwise), the stand-in start is kept at or above the stand-in stop, and a stand-in stop that leaves fewer than two down points keeps the unfiltered down curve, so `Marshal` never fails after a substitution.

**6. [Plan detail] 06-04 CLI test relaxed**
- `TestFanAnalyzeFit/fit without a base`: the 99 s mini plan is too short to pin its values down, so fit now (correctly) lists stop, start, delay and the taus as unobservable too. The assertion that D-27 needs (ppr and the three datasheet paths, last, in registry order) is kept as a suffix check; the default-plan subtest still asserts an empty `unobservable`.

**7. [Plan detail] Default seeds 2 per fan, not 3**
- The plan allows this when the budget is exceeded: three seeds per fan measured 106 s under -race on this 12-core host (budget 90 s); two seeds measured 88 s (CPU 6 min 48 s). `SIL_ANALYZE_SEEDS` widens it.

**Total deviations:** 7 (3 Rule 1, 1 Rule 2, 1 Rule 3, 2 plan details). **Impact:** the contracts named in the plan exist with their signatures; the flatness rule for duty thresholds differs from the plan's literal text (see 1).

### TDD notes

`type: execute` with `tdd="true"` tasks, so no plan-level gate. Both tasks have a RED commit that precedes the GREEN commit; Task 2's RED was run against the committed code of HEAD (in a scratch copy of the tree) and failed on the planned assertions. `gsd_run check tdd-red-evidence` was not run. The GREEN is one commit because stages 6 to 8 live in the same file.

## Blockers for the maintainer

**fan2 seed 26 at `SIL_ANALYZE_SEEDS=8` (the plan's own verify command):** `TestRecoveryBands/fan2/seed26` fails on one point: `curve.up at duty 0.2: 549 rpm, true 583.3, off by -34 rpm, band 30 rpm (strict)`. The point is the 5 s tail of the 0.20 sweep_up dwell (0.02 above fan2's start duty, so the strict band applies; the raw dwell reading is the fitted value, isotonic regression did not move it). Over seeds 21..60 that point has mean -5 rpm (unsettled spin-up) and rms 12.4 rpm, so -34 rpm is a 2.8 sigma noise draw; one failure in roughly 400 points is what a 30 rpm band at that noise gives. Every other point of all 16 Arctic and fan2 fits, every tau, delay, start and stop duty and every noise value are inside their bands (Arctic stop 0.05 on seeds 21 to 27 and 0.06 on seed 28; fan2 0.12 on all). Not widened and not tuned, per the plan. Options: accept a per-point band of 40 rpm at 15 s dwells, give the low sweep_up dwells 30 s like the sweep_down ones, or read the sweep tails over 7 s (that trades noise 11.2 for 9.4 rpm against a spin-up bias of 4 to 7 rpm).

## Known Stubs

None.

## Threat Flags

None beyond the plan's register: T-06-13 (flat values rewritten as unobservable, asserted per seed that no flat path is measured), T-06-14 (candidate window 0.05, 200 evaluations each, at most 3 passes) and T-06-SC (`go.mod`/`go.sum` unchanged) are mitigated.

## Verification

- `make test-pkg PKG=./internal/analyze/fit/ RUN='TestIdentify|TestFitHoldFan|TestFitFlatParameter|TestCurveBand|TestRecovery'`: ok in 88 s under -race (budget 90 s; three seeds per fan: 106 s).
- `SIL_ANALYZE_SEEDS=8 go test -run '^(TestRecoveryBands|TestRecoveryHoldFan)$' ./internal/analyze/fit/`: fails once, see Blockers (15 of 16 Arctic and fan2 fits and all four Noctua fits pass).
- `make test` under -race: every package passes except `internal/engine` `TestEngineReplugSwapsFanAndResetsToRest` (a truncated bus frame while the machine was loaded by the fit tests), which passes alone on rerun and is outside this plan. `make fmt-check`, `go vet ./...` and the C++ tests (`txcap: 66 passed`) pass; `git diff --exit-code go.mod go.sum` is clean.
- Per-fit cost: about 1700 evaluations of 11.5 ms (20 s CPU plain, 6 to 7x under -race); wall under -race is bounded by the serial refits, about 80 s on 12 cores.

## Next Phase Readiness

`fit.Identify` and `Result.Identifiability` are ready for the report (06-07/06-08). The report should show the flat entries with their reasons. The maintainer should decide the seed 26 point before Phase 8 reuses the 30 rpm band for real fans.

## Self-Check: PASSED

internal/analyze/fit/identify.go, identify_test.go and recovery_test.go exist; commits 495ab1d, 0f10f1a and afa456a are in `git log`.
