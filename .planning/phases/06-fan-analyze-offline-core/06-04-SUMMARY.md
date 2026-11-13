---
phase: 06-fan-analyze-offline-core
plan: 04
subsystem: analysis
tags: [go, fit, nelder-mead, isotonic, toml-writer, provenance, library-guard, kong]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-01 recording, estimate, replay, measure and FakeBoard contracts; 06-02 strict reader and plan rules; 06-03 replay equals the engine"
provides:
  - "fanlib.Marshal: the one schema 2 fan.toml writer, validated by Parse before it returns; model.Measured carried by model.Params"
  - "estimate.Tail and estimate.Settle: the one shared dwell-tail rule (D-11)"
  - "internal/analyze/fit: Run (curves, thresholds, dynamics, noise, D-07 provenance, D-27, D-08 warning), NelderMead, isotonic, sweepPoints, ErrPlan, Template"
  - "sil fan-analyze fit <recording> --out PATH [--base FAN] [--force-library] with the D-09 library-write guard and error code library_write_refused"
affects: [06-05, 06-06, 06-07, 06-08, 07-fan-analyze-run]

actuals:
  tokens: 21000
  tasks: 3
  commits: 3
plan_head_before: 52bd369dfaf67d7091a1bbc066c89d2dd5cba78d
plan_head_after: 96421d5d75b55954168d06964619a8b9eb1fcac9
commits: 3

tech-stack:
  added: []
  patterns:
    - "text/template writer over preformatted strings, output parsed by the strict loader before it is returned"
    - "fit as a stage pipeline over one objective: noise-free replay.Run, resampled at the recording's sample times, 0.5 s count increments"
    - "independent multi-starts run concurrently into index-ordered slots, so scheduling never changes the result"
    - "library guard: EvalSymlinks of the deepest existing ancestor plus filepath.Rel containment, checked before any file is touched"

key-files:
  created:
    - internal/fanlib/marshal.go
    - internal/fanlib/marshal_test.go
    - internal/analyze/fit/fit.go
    - internal/analyze/fit/curves.go
    - internal/analyze/fit/optimize.go
    - internal/analyze/fit/fit_test.go
    - internal/cli/analyze_fit.go
    - internal/cli/libguard.go
    - internal/cli/analyze_fit_test.go
  modified:
    - internal/model/fan.go
    - internal/fanlib/v2.go
    - internal/analyze/estimate/estimate.go
    - internal/cli/analyze.go
    - internal/apperr/codes.go

key-decisions:
  - "Per-start restart folded into stage 4: the three Nelder-Mead starts run once (concurrently) and only the best is restarted at scale 0.15 after the threshold rescan; the plan restarted every start (see deviations)"
  - "The library guard runs before the recording and the base are read, so a refused path never costs a fit and never reads a file"
  - "A noise estimate needs one dwell of 14 s or more; a plan without one writes noise_rpm 0 with provenance unobservable and a reason"
  - "Down-curve points below the stop candidate are dropped per candidate and in the final file; the up curve is left alone"

patterns-established:
  - "CLI result lists are never null: empty lists are written as []"
  - "Fit CLI tests use a 99 s mini plan recorded in process, so a fit costs about a second; only the verify round trip uses the full default plan"

requirements-completed: [ANLZ-04]

coverage:
  - id: D1
    description: "fanlib.Marshal writes a schema 2 file the strict loader reads back unchanged: Parse(Marshal(p)) is DeepEqual to p and Marshal is idempotent for the six shipped and fixture files and eight literal cases (measured, no curve.down, no tach, no datasheet, never-stops, delay 0.412 s, sources, awkward floats)"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run 'TestMarshal|TestMeasuredLoads' ./internal/fanlib/"
        status: pass
    human_judgment: false
  - id: D2
    description: "Marshal refuses schema != 2, control characters in any string, empty names and provenance for absent values; a quote and backslash in a name are escaped, never injected (T-06-08)"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run TestMarshalRefuses ./internal/fanlib/"
        status: pass
    human_judgment: false
  - id: D3
    description: "fit.Run recovers a synthetic Arctic (seed 21, default plan): taus within 6 % (band 15 %), start delay 0.51 s (band 0.4 +- 0.2), start duty exact, stop duty 0.06 (band 0.05 +- 0.01), curve points within max(30 rpm, 3 %), noise 20.5 (band 20 +- 30 %), all 14 provenance entries as D-07 specifies, written file reads back as the fit"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run TestFitArcticSmoke ./internal/analyze/fit/"
        status: pass
    human_judgment: false
  - id: D4
    description: "Without a base (D-27) the fit has no [datasheet], lists ppr and the three datasheet paths as unobservable with reasons, and two concurrent fits of one recording are DeepEqual"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run TestFitNoBase ./internal/analyze/fit/"
        status: pass
    human_judgment: false
  - id: D5
    description: "ppr_suspect warns above 1.5x either way and not at exactly 1.5 or 1/1.5; a base with ppr 4 on a ppr 2 recording warns; a plan without sweep and ramp roles, and a 1 s sweep_up dwell, fail with ErrPlan naming the roles or segment 3 before any replay"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run 'TestFitWrongPPRWarns|TestFitPlanWithoutSweeps|TestSweepPointsShortDwell' ./internal/analyze/fit/"
        status: pass
    human_judgment: false
  - id: D6
    description: "Tail rule, isotonic regression and Nelder-Mead (4-d Rosenbrock within 1e-6, budget never exceeded) and the objective on recordings of 50 and 200 ms sample period"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run 'TestNelderMead|TestIsotonic|TestObjective|TestSweepPoints' ./internal/analyze/fit/"
        status: pass
    human_judgment: false
  - id: D7
    description: "sil fan-analyze fit with and without --base, then verify of the fitted file exits 0; corrupt recording exits 2, unknown base key, no-sweeps recording and missing --out exit 1 with their codes"
    requirement: ANLZ-04
    verification:
      - kind: integration
        ref: "go test -race -run TestFanAnalyzeFit ./internal/cli/"
        status: pass
    human_judgment: false
  - id: D8
    description: "The fan library is never written without --force-library: checkout fans/, SIL_FAN_DIR, a missing subdirectory and symlinks into either are refused with library_write_refused and nothing is written; an unrelated directory and a prefix-named sibling pass; --force-library writes and reports it"
    requirement: ANLZ-04
    verification:
      - kind: unit
        ref: "go test -race -run TestLibraryGuard ./internal/cli/"
        status: pass
    human_judgment: false
  - id: D9
    description: "Whether a fit stands in for a real bench measurement (model misfit on a real fan, the stop-duty low-end extrapolation, the +50 % noise estimate on fan2)"
    requirement: ANLZ-04
    verification: []
    human_judgment: true
    rationale: "Only recordings of real hardware can tell; Phase 8 does that. 06-06 states the recovery bands and the honesty rules on synthetic fans."

duration: 150min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 04: Fit and the fan.toml writer Summary

**`sil fan-analyze fit` turns a synthetic recording into a schema 2 `fan.toml` written by one template writer (`fanlib.Marshal`), every fitted value marked `measured`, copied or `unobservable` per D-07/D-27, with the shipped fan library and SIL_FAN_DIR refused unless `--force-library` is given.**

## Performance

- **Duration:** about 150 min (estimated; the start time was not captured across shells)
- **Completed:** 2026-11-13
- **Tasks:** 3 (all TDD; RED shown by a failing build for Task 1, tests written with the code for Tasks 2 and 3)
- **Files:** 5 modified, 9 created

## Accomplishments

- **Writer:** `Marshal` prints tables in the shipped order with a `# <kind>` comment on every value line, `[provenance]` in registry order, floats with `FormatFloat 'g' -1`, and parses its own output. The six shipped and fixture files and eight literal cases round-trip and are idempotent. `model.Params.Measured` carries the `[measured]` record; schema 1 and files without it load as before.
- **Fit pipeline:** one point per sweep dwell over `estimate.Tail`, isotonic regression, start and stop duty by grid scans over the ramp steps, `tau_up`, `tau_down`, `coast_tau` and start delay by Nelder-Mead (log space, three starts, then a restart from the best) through noise-free `replay.Run`, noise from the steady dwells. The Arctic recovers: taus 0.943/2.366/6.127 against 1/2.5/6, delay 0.512 s against 0.4, start duty 0.10 exact, stop duty 0.06 against 0.05, noise 20.5 against 20. Seeds 22 and 23 and the D-25 fan2 fixture (seeds 21, 22) were also fitted by hand and land in the same ranges; the never-stops Noctua fits without a crash (06-06 owns that path).
- **Tail rule:** `estimate.Tail` is defined once; a 3 s dwell is read over its own last 2 s (1500 rpm in the constructed case, not the 1140 an unclamped tail reads) and a 1 s dwell makes fit fail with `ErrPlan` naming its segment.
- **CLI and guard:** the JSON result lists `out`, `fan_sha256`, `recording_sha256`, `base`, `force_library`, `values`, `measured`, `copied`, `unobservable`, `warnings`. The guard resolves symlinks on the deepest existing ancestor and refuses the checkout `fans/` (found by `embed.go`) and `SIL_FAN_DIR` before anything is read or written. Verify of the fitted file against its own recording exits 0.

## Task Commits

1. Task 1: `9c0f065` feat: `fanlib.Marshal`, `model.Measured`, loader fills it
2. Task 2: `e85b652` feat: fit package and `estimate.Tail`
3. Task 3: `96421d5` feat: `fit` verb, library guard, `library_write_refused`

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Per-start restart dropped, starts run concurrently**
- **Found during:** Task 2 (first smoke fit)
- **Issue:** the plan's cost note (a fit about 0.4 to 0.7 s plain, 3 s under -race, four fits inside 60 s under -race) does not hold for the real plant: `model.Plant.stepTach` splits every 100 ms tick into per-NoiseBucket pieces with exponentials, about 10 ms per objective evaluation instead of 0.7 ms. As specified (three starts, each followed by a restart, then stage 4) a fit took 11 s plain and 41 s under -race, so the four fit tests would need about 165 s against the 60 s budget. The replay tick does not change the cost.
- **Fix:** (a) the second simplex run of each start was dropped: it improved the objective by 0 to 4 points of 1140 and the stage 4 restart from the best point is the same safeguard; (b) the three starts are independent and run concurrently into index-ordered slots (best picked in start order, atomic evaluation counter, mutex on the window cache), so a result never depends on scheduling; (c) the three fit tests run in parallel. Evaluations fell from 1041 to 662, a fit takes 3.7 s plain and 15 s under -race, and the tests of this plan take about 26 s wall under -race on this 12-core host (about 150 s of CPU: on a host with fewer cores the 60 s budget is not met by wall time). The recovered values are the same within noise.
- **Files modified:** internal/analyze/fit/fit.go, internal/analyze/fit/optimize.go, internal/analyze/fit/fit_test.go
- **Commit:** e85b652

**2. [Rule 2 - Missing validation] Guard also walks from the resolved path; guard runs first**
- **Issue:** a symlink into a checkout that is not an ancestor of the working directory or of the lexical out path would have escaped the `embed.go` walk; and a refused path should not cost a read of the recording.
- **Fix:** `libraryRoots` also walks up from the directory the out path resolves to; `FitCmd.Run` checks the guard before reading the recording or the base (the plan listed it after the base load).
- **Files modified:** internal/cli/libguard.go, internal/cli/analyze_fit.go
- **Commit:** 96421d5

**3. [Plan detail] Mini plan for the CLI tests**
- The plan names the default-plan recording for the CLI tests. Only the base-and-verify test uses it; the no-base, `--force-library` and guard tests record a 99 s mini plan (the four roles, a 16 s top dwell so the noise is observable) in process with `measure.Run` and `NewFakeBoard`, so each fit costs about a second under -race.

**4. [Plan detail] Smoke band at its edge**
- The fitted stop duty is 0.06 against the true 0.05; the plan's band "within 0.01" passes by one float ulp (0.009999999999999995). The cause is the clamped extrapolation of the down curve below its lowest dwell (0.10), which a stop one step too high compensates. Ramp-step tails (06-06, stage 7) are the planned fix. The test is deterministic, but 06-06 should not reuse this edge as a band.

**Total deviations:** 4 (1 Rule 3, 1 Rule 2, 2 plan details). **Impact:** none on the plan's contracts; every identifier named in the plan exists with its signature.

### TDD notes

The plan has `type: execute`, so no plan-level gate file is required. Task 1: the tests were run before `Marshal` existed and failed to build (`undefined: Marshal`), then passed on the first run of the implementation. Tasks 2 and 3 were written test and code together; `gsd_run check tdd-red-evidence` was not run.

## Known Stubs

None.

## Threat Flags

None beyond the plan's register: T-06-08 (escaping, control characters refused, output parsed), T-06-09 (evaluation budget 400 per simplex run, bounded box with a finite out-of-box constant), T-06-10 (symlink-resolved containment, refusal before any work, `--force-library` reported) and T-06-SC (`go.mod` and `go.sum` unchanged, no new dependency) are mitigated and tested.

## Verification

- `make test-pkg` for fanlib, model, control, fit, analyze/..., cli and apperr pass under -race; `make fmt-check`, `go vet ./...` (including the e2e and ui tags) and the C++ tests (`txcap: 66 passed`) pass; `git diff --exit-code go.mod go.sum` and `git status --porcelain -- fans/` are clean; `go list -deps` of the analyze packages and replay lists neither internal/engine nor internal/supervisor.
- `make check` stopped once in `internal/web` (`TestWSPingKeepsAnsweringClients` blocked on a channel send until the 10 min package timeout). The test passes alone (1.6 s) and the whole package passes on a rerun (6.4 s); the package and test are outside this plan and a flake under load, not a result of these changes. Every other package in the run passed.

## Next Phase Readiness

06-05 (verify rules) and 06-06 (honesty rules, never-stops path, threshold profile, ramp-step tails, multi-seed recovery bands) can build on `fit.Run`, `estimate.Tail`, `Marshal` and the `fit` verb unchanged. 06-06 should know: the fit of a never-stops fan currently writes a low `stop.duty` and a large `coast_tau` as `measured`; the noise estimate on fan2 reads about +50 % (37.5 against 25), which the plan's 30 % noise band does not cover for that fan; a fit costs about 15 s under -race.

## Self-Check: PASSED

All created files exist on disk and commits 9c0f065, e85b652 and 96421d5 are in `git log`.
